package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/fiandev/wago/internal/tui"
	"github.com/joho/godotenv"
)

// Config holds process-wide configuration loaded from environment variables and CLI flags.
type Config struct {
	Port                    int
	Version                 string
	DatabaseURL             string
	SQLitePath              string
	WhatsAppStoragePath     string
	PublicBaseURL           string
	SuperadminToken         string
	SuperadminGenerated     bool
	JWTSecret               string
	JWTGenerated            bool
	CORSAllowedOrigins      []string
	RateLimitEnabled        bool
	RateLimitPerSecond      int
	RateLimitBurst          int
	LogLevel                slog.Level
	LogJSON                 bool
	ProxyURL                string
	RunAs                   string
	AccountLockBackoff      []int64
	ReconnectWatchdogPoll   time.Duration
	SchedulerPoll           time.Duration
	BlastPoll               time.Duration
	ReconnectMaxAttempts    uint32
	ReconnectMaxStuckSecs   int64
	SessionStartupStagger   time.Duration
	StaleSocketSecs         uint64
	DeviceOS                string
	DevicePlatform          string
	DeviceVersion           string
	WorkerThreadsHint       int
	WebhookRetryMaxAttempts int
	WebhookRetryOn4xx       bool
	WebhookDLQCapacity      int
	WebhookWorkers          int
	AllowInternalWebhook    bool
	AutoPresenceOnSend      bool
	AutoPresenceDelayMs     int
	MessageHistoryEnabled   bool
	LinkPreviewTimeoutMs    int
	MaxMediaUploadBytes     int64

	// WhatsApp Cloud API (Meta Graph) plumbing.
	WhatsAppCloudGraphBaseURL     string
	WhatsAppCloudAPIVersion       string
	WhatsAppCloudTimeoutMS        int
	WhatsAppCloudMaxResponseBytes int64

	// NATS JetStream (disabled when NATSURL is empty).
	NATSURL              string
	NATSEventsStream     string
	NATSSendStream       string
	NATSEventsMaxAgeDays int
	NATSSendMaxAgeDays   int
	NATSToken            string
	NATSCredsFile        string
}

// CLIResult holds the outcome of parsing command-line arguments.
type CLIResult struct {
	Version     string
	HelpText    string
	Healthcheck bool
}

// ParseArgs parses waxum CLI flags (applying overrides to process env before Load).
func ParseArgs(args []string) (CLIResult, error) {
	var res CLIResult

	tui.ClearScreen()

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--version", "-v":
			res.Version = GetVersion()
			return res, nil
		case "--token", "-t":
			if i+1 >= len(args) {
				return res, errors.New("--token requires a value")
			}
			_ = os.Setenv("SUPERADMIN_TOKEN", args[i+1])
			i++
		case "--db", "-d":
			if i+1 >= len(args) {
				return res, errors.New("--db requires a value")
			}
			_ = os.Setenv("DATABASE_URL", args[i+1])
			i++
		case "--port", "-p":
			if i+1 >= len(args) {
				return res, errors.New("--port requires a value")
			}
			_ = os.Setenv("PORT", args[i+1])
			i++
		case "--proxy":
			if i+1 >= len(args) {
				return res, errors.New("--proxy requires a value")
			}
			_ = os.Setenv("WA_PROXY", args[i+1])
			i++
		case "--healthcheck":
			res.Healthcheck = true
		case "--help", "-h":
			res.HelpText = tui.HelpText()
			return res, nil
		default:
			return res, fmt.Errorf("unknown argument: %s (use --help for usage information)", args[i])
		}
	}

	return res, nil
}

