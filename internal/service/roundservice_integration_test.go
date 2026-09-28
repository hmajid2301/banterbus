package service_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/service/randomizer"
	db "gitlab.com/hmajid2301/banterbus/internal/store/db"
)

func TestIntegrationRoundServiceSubmitAnswer(t *testing.T) {
	t.Parallel()

	t.Run("Should successfully submit answer", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := (time.Millisecond * 100)
		str := db.NewDB(pool, 3, baseDelay)
		randomizer := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		lobbyService := service.NewLobbyService(str, randomizer, "en-GB")
		playerService := service.NewPlayerService(str, randomizer)
		roundService := service.NewRoundService(str, randomizer, "en-GB")

		_, err = startGame(ctx, lobbyService, playerService)
		require.NoError(t, err)

		hostID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))

		pauseStatus, err := roundService.PauseGame(ctx, hostID)
		require.NoError(t, err)
		assert.True(t, pauseStatus.IsPaused)
		assert.NotNil(t, pauseStatus.PausedAt)
		assert.LessOrEqual(t, pauseStatus.PauseTimeRemainingMs, int32(300000))

		time.Sleep(500 * time.Millisecond)

		pauseStatus2, err := roundService.ResumeGame(ctx, hostID)
		require.NoError(t, err)
		assert.False(t, pauseStatus2.IsPaused)
		assert.Nil(t, pauseStatus2.PausedAt)
		assert.Less(t, pauseStatus2.PauseTimeRemainingMs, pauseStatus.PauseTimeRemainingMs)
	})

	t.Run("Should prevent non-host from pausing", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := (time.Millisecond * 100)
		str := db.NewDB(pool, 3, baseDelay)
		randomizer := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		lobbyService := service.NewLobbyService(str, randomizer, "en-GB")
		playerService := service.NewPlayerService(str, randomizer)
		roundService := service.NewRoundService(str, randomizer, "en-GB")

		_, err = startGame(ctx, lobbyService, playerService)
		require.NoError(t, err)

		nonHostID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d2"))

		_, err = roundService.PauseGame(ctx, nonHostID)
		assert.ErrorIs(t, err, service.ErrNotHost)
	})

	t.Run("Should prevent pausing when already paused", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := (time.Millisecond * 100)
		str := db.NewDB(pool, 3, baseDelay)
		randomizer := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		lobbyService := service.NewLobbyService(str, randomizer, "en-GB")
		playerService := service.NewPlayerService(str, randomizer)
		roundService := service.NewRoundService(str, randomizer, "en-GB")

		_, err = startGame(ctx, lobbyService, playerService)
		require.NoError(t, err)

		hostID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))

		_, err = roundService.PauseGame(ctx, hostID)
		require.NoError(t, err)

		_, err = roundService.PauseGame(ctx, hostID)
		assert.ErrorIs(t, err, service.ErrGameAlreadyPaused)
	})

	t.Run("Should prevent resuming when not paused", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := (time.Millisecond * 100)
		str := db.NewDB(pool, 3, baseDelay)
		randomizer := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		lobbyService := service.NewLobbyService(str, randomizer, "en-GB")
		playerService := service.NewPlayerService(str, randomizer)
		roundService := service.NewRoundService(str, randomizer, "en-GB")

		_, err = startGame(ctx, lobbyService, playerService)
		require.NoError(t, err)

		hostID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))

		_, err = roundService.ResumeGame(ctx, hostID)
		assert.ErrorIs(t, err, service.ErrGameNotPaused)
	})

	t.Run("Should correctly track pause time budget", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := (time.Millisecond * 100)
		str := db.NewDB(pool, 3, baseDelay)
		randomizer := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		lobbyService := service.NewLobbyService(str, randomizer, "en-GB")
		playerService := service.NewPlayerService(str, randomizer)
		roundService := service.NewRoundService(str, randomizer, "en-GB")

		_, err = startGame(ctx, lobbyService, playerService)
		require.NoError(t, err)

		hostID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))

		pauseStatus1, err := roundService.PauseGame(ctx, hostID)
		require.NoError(t, err)
		initialBudget := pauseStatus1.PauseTimeRemainingMs

		time.Sleep(500 * time.Millisecond)

		resumeStatus1, err := roundService.ResumeGame(ctx, hostID)
		require.NoError(t, err)
		budgetAfterFirstPause := resumeStatus1.PauseTimeRemainingMs

		assert.Less(t, budgetAfterFirstPause, initialBudget)

		pauseStatus2, err := roundService.PauseGame(ctx, hostID)
		require.NoError(t, err)
		assert.Equal(t, budgetAfterFirstPause, pauseStatus2.PauseTimeRemainingMs)
	})
}

