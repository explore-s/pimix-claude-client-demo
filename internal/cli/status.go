package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/pimix-hk/pimix-claude-client/internal/config"
	"github.com/pimix-hk/pimix-claude-client/internal/paths"
	"github.com/pimix-hk/pimix-claude-client/internal/state"
)

func runStatus() error {
	st, _ := state.Load()
	cfg, _ := config.Load()

	active := st.HasActiveSession()
	fmt.Printf("login: %s\n", yesNo(active))
	if active {
		fmt.Printf("device_id: %s\n", st.DeviceID)
		fmt.Printf("session_created_at: %s\n", st.SessionCreatedAt)
		fmt.Printf("session_expires_at: %s\n", st.SessionExpiresAt)
	}

	gatewayLine := cfg.GatewayURL
	switch cfg.GatewayURLSource {
	case config.SourceEnv:
		gatewayLine += " (from PIMIX_GATEWAY_URL)"
	case config.SourceFile:
		gatewayLine += " (from config.yaml)"
	case config.SourceDefault:
		gatewayLine += " (compile-time default)"
	}
	fmt.Printf("gateway: %s\n", gatewayLine)

	if b, err := os.ReadFile(paths.ClaudeBinaryCache()); err == nil && len(b) > 0 {
		fmt.Printf("claude: %s\n", strings.TrimSpace(string(b)))
	} else {
		fmt.Println("claude: (not yet located)")
	}

	fmt.Printf("ca: %s\n", filePresence(paths.CAPem()))
	fmt.Printf("device_key: %s\n", filePresence(paths.DeviceKey()))
	fmt.Printf("state.json: %s\n", filePresence(paths.StateJSON()))

	if !active {
		return errors.New("not logged in")
	}
	return nil
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func filePresence(p string) string {
	if _, err := os.Stat(p); err == nil {
		return p + " (present)"
	}
	return "(missing)"
}
