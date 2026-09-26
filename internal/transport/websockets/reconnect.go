package websockets

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/invopop/ctxi18n"
	slogctx "github.com/veqryn/slog-context"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/store/db"
	"gitlab.com/hmajid2301/banterbus/internal/telemetry"
	"gitlab.com/hmajid2301/banterbus/internal/views/sections"
)

func (s Subscriber) Reconnect(ctx context.Context, playerID uuid.UUID) (bytes.Buffer, error) {
	tracer := otel.Tracer("banterbus-websocket")
	ctx = slogctx.Append(ctx, "player_id", playerID)
	ctx, span := telemetry.StartInternalSpan(ctx, tracer, "websocket.reconnect",
		attribute.String("game.player_id", playerID.String()),
		attribute.String("component", "websocket-reconnect"),
	)
	s.logger.DebugContext(ctx, "attempting to reconnect player")

	telemetry.AddPlayerConnectionAttributes(ctx, playerID.String(), "websocket", true, "")

	var buf bytes.Buffer

	player, err := s.playerService.GetPlayerByID(ctx, playerID)
	if err != nil {
		s.logger.WarnContext(ctx, "failed to get player locale for reconnection",
			slog.String("player_id", playerID.String()),
			slog.Any("error", err))
		ctx, _ = ctxi18n.WithLocale(ctx, s.config.App.DefaultLocale.String())
	} else if player.Locale.Valid {
		s.logger.DebugContext(ctx, "setting locale from player data",
			slog.String("player_id", playerID.String()),
			slog.String("locale", player.Locale.String))
		ctx, err = ctxi18n.WithLocale(ctx, player.Locale.String)
		if err != nil {
			s.logger.WarnContext(ctx, "failed to set locale from player data",
				slog.String("locale", player.Locale.String),
				slog.Any("error", err))
			ctx, _ = ctxi18n.WithLocale(ctx, s.config.App.DefaultLocale.String())
		}
	} else {
		s.logger.DebugContext(ctx, "player has no locale stored, using default",
			slog.String("player_id", playerID.String()),
			slog.String("default_locale", s.config.App.DefaultLocale.String()))
		ctx, _ = ctxi18n.WithLocale(ctx, s.config.App.DefaultLocale.String())
	}

	roomState, err := s.lobbyService.GetRoomState(ctx, playerID)
	if err != nil {
		telemetry.RecordBusinessLogicError(ctx, "get_room_state", err.Error(), telemetry.GameContext{
			PlayerID: &playerID,
		})
		if errors.Is(err, service.ErrPlayerNotInGame) {
			s.logger.WarnContext(ctx, "reconnection attempt for player not in any game",
				slog.String("player_id", playerID.String()))
			return buf, errors.New("You are not currently in any game. Please join a game first.")
		}
		return buf, fmt.Errorf("Failed to reconnect to game: %v", err)
	}

	span.AddEvent("room_state", trace.WithAttributes(attribute.String("room_state", roomState.String())))
	telemetry.AddRoomStateAttributes(ctx, roomState.String(), "", 0)

	buf, err = s.reconnectOnRoomState(ctx, roomState, playerID)
	if err != nil {
		return buf, err
	}

	if buf.Len() > 0 {
		bufPreview := buf.String()
		if len(bufPreview) > 500 {
			bufPreview = bufPreview[:500]
		}
		s.logger.DebugContext(ctx, "reconnect buffer preview",
			slog.String("player_id", playerID.String()),
			slog.Int("buffer_size", buf.Len()),
			slog.String("preview", bufPreview))
	}

	span.AddEvent("trying_to_reconnect", trace.WithAttributes(attribute.Bool("reconnected", err == nil)))
	return buf, err
}

