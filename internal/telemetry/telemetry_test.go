package telemetry

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOTLPEndpointConfigured(t *testing.T) {
	endpointVars := []string{
		"OTEL_EXPORTER_OTLP_ENDPOINT",
		"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT",
		"OTEL_EXPORTER_OTLP_METRICS_ENDPOINT",
		"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT",
	}

	t.Run("Should not export telemetry when no endpoint is configured", func(t *testing.T) {
		for _, key := range endpointVars {
			t.Setenv(key, "")
		}

		assert.False(t, otlpEndpointConfigured())
	})

	for _, key := range endpointVars {
		t.Run("Should export telemetry when "+key+" is configured", func(t *testing.T) {
			for _, other := range endpointVars {
				t.Setenv(other, "")
			}
			t.Setenv(key, "http://localhost:14318")

			assert.True(t, otlpEndpointConfigured())
		})
	}
}

// captureDefaultLogger redirects the global slog logger into a buffer so the
// error handler's output can be asserted on.
func captureDefaultLogger(t *testing.T) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	return &buf
}

func TestDedupedErrorHandler(t *testing.T) {
	t.Run("Should stop logging an error that keeps repeating", func(t *testing.T) {
		buf := captureDefaultLogger(t)
		handler := newDedupedErrorHandler()

		// fewer iterations than the global budget so only the per-message cap applies
		for range 8 {
			handler.Handle(errors.New("collector unreachable"))
		}

		logged := strings.Count(buf.String(), "level=ERROR")
		assert.Equal(t, maxErrorsPerMessage+1, logged)
		assert.Contains(t, buf.String(), "occurrence=1")
		assert.Contains(t, buf.String(), "suppressed, repeating error")
	})

	t.Run("Should stop logging once the global budget is spent", func(t *testing.T) {
		buf := captureDefaultLogger(t)
		handler := newDedupedErrorHandler()

		for i := range 50 {
			handler.Handle(fmt.Errorf("collector unreachable %d", i))
		}

		logged := strings.Count(buf.String(), "level=ERROR")
		assert.LessOrEqual(t, logged, maxTotalErrors+1)
		assert.Contains(t, buf.String(), "suppressed for the rest of this process")
	})

	t.Run("Should ignore nil errors", func(t *testing.T) {
		buf := captureDefaultLogger(t)
		handler := newDedupedErrorHandler()

		handler.Handle(nil)

		assert.Empty(t, buf.String())
	})
}
