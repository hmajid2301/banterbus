package websockets_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gobwas/ws"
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
	httpTransport "gitlab.com/hmajid2301/banterbus/internal/transport/http"
	"gitlab.com/hmajid2301/banterbus/internal/transport/websockets"
	wsMocks "gitlab.com/hmajid2301/banterbus/internal/transport/websockets/mocks"
)

// INFO: A winner who plays again must not be reattached to the finished room.
func TestIntegrationPlayAgainBreaksFinishedRoomLoop(t *testing.T) {
	t.Parallel()

	finishedPlayerID := uuid.Must(uuid.NewV7())
	server := newPlayAgainTestServer(t)

	server.lobby.On("GetRoomState", mock.Anything, finishedPlayerID).
		Return(db.Finished, nil).Once()
	server.round.On("GetGameState", mock.Anything, finishedPlayerID).
		Return(db.FibbingItWinner, nil).Once()
	server.round.On("GetWinnerState", mock.Anything, finishedPlayerID).
		Return(service.WinnerState{
			Players: []service.PlayerWithScoring{
				{ID: finishedPlayerID, Nickname: "FinishedWinner", Score: 12},
			},
		}, nil).Once()

	t.Run("reloading a finished room reconnects to the winner screen", func(t *testing.T) {
		tab, responseHeader := dialWithCookie(t, server.url, "player_id="+finishedPlayerID.String())
		require.Nil(t, findResponseCookie(responseHeader, "player_id"),
			"a known identity must not be replaced")

		message, ok := tab.nextMessage(3 * time.Second)
		require.True(t, ok, "finished room did not render the winner screen")
		assert.Contains(t, string(message), "FinishedWinner")
		assert.Contains(t, string(message), `action="/play-again"`)
		assert.NotContains(t, string(message), "document.cookie",
			"play again must clear the cookie server-side, not with JavaScript")
	})

	t.Run("playing again clears the identity so the next connection starts fresh", func(t *testing.T) {
		setCookie := playAgain(t, server.url, finishedPlayerID)
		assert.Contains(t, setCookie, "player_id=;")
		assert.Contains(t, setCookie, "Max-Age=0")

		tab, responseHeader := dialWithCookie(t, server.url, "")
		fresh := findResponseCookie(responseHeader, "player_id")
		require.NotNil(t, fresh, "a fresh connection must be issued a new identity")
		assert.NotEqual(t, finishedPlayerID.String(), fresh.Value)

		message, ok := tab.nextMessage(1 * time.Second)
		assert.False(t, ok, "fresh connection must not replay the finished room, got: %s", string(message))
	})
}

type playAgainTestServer struct {
	url   string
	lobby *wsMocks.MockLobbyServicer
	round *wsMocks.MockRoundServicer
}

func newPlayAgainTestServer(t *testing.T) *playAgainTestServer {
	t.Helper()

	redisClient, err := pubsub.NewRedisClient(banterbustest.RedisAddress(), 1)
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = redisClient.Redis.Close()
	})

	lobbyMock := wsMocks.NewMockLobbyServicer(t)
	playerMock := wsMocks.NewMockPlayerServicer(t)
	roundMock := wsMocks.NewMockRoundServicer(t)

	playerMock.On("UpdateLocale", mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	playerMock.On("GetPlayerByID", mock.Anything, mock.Anything).Return(db.Player{}, assert.AnError).Maybe()
	lobbyMock.On("HandlePlayerDisconnect", mock.Anything, mock.Anything).Return(nil).Maybe()

	cfg := config.Config{
		App: config.App{DefaultLocale: "en-GB", AutoReconnect: true},
	}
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

	server := httpTransport.NewServer(
		subscriber,
		logger,
		http.Dir("../../../static"),
		nil,
		nil,
		nil,
		httpTransport.ServerConfig{
			Host:          "localhost",
			Port:          0,
			Environment:   "test",
			DefaultLocale: "en-GB",
			AuthDisabled:  true,
		},
	)

	httpServer := httptest.NewServer(server.Server.Handler)
	t.Cleanup(httpServer.Close)

	return &playAgainTestServer{
		url:   httpServer.URL,
		lobby: lobbyMock,
		round: roundMock,
	}
}

func dialWithCookie(t *testing.T, serverURL, cookie string) (*wsTab, http.Header) {
	t.Helper()

	header := http.Header{}
	if cookie != "" {
		header.Set("Cookie", cookie)
	}

	responseHeader := http.Header{}
	dialer := ws.Dialer{
		Header: ws.HandshakeHeaderHTTP(header),
		OnHeader: func(key, value []byte) error {
			responseHeader.Add(string(key), string(value))
			return nil
		},
	}

	conn, _, _, err := dialer.Dial(t.Context(), "ws://"+strings.TrimPrefix(serverURL, "http://")+"/ws")
	require.NoError(t, err)

	tab := &wsTab{t: t, conn: conn, msgs: make(chan []byte, 64)}
	t.Cleanup(tab.close)
	go tab.readLoop()

	return tab, responseHeader
}

func findResponseCookie(header http.Header, name string) *http.Cookie {
	response := http.Response{Header: header}
	for _, cookie := range response.Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}

	return nil
}

func playAgain(t *testing.T, serverURL string, playerID uuid.UUID) string {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, serverURL+"/play-again", nil)
	require.NoError(t, err)
	req.AddCookie(&http.Cookie{Name: "player_id", Value: playerID.String()})

	client := &http.Client{
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusSeeOther, resp.StatusCode)
	assert.Equal(t, "/", resp.Header.Get("Location"))

	for _, header := range resp.Header.Values("Set-Cookie") {
		if strings.HasPrefix(header, "player_id=") {
			return header
		}
	}

	require.FailNow(t, "play again did not clear the player_id cookie")
	return ""
}
