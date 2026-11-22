package websockets

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/invopop/ctxi18n/i18n"

	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/statemachine"
	"gitlab.com/hmajid2301/banterbus/internal/store/db"
	"gitlab.com/hmajid2301/banterbus/internal/telemetry"
)

type RoundServicer interface {
	GetGameState(ctx context.Context, playerID uuid.UUID) (db.FibbingItGameState, error)
	GetGameStateByID(ctx context.Context, gameStateID uuid.UUID) (db.FibbingItGameState, error)
	SubmitAnswer(ctx context.Context, playerID uuid.UUID, answer string, submittedAt time.Time) error
	SubmitVote(
		ctx context.Context,
		playerID uuid.UUID,
		votedNickname string,
		submittedAt time.Time,
	) (service.VotingState, error)
	UpdateStateToVoting(ctx context.Context, gameStateID uuid.UUID, deadline time.Time) (service.VotingState, error)
	ToggleAnswerIsReady(ctx context.Context, playerID uuid.UUID, submittedAt time.Time) (bool, error)
	AreAllPlayersAnswerReady(ctx context.Context, gameStateID uuid.UUID) (bool, error)
	GetVotingState(ctx context.Context, playerID uuid.UUID) (service.VotingState, error)
	ToggleVotingIsReady(ctx context.Context, playerID uuid.UUID, submittedAt time.Time) (bool, error)
	AreAllPlayersVotingReady(ctx context.Context, gameStateID uuid.UUID) (bool, error)
	UpdateStateToReveal(ctx context.Context, gameStateID uuid.UUID, deadline time.Time) (service.RevealRoleState, error)
	GetRevealState(ctx context.Context, playerID uuid.UUID) (service.RevealRoleState, error)
	UpdateStateToScore(
		ctx context.Context,
		gameStateID uuid.UUID,
		deadline time.Time,
		scoring service.Scoring,
	) (service.ScoreState, error)
	GetScoreState(ctx context.Context, scoring service.Scoring, playerID uuid.UUID) (service.ScoreState, error)
	UpdateStateToQuestion(
		ctx context.Context,
		gameStateID uuid.UUID,
		deadline time.Time,
		nextRound bool,
	) (service.QuestionState, error)
	GetQuestionState(ctx context.Context, playerID uuid.UUID) (service.QuestionState, error)
	UpdateStateToWinner(ctx context.Context, gameStateID uuid.UUID, deadline time.Time) (service.WinnerState, error)
	GetWinnerState(ctx context.Context, playerID uuid.UUID) (service.WinnerState, error)
	FinishGame(ctx context.Context, gameStateID uuid.UUID) error
	PauseGame(ctx context.Context, playerID uuid.UUID) (service.PauseStatus, error)
	ResumeGame(ctx context.Context, playerID uuid.UUID) (service.PauseStatus, error)
	GetPauseStatus(ctx context.Context, gameStateID uuid.UUID) (service.PauseStatus, error)
	GetAllPlayersByGameStateID(ctx context.Context, gameStateID uuid.UUID) ([]db.GetAllPlayersByGameStateIDRow, error)
}

func (s *SubmitAnswer) Handle(ctx context.Context, client *Client, sub *Subscriber) error {
	telemetry.AddPlayerActionAttributes(ctx, client.playerID.String(), "submit_answer", false, false)
	telemetry.AddAnswerAttributes(
		ctx,
		client.playerID.String(),
		s.Answer,
		true,
		[]string{},
		time.Now().Format(time.RFC3339),
	)

	err := sub.roundService.SubmitAnswer(ctx, client.playerID, s.Answer, time.Now().UTC())
	if err != nil {
		telemetry.RecordBusinessLogicError(ctx, "submit_answer", err.Error(), telemetry.GameContext{
			PlayerID: &client.playerID,
		})
		errStr := i18n.T(ctx, answerErrorKey(err))
		clientErr := sub.updateClientAboutErr(ctx, client.playerID, errStr)
		return errors.Join(clientErr, err)
	}

	// Re-render so the player sees their saved answer and Ready unlocks.
	questionState, err := sub.roundService.GetQuestionState(ctx, client.playerID)
	if err != nil {
		sub.logger.ErrorContext(ctx, "failed to get question state after answer", slog.Any("error", err))
	} else if err := sub.UpdateClientAboutQuestion(ctx, client.playerID, questionState, false); err != nil {
		sub.logger.ErrorContext(ctx, "failed to update client after answer", slog.Any("error", err))
	}

	t := Toast{Message: i18n.T(ctx, "toasts.answer_submitted"), Type: "success"}
	toastJSON, err := json.Marshal(t)
	if err != nil {
		return err
	}

	err = sub.websocket.Publish(ctx, client.playerID, toastJSON)
	return err
}

