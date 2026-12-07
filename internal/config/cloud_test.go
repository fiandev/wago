package config

import "testing"

func TestLoadCloudDefaults(t *testing.T) {
	t.Setenv("WHATSAPP_CLOUD_GRAPH_BASE_URL", "")
	t.Setenv("WHATSAPP_CLOUD_API_VERSION", "")
	t.Setenv("WHATSAPP_CLOUD_TIMEOUT_MS", "")
	t.Setenv("WHATSAPP_CLOUD_MAX_RESPONSE_BYTES", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.WhatsAppCloudGraphBaseURL != "https://graph.facebook.com" {
		t.Errorf("WhatsAppCloudGraphBaseURL = %q", cfg.WhatsAppCloudGraphBaseURL)
	}
	if cfg.WhatsAppCloudAPIVersion != "v21.0" {
		t.Errorf("WhatsAppCloudAPIVersion = %q", cfg.WhatsAppCloudAPIVersion)
	}
	if cfg.WhatsAppCloudTimeoutMS != 30000 {
		t.Errorf("WhatsAppCloudTimeoutMS = %d", cfg.WhatsAppCloudTimeoutMS)
	}
	if cfg.WhatsAppCloudMaxResponseBytes != 8<<20 {
		t.Errorf("WhatsAppCloudMaxResponseBytes = %d", cfg.WhatsAppCloudMaxResponseBytes)
	}
}

func TestLoadCloudOverrides(t *testing.T) {
	t.Setenv("WHATSAPP_CLOUD_GRAPH_BASE_URL", "http://127.0.0.1:9999")
	t.Setenv("WHATSAPP_CLOUD_API_VERSION", "v22.0")
	t.Setenv("WHATSAPP_CLOUD_TIMEOUT_MS", "1500")
	t.Setenv("WHATSAPP_CLOUD_MAX_RESPONSE_BYTES", "1048576")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.WhatsAppCloudGraphBaseURL != "http://127.0.0.1:9999" ||
		cfg.WhatsAppCloudAPIVersion != "v22.0" ||
		cfg.WhatsAppCloudTimeoutMS != 1500 ||
		cfg.WhatsAppCloudMaxResponseBytes != 1<<20 {
		t.Fatalf("cloud overrides not applied: %+v", cfg)
	}
}
