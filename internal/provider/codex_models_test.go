package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// A ChatGPT account lists the models of its own plan, asked with its own
// token; the cache Codex CLI keeps may be another account's.
func TestCodexModelsOfTheAccount(t *testing.T) {
	signIn(t)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/models" || r.Header.Get("chatgpt-account-id") != "acct-1" || r.URL.Query().Get("client_version") == "" {
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`{"models": [
			{"slug": "gpt-5.6-luna", "display_name": "GPT-5.6 Luna", "visibility": "list", "priority": 2,
			 "supported_reasoning_levels": [{"effort": "low"}, {"effort": "medium"}]},
			{"slug": "codex-auto-review", "visibility": "hide", "priority": 1}]}`))
	}))
	defer fake.Close()
	old := CodexBase
	CodexBase = fake.URL + "/backend-api/codex"
	t.Cleanup(func() { CodexBase = old })

	p, ok := find(All(), "codex")
	if !ok {
		t.Fatal("no codex account")
	}
	if ms := p.Available(); len(ms) != 1 || ms[0].ID != "gpt-5.5" {
		t.Fatalf("before fetching, Codex CLI's cache: %+v", ms)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	ms := p.Available()
	if len(ms) != 1 || ms[0].ID != "gpt-5.6-luna" || len(ms[0].Efforts) != 2 {
		t.Fatalf("after fetching: %+v", ms)
	}
}

// The models list is asked for with the newest Codex known: the CLI
// installed over the version its cache was written with.
func TestCodexVersion(t *testing.T) {
	shellFakes(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeFile(t, filepath.Join(home, ".codex", "models_cache.json"), map[string]any{"client_version": "0.170.0"})
	exe := filepath.Join(t.TempDir(), "codex")
	testenv.Program(t, exe, "#!/bin/sh\necho codex-cli 0.171.1\n")
	old := codexExecutable
	t.Cleanup(func() { codexExecutable = old; codexVersionCache.at = time.Time{}; codexSeen = seenVersion{} })
	codexSeen = seenVersion{}
	for _, c := range []struct{ exe, want string }{{exe, "0.171.1"}, {"", "0.170.0"}} {
		codexExecutable = func() string { return c.exe }
		codexVersionCache.at = time.Time{}
		if got := codexVersion(); got != c.want {
			t.Errorf("with %q: %s, want %s", c.exe, got, c.want)
		}
	}
	// Codex CLI's state under CODEX_HOME, when that is set
	t.Setenv("CODEX_HOME", t.TempDir())
	codexVersionCache.at = time.Time{}
	if got := codexVersion(); got != codexClientVersion {
		t.Errorf("CODEX_HOME with no cache: %s", got)
	}
	writeFile(t, filepath.Join(os.Getenv("CODEX_HOME"), "models_cache.json"), map[string]any{"client_version": "0.170.2"})
	codexVersionCache.at = time.Time{}
	if got := codexVersion(); got != "0.170.2" {
		t.Errorf("CODEX_HOME's cache: %s", got)
	}
}

// A Codex that came through the gateway newer than any magpie can find
// counts at once, the cached lookup notwithstanding: the account's model
// list is asked for as that Codex, and its turns say they are it. Only
// Codex's requests count, and never an older version.
func TestCodexVersionSeen(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("CODEX_HOME", "")
	old := codexExecutable
	codexExecutable = func() string { return "" }
	codexSeen = seenVersion{}
	codexVersionCache.at = time.Time{}
	t.Cleanup(func() { codexExecutable = old; codexVersionCache.at = time.Time{}; codexSeen = seenVersion{} })
	if got := codexVersion(); got != codexClientVersion {
		t.Fatalf("nothing seen: %s", got)
	}
	h := func(kv ...string) http.Header {
		out := http.Header{}
		for i := 0; i < len(kv); i += 2 {
			out.Set(kv[i], kv[i+1])
		}
		return out
	}
	for _, c := range []struct {
		h    http.Header
		want string
	}{
		{h("User-Agent", "claude-cli/2.1.300 (external, cli)"), codexClientVersion},
		{h("User-Agent", "Mozilla/5.0", "version", "9.9.9"), codexClientVersion},
		{h("User-Agent", "codex_cli_rs/0.170.0 (Mac OS 26.6.0; arm64) ghostty/1.2.0"), "0.170.0"},
		{h("User-Agent", "Codex Desktop/0.172.3 (Windows 10.0.26100; x86_64) unknown", "originator", "Codex Desktop"), "0.172.3"},
		{h("User-Agent", "codex_cli_rs/0.150.0", "version", "0.150.0"), "0.172.3"},
		// None a release of Codex could have.
		{h("User-Agent", "codex_cli_rs/99999.0.0", "version", "99999.0.0"), "0.172.3"},
		{h("User-Agent", "codex_cli_rs/0.173.0", "version", "0.173."+strings.Repeat("0", 5000)), "0.172.3"},
	} {
		SawCodexClient(c.h)
		if got := codexVersion(); got != c.want {
			t.Fatalf("after %v: %s, want %s", c.h, got, c.want)
		}
	}

	var asked, ua, ver string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked, ua, ver = r.URL.Query().Get("client_version"), r.Header.Get("User-Agent"), r.Header.Get("version")
		w.Write([]byte(`{"models":[{"slug":"gpt-6.1-sol","visibility":"list"}]}`))
	}))
	defer fake.Close()
	was := CodexBase
	CodexBase = fake.URL + "/backend-api/codex"
	t.Cleanup(func() { CodexBase = was })
	sign := codexSign(func(context.Context) (string, string, error) { return "tok", "acct-1", nil })
	if _, err := codexModels(context.Background(), sign); err != nil {
		t.Fatal(err)
	}
	if asked != "0.172.3" || !strings.HasPrefix(ua, "codex_cli_rs/0.172.3 (") || ver != "0.172.3" {
		t.Fatalf("models asked as client_version %q, User-Agent %q, version %q", asked, ua, ver)
	}
}

