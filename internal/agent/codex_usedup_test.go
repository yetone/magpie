package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// With the sign-in ChatGPT, magpie at the limit, a ChatGPT account that
// runs out of its allowance after a magpie model was picked beside its
// sign-in leaves the Codex app sending nothing, a magpie
// model's turn included (#540): Sync makes magpie Codex's provider then, as
// a pick does for an account already out, and puts magpie back beside the
// sign-in once the allowance is back. A provider the user asked for (api)
// or one for a Codex not signed in to ChatGPT stays.
func TestCodexRunsOutAfterPick(t *testing.T) {
	home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "")
	cx := codex(home)
	if err := cx.Field("login").Set("switch"); err != nil {
		t.Fatal(err)
	}
	if err := cx.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); strings.Contains(cfg, "model_provider =") || !strings.Contains(cfg, "openai_base_url") {
		t.Fatalf("beside the sign-in:\n%s", cfg)
	}
	codexUsedUp = func() bool { return true }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `model_provider = "magpie"`) || !strings.Contains(cfg, "model_catalog_json") ||
		!strings.Contains(cfg, "openai_base_url") || !strings.Contains(cfg, `model = "fake/m1"`) {
		t.Fatalf("used up:\n%s", cfg)
	}
	if err := cx.Sync(); err != nil { // still out: stays
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `model_provider = "magpie"`) {
		t.Fatalf("used up, synced again:\n%s", cfg)
	}
	codexUsedUp = func() bool { return false }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); strings.Contains(cfg, "model_provider =") || strings.Contains(cfg, "model_catalog_json") ||
		!strings.Contains(cfg, "openai_base_url") || !strings.Contains(cfg, `model = "fake/m1"`) {
		t.Fatalf("allowance back:\n%s", cfg)
	}

	// magpie as the provider because the user asked for it stays so
	if err := cx.Field("login").Set("api"); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `model_provider = "magpie"`) {
		t.Fatalf("api:\n%s", cfg)
	}
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `model_provider = "magpie"`) {
		t.Fatalf("api, allowance there, synced:\n%s", cfg)
	}
}

// On the sign-in ChatGPT, the default, a ChatGPT account that runs out of
// its allowance stays Codex's sign-in: magpie stays beside it, Codex isn't
// moved to magpie as its provider by a pick or by Sync, and nothing switches
// the sign-in (AGI_on_the_way on X: a used-up Codex showed as signed out
// and on magpie's gateway). magpie takes over at the limit only when the
// user picks ChatGPT, magpie at the limit ("switch"), and one taken over
// is put back beside the sign-in at once when they pick ChatGPT again. The
// old Always ChatGPT ("chatgpt") is the same as ChatGPT now.
func TestCodexKeptOnChatGPT(t *testing.T) {
	home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "")
	cx := codex(home)
	if err := cx.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	codexUsedUp = func() bool { return true }
	t.Cleanup(func() { codexUsedUp = func() bool { return false } })
	beside := func(when string) {
		t.Helper()
		if cfg := read(); strings.Contains(cfg, "model_provider =") || strings.Contains(cfg, "model_catalog_json") ||
			!strings.Contains(cfg, "openai_base_url") || !strings.Contains(cfg, `model = "fake/m1"`) {
			t.Fatalf("%s:\n%s", when, cfg)
		}
		if cx.AppOut() {
			t.Fatalf("%s: AppOut", when)
		}
		if !cx.AppOutOff() {
			t.Fatalf("%s: the takeover not off", when)
		}
		if got := cx.Field("login").Get(); got != "" {
			t.Fatalf("%s: login %q", when, got)
		}
	}
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	beside("ChatGPT, used up, synced")
	if err := cx.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	beside("ChatGPT, used up, picked")

	// asked to take over at the limit, it does while the account is out
	if err := cx.Field("login").Set("switch"); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `model_provider = "magpie"`) {
		t.Fatalf("magpie at the limit, used up:\n%s", cfg)
	}
	if !cx.AppOut() || cx.AppOutOff() {
		t.Fatal("magpie at the limit, used up: not taken over")
	}
	if got := cx.Field("login").Get(); got != "switch" {
		t.Fatalf("login %q", got)
	}

	// ChatGPT again puts it back beside the sign-in at once
	if err := cx.Field("login").Set(""); err != nil {
		t.Fatal(err)
	}
	beside("ChatGPT again, used up")
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	beside("ChatGPT again, used up, synced")

	// the old Always ChatGPT is ChatGPT
	if err := cx.Field("login").Set("switch"); err != nil {
		t.Fatal(err)
	}
	if err := cx.Field("login").Set("chatgpt"); err != nil {
		t.Fatal(err)
	}
	beside("Always ChatGPT, used up")
}

