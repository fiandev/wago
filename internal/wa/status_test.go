package wa

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
)

func TestBuildTextStatusMessage(t *testing.T) {
	msg := buildTextStatusMessage("Hello", 0xFF1E6E4F, 2)
	et := msg.GetExtendedTextMessage()
	if et == nil || et.GetText() != "Hello" || et.GetBackgroundArgb() != 0xFF1E6E4F || et.GetFont() != waE2E.ExtendedTextMessage_FB_SCRIPT {
		t.Fatalf("unexpected text status proto: %+v", et)
	}

	// Unknown font falls back to SYSTEM.
	msg2 := buildTextStatusMessage("Fallback", 0xFF007C6C, 999)
	if msg2.GetExtendedTextMessage().GetFont() != waE2E.ExtendedTextMessage_SYSTEM {
		t.Fatalf("expected SYSTEM fallback, got %v", msg2.GetExtendedTextMessage().GetFont())
	}
}

func TestBuildJPEGThumbnail(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := range 100 {
		for x := range 200 {
			img.Set(x, y, color.RGBA{R: 10, G: 120, B: 200, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	thumb := buildJPEGThumbnail(pngBuf.Bytes())
	if len(thumb) == 0 {
		t.Fatal("expected non-empty jpeg thumbnail")
	}
	decoded, err := jpeg.Decode(bytes.NewReader(thumb))
	if err != nil {
		t.Fatalf("decode jpeg thumbnail: %v", err)
	}
	b := decoded.Bounds()
	if b.Dx() != 96 || b.Dy() != 48 {
		t.Fatalf("unexpected thumbnail dimensions: %dx%d, want 96x48", b.Dx(), b.Dy())
	}

	if got := buildJPEGThumbnail([]byte("not-an-image")); got != nil {
		t.Fatalf("expected nil for invalid image bytes, got %d bytes", len(got))
	}
}
