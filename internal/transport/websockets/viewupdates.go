package websockets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/invopop/ctxi18n"
	"go.opentelemetry.io/otel/trace"

	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/statemachine"
	"gitlab.com/hmajid2301/banterbus/internal/views/sections"
)

type Toast struct {
	Message string `json:"message"`
	Type    string `json:"type"`
}

// getPlayerLocales fetches all player locales in a single database query
func (s *Subscriber) getPlayerLocales(
	ctx context.Context,
	playerIDs []uuid.UUID,
) (map[uuid.UUID]string, error) {
	if len(playerIDs) == 0 {
		return make(map[uuid.UUID]string), nil
	}

	players, err := s.playerService.GetPlayersByIDs(ctx, playerIDs)
	if err != nil {
		return nil, err
	}

	localeMap := make(map[uuid.UUID]string)
	for _, player := range players {
		if player.Locale.Valid && player.Locale.String != "" {
			localeMap[player.ID] = player.Locale.String
		} else {
			localeMap[player.ID] = s.config.App.DefaultLocale.String()
		}
	}

	// Set default locale for any missing players
	for _, id := range playerIDs {
		if _, exists := localeMap[id]; !exists {
			localeMap[id] = s.config.App.DefaultLocale.String()
		}
	}

	return localeMap, nil
}

func (s *Subscriber) getContextWithPlayerLocale(
	ctx context.Context,
	playerID uuid.UUID,
) context.Context {
	player, err := s.playerService.GetPlayerByID(ctx, playerID)
	if err != nil {
		if !errors.Is(err, service.ErrPlayerNotFound) {
			s.logger.DebugContext(ctx, "failed to get player for locale",
				slog.String("player_id", playerID.String()),
				slog.Any("error", err))
		}
		ctx, _ = ctxi18n.WithLocale(ctx, s.config.App.DefaultLocale.String())
		return ctx
	}

	if player.Locale.Valid && player.Locale.String != "" {
		localeCtx, err := ctxi18n.WithLocale(ctx, player.Locale.String)
		if err != nil {
			s.logger.DebugContext(ctx, "failed to set locale for player",
				slog.String("player_id", playerID.String()),
				slog.String("locale", player.Locale.String),
				slog.Any("error", err))
			ctx, _ = ctxi18n.WithLocale(ctx, s.config.App.DefaultLocale.String())
			return ctx
		}
		return localeCtx
	}

	ctx, _ = ctxi18n.WithLocale(ctx, s.config.App.DefaultLocale.String())
	return ctx
}

func (s *Subscriber) updateClientsAboutLobby(ctx context.Context, lobby service.Lobby) error {
	return s.broadcastToPlayers(
		ctx,
		lobby.Players,
		func(player service.LobbyPlayer, playerCtx context.Context) ([]byte, error) {
			var buf bytes.Buffer
			component := sections.Lobby(lobby.Code, lobby.Players, player, s.rules)
			err := component.Render(playerCtx, &buf)
			if err != nil {
				return nil, err
			}
			return buf.Bytes(), nil
		},
	)
}

func (s *Subscriber) broadcastToPlayers(
	ctx context.Context,
	players []service.LobbyPlayer,
	renderFunc func(service.LobbyPlayer, context.Context) ([]byte, error),
) error {
	if len(players) == 0 {
		return nil
	}

	playerIDs := make([]uuid.UUID, len(players))
	for i, player := range players {
		playerIDs[i] = player.ID
	}

	localeMap, err := s.getPlayerLocales(ctx, playerIDs)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to get player locales", slog.Any("error", err))
		return s.broadcastToPlayersSequential(ctx, players, renderFunc)
	}

	type result struct {
		playerID uuid.UUID
		err      error
	}

	resultChan := make(chan result, len(players))

	for _, player := range players {
		go func(p service.LobbyPlayer) {
			locale := localeMap[p.ID]
			playerCtx, err := ctxi18n.WithLocale(ctx, locale)
			if err != nil {
				s.logger.DebugContext(ctx, "failed to set locale for player",
					slog.String("player_id", p.ID.String()),
					slog.String("locale", locale),
					slog.Any("error", err))
				playerCtx, _ = ctxi18n.WithLocale(ctx, s.config.App.DefaultLocale.String())
			}

			data, err := renderFunc(p, playerCtx)
			if err != nil {
				s.logger.ErrorContext(ctx, "failed to render for player",
					slog.String("player_id", p.ID.String()),
					slog.Any("error", err))
				resultChan <- result{playerID: p.ID, err: err}
				return
			}

			err = s.websocket.Publish(ctx, p.ID, data)
			if err != nil {
				s.logger.ErrorContext(ctx, "failed to publish to player",
					slog.String("player_id", p.ID.String()),
					slog.Any("error", err))
			}
			resultChan <- result{playerID: p.ID, err: err}
		}(player)
	}

	var publishErrors error
	for i := 0; i < len(players); i++ {
		res := <-resultChan
		if res.err != nil {
			publishErrors = errors.Join(publishErrors, res.err)
		}
	}

	return publishErrors
}

