package websockets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"
	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"
	"github.com/gofrs/uuid/v5"
	"github.com/invopop/ctxi18n"
	"github.com/invopop/ctxi18n/i18n"
	"github.com/redis/go-redis/v9"
	slogctx "github.com/veqryn/slog-context"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"

	"gitlab.com/hmajid2301/banterbus/internal/config"
	"gitlab.com/hmajid2301/banterbus/internal/quiz"
	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/statemachine"
	"gitlab.com/hmajid2301/banterbus/internal/telemetry"
)

type Subscriber struct {
	lobbyService    LobbyServicer
	playerService   PlayerServicer
	roundService    RoundServicer
	logger          *slog.Logger
	handlerRegistry *HandlerRegistry
	websocket       Websocketer
	config          config.Config
	rules           templ.Component
	stateMachines   stateMachineController
	quiz            *quizRuntime
}

// stateMachineController narrows statemachine.Manager so handler tests can fake starts.
type stateMachineController interface {
	Start(ctx context.Context, gameStateID uuid.UUID, state statemachine.State)
	Stop(ctx context.Context, gameStateID uuid.UUID)
	CancelAll(ctx context.Context)
	Wait(ctx context.Context, timeout time.Duration) bool
}

type Websocketer interface {
	Subscribe(ctx context.Context, playerID uuid.UUID, subscriptionID string) <-chan *redis.Message
	Publish(ctx context.Context, playerID uuid.UUID, msg []byte) error
	Unsubscribe(subscriptionID string) (bool, error)
}

type message struct {
	MessageType string            `json:"message_type"`
	Headers     map[string]string `json:"headers,omitempty"`
	Trace       *TraceContext     `json:"_trace,omitempty"`
	TestContext *TestContext      `json:"test_context,omitempty"`
}

type TraceContext struct {
	TraceID string `json:"traceId"`
	SpanID  string `json:"spanId"`
}

type TestContext struct {
	TestName string `json:"testName"`
	TestID   string `json:"testId"`
}

var errConnectionClosed = errors.New("connection closed")

var errOriginRejected = errors.New("origin rejected")

// disconnectCleanupTimeout bounds the detached cleanup work after a socket closes.
const disconnectCleanupTimeout = 5 * time.Second

func isConnectionError(err error) bool {
	if err == nil {
		return false
	}

	errStr := err.Error()
	return strings.Contains(errStr, "broken pipe") ||
		strings.Contains(errStr, "connection reset") ||
		strings.Contains(errStr, "use of closed network connection") ||
		strings.Contains(errStr, "write: connection refused") ||
		strings.Contains(errStr, "use of reserved op code")
}

func NewSubscriber(
	lobbyService LobbyServicer,
	playerService PlayerServicer,
	roundService RoundServicer,
	logger *slog.Logger,
	websocket Websocketer,
	config config.Config,
	rules templ.Component,
	shutdownCtx context.Context,
) *Subscriber {
	baseMiddleware := NewChain(
		RecoveryMiddleware(),
		LoggingMiddleware(),
		AuthMiddleware(),
	)

	registry := NewHandlerRegistry(baseMiddleware...)

	s := &Subscriber{
		lobbyService:    lobbyService,
		playerService:   playerService,
		roundService:    roundService,
		logger:          logger,
		handlerRegistry: registry,
		websocket:       websocket,
		config:          config,
		rules:           rules,
		stateMachines:   statemachine.NewManager(shutdownCtx, logger),
	}

	s.registerHandlers()
	return s
}

