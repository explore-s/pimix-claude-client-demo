package creds

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/pimix-hk/pimix-claude-client/internal/paths"
)

// SyntheticCreds matches the shape of the `synthetic_creds` object the server
// includes in an approved-payload. It is written verbatim to ~/.claude/.credentials.json.
type SyntheticCreds struct {
	ClaudeAIOauth ClaudeAIOauthBlob `json:"claudeAiOauth"`
}

type ClaudeAIOauthBlob struct {
	AccessToken      string   `json:"accessToken"`
	RefreshToken     string   `json:"refreshToken,omitempty"`
	ExpiresAt        int64    `json:"expiresAt"`
	Scopes           []string `json:"scopes,omitempty"`
	SubscriptionType string   `json:"subscriptionType,omitempty"`
}

// WriteCredentials overwrites ~/.claude/.credentials.json with the provided
// synthetic credentials. The file is created with mode 0600 if it didn't exist.
func WriteCredentials(c *SyntheticCreds) error {
	if c == nil {
		return fmt.Errorf("creds.WriteCredentials: nil")
	}
	body, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal credentials: %w", err)
	}

	target := paths.ClaudeCredentialsJSON()
	if err := os.MkdirAll(paths.ClaudeDir(), 0o755); err != nil {
		return fmt.Errorf("ensure ~/.claude: %w", err)
	}
	return writeAtomic(target, body, 0o600)
}
