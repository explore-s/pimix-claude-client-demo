// Package state provides atomic read/write of ~/.pimix/state.json which stores
// the active session (session_key, device_id, expires, etc) and the most recent
// proxy port/pid for `pimix status` to read.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/pimix-hk/pimix-claude-client/internal/paths"
)

const SchemaVersion = 1

// State is the persisted runtime state. All times are RFC3339.
type State struct {
	SchemaVersion    int    `json:"schema_version"`
	SessionKey       string `json:"session_key,omitempty"`
	DeviceID         string `json:"device_id,omitempty"`
	SessionCreatedAt string `json:"session_created_at,omitempty"`
	SessionExpiresAt string `json:"session_expires_at,omitempty"`
	ClaudePath       string `json:"claude_path,omitempty"`
	ProxyPort        int    `json:"proxy_port,omitempty"`
	ProxyPID         int    `json:"proxy_pid,omitempty"`
	GatewayURL       string `json:"gateway_url,omitempty"`
}

// HasActiveSession reports whether SessionKey is set and SessionExpiresAt
// (if set) is still in the future.
func (s *State) HasActiveSession() bool {
	if s == nil || s.SessionKey == "" {
		return false
	}
	if s.SessionExpiresAt == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, s.SessionExpiresAt)
	if err != nil {
		return false
	}
	return time.Now().Before(t)
}

// Load reads ~/.pimix/state.json. Missing file returns an empty State (not an error).
func Load() (*State, error) {
	raw, err := os.ReadFile(paths.StateJSON())
	if err != nil {
		if os.IsNotExist(err) {
			return &State{SchemaVersion: SchemaVersion}, nil
		}
		return nil, fmt.Errorf("read state.json: %w", err)
	}
	var s State
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("parse state.json: %w", err)
	}
	return &s, nil
}

// Save writes the state atomically (tmp file + rename). Always stamps SchemaVersion.
func Save(s *State) error {
	if s == nil {
		return errors.New("state.Save: nil state")
	}
	s.SchemaVersion = SchemaVersion

	dir := paths.PimixDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("ensure ~/.pimix: %w", err)
	}

	body, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}

	target := paths.StateJSON()
	tmp, err := os.CreateTemp(dir, filepath.Base(target)+".tmp.*")
	if err != nil {
		return fmt.Errorf("create temp: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return fmt.Errorf("rename temp -> state.json: %w", err)
	}
	cleanup = false
	return nil
}

// Clear removes ~/.pimix/state.json (used by future `pimix logout`).
func Clear() error {
	err := os.Remove(paths.StateJSON())
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
