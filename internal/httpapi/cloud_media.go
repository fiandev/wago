package httpapi

// Cloud API media proxy (bearer-protected, non-OpenAPI).
//
// The Rust service exposes these routes outside api/openapi.json because their
// payloads are Meta-specific: upload returns an opaque media id, while download
// streams bytes. They are mounted as plain chi handlers in cloud_raw.go.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/cloud"
)

const (
	cloudMediaFieldName      = "file"
	cloudMediaUploadFilename = "upload"
	cloudMediaDownloadTimout = 60 * time.Second
	cloudMediaErrorBodyBytes = 8 << 10
)

// NewCloudMediaUploadHandler handles POST .../cloud/media (multipart, field
// "file"). It uploads to Meta and returns Meta's JSON verbatim.
func NewCloudMediaUploadHandler(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sessionID := chi.URLParam(r, "session_id")
		client, err := a.CloudClient(r.Context(), sessionID)
		if err != nil {
			writeMappedCloudError(w, a, err)
			return
		}

		maxBytes := a.Config.MaxMediaUploadBytes
		if maxBytes <= 0 {
			maxBytes = 100 << 20
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBytes)

		file, header, err := r.FormFile(cloudMediaFieldName)
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeError(w, http.StatusRequestEntityTooLarge, "Uploaded file is too large")
				return
			}
			if errors.Is(err, http.ErrMissingFile) {
				writeError(w, http.StatusBadRequest, "No file provided")
				return
			}
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		defer func() { _ = file.Close() }()

		data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeError(w, http.StatusRequestEntityTooLarge, "Uploaded file is too large")
				return
			}
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if int64(len(data)) > maxBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "Uploaded file is too large")
			return
		}

		mimeType := strings.TrimSpace(header.Header.Get("Content-Type"))
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}

		resp, err := client.PostMultipart(r.Context(), client.PhoneNumberID()+"/media", nil, &cloud.Multipart{
			Fields: map[string]string{"messaging_product": "whatsapp"},
			Files: []cloud.MultipartFile{{
				Field:       cloudMediaFieldName,
				Filename:    cloudMediaUploadFilename,
				ContentType: mimeType,
				Data:        data,
			}},
		})
		if err != nil {
			writeMappedCloudError(w, a, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	}
}

// NewCloudMediaGetHandler handles GET .../cloud/media/{media_id}: metadata and
// the short-lived download URL.
func NewCloudMediaGetHandler(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		client, mediaID, ok := cloudMediaClient(w, r, a)
		if !ok {
			return
		}
		resp, err := client.Get(r.Context(), mediaID, cloudMediaQuery(client))
		if err != nil {
			writeMappedCloudError(w, a, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	}
}

// NewCloudMediaDeleteHandler handles DELETE .../cloud/media/{media_id}.
func NewCloudMediaDeleteHandler(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		client, mediaID, ok := cloudMediaClient(w, r, a)
		if !ok {
			return
		}
		resp, err := client.Delete(r.Context(), mediaID, cloudMediaQuery(client), nil)
		if err != nil {
			writeMappedCloudError(w, a, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	}
}

// NewCloudMediaDownloadHandler handles GET .../cloud/media/{media_id}/download.
// It resolves the metadata, fetches the signed Graph URL with the same bearer
// token, and streams the bytes without persisting them.
func NewCloudMediaDownloadHandler(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		client, mediaID, ok := cloudMediaClient(w, r, a)
		if !ok {
			return
		}
		metaRaw, err := client.Get(r.Context(), mediaID, cloudMediaQuery(client))
		if err != nil {
			writeMappedCloudError(w, a, err)
			return
		}

		var meta struct {
			URL      string `json:"url"`
			MimeType string `json:"mime_type"`
		}
		if err := json.Unmarshal(metaRaw, &meta); err != nil {
			writeError(w, http.StatusInternalServerError, "Meta media metadata was not valid JSON")
			return
		}
		if meta.URL == "" {
			writeError(w, http.StatusInternalServerError, "media metadata had no url")
			return
		}

		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, meta.URL, nil)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		req.Header.Set("Authorization", "Bearer "+client.Credentials().AccessToken)

		httpClient := &http.Client{Timeout: cloudMediaDownloadTimout}
		resp, err := httpClient.Do(req)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "cloud api request failed: "+err.Error())
			return
		}
		defer func() { _ = resp.Body.Close() }()

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, cloudMediaErrorBodyBytes))
			graphErr := &cloud.APIError{Status: resp.StatusCode, Body: string(body)}
			writeMappedCloudError(w, a, graphErr)
			return
		}

		contentType := strings.TrimSpace(meta.MimeType)
		if contentType == "" {
			contentType = resp.Header.Get("Content-Type")
		}
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(http.StatusOK)
		if _, err := io.Copy(w, resp.Body); err != nil && a.Logger != nil {
			a.Logger.Debug("cloud media download stream interrupted", "session_id", chi.URLParam(r, "session_id"), "error", err)
		}
	}
}

func cloudMediaClient(w http.ResponseWriter, r *http.Request, a *app.App) (*cloud.SessionClient, string, bool) {
	client, err := a.CloudClient(r.Context(), chi.URLParam(r, "session_id"))
	if err != nil {
		writeMappedCloudError(w, a, err)
		return nil, "", false
	}
	mediaID := chi.URLParam(r, "media_id")
	if err := cloud.ValidateGraphID(mediaID); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid media id: "+mediaID)
		return nil, "", false
	}
	return client, mediaID, true
}

func cloudMediaQuery(client *cloud.SessionClient) url.Values {
	return url.Values{"phone_number_id": {client.PhoneNumberID()}}
}
