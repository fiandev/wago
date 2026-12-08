package httpapi

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/cloud"
)

const flowExchangePath = "/api/v1/sessions/cloud-main/cloud/flow-endpoint/exchange"
const flowTestAppSecret = "app-secret-cloud-main"

type flowTestKey struct {
	privPEM string
	pub     *rsa.PublicKey
}

func newFlowTestKey(t *testing.T) flowTestKey {
	t.Helper()
	privPEM, pubB64, err := cloud.GenerateFlowKeyPair()
	if err != nil {
		t.Fatalf("GenerateFlowKeyPair: %v", err)
	}
	der, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil {
		t.Fatalf("decode public key: %v", err)
	}
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		t.Fatalf("parse public key: %v", err)
	}
	return flowTestKey{privPEM: privPEM, pub: parsed.(*rsa.PublicKey)}
}

func (k flowTestKey) envelope(t *testing.T, aesKey, iv, payload []byte) []byte {
	t.Helper()
	wrapped, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, k.pub, aesKey, nil)
	if err != nil {
		t.Fatalf("wrap AES key: %v", err)
	}
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, 16)
	if err != nil {
		t.Fatal(err)
	}
	sealed := gcm.Seal(nil, iv, payload, nil)
	body, err := json.Marshal(map[string]string{
		"encrypted_flow_data": base64.StdEncoding.EncodeToString(sealed),
		"encrypted_aes_key":   base64.StdEncoding.EncodeToString(wrapped),
		"initial_vector":      base64.StdEncoding.EncodeToString(iv),
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func flowTestKeyMaterial(t *testing.T) (aesKey, iv []byte) {
	t.Helper()
	aesKey = make([]byte, 16)
	iv = make([]byte, 16)
	if _, err := rand.Read(aesKey); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(iv); err != nil {
		t.Fatal(err)
	}
	return aesKey, iv
}

// decryptFlowTestResponse opens the flipped-IV response body.
func decryptFlowTestResponse(t *testing.T, aesKey, iv, body []byte) json.RawMessage {
	t.Helper()
	ciphertext, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(body)))
	if err != nil {
		t.Fatalf("response is not base64: %v (body %q)", err, body)
	}
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, 16)
	if err != nil {
		t.Fatal(err)
	}
	flipped := make([]byte, 16)
	for i, b := range iv {
		flipped[i] = ^b
	}
	plaintext, err := gcm.Open(nil, flipped, ciphertext, nil)
	if err != nil {
		t.Fatalf("decrypt response: %v", err)
	}
	return json.RawMessage(plaintext)
}

func seedFlowKey(t *testing.T, a *app.App, sessionID, privPEM string, forward *string) {
	t.Helper()
	if err := a.DB.SetFlowEndpoint(t.Context(), sessionID, privPEM, forward); err != nil {
		t.Fatalf("SetFlowEndpoint: %v", err)
	}
}

func postFlowExchange(srv *Server, body []byte, signature string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, flowExchangePath, bytes.NewReader(body))
	if signature != "" {
		req.Header.Set("X-Hub-Signature-256", signature)
	}
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	return rec
}

func TestFlowExchangePing(t *testing.T) {
	srv, a, _ := newTestServerWithCloud(t)
	key := newFlowTestKey(t)
	seedFlowKey(t, a, "cloud-main", key.privPEM, nil)

	aesKey, iv := flowTestKeyMaterial(t)
	body := key.envelope(t, aesKey, iv, []byte(`{"version":"3.0","action":"ping"}`))
	rec := postFlowExchange(srv, body, cloud.SignMetaPayload(flowTestAppSecret, body))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain" {
		t.Fatalf("content-type = %q, want text/plain", ct)
	}
	reply := decryptFlowTestResponse(t, aesKey, iv, rec.Body.Bytes())
	var decoded map[string]any
	if err := json.Unmarshal(reply, &decoded); err != nil {
		t.Fatalf("response JSON: %v", err)
	}
	data := decoded["data"].(map[string]any)
	if data["status"] != "active" {
		t.Fatalf("ping response = %s", reply)
	}
}