func (t *ToggleAnswerIsReady) Handle(ctx context.Context, client *Client, sub *Subscriber) error {
	allReady, err := sub.roundService.ToggleAnswerIsReady(ctx, client.playerID, time.Now().UTC())
	if err != nil {
		clientErr := sub.updateClientAboutErr(ctx, client.playerID, i18n.T(ctx, answerReadyErrorKey(err)))
		return errors.Join(clientErr, err)
	}

	currentGameState, err := sub.roundService.GetGameState(ctx, client.playerID)
	if err != nil {
		sub.logger.ErrorContext(ctx, "failed to get game state after toggle ready", slog.Any("error", err))
	} else if currentGameState == db.FibbingITQuestion {
		questionState, err := sub.roundService.GetQuestionState(ctx, client.playerID)
		if err != nil {
			errStr := i18n.T(ctx, "toasts.failed_to_toggle_ready")
			clientErr := sub.updateClientAboutErr(ctx, client.playerID, errStr)
			return errors.Join(clientErr, err)
		}

		showRole := false
		err = sub.UpdateClientAboutQuestion(ctx, client.playerID, questionState, showRole)
		if err != nil {
			return err
		}
	}

	if allReady {
		sub.logger.InfoContext(ctx, "all players ready for voting, starting voting state machine",
			slog.String("player_id", client.playerID.String()))

		questionState, err := sub.roundService.GetQuestionState(ctx, client.playerID)
		if err != nil {
			sub.logger.ErrorContext(ctx, "failed to get question state for voting transition",
				slog.Any("error", err),
				slog.String("player_id", client.playerID.String()))
			return err
		}

		deps := sub.NewStateDependencies()

		votingState, err := statemachine.NewVotingState(questionState.GameStateID, deps)
		if err != nil {
			sub.logger.ErrorContext(ctx, "failed to create voting state",
				slog.Any("error", err),
				slog.String("game_state_id", questionState.GameStateID.String()))
			clientErr := sub.updateClientAboutErr(ctx, client.playerID, "Failed to create voting state")
			return errors.Join(clientErr, err)
		}

		sub.logger.DebugContext(ctx, "voting state machine created, starting via manager",
			slog.String("game_state_id", questionState.GameStateID.String()))

		currentGameState, err := sub.roundService.GetGameStateByID(ctx, questionState.GameStateID)
		if err != nil {
			sub.logger.ErrorContext(ctx, "failed to get game state before voting transition",
				slog.Any("error", err),
				slog.String("game_state_id", questionState.GameStateID.String()))
			return nil
		}

		if currentGameState != db.FibbingITQuestion {
			sub.logger.WarnContext(ctx, "skipping voting transition, game state already moved on",
				slog.String("current_state", currentGameState.String()),
				slog.String("expected_state", db.FibbingITQuestion.String()),
				slog.String("game_state_id", questionState.GameStateID.String()))
			return nil
		}

		sub.startStateMachineFromRequest(ctx, questionState.GameStateID, votingState)
	}

	return nil
}

func (s *SubmitVote) Handle(ctx context.Context, client *Client, sub *Subscriber) error {
	sub.logger.DebugContext(ctx, "submit vote handler called",
		slog.String("player_id", client.playerID.String()))

	votingState, err := sub.roundService.SubmitVote(ctx, client.playerID, s.VotedPlayerNickname, time.Now())
	if err != nil {
		errStr := i18n.T(ctx, voteErrorKey(err))
		sub.logger.ErrorContext(ctx, "failed to submit vote",
			slog.Any("error", err),
			slog.String("player_id", client.playerID.String()))
		clientErr := sub.updateClientAboutErr(ctx, client.playerID, errStr)
		return errors.Join(clientErr, err)
	}

	sub.logger.DebugContext(ctx, "vote submitted successfully",
		slog.String("player_id", client.playerID.String()),
		slog.String("game_state_id", votingState.GameStateID.String()))

	err = sub.UpdateClientsAboutVoteCounts(ctx, votingState)
	if err != nil {
		sub.logger.ErrorContext(ctx, "failed to update clients", slog.Any("error", err))
	} else {
		sub.logger.DebugContext(ctx, "clients updated about voting state after vote submission",
			slog.String("game_state_id", votingState.GameStateID.String()))
	}

	// Re-render the voter's screen so their pick is highlighted and Ready unlocks.
	if err := sub.UpdateClientAboutVoting(ctx, client.playerID, votingState); err != nil {
		sub.logger.ErrorContext(ctx, "failed to update voter after vote", slog.Any("error", err))
	}

	t := Toast{Message: i18n.T(ctx, "toasts.vote_submitted"), Type: "success"}
	toastJSON, err := json.Marshal(t)
	if err != nil {
		return err
	}

	err = sub.websocket.Publish(ctx, client.playerID, toastJSON)
	return err
}

