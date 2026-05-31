package creds

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/pimix-hk/pimix-claude-client/internal/paths"
)

// Quarantine moves a corrupt ~/.claude.json into ~/.pimix/quarantine/ with a
// timestamped suffix so the user can recover it manually. On collision (another
// process quarantined first this same second) it retries with a random suffix
// up to 3 times before giving up.
//
// Per contracts Req "~/.claude.json 损坏容错".
func Quarantine(srcPath string) (string, error) {
	if err := os.MkdirAll(paths.QuarantineDir(), 0o700); err != nil {
		return "", fmt.Errorf("quarantine: ensure dir: %w", err)
	}

	base := filepath.Base(srcPath)
	ts := time.Now().UTC().Format("20060102-150405")

	candidates := []string{
		fmt.Sprintf("%s.%s", base, ts),
		fmt.Sprintf("%s.%s.%s", base, ts, randomHex(2)),
		fmt.Sprintf("%s.%s.%s", base, ts, randomHex(2)),
		fmt.Sprintf("%s.%s.%s", base, ts, randomHex(4)),
	}

	var lastErr error
	for _, name := range candidates {
		dest := filepath.Join(paths.QuarantineDir(), name)
		if _, err := os.Stat(dest); err == nil {
			lastErr = fmt.Errorf("quarantine slot already taken: %s", dest)
			continue
		}
		if err := os.Rename(srcPath, dest); err != nil {
			lastErr = fmt.Errorf("rename to quarantine: %w", err)
			continue
		}
		return dest, nil
	}
	return "", fmt.Errorf("quarantine: all %d attempts failed: %w", len(candidates), lastErr)
}