// TestIntegrationPausedGameRejectsPlayerActions proves the paused_at gate on the
// player-action paths. Before it, a game paused before the deadline could still
// advance when players readied up: only GetActiveGames filtered paused games,
// so the all-ready fast path started the next state machine regardless.
func TestIntegrationPausedGameRejectsPlayerActions(t *testing.T) {
	t.Parallel()

	t.Run("Should reject answer and ready actions while paused", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := time.Millisecond * 100
		str := db.NewDB(pool, 3, baseDelay)
		rand := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		lobbyService := service.NewLobbyService(str, rand, "en-GB")
		playerService := service.NewPlayerService(str, rand)
		roundService := service.NewRoundService(str, rand, "en-GB")

		questionState, err := startGame(ctx, lobbyService, playerService)
		require.NoError(t, err)

		hostID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))
		otherID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d2"))

		_, err = roundService.PauseGame(ctx, hostID)
		require.NoError(t, err)

		err = roundService.SubmitAnswer(ctx, otherID, "Answer while paused", time.Now().UTC())
		assert.ErrorIs(t, err, service.ErrGamePaused)

		// Both players readying up is exactly what used to start the voting state
		// machine on a paused game; it must now be refused outright.
		_, err = roundService.ToggleAnswerIsReady(ctx, hostID, time.Now().UTC())
		assert.ErrorIs(t, err, service.ErrGamePaused)

		_, err = roundService.ToggleAnswerIsReady(ctx, otherID, time.Now().UTC())
		assert.ErrorIs(t, err, service.ErrGamePaused)

		gameState, err := str.GetGameState(ctx, questionState.GameStateID)
		require.NoError(t, err)
		assert.Equal(t, db.FibbingITQuestion.String(), gameState.State,
			"paused game must not advance on player actions")
		assert.True(t, gameState.PausedAt.Valid, "paused game must stay paused")

		var readyCount int
		err = pool.QueryRow(
			ctx,
			`SELECT COUNT(*)
			 FROM fibbing_it_answers fa
			 JOIN fibbing_it_rounds fir ON fir.id = fa.round_id
			 WHERE fir.game_state_id = $1 AND fa.is_ready = TRUE`,
			questionState.GameStateID,
		).Scan(&readyCount)
		require.NoError(t, err)
		assert.Zero(t, readyCount, "no ready flags may be written while paused")
	})

	t.Run("Should reject voting ready while paused", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := time.Millisecond * 100
		str := db.NewDB(pool, 3, baseDelay)
		rand := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		lobbyService := service.NewLobbyService(str, rand, "en-GB")
		playerService := service.NewPlayerService(str, rand)
		roundService := service.NewRoundService(str, rand, "en-GB")

		voting, err := votingState(ctx, lobbyService, playerService, roundService)
		require.NoError(t, err)

		hostID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))
		_, err = roundService.PauseGame(ctx, hostID)
		require.NoError(t, err)

		_, err = roundService.ToggleVotingIsReady(ctx, voting.Players[0].ID, time.Now().UTC())
		assert.ErrorIs(t, err, service.ErrGamePaused)

		gameState, err := str.GetGameState(ctx, voting.GameStateID)
		require.NoError(t, err)
		assert.Equal(t, db.FibbingItVoting.String(), gameState.State,
			"paused voting phase must not advance on player actions")
		assert.True(t, gameState.PausedAt.Valid, "paused game must stay paused")
	})
}

