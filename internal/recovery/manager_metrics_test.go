package recovery

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	mockRecovery "gitlab.com/hmajid2301/banterbus/internal/recovery/mocks"
	"gitlab.com/hmajid2301/banterbus/internal/statemachine"
	"gitlab.com/hmajid2301/banterbus/internal/store/db"
)

type fakeMetricsRecorder struct {
	mu        sync.Mutex
	recovered []float64
	failed    []float64
}

func (f *fakeMetricsRecorder) RecordGamesRecovered(_ context.Context, count float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recovered = append(f.recovered, count)
	return nil
}

func (f *fakeMetricsRecorder) RecordGamesRecoveryFailed(_ context.Context, count float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failed = append(f.failed, count)
	return nil
}

func (f *fakeMetricsRecorder) snapshot() (recovered []float64, failed []float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]float64(nil), f.recovered...), append([]float64(nil), f.failed...)
}

func testGames(count int) []db.GetActiveGamesRow {
	games := make([]db.GetActiveGamesRow, 0, count)
	for range count {
		games = append(games, db.GetActiveGamesRow{
			GameStateID:    uuid.Must(uuid.NewV7()),
			RoomID:         uuid.Must(uuid.NewV7()),
			RoomCode:       "ABCD",
			State:          db.FibbingITQuestion.String(),
			SubmitDeadline: pgtype.Timestamp{Time: time.Now().Add(10 * time.Minute)},
		})
	}
	return games
}

func testDeps() *statemachine.StateDependencies {
	return &statemachine.StateDependencies{
		Timings: statemachine.Timings{
			ShowQuestionScreenFor: 60 * time.Second,
			ShowVotingScreenFor:   30 * time.Second,
			ShowRevealScreenFor:   15 * time.Second,
			ShowScoreScreenFor:    20 * time.Second,
			ShowWinnerScreenFor:   30 * time.Second,
		},
	}
}

func newTestManager(
	t *testing.T,
	mockStore *mockRecovery.MockRecoveryStore,
	mockTransitioner *mockRecovery.MockStateTransitioner,
) (*Manager, *fakeMetricsRecorder) {
	t.Helper()
	manager := NewManager(
		mockStore,
		mockTransitioner,
		mockRecovery.NewMockMessagePublisher(t),
		mockRecovery.NewMockRoundServicer(t),
		slog.Default(),
	)
	recorder := &fakeMetricsRecorder{}
	manager.metrics = recorder
	return manager, recorder
}

