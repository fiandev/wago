package config

import (
	"log/slog"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("WHATSAPP_STORAGE_PATH", "")
	t.Setenv("SQLITE_PATH", "")
	t.Setenv("SUPERADMIN_TOKEN", "")
	t.Setenv("JWT_SECRET", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.Port != 3451 {
		t.Errorf("Port = %d, want 3451", cfg.Port)
	}
	if cfg.WhatsAppStoragePath != "./whatsapp_sessions" {
		t.Errorf("WhatsAppStoragePath = %q, want ./whatsapp_sessions", cfg.WhatsAppStoragePath)
	}
	if cfg.SQLitePath != "whatsapp_sessions/waxum.db" {
		t.Errorf("SQLitePath = %q, want whatsapp_sessions/waxum.db", cfg.SQLitePath)
	}
	if !cfg.SuperadminGenerated || cfg.SuperadminToken == "" {
		t.Errorf("expected generated SuperadminToken")
	}
	if !cfg.JWTGenerated || cfg.JWTSecret == "" {
		t.Errorf("expected generated JWTSecret")
	}
	if cfg.SchedulerPoll.Milliseconds() != 1000 {
		t.Errorf("SchedulerPoll = %v, want 1000ms", cfg.SchedulerPoll)
	}
	if cfg.NATSURL != "" || cfg.NATSEventsStream != "WA_EVENTS" || cfg.NATSSendStream != "WA_SEND" || cfg.NATSEventsMaxAgeDays != 7 || cfg.NATSSendMaxAgeDays != 1 {
		t.Errorf("unexpected NATS defaults: %+v", cfg)
	}
}

func TestLoadNATSAndSchedulerEnv(t *testing.T) {
	t.Setenv("SCHEDULER_POLL_MS", "250")
	t.Setenv("NATS_URL", "nats://127.0.0.1:4222")
	t.Setenv("NATS_EVENTS_STREAM", "CUSTOM_EVENTS")
	t.Setenv("NATS_SEND_STREAM", "CUSTOM_SEND")
	t.Setenv("NATS_EVENTS_MAX_AGE_DAYS", "14")
	t.Setenv("NATS_SEND_MAX_AGE_DAYS", "3")
	t.Setenv("NATS_TOKEN", "secret-nats-tok")
	t.Setenv("NATS_CREDS_FILE", "/tmp/nats.creds")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.SchedulerPoll.Milliseconds() != 250 {
		t.Errorf("SchedulerPoll = %v, want 250ms", cfg.SchedulerPoll)
	}
	if cfg.NATSURL != "nats://127.0.0.1:4222" || cfg.NATSEventsStream != "CUSTOM_EVENTS" || cfg.NATSSendStream != "CUSTOM_SEND" {
		t.Errorf("unexpected NATS config: url=%q events=%q send=%q", cfg.NATSURL, cfg.NATSEventsStream, cfg.NATSSendStream)
	}
	if cfg.NATSEventsMaxAgeDays != 14 || cfg.NATSSendMaxAgeDays != 3 {
		t.Errorf("unexpected NATS max age days: events=%d send=%d", cfg.NATSEventsMaxAgeDays, cfg.NATSSendMaxAgeDays)
	}
	if cfg.NATSToken != "secret-nats-tok" || cfg.NATSCredsFile != "/tmp/nats.creds" {
		t.Errorf("unexpected NATS auth config")
	}
}

func TestLoadRejectsMySQL(t *testing.T) {
	t.Setenv("DATABASE_URL", "mysql://user:pass@localhost:3306/waxum")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for mysql:// DATABASE_URL, got nil")
	}
}

func TestParseLogLevel(t *testing.T) {
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("RUST_LOG", "waxum=debug,tower_http=warn")
	if got := parseLogLevel(); got != slog.LevelWarn && got != slog.LevelDebug {
		t.Errorf("unexpected level: %v", got)
	}

	t.Setenv("LOG_LEVEL", "error")
	if got := parseLogLevel(); got != slog.LevelError {
		t.Errorf("got %v, want error", got)
	}
}

func TestParseArgsAndLegacyPostgres(t *testing.T) {
	t.Setenv("SUPERADMIN_TOKEN", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("PORT", "")
	t.Setenv("WA_PROXY", "")
	t.Setenv("POSTGRES_HOST", "db.internal")
	t.Setenv("POSTGRES_PORT", "5433")
	t.Setenv("POSTGRES_USER", "wax")
	t.Setenv("POSTGRES_PASSWORD", "sec")
	t.Setenv("POSTGRES_DB", "waxdb")

	res, err := ParseArgs([]string{"--token", "tok123", "-p", "4444", "--proxy", "http://127.0.0.1:8888"})
	if err != nil {
		t.Fatalf("ParseArgs() error: %v", err)
	}
	if res.Healthcheck || res.HelpText != "" {
		t.Fatalf("unexpected CLIResult: %+v", res)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.SuperadminToken != "tok123" || cfg.SuperadminGenerated {
		t.Errorf("SuperadminToken = %q (gen=%v), want tok123 (gen=false)", cfg.SuperadminToken, cfg.SuperadminGenerated)
	}
	if cfg.Port != 4444 {
		t.Errorf("Port = %d, want 4444", cfg.Port)
	}
	if cfg.ProxyURL != "http://127.0.0.1:8888" {
		t.Errorf("ProxyURL = %q, want http://127.0.0.1:8888", cfg.ProxyURL)
	}
	if cfg.DatabaseURL != "postgres://wax:sec@db.internal:5433/waxdb" {
		t.Errorf("DatabaseURL = %q", cfg.DatabaseURL)
	}

	hcRes, err := ParseArgs([]string{"--healthcheck"})
	if err != nil || !hcRes.Healthcheck {
		t.Fatalf("expected healthcheck=true, got %+v, err=%v", hcRes, err)
	}
	helpRes, err := ParseArgs([]string{"--help"})
	if err != nil || helpRes.HelpText == "" {
		t.Fatalf("expected helpText, got %+v, err=%v", helpRes, err)
	}
	if _, err := ParseArgs([]string{"--bogus"}); err == nil {
		t.Fatal("expected error for unknown flag")
	}
}

func TestAllowInternalWebhookEnv(t *testing.T) {
	t.Setenv("SUPERADMIN_TOKEN", "test-token")
	t.Setenv("JWT_SECRET", "test-jwt-secret")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() default failed: %v", err)
	}
	if cfg.AllowInternalWebhook {
		t.Fatal("AllowInternalWebhook should default to false")
	}

	t.Setenv("ALLOW_INTERNAL_WEBHOOK", "true")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() with ALLOW_INTERNAL_WEBHOOK=true failed: %v", err)
	}
	if !cfg.AllowInternalWebhook {
		t.Fatal("AllowInternalWebhook should be true")
	}

	t.Setenv("ALLOW_INTERNAL_WEBHOOK", "not-a-bool")
	if _, err := Load(); err == nil {
		t.Fatal("Load() should fail on invalid ALLOW_INTERNAL_WEBHOOK")
	}
}
