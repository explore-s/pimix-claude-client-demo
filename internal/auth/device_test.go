package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func setHome(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", tmp)
	}
	ResetDeviceForTest()
	return tmp
}

func TestEnsureDeviceKeyPair_FirstRunGenerates(t *testing.T) {
	home := setHome(t)

	kp, err := EnsureDeviceKeyPair()
	if err != nil {
		t.Fatalf("EnsureDeviceKeyPair: %v", err)
	}
	if len(kp.Private) != ed25519.PrivateKeySize {
		t.Errorf("private key size = %d, want %d", len(kp.Private), ed25519.PrivateKeySize)
	}
	if len(kp.Public) != ed25519.PublicKeySize {
		t.Errorf("public key size = %d, want %d", len(kp.Public), ed25519.PublicKeySize)
	}

	keyPath := filepath.Join(home, ".pimix", "device.key")
	pubPath := filepath.Join(home, ".pimix", "device.pub")
	mustExist(t, keyPath)
	mustExist(t, pubPath)

	if runtime.GOOS != "windows" {
		assertMode(t, keyPath, DeviceKeyFileMode)
		assertMode(t, pubPath, DevicePubFileMode)
	}
}

func TestEnsureDeviceKeyPair_SignVerifyRoundTrip(t *testing.T) {
	setHome(t)

	kp, err := EnsureDeviceKeyPair()
	if err != nil {
		t.Fatalf("EnsureDeviceKeyPair: %v", err)
	}

	msg := []byte("pimix device key pairing test 2026-05-30")
	sig := ed25519.Sign(kp.Private, msg)
	if !ed25519.Verify(kp.Public, msg, sig) {
		t.Error("signature did not verify against returned public key")
	}

	// Sanity: kp.Public is the actual derivation of kp.Private.
	derived := kp.Private.Public().(ed25519.PublicKey)
	if !derived.Equal(kp.Public) {
		t.Error("kp.Public != kp.Private.Public() — struct inconsistency")
	}
}

func TestEnsureDeviceKeyPair_IdempotentWithinProcess(t *testing.T) {
	setHome(t)

	kp1, err := EnsureDeviceKeyPair()
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	kp2, err := EnsureDeviceKeyPair()
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if kp1 != kp2 {
		t.Error("EnsureDeviceKeyPair returned different pointers on second call (cache broken)")
	}
}

func TestEnsureDeviceKeyPair_ReusesOnDiskAfterCacheReset(t *testing.T) {
	setHome(t)

	kp1, err := EnsureDeviceKeyPair()
	if err != nil {
		t.Fatalf("first: %v", err)
	}

	ResetDeviceForTest()
	kp2, err := EnsureDeviceKeyPair()
	if err != nil {
		t.Fatalf("second (post-reset): %v", err)
	}

	if !kp1.Private.Equal(kp2.Private) {
		t.Error("private key changed after cache reset; should have reused on-disk keypair")
	}
}

func TestEnsureDeviceKeyPair_PartialFileMissing_RegeneratesBoth(t *testing.T) {
	home := setHome(t)

	kp1, err := EnsureDeviceKeyPair()
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	original := append(ed25519.PrivateKey{}, kp1.Private...)

	if err := os.Remove(filepath.Join(home, ".pimix", "device.pub")); err != nil {
		t.Fatalf("remove device.pub: %v", err)
	}

	ResetDeviceForTest()
	kp2, err := EnsureDeviceKeyPair()
	if err != nil {
		t.Fatalf("second (after partial loss): %v", err)
	}

	mustExist(t, filepath.Join(home, ".pimix", "device.key"))
	mustExist(t, filepath.Join(home, ".pimix", "device.pub"))

	if kp2.Private.Equal(original) {
		t.Error("private key unchanged after partial-loss; expected fresh keypair")
	}
}

func TestEnsureDeviceKeyPair_KeypairMismatch_Regenerates(t *testing.T) {
	home := setHome(t)

	kp1, err := EnsureDeviceKeyPair()
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	original := append(ed25519.PrivateKey{}, kp1.Private...)

	// Overwrite device.pub with an unrelated public key (simulates tampering).
	otherPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate other key: %v", err)
	}
	otherDER, err := x509.MarshalPKIXPublicKey(otherPub)
	if err != nil {
		t.Fatalf("marshal other public key: %v", err)
	}
	otherPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: otherDER})
	if err := os.WriteFile(
		filepath.Join(home, ".pimix", "device.pub"),
		otherPEM,
		DevicePubFileMode,
	); err != nil {
		t.Fatalf("overwrite device.pub: %v", err)
	}

	ResetDeviceForTest()
	kp2, err := EnsureDeviceKeyPair()
	if err != nil {
		t.Fatalf("second (after mismatch): %v", err)
	}
	if kp2.Private.Equal(original) {
		t.Error("private key unchanged after pub/priv mismatch; expected regeneration")
	}

	// And the regenerated pair must be self-consistent.
	derived := kp2.Private.Public().(ed25519.PublicKey)
	if !derived.Equal(kp2.Public) {
		t.Error("regenerated keypair still mismatched")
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
