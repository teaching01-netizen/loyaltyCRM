package config

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Config is parsed once at boot, validated, then read-only.
// A missing or malformed value fails the process immediately, naming the
// variable, rather than surfacing as a mystery on the first request.
type Config struct {
	Env             string
	Addr            string
	DatabaseURL     string `json:"-"`
	QRSecret        []byte `json:"-"`
	CheckInOrigin   string
	QRTTL           time.Duration
	QRRotations     int
	TrustProxy      bool
	StaticDir       string
	ShutdownGrace   time.Duration
	SessionIdleTTL  time.Duration
	SessionMaxTTL   time.Duration
	BangkokLocation *time.Location
	PoolMaxConns    int32
	// CollectionPlace/Hours are the school's pickup words for the student
	// bag (e.g. "the front office", "9:00-17:00"). Empty means unset: the
	// bag then honestly says to ask at the office instead of inventing hours.
	CollectionPlace string
	CollectionHours string
	// Legacy sync (doc 09): credentials for the old Warwick site, read from
	// env only and never serialized (the password carries json:"-"). Empty
	// disables Sync (the API answers 503) while export/upload stay live.
	OldSiteBaseURL  string
	OldSiteUsername string
	OldSitePassword string `json:"-"`
	// DataDir holds server-side job artifacts (sync lakes under
	// migration-lake/<jobId>/). Default ./migration-lake.
	DataDir string
	// Fast harvest (doc 10): bounded-parallel legacy harvest behind one
	// rate limiter, a shared detail/media cache lake, and the full-sync
	// rebuild target. HarvestWorkers=1 + low RPS is the kill-switch back
	// to near-sequential politeness without a deploy.
	HarvestWorkers int
	HarvestRPS     int
	MediaWorkers   int
	CacheTTLHours  int
	MediaBaseURL   string
	// MediaScanCmd is the antivirus scanner command for uploads (SEC-006
	// cycle / V5.4.3): invoked with the temp file path as its final
	// argument, exit 0 = clean, exit 1 = infected. Required outside dev
	// (fail-closed boot), optional in dev where uploads skip scanning.
	MediaScanCmd string
	// FullSyncTargetDatabaseURL is the empty database a full-sync rebuild
	// loads into. Never serialized (json:"-"), never logged: it carries
	// credentials. Empty disables the rebuild (503).
	FullSyncTargetDatabaseURL string `json:"-"`
}

const (
	envDev     = "dev"
	envStaging = "staging"
	envProd    = "prod"
)

