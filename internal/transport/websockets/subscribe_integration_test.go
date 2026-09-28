package websockets_test

import (
	"bytes"
	"context"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/hmajid2301/banterbus/internal"
	"gitlab.com/hmajid2301/banterbus/internal/banterbustest"
	"gitlab.com/hmajid2301/banterbus/internal/config"
	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/store/db"
	"gitlab.com/hmajid2301/banterbus/internal/store/pubsub"
	"gitlab.com/hmajid2301/banterbus/internal/transport/websockets"
	wsMocks "gitlab.com/hmajid2301/banterbus/internal/transport/websockets/mocks"
)

// INFO: Closing one of two tabs must leave the other subscribed and panic-free.
func TestIntegrationWebsocketDuplicateConnectionsSurviveSiblingClose(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		tabToClose int
	}{
		{name: "closing the first tab", tabToClose: 0},
		{name: "closing the second tab", tabToClose: 1},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			assertSiblingTabSurvives(t, test.tabToClose)
		})
	}
}

func assertSiblingTabSurvives(t *testing.T, tabToClose int) {
	t.Helper()

	playerID := uuid.Must(uuid.NewV7()).String()
	server := newWebsocketTestServer(t)
	server.lobby.On("HandlePlayerDisconnect", mock.Anything, mock.Anything).Return(service.Lobby{}, nil).Maybe()

	tabs := []*wsTab{
		dialTab(t, server.url, playerID),
		dialTab(t, server.url, playerID),
	}
	survivor := tabs[1-tabToClose]

	waitForRedisSubscriberCount(t, server.wsClient, playerID, 2)

	tabs[tabToClose].close()
	waitForRedisSubscriberCount(t, server.wsClient, playerID, 1)

	require.NoError(t, server.wsClient.Publish(t.Context(), uuid.FromStringOrNil(playerID), []byte("room broadcast")))

	broadcast, ok := survivor.nextMessage(3 * time.Second)
	require.True(t, ok, "surviving tab did not receive the broadcast after its sibling closed; server logs: %s", server.logs.String())
	assert.Equal(t, "room broadcast", string(broadcast))

	survivor.send(`{"message_type":"pause_game"}`)

	reply, ok := survivor.nextMessage(3 * time.Second)
	require.True(t, ok, "surviving tab did not receive a reply for its next action")
	assert.Contains(t, string(reply), "Only the host can pause the game")
	server.round.AssertCalled(t, "PauseGame", mock.Anything, uuid.FromStringOrNil(playerID))

	server.lobby.AssertNotCalled(t, "HandlePlayerDisconnect", mock.Anything, uuid.FromStringOrNil(playerID))

	assert.NotContains(t, server.logs.String(), "http: panic serving",
		"closing one tab must not panic a server goroutine")
}

// INFO: The player's final connection must still run disconnect cleanup.
func TestIntegrationWebsocketLastConnectionTriggersDisconnectCleanup(t *testing.T) {
	t.Parallel()

	playerID := uuid.Must(uuid.NewV7()).String()
	server := newWebsocketTestServer(t)

	type cleanupCall struct {
		ctxErr      error
		hasDeadline bool
	}

	disconnected := make(chan cleanupCall, 1)
	server.lobby.On("HandlePlayerDisconnect", mock.Anything, uuid.FromStringOrNil(playerID)).
		Return(service.Lobby{}, nil).
		Run(func(args mock.Arguments) {
			ctx := args.Get(0).(context.Context)
			_, hasDeadline := ctx.Deadline()
			select {
			case disconnected <- cleanupCall{ctxErr: ctx.Err(), hasDeadline: hasDeadline}:
			default:
			}
		})

	tab := dialTab(t, server.url, playerID)
	waitForRedisSubscriberCount(t, server.wsClient, playerID, 1)

	tab.close()

	select {
	case call := <-disconnected:
		require.NoError(t, call.ctxErr, "disconnect cleanup ran with a cancelled context")
		assert.True(t, call.hasDeadline, "disconnect cleanup context should carry a timeout")
	case <-time.After(5 * time.Second):
		t.Fatal("disconnect cleanup did not run when the player's only connection closed")
	}
}