// The same on one of Codex's own models picked beside the sign-in
// (MasterYi on Discord: the Codex app greyed Send on a used-up account,
// and the third-party models it was joined with couldn't be used either).
// Sync makes magpie Codex's provider on that model as magpie serves it,
// and once the account has room puts Codex back on the one picked, beside
// its sign-in.
func TestCodexOwnModelGoesThroughMagpieWhileUsedUp(t *testing.T) {
	home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "model = \"gpt-a\"\n")
	// the Codex subscription falls back to another provider while the
	// account is out: magpie has something to serve the turn on
	if err := provider.Save(provider.Provider{ID: "codex", Fallback: []string{"fake/m1"}}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"),
		[]byte(`{"models":[{"slug":"gpt-a","display_name":"A","priority":1}]}`), 0o644)
	cx := codex(home)
	codexTakesOver(t, cx)
	if ok, err := cx.Join(); err != nil || !ok {
		t.Fatalf("join: %v %v", ok, err)
	}
	if cfg := read(); strings.Contains(cfg, "model_provider =") || !strings.Contains(cfg, `model = "gpt-a"`) {
		t.Fatalf("joined:\n%s", cfg)
	}
	if cx.AppOut() {
		t.Fatal("joined with room: AppOut")
	}
	codexUsedUp = func() bool { return true }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `model_provider = "magpie"`) || !strings.Contains(cfg, `model = "codex/gpt-a"`) {
		t.Fatalf("used up:\n%s", cfg)
	}
	if !cx.AppOut() {
		t.Fatal("used up, magpie its provider: not AppOut")
	}
	if err := cx.Sync(); err != nil { // still out: stays
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `model = "codex/gpt-a"`) {
		t.Fatalf("used up, synced again:\n%s", cfg)
	}
	codexUsedUp = func() bool { return false }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); strings.Contains(cfg, "model_provider =") || strings.Contains(cfg, "model_catalog_json") ||
		!strings.Contains(cfg, "openai_base_url") || !strings.Contains(cfg, `model = "gpt-a"`) {
		t.Fatalf("allowance back:\n%s", cfg)
	}
	if cx.AppOut() || !cx.Joined() {
		t.Fatalf("allowance back: AppOut %v, Joined %v", cx.AppOut(), cx.Joined())
	}
	// the reset ended the takeover, not the user (CodexTakeoverOff)
	if cx.AppOutOff() {
		t.Fatal("allowance back: the takeover reads as turned off by the user")
	}

	// a model the user picked while out stays theirs when room comes back
	codexUsedUp = func() bool { return true }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := cx.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	codexUsedUp = func() bool { return false }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `model = "fake/m1"`) {
		t.Fatalf("picked while out, allowance back:\n%s", cfg)
	}

	// taken over again, then Codex disconnected: the user's end of it
	codexUsedUp = func() bool { return true }
	t.Cleanup(func() { codexUsedUp = func() bool { return false } })
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if !cx.AppOut() || cx.AppOutOff() {
		t.Fatalf("taken over again: AppOut %v, AppOutOff %v:\n%s", cx.AppOut(), cx.AppOutOff(), read())
	}
	if err := cx.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if cx.AppOut() || !cx.AppOutOff() {
		t.Fatalf("disconnected: AppOut %v, AppOutOff %v:\n%s", cx.AppOut(), cx.AppOutOff(), read())
	}
}

