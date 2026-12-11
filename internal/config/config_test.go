package config

import (
	"encoding/base64"
	"encoding/json"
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

func TestLoadRejectsInvalidAppEnv(t *testing.T) {
	for _, value := range []string{"production", "test", "PROD", "local"} {
		loadForTest(t)
		t.Setenv("APP_ENV", value)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "APP_ENV") {
			t.Fatalf("APP_ENV=%q: got %v, want boot error naming APP_ENV", value, err)
		}
	}
}

func TestLoadAppEnvAcceptedAndUnsetDefaultsDev(t *testing.T) {
	for _, value := range []string{"dev", "staging", "prod"} {
		loadForTest(t)
		t.Setenv("APP_ENV", value)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("APP_ENV=%q: load: %v", value, err)
		}
		if cfg.Env != value {
			t.Fatalf("APP_ENV=%q: Env = %q, want %q", value, cfg.Env, value)
		}
		if cfg.IsDev() != (value == "dev") {
			t.Fatalf("APP_ENV=%q: IsDev() = %v, want %v", value, cfg.IsDev(), value == "dev")
		}
	}
	loadForTest(t)
	t.Setenv("APP_ENV", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("unset APP_ENV: load: %v", err)
	}
	if cfg.Env != "dev" || !cfg.IsDev() {
		t.Fatalf("unset APP_ENV: Env = %q IsDev() = %v, want dev/true", cfg.Env, cfg.IsDev())
	}
}

func TestLoadSecretsNotMarshaled(t *testing.T) {
	loadForTest(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	out, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	s := string(out)
	if strings.Contains(s, "DatabaseURL") || strings.Contains(s, "QRSecret") {
		t.Fatalf("marshaled config leaks secret field names: %s", s)
	}
	if cfg.DatabaseURL != "" && strings.Contains(s, cfg.DatabaseURL) {
		t.Fatalf("marshaled config leaks DatabaseURL value: %s", s)
	}
	if secretB64 := base64.StdEncoding.EncodeToString(cfg.QRSecret); strings.Contains(s, secretB64) {
		t.Fatalf("marshaled config leaks QRSecret value: %s", s)
	}
}
