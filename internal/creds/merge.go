package creds

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pimix-hk/pimix-claude-client/internal/paths"
)

// ClaudeJSONPatch is the structured form of the `claude_json_patch` returned by
// the server in the approved payload. Each field is optional; the merger only
// writes keys that are explicitly set.
type ClaudeJSONPatch struct {
	OAuthAccount           *OAuthAccountPatch `json:"oauthAccount,omitempty"`
	HasCompletedOnboarding *bool              `json:"hasCompletedOnboarding,omitempty"`
}

// OAuthAccountPatch is the structured patch for the oauthAccount object.
// All fields must come from the server-side whitelist.
type OAuthAccountPatch struct {
	AccountUUID      *string `json:"accountUuid,omitempty"`
	EmailAddress     *string `json:"emailAddress,omitempty"`
	OrganizationUUID *string `json:"organizationUuid,omitempty"`
	SubscriptionType *string `json:"subscriptionType,omitempty"`
}

// ValidatePatchPayload checks that a raw approved-payload `claude_json_patch`
// (as a generic map decoded from the server) contains ONLY whitelisted fields.
// Per contracts Req "approved 下发 payload": any non-whitelist field → reject
// the entire payload.
func ValidatePatchPayload(raw map[string]any) error {
	for k, v := range raw {
		if _, ok := AllowedTopFields[k]; !ok {
			return fmt.Errorf("non-whitelist top-level field in claude_json_patch: %q", k)
		}
		if k == "oauthAccount" {
			sub, ok := v.(map[string]any)
			if !ok {
				return fmt.Errorf("oauthAccount must be an object, got %T", v)
			}
			for sk := range sub {
				if _, ok := AllowedOAuthFields[sk]; !ok {
					return fmt.Errorf("non-whitelist oauthAccount field: %q", sk)
				}
			}
		}
	}
	return nil
}

// ApplyToFile reads ~/.claude.json, applies the patch (preserving every other
// field byte-for-byte via json.RawMessage), and writes back atomically.
//
// If ~/.claude.json doesn't exist, a new file containing only the patched
// fields is created.
//
// If ~/.claude.json exists but fails to parse, the caller should first call
// Quarantine() to move it aside — this function will return a parse error.
func ApplyToFile(patch *ClaudeJSONPatch) error {
	if patch == nil {
		return errors.New("creds.ApplyToFile: nil patch")
	}

	target := paths.ClaudeJSON()
	original, err := os.ReadFile(target)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read %s: %w", target, err)
	}

	updated, err := MergeRaw(original, patch)
	if err != nil {
		return err
	}

	return writeAtomic(target, updated, 0o600)
}

// MergeRaw applies the patch to the original JSON bytes and returns the new
// bytes. Original keys that aren't part of the patch are preserved verbatim
// (via json.RawMessage) so their byte content is unchanged.
func MergeRaw(original []byte, patch *ClaudeJSONPatch) ([]byte, error) {
	raw := make(map[string]json.RawMessage)
	if len(original) > 0 {
		if err := json.Unmarshal(original, &raw); err != nil {
			return nil, fmt.Errorf("parse original ~/.claude.json: %w", err)
		}
	}

	// hasCompletedOnboarding (top-level boolean).
	if patch.HasCompletedOnboarding != nil {
		encoded, err := json.Marshal(*patch.HasCompletedOnboarding)
		if err != nil {
			return nil, err
		}
		raw["hasCompletedOnboarding"] = encoded
	}

	// oauthAccount (nested merge — only patch fields touched).
	if patch.OAuthAccount != nil {
		oauth := make(map[string]json.RawMessage)
		if existing, ok := raw["oauthAccount"]; ok {
			if err := json.Unmarshal(existing, &oauth); err != nil {
				return nil, fmt.Errorf("parse existing oauthAccount: %w", err)
			}
		}
		mergeOAuthField(oauth, "accountUuid", patch.OAuthAccount.AccountUUID)
		mergeOAuthField(oauth, "emailAddress", patch.OAuthAccount.EmailAddress)
		mergeOAuthField(oauth, "organizationUuid", patch.OAuthAccount.OrganizationUUID)
		mergeOAuthField(oauth, "subscriptionType", patch.OAuthAccount.SubscriptionType)

		merged, err := json.Marshal(oauth)
		if err != nil {
			return nil, err
		}
		raw["oauthAccount"] = merged
	}

	return json.Marshal(raw)
}

func mergeOAuthField(dst map[string]json.RawMessage, key string, val *string) {
	if val == nil {
		return
	}
	encoded, _ := json.Marshal(*val) // json.Marshal of string can't fail
	dst[key] = encoded
}

// writeAtomic writes data to path using a temp-file + rename. Per spec
// "creds/ 模块实施" Scenario "写入原子性".
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp.*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, mode); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
