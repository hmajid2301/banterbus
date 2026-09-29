package statemachine_test

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/invopop/ctxi18n"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/hmajid2301/banterbus/internal"
	"gitlab.com/hmajid2301/banterbus/internal/banterbustest"
	"gitlab.com/hmajid2301/banterbus/internal/recovery"
	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/service/randomizer"
	"gitlab.com/hmajid2301/banterbus/internal/statemachine"
	"gitlab.com/hmajid2301/banterbus/internal/store/db"
)

type noopClientUpdater struct{}

func (n *noopClientUpdater) UpdateClientsAboutQuestion(ctx context.Context, questionState service.QuestionState, showModal bool) error {
	return nil
}

func (n *noopClientUpdater) UpdateClientsAboutVoting(ctx context.Context, votingState service.VotingState) error {
	return nil
}

func (n *noopClientUpdater) UpdateClientsAboutReveal(ctx context.Context, revealState service.RevealRoleState) error {
	return nil
}

func (n *noopClientUpdater) UpdateClientsAboutScore(ctx context.Context, scoringState service.ScoreState) error {
	return nil
}

func (n *noopClientUpdater) UpdateClientsAboutWinner(ctx context.Context, winnerState service.WinnerState) error {
	return nil
}

type noopTransitioner struct{}

func (n *noopTransitioner) StartStateMachine(ctx context.Context, gameStateID uuid.UUID, state statemachine.State) {
}

type recoveryTransitioner struct {
	deps *statemachine.StateDependencies
}

func (r *recoveryTransitioner) NewStateDependencies() (*statemachine.StateDependencies, error) {
	return r.deps, nil
}

func (r *recoveryTransitioner) StartStateMachine(ctx context.Context, gameStateID uuid.UUID, state statemachine.State) {
	go func() {
		if err := state.Start(ctx); err != nil {
			slog.Default().ErrorContext(ctx, "state machine failed in test", slog.Any("error", err))
		}
	}()
}

type noopPublisher struct{}

func (n *noopPublisher) Publish(ctx context.Context, playerID uuid.UUID, message []byte) error {
	return nil
}

type roundServiceAdapter struct {
	*service.RoundService
}

type testServices struct {
	roundService  *service.RoundService
	lobbyService  *service.LobbyService
	playerService *service.PlayerService
	storer        *db.DB
	pool          *pgxpool.Pool
}

