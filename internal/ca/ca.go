// Package ca generates and loads the local root CA (~/.pimix/ca.{key,pem}) used
// by the MITM proxy to sign ephemeral leaf certificates for intercepted hosts.
//
// See spec Requirement "ca/ 模块实施" in
// openspec/specs/cli-runtime/spec.md (post-archive) for the contract this
// package satisfies.
package ca

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"sync"
	"time"

	"github.com/pimix-hk/pimix-claude-client/internal/paths"
)

// Spec-mandated values for the local root CA.
const (
	CAValidYears  = 10
	CASubjectOrg  = "pimix"
	CASubjectCN   = "pimix local root"
	CAKeyFileMode = 0o600
	CAPemFileMode = 0o644
	PimixDirMode  = 0o700
)

// LocalRoot bundles the parsed CA cert/key plus their on-disk PEM bytes.
type LocalRoot struct {
	Cert    *x509.Certificate
	Key     *ecdsa.PrivateKey
	CertPEM []byte
	KeyPEM  []byte
}

var (
	ensureOnce sync.Once
	cached     *LocalRoot
	cachedErr  error
)

// EnsureLocalRoot guarantees ~/.pimix/ca.{key,pem} exist on disk and returns
// the loaded LocalRoot. Idempotent within a process (cached after first call).
//
// Per spec:
//   - First run generates ECDSA P-256 self-signed root, 10-year validity,
//     Subject "O=pimix, CN=pimix local root", KeyUsage{DigitalSignature,
//     CertSign, CRLSign}, BasicConstraints{CA:TRUE, MaxPathLen:0}.
//   - If either ca.key OR ca.pem is missing (partial state), or either fails
//     to parse, BOTH are regenerated together.
//   - File permissions: key=0600, pem=0644; parent dir ~/.pimix = 0700.
func EnsureLocalRoot() (*LocalRoot, error) {
	ensureOnce.Do(func() {
		cached, cachedErr = ensureImpl()
	})
	return cached, cachedErr
}

// ResetForTest clears the in-process cache so the next EnsureLocalRoot call
// re-reads from disk (or regenerates). Test-only.
func ResetForTest() {
	ensureOnce = sync.Once{}
	cached = nil
	cachedErr = nil
}

func ensureImpl() (*LocalRoot, error) {
	if err := os.MkdirAll(paths.PimixDir(), PimixDirMode); err != nil {
		return nil, fmt.Errorf("ca: ensure ~/.pimix: %w", err)
	}

	keyPath, pemPath := paths.CAKey(), paths.CAPem()
	keyExists, pemExists := fileExists(keyPath), fileExists(pemPath)

	if keyExists && pemExists {
		if root, err := loadFromDisk(keyPath, pemPath); err == nil {
			return root, nil
		}
		// Parse failed → treat as inconsistent and regenerate both.
	}

	return generateAndWrite(keyPath, pemPath)
}

func loadFromDisk(keyPath, pemPath string) (*LocalRoot, error) {
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("read ca.key: %w", err)
	}
	certPEM, err := os.ReadFile(pemPath)
	if err != nil {
		return nil, fmt.Errorf("read ca.pem: %w", err)
	}

	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil || keyBlock.Type != "EC PRIVATE KEY" {
		return nil, errors.New("ca.key: invalid PEM (expected EC PRIVATE KEY)")
	}
	key, err := x509.ParseECPrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse ca.key: %w", err)
	}

	certBlock, _ := pem.Decode(certPEM)
	if certBlock == nil || certBlock.Type != "CERTIFICATE" {
		return nil, errors.New("ca.pem: invalid PEM (expected CERTIFICATE)")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse ca.pem: %w", err)
	}

	return &LocalRoot{Cert: cert, Key: key, CertPEM: certPEM, KeyPEM: keyPEM}, nil
}

func generateAndWrite(keyPath, pemPath string) (*LocalRoot, error) {
	// Clean any partial/inconsistent leftovers so the O_EXCL writes below succeed.
	_ = os.Remove(keyPath)
	_ = os.Remove(pemPath)

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ECDSA P-256 key: %w", err)
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("generate serial: %w", err)
	}

	now := time.Now().UTC()
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{Organization: []string{CASubjectOrg}, CommonName: CASubjectCN},
		NotBefore:             now,
		NotAfter:              now.AddDate(CAValidYears, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}

	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("create certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		return nil, fmt.Errorf("re-parse certificate: %w", err)
	}

	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("marshal ECDSA key: %w", err)
	}

	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})

	if err := writeNew(keyPath, keyPEM, CAKeyFileMode); err != nil {
		return nil, fmt.Errorf("write ca.key: %w", err)
	}
	if err := writeNew(pemPath, certPEM, CAPemFileMode); err != nil {
		_ = os.Remove(keyPath) // avoid leaving an orphaned key
		return nil, fmt.Errorf("write ca.pem: %w", err)
	}

	return &LocalRoot{Cert: cert, Key: key, CertPEM: certPEM, KeyPEM: keyPEM}, nil
}

// writeNew creates path with the given mode and fails if it already exists.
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
