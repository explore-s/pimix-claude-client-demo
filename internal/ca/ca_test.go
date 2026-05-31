package ca

import (
	"crypto/elliptic"
	"crypto/x509"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// setHome points HOME (and USERPROFILE on Windows) at a fresh tmpdir so the
// test never touches the real user's ~/.pimix. Also clears the in-process cache.
func setHome(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", tmp)
	}
	ResetForTest()
	return tmp
}

func TestEnsureLocalRoot_FirstRunGenerates(t *testing.T) {
	home := setHome(t)

	root, err := EnsureLocalRoot()
	if err != nil {
		t.Fatalf("EnsureLocalRoot: %v", err)
	}
	if root == nil {
		t.Fatal("LocalRoot is nil")
	}

	keyPath := filepath.Join(home, ".pimix", "ca.key")
	pemPath := filepath.Join(home, ".pimix", "ca.pem")
	mustExist(t, keyPath)
	mustExist(t, pemPath)

	if runtime.GOOS != "windows" {
		assertMode(t, keyPath, CAKeyFileMode)
		assertMode(t, pemPath, CAPemFileMode)
		assertMode(t, filepath.Dir(keyPath), os.FileMode(PimixDirMode))
	}
}

func TestEnsureLocalRoot_CertificateFields(t *testing.T) {
	setHome(t)

	root, err := EnsureLocalRoot()
	if err != nil {
		t.Fatalf("EnsureLocalRoot: %v", err)
	}
	cert := root.Cert

	if got, want := cert.Subject.CommonName, CASubjectCN; got != want {
		t.Errorf("Subject.CN = %q, want %q", got, want)
	}
	if len(cert.Subject.Organization) != 1 || cert.Subject.Organization[0] != CASubjectOrg {
		t.Errorf("Subject.O = %v, want [%q]", cert.Subject.Organization, CASubjectOrg)
	}
	if cert.Subject.String() != cert.Issuer.String() {
		t.Errorf("not self-signed: Subject=%q Issuer=%q", cert.Subject, cert.Issuer)
	}

	// ~10 years; tolerate ±3 days for leap-year math.
	validity := cert.NotAfter.Sub(cert.NotBefore)
	const tenYears = 10 * 365 * 24 * time.Hour
	if validity < tenYears-3*24*time.Hour || validity > tenYears+3*24*time.Hour {
		t.Errorf("validity = %v, want ~10 years", validity)
	}

	if !cert.IsCA {
		t.Error("IsCA = false, want true")
	}
	if !cert.BasicConstraintsValid {
		t.Error("BasicConstraintsValid = false, want true")
	}
	if cert.MaxPathLen != 0 || !cert.MaxPathLenZero {
		t.Errorf("MaxPathLen=%d MaxPathLenZero=%v, want 0/true", cert.MaxPathLen, cert.MaxPathLenZero)
	}

	wantKU := x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign | x509.KeyUsageCRLSign
	if cert.KeyUsage != wantKU {
		t.Errorf("KeyUsage = 0b%b, want 0b%b", cert.KeyUsage, wantKU)
	}

	if root.Key.PublicKey.Curve != elliptic.P256() {
		t.Errorf("key curve = %v, want P-256", root.Key.PublicKey.Curve)
	}
}

func TestEnsureLocalRoot_IdempotentWithinProcess(t *testing.T) {
	setHome(t)

	root1, err := EnsureLocalRoot()
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	root2, err := EnsureLocalRoot()
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if root1 != root2 {
		t.Error("EnsureLocalRoot returned different pointers on second call (cache broken)")
	}
}

func TestEnsureLocalRoot_ReusesOnDiskAfterCacheReset(t *testing.T) {
	setHome(t)

	root1, err := EnsureLocalRoot()
	if err != nil {
		t.Fatalf("first: %v", err)
	}

	ResetForTest()
	root2, err := EnsureLocalRoot()
	if err != nil {
		t.Fatalf("second (post-reset): %v", err)
	}

	// Same serial = reused from disk (not regenerated).
	if root2.Cert.SerialNumber.Cmp(root1.Cert.SerialNumber) != 0 {
		t.Errorf("post-reset cert serial differs: was %s, now %s — should have reused on-disk CA",
			root1.Cert.SerialNumber, root2.Cert.SerialNumber)
	}
}

func TestEnsureLocalRoot_PartialFileMissing_RegeneratesBoth(t *testing.T) {
	home := setHome(t)

	root1, err := EnsureLocalRoot()
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	originalSerial := root1.Cert.SerialNumber

	// Delete just ca.pem.
	if err := os.Remove(filepath.Join(home, ".pimix", "ca.pem")); err != nil {
		t.Fatalf("remove ca.pem: %v", err)
	}

	ResetForTest()
	root2, err := EnsureLocalRoot()
	if err != nil {
		t.Fatalf("second (after partial loss): %v", err)
	}

	mustExist(t, filepath.Join(home, ".pimix", "ca.key"))
	mustExist(t, filepath.Join(home, ".pimix", "ca.pem"))

	// Spec mandates both are regenerated when state is inconsistent.
	if root2.Cert.SerialNumber.Cmp(originalSerial) == 0 {
		t.Error("cert serial unchanged after partial-loss; expected fresh cert")
	}
}

func TestEnsureLocalRoot_CorruptCAPem_Regenerates(t *testing.T) {
	home := setHome(t)

	root1, err := EnsureLocalRoot()
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	originalSerial := root1.Cert.SerialNumber

	// Truncate ca.pem to garbage — leaves both files present but unparseable.
	pemPath := filepath.Join(home, ".pimix", "ca.pem")
	if err := os.WriteFile(pemPath, []byte("not a certificate"), CAPemFileMode); err != nil {
		t.Fatalf("corrupt ca.pem: %v", err)
	}

	ResetForTest()
	root2, err := EnsureLocalRoot()
	if err != nil {
		t.Fatalf("second (after corruption): %v", err)
	}
	if root2.Cert.SerialNumber.Cmp(originalSerial) == 0 {
		t.Error("cert serial unchanged after corruption; expected regeneration")
	}
}

func mustExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected file %s to exist: %v", path, err)
	}
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if got := st.Mode().Perm(); got != want.Perm() {
		t.Errorf("mode of %s = %v, want %v", path, got, want.Perm())
	}
}