// With no Codex CLI here, or an older one, the models list is still asked
// for as a Codex new enough for every model the account has: GPT-6.2 Sol
// and Astra, listed to 0.166.0 and later only, were never offered at the
// 0.159.0 magpie asked as (zzstar101 and m0eaki on X). npm's latest
// counts once read, and only a release version of it.
func TestCodexVersionPublished(t *testing.T) {
	if compareClaudeVersion(codexClientVersion, "0.166.0") < 0 {
		t.Fatalf("codexClientVersion %s is older than GPT-6.2's minimal_client_version 0.166.0", codexClientVersion)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("CODEX_HOME", "")
	old := codexExecutable
	codexExecutable = func() string { return "" }
	reset := func() {
		codexPublishedCache.Lock()
		codexPublishedCache.v, codexPublishedCache.at = "", time.Time{}
		codexPublishedCache.Unlock()
		codexVersionCache.at = time.Time{}
		codexSeen = seenVersion{}
	}
	t.Cleanup(func() { codexExecutable, codexAskInTests = old, false; reset() })
	reset()
	if got := codexVersion(); got != codexClientVersion {
		t.Fatalf("a test binary asked npm: %s", got)
	}
	// a request an older Codex sent goes on saying the floor, in its
	// version header and its User-Agent ("请求头版本太低了", zzstar101)
	req := httptest.NewRequest(http.MethodPost, "https://chatgpt.com/backend-api/codex/responses", nil)
	req.Header.Set("version", "0.159.0")
	req.Header.Set("User-Agent", "codex_cli_rs/0.159.0 (Mac OS 26.2.0; arm64)")
	sign := codexSign(func(context.Context) (string, string, error) { return "tok", "acct-1", nil })
	if err := sign(context.Background(), req, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if v, ua := req.Header.Get("version"), req.Header.Get("User-Agent"); v != codexClientVersion || !strings.Contains(ua, "/"+codexClientVersion+" (") {
		t.Fatalf("an old Codex's request went as version %q, User-Agent %q", v, ua)
	}
	var answer string
	var asks atomic.Int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asks.Add(1)
		if r.URL.Path != "/@openai/codex/latest" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(answer))
	}))
	defer fake.Close()
	// the registry set in magpie is asked, as a company mirror is (#8233)
	if _, err := plugin.SetRegistry(fake.URL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { plugin.SetRegistry("") })
	codexAskInTests = true
	for _, c := range []struct{ answer, want string }{
		{`{"name":"@openai/codex","version":"9.1.0"}`, "9.1.0"},
		{`{"version":"9.2.0-alpha.3"}`, codexClientVersion},
		{`{"version":"0.100.0"}`, codexClientVersion},
		{`<html>`, codexClientVersion},
	} {
		reset()
		answer = c.answer
		asks.Store(0)
		codexVersion() // asks in the background
		deadline := time.Now().Add(10 * time.Second)
		for {
			codexPublishedCache.Lock()
			done := !codexPublishedCache.at.IsZero() && !codexPublishedCache.asking
			codexPublishedCache.Unlock()
			if done {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: npm's answer was never read", c.answer)
			}
			time.Sleep(5 * time.Millisecond)
		}
		if got := codexVersion(); got != c.want {
			t.Errorf("npm said %s: %s, want %s", c.answer, got, c.want)
		}
		if n := asks.Load(); n != 1 {
			t.Errorf("npm said %s: asked %d times", c.answer, n)
		}
	}
}