func (s *Subscriber) broadcastToPlayersSequential(
	ctx context.Context,
	players []service.LobbyPlayer,
	renderFunc func(service.LobbyPlayer, context.Context) ([]byte, error),
) error {
	var publishErrors error
	for _, player := range players {
		playerCtx := s.getContextWithPlayerLocale(ctx, player.ID)

		data, err := renderFunc(player, playerCtx)
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to render for player",
				slog.String("player_id", player.ID.String()),
				slog.Any("error", err))
			publishErrors = errors.Join(publishErrors, err)
			continue
		}

		err = s.websocket.Publish(ctx, player.ID, data)
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to publish to player",
				slog.String("player_id", player.ID.String()),
				slog.Any("error", err))
			publishErrors = errors.Join(publishErrors, err)
		}
	}

	return publishErrors
}

// Fallback method using individual database calls
func (s *Subscriber) updateClientsAboutLobbyFallback(
	ctx context.Context,
	lobby service.Lobby,
) error {
	var publishErrors error
	for _, player := range lobby.Players {
		playerCtx := s.getContextWithPlayerLocale(ctx, player.ID)

		var buf bytes.Buffer
		component := sections.Lobby(lobby.Code, lobby.Players, player, s.rules)
		err := component.Render(playerCtx, &buf)
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to render lobby for player",
				slog.String("player_id", player.ID.String()),
				slog.Any("error", err))
			publishErrors = errors.Join(publishErrors, err)
			continue
		}

		err = s.websocket.Publish(ctx, player.ID, buf.Bytes())
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to publish to player",
				slog.String("player_id", player.ID.String()),
				slog.Any("error", err))
			publishErrors = errors.Join(publishErrors, err)
		}
	}

	return publishErrors
}

func (s *Subscriber) updateClientsAboutErr(
	ctx context.Context,
	playerIDs []uuid.UUID,
	errStr string,
) error {
	var err error
	for _, playerID := range playerIDs {
		clientErr := s.updateClientAboutErr(ctx, playerID, errStr)
		err = errors.Join(err, clientErr)
	}

	return err
}

func (s *Subscriber) updateClientAboutErr(
	ctx context.Context,
	playerID uuid.UUID,
	errStr string,
) error {
	span := trace.SpanFromContext(ctx)
	traceID := span.SpanContext().TraceID().String()
	s.logger.InfoContext(
		ctx,
		"client error",
		slog.String("error", errStr),
		slog.String("trace_id", traceID),
	)

	t := Toast{Message: errStr, Type: "failure"}
	toastJSON, err := json.Marshal(t)
	if err != nil {
		return err
	}

	err = s.websocket.Publish(ctx, playerID, toastJSON)
	return err
}

func (s *Subscriber) UpdateClientsAboutQuestion(
	ctx context.Context,
	gameState service.QuestionState,
	showModal bool,
) error {
	var publishErrors error
	for _, player := range gameState.Players {
		if err := s.publishQuestion(ctx, player, gameState, showModal, false); err != nil {
			publishErrors = errors.Join(publishErrors, err)
		}
	}

	return publishErrors
}

func (s *Subscriber) UpdateClientAboutQuestion(
	ctx context.Context,
	playerID uuid.UUID,
	gameState service.QuestionState,
	showModal bool,
) error {
	for _, player := range gameState.Players {
		if player.ID == playerID {
			return s.publishQuestion(ctx, player, gameState, showModal, true)
		}
	}

	return nil
}

func (s *Subscriber) publishQuestion(
	ctx context.Context,
	player service.PlayerWithRole,
	gameState service.QuestionState,
	showModal bool,
	feedbackOnly bool,
) error {
	playerCtx := s.getContextWithPlayerLocale(ctx, player.ID)

	var buf bytes.Buffer
	component := sections.Question(gameState, player, showModal)
	// Feedback must not roll back a phase transition that reached the browser first.
	if feedbackOnly {
		component = sections.QuestionFeedback(gameState, player, showModal)
	}
	err := component.Render(playerCtx, &buf)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to render question for player",
			slog.String("player_id", player.ID.String()),
			slog.Any("error", err))
		return err
	}

	err = s.websocket.Publish(ctx, player.ID, buf.Bytes())
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to publish question update to player",
			slog.String("player_id", player.ID.String()),
			slog.Any("error", err))
		return err
	}

	return nil
}

