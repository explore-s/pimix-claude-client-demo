package spawn

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func setHome(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", tmp)
	}
	t.Setenv("PIMIX_CLAUDE_PATH", "")
	return tmp
}

// createExecutable writes a tiny shell file with +x at path.
func createExecutable(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho fake-claude\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestLocateClaude_EnvOverrideHighest(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-script executable check is POSIX-only")
	}
	tmp := setHome(t)

	target := filepath.Join(tmp, "my-claude")
	createExecutable(t, target)
	t.Setenv("PIMIX_CLAUDE_PATH", target)

	got, err := LocateClaude()
	if err != nil {
		t.Fatalf("LocateClaude: %v", err)
	}
	if got != target {
		t.Errorf("got %s, want %s", got, target)
	}
}

func TestLocateClaude_DefaultInstallLocation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-script executable check is POSIX-only")
	}
	home := setHome(t)
	t.Setenv("PATH", "/nonexistent") // ensure $PATH lookup fails

	target := filepath.Join(home, ".claude", "local", "claude")
	createExecutable(t, target)

	got, err := LocateClaude()
	if err != nil {
		t.Fatalf("LocateClaude: %v", err)
	}
	if got != target {
		t.Errorf("got %s, want %s", got, target)
	}
}

func TestLocateClaude_NotFound(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX-only test")
	}
	setHome(t)
	t.Setenv("PATH", "/nonexistent")

	_, err := LocateClaude()
	if err == nil {
		t.Error("expected ErrClaudeNotFound")
	}
}

func TestLocateClaude_WritesCache(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX-only test")
	}
	home := setHome(t)
	target := filepath.Join(home, "my-claude")
	createExecutable(t, target)
	t.Setenv("PIMIX_CLAUDE_PATH", target)

	if _, err := LocateClaude(); err != nil {
		t.Fatal(err)
	}

	cached, err := os.ReadFile(filepath.Join(home, ".pimix", "claude.path"))
	if err != nil {
		t.Fatalf("expected cache file: %v", err)
	}
	if strings.TrimSpace(string(cached)) != target {
		t.Errorf("cache content = %q, want %q", cached, target)
	}
}

func TestMergeEnv_ExtraOverridesParent(t *testing.T) {
	parent := []string{"FOO=parent", "BAR=parent"}
	extras := map[string]string{"FOO": "extra"}
	got := mergeEnv(parent, extras)

	found := make(map[string]string)
	for _, kv := range got {
		for i := 0; i < len(kv); i++ {
			if kv[i] == '=' {
				found[kv[:i]] = kv[i+1:]
				break
			}
		}
	}
	if found["FOO"] != "extra" {
		t.Errorf("FOO = %q, want extra", found["FOO"])
	}
	if found["BAR"] != "parent" {
		t.Errorf("BAR = %q, want parent", found["BAR"])
	}
}

func TestMergeEnv_NewKeyAppended(t *testing.T) {
	parent := []string{"FOO=parent"}
	extras := map[string]string{"NEW": "value"}
	got := mergeEnv(parent, extras)
	if len(got) != 2 {
		t.Errorf("got %d entries, want 2: %v", len(got), got)
	}
}

func TestRunClaude_EchoCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX-only")
	}
	tmp := t.TempDir()
	script := filepath.Join(tmp, "fake-claude")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, err := RunClaude(script, nil, nil)
	if err != nil {
		t.Fatalf("RunClaude: %v", err)
	}
	if code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
}

func TestRunClaude_PropagatesNonZeroExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX-only")
	}
	tmp := t.TempDir()
	script := filepath.Join(tmp, "fake-claude")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 42\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, err := RunClaude(script, nil, nil)
	if err != nil {
		t.Fatalf("RunClaude: %v", err)
	}
	if code != 42 {
		t.Errorf("exit code = %d, want 42", code)
	}
}
