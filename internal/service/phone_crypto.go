package service

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
)

// PhoneCrypto is the student-phone at-rest scheme (SEC-002): verification
// by recomputation against an HMAC-SHA256 keyed hash (pepper derived from
// the deployment secret with domain separation, a sibling
// key-derivation idiom), plus an AES-GCM encrypted copy so administrator surfaces and
// migration bundle exports can still recover the number for PermStudent
// consumers. A database dump alone yields neither usable credentials
// (hash is keyed) nor readable phone numbers (ciphertext).
type PhoneCrypto struct {
	pepper []byte
	encKey []byte
}

func phoneKeyFromSecret(secret []byte, label string) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(label))
	return h.Sum(nil)
}

// NewPhoneCrypto derives both keys from the deployment secret (QR_SECRET).
func NewPhoneCrypto(deploymentSecret []byte) *PhoneCrypto {
	return &PhoneCrypto{
		pepper: phoneKeyFromSecret(deploymentSecret, "checkin-phone-hash-v1"),
		encKey: phoneKeyFromSecret(deploymentSecret, "checkin-phone-enc-v1"),
	}
}

// TestPhoneCrypto is the fixed-key instance for tests and fixtures ONLY.
// Its secret is public knowledge by design (it is in this source tree);
// never wire it into a deployed process.
func TestPhoneCrypto() *PhoneCrypto {
	return NewPhoneCrypto([]byte("checkin-test-phone-secret-0123456789"))
}

// Hash returns the keyed hash of a digit-only phone number.
func (c *PhoneCrypto) Hash(digits string) string {
	mac := hmac.New(sha256.New, c.pepper)
	mac.Write([]byte(digits))
	return hex.EncodeToString(mac.Sum(nil))
}

// Matches reports whether digits hash to the stored value, in constant time.
func (c *PhoneCrypto) Matches(digits, storedHash string) bool {
	if digits == "" || storedHash == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Hash(digits)), []byte(storedHash)) == 1
}

// Encrypt stores a digit-only phone number reversibly (admin display and
// bundle export recovery). Empty stays empty.
func (c *PhoneCrypto) Encrypt(digits string) (string, error) {
	if digits == "" {
		return "", nil
	}
	block, err := aes.NewCipher(c.encKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nil, nonce, []byte(digits), nil)
	return base64.RawStdEncoding.EncodeToString(append(nonce, ct...)), nil
}

// Decrypt recovers a phone number from Encrypt output. Empty stays empty;
// undecryptable input (a legacy or fixture value) returns an error.
func (c *PhoneCrypto) Decrypt(enc string) (string, error) {
	if enc == "" {
		return "", nil
	}
	block, err := aes.NewCipher(c.encKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	raw, err := base64.RawStdEncoding.DecodeString(enc)
	if err != nil || len(raw) < gcm.NonceSize() {
		return "", errors.New("phone crypto: stored value undecryptable")
	}
	pt, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return "", err
	}
	return string(pt), nil
}

// Mask renders the admin display form: bullet prefix plus last four digits.
// Undecryptable or empty values mask to empty (never a partial leak).
func (c *PhoneCrypto) Mask(enc string) string {
	if c == nil || enc == "" {
		return ""
	}
	digits, err := c.Decrypt(enc)
	if err != nil || len(digits) < 4 {
		return ""
	}
	return "\u2022\u2022\u2022\u2022\u2022\u2022" + digits[len(digits)-4:]
}
