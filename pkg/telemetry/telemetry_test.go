package telemetry_test

import (
	"context"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aallbrig/allbctl/pkg/telemetry"
)

func TestSetup_NoopWhenDebugFalse(t *testing.T) {
	shutdown, err := telemetry.Setup(t.Context(), false)
	require.NoError(t, err)
	require.NotNil(t, shutdown)

	// Providers should be set and usable without panicking
	tracer := otel.Tracer("test")
	ctx, span := tracer.Start(t.Context(), "test-span")
	span.End()
	_ = ctx

	meter := otel.Meter("test")
	counter, err := meter.Int64Counter("test.counter")
	require.NoError(t, err)
	counter.Add(t.Context(), 1)

	require.NoError(t, shutdown(t.Context()))
}

func TestSetup_DebugTrue(t *testing.T) {
	shutdown, err := telemetry.Setup(t.Context(), true)
	require.NoError(t, err)
	require.NotNil(t, shutdown)

	// Logger should be non-nil and usable — it routes to the stderr JSON handler
	assert.NotNil(t, telemetry.Logger)
	telemetry.Logger.Info("test structured log", "key", "value")
	telemetry.Logger.InfoContext(t.Context(), "test.with_context",
		"command", "status",
		"count", 3,
	)

	// Create a span and some metrics
	tracer := otel.Tracer("allbctl/test")
	ctx, span := tracer.Start(t.Context(), "test-command")
	span.SetAttributes(attribute.String("command", "test"))
	span.End()
	_ = ctx

	meter := otel.Meter("allbctl/test")
	counter, err := meter.Int64Counter("test.invocations",
		metric.WithDescription("test counter"),
	)
	require.NoError(t, err)
	counter.Add(t.Context(), 3, metric.WithAttributes(attribute.String("cmd", "status")))

	hist, err := meter.Int64Histogram("test.duration_ms",
		metric.WithDescription("test histogram"),
		metric.WithUnit("ms"),
	)
	require.NoError(t, err)
	hist.Record(t.Context(), 42, metric.WithAttributes(attribute.String("cmd", "status")))

	require.NoError(t, shutdown(t.Context()))
}

// TestSetup_LoggerActiveWhenOTLPSet verifies Logger is non-discard when
// OTEL_EXPORTER_OTLP_ENDPOINT is set (even without --debug). The Logger should
// be the otelslog bridge handler; we just verify it doesn't panic.
func TestSetup_LoggerActiveWhenOTLPSet(t *testing.T) {
	// Point at a dummy endpoint — the exporter will fail to connect but Setup
	// should still succeed (non-fatal) and return a working Logger.
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:19999")

	shutdown, err := telemetry.Setup(t.Context(), false)
	require.NoError(t, err)
	require.NotNil(t, shutdown)

	assert.NotNil(t, telemetry.Logger)
	// Should not panic even if the OTLP endpoint is unreachable at record time.
	telemetry.Logger.InfoContext(t.Context(), "test.otlp_path",
		"command", "status",
		"runtime_count", 5,
	)

	// Shutdown may return an error due to failed OTLP flush — that's acceptable,
	// so we only log it rather than failing the test.
	if err := shutdown(t.Context()); err != nil {
		t.Logf("shutdown returned error (acceptable, OTLP endpoint unreachable): %v", err)
	}
}

func TestRecordCommandMetrics_NoopProviders(t *testing.T) {
	shutdown, err := telemetry.Setup(t.Context(), false)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, shutdown(context.WithoutCancel(t.Context()))) })

	// Should not panic with noop providers
	telemetry.RecordCommandMetrics(t.Context(), "allbctl status", 123*time.Millisecond, true)
	telemetry.RecordCommandMetrics(t.Context(), "allbctl update", 456*time.Millisecond, false)
}

func TestRecordCommandMetrics_RealProviders(t *testing.T) {
	shutdown, err := telemetry.Setup(t.Context(), true)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, shutdown(context.WithoutCancel(t.Context()))) })

	// Should not panic and metrics should be recorded
	telemetry.RecordCommandMetrics(t.Context(), "allbctl status", 200*time.Millisecond, true)
}
