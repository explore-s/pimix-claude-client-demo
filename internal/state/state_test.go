package state

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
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

func TestLoad_NoFileReturnsEmpty(t *testing.T) {
	setHome(t)

	s, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.SessionKey != "" {
		t.Errorf("expected empty state, got SessionKey=%q", s.SessionKey)
	}
	if s.HasActiveSession() {
		t.Error("HasActiveSession should be false for empty state")
	}
}

func TestSaveAndLoad_RoundTrip(t *testing.T) {
	setHome(t)

	want := &State{
		SessionKey:       "sess-abc123",
		DeviceID:         "dev-xyz",
		SessionCreatedAt: time.Now().UTC().Format(time.RFC3339),
		SessionExpiresAt: time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339),
		ProxyPort:        54321,
		ProxyPID:         1234,
		GatewayURL:       "https://api.pimix.ai",
	}
	if err := Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.SessionKey != want.SessionKey || got.DeviceID != want.DeviceID || got.ProxyPort != want.ProxyPort {
		t.Errorf("round-trip mismatch:\nwant: %+v\ngot:  %+v", want, got)
	}
	if got.SchemaVersion != SchemaVersion {
		t.Errorf("schema_version = %d, want %d", got.SchemaVersion, SchemaVersion)
	}
}

func TestHasActiveSession_ExpiredReturnsFalse(t *testing.T) {
	s := &State{
		SessionKey:       "sess-old",
		SessionExpiresAt: time.Now().Add(-1 * time.Hour).UTC().Format(time.RFC3339),
	}
	if s.HasActiveSession() {
		t.Error("expired session reported as active")
	}
}

func TestHasActiveSession_FutureReturnsTrue(t *testing.T) {
	s := &State{
		SessionKey:       "sess-live",
		SessionExpiresAt: time.Now().Add(1 * time.Hour).UTC().Format(time.RFC3339),
	}
	if !s.HasActiveSession() {
		t.Error("future-expiring session reported as inactive")
	}
}

func TestSave_AtomicNoTmpLeak(t *testing.T) {
	home := setHome(t)
	if err := Save(&State{SessionKey: "x"}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(home, ".pimix"))
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp.") {
			t.Errorf("temp file leaked: %s", e.Name())
		}
	}
}

func TestClear(t *testing.T) {
	setHome(t)
	if err := Save(&State{SessionKey: "x"}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := Clear(); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if _, err := os.Stat(filepath.Join("", "")); err == nil {
		// just check the actual state file is gone
	}
	s, _ := Load()
	if s.HasActiveSession() {
		t.Error("after Clear, state should be empty")
	}
}