// One ChatGPT account, out, on one of Codex's own models joined beside the
// sign-in, and nothing else in magpie to offer: no fallback on the Codex
// subscription, no other account and no model of another provider
// (xiaoq6285 on Discord: a Plus account in the Windows Codex app, the menu
// down to "magpie" with no quota after the five-hour limit, the app
// erroring and restarting at the limit and again at the reset). magpie
// leaves Codex on its sign-in: no turn it took over could be sent, so the
// app keeps the account, its usage and its reset, and nothing restarts.
func TestCodexOwnModelOneSpentAccountStaysOnItsSignIn(t *testing.T) {
	home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "model = \"gpt-a\"\n")
	// codexHome's other provider is the one thing magpie could offer
	if err := provider.Delete("fake"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"),
		[]byte(`{"models":[{"slug":"gpt-a","display_name":"A","priority":1}]}`), 0o644)
	cx := codex(home)
	if ok, err := cx.Join(); err != nil || !ok {
		t.Fatalf("join: %v %v", ok, err)
	}
	if codexOwnViaMagpie("gpt-a") == "" {
		t.Fatal("magpie lists no codex/gpt-a: the test proves nothing")
	}
	if codexOtherModel() != "" {
		t.Fatalf("magpie has another model %q: the test proves nothing", codexOtherModel())
	}
	route, _, known := codexAppRoute()
	if !known {
		t.Fatal("route not known")
	}
	// the route is what the app's app-server is ended over
	// (KeepCodexAppOnItsProvider): unchanged, the app keeps running
	same := func(when string) {
		t.Helper()
		cfg := read()
		if !strings.Contains(cfg, `model = "gpt-a"`) || strings.Contains(cfg, "model_provider =") || !strings.Contains(cfg, "openai_base_url") {
			t.Fatalf("%s: Codex moved off its sign-in:\n%s", when, cfg)
		}
		if r, out, _ := codexAppRoute(); r != route || out || cx.AppOut() {
			t.Fatalf("%s: the app's app-server would be ended (out %v):\n%s\nwas:\n%s", when, out, r, route)
		}
	}
	codexUsedUp = func() bool { return true }
	for _, when := range []string{"used up", "used up, synced again"} {
		if err := cx.Sync(); err != nil {
			t.Fatal(err)
		}
		same(when)
	}
	codexUsedUp = func() bool { return false }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	same("reset")
	if !cx.Joined() {
		t.Fatal("reset: not joined")
	}
}

// The same account, with a model of another provider in magpie (fake/m1)
// but nothing to serve Codex's own model on (CodexServesWhileOut false):
// the Codex app greys Send for every model while the account is out, so
// magpie takes Codex over on that model (shamen, chenhan on Discord),
// once, and puts Codex back on its own model at the reset, once. A steady
// held state writes nothing and ends no app-server. This reverses
// f37742e14, which stayed on the sign-in.
func TestCodexOwnModelOneSpentAccountTakenOverForOtherModels(t *testing.T) {
	home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "model = \"gpt-a\"\n")
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"),
		[]byte(`{"models":[{"slug":"gpt-a","display_name":"A","priority":1}]}`), 0o644)
	cx := codex(home)
	codexTakesOver(t, cx)
	if ok, err := cx.Join(); err != nil || !ok {
		t.Fatalf("join: %v %v", ok, err)
	}
	if provider.CodexServesWhileOut("gpt-a") {
		t.Fatal("magpie serves gpt-a while out: the test proves nothing")
	}
	if codexOtherModel() != "fake/m1" {
		t.Fatalf("other model %q", codexOtherModel())
	}
	codexUsedUp = func() bool { return true }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	cfg := read()
	if !strings.Contains(cfg, `model_provider = "magpie"`) || !strings.Contains(cfg, `model = "fake/m1"`) || !cx.AppOut() {
		t.Fatalf("used up:\n%s", cfg)
	}
	route, _, _ := codexAppRoute()
	// steady: no write, no route change (an app-server end), however often
	for i := 0; i < 3; i++ {
		if err := cx.Sync(); err != nil {
			t.Fatal(err)
		}
		if got := read(); got != cfg {
			t.Fatalf("held, synced again (%d): config written:\n%s\nwas:\n%s", i, got, cfg)
		}
		if r, _, _ := codexAppRoute(); r != route {
			t.Fatalf("held, synced again (%d): route changed:\n%s\nwas:\n%s", i, r, route)
		}
	}
	codexUsedUp = func() bool { return false }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := read(); strings.Contains(got, "model_provider =") || strings.Contains(got, "model_catalog_json") ||
		!strings.Contains(got, `model = "gpt-a"`) || !strings.Contains(got, "openai_base_url") {
		t.Fatalf("reset:\n%s", got)
	}
	if cx.AppOut() || !cx.Joined() {
		t.Fatalf("reset: AppOut %v, Joined %v", cx.AppOut(), cx.Joined())
	}
	back := read()
	if err := cx.Sync(); err != nil || read() != back {
		t.Fatalf("reset, synced again: %v\n%s", err, read())
	}
}

