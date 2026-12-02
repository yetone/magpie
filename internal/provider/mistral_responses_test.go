package provider

import (
	"testing"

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
	// another vendor's key provider is as it was
	o := Provider{ID: "o", Key: "studio", Responses: "https://relay.example/v1"}
	if !o.SocketByDefault() || !o.CarriesCompaction() {
		t.Errorf("another relay: socket %v, compaction %v", o.SocketByDefault(), o.CarriesCompaction())
	}
}
