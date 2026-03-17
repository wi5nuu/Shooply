package telemetry

import (
	"context"
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.21.0"
	"go.opentelemetry.io/otel/trace"
	"github.com/shopee-clone/backend/pkg/config"
)

// Prometheus metrics
var (
	httpRequestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "Total number of HTTP requests",
	}, []string{"method", "path", "status"})

	httpRequestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "HTTP request duration in seconds",
		Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5},
	}, []string{"method", "path"})

	dbQueryDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "db_query_duration_seconds",
		Help:    "Database query duration in seconds",
		Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.5, 1},
	}, []string{"operation", "table"})

	cacheOperationsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "cache_operations_total",
		Help: "Total number of cache operations",
	}, []string{"operation", "result"})

	activeConnections = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "active_connections",
		Help: "Number of active connections",
	}, []string{"type"})

	stockReservationTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "stock_reservation_total",
		Help: "Stock reservation operations",
	}, []string{"result"})

	orderTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "orders_total",
		Help: "Total orders by status",
	}, []string{"status"})

	eventTrackingBufferSize = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "event_tracking_buffer_size",
		Help: "Current event tracking buffer size",
	})
)

// RecordHTTPRequest records Prometheus metrics for an HTTP request.
func RecordHTTPRequest(method, path string, status int, durationSeconds float64) {
	statusStr := fmt.Sprintf("%d", status)
	httpRequestsTotal.WithLabelValues(method, path, statusStr).Inc()
	httpRequestDuration.WithLabelValues(method, path).Observe(durationSeconds)
}

// RecordDBQuery records Prometheus metrics for a database query.
func RecordDBQuery(operation, table string, durationSeconds float64) {
	dbQueryDuration.WithLabelValues(operation, table).Observe(durationSeconds)
}

// RecordCacheOperation records a cache hit or miss.
func RecordCacheOperation(operation, result string) {
	cacheOperationsTotal.WithLabelValues(operation, result).Inc()
}

// RecordStockReservation records stock reservation outcomes.
func RecordStockReservation(result string) {
	stockReservationTotal.WithLabelValues(result).Inc()
}

// RecordOrder records an order creation event.
func RecordOrder(status string) {
	orderTotal.WithLabelValues(status).Inc()
}

// SetEventBufferSize updates the event tracking buffer gauge.
func SetEventBufferSize(size float64) {
	eventTrackingBufferSize.Set(size)
}

// SetActiveConnections updates the active connections gauge.
func SetActiveConnections(connType string, count float64) {
	activeConnections.WithLabelValues(connType).Set(count)
}

var tracer trace.Tracer

// InitTracer initializes OpenTelemetry tracing with Jaeger OTLP exporter.
func InitTracer(cfg config.TelemetryConfig) (func(context.Context) error, error) {
	exporter, err := otlptracehttp.New(
		context.Background(),
		otlptracehttp.WithEndpoint(cfg.JaegerEndpoint),
		otlptracehttp.WithInsecure(),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create OTLP exporter: %w", err)
	}

	res, err := resource.New(context.Background(),
		resource.WithAttributes(
			semconv.ServiceName(cfg.OTelServiceName),
			attribute.String("service.version", "1.0.0"),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create OTel resource: %w", err)
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
	)

	otel.SetTracerProvider(tp)
	tracer = otel.Tracer(cfg.OTelServiceName)

	log.Info().Str("endpoint", cfg.JaegerEndpoint).Msg("OpenTelemetry tracer initialized")

	return tp.Shutdown, nil
}

// StartSpan starts a new trace span.
func StartSpan(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	if tracer == nil {
		tracer = otel.Tracer("shopee-clone")
	}
	return tracer.Start(ctx, name, trace.WithAttributes(attrs...))
}