// Kept on ChatGPT, a used-up account on one of Codex's own models leaves
// Codex as it is: the user chose the sign-in.
func TestCodexOwnModelKeptOnChatGPT(t *testing.T) {
	home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "model = \"gpt-a\"\n")
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"),
		[]byte(`{"models":[{"slug":"gpt-a","display_name":"A","priority":1}]}`), 0o644)
	cx := codex(home)
	if ok, err := cx.Join(); err != nil || !ok {
		t.Fatalf("join: %v %v", ok, err)
	}
	if err := cx.Field("login").Set("chatgpt"); err != nil {
		t.Fatal(err)
	}
	codexUsedUp = func() bool { return true }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); strings.Contains(cfg, "model_provider =") || !strings.Contains(cfg, `model = "gpt-a"`) {
		t.Fatalf("kept on ChatGPT, used up:\n%s", cfg)
	}
	if cx.AppOut() {
		t.Fatal("kept on ChatGPT: AppOut")
	}
}

// Moved onto magpie on one of Codex's own models while the account is
// used up, then kept on ChatGPT from the Agents row's takeover line
// (eddie.zhan on Discord: the Codex app's browser use said it had no
// permission): Codex goes back on its sign-in at once, on the model it
// picked, beside it as joined, and no later Sync moves it again.
func TestCodexOwnModelOutThenKeptOnChatGPT(t *testing.T) {
	home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "model = \"gpt-a\"\n")
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"),
		[]byte(`{"models":[{"slug":"gpt-a","display_name":"A","priority":1}]}`), 0o644)
	cx := codex(home)
	codexTakesOver(t, cx)
	if ok, err := cx.Join(); err != nil || !ok {
		t.Fatalf("join: %v %v", ok, err)
	}
	// a fallback for magpie to serve the turn on (TestCodexOwnModelOneSpentAccountStaysOnItsSignIn)
	if err := provider.Save(provider.Provider{ID: "codex", Fallback: []string{"fake/m1"}}); err != nil {
		t.Fatal(err)
	}
	codexUsedUp = func() bool { return true }
	t.Cleanup(func() { codexUsedUp = func() bool { return false } })
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if !cx.AppOut() {
		t.Fatalf("used up: not AppOut:\n%s", read())
	}
	if cx.AppOutOff() {
		t.Fatal("taken over: the takeover reads as turned off")
	}
	if err := cx.Field("login").Set("chatgpt"); err != nil {
		t.Fatal(err)
	}
	// the user's own end of the takeover, which restarts the Codex app's
	// app-server so its ChatGPT projects come back (CodexTakeoverOff)
	if !cx.AppOutOff() {
		t.Fatal("kept on ChatGPT: the takeover doesn't read as turned off by the user")
	}
	onSignIn := func(when string) {
		t.Helper()
		if cfg := read(); strings.Contains(cfg, "model_provider =") || strings.Contains(cfg, "model_catalog_json") || !strings.Contains(cfg, `model = "gpt-a"`) {
			t.Fatalf("%s:\n%s", when, cfg)
		}
		if cx.AppOut() {
			t.Fatalf("%s: AppOut", when)
		}
	}
	onSignIn("kept on ChatGPT while used up")
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	onSignIn("kept on ChatGPT, synced")
	codexUsedUp = func() bool { return false }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	onSignIn("kept on ChatGPT, allowance back")
}

