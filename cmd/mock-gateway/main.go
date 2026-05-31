// Command mock-gateway is a minimal stand-in for the pimix server backend, used
// for local development and end-to-end testing while the real server isn't yet
// implemented.
//
// Endpoints:
//   POST /v1/cli/auth/start       → returns {state, approval_url, expires_at}
//   GET  /v1/cli/auth/poll?state= → blocks ~2s then returns approved with a
//                                   hardcoded synthetic payload
//   *    /                        → echoes verified X-Pimix-* headers
//
// Usage:
//   go run ./cmd/mock-gateway
//   # in another terminal:
//   PIMIX_GATEWAY_URL=http://127.0.0.1:8888 pimix login
//   PIMIX_GATEWAY_URL=http://127.0.0.1:8888 pimix run -- -p "hi"
package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/pimix-hk/pimix-claude-client/internal/auth"
	"github.com/pimix-hk/pimix-claude-client/internal/creds"
)

type session struct {
	createdAt time.Time
	expiresAt time.Time
	approved  bool
}

var (
	sessionsMu sync.Mutex
	sessions   = map[string]*session{}
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8888", "listen address")
	autoApprove := flag.Duration("auto-approve", 2*time.Second, "auto-approve any session after this delay (0 = manual via /admin/approve)")
	flag.Parse()

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/cli/auth/start", handleStart)
	mux.HandleFunc("/v1/cli/auth/poll", makePollHandler(*autoApprove))
	mux.HandleFunc("/admin/approve", handleAdminApprove)
	mux.HandleFunc("/", handleData)

	log.Printf("mock-gateway listening on %s (auto-approve=%s)", *addr, *autoApprove)
	log.Printf("  POST /v1/cli/auth/start")
	log.Printf("  GET  /v1/cli/auth/poll?state=…")
	log.Printf("  POST /admin/approve?state=… (manual approval if auto-approve=0)")
	if err := http.ListenAndServe(*addr, mux); err != nil {
		log.Fatal(err)
	}
}

func handleStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	stateToken := randomState()
	sessionsMu.Lock()
	sessions[stateToken] = &session{
		createdAt: time.Now(),
		expiresAt: time.Now().Add(8 * time.Hour),
	}
	sessionsMu.Unlock()

	resp := auth.StartResponse{
		State:       stateToken,
		ApprovalURL: fmt.Sprintf("http://%s/admin/approve?state=%s", r.Host, stateToken),
		ExpiresAt:   time.Now().Add(8 * time.Hour).UTC().Format(time.RFC3339),
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func makePollHandler(autoApprove time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		stateToken := r.URL.Query().Get("state")
		w.Header().Set("Content-Type", "application/json")

		sessionsMu.Lock()
		s, ok := sessions[stateToken]
		sessionsMu.Unlock()
		if !ok {
			_ = json.NewEncoder(w).Encode(auth.PollResponse{Status: "expired"})
			return
		}

		// Auto-approve after configured delay.
		if autoApprove > 0 && time.Since(s.createdAt) >= autoApprove {
			sessionsMu.Lock()
			s.approved = true
			sessionsMu.Unlock()
		}

		if s.approved {
			payload := buildSamplePayload(stateToken)
			_ = json.NewEncoder(w).Encode(auth.PollResponse{
				Status:  "approved",
				Payload: payload,
			})
			return
		}

		if time.Now().After(s.expiresAt) {
			_ = json.NewEncoder(w).Encode(auth.PollResponse{Status: "expired"})
			return
		}

		// Long-poll: hold for up to 5s, then return pending.
		hold := 5 * time.Second
		deadline := time.Now().Add(hold)
		for time.Now().Before(deadline) {
			time.Sleep(200 * time.Millisecond)
			sessionsMu.Lock()
			approved := s.approved
			sessionsMu.Unlock()
			if approved {
				payload := buildSamplePayload(stateToken)
				_ = json.NewEncoder(w).Encode(auth.PollResponse{
					Status:  "approved",
					Payload: payload,
				})
				return
			}
		}
		_ = json.NewEncoder(w).Encode(auth.PollResponse{Status: "pending"})
	}
}

func handleAdminApprove(w http.ResponseWriter, r *http.Request) {
	stateToken := r.URL.Query().Get("state")
	sessionsMu.Lock()
	s, ok := sessions[stateToken]
	if ok {
		s.approved = true
	}
	sessionsMu.Unlock()
	if !ok {
		http.Error(w, "no such state", 404)
		return
	}
	fmt.Fprintf(w, "approved: %s\n", stateToken)
}

// handleData simulates the gateway data-plane: echoes back the verified
// X-Pimix-* headers (or 401 if missing).
func handleData(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Pimix-Nonce") == "" {
		http.Error(w, "missing X-Pimix-Nonce", 401)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	body, _ := io.ReadAll(r.Body)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"echo": map[string]string{
			"method":    r.Method,
			"path":      r.URL.Path,
			"nonce":     r.Header.Get("X-Pimix-Nonce"),
			"body_sha":  r.Header.Get("X-Pimix-Body-Sha256"),
			"timestamp": r.Header.Get("X-Pimix-Timestamp"),
			"origin":    r.Header.Get("X-Pimix-Origin-Host"),
		},
		"body_bytes": len(body),
	})
}

func buildSamplePayload(stateToken string) *auth.ApprovedPayload {
	return &auth.ApprovedPayload{
		SessionKey: "mock-session-" + stateToken[:8],
		DeviceID:   "mock-device-001",
		ExpiresAt:  time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339),
		SyntheticCreds: &creds.SyntheticCreds{
			ClaudeAIOauth: creds.ClaudeAIOauthBlob{
				AccessToken:      "sk-pimix-mock-token",
				ExpiresAt:        time.Now().Add(10 * 365 * 24 * time.Hour).Unix(),
				SubscriptionType: "max",
				Scopes:           []string{"user:inference"},
			},
		},
		ClaudeJSONPatch: map[string]any{
			"hasCompletedOnboarding": true,
			"oauthAccount": map[string]any{
				"accountUuid":      "mock-acc-uuid",
				"emailAddress":     "mock@pimix.local",
				"organizationUuid": "mock-org-uuid",
				"subscriptionType": "max",
			},
		},
	}
}

func randomState() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
