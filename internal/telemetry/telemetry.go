package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	hostMetrics "go.opentelemetry.io/contrib/instrumentation/host"
	runtimeMetrics "go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/contrib/processors/minsev"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/log/global"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	"go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"

	"gitlab.com/hmajid2301/banterbus/internal/telemetry/metrics"
)

func Setup(
	ctx context.Context,
	environment string,
	logLevel minsev.Severity,
) (shutdown func(context.Context) error, err error) {
	var shutdownFuncs []func(context.Context) error

	shutdown = func(ctx context.Context) error {
		var err error
		for _, fn := range shutdownFuncs {
			err = errors.Join(err, fn(ctx))
		}
		shutdownFuncs = nil
		return err
	}

	handleErr := func(inErr error) {
		err = errors.Join(inErr, shutdown(ctx))
	}

	prop := newPropagator()
	otel.SetTextMapPropagator(prop)

	// Without an endpoint the exporters default to localhost and flood the log
	// with retry errors, so only export when explicitly configured.
	exportToOTLP := otlpEndpointConfigured()
	errHandler := newDedupedErrorHandler()
	otel.SetErrorHandler(otel.ErrorHandlerFunc(errHandler.Handle))
	if !exportToOTLP {
		slog.InfoContext(ctx, "no OTEL collector endpoint configured, telemetry exporters disabled")
	}

	res, err := resource.New(
		ctx,
		resource.WithHost(),
		resource.WithContainerID(),
		resource.WithAttributes(
			semconv.ServiceNamespaceKey.String(environment),
			semconv.ServiceNameKey.String("banterbus"),
		),
		// resource.WithSchemaURL("https://gitlab.com/hmajid2301/banterbus"),
	)
	if err != nil {
		handleErr(err)
		return shutdown, err
	}

	tracerProvider, err := newTraceProvider(ctx, res, environment, exportToOTLP)
	if err != nil {
		handleErr(err)
		return shutdown, err
	}
	shutdownFuncs = append(shutdownFuncs, tracerProvider.Shutdown)
	otel.SetTracerProvider(tracerProvider)

	meterProvider, err := newMeterProvider(ctx, res, environment, exportToOTLP)
	if err != nil {
		handleErr(err)
		return shutdown, err
	}

	shutdownFuncs = append(shutdownFuncs, meterProvider.Shutdown)
	otel.SetMeterProvider(meterProvider)

	logProvider, err := newLoggerProvider(ctx, res, logLevel, exportToOTLP)
	if err != nil {
		handleErr(err)
		return shutdown, err
	}

	shutdownFuncs = append(shutdownFuncs, logProvider.Shutdown)
	global.SetLoggerProvider(logProvider)

	return shutdown, err
}

func initializeMetrics(ctx context.Context) error {
	if err := metrics.RegisterMetrics(ctx); err != nil {
		return err
	}

	if err := metrics.ActiveConnections(ctx); err != nil {
		return err
	}

	if err := metrics.RegisterCustomSystemMetrics(ctx); err != nil {
		return err
	}

	return nil
}

func RecordGameLogicError(ctx context.Context) error {
	return metrics.RecordGameLogicError(ctx)
}

func IncrementStateCount(ctx context.Context, state string) error {
	return metrics.IncrementStateCount(ctx, state)
}

func RecordStateDuration(ctx context.Context, duration float64, state string) error {
	return metrics.RecordStateDuration(ctx, duration, state)
}

func IncrementStateOperationError(ctx context.Context, state string, errReason string) error {
	return metrics.IncrementStateOperationError(ctx, state, errReason)
}

func IncrementActiveConnections() {
	metrics.IncrementActiveConnections()
}

func DecrementActiveConnections() {
	metrics.DecrementActiveConnections()
}

func RecordConnectionDuration(ctx context.Context, time float64) error {
	return metrics.RecordConnectionDuration(ctx, time)
}

