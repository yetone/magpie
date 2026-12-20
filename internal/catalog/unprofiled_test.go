package catalog

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// prefixUnprofiled is unprofiled as it was: each geography tried in turn.
func prefixUnprofiled(b string) (string, bool) {
	for _, g := range bedrockGeos {
		if r, ok := strings.CutPrefix(b, g); ok && strings.Contains(r, ".") {
			return r, true
		}
	}
	return "", false
}

// unprofiled, reading only what is before an id's first ".", cuts what
// trying each geography in turn did, for profile ids, near misses (no
// dot after, a geography's name without its dot, in a bigger word, case)
// and ids made of the same parts at random.
func TestUnprofiledAsEachGeography(t *testing.T) {
	ids := []string{
		"", ".", "us.", "us.x", "us.anthropic.claude-opus-5-5", "apac.anthropic.claude", "us-gov.meta.llama",
		"global.anthropic.claude-sonnet-5", "US.anthropic.claude", "use.anthropic.claude", "aus.x.y", "in.", "in..",
		"eu", "eu-west.anthropic.claude", "anthropic.claude-opus-5-5", "jp.a.b", "ca.a.", "x.us.a.b",
	}
	parts := []string{".", "..", "anthropic", "claude", "-", "x", "US", "gov", "use"}
	for _, g := range bedrockGeos {
		parts = append(parts, g, strings.TrimSuffix(g, "."))
	}
	r := rand.New(rand.NewPCG(3, 9))
	for range 100000 {
		k := ""
		for range r.IntN(6) {
			k += parts[r.IntN(len(parts))]
		}
		ids = append(ids, k)
	}
	for _, b := range ids {
		got, ok := unprofiled(b)
		want, wok := prefixUnprofiled(b)
		if got != want || ok != wok {
			t.Fatalf("%q: %q %v, each geography %q %v", b, got, ok, want, wok)
		}
	}
	if got, ok := unprofiled("apac.anthropic.claude-opus-5-5"); !ok || got != "anthropic.claude-opus-5-5" {
		t.Fatalf("apac profile: %q %v", got, ok)
	}
}
