package proxy

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"sync"
	"time"

	"github.com/pimix-hk/pimix-claude-client/internal/ca"
)

// LeafIssuer signs ephemeral leaf certificates for arbitrary hostnames using
// the local root CA. Caches per host so repeated CONNECTs to the same target
// don't pay the ECDSA-keygen + signing cost.
type LeafIssuer struct {
	root  *ca.LocalRoot
	mu    sync.Mutex
	cache map[string]*tls.Certificate
}

func NewLeafIssuer(root *ca.LocalRoot) *LeafIssuer {
	return &LeafIssuer{root: root, cache: make(map[string]*tls.Certificate)}
}

// IssueFor returns a TLS server certificate for `host`, signed by the local
// root. Result is cached for subsequent calls.
func (l *LeafIssuer) IssueFor(host string) (*tls.Certificate, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if cert, ok := l.cache[host]; ok {
		return cert, nil
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("leaf key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("serial: %w", err)
	}

	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: host},
		NotBefore:    now.Add(-1 * time.Hour),
		NotAfter:     now.AddDate(1, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{host},
	}
	if ip := net.ParseIP(host); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
		tmpl.DNSNames = nil
	}

	leafDER, err := x509.CreateCertificate(rand.Reader, tmpl, l.root.Cert, &leafKey.PublicKey, l.root.Key)
	if err != nil {
		return nil, fmt.Errorf("create leaf: %w", err)
	}

	cert := &tls.Certificate{
		Certificate: [][]byte{leafDER, l.root.Cert.Raw},
		PrivateKey:  leafKey,
	}
	l.cache[host] = cert
	return cert, nil
}
