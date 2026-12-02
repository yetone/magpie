package agent

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// #8316: the protocol magpie writes for its provider went through
// theirsKept, where magpie's value wins, so one set there by hand (Chat
// moved to Responses, as Pi's users did) was written back by the next
// sync. Each of these agents keeps one magpie never wrote, through a sync
// that rewrites the block and through its field set again; one taken out
// is magpie's again, and so is a Messages one, which the gateway serves at
// its root, not at the /v1 magpie writes beside it.
func TestAProtocolSetByHandStays(t *testing.T) {
	const model = "magpie/relay/glm-4.6"
	modelField := func(a *Agent) func() error {
		return func() error { return a.Field("model").Set(model) }
	}
	for _, c := range []struct {
		name string
		// wire is the agent in home, the file its provider is in, and
		// what connects it to magpie
		wire         func(t *testing.T, home string) (a *Agent, file string, connect func() error)
		key, field   string
		ours, theirs string
		// offV1 is a protocol the agent takes that the gateway doesn't
		// serve at /v1 ("" for the Pi files, whose rule is piAPIsKept's)
		offV1 string
	}{
		{name: "crush", key: "providers.magpie", field: "type", ours: "openai", theirs: "openai-compat", offV1: "anthropic",
			wire: func(t *testing.T, home string) (*Agent, string, func() error) {
				t.Setenv("XDG_DATA_HOME", "")
				a := crush(home, filepath.Join(home, ".config"))
				return a, a.Path, modelField(a)
			}},
		{name: "mothx", key: "providers.magpie", field: "api", ours: "openai-chat", theirs: "openai-responses", offV1: "anthropic-messages",
			wire: func(t *testing.T, home string) (*Agent, string, func() error) {
				t.Setenv("MOTHX_DIR", filepath.Join(home, "mx"))
				a := mothx(home)
				writeFile(t, a.Path, mothxDefault(home))
				return a, a.Path, a.Connect
			}},
		{name: "oi", key: "providers.magpie", field: "api", ours: "openai-completions", theirs: "openai-responses", offV1: "anthropic-messages",
			wire: func(t *testing.T, home string) (*Agent, string, func() error) {
				a := oi(filepath.Join(home, ".config"))
				return a, a.Path, modelField(a)
			}},
		{name: "pencil", key: "providers.magpie", field: "api", ours: "openai-completions", theirs: "openai-responses",
			wire: func(t *testing.T, home string) (*Agent, string, func() error) {
				a := pencil(home)
				return a, a.Path, func() error { return a.Field("provider").Set(magpieID) }
			}},
		{name: "qoder", key: "providers.magpie", field: "protocol", ours: "openai", theirs: "openai-responses", offV1: "anthropic",
			wire: func(t *testing.T, home string) (*Agent, string, func() error) {
				t.Setenv("QODER_CONFIG_DIR", "")
				a := qoder(home)
				return a, a.Path, modelField(a)
			}},
		{name: "qoder-cn", key: "providers.magpie", field: "protocol", ours: "openai", theirs: "openai-responses", offV1: "anthropic",
			wire: func(t *testing.T, home string) (*Agent, string, func() error) {
				t.Setenv("QODERCN_CONFIG_DIR", "")
				a := qoderCN(home)
				return a, a.Path, modelField(a)
			}},
		{name: "stepcode", key: "providers.magpie", field: "api", ours: "openai-completions", theirs: "openai-responses",
			wire: func(t *testing.T, home string) (*Agent, string, func() error) {
				t.Setenv("STEP_CODING_AGENT_DIR", "")
				t.Setenv("STEPCODE_CONFIG_DIR", "")
				a := stepcode(home)
				return a, filepath.Join(home, ".stepcode", "models.json"), func() error { return a.Apply("model", model) }
			}},
		{name: "commandcode", key: "provider.magpie", field: "api", ours: "openai-completions", theirs: "openai-responses", offV1: "anthropic-messages",
			wire: func(t *testing.T, home string) (*Agent, string, func() error) {
				a := commandCode(home)
				return a, filepath.Join(home, ".commandcode", "providers.json"), modelField(a)
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := syncHome(t)
			a, file, connect := c.wire(t, home)
			at := c.key + "." + c.field
			is := func(when, want string) {
				t.Helper()
				if got, _ := edit.GetJSON(file, at); got != want {
					t.Fatalf("%s: %s = %q, want %q\n%s", when, at, got, want, readFile(file))
				}
			}
			sync := func() {
				t.Helper()
				if err := a.Sync(); err != nil {
					t.Fatal(err)
				}
			}
			if err := connect(); err != nil {
				t.Fatal(err)
			}
			is("connected", c.ours)

			// set by hand, as the user would in the agent's own file
			if err := edit.SetJSON(file, edit.KV{Path: at, Value: c.theirs}); err != nil {
				t.Fatal(err)
			}
			sync()
			is("after a sync", c.theirs)
			// a provider added since, so the next sync writes the block anew
			if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"pro"}}); err != nil {
				t.Fatal(err)
			}
			sync()
			if !strings.Contains(readFile(file), "deepseek/pro") {
				t.Fatalf("the sync left the new model out:\n%s", readFile(file))
			}
			is("after a sync that wrote the block", c.theirs)
			if err := connect(); err != nil {
				t.Fatal(err)
			}
			is("after its field was set again", c.theirs)

			// taken out by hand: magpie's again
			if err := edit.DelJSON(file, at); err != nil {
				t.Fatal(err)
			}
			sync()
			is("with none in the file", c.ours)

			if c.offV1 == "" {
				return
			}
			if err := edit.SetJSON(file, edit.KV{Path: at, Value: c.offV1}); err != nil {
				t.Fatal(err)
			}
			sync()
			is("after a sync with "+c.offV1+" set by hand", c.ours)
		})
	}
}

