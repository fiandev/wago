package cloud

// WhatsApp Flows Data Exchange encryption handshake.
//
// Meta wraps every request to a Flow's data endpoint: the per-request AES-128
// key is RSA-OAEP-SHA256 encrypted under the business's public key, and the
// Flow payload is AES-128-GCM encrypted under that key. The GCM nonce is the
// full 16-byte initial_vector, not the conventional truncated 12-byte nonce:
// Meta's reference uses crypto.createDecipheriv("aes-128-gcm", key, iv), so
// truncating the IV would derive a different initial counter block and fail
// against every real request.
//
// Responses use the same AES key but a *flipped* IV (every byte XOR 0xFF), per
// Meta's "Implementing Your Flow Endpoint" spec.
//
// This file mirrors src/cloud/flows_crypto.rs in the Rust baseline, including
// its known-answer vectors (see flows_crypto_test.go).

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
	"fmt"
	"strings"
)

// Flow crypto error sentinels. The data-exchange handler maps them onto Meta's
// status codes: ErrFlowMalformed is the only one that yields 400; every other
// decryption failure yields 421 so a caller cannot tell which step failed.
var (
	// ErrFlowInvalidKey means the stored/provided PEM is not a usable RSA key.
	ErrFlowInvalidKey = errors.New("invalid flow RSA private key")
	// ErrFlowKeyUnwrap means the RSA-OAEP unwrap of the AES key failed.
	ErrFlowKeyUnwrap = errors.New("failed to unwrap the flow AES key")
	// ErrFlowMalformed means the envelope is structurally invalid (missing
	// field, bad base64, wrong IV length).
	ErrFlowMalformed = errors.New("malformed flow request")
	// ErrFlowDecrypt means the AES-GCM decrypt failed or the plaintext was not
	// JSON.
	ErrFlowDecrypt = errors.New("failed to decrypt the flow payload")
	// ErrFlowEncrypt means the response payload could not be encrypted.
	ErrFlowEncrypt = errors.New("failed to encrypt the flow response")
)

const (
	flowAESKeyLen = 16
	flowIVLen     = 16
	flowRSABits   = 2048
)

// FlowRequest is one decrypted Flow Data Exchange request. It carries the AES
// key and IV needed to encrypt the matching response under the flipped IV.
//
// Body is the decrypted Flow JSON verbatim; callers can forward it unchanged.
type FlowRequest struct {
	Body   json.RawMessage
	aesKey []byte
	iv     []byte
}

// GenerateFlowKeyPair creates a fresh 2048-bit RSA keypair for a Flow endpoint.
// It returns the PKCS#8 PEM private key (the form stored on the session, exactly
// as Rust's private_key_pem encodes it) and the base64 DER SubjectPublicKeyInfo
// of the public half.
func GenerateFlowKeyPair() (privPEM string, pubSPKIBase64 string, err error) {
	key, err := rsa.GenerateKey(rand.Reader, flowRSABits)
	if err != nil {
		return "", "", fmt.Errorf("RSA key generation failed: %w", err)
	}
	privPEM, err = flowPrivatePEM(key)
	if err != nil {
		return "", "", err
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", "", fmt.Errorf("encode RSA public key: %w", err)
	}
	return privPEM, base64.StdEncoding.EncodeToString(pubDER), nil
}

// FlowPublicKey returns the SPKI public key of privPEM in the exact PEM format
// Rust's public_key_pem produces: a "PUBLIC KEY" block with 64-character base64
// lines and a trailing newline. Repeated calls with the same private key return
// byte-identical output.
func FlowPublicKey(privPEM string) (string, error) {
	key, err := parseFlowPrivateKey(privPEM)
	if err != nil {
		return "", err
	}
	return flowPublicPEM(key)
}

// ParseFlowKeyPair validates and canonicalizes a PEM RSA private key (PKCS#8 or
// PKCS#1). It returns the PKCS#8 PEM form Rust stores, the SPKI public PEM it
// registers with Meta, and the key size in bits.
func ParseFlowKeyPair(privPEM string) (normalizedPrivatePEM, publicPEM string, bits int, err error) {
	key, err := parseFlowPrivateKey(privPEM)
	if err != nil {
		return "", "", 0, err
	}
	normalizedPrivatePEM, err = flowPrivatePEM(key)
	if err != nil {
		return "", "", 0, err
	}
	publicPEM, err = flowPublicPEM(key)
	if err != nil {
		return "", "", 0, err
	}
	return normalizedPrivatePEM, publicPEM, key.N.BitLen(), nil
}

