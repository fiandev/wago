package wa

import (
	"context"
	"encoding/base64"
	"fmt"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/fiandev/wago/internal/model"
)

func toWhatsmeowMediaType(mt model.MediaType) (whatsmeow.MediaType, error) {
	switch mt {
	case model.MediaTypeImage:
		return whatsmeow.MediaImage, nil
	case model.MediaTypeVideo:
		return whatsmeow.MediaVideo, nil
	case model.MediaTypeAudio:
		return whatsmeow.MediaAudio, nil
	case model.MediaTypeDocument:
		return whatsmeow.MediaDocument, nil
	case model.MediaTypeSticker:
		return whatsmeow.MediaImage, nil
	default:
		return "", &model.BadRequestError{Message: fmt.Sprintf("Invalid media type: %s", mt)}
	}
}

func (w *whatsmeowClient) UploadMedia(ctx context.Context, data []byte, mediaType model.MediaType) (model.UploadedMedia, error) {
	mt, err := toWhatsmeowMediaType(mediaType)
	if err != nil {
		return model.UploadedMedia{}, err
	}
	resp, err := w.client.Upload(ctx, data, mt)
	if err != nil {
		return model.UploadedMedia{}, err
	}
	return model.UploadedMedia{
		URL:           resp.URL,
		DirectPath:    resp.DirectPath,
		MediaKey:      resp.MediaKey,
		FileSHA256:    resp.FileSHA256,
		FileEncSHA256: resp.FileEncSHA256,
		FileLength:    resp.FileLength,
	}, nil
}

func (w *whatsmeowClient) DownloadMedia(ctx context.Context, params model.DownloadMediaParams) ([]byte, error) {
	mediaKey, err := base64.StdEncoding.DecodeString(params.MediaKey)
	if err != nil {
		return nil, &model.BadRequestError{Message: fmt.Sprintf("Invalid media_key base64: %v", err)}
	}
	fileSHA256, err := base64.StdEncoding.DecodeString(params.FileSHA256)
	if err != nil {
		return nil, &model.BadRequestError{Message: fmt.Sprintf("Invalid file_sha256 base64: %v", err)}
	}
	fileEncSHA256, err := base64.StdEncoding.DecodeString(params.FileEncSHA256)
	if err != nil {
		return nil, &model.BadRequestError{Message: fmt.Sprintf("Invalid file_enc_sha256 base64: %v", err)}
	}
	if params.DirectPath == "" {
		return nil, &model.BadRequestError{Message: "direct_path must not be empty"}
	}

	var downloadable whatsmeow.DownloadableMessage
	dp := params.DirectPath
	fl := params.FileLength

	switch params.MediaType {
	case model.MediaTypeImage:
		downloadable = &waE2E.ImageMessage{
			DirectPath:    &dp,
			MediaKey:      mediaKey,
			FileSHA256:    fileSHA256,
			FileEncSHA256: fileEncSHA256,
			FileLength:    &fl,
		}
	case model.MediaTypeVideo:
		downloadable = &waE2E.VideoMessage{
			DirectPath:    &dp,
			MediaKey:      mediaKey,
			FileSHA256:    fileSHA256,
			FileEncSHA256: fileEncSHA256,
			FileLength:    &fl,
		}
	case model.MediaTypeAudio:
		downloadable = &waE2E.AudioMessage{
			DirectPath:    &dp,
			MediaKey:      mediaKey,
			FileSHA256:    fileSHA256,
			FileEncSHA256: fileEncSHA256,
			FileLength:    &fl,
		}
	case model.MediaTypeDocument:
		downloadable = &waE2E.DocumentMessage{
			DirectPath:    &dp,
			MediaKey:      mediaKey,
			FileSHA256:    fileSHA256,
			FileEncSHA256: fileEncSHA256,
			FileLength:    &fl,
		}
	case model.MediaTypeSticker:
		downloadable = &waE2E.StickerMessage{
			DirectPath:    &dp,
			MediaKey:      mediaKey,
			FileSHA256:    fileSHA256,
			FileEncSHA256: fileEncSHA256,
			FileLength:    &fl,
		}
	default:
		return nil, &model.BadRequestError{Message: fmt.Sprintf("Invalid media type: %s", params.MediaType)}
	}

	return w.client.Download(ctx, downloadable)
}

func buildMediaContextInfo(to string, replyTo *string, fakeReply *model.FakeReplyConfig) *waE2E.ContextInfo {
	if fakeReply != nil {
		return buildFakeReplyContext(fakeReply)
	}
	if replyTo != nil && *replyTo != "" {
		return &waE2E.ContextInfo{
			StanzaID:  proto.String(*replyTo),
			RemoteJID: proto.String(to),
		}
	}
	return nil
}

