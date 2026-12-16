package service

import (
	"crypto/rand"
	_ "embed"
	"strings"
)

// Staff password policy (SEC-013), enforced server-side at every point a
// password is set: self-service change, administrator create, and
// administrator reset all call validateNewPassword. Screening is fully
// local: the breached corpus is vendored in passwords_breached.txt
// (embedded below) and no password ever leaves the process or is logged.
//
//go:embed passwords_breached.txt
var breachedCorpus string

var breachedPasswords map[string]struct{}

func init() {
	breachedPasswords = make(map[string]struct{}, 10000)
	for _, line := range strings.Split(breachedCorpus, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		breachedPasswords[strings.ToLower(line)] = struct{}{}
	}
}

// contextWords are school/brand-derived tokens a staff password must never
// contain (case-insensitive substring). The system's own public name is the
// obvious guessing anchor: the old seed literal passed the length rule and
// is the canonical example this list exists to refuse.
var contextWords = []string{"warwick", "check-in", "checkin"}

// passwordPolicyError is the caller-facing message; each set-point wraps it
// in its own form field. Messages name the rule, never the password.
func validateNewPassword(password, email, fullName string) error {
	if len(password) < 10 {
		return errPasswordPolicy("Use at least 10 characters.")
	}
	lower := strings.ToLower(password)
	if _, breached := breachedPasswords[lower]; breached {
		return errPasswordPolicy("That password appears in known breaches. Choose a different one.")
	}
	for _, word := range contextWords {
		if strings.Contains(lower, word) {
			return errPasswordPolicy("That password contains part of the school or system name. Choose a different one.")
		}
	}
	// The account's own identifiers are guessing anchors too: the email
	// local part and any name token of four or more letters.
	anchors := map[string]struct{}{}
	if local, _, found := strings.Cut(email, "@"); found && len(local) >= 4 {
		anchors[strings.ToLower(local)] = struct{}{}
	}
	for _, token := range strings.FieldsFunc(strings.ToLower(fullName), func(r rune) bool {
		return r < 'a' || r > 'z'
	}) {
		if len(token) >= 4 {
			anchors[token] = struct{}{}
		}
	}
	for anchor := range anchors {
		if strings.Contains(lower, anchor) {
			return errPasswordPolicy("That password contains part of the account name or email. Choose a different one.")
		}
	}
	return nil
}

type passwordPolicyError string

func (e passwordPolicyError) Error() string { return string(e) }

func errPasswordPolicy(msg string) error { return passwordPolicyError(msg) }

// passwordPolicyMessage extracts the policy message for FieldValidation.
func passwordPolicyMessage(err error) string {
	if pe, ok := err.(passwordPolicyError); ok {
		return string(pe)
	}
	return "That password is not strong enough. Choose a different one."
}

// GenerateTempPassword mints a temporary staff password at 144 bits of
// entropy (SEC-011): 24 characters from a 64-symbol alphabet drawn with
// crypto/rand and masked (& 63), which is unbiased because 64 divides 256
// — no modulo skew, no rejection loop. Shared by cmd/load and the legacy
// full-sync rebuild so every temp-credential path has one construction.
func GenerateTempPassword() (string, error) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789!#"
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	for i, v := range buf {
		buf[i] = alphabet[v&63]
	}
	return string(buf), nil
}