func (s Subscriber) reconnectOnRoomState(
	ctx context.Context,
	roomState db.RoomState,
	playerID uuid.UUID,
) (bytes.Buffer, error) {
	var buf bytes.Buffer
	var component templ.Component
	var err error

	switch roomState {
	case db.Created:
		lobby, err := s.lobbyService.GetLobby(ctx, playerID)
		if err != nil {
			clientErr := s.updateClientAboutErr(ctx, playerID, "Failed to reconnect to game")
			return buf, errors.Join(clientErr, err)
		}

		var mePlayer service.LobbyPlayer
		for _, player := range lobby.Players {
			if player.ID == playerID {
				mePlayer = player
			}
		}

		component = sections.Lobby(lobby.Code, lobby.Players, mePlayer, s.rules)
	case db.Playing:
		component, err = s.reconnectToPlayingGame(ctx, playerID)
		if err != nil {
			return buf, err
		}
	case db.Paused:
		return buf, errors.New("cannot reconnect game to paused game, as this is not implemented")
	case db.Abandoned:
		return buf, errors.New("cannot reconnect game is abandoned")
	case db.Finished:
		component, err = s.reconnectToPlayingGame(ctx, playerID)
		if err != nil {
			return buf, err
		}
	default:
		return buf, fmt.Errorf("unknown room state: %s", roomState)
	}

	err = component.Render(ctx, &buf)
	if err != nil {
		return buf, err
	}
	return buf, nil
}

func (s Subscriber) reconnectToPlayingGame(ctx context.Context, playerID uuid.UUID) (templ.Component, error) {
	var component templ.Component
	gameState, err := s.roundService.GetGameState(ctx, playerID)
	if err != nil {
		clientErr := s.updateClientAboutErr(ctx, playerID, "Failed to reconnect to game")
		return component, errors.Join(clientErr, err)
	}

	switch gameState {
	case db.FibbingITQuestion:
		question, err := s.roundService.GetQuestionState(ctx, playerID)
		if err != nil {
			clientErr := s.updateClientAboutErr(ctx, playerID, "Failed to reconnect to game")
			return component, errors.Join(clientErr, err)
		}

		var currentPlayer service.PlayerWithRole
		for _, player := range question.Players {
			if player.ID == playerID {
				currentPlayer = player
				break
			}
		}

		showRole := false
		component = sections.Question(question, currentPlayer, showRole)
	case db.FibbingItVoting:
		voting, err := s.roundService.GetVotingState(ctx, playerID)
		if err != nil {
			clientErr := s.updateClientAboutErr(ctx, playerID, "Failed to reconnect to game")
			return component, errors.Join(clientErr, err)
		}

		var currentPlayer service.PlayerWithVoting
		for _, player := range voting.Players {
			if player.ID == playerID {
				currentPlayer = player
				break
			}
		}

		component = sections.Voting(voting, currentPlayer)
	case db.FibbingItReveal:
		reveal, err := s.roundService.GetRevealState(ctx, playerID)
		if err != nil {
			clientErr := s.updateClientAboutErr(ctx, playerID, "Failed to reconnect to game")
			return component, errors.Join(clientErr, err)
		}
		component = sections.Reveal(reveal)
	case db.FibbingItScoring:
		scoring := service.Scoring{
			GuessedFibber:      s.config.Scoring.GuessFibber,
			FibberEvadeCapture: s.config.Scoring.FibberEvadeCapture,
		}

		score, err := s.roundService.GetScoreState(ctx, scoring, playerID)
		if err != nil {
			clientErr := s.updateClientAboutErr(ctx, playerID, "Failed to reconnect to game")
			return component, errors.Join(clientErr, err)
		}

		var currentPlayer service.PlayerWithScoring
		maxScore := 0
		for _, player := range score.Players {
			if player.ID == playerID {
				currentPlayer = player
			}
			if player.Score > maxScore {
				maxScore = player.Score
			}
		}

		component = sections.Score(score, currentPlayer, maxScore)
	case db.FibbingItWinner:
		state, err := s.roundService.GetWinnerState(ctx, playerID)
		if err != nil {
			clientErr := s.updateClientAboutErr(ctx, playerID, "Failed to reconnect to game")
			return component, errors.Join(clientErr, err)
		}

		maxScore := 0
		for _, player := range state.Players {
			if player.Score > maxScore {
				maxScore = player.Score
			}
		}
		component = sections.Winner(state, maxScore)
	default:
		return component, fmt.Errorf("unknown game state: %s", gameState)
	}

	return component, nil
}
