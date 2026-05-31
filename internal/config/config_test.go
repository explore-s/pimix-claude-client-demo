package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func setHome(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", tmp)
	}
	t.Setenv("PIMIX_GATEWAY_URL", "")
	return tmp
}

func TestLoad_DefaultWhenNothingSet(t *testing.T) {
	setHome(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.GatewayURL != CompiledDefaultGatewayURL {
		t.Errorf("URL = %q, want compile-time default", cfg.GatewayURL)
	}
	if cfg.GatewayURLSource != SourceDefault {
		t.Errorf("source = %q, want %q", cfg.GatewayURLSource, SourceDefault)
	}
}

func TestLoad_FileOverridesDefault(t *testing.T) {
	home := setHome(t)
	cfgPath := filepath.Join(home, ".pimix", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("gateway_url: https://api.example.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.GatewayURL != "https://api.example.com" {
		t.Errorf("URL = %q, want example.com", cfg.GatewayURL)
	}
	if cfg.GatewayURLSource != SourceFile {
		t.Errorf("source = %q, want %q", cfg.GatewayURLSource, SourceFile)
	}
}

func TestLoad_EnvOverridesFile(t *testing.T) {
	home := setHome(t)
	cfgPath := filepath.Join(home, ".pimix", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("gateway_url: https://api.example.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PIMIX_GATEWAY_URL", "http://localhost:8888")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.GatewayURL != "http://localhost:8888" {
		t.Errorf("URL = %q, want localhost env value", cfg.GatewayURL)
	}
	if cfg.GatewayURLSource != SourceEnv {
		t.Errorf("source = %q, want %q", cfg.GatewayURLSource, SourceEnv)
	}
}

func TestLoad_EnvNotPersisted(t *testing.T) {
	home := setHome(t)
	t.Setenv("PIMIX_GATEWAY_URL", "http://localhost:8888")

	if _, err := Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}

	// After Load, config.yaml must NOT exist (env never gets written to disk).
	cfgPath := filepath.Join(home, ".pimix", "config.yaml")
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Errorf("config.yaml unexpectedly exists after env-driven Load; err=%v", err)
	}
}
