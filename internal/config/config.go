package config

import (
	"time"

	"github.com/caarlos0/env/v11"
)

type Config struct {
	Port         int    `env:"PORT" envDefault:"8080"`
	DatabaseURL  string `env:"DATABASE_URL" envDefault:"file:glassier.db"`
	PoliciesPath string `env:"POLICIES_PATH" envDefault:"policies"`
	AdminGroup   string `env:"ADMIN_GROUP"`
	LogLevel     string `env:"LOG_LEVEL" envDefault:"info"`
	BaseURL      string `env:"BASE_URL"`
	// SessionSecret signs session cookies; if empty a random per-process key is used.
	SessionSecret string `env:"SESSION_SECRET"` //nolint:gosec

	// CORS
	CORSAllowedOrigins []string `env:"CORS_ALLOWED_ORIGINS" envSeparator:","`

	// Security headers
	SecureDevMode bool `env:"SECURE_DEV_MODE" envDefault:"false"`

	OIDC  OIDCConfig  `envPrefix:"OIDC_"`
	Slack SlackConfig `envPrefix:"SLACK_"`
	AWS   AWSConfig   `envPrefix:"AWS_"`

	Cache    CacheConfig    `envPrefix:"CACHE_"`
	Schedule ScheduleConfig `envPrefix:"SCHEDULE_"`

	Environment string `env:"ENVIRONMENT" envDefault:"production"`

	// Sentry
	SentryDSN string `env:"SENTRY_DSN"`
}

type OIDCConfig struct {
	Issuer         string `env:"ISSUER"`          // Internal issuer URL (server-to-server)
	ExternalIssuer string `env:"EXTERNAL_ISSUER"` // External issuer URL (browser redirects), defaults to Issuer
	ClientID       string `env:"CLIENT_ID"`
	ClientSecret   string `env:"CLIENT_SECRET"` //nolint:gosec
	RedirectURL    string `env:"REDIRECT_URL"`
	// RequireEmailVerified rejects logins whose ID token lacks email_verified=true.
	RequireEmailVerified bool `env:"REQUIRE_EMAIL_VERIFIED" envDefault:"false"`
}

type SlackConfig struct {
	BotToken string `env:"BOT_TOKEN"`
	// AppToken (xapp-...) connects Socket Mode; without it Glassier receives nothing from Slack.
	AppToken string `env:"APP_TOKEN"`
}

type AWSConfig struct {
	Region          string `env:"REGION"`
	IdentityStoreID string `env:"IDENTITY_STORE_ID"`
	SSOInstanceARN  string `env:"SSO_INSTANCE_ARN"`
}

type CacheConfig struct {
	UserGroupsTTL time.Duration `env:"USER_GROUPS_TTL" envDefault:"1h"`
}

type ScheduleConfig struct {
	InvalidateRequests time.Duration `env:"INVALIDATE_REQUESTS" envDefault:"1h"`
}

func Load() (*Config, error) {
	cfg := &Config{}
	if err := env.Parse(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}