// TestIntegrationScoreSurvivingFibber drives scoring against a real database. It
// anchors the "the fibber got away and scored points" copy to the state and to
// the stored score, which a mocked store cannot prove.
func TestIntegrationScoreSurvivingFibber(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		castVotes bool
	}{
		{name: "no votes cast", castVotes: false},
		{name: "votes cast but the fibber is not caught", castVotes: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pool, teardown := setupSubtest(t)
			t.Cleanup(teardown)

			baseDelay := (time.Millisecond * 100)
			str := db.NewDB(pool, 3, baseDelay)
			randomizer := randomizer.NewUserRandomizer()

			ctx, err := getI18nCtx(t.Context())
			require.NoError(t, err)

			lobbyService := service.NewLobbyService(str, randomizer, "en-GB")
			playerService := service.NewPlayerService(str, randomizer)
			roundService := service.NewRoundService(str, randomizer, "en-GB")

			questionState, err := startGame(ctx, lobbyService, playerService)
			require.NoError(t, err)

			gameStateID := questionState.GameStateID

			// Scoring transitions out of the reveal phase, so put the game there.
			_, err = pool.Exec(
				ctx,
				"UPDATE game_state SET state = $1 WHERE id = $2",
				db.FibbingItReveal.String(),
				gameStateID,
			)
			require.NoError(t, err)

			var roundID uuid.UUID
			err = pool.QueryRow(
				ctx,
				"SELECT id FROM fibbing_it_rounds WHERE game_state_id = $1 ORDER BY created_at DESC LIMIT 1",
				gameStateID,
			).Scan(&roundID)
			require.NoError(t, err)

			var fibberID uuid.UUID
			err = pool.QueryRow(
				ctx,
				"SELECT player_id FROM fibbing_it_player_roles WHERE round_id = $1 AND player_role = $2",
				roundID,
				service.FibberRole,
			).Scan(&fibberID)
			require.NoError(t, err)

			var otherID uuid.UUID
			err = pool.QueryRow(
				ctx,
				`SELECT rp.player_id
				 FROM rooms_players rp
				 JOIN game_state gs ON gs.room_id = rp.room_id
				 WHERE gs.id = $1 AND rp.player_id != $2
				 LIMIT 1`,
				gameStateID,
				fibberID,
			).Scan(&otherID)
			require.NoError(t, err)

			if tc.castVotes {
				voteID, err := uuid.NewV4()
				require.NoError(t, err)
				_, err = pool.Exec(
					ctx,
					`INSERT INTO fibbing_it_votes (id, player_id, voted_for_player_id, round_id)
					 VALUES ($1, $2, $2, $3)`,
					voteID,
					otherID,
					roundID,
				)
				require.NoError(t, err)
			}

			scoring := service.Scoring{GuessedFibber: 100, FibberEvadeCapture: 150}
			scoreState, err := roundService.UpdateStateToScore(
				ctx,
				gameStateID,
				time.Now().UTC().Add(15*time.Second),
				scoring,
			)
			require.NoError(t, err)

			assert.False(t, scoreState.FibberCaught)

			scores := map[uuid.UUID]int{}
			for _, p := range scoreState.Players {
				scores[p.ID] = p.Score
			}
			assert.Equal(t, 150, scores[fibberID], "the surviving fibber must be awarded FibberEvadeCapture")
			assert.Equal(t, 0, scores[otherID])

			var storedFibberScore int
			err = pool.QueryRow(
				ctx,
				"SELECT score FROM fibbing_it_scores WHERE player_id = $1 AND round_id = $2",
				fibberID,
				roundID,
			).Scan(&storedFibberScore)
			require.NoError(t, err)
			assert.Equal(t, 150, storedFibberScore, "the award must be persisted")
		})
	}
}