func (s *Subscriber) registerHandlers() {
	s.handlerRegistry.Register("create_room", WSHandlerAdapter(func() WSHandler { return &CreateRoom{} }))
	s.handlerRegistry.Register("join_lobby", WSHandlerAdapter(func() WSHandler { return &JoinLobby{} }))
	s.handlerRegistry.Register("start_game", WSHandlerAdapter(func() WSHandler { return &StartGame{} }))
	s.handlerRegistry.Register("kick_player", WSHandlerAdapter(func() WSHandler { return &KickPlayer{} }))
	s.handlerRegistry.Register(
		"update_player_nickname",
		WSHandlerAdapter(func() WSHandler { return &UpdateNickname{} }),
	)
	s.handlerRegistry.Register(
		"generate_new_avatar",
		WSHandlerAdapter(func() WSHandler { return &GenerateNewAvatar{} }),
	)
	s.handlerRegistry.Register(
		"toggle_player_is_ready",
		WSHandlerAdapter(func() WSHandler { return &TogglePlayerIsReady{} }),
	)

	s.handlerRegistry.Register("submit_answer", WSHandlerAdapter(func() WSHandler { return &SubmitAnswer{} }))
	s.handlerRegistry.Register(
		"toggle_answer_is_ready",
		WSHandlerAdapter(func() WSHandler { return &ToggleAnswerIsReady{} }),
	)
	s.handlerRegistry.Register("submit_vote", WSHandlerAdapter(func() WSHandler { return &SubmitVote{} }))
	s.handlerRegistry.Register(
		"toggle_voting_is_ready",
		WSHandlerAdapter(func() WSHandler { return &ToggleVotingIsReady{} }),
	)
	s.handlerRegistry.Register("pause_game", WSHandlerAdapter(func() WSHandler { return &PauseGame{} }))
	s.handlerRegistry.Register("resume_game", WSHandlerAdapter(func() WSHandler { return &ResumeGame{} }))
	s.handlerRegistry.Register("send_reaction", WSHandlerAdapter(func() WSHandler { return &SendReaction{} }))
	s.handlerRegistry.Register("quiz_join", WSHandlerAdapter(func() WSHandler { return &QuizJoin{} }))
	s.handlerRegistry.Register("quiz_answer", WSHandlerAdapter(func() WSHandler { return &QuizAnswer{} }))
}

