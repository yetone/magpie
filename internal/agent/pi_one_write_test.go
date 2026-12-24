package agent

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// piFamily are the agents piLikeKeyed makes.
var piFamily = map[string]func(home string) *Agent{"pi": pi, "omo": omo, "prime-agent": primeAgent, "mu": mu, "feynman": feynman}

const piOwnSettings = "{\n  \"defaultProvider\": \"anthropic\",\n  \"defaultModel\": \"claude-sonnet-5\",\n  \"enabledModels\": [\"anthropic/*\"]\n}\n"
const piOwnModels = "{\n  \"providers\": {\n    \"mine\": {\"baseUrl\": \"https://llm.example/v1\", \"api\": \"openai-completions\", \"apiKey\": \"k\", \"models\": [{\"id\": \"glm-4.6\"}]}\n  }\n}\n"

// piConnected is one of them connected over the user's own two files.
func piConnected(t *testing.T, make func(home string) *Agent) (a *Agent, settings, models string) {
	t.Helper()
	home := syncHome(t)
	a = make(home)
	settings, models = filepath.Join(a.Dir, "settings.json"), filepath.Join(a.Dir, "models.json")
	writeFile(t, settings, piOwnSettings)
	writeFile(t, models, piOwnModels)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	if !a.Wired() || a.Check() != "" {
		t.Fatalf("not connected: %s\n%s", a.Check(), readFile(settings))
	}
	return a, settings, models
}

// Disconnect takes the default off magpie before the provider it names, so
// neither file, as the agent may read it between the two writes, names a
// provider that isn't there; and what the user had is back in both.
func TestPiDisconnectDefaultFirst(t *testing.T) {
	for id, make := range piFamily {
		t.Run(id, func(t *testing.T) {
			a, settings, models := piConnected(t, make)
			var order []string
			if err := edit.Filtered(func(p string, data []byte) []byte {
				if n := filepath.Base(p); n == "settings.json" || n == "models.json" {
					order = append(order, n)
				}
				return data
			}, a.Disconnect); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(order, []string{"settings.json", "models.json"}) {
				t.Errorf("wrote %v, want settings.json and then models.json, once each", order)
			}
			for path, own := range map[string]string{settings: piOwnSettings, models: piOwnModels} {
				if got := readFile(path); got != own {
					t.Errorf("%s is\n%s", filepath.Base(path), got)
				}
				if _, err := os.Stat(path + ".before-magpie"); !os.IsNotExist(err) {
					t.Errorf("%s.before-magpie is left: %v", filepath.Base(path), err)
				}
			}
		})
	}
}

// A Disconnect that can't write models.json leaves the agent connected as
// it was, both files and what it needs to give back the user's own, and
// the next one does it.
func TestPiDisconnectFailsWhole(t *testing.T) {
	for id, make := range piFamily {
		t.Run(id, func(t *testing.T) {
			a, settings, models := piConnected(t, make)
			on := map[string]string{settings: readFile(settings), models: readFile(models)}
			injected, err := failRestoreOnce(t, models, `"mine"`, a.Disconnect)
			if !injected || err == nil {
				t.Fatalf("the write failed: %v; Disconnect said %v", injected, err)
			}
			if strings.Contains(err.Error(), "\x00") {
				t.Errorf("the error names a file in memory: %q", err)
			}
			for path, was := range on {
				if got := readFile(path); got != was {
					t.Errorf("%s is\n%s\nwas\n%s", filepath.Base(path), got, was)
				}
			}
			if !a.Wired() || a.Check() != "" {
				t.Errorf("not connected any more: %q", a.Check())
			}
			if err := a.Disconnect(); err != nil {
				t.Fatal(err)
			}
			for path, own := range map[string]string{settings: piOwnSettings, models: piOwnModels} {
				if got := readFile(path); got != own {
					t.Errorf("%s is\n%s", filepath.Base(path), got)
				}
			}
		})
	}
}

