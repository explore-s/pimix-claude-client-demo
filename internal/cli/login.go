package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/pimix-hk/pimix-claude-client/internal/auth"
	"github.com/pimix-hk/pimix-claude-client/internal/ca"
	"github.com/pimix-hk/pimix-claude-client/internal/config"
	"github.com/pimix-hk/pimix-claude-client/internal/creds"
	"github.com/pimix-hk/pimix-claude-client/internal/paths"
	"github.com/pimix-hk/pimix-claude-client/internal/state"
)

func runLogin() error {
	// 1. Skip if already logged in (per spec Scenario "已登录幂等退出")
	st, _ := state.Load()
	if st.HasActiveSession() {
		fmt.Println("已登录 (session active)")
		return nil
	}

	// 2. Ensure CA + device keypair (lazy generation if needed)
	if _, err := ca.EnsureLocalRoot(); err != nil {
		return fmt.Errorf("CA init: %w", err)
	}
	dk, err := auth.EnsureDeviceKeyPair()
	if err != nil {
		return fmt.Errorf("device keypair init: %w", err)
	}

	// 3. Load gateway URL (env > config.yaml > default)
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	// 4. POST /v1/cli/auth/start
	fmt.Println("连接 pimix gateway...")
	fp := auth.CollectFingerprint(dk.Public)

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Hour)
	defer cancel()

	sr, err := auth.Start(ctx, cfg.GatewayURL, fp)
	if err != nil {
		return fmt.Errorf("device flow start: %w", err)
	}

	// 5. Print approval URL and long-poll
	fmt.Println()
	fmt.Println("请在浏览器打开此 URL 授权此 CLI 会话:")
	fmt.Println(sr.ApprovalURL)
	fmt.Println()
	fmt.Println("等待审批中 (long-polling)...")

	payload, err := auth.Poll(ctx, cfg.GatewayURL, sr.State)
	if err != nil {
		if errors.Is(err, auth.ErrDenied) {
			return fmt.Errorf("登录被拒绝")
		}
		if errors.Is(err, auth.ErrExpired) {
			return fmt.Errorf("登录已过期")
		}
		return err
	}

	// 6. Strict payload validation
	if err := auth.ValidateApprovedPayload(payload); err != nil {
		return fmt.Errorf("approved payload rejected: %w", err)
	}

	// 7. Backup user's existing ~/.claude* files
	backupDir, err := creds.BackupClaudeState()
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	fmt.Printf("✓ 备份用户配置到 %s\n", backupDir)

	// 8. Apply ~/.claude.json patch (with quarantine fallback if corrupt)
	patch := auth.ToStructuredPatch(payload)
	if err := creds.ApplyToFile(patch); err != nil {
		if strings.Contains(err.Error(), "parse original") {
			q, qerr := creds.Quarantine(paths.ClaudeJSON())
			if qerr != nil {
				return fmt.Errorf("apply patch + quarantine failed: %v / %v", err, qerr)
			}
			fmt.Fprintf(os.Stderr,
				"pimix: ~/.claude.json corrupt; quarantined to %s; rebuilding required fields in a new file\n", q)
			if err := creds.ApplyToFile(patch); err != nil {
				return fmt.Errorf("apply patch after quarantine: %w", err)
			}
		} else {
			return fmt.Errorf("apply ~/.claude.json patch: %w", err)
		}
	}

	// 9. Write synthetic credentials
	if err := creds.WriteCredentials(payload.SyntheticCreds); err != nil {
		return fmt.Errorf("write credentials: %w", err)
	}

	// 10. Persist session state
	now := time.Now().UTC()
	newSt := &state.State{
		SessionKey:       payload.SessionKey,
		DeviceID:         payload.DeviceID,
		SessionCreatedAt: now.Format(time.RFC3339),
		SessionExpiresAt: payload.ExpiresAt,
		GatewayURL:       cfg.GatewayURL,
	}
	if err := state.Save(newSt); err != nil {
		return fmt.Errorf("save state: %w", err)
	}

	fmt.Println()
	fmt.Println("✔ 登录成功")
	return nil
}