func (t *ToggleVotingIsReady) Handle(ctx context.Context, client *Client, sub *Subscriber) error {
	allReady, err := sub.roundService.ToggleVotingIsReady(ctx, client.playerID, time.Now().UTC())
	if err != nil {
		clientErr := sub.updateClientAboutErr(ctx, client.playerID, i18n.T(ctx, voteReadyErrorKey(err)))
		return errors.Join(clientErr, err)
	}

	votingState, err := sub.roundService.GetVotingState(ctx, client.playerID)
	if err != nil {
		errStr := i18n.T(ctx, "toasts.failed_to_toggle_ready")
		clientErr := sub.updateClientAboutErr(ctx, client.playerID, errStr)
		return errors.Join(clientErr, err)
	}

	err = sub.UpdateClientAboutVoting(ctx, client.playerID, votingState)
	if err != nil {
		return err
	}

	if allReady {
		deps := sub.NewStateDependencies()

		revealState, err := statemachine.NewRevealState(votingState.GameStateID, deps)
		if err != nil {
			sub.logger.ErrorContext(ctx, "failed to create reveal state",
				slog.Any("error", err),
				slog.String("game_state_id", votingState.GameStateID.String()))
			clientErr := sub.updateClientAboutErr(ctx, client.playerID, "Failed to create reveal state")
			return errors.Join(clientErr, err)
		}

		currentGameState, err := sub.roundService.GetGameStateByID(ctx, votingState.GameStateID)
		if err != nil {
			sub.logger.ErrorContext(ctx, "failed to get game state before reveal transition",
				slog.Any("error", err),
				slog.String("game_state_id", votingState.GameStateID.String()))
			return nil
		}

		if currentGameState != db.FibbingItVoting {
			sub.logger.WarnContext(ctx, "skipping reveal transition, game state already moved on",
				slog.String("current_state", currentGameState.String()),
				slog.String("expected_state", db.FibbingItVoting.String()),
				slog.String("game_state_id", votingState.GameStateID.String()))
			return nil
		}

		sub.startStateMachineFromRequest(ctx, votingState.GameStateID, revealState)
	}

	return nil
}

func (p *PauseGame) Handle(ctx context.Context, client *Client, sub *Subscriber) error {
	telemetry.AddPlayerActionAttributes(ctx, client.playerID.String(), "pause_game", true, false)

	pauseStatus, err := sub.roundService.PauseGame(ctx, client.playerID)
	if err != nil {
		errStr := "Failed to pause game"
		if errors.Is(err, service.ErrNotHost) {
			errStr = "Only the host can pause the game"
		} else if errors.Is(err, service.ErrNoPauseTimeRemaining) {
			errStr = "No pause time remaining (5 minute limit reached)"
		} else if errors.Is(err, service.ErrGameAlreadyPaused) {
			errStr = "Game is already paused"
		} else if errors.Is(err, service.ErrGameNotStarted) {
			errStr = "Cannot pause game that has not started"
		}
		clientErr := sub.updateClientAboutErr(ctx, client.playerID, errStr)
		return errors.Join(clientErr, err)
	}

	questionState, err := sub.roundService.GetQuestionState(ctx, client.playerID)
	if err == nil {
		sub.stopStateMachine(ctx, questionState.GameStateID)
		sub.updateClientsAboutPause(ctx, pauseStatus, questionState.GameStateID)
		return nil
	}

	votingState, err := sub.roundService.GetVotingState(ctx, client.playerID)
	if err == nil {
		sub.stopStateMachine(ctx, votingState.GameStateID)
		sub.updateClientsAboutPause(ctx, pauseStatus, votingState.GameStateID)
		return nil
	}

	return sub.updateClientAboutErr(ctx, client.playerID, "Failed to pause game - unknown game state")
}

