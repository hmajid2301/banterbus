package websockets

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/invopop/ctxi18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"gitlab.com/hmajid2301/banterbus/internal"
	"gitlab.com/hmajid2301/banterbus/internal/service"
)

func newCaptureSubscriber(
	roundService RoundServicer,
	websocket Websocketer,
) (*Subscriber, *bytes.Buffer) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	return &Subscriber{
		roundService: roundService,
		logger:       logger,
		websocket:    websocket,
	}, &logs
}

func startRecordingSpan(
	t *testing.T,
	ctx context.Context,
) (context.Context, trace.Span, *tracetest.SpanRecorder) {
	t.Helper()

	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })

	ctx, span := provider.Tracer("user-content-leak-test").Start(ctx, "user-content-leak-test")
	return ctx, span, recorder
}

func recordedSpanAttributes(spans []sdktrace.ReadOnlySpan) map[string][]string {
	attrs := make(map[string][]string)
	for _, span := range spans {
		for _, attr := range span.Attributes() {
			key := string(attr.Key)
			attrs[key] = append(attrs[key], attr.Value.Emit())
		}
	}
	return attrs
}

func assertNoContentInAttributes(t *testing.T, attrs map[string][]string, secret string) {
	t.Helper()

	for key, values := range attrs {
		for _, value := range values {
			assert.NotContainsf(t, value, secret, "span attribute %q leaked user content", key)
		}
	}
}

func TestSubmitAnswerDoesNotLeakAnswerToLogsOrSpans(t *testing.T) {
	t.Parallel()

	internal.InitializeLocales()
	ctx, err := ctxi18n.WithLocale(t.Context(), "en-GB")
	require.NoError(t, err)

	const secretAnswer = "secret-answer-9f3c2b"
	playerID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))

	roundService := &stubRoundServicer{
		submitAnswer: func(context.Context, uuid.UUID, string, time.Time) error { return nil },
	}
	sub, logs := newCaptureSubscriber(roundService, &captureWebsocketer{})

	ctx, span, recorder := startRecordingSpan(t, ctx)

	handler := &SubmitAnswer{Answer: secretAnswer}
	require.NoError(t, handler.Handle(ctx, &Client{playerID: playerID}, sub))
	span.End()

	assert.NotContains(t, logs.String(), secretAnswer, "answer text leaked into logs")

	attrs := recordedSpanAttributes(recorder.Ended())
	assertNoContentInAttributes(t, attrs, secretAnswer)
	assert.Contains(t, attrs["answer.player_id"], playerID.String(), "player id must remain for debugging")
	assert.NotEmpty(t, attrs["answer.length_bucket"], "answer length bucket must be recorded")
}

func TestSubmitVoteDoesNotLeakVotedNicknameToLogsOrSpans(t *testing.T) {
	t.Parallel()

	internal.InitializeLocales()
	ctx, err := ctxi18n.WithLocale(t.Context(), "en-GB")
	require.NoError(t, err)

	const secretNickname = "secret-nickname-7a1b"
	playerID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))
	gameStateID := uuid.Must(uuid.NewV4())

	for _, tc := range []struct {
		name    string
		svcErr  error
		voteFns func(context.Context, uuid.UUID, string, time.Time) (service.VotingState, error)
	}{
		{
			name:   "accepted vote",
			svcErr: nil,
			voteFns: func(context.Context, uuid.UUID, string, time.Time) (service.VotingState, error) {
				return service.VotingState{GameStateID: gameStateID}, nil
			},
		},
		{
			name:   "rejected vote",
			svcErr: service.ErrPlayerNotFound,
			voteFns: func(context.Context, uuid.UUID, string, time.Time) (service.VotingState, error) {
				return service.VotingState{}, service.ErrPlayerNotFound
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			roundService := &stubRoundServicer{submitVote: tc.voteFns}
			sub, logs := newCaptureSubscriber(roundService, &captureWebsocketer{})

			ctx, span, recorder := startRecordingSpan(t, ctx)

			handler := &SubmitVote{VotedPlayerNickname: secretNickname}
			err := handler.Handle(ctx, &Client{playerID: playerID}, sub)
			span.End()

			if tc.svcErr != nil {
				require.ErrorIs(t, err, tc.svcErr)
			} else {
				require.NoError(t, err)
			}

			assert.NotContains(t, logs.String(), secretNickname, "voted nickname leaked into logs")
			assertNoContentInAttributes(t, recordedSpanAttributes(recorder.Ended()), secretNickname)
		})
	}
}

func TestInboundMessageLogDoesNotDumpRawPayload(t *testing.T) {
	t.Parallel()

	const secretAnswer = "secret-answer-9f3c2b"

	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	sub := &Subscriber{
		logger:          logger,
		handlerRegistry: NewHandlerRegistry(),
	}

	playerID := uuid.Must(uuid.NewV4())
	payload := []byte(`{"message_type":"unknown_type","answer":"` + secretAnswer + `"}`)

	_, _ = sub.handleMessageData(t.Context(), &Client{playerID: playerID}, payload, time.Now(), "ok")

	assert.NotContains(t, logs.String(), secretAnswer, "raw inbound payload leaked into logs")
	assert.Contains(t, logs.String(), "unknown_type", "message type must remain for debugging")
}
