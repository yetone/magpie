package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
)

// dx25Custom is the provider table of the user's own that Dx25's
// config.toml had before magpie (the stash noted it, codex.filed_tables
// ["custom"]): it stays through every Connect and Disconnect.
const dx25Custom = "[model_providers.custom]\nname = \"custom\"\nbase_url = \"https://relay.example/v1\"\nwire_api = \"responses\"\nrequires_openai_auth = true\n"

// dx25MagpieTable is magpie's table as Dx25's config.toml still had it
// after the Disconnect, byte for byte.
const dx25MagpieTable = "[model_providers.magpie]\nname = \"magpie\"\nbase_url = \"http://127.0.0.1:3425/v1\"\nwire_api = \"responses\"\nexperimental_bearer_token = \"magpie\"\nhttp_headers = { \"x-openai-actor-authorization\" = \"magpie\" }\nrequires_openai_auth = true\n"

// dx25Magpie2 is the provider Dx25 then added in the Codex app's own
// "custom model provider" (Codex Desktop 26.1215), named magpie: the
// app found magpie's table still there and gave it the id magpie-2,
// with only name, base_url and wire_api.
const dx25Magpie2 = "[model_providers.magpie-2]\nname = \"magpie\"\nbase_url = \"http://127.0.0.1:3425\"\nwire_api = \"responses\"\n"

// Dx25 on Discord (Windows, Codex 0.179.0): Disconnect left magpie's
// [model_providers.magpie] in config.toml, so the provider Dx25 made in
// the Codex app afterwards was given the id magpie-2. Disconnect takes
// magpie's table out once no thread of Codex's is on magpie, with the
// keys magpie set at the top and magpie's applied record; the user's own
// tables stay as they are.
func TestCodexDisconnectTakesMagpiesTableOut(t *testing.T) {
	home, read := codexHome(t, chatGPTAuth, "model = \"gpt-5.5\"\n\n"+dx25Custom)
	dir := filepath.Join(home, ".codex")
	path := filepath.Join(dir, "config.toml")
	codexThreads(t, dir, "openai")
	cx := codex(home)
	if c, err := cx.ConnectHow(); err != nil || c.How != "joined" {
		t.Fatalf("connect: %+v %v", c, err)
	}
	if err := cx.Apply("model", "fake/m1"); err != nil {
		t.Fatal(err)
	}
	if tb, _ := edit.GetTOMLTable(path, "model_providers.magpie"); tb["experimental_bearer_token"] == "" || tb["requires_openai_auth"] != "true" {
		t.Fatalf("connected, magpie's table is not as Dx25's was: %v\n%s", tb, read())
	}
	if _, ok := appliedLoad()["codex"]; !ok {
		t.Fatal("connected with no applied record")
	}
	if err := cx.Leave(); err != nil {
		t.Fatal(err)
	}
	cfg := read()
	if strings.Contains(cfg, "[model_providers.magpie") || strings.Contains(cfg, "openai_base_url") ||
		strings.Contains(cfg, "model_catalog_json") || strings.Contains(cfg, "model_provider =") || strings.Contains(cfg, "fake/m1") {
		t.Fatalf("disconnected, magpie's left in config.toml:\n%s", cfg)
	}
	if !strings.Contains(cfg, dx25Custom) {
		t.Fatalf("disconnected, the user's custom table changed:\n%s", cfg)
	}
	if rec, ok := appliedLoad()["codex"]; ok {
		t.Fatalf("disconnected, the applied record stays: %+v", rec)
	}
	// and Codex's own provider, made afterwards under the id magpie, is
	// the user's: nothing of magpie's comes back over it
	user := "[model_providers.magpie]\nname = \"magpie\"\nbase_url = \"http://127.0.0.1:3425\"\nwire_api = \"responses\"\n"
	os.WriteFile(path, []byte(cfg+"\n"+user), 0o644)
	if err := codex(home).Sync(); err != nil {
		t.Fatal(err)
	}
	if got := read(); !strings.Contains(got, user) {
		t.Fatalf("a sync wrote over the user's own magpie table:\n%s", got)
	}
}