func (s *Subscriber) Subscribe(r *http.Request, w http.ResponseWriter) (err error) {
	ctx := r.Context()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // Ensure context is cancelled to prevent resource leaks
	start := time.Now()

	telemetry.IncrementActiveConnections()
	defer telemetry.DecrementActiveConnections()

	defer func() {
		latencyInSeconds := float64(time.Since(start).Seconds())
		err = telemetry.RecordConnectionDuration(ctx, latencyInSeconds)
		if err != nil {
			s.logger.WarnContext(ctx, "failed to record connection time metric", slog.Any("error", err))
		}
	}()

	tracer := otel.Tracer("banterbus-websocket")
	connectionID := uuid.Must(uuid.NewV4()).String()
	ctx, span := tracer.Start(
		ctx,
		"websocket.subscribe",
		trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(
			semconv.NetworkTransportKey.String("tcp"),
			semconv.NetworkTypeKey.String("ipv4"),
			semconv.NetworkProtocolName("websocket"),
			attribute.String("component", "websocket-subscriber"),
			attribute.String("connection.id", connectionID),
		),
	)

	locale := s.config.App.DefaultLocale.String()
	cookie, err := r.Cookie("locale")
	if err == nil {
		locale = cookie.Value
	}

	span.AddEvent("add_locale")
	ctx, err = ctxi18n.WithLocale(ctx, locale)
	if err != nil {
		span.AddEvent("failed_to_set_locale")
		s.logger.ErrorContext(
			ctx,
			"failed to set locale",
			slog.String("locale", locale),
			slog.Any("error", err),
		)

		ctx, err = ctxi18n.WithLocale(ctx, s.config.App.DefaultLocale.String())
		if err != nil {
			s.logger.ErrorContext(
				ctx,
				"failed to set locale to default",
				slog.String("locale", locale),
				slog.Any("error", err),
			)
		}
	}

	var component bytes.Buffer
	var playerID uuid.UUID

	cookie, err = r.Cookie("player_id")
	if err != nil {
		span.AddEvent("no_cookie_found")
		cookie = setPlayerIDCookie()
		http.SetCookie(w, cookie)
	} else {
		playerID, err = uuid.FromString(cookie.Value)
		if err != nil {
			cancel()
			return err
		}

		err = telemetry.IncrementReconnectionCount(ctx)
		if err != nil {
			s.logger.WarnContext(ctx, "failed to increment reconnection count", slog.Any("error", err))
		}

		// INFO: quiz players are in memory, not fibber rooms; a failed fibber
		// reconnect would otherwise replace their cookie and lose their score.
		if _, inQuiz := s.quizSession(playerID); !inQuiz && s.config.App.AutoReconnect {
			component, err = s.Reconnect(ctx, playerID)
			if err != nil {
				s.logger.WarnContext(ctx, "failed to reconnect", slog.Any("error", err))
				cookie = setPlayerIDCookie()
				http.SetCookie(w, cookie)
			}
		}
	}

	playerID, err = uuid.FromString(cookie.Value)
	if err != nil {
		cancel()
		return err
	}

	span.SetAttributes(attribute.String("player_id", playerID.String()))
	_, inQuiz := s.quizSession(playerID)
	if !inQuiz {
		err = s.playerService.UpdateLocale(ctx, playerID, locale)
	}
	if !inQuiz && err != nil {
		s.logger.WarnContext(
			ctx,
			"failed to update player locale",
			slog.Any("error", err),
			slog.String("locale", locale),
			slog.String("player_id", playerID.String()),
		)
	}

	// Validate WebSocket origin to prevent CSWSH attacks
	origin := r.Header.Get("Origin")
	if origin != "" {
		host := r.Host
		if host == "" {
			host = r.Header.Get("Host")
		}

		// Check if origin matches host
		validOrigin := false
		if strings.HasPrefix(origin, "http://"+host) ||
			strings.HasPrefix(origin, "https://"+host) {
			validOrigin = true
		}

		// Allow configured trusted origins for development
		trustedOrigins := []string{
			"http://localhost:3000",
			"http://localhost:8080",
			"http://127.0.0.1:3000",
			"http://127.0.0.1:8080",
		}

		if !validOrigin {
			for _, trusted := range trustedOrigins {
				if origin == trusted {
					validOrigin = true
					break
				}
			}
		}

		if !validOrigin {
			s.logger.WarnContext(ctx, "rejected websocket connection from untrusted origin",
				slog.String("origin", origin),
				slog.String("host", host))
			s.recordHandshakeFailure(ctx, errOriginRejected)
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
	}

	h := ws.HTTPUpgrader{
		Header: w.Header(),
	}
	connection, _, _, err := h.Upgrade(r, w)
	if err != nil {
		span.AddEvent("connection_ws_upgrade_failed")
		s.logger.WarnContext(ctx, "websocket upgrade failed", slog.Any("error", err))
		s.recordHandshakeFailure(ctx, err)

		cancel()
		return err
	}
	span.AddEvent("connection_ws_upgraded")
	err = telemetry.IncrementSubscribers(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "failed to increment counter", slog.Any("error", err))
	}

	subscribeCh := s.websocket.Subscribe(ctx, playerID, connectionID)
	client := newClient(connection, playerID, subscribeCh, connectionID)
	client.remoteIP = quiz.ClientIP(r.RemoteAddr, r.Header.Get("X-Forwarded-For"))

	// INFO: Send the reconnection message to the client if they should reconnect.
	if component.Len() > 0 {
		err = s.websocket.Publish(ctx, playerID, component.Bytes())
	}
	if inQuiz {
		s.quizConnect(ctx, playerID)
	}

	var wg sync.WaitGroup
	wg.Add(1)

	defer func() {
		s.logger.InfoContext(ctx, "websocket connection closed",
			slog.String("player_id", playerID.String()),
		)
		cancel()

		wg.Wait()

		lastConnection, closeErr := s.websocket.Unsubscribe(connectionID)
		if closeErr != nil {
			s.logger.WarnContext(ctx, "failed to close websocket subscription", slog.Any("error", closeErr))
		}

		// INFO: Disconnect cleanup belongs to the player's last connection, not a sibling tab.
		// Quiz players stay joined; they are only marked disconnected.
		if lastConnection && !s.quizDisconnect(playerID) {
			cleanupCtx, cleanupCancel := context.WithTimeout(
				context.WithoutCancel(ctx),
				disconnectCleanupTimeout,
			)

			var lobby service.Lobby
			lobby, err = s.lobbyService.HandlePlayerDisconnect(cleanupCtx, playerID)
			if err != nil {
				s.logger.WarnContext(cleanupCtx, "failed to handle player disconnect",
					slog.String("player_id", playerID.String()),
					slog.Any("error", err))
			} else if len(lobby.Players) > 0 {
				broadcastErr := s.updateClientsAboutLobby(cleanupCtx, lobby)
				if broadcastErr != nil {
					s.logger.WarnContext(cleanupCtx, "failed to broadcast lobby after disconnect",
						slog.String("player_id", playerID.String()),
						slog.Any("error", broadcastErr))
				}
			}

			cleanupCancel()
		}

		err = connection.Close()
		if err != nil {
			s.logger.WarnContext(ctx, "failed to close connection", slog.Any("error", err))
		}

		telemetry.DecrementActiveConnections()
	}()

	span.SetStatus(codes.Ok, "subscribed_successfully")
	span.End()

	telemetry.IncrementActiveConnections()

	go func() {
		defer wg.Done()
		s.handleMessages(ctx, cancel, client)
	}()

	return s.pumpMessages(ctx, cancel, connection, client.messagesCh, playerID)
}

