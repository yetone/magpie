package agent

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// codexAppRoute builds the Codex agent only when AppOut can be true
// (magpie Codex's provider, codex.out marked), and its out is the agent's
// AppOut in every state the takeover passes through: joined beside the
// sign-in, taken over while the account is out, back with room, a
// disconnect. A look that can't be out builds nothing: every 3s, the
// agent's build was a quarter of an idle magpie's allocations.
func TestCodexAppRouteOutAsTheAgentSays(t *testing.T) {
	home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "model = \"gpt-a\"\n")
	if err := provider.Save(provider.Provider{ID: "codex", Fallback: []string{"fake/m1"}}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"),
		[]byte(`{"models":[{"slug":"gpt-a","display_name":"A","priority":1}]}`), 0o644)
	cx := codex(home)
	codexTakesOver(t, cx)
	t.Cleanup(func() { codexUsedUp = func() bool { return false } })
	check := func(when string, want bool) {
		t.Helper()
		_, out, known := codexAppRoute()
		if !known {
			t.Fatalf("%s: route not known", when)
		}
		if got := codex(home).AppOut(); got != want || out != got {
			t.Fatalf("%s: route's out %v, agent's AppOut %v, want %v:\n%s", when, out, got, want, read())
		}
	}
	small := func(when string) {
		t.Helper()
		if n := testenv.AllocsPerRun(20, func() { codexAppRoute() }); n > 60 {
			t.Errorf("%s: a look allocates %v times, want at most 60 (the agent built for it)", when, n)
		}
	}
	check("not connected", false)
	small("not connected")
	if ok, err := cx.Join(); err != nil || !ok {
		t.Fatalf("join: %v %v", ok, err)
	}
	check("joined", false)
	small("joined")
	codexUsedUp = func() bool { return true }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	check("used up, magpie its provider", true)
	codexUsedUp = func() bool { return false }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	check("allowance back", false)
	small("allowance back")
	codexUsedUp = func() bool { return true }
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	check("taken over again", true)
	if err := cx.Disconnect(); err != nil {
		t.Fatal(err)
	}
	check("disconnected", false)
	small("disconnected")
}

// BenchmarkCodexAppRoute is KeepCodexAppOnItsProvider's look every 3s, on
// a Codex joined beside its sign-in.
func BenchmarkCodexAppRoute(b *testing.B) {
	home := b.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE"} {
		b.Setenv(k, home)
	}
	b.Setenv("CODEX_HOME", "")
	b.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	b.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex", "config.toml"),
		[]byte("model = \"gpt-a\"\nopenai_base_url = \"http://127.0.0.1:3425/v1\"\n"), 0o600)
	codexAppRoute()
	b.ReportAllocs()
	for b.Loop() {
		codexAppRoute()
	}
}

// provider.CodexAppDesk, asked every 3s beside the route, builds the
// Codex agent only when a list can be named for the app (codex.desk_at
// stamped, a catalog in Codex's config), and says what the agent's DeskAt
// says through the list's life: not known at the Connect, named a sync
// later, kept with a magpie model picked, magpie's own list's with an API
// key, named again, gone with a disconnect.
func TestCodexAppDeskAsTheAgentSays(t *testing.T) {
	home, _ := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, `model = "gpt-5.5"`+"\n")
	app := true
	codexAppReads(t, &app)
	var list string
	deskListIs(t, &list)
	cx := codex(home)
	same := func(step string, named bool) {
		t.Helper()
		got, want := provider.CodexAppDesk(), codex(home).DeskAt()
		if !got.Equal(want) || got.IsZero() == named {
			t.Fatalf("%s: the hook says %v, the agent %v, named %v", step, got, want, named)
		}
		if !named {
			if n := testenv.AllocsPerRun(20, func() { provider.CodexAppDesk() }); n > 40 {
				t.Errorf("%s: a look allocates %.0f times, want at most 40", step, n)
			}
		}
	}
	same("not connected", false)
	if ok, err := cx.Join(); err != nil || !ok {
		t.Fatalf("join: %v %v", ok, err)
	}
	same("joined, the list not known", false)
	list = `{"models":[{"slug":"gpt-6-sol"},{"slug":"fake/m1"}]}`
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	same("the list named", true)
	if err := cx.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	same("a magpie model picked", true)
	if err := cx.Field("login").Set("api"); err != nil {
		t.Fatal(err)
	}
	same("an API key", true)
	time.Sleep(time.Millisecond)
	if err := cx.Field("login").Set(""); err != nil {
		t.Fatal(err)
	}
	same("back beside the sign-in", true)
	if err := cx.Disconnect(); err != nil {
		t.Fatal(err)
	}
	same("disconnected", false)
}
