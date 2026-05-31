package creds

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/pimix-hk/pimix-claude-client/internal/paths"
)

const ManifestSchemaVersion = 1

// BackupManifest records what was backed up and the SHA256 / size of each file
// so a future `pimix logout` / `uninstall` can verify integrity before restore.
type BackupManifest struct {
	SchemaVersion int             `json:"schema_version"`
	CreatedAt     string          `json:"created_at"`
	ClaudeVersion string          `json:"claude_version,omitempty"`
	Files         []BackupFileEntry `json:"files"`
}

type BackupFileEntry struct {
	Path   string `json:"path"`   // absolute path of the original
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// BackupClaudeState copies the existing ~/.claude.json and ~/.claude/settings.json
// (whichever exist) into a fresh ~/.pimix/configbackups/<ts>-<rand>/ directory
// and writes a manifest. Returns the absolute backup directory path.
//
// If neither source file exists, an empty backup dir with an empty-files manifest
// is still created — this signals "we tried; nothing was there to back up".
func BackupClaudeState() (string, error) {
	dir, err := allocateBackupDir()
	if err != nil {
		return "", fmt.Errorf("backup: allocate dir: %w", err)
	}

	manifest := BackupManifest{
		SchemaVersion: ManifestSchemaVersion,
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
	}

	for _, src := range []string{paths.ClaudeJSON(), paths.ClaudeSettingsJSON()} {
		entry, err := backupFileIfExists(src, dir)
		if err != nil {
			return dir, fmt.Errorf("backup %s: %w", src, err)
		}
		if entry != nil {
			manifest.Files = append(manifest.Files, *entry)
		}
	}

	if err := writeManifest(dir, &manifest); err != nil {
		return dir, fmt.Errorf("backup: write manifest: %w", err)
	}
	return dir, nil
}

// allocateBackupDir creates ~/.pimix/configbackups/<ts>-<rand>/ atomically.
// Retries on the very-rare-but-possible timestamp+rand collision.
func allocateBackupDir() (string, error) {
	root := paths.ConfigBackupsDir()
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}

	for i := 0; i < 8; i++ {
		ts := time.Now().UTC().Format("20060102-150405")
		suffix := randomHex(4)
		dir := filepath.Join(root, fmt.Sprintf("%s-%s", ts, suffix))
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			return dir, nil
		}
		if !os.IsExist(err) {
			return "", err
		}
		// Sub-second collision; try again with a fresh suffix immediately.
	}
	return "", fmt.Errorf("could not allocate unique backup directory after 8 attempts")
}

// backupFileIfExists copies src into dir, preserving the basename. Returns nil
// entry if src doesn't exist (which is fine — first-time users have no files yet).
func backupFileIfExists(src, dir string) (*BackupFileEntry, error) {
	info, err := os.Stat(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("backup source is a directory, not a file: %s", src)
	}

	dest := filepath.Join(dir, filepath.Base(src))
	sum, n, err := copyAndHash(src, dest)
	if err != nil {
		return nil, err
	}
	return &BackupFileEntry{Path: src, Size: n, SHA256: hex.EncodeToString(sum)}, nil
}

func copyAndHash(src, dest string) ([]byte, int64, error) {
	in, err := os.Open(src)
	if err != nil {
		return nil, 0, err
	}
	defer in.Close()

	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, 0, err
	}
	defer out.Close()

	h := sha256.New()
	w := io.MultiWriter(out, h)
	n, err := io.Copy(w, in)
	if err != nil {
		return nil, 0, err
	}
	return h.Sum(nil), n, nil
}

func writeManifest(dir string, m *BackupManifest) error {
	body, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "manifest.json"), body, 0o644)
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// rand.Read should never fail; if it does, we cannot operate safely.
		panic("creds: rand.Read failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}