func (s *Subscriber) UpdateClientsAboutVoting(
	ctx context.Context,
	votingState service.VotingState,
) error {
	var publishErrors error
	for _, player := range votingState.Players {
		if err := s.publishVoting(ctx, player, votingState, false); err != nil {
			publishErrors = errors.Join(publishErrors, err)
		}
	}

	return publishErrors
}

func (s *Subscriber) UpdateClientAboutVoting(
	ctx context.Context,
	playerID uuid.UUID,
	votingState service.VotingState,
) error {
	for _, player := range votingState.Players {
		if player.ID == playerID {
			return s.publishVoting(ctx, player, votingState, true)
		}
	}

	return nil
}

func (s *Subscriber) publishVoting(
	ctx context.Context,
	player service.PlayerWithVoting,
	votingState service.VotingState,
	feedbackOnly bool,
) error {
	playerCtx := s.getContextWithPlayerLocale(ctx, player.ID)

	var buf bytes.Buffer
	component := sections.Voting(votingState, player)
	if feedbackOnly {
		component = sections.VotingFeedback(votingState, player)
	}
	err := component.Render(playerCtx, &buf)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to render voting for player",
			slog.String("player_id", player.ID.String()),
			slog.Any("error", err))
		return err
	}

	err = s.websocket.Publish(ctx, player.ID, buf.Bytes())
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to publish voting update to player",
			slog.String("player_id", player.ID.String()),
			slog.Any("error", err))
		return err
	}

	return nil
}

func (s *Subscriber) UpdateClientsAboutVoteCounts(
	ctx context.Context,
	votingState service.VotingState,
) error {
	var publishErrors error
	for _, player := range votingState.Players {
		playerCtx := s.getContextWithPlayerLocale(ctx, player.ID)

		var buf bytes.Buffer
		component := sections.VoteCounts(votingState)
		err := component.Render(playerCtx, &buf)
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to render vote counts for player",
				slog.String("player_id", player.ID.String()),
				slog.Any("error", err))
			publishErrors = errors.Join(publishErrors, err)
			continue
		}

		err = s.websocket.Publish(ctx, player.ID, buf.Bytes())
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to publish vote counts to player",
				slog.String("player_id", player.ID.String()),
				slog.Any("error", err))
			publishErrors = errors.Join(publishErrors, err)
		}
	}

	return publishErrors
}

func (s *Subscriber) UpdateClientsAboutReveal(
	ctx context.Context,
	revealState service.RevealRoleState,
) error {
	var publishErrors error
	for _, id := range revealState.PlayerIDs {
		playerCtx := s.getContextWithPlayerLocale(ctx, id)

		var buf bytes.Buffer
		component := sections.Reveal(revealState)
		err := component.Render(playerCtx, &buf)
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to render reveal for player",
				slog.String("player_id", id.String()),
				slog.Any("error", err))
			publishErrors = errors.Join(publishErrors, err)
			continue
		}

		err = s.websocket.Publish(ctx, id, buf.Bytes())
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to publish reveal update to player",
				slog.String("player_id", id.String()),
				slog.Any("error", err))
			publishErrors = errors.Join(publishErrors, err)
		}
	}

	return publishErrors
}

func (s *Subscriber) UpdateClientsAboutScore(
	ctx context.Context,
	scoreState service.ScoreState,
) error {
	maxScore := 0
	for _, player := range scoreState.Players {
		if player.Score > maxScore {
			maxScore = player.Score
		}
	}

	var publishErrors error
	for _, player := range scoreState.Players {
		playerCtx := s.getContextWithPlayerLocale(ctx, player.ID)

		var buf bytes.Buffer
		component := sections.Score(scoreState, player, maxScore)
		err := component.Render(playerCtx, &buf)
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to render score for player",
				slog.String("player_id", player.ID.String()),
				slog.Any("error", err))
			publishErrors = errors.Join(publishErrors, err)
			continue
		}

		err = s.websocket.Publish(ctx, player.ID, buf.Bytes())
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to publish score update to player",
				slog.String("player_id", player.ID.String()),
				slog.Any("error", err))
			publishErrors = errors.Join(publishErrors, err)
		}
	}

	return publishErrors
}

func (s *Subscriber) UpdateClientsAboutWinner(
	ctx context.Context,
	winnerState service.WinnerState,
) error {
	maxScore := 0
	for _, player := range winnerState.Players {
		if player.Score > maxScore {
			maxScore = player.Score
		}
	}

	var publishErrors error
	for _, player := range winnerState.Players {
		playerCtx := s.getContextWithPlayerLocale(ctx, player.ID)

		var buf bytes.Buffer
		component := sections.Winner(winnerState, maxScore, player.ID)
		err := component.Render(playerCtx, &buf)
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to render winner for player",
				slog.String("player_id", player.ID.String()),
				slog.Any("error", err))
			publishErrors = errors.Join(publishErrors, err)
			continue
		}

		err = s.websocket.Publish(ctx, player.ID, buf.Bytes())
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to publish winner update to player",
				slog.String("player_id", player.ID.String()),
				slog.Any("error", err))
			publishErrors = errors.Join(publishErrors, err)
		}
	}

	return publishErrors
}

