package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultMaxSessions       = 2000
	DefaultPairWorkers       = 16
	DefaultPairQueue         = 256
	DefaultResumeWorkers     = 8
	DefaultMessageWorkers    = 128
	DefaultHeavyWorkers      = 24
	DefaultMessageQueue      = 8192
	DefaultHeavyQueue        = 4096
	DefaultSessionQueue      = 8
	DefaultSessionHeavyQueue = 4
	DefaultControlDBConns    = 16
	DefaultSignalDBConns     = 16
	DefaultMediaWorkers      = 4
	DefaultGroupWorkers      = 8
	DefaultDownloadWorkers   = 8
)

func getPositiveInt(key string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(key)))
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

// Config holds runtime configuration for the WhatsApp bot.
type Config struct {
	DBPath              string
	DatabaseURL         string
	DatabaseURLUnpooled string
	RedisURL            string
	RedisAddr           string
	RedisPassword       string
	InstanceID          string
	InternalAddr        string
	InternalToken       string
	MaxSessions         int
	PairWorkers         int
	PairQueue           int
	ResumeWorkers       int
	MessageWorkers      int
	HeavyWorkers        int
	MessageQueue        int
	HeavyQueue          int
	SessionQueue        int
	SessionHeavyQueue   int
	ControlDBConns      int
	SignalDBConns       int
	MediaWorkers        int
	GroupWorkers        int
	DownloadWorkers     int
	LogLevel            string
	TypingDelay         time.Duration
	ReplyPrefix         string
	ResiAPIKey          string
	ResiBaseURL         string
}

// Load reads configuration from .env (if present), root .env.local (Docker), and environment variables with sensible defaults.
func Load() Config {
	loadDotEnv(".env")
	loadDotEnv(".env.local")
	loadDotEnv("../.env.local")
	loadDotEnv("../.env")
	loadDotEnv("Whatsapp/.env")
	host, _ := os.Hostname()
	if host == "" {
		host = "wa-instance"
	}
	return Config{
		DBPath:              getEnv("WA_DB_PATH", "whatsapp_session.db"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		DatabaseURLUnpooled: os.Getenv("DATABASE_URL_UNPOOLED"),
		RedisURL:            os.Getenv("REDIS_URL"),
		RedisAddr:           os.Getenv("REDIS_ADDR"),
		RedisPassword:       os.Getenv("REDIS_PASSWORD"),
		InstanceID:          getEnv("INSTANCE_ID", host),
		InternalAddr:        getEnv("WA_INTERNAL_ADDR", "127.0.0.1:3001"),
		InternalToken:       strings.TrimSpace(os.Getenv("WA_INTERNAL_TOKEN")),
		MaxSessions:         getPositiveInt("WA_MAX_SESSIONS", DefaultMaxSessions),
		PairWorkers:         getPositiveInt("WA_PAIR_WORKERS", DefaultPairWorkers),
		PairQueue:           getPositiveInt("WA_PAIR_QUEUE", DefaultPairQueue),
		ResumeWorkers:       getPositiveInt("WA_RESUME_WORKERS", DefaultResumeWorkers),
		MessageWorkers:      getPositiveInt("WA_MESSAGE_WORKERS", DefaultMessageWorkers),
		HeavyWorkers:        getPositiveInt("WA_HEAVY_WORKERS", DefaultHeavyWorkers),
		MessageQueue:        getPositiveInt("WA_MESSAGE_QUEUE", DefaultMessageQueue),
		HeavyQueue:          getPositiveInt("WA_HEAVY_QUEUE", DefaultHeavyQueue),
		SessionQueue:        getPositiveInt("WA_SESSION_QUEUE", DefaultSessionQueue),
		SessionHeavyQueue:   getPositiveInt("WA_SESSION_HEAVY_QUEUE", DefaultSessionHeavyQueue),
		ControlDBConns:      getPositiveInt("WA_CONTROL_DB_CONNS", DefaultControlDBConns),
		SignalDBConns:       getPositiveInt("WA_SIGNAL_DB_CONNS", DefaultSignalDBConns),
		MediaWorkers:        getPositiveInt("WA_MEDIA_WORKERS", DefaultMediaWorkers),
		GroupWorkers:        getPositiveInt("WA_GROUP_WORKERS", DefaultGroupWorkers),
		DownloadWorkers:     getPositiveInt("WA_DOWNLOAD_WORKERS", DefaultDownloadWorkers),
		LogLevel:            getEnv("WA_LOG_LEVEL", "INFO"),
		TypingDelay:         getDurationMs("WA_TYPING_DELAY_MS", 0),
		ReplyPrefix:         getEnv("WA_REPLY_PREFIX", ""),
		ResiAPIKey:          os.Getenv("RESI_API_KEY"),
		ResiBaseURL:         getEnv("RESI_BASE_URL", "https://api.binderbyte.com/v1/track"),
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
	if err := scanner.Err(); err != nil {
		return
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getDurationMs(key string, fallbackMs int) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return time.Duration(fallbackMs) * time.Millisecond
	}
	ms, err := strconv.Atoi(v)
	if err != nil || ms < 0 {
		return time.Duration(fallbackMs) * time.Millisecond
	}
	return time.Duration(ms) * time.Millisecond
}