// Load reads .env (if present) and parses environment variables with waxum defaults.
func Load() (*Config, error) {
	_ = godotenv.Load()

	storagePath := envOr("WHATSAPP_STORAGE_PATH", "./whatsapp_sessions")
	sqlitePath := envOr("SQLITE_PATH", filepath.Join(storagePath, "waxum.db"))

	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		dbURL = legacyPostgresURL()
	}
	if strings.HasPrefix(strings.ToLower(dbURL), "mysql://") {
		return nil, errors.New("mysql:// DATABASE_URL is not supported in wago (see PLAN.md ADR-002: use postgres:// or sqlite://)")
	}

	port, err := envInt("PORT", 3451)
	if err != nil {
		return nil, fmt.Errorf("invalid PORT: %w", err)
	}

	rateEnabled, err := envBool("RATE_LIMIT_ENABLED", false)
	if err != nil {
		return nil, fmt.Errorf("invalid RATE_LIMIT_ENABLED: %w", err)
	}
	ratePerSec, err := envInt("RATE_LIMIT_PER_SECOND", 60)
	if err != nil {
		return nil, fmt.Errorf("invalid RATE_LIMIT_PER_SECOND: %w", err)
	}
	rateBurst, err := envInt("RATE_LIMIT_BURST", 150)
	if err != nil {
		return nil, fmt.Errorf("invalid RATE_LIMIT_BURST: %w", err)
	}

	superadmin := strings.TrimSpace(os.Getenv("SUPERADMIN_TOKEN"))
	superadminGen := false
	if superadmin == "" {
		superadmin, err = randomHex(24)
		if err != nil {
			return nil, fmt.Errorf("generate superadmin token: %w", err)
		}
		superadminGen = true
	}

	jwtSecret := os.Getenv("JWT_SECRET")
	jwtGen := false
	if jwtSecret == "" {
		jwtSecret, err = randomHex(32)
		if err != nil {
			return nil, fmt.Errorf("generate jwt secret: %w", err)
		}
		jwtGen = true
	}

	var corsOrigins []string
	if raw := strings.TrimSpace(os.Getenv("CORS_ALLOWED_ORIGINS")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if p := strings.TrimSpace(part); p != "" {
				corsOrigins = append(corsOrigins, p)
			}
		}
	}

	watchdogPollMs := envPositiveInt("RECONNECT_WATCHDOG_POLL_MS", 30000)
	schedulerPollMs := envPositiveInt("SCHEDULER_POLL_MS", 1000)
	blastPollMs := envPositiveInt("BLAST_POLL_MS", 1000)
	maxAttempts := envPositiveInt("RECONNECT_MAX_ATTEMPTS", 10)
	maxStuckSecs := envPositiveInt("RECONNECT_MAX_STUCK_SECS", 600)
	staggerMs := envNonNegativeInt("SESSION_STARTUP_STAGGER_MS", 500)
	staleSocketSecs := envNonNegativeInt("STALE_SOCKET_SECS", 150)
	workerHint := envNonNegativeInt("WA_RS_WORKER_THREADS", 0)

	whMaxAttempts := envPositiveInt("WEBHOOK_RETRY_MAX_ATTEMPTS", 3)
	whRetryOn4xx, err := envBool("WEBHOOK_RETRY_ON_4XX", true)
	if err != nil {
		return nil, fmt.Errorf("invalid WEBHOOK_RETRY_ON_4XX: %w", err)
	}
	whDLQCap := envPositiveInt("WEBHOOK_DLQ_CAPACITY", 100)
	whWorkers := envPositiveInt("WEBHOOK_WORKERS", 16)
	allowInternalWebhook, err := envBool("ALLOW_INTERNAL_WEBHOOK", false)
	if err != nil {
		return nil, fmt.Errorf("invalid ALLOW_INTERNAL_WEBHOOK: %w", err)
	}

	autoPresence, err := envBool("AUTO_PRESENCE_ON_SEND", false)
	if err != nil {
		return nil, fmt.Errorf("invalid AUTO_PRESENCE_ON_SEND: %w", err)
	}
	autoPresenceDelay := envNonNegativeInt("AUTO_PRESENCE_DELAY_MS", 1200)
	if autoPresenceDelay > 10000 {
		autoPresenceDelay = 10000
	}
	msgHistory, err := envBool("MESSAGE_HISTORY_ENABLED", true)
	if err != nil {
		return nil, fmt.Errorf("invalid MESSAGE_HISTORY_ENABLED: %w", err)
	}
	lpTimeout := envPositiveInt("LINK_PREVIEW_PAGE_TIMEOUT_MS", 5000)
	maxMediaUpload := int64(envPositiveInt("MAX_MEDIA_UPLOAD_BYTES", 100<<20))
	if lpTimeout < 1000 {
		lpTimeout = 1000
	}
	if lpTimeout > 30000 {
		lpTimeout = 30000
	}

	cloudBaseURL := envOr("WHATSAPP_CLOUD_GRAPH_BASE_URL", "https://graph.facebook.com")
	cloudAPIVersion := envOr("WHATSAPP_CLOUD_API_VERSION", "v21.0")
	cloudTimeoutMS := envPositiveInt("WHATSAPP_CLOUD_TIMEOUT_MS", 30000)
	cloudMaxResponseBytes := int64(envPositiveInt("WHATSAPP_CLOUD_MAX_RESPONSE_BYTES", 8<<20))

	natsURL := strings.TrimSpace(os.Getenv("NATS_URL"))
	natsEventsStream := envOr("NATS_EVENTS_STREAM", "WA_EVENTS")
	natsSendStream := envOr("NATS_SEND_STREAM", "WA_SEND")
	natsEventsMaxAgeDays := envPositiveInt("NATS_EVENTS_MAX_AGE_DAYS", 7)
	natsSendMaxAgeDays := envPositiveInt("NATS_SEND_MAX_AGE_DAYS", 1)
	natsToken := strings.TrimSpace(os.Getenv("NATS_TOKEN"))
	natsCredsFile := strings.TrimSpace(os.Getenv("NATS_CREDS_FILE"))

	return &Config{
		Version:                 GetVersion(),
		Port:                    port,
		DatabaseURL:             dbURL,
		SQLitePath:              sqlitePath,
		WhatsAppStoragePath:     storagePath,
		PublicBaseURL:           strings.TrimSpace(os.Getenv("PUBLIC_BASE_URL")),
		SuperadminToken:         superadmin,
		SuperadminGenerated:     superadminGen,
		JWTSecret:               jwtSecret,
		JWTGenerated:            jwtGen,
		CORSAllowedOrigins:      corsOrigins,
		RateLimitEnabled:        rateEnabled,
		RateLimitPerSecond:      ratePerSec,
		RateLimitBurst:          rateBurst,
		LogLevel:                parseLogLevel(),
		LogJSON:                 strings.EqualFold(strings.TrimSpace(os.Getenv("LOG_FORMAT")), "json"),
		ProxyURL:                strings.TrimSpace(os.Getenv("WA_PROXY")),
		RunAs:                   strings.TrimSpace(os.Getenv("WAXUM_RUN_AS")),
		AccountLockBackoff:      parseInt64Schedule(os.Getenv("ACCOUNT_LOCK_BACKOFF_SECS"), []int64{300, 900, 3600}),
		ReconnectWatchdogPoll:   time.Duration(watchdogPollMs) * time.Millisecond,
		SchedulerPoll:           time.Duration(schedulerPollMs) * time.Millisecond,
		BlastPoll:               time.Duration(blastPollMs) * time.Millisecond,
		ReconnectMaxAttempts:    uint32(maxAttempts),
		ReconnectMaxStuckSecs:   int64(maxStuckSecs),
		SessionStartupStagger:   time.Duration(staggerMs) * time.Millisecond,
		StaleSocketSecs:         uint64(staleSocketSecs),
		DeviceOS:                envOr("WA_DEVICE_OS", "Windows"),
		DevicePlatform:          envOr("WA_DEVICE_PLATFORM", "desktop"),
		DeviceVersion:           strings.TrimSpace(os.Getenv("WA_DEVICE_VERSION")),
		WorkerThreadsHint:       workerHint,
		WebhookRetryMaxAttempts: whMaxAttempts,
		WebhookRetryOn4xx:       whRetryOn4xx,
		WebhookDLQCapacity:      whDLQCap,
		WebhookWorkers:          whWorkers,
		AllowInternalWebhook:    allowInternalWebhook,
		AutoPresenceOnSend:      autoPresence,
		AutoPresenceDelayMs:     autoPresenceDelay,
		MessageHistoryEnabled:   msgHistory,
		LinkPreviewTimeoutMs:    lpTimeout,
		MaxMediaUploadBytes:     maxMediaUpload,

		WhatsAppCloudGraphBaseURL:     cloudBaseURL,
		WhatsAppCloudAPIVersion:       cloudAPIVersion,
		WhatsAppCloudTimeoutMS:        cloudTimeoutMS,
		WhatsAppCloudMaxResponseBytes: cloudMaxResponseBytes,

		NATSURL:              natsURL,
		NATSEventsStream:     natsEventsStream,
		NATSSendStream:       natsSendStream,
		NATSEventsMaxAgeDays: natsEventsMaxAgeDays,
		NATSSendMaxAgeDays:   natsSendMaxAgeDays,
		NATSToken:            natsToken,
		NATSCredsFile:        natsCredsFile,
	}, nil
}