// TestIntegrationSubmitAnswerRejectedOutsideQuestionPhase drives the real
// question -> voting transition and proves a late answer is rejected. Before the
// phase guard, GetLatestRoundByPlayerID exposed the voting deadline and the
// answer was upserted into the voting phase.
func TestIntegrationSubmitAnswerRejectedOutsideQuestionPhase(t *testing.T) {
	t.Parallel()

	pool, teardown := setupSubtest(t)
	t.Cleanup(teardown)

	baseDelay := (time.Millisecond * 100)
	str := db.NewDB(pool, 3, baseDelay)
	randomizer := randomizer.NewUserRandomizer()

	ctx, err := getI18nCtx(t.Context())
	require.NoError(t, err)

	lobbyService := service.NewLobbyService(str, randomizer, "en-GB")
	playerService := service.NewPlayerService(str, randomizer)
	roundService := service.NewRoundService(str, randomizer, "en-GB")

	questionState, err := startGame(ctx, lobbyService, playerService)
	require.NoError(t, err)

	_, err = roundService.UpdateStateToVoting(
		ctx,
		questionState.GameStateID,
		time.Now().UTC().Add(120*time.Second),
	)
	require.NoError(t, err)

	// The voting deadline is two minutes out, so the old round-alias deadline
	// check would have accepted this answer into the voting phase.
	err = roundService.SubmitAnswer(
		ctx,
		questionState.Players[0].ID,
		"Late answer",
		time.Now().UTC(),
	)
	assert.ErrorIs(t, err, service.ErrNotInQuestionState)

	var answerCount int
	err = pool.QueryRow(
		ctx,
		`SELECT COUNT(*)
		 FROM fibbing_it_answers fa
		 JOIN fibbing_it_rounds fir ON fir.id = fa.round_id
		 WHERE fir.game_state_id = $1`,
		questionState.GameStateID,
	).Scan(&answerCount)
	require.NoError(t, err)
	assert.Zero(t, answerCount, "the late answer must not be persisted")
}

// TestIntegrationSubmitVoteRejectedOutsideVotingPhase drives the real
// voting -> reveal transition and proves a late vote is rejected. Before the
// SQL-boundary guard a concurrent transition could still upsert the vote
// against the ended phase.
func TestIntegrationSubmitVoteRejectedOutsideVotingPhase(t *testing.T) {
	t.Parallel()

	pool, teardown := setupSubtest(t)
	t.Cleanup(teardown)

	baseDelay := time.Millisecond * 100
	str := db.NewDB(pool, 3, baseDelay)
	randomizer := randomizer.NewUserRandomizer()

	ctx, err := getI18nCtx(t.Context())
	require.NoError(t, err)

	lobbyService := service.NewLobbyService(str, randomizer, "en-GB")
	playerService := service.NewPlayerService(str, randomizer)
	roundService := service.NewRoundService(str, randomizer, "en-GB")

	voting, err := votingState(ctx, lobbyService, playerService, roundService)
	require.NoError(t, err)

	_, err = roundService.UpdateStateToReveal(
		ctx,
		voting.GameStateID,
		time.Now().UTC().Add(120*time.Second),
	)
	require.NoError(t, err)

	_, err = roundService.SubmitVote(
		ctx,
		voting.Players[0].ID,
		voting.Players[1].Nickname,
		time.Now().UTC(),
	)
	assert.ErrorIs(t, err, service.ErrNotInVotingState)

	var voteCount int
	err = pool.QueryRow(
		ctx,
		`SELECT COUNT(*)
		 FROM fibbing_it_votes fv
		 JOIN fibbing_it_rounds fir ON fir.id = fv.round_id
		 WHERE fir.game_state_id = $1`,
		voting.GameStateID,
	).Scan(&voteCount)
	require.NoError(t, err)
	assert.Zero(t, voteCount, "the off-phase vote must not be persisted")
}

func TestIntegrationFinishGameIdempotent(t *testing.T) {
	t.Parallel()

	t.Run("Should finish once and ignore a second call", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := time.Millisecond * 100
		str := db.NewDB(pool, 3, baseDelay)
		rand := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		lobbyService := service.NewLobbyService(str, rand, "en-GB")
		playerService := service.NewPlayerService(str, rand)
		roundService := service.NewRoundService(str, rand, "en-GB")

		questionState, err := startGame(ctx, lobbyService, playerService)
		require.NoError(t, err)

		hostID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))

		require.NoError(t, roundService.FinishGame(ctx, questionState.GameStateID))
		require.NoError(t, roundService.FinishGame(ctx, questionState.GameStateID))

		room, err := str.GetRoomByPlayerID(ctx, hostID)
		require.NoError(t, err)
		assert.Equal(t, db.Finished.String(), room.RoomState)
	})
}

