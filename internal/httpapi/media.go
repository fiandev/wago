package httpapi

import (
	"context"
	"io"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

type uploadMediaForm struct {
	File      huma.FormFile `form:"file" required:"true"`
	MediaType string        `form:"media_type" required:"false"`
	Mimetype  string        `form:"mimetype" required:"false"`
}

func inferMediaType(contentType string) model.MediaType {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	switch {
	case ct == "image/webp":
		return model.MediaTypeSticker
	case strings.HasPrefix(ct, "image/"):
		return model.MediaTypeImage
	case strings.HasPrefix(ct, "video/"):
		return model.MediaTypeVideo
	case strings.HasPrefix(ct, "audio/"):
		return model.MediaTypeAudio
	default:
		return model.MediaTypeDocument
	}
}

func parseMediaType(s string) (model.MediaType, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "image":
		return model.MediaTypeImage, nil
	case "video":
		return model.MediaTypeVideo, nil
	case "audio":
		return model.MediaTypeAudio, nil
	case "document":
		return model.MediaTypeDocument, nil
	case "sticker":
		return model.MediaTypeSticker, nil
	default:
		return "", &model.BadRequestError{Message: "Invalid media type: " + s}
	}
}

func registerMediaRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	maxUploadBytes := a.Config.MaxMediaUploadBytes
	if maxUploadBytes <= 0 {
		maxUploadBytes = 100 << 20
	}

	// 1. POST /api/v1/sessions/{session_id}/media/upload
	huma.Register(api, huma.Operation{
		OperationID:  "upload_media",
		Method:       http.MethodPost,
		Path:         "/api/v1/sessions/{session_id}/media/upload",
		Tags:         []string{"media"},
		Security:     sec,
		MaxBodyBytes: maxUploadBytes,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		RawBody   huma.MultipartFormFiles[uploadMediaForm]
	}) (*struct {
		Body model.UploadMediaResult
	}, error) {
		form := input.RawBody.Data()
		if form == nil || !form.File.IsSet {
			return nil, MapError(a.Logger, &model.BadRequestError{Message: "No file provided"})
		}
		defer func() { _ = form.File.Close() }()

		limit := a.Config.MaxMediaUploadBytes
		if limit <= 0 {
			limit = 100 << 20
		}
		data, err := io.ReadAll(io.LimitReader(form.File, limit+1))
		if err != nil {
			return nil, MapError(a.Logger, &model.BadRequestError{Message: err.Error()})
		}
		if int64(len(data)) > limit {
			return nil, MapError(a.Logger, &model.BadRequestError{Message: "Media upload exceeds size limit"})
		}

		mimetype := strings.TrimSpace(form.Mimetype)
		if mimetype == "" {
			mimetype = strings.TrimSpace(form.File.ContentType)
		}

		var mt model.MediaType
		if strings.TrimSpace(form.MediaType) != "" {
			mt, err = parseMediaType(form.MediaType)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
		} else if mimetype != "" {
			mt = inferMediaType(mimetype)
		} else {
			return nil, MapError(a.Logger, &model.BadRequestError{Message: "Media type not specified"})
		}

		resp, err := a.UploadMedia(ctx, input.SessionID, data, mt, mimetype)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.UploadMediaResult
		}{Body: resp}, nil
	})

	// 2. POST /api/v1/sessions/{session_id}/media/download
	huma.Register(api, huma.Operation{
		OperationID: "download_media",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/media/download",
		Tags:        []string{"media"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      model.DownloadMediaParams
	}) (*struct {
		Body model.DownloadMediaResult
	}, error) {
		resp, err := a.DownloadMedia(ctx, input.SessionID, input.Body)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.DownloadMediaResult
		}{Body: resp}, nil
	})
}