// INFO: Ends when the context is done or the subscription channel is closed.
func (s *Subscriber) pumpMessages(
	ctx context.Context,
	cancel context.CancelFunc,
	connection net.Conn,
	messagesCh <-chan *redis.Message,
	playerID uuid.UUID,
) error {
	for {
		select {
		case msg, ok := <-messagesCh:
			if !ok {
				s.logger.DebugContext(ctx, "pubsub subscription closed, stopping message pump",
					slog.String("player_id", playerID.String()))
				cancel()
				return nil
			}

			start := time.Now()
			err := s.sendMessageWithRetry(ctx, connection, []byte(msg.Payload), playerID, 3)
			if err != nil {
				if isConnectionError(err) {
					s.logger.DebugContext(ctx, "client connection closed, stopping message loop",
						slog.String("player_id", playerID.String()))
					cancel()
					return nil
				}

				s.logger.ErrorContext(ctx, "failed to write message after retries", slog.Any("error", err))

				err = telemetry.IncrementMessageSentError(ctx)
				if err != nil {
					s.logger.WarnContext(ctx, "failed to increment message sent err", slog.Any("error", err))
				}
			} else {
				err = telemetry.IncrementMessageSent(ctx)
				if err != nil {
					s.logger.WarnContext(ctx, "failed to increment message sent", slog.Any("error", err))
				}

				err = telemetry.RecordMessageSendLatency(ctx, time.Since(start).Seconds())
				if err != nil {
					s.logger.WarnContext(ctx, "failed to record send latency", slog.Any("error", err))
				}
			}
		case <-ctx.Done():
			s.logger.DebugContext(ctx, "subscribe context done", slog.String("player_id", playerID.String()))
			cancel()
			return ctx.Err()
		}
	}
}

func (s *Subscriber) recordHandshakeFailure(ctx context.Context, err error) {
	metricErr := telemetry.IncrementHandshakeFailures(ctx, telemetry.ClassifyHandshakeError(err))
	if metricErr != nil {
		s.logger.WarnContext(ctx, "failed to increment handshake failure", slog.Any("error", metricErr))
	}
}

