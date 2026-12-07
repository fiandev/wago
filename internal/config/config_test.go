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
