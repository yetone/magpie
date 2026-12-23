package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// openCodeGoServed sets OpenCode Go up as a user who pasted its key has it,
// on its own list and models.dev's page of 12-22, and gives back every model
// magpie offers for Droid from it.
func openCodeGoServed(t *testing.T) []string {
	t.Helper()
	dir := filepath.Join("..", "provider", "testdata")
	page, err := os.ReadFile(filepath.Join(dir, "modelsdev-opencode-go-2026-12-22.json"))
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	if err := os.WriteFile(catalog.CachePath(), page, 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	body, err := os.ReadFile(filepath.Join(dir, "opencode-go-models-2026-12-22.json"))
	if err != nil {
		t.Fatal(err)
	}
	var list struct{ Data []struct{ ID string } }
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	var live []catalog.Model
	for _, m := range list.Data {
		live = append(live, catalog.Model{ID: m.ID})
	}
	if err := catalog.SaveLive("opencode-go", provider.OpenCodeGoChat, live); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "opencode-go", Name: "OpenCode Go", Preset: "opencode-go", Catalog: "opencode-go", Key: "sk-go",
		Chat: provider.OpenCodeGoChat, Responses: provider.OpenCodeGoChat, Anthropic: provider.OpenCodeGoAnthropic}); err != nil {
		t.Fatal(err)
	}
	var refs []string
	for _, m := range sharedModels("droid") {
		if strings.HasPrefix(m.ID, "opencode-go/") {
			refs = append(refs, m.ID)
		}
	}
	return refs
}

// Every model of OpenCode Go picked for Droid leaves an entry it starts on,
// whatever settings.json was before. VIDDsys39 on X says none did, DeepSeek
// V4.1 Flash among them: this doesn't reproduce it, on the code of then or
// since.
func TestDroidConnectsToEveryOpenCodeGoModel(t *testing.T) {
	for name, before := range map[string]string{
		"no settings.json":   "",
		"empty object":       "{}",
		"the user's own":     droidUser,
		"a BOM and CRLF":     "\ufeff" + strings.ReplaceAll(droidUser, "\n", "\r\n"),
		"comments":           "// Factory CLI settings\n{\n  // theme\n  \"theme\": \"dark\",\n}\n",
		"only an empty list": `{"customModels": [], "sessionDefaultSettings": {"model": "claude-opus-5-5", "reasoningEffort": "high"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, path := droidHome(t)
			refs := openCodeGoServed(t)
			if len(refs) < 20 || !strings.Contains(strings.Join(refs, " ")+" ", "opencode-go/deepseek-v4.1-flash ") {
				t.Fatalf("OpenCode Go offers Droid %v", refs)
			}
			if before != "" {
				if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			a := droid(os.Getenv("HOME"))
			for _, ref := range refs {
				if err := a.Apply("model", "magpie/"+ref); err != nil {
					t.Fatalf("%s: %v", ref, err)
				}
				if v := a.Check(); v != "" {
					t.Errorf("%s: %s", ref, v)
				}
				if d := a.Drift(); d != nil {
					t.Errorf("%s: drift %+v", ref, *d)
				}
				b, _ := os.ReadFile(path)
				if !strings.Contains(string(b), `"id": "`+droidID+ref+`"`) && !strings.Contains(string(b), `"id":"`+droidID+ref+`"`) {
					t.Errorf("%s has no entry in the file\n%s", ref, b)
				}
			}
		})
	}
}
