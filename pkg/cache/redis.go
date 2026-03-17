package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
	"github.com/shopee-clone/backend/pkg/config"
)

// Client wraps the Redis client with typed helpers.
type Client struct {
	rdb *redis.Client
}

// NewRedis creates a new Redis client with connection validation.
func NewRedis(cfg config.RedisConfig) (*Client, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.Addr(),
		Password: cfg.Password,
		DB:       cfg.DB,
		PoolSize: cfg.PoolSize,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := rdb.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("failed to connect to redis: %w", err)
	}

	log.Info().Str("addr", cfg.Addr()).Msg("Redis connected")
	return &Client{rdb: rdb}, nil
}

// Close closes the Redis connection.
func (c *Client) Close() error {
	return c.rdb.Close()
}

// Raw returns the underlying Redis client for advanced operations.
func (c *Client) Raw() *redis.Client {
	return c.rdb
}

// Set stores a value with TTL.
func (c *Client) Set(ctx context.Context, key string, value any, ttl time.Duration) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("cache marshal error: %w", err)
	}
	return c.rdb.Set(ctx, key, data, ttl).Err()
}

// Get retrieves and deserializes a value.
func (c *Client) Get(ctx context.Context, key string, dest any) error {
	data, err := c.rdb.Get(ctx, key).Bytes()
	if err != nil {
		return err // redis.Nil is returned as-is for callers to check
	}
	return json.Unmarshal(data, dest)
}

// Delete removes one or more keys.
func (c *Client) Delete(ctx context.Context, keys ...string) error {
	return c.rdb.Del(ctx, keys...).Err()
}

// Exists checks if a key exists.
func (c *Client) Exists(ctx context.Context, key string) (bool, error) {
	n, err := c.rdb.Exists(ctx, key).Result()
	return n > 0, err
}

// SetNX sets a key only if it does not exist (used for distributed locks).
func (c *Client) SetNX(ctx context.Context, key string, value any, ttl time.Duration) (bool, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return false, err
	}
	return c.rdb.SetNX(ctx, key, data, ttl).Result()
}

// IncrBy atomically increments a key.
func (c *Client) IncrBy(ctx context.Context, key string, value int64) (int64, error) {
	return c.rdb.IncrBy(ctx, key, value).Result()
}

// DecrBy atomically decrements a key.
func (c *Client) DecrBy(ctx context.Context, key string, value int64) (int64, error) {
	return c.rdb.DecrBy(ctx, key, value).Result()
}

// Expire sets TTL on a key.
func (c *Client) Expire(ctx context.Context, key string, ttl time.Duration) error {
	return c.rdb.Expire(ctx, key, ttl).Err()
}

// TTL returns remaining TTL for a key.
func (c *Client) TTL(ctx context.Context, key string) (time.Duration, error) {
	return c.rdb.TTL(ctx, key).Result()
}

// EvalScript runs a Lua script atomically.
func (c *Client) EvalScript(ctx context.Context, script string, keys []string, args ...any) (any, error) {
	return c.rdb.Eval(ctx, script, keys, args...).Result()
}

// IsNil checks if the error is a Redis nil (key not found).
func IsNil(err error) bool {
	return err == redis.Nil
}

// HSet sets hash fields.
func (c *Client) HSet(ctx context.Context, key string, values ...any) error {
	return c.rdb.HSet(ctx, key, values...).Err()
}

// HGet retrieves a hash field.
func (c *Client) HGet(ctx context.Context, key, field string) (string, error) {
	return c.rdb.HGet(ctx, key, field).Result()
}

// HGetAll retrieves all hash fields.
func (c *Client) HGetAll(ctx context.Context, key string) (map[string]string, error) {
	return c.rdb.HGetAll(ctx, key).Result()
}

// HDel deletes hash fields.
func (c *Client) HDel(ctx context.Context, key string, fields ...string) error {
	return c.rdb.HDel(ctx, key, fields...).Err()
}

// SAdd adds members to a set.
func (c *Client) SAdd(ctx context.Context, key string, members ...any) error {
	return c.rdb.SAdd(ctx, key, members...).Err()
}

// SIsMember checks set membership.
func (c *Client) SIsMember(ctx context.Context, key string, member any) (bool, error) {
	return c.rdb.SIsMember(ctx, key, member).Result()
}

// Keys returns keys matching a pattern (use carefully — not for production hot paths).
func (c *Client) Keys(ctx context.Context, pattern string) ([]string, error) {
	return c.rdb.Keys(ctx, pattern).Result()
}

// Pipeline returns a Redis pipeline for batch operations.
func (c *Client) Pipeline() redis.Pipeliner {
	return c.rdb.Pipeline()
}

// Key builder helpers — centralize key naming to avoid typos across services.
const (
	KeyPrefixAccessToken   = "token:blacklist:"
	KeyPrefixRefreshToken  = "token:refresh:"
	KeyPrefixTokenFamily   = "token:family:"
	KeyPrefixRateLimit     = "rate_limit:"
	KeyPrefixCart          = "cart:"
	KeyPrefixStock         = "stock:"
	KeyPrefixStockReserved = "stock:reserved:"
	KeyPrefixProduct       = "product:"
	KeyPrefixProductList   = "product:list:"
	KeyPrefixSession       = "session:"
	KeyPrefixNotifDedup    = "notif:dedup:"
	KeyPrefixLock          = "lock:"
	KeyPrefixAccountLock   = "account:lock:"
	KeyPrefixLoginAttempts = "login:attempts:"
)

func TokenBlacklistKey(jti string) string { return KeyPrefixAccessToken + jti }
func RefreshTokenKey(tokenID string) string { return KeyPrefixRefreshToken + tokenID }
func TokenFamilyKey(familyID string) string { return KeyPrefixTokenFamily + familyID }
func RateLimitKey(prefix, identifier string) string { return KeyPrefixRateLimit + prefix + ":" + identifier }
func CartKey(userID string) string { return KeyPrefixCart + userID }
func StockKey(skuID string) string { return KeyPrefixStock + skuID }
func StockReservedKey(skuID string) string { return KeyPrefixStockReserved + skuID }
func ProductKey(productID string) string { return KeyPrefixProduct + productID }
func LoginAttemptsKey(identifier string) string { return KeyPrefixLoginAttempts + identifier }
func AccountLockKey(userID string) string { return KeyPrefixAccountLock + userID }
func NotifDedupKey(notifID string) string { return KeyPrefixNotifDedup + notifID }
func DistributedLockKey(resource string) string { return KeyPrefixLock + resource }
