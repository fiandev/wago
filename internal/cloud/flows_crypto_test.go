package cloud

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
)

// katPrivatePEM is a 2048-bit RSA key generated once by Python's `cryptography`
// package (an implementation independent of Go's crypto/rsa). The accompanying
// wrapped-key and AES-GCM values below were produced by that same tool, so the
// test is a genuine known-answer vector rather than a self-consistent round
// trip.
const katPrivatePEM = `-----BEGIN PRIVATE KEY-----
MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC6OnP0nzX7i2Zd
3TMmYPdbcGPQn75l9j7qt8lwJlSX44vUm/Q1waLx3rsOJHpqMPBo9WBjOogAdkx6
eP0rCAf36FigBdKpQz9K0I+XGmd9DaoFXKNjWeDkTCo8LkSdp8HkYaAo91oYCz3J
dPjlwBNDlht6RTLaSGiQAEyWlVFScVy6HSIaLOzEzTp4AjZ50szTgWwbGPmDPLNA
WfB3tOQJKsWliZUAljbxDx14AGxoY4FzPfnTYxYjOVfI4i51qWevZcGMFitdBYJX
E+XsVL20wUwPWJOOP3oMuZLWMTtWW0uRaf4Oz+0rP1le+Lt8qYErvPvWz/s2hwWe
4B9eLuBVAgMBAAECggEATGLEhD631EVSCEc+f0v/ufRoJL8ZSFZQaVNYX1WBlkmh
5ePQMCqMTRx4am0g/ySyv8KCNkFgXpwnc4bkBT4GkrOtgnnQ9lecgvH4K9kLQNqV
dhyQ8iQAIHRzUHsD7wzL9YLrwFHxFPKrddIyc36tCChufeEbYjiYFxTgVVXK5P7i
IR10nnNSXsrduWNLLzmUpPB2PQmU3iNeAnLtJf7IrCUevP/TMelIIQCSoxjENEXz
r70Nqjv8DXjJn4v8XRrKwo1wo2CwlfOFf9lue8hQGoO6v4TNq+JKWX/HqTJgVm/q
QnalXS/4HFQAYOo2F3jAA9v43pOZLSQf1mybc4lvYwKBgQDqZUR3/qJ2uy1Hq8/t
LzoE4fNxi6H/4G258FwiSpqvYC/yhj5aOgoT+yIe05e2zc8dOSfIivP8GCC8pqfV
V2LzU1gO15JZX14C4/oRoSr+ZYQ8dFR5wHmlH2+5VlpnKzHfN7g8A9QOswksLOEm
c5/Dc3B2VIgT5gYxLn+32M5ajwKBgQDLZKUIJC3Vqh0UUmme4H2cw8yLhNy/HjuS
OE/53qZ2g6QXsYcoYQ2kq3This+11jaC7GJMeBspK+aLxPwGHM1pAmKbFZoDvm2g
F4Vc6tKhIvxFh1rO9WUN0PNi4K0gQukTzKB/qZh8a3paCqVWCrX9Hr7mD2lRfyoY
xw2f3TYY2wKBgCxBjpnxdA9i6/u6TvoDjrrZRrPLn3zGjTEsVtkKqQYv7R2nhyJW
Dw0Sv7B+Vwjm9xIXdpGA2uxgSd4UwV+grkgvFlNHFJTXUtLM5Kxrd8istjkL5d9P
Hii1NM0TpuIP38y7ooeCWYmk+DhlCOXPsvyeUT+mWkMXjVe/5dF6mAu1AoGBAJ1j
FxVSsakJxxDHqPWJL4pUNP6tZAf8BArkynZHJTbGLP8sn7LOTzlid8JjoNFLnsj2
1CXqNtJIJ1F2r7KnLQgaEWWCdLh67eeY69j32N9Z7C59S/akC3uCeiPEShOR0zw/
9t5yxQ1aOcZdQI1xIlxpIz1xJYUrys57kX5oNglLAoGAesQBtyC1LqTGisumownr
bYAAeonpiyPvEOmiiNoADsizUOPa8YXyZ7RYQdTreKvOUpCB4VBJp8UeTjnorl3L
Mw+ShR5/xcdt4zF959rtD3ap7DULpLl+CEUfzTsXtOxEnOqyqg1kSO+FfFUQ3O+a
ELaqcypoIp7+mIhfUU8IqwQ=
-----END PRIVATE KEY-----
`

