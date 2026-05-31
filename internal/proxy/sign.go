// Package proxy runs the local HTTPS MITM listener on 127.0.0.1 and injects the
// X-Pimix-* signature headers per data-plane contract.
package proxy

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"time"
)

// Spec-mandated header names. See contracts-client-server "数据面请求双签".
const (
	HeaderNonce      = "X-Pimix-Nonce"
	HeaderBodySHA256 = "X-Pimix-Body-Sha256"
	HeaderTimestamp  = "X-Pimix-Timestamp"
	HeaderSignature  = "X-Pimix-Signature"
	HeaderDeviceID   = "X-Pimix-Device-Id"
	HeaderOriginHost = "X-Pimix-Origin-Host"
)

// SignedHeaders is the 4-tuple injected on every data-plane request.
type SignedHeaders struct {
	Nonce     string // 16 random bytes, base64url (no padding) → 22 chars
	BodySHA   string // sha256(body), base64url
	Timestamp string // unix epoch milliseconds, decimal string
	Signature string // ed25519(devicePriv, "<method>\n<path>\n<nonce>\n<sha256>\n<timestamp>")
}

// GenerateHeaders builds the X-Pimix-* set for one request. `now` is exposed
// for deterministic testing — production callers pass time.Now().
func GenerateHeaders(method, path string, body []byte, priv ed25519.PrivateKey, now time.Time) (SignedHeaders, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return SignedHeaders{}, fmt.Errorf("proxy.GenerateHeaders: bad device key size %d", len(priv))
	}

	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return SignedHeaders{}, fmt.Errorf("nonce: %w", err)
	}
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes)

	bodyHash := sha256.Sum256(body)
	bodySHA := base64.RawURLEncoding.EncodeToString(bodyHash[:])

	ts := fmt.Sprintf("%d", now.UnixMilli())

	sig := ed25519.Sign(priv, canonicalize(method, path, nonce, bodySHA, ts))
	return SignedHeaders{
		Nonce:     nonce,
		BodySHA:   bodySHA,
		Timestamp: ts,
		Signature: base64.RawURLEncoding.EncodeToString(sig),
	}, nil
}

// VerifyHeaders is the server-side inverse of GenerateHeaders. Useful in tests
// and pluggable for the gateway implementation.
func VerifyHeaders(method, path string, body []byte, pub ed25519.PublicKey, h SignedHeaders) (bool, error) {
	sig, err := base64.RawURLEncoding.DecodeString(h.Signature)
	if err != nil {
		return false, fmt.Errorf("signature decode: %w", err)
	}
	expectedBodyHash := sha256.Sum256(body)
	expectedBodySHA := base64.RawURLEncoding.EncodeToString(expectedBodyHash[:])
	if expectedBodySHA != h.BodySHA {
		return false, nil
	}
	return ed25519.Verify(pub, canonicalize(method, path, h.Nonce, h.BodySHA, h.Timestamp), sig), nil
}

func canonicalize(method, path, nonce, bodySHA, ts string) []byte {
	return []byte(method + "\n" + path + "\n" + nonce + "\n" + bodySHA + "\n" + ts)
}
