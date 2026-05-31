package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/pimix-hk/pimix-claude-client/internal/creds"
)

// PollResponse is what /v1/cli/auth/poll returns. Per contract, the server holds
// the connection (long-poll) for up to ~5 min then returns "pending" so the
// client re-polls immediately.
type PollResponse struct {
	Status  string           `json:"status"` // approved | denied | expired | pending
	Payload *ApprovedPayload `json:"payload,omitempty"`
}

// ApprovedPayload is the contract-defined payload returned when status=approved.
type ApprovedPayload struct {
	SessionKey      string                 `json:"session_key"`
	DeviceID        string                 `json:"device_id,omitempty"`
	ExpiresAt       string                 `json:"expires_at,omitempty"`
	SyntheticCreds  *creds.SyntheticCreds  `json:"synthetic_creds"`
	ClaudeJSONPatch map[string]any         `json:"claude_json_patch"`
}

// Common errors a caller can match on.
var (
	ErrDenied  = errors.New("device authorization denied by user")
	ErrExpired = errors.New("device authorization expired before approval")
)

// Poll long-polls the server until approved/denied/expired or ctx is cancelled.
// Per spec: "pending" → re-poll immediately (zero wait).
func Poll(ctx context.Context, gatewayURL, state string) (*ApprovedPayload, error) {
	client := &http.Client{Timeout: 10 * time.Minute}

	pollURL := fmt.Sprintf("%s/v1/cli/auth/poll?state=%s", gatewayURL, url.QueryEscape(state))

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, pollURL, nil)
		if err != nil {
			return nil, err
		}

		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("GET /v1/cli/auth/poll: %w", err)
		}

		var pr PollResponse
		err = json.NewDecoder(resp.Body).Decode(&pr)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("decode poll response: %w", err)
		}

		switch pr.Status {
		case "approved":
			if pr.Payload == nil {
				return nil, errors.New("server returned status=approved but missing payload")
			}
			return pr.Payload, nil
		case "denied":
			return nil, ErrDenied
		case "expired":
			return nil, ErrExpired
		case "pending":
			// Server may have held briefly and returned "pending"; reconnect at once.
			continue
		default:
			return nil, fmt.Errorf("unexpected poll status: %q", pr.Status)
		}
	}
}
