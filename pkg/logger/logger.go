package logger

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

type contextKey string

const (
	requestIDKey contextKey = "request_id"
	traceIDKey   contextKey = "trace_id"
)

// Init configures the global zerolog logger.
func Init(env string, debug bool) {
	zerolog.TimeFieldFormat = time.RFC3339Nano
	zerolog.SetGlobalLevel(zerolog.InfoLevel)

	var writer io.Writer
	if env == "development" || debug {
		zerolog.SetGlobalLevel(zerolog.DebugLevel)
		writer = zerolog.ConsoleWriter{
			Out:        os.Stdout,
			TimeFormat: time.RFC3339,
		}
	} else {
		writer = os.Stdout
	}

	log.Logger = zerolog.New(writer).
		With().
		Timestamp().
		Str("service", "shopee-clone").
		Logger()
}

// FromContext returns a logger enriched with request_id and trace_id from context.
func FromContext(ctx context.Context) zerolog.Logger {
	logger := log.Logger

	if reqID, ok := ctx.Value(requestIDKey).(string); ok && reqID != "" {
		logger = logger.With().Str("request_id", reqID).Logger()
	}

	if traceID, ok := ctx.Value(traceIDKey).(string); ok && traceID != "" {
		logger = logger.With().Str("trace_id", traceID).Logger()
	}

	return logger
}

// WithRequestID stores the request ID in the context.
func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDKey, requestID)
}

// WithTraceID stores the trace ID in the context.
func WithTraceID(ctx context.Context, traceID string) context.Context {
	return context.WithValue(ctx, traceIDKey, traceID)
}

// GetRequestID retrieves the request ID from context.
func GetRequestID(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDKey).(string); ok {
		return v
	}
	return ""
}

// GetTraceID retrieves the trace ID from context.
func GetTraceID(ctx context.Context) string {
	if v, ok := ctx.Value(traceIDKey).(string); ok {
		return v
	}
	return ""
}