func setPlayerIDCookie() *http.Cookie {
	playerID, err := uuid.NewV7()
	if err != nil {
		// Fallback to NewV4 if NewV7 fails
		playerID = uuid.Must(uuid.NewV4())
	}

	cookie := &http.Cookie{
		Name:     "player_id",
		Value:    playerID.String(),
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
		Expires:  time.Now().Add(time.Hour),
	}
	return cookie
}

func (s *Subscriber) handleMessages(ctx context.Context, cancel context.CancelFunc, client *Client) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
			var err error
			ctx, err = s.handleMessage(ctx, client)
			if err != nil {
				if errors.Is(err, errConnectionClosed) || isConnectionError(err) {
					s.logger.DebugContext(ctx, "client connection closed, stopping message handler",
						slog.String("player_id", client.playerID.String()))
					cancel()
					return
				}

				s.logger.ErrorContext(
					ctx,
					"failed to handle message",
					slog.Any("error", err),
					slog.String("player_id", client.playerID.String()),
				)
				err := telemetry.IncrementMessageReceivedError(ctx)
				if err != nil {
					s.logger.WarnContext(
						ctx,
						"failed to increment message received error metric",
						slog.Any("error", err),
					)
				}

				telemetry.RecordWebSocketError(ctx)
			}
		}
	}
}

func (s *Subscriber) handleMessage(ctx context.Context, client *Client) (context.Context, error) {
	start := time.Now()
	messageStatus := "success"
	ctx = slogctx.Append(ctx, "player_id", client.playerID.String())

	hdr, r, err := wsutil.NextReader(client.connection, ws.StateServerSide)
	if err != nil {
		if err == io.EOF {
			return ctx, errConnectionClosed
		} else if opErr, ok := err.(*net.OpError); ok && opErr.Err.Error() == "use of closed network connection" {
			return ctx, errConnectionClosed
		} else if isConnectionError(err) {
			return ctx, errConnectionClosed
		}

		return ctx, fmt.Errorf("failed to get next message: %w", err)
	}

	if hdr.OpCode == ws.OpClose {
		return ctx, errConnectionClosed
	}

	data, err := io.ReadAll(r)
	if err != nil {
		return ctx, fmt.Errorf("failed to read message: %w", err)
	}

	return s.handleMessageData(ctx, client, data, start, messageStatus)
}

func (s *Subscriber) sendMessageWithRetry(
	ctx context.Context,
	connection net.Conn,
	data []byte,
	playerID uuid.UUID,
	maxRetries int,
) error {
	var lastErr error

	for attempt := 0; attempt <= maxRetries; attempt++ {
		err := wsutil.WriteServerText(connection, data)
		if err == nil {
			if attempt > 0 {
				s.logger.DebugContext(ctx, "message sent successfully after retry",
					slog.String("player_id", playerID.String()),
					slog.Int("attempt", attempt+1))
			}
			return nil
		}

		if isConnectionError(err) {
			return err
		}

		lastErr = err
		if attempt < maxRetries {
			s.logger.WarnContext(ctx, "failed to send message, retrying",
				slog.String("player_id", playerID.String()),
				slog.Int("attempt", attempt+1),
				slog.Int("max_retries", maxRetries),
				slog.Any("error", err))

			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Millisecond * time.Duration(50*(attempt+1))):
			}
		}
	}

	s.logger.ErrorContext(ctx, "failed to send message after all retries",
		slog.String("player_id", playerID.String()),
		slog.Int("max_retries", maxRetries),
		slog.Any("error", lastErr))

	return lastErr
}

