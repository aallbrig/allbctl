// Package telemetry wires up OpenTelemetry SDK providers and a structured
// slog logger for allbctl.
//
// Three independent signal paths exist and can be active simultaneously:
//
//   - Console path (--debug flag): traces → stdouttrace pretty-print on stderr;
//     metrics → JSON slog records on stderr at shutdown; slog logger → JSON on stderr.
//
//   - OTLP path (OTEL_EXPORTER_OTLP_ENDPOINT env var): traces, metrics, and logs are
//     shipped via OTLP HTTP to the configured endpoint (e.g. a local Grafana
//     LGTM stack). This is always active when the env var is set, regardless of
//     the --debug flag.
//
// When neither path is active, no-op providers are installed so instrumented
// code compiles and runs with zero overhead.
package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otlploghttp "go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	otlpmetrichttp "go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	otlptracehttp "go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

// multiHandler fans slog records out to multiple slog.Handler implementations.
type multiHandler struct {
	handlers []slog.Handler
}

func (m *multiHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, h := range m.handlers {
		if h.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (m *multiHandler) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	for _, h := range m.handlers {
		if h.Enabled(ctx, r.Level) {
			if err := h.Handle(ctx, r.Clone()); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (m *multiHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	handlers := make([]slog.Handler, len(m.handlers))
	for i, h := range m.handlers {
		handlers[i] = h.WithAttrs(attrs)
	}
	return &multiHandler{handlers: handlers}
}

func (m *multiHandler) WithGroup(name string) slog.Handler {
	handlers := make([]slog.Handler, len(m.handlers))
	for i, h := range m.handlers {
		handlers[i] = h.WithGroup(name)
	}
	return &multiHandler{handlers: handlers}
}

// ensure multiHandler satisfies the interface at compile time
var _ slog.Handler = (*multiHandler)(nil)

const instrumentationScope = "github.com/aallbrig/allbctl"

// otlpEndpointEnv is the standard OTel env var for the OTLP HTTP endpoint.
const otlpEndpointEnv = "OTEL_EXPORTER_OTLP_ENDPOINT"

// Logger is the process-wide structured logger. It discards all records until
// Setup is called with debug=true or OTEL_EXPORTER_OTLP_ENDPOINT is set.
var Logger = slog.New(slog.NewTextHandler(io.Discard, nil))

// Setup initialises the OpenTelemetry SDK. Call the returned shutdown function
// (exactly once) to flush and stop all providers.
//
//   - debug=true enables the console (stderr) signal path.
//   - OTEL_EXPORTER_OTLP_ENDPOINT being set enables the OTLP signal path.
//
// If neither is active, no-op providers are installed.
func Setup(ctx context.Context, debug bool) (shutdown func(context.Context) error, err error) {
	// An empty endpoint means the OTLP path is disabled.
	otlpEndpoint := os.Getenv(otlpEndpointEnv)

	if !debug && otlpEndpoint == "" {
		otel.SetTracerProvider(tracenoop.NewTracerProvider())
		otel.SetMeterProvider(metricnoop.NewMeterProvider())
		return func(context.Context) error { return nil }, nil
	}

	res, err := resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName("allbctl"),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("build otel resource: %w", err)
	}

	tp, err := newTracerProvider(ctx, res, debug, otlpEndpoint)
	if err != nil {
		return nil, err
	}
	otel.SetTracerProvider(tp)

	// ManualReader lets us flush metrics as slog JSON records at shutdown.
	mReader := sdkmetric.NewManualReader()
	mp := newMeterProvider(ctx, res, mReader, otlpEndpoint)
	otel.SetMeterProvider(mp)

	lp := newLoggerProvider(ctx, res, otlpEndpoint)
	if lp != nil {
		otel.SetLoggerProvider(lp)
	}
	installLogger(debug, lp)

	active := &signals{debug: debug, metricReader: mReader, meters: mp, tracers: tp, loggers: lp}
	return active.shutdown, nil
}

// newTracerProvider builds the trace provider with a console exporter (debug)
// and/or an OTLP exporter (otlpEndpoint non-empty).
func newTracerProvider(
	ctx context.Context, res *resource.Resource, debug bool, otlpEndpoint string,
) (*sdktrace.TracerProvider, error) {
	opts := []sdktrace.TracerProviderOption{sdktrace.WithResource(res)}

	if debug {
		consoleExp, err := stdouttrace.New(
			stdouttrace.WithWriter(os.Stderr),
			stdouttrace.WithPrettyPrint(),
		)
		if err != nil {
			return nil, fmt.Errorf("stdouttrace exporter: %w", err)
		}
		opts = append(opts, sdktrace.WithBatcher(consoleExp))
	}

	if otlpEndpoint != "" {
		otlpExp, err := otlptracehttp.New(ctx,
			otlptracehttp.WithEndpointURL(otlpEndpoint+"/v1/traces"),
			otlptracehttp.WithInsecure(),
		)
		if err != nil {
			// Non-fatal: warn and continue without OTLP traces.
			fmt.Fprintf(os.Stderr, "OTLP trace exporter warning: %v\n", err)
		} else {
			opts = append(opts, sdktrace.WithBatcher(otlpExp))
		}
	}

	return sdktrace.NewTracerProvider(opts...), nil
}

// newMeterProvider builds the metric provider. reader always collects in
// memory; an OTLP periodic reader is added when otlpEndpoint is non-empty.
func newMeterProvider(
	ctx context.Context, res *resource.Resource, reader sdkmetric.Reader, otlpEndpoint string,
) *sdkmetric.MeterProvider {
	opts := []sdkmetric.Option{sdkmetric.WithResource(res), sdkmetric.WithReader(reader)}

	if otlpEndpoint != "" {
		otlpExp, err := otlpmetrichttp.New(ctx,
			otlpmetrichttp.WithEndpointURL(otlpEndpoint+"/v1/metrics"),
			otlpmetrichttp.WithInsecure(),
		)
		if err != nil {
			fmt.Fprintf(os.Stderr, "OTLP metric exporter warning: %v\n", err)
		} else {
			opts = append(opts, sdkmetric.WithReader(sdkmetric.NewPeriodicReader(otlpExp)))
		}
	}

	return sdkmetric.NewMeterProvider(opts...)
}

// newLoggerProvider builds the OTLP log provider, or returns nil when the
// OTLP path is disabled or its exporter cannot be created.
func newLoggerProvider(ctx context.Context, res *resource.Resource, otlpEndpoint string) *sdklog.LoggerProvider {
	if otlpEndpoint == "" {
		return nil
	}

	otlpExp, err := otlploghttp.New(ctx,
		otlploghttp.WithEndpointURL(otlpEndpoint+"/v1/logs"),
		otlploghttp.WithInsecure(),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "OTLP log exporter warning: %v\n", err)
		return nil
	}

	return sdklog.NewLoggerProvider(
		sdklog.WithResource(res),
		sdklog.WithProcessor(sdklog.NewBatchProcessor(otlpExp)),
	)
}

// installLogger points Logger at every active log sink: a stderr JSON
// handler in debug mode, and the OTel log provider when lp is non-nil. With
// no active sink the discard logger is kept.
func installLogger(debug bool, lp *sdklog.LoggerProvider) {
	var handlers []slog.Handler

	if debug {
		handlers = append(handlers,
			slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}),
		)
	}
	if lp != nil {
		handlers = append(handlers,
			otelslog.NewHandler(instrumentationScope, otelslog.WithLoggerProvider(lp)),
		)
	}

	switch len(handlers) {
	case 0:
		// nothing to log to
	case 1:
		Logger = slog.New(handlers[0])
	default:
		Logger = slog.New(&multiHandler{handlers: handlers})
	}
}

