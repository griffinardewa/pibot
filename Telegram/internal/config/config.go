package config

import (
	"bufio"
	"os"
	"strings"
)

// Config holds runtime configuration for the Telegram control bot.
type Config struct {
	BotToken    string
	DatabaseURL string
	RedisURL    string
	RedisAddr   string
	RedisPass   string
	HealthAddr  string
}

// Load reads configuration from .env (if present), root .env.local (Docker), and environment variables.
func Load() Config {
	loadDotEnv(".env")
	loadDotEnv(".env.local")
	loadDotEnv("../.env.local")
	loadDotEnv("../.env")
	loadDotEnv("Telegram/.env")
	return Config{
		BotToken:    os.Getenv("TELEGRAM_BOT_TOKEN"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		RedisURL:    os.Getenv("REDIS_URL"),
		RedisAddr:   os.Getenv("REDIS_ADDR"),
		RedisPass:   os.Getenv("REDIS_PASSWORD"),
		HealthAddr:  getEnv("TELEGRAM_HEALTH_ADDR", "127.0.0.1:3002"),
	}
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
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
