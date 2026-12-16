package main

import (
	"strings"
	"testing"
)

// SEC-004: the seed must refuse outside dev by default, the non-dev path
// must generate (never literal) a must-change secret, and dev env-provided
// passwords stay operator-chosen.

func TestCheckSeedGate(t *testing.T) {
	if err := checkSeedGate(true, false); err != nil {
		t.Fatalf("dev without flag: %v", err)
	}
	if err := checkSeedGate(false, true); err != nil {
		t.Fatalf("prod with flag: %v", err)
	}
	if err := checkSeedGate(false, false); err == nil || !strings.Contains(err.Error(), "-generate-password") {
		t.Fatalf("prod without flag: got %v, want refusal naming -generate-password", err)
	}
	if err := checkSeedGate(false, false); err != nil && strings.Contains(err.Error(), "password") && !strings.Contains(err.Error(), "generate") {
		t.Fatalf("refusal should name the generating act: %v", err)
	}
}

func TestSeedPasswordGeneratesOutsideDevOnlyWithFlag(t *testing.T) {
	if _, _, _, err := seedPassword("SEED_ADMIN_PASSWORD", "", false, false); err == nil {
		t.Fatal("prod seed without flag and without env must refuse")
	}
	pw1, must1, gen1, err := seedPassword("SEED_ADMIN_PASSWORD", "", false, true)
	if err != nil {
		t.Fatalf("prod with flag: %v", err)
	}
	if !must1 || !gen1 {
		t.Fatalf("generated password must be must-change: must=%v gen=%v", must1, gen1)
	}
	if len(pw1) < 40 {
		t.Fatalf("generated password too short for a per-installation secret: %d chars", len(pw1))
	}
	pw2, _, _, err := seedPassword("SEED_ADMIN_PASSWORD", "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	if pw1 == pw2 {
		t.Fatal("two generated passwords collided: generation is not per-installation")
	}
}

func TestSeedPasswordDevEnvIsOperatorChosen(t *testing.T) {
	pw, must, gen, err := seedPassword("SEED_ADMIN_PASSWORD", "operator-chosen-1", true, false)
	if err != nil {
		t.Fatal(err)
	}
	if pw != "operator-chosen-1" || must || gen {
		t.Fatalf("dev env password: pw=%q must=%v gen=%v, want the env value unflagged", pw, must, gen)
	}
	if _, _, _, err := seedPassword("SEED_ADMIN_PASSWORD", "short", true, false); err == nil {
		t.Fatal("short dev env password accepted")
	}
	if _, _, _, err := seedPassword("SEED_ADMIN_PASSWORD", "operator-chosen-1", false, true); err == nil {
		t.Fatal("env password accepted outside dev; the generated path is the only non-dev path")
	}
	pw, must, gen, err = seedPassword("SEED_ADMIN_PASSWORD", "", true, false)
	if err != nil {
		t.Fatal(err)
	}
	if pw == "" || !must || !gen {
		t.Fatalf("dev without env must generate a must-change password: gen=%v must=%v", gen, must)
	}
}
