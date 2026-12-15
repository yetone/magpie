package provider

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// The Mistral preset has Mistral's Responses API beside its Chat
// Completions (uk.jent on Discord), and a provider saved from it before
// gets it where its Chat is Mistral's own; one pointed elsewhere keeps
// what it has.
func TestMistralResponsesFilled(t *testing.T) {
	if p := Preset("mistral"); p == nil || p.Responses != mistralBase || p.Chat != mistralBase {
		t.Fatalf("preset Chat %q Responses %q, want both %q", p.Chat, p.Responses, mistralBase)
	}
	for _, c := range []struct {
		name string
		in   Provider
		want string
	}{
		{"saved before", Provider{ID: "m", Preset: "mistral", Key: "k", Chat: "https://api.mistral.ai/v1"}, mistralBase},
		{"saved with a slash", Provider{ID: "m", Preset: "mistral", Key: "k", Chat: "https://api.mistral.ai/v1/"}, mistralBase},
		{"another address", Provider{ID: "m", Preset: "mistral", Key: "k", Chat: "https://proxy.example/v1"}, ""},
		{"another preset", Provider{ID: "m", Preset: "deepseek", Key: "k", Chat: "https://api.mistral.ai/v1"}, ""},
		{"its own", Provider{ID: "m", Preset: "mistral", Key: "k", Chat: "https://api.mistral.ai/v1", Responses: "https://proxy.example/v1"}, "https://proxy.example/v1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := normalize(c.in).Responses; got != c.want {
				t.Fatalf("Responses %q, want %q", got, c.want)
			}
		})
	}
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := Save(Provider{ID: "mis", Name: "Mistral", Preset: "mistral", Key: "k", Chat: mistralBase, Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	if p, err := Find("mis"); err != nil || p.Responses != mistralBase {
		t.Fatalf("found %+v, %v; want its Responses filled", p, err)
	}
}

// Only a key whoami has told as a Studio key's has the Responses API: a
// Vibe key's requests stay on Chat, where they carry call_source, and a
// key not placed yet is held to Chat as before. Mistral's has no socket, keeps
// no response and carries no Codex compaction.
func TestMistralResponsesBase(t *testing.T) {
	defer MistralKeyKindForTest("studio", mistralAPIKey)()
	defer MistralKeyKindForTest("vibe", mistralChatKey)()
	for _, c := range []struct {
		key  string
		want string
	}{{"studio", mistralBase}, {"vibe", ""}, {"unplaced", ""}} {
		p := normalize(Provider{ID: "m", Preset: "mistral", Key: c.key, Chat: mistralBase})
		if got := p.Base(Responses); got != c.want {
			t.Errorf("%s key: Responses base %q, want %q", c.key, got, c.want)
		}
		if got := p.Base(Chat); got != mistralBase {
			t.Errorf("%s key: Chat base %q", c.key, got)
		}
		if p.TakesSocket() || p.SocketByDefault() || p.CarriesCompaction() {
			t.Errorf("%s key: socket %v %v, compaction %v; Mistral has neither", c.key, p.TakesSocket(), p.SocketByDefault(), p.CarriesCompaction())
		}
		if p.Socket = SocketOn; func() bool { _, ok := p.socketAt(); return ok }() {
			t.Errorf("%s key: a socket turned on is used", c.key)
		}
	}
	// another vendor's key provider is as it was: a relay takes the
	// socket once ticked (unset it is HTTP, #10309), OpenAI's own by default
	o := Provider{ID: "o", Key: "studio", Responses: "https://relay.example/v1"}
	if !o.TakesSocket() || !o.CarriesCompaction() {
		t.Errorf("another relay: socket %v, compaction %v", o.TakesSocket(), o.CarriesCompaction())
	}
	if oa := (Provider{ID: "oa", Key: "studio", Responses: "https://api.openai.com/v1"}); !oa.SocketByDefault() {
		t.Error("OpenAI's own API: no socket by default")
	}
}

// A model of the Mistral preset set to be asked on Responses, from the
// editor's Save or SetModelAPI, has its key's kind asked of whoami first
// (uk.jent on Discord: right after a restart magpie knew no key's kind,
// so a Studio key was told to add a Responses URL under More endpoints).
// A Studio key's is saved; a Vibe key's is refused with why, its
// requests staying on Chat Completions, and so is a key whoami couldn't
// tell, nothing written for either; no refusal names More endpoints.
func TestMistralModelAPIAsksTheKind(t *testing.T) {
	prefsHome(t)
	for _, c := range []struct {
		key, reply string
		code       int
		want       string // "" saved, else in the refusal
	}{
		{"restart-studio-k", `{"plan_type":"API","plan_name":"SCALE"}`, 200, ""},
		{"restart-vibe-k", `{"plan_type":"CHAT","plan_name":"INDIVIDUAL"}`, 200, "Mistral Vibe key"},
		{"restart-down-k", "busy", 503, "isn't known yet"},
	} {
		t.Run(c.key, func(t *testing.T) {
			forgetMistralKey(t, c.key)
			var asks atomic.Int32
			stubMistralWhoami(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/vibe/whoami" || r.Header.Get("Authorization") != "Bearer "+c.key {
					t.Errorf("asked %s %s", r.URL.Path, r.Header.Get("Authorization"))
				}
				asks.Add(1)
				w.WriteHeader(c.code)
				w.Write([]byte(c.reply))
			})
			id := strings.TrimSuffix(c.key, "-k")
			if err := Save(Provider{ID: id, Name: "Mistral", Preset: "mistral", Key: c.key, Chat: mistralBase, Models: []string{"mistral-medium-latest"}}); err != nil {
				t.Fatal(err)
			}
			api := string(Responses)
			err := SetModelPrefs(id, map[string]ModelPref{"mistral-medium-latest": {API: &api}})
			got := settings.Load().ModelAPIs[id+"/mistral-medium-latest"]
			if c.want == "" {
				if err != nil || got != api {
					t.Fatalf("Studio key: %v, saved %q; want responses saved", err, got)
				}
				p, _ := Find(id)
				if a, ok := p.ModelAPI("mistral-medium-latest"); !ok || a != Responses {
					t.Fatalf("Studio key's model asked on %q %v", a, ok)
				}
			} else {
				if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "More endpoints") || got != "" {
					t.Fatalf("refusal %v, saved %q; want %q and nothing saved", err, got, c.want)
				}
				if c.code == 200 && !strings.Contains(err.Error(), "Chat Completions") {
					t.Fatalf("a Vibe key's refusal doesn't say where its requests go: %v", err)
				}
			}
			if n := asks.Load(); n != 1 {
				t.Fatalf("whoami asked %d times, want once", n)
			}
		})
	}
}