// Dx25's config.toml as it was when reported: disconnected, magpie's
// table left behind, and Codex on magpie-2, the provider the Codex app
// made. The next sync takes magpie's table out; magpie-2, custom and
// model_provider stay as they are, and so they do through a Connect and
// a Disconnect after.
func TestCodexLeftTableGoesAtTheNextSync(t *testing.T) {
	home, read := codexHome(t, chatGPTAuth, "model = \"gpt-5.5\"\nmodel_provider = \"magpie-2\"\n\n"+dx25Custom+"\n"+dx25MagpieTable+"\n"+dx25Magpie2)
	dir := filepath.Join(home, ".codex")
	codexThreads(t, dir, "openai", "magpie-2")
	stash(map[string]string{"codex" + disconnectedKey: "1", "codex.filed_tables": `["custom"]`})
	cx := codex(home)
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	cfg := read()
	if strings.Contains(cfg, "[model_providers.magpie]") || strings.Contains(cfg, "experimental_bearer_token") {
		t.Fatalf("disconnected, magpie's table stays:\n%s", cfg)
	}
	if !strings.Contains(cfg, dx25Custom) || !strings.Contains(cfg, dx25Magpie2) || !strings.Contains(cfg, `model_provider = "magpie-2"`) {
		t.Fatalf("the user's own changed:\n%s", cfg)
	}
}

// A thread Codex still has on magpie (one the app held open as Codex
// left magpie, which bringBack moves once it is let go; here its rollout
// isn't on disk, so it can't move) needs magpie's table to load its
// config: the table stays while one is left, and goes with the last.
func TestCodexTableStaysForAThreadOnMagpie(t *testing.T) {
	home, read := codexHome(t, chatGPTAuth, "model = \"gpt-5.5\"\n\n"+dx25MagpieTable)
	dir := filepath.Join(home, ".codex")
	codexThreads(t, dir, "magpie")
	stash(map[string]string{"codex" + disconnectedKey: "1"})
	if err := codex(home).Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, dx25MagpieTable) {
		t.Fatalf("a thread is on magpie, and its table went:\n%s", cfg)
	}
	os.Remove(filepath.Join(dir, "state_5.sqlite"))
	codexThreads(t, dir, "openai")
	if err := codex(home).Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); strings.Contains(cfg, "[model_providers.magpie]") {
		t.Fatalf("no thread is on magpie, and its table stays:\n%s", cfg)
	}
}

// A [model_providers.magpie] of the user's own, as the Codex app writes
// one (no magpie key), is written over by a Connect, as Codex's threads
// on magpie need magpie's; the Disconnect puts it back as it was.
func TestCodexUsersMagpieTableBackAfterDisconnect(t *testing.T) {
	user := "[model_providers.magpie]\nname = \"magpie\"\nbase_url = \"http://127.0.0.1:3425\"\nwire_api = \"responses\"\n"
	home, read := codexHome(t, chatGPTAuth, "model = \"gpt-5.5\"\n\n"+dx25Custom+"\n"+user)
	codexThreads(t, filepath.Join(home, ".codex"), "openai")
	cx := codex(home)
	if c, err := cx.ConnectHow(); err != nil || c.How != "joined" {
		t.Fatalf("connect: %+v %v", c, err)
	}
	if cfg := read(); !strings.Contains(cfg, "experimental_bearer_token") {
		t.Fatalf("connected without magpie's table:\n%s", cfg)
	}
	if err := cx.Leave(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, user) || strings.Contains(cfg, "experimental_bearer_token") || !strings.Contains(cfg, dx25Custom) {
		t.Fatalf("disconnected, the user's magpie table isn't as it was:\n%s", cfg)
	}
}

