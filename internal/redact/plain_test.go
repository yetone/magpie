package redact

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"math/rand/v2"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/testenv"
)

// plainPieces are what a random string of the tests below is made of:
// every kind of byte a JSON string treats its own way, and the ones just
// beside them.
var plainPieces = []string{"a", "z", " ", "!", "#", "[", "]", "~", "\x7f", "\"", "\\", "\n", "\t", "\r", "\b", "\f", "\x00", "\x01", "\x1f",
	"\x80", "\xff", "\xc3", "é", "中", "〇", "\u2028", "\u2029", "\u2027", "😀", "plain text ", "0123456789abcdef"}

func randomText(r *rand.Rand) string {
	var b strings.Builder
	for range r.IntN(12) {
		if r.IntN(2) == 0 {
			b.WriteString(strings.Repeat("x", r.IntN(20)))
		}
		b.WriteString(plainPieces[r.IntN(len(plainPieces))])
	}
	return b.String()
}

// plainTo stops where a byte by byte look stops, wherever it starts.
func TestPlainTo(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	check := func(s []byte) {
		for i := 0; i <= len(s); i++ {
			want := i
			for want < len(s) && s[want] >= ' ' && s[want] != '"' && s[want] != '\\' && s[want] < utf8.RuneSelf {
				want++
			}
			if got := plainTo(s, i); got != want {
				t.Fatalf("%q from %d stops at %d, want %d", s, i, got, want)
			}
		}
	}
	for c := range 256 {
		for at := range 17 {
			s := bytes.Repeat([]byte{'x'}, 17)
			s[at] = byte(c)
			check(s)
		}
	}
	for range 4000 {
		check([]byte(randomText(r)))
	}
}

// What a string is written as is as long as jsonEscapedLen says, and reads
// back as it was.
func TestEscapedAsLongAsSaid(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 20000 {
		s := randomText(r)
		var b bytes.Buffer
		b.WriteByte('"')
		writeJSONEscaped(&b, s)
		b.WriteByte('"')
		if got := jsonEscapedLen(s); got != b.Len()-2 {
			t.Fatalf("%q is said to be %d long, is %d: %s", s, got, b.Len()-2, b.Bytes())
		}
		back, ok := unquoteJSONString(b.Bytes())
		// a byte that is no UTF-8 is written as U+FFFD, one for each
		want := string([]rune(s))
		if !ok || back != want {
			t.Fatalf("%q read back as %q (%v), want %q", s, back, ok, want)
		}
	}
}

func TestHasHan(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for range 20000 {
		s := randomText(r)
		want := false
		for _, c := range s {
			want = want || c >= 0x3400 && unicode.Is(unicode.Han, c)
		}
		if got := hasHan(s); got != want {
			t.Fatalf("%q: %v, want %v", s, got, want)
		}
	}
}

// A placeholder's name is the first eight letters of its value's HMAC, as
// every version before named it: a conversation goes on under the names
// its vendor has seen.
func TestTagNames(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	for i := range 2000 {
		kind, v := []string{"EMAIL", "PHONE", "SECRET", ""}[i%4], randomText(r)
		if i%50 == 0 {
			v = strings.Repeat(v+"y", 200)
		}
		h := hmac.New(sha256.New, key())
		h.Write([]byte(kind + "\x00" + v))
		want := "{{" + kind + "_" + strings.ToLower(b32.EncodeToString(h.Sum(nil))[:8]) + "}}"
		if got := tag(kind, v); got != want {
			t.Fatalf("%s %q is named %s, want %s", kind, v, got, want)
		}
	}
	if raceOn {
		return
	}
	// the name itself, and no more
	if n := testenv.AllocsPerRun(200, func() { tag("EMAIL", "someone@example.com") }); n > 1 {
		t.Errorf("naming a value makes %v allocations, want 1", n)
	}
}
