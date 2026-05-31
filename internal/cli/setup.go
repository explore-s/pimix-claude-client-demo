package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pimix-hk/pimix-claude-client/internal/paths"
)

// pathHint is the line appended to shell rc files to put PimixInstallDir on PATH.
// The marker comment makes it easy for unsetup to find & remove later.
const pathHintMarker = "# Added by pimix setup"

func runSetup(yes bool) error {
	_ = yes // M1 setup is non-interactive by design; -y is reserved for parity with reclaude.

	installDir := installDirFromEnv()
	fmt.Printf("pimix setup will:\n")
	fmt.Printf("  • install binary to: %s/pimix\n", installDir)
	fmt.Printf("  • configure PATH in: ~/.profile and ~/.zshrc (if missing)\n\n")

	// Step 1: ensure install dir.
	fmt.Printf("→ ensure install dir %s\n", installDir)
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return fmt.Errorf("create install dir: %w", err)
	}
	fmt.Printf("  ✓ ready\n")

	// Step 2: copy self → installDir/pimix.
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve self path: %w", err)
	}
	selfResolved, _ := filepath.EvalSymlinks(self)
	if selfResolved == "" {
		selfResolved = self
	}
	target := filepath.Join(installDir, "pimix")
	targetResolved, _ := filepath.EvalSymlinks(target)

	fmt.Printf("→ copy binary → %s\n", target)
	if selfResolved == target || (targetResolved != "" && selfResolved == targetResolved) {
		fmt.Printf("  ↳ skipped (already running from target)\n")
	} else {
		if err := copyFileAtomic(selfResolved, target, 0o755); err != nil {
			return fmt.Errorf("copy binary: %w", err)
		}
		fmt.Printf("  ✓ installed\n")
	}

	// Step 3: write PATH hint to shell rc files (idempotent).
	fmt.Printf("→ configure PATH\n")
	for _, rcName := range []string{".profile", ".zshrc"} {
		rcPath := filepath.Join(homeDir(), rcName)
		applied, err := ensurePathLineInRc(rcPath, installDir)
		if err != nil {
			return fmt.Errorf("update %s: %w", rcPath, err)
		}
		switch {
		case applied:
			fmt.Printf("  ✓ %s — appended PATH export\n", rcName)
		default:
			fmt.Printf("  ↳ %s — already on PATH or file absent\n", rcName)
		}
	}

	fmt.Printf("\n✔ pimix setup complete.\n")
	fmt.Printf("  Run `exec $SHELL` or open a new terminal so PATH takes effect, then `pimix --help`.\n")
	return nil
}

// installDirFromEnv resolves the install directory, honoring PIMIX_INSTALL_DIR.
func installDirFromEnv() string {
	if v := os.Getenv("PIMIX_INSTALL_DIR"); v != "" {
		return v
	}
	return paths.LocalBin()
}

func homeDir() string {
	h, err := os.UserHomeDir()
	if err != nil {
		panic("pimix: cannot determine user home: " + err.Error())
	}
	return h
}

// copyFileAtomic writes src to dst via a temp file + rename, preserving mode.
func copyFileAtomic(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".tmp.*")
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

	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, mode); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// ensurePathLineInRc appends a PATH export to rcPath if the dir isn't already
// referenced anywhere in the file. Returns (true, nil) if it modified the file,
// (false, nil) if no change was needed (already present, or file absent).
func ensurePathLineInRc(rcPath, dir string) (bool, error) {
	existing, err := os.ReadFile(rcPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil // don't create rc files that the user doesn't have
		}
		return false, err
	}
	if strings.Contains(string(existing), dir) {
		return false, nil
	}

	line := fmt.Sprintf("\n%s\nexport PATH=\"%s:$PATH\"\n", pathHintMarker, dir)
	f, err := os.OpenFile(rcPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if _, err := f.WriteString(line); err != nil {
		return false, err
	}
	return true, nil
}