func TestIntegrationUpsertAnswerOnlyDuringQuestionPhase(t *testing.T) {
	t.Parallel()

	pool, teardown := setupSubtest(t)
	t.Cleanup(teardown)

	baseDelay := (time.Millisecond * 100)
	str := db.NewDB(pool, 3, baseDelay)
	randomizer := randomizer.NewUserRandomizer()

	ctx, err := getI18nCtx(t.Context())
	require.NoError(t, err)

	lobbyService := service.NewLobbyService(str, randomizer, "en-GB")
	playerService := service.NewPlayerService(str, randomizer)
	roundService := service.NewRoundService(str, randomizer, "en-GB")

	questionState, err := startGame(ctx, lobbyService, playerService)
	require.NoError(t, err)

	playerID := questionState.Players[0].ID
	round, err := str.GetLatestRoundByPlayerID(ctx, playerID)
	require.NoError(t, err)

	answerID, err := randomizer.GetID()
	require.NoError(t, err)
	_, err = str.UpsertFibbingItAnswer(ctx, db.UpsertFibbingItAnswerParams{
		ID:       answerID,
		RoundID:  round.ID,
		PlayerID: playerID,
		Answer:   "First answer",
	})
	require.NoError(t, err)

	_, err = roundService.UpdateStateToVoting(
		ctx,
		questionState.GameStateID,
		time.Now().UTC().Add(120*time.Second),
	)
	require.NoError(t, err)

	lateAnswerID, err := randomizer.GetID()
	require.NoError(t, err)
	_, err = str.UpsertFibbingItAnswer(ctx, db.UpsertFibbingItAnswerParams{
		ID:       lateAnswerID,
		RoundID:  round.ID,
		PlayerID: playerID,
		Answer:   "Late overwrite",
	})
	assert.True(t, errors.Is(err, sql.ErrNoRows), "off-phase upsert must not write, got %v", err)

	var storedAnswer string
	err = pool.QueryRow(
		ctx,
		`SELECT answer FROM fibbing_it_answers WHERE player_id = $1 AND round_id = $2`,
		playerID,
		round.ID,
	).Scan(&storedAnswer)
	require.NoError(t, err)
	assert.Equal(t, "First answer", storedAnswer, "off-phase upsert must not mutate the stored answer")
}

func TestIntegrationUpsertVoteOnlyDuringVotingPhase(t *testing.T) {
	t.Parallel()

	pool, teardown := setupSubtest(t)
	t.Cleanup(teardown)

	baseDelay := time.Millisecond * 100
	str := db.NewDB(pool, 3, baseDelay)
	randomizer := randomizer.NewUserRandomizer()

	ctx, err := getI18nCtx(t.Context())
	require.NoError(t, err)

	lobbyService := service.NewLobbyService(str, randomizer, "en-GB")
	playerService := service.NewPlayerService(str, randomizer)
	roundService := service.NewRoundService(str, randomizer, "en-GB")

	voting, err := votingState(ctx, lobbyService, playerService, roundService)
	require.NoError(t, err)

	voterID := voting.Players[0].ID
	votedForID := voting.Players[1].ID
	round, err := str.GetLatestRoundByPlayerID(ctx, voterID)
	require.NoError(t, err)

	// The first vote lands while the game really is in the voting phase.
	voteID, err := randomizer.GetID()
	require.NoError(t, err)
	_, err = str.UpsertFibbingItVote(ctx, db.UpsertFibbingItVoteParams{
		ID:               voteID,
		RoundID:          round.ID,
		PlayerID:         voterID,
		VotedForPlayerID: votedForID,
	})
	require.NoError(t, err)

	_, err = roundService.UpdateStateToReveal(
		ctx,
		voting.GameStateID,
		time.Now().UTC().Add(120*time.Second),
	)
	require.NoError(t, err)

	lateVoteID, err := randomizer.GetID()
	require.NoError(t, err)
	_, err = str.UpsertFibbingItVote(ctx, db.UpsertFibbingItVoteParams{
		ID:               lateVoteID,
		RoundID:          round.ID,
		PlayerID:         voterID,
		VotedForPlayerID: voterID,
	})
	assert.True(t, errors.Is(err, sql.ErrNoRows), "off-phase upsert must not write, got %v", err)

	var storedVotedFor uuid.UUID
	err = pool.QueryRow(
		ctx,
		`SELECT voted_for_player_id FROM fibbing_it_votes WHERE player_id = $1 AND round_id = $2`,
		voterID,
		round.ID,
	).Scan(&storedVotedFor)
	require.NoError(t, err)
	assert.Equal(t, votedForID, storedVotedFor, "off-phase upsert must not mutate the stored vote")
}