// INFO: Removing a ghost seat must publish the updated lobby to the remaining players.
func TestIntegrationWebsocketDisconnectBroadcastsUpdatedLobby(t *testing.T) {
	t.Parallel()

	playerID := uuid.Must(uuid.NewV7())
	remainingID := uuid.Must(uuid.NewV7())
	server := newWebsocketTestServer(t)

	server.lobby.On("HandlePlayerDisconnect", mock.Anything, playerID).
		Return(service.Lobby{
			Code: "ROOM1",
			Players: []service.LobbyPlayer{
				{ID: remainingID, Nickname: "Remaining"},
			},
		}, nil)
	server.player.On("GetPlayersByIDs", mock.Anything, mock.Anything).
		Return([]db.Player{}, nil)

	remainingSub := server.wsClient.Redis.Subscribe(t.Context(), remainingID.String())
	t.Cleanup(func() { _ = remainingSub.Close() })
	_, err := remainingSub.Receive(t.Context())
	require.NoError(t, err)

	tab := dialTab(t, server.url, playerID.String())
	waitForRedisSubscriberCount(t, server.wsClient, playerID.String(), 1)

	tab.close()

	select {
	case msg := <-remainingSub.Channel():
		assert.Contains(t, string(msg.Payload), "Remaining")
	case <-time.After(5 * time.Second):
		t.Fatal("remaining player did not receive the lobby update after disconnect cleanup")
	}
}

type websocketTestServer struct {
	url      string
	wsClient *pubsub.Client
	lobby    *wsMocks.MockLobbyServicer
	player   *wsMocks.MockPlayerServicer
	round    *wsMocks.MockRoundServicer
	logs     *syncBuffer
}

func newWebsocketTestServer(t *testing.T) *websocketTestServer {
	t.Helper()

	redisClient, err := pubsub.NewRedisClient(banterbustest.RedisAddress(), 1)
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = redisClient.Redis.Close()
	})

	lobbyMock := wsMocks.NewMockLobbyServicer(t)

	playerMock := wsMocks.NewMockPlayerServicer(t)
	playerMock.On("UpdateLocale", mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()

	roundMock := wsMocks.NewMockRoundServicer(t)
	roundMock.On("PauseGame", mock.Anything, mock.Anything).
		Return(service.PauseStatus{}, service.ErrNotHost).
		Maybe()

	cfg := config.Config{
		App:     config.App{DefaultLocale: "en-GB"},
		Timings: config.Timings{},
		Scoring: config.Scoring{},
	}
	// INFO: Subscribe needs locales loaded, otherwise ctxi18n.WithLocale returns a nil context.
	require.NoError(t, internal.LoadLocales(cfg.App.DefaultLocale))
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	subscriber := websockets.NewSubscriber(
		lobbyMock,
		playerMock,
		roundMock,
		logger,
		&redisClient,
		cfg,
		templ.NopComponent,
		t.Context(),
	)

	logs := &syncBuffer{}
	serverLog := log.New(logs, "", 0)
	// INFO: net/http logs handler panics to ErrorLog, where the test asserts on them.
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := subscriber.Subscribe(r, w); err != nil {
			serverLog.Printf("websocket subscribe returned: %v", err)
		}
	}))
	server.Config.ErrorLog = serverLog
	server.Start()

	t.Cleanup(server.Close)

	return &websocketTestServer{
		url:      server.URL,
		wsClient: &redisClient,
		lobby:    lobbyMock,
		player:   playerMock,
		round:    roundMock,
		logs:     logs,
	}
}

func waitForRedisSubscriberCount(t *testing.T, client *pubsub.Client, playerID string, want int64) {
	t.Helper()

	require.Eventually(t, func() bool {
		counts, err := client.Redis.PubSubNumSub(context.Background(), playerID).Result()
		if err != nil {
			return false
		}

		return counts[playerID] == want
	}, 5*time.Second, 20*time.Millisecond,
		"timed out waiting for %d redis subscribers on %s", want, playerID)
}

type wsTab struct {
	t    *testing.T
	conn net.Conn
	msgs chan []byte
}

// INFO: Safe to read while the server goroutine writes httptest's ErrorLog.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

func dialTab(t *testing.T, serverURL, playerID string) *wsTab {
	t.Helper()

	header := http.Header{"Cookie": []string{"player_id=" + playerID}}
	dialer := ws.Dialer{Header: ws.HandshakeHeaderHTTP(header)}

	conn, _, _, err := dialer.Dial(t.Context(), "ws://"+strings.TrimPrefix(serverURL, "http://"))
	require.NoError(t, err)

	tab := &wsTab{t: t, conn: conn, msgs: make(chan []byte, 64)}
	t.Cleanup(tab.close)

	go tab.readLoop()

	return tab
}

func (tab *wsTab) readLoop() {
	for {
		data, err := wsutil.ReadServerText(tab.conn)
		if err != nil {
			return
		}

		select {
		case tab.msgs <- data:
		default:
		}
	}
}

func (tab *wsTab) nextMessage(timeout time.Duration) ([]byte, bool) {
	select {
	case data := <-tab.msgs:
		return data, true
	case <-time.After(timeout):
		return nil, false
	}
}

func (tab *wsTab) send(payload string) {
	require.NoError(tab.t, wsutil.WriteClientText(tab.conn, []byte(payload)))
}

func (tab *wsTab) close() {
	_ = tab.conn.Close()
}