func (r *ResumeGame) Handle(ctx context.Context, client *Client, sub *Subscriber) error {
	telemetry.AddPlayerActionAttributes(ctx, client.playerID.String(), "resume_game", true, false)

	pauseStatus, err := sub.roundService.ResumeGame(ctx, client.playerID)
	if err != nil {
		errStr := "Failed to resume game"
		if errors.Is(err, service.ErrNotHost) {
			errStr = "Only the host can resume the game"
		} else if errors.Is(err, service.ErrGameNotPaused) {
			errStr = "Game is not paused"
		} else if errors.Is(err, service.ErrGameNotStarted) {
			errStr = "Cannot resume game that has not started"
		}
		clientErr := sub.updateClientAboutErr(ctx, client.playerID, errStr)
		return errors.Join(clientErr, err)
	}

	questionState, err := sub.roundService.GetQuestionState(ctx, client.playerID)
	if err == nil {
		sub.updateClientsAboutResume(ctx, pauseStatus, questionState.GameStateID)
		sub.restartStateMachineAfterResume(
			ctx,
			questionState.GameStateID,
			pauseStatus.State,
			pauseStatus.SubmitDeadline,
		)
		return nil
	}

	votingState, err := sub.roundService.GetVotingState(ctx, client.playerID)
	if err == nil {
		sub.updateClientsAboutResume(ctx, pauseStatus, votingState.GameStateID)
		sub.restartStateMachineAfterResume(ctx, votingState.GameStateID, pauseStatus.State, pauseStatus.SubmitDeadline)
		return nil
	}

	return sub.updateClientAboutErr(ctx, client.playerID, "Failed to resume game - unknown game state")
}

// answerErrorKey picks the toast for a rejected answer, so players learn why
// rather than seeing a generic failure.
func answerErrorKey(err error) string {
	switch {
	case errors.Is(err, service.ErrNotInQuestionState):
		return "toasts.answer_not_in_question_phase"
	case errors.Is(err, service.ErrAnswerLocked):
		return "toasts.answer_locked"
	case errors.Is(err, service.ErrDeadlinePassed):
		return "toasts.question_time_up"
	case errors.Is(err, service.ErrGamePaused):
		return "toasts.game_paused"
	case errors.Is(err, service.ErrInvalidAnswer):
		return "toasts.invalid_option"
	case errors.Is(err, service.ErrAnswerTooLong):
		return "toasts.answer_too_long"
	case errors.Is(err, service.ErrAnswerEmpty):
		return "toasts.answer_empty"
	default:
		return "toasts.failed_to_submit_answer"
	}
}

// answerReadyErrorKey and voteReadyErrorKey reuse the submit mappings for the
// ready toggles, which fail for the same reasons (paused, deadline, phase).
func answerReadyErrorKey(err error) string {
	if errors.Is(err, service.ErrMustSubmitAnswer) {
		return "toasts.must_submit_answer"
	}
	return readyFallback(answerErrorKey(err), "toasts.failed_to_submit_answer")
}

func voteReadyErrorKey(err error) string {
	if errors.Is(err, service.ErrMustSubmitVote) {
		return "toasts.must_submit_vote"
	}
	return readyFallback(voteErrorKey(err), "toasts.failed_to_submit_vote")
}

func readyFallback(key, submitFallback string) string {
	if key == submitFallback {
		return "toasts.failed_to_toggle_ready"
	}
	return key
}

func voteErrorKey(err error) string {
	switch {
	case errors.Is(err, service.ErrNotInVotingState):
		return "toasts.vote_not_in_voting_phase"
	case errors.Is(err, service.ErrVoteLocked):
		return "toasts.vote_locked"
	case errors.Is(err, service.ErrDeadlinePassed):
		return "toasts.voting_closed"
	case errors.Is(err, service.ErrCannotVoteForSelf):
		return "toasts.cannot_vote_self"
	case errors.Is(err, service.ErrGamePaused):
		return "toasts.game_paused"
	default:
		return "toasts.failed_to_submit_vote"
	}
}
