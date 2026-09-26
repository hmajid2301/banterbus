package statemachine

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/gofrs/uuid/v5"
	"go.opentelemetry.io/otel/attribute"

	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/store/db"
)

type ScoringState struct {
	GameStateID  uuid.UUID
	Dependencies *StateDependencies
}

func NewScoringState(gameStateID uuid.UUID, deps *StateDependencies) (*ScoringState, error) {
	if deps == nil {
		return nil, errors.New("dependencies cannot be nil")
	}
	return &ScoringState{
		GameStateID:  gameStateID,
		Dependencies: deps,
	}, nil
}

func (r *ScoringState) Start(ctx context.Context) error {
	stateCtx, cleanup := startStateExecution(
		ctx,
		"scoring",
		r.GameStateID,
		r.Dependencies.Logger,
		r.Dependencies.Timings.ShowScoreScreenFor.Milliseconds(),
		attribute.Int("scoring.guess_fibber_points", r.Dependencies.Scoring.GuessedFibber),
		attribute.Int("scoring.fibber_evade_points", r.Dependencies.Scoring.FibberEvadeCapture),
	)
	defer cleanup()

	stateCtx.logger.InfoContext(stateCtx.ctx, "scoring state started",
		slog.String("game_state_id", r.GameStateID.String()))

	deadline := time.Now().UTC().Add(r.Dependencies.Timings.ShowScoreScreenFor)

	scoringState, err := r.updateToScoringWithRetry(stateCtx, deadline)
	if err != nil {
		stateCtx.logger.ErrorContext(stateCtx.ctx, "failed to update to scoring state",
			slog.Any("error", err),
			slog.String("game_state_id", r.GameStateID.String()))
		return err
	}

	stateCtx.logger.InfoContext(
		stateCtx.ctx,
		"successfully updated to scoring state, updating clients",
		slog.String("game_state_id", r.GameStateID.String()),
	)

	if err := r.Dependencies.ClientUpdater.UpdateClientsAboutScore(
		stateCtx.ctx,
		scoringState,
	); err != nil {
		stateCtx.recordClientUpdateError(err)
		stateCtx.logger.ErrorContext(stateCtx.ctx, "failed to update clients about score",
			slog.Any("error", err),
			slog.String("game_state_id", r.GameStateID.String()))
	} else {
		stateCtx.logger.InfoContext(stateCtx.ctx, "successfully updated clients about score",
			slog.String("game_state_id", r.GameStateID.String()))
	}

	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()

	select {
	case <-timer.C:
		if stateCtx.ctx.Err() != nil {
			stateCtx.logger.InfoContext(
				stateCtx.ctx,
				"scoring timer fired after cancellation, ignoring",
				slog.String("game_state_id", r.GameStateID.String()),
			)
			return nil
		}
		r.transitionToNextState(stateCtx, scoringState)
	case <-stateCtx.ctx.Done():
		stateCtx.logger.InfoContext(stateCtx.ctx, "scoring state cancelled",
			slog.String("game_state_id", r.GameStateID.String()))
	}

	return nil
}

func (r *ScoringState) transitionToNextState(
	stateCtx *stateExecutionContext,
	scoringState service.ScoreState,
) {
	// A stale state machine must not start the next one: StartStateMachine cancels
	// whatever is currently registered for this game state.
	currentGameState, err := r.Dependencies.RoundService.GetGameStateByID(
		stateCtx.ctx,
		r.GameStateID,
	)
	if err != nil {
		stateCtx.logger.ErrorContext(stateCtx.ctx,
			"failed to get game state before scoring transition",
			slog.Any("error", err),
			slog.String("game_state_id", r.GameStateID.String()))
		return
	}

	if currentGameState != db.FibbingItScoring {
		stateCtx.logger.WarnContext(stateCtx.ctx,
			"skipping scoring transition, game state already moved on",
			slog.String("current_state", currentGameState.String()),
			slog.String("expected_state", db.FibbingItScoring.String()),
			slog.String("game_state_id", r.GameStateID.String()))
		return
	}

	// The final round type ends the game; earlier round types continue to the next round.
	// Gating on TotalRounds would end the game as soon as the first type's rounds are done.
	shouldEndGame := scoringState.RoundType == service.RoundTypeMostLikely

	stateCtx.logger.InfoContext(stateCtx.ctx, "scoring state transition decision",
		slog.Int("round_number", scoringState.RoundNumber),
		slog.Int("total_rounds", scoringState.TotalRounds),
		slog.Bool("fibber_caught", scoringState.FibberCaught),
		slog.String("round_type", scoringState.RoundType),
		slog.Bool("should_end_game", shouldEndGame),
		slog.String("game_state_id", r.GameStateID.String()))

	if shouldEndGame {
		stateCtx.addTransition("winner", "timeout", attribute.Bool("game_ended", true))
		w, err := NewWinnerState(r.GameStateID, r.Dependencies)
		if err != nil {
			stateCtx.logger.ErrorContext(stateCtx.ctx, "failed to create winner state",
				slog.Any("error", err),
				slog.String("game_state_id", r.GameStateID.String()))
			return
		}
		r.Dependencies.Transitioner.StartStateMachine(stateCtx.ctx, r.GameStateID, w)
	} else {
		stateCtx.addTransition("question", "timeout", attribute.Bool("next_round", true))
		q, err := NewQuestionState(r.GameStateID, true, r.Dependencies)
		if err != nil {
			stateCtx.logger.ErrorContext(stateCtx.ctx, "failed to create question state",
				slog.Any("error", err),
				slog.String("game_state_id", r.GameStateID.String()))
			return
		}
		r.Dependencies.Transitioner.StartStateMachine(stateCtx.ctx, r.GameStateID, q)
	}
}

func (r *ScoringState) updateToScoringWithRetry(
	stateCtx *stateExecutionContext,
	deadline time.Time,
) (service.ScoreState, error) {
	scoringState, err := r.Dependencies.RoundService.UpdateStateToScore(
		stateCtx.ctx,
		r.GameStateID,
		deadline,
		r.Dependencies.Scoring,
	)
	if err != nil {
		if errors.Is(err, service.ErrNotInRevealState) {
			stateCtx.logger.WarnContext(stateCtx.ctx,
				"state transition race condition detected, retrying update to scoring",
				slog.Any("error", err),
				slog.String("game_state_id", r.GameStateID.String()))

			// Retry the update - the DB layer should handle idempotency if already in scoring state
			scoringState, err = r.Dependencies.RoundService.UpdateStateToScore(
				stateCtx.ctx,
				r.GameStateID,
				deadline,
				r.Dependencies.Scoring,
			)
			if err != nil {
				stateCtx.recordStateUpdateError(err, "update_to_scoring_retry")
				return service.ScoreState{}, err
			}
			stateCtx.logger.InfoContext(
				stateCtx.ctx,
				"successfully updated to scoring state after retry",
				slog.String("game_state_id", r.GameStateID.String()),
			)
			return scoringState, nil
		}
		stateCtx.recordStateUpdateError(err, "update_to_scoring")
		return service.ScoreState{}, err
	}

	return scoringState, nil
}
