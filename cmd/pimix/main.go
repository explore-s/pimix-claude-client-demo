package main

import (
	"os"

	"github.com/pimix-hk/pimix-claude-client/internal/cli"
)

func main() {
	if err := cli.NewRootCmd().Execute(); err != nil {
		os.Exit(1)
	}
}
