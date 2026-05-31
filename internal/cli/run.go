package cli

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/pimix-hk/pimix-claude-client/internal/auth"
	"github.com/pimix-hk/pimix-claude-client/internal/ca"
	"github.com/pimix-hk/pimix-claude-client/internal/config"
	"github.com/pimix-hk/pimix-claude-client/internal/paths"
	"github.com/pimix-hk/pimix-claude-client/internal/proxy"
	"github.com/pimix-hk/pimix-claude-client/internal/spawn"
	"github.com/pimix-hk/pimix-claude-client/internal/state"
)

func runRun(args []string) error {
	// 1. Require active session
	st, _ := state.Load()
	if !st.HasActiveSession() {
		return errors.New("no active session — run `pimix login` first")
	}

	// 2. Materialize CA + device key
	root, err := ca.EnsureLocalRoot()
	if err != nil {
		return fmt.Errorf("CA init: %w", err)
	}
	dk, err := auth.EnsureDeviceKeyPair()
	if err != nil {
		return fmt.Errorf("device keypair init: %w", err)
	}

	// 3. Load gateway URL
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	// 4. Start local MITM proxy on 127.0.0.1:0
	proxySrv, err := proxy.New(proxy.Config{
		LeafIssuer: proxy.NewLeafIssuer(root),
		DevicePriv: dk.Private,
		DeviceID:   st.DeviceID, // server uses this to look up our pubkey for verify
		GatewayURL: cfg.GatewayURL,
	})
	if err != nil {
		return fmt.Errorf("proxy init: %w", err)
	}
	port, err := proxySrv.Start(context.Background())
	if err != nil {
		return fmt.Errorf("proxy start: %w", err)
	}
	defer func() { _ = proxySrv.Stop() }()

	// 5. Record proxy port/pid in state (best-effort; not fatal if it fails)
	st.ProxyPort = port
	st.ProxyPID = os.Getpid()
	_ = state.Save(st)
	defer func() {
		st.ProxyPort = 0
		st.ProxyPID = 0
		_ = state.Save(st)
	}()

	// 6. Locate claude
	claudePath, err := spawn.LocateClaude()
	if err != nil {
		return fmt.Errorf("locate claude: %w", err)
	}

	// 7. Spawn claude with env injection
	extras := map[string]string{
		"HTTPS_PROXY":         fmt.Sprintf("http://127.0.0.1:%d", port),
		"NODE_EXTRA_CA_CERTS": paths.CAPem(),
		"SSL_CERT_FILE":       paths.CAPem(),
	}
	code, err := spawn.RunClaude(claudePath, args, extras)
	if err != nil {
		return fmt.Errorf("spawn claude: %w", err)
	}
	if code != 0 {
		os.Exit(code)
	}
	return nil
}
