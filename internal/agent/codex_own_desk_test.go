package agent

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// ashh on Discord, a third time (v0.1.6303): a custom provider added,
// dragged to the top, or its models fetched again never reached the
// running Codex app's picker until Codex was restarted. With magpie
// Codex's provider (Always magpie, magpie API) the app reads
// magpie-models.json, which its app-server reads only as it starts, and
// only the list beside the sign-in had a time (codex.desk_at) for
// codexAppDeskStep to restart it by. magpie's own list gets one too: other
// models, or the same in another order, are a new list; the same list
// written again is not.
func TestCodexOwnListNamedAt(t *testing.T) {
	for _, login := range []string{"gateway", "api"} {
		t.Run(login, func(t *testing.T) {
			home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "")
			app := true
			codexAppReads(t, &app)
			cx := codex(home)
			if err := cx.Field("login").Set(login); err != nil {
				t.Fatal(err)
			}
			if err := cx.Fields[0].Set("fake/m1"); err != nil {
				t.Fatal(err)
			}
			cfg := read()
			if !strings.Contains(cfg, `model_provider = "magpie"`) || !strings.Contains(cfg, "magpie-models.json") {
				t.Fatalf("magpie not Codex's provider with its list:\n%s", cfg)
			}
			at, names := cx.DeskAt(), cx.DeskList()
			if at.IsZero() || !strings.Contains(names, "fake/m1") {
				t.Fatalf("magpie's list not named: at %v, list %q", at, names)
			}
			if got := provider.CodexAppDesk(); !got.Equal(at) {
				t.Fatalf("the hook says %v, the agent %v", got, at)
			}
			step := func(why string, newList bool) {
				t.Helper()
				time.Sleep(time.Millisecond)
				if err := cx.Sync(); err != nil {
					t.Fatal(err)
				}
				again, list := cx.DeskAt(), cx.DeskList()
				if newList && (!again.After(at) || list == names) {
					t.Fatalf("%s: named at %v (was %v), list %q (was %q): want a new list", why, again, at, list, names)
				}
				if !newList && (!again.Equal(at) || list != names) {
					t.Fatalf("%s: named at %v (was %v), list %q (was %q): want the same list", why, again, at, list, names)
				}
				if got := provider.CodexAppDesk(); !got.Equal(again) {
					t.Fatalf("%s: the hook says %v, the agent %v", why, got, again)
				}
				at, names = again, list
			}
			step("synced again", false)
			// a custom provider added
			if err := provider.Save(provider.Provider{ID: "fake2", Name: "Fake 2", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m2"}}); err != nil {
				t.Fatal(err)
			}
			step("a provider added", true)
			if !strings.Contains(names, "fake2/m2") {
				t.Fatalf("the provider added isn't in the list: %q", names)
			}
			// dragged to the top
			first := func() string { return strings.SplitN(names, "\n", 2)[0] }
			was := first()
			ids := []string{"fake2", "fake"}
			if strings.HasPrefix(was, "fake2/") {
				ids = []string{"fake", "fake2"}
			}
			if err := provider.SetOrder(ids); err != nil {
				t.Fatal(err)
			}
			step("a provider dragged to the top", true)
			if first() == was {
				t.Fatalf("the order didn't follow the drag: %q", names)
			}
			step("synced after the drag", false)
			// its models fetched again with one more
			if err := provider.Save(provider.Provider{ID: "fake2", Name: "Fake 2", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m2", "m3"}}); err != nil {
				t.Fatal(err)
			}
			step("a provider's models fetched again", true)

			// disconnected: nothing named for the app
			if err := cx.Disconnect(); err != nil {
				t.Fatal(err)
			}
			if !cx.DeskAt().IsZero() || cx.DeskList() != "" {
				t.Fatalf("disconnected: named at %v, list %q", cx.DeskAt(), cx.DeskList())
			}
		})
	}
}