// Codex CLI installed where a desktop app's PATH doesn't reach — under an
// nvm Node, or an npm prefix ~/.npmrc names — is found.
func TestCodexExecutableOffPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix install locations")
	}
	for name, dir := range map[string]string{
		"nvm":        ".nvm/versions/node/v22.3.0/bin",
		"mise":       ".local/share/mise/installs/node/24.14.0/bin",
		"npm prefix": "custom-npm/bin",
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("PATH", "/usr/bin:/bin")
			os.WriteFile(filepath.Join(home, ".npmrc"), []byte("registry=https://registry.npmjs.org/\nprefix = ~/custom-npm\n"), 0o644)
			exe := filepath.Join(home, dir, "codex")
			os.MkdirAll(filepath.Dir(exe), 0o755)
			testenv.Program(t, exe, "#!/bin/sh\necho codex-cli 0.161.0\n")
			if got := codexExecutable(); got != exe {
				t.Fatalf("found %q, want %q", got, exe)
			}
		})
	}
}

// A model that takes more than its window when asked keeps that most, so
// the context field can offer it: GPT-6's 872K over the 272K said.
func TestCodexModelsMaxContext(t *testing.T) {
	ms := parseCodexModels([]byte(`{"models":[
		{"slug":"gpt-6","context_window":272000,"max_context_window":872000},
		{"slug":"gpt-5.5","context_window":272000,"max_context_window":272000}]}`))
	if len(ms) != 2 || ms[0].Context != 272000 || ms[0].MaxContext != 872000 || ms[1].MaxContext != 0 {
		t.Fatalf("%+v", ms)
	}
}

