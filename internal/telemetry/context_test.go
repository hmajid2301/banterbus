package telemetry_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"gitlab.com/hmajid2301/banterbus/internal/telemetry"
)

func TestAddAnswerAttributesRedactsAnswerText(t *testing.T) {
	t.Parallel()

	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() { _ = provider.Shutdown(t.Context()) })

	ctx, span := provider.Tracer("answer-attributes-test").Start(t.Context(), "answer-attributes-test")

	const secretAnswer = "secret-answer-9f3c2b"
	telemetry.AddAnswerAttributes(ctx, "player-1", secretAnswer, true, nil, "")
	span.End()

	require.Len(t, recorder.Ended(), 1)

	attrs := make(map[string]string)
	for _, attr := range recorder.Ended()[0].Attributes() {
		attrs[string(attr.Key)] = attr.Value.Emit()
	}

	assert.NotContains(t, attrs, "answer.text", "raw answer must not be recorded on spans")
	assert.Equal(t, "player-1", attrs["answer.player_id"], "player id must remain for debugging")
	assert.Equal(t, "11-50", attrs["answer.length_bucket"])
	assert.NotContains(t, attrs["answer.length_bucket"], secretAnswer)
}
