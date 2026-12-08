package qr

import (
	"strings"
	"testing"
	"time"
)

func testGen() *Generator {
	return New([]byte("0123456789abcdef0123456789abcdef"), 45*time.Second)
}

func TestIssueAndVerify(t *testing.T) {
	g := testGen()
	now := time.Now()

	token := g.Issue(42, 3, now)
	tok, err := g.Verify(token, now.Add(10*time.Second))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if tok.SessionID != 42 {
		t.Fatalf("session = %d", tok.SessionID)
	}
	if tok.Rotation != 3 {
		t.Fatalf("rotation = %d", tok.Rotation)
	}
}

func TestExpiredToken(t *testing.T) {
	g := testGen()
	now := time.Now()
	token := g.Issue(42, 0, now)

	// Past the TTL plus the 10 second grace.
	_, err := g.Verify(token, now.Add(56*time.Second))
	if err == nil {
		t.Fatal("expected an expiry error")
	}
	if !strings.Contains(err.Error(), "QR_EXPIRED") {
		t.Fatalf("wrong error: %v", err)
	}
}

func TestGraceWindow(t *testing.T) {
	g := testGen()
	now := time.Now()
	token := g.Issue(42, 0, now)

	// A scan that started just before rotation still lands.
	if _, err := g.Verify(token, now.Add(50*time.Second)); err != nil {
		t.Fatalf("within grace: %v", err)
	}
}

func TestForgedTokenRejected(t *testing.T) {
	g := testGen()
	now := time.Now()
	token := g.Issue(42, 0, now)

	// Flip one character in the middle of the payload.
	mutated := []byte(token)
	mutated[len(mutated)/2] ^= 0x01

	if _, err := g.Verify(string(mutated), now); err == nil {
		t.Fatal("a mutated token must be refused")
	}
}

func TestWrongSecretRejected(t *testing.T) {
	a := testGen()
	other := New([]byte("ffffffffffffffffffffffffffffffff"), 45*time.Second)
	now := time.Now()

	token := a.Issue(42, 0, now)
	if _, err := other.Verify(token, now); err == nil {
		t.Fatal("a token from another secret must be refused")
	}
}

func TestMalformedToken(t *testing.T) {
	g := testGen()
	for _, bad := range []string{"", "abc", "!!!!", strings.Repeat("A", 200)} {
		if _, err := g.Verify(bad, time.Now()); err == nil {
			t.Fatalf("%q should be refused", bad)
		}
	}
}

func TestCheckRotation(t *testing.T) {
	if err := CheckRotation(Token{Rotation: 3}, 3); err != nil {
		t.Fatalf("current rotation refused: %v", err)
	}
	if err := CheckRotation(Token{Rotation: 2}, 3); err != nil {
		t.Fatalf("one rotation stale refused: %v", err)
	}
	if err := CheckRotation(Token{Rotation: 1}, 3); err == nil {
		t.Fatal("two rotations stale must be refused")
	}
}

func TestRenderSVG(t *testing.T) {
	svg, err := RenderSVG("https://example.test/checkin/abc123", 480)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.HasPrefix(svg, "<svg") {
		t.Fatal("output is not an svg")
	}
	if !strings.Contains(svg, `width="480"`) {
		t.Fatal("size not applied")
	}
	// The design forbids these and scanners agree.
	for _, banned := range []string{"rx=", "ry=", "gradient", "circle", "<image"} {
		if strings.Contains(svg, banned) {
			t.Fatalf("svg contains %q, which the design forbids", banned)
		}
	}
	// A quiet zone must exist: the viewBox is wider than the module count.
	if !strings.Contains(svg, `fill="#ffffff"`) {
		t.Fatal("no white background, so no quiet zone")
	}
}

func TestRenderSVGIsDeterministic(t *testing.T) {
	a, err := RenderSVG("same content", 320)
	if err != nil {
		t.Fatal(err)
	}
	b, err := RenderSVG("same content", 320)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatal("the same content must render byte-identically, so it can be cached")
	}
}