// Rust's known-answer vector (src/cloud/flows_crypto.rs) uses AES key bytes
// [7;16] and IV bytes [3;16]. The AES-GCM ciphertext and expected response were
// produced by Node's crypto.createCipheriv("aes-128-gcm", key, iv16) - exactly
// the call in Meta's reference endpoint.
const (
	katAESKeyB64     = "BwcHBwcHBwcHBwcHBwcHBw=="
	katIVB64         = "AwMDAwMDAwMDAwMDAwMDAw=="
	katFlowDataB64   = "5NCE4Fae2vYxAzFbUsEzlDPDy7Z/1Oe0F8AbcI3p5ySwa2BprWH4ZeXidDkE8h/3yQ=="
	katRustResponse  = "srb6MSaUwYvqjusc3lmYnpa1xrQ4K6zn5LykK7K/1OgV6M7j9NauFfih9Hg="
	katWrappedKeyB64 = "ttoqc7YdYKCPdQl/3IfyA90foIFY5KDqx8QEe9Kav5JzI6sJg0LQXht/tK77nIFNWLeUeue0W4MsaMFcPJ97bUYVXB4EfuDbpXz0dDdmiTC6CMZ/ZlbbWYY/gxVbId5aOhqC9FsGZ82CWn26gyUwrAt98GEd/22Ky2SBbdBjCqVcJtNQ5GdTgFpBz7YBfS+lvFBCECydtwLaSZ3nuGxHGlstQ1cxtAraI01ScDUmdIRdJoIi0mvNUC7COYzf2sScy/52M1VMK1YeScxzku/pnr8WJrkp7HkWnJcjCx+OyqAQOF5K5VnOWYFOUZ+QQNW1kwg+xDKJwSrEwKg1jXxeWQ=="
)

func katEnvelope() []byte {
	env := map[string]string{
		"encrypted_flow_data": katFlowDataB64,
		"encrypted_aes_key":   katWrappedKeyB64,
		"initial_vector":      katIVB64,
	}
	data, _ := json.Marshal(env)
	return data
}

