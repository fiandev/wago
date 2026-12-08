package wa

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/fiandev/wago/internal/model"
)

// StatusClient defines WhatsApp Web status/story operations.
type StatusClient interface {
	PostTextStatus(ctx context.Context, text string, bgARGB uint32, font int32) (model.StatusPostResult, error)
	PostImageStatus(ctx context.Context, payload model.ImageStatusPayload) (model.StatusPostResult, error)
	SendStatusReaction(ctx context.Context, ownerJID, messageID, reaction string) error
	RevokeStatus(ctx context.Context, messageID string) error
}

var _ StatusClient = (*whatsmeowClient)(nil)

func (w *whatsmeowClient) PostTextStatus(ctx context.Context, text string, bgARGB uint32, font int32) (model.StatusPostResult, error) {
	recipients := w.statusRecipientCount(ctx)
	msg := buildTextStatusMessage(text, bgARGB, font)
	resp, err := w.client.SendMessage(ctx, types.StatusBroadcastJID, msg)
	if err != nil {
		return model.StatusPostResult{}, fmt.Errorf("post text status: %w", err)
	}
	return model.StatusPostResult{
		MessageID:  resp.ID,
		Recipients: recipients,
	}, nil
}

func (w *whatsmeowClient) PostImageStatus(ctx context.Context, payload model.ImageStatusPayload) (model.StatusPostResult, error) {
	recipients := w.statusRecipientCount(ctx)
	thumb := buildJPEGThumbnail(payload.Data)
	up, err := w.client.Upload(ctx, payload.Data, whatsmeow.MediaImage)
	if err != nil {
		return model.StatusPostResult{}, fmt.Errorf("upload image status: %w", err)
	}
	msg := &waE2E.Message{
		ImageMessage: &waE2E.ImageMessage{
			URL:           &up.URL,
			DirectPath:    &up.DirectPath,
			MediaKey:      up.MediaKey,
			FileSHA256:    up.FileSHA256,
			FileEncSHA256: up.FileEncSHA256,
			FileLength:    proto.Uint64(uint64(len(payload.Data))),
			Mimetype:      proto.String(payload.Mimetype),
			Caption:       payload.Caption,
			JPEGThumbnail: thumb,
		},
	}
	resp, err := w.client.SendMessage(ctx, types.StatusBroadcastJID, msg)
	if err != nil {
		return model.StatusPostResult{}, fmt.Errorf("post image status: %w", err)
	}
	return model.StatusPostResult{
		MessageID:  resp.ID,
		Recipients: recipients,
	}, nil
}

func (w *whatsmeowClient) SendStatusReaction(ctx context.Context, ownerJID, messageID, reaction string) error {
	owner, err := types.ParseJID(ownerJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: ownerJID}
	}
	msg := w.client.BuildReaction(types.StatusBroadcastJID, owner.ToNonAD(), messageID, reaction)
	if _, err := w.client.SendMessage(ctx, types.StatusBroadcastJID, msg); err != nil {
		return fmt.Errorf("send status reaction: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) RevokeStatus(ctx context.Context, messageID string) error {
	msg := w.client.BuildRevoke(types.StatusBroadcastJID, types.EmptyJID, messageID)
	if _, err := w.client.SendMessage(ctx, types.StatusBroadcastJID, msg); err != nil {
		return fmt.Errorf("revoke status: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) statusRecipientCount(ctx context.Context) int {
	recips, err := w.client.DangerousInternals().GetStatusBroadcastRecipients(ctx)
	if err != nil {
		return 0
	}
	return len(recips)
}

func buildTextStatusMessage(text string, bgARGB uint32, font int32) *waE2E.Message {
	ft := waE2E.ExtendedTextMessage_SYSTEM
	if _, ok := waE2E.ExtendedTextMessage_FontType_name[font]; ok {
		ft = waE2E.ExtendedTextMessage_FontType(font)
	}
	return &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text:           proto.String(text),
			BackgroundArgb: proto.Uint32(bgARGB),
			Font:           ft.Enum(),
		},
	}
}

func buildJPEGThumbnail(data []byte) []byte {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	const maxDim = 96
	nw, nh := w, h
	if w > maxDim || h > maxDim {
		if w >= h {
			nw = maxDim
			nh = max(1, h*maxDim/w)
		} else {
			nh = maxDim
			nw = max(1, w*maxDim/h)
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := range nh {
		sy := b.Min.Y + y*h/nh
		for x := range nw {
			sx := b.Min.X + x*w/nw
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 75}); err != nil {
		return nil
	}
	return out.Bytes()
}
