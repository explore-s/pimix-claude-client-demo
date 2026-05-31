package auth

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"time"
)

// DeviceFingerprint is the body POSTed to /v1/cli/auth/start.
type DeviceFingerprint struct {
	Hostname            string `json:"hostname"`
	Platform            string `json:"platform"` // "<GOOS>·<GOARCH>"
	UserAgent           string `json:"user_agent"`
	SuggestedDeviceName string `json:"suggested_device_name"`
	DevicePublicKey     string `json:"device_public_key"` // base64-std
}

// StartResponse is the contract-defined response from /v1/cli/auth/start.
type StartResponse struct {
	State       string `json:"state"`
	ApprovalURL string `json:"approval_url"`
	ExpiresAt   string `json:"expires_at"` // RFC3339
}

// CollectFingerprint gathers the device fingerprint to send to the server.
func CollectFingerprint(pub ed25519.PublicKey) DeviceFingerprint {
	hostname, _ := os.Hostname()
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	return DeviceFingerprint{
		Hostname:            hostname,
		Platform:            fmt.Sprintf("%s·%s", runtime.GOOS, runtime.GOARCH),
		UserAgent:           "Go-http-client/1.1",
		SuggestedDeviceName: fmt.Sprintf("pimix on %s·%s-%s", hostname, runtime.GOOS, runtime.GOARCH),
		DevicePublicKey:     pubB64,
	}
}

// Start POSTs the fingerprint to /v1/cli/auth/start and returns the server's
// state token + approval URL + expiry.
func Start(ctx context.Context, gatewayURL string, fp DeviceFingerprint) (*StartResponse, error) {
	body, err := json.Marshal(fp)
	if err != nil {
		return nil, fmt.Errorf("marshal fingerprint: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		gatewayURL+"/v1/cli/auth/start", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("POST /v1/cli/auth/start: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("auth/start returned HTTP %d: %s", resp.StatusCode, raw)
	}

	var sr StartResponse
	if err := json.NewDecoder(resp.Body).Decode(&sr); err != nil {
		return nil, fmt.Errorf("decode start response: %w", err)
	}
	if sr.State == "" || sr.ApprovalURL == "" {
		return nil, fmt.Errorf("server returned incomplete start response: %+v", sr)
	}
	return &sr, nil
}
