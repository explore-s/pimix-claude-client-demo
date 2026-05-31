// Package auth implements the device-authorization flow client (start, long-poll,
// approved-payload parsing) and persists the Ed25519 device keypair used to
// sign every data-plane request.
//
// See spec Requirement "设备 keypair 持有" in
// openspec/specs/cli-runtime/spec.md (post-archive) for the contract this file
// satisfies. The device keypair is generated lazily on first use (NOT on every
// `pimix --version`), unlike the local CA which is eager.
package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/pimix-hk/pimix-claude-client/internal/paths"
)

// Spec-mandated values for the device keypair.
const (
	DeviceKeyFileMode = 0o600
	DevicePubFileMode = 0o644
	pimixDirMode      = 0o700
)

// DeviceKeyPair bundles the parsed Ed25519 device keys plus their PEM bytes.
type DeviceKeyPair struct {
	Private ed25519.PrivateKey
	Public  ed25519.PublicKey
	PrivPEM []byte
	PubPEM  []byte
}

var (
	deviceOnce sync.Once
	deviceKP   *DeviceKeyPair
	deviceErr  error
)

// EnsureDeviceKeyPair guarantees ~/.pimix/device.{key,pub} exist on disk and
// returns the loaded keypair. Idempotent within a process (cached).
//
// Per spec:
//   - Ed25519 keypair, generated on first call (lazy; not triggered by --version)
//   - device.key mode 0600, device.pub mode 0644, parent ~/.pimix 0700
//   - Partial state OR pub/priv mismatch OR parse failure → regenerate BOTH
//   - Private key never leaves disk; only the public key is uploaded to the server
func EnsureDeviceKeyPair() (*DeviceKeyPair, error) {
	deviceOnce.Do(func() {
		deviceKP, deviceErr = ensureDeviceImpl()
	})
	return deviceKP, deviceErr
}

// ResetDeviceForTest clears the in-process cache. Test-only.
func ResetDeviceForTest() {
	deviceOnce = sync.Once{}
	deviceKP = nil
	deviceErr = nil
}

func ensureDeviceImpl() (*DeviceKeyPair, error) {
	if err := os.MkdirAll(paths.PimixDir(), pimixDirMode); err != nil {
		return nil, fmt.Errorf("auth: ensure ~/.pimix: %w", err)
	}

	keyPath, pubPath := paths.DeviceKey(), paths.DevicePub()
	keyExists, pubExists := fileExists(keyPath), fileExists(pubPath)

	if keyExists && pubExists {
		if kp, err := loadDeviceFromDisk(keyPath, pubPath); err == nil {
			return kp, nil
		}
		// Parse failure or mismatch → treat as inconsistent, regenerate both.
	}

	return generateAndWriteDevice(keyPath, pubPath)
}

func loadDeviceFromDisk(keyPath, pubPath string) (*DeviceKeyPair, error) {
	privPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("read device.key: %w", err)
	}
	pubPEM, err := os.ReadFile(pubPath)
	if err != nil {
		return nil, fmt.Errorf("read device.pub: %w", err)
	}

	privBlock, _ := pem.Decode(privPEM)
	if privBlock == nil || privBlock.Type != "PRIVATE KEY" {
		return nil, errors.New("device.key: invalid PEM (expected PRIVATE KEY)")
	}
	privAny, err := x509.ParsePKCS8PrivateKey(privBlock.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse device.key: %w", err)
	}
	priv, ok := privAny.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("device.key: expected ed25519, got %T", privAny)
	}

	pubBlock, _ := pem.Decode(pubPEM)
	if pubBlock == nil || pubBlock.Type != "PUBLIC KEY" {
		return nil, errors.New("device.pub: invalid PEM (expected PUBLIC KEY)")
	}
	pubAny, err := x509.ParsePKIXPublicKey(pubBlock.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse device.pub: %w", err)
	}
	pub, ok := pubAny.(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("device.pub: expected ed25519, got %T", pubAny)
	}

	// Detect manual tampering: the public key file must derive from the private.
	derivedPub := priv.Public().(ed25519.PublicKey)
	if !pub.Equal(derivedPub) {
		return nil, errors.New("device.{key,pub}: pair mismatch (public key does not derive from private)")
	}

	return &DeviceKeyPair{Private: priv, Public: pub, PrivPEM: privPEM, PubPEM: pubPEM}, nil
}

func generateAndWriteDevice(keyPath, pubPath string) (*DeviceKeyPair, error) {
	// Clean any partial/inconsistent leftovers so the O_EXCL writes below succeed.
	_ = os.Remove(keyPath)
	_ = os.Remove(pubPath)

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate Ed25519 keypair: %w", err)
	}

	privDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, fmt.Errorf("marshal device private key: %w", err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, fmt.Errorf("marshal device public key: %w", err)
	}

	privPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER})
	pubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})

	if err := writeNew(keyPath, privPEM, DeviceKeyFileMode); err != nil {
		return nil, fmt.Errorf("write device.key: %w", err)
	}
	if err := writeNew(pubPath, pubPEM, DevicePubFileMode); err != nil {
		_ = os.Remove(keyPath) // orphan cleanup
		return nil, fmt.Errorf("write device.pub: %w", err)
	}

	return &DeviceKeyPair{Private: priv, Public: pub, PrivPEM: privPEM, PubPEM: pubPEM}, nil
}

// writeNew and fileExists duplicate ca/'s helpers. If a third module needs them,
// extract to a shared internal/fileutil/ package.
func writeNew(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return err
	}
	return nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
