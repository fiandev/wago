package app

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestProfileSquareJPEG(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 800, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 800; x++ {
			src.Set(x, y, color.RGBA{R: 20, G: 120, B: 220, A: 255})
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, src); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	out, err := profileSquareJPEG(raw.Bytes())
	if err != nil {
		t.Fatalf("profileSquareJPEG: %v", err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode output jpeg: %v", err)
	}
	if cfg.Width != 640 || cfg.Height != 640 {
		t.Fatalf("dimensions = %dx%d, want 640x640", cfg.Width, cfg.Height)
	}

	if _, err := profileSquareJPEG([]byte("not an image")); err == nil {
		t.Fatal("expected error for invalid image bytes")
	}
}

func TestPrivacyCategoryAndValueParsing(t *testing.T) {
	cases := []struct {
		catRaw string
		valRaw string
		wantOK bool
	}{
		{"last", "contacts", true},
		{"last_seen", "everyone", true},
		{"profile-photo", "nobody", true},
		{"status", "contacts_except", true},
		{"online", "match_last_seen", true},
		{"online", "contacts", false},
		{"readreceipts", "none", true},
		{"readreceipts", "contacts", false},
		{"calladd", "known", true},
		{"messages", "contacts", true},
		{"messages", "none", false},
		{"unknown", "all", false},
	}
	for _, tc := range cases {
		cat, ok1 := parsePrivacyCategory(tc.catRaw)
		val, ok2 := parsePrivacyValue(tc.valRaw)
		got := ok1 && ok2 && isValidPrivacyValue(cat, val)
		if got != tc.wantOK {
			t.Errorf("(%q, %q) = %v, want %v", tc.catRaw, tc.valRaw, got, tc.wantOK)
		}
	}
}
