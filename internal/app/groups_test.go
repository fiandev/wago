package app

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/fiandev/wago/internal/model"
)

func TestSquareJPEG(t *testing.T) {
	// Non-square PNG (120x80) with left/right red and center green so centre-crop keeps green.
	src := image.NewNRGBA(image.Rect(0, 0, 120, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 120; x++ {
			if x < 20 || x >= 100 {
				src.Set(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
			} else {
				src.Set(x, y, color.NRGBA{R: 0, G: 255, B: 0, A: 255})
			}
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, src); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	out, err := squareJPEG(pngBuf.Bytes())
	if err != nil {
		t.Fatalf("squareJPEG: %v", err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode jpeg config: %v", err)
	}
	if cfg.Width != groupPictureSide || cfg.Height != groupPictureSide {
		t.Fatalf("got %dx%d, want %dx%d", cfg.Width, cfg.Height, groupPictureSide, groupPictureSide)
	}

	decoded, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode jpeg: %v", err)
	}
	r, g, b, _ := decoded.At(320, 320).RGBA()
	if g < r || g < b {
		t.Fatalf("expected center pixel to be green, got r=%d g=%d b=%d", r, g, b)
	}
}

func TestSquareJPEGInvalidBytes(t *testing.T) {
	_, err := squareJPEG([]byte("not an image"))
	if err == nil {
		t.Fatal("expected error for invalid image bytes")
	}
	var badReq *model.BadRequestError
	if !errors.As(err, &badReq) {
		t.Fatalf("expected BadRequestError, got %T: %v", err, err)
	}
}
