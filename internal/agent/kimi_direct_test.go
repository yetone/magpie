package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// Kimi Code's own models go to their vendor, never through magpie, so
// they are Direct (yingxianyu on X: a lead on Kimi Code's own K3 Pro was
// missing from Routing, and nothing in the picker said why): its sign-in's
// to Kimi, a provider of the user's own to its base_url's host, Kimi when
// it has none. magpie's own are not.
func TestKimiOwnModelsAreDirect(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(p, []byte(`default_model = "kimi-code/k3.1-pro"

[providers.mine]
type = "openai"
base_url = "https://llm.example.com/v1"
api_key = "k"

[providers."my relay"]
type = "openai"
base_url = "https://relay.example.org/v1"
api_key = "k"

[providers.bare]
type = "kimi"
api_key = "k"

[models."kimi-code/k3.1-pro"]
provider = "managed:kimi-code"
model = "k3.1-pro"

[models.ours]
provider = "mine"
model = "glm-5"

[models.relayed]
provider = "my relay"
model = "glm-5"

[models.plain]
provider = "bare"
model = "kimi-k2"

[models."magpie/v/glm"]
provider = "magpie"
model = "v/glm"
`), 0o600)
	want := map[string]string{
		"kimi-code/k3.1-pro": "Kimi",
		"ours":               "llm.example.com",
		"relayed":            "relay.example.org",
		"plain":              "Kimi",
		"gone":               "Kimi", // the current one, no table left
	}
	got := map[string]string{}
	for _, o := range kimiOwnOptions(p, "gone") {
		got[o.Value] = o.Direct
	}
	for v, d := range want {
		if got[v] != d {
			t.Errorf("%s: Direct %q, want %q", v, got[v], d)
		}
	}
	if _, ok := got["magpie/v/glm"]; ok {
		t.Error("magpie's own model listed as Kimi's")
	}
}
