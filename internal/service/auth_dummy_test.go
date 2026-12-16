package service

import "testing"

// SignIn burns a password verification when the account does not exist so
// the response time does not reveal whether the email is real. That only
// works if dummyHash parses and argon2id actually runs: a malformed literal
// returns a decode error in microseconds, restoring the timing oracle (and
// logging "dummy password verify" on every unknown-account attempt).
func TestDummyHashVerifiesWithoutError(t *testing.T) {
	ok, err := verifyPassword("anything-at-all", dummyHash)
	if err != nil {
		t.Fatalf("dummyHash must parse and run the KDF: %v", err)
	}
	if ok {
		t.Fatal("dummyHash must never verify a password")
	}
}
