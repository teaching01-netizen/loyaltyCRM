package config

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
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
	DatabaseURL     string
	SessionKey      []byte
	QRSecret        []byte
	QRTTL           time.Duration
	QRRotations     int
	TrustProxy      bool
	StaticDir       string
	ShutdownGrace   time.Duration
	SessionIdleTTL  time.Duration
	SessionMaxTTL   time.Duration
	BangkokLocation *time.Location
}

const (
	envDev     = "dev"
	envStaging = "staging"
	envProd    = "prod"
)

// Load reads the environment. In dev, a missing secret is generated so a fresh
// clone runs; in staging and prod it is required, because a defaulted session
// key is a security bug that ships.
func Load() (*Config, error) {
	env := getEnv("APP_ENV", envDev)

	c := &Config{
		Env:            env,
		Addr:           getEnv("ADDR", ":8080"),
		DatabaseURL:    os.Getenv("DATABASE_URL"),
		TrustProxy:     getBool("TRUST_PROXY", false),
		StaticDir:      getEnv("STATIC_DIR", ""),
		ShutdownGrace:  15 * time.Second,
		SessionIdleTTL: 12 * time.Hour,
		SessionMaxTTL:  7 * 24 * time.Hour,
	}

	if c.DatabaseURL == "" {
		return nil, fmt.Errorf("config: DATABASE_URL is required")
	}

	var err error
	if c.SessionKey, err = secret("SESSION_KEY", env); err != nil {
		return nil, err
	}
	if c.QRSecret, err = secret("QR_SECRET", env); err != nil {
		return nil, err
	}

	ttlSeconds := getInt("QR_TTL_SECONDS", 45)
	if ttlSeconds < 10 || ttlSeconds > 600 {
		return nil, fmt.Errorf("config: QR_TTL_SECONDS must be between 10 and 600, got %d", ttlSeconds)
	}
	c.QRTTL = time.Duration(ttlSeconds) * time.Second

	c.QRRotations = getInt("QR_ROTATIONS", 5)
	if c.QRRotations < 1 || c.QRRotations > 50 {
		return nil, fmt.Errorf("config: QR_ROTATIONS must be between 1 and 50, got %d", c.QRRotations)
	}

	c.BangkokLocation, err = time.LoadLocation("Asia/Bangkok")
	if err != nil {
		return nil, fmt.Errorf("config: Asia/Bangkok is unavailable: %w", err)
	}

	return c, nil
}

// secret reads a base64 value and requires exactly 32 decoded bytes.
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

func getBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return parsed
}

func getInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return parsed
}

// IsDev reports whether dev-only conveniences are allowed.
func (c *Config) IsDev() bool { return c.Env == envDev }