// Load reads the environment. APP_ENV must be dev, staging, or prod;
// unset/empty defaults to dev. In dev, a missing QR secret is generated so a
// fresh clone runs; in staging and prod it is required, because a defaulted
// QR secret would let anyone forge check-in tokens. (There is deliberately
// no SESSION_KEY: staff and student sessions are opaque tokens hashed at
// rest in the database, and an unused-but-required secret only teaches
// operators to rotate things that do nothing.)
func Load() (*Config, error) {
	env := getEnv("APP_ENV", envDev)
	switch env {
	case envDev, envStaging, envProd:
	default:
		return nil, fmt.Errorf("config: APP_ENV must be one of dev, staging, prod, got %q", env)
	}

	c := &Config{
		Env:                       env,
		Addr:                      os.Getenv("ADDR"),
		DatabaseURL:               os.Getenv("DATABASE_URL"),
		StaticDir:                 getEnv("STATIC_DIR", ""),
		ShutdownGrace:             15 * time.Second,
		SessionIdleTTL:            12 * time.Hour,
		SessionMaxTTL:             7 * 24 * time.Hour,
		CollectionPlace:           strings.TrimSpace(os.Getenv("COLLECTION_PLACE")),
		CollectionHours:           strings.TrimSpace(os.Getenv("COLLECTION_HOURS")),
		OldSiteBaseURL:            strings.TrimRight(strings.TrimSpace(os.Getenv("OLD_SITE_BASE_URL")), "/"),
		OldSiteUsername:           strings.TrimSpace(os.Getenv("OLD_SITE_USERNAME")),
		OldSitePassword:           os.Getenv("OLD_SITE_PASSWORD"),
		DataDir:                   getEnv("DATA_DIR", "./migration-lake"),
		MediaBaseURL:              strings.TrimRight(getEnv("MIGRATION_MEDIA_BASE_URL", "https://warwick-content.humantix.cloud/Images/"), "/") + "/",
		MediaScanCmd:              strings.TrimSpace(os.Getenv("MEDIA_SCAN_CMD")),
		FullSyncTargetDatabaseURL: strings.TrimSpace(os.Getenv("FULL_SYNC_TARGET_DATABASE_URL")),
	}

	c.CheckInOrigin = strings.TrimRight(strings.TrimSpace(os.Getenv("CHECKIN_PUBLIC_ORIGIN")), "/")
	if c.CheckInOrigin != "" {
		u, err := url.Parse(c.CheckInOrigin)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Scheme != "https" && !(env == "dev" && u.Scheme == "http")) {
			return nil, fmt.Errorf("config: CHECKIN_PUBLIC_ORIGIN must be an HTTPS origin without a path")
		}
		c.CheckInOrigin = u.Scheme + "://" + u.Host
	}
	if c.DatabaseURL == "" {
		return nil, fmt.Errorf("config: DATABASE_URL is required")
	}

	var err error
	if c.Addr == "" {
		port, err := rangedInt("PORT", 8080, 1, 65535)
		if err != nil {
			return nil, err
		}
		c.Addr = fmt.Sprintf(":%d", port)
	}
	if c.TrustProxy, err = getBool("TRUST_PROXY", false); err != nil {
		return nil, err
	}
	if c.QRSecret, err = secret("QR_SECRET", env); err != nil {
		return nil, err
	}

	ttlSeconds, err := getInt("QR_TTL_SECONDS", 60)
	if err != nil {
		return nil, err
	}
	// Ceiling is a security bound, not a tuning range (SEC-009): with
	// current-or-previous rotation acceptance the replay window is
	// ~2xTTL+10s grace, so 120s caps it near four minutes.
	if ttlSeconds < 10 || ttlSeconds > 120 {
		return nil, fmt.Errorf("config: QR_TTL_SECONDS must be between 10 and 120, got %d", ttlSeconds)
	}
	c.QRTTL = time.Duration(ttlSeconds) * time.Second

	poolMax, err := getInt("DB_POOL_MAX_CONNS", 10)
	if err != nil {
		return nil, err
	}
	if poolMax < 1 || poolMax > 200 {
		return nil, fmt.Errorf("config: DB_POOL_MAX_CONNS must be between 1 and 200, got %d", poolMax)
	}
	c.PoolMaxConns = int32(poolMax)

	if c.QRRotations, err = getInt("QR_ROTATIONS", 5); err != nil {
		return nil, err
	}
	if c.QRRotations < 1 || c.QRRotations > 50 {
		return nil, fmt.Errorf("config: QR_ROTATIONS must be between 1 and 50, got %d", c.QRRotations)
	}

	// Fast-harvest knobs (doc 10 §3): strict ints, ranges enforced at boot.
	if c.HarvestWorkers, err = rangedInt("MIGRATION_HARVEST_WORKERS", 4, 1, 64); err != nil {
		return nil, err
	}
	if c.HarvestRPS, err = rangedInt("MIGRATION_HARVEST_RPS", 20, 1, 200); err != nil {
		return nil, err
	}
	if c.MediaWorkers, err = rangedInt("MIGRATION_MEDIA_WORKERS", 24, 1, 64); err != nil {
		return nil, err
	}
	if c.CacheTTLHours, err = rangedInt("MIGRATION_CACHE_TTL_HOURS", 24, 1, 720); err != nil {
		return nil, err
	}

	// SEC-010: legacy bases carry credentials and fetch code, so outside dev
	// they must be HTTPS (mirrors CHECKIN_PUBLIC_ORIGIN strictness). An
	// empty OldSiteBaseURL disables sync and stays allowed.
	for _, base := range []struct{ name, value string }{
		{"OLD_SITE_BASE_URL", c.OldSiteBaseURL},
		{"MIGRATION_MEDIA_BASE_URL", c.MediaBaseURL},
	} {
		if base.value == "" || env == envDev {
			continue
		}
		u, perr := url.Parse(base.value)
		if perr != nil || u.Scheme != "https" || u.Hostname() == "" {
			return nil, fmt.Errorf("config: %s must be an HTTPS URL outside dev, got %q", base.name, base.value)
		}
	}

	// SEC-006/V5.4.3: uploads are scanned before storage. Outside dev the
	// scanner command is required at boot (fail-closed): shipping without
	// one would silently disable the control. Dev may omit it.
	if env != envDev {
		if c.MediaScanCmd == "" {
			return nil, fmt.Errorf("config: MEDIA_SCAN_CMD is required outside dev (antivirus scanner for uploads, e.g. clamdscan); install clamav and set MEDIA_SCAN_CMD=clamdscan")
		}
		parts := strings.Fields(c.MediaScanCmd)
		if len(parts) == 0 {
			return nil, fmt.Errorf("config: MEDIA_SCAN_CMD is empty")
		}
		if _, perr := exec.LookPath(parts[0]); perr != nil {
			return nil, fmt.Errorf("config: MEDIA_SCAN_CMD binary %q not found: %w", parts[0], perr)
		}
	}

	c.BangkokLocation, err = time.LoadLocation("Asia/Bangkok")
	if err != nil {
		return nil, fmt.Errorf("config: Asia/Bangkok is unavailable: %w", err)
	}

	return c, nil
}

