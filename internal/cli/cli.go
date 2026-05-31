// Package cli wires the cobra root command and registers all pimix subcommands.
package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/pimix-hk/pimix-claude-client/internal/ca"
	"github.com/pimix-hk/pimix-claude-client/internal/version"
)

// NewRootCmd builds the pimix root command with all subcommands attached.
//
// Per spec "ca/ 模块实施" Scenario 1 ("首跑生成"): any pimix subcommand —
// including --version and --help — must trigger CA materialization. We swallow
// the error here on purpose; subcommands that actually use the CA will resurface
// it with proper context.
func NewRootCmd() *cobra.Command {
	_, _ = ca.EnsureLocalRoot()

	root := &cobra.Command{
		Use:          "pimix",
		Short:        "pimix-claude client CLI (M1)",
		SilenceUsage: true,
	}
	root.Version = version.Full()
	root.SetVersionTemplate("{{.Version}}\n")

	root.AddCommand(
		newSetupCmd(),
		newLoginCmd(),
		newRunCmd(),
		newStatusCmd(),
		newPlaceholderCmd("unsetup", "M3"),
		newPlaceholderCmd("logout", "M3"),
		newPlaceholderCmd("update", "M3"),
		newPlaceholderCmd("uninstall", "M3"),
		newPlaceholderCmd("daemon", "M2"),
		newPlaceholderCmd("stop", "M2"),
		newPlaceholderCmd("logs", "M2"),
	)

	return root
}

func newSetupCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Install pimix to ~/.local/bin and configure PATH",
		RunE: func(cmd *cobra.Command, args []string) error {
			yes, _ := cmd.Flags().GetBool("yes")
			return runSetup(yes)
		},
	}
	cmd.Flags().BoolP("yes", "y", false, "non-interactive mode")
	return cmd
}

func newLoginCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "login",
		Short: "Authorize this device via device-authorization flow",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runLogin()
		},
	}
}

func newRunCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:                "run [-- claude-args...]",
		Short:              "Spawn claude with local proxy + signature injection",
		DisableFlagParsing: true, // pass-through all flags to claude
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRun(args)
		},
	}
	return cmd
}

func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show session state, gateway URL, claude path",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStatus()
		},
	}
}

func newPlaceholderCmd(name, milestone string) *cobra.Command {
	return &cobra.Command{
		Use:   name,
		Short: fmt.Sprintf("(placeholder) planned for %s, not yet available", milestone),
		RunE: func(cmd *cobra.Command, args []string) error {
			return fmt.Errorf("%s: planned for %s, not yet available", name, milestone)
		},
	}
}