// DecryptFlowRequest decrypts one Flow Data Exchange envelope
// ({encrypted_flow_data, encrypted_aes_key, initial_vector}, all base64) against
// the session's stored RSA private key. Errors wrap the sentinels above.
func DecryptFlowRequest(privPEM string, body []byte) (*FlowRequest, error) {
	key, err := parseFlowPrivateKey(privPEM)
	if err != nil {
		return nil, err
	}

	var doc map[string]json.RawMessage
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON", ErrFlowMalformed)
	}
	field := func(name string) (string, error) {
		raw, ok := doc[name]
		if !ok {
			return "", fmt.Errorf("%w: missing %s", ErrFlowMalformed, name)
		}
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return "", fmt.Errorf("%w: %s is not a string", ErrFlowMalformed, name)
		}
		return s, nil
	}

	encryptedAESKey, err := field("encrypted_aes_key")
	if err != nil {
		return nil, err
	}
	encryptedFlowData, err := field("encrypted_flow_data")
	if err != nil {
		return nil, err
	}
	initialVector, err := field("initial_vector")
	if err != nil {
		return nil, err
	}

	wrappedKey, err := base64.StdEncoding.DecodeString(encryptedAESKey)
	if err != nil {
		return nil, fmt.Errorf("%w: encrypted_aes_key is not valid base64", ErrFlowMalformed)
	}
	iv, err := base64.StdEncoding.DecodeString(initialVector)
	if err != nil {
		return nil, fmt.Errorf("%w: initial_vector is not valid base64", ErrFlowMalformed)
	}
	if len(iv) != flowIVLen {
		return nil, fmt.Errorf("%w: initial_vector is not 16 bytes", ErrFlowMalformed)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(encryptedFlowData)
	if err != nil {
		return nil, fmt.Errorf("%w: encrypted_flow_data is not valid base64", ErrFlowMalformed)
	}

	aesKey, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, key, wrappedKey, nil)
	if err != nil || len(aesKey) != flowAESKeyLen {
		return nil, ErrFlowKeyUnwrap
	}

	gcm, err := flowGCM(aesKey)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFlowDecrypt, err)
	}
	plaintext, err := gcm.Open(nil, iv, ciphertext, nil)
	if err != nil {
		return nil, ErrFlowDecrypt
	}
	if !json.Valid(plaintext) {
		return nil, ErrFlowDecrypt
	}
	return &FlowRequest{
		Body:   json.RawMessage(plaintext),
		aesKey: aesKey,
		iv:     iv,
	}, nil
}

// EncryptFlowResponse encrypts the reply to a decrypted request with the same
// AES key under the bit-flipped IV, and returns the base64 text Meta expects as
// the raw text/plain response body. privPEM is accepted for symmetry with
// DecryptFlowRequest; the key material comes from req.
func EncryptFlowResponse(_ string, req *FlowRequest, payload any) ([]byte, error) {
	if req == nil || len(req.aesKey) != flowAESKeyLen || len(req.iv) != flowIVLen {
		return nil, ErrFlowEncrypt
	}
	plaintext, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFlowEncrypt, err)
	}
	gcm, err := flowGCM(req.aesKey)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFlowEncrypt, err)
	}
	flipped := make([]byte, flowIVLen)
	for i, b := range req.iv {
		flipped[i] = ^b
	}
	sealed := gcm.Seal(nil, flipped, plaintext, nil)
	out := make([]byte, base64.StdEncoding.EncodedLen(len(sealed)))
	base64.StdEncoding.Encode(out, sealed)
	return out, nil
}

// IsFlowPing reports whether the decrypted body is Meta's health-check ping.
func IsFlowPing(body json.RawMessage) bool {
	var doc struct {
		Action string `json:"action"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return false
	}
	return doc.Action == "ping"
}

// FlowPingResponse is the fixed body Meta's periodic ping expects.
func FlowPingResponse() json.RawMessage {
	return json.RawMessage(`{"data":{"status":"active"}}`)
}

func flowGCM(aesKey []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, err
	}
	// AES-GCM with the full 16-byte IV, matching Meta's reference.
	return cipher.NewGCMWithNonceSize(block, flowIVLen)
}

// parseFlowPrivateKey accepts a PKCS#8 ("PRIVATE KEY") or PKCS#1
// ("RSA PRIVATE KEY") PEM block.
func parseFlowPrivateKey(privPEM string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(privPEM)))
	if block == nil {
		return nil, ErrFlowInvalidKey
	}
	switch block.Type {
	case "PRIVATE KEY":
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, ErrFlowInvalidKey
		}
		key, ok := parsed.(*rsa.PrivateKey)
		if !ok {
			return nil, ErrFlowInvalidKey
		}
		return key, nil
	case "RSA PRIVATE KEY":
		key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
		if err != nil {
			return nil, ErrFlowInvalidKey
		}
		return key, nil
	default:
		return nil, ErrFlowInvalidKey
	}
}

func flowPrivatePEM(key *rsa.PrivateKey) (string, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", fmt.Errorf("encode RSA private key: %w", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), nil
}

func flowPublicPEM(key *rsa.PrivateKey) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", fmt.Errorf("encode RSA public key: %w", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), nil
}
