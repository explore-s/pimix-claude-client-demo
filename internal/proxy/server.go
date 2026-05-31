package proxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// Server is the local MITM HTTPS proxy. It listens on 127.0.0.1 (random port),
// terminates CONNECT tunnels by signing leaf certificates with the local root,
// then reads decrypted HTTP requests, signs them with the device key, and
// forwards to the gateway URL.
type Server struct {
	leafIssuer *LeafIssuer
	devicePriv ed25519.PrivateKey
	deviceID   string
	gatewayURL *url.URL
	upstream   *http.Client

	listener net.Listener
	srv      *http.Server
	wg       sync.WaitGroup
	stopOnce sync.Once
}

type Config struct {
	LeafIssuer *LeafIssuer
	DevicePriv ed25519.PrivateKey
	DeviceID   string // server uses this to look up the public key for verify
	GatewayURL string
}

func New(cfg Config) (*Server, error) {
	if cfg.LeafIssuer == nil {
		return nil, fmt.Errorf("proxy.New: nil LeafIssuer")
	}
	if len(cfg.DevicePriv) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("proxy.New: bad device key size")
	}
	if cfg.DeviceID == "" {
		return nil, fmt.Errorf("proxy.New: DeviceID required (server filter needs it to fetch pubkey)")
	}
	u, err := url.Parse(cfg.GatewayURL)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("proxy.New: invalid gateway URL %q", cfg.GatewayURL)
	}
	return &Server{
		leafIssuer: cfg.LeafIssuer,
		devicePriv: cfg.DevicePriv,
		deviceID:   cfg.DeviceID,
		gatewayURL: u,
		upstream:   &http.Client{Timeout: 5 * time.Minute},
	}, nil
}

// Start binds 127.0.0.1:0 and serves in a goroutine. Returns the bound port.
// Per spec: only 127.0.0.1, never any other interface.
func (s *Server) Start(_ context.Context) (int, error) {
	if s.listener != nil {
		return 0, fmt.Errorf("proxy: already started")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	s.listener = l
	s.srv = &http.Server{
		Handler:           s.routes(),
		ReadHeaderTimeout: 30 * time.Second,
	}

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		_ = s.srv.Serve(l)
	}()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func (s *Server) Stop() error {
	var err error
	s.stopOnce.Do(func() {
		if s.srv != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err = s.srv.Shutdown(ctx)
			s.wg.Wait()
		}
	})
	return err
}

func (s *Server) routes() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			s.handleConnect(w, r)
			return
		}
		s.handlePlainHTTP(w, r)
	})
}

// handleConnect MITMs an HTTPS CONNECT tunnel: hijack, sign leaf for host,
// re-establish TLS toward the client, then loop reading HTTP requests and
// forwarding them to the gateway.
func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.Host)
	if host == "" {
		host = r.Host
	}

	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijack unsupported", http.StatusInternalServerError)
		return
	}
	conn, _, err := hj.Hijack()
	if err != nil {
		return
	}
	defer conn.Close()

	if _, err := conn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
		return
	}

	leaf, err := s.leafIssuer.IssueFor(host)
	if err != nil {
		return
	}
	tlsConn := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{*leaf}})
	if err := tlsConn.Handshake(); err != nil {
		return
	}
	defer tlsConn.Close()

	reader := bufio.NewReader(tlsConn)
	for {
		req, err := http.ReadRequest(reader)
		if err != nil {
			return
		}
		s.forwardTunneled(tlsConn, req, host)
		if req.Close || strings.EqualFold(req.Header.Get("Connection"), "close") {
			return
		}
	}
}

// forwardTunneled reads body, signs, rewrites to gateway, writes response back to tlsConn.
func (s *Server) forwardTunneled(tlsConn io.ReadWriter, req *http.Request, originalHost string) {
	body, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()

	resp, err := s.signAndSend(req.Method, req.URL.Path, req.URL.RawQuery, body, req.Header, originalHost)
	if err != nil {
		writeError(tlsConn, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	_ = resp.Write(tlsConn)
}

// handlePlainHTTP handles non-HTTPS proxy traffic (HTTP through the proxy).
// Not used by claude in normal operation but kept for completeness.
func (s *Server) handlePlainHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	resp, err := s.signAndSend(r.Method, r.URL.Path, r.URL.RawQuery, body, r.Header, r.Host)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func (s *Server) signAndSend(method, path, rawQuery string, body []byte, inboundHeaders http.Header, originalHost string) (*http.Response, error) {
	headers, err := GenerateHeaders(method, path, body, s.devicePriv, time.Now())
	if err != nil {
		return nil, fmt.Errorf("sign: %w", err)
	}

	debugLog("[pimix-proxy] %s %s body_len=%d ce=%q te=%q ct=%q sha256_prefix=%s",
		method, path, len(body),
		inboundHeaders.Get("Content-Encoding"),
		inboundHeaders.Get("Transfer-Encoding"),
		inboundHeaders.Get("Content-Type"),
		safePrefix(headers.BodySHA, 12))

	target := *s.gatewayURL
	target.Path = path
	target.RawQuery = rawQuery

	// bytes.NewReader rather than strings.NewReader(string(body)) — the latter
	// round-trips through a UTF-8 string which can mutilate non-UTF-8 byte
	// content. JSON should be UTF-8 clean, but be defensive.
	outReq, err := http.NewRequest(method, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build forward: %w", err)
	}
	copyForwardableHeaders(outReq.Header, inboundHeaders)
	outReq.Header.Set(HeaderNonce, headers.Nonce)
	outReq.Header.Set(HeaderBodySHA256, headers.BodySHA)
	outReq.Header.Set(HeaderTimestamp, headers.Timestamp)
	outReq.Header.Set(HeaderSignature, headers.Signature)
	outReq.Header.Set(HeaderDeviceID, s.deviceID)
	outReq.Header.Set(HeaderOriginHost, originalHost)

	return s.upstream.Do(outReq)
}

// debugLog writes to stderr when PIMIX_DEBUG env is set (any non-empty value).
func debugLog(format string, args ...any) {
	if os.Getenv("PIMIX_DEBUG") == "" {
		return
	}
	log.Printf(format, args...)
}

func safePrefix(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func copyForwardableHeaders(dst, src http.Header) {
	for k, vs := range src {
		if isHopByHop(k) || strings.EqualFold(k, "Host") {
			continue
		}
		for _, v := range vs {
			dst.Add(k, v)
		}
	}
}

var hopByHopHeaders = map[string]struct{}{
	"Connection":          {},
	"Keep-Alive":          {},
	"Proxy-Authenticate":  {},
	"Proxy-Authorization": {},
	"Te":                  {},
	"Trailer":             {},
	"Transfer-Encoding":   {},
	"Upgrade":             {},
}

func isHopByHop(k string) bool {
	_, ok := hopByHopHeaders[http.CanonicalHeaderKey(k)]
	return ok
}

func writeError(w io.Writer, code int, msg string) {
	fmt.Fprintf(w, "HTTP/1.1 %d %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		code, http.StatusText(code), len(msg), msg)
}
