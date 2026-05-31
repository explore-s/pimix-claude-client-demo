package auth

import (
	"errors"
	"fmt"
	"strings"

	"github.com/pimix-hk/pimix-claude-client/internal/creds"
)

// ValidateApprovedPayload enforces the contract checks on an approved payload
// BEFORE any file write. Per contract Req "approved 下发 payload": any
// non-whitelist field in claude_json_patch → reject entire payload.
func ValidateApprovedPayload(p *ApprovedPayload) error {
	if p == nil {
		return errors.New("nil approved payload")
	}
	if p.SessionKey == "" {
		return errors.New("missing session_key")
	}
	if p.SyntheticCreds == nil {
		return errors.New("missing synthetic_creds")
	}
	at := p.SyntheticCreds.ClaudeAIOauth.AccessToken
	if at == "" {
		return errors.New("synthetic_creds.claudeAiOauth.accessToken is empty")
	}
	if !strings.HasPrefix(at, creds.SyntheticAccessTokenPrefix) {
		return fmt.Errorf("synthetic accessToken must start with %q, got %q",
			creds.SyntheticAccessTokenPrefix, at)
	}
	if p.ClaudeJSONPatch == nil {
		return errors.New("missing claude_json_patch")
	}
	return creds.ValidatePatchPayload(p.ClaudeJSONPatch)
}

// ToStructuredPatch converts the validated generic patch map into the typed
// creds.ClaudeJSONPatch that creds.ApplyToFile consumes.
//
// Only fields present in the input are set in the output.
func ToStructuredPatch(p *ApprovedPayload) *creds.ClaudeJSONPatch {
	out := &creds.ClaudeJSONPatch{}
	if v, ok := p.ClaudeJSONPatch["hasCompletedOnboarding"].(bool); ok {
		out.HasCompletedOnboarding = &v
	}
	if oauth, ok := p.ClaudeJSONPatch["oauthAccount"].(map[string]any); ok {
		op := &creds.OAuthAccountPatch{}
		if v, ok := oauth["accountUuid"].(string); ok {
			op.AccountUUID = &v
		}
		if v, ok := oauth["emailAddress"].(string); ok {
			op.EmailAddress = &v
		}
		if v, ok := oauth["organizationUuid"].(string); ok {
			op.OrganizationUUID = &v
		}
		if v, ok := oauth["subscriptionType"].(string); ok {
			op.SubscriptionType = &v
		}
		out.OAuthAccount = op
	}
	return out
}