func TestIntegrationUpdateStateToVotingIdempotentOnLockConflict(t *testing.T) {
	t.Parallel()

	pool, teardown := setupSubtest(t)
	t.Cleanup(teardown)

	baseDelay := time.Millisecond * 100
	str := db.NewDB(pool, 3, baseDelay)
	rand := randomizer.NewUserRandomizer()

	ctx, err := getI18nCtx(t.Context())
	require.NoError(t, err)

	lobbyService := service.NewLobbyService(str, rand, "en-GB")
	playerService := service.NewPlayerService(str, rand)
	roundService := service.NewRoundService(str, rand, "en-GB")

	voting, err := votingState(ctx, lobbyService, playerService, roundService)
	require.NoError(t, err)

	// Hold the game_state row lock so the next FOR UPDATE NOWAIT read fails with
	// SQLSTATE 55P03. This stands in for a concurrent transition (recovery vs
	// live state machine) that already committed VOTING and still holds the row.
	lockTx, err := pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = lockTx.Rollback(ctx) })

	_, err = lockTx.Exec(ctx, "SELECT id FROM game_state WHERE id = $1 FOR UPDATE", voting.GameStateID)
	require.NoError(t, err)

	// The idempotency fallback must re-read the committed VOTING state and no-op,
	// not surface the aborted-transaction error (25P02) from the dead fallback.
	got, err := roundService.UpdateStateToVoting(
		ctx,
		voting.GameStateID,
		time.Now().UTC().Add(120*time.Second),
	)
	require.NoError(t, err)
	assert.Equal(t, voting.GameStateID, got.GameStateID)
	assert.Equal(t, voting.Round, got.Round)
}

func TestIntegrationUpdateStateToQuestionPropagatesOffPhaseOnLockConflict(t *testing.T) {
	t.Parallel()

	pool, teardown := setupSubtest(t)
	t.Cleanup(teardown)

	baseDelay := time.Millisecond * 100
	str := db.NewDB(pool, 3, baseDelay)
	rand := randomizer.NewUserRandomizer()

	ctx, err := getI18nCtx(t.Context())
	require.NoError(t, err)

	lobbyService := service.NewLobbyService(str, rand, "en-GB")
	playerService := service.NewPlayerService(str, rand)
	roundService := service.NewRoundService(str, rand, "en-GB")

	voting, err := votingState(ctx, lobbyService, playerService, roundService)
	require.NoError(t, err)

	// Hold the game_state row lock so the next FOR UPDATE NOWAIT read fails with
	// SQLSTATE 55P03, standing in for a concurrent transition that has not
	// committed. The committed state is VOTING — not question — so the loser
	// must surface an off-phase error, not the already-in-question idempotency
	// path (which would build a stale question state from the pre-voting round).
	lockTx, err := pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = lockTx.Rollback(ctx) })

	_, err = lockTx.Exec(ctx, "SELECT id FROM game_state WHERE id = $1 FOR UPDATE", voting.GameStateID)
	require.NoError(t, err)

	_, err = roundService.UpdateStateToQuestion(
		ctx,
		voting.GameStateID,
		time.Now().UTC().Add(120*time.Second),
		true,
	)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "already in FIBBING_IT_QUESTION")
	assert.Contains(t, err.Error(), "game state is not in FIBBING_IT_REVEAL state or FIBBING_IT_SCORING state")
}