func (w *whatsmeowClient) SendImage(ctx context.Context, to string, params model.SendMediaPayload) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}
	up, err := w.client.Upload(ctx, params.Data, whatsmeow.MediaImage)
	if err != nil {
		return "", err
	}
	msg := &waE2E.Message{
		ImageMessage: &waE2E.ImageMessage{
			URL:           &up.URL,
			DirectPath:    &up.DirectPath,
			MediaKey:      up.MediaKey,
			FileSHA256:    up.FileSHA256,
			FileEncSHA256: up.FileEncSHA256,
			FileLength:    proto.Uint64(uint64(len(params.Data))),
			Mimetype:      proto.String(params.Mimetype),
			Caption:       params.Caption,
			ContextInfo:   buildMediaContextInfo(to, params.ReplyTo, params.FakeReply),
		},
	}
	resp, err := w.client.SendMessage(ctx, jid, msg)
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

func (w *whatsmeowClient) SendVideo(ctx context.Context, to string, params model.SendMediaPayload) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}
	up, err := w.client.Upload(ctx, params.Data, whatsmeow.MediaVideo)
	if err != nil {
		return "", err
	}
	msg := &waE2E.Message{
		VideoMessage: &waE2E.VideoMessage{
			URL:           &up.URL,
			DirectPath:    &up.DirectPath,
			MediaKey:      up.MediaKey,
			FileSHA256:    up.FileSHA256,
			FileEncSHA256: up.FileEncSHA256,
			FileLength:    proto.Uint64(uint64(len(params.Data))),
			Mimetype:      proto.String(params.Mimetype),
			Caption:       params.Caption,
			ContextInfo:   buildMediaContextInfo(to, params.ReplyTo, params.FakeReply),
		},
	}
	resp, err := w.client.SendMessage(ctx, jid, msg)
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

func (w *whatsmeowClient) SendAudio(ctx context.Context, to string, params model.SendMediaPayload) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}
	up, err := w.client.Upload(ctx, params.Data, whatsmeow.MediaAudio)
	if err != nil {
		return "", err
	}
	msg := &waE2E.Message{
		AudioMessage: &waE2E.AudioMessage{
			URL:           &up.URL,
			DirectPath:    &up.DirectPath,
			MediaKey:      up.MediaKey,
			FileSHA256:    up.FileSHA256,
			FileEncSHA256: up.FileEncSHA256,
			FileLength:    proto.Uint64(uint64(len(params.Data))),
			Mimetype:      proto.String(params.Mimetype),
			PTT:           proto.Bool(params.PTT),
			Seconds:       params.Seconds,
			Waveform:      params.Waveform,
			ContextInfo:   buildMediaContextInfo(to, params.ReplyTo, nil),
		},
	}
	resp, err := w.client.SendMessage(ctx, jid, msg)
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

func (w *whatsmeowClient) SendDocument(ctx context.Context, to string, params model.SendMediaPayload) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}
	up, err := w.client.Upload(ctx, params.Data, whatsmeow.MediaDocument)
	if err != nil {
		return "", err
	}
	msg := &waE2E.Message{
		DocumentMessage: &waE2E.DocumentMessage{
			URL:           &up.URL,
			DirectPath:    &up.DirectPath,
			MediaKey:      up.MediaKey,
			FileSHA256:    up.FileSHA256,
			FileEncSHA256: up.FileEncSHA256,
			FileLength:    proto.Uint64(uint64(len(params.Data))),
			Mimetype:      proto.String(params.Mimetype),
			FileName:      proto.String(params.Filename),
			Caption:       params.Caption,
			ContextInfo:   buildMediaContextInfo(to, params.ReplyTo, params.FakeReply),
		},
	}
	resp, err := w.client.SendMessage(ctx, jid, msg)
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

func (w *whatsmeowClient) SendSticker(ctx context.Context, to string, params model.SendMediaPayload) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}
	up, err := w.client.Upload(ctx, params.Data, whatsmeow.MediaImage)
	if err != nil {
		return "", err
	}
	msg := &waE2E.Message{
		StickerMessage: &waE2E.StickerMessage{
			URL:           &up.URL,
			DirectPath:    &up.DirectPath,
			MediaKey:      up.MediaKey,
			FileSHA256:    up.FileSHA256,
			FileEncSHA256: up.FileEncSHA256,
			FileLength:    proto.Uint64(uint64(len(params.Data))),
			Mimetype:      proto.String(params.Mimetype),
			ContextInfo:   buildMediaContextInfo(to, params.ReplyTo, nil),
		},
	}
	resp, err := w.client.SendMessage(ctx, jid, msg)
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}