func TestRecoverActiveGamesMetrics(t *testing.T) {
	t.Run("records metrics only after all recovery goroutines finish", func(t *testing.T) {
		ctx := context.Background()
		mockStore := mockRecovery.NewMockRecoveryStore(t)
		mockTransitioner := mockRecovery.NewMockStateTransitioner(t)
		manager, recorder := newTestManager(t, mockStore, mockTransitioner)

		games := testGames(1)
		deps := testDeps()
		started := make(chan struct{})
		release := make(chan struct{})

		mockStore.EXPECT().GetActiveGames(ctx).Return(games, nil)
		mockStore.EXPECT().TryAcquireGameLock(ctx, games[0].GameStateID.String()).Return(true, nil)
		mockTransitioner.EXPECT().NewStateDependencies().Return(deps, nil)
		mockStore.EXPECT().GetAllPlayersInRoom(ctx, games[0].RoomID).Return([]db.GetAllPlayersInRoomRow{}, nil)
		mockTransitioner.EXPECT().
			StartStateMachine(ctx, games[0].GameStateID, mock.AnythingOfType("*statemachine.QuestionState")).
			Run(func(context.Context, uuid.UUID, statemachine.State) {
				close(started)
				<-release
			})
		mockStore.EXPECT().ReleaseGameLock(ctx, games[0].GameStateID.String()).Return(nil)

		done := make(chan error, 1)
		go func() {
			done <- manager.RecoverActiveGames(ctx)
		}()

		<-started

		select {
		case <-done:
			t.Fatal("RecoverActiveGames returned before recovery goroutines finished")
		case <-time.After(50 * time.Millisecond):
		}

		recovered, failed := recorder.snapshot()
		assert.Empty(t, recovered, "metrics recorded before recovery goroutines finished")
		assert.Empty(t, failed)

		close(release)
		require.NoError(t, <-done)

		recovered, failed = recorder.snapshot()
		assert.Equal(t, []float64{1}, recovered)
		assert.Equal(t, []float64{0}, failed)
	})

	t.Run("records each pass delta without re-adding cumulative totals", func(t *testing.T) {
		ctx := context.Background()
		mockStore := mockRecovery.NewMockRecoveryStore(t)
		mockTransitioner := mockRecovery.NewMockStateTransitioner(t)
		manager, recorder := newTestManager(t, mockStore, mockTransitioner)

		games := testGames(2)
		deps := testDeps()

		mockStore.EXPECT().GetActiveGames(ctx).Return(games[:1], nil).Once()
		mockStore.EXPECT().GetActiveGames(ctx).Return(games[1:], nil).Once()

		for _, game := range games {
			mockStore.EXPECT().TryAcquireGameLock(ctx, game.GameStateID.String()).Return(true, nil)
			mockTransitioner.EXPECT().NewStateDependencies().Return(deps, nil)
			mockStore.EXPECT().GetAllPlayersInRoom(ctx, game.RoomID).Return([]db.GetAllPlayersInRoomRow{}, nil)
			mockTransitioner.EXPECT().
				StartStateMachine(ctx, game.GameStateID, mock.AnythingOfType("*statemachine.QuestionState")).
				Run(func(context.Context, uuid.UUID, statemachine.State) {
					time.Sleep(30 * time.Millisecond)
				})
			mockStore.EXPECT().ReleaseGameLock(ctx, game.GameStateID.String()).Return(nil)
		}

		require.NoError(t, manager.RecoverActiveGames(ctx))
		require.NoError(t, manager.RecoverActiveGames(ctx))

		recovered, failed := recorder.snapshot()
		assert.Equal(t, []float64{1, 1}, recovered)
		assert.Equal(t, []float64{0, 0}, failed)

		var total float64
		for _, delta := range recovered {
			total += delta
		}
		assert.Equal(t, float64(len(games)), total, "cumulative totals were re-added across passes")
	})

	t.Run("records failed deltas without re-adding cumulative totals", func(t *testing.T) {
		ctx := context.Background()
		mockStore := mockRecovery.NewMockRecoveryStore(t)
		mockTransitioner := mockRecovery.NewMockStateTransitioner(t)
		manager, recorder := newTestManager(t, mockStore, mockTransitioner)

		games := testGames(2)
		for i := range games {
			games[i].State = "unknown_state"
		}
		deps := testDeps()

		mockStore.EXPECT().GetActiveGames(ctx).Return(games[:1], nil).Once()
		mockStore.EXPECT().GetActiveGames(ctx).Return(games[1:], nil).Once()

		for _, game := range games {
			mockStore.EXPECT().TryAcquireGameLock(ctx, game.GameStateID.String()).Return(true, nil)
			mockTransitioner.EXPECT().NewStateDependencies().Return(deps, nil).Times(maxRetries)
			mockStore.EXPECT().ReleaseGameLock(ctx, game.GameStateID.String()).Return(nil).Times(maxRetries)
		}

		require.NoError(t, manager.RecoverActiveGames(ctx))
		require.NoError(t, manager.RecoverActiveGames(ctx))

		recovered, failed := recorder.snapshot()
		assert.Equal(t, []float64{0, 0}, recovered)
		assert.Equal(t, []float64{1, 1}, failed)

		var total float64
		for _, delta := range failed {
			total += delta
		}
		assert.Equal(t, float64(len(games)), total, "cumulative totals were re-added across passes")
	})
}
