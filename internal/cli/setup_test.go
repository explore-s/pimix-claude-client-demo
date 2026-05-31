package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEnsurePathLineInRc_AppendsWhenMissing(t *testing.T) {
	tmp := t.TempDir()
	rc := filepath.Join(tmp, ".profile")
	if err := os.WriteFile(rc, []byte("# original\n"), 0o644); err != nil {
		t.Fatalf("seed rc: %v", err)
	}

	dir := "/opt/pimix/bin"
	applied, err := ensurePathLineInRc(rc, dir)
	if err != nil {
		t.Fatalf("ensurePathLineInRc: %v", err)
	}
	if !applied {
		t.Fatal("expected file to be modified")
	}

	got, _ := os.ReadFile(rc)
	if !strings.Contains(string(got), dir) {
		t.Errorf("rc does not contain %q after edit: %s", dir, got)
	}
	if !strings.Contains(string(got), pathHintMarker) {
		t.Error("rc missing marker comment")
	}
}

func TestEnsurePathLineInRc_SkipsIfAlreadyPresent(t *testing.T) {
	tmp := t.TempDir()
	rc := filepath.Join(tmp, ".profile")
	dir := "/opt/pimix/bin"
	if err := os.WriteFile(rc, []byte("export PATH=\""+dir+":$PATH\"\n"), 0o644); err != nil {
		t.Fatalf("seed rc: %v", err)
	}

	applied, err := ensurePathLineInRc(rc, dir)
	if err != nil {
		t.Fatalf("ensurePathLineInRc: %v", err)
	}
	if applied {
		t.Error("expected no modification when dir already on PATH")
	}
}

func TestEnsurePathLineInRc_NoFileIsNoop(t *testing.T) {
	tmp := t.TempDir()
	rc := filepath.Join(tmp, "nonexistent")

	applied, err := ensurePathLineInRc(rc, "/opt/pimix/bin")
	if err != nil {
		t.Fatalf("ensurePathLineInRc: %v", err)
	}
	if applied {
		t.Error("expected no-op for missing rc file")
	}
	if _, err := os.Stat(rc); !os.IsNotExist(err) {
		t.Error("rc file should not have been created")
	}
}

func TestCopyFileAtomic(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	dst := filepath.Join(tmp, "dst")
	payload := []byte("hello pimix")
	if err := os.WriteFile(src, payload, 0o644); err != nil {
		t.Fatalf("write src: %v", err)
	}

	if err := copyFileAtomic(src, dst, 0o755); err != nil {
		t.Fatalf("copyFileAtomic: %v", err)
	}

	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read dst: %v", err)
	}
	if string(got) != string(payload) {
		t.Errorf("dst contents = %q, want %q", got, payload)
	}

	if runtime.GOOS != "windows" {
		st, _ := os.Stat(dst)
		if got, want := st.Mode().Perm(), os.FileMode(0o755); got != want {
			t.Errorf("mode = %v, want %v", got, want)
		}
	}

	// No tmp leftovers.
	entries, _ := os.ReadDir(tmp)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp.") {
			t.Errorf("temp file leaked: %s", e.Name())
		}
	}
}