func (s *Subscriber) updateClientsAboutPause(
	ctx context.Context,
	pauseStatus service.PauseStatus,
	gameStateID uuid.UUID,
) error {
	players, err := s.roundService.GetAllPlayersByGameStateID(ctx, gameStateID)
	if err != nil {
		return err
	}

	for _, player := range players {
		message := "Game paused by host"
		err := s.updateClientAboutErr(ctx, player.ID, message)
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to send pause notification",
				slog.String("player_id", player.ID.String()),
				slog.Any("error", err))
		}
	}

	return nil
}

func (s *Subscriber) updateClientsAboutResume(
	ctx context.Context,
	pauseStatus service.PauseStatus,
	gameStateID uuid.UUID,
) error {
	players, err := s.roundService.GetAllPlayersByGameStateID(ctx, gameStateID)
	if err != nil {
		return err
	}

	for _, player := range players {
		message := "Game resumed"
		err := s.updateClientAboutErr(ctx, player.ID, message)
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to send resume notification",
				slog.String("player_id", player.ID.String()),
				slog.Any("error", err))
		}
	}

	return nil
}

func (s *Subscriber) restartStateMachineAfterResume(
	ctx context.Context,
	gameStateID uuid.UUID,
	state string,
	submitDeadline time.Time,
) error {
	s.logger.InfoContext(ctx, "restarting state machine after resume",
		slog.String("game_state_id", gameStateID.String()),
		slog.String("state", state),
		slog.Time("submit_deadline", submitDeadline))

	remaining := time.Until(submitDeadline)
	if remaining <= 0 {
		s.logger.WarnContext(ctx, "deadline already passed, not restarting state machine",
			slog.String("game_state_id", gameStateID.String()),
			slog.Duration("remaining", remaining))
		return nil
	}

	deps := s.NewStateDependencies()

	switch state {
	case "FibbingITQuestion":
		deps.Timings.ShowQuestionScreenFor = remaining
	case "FibbingItVoting":
		deps.Timings.ShowVotingScreenFor = remaining
	case "FibbingItReveal":
		deps.Timings.ShowRevealScreenFor = remaining
	case "FibbingItScoring":
		deps.Timings.ShowScoreScreenFor = remaining
	case "FibbingItWinner":
		deps.Timings.ShowWinnerScreenFor = remaining
	}

	var stateMachine statemachine.State
	var err error
	switch state {
	case "FibbingITQuestion":
		stateMachine, err = statemachine.NewQuestionState(gameStateID, false, deps)
	case "FibbingItVoting":
		stateMachine, err = statemachine.NewVotingState(gameStateID, deps)
	case "FibbingItReveal":
		stateMachine, err = statemachine.NewRevealState(gameStateID, deps)
	case "FibbingItScoring":
		stateMachine, err = statemachine.NewScoringState(gameStateID, deps)
	case "FibbingItWinner":
		stateMachine, err = statemachine.NewWinnerState(gameStateID, deps)
	default:
		s.logger.WarnContext(ctx, "cannot restart state machine for state",
			slog.String("state", state),
			slog.String("game_state_id", gameStateID.String()))
		return nil
	}

	if err != nil {
		s.logger.ErrorContext(ctx, "failed to create state machine",
			slog.Any("error", err),
			slog.String("state", state),
			slog.String("game_state_id", gameStateID.String()))
		return err
	}

	s.startStateMachineFromRequest(ctx, gameStateID, stateMachine)
	s.logger.InfoContext(ctx, "state machine restarted after resume",
		slog.String("game_state_id", gameStateID.String()),
		slog.String("state", state),
		slog.Duration("remaining_time", remaining))

	return nil
}

// TODO: Use HTML rendering for reactions instead of JSON toasts
func (s *Subscriber) updateClientAboutReaction(
	ctx context.Context,
	playerID uuid.UUID,
	reaction service.Reaction,
	senderNickname string,
) error {
	message := fmt.Sprintf("%s reacted with %s", senderNickname, reaction.Emoji)
	t := Toast{Message: message, Type: "info"}
	toastJSON, err := json.Marshal(t)
	if err != nil {
		return err
	}

	return s.websocket.Publish(ctx, playerID, toastJSON)
}
