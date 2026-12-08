package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"strings"
	"unicode/utf8"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

const (
	profilePictureSide   = 640
	profileNameMaxChars  = 25
	profileAboutMaxChars = 139
	profileEmojiMaxChars = 8
)

// GetProfile returns the linked account's own JID, LID, phone number, display name, about, and picture URL.
func (a *App) GetProfile(ctx context.Context, sessionID string) (model.ProfileInfo, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.ProfileInfo{}, err
	}
	pc, err := featureClient[wa.ProfileClient](c, "profile")
	if err != nil {
		return model.ProfileInfo{}, err
	}
	return pc.GetProfile(ctx)
}

// UpdateProfile validates and applies updates to the account's name, about text, and profile picture.
func (a *App) UpdateProfile(ctx context.Context, sessionID string, in model.UpdateProfileInput) ([]string, error) {
	if err := validateProfileUpdate(&in); err != nil {
		return nil, err
	}

	var jpegBytes []byte
	if in.Picture != nil {
		raw, _, err := a.resolveMediaData(ctx, *in.Picture, "image/jpeg")
		if err != nil {
			return nil, err
		}
		jpegBytes, err = profileSquareJPEG(raw)
		if err != nil {
			return nil, err
		}
	}

	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	pc, err := featureClient[wa.ProfileClient](c, "profile")
	if err != nil {
		return nil, err
	}

	updated := make([]string, 0, 3)
	if in.About != nil {
		if err := pc.SetAbout(ctx, *in.About, in.AboutEmoji); err != nil {
			return nil, err
		}
		updated = append(updated, "about")
	}
	if in.Name != nil {
		syncPending, err := pc.SetPushName(ctx, strings.TrimSpace(*in.Name))
		if err != nil {
			return nil, err
		}
		if syncPending {
			a.Logger.Warn("push name sent but app-state sync is still pending", "session_id", sessionID)
		}
		updated = append(updated, "name")
	}
	if jpegBytes != nil {
		if err := pc.SetProfilePicture(ctx, jpegBytes); err != nil {
			return nil, err
		}
		updated = append(updated, "picture")
	}
	return updated, nil
}

// RemoveProfilePicture removes the linked account's own profile picture.
func (a *App) RemoveProfilePicture(ctx context.Context, sessionID string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	pc, err := featureClient[wa.ProfileClient](c, "profile")
	if err != nil {
		return err
	}
	return pc.RemoveProfilePicture(ctx)
}

func validateProfileUpdate(in *model.UpdateProfileInput) error {
	if in.Name == nil && in.About == nil && in.Picture == nil {
		return &model.BadRequestError{Message: "send at least one of name, about or picture"}
	}
	if in.Name != nil {
		n := utf8.RuneCountInString(strings.TrimSpace(*in.Name))
		if n == 0 || n > profileNameMaxChars {
			return &model.BadRequestError{Message: fmt.Sprintf("name must be 1 to %d characters", profileNameMaxChars)}
		}
	}
	if in.About != nil {
		if utf8.RuneCountInString(*in.About) > profileAboutMaxChars {
			return &model.BadRequestError{Message: fmt.Sprintf("about must be at most %d characters", profileAboutMaxChars)}
		}
	}
	if in.AboutEmoji != nil {
		if in.About == nil {
			return &model.BadRequestError{Message: "about_emoji needs about to be set as well"}
		}
		if utf8.RuneCountInString(strings.TrimSpace(*in.AboutEmoji)) > profileEmojiMaxChars {
			return &model.BadRequestError{Message: fmt.Sprintf("about_emoji must be at most %d characters", profileEmojiMaxChars)}
		}
	}
	return nil
}

// profileSquareJPEG centre-crops any supported image to a 640x640 square and encodes it as JPEG.
func profileSquareJPEG(raw []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, &model.BadRequestError{Message: "picture is not a readable image"}
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, &model.BadRequestError{Message: "picture is not a readable image"}
	}
	side := w
	if h < side {
		side = h
	}
	cropX0 := b.Min.X + (w-side)/2
	cropY0 := b.Min.Y + (h-side)/2

	dst := image.NewRGBA(image.Rect(0, 0, profilePictureSide, profilePictureSide))
	for dy := 0; dy < profilePictureSide; dy++ {
		sy := float64(cropY0) + (float64(dy)+0.5)*float64(side)/float64(profilePictureSide) - 0.5
		y0 := int(sy)
		if y0 < cropY0 {
			y0 = cropY0
		}
		y1 := y0 + 1
		if y1 >= cropY0+side {
			y1 = cropY0 + side - 1
		}
		fy := sy - float64(y0)
		if fy < 0 {
			fy = 0
		}
		for dx := 0; dx < profilePictureSide; dx++ {
			sx := float64(cropX0) + (float64(dx)+0.5)*float64(side)/float64(profilePictureSide) - 0.5
			x0 := int(sx)
			if x0 < cropX0 {
				x0 = cropX0
			}
			x1 := x0 + 1
			if x1 >= cropX0+side {
				x1 = cropX0 + side - 1
			}
			fx := sx - float64(x0)
			if fx < 0 {
				fx = 0
			}
			dst.SetRGBA(dx, dy, bilerpRGBA(src.At(x0, y0), src.At(x1, y0), src.At(x0, y1), src.At(x1, y1), fx, fy))
		}
	}

	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, fmt.Errorf("encode profile jpeg: %w", err)
	}
	return out.Bytes(), nil
}

func bilerpRGBA(c00, c10, c01, c11 color.Color, fx, fy float64) color.RGBA {
	r00, g00, b00, _ := c00.RGBA()
	r10, g10, b10, _ := c10.RGBA()
	r01, g01, b01, _ := c01.RGBA()
	r11, g11, b11, _ := c11.RGBA()

	interp := func(v00, v10, v01, v11 uint32) uint8 {
		top := float64(v00>>8)*(1-fx) + float64(v10>>8)*fx
		bot := float64(v01>>8)*(1-fx) + float64(v11>>8)*fx
		val := top*(1-fy) + bot*fy + 0.5
		if val < 0 {
			return 0
		}
		if val > 255 {
			return 255
		}
		return uint8(val)
	}
	return color.RGBA{
		R: interp(r00, r10, r01, r11),
		G: interp(g00, g10, g01, g11),
		B: interp(b00, b10, b01, b11),
		A: 255,
	}
}
