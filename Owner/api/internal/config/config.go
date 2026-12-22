package config

import (
	"bufio"
	"os"
	"strings"
	"time"
)

// Config holds runtime configuration for the standalone Owner panel API server.
type Config struct {
	Addr                string
	CORSOrigin          string
	CookieSecure        bool
	SessionTTL          time.Duration
	ProbeInterval       time.Duration
	ProbeTimeout        time.Duration
	OwnerEmail          string
	OwnerPasswordHash   string
	DatabaseURL         string
	DatabaseURLUnpooled string
	RedisURL            string
	RedisAddr           string
	RedisPass           string
	WebsiteURL          string
	APIInternalURL      string
	WAInternalURL       string
	WAInternalToken     string
	TelegramHealthURL   string
	TelegramAlertToken  string
	WebDistDir          string
}

// Load reads configuration from Owner/.env, root .env.local (Docker), and environment variables.
// Existing environment variables always take precedence over dotenv files.
func Load() Config {
	loadDotEnv(".env")
	loadDotEnv("Owner/.env")
	loadDotEnv("../.env")
	loadDotEnv(".env.local")
	loadDotEnv("../.env.local")
	loadDotEnv("../../.env.local")
	loadDotEnv("../../.env")

	return Config{
		Addr:                getEnv("OWNER_ADDR", "127.0.0.1:3003"),
		CORSOrigin:          strings.TrimSpace(os.Getenv("OWNER_CORS_ORIGIN")),
		CookieSecure:        strings.EqualFold(strings.TrimSpace(os.Getenv("OWNER_COOKIE_SECURE")), "true"),
		SessionTTL:          getDuration("OWNER_SESSION_TTL", 12*time.Hour),
		ProbeInterval:       getDuration("OWNER_PROBE_INTERVAL", 3*time.Second),
		ProbeTimeout:        getDuration("OWNER_PROBE_TIMEOUT", 2*time.Second),
		OwnerEmail:          strings.ToLower(strings.TrimSpace(os.Getenv("OWNER_EMAIL"))),
		OwnerPasswordHash:   strings.TrimSpace(os.Getenv("OWNER_PASSWORD_HASH")),
		DatabaseURL:         strings.TrimSpace(os.Getenv("DATABASE_URL")),
		DatabaseURLUnpooled: strings.TrimSpace(os.Getenv("DATABASE_URL_UNPOOLED")),
		RedisURL:            strings.TrimSpace(os.Getenv("REDIS_URL")),
		RedisAddr:           strings.TrimSpace(os.Getenv("REDIS_ADDR")),
		RedisPass:           strings.TrimSpace(os.Getenv("REDIS_PASSWORD")),
		WebsiteURL:          strings.TrimRight(getEnv("WEBSITE_URL", "http://127.0.0.1:5175"), "/"),
		APIInternalURL:      strings.TrimRight(getEnv("API_INTERNAL_URL", "http://127.0.0.1:3000"), "/"),
		WAInternalURL:       strings.TrimRight(getEnv("WA_INTERNAL_URL", "http://127.0.0.1:3001"), "/"),
		WAInternalToken:     strings.TrimSpace(os.Getenv("WA_INTERNAL_TOKEN")),
		TelegramHealthURL:   strings.TrimRight(getEnv("TELEGRAM_HEALTH_URL", "http://127.0.0.1:3002"), "/"),
		TelegramAlertToken:  getEnv("OWNER_ALERT_TELEGRAM_TOKEN", strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))),
		WebDistDir:          strings.TrimSpace(os.Getenv("OWNER_WEB_DIST")),
	}
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		val = strings.Trim(val, `"'`)
		if key != "" && os.Getenv(key) == "" {
			_ = os.Setenv(key, val)
		}
	}
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getDuration(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return fallback
	}
	return d
}