// A settings.json Pi saves after magpie has written it, while models.json
// can't be, isn't put back to what it was before: what Pi saved stays, the
// row stays connected and says so, and the next Disconnect does the rest.
func TestPiDisconnectLeavesWhatPiSaved(t *testing.T) {
	for id, make := range piFamily {
		t.Run(id, func(t *testing.T) {
			a, settings, models := piConnected(t, make)
			on := readFile(models)
			saved := ""
			injected, err := failWriteWhile(t, models, `"mine"`, func() {
				saved = strings.Replace(readFile(settings), "{\n", "{\n  \"theme\": \"dark\",\n", 1)
				writeFile(t, settings, saved)
			}, a.Disconnect)
			var left *edit.LeftError
			if !injected || !errors.As(err, &left) || left.Err != nil || left.Path != settings {
				t.Fatalf("the write failed: %v; Disconnect said %v", injected, err)
			}
			if got := readFile(settings); got != saved || !strings.Contains(got, "dark") {
				t.Errorf("settings.json is\n%s\nPi saved\n%s", got, saved)
			}
			if got := readFile(models); got != on {
				t.Errorf("models.json is\n%s\nwas\n%s", got, on)
			}
			if !a.Wired() {
				t.Error("the row says it is disconnected")
			}
			if err := a.Disconnect(); err != nil {
				t.Fatal(err)
			}
			if got, want := readFile(settings), strings.Replace(piOwnSettings, "{\n", "{\n  \"theme\": \"dark\",\n", 1); got != want {
				t.Errorf("after the next Disconnect settings.json is\n%s\nwant\n%s", got, want)
			}
			if got := readFile(models); got != piOwnModels {
				t.Errorf("after the next Disconnect models.json is\n%s", got)
			}
		})
	}
}

// A provider added to models.json while settings.json, the first of the
// two, is written is still there after Disconnect.
func TestPiDisconnectKeepsWhatIsSavedInTheSecondFile(t *testing.T) {
	for id, make := range piFamily {
		t.Run(id, func(t *testing.T) {
			a, settings, models := piConnected(t, make)
			real, err := filepath.EvalSymlinks(settings)
			if err != nil {
				t.Fatal(err)
			}
			const added = `{"baseUrl":"https://two.example/v1","api":"openai-completions","apiKey":"k2","models":[{"id":"m2"}]}`
			saved := false
			err = edit.Filtered(func(p string, data []byte) []byte {
				if p == real && !saved {
					saved = true
					var doc map[string]map[string]json.RawMessage
					if err := json.Unmarshal([]byte(readFile(models)), &doc); err != nil {
						t.Error(err)
					}
					doc["providers"]["two"] = json.RawMessage(added)
					b, _ := json.Marshal(doc)
					writeFile(t, models, string(b))
				}
				return data
			}, a.Disconnect)
			if !saved || err != nil {
				t.Fatalf("saved %v; Disconnect said %v", saved, err)
			}
			if got := readFile(settings); got != piOwnSettings {
				t.Errorf("settings.json is\n%s", got)
			}
			want := strings.Replace(piOwnModels, "\n  }\n}", ",\n\"two\": "+added+"}}", 1)
			if got := readFile(models); !sameJSONText(t, got, want) {
				t.Errorf("models.json is\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// A models.json that is a link to a file not made yet, in a dotfiles
// folder say, is still that link after Disconnect, and its file one the
// agent reads.
func TestPiDisconnectKeepsALink(t *testing.T) {
	home := syncHome(t)
	a := pi(home)
	link, real := filepath.Join(a.Dir, "models.json"), filepath.Join(home, "dotfiles", "models.json")
	for _, d := range []string{a.Dir, filepath.Dir(real)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if !edit.IsLink(link) {
		t.Error("the link is gone")
	}
	b, err := edit.Read(real)
	var now any
	if err != nil || json.Unmarshal(b, &now) != nil || !emptyJSON(now) {
		t.Errorf("its file is %q (%v)", b, err)
	}
	if _, err := os.Stat(a.Path); !os.IsNotExist(err) {
		t.Errorf("settings.json, which wasn't there: %v", err)
	}
}
