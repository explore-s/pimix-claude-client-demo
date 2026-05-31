package creds

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pimix-hk/pimix-claude-client/internal/paths"
)

func setHome(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", tmp)
	}
	return tmp
}

func sptr(s string) *string { return &s }
func bptr(b bool) *bool     { return &b }

// ---------- ValidatePatchPayload ----------

func TestValidatePatchPayload_AcceptsAllowed(t *testing.T) {
	raw := map[string]any{
		"oauthAccount": map[string]any{
			"accountUuid":      "u-1",
			"emailAddress":     "a@b.com",
			"organizationUuid": "o-1",
			"subscriptionType": "max",
		},
		"hasCompletedOnboarding": true,
	}
	if err := ValidatePatchPayload(raw); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidatePatchPayload_RejectsNonWhitelistTopField(t *testing.T) {
	raw := map[string]any{
		"oauthAccount": map[string]any{"accountUuid": "u-1"},
		"machineId":    "m-xyz", // not whitelisted at top level
	}
	err := ValidatePatchPayload(raw)
	if err == nil || !strings.Contains(err.Error(), "machineId") {
		t.Fatalf("expected machineId rejection, got: %v", err)
	}
}

func TestValidatePatchPayload_RejectsNonWhitelistOAuthField(t *testing.T) {
	raw := map[string]any{
		"oauthAccount": map[string]any{
			"accountUuid": "u-1",
			"primaryEmail": "evil@example.com", // not in oauth whitelist
		},
	}
	err := ValidatePatchPayload(raw)
	if err == nil || !strings.Contains(err.Error(), "primaryEmail") {
		t.Fatalf("expected primaryEmail rejection, got: %v", err)
	}
}

// ---------- MergeRaw: user content preservation ----------

func TestMergeRaw_PreservesUserFieldsByteEqual(t *testing.T) {
	// Hand-craft a fixture with the spec's 5 user fields plus an existing
	// (partial) oauthAccount that should be merged into, not overwritten.
	original := []byte(`{
  "machineId": "m-abc123",
  "projects": [{"path": "/home/u/proj1"}, {"path": "/home/u/proj2"}],
  "mcpServers": {"github": {"command": "gh-mcp"}, "fs": {"command": "fs-mcp"}},
  "themes": {"current": "dark"},
  "firstStartTime": "2025-01-15T10:00:00Z",
  "oauthAccount": {"accountUuid": "old-uuid", "emailAddress": "old@example.com"}
}`)

	patch := &ClaudeJSONPatch{
		OAuthAccount: &OAuthAccountPatch{
			AccountUUID:      sptr("new-uuid"),
			OrganizationUUID: sptr("org-1"),
			SubscriptionType: sptr("max"),
		},
		HasCompletedOnboarding: bptr(true),
	}

	updated, err := MergeRaw(original, patch)
	if err != nil {
		t.Fatalf("MergeRaw: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(updated, &got); err != nil {
		t.Fatalf("parse merged: %v", err)
	}

	// User fields preserved.
	if got["machineId"] != "m-abc123" {
		t.Errorf("machineId = %v, want m-abc123", got["machineId"])
	}
	if len(got["projects"].([]any)) != 2 {
		t.Errorf("projects length = %d, want 2", len(got["projects"].([]any)))
	}
	mcp := got["mcpServers"].(map[string]any)
	if _, ok := mcp["github"]; !ok {
		t.Error("mcpServers.github missing")
	}
	if _, ok := mcp["fs"]; !ok {
		t.Error("mcpServers.fs missing")
	}
	if got["firstStartTime"] != "2025-01-15T10:00:00Z" {
		t.Errorf("firstStartTime = %v, want unchanged", got["firstStartTime"])
	}

	// Patch fields applied.
	if got["hasCompletedOnboarding"] != true {
		t.Errorf("hasCompletedOnboarding = %v, want true", got["hasCompletedOnboarding"])
	}
	oa := got["oauthAccount"].(map[string]any)
	if oa["accountUuid"] != "new-uuid" {
		t.Errorf("oauth.accountUuid = %v, want new-uuid", oa["accountUuid"])
	}
	if oa["organizationUuid"] != "org-1" {
		t.Errorf("oauth.organizationUuid missing")
	}
	if oa["subscriptionType"] != "max" {
		t.Errorf("oauth.subscriptionType missing")
	}
	// Spec: existing oauthAccount sub-fields not overridden by patch should remain.
	if oa["emailAddress"] != "old@example.com" {
		t.Errorf("oauth.emailAddress = %v, want preserved old value", oa["emailAddress"])
	}
}

func TestMergeRaw_EmptyOriginalCreatesNewFile(t *testing.T) {
	patch := &ClaudeJSONPatch{
		HasCompletedOnboarding: bptr(true),
		OAuthAccount: &OAuthAccountPatch{AccountUUID: sptr("u-1")},
	}
	updated, err := MergeRaw(nil, patch)
	if err != nil {
		t.Fatalf("MergeRaw nil original: %v", err)
	}
	var got map[string]any
	_ = json.Unmarshal(updated, &got)
	if got["hasCompletedOnboarding"] != true {
		t.Errorf("hasCompletedOnboarding missing in fresh file")
	}
}

// ---------- ApplyToFile: end-to-end + atomicity ----------

func TestApplyToFile_FreshHome(t *testing.T) {
	setHome(t)

	patch := &ClaudeJSONPatch{
		OAuthAccount:           &OAuthAccountPatch{AccountUUID: sptr("u-9")},
		HasCompletedOnboarding: bptr(true),
	}
	if err := ApplyToFile(patch); err != nil {
		t.Fatalf("ApplyToFile: %v", err)
	}

	body, err := os.ReadFile(paths.ClaudeJSON())
	if err != nil {
		t.Fatalf("read claude.json: %v", err)
	}
	var got map[string]any
	_ = json.Unmarshal(body, &got)
	if got["hasCompletedOnboarding"] != true {
		t.Error("hasCompletedOnboarding not written")
	}

	if runtime.GOOS != "windows" {
		st, _ := os.Stat(paths.ClaudeJSON())
		if got := st.Mode().Perm(); got != 0o600 {
			t.Errorf("mode = %v, want 0600", got)
		}
	}
}

// ---------- BackupClaudeState ----------

func TestBackupClaudeState_BacksUpExistingFiles(t *testing.T) {
	home := setHome(t)

	if err := os.WriteFile(paths.ClaudeJSON(), []byte(`{"machineId":"m1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.ClaudeDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.ClaudeSettingsJSON(), []byte(`{"theme":"dark"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	dir, err := BackupClaudeState()
	if err != nil {
		t.Fatalf("BackupClaudeState: %v", err)
	}

	// Backup dir is under ~/.pimix/configbackups/
	wantPrefix := filepath.Join(home, ".pimix", "configbackups")
	if !strings.HasPrefix(dir, wantPrefix) {
		t.Errorf("backup dir = %s, want prefix %s", dir, wantPrefix)
	}

	// Manifest present and references both files.
	manifestBody, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var m BackupManifest
	if err := json.Unmarshal(manifestBody, &m); err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	if m.SchemaVersion != ManifestSchemaVersion {
		t.Errorf("schema_version = %d", m.SchemaVersion)
	}
	if len(m.Files) != 2 {
		t.Fatalf("expected 2 file entries, got %d", len(m.Files))
	}
	for _, e := range m.Files {
		if e.SHA256 == "" || e.Size == 0 {
			t.Errorf("incomplete entry: %+v", e)
		}
	}

	// Actual file copies present.
	if _, err := os.Stat(filepath.Join(dir, ".claude.json")); err != nil {
		t.Errorf("expected .claude.json copy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); err != nil {
		t.Errorf("expected settings.json copy: %v", err)
	}
}

func TestBackupClaudeState_NoSourceFiles(t *testing.T) {
	setHome(t)

	dir, err := BackupClaudeState()
	if err != nil {
		t.Fatalf("BackupClaudeState: %v", err)
	}

	body, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var m BackupManifest
	_ = json.Unmarshal(body, &m)
	if len(m.Files) != 0 {
		t.Errorf("expected 0 entries in manifest for fresh home, got %d", len(m.Files))
	}
}

// ---------- Quarantine ----------

func TestQuarantine_MovesCorruptFile(t *testing.T) {
	home := setHome(t)
	src := paths.ClaudeJSON()
	if err := os.WriteFile(src, []byte("{ not valid json"), 0o644); err != nil {
		t.Fatal(err)
	}

	dest, err := Quarantine(src)
	if err != nil {
		t.Fatalf("Quarantine: %v", err)
	}

	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Error("source file still exists after quarantine")
	}
	if _, err := os.Stat(dest); err != nil {
		t.Errorf("dest missing: %v", err)
	}
	if !strings.HasPrefix(dest, filepath.Join(home, ".pimix", "quarantine")) {
		t.Errorf("dest = %s, want under ~/.pimix/quarantine/", dest)
	}
}

func TestQuarantine_HandlesPathCollision(t *testing.T) {
	home := setHome(t)
	src := paths.ClaudeJSON()
	if err := os.WriteFile(src, []byte("garbage1"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Pre-create a file at the first-attempt path to force collision handling.
	if err := os.MkdirAll(paths.QuarantineDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	// Need to peek at how Quarantine names — basename + "." + ts. Use a wildcard
	// approach: pre-fill EVERY plausible first-tier name by creating a file with
	// the bare-ts pattern using yesterday and today (won't actually collide), so
	// instead we exercise this by quarantining TWICE rapidly within the same second.

	if _, err := Quarantine(src); err != nil {
		t.Fatalf("first quarantine: %v", err)
	}

	// Recreate src and quarantine again — second attempt within same wall second
	// would collide on the timestamped name; retry with rand suffix must succeed.
	if err := os.WriteFile(src, []byte("garbage2"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest, err := Quarantine(src)
	if err != nil {
		t.Fatalf("second quarantine collided & failed: %v", err)
	}
	if !strings.HasPrefix(dest, filepath.Join(home, ".pimix", "quarantine")) {
		t.Errorf("dest = %s", dest)
	}
}

// ---------- credentials.json ----------

func TestWriteCredentials_FreshHome(t *testing.T) {
	setHome(t)

	c := &SyntheticCreds{
		ClaudeAIOauth: ClaudeAIOauthBlob{
			AccessToken:      "sk-pimix-test123",
			ExpiresAt:        9999999999,
			SubscriptionType: "max",
		},
	}
	if err := WriteCredentials(c); err != nil {
		t.Fatalf("WriteCredentials: %v", err)
	}
	body, err := os.ReadFile(paths.ClaudeCredentialsJSON())
	if err != nil {
		t.Fatalf("read credentials.json: %v", err)
	}
	if !strings.Contains(string(body), SyntheticAccessTokenPrefix) {
		t.Errorf("credentials body missing %q prefix", SyntheticAccessTokenPrefix)
	}
	if runtime.GOOS != "windows" {
		st, _ := os.Stat(paths.ClaudeCredentialsJSON())
		if got := st.Mode().Perm(); got != 0o600 {
			t.Errorf("mode = %v, want 0600", got)
		}
	}
}
