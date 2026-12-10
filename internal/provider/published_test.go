package provider

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// Where a retired built-in moves is a package npm has (the plugin
// package's testdata/npm_published.txt), unless it is withdrawn: that
// one reaches only a user with its accounts. agy-tui, what magpie says to
// use for Antigravity, is one npm has, and agy-cli, which it doesn't, is
// held back (iGuangAI on X: its install failed with npm's 404).
func TestMoversArePublished(t *testing.T) {
	b, err := os.ReadFile("../plugin/testdata/npm_published.txt")
	if err != nil {
		t.Fatal(err)
	}
	published := map[string]bool{}
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			published[l] = true
		}
	}
	for id, mv := range movers {
		if _, ok := plugin.WithdrawnOf(mv.pkg); ok || published[mv.pkg] {
			continue
		}
		t.Errorf("%s moves to %s, which npm doesn't have", id, mv.pkg)
	}
	if !published[AgyTUIPackage] {
		t.Errorf("%s isn't on npm", AgyTUIPackage)
	}
	if _, ok := plugin.HeldBack(AgyCLIPackage); !ok {
		t.Errorf("%s, which npm doesn't have, isn't held back", AgyCLIPackage)
	}
}