func (s *Subscriber) handleMessageData(
	ctx context.Context,
	client *Client,
	data []byte,
	start time.Time,
	messageStatus string,
) (context.Context, error) {

	// Debug log every inbound WebSocket request
	s.logger.DebugContext(ctx, "websocket request inbound",
		slog.String("player_id", client.playerID.String()),
		slog.Int("data_size", len(data)),
	)

	var message message
	err := json.Unmarshal(data, &message)
	s.logger.DebugContext(ctx, "received message", slog.String("message_type", message.MessageType))

	if err != nil {
		messageStatus = "fail_unmarshal_message"
		return ctx, fmt.Errorf("failed to unmarshal message: %w", err)
	}

	tracer := otel.Tracer("banterbus-websocket")
	var span trace.Span

	messageCtx := trace.ContextWithSpanContext(ctx, trace.SpanContext{})

	if message.Trace != nil && message.Trace.TraceID != "" {
		if len(message.Trace.TraceID) == 32 {
			traceID, err := trace.TraceIDFromHex(message.Trace.TraceID)
			if err == nil && len(message.Trace.SpanID) == 16 {
				spanID, err := trace.SpanIDFromHex(message.Trace.SpanID)
				if err == nil {
					spanCtx := trace.NewSpanContext(trace.SpanContextConfig{
						TraceID:    traceID,
						SpanID:     spanID,
						TraceFlags: trace.FlagsSampled,
					})
					messageCtx = trace.ContextWithSpanContext(ctx, spanCtx)
				}
			}
		}

		messageCtx, span = tracer.Start(messageCtx, fmt.Sprintf("ws.%s", message.MessageType),
			trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(
				semconv.MessagingOperationName("process"),
				semconv.MessagingSystemKey.String("websocket"),
				attribute.String("messaging.message.type", message.MessageType),
				attribute.String("component", "websocket-handler"),
				attribute.String("trace.source", "websocket"),
				attribute.String("connection.id", client.connectionID),
				attribute.String("player.id", client.playerID.String()),
				semconv.MessagingMessageBodySize(len(data)),
			),
		)
	} else {
		messageCtx, span = tracer.Start(messageCtx, fmt.Sprintf("ws.%s", message.MessageType),
			trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(
				semconv.MessagingOperationName("process"),
				semconv.MessagingSystemKey.String("websocket"),
				attribute.String("messaging.message.type", message.MessageType),
				attribute.String("component", "websocket-handler"),
				attribute.String("trace.source", "backend"),
				attribute.String("connection.id", client.connectionID),
				attribute.String("player.id", client.playerID.String()),
				semconv.MessagingMessageBodySize(len(data)),
			),
		)
	}

	ctx = messageCtx

	defer func() {
		latencyMs := float64(time.Since(start).Milliseconds())
		err = telemetry.RecordRequestLatency(ctx, latencyMs, message.MessageType, messageStatus)
		if err != nil {
			s.logger.WarnContext(ctx, "failed to record latency metric", slog.Any("error", err))
		}
		span.End()
	}()

	err = telemetry.IncrementMessageReceived(ctx, message.MessageType)
	if err != nil {
		s.logger.WarnContext(ctx, "failed to increment message type metric", slog.Any("error", err))
	}

	telemetry.AddMessagingAttributes(ctx, message.MessageType, "process", len(data))
	telemetry.AddWebSocketMetrics(ctx, message.MessageType, len(data), 1, "unicast")

	span.SetAttributes(attribute.String("message_type", message.MessageType))

	if client.playerID != uuid.Nil {
		ctx = telemetry.AddPlayerToBaggage(ctx, client.playerID)
		span.SetAttributes(attribute.String("game.player_id", client.playerID.String()))
	}

	s.logger.DebugContext(ctx, "handling message", slog.String("message_type", message.MessageType))

	ctx = context.WithValue(ctx, "raw_json", data)

	err = s.handlerRegistry.Handle(message.MessageType, ctx, client, s)
	if err != nil {
		var handlerNotFoundErr ErrHandlerNotFound
		if errors.As(err, &handlerNotFoundErr) {
			messageStatus = "fail_matching_handler"
			telemetry.RecordHandlerError(ctx, message.MessageType, err, map[string]interface{}{
				"error_type":   "handler_not_found",
				"message_type": message.MessageType,
			})
		} else {
			var validationErr ErrValidation
			if errors.As(err, &validationErr) {
				messageStatus = "fail_validate"

				telemetry.RecordValidationError(ctx, message.MessageType, validationErr.Err.Error(), "")
				telemetry.RecordValidationErrorMetric(ctx)
				translatedError := translateValidationError(ctx, validationErr.Err.Error())
				webSocketErr := s.updateClientAboutErr(ctx, client.playerID, translatedError)
				if webSocketErr != nil {
					return ctx, errors.Join(err, webSocketErr)
				}
			} else {
				messageStatus = "fail_handler"
				telemetry.RecordHandlerError(ctx, message.MessageType, err, map[string]interface{}{
					"error_type":   "general_handler_error",
					"message_type": message.MessageType,
				})
			}
		}
		return ctx, fmt.Errorf("error in handler function: %w", err)
	}

	s.logger.DebugContext(ctx, "finished handling request")
	span.SetStatus(codes.Ok, "handle_message_successful")
	return ctx, nil
}