// A codex CLI that fails to run — macOS stopping it as malware, with an
// alert each time (#864) — isn't run again every ten minutes, and an npm
// install's version is read from its package, not run.
func TestCodexVersionNotRerun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	dir := t.TempDir()
	runs := filepath.Join(dir, "runs")
	exe := filepath.Join(dir, "codex")
	testenv.Program(t, exe, "#!/bin/sh\necho x >> '"+runs+"'\nexit 137\n")
	old := codexExecutable
	t.Cleanup(func() { codexExecutable = old; codexVersionCache.at = time.Time{}; codexSeen = seenVersion{} })
	codexSeen = seenVersion{}
	codexExecutable = func() string { return exe }
	for range 3 { // ten minutes apart
		codexVersionCache.at = time.Time{}
		if got := codexVersion(); got != codexClientVersion {
			t.Fatalf("got %s", got)
		}
	}
	if b, _ := os.ReadFile(runs); strings.Count(string(b), "x") != 1 {
		t.Fatalf("the failing codex was run %d times", strings.Count(string(b), "x"))
	}

	pkg := filepath.Join(dir, "node_modules", "@openai", "codex")
	os.MkdirAll(filepath.Join(pkg, "bin"), 0o755)
	os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"version":"0.199.0"}`), 0o644)
	testenv.Program(t, filepath.Join(pkg, "bin", "codex.js"), "#!/bin/sh\necho x >> '"+runs+"'\necho codex-cli 0.199.0\n")
	link := filepath.Join(dir, "bin", "codex")
	os.MkdirAll(filepath.Dir(link), 0o755)
	os.Symlink(filepath.Join(pkg, "bin", "codex.js"), link)
	codexExecutable = func() string { return link }
	codexVersionCache.at = time.Time{}
	if got := codexVersion(); got != "0.199.0" {
		t.Fatalf("npm codex: %s", got)
	}
	if b, _ := os.ReadFile(runs); strings.Count(string(b), "x") != 1 {
		t.Fatal("the npm codex was run")
	}
}

// A magpie with no Codex to ask (in Docker: OoopsHh on X) asks for an
// account's models as a Codex the ChatGPT backend lists GPT-6.2 and
// Ultrafast to, which it does from 0.166.0 on.
func TestCodexFallbackListsUltrafast(t *testing.T) {
	if newerVersion(codexClientVersion, "0.166.0") != codexClientVersion {
		t.Fatalf("models asked for as Codex %s, which is listed no Ultrafast", codexClientVersion)
	}
}

// A model Codex's list names with OpenAI's name written another way
// ("GPT-6.2-Sol", as its models_cache.json has it) reads as OpenAI names
// it, on every page that names it (shangyuan0818 on X: Usage › Requests);
// a name no catalog has stays Codex's, and the user's own is theirs.
func TestCodexModelsNamedAsOpenAINamesThem(t *testing.T) {
	home := signIn(t)
	writeFile(t, filepath.Join(home, ".codex", "models_cache.json"), map[string]any{
		"models": []any{map[string]any{"slug": "gpt-6.2-sol", "display_name": "GPT-6.2-Sol", "visibility": "list", "priority": 1}},
	})
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{"openai": {"models": {
		"gpt-6.2-sol": {"id": "gpt-6.2-sol", "name": "GPT-6.2 Sol"}}}}`), 0o644)
	os.WriteFile(catalog.LabsPath(), []byte(`{
		"openai/gpt-6.2-sol": {"id": "openai/gpt-6.2-sol", "name": "GPT-6.2 Sol"}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"models": [
			{"slug": "gpt-6.2-sol", "display_name": "GPT-6.2-Sol", "visibility": "list", "priority": 1},
			{"slug": "gpt-6.2-luna", "display_name": "GPT-6.2-Luna Preview", "visibility": "list", "priority": 2}]}`))
	}))
	defer fake.Close()
	old := CodexBase
	CodexBase = fake.URL + "/backend-api/codex"
	t.Cleanup(func() { CodexBase = old })

	p, ok := find(All(), "codex")
	if !ok {
		t.Fatal("no codex account")
	}
	// before magpie has fetched the account's list: Codex CLI's cache
	if ms := p.Available(); len(ms) != 1 || ms[0].Name != "GPT-6.2 Sol" {
		t.Errorf("from Codex CLI's cache: %+v", ms)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, m := range p.Available() {
		names[m.ID] = m.Name
	}
	if names["gpt-6.2-sol"] != "GPT-6.2 Sol" || names["gpt-6.2-luna"] != "GPT-6.2-Luna Preview" {
		t.Errorf("names %v", names)
	}
	if n := ShownNames()["codex/gpt-6.2-sol"]; n != "GPT-6.2 Sol" {
		t.Errorf("Usage names codex/gpt-6.2-sol %q", n)
	}
	if err := SetModelName("codex/gpt-6.2-sol", "sol"); err != nil {
		t.Fatal(err)
	}
	if n := ShownNames()["codex/gpt-6.2-sol"]; n != "sol" {
		t.Errorf("the user's name gave way: %q", n)
	}
}

// A model the backend lists as taking audio is listed so (Codex
// rust-v0.177.3's gpt-6.3-astra: text, image, audio), not as text and
// image alone, so the gateway sends it a sound (orfa1017 on X).
func TestCodexModelsKeepAudio(t *testing.T) {
	entry := `{"slug":"gpt-6.3-astra","display_name":"GPT-6.3-Astra","visibility":"list","input_modalities":["text","image","audio"],"context_window":272000,"max_context_window":872000,"supported_reasoning_levels":[{"effort":"low"},{"effort":"persistent"}],"service_tiers":[{"id":"priority","name":"Fast"}]}`
	for name, ms := range map[string][]catalog.Model{
		"codex": parseCodexModels([]byte(`{"models":[` + entry + `]}`)),
		"siwc":  func() []catalog.Model { ms, _ := parseSIWCModels([]byte(`{"models":[` + entry + `]}`)); return ms }(),
	} {
		if len(ms) != 1 || !slices.Equal(ms[0].InputModalities, []string{"text", "image", "audio"}) || !ms[0].Images {
			t.Errorf("%s: %+v, want text, image and audio", name, ms)
		}
		if len(ms) == 1 && (ms[0].Context != 272000 || ms[0].MaxContext != 872000) {
			t.Errorf("%s: window %d/%d, want Codex's 272000/872000", name, ms[0].Context, ms[0].MaxContext)
		}
	}
}
