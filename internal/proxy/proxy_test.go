package proxy

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pimix-hk/pimix-claude-client/internal/ca"
)

// ---------- sign round-trip ----------

func TestSign_RoundTrip(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	body := []byte(`{"hello":"world"}`)
	h, err := GenerateHeaders("POST", "/v1/messages", body, priv, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	ok, err := VerifyHeaders("POST", "/v1/messages", body, pub, h)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !ok {
		t.Error("signature did not verify")
	}
}

func TestSign_EmptyBodyStillHashes(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	h, err := GenerateHeaders("GET", "/", nil, priv, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if h.BodySHA == "" {
		t.Error("BodySHA empty for nil body; spec says must still compute")
	}
}

func TestSign_NonceUniquePerCall(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	h1, _ := GenerateHeaders("GET", "/x", nil, priv, time.Now())
	h2, _ := GenerateHeaders("GET", "/x", nil, priv, time.Now())
	if h1.Nonce == h2.Nonce {
		t.Error("two consecutive nonces collided — rand source broken")
	}
}

func TestVerify_RejectsTamperedBody(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	h, _ := GenerateHeaders("POST", "/x", []byte("original"), priv, time.Now())
	ok, _ := VerifyHeaders("POST", "/x", []byte("tampered"), pub, h)
	if ok {
		t.Error("verify accepted tampered body")
	}
}

func TestVerify_RejectsTamperedSig(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	h, _ := GenerateHeaders("POST", "/x", nil, priv, time.Now())
	h.Signature = "AAAA"
	ok, _ := VerifyHeaders("POST", "/x", nil, pub, h)
	if ok {
		t.Error("verify accepted forged signature")
	}
}

// ---------- leaf signing ----------

func TestLeafIssuer_VerifiesAgainstRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Skip on Windows; CA tests use POSIX HOME override")
	}
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	ca.ResetForTest()
	root, err := ca.EnsureLocalRoot()
	if err != nil {
		t.Fatal(err)
	}

	li := NewLeafIssuer(root)
	cert, err := li.IssueFor("api.anthropic.com")
	if err != nil {
		t.Fatal(err)
	}

	leaf, _ := x509.ParseCertificate(cert.Certificate[0])
	roots := x509.NewCertPool()
	roots.AddCert(root.Cert)
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: "api.anthropic.com"}); err != nil {
		t.Errorf("leaf verify: %v", err)
	}
}

func TestLeafIssuer_CachesByHost(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX HOME-override test")
	}
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	ca.ResetForTest()
	root, _ := ca.EnsureLocalRoot()

	li := NewLeafIssuer(root)
	c1, _ := li.IssueFor("example.com")
	c2, _ := li.IssueFor("example.com")
	if c1 != c2 {
		t.Error("LeafIssuer did not cache")
	}
}

// ---------- end-to-end proxy ----------

func TestProxy_EndToEnd_SignsAndForwards(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX HOME-override test")
	}
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	ca.ResetForTest()
	root, err := ca.EnsureLocalRoot()
	if err != nil {
		t.Fatal(err)
	}
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)

	var verifiedCount int32
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		h := SignedHeaders{
			Nonce:     r.Header.Get(HeaderNonce),
			BodySHA:   r.Header.Get(HeaderBodySHA256),
			Timestamp: r.Header.Get(HeaderTimestamp),
			Signature: r.Header.Get(HeaderSignature),
		}
		if ok, _ := VerifyHeaders(r.Method, r.URL.Path, body, pub, h); ok {
			atomic.AddInt32(&verifiedCount, 1)
		}
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, "ok origin=%s", r.Header.Get("X-Pimix-Origin-Host"))
	}))
	defer gateway.Close()

	srv, err := New(Config{
		LeafIssuer: NewLeafIssuer(root),
		DevicePriv: priv,
		DeviceID:   "test-device-fixture",
		GatewayURL: gateway.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	port, err := srv.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()

	if port <= 0 {
		t.Fatalf("invalid port %d", port)
	}

	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))
	rootPool := x509.NewCertPool()
	rootPool.AddCert(root.Cert)

	httpClient := &http.Client{
		Transport: &http.Transport{
			Proxy:           http.ProxyURL(proxyURL),
			TLSClientConfig: &tls.Config{RootCAs: rootPool},
		},
		Timeout: 10 * time.Second,
	}

	resp, err := httpClient.Post("https://api.anthropic.com/v1/messages", "application/json",
		strings.NewReader(`{"model":"sonnet"}`))
	if err != nil {
		t.Fatalf("client.Post: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Errorf("status = %d body=%s", resp.StatusCode, body)
	}
	if atomic.LoadInt32(&verifiedCount) != 1 {
		t.Errorf("gateway never verified the X-Pimix-* headers; body=%s", body)
	}
	if !strings.Contains(string(body), "api.anthropic.com") {
		t.Errorf("X-Pimix-Origin-Host not propagated; body=%s", body)
	}
}

func TestProxy_RejectsBadGatewayURL(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, err := New(Config{
		LeafIssuer: NewLeafIssuer(&ca.LocalRoot{}),
		DevicePriv: priv,
		GatewayURL: "not-a-url",
	})
	if err == nil {
		t.Error("expected error for invalid gateway URL")
	}
}
