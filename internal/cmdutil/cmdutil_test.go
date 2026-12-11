package cmdutil

import (
	"context"
	"testing"
)

func TestLegacyEnv(t *testing.T) {
	t.Setenv("OLD_SITE_BASE_URL", "https://old.example/")
	t.Setenv("OLD_SITE_USERNAME", "operator")
	t.Setenv("OLD_SITE_PASSWORD", "secret-value")

	baseURL, username, password := LegacyEnv()
	if baseURL != "https://old.example" {
		t.Errorf("baseURL = %q, want trailing slash trimmed", baseURL)
	}
	if username != "operator" {
		t.Errorf("username = %q, want %q", username, "operator")
	}
	if password != "secret-value" {
		t.Errorf("password = %q, want %q", password, "secret-value")
	}
}

func TestLegacyEnvUnset(t *testing.T) {
	t.Setenv("OLD_SITE_BASE_URL", "")
	t.Setenv("OLD_SITE_USERNAME", "")
	t.Setenv("OLD_SITE_PASSWORD", "")

	baseURL, username, password := LegacyEnv()
	if baseURL != "" || username != "" || password != "" {
		t.Errorf("LegacyEnv unset = (%q, %q, %q), want all empty", baseURL, username, password)
	}
}

func TestLoadConfigRequiresDatabaseURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "")

	cfg, err := LoadConfig()
	if err == nil {
		t.Fatal("LoadConfig with empty DATABASE_URL must fail")
	}
	if cfg.DatabaseURL != "" || cfg.Addr != "" {
		t.Errorf("cfg on error = (DatabaseURL %q, Addr %q), want zero Config", cfg.DatabaseURL, cfg.Addr)
	}
}

func TestSignalContextCancel(t *testing.T) {
	ctx, cancel := SignalContext()
	defer cancel()
	if ctx.Err() != nil {
		t.Fatalf("ctx.Err() = %v before cancel, want nil", ctx.Err())
	}
	cancel()
	if ctx.Err() != context.Canceled {
		t.Errorf("ctx.Err() = %v after cancel, want %v", ctx.Err(), context.Canceled)
	}
}
