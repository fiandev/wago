package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func minimalLosslessWebP() []byte {
	// Minimal valid RIFF/WEBP with a 1x1 VP8L lossless chunk.
	vp8l := []byte{0x2F, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	var sz [4]byte
	binary.LittleEndian.PutUint32(sz[:], uint32(4+8+len(vp8l)))
	buf.Write(sz[:])
	buf.WriteString("WEBP")
	buf.WriteString("VP8L")
	binary.LittleEndian.PutUint32(sz[:], uint32(len(vp8l)))
	buf.Write(sz[:])
	buf.Write(vp8l)
	return buf.Bytes()
}

func doMultipartUpload(t *testing.T, srv *Server, path, token, fieldName, filename string, data []byte, fields map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if data != nil {
		fw, err := mw.CreateFormFile(fieldName, filename)
		if err != nil {
			t.Fatalf("create form file: %v", err)
		}
		if _, err := fw.Write(data); err != nil {
			t.Fatalf("write form file: %v", err)
		}
	}
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatalf("write field %s: %v", k, err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)

	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestMediaUploadAndDownload(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	setupConnectedSession(t, drv, srv, "media1")

	// Missing token -> 401
	rec, _ := doMultipartUpload(t, srv, "/api/v1/sessions/media1/media/upload", "", "file", "test.png", []byte("png"), map[string]string{"media_type": "image"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// Unknown session -> 404
	rec, _ = doMultipartUpload(t, srv, "/api/v1/sessions/missing/media/upload", testSuperadmin, "file", "test.png", []byte("png"), map[string]string{"media_type": "image"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}

	// Valid upload -> 200
	rec, out := doMultipartUpload(t, srv, "/api/v1/sessions/media1/media/upload", testSuperadmin, "file", "photo.jpg", []byte("hello-image"), map[string]string{
		"media_type": "image",
		"mimetype":   "image/jpeg",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("upload_media: %d %s", rec.Code, rec.Body.String())
	}
	if out["media_type"] != "image" || out["mimetype"] != "image/jpeg" || out["url"] == "" {
		t.Fatalf("unexpected upload response: %v", out)
	}

	// Valid download -> 200
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/media1/media/download", testSuperadmin, map[string]any{
		"direct_path":     out["direct_path"],
		"media_key":       out["media_key"],
		"file_sha256":     out["file_sha256"],
		"file_enc_sha256": out["file_enc_sha256"],
		"file_length":     11,
		"media_type":      "image",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("download_media: %d %s", rec.Code, rec.Body.String())
	}
	if out["data"] != base64.StdEncoding.EncodeToString([]byte("downloaded-bytes")) {
		t.Fatalf("unexpected download data: %v", out)
	}

	// Forwarding a full MediaPointer / UploadMediaResponse (with extra fields
	// like mimetype, width, height, kind) must also succeed -> 200.
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/media1/media/download", testSuperadmin, map[string]any{
		"direct_path":     "/o1/v/t24/f2/m628/test",
		"media_key":       "iOsls0pUNqkK7+hIPIraevPoravMRlLmnsAYC5hCQbs=",
		"file_sha256":     "1zliEoc4zr99+VZxGSNAxUlok/FMpAJp/l0KjxQ6RL0=",
		"file_enc_sha256": "YhYEoeZ5fhOdYjSbiPooHqaO+y/3iSxJ7JIv5M/rQB4=",
		"file_length":     157541,
		"media_type":      "video",
		"mimetype":        "video/mp4",
		"width":           720,
		"height":          1280,
		"kind":            "video",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("download_media with extra fields: %d %s", rec.Code, rec.Body.String())
	}
	if out["data"] != base64.StdEncoding.EncodeToString([]byte("downloaded-bytes")) {
		t.Fatalf("unexpected download data: %v", out)
	}
}

func TestMediaMessagesSend(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "mmedia")

	b64 := base64.StdEncoding.EncodeToString([]byte("payload"))
	webpB64 := base64.StdEncoding.EncodeToString(minimalLosslessWebP())

	// 1. send_image
	rec, out := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/mmedia/messages/image", testSuperadmin, map[string]any{
		"to":      "6281234567890",
		"image":   map[string]any{"data": b64, "mimetype": "image/jpeg"},
		"caption": "pic",
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("send_image: %d %v", rec.Code, out)
	}
	if len(fc.sentImages) != 1 {
		t.Fatalf("expected 1 sent image, got %d", len(fc.sentImages))
	}

	// 2. send_video
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/mmedia/messages/video", testSuperadmin, map[string]any{
		"to":    "6281234567890",
		"video": map[string]any{"data": b64, "mimetype": "video/mp4"},
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("send_video: %d %v", rec.Code, out)
	}

	// 3. send_audio
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/mmedia/messages/audio", testSuperadmin, map[string]any{
		"to":      "6281234567890",
		"audio":   map[string]any{"data": b64, "mimetype": "audio/ogg"},
		"ptt":     true,
		"seconds": 3,
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("send_audio: %d %v", rec.Code, out)
	}

	// 4. send_document
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/mmedia/messages/document", testSuperadmin, map[string]any{
		"to":       "6281234567890",
		"document": map[string]any{"data": b64, "mimetype": "application/pdf"},
		"filename": "report.pdf",
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("send_document: %d %v", rec.Code, out)
	}

	// 5. send_sticker with EXIF watermark
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/mmedia/messages/sticker", testSuperadmin, map[string]any{
		"to":      "6281234567890",
		"sticker": map[string]any{"data": webpB64, "mimetype": "image/webp"},
		"pack":    "My Pack",
		"author":  "Wago",
		"emojis":  []string{"🔥"},
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("send_sticker: %d %v", rec.Code, out)
	}
	if len(fc.sentStickers) != 1 || !bytes.Contains(fc.sentStickers[0].Data, []byte("EXIF")) {
		t.Fatalf("expected sticker with EXIF chunk")
	}

	// SSRF guard: private URL -> 400
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/mmedia/messages/image", testSuperadmin, map[string]any{
		"to":    "6281234567890",
		"image": map[string]any{"url": "http://127.0.0.1/secret.jpg"},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for SSRF URL, got %d", rec.Code)
	}

	// send_at in the future -> pending
	future := time.Now().UTC().Add(2 * time.Minute).Format(time.RFC3339)
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/mmedia/messages/image", testSuperadmin, map[string]any{
		"to":      "6281234567890",
		"image":   map[string]any{"data": b64, "mimetype": "image/jpeg"},
		"send_at": future,
	})
	if rec.Code != http.StatusOK || out["status"] != "pending" {
		t.Fatalf("expected scheduled pending, got %d %v", rec.Code, out)
	}
}