func IncrementReconnectionCount(ctx context.Context) error {
	return metrics.IncrementReconnectionCount(ctx)
}

func IncrementHandshakeFailures(ctx context.Context, reason HandshakeFailureReason) error {
	return metrics.IncrementHandshakeFailures(ctx, string(reason))
}

func IncrementSubscribers(ctx context.Context) error {
	return metrics.IncrementSubscribers(ctx)
}

func IncrementMessageSentError(ctx context.Context, messageType ...string) error {
	msgType := "unknown"
	if len(messageType) > 0 {
		msgType = messageType[0]
	}
	return metrics.IncrementMessageSentError(ctx, msgType)
}

func IncrementMessageSent(ctx context.Context, messageType ...string) error {
	msgType := "unknown"
	if len(messageType) > 0 {
		msgType = messageType[0]
	}
	return metrics.IncrementMessageSent(ctx, msgType)
}

func RecordMessageSendLatency(ctx context.Context, latency float64, messageType ...string) error {
	msgType := "unknown"
	if len(messageType) > 0 {
		msgType = messageType[0]
	}
	return metrics.RecordMessageSendLatency(ctx, latency, msgType)
}

func IncrementMessageReceivedError(ctx context.Context, messageType ...string) error {
	msgType := "unknown"
	if len(messageType) > 0 {
		msgType = messageType[0]
	}
	return metrics.IncrementMessageReceivedError(ctx, msgType)
}

func IncrementMessageReceived(ctx context.Context, messageType string) error {
	return metrics.IncrementMessageReceived(ctx, messageType)
}

func RecordRequestLatency(
	ctx context.Context,
	latency float64,
	messageType string,
	status string,
) error {
	return metrics.RecordRequestLatency(ctx, latency, messageType, status)
}

func RecordWebSocketError(ctx context.Context) error {
	return metrics.RecordWebSocketError(ctx)
}

func RecordValidationErrorMetric(ctx context.Context) error {
	return metrics.RecordValidationErrorMetric(ctx)
}

func UpdateActiveStateMachineCount(count int64) {
	metrics.UpdateActiveStateMachineCount(count)
}

func RecordGamesRecoveredCount(ctx context.Context, count float64) error {
	return metrics.RecordGamesRecoveredCount(ctx, count)
}

func RecordGamesRecoveryFailedCount(ctx context.Context, count float64) error {
	return metrics.RecordGamesRecoveryFailedCount(ctx, count)
}

func RecordDatabaseOperation(
	ctx context.Context,
	operation string,
	success bool,
	duration float64,
) error {
	return metrics.RecordDatabaseOperation(ctx, operation, success, duration)
}

func RecordOperationsTotal(ctx context.Context, operation string, success bool) error {
	return metrics.RecordOperationsTotal(ctx, operation, success)
}

func RecordOperationDuration(
	ctx context.Context,
	operation string,
	duration float64,
	success bool,
) error {
	return metrics.RecordOperationDuration(ctx, operation, duration, success)
}

func RecordServiceCall(
	ctx context.Context,
	operation string,
	success bool,
	duration float64,
) error {
	return metrics.RecordServiceCall(ctx, operation, success, duration)
}

func newPropagator() propagation.TextMapPropagator {
	return propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	)
}

func newTraceProvider(
	ctx context.Context,
	res *resource.Resource,
	environment string,
	exportToOTLP bool,
) (*trace.TracerProvider, error) {
	var tracerOptions []trace.TracerProviderOption
	tracerOptions = append(tracerOptions, trace.WithResource(res))

	if environment == "test" {
		tracerOptions = append(tracerOptions, trace.WithSampler(trace.AlwaysSample()))
	} else if exportToOTLP {
		traceExporter, err := otlptracehttp.New(ctx)
		if err != nil {
			return nil, err
		}
		tracerOptions = append(tracerOptions, trace.WithBatcher(traceExporter,
			trace.WithBatchTimeout(time.Second),
		))
	}

	traceProvider := trace.NewTracerProvider(tracerOptions...)
	otel.SetTracerProvider(traceProvider)
	return traceProvider, nil
}

