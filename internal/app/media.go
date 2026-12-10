package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/netguard"
	"github.com/fiandev/wago/internal/wa"
)

// UploadMedia uploads raw media bytes to WhatsApp CDN for the given session.
func (a *App) UploadMedia(ctx context.Context, sessionID string, data []byte, mediaType model.MediaType, mimetype string) (model.UploadMediaResult, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.UploadMediaResult{}, err
	}
	if len(data) == 0 {
		return model.UploadMediaResult{}, &model.BadRequestError{Message: "No file provided"}
	}
	if mimetype == "" {
		mimetype = defaultMimetype(mediaType)
	}
	up, err := c.UploadMedia(ctx, data, mediaType)
	if err != nil {
		return model.UploadMediaResult{}, err
	}
	return model.UploadMediaResult{
		URL:           up.URL,
		DirectPath:    up.DirectPath,
		MediaKey:      base64.StdEncoding.EncodeToString(up.MediaKey),
		FileSHA256:    base64.StdEncoding.EncodeToString(up.FileSHA256),
		FileEncSHA256: base64.StdEncoding.EncodeToString(up.FileEncSHA256),
		FileLength:    uint64(len(data)),
		MediaType:     mediaType,
		Mimetype:      mimetype,
	}, nil
}

// DownloadMedia downloads and decrypts media from WhatsApp CDN.
func (a *App) DownloadMedia(ctx context.Context, sessionID string, params model.DownloadMediaParams) (model.DownloadMediaResult, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.DownloadMediaResult{}, err
	}
	data, err := c.DownloadMedia(ctx, params)
	if err != nil {
		return model.DownloadMediaResult{}, err
	}
	return model.DownloadMediaResult{
		Data: base64.StdEncoding.EncodeToString(data),
		Size: uint64(len(data)),
	}, nil
}

