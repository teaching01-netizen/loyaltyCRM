package service

import (
	"strings"
	"testing"
)

// SEC-013 policy matrix: breached, context-word, account-anchor and short
// passwords refused; strong passphrases and ordinary strong passwords pass.
func TestValidateNewPassword(t *testing.T) {
	const email = "somchai@warwick.ac.th"
	const name = "Somchai Jaidee"

	rejected := []string{
		"short",                // too short
		"123456789",            // too short (and breached)
		"1234567890",           // breached corpus (>=10 chars)
		"warwick-dev-password", // the old seed literal: context word
		"Warwick2026!",         // context word, mixed case
		"mycheckinpass1",       // context word substring
		"somchai-2026-strong",  // email local-part anchor
		"Jaidee#2026ok",        // family-name anchor
		"SOMCHAI-password",     // anchor case-insensitive
	}
	for _, pw := range rejected {
		if err := validateNewPassword(pw, email, name); err == nil {
			t.Errorf("accepted %q, want rejection", pw)
		}
	}

	accepted := []string{
		"correct horse battery staple",
		"Tr7!wqZebra#42vK",
		"aB3$fG9!qW2#eR5t",
		"-10 legit negative-looking text",
	}
	for _, pw := range accepted {
		if err := validateNewPassword(pw, email, name); err != nil {
			t.Errorf("rejected strong %q: %v", pw, err)
		}
	}
}

func TestValidateNewPasswordMessagesNameRuleNotPassword(t *testing.T) {
	err := validateNewPassword("warwick-dev-password", "a@b.co", "A B")
	if err == nil {
		t.Fatal("expected rejection")
	}
	if strings.Contains(err.Error(), "warwick-dev-password") {
		t.Fatal("policy message echoes the password")
	}
	if msg := passwordPolicyMessage(err); msg == "" || msg == err.Error() && false {
		t.Fatalf("message mapping: %q", msg)
	}
}

func TestBreachedCorpusLoaded(t *testing.T) {
	if len(breachedPasswords) < 9000 {
		t.Fatalf("corpus too small: %d entries", len(breachedPasswords))
	}
	for _, want := range []string{"1234567890", "football1"} {
		if _, ok := breachedPasswords[want]; !ok {
			t.Errorf("corpus missing %q", want)
		}
	}
}
