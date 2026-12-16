package qr

import (
	"encoding/base64"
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

// V9.2.1: a token issued in the future is not yet valid beyond the
// clock-skew grace; inside the grace it still verifies (skew tolerance).
func TestFutureTokenRejected(t *testing.T) {
	g := testGen()
	now := time.Now()
	future := g.Issue(42, 3, now.Add(time.Hour))
	if _, err := g.Verify(future, now); err == nil {
		t.Fatal("future-dated token accepted")
	}
	soon := g.Issue(42, 3, now.Add(5*time.Second))
	if _, err := g.Verify(soon, now); err != nil {
		t.Fatalf("within-grace future token refused: %v", err)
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

// Finding 09: tokens carry the cycle generation. Same session, same
// rotation, same second -- different generation, different token.
func TestTokenGenerationBindsCycle(t *testing.T) {
	g := testGen()
	now := time.Now()

	tokStr := g.IssueWithGeneration(42, 7, 0, now)
	tok, err := g.Verify(tokStr, now)
	if err != nil {
		t.Fatalf("verify generation token: %v", err)
	}
	if tok.Generation != 7 || tok.SessionID != 42 || tok.Rotation != 0 {
		t.Fatalf("decoded token: got %+v, want session 42 generation 7 rotation 0", tok)
	}
	if err := CheckGeneration(tok, 7); err != nil {
		t.Fatalf("current generation refused: %v", err)
	}
	if err := CheckGeneration(tok, 8); err == nil {
		t.Fatal("stale-generation token accepted against the next cycle")
	} else if !strings.Contains(err.Error(), "QR_EXPIRED") {
		t.Fatalf("stale generation error: got %v, want QR_EXPIRED", err)
	}

	nextCycle := g.IssueWithGeneration(42, 8, 0, now)
	if nextCycle == tokStr {
		t.Fatal("same-second tokens from different cycles are byte-identical: stale code revives")
	}

	// The compatibility Issue stamps generation 1, never 0.
	legacy, err := g.Verify(g.Issue(42, 0, now), now)
	if err != nil {
		t.Fatalf("verify Issue token: %v", err)
	}
	if legacy.Generation != DefaultGeneration {
		t.Fatalf("Issue generation: got %d, want %d", legacy.Generation, DefaultGeneration)
	}
	gen0 := Token{Generation: 0}
	if err := CheckGeneration(gen0, DefaultGeneration); err == nil {
		t.Fatal("generation-0 token accepted against generation 1")
	}
}

// A pre-0016 unversioned token (18-byte payload) must be refused by
// Verify even when its HMAC is valid: post-cutover there is no silent
// acceptance of the old format.
func TestUnversionedTokenRejected(t *testing.T) {
	g := testGen()
	now := time.Now()

	payload := make([]byte, 18)
	// session(8)=42, rotation(2)=0, issued(8)=now -- the old layout, signed
	// with the generator's own mac over those 18 bytes.
	payload[7] = 42
	for i := 0; i < 8; i++ {
		payload[10+i] = byte(uint64(now.Unix()) >> uint(56-8*i))
	}
	mac := g.mac(payload)
	encoded := base64.RawURLEncoding.EncodeToString(append(payload, mac...))

	if _, err := g.Verify(encoded, now); err == nil {
		t.Fatal("unversioned (pre-0016) token accepted by Verify")
	} else if !strings.Contains(err.Error(), "INVALID_TOKEN") {
		t.Fatalf("unversioned token error: got %v, want INVALID_TOKEN", err)
	}
}
