package agent

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Codex's sign-in made Always magpie (gateway) while magpie serves Codex
// for its used-up ChatGPT account (#6140, the takeover note's Always
// magpie): Codex's config stays as the takeover wrote it, so the Codex
// app's route is the same but for the takeover, and its provider takes no
// ChatGPT account; codexAppStep then restarts nothing (quietEnd). Codex
// stays on magpie through the reset, and on the account having room again,
// with no route change at all.
func TestCodexTakeoverIntoAlwaysMagpieKeepsTheRoute(t *testing.T) {
	_, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "model = \"gpt-a\"\n")
	home, _ := homes()
	cx := codex(home)
	codexTakesOver(t, cx)
	if err := cx.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	codexUsedUp = func() bool { return true }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if !cx.AppOut() {
		t.Fatalf("used up: not taken over\n%s", read())
	}
	before, out, known := codexAppRoute()
	if !out || !known || !strings.HasSuffix(before, provider.CodexRouteOut) {
		t.Fatalf("taken over: route %q, out %v, known %v", before, out, known)
	}
	if err := cx.Field("login").Set(codexGatewayLogin); err != nil {
		t.Fatal(err)
	}
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	route, out, _ := codexAppRoute()
	if out || cx.AppOut() {
		t.Fatalf("Always magpie: still taken over\n%s", read())
	}
	if want := strings.TrimSuffix(before, provider.CodexRouteOut); route != want {
		t.Fatalf("Always magpie changed the app's route:\n%q\nwant\n%q\n%s", route, want, read())
	}
	if !codexNoAccount() {
		t.Fatalf("Always magpie: the provider takes a ChatGPT account\n%s", read())
	}
	if cfg := read(); !strings.Contains(cfg, `model_provider = "magpie"`) || !strings.Contains(cfg, `model = "fake/m1"`) {
		t.Fatalf("Always magpie: not on magpie\n%s", cfg)
	}
	// the reset: nothing moves
	codexUsedUp = func() bool { return false }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if again, out, _ := codexAppRoute(); again != route || out {
		t.Fatalf("the reset under Always magpie changed the route:\n%q\nwas\n%q", again, route)
	}
}
