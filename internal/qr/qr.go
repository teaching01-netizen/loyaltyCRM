// Package qr issues and verifies the check-in token, and renders it as SVG.
//
// The token is stateless: an HMAC over the session, the cycle generation, the
// rotation index and the issue time. The database records which rotation is
// current and the session's cycle generation (migration 0016), so a token
// from a superseded rotation -- or from a previous cycle, whose generation
// has since incremented -- can be refused even inside its own TTL and even
// when the new cycle reissues the same rotation in the same second.
package qr

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"

	"fmt"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/warwick/checkin/internal/errs"
)

// Token is the payload inside the QR.
type Token struct {
	SessionID int64
	// Generation is the session's persistent QR cycle generation at issue
	// time: 1 for a migrated session's first cycle, incremented on every
	// reopen and restart-with-rotation-reset. 0 is never a live generation.
	Generation int64
	Rotation   int16
	IssuedAt   time.Time
}

// payloadLen is the versioned payload: session(8) + generation(8) +
// rotation(2) + issued-at(8). A pre-0016 token is 18 bytes; its different
// length is the version marker, and Verify refuses it rather than silently
// accepting an unversioned code after cutover.
const payloadLen = 8 + 8 + 2 + 8
const macLen = 16

// DefaultGeneration is the generation Issue stamps for compatibility
// callers: a migrated session's first cycle. Production issuance always
// uses IssueWithGeneration with the session's live generation.
const DefaultGeneration int64 = 1

// Generator issues and verifies tokens with one secret.
type Generator struct {
	secret []byte
	ttl    time.Duration
	// grace lets a scan that started just before a rotation still land.
	grace time.Duration
}

// New builds a generator.
func New(secret []byte, ttl time.Duration) *Generator {
	return &Generator{secret: secret, ttl: ttl, grace: 10 * time.Second}
}

// TTL is how long an issued token is valid.
func (g *Generator) TTL() time.Duration { return g.ttl }

// Issue produces the encoded token for a session at a rotation, stamped
// with DefaultGeneration. Kept for signature compatibility (tests and
// simple callers); the room issues with the session's live generation via
// IssueWithGeneration so a stale-cycle code can never validate again.
func (g *Generator) Issue(sessionID int64, rotation int16, now time.Time) string {
	return g.IssueWithGeneration(sessionID, DefaultGeneration, rotation, now)
}

// IssueWithGeneration produces the encoded token for a session at a cycle
// generation and rotation.
func (g *Generator) IssueWithGeneration(sessionID int64, generation int64, rotation int16, now time.Time) string {
	payload := make([]byte, payloadLen)
	binary.BigEndian.PutUint64(payload[0:8], uint64(sessionID))
	binary.BigEndian.PutUint64(payload[8:16], uint64(generation))
	binary.BigEndian.PutUint16(payload[16:18], uint16(rotation))
	binary.BigEndian.PutUint64(payload[18:26], uint64(now.Unix()))

	mac := g.mac(payload)
	return base64.RawURLEncoding.EncodeToString(append(payload, mac...))
}

// Verify decodes and checks a token. It returns errs.QRExpired for a token past
// its window and errs.InvalidToken for anything malformed or forged.
func (g *Generator) Verify(encoded string, now time.Time) (Token, error) {
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(raw) != payloadLen+macLen {
		return Token{}, errs.InvalidToken()
	}

	payload, mac := raw[:payloadLen], raw[payloadLen:]
	if !hmac.Equal(mac, g.mac(payload)) {
		return Token{}, errs.InvalidToken()
	}

	tok := Token{
		SessionID:  int64(binary.BigEndian.Uint64(payload[0:8])),
		Generation: int64(binary.BigEndian.Uint64(payload[8:16])),
		Rotation:   int16(binary.BigEndian.Uint16(payload[16:18])),
		IssuedAt:   time.Unix(int64(binary.BigEndian.Uint64(payload[18:26])), 0),
	}

	if now.After(tok.IssuedAt.Add(g.ttl + g.grace)) {
		return Token{}, errs.QRExpired()
	}
	// V9.2.1: a token claiming issuance beyond a small clock-skew grace is
	// not yet valid — only the issuer can mint, so this bounds forged or
	// clock-skewed tokens to the grace window rather than the future.
	if tok.IssuedAt.After(now.Add(g.grace)) {
		return Token{}, errs.InvalidToken()
	}
	return tok, nil
}

// CheckRotation reports whether a token's rotation is still the current one, or
// the one immediately before it. A token two rotations stale is refused even if
// its TTL has not run out, which closes the window where a photographed code
// from two rotations ago still works.
// CheckGeneration reports whether a token was issued in the session's
// current cycle. A token from a previous cycle (or generation 0, which no
// migrated session ever issues) is refused as expired: its cycle ended,
// however fresh its TTL and rotation look.
func CheckGeneration(tok Token, current int64) error {
	if tok.Generation == current && tok.Generation >= 1 {
		return nil
	}
	return errs.QRExpired()
}

// CheckRotation accepts the current or previous rotation. DECIDED
// (SEC-009, owner risk acceptance recorded in PRODUCT.md): the previous-
// rotation grace exists for the scan-start race at classroom rotation
// boundaries — removing it would fail roughly every boundary scan and
// cost a re-scan in every class, every day, to shrink a bounded,
// single-award, rate-limited window further. The compensating bounds are
// the token TTL+grace in Verify, the config ceiling on TTL (120s), the
// locked recheck in RecordScan, and idempotent awarding.
func CheckRotation(tok Token, current int16) error {
	if tok.Rotation == current || tok.Rotation == current-1 {
		return nil
	}
	return errs.QRExpired()
}

func (g *Generator) mac(payload []byte) []byte {
	m := hmac.New(sha256.New, g.secret)
	m.Write(payload)
	sum := m.Sum(nil)
	return sum[:16]
}

// RenderSVG draws the token as a QR code at the given pixel size.
//
// The code is pure black on pure white with a four module quiet zone, square
// modules and no rounding, tint, logo or gradient. The design forbids all of
// those and so does every scanner.
func RenderSVG(content string, size int) (string, error) {
	code, err := qrcode.New(content, qrcode.Medium)
	if err != nil {
		return "", fmt.Errorf("qr: encoding: %w", err)
	}

	grid := code.Bitmap()
	modules := len(grid)
	const quiet = 4
	total := modules + quiet*2

	var b strings.Builder
	b.Grow(modules * 24)
	fmt.Fprintf(&b,
		`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" aria-label="Check-in QR code">`,
		size, size, total, total)
	b.WriteString(`<rect width="100%" height="100%" fill="#ffffff"/><g fill="#000000">`)

	// Coalesce horizontal runs into one rect: fewer nodes, smaller SVG, and
	// no antialiasing seams between adjacent modules.
	for y := 0; y < modules; y++ {
		for x := 0; x < modules; x++ {
			if !grid[y][x] {
				continue
			}
			start := x
			for x+1 < modules && grid[y][x+1] {
				x++
			}
			fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="1"/>`,
				start+quiet, y+quiet, x-start+1)
		}
	}

	b.WriteString(`</g></svg>`)
	return b.String(), nil
}
