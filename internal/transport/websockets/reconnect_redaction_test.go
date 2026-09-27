package websockets

import (
	"context"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/invopop/ctxi18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/hmajid2301/banterbus/internal"
	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/store/db"
)

type stubPlayerServicer struct {
	PlayerServicer

	err error
}

func (s stubPlayerServicer) GetPlayerByID(context.Context, uuid.UUID) (db.Player, error) {
	return db.Player{}, s.err
}

type stubLobbyServicer struct {
	LobbyServicer

	roomState db.RoomState
}

func (s stubLobbyServicer) GetRoomState(context.Context, uuid.UUID) (db.RoomState, error) {
	return s.roomState, nil
}

func TestReconnectLogDoesNotLeakRenderedUserContent(t *testing.T) {
	t.Parallel()

	internal.InitializeLocales()
	ctx, err := ctxi18n.WithLocale(t.Context(), "en-GB")
	require.NoError(t, err)

	const secretAnswer = "secret-answer-9f3c2b"
	const secretNickname = "secret-nickname-7a1b"
	playerID := uuid.Must(uuid.NewV4())

	roundService := &stubRoundServicer{
		gameState: db.FibbingItVoting,
		votingState: service.VotingState{
			Players: []service.PlayerWithVoting{
				{ID: playerID, Nickname: secretNickname, Answer: secretAnswer},
			},
		},
	}

	sub, logs := newCaptureSubscriber(roundService, &captureWebsocketer{})
	sub.config.App.DefaultLocale = "en-GB"
	sub.playerService = stubPlayerServicer{err: service.ErrPlayerNotFound}
	sub.lobbyService = stubLobbyServicer{roomState: db.Playing}

	_, err = sub.Reconnect(ctx, playerID)
	require.NoError(t, err)

	assert.NotContains(t, logs.String(), "preview", "rendered reconnect payload must not be logged")
	assert.NotContains(t, logs.String(), secretAnswer, "rendered answer leaked into reconnect logs")
	assert.NotContains(t, logs.String(), secretNickname, "rendered nickname leaked into reconnect logs")
	assert.Contains(t, logs.String(), "buffer_size", "buffer size must remain for debugging")
}
