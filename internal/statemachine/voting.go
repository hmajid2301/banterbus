package statemachine

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/gofrs/uuid/v5"

	"gitlab.com/hmajid2301/banterbus/internal/service"
)

type VotingState struct {
	GameStateID  uuid.UUID
	Dependencies *StateDependencies
}

func NewVotingState(gameStateID uuid.UUID, deps *StateDependencies) (*VotingState, error) {
	if deps == nil {
		return nil, errors.New("dependencies cannot be nil")
	}
	return &VotingState{
		GameStateID:  gameStateID,
		Dependencies: deps,
	}, nil
}

func (v *VotingState) Start(ctx context.Context) error {
	stateCtx, cleanup := startStateExecution(
		ctx,
		"voting",
		v.GameStateID,
		v.Dependencies.Logger,
		v.Dependencies.Timings.ShowVotingScreenFor.Milliseconds(),
	)
	defer cleanup()

	deadline := time.Now().UTC().Add(v.Dependencies.Timings.ShowVotingScreenFor)

	stateCtx.logger.DebugContext(stateCtx.ctx, "voting state started",
		slog.String("game_state_id", v.GameStateID.String()),
		slog.Time("deadline", deadline),
		slog.Duration("duration", v.Dependencies.Timings.ShowVotingScreenFor))

	votingState, err := v.updateToVotingWithRetry(stateCtx, deadline)
	if err != nil {
		return err
	}

	stateCtx.logger.DebugContext(stateCtx.ctx, "voting state updated in DB",
		slog.String("game_state_id", v.GameStateID.String()),
		slog.Int("player_count", len(votingState.Players)))

	if err := v.Dependencies.ClientUpdater.UpdateClientsAboutVoting(stateCtx.ctx, votingState); err != nil {
		stateCtx.recordClientUpdateError(err)
	} else {
		stateCtx.logger.DebugContext(stateCtx.ctx, "clients updated about voting state",
			slog.String("game_state_id", v.GameStateID.String()))
	}

	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()

	stateCtx.logger.DebugContext(stateCtx.ctx, "voting state waiting for timer or cancellation",
		slog.String("game_state_id", v.GameStateID.String()),
		slog.Duration("time_until_deadline", time.Until(deadline)))

	select {
	case <-timer.C:
		if stateCtx.ctx.Err() != nil {
			stateCtx.logger.InfoContext(stateCtx.ctx, "voting timer fired after cancellation, ignoring",
				slog.String("game_state_id", v.GameStateID.String()))
			return nil
		}
		stateCtx.logger.InfoContext(stateCtx.ctx, "voting timer expired, transitioning to reveal",
			slog.String("game_state_id", v.GameStateID.String()))
		stateCtx.addTransition("reveal", "timeout_or_all_ready")
		r, err := NewRevealState(v.GameStateID, v.Dependencies)
		if err != nil {
			stateCtx.logger.ErrorContext(stateCtx.ctx, "failed to create reveal state",
				slog.Any("error", err),
				slog.String("game_state_id", v.GameStateID.String()))
			return nil
		}
		stateCtx.logger.DebugContext(stateCtx.ctx, "starting reveal state machine",
			slog.String("game_state_id", v.GameStateID.String()))
		v.Dependencies.Transitioner.StartStateMachine(stateCtx.ctx, v.GameStateID, r)
	case <-stateCtx.ctx.Done():
		stateCtx.logger.InfoContext(stateCtx.ctx, "voting state cancelled",
			slog.String("game_state_id", v.GameStateID.String()),
			slog.Any("reason", stateCtx.ctx.Err()))
	}

	return nil
}

func (v *VotingState) updateToVotingWithRetry(stateCtx *stateExecutionContext, deadline time.Time) (service.VotingState, error) {
	votingState, err := v.Dependencies.RoundService.UpdateStateToVoting(stateCtx.ctx, v.GameStateID, deadline)
	if err != nil {
		if errors.Is(err, service.ErrNotInQuestionState) {
			stateCtx.logger.WarnContext(stateCtx.ctx,
				"state transition race condition detected, game already transitioned",
				slog.Any("error", err),
				slog.String("game_state_id", v.GameStateID.String()))
		}
		stateCtx.recordStateUpdateError(err, "update_to_voting")
		return service.VotingState{}, err
	}

	return votingState, nil
}