func setupIntegrationTest(t *testing.T) (*testServices, *statemachine.StateDependencies, func()) {
	t.Helper()

	pool := banterbustest.NewDB(t)
	cleanup := func() {
		pool.Close()
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	baseDelay := time.Millisecond * 100
	storer := db.NewDB(pool, 3, baseDelay)
	rand := randomizer.NewUserRandomizer()

	roundService := service.NewRoundService(storer, rand, "en-GB")
	lobbyService := service.NewLobbyService(storer, rand, "en-GB")
	playerService := service.NewPlayerService(storer, rand)

	services := &testServices{
		roundService:  roundService,
		lobbyService:  lobbyService,
		playerService: playerService,
		storer:        storer,
		pool:          pool,
	}

	timings := statemachine.Timings{
		ShowQuestionScreenFor: 50 * time.Millisecond,
		ShowVotingScreenFor:   50 * time.Millisecond,
		ShowRevealScreenFor:   50 * time.Millisecond,
		ShowScoreScreenFor:    50 * time.Millisecond,
		ShowWinnerScreenFor:   50 * time.Millisecond,
	}

	scoring := service.Scoring{
		GuessedFibber:      100,
		FibberEvadeCapture: 50,
	}

	deps := &statemachine.StateDependencies{
		RoundService:  &roundServiceAdapter{roundService},
		ClientUpdater: &noopClientUpdater{},
		Transitioner:  &noopTransitioner{},
		Logger:        logger,
		Timings:       timings,
		Scoring:       scoring,
	}

	return services, deps, cleanup
}

func createTestLobby(t *testing.T, ctx context.Context, services *testServices) (string, uuid.UUID, uuid.UUID) {
	t.Helper()

	hostID := uuid.Must(uuid.NewV4())
	otherID := uuid.Must(uuid.NewV4())

	internal.InitializeLocales()
	ctx, err := ctxi18n.WithLocale(ctx, "en-GB")
	require.NoError(t, err)

	newPlayer := service.NewHostPlayer{
		ID:       hostID,
		Nickname: "Host Player",
	}
	lobby, err := services.lobbyService.Create(ctx, "fibbing_it", newPlayer)
	require.NoError(t, err)

	_, err = services.lobbyService.Join(ctx, lobby.Lobby.Code, otherID, "Other Player")
	require.NoError(t, err)

	_, err = services.playerService.TogglePlayerIsReady(ctx, hostID)
	require.NoError(t, err)

	_, err = services.playerService.TogglePlayerIsReady(ctx, otherID)
	require.NoError(t, err)

	return lobby.Lobby.Code, hostID, otherID
}

func createTestGame(t *testing.T, ctx context.Context, services *testServices) (uuid.UUID, uuid.UUID, uuid.UUID) {
	t.Helper()

	return createTestGameWithDeadline(t, ctx, services, time.Now().UTC().Add(10*time.Second))
}

func createTestGameWithDeadline(
	t *testing.T,
	ctx context.Context,
	services *testServices,
	deadline time.Time,
) (uuid.UUID, uuid.UUID, uuid.UUID) {
	t.Helper()

	code, hostID, otherID := createTestLobby(t, ctx, services)

	questionState, err := services.lobbyService.Start(ctx, code, hostID, deadline)
	require.NoError(t, err)

	return questionState.GameStateID, hostID, otherID
}

func TestIntegrationStateMachine(t *testing.T) {
	t.Parallel()

	t.Run("question transitions to voting after timeout", func(t *testing.T) {
		t.Parallel()

		services, deps, cleanup := setupIntegrationTest(t)
		defer cleanup()

		ctx := context.Background()
		gameStateID, _, _ := createTestGame(t, ctx, services)

		questionState, err := statemachine.NewQuestionState(gameStateID, false, deps)
		require.NoError(t, err)

		err = questionState.Start(ctx)
		require.NoError(t, err)
	})

	t.Run("voting transitions to reveal after timeout", func(t *testing.T) {
		t.Parallel()

		services, deps, cleanup := setupIntegrationTest(t)
		defer cleanup()

		ctx := context.Background()
		gameStateID, hostID, otherID := createTestGame(t, ctx, services)

		err := services.roundService.SubmitAnswer(ctx, hostID, "Answer 1", time.Now())
		require.NoError(t, err)
		err = services.roundService.SubmitAnswer(ctx, otherID, "Answer 2", time.Now())
		require.NoError(t, err)

		votingState, err := statemachine.NewVotingState(gameStateID, deps)
		require.NoError(t, err)

		err = votingState.Start(ctx)
		require.NoError(t, err)
	})

	t.Run("reveal transitions to question when not final round", func(t *testing.T) {
		t.Parallel()

		services, deps, cleanup := setupIntegrationTest(t)
		defer cleanup()

		ctx := context.Background()
		gameStateID, hostID, otherID := createTestGame(t, ctx, services)

		err := services.roundService.SubmitAnswer(ctx, hostID, "Answer 1", time.Now())
		require.NoError(t, err)
		err = services.roundService.SubmitAnswer(ctx, otherID, "Answer 2", time.Now())
		require.NoError(t, err)

		_, err = services.roundService.UpdateStateToVoting(ctx, gameStateID, time.Now().Add(10*time.Second))
		require.NoError(t, err)

		revealState, err := statemachine.NewRevealState(gameStateID, deps)
		require.NoError(t, err)

		err = revealState.Start(ctx)
		assert.NoError(t, err)
	})

	t.Run("scoring transitions to question", func(t *testing.T) {
		t.Parallel()

		services, deps, cleanup := setupIntegrationTest(t)
		defer cleanup()

		ctx := context.Background()
		gameStateID, hostID, otherID := createTestGame(t, ctx, services)

		err := services.roundService.SubmitAnswer(ctx, hostID, "Answer 1", time.Now())
		require.NoError(t, err)
		err = services.roundService.SubmitAnswer(ctx, otherID, "Answer 2", time.Now())
		require.NoError(t, err)

		votingState, err := services.roundService.UpdateStateToVoting(ctx, gameStateID, time.Now().Add(10*time.Second))
		require.NoError(t, err)

		_, err = services.roundService.SubmitVote(ctx, votingState.Players[0].ID, votingState.Players[1].Nickname, time.Now())
		require.NoError(t, err)

		_, err = services.roundService.UpdateStateToReveal(ctx, gameStateID, time.Now().Add(10*time.Second))
		require.NoError(t, err)

		scoringState, err := statemachine.NewScoringState(gameStateID, deps)
		require.NoError(t, err)

		err = scoringState.Start(ctx)
		assert.NoError(t, err)
	})

	t.Run("context cancellation stops state machine", func(t *testing.T) {
		t.Parallel()

		services, deps, cleanup := setupIntegrationTest(t)
		defer cleanup()

		ctx, cancel := context.WithCancel(context.Background())
		gameStateID, _, _ := createTestGame(t, context.Background(), services)

		questionState, err := statemachine.NewQuestionState(gameStateID, false, deps)
		require.NoError(t, err)

		cancel()

		err = questionState.Start(ctx)
		assert.Error(t, err)
		assert.ErrorIs(t, err, context.Canceled)
	})

	t.Run("winner state finishes game", func(t *testing.T) {
		t.Parallel()

		services, deps, cleanup := setupIntegrationTest(t)
		defer cleanup()

		ctx := context.Background()
		gameStateID, hostID, otherID := createTestGame(t, ctx, services)

		err := services.roundService.SubmitAnswer(ctx, hostID, "Answer 1", time.Now())
		require.NoError(t, err)
		err = services.roundService.SubmitAnswer(ctx, otherID, "Answer 2", time.Now())
		require.NoError(t, err)

		votingState, err := services.roundService.UpdateStateToVoting(ctx, gameStateID, time.Now().Add(10*time.Second))
		require.NoError(t, err)

		_, err = services.roundService.SubmitVote(ctx, votingState.Players[0].ID, votingState.Players[1].Nickname, time.Now())
		require.NoError(t, err)

		_, err = services.roundService.UpdateStateToReveal(ctx, gameStateID, time.Now().Add(10*time.Second))
		require.NoError(t, err)

		winnerState, err := statemachine.NewWinnerState(gameStateID, deps)
		require.NoError(t, err)

		err = winnerState.Start(ctx)
		assert.NoError(t, err)

		room, err := services.storer.GetRoomByPlayerID(ctx, hostID)
		require.NoError(t, err)
		assert.Equal(t, db.Finished.String(), room.RoomState)
	})

	t.Run("recovery finishes a room stuck in winner state", func(t *testing.T) {
		t.Parallel()

		services, deps, cleanup := setupIntegrationTest(t)
		defer cleanup()

		ctx := context.Background()
		gameStateID, hostID, otherID := createTestGame(t, ctx, services)

		err := services.roundService.SubmitAnswer(ctx, hostID, "Answer 1", time.Now())
		require.NoError(t, err)
		err = services.roundService.SubmitAnswer(ctx, otherID, "Answer 2", time.Now())
		require.NoError(t, err)

		votingState, err := services.roundService.UpdateStateToVoting(ctx, gameStateID, time.Now().Add(10*time.Second))
		require.NoError(t, err)

		_, err = services.roundService.SubmitVote(ctx, votingState.Players[0].ID, votingState.Players[1].Nickname, time.Now())
		require.NoError(t, err)

		_, err = services.roundService.UpdateStateToReveal(ctx, gameStateID, time.Now().Add(10*time.Second))
		require.NoError(t, err)

		// Stuck room: winner state with an expired deadline, as left behind by a crash.
		_, err = services.roundService.UpdateStateToWinner(ctx, gameStateID, time.Now().Add(-time.Hour))
		require.NoError(t, err)

		transitioner := &recoveryTransitioner{deps: deps}
		manager := recovery.NewManager(services.storer, transitioner, &noopPublisher{}, services.roundService, deps.Logger)

		require.NoError(t, manager.RecoverActiveGames(ctx))

		require.Eventually(t, func() bool {
			room, err := services.storer.GetRoomByPlayerID(ctx, hostID)
			return err == nil && room.RoomState == db.Finished.String()
		}, 5*time.Second, 50*time.Millisecond)
	})

	t.Run("GetActiveGames skips paused games", func(t *testing.T) {
		t.Parallel()

		services, _, cleanup := setupIntegrationTest(t)
		defer cleanup()

		ctx := context.Background()
		gameStateID, hostID, _ := createTestGame(t, ctx, services)

		activeBefore, err := services.storer.GetActiveGames(ctx)
		require.NoError(t, err)
		require.Len(t, activeBefore, 1)

		_, err = services.roundService.PauseGame(ctx, hostID)
		require.NoError(t, err)

		activeAfter, err := services.storer.GetActiveGames(ctx)
		require.NoError(t, err)
		assert.Empty(t, activeAfter, "paused game %s must not be returned by GetActiveGames", gameStateID)
	})

	t.Run("recovery sweeper skips paused games and resume still works", func(t *testing.T) {
		t.Parallel()

		services, deps, cleanup := setupIntegrationTest(t)
		defer cleanup()

		ctx := context.Background()
		// Start with a deadline that expires while the game is paused: PauseGame does
		// not extend submit_deadline, so the sweeper would see a stale deadline.
		gameStateID, hostID, _ := createTestGameWithDeadline(t, ctx, services, time.Now().UTC().Add(200*time.Millisecond))

		_, err := services.roundService.PauseGame(ctx, hostID)
		require.NoError(t, err)

		time.Sleep(500 * time.Millisecond)

		transitioner := &recoveryTransitioner{deps: deps}
		manager := recovery.NewManager(services.storer, transitioner, &noopPublisher{}, services.roundService, deps.Logger)

		require.NoError(t, manager.RecoverExpiredActiveGames(ctx))

		gameState, err := services.storer.GetGameState(ctx, gameStateID)
		require.NoError(t, err)
		assert.Equal(t, db.FibbingITQuestion.String(), gameState.State, "paused game must not be advanced by the sweeper")
		assert.True(t, gameState.PausedAt.Valid, "paused game must stay paused")

		pausedDeadline := gameState.SubmitDeadline.Time

		resumeStatus, err := services.roundService.ResumeGame(ctx, hostID)
		require.NoError(t, err)
		assert.False(t, resumeStatus.IsPaused)
		assert.True(t,
			resumeStatus.SubmitDeadline.After(pausedDeadline),
			"resume must extend submit_deadline or the restarted state machine has no time left",
		)
	})

	t.Run("pause reaper force-resumes an abandoned pause and restarts the game", func(t *testing.T) {
		t.Parallel()

		services, deps, cleanup := setupIntegrationTest(t)
		defer cleanup()

		ctx := context.Background()
		gameStateID, hostID, _ := createTestGame(t, ctx, services)

		_, err := services.roundService.PauseGame(ctx, hostID)
		require.NoError(t, err)

		// The host closes their laptop: pause_deadline elapses while paused_at is still set.
		_, err = services.pool.Exec(
			ctx,
			"UPDATE game_state SET pause_deadline = CURRENT_TIMESTAMP - INTERVAL '1 second' WHERE id = $1",
			gameStateID,
		)
		require.NoError(t, err)

		transitioner := &recoveryTransitioner{deps: deps}
		// The recovered state machine must be able to chain into the next one, so the
		// shared deps have to use a transitioner that actually starts state machines.
		deps.Transitioner = transitioner
		manager := recovery.NewManager(services.storer, transitioner, &noopPublisher{}, services.roundService, deps.Logger)

		require.NoError(t, manager.ReapExpiredPauses(ctx))

		reapedState, err := services.storer.GetGameState(ctx, gameStateID)
		require.NoError(t, err)
		assert.False(t, reapedState.PausedAt.Valid, "the reaper must clear paused_at")

		// The point of the reaper is not just clearing the flag: the game must have a
		// running state machine again. With the fast test timings it drives the whole
		// game to its end instead of leaving the room stuck in Playing forever.
		require.Eventually(t, func() bool {
			room, err := services.storer.GetRoomByPlayerID(ctx, hostID)
			return err == nil && room.RoomState == db.Finished.String()
		}, 10*time.Second, 25*time.Millisecond, "reaped game must keep advancing, not stay stuck in Playing")
	})
}
