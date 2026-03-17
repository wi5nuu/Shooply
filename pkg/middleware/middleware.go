package middleware

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
	"github.com/shopee-clone/backend/pkg/cache"
	apperrors "github.com/shopee-clone/backend/pkg/errors"
	"github.com/shopee-clone/backend/pkg/logger"
	"github.com/shopee-clone/backend/pkg/response"
	"github.com/shopee-clone/backend/pkg/telemetry"
)

// RequestID injects a unique request ID into every request context and response header.
func RequestID() fiber.Handler {
	return func(c *fiber.Ctx) error {
		reqID := c.Get("X-Request-ID")
		if reqID == "" {
			reqID = uuid.New().String()
		}
		c.Locals("request_id", reqID)
		c.Set("X-Request-ID", reqID)

		ctx := logger.WithRequestID(c.UserContext(), reqID)
		c.SetUserContext(ctx)

		return c.Next()
	}
}

// Logger logs every request with structured fields.
func Logger() fiber.Handler {
	return func(c *fiber.Ctx) error {
		start := time.Now()
		err := c.Next()
		duration := time.Since(start)

		status := c.Response().StatusCode()
		reqLogger := logger.FromContext(c.UserContext())

		event := reqLogger.Info()
		if status >= 500 {
			event = reqLogger.Error()
		} else if status >= 400 {
			event = reqLogger.Warn()
		}

		event.
			Str("method", c.Method()).
			Str("path", c.Path()).
			Int("status", status).
			Dur("latency_ms", duration).
			Str("ip", c.IP()).
			Str("user_agent", c.Get("User-Agent")).
			Int64("bytes_out", int64(len(c.Response().Body()))).
			Msg("HTTP request")

		// Record Prometheus metrics
		telemetry.RecordHTTPRequest(c.Method(), c.Path(), status, duration.Seconds())

		return err
	}
}

// Recovery handles panics and returns a 500 response.
func Recovery() fiber.Handler {
	return func(c *fiber.Ctx) (err error) {
		defer func() {
			if r := recover(); r != nil {
				log.Error().
					Interface("panic", r).
					Str("path", c.Path()).
					Msg("Panic recovered")
				err = response.Err(c, apperrors.ErrInternal)
			}
		}()
		return c.Next()
	}
}

// SecurityHeaders sets security-related response headers.
func SecurityHeaders() fiber.Handler {
	return func(c *fiber.Ctx) error {
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("X-Frame-Options", "DENY")
		c.Set("X-XSS-Protection", "1; mode=block")
		c.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		c.Set("Permissions-Policy", "geolocation=(), camera=(), microphone=()")
		if c.Protocol() == "https" {
			c.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		return c.Next()
	}
}

// RateLimit implements sliding window rate limiting using Redis.
func RateLimit(rdb *cache.Client, maxRequests int, window time.Duration, keyFn func(*fiber.Ctx) string) fiber.Handler {
	script := `
		local key = KEYS[1]
		local window = tonumber(ARGV[1])
		local max = tonumber(ARGV[2])
		local now = tonumber(ARGV[3])
		local clear_before = now - window

		redis.call('ZREMRANGEBYSCORE', key, '-inf', clear_before)
		local count = redis.call('ZCARD', key)

		if count >= max then
			return 0
		end

		redis.call('ZADD', key, now, now .. '-' .. math.random())
		redis.call('EXPIRE', key, math.ceil(window / 1000))
		return 1
	`

	return func(c *fiber.Ctx) error {
		key := cache.RateLimitKey("global", keyFn(c))
		now := time.Now().UnixMilli()

		result, err := rdb.EvalScript(c.UserContext(), script,
			[]string{key},
			int64(window.Milliseconds()), maxRequests, now,
		)
		if err != nil && err != redis.Nil {
			log.Error().Err(err).Msg("Rate limit Redis error, allowing request")
			return c.Next()
		}

		allowed, _ := result.(int64)
		if allowed == 0 {
			return response.Err(c, apperrors.ErrRateLimitExceeded)
		}

		return c.Next()
	}
}

// CORS sets the appropriate CORS headers.
func CORS(allowedOrigins []string) fiber.Handler {
	originSet := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		originSet[strings.TrimSpace(o)] = struct{}{}
	}

	return func(c *fiber.Ctx) error {
		origin := c.Get("Origin")
		if _, ok := originSet[origin]; ok {
			c.Set("Access-Control-Allow-Origin", origin)
			c.Set("Vary", "Origin")
		}
		c.Set("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
		c.Set("Access-Control-Allow-Headers", "Content-Type,Authorization,X-Request-ID,Idempotency-Key")
		c.Set("Access-Control-Expose-Headers", "X-Request-ID")
		c.Set("Access-Control-Max-Age", "86400")

		if c.Method() == fiber.MethodOptions {
			return c.SendStatus(fiber.StatusNoContent)
		}
		return c.Next()
	}
}
