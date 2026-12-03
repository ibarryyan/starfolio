// Package config loads settings from an optional .env file and environment variables.
// Environment variables always take precedence over .env values.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Config holds every runtime setting. There is exactly one place to look.
type Config struct {
	Addr          string
	Driver        string // "sqlite" (default) or "mysql"
	DSN           string
	StaticDir     string
	SessionSecret string
	CookieSecure  bool
	LogLevel      string // debug / info / warn / error
	LogDir        string // root directory for log files
	LogRotate     string // hour / day
	GitHub        GitHub
	AI            AI
	YearReport    YearReport
}

// YearReport gates the share-card feature. It ships off by default: the card
// is a public-facing artefact, and an operator may want to keep it dark while
// the numbers or the layout are still moving.
type YearReport struct {
	Enable  bool
	SiteURL string // printed on the card and encoded into its QR code
}

// Enabled reports whether the yearly report may be shown at all.
func (y YearReport) Enabled() bool { return y.Enable && y.SiteURL != "" }

// AI holds the DeepSeek credentials. DeepSeek exposes an OpenAI-compatible
// chat completions API, so any compatible gateway can be used via BaseURL.
type AI struct {
	APIKey  string
	BaseURL string
	Model   string
	Timeout time.Duration
}

// Enabled reports whether AI features can run.
func (a AI) Enabled() bool { return strings.TrimSpace(a.APIKey) != "" }

// GitHub holds the OAuth App credentials.
type GitHub struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
	Scopes       []string
}

// IsConfigured reports whether OAuth login can be used.
func (g GitHub) IsConfigured() bool {
	return g.ClientID != "" && g.ClientSecret != ""
}

// Load reads .env (if present) and then the process environment.
func Load() (Config, error) {
	// A missing .env is fine: everything can come from real environment variables.
	_ = godotenv.Load(".env")

	port := env("PORT", "8080")
	aiTimeout := 60
	if v := os.Getenv("DEEPSEEK_TIMEOUT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return Config{}, fmt.Errorf("DEEPSEEK_TIMEOUT must be a positive number of seconds, got %q", v)
		}
		aiTimeout = n
	}
	c := Config{
		Addr:          ":" + port,
		Driver:        strings.ToLower(env("DB_DRIVER", "sqlite")),
		DSN:           env("DB_DSN", ""),
		StaticDir:     env("STATIC_DIR", "web/dist"),
		SessionSecret: env("SESSION_SECRET", ""),
		LogLevel:      strings.ToLower(env("LOG_LEVEL", "info")),
		LogDir:        env("LOG_DIR", "logs"),
		LogRotate:     strings.ToLower(env("LOG_ROTATE", "hour")),
		GitHub: GitHub{
			ClientID:     env("GITHUB_CLIENT_ID", ""),
			ClientSecret: env("GITHUB_CLIENT_SECRET", ""),
			RedirectURL:  env("GITHUB_REDIRECT_URL", "http://localhost:"+port+"/api/auth/callback"),
			// public_repo is required to star a repository on the user's behalf
			// from the trending board; read:user alone is read-only.
			Scopes: strings.Fields(env("GITHUB_SCOPES", "read:user public_repo")),
		},
		AI: AI{
			APIKey:  strings.TrimSpace(env("DEEPSEEK_API_KEY", "")),
			BaseURL: strings.TrimRight(env("DEEPSEEK_BASE_URL", "https://api.deepseek.com"), "/"),
			Model:   env("DEEPSEEK_MODEL", "deepseek-chat"),
			Timeout: time.Duration(aiTimeout) * time.Second,
		},
	}

	// Report is off unless both the switch and a public URL are present: a card
	// whose QR code points at localhost is worse than no card at all.
	enableReport, err := envBool("ENABLE_YEAR_REPORT", false)
	if err != nil {
		return c, err
	}
	c.YearReport = YearReport{
		Enable:  enableReport,
		SiteURL: strings.TrimRight(strings.TrimSpace(env("PUBLIC_BASE_URL", "")), "/"),
	}

	// Cookie security follows the callback URL unless explicitly overridden.
	if v := os.Getenv("COOKIE_SECURE"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return c, fmt.Errorf("COOKIE_SECURE must be true or false: %w", err)
		}
		c.CookieSecure = b
	} else {
		c.CookieSecure = strings.HasPrefix(c.GitHub.RedirectURL, "https://")
	}

	if c.Driver != "sqlite" && c.Driver != "mysql" {
		return c, fmt.Errorf("DB_DRIVER must be sqlite or mysql, got %q", c.Driver)
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return c, fmt.Errorf("LOG_LEVEL must be debug/info/warn/error, got %q", c.LogLevel)
	}
	if c.LogRotate != "hour" && c.LogRotate != "day" {
		return c, fmt.Errorf("LOG_ROTATE must be hour or day, got %q", c.LogRotate)
	}
	if c.DSN == "" {
		if c.Driver == "sqlite" {
			c.DSN = "data/starfolio.db"
		} else {
			return c, errors.New("DB_DSN is required when DB_DRIVER=mysql")
		}
	}
	return c, nil
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

// envBool parses a boolean flag, rejecting garbage instead of silently
// treating a typo like "ture" as false.
func envBool(key string, fallback bool) (bool, error) {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false, got %q", key, v)
	}
	return b, nil
}