// StepCode's models.json is Pi's, each model with an api of its own: one
// set by hand stays with its baseUrl, as in Pi's (pi_api_kept.go), and a
// Chat model left on a provider the user moved to Responses says strict.
func TestStepCodeKeepsAModelsAPISetByHand(t *testing.T) {
	home := syncHome(t)
	t.Setenv("STEP_CODING_AGENT_DIR", "")
	t.Setenv("STEPCODE_CONFIG_DIR", "")
	a := stepcode(home)
	if err := a.Apply("model", "magpie/relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, ".stepcode", "models.json")
	get := func(k string) string { v, _ := edit.GetJSON(file, "providers.magpie."+k); return v }
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := edit.SetJSON(file, edit.KV{Path: "providers.magpie.models.0.api", Value: "anthropic-messages"},
		edit.KV{Path: "providers.magpie.models.0.baseUrl", Value: "http://127.0.0.1:9/"}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
	}
	if got, url := get("models.0.api"), get("models.0.baseUrl"); got != "anthropic-messages" || url != "http://127.0.0.1:9/" {
		t.Fatalf("a model's api set by hand = %q at %q, want anthropic-messages at the user's baseUrl\n%s", got, url, readFile(file))
	}
	if err := edit.DelJSON(file, "providers.magpie.models.0.api", "providers.magpie.models.0.baseUrl"); err != nil {
		t.Fatal(err)
	}
	if err := edit.SetJSON(file, edit.KV{Path: "providers.magpie.api", Value: "openai-responses"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if _, has := edit.GetJSON(file, "providers.magpie.models.0.api"); has {
		t.Fatalf("a model's api came back\n%s", readFile(file))
	}
	if got := get("models.0.compat.supportsStrictMode"); get("api") != "openai-responses" || got != "true" {
		t.Fatalf("api %q, a model on it has compat.supportsStrictMode %q, want the user's openai-responses and true\n%s", get("api"), got, readFile(file))
	}
}

// Pencil's models.json is Pi's too, read by Pi's agent: a model left on a
// provider the user moved to Responses says strict there, as in Pi's own
// file (#3055), and no longer once the api is magpie's again.
func TestPencilOnResponsesByHandSaysStrict(t *testing.T) {
	home := syncHome(t)
	a := pencil(home)
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	get := func(k string) string { v, _ := edit.GetJSON(a.Path, "providers.magpie."+k); return v }
	if _, has := edit.GetJSON(a.Path, "providers.magpie.models.0.compat.supportsStrictMode"); has || get("api") != "openai-completions" {
		t.Fatalf("on magpie's api %q a model says strict\n%s", get("api"), readFile(a.Path))
	}
	if err := edit.SetJSON(a.Path, edit.KV{Path: "providers.magpie.api", Value: "openai-responses"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := get("models.0.compat.supportsStrictMode"); get("api") != "openai-responses" || got != "true" {
		t.Fatalf("api %q, a model on it has compat.supportsStrictMode %q, want the user's openai-responses and true\n%s", get("api"), got, readFile(a.Path))
	}
	// put back by hand: magpie's again, and strict goes with it
	if err := edit.SetJSON(a.Path, edit.KV{Path: "providers.magpie.api", Value: "openai-completions"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if _, has := edit.GetJSON(a.Path, "providers.magpie.models.0.compat.supportsStrictMode"); has || get("api") != "openai-completions" {
		t.Fatalf("back on %q a model still says strict\n%s", get("api"), readFile(a.Path))
	}
}

// protocolKept keeps only a name of served the file has in the field: a
// value of another type, null or "" there is magpie's.
func TestProtocolKeptTakesOnlyAName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.json")
	block := func() any { return map[string]any{"api": "openai-chat", "x": 1} }
	for _, c := range []struct{ file, want string }{
		{`{"p":{"api":"openai-responses"}}`, "openai-responses"},
		{`{"p":{"api":5}}`, "openai-chat"},
		{`{"p":{"api":null}}`, "openai-chat"},
		{`{"p":{"api":""}}`, "openai-chat"},
		{`{"p":{"api":["openai-responses"]}}`, "openai-chat"},
		{`{"p":{"api":"anthropic-messages"}}`, "openai-chat"},
		{`{"p":{}}`, "openai-chat"},
	} {
		writeFile(t, path, c.file)
		got, _ := protocolKept(path, "p", "api", mothxServed, block)().(map[string]any)
		if got["api"] != c.want {
			t.Errorf("file %s: api = %v, want %q", c.file, got["api"], c.want)
		}
	}
}