// TestDecryptFlowRequestRustKnownAnswer decrypts the Node-produced request from
// Rust's flow crypto tests. It guards against a self-consistent but
// non-interoperable scheme (for example truncating the IV to a 12-byte nonce).
func TestDecryptFlowRequestRustKnownAnswer(t *testing.T) {
	req, err := DecryptFlowRequest(katPrivatePEM, katEnvelope())
	if err != nil {
		t.Fatalf("DecryptFlowRequest: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(req.Body, &got); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	want := map[string]any{"action": "ping", "version": "3.0"}
	if len(got) != len(want) || got["action"] != want["action"] || got["version"] != want["version"] {
		t.Fatalf("body = %v, want %v", got, want)
	}
	if !IsFlowPing(req.Body) {
		t.Fatal("IsFlowPing = false, want true")
	}
}

// TestEncryptFlowResponseRustKnownAnswer checks the flipped-IV response against
// the fixed base64 Rust's test asserts byte for byte.
func TestEncryptFlowResponseRustKnownAnswer(t *testing.T) {
	req, err := DecryptFlowRequest(katPrivatePEM, katEnvelope())
	if err != nil {
		t.Fatalf("DecryptFlowRequest: %v", err)
	}
	got, err := EncryptFlowResponse(katPrivatePEM, req, FlowPingResponse())
	if err != nil {
		t.Fatalf("EncryptFlowResponse: %v", err)
	}
	if string(got) != katRustResponse {
		t.Fatalf("response = %q, want %q", got, katRustResponse)
	}
}

// TestFlowCryptoKnownAnswerTable exercises both directions through a table so a
// future refactor cannot silently drop one of the vectors.
func TestFlowCryptoKnownAnswerTable(t *testing.T) {
	cases := []struct {
		name string
		run  func(t *testing.T)
	}{
		{"decrypt_node_request", func(t *testing.T) {
			req, err := DecryptFlowRequest(katPrivatePEM, katEnvelope())
			if err != nil {
				t.Fatalf("decrypt: %v", err)
			}
			var body map[string]any
			_ = json.Unmarshal(req.Body, &body)
			if body["action"] != "ping" {
				t.Fatalf("action = %v, want ping", body["action"])
			}
		}},
		{"encrypt_ping_response", func(t *testing.T) {
			req, err := DecryptFlowRequest(katPrivatePEM, katEnvelope())
			if err != nil {
				t.Fatalf("decrypt: %v", err)
			}
			out, err := EncryptFlowResponse(katPrivatePEM, req, json.RawMessage(`{"data":{"status":"active"}}`))
			if err != nil {
				t.Fatalf("encrypt: %v", err)
			}
			if string(out) != katRustResponse {
				t.Fatalf("response = %q", out)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, tc.run)
	}
}

// TestFlowCryptoDirectAESVector uses the AES material directly to prove the
// 16-byte-nonce choice: the same key/IV through cipher.NewGCMWithNonceSize must
// open Meta's ciphertext, while the stock 12-byte-nonce GCM must not.
func TestFlowCryptoDirectAESVector(t *testing.T) {
	key, _ := base64.StdEncoding.DecodeString(katAESKeyB64)
	iv, _ := base64.StdEncoding.DecodeString(katIVB64)
	ct, _ := base64.StdEncoding.DecodeString(katFlowDataB64)

	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, 16)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gcm.Open(nil, iv, ct, nil); err != nil {
		t.Fatalf("16-byte-nonce GCM failed to open Meta's ciphertext: %v", err)
	}

	stockGCM, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stockGCM.Open(nil, iv[:12], ct, nil); err == nil {
		t.Fatal("stock 12-byte-nonce GCM unexpectedly opened the ciphertext")
	}
}

func TestFlowKeyPairRoundTrip(t *testing.T) {
	privPEM, pubB64, err := GenerateFlowKeyPair()
	if err != nil {
		t.Fatalf("GenerateFlowKeyPair: %v", err)
	}
	if !strings.HasPrefix(privPEM, "-----BEGIN PRIVATE KEY-----\n") {
		t.Fatalf("private PEM header = %q", strings.SplitN(privPEM, "\n", 2)[0])
	}
	for _, line := range strings.Split(privPEM, "\n") {
		if len(line) > 64 {
			t.Fatalf("PEM line exceeds 64 chars: %q", line)
		}
	}

	pubPEM, err := FlowPublicKey(privPEM)
	if err != nil {
		t.Fatalf("FlowPublicKey: %v", err)
	}
	if !strings.HasPrefix(pubPEM, "-----BEGIN PUBLIC KEY-----\n") ||
		!strings.HasSuffix(pubPEM, "-----END PUBLIC KEY-----\n") {
		t.Fatalf("public PEM is not an SPKI block: %q", pubPEM)
	}
	// Deterministic: reading the same stored key returns the same value.
	again, err := FlowPublicKey(privPEM)
	if err != nil || again != pubPEM {
		t.Fatalf("FlowPublicKey not deterministic: %v / %v", err, again == pubPEM)
	}

	der, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil {
		t.Fatalf("public base64: %v", err)
	}
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		t.Fatalf("public DER is not SPKI: %v", err)
	}
	key, ok := parsed.(*rsa.PublicKey)
	if !ok || key.N.BitLen() != 2048 {
		t.Fatalf("public key is not RSA-2048: %T", parsed)
	}
}

func TestFlowPrivateKeyFormats(t *testing.T) {
	// A PKCS#1 PEM must load and canonicalize to the same PKCS#8 key as the
	// PKCS#8 fixture, as in the Rust test.
	block, _ := pem.Decode([]byte(katPrivatePEM))
	if block == nil {
		t.Fatal("fixture is not PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	key := parsed.(*rsa.PrivateKey)
	pkcs1 := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))

	normPriv, pub, bits, err := ParseFlowKeyPair(pkcs1)
	if err != nil {
		t.Fatalf("ParseFlowKeyPair(PKCS#1): %v", err)
	}
	if bits != 2048 {
		t.Fatalf("bits = %d, want 2048", bits)
	}
	wantPub, _ := FlowPublicKey(katPrivatePEM)
	if pub != wantPub {
		t.Fatal("PKCS#1 public key differs from PKCS#8")
	}
	normAgain, _, _, err := ParseFlowKeyPair(normPriv)
	if err != nil || normAgain != normPriv {
		t.Fatalf("normalized PEM is not stable: %v", err)
	}
}

func TestFlowCryptoFailures(t *testing.T) {
	t.Run("invalid pem", func(t *testing.T) {
		for _, bad := range []string{"not a pem", "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"} {
			if _, err := DecryptFlowRequest(bad, []byte(`{}`)); !errors.Is(err, ErrFlowInvalidKey) {
				t.Errorf("DecryptFlowRequest(%q) err = %v, want ErrFlowInvalidKey", bad, err)
			}
		}
	})

	t.Run("wrong key unwrap", func(t *testing.T) {
		otherPriv, _, err := GenerateFlowKeyPair()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DecryptFlowRequest(otherPriv, katEnvelope()); !errors.Is(err, ErrFlowKeyUnwrap) {
			t.Fatalf("err = %v, want ErrFlowKeyUnwrap", err)
		}
	})

	t.Run("malformed", func(t *testing.T) {
		cases := []string{
			`{}`,
			`{"encrypted_aes_key":"","encrypted_flow_data":"","initial_vector":""}`,
			`{"encrypted_aes_key":"!!!","encrypted_flow_data":"x","initial_vector":"AwMDAwMDAwMDAwMDAwMDAw=="}`,
			`{"encrypted_aes_key":"AAAA","encrypted_flow_data":"x","initial_vector":"AwMDAwMDAwMDAwMDAwMDAw=="}`,
			`{"encrypted_aes_key":"` + katWrappedKeyB64 + `","encrypted_flow_data":"x","initial_vector":"AgMDAwMDAwMDAwMDAwMDAw=="}`,
			`not json`,
		}
		for _, body := range cases {
			if _, err := DecryptFlowRequest(katPrivatePEM, []byte(body)); !errors.Is(err, ErrFlowMalformed) && !errors.Is(err, ErrFlowKeyUnwrap) {
				t.Errorf("DecryptFlowRequest(%s) err = %v, want malformed or key-unwrap", body, err)
			}
		}
	})

	t.Run("gcm tag mismatch", func(t *testing.T) {
		env := map[string]string{
			"encrypted_flow_data": base64.StdEncoding.EncodeToString(make([]byte, 32)),
			"encrypted_aes_key":   katWrappedKeyB64,
			"initial_vector":      katIVB64,
		}
		data, _ := json.Marshal(env)
		if _, err := DecryptFlowRequest(katPrivatePEM, data); !errors.Is(err, ErrFlowDecrypt) {
			t.Fatalf("err = %v, want ErrFlowDecrypt", err)
		}
	})

	t.Run("encrypt rejects nil request", func(t *testing.T) {
		if _, err := EncryptFlowResponse(katPrivatePEM, nil, FlowPingResponse()); !errors.Is(err, ErrFlowEncrypt) {
			t.Fatalf("err = %v, want ErrFlowEncrypt", err)
		}
	})
}

// TestFlowCryptoRoundTripGenerated gives the generated keypair a real envelope
// to unwrap, complementing the static vectors.
func TestFlowCryptoRoundTripGenerated(t *testing.T) {
	privPEM, _, err := GenerateFlowKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseFlowPrivateKey(privPEM)
	if err != nil {
		t.Fatal(err)
	}
	aesKey := make([]byte, 16)
	if _, err := rand.Read(aesKey); err != nil {
		t.Fatal(err)
	}
	iv := make([]byte, 16)
	if _, err := rand.Read(iv); err != nil {
		t.Fatal(err)
	}
	wrapped, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, &parsed.PublicKey, aesKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := aes.NewCipher(aesKey)
	gcm, _ := cipher.NewGCMWithNonceSize(block, 16)
	payload := []byte(`{"version":"3.0","action":"data_exchange","data":{"foo":"bar"}}`)
	sealed := gcm.Seal(nil, iv, payload, nil)
	env, _ := json.Marshal(map[string]string{
		"encrypted_flow_data": base64.StdEncoding.EncodeToString(sealed),
		"encrypted_aes_key":   base64.StdEncoding.EncodeToString(wrapped),
		"initial_vector":      base64.StdEncoding.EncodeToString(iv),
	})
	req, err := DecryptFlowRequest(privPEM, env)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	var got map[string]any
	_ = json.Unmarshal(req.Body, &got)
	if got["action"] != "data_exchange" {
		t.Fatalf("body = %s", req.Body)
	}
}
