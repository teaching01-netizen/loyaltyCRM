// Package qr issues and verifies the check-in token, and renders it as SVG.
//
// The token is stateless: an HMAC over the session, the rotation index and the
// issue time. The database only records which rotation is current, so a token
// from a superseded rotation can be refused even inside its own TTL.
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
	Rotation  int16
	IssuedAt  time.Time
}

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

// Issue produces the encoded token for a session at a rotation.
func (g *Generator) Issue(sessionID int64, rotation int16, now time.Time) string {
	payload := make([]byte, 8+2+8)
	binary.BigEndian.PutUint64(payload[0:8], uint64(sessionID))
	binary.BigEndian.PutUint16(payload[8:10], uint16(rotation))
	binary.BigEndian.PutUint64(payload[10:18], uint64(now.Unix()))

	mac := g.mac(payload)
	return base64.RawURLEncoding.EncodeToString(append(payload, mac...))
}

// Verify decodes and checks a token. It returns errs.QRExpired for a token past
// its window and errs.InvalidToken for anything malformed or forged.
func (g *Generator) Verify(encoded string, now time.Time) (Token, error) {
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(raw) != 18+16 {
		return Token{}, errs.InvalidToken()
	}

	payload, mac := raw[:18], raw[18:]
	if !hmac.Equal(mac, g.mac(payload)) {
		return Token{}, errs.InvalidToken()
	}

	tok := Token{
		SessionID: int64(binary.BigEndian.Uint64(payload[0:8])),
		Rotation:  int16(binary.BigEndian.Uint16(payload[8:10])),
		IssuedAt:  time.Unix(int64(binary.BigEndian.Uint64(payload[10:18])), 0),
	}

	if now.After(tok.IssuedAt.Add(g.ttl + g.grace)) {
		return Token{}, errs.QRExpired()
	}
	return tok, nil
}

// CheckRotation reports whether a token's rotation is still the current one, or
// the one immediately before it. A token two rotations stale is refused even if
// its TTL has not run out, which closes the window where a photographed code
// from two rotations ago still works.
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