// Codex never connected, and a provider the user made in the Codex app
// under the id magpie, at magpie's gateway: a Sync leaves it as the user
// wrote it, signed in to ChatGPT or not (authStale no longer writes
// magpie's table over it for requires_openai_auth).
func TestCodexSyncLeavesUsersMagpieTable(t *testing.T) {
	user := "[model_providers.magpie]\nname = \"magpie\"\nbase_url = \"http://127.0.0.1:3425\"\nwire_api = \"responses\"\n"
	home, read := codexHome(t, chatGPTAuth, "model = \"gpt-5.5\"\nmodel_provider = \"magpie\"\n\n"+user)
	codexThreads(t, filepath.Join(home, ".codex"), "magpie")
	if err := codex(home).Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, user) || strings.Contains(cfg, "experimental_bearer_token") {
		t.Fatalf("a sync wrote over the user's own magpie table:\n%s", cfg)
	}
}

func TestCodexDisconnectRestoresProviderTree(t *testing.T) {
	const parent = "[model_providers.magpie]\nname = \"magpie\"\nbase_url = \"https://example.org\"\n"
	const other = "[model_providers.other]\nname = \"neighbor\"\n"
	for name, extra := range map[string]string{
		"inline": "query_params = { api-version = \"2025-04-01\" }\n",
		"subtables": `[model_providers.magpie.query_params]
api-version = "2025-04-01"
[model_providers.magpie.http_headers]
X-Test = "kept"
[model_providers.magpie.extra.nested]
value = 3
`,
	} {
		t.Run(name, func(t *testing.T) {
			home, read := codexHome(t, chatGPTAuth, parent+extra+other)
			codexThreads(t, filepath.Join(home, ".codex"), "openai")
			cx := codex(home)
			if c, err := cx.ConnectHow(); err != nil || c.How != "joined" {
				t.Fatalf("connect: %+v %v", c, err)
			}
			if err := cx.Leave(); err != nil {
				t.Fatal(err)
			}
			cfg := read()
			for _, block := range []string{parent, extra, other} {
				if strings.Count(cfg, block) != 1 {
					t.Errorf("want one %q in:\n%s", block, cfg)
				}
			}
		})
	}
}

func TestCodexDisconnectRestoresLegacyProvider(t *testing.T) {
	home, read := codexHome(t, chatGPTAuth, dx25Custom)
	codexThreads(t, filepath.Join(home, ".codex"), "openai")
	cx := codex(home)
	if c, err := cx.ConnectHow(); err != nil || c.How != "joined" {
		t.Fatalf("connect: %+v %v", c, err)
	}
	stash(map[string]string{codexTableWasKey: `{"Text":"name = 'legacy'","Table":true}`})
	if err := cx.Leave(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, "[model_providers.magpie]\nname = 'legacy'") || stashLoad()[codexTableWasKey] != "" {
		t.Fatalf("legacy snapshot not restored and cleared:\n%s", cfg)
	}
}

func TestCodexDisconnectImplicitProvider(t *testing.T) {
	const child = "[model_providers.magpie.query_params]\napi-version = 'v1'\n"
	home, read := codexHome(t, chatGPTAuth, child)
	codexThreads(t, filepath.Join(home, ".codex"), "openai")
	cx := codex(home)
	if _, err := cx.ConnectHow(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "[model_providers.magpie]") {
		t.Fatal("missing managed provider")
	}
	if err := cx.Leave(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); strings.TrimSpace(cfg) != strings.TrimSpace(child) {
		t.Fatalf("want only the original child table, got:\n%s", cfg)
	}
}

func TestCodexProviderStashFailure(t *testing.T) {
	home, read := codexHome(t, chatGPTAuth, "[model_providers.magpie]\nname = 'original'\n")
	codexThreads(t, filepath.Join(home, ".codex"), "openai")
	before := read()
	if err := os.MkdirAll(stashPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := codex(home).ConnectHow(); err == nil || !strings.Contains(err.Error(), "save provider snapshot") {
		t.Errorf("expected snapshot failure, got %v", err)
	}
	if got := read(); got != before {
		t.Fatalf("config changed: %q -> %q", before, got)
	}
}