// signals holds the live providers so they can be flushed and stopped.
type signals struct {
	debug        bool
	metricReader *sdkmetric.ManualReader
	meters       *sdkmetric.MeterProvider
	tracers      *sdktrace.TracerProvider
	loggers      *sdklog.LoggerProvider // nil when the OTLP log path is inactive
}

// shutdown flushes and stops every provider, reporting all failures.
func (s *signals) shutdown(ctx context.Context) error {
	var errs []error

	if s.debug {
		if err := flushMetrics(ctx, s.metricReader); err != nil {
			errs = append(errs, fmt.Errorf("flush metrics: %w", err))
		}
	}
	if err := s.meters.Shutdown(ctx); err != nil {
		errs = append(errs, fmt.Errorf("metric provider shutdown: %w", err))
	}
	if err := s.tracers.Shutdown(ctx); err != nil {
		errs = append(errs, fmt.Errorf("trace provider shutdown: %w", err))
	}
	if s.loggers != nil {
		if err := s.loggers.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("log provider shutdown: %w", err))
		}
	}

	return errors.Join(errs...)
}

// flushMetrics collects all in-memory metrics and writes them as slog records.
func flushMetrics(ctx context.Context, reader *sdkmetric.ManualReader) error {
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &rm); err != nil {
		return err
	}

	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			logMetric(ctx, m)
		}
	}
	return nil
}

