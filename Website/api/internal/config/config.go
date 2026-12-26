package config

import (
	"bufio"
	"os"
	"strings"
)

// Config holds runtime configuration for the Website API server.
type Config struct {
	Addr                string
	BillingSecret       string
	CORSOrigin          string
	DatabaseURL         string
	DatabaseURLUnpooled string
	RedisURL            string
	RedisAddr           string
	RedisPass           string
	AllowDevAuth        bool
	TelegramBotUsername string
	WAInternalURL       string
	WAInternalToken     string
	TelegramHealthURL   string
	WebStaticDir        string
}

// Load reads API configuration from .env (if present), root .env.local (Docker), and environment variables.
func Load() Config {
	loadDotEnv(".env")
	loadDotEnv(".env.local")
	loadDotEnv("../../.env.local")
	loadDotEnv("../../.env")
	loadDotEnv("Website/api/.env")
	return Config{
		Addr:                getEnv("API_ADDR", "127.0.0.1:3000"),
		BillingSecret:       strings.TrimSpace(os.Getenv("BILLING_WEBHOOK_SECRET")),
		CORSOrigin:          os.Getenv("API_CORS_ORIGIN"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		DatabaseURLUnpooled: os.Getenv("DATABASE_URL_UNPOOLED"),
		RedisURL:            os.Getenv("REDIS_URL"),
		RedisAddr:           os.Getenv("REDIS_ADDR"),
		RedisPass:           os.Getenv("REDIS_PASSWORD"),
		AllowDevAuth:        os.Getenv("API_ALLOW_DEV_AUTH") == "true",
		TelegramBotUsername: getEnv("TELEGRAM_BOT_USERNAME", "ID_Pibot"),
		WAInternalToken:     strings.TrimSpace(os.Getenv("WA_INTERNAL_TOKEN")),
		WAInternalURL:       getEnv("WA_INTERNAL_URL", "http://127.0.0.1:3001"),
		TelegramHealthURL:   getEnv("TELEGRAM_HEALTH_URL", "http://127.0.0.1:3002"),
		WebStaticDir:        strings.TrimSpace(os.Getenv("WEB_STATIC_DIR")),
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
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
