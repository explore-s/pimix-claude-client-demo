// Package config resolves runtime configuration with strict precedence:
// env > ~/.pimix/config.yaml > compile-time default.
//
// See spec Requirement "config 模块与 gateway URL 来源".
package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/pimix-hk/pimix-claude-client/internal/paths"
)

// CompiledDefaultGatewayURL is the fallback when neither env nor config.yaml provides one.
// In real builds this should be overridden via -ldflags to point at production.
var CompiledDefaultGatewayURL = "https://api.pimix.ai"

// Source identifies where the live gateway URL came from.
type Source string

const (
	SourceEnv     Source = "PIMIX_GATEWAY_URL"
	SourceFile    Source = "~/.pimix/config.yaml"
	SourceDefault Source = "compile-time default"
)

// Config is the resolved live config used at runtime.
type Config struct {
	GatewayURL       string
	GatewayURLSource Source
}

// fileConfig is the on-disk schema for ~/.pimix/config.yaml.
type fileConfig struct {
	GatewayURL string `yaml:"gateway_url,omitempty"`
}

// Load resolves the live config. Order:
//  1. PIMIX_GATEWAY_URL env (always wins; never persisted to disk)
//  2. ~/.pimix/config.yaml gateway_url (if file exists and key non-empty)
//  3. CompiledDefaultGatewayURL
func Load() (*Config, error) {
	if v := os.Getenv("PIMIX_GATEWAY_URL"); v != "" {
		return &Config{GatewayURL: v, GatewayURLSource: SourceEnv}, nil
	}

	fc, err := readFileConfig()
	if err != nil {
		return nil, err
	}
	if fc != nil && fc.GatewayURL != "" {
		return &Config{GatewayURL: fc.GatewayURL, GatewayURLSource: SourceFile}, nil
	}

	return &Config{GatewayURL: CompiledDefaultGatewayURL, GatewayURLSource: SourceDefault}, nil
}

// readFileConfig reads ~/.pimix/config.yaml; missing file is OK (returns nil, nil).
func readFileConfig() (*fileConfig, error) {
	raw, err := os.ReadFile(paths.ConfigYAML())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read config.yaml: %w", err)
	}
	var fc fileConfig
	if err := yaml.Unmarshal(raw, &fc); err != nil {
		return nil, fmt.Errorf("parse config.yaml: %w", err)
	}
	return &fc, nil
}
