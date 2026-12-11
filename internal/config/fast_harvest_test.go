package config

import (
	"strings"
	"testing"
)

func TestLoadFastHarvestDefaultsAndRanges(t *testing.T) {
	loadForTest(t)
	for _, k := range []string{"MIGRATION_HARVEST_WORKERS", "MIGRATION_HARVEST_RPS", "MIGRATION_MEDIA_WORKERS", "MIGRATION_CACHE_TTL_HOURS", "MIGRATION_MEDIA_BASE_URL", "FULL_SYNC_TARGET_DATABASE_URL"} {
		t.Setenv(k, "")
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.HarvestWorkers != 4 || cfg.HarvestRPS != 20 || cfg.MediaWorkers != 24 || cfg.CacheTTLHours != 24 {
		t.Fatalf("defaults = workers %d rps %d media %d ttl %d, want 4/20/24/24 (spike-confirmed)", cfg.HarvestWorkers, cfg.HarvestRPS, cfg.MediaWorkers, cfg.CacheTTLHours)
	}
	if cfg.MediaBaseURL != "https://warwick-content.humantix.cloud/Images/" {
		t.Fatalf("MediaBaseURL = %q", cfg.MediaBaseURL)
	}
	if cfg.FullSyncConfigured() {
		t.Fatal("FullSyncConfigured() = true with unset target, want false")
	}

	loadForTest(t)
	t.Setenv("MIGRATION_HARVEST_WORKERS", "0")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "MIGRATION_HARVEST_WORKERS") {
		t.Fatalf("workers=0: got %v, want range error", err)
	}
	loadForTest(t)
	t.Setenv("MIGRATION_HARVEST_WORKERS", "")
	t.Setenv("MIGRATION_HARVEST_RPS", "")
	t.Setenv("MIGRATION_MEDIA_WORKERS", "")
	t.Setenv("MIGRATION_CACHE_TTL_HOURS", "9999")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "MIGRATION_CACHE_TTL_HOURS") {
		t.Fatalf("ttl=9999: got %v, want range error", err)
	}
	loadForTest(t)
	t.Setenv("MIGRATION_CACHE_TTL_HOURS", "")
	t.Setenv("FULL_SYNC_TARGET_DATABASE_URL", "postgres://localhost:5432/rebuild?sslmode=disable")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.FullSyncConfigured() {
		t.Fatal("FullSyncConfigured() = false with target set, want true")
	}
}