// NewLogger constructs the structured slog.Logger for the configured level and format.
func NewLogger(cfg *Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogJSON {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) (int, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	return strconv.Atoi(v)
}

func envBool(key string, fallback bool) (bool, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	return strconv.ParseBool(v)
}

func parseLogLevel() slog.Level {
	raw := strings.TrimSpace(os.Getenv("LOG_LEVEL"))
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("RUST_LOG"))
	}
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "error"):
		return slog.LevelError
	case strings.Contains(lower, "warn"):
		return slog.LevelWarn
	case strings.Contains(lower, "debug"), strings.Contains(lower, "trace"):
		return slog.LevelDebug
	default:
		return slog.LevelInfo
	}
}

func randomHex(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func legacyPostgresURL() string {
	host := strings.TrimSpace(os.Getenv("POSTGRES_HOST"))
	if host == "" {
		return ""
	}
	port := envOr("POSTGRES_PORT", "5432")
	user := envOr("POSTGRES_USER", "postgres")
	pass := os.Getenv("POSTGRES_PASSWORD")
	db := envOr("POSTGRES_DB", "waxum")
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(user, pass),
		Host:   fmt.Sprintf("%s:%s", host, port),
		Path:   "/" + db,
	}
	return u.String()
}

func envPositiveInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func envNonNegativeInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

func parseInt64Schedule(raw string, fallback []int64) []int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	var out []int64
	for _, part := range strings.Split(raw, ",") {
		n, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err == nil && n > 0 {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}

func GetVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}

	var revision, dirty string
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			if setting.Value == "true" {
				dirty = "-dirty"
			}
		}
	}

	if revision == "" {
		return "dev"
	}

	return revision[:7] + dirty
}