// Codex wired beside its ChatGPT sign-in by picking a magpie model (codex.beside
// without codex.joined), after which Codex itself switched back to one of its
// own models in config.toml: with the sign-in ChatGPT, magpie at the limit,
// when the ChatGPT account runs out, Sync must still take Codex over onto
// magpie (via codex/<model> with a fallback, or another provider's model
// without one), restore the own model and beside state when allowance
// returns or on Keep on ChatGPT, and take over again at once if the sign-in
// goes back to magpie at the limit while still out.
func TestCodexBesideOwnModelTakenOverWhileUsedUp(t *testing.T) {
	for _, tc := range []struct {
		name     string
		fallback []string
		wantOut  string
	}{
		{name: "with fallback", fallback: []string{"fake/m1"}, wantOut: "codex/gpt-a"},
		{name: "other provider", wantOut: "fake/m1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "model = \"gpt-a\"\n")
			if len(tc.fallback) > 0 {
				if err := provider.Save(provider.Provider{ID: "codex", Fallback: tc.fallback}); err != nil {
					t.Fatal(err)
				}
			}
			os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"),
				[]byte(`{"models":[{"slug":"gpt-a","display_name":"A","priority":1}]}`), 0o644)
			cx := codex(home)
			codexTakesOver(t, cx)
			// picking a magpie model without Join sets codex.beside alone
			if err := cx.Fields[0].Set("fake/m1"); err != nil {
				t.Fatal(err)
			}
			if !cx.Beside() || cx.Joined() {
				t.Fatalf("picked magpie model: beside %v, joined %v", cx.Beside(), cx.Joined())
			}
			// Codex itself switches back to one of its own models
			cfgPath := filepath.Join(home, ".codex", "config.toml")
			if err := edit.SetTOMLTop(cfgPath, edit.KV{Path: "model", Value: "gpt-a"}); err != nil {
				t.Fatal(err)
			}
			if !cx.Beside() || cx.Joined() || !cx.Wired() {
				t.Fatalf("switched in Codex: beside %v, joined %v, wired %v\n%s", cx.Beside(), cx.Joined(), cx.Wired(), read())
			}

			t.Cleanup(func() { codexUsedUp = func() bool { return false } })
			codexUsedUp = func() bool { return true }
			if err := cx.Sync(); err != nil {
				t.Fatal(err)
			}
			if cfg := read(); !strings.Contains(cfg, `model_provider = "magpie"`) ||
				!strings.Contains(cfg, `model = "`+tc.wantOut+`"`) || !cx.AppOut() {
				t.Fatalf("used up: AppOut %v\n%s", cx.AppOut(), cfg)
			}

			// allowance returns: back beside the sign-in, preserving beside (not joined)
			codexUsedUp = func() bool { return false }
			if err := cx.Sync(); err != nil {
				t.Fatal(err)
			}
			if cfg := read(); strings.Contains(cfg, "model_provider =") || strings.Contains(cfg, "model_catalog_json") ||
				!strings.Contains(cfg, "openai_base_url") || !strings.Contains(cfg, `model = "gpt-a"`) {
				t.Fatalf("allowance back:\n%s", cfg)
			}
			if cx.AppOut() || !cx.Beside() || cx.Joined() || !cx.Wired() {
				t.Fatalf("allowance back: AppOut %v, Beside %v, Joined %v, Wired %v", cx.AppOut(), cx.Beside(), cx.Joined(), cx.Wired())
			}

			// taken over again, then Keep on ChatGPT: stays connected beside the sign-in
			codexUsedUp = func() bool { return true }
			if err := cx.Sync(); err != nil {
				t.Fatal(err)
			}
			if !cx.AppOut() {
				t.Fatalf("used up again: not AppOut:\n%s", read())
			}
			if err := cx.Field("login").Set("chatgpt"); err != nil {
				t.Fatal(err)
			}
			if cfg := read(); strings.Contains(cfg, "model_provider =") || strings.Contains(cfg, "model_catalog_json") ||
				!strings.Contains(cfg, "openai_base_url") || !strings.Contains(cfg, `model = "gpt-a"`) {
				t.Fatalf("kept on ChatGPT:\n%s", cfg)
			}
			if cx.AppOut() || !cx.AppOutOff() || !cx.Beside() || cx.Joined() || !cx.Wired() {
				t.Fatalf("kept on ChatGPT: AppOut %v, AppOutOff %v, Beside %v, Joined %v, Wired %v",
					cx.AppOut(), cx.AppOutOff(), cx.Beside(), cx.Joined(), cx.Wired())
			}

			// back to ChatGPT, magpie at the limit while still out: taken
			// over at once
			if err := cx.Field("login").Set(codexSwitchLogin); err != nil {
				t.Fatal(err)
			}
			if cfg := read(); !strings.Contains(cfg, `model_provider = "magpie"`) ||
				!strings.Contains(cfg, `model = "`+tc.wantOut+`"`) || !cx.AppOut() {
				t.Fatalf("back to magpie at the limit while out: AppOut %v\n%s", cx.AppOut(), cfg)
			}
		})
	}
}