// metricRecordMessage is the slog message of every flushed metric record.
const metricRecordMessage = "otel.metric"

// logMetric writes a single OTel metric as structured slog records, one per
// data point.
func logMetric(ctx context.Context, m metricdata.Metrics) {
	switch data := m.Data.(type) {
	case metricdata.Sum[int64]:
		logDataPoints(ctx, m, "sum", data.DataPoints)
	case metricdata.Sum[float64]:
		logDataPoints(ctx, m, "sum", data.DataPoints)
	case metricdata.Gauge[int64]:
		logDataPoints(ctx, m, "gauge", data.DataPoints)
	case metricdata.Gauge[float64]:
		logDataPoints(ctx, m, "gauge", data.DataPoints)
	case metricdata.Histogram[int64]:
		logHistogramPoints(ctx, m, data.DataPoints)
	case metricdata.Histogram[float64]:
		logHistogramPoints(ctx, m, data.DataPoints)
	default:
		attrs := []slog.Attr{slog.String("name", m.Name)}
		if raw, err := json.Marshal(m); err != nil {
			attrs = append(attrs, slog.String("marshal_error", err.Error()))
		} else {
			attrs = append(attrs, slog.String("raw", string(raw)))
		}
		Logger.LogAttrs(ctx, slog.LevelInfo, metricRecordMessage, attrs...)
	}
}

// logDataPoints logs the points of a sum or gauge.
func logDataPoints[N int64 | float64](
	ctx context.Context, m metricdata.Metrics, kind string, points []metricdata.DataPoint[N],
) {
	for _, dp := range points {
		logMetricRecord(ctx, m, dp.Attributes,
			slog.String("kind", kind),
			slog.Any("value", dp.Value),
			slog.Time("time", dp.Time),
		)
	}
}

// logHistogramPoints logs the sum and count of each histogram point.
func logHistogramPoints[N int64 | float64](
	ctx context.Context, m metricdata.Metrics, points []metricdata.HistogramDataPoint[N],
) {
	for _, dp := range points {
		logMetricRecord(ctx, m, dp.Attributes,
			slog.String("kind", "histogram"),
			slog.Any("sum", dp.Sum),
			slog.Uint64("count", dp.Count),
			slog.Time("time", dp.Time),
		)
	}
}

// logMetricRecord emits one record: the metric's identity, the data point's
// own fields, then the data point's attributes.
func logMetricRecord(ctx context.Context, m metricdata.Metrics, pointAttrs attribute.Set, fields ...slog.Attr) {
	record := make([]slog.Attr, 0, 2+len(fields)+pointAttrs.Len())
	record = append(record,
		slog.String("name", m.Name),
		slog.String("description", m.Description),
	)
	record = append(record, fields...)
	record = append(record, attrsToSlogAttr(pointAttrs)...)
	Logger.LogAttrs(ctx, slog.LevelInfo, metricRecordMessage, record...)
}

// attrsToSlogAttr converts an OTel attribute set to a slice of slog.Attr.
func attrsToSlogAttr(attrs attribute.Set) []slog.Attr {
	var out []slog.Attr
	iter := attrs.Iter()
	for iter.Next() {
		kv := iter.Attribute()
		out = append(out, slog.Any(string(kv.Key), kv.Value.AsInterface()))
	}
	return out
}

// RecordCommandMetrics records invocation count and duration for a command.
// It is called by the root PersistentPostRunE after each command completes.
func RecordCommandMetrics(ctx context.Context, commandPath string, duration time.Duration, success bool) {
	meter := otel.Meter(instrumentationScope)

	invocations, err := meter.Int64Counter(
		"allbctl.command.invocations",
		metric.WithDescription("Total number of allbctl command invocations"),
	)
	if err == nil {
		invocations.Add(ctx, 1,
			metric.WithAttributes(
				attribute.String("command", commandPath),
				attribute.Bool("success", success),
			),
		)
	}

	durationHist, err := meter.Int64Histogram(
		"allbctl.command.duration_ms",
		metric.WithDescription("Duration of allbctl command execution in milliseconds"),
		metric.WithUnit("ms"),
	)
	if err == nil {
		durationHist.Record(ctx, duration.Milliseconds(),
			metric.WithAttributes(
				attribute.String("command", commandPath),
				attribute.Bool("success", success),
			),
		)
	}
}
