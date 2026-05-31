package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pimix-hk/pimix-claude-client/internal/creds"
)

func sptr(s string) *string { return &s }

// ---------- CollectFingerprint ----------

func TestCollectFingerprint_Shape(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	fp := CollectFingerprint(pub)

	if fp.Hostname == "" {
		t.Error("hostname empty")
	}
	if !strings.Contains(fp.Platform, "·") {
		t.Errorf("platform = %q, want '<goos>·<goarch>'", fp.Platform)
	}
	if !strings.HasPrefix(fp.SuggestedDeviceName, "pimix on ") {
		t.Errorf("suggested name = %q", fp.SuggestedDeviceName)
	}
	if fp.UserAgent != "Go-http-client/1.1" {
		t.Errorf("user_agent = %q", fp.UserAgent)
	}
	if fp.DevicePublicKey == "" {
		t.Error("pub key empty")
	}
}

// ---------- Start ----------

func TestStart_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/cli/auth/start" || r.Method != "POST" {
			http.Error(w, "bad route", 400)
			return
		}
		_ = json.NewEncoder(w).Encode(StartResponse{
			State:       "abc123xyz789",
			ApprovalURL: "https://app.example/cli/auth?state=abc123xyz789",
			ExpiresAt:   time.Now().Add(8 * time.Hour).UTC().Format(time.RFC3339),
		})
	}))
	defer srv.Close()

	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	resp, err := Start(context.Background(), srv.URL, CollectFingerprint(pub))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if resp.State != "abc123xyz789" {
		t.Errorf("state = %q", resp.State)
	}
	if resp.ApprovalURL == "" {
		t.Error("approval_url empty")
	}
}

func TestStart_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", 500)
	}))
	defer srv.Close()

	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	_, err := Start(context.Background(), srv.URL, CollectFingerprint(pub))
	if err == nil {
		t.Error("expected error for HTTP 500")
	}
}

// ---------- Poll ----------

func TestPoll_ApprovedAfterPending(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			_ = json.NewEncoder(w).Encode(PollResponse{Status: "pending"})
			return
		}
		_ = json.NewEncoder(w).Encode(PollResponse{
			Status: "approved",
			Payload: &ApprovedPayload{
				SessionKey: "sess-xyz",
				DeviceID:   "dev-1",
				SyntheticCreds: &creds.SyntheticCreds{
					ClaudeAIOauth: creds.ClaudeAIOauthBlob{
						AccessToken:      "sk-pimix-abc",
						ExpiresAt:        9999999999,
						SubscriptionType: "max",
					},
				},
				ClaudeJSONPatch: map[string]any{
					"hasCompletedOnboarding": true,
					"oauthAccount": map[string]any{
						"accountUuid":      "u-1",
						"emailAddress":     "a@b.com",
						"organizationUuid": "o-1",
						"subscriptionType": "max",
					},
				},
			},
		})
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	payload, err := Poll(ctx, srv.URL, "state-token")
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if payload.SessionKey != "sess-xyz" {
		t.Errorf("session_key = %q", payload.SessionKey)
	}
	if atomic.LoadInt32(&calls) < 2 {
		t.Errorf("expected ≥2 polls (pending→approved), got %d", calls)
	}
}

func TestPoll_Denied(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(PollResponse{Status: "denied"})
	}))
	defer srv.Close()

	_, err := Poll(context.Background(), srv.URL, "x")
	if err != ErrDenied {
		t.Errorf("err = %v, want ErrDenied", err)
	}
}

func TestPoll_Expired(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(PollResponse{Status: "expired"})
	}))
	defer srv.Close()

	_, err := Poll(context.Background(), srv.URL, "x")
	if err != ErrExpired {
		t.Errorf("err = %v, want ErrExpired", err)
	}
}

// ---------- ValidateApprovedPayload ----------

func TestValidateApprovedPayload_Happy(t *testing.T) {
	p := &ApprovedPayload{
		SessionKey: "k",
		SyntheticCreds: &creds.SyntheticCreds{
			ClaudeAIOauth: creds.ClaudeAIOauthBlob{AccessToken: "sk-pimix-xxx"},
		},
		ClaudeJSONPatch: map[string]any{"hasCompletedOnboarding": true},
	}
	if err := ValidateApprovedPayload(p); err != nil {
		t.Errorf("unexpected: %v", err)
	}
}

func TestValidateApprovedPayload_RejectsBadAccessTokenPrefix(t *testing.T) {
	p := &ApprovedPayload{
		SessionKey: "k",
		SyntheticCreds: &creds.SyntheticCreds{
			ClaudeAIOauth: creds.ClaudeAIOauthBlob{AccessToken: "sk-other-xxx"},
		},
		ClaudeJSONPatch: map[string]any{},
	}
	err := ValidateApprovedPayload(p)
	if err == nil || !strings.Contains(err.Error(), "sk-pimix-") {
		t.Errorf("expected sk-pimix- prefix error, got %v", err)
	}
}

func TestValidateApprovedPayload_RejectsNonWhitelistPatch(t *testing.T) {
	p := &ApprovedPayload{
		SessionKey: "k",
		SyntheticCreds: &creds.SyntheticCreds{
			ClaudeAIOauth: creds.ClaudeAIOauthBlob{AccessToken: "sk-pimix-xxx"},
		},
		ClaudeJSONPatch: map[string]any{"machineId": "evil"},
	}
	err := ValidateApprovedPayload(p)
	if err == nil || !strings.Contains(err.Error(), "machineId") {
		t.Errorf("expected machineId rejection, got %v", err)
	}
}

// ---------- ToStructuredPatch ----------

func TestToStructuredPatch_AllFields(t *testing.T) {
	p := &ApprovedPayload{
		ClaudeJSONPatch: map[string]any{
			"hasCompletedOnboarding": true,
			"oauthAccount": map[string]any{
				"accountUuid":      "u-1",
				"emailAddress":     "a@b.com",
				"organizationUuid": "o-1",
				"subscriptionType": "max",
			},
		},
	}
	patch := ToStructuredPatch(p)
	if patch.HasCompletedOnboarding == nil || !*patch.HasCompletedOnboarding {
		t.Error("hasCompletedOnboarding missing")
	}
	if patch.OAuthAccount == nil {
		t.Fatal("oauthAccount missing")
	}
	if patch.OAuthAccount.AccountUUID == nil || *patch.OAuthAccount.AccountUUID != "u-1" {
		t.Error("accountUuid not extracted")
	}
}
