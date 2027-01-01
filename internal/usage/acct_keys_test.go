package usage

import (
	"strings"
	"testing"
	"unsafe"

	"github.com/yetone/magpie/internal/testenv"
)

// acctKeys gives the key the concatenation gave, call after call, as
// accounts change and come back.
func TestAcctKeysAsConcat(t *testing.T) {
	var k acctKeys
	seq := [][2]string{
		{"antigravity", "A@x.com"}, {"antigravity", "A@x.com"}, {"antigravity", "b@x.com"},
		{"codex", "b@x.com"}, {"codex", ""}, {"", ""}, {"", "x"}, {"antigravity", "A@x.com"},
		{"antigravity", "a@x.com"}, {"codex", ""},
	}
	for _, p := range seq {
		if got, want := k.of(p[0], p[1]), p[0]+"\x00"+strings.ToLower(p[1]); got != want {
			t.Fatalf("of(%q, %q) = %q, want %q", p[0], p[1], got, want)
		}
	}
	if !raceOn {
		if n := testenv.AllocsPerRun(100, func() {
			k.of("antigravity", "A@x.com")
			k.of("antigravity", "b@x.com")
			k.of("codex", "")
		}); n != 0 {
			t.Fatalf("accounts asked before allocated %v times, want 0", n)
		}
	}
}

// A lent row's strings are the decode buffer's, which the next chunk
// is decoded over: a key kept from one mustn't change with the buffer.
func TestAcctKeysOwnTheirCopies(t *testing.T) {
	var k acctKeys
	buf := []byte("codexalice")
	lent := func(i, j int) string { return unsafe.String(&buf[i], j-i) }
	if got := k.of(lent(0, 5), lent(5, 10)); got != "codex\x00alice" {
		t.Fatalf("first = %q", got)
	}
	copy(buf, "grok_bobby") // the next chunk decoded over it
	if got := k.of("grok_", "bobby"); got != "grok_\x00bobby" {
		t.Fatalf("after the buffer changed = %q, want grok_'s own key", got)
	}
	if got := k.of("codex", "alice"); got != "codex\x00alice" {
		t.Fatalf("codex again = %q", got)
	}
}
