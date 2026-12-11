package config

import (
	"encoding/base64"
	"strings"
	"testing"
)

func loadForTest(t *testing.T) {
	t.Helper()
	secret := base64.StdEncoding.EncodeToString(make([]byte, 32))
	t.Setenv("APP_ENV", "prod")
	t.Setenv("DATABASE_URL", "postgres://localhost:5432/checkin")
	t.Setenv("QR_SECRET", secret)
}

func TestLoadPoolMaxConnsFromEnv(t *testing.T) {
	loadForTest(t)
	t.Setenv("DB_POOL_MAX_CONNS", "25")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.PoolMaxConns != 25 {
		t.Fatalf("PoolMaxConns: got %d, want 25", cfg.PoolMaxConns)
	}
}

func TestLoadRejectsPoolMaxConnsOutOfRange(t *testing.T) {
	for _, value := range []string{"0", "201", "-3"} {
		loadForTest(t)
		t.Setenv("DB_POOL_MAX_CONNS", value)

		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "DB_POOL_MAX_CONNS") {
			t.Fatalf("DB_POOL_MAX_CONNS=%s: got %v, want range error naming the variable", value, err)
		}
	}
}

func TestLoadRejectsMalformedValues(t *testing.T) {
	cases := []struct{ key, value string }{
		{"TRUST_PROXY", "tru"},
		{"QR_TTL_SECONDS", "abc"},
		{"QR_ROTATIONS", "five"},
		{"DB_POOL_MAX_CONNS", "many"},
	}
	for _, tc := range cases {
		loadForTest(t)
		// Setenv persists across iterations: clear every key first.
		for _, k := range []string{"TRUST_PROXY", "QR_TTL_SECONDS", "QR_ROTATIONS", "DB_POOL_MAX_CONNS"} {
			t.Setenv(k, "")
		}
		t.Setenv(tc.key, tc.value)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), tc.key) {
			t.Fatalf("%s=%q: got %v, want boot error naming the variable", tc.key, tc.value, err)
		}
	}
}

func TestLoadCollectionFromEnv(t *testing.T) {
	loadForTest(t)
	t.Setenv("COLLECTION_PLACE", " the front office ")
	t.Setenv("COLLECTION_HOURS", "9:00-17:00")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.CollectionPlace != "the front office" {
		t.Fatalf("CollectionPlace: got %q, want trimmed value", cfg.CollectionPlace)
	}
	if cfg.CollectionHours != "9:00-17:00" {
		t.Fatalf("CollectionHours: got %q, want 9:00-17:00", cfg.CollectionHours)
	}
}

func TestLoadCollectionUnsetIsEmpty(t *testing.T) {
	loadForTest(t)
	t.Setenv("COLLECTION_PLACE", "")
	t.Setenv("COLLECTION_HOURS", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.CollectionPlace != "" || cfg.CollectionHours != "" {
		t.Fatalf("unset collection config must stay empty, got %q/%q", cfg.CollectionPlace, cfg.CollectionHours)
	}
}
