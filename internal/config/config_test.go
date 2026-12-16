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
	// Scanner is required outside dev (SEC-006/V5.4.3); `true` exits 0.
	t.Setenv("MEDIA_SCAN_CMD", "true")
}

func TestListenAddress(t *testing.T) {
	loadForTest(t)
	for _, tc := range []struct{ addr, port, want string }{
		{"", "", ":8080"},
		{"", "19437", ":19437"},
		{"localhost:1234", "19437", "localhost:1234"},
	} {
		t.Setenv("ADDR", tc.addr)
		t.Setenv("PORT", tc.port)
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Addr != tc.want {
			t.Errorf("got %q, want %q", cfg.Addr, tc.want)
		}
	}
	t.Setenv("ADDR", "")
	for _, port := range []string{"0", "-1", "65536", ":8080"} {
		t.Setenv("PORT", port)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "PORT") {
			t.Errorf("PORT=%q: %v", port, err)
		}
	}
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

// SEC-009: the TTL ceiling is a security bound (replay window ~2xTTL).
func TestLoadRejectsExcessiveQRTTL(t *testing.T) {
	loadForTest(t)
	t.Setenv("QR_TTL_SECONDS", "121")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "QR_TTL_SECONDS") {
		t.Fatalf("QR_TTL_SECONDS=121: got %v, want boot error", err)
	}
	t.Setenv("QR_TTL_SECONDS", "120")
	if _, err := Load(); err != nil {
		t.Fatalf("QR_TTL_SECONDS=120 (the ceiling): %v", err)
	}
}

// SEC-010: legacy bases must be HTTPS outside dev.
func TestLoadRejectsHTTPLegacyBasesInProd(t *testing.T) {
	loadForTest(t)
	t.Setenv("OLD_SITE_BASE_URL", "http://warwick.example.org")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "OLD_SITE_BASE_URL") {
		t.Fatalf("prod http OLD_SITE_BASE_URL: got %v, want boot error", err)
	}
	t.Setenv("OLD_SITE_BASE_URL", "https://warwick.example.org")
	t.Setenv("MIGRATION_MEDIA_BASE_URL", "http://cdn.example.org/Images/")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "MIGRATION_MEDIA_BASE_URL") {
		t.Fatalf("prod http MIGRATION_MEDIA_BASE_URL: got %v, want boot error", err)
	}
	t.Setenv("APP_ENV", "dev")
	t.Setenv("MIGRATION_MEDIA_BASE_URL", "http://cdn.example.org/Images/")
	if _, err := Load(); err != nil {
		t.Fatalf("dev http bases must load: %v", err)
	}
}

// SEC-006/V5.4.3: prod boot fails without a scanner command, passes with one.
func TestLoadRequiresMediaScannerInProd(t *testing.T) {
	loadForTest(t)
	t.Setenv("MEDIA_SCAN_CMD", "")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "MEDIA_SCAN_CMD") {
		t.Fatalf("prod without MEDIA_SCAN_CMD: got %v, want boot error", err)
	}
	t.Setenv("MEDIA_SCAN_CMD", "definitely-not-a-real-scanner-binary-xyz")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "MEDIA_SCAN_CMD") {
		t.Fatalf("prod with missing scanner binary: got %v, want boot error", err)
	}
	t.Setenv("APP_ENV", "dev")
	t.Setenv("MEDIA_SCAN_CMD", "")
	if _, err := Load(); err != nil {
		t.Fatalf("dev without scanner must load: %v", err)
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

func TestCheckInPublicOrigin(t *testing.T) {
	loadForTest(t)
	for _, bad := range []string{"http://students.example.org", "https://example.org/path", "https://example.org?query", "https://user@example.org"} {
		t.Setenv("CHECKIN_PUBLIC_ORIGIN", bad)
		if _, err := Load(); err == nil {
			t.Errorf("accepted invalid origin %q", bad)
		}
	}
	t.Setenv("CHECKIN_PUBLIC_ORIGIN", "https://students.example.org/")
	cfg, err := Load()
	if err != nil || cfg.CheckInOrigin != "https://students.example.org" {
		t.Fatalf("public origin: %v", err)
	}
}
