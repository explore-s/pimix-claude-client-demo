// Package paths centralizes cross-platform path resolution for ~/.pimix/*,
// ~/.claude.json, ~/.claude/.credentials.json, ~/.local/bin, etc.
//
// All paths are resolved relative to the current user's home directory
// (os.UserHomeDir, which honors $HOME on Unix and %USERPROFILE% on Windows).
package paths

import (
	"os"
	"path/filepath"
)

// home resolves the user's home directory; pimix cannot operate without one,
// so failure is treated as a fatal precondition.
func home() string {
	h, err := os.UserHomeDir()
	if err != nil {
		panic("pimix: cannot determine user home directory: " + err.Error())
	}
	return h
}

// --- ~/.pimix/ ---

func PimixDir() string          { return filepath.Join(home(), ".pimix") }
func CAKey() string             { return filepath.Join(PimixDir(), "ca.key") }
func CAPem() string             { return filepath.Join(PimixDir(), "ca.pem") }
func DeviceKey() string         { return filepath.Join(PimixDir(), "device.key") }
func DevicePub() string         { return filepath.Join(PimixDir(), "device.pub") }
func StateJSON() string         { return filepath.Join(PimixDir(), "state.json") }
func ConfigYAML() string        { return filepath.Join(PimixDir(), "config.yaml") }
func ConfigBackupsDir() string  { return filepath.Join(PimixDir(), "configbackups") }
func QuarantineDir() string     { return filepath.Join(PimixDir(), "quarantine") }
func ClaudeBinaryCache() string { return filepath.Join(PimixDir(), "claude.path") }
func SetupAliasesJSON() string  { return filepath.Join(PimixDir(), "setup-aliases.json") }

// --- ~/.claude* (Claude Code's own files; we read/merge but minimize footprint) ---

func ClaudeJSON() string            { return filepath.Join(home(), ".claude.json") }
func ClaudeDir() string             { return filepath.Join(home(), ".claude") }
func ClaudeSettingsJSON() string    { return filepath.Join(ClaudeDir(), "settings.json") }
func ClaudeCredentialsJSON() string { return filepath.Join(ClaudeDir(), ".credentials.json") }

// --- default install location ---

func LocalBin() string { return filepath.Join(home(), ".local", "bin") }