// secret reads the QR_SECRET base64 value and requires exactly 32 decoded bytes.
func secret(name, env string) ([]byte, error) {
	raw := os.Getenv(name)
	if raw == "" {
		if env != envDev {
			return nil, fmt.Errorf("config: %s is required outside dev; generate one with: openssl rand -base64 32", name)
		}
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return nil, fmt.Errorf("config: generating a dev %s: %w", name, err)
		}
		return buf, nil
	}

	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("config: %s is not valid base64: %w", name, err)
	}
	if len(decoded) != 32 {
		return nil, fmt.Errorf("config: %s must decode to 32 bytes, got %d", name, len(decoded))
	}
	return decoded, nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// getBool and getInt are strict: a set-but-malformed value is a boot error
// naming the variable, never a silent fallback. (TRUST_PROXY=tru silently
// reading as false, or QR_TTL_SECONDS=abc as 60, hides operator mistakes
// behind plausible defaults.)
func getBool(key string, fallback bool) (bool, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("config: %s must be a boolean, got %q", key, v)
	}
	return parsed, nil
}

func getInt(key string, fallback int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("config: %s must be a whole number, got %q", key, v)
	}
	return parsed, nil
}

// rangedInt reads an int env var with a default and an inclusive range.
func rangedInt(key string, fallback, lo, hi int) (int, error) {
	v, err := getInt(key, fallback)
	if err != nil {
		return 0, err
	}
	if v < lo || v > hi {
		return 0, fmt.Errorf("config: %s must be between %d and %d, got %d", key, lo, hi, v)
	}
	return v, nil
}

// SyncConfigured reports whether legacy sync credentials are complete.
func (c *Config) SyncConfigured() bool {
	return c.OldSiteBaseURL != "" && c.OldSiteUsername != "" && c.OldSitePassword != ""
}

// FullSyncConfigured reports whether a rebuild target database is set.
func (c *Config) FullSyncConfigured() bool {
	return c.FullSyncTargetDatabaseURL != ""
}

// IsDev reports whether dev-only conveniences are allowed.
func (c *Config) IsDev() bool { return c.Env == envDev }