func translateValidationError(ctx context.Context, errMsg string) string {
	switch {
	case strings.Contains(errMsg, "player_nickname is required"):
		return i18n.T(ctx, "validation.player_nickname_required")
	case strings.Contains(errMsg, "room_code is required"):
		return i18n.T(ctx, "validation.room_code_required")
	case strings.Contains(errMsg, "game_name is required"):
		return i18n.T(ctx, "validation.game_name_required")
	case strings.Contains(errMsg, "answer is required"):
		return i18n.T(ctx, "validation.answer_required")
	case strings.Contains(errMsg, "player_nickname_to_kick is required"):
		return i18n.T(ctx, "validation.player_nickname_to_kick_required")
	case strings.Contains(errMsg, "player nickname is required"):
		return i18n.T(ctx, "validation.player_nickname_required_voting")
	default:
		return errMsg
	}
}

func (s *Subscriber) NewStateDependencies() *statemachine.StateDependencies {
	timings := s.config.Timings

	return &statemachine.StateDependencies{
		RoundService:  s.roundService,
		ClientUpdater: s,
		Transitioner:  s,
		Logger:        s.logger,
		Timings: statemachine.Timings{
			ShowQuestionScreenFor: timings.ShowQuestionScreenFor,
			ShowVotingScreenFor:   timings.ShowVotingScreenFor,
			ShowRevealScreenFor:   timings.ShowRevealScreenFor,
			ShowScoreScreenFor:    timings.ShowScoreScreenFor,
			ShowWinnerScreenFor:   timings.ShowWinnerScreenFor,
		},
		Scoring: service.Scoring{
			GuessedFibber:      s.config.Scoring.GuessFibber,
			FibberEvadeCapture: s.config.Scoring.FibberEvadeCapture,
		},
	}
}

func (s *Subscriber) Publish(ctx context.Context, playerID uuid.UUID, message []byte) error {
	return s.websocket.Publish(ctx, playerID, message)
}

func (s *Subscriber) startStateMachineFromRequest(
	ctx context.Context,
	gameStateID uuid.UUID,
	state statemachine.State,
) {
	stateCtx := telemetry.PropagateContext(ctx)
	s.logger.DebugContext(stateCtx, "starting state machine on detached request context",
		slog.String("game_state_id", gameStateID.String()),
		slog.Bool("request_ctx_cancelled", ctx.Err() != nil))
	s.stateMachines.Start(stateCtx, gameStateID, state)
}

// StartStateMachine starts under the caller's context; request handlers use
// startStateMachineFromRequest instead.
func (s *Subscriber) StartStateMachine(ctx context.Context, gameStateID uuid.UUID, state statemachine.State) {
	s.stateMachines.Start(ctx, gameStateID, state)
}

func (s *Subscriber) stopStateMachine(ctx context.Context, gameStateID uuid.UUID) {
	s.stateMachines.Stop(ctx, gameStateID)
}

func (s *Subscriber) CancelAllStateMachines(ctx context.Context) {
	s.stateMachines.CancelAll(ctx)
}

func (s *Subscriber) WaitForStateMachines(ctx context.Context, timeout time.Duration) bool {
	return s.stateMachines.Wait(ctx, timeout)
}