func newMeterProvider(
	ctx context.Context,
	res *resource.Resource,
	environment string,
	exportToOTLP bool,
) (*metric.MeterProvider, error) {
	var meterProvider *metric.MeterProvider

	if environment == "test" {
		reader := metric.NewManualReader()
		meterProvider = metric.NewMeterProvider(metric.WithReader(reader), metric.WithResource(res))
	} else if exportToOTLP {
		metricExporter, err := otlpmetrichttp.New(ctx)
		if err != nil {
			return nil, err
		}

		reader := metric.NewPeriodicReader(
			metricExporter,
			metric.WithProducer(runtimeMetrics.NewProducer()),
		)
		meterProvider = metric.NewMeterProvider(metric.WithReader(reader), metric.WithResource(res))

		if err = hostMetrics.Start(hostMetrics.WithMeterProvider(meterProvider)); err != nil {
			return nil, fmt.Errorf("failed to start host metrics: %w", err)
		}
	} else {
		meterProvider = metric.NewMeterProvider(metric.WithResource(res))
	}

	if err := runtimeMetrics.Start(runtimeMetrics.WithMeterProvider(meterProvider)); err != nil {
		return nil, fmt.Errorf("failed to start runtime metrics: %w", err)
	}

	otel.SetMeterProvider(meterProvider)
	return meterProvider, nil
}

func newLoggerProvider(
	ctx context.Context,
	res *resource.Resource,
	logLevel minsev.Severity,
	exportToOTLP bool,
) (*log.LoggerProvider, error) {
	if !exportToOTLP {
		return log.NewLoggerProvider(log.WithResource(res)), nil
	}

	exporter, err := otlploghttp.New(ctx)
	if err != nil {
		return nil, err
	}

	p := log.NewBatchProcessor(exporter)
	processor := minsev.NewLogProcessor(p, logLevel)
	provider := log.NewLoggerProvider(
		log.WithProcessor(processor),
		log.WithResource(res),
	)
	return provider, nil
}

// otlpEndpointConfigured reports whether an OTLP endpoint was explicitly set via OTEL env vars.
func otlpEndpointConfigured() bool {
	for _, key := range []string{
		"OTEL_EXPORTER_OTLP_ENDPOINT",
		"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT",
		"OTEL_EXPORTER_OTLP_METRICS_ENDPOINT",
		"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT",
	} {
		if os.Getenv(key) != "" {
			return true
		}
	}
	return false
}

// Cap logging so an unreachable collector cannot flood the application log.
const (
	maxErrorsPerMessage = 3
	maxTotalErrors      = 10
)

// dedupedErrorHandler caps OpenTelemetry SDK error logging. Exporters retry
// every second, so a misconfigured collector would otherwise emit the same line
// forever and drown the application log.
type dedupedErrorHandler struct {
	mu     sync.Mutex
	counts map[string]int
	total  int
}

func newDedupedErrorHandler() *dedupedErrorHandler {
	return &dedupedErrorHandler{counts: make(map[string]int)}
}

func (h *dedupedErrorHandler) Handle(err error) {
	if err == nil {
		return
	}

	key := err.Error()

	h.mu.Lock()
	h.counts[key]++
	n := h.counts[key]
	h.total++
	total := h.total
	h.mu.Unlock()

	if total > maxTotalErrors {
		if total == maxTotalErrors+1 {
			slog.Error("opentelemetry sdk errors suppressed for the rest of this process",
				"sample", key, "suppressed_after", total-1)
		}
		return
	}

	switch {
	case n <= maxErrorsPerMessage:
		slog.Error("opentelemetry sdk error", "error", err, "occurrence", n)
	case n == maxErrorsPerMessage+1:
		slog.Error("opentelemetry sdk error suppressed, repeating error", "error", key)
	}
}
