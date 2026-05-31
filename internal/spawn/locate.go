// Package spawn locates the claude binary and spawns it as a subprocess with
// HTTPS_PROXY + NODE_EXTRA_CA_CERTS + SSL_CERT_FILE injected.
package spawn

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pimix-hk/pimix-claude-client/internal/paths"
)

// ErrClaudeNotFound is returned when LocateClaude exhausts all candidate paths.
var ErrClaudeNotFound = errors.New("claude binary not found")

// LocateClaude finds the claude binary using this precedence:
//  1. env PIMIX_CLAUDE_PATH (explicit override)
//  2. sibling next to the current executable
//  3. $PATH (via exec.LookPath)
//  4. default install locations (macOS: ~/.claude/local/claude, Linux: ~/.local/bin/claude)
//  5. cached path in ~/.pimix/claude.path (if previous run found something)
//
// On success, writes the resolved path to ~/.pimix/claude.path for the next run.
func LocateClaude() (string, error) {
	// 1. explicit env
	if p := os.Getenv("PIMIX_CLAUDE_PATH"); p != "" {
		if fileExecutable(p) {
			writeCache(p)
			return p, nil
		}
	}

	// 2. sibling
	if self, err := os.Executable(); err == nil {
		sibling := filepath.Join(filepath.Dir(self), claudeExeName())
		if fileExecutable(sibling) {
			writeCache(sibling)
			return sibling, nil
		}
	}

	// 3. $PATH
	if p, err := exec.LookPath(claudeExeName()); err == nil {
		writeCache(p)
		return p, nil
	}

	// 4. defaults
	for _, candidate := range defaultClaudePaths() {
		if fileExecutable(candidate) {
			writeCache(candidate)
			return candidate, nil
		}
	}

	// 5. cache
	if p := readCache(); p != "" && fileExecutable(p) {
		return p, nil
	}

	return "", fmt.Errorf("%w: tried env, sibling, $PATH, and default install locations", ErrClaudeNotFound)
}

func defaultClaudePaths() []string {
	h, _ := os.UserHomeDir()
	if h == "" {
		return nil
	}
	out := []string{
		filepath.Join(h, ".claude", "local", "claude"),
		filepath.Join(h, ".local", "bin", "claude"),
	}
	if runtime.GOOS == "darwin" {
		out = append(out, "/opt/homebrew/bin/claude", "/usr/local/bin/claude")
	}
	return out
}

func claudeExeName() string {
	if runtime.GOOS == "windows" {
		return "claude.exe"
	}
	return "claude"
}

func fileExecutable(p string) bool {
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.HasSuffix(strings.ToLower(p), ".exe")
	}
	return info.Mode().Perm()&0o111 != 0
}

func writeCache(p string) {
	_ = os.MkdirAll(paths.PimixDir(), 0o700)
	_ = os.WriteFile(paths.ClaudeBinaryCache(), []byte(p), 0o644)
}

func readCache() string {
	b, err := os.ReadFile(paths.ClaudeBinaryCache())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