func TestFlowExchangeForwardRoundTrip(t *testing.T) {
	srv, a, _ := newTestServerWithCloud(t)
	key := newFlowTestKey(t)

	var gotSession string
	var gotBody []byte
	forward := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSession = r.Header.Get("X-Waxum-Session-Id")
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"screen":"SUCCESS","data":{"echo":"ok"}}`)
	}))
	defer forward.Close()

	seedFlowKey(t, a, "cloud-main", key.privPEM, &forward.URL)

	original := newCloudFlowForwardClient
	newCloudFlowForwardClient = func() *http.Client { return forward.Client() }
	t.Cleanup(func() { newCloudFlowForwardClient = original })

	aesKey, iv := flowTestKeyMaterial(t)
	payload := []byte(`{"version":"3.0","action":"INIT","flow_token":"tok-1","data":{"q":"x"}}`)
	body := key.envelope(t, aesKey, iv, payload)
	rec := postFlowExchange(srv, body, cloud.SignMetaPayload(flowTestAppSecret, body))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	reply := decryptFlowTestResponse(t, aesKey, iv, rec.Body.Bytes())
	want := `{"screen":"SUCCESS","data":{"echo":"ok"}}`
	if string(reply) != want {
		t.Fatalf("forwarded reply = %s, want %s", reply, want)
	}
	if gotSession != "cloud-main" {
		t.Errorf("forward session header = %q, want cloud-main", gotSession)
	}
	var got, wantPayload any
	_ = json.Unmarshal(gotBody, &got)
	_ = json.Unmarshal(payload, &wantPayload)
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(wantPayload)
	if string(gotJSON) != string(wantJSON) {
		t.Errorf("forwarded body = %s, want %s", gotJSON, wantJSON)
	}
}

func TestFlowExchangeForwardHandlerError(t *testing.T) {
	srv, a, _ := newTestServerWithCloud(t)
	key := newFlowTestKey(t)
	forward := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer forward.Close()
	seedFlowKey(t, a, "cloud-main", key.privPEM, &forward.URL)

	original := newCloudFlowForwardClient
	newCloudFlowForwardClient = func() *http.Client { return forward.Client() }
	t.Cleanup(func() { newCloudFlowForwardClient = original })

	aesKey, iv := flowTestKeyMaterial(t)
	body := key.envelope(t, aesKey, iv, []byte(`{"action":"INIT"}`))
	rec := postFlowExchange(srv, body, cloud.SignMetaPayload(flowTestAppSecret, body))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body %s)", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "flow handler failed" {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

func TestFlowExchangeMissingEndpointConfig(t *testing.T) {
	srv, _, _ := newTestServerWithCloud(t)
	rec := postFlowExchange(srv, []byte(`{}`), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if rec.Body.String() != "flow endpoint not configured" {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

func TestFlowExchangeUnknownSession(t *testing.T) {
	srv, _, _ := newTestServerWithCloud(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/does-not-exist/cloud/flow-endpoint/exchange", bytes.NewReader([]byte(`{}`)))
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if rec.Body.String() != "unknown cloud session" {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

func TestFlowExchangeBadSignature(t *testing.T) {
	srv, a, _ := newTestServerWithCloud(t)
	key := newFlowTestKey(t)
	seedFlowKey(t, a, "cloud-main", key.privPEM, nil)

	aesKey, iv := flowTestKeyMaterial(t)
	body := key.envelope(t, aesKey, iv, []byte(`{"action":"ping"}`))
	for _, sig := range []string{"", "sha256=deadbeef", "md5=whatever"} {
		rec := postFlowExchange(srv, body, sig)
		if rec.Code != 432 {
			t.Fatalf("signature %q status = %d, want 432", sig, rec.Code)
		}
		if rec.Body.String() != "invalid signature" {
			t.Fatalf("body = %q", rec.Body.String())
		}
	}
}

func TestFlowExchangeDecryptionFailure(t *testing.T) {
	srv, a, _ := newTestServerWithCloud(t)
	stored := newFlowTestKey(t)
	seedFlowKey(t, a, "cloud-main", stored.privPEM, nil)

	// Envelope wrapped for a different key: RSA unwrap must fail, and the
	// route must not reveal which step failed.
	wrong := newFlowTestKey(t)
	aesKey, iv := flowTestKeyMaterial(t)
	body := wrong.envelope(t, aesKey, iv, []byte(`{"action":"ping"}`))
	rec := postFlowExchange(srv, body, cloud.SignMetaPayload(flowTestAppSecret, body))
	if rec.Code != 421 {
		t.Fatalf("status = %d, want 421 (body %s)", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "decryption failed" {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

func TestFlowExchangeMalformed(t *testing.T) {
	srv, a, _ := newTestServerWithCloud(t)
	key := newFlowTestKey(t)
	seedFlowKey(t, a, "cloud-main", key.privPEM, nil)

	cases := []struct {
		name string
		body []byte
		want string
	}{
		{"not JSON", []byte(`not json`), "invalid JSON"},
		{"empty object", []byte(`{}`), "malformed request"},
		{"bad base64", []byte(`{"encrypted_aes_key":"!!!","encrypted_flow_data":"x","initial_vector":"AwMDAwMDAwMDAwMDAwMDAw=="}`), "malformed request"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := postFlowExchange(srv, tc.body, cloud.SignMetaPayload(flowTestAppSecret, tc.body))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			if rec.Body.String() != tc.want {
				t.Fatalf("body = %q, want %q", rec.Body.String(), tc.want)
			}
		})
	}
}

func TestFlowExchangeNoForwardURL(t *testing.T) {
	srv, a, _ := newTestServerWithCloud(t)
	key := newFlowTestKey(t)
	seedFlowKey(t, a, "cloud-main", key.privPEM, nil)

	aesKey, iv := flowTestKeyMaterial(t)
	body := key.envelope(t, aesKey, iv, []byte(`{"action":"INIT"}`))
	rec := postFlowExchange(srv, body, cloud.SignMetaPayload(flowTestAppSecret, body))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body %s)", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "no flow handler configured" {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

// TestFlowExchangeSSRFRejected proves the forward always goes through the
// netguard client: a stored loopback forward URL never connects.
func TestFlowExchangeSSRFRejected(t *testing.T) {
	srv, a, _ := newTestServerWithCloud(t)
	key := newFlowTestKey(t)

	var hits atomic.Int32
	forward := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer forward.Close()
	seedFlowKey(t, a, "cloud-main", key.privPEM, &forward.URL)

	aesKey, iv := flowTestKeyMaterial(t)
	body := key.envelope(t, aesKey, iv, []byte(`{"action":"INIT"}`))
	rec := postFlowExchange(srv, body, cloud.SignMetaPayload(flowTestAppSecret, body))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body %s)", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "flow handler failed" {
		t.Fatalf("body = %q", rec.Body.String())
	}
	if hits.Load() != 0 {
		t.Fatalf("loopback forward server was reached %d times, want 0", hits.Load())
	}
}