func defaultMimetype(mt model.MediaType) string {
	switch mt {
	case model.MediaTypeImage:
		return "image/jpeg"
	case model.MediaTypeVideo:
		return "video/mp4"
	case model.MediaTypeAudio:
		return "audio/ogg; codecs=opus"
	case model.MediaTypeDocument:
		return "application/octet-stream"
	case model.MediaTypeSticker:
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

func (a *App) resolveMediaData(ctx context.Context, media model.MediaData, fallbackMime string) ([]byte, string, error) {
	if media.DirectPath != nil && *media.DirectPath != "" {
		return nil, "", &model.BadRequestError{Message: "Pre-uploaded media not supported in this context"}
	}
	if media.Data != nil && *media.Data != "" {
		decoded, err := base64.StdEncoding.DecodeString(*media.Data)
		if err != nil {
			return nil, "", &model.BadRequestError{Message: fmt.Sprintf("Invalid base64: %v", err)}
		}
		mime := fallbackMime
		if media.Mimetype != nil && strings.TrimSpace(*media.Mimetype) != "" {
			mime = strings.TrimSpace(*media.Mimetype)
		}
		return decoded, mime, nil
	}
	if media.URL != nil && strings.TrimSpace(*media.URL) != "" {
		rawURL := strings.TrimSpace(*media.URL)
		if _, err := netguard.ValidatePublicURL(ctx, rawURL); err != nil {
			return nil, "", &model.BadRequestError{Message: err.Error()}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, "", &model.BadRequestError{Message: fmt.Sprintf("Invalid URL: %v", err)}
		}
		client := netguard.NewSafeHTTPClient(10 * time.Second)
		resp, err := client.Do(req)
		if err != nil {
			return nil, "", &model.BadRequestError{Message: fmt.Sprintf("Failed to fetch URL: %v", err)}
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, "", &model.BadRequestError{Message: fmt.Sprintf("Failed to fetch URL: HTTP %d", resp.StatusCode)}
		}
		maxBytes := a.Config.MaxMediaUploadBytes
		if maxBytes <= 0 {
			maxBytes = 100 << 20
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		if err != nil {
			return nil, "", &model.BadRequestError{Message: fmt.Sprintf("Failed to read response: %v", err)}
		}
		if int64(len(data)) > maxBytes {
			return nil, "", &model.BadRequestError{Message: "Media exceeds maximum allowed size"}
		}
		mime := strings.TrimSpace(resp.Header.Get("Content-Type"))
		if mime == "" {
			mime = fallbackMime
		}
		return data, mime, nil
	}
	return nil, "", &model.BadRequestError{Message: "Media must provide either url or data"}
}

// SendImage sends an image message.
func (a *App) SendImage(ctx context.Context, sessionID, rawTo string, media model.MediaData, caption, replyTo *string, fakeReply *model.FakeReplyConfig) (model.SendResponse, error) {
	return a.sendMediaCommon(ctx, sessionID, rawTo, "image", media, defaultMimetype(model.MediaTypeImage), caption, "", replyTo, fakeReply, false, nil, nil, nil, nil, nil, nil)
}

// SendVideo sends a video message.
func (a *App) SendVideo(ctx context.Context, sessionID, rawTo string, media model.MediaData, caption, replyTo *string, fakeReply *model.FakeReplyConfig) (model.SendResponse, error) {
	return a.sendMediaCommon(ctx, sessionID, rawTo, "video", media, defaultMimetype(model.MediaTypeVideo), caption, "", replyTo, fakeReply, false, nil, nil, nil, nil, nil, nil)
}

// SendAudio sends an audio or voice-note message.
func (a *App) SendAudio(ctx context.Context, sessionID, rawTo string, media model.MediaData, ptt bool, seconds *uint32, waveform *string, replyTo *string) (model.SendResponse, error) {
	var wfBytes []byte
	if waveform != nil && *waveform != "" {
		decoded, err := base64.StdEncoding.DecodeString(*waveform)
		if err != nil {
			return model.SendResponse{}, &model.BadRequestError{Message: fmt.Sprintf("Invalid waveform base64: %v", err)}
		}
		wfBytes = decoded
	}
	return a.sendMediaCommon(ctx, sessionID, rawTo, "audio", media, defaultMimetype(model.MediaTypeAudio), nil, "", replyTo, nil, ptt, seconds, wfBytes, nil, nil, nil, nil)
}

// SendDocument sends a document message.
func (a *App) SendDocument(ctx context.Context, sessionID, rawTo string, media model.MediaData, filename string, caption, replyTo *string, fakeReply *model.FakeReplyConfig) (model.SendResponse, error) {
	return a.sendMediaCommon(ctx, sessionID, rawTo, "document", media, defaultMimetype(model.MediaTypeDocument), caption, filename, replyTo, fakeReply, false, nil, nil, nil, nil, nil, nil)
}

// SendSticker sends a sticker message, applying optional WebP EXIF watermark metadata.
func (a *App) SendSticker(ctx context.Context, sessionID, rawTo string, media model.MediaData, pack, author, packID *string, emojis []string, replyTo *string) (model.SendResponse, error) {
	return a.sendMediaCommon(ctx, sessionID, rawTo, "sticker", media, defaultMimetype(model.MediaTypeSticker), nil, "", replyTo, nil, false, nil, nil, pack, author, packID, emojis)
}

func (a *App) sendMediaCommon(
	ctx context.Context,
	sessionID, rawTo, kind string,
	media model.MediaData,
	fallbackMime string,
	caption *string,
	filename string,
	replyTo *string,
	fakeReply *model.FakeReplyConfig,
	ptt bool,
	seconds *uint32,
	waveform []byte,
	pack, author, packID *string,
	emojis []string,
) (model.SendResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.SendResponse{}, err
	}
	to, err := resolveTargetJID(ctx, c, rawTo)
	if err != nil {
		return model.SendResponse{}, err
	}
	data, mimetype, err := a.resolveMediaData(ctx, media, fallbackMime)
	if err != nil {
		return model.SendResponse{}, err
	}
	if kind == "sticker" {
		data, err = wa.ApplyStickerWatermark(data, pack, author, packID, emojis)
		if err != nil {
			return model.SendResponse{}, err
		}
		mimetype = "image/webp"
	}

	recorded, err := a.admitNewChatForSend(ctx, sessionID, to, rawTo)
	if err != nil {
		return model.SendResponse{}, err
	}

	a.applyAutoPresence(ctx, c, to)
	rc, err := a.resolveReplyContext(ctx, sessionID, c, to, replyTo, nil, fakeReply)
	if err != nil {
		if recorded {
			_ = a.DB.ForgetNewChat(ctx, sessionID, to)
		}
		return model.SendResponse{}, err
	}
	payload := model.SendMediaPayload{
		Data:      data,
		Mimetype:  mimetype,
		Caption:   caption,
		Filename:  filename,
		ReplyTo:   replyTo,
		Reply:     rc,
		FakeReply: fakeReply,
		PTT:       ptt,
		Seconds:   seconds,
		Waveform:  waveform,
	}

	var msgID string
	switch kind {
	case "image":
		msgID, err = c.SendImage(ctx, to, payload)
	case "video":
		msgID, err = c.SendVideo(ctx, to, payload)
	case "audio":
		msgID, err = c.SendAudio(ctx, to, payload)
	case "document":
		msgID, err = c.SendDocument(ctx, to, payload)
	case "sticker":
		msgID, err = c.SendSticker(ctx, to, payload)
	default:
		return model.SendResponse{}, fmt.Errorf("unknown media kind %q", kind)
	}
	if err != nil {
		if recorded {
			_ = a.DB.ForgetNewChat(ctx, sessionID, to)
		}
		return model.SendResponse{}, err
	}

	a.recordOutgoingHistory(ctx, sessionID, msgID, to, kind, caption, replyTo, quotedSender(rc))
	now := time.Now().UTC().Unix()
	return model.SendResponse{
		Status:    "sent",
		MessageID: &msgID,
		Timestamp: &now,
		To:        &to,
	}, nil
}
