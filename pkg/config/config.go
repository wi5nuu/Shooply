package config

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config holds all application configuration loaded from environment variables.
type Config struct {
	App       AppConfig
	Database  DatabaseConfig
	Redis     RedisConfig
	RabbitMQ  RabbitMQConfig
	JWT       JWTConfig
	CORS      CORSConfig
	Telemetry TelemetryConfig
}

type AppConfig struct {
	Name        string        `mapstructure:"APP_NAME"`
	Env         string        `mapstructure:"APP_ENV"`
	Port        string        `mapstructure:"APP_PORT"`
	Debug       bool          `mapstructure:"APP_DEBUG"`
	BaseURL     string        `mapstructure:"APP_BASE_URL"`
	ReadTimeout  time.Duration `mapstructure:"APP_READ_TIMEOUT"`
	WriteTimeout time.Duration `mapstructure:"APP_WRITE_TIMEOUT"`
	MaxBodySize  int           `mapstructure:"APP_MAX_BODY_SIZE"`
}

type DatabaseConfig struct {
	Host            string        `mapstructure:"DB_HOST"`
	Port            string        `mapstructure:"DB_PORT"`
	User            string        `mapstructure:"DB_USER"`
	Password        string        `mapstructure:"DB_PASSWORD"`
	Name            string        `mapstructure:"DB_NAME"`
	SSLMode         string        `mapstructure:"DB_SSL_MODE"`
	MaxOpenConns    int           `mapstructure:"DB_MAX_OPEN_CONNS"`
	MaxIdleConns    int           `mapstructure:"DB_MAX_IDLE_CONNS"`
	ConnMaxLifetime time.Duration `mapstructure:"DB_CONN_MAX_LIFETIME"`
	QueryTimeout    time.Duration `mapstructure:"DB_QUERY_TIMEOUT"`
}

func (d DatabaseConfig) DSN() string {
	return fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		d.Host, d.Port, d.User, d.Password, d.Name, d.SSLMode,
	)
}

type RedisConfig struct {
	Host     string `mapstructure:"REDIS_HOST"`
	Port     string `mapstructure:"REDIS_PORT"`
	Password string `mapstructure:"REDIS_PASSWORD"`
	DB       int    `mapstructure:"REDIS_DB"`
	PoolSize int    `mapstructure:"REDIS_POOL_SIZE"`
}

func (r RedisConfig) Addr() string {
	return fmt.Sprintf("%s:%s", r.Host, r.Port)
}

type RabbitMQConfig struct {
	URL          string `mapstructure:"RABBITMQ_URL"`
	Exchange     string `mapstructure:"RABBITMQ_EXCHANGE"`
	PrefetchCount int   `mapstructure:"RABBITMQ_PREFETCH_COUNT"`
}

type JWTConfig struct {
	AccessSecret      string        `mapstructure:"JWT_ACCESS_SECRET"`
	RefreshSecret     string        `mapstructure:"JWT_REFRESH_SECRET"`
	AccessExpiry      time.Duration `mapstructure:"JWT_ACCESS_EXPIRY"`
	RefreshExpiry     time.Duration `mapstructure:"JWT_REFRESH_EXPIRY"`
	Issuer            string        `mapstructure:"JWT_ISSUER"`
}

type CORSConfig struct {
	AllowedOrigins string `mapstructure:"CORS_ALLOWED_ORIGINS"`
	AllowedMethods string `mapstructure:"CORS_ALLOWED_METHODS"`
}

func (c CORSConfig) Origins() []string {
	return strings.Split(c.AllowedOrigins, ",")
}

type TelemetryConfig struct {
	JaegerEndpoint  string `mapstructure:"JAEGER_ENDPOINT"`
	PrometheusPort  string `mapstructure:"PROMETHEUS_PORT"`
	OTelServiceName string `mapstructure:"OTEL_SERVICE_NAME"`
}

// Load reads configuration from environment / .env file and validates required fields.
func Load() (*Config, error) {
	v := viper.New()
	v.AutomaticEnv()

	// 1. Manually parse .env as a fallback for the local environment
	file, err := os.Open(".env")
	if err == nil {
		defer file.Close()
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 {
				key := strings.TrimSpace(parts[0])
				val := strings.TrimSpace(parts[1])
				v.Set(key, val)
				os.Setenv(key, val)
			}
		}
	}

	cfg := &Config{}
	
	// 2. Manual Mapping (The most reliable way for this environment)
	cfg.App.Name = getStringDefault(v, "APP_NAME", "shopee-clone")
	cfg.App.Env = getStringDefault(v, "APP_ENV", "development")
	cfg.App.Port = getStringDefault(v, "APP_PORT", "8081")
	cfg.App.Debug = v.GetBool("APP_DEBUG")
	cfg.App.ReadTimeout = 30 * time.Second
	cfg.App.WriteTimeout = 30 * time.Second
	cfg.App.MaxBodySize = 10 * 1024 * 1024

	cfg.Database.Host = v.GetString("DB_HOST")
	cfg.Database.Port = getStringDefault(v, "DB_PORT", "5432")
	cfg.Database.User = v.GetString("DB_USER")
	cfg.Database.Password = v.GetString("DB_PASSWORD")
	cfg.Database.Name = v.GetString("DB_NAME")
	cfg.Database.SSLMode = getStringDefault(v, "DB_SSL_MODE", "disable")

	cfg.Redis.Host = v.GetString("REDIS_HOST")
	cfg.Redis.Port = getStringDefault(v, "REDIS_PORT", "6379")
	cfg.Redis.PoolSize = 10

	cfg.RabbitMQ.URL = v.GetString("RABBITMQ_URL")
	cfg.RabbitMQ.Exchange = "shopee.events"

	cfg.JWT.AccessSecret = v.GetString("JWT_ACCESS_SECRET")
	cfg.JWT.RefreshSecret = v.GetString("JWT_REFRESH_SECRET")
	cfg.JWT.AccessExpiry = 15 * time.Minute
	cfg.JWT.RefreshExpiry = 168 * time.Hour
	cfg.JWT.Issuer = "shopee-clone"

	cfg.CORS.AllowedOrigins = v.GetString("CORS_ALLOWED_ORIGINS")
	cfg.CORS.AllowedMethods = "GET,POST,PUT,PATCH,DELETE,OPTIONS"

	cfg.Telemetry.PrometheusPort = "9090"
	cfg.Telemetry.OTelServiceName = "shopee-clone"

	if err := validate(cfg); err != nil {
		return nil, fmt.Errorf("config validation failed: %w", err)
	}

	return cfg, nil
}

func getStringDefault(v *viper.Viper, key, defaultValue string) string {
	val := v.GetString(key)
	if val == "" {
		return defaultValue
	}
	return val
}

// validate enforces presence of critical secrets and configuration values.
func validate(cfg *Config) error {
	required := map[string]string{
		"DB_HOST":              cfg.Database.Host,
		"DB_USER":              cfg.Database.User,
		"DB_PASSWORD":          cfg.Database.Password,
		"DB_NAME":              cfg.Database.Name,
		"REDIS_HOST":           cfg.Redis.Host,
		"RABBITMQ_URL":         cfg.RabbitMQ.URL,
		"JWT_ACCESS_SECRET":    cfg.JWT.AccessSecret,
		"JWT_REFRESH_SECRET":   cfg.JWT.RefreshSecret,
		"CORS_ALLOWED_ORIGINS": cfg.CORS.AllowedOrigins,
	}

	var missing []string
	for key, val := range required {
		if val == "" {
			missing = append(missing, key)
		}
	}

	if len(missing) > 0 {
		return fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}

	return nil
}