// Joined on one of Codex's own models, taken over onto a stand-in model of
// another provider (no fallback on Codex), then Keep on ChatGPT: Codex goes
// back to the own model it was on beside its sign-in rather than staying on
// the stand-in model, and returning the sign-in to ChatGPT, magpie at the
// limit while still out takes over again at once.
func TestCodexOwnModelStandInOutThenKeptOnChatGPT(t *testing.T) {
	home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "model = \"gpt-a\"\n")
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"),
		[]byte(`{"models":[{"slug":"gpt-a","display_name":"A","priority":1}]}`), 0o644)
	cx := codex(home)
	codexTakesOver(t, cx)
	if ok, err := cx.Join(); err != nil || !ok {
		t.Fatalf("join: %v %v", ok, err)
	}
	t.Cleanup(func() { codexUsedUp = func() bool { return false } })
	codexUsedUp = func() bool { return true }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `model_provider = "magpie"`) || !strings.Contains(cfg, `model = "fake/m1"`) || !cx.AppOut() {
		t.Fatalf("used up:\n%s", cfg)
	}
	if err := cx.Field("login").Set("chatgpt"); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); strings.Contains(cfg, "model_provider =") || strings.Contains(cfg, "model_catalog_json") ||
		!strings.Contains(cfg, "openai_base_url") || !strings.Contains(cfg, `model = "gpt-a"`) {
		t.Fatalf("kept on ChatGPT:\n%s", cfg)
	}
	if cx.AppOut() || !cx.AppOutOff() || !cx.Joined() {
		t.Fatalf("kept on ChatGPT: AppOut %v, AppOutOff %v, Joined %v", cx.AppOut(), cx.AppOutOff(), cx.Joined())
	}
	if err := cx.Field("login").Set(codexSwitchLogin); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `model_provider = "magpie"`) || !strings.Contains(cfg, `model = "fake/m1"`) || !cx.AppOut() {
		t.Fatalf("back to magpie at the limit while out:\n%s", cfg)
	}
}

// Codex on an own model not listed under its magpie catalog (codexOwnViaMagpie
// empty) while CodexServesWhileOut is true (a fallback is configured): Sync
// falls through to another provider's model so the Codex app is not left
// greyed out on the used-up account, and puts the model back at the reset.
func TestCodexOwnModelUnlistedFallsBackToOtherModelWhileUsedUp(t *testing.T) {
	home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "model = \"gpt-unlisted\"\n")
	if err := provider.Save(provider.Provider{ID: "codex", Fallback: []string{"fake/m1"}}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"),
		[]byte(`{"models":[{"slug":"gpt-a","display_name":"A","priority":1}]}`), 0o644)
	cx := codex(home)
	codexTakesOver(t, cx)
	if ok, err := cx.Join(); err != nil || !ok {
		t.Fatalf("join: %v %v", ok, err)
	}
	if codexOwnViaMagpie("gpt-unlisted") != "" {
		t.Fatalf("codexOwnViaMagpie(gpt-unlisted) = %q, want empty", codexOwnViaMagpie("gpt-unlisted"))
	}
	if !provider.CodexServesWhileOut("gpt-unlisted") {
		t.Fatal("CodexServesWhileOut(gpt-unlisted) = false, want true so the fall-through is exercised")
	}
	t.Cleanup(func() { codexUsedUp = func() bool { return false } })
	codexUsedUp = func() bool { return true }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `model_provider = "magpie"`) || !strings.Contains(cfg, `model = "fake/m1"`) || !cx.AppOut() {
		t.Fatalf("used up:\n%s", cfg)
	}
	codexUsedUp = func() bool { return false }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); strings.Contains(cfg, "model_provider =") || !strings.Contains(cfg, `model = "gpt-unlisted"`) || cx.AppOut() || !cx.Joined() {
		t.Fatalf("allowance back: AppOut %v, Joined %v\n%s", cx.AppOut(), cx.Joined(), cfg)
	}
}

// codexTakesOver sets Codex's sign-in to ChatGPT, magpie at the limit, the
// one that makes magpie Codex's provider while the Codex app holds its
// account: the default keeps it on ChatGPT, used up or not.
func codexTakesOver(t *testing.T, cx *Agent) {
	t.Helper()
	if err := cx.Field("login").Set(codexSwitchLogin); err != nil {
		t.Fatal(err)
	}
}
