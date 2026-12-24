package gateway

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// A routing group's chats never go to its embedding, rerank, speech or
// transcription members: a provider whose fetched list has such models
// alone, or none fetched, had them asked at /v1/chat/completions once the
// group's chat model was busy, as TestChatGroupSkipsImageAndVideoMembers
// says of image and video ones. Their own routes still ask them. What says
// a model is one: its row in the provider's list, its name, or the user.
func TestChatGroupSkipsEmbeddingAndAudioMembers(t *testing.T) {
	kinds := []string{catalog.ServesEmbedding, catalog.ServesRerank, catalog.ServesSpeech, catalog.ServesTranscription}
	for _, c := range []struct {
		name   string
		models []string // one of each of kinds
		live   bool
		marked bool // speech and transcription said so by the user
	}{
		{"its list says", []string{"vectors", "sorter", "reader", "ears"}, true, false},
		{"its name says", []string{"embed-1", "rerank-1", "tts-1", "whisper-1"}, false, false},
		{"the user says", []string{"embed-1", "rerank-1", "voice-9", "ears-9"}, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			v := &modelsAsked{busy: map[string]bool{"Hy4-Flash": true}}
			up := httptest.NewServer(v)
			t.Cleanup(up.Close)
			for _, p := range []provider.Provider{
				{ID: "talk", Name: "Talk", Key: "k", Chat: up.URL + "/v1", Models: []string{"Hy4-Flash"}},
				{ID: "vec", Name: "Vec", Key: "k", Chat: up.URL + "/v1"},
			} {
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
			}
			members := []string{"talk/Hy4-Flash"}
			var rows []catalog.Model
			for i, m := range c.models {
				members = append(members, "vec/"+m)
				row := catalog.Model{ID: m, Serves: kinds[i]}
				if c.marked && i > 1 {
					row.Serves = "" // the list has it as a chat model
				}
				rows = append(rows, row)
			}
			if c.live {
				if err := catalog.SaveLive("vec", up.URL+"/v1", rows); err != nil {
					t.Fatal(err)
				}
			}
			if c.marked {
				for i, k := range []string{provider.KindSpeech, provider.KindTranscription} {
					if err := provider.SetModelKind("vec/"+c.models[2+i], k); err != nil {
						t.Fatal(err)
					}
				}
			}
			for _, g := range []provider.Group{
				{ID: "mixed", Name: "mixed", Members: members, Routing: provider.Ordered, Patience: provider.PatienceOff},
				{ID: "media", Name: "media", Members: members[1:], Routing: provider.Ordered},
			} {
				if err := provider.SaveGroup(g); err != nil {
					t.Fatal(err)
				}
			}
			code, body := postAs(t, New(), "", `{"model":"group/mixed","messages":[{"role":"user","content":"hi"}]}`)
			asked := v.models()
			if code == 200 || !slices.Contains(asked, "Hy4-Flash") || slices.ContainsFunc(asked, func(m string) bool { return m != "Hy4-Flash" }) {
				t.Fatalf("%d %s: the vendor was asked %v, want its chat model alone", code, body, asked)
			}
			offered := map[string]bool{}
			for _, e := range provider.Catalog() {
				offered[e.ID] = true
			}
			if !offered["group/mixed"] || offered["group/media"] {
				t.Errorf("agents are offered mixed %v and media %v, want mixed alone", offered["group/mixed"], offered["group/media"])
			}
			// the editor's preview: where a chat would go; of a group no
			// chat goes to, where the requests of its members' APIs would
			for _, want := range []struct {
				id      string
				members []string
			}{{"mixed", members[:1]}, {"media", members[1:]}} {
				g, _, _ := provider.FindGroup("group/" + want.id)
				var rows []string
				for _, r := range PlanGroup(g).Rows {
					rows = append(rows, r.Member)
				}
				if !slices.Equal(rows, want.members) {
					t.Errorf("the preview of %s is %v, want %v", want.id, rows, want.members)
				}
			}
			for i, kind := range kinds {
				var want []string // a model in no list of vec's has no route of its own
				if c.live {
					want = c.models[i : i+1]
				}
				for _, g := range []string{"group/mixed", "group/media"} {
					if ms := servedMembers(g, kind); !slices.Equal(ms, want) {
						t.Errorf("%s: its %s members are %v, want %v", g, kind, ms, want)
					}
				}
			}
		})
	}
}

// servedMembers are the models of the group ref that kind's route asks.
func servedMembers(ref, kind string) (ids []string) {
	serves := servesKind(kind)
	_, ms, _ := mediaMembers(ref, kind)
	for _, m := range ms {
		if serves(m.Provider, m.Model) {
			ids = append(ids, m.Model)
		}
	}
	return ids
}

// A model the user marked Speech or Transcription for the audio routes'
// sake (562d92562f) that models.dev knows as one to talk with, gpt-audio
// or an Omni one, still has a group's chats: they fall through to it, and
// a group of it alone is offered to agents and answers. One models.dev
// doesn't know as one gets none. Asked for by its own name, either is
// sent the chat.
func TestGroupKeepsMarkedModelsThatChat(t *testing.T) {
	for _, c := range []struct {
		model, kind string
		chats       bool
	}{
		{"gpt-audio", provider.KindSpeech, true},
		{"qwen3.8-omni-flash", provider.KindTranscription, true},
		{"voice-9", provider.KindSpeech, false},
		{"whisper-1", provider.KindTranscription, false},
	} {
		t.Run(c.model, func(t *testing.T) {
			fresh(t)
			if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(catalog.CachePath(), []byte(`{"openai":{"id":"openai","models":{
			 "gpt-audio":{"id":"gpt-audio","modalities":{"input":["text","audio"],"output":["text","audio"]}},
			 "whisper-1":{"id":"whisper-1","modalities":{"input":["audio"],"output":["text"]}}}},
			 "alibaba":{"id":"alibaba","models":{
			 "qwen3.8-omni-flash":{"id":"qwen3.8-omni-flash","modalities":{"input":["text","image","audio","video"],"output":["text","audio"]}}}}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			catalog.Reset()
			t.Cleanup(catalog.Reset)
			v := &modelsAsked{busy: map[string]bool{"Hy4-Flash": true}}
			up := httptest.NewServer(v)
			t.Cleanup(up.Close)
			for _, p := range []provider.Provider{
				{ID: "talk", Name: "Talk", Key: "k", Chat: up.URL + "/v1", Models: []string{"Hy4-Flash"}},
				{ID: "relay", Name: "Relay", Key: "k", Chat: up.URL + "/v1", Models: []string{c.model}},
			} {
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
			}
			if err := catalog.SaveLive("relay", up.URL+"/v1", []catalog.Model{{ID: c.model}}); err != nil {
				t.Fatal(err)
			}
			ref := "relay/" + c.model
			if err := provider.SetModelKind(ref, c.kind); err != nil {
				t.Fatal(err)
			}
			for _, g := range []provider.Group{
				{ID: "mixed", Name: "mixed", Members: []string{"talk/Hy4-Flash", ref}, Routing: provider.Ordered, Patience: provider.PatienceOff},
				{ID: "alone", Name: "alone", Members: []string{ref}},
			} {
				if err := provider.SaveGroup(g); err != nil {
					t.Fatal(err)
				}
			}
			s := New()
			ask := func(model string) (int, string, []string) {
				before := len(v.models())
				code, body := postAs(t, s, "", `{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`)
				return code, body, v.models()[before:]
			}
			code, body, asked := ask("group/mixed")
			if (code == 200) != c.chats || !slices.Contains(asked, "Hy4-Flash") || slices.Contains(asked, c.model) != c.chats {
				t.Errorf("a chat to the group: %d %s, asked %v; want its marked model asked: %v", code, body, asked, c.chats)
			}
			if offered := slices.ContainsFunc(provider.Catalog(), func(e provider.Entry) bool { return e.ID == "group/alone" }); offered != c.chats {
				t.Errorf("a group of it alone is offered to agents: %v, want %v", offered, c.chats)
			}
			want, reached := 400, []string(nil)
			if c.chats {
				want, reached = 200, []string{c.model}
			}
			if code, body, asked = ask("group/alone"); code != want || !slices.Equal(asked, reached) {
				t.Errorf("a chat to the group of it alone: %d %s, asked %v; want %d of %v", code, body, asked, want, reached)
			}
			if code, body, asked = ask(ref); code != 200 || !slices.Equal(asked, []string{c.model}) {
				t.Errorf("a chat to the model itself: %d %s, asked %v", code, body, asked)
			}
			// the mark is for its audio route, which asks it as before
			for _, g := range []string{"group/mixed", "group/alone"} {
				if ms := servedMembers(g, c.kind); !slices.Equal(ms, []string{c.model}) {
					t.Errorf("%s: its %s members are %v, want %s", g, c.kind, ms, c.model)
				}
			}
		})
	}
}

// A model whose name says speech but that its provider lists among its chat
// models (MiMo's TTS answers in chat) stays a group's chat member.
func TestChatGroupKeepsListedModelsNamedForAudio(t *testing.T) {
	fresh(t)
	v := &modelsAsked{}
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "mimo", Name: "MiMo", Key: "k", Chat: up.URL + "/v1", Models: []string{"mimo-v2-tts"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "say", Name: "say", Members: []string{"mimo/mimo-v2-tts"}}); err != nil {
		t.Fatal(err)
	}
	if code, body := postAs(t, New(), "", `{"model":"group/say","messages":[{"role":"user","content":"hi"}]}`); code != 200 || !slices.Equal(v.models(), []string{"mimo-v2-tts"}) {
		t.Fatalf("%d %s, asked %v", code, body, v.models())
	}
}

// An agent set to a group with no model that chats — one it had before the
// group lost it, as none is offered such a group — is told what the group
// has instead and what to do, on every conversation route and a token
// count. It is asked of no vendor, and put on no other model.
func TestGroupWithNoChatModelSaysWhy(t *testing.T) {
	fresh(t)
	v := &modelsAsked{}
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: up.URL + "/v1", Models: []string{"talker"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("relay", up.URL+"/v1", []catalog.Model{{ID: "talker"}, {ID: "quiet"},
		{ID: "embed-1", Serves: catalog.ServesEmbedding}, {ID: "tts-1", Serves: catalog.ServesSpeech}, {ID: "sora-2", Films: true}, {ID: "gpt-image-2", Draws: true}}); err != nil {
		t.Fatal(err)
	}
	for _, g := range []provider.Group{
		{ID: "voices", Name: "Voices", Members: []string{"relay/tts-1", "relay/embed-1"}},
		{ID: "films", Name: "Films", Members: []string{"relay/sora-2", "relay/gpt-image-2"}},
		// quiet is a chat model the user left unticked (#3911)
		{ID: "some", Name: "Some", Members: []string{"relay/quiet", "relay/tts-1"}},
		{ID: "one", Name: "One", Routing: provider.Manual, Pick: "relay/tts-1", Members: []string{"relay/talker", "relay/tts-1"}},
		{ID: "both", Name: "Both", Members: []string{"relay/talker", "relay/tts-1"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	h := New().Handler()
	routes := map[string]string{
		"/v1/chat/completions":      `{"model":"%","messages":[{"role":"user","content":"hi"}]}`,
		"/v1/responses":             `{"model":"%","input":"hi"}`,
		"/v1/messages":              `{"model":"%","max_tokens":9,"messages":[{"role":"user","content":"hi"}]}`,
		"/v1/messages/count_tokens": `{"model":"%","messages":[{"role":"user","content":"hi"}]}`,
	}
	for path, body := range routes {
		for group, want := range map[string]string{
			"group/voices": "the routing group Voices holds no conversation now: its text-to-speech and embedding models answer their own APIs, not a chat; add a chat model",
			"group/films":  "the routing group Films holds no conversation now: its video and image models answer their own APIs, not a chat; add a chat model",
			"group/some":   "the routing group Some holds no conversation now: its text-to-speech models answer their own APIs, not a chat, and the others in it aren't served now; add a chat model",
			"group/one":    "the routing group One holds no conversation now: the model picked in it is for the text-to-speech API; pick a chat model",
		} {
			code, _, raw := asKey(t, h, "", "POST", path, strings.Replace(body, "%", group, 1))
			// the errors are JSON: an apostrophe in one may be escaped
			if got := strings.ReplaceAll(string(raw), `\u0027`, "'"); code != 400 || !strings.Contains(got, want) {
				t.Errorf("%s %s: %d %s\nwant 400 %q", path, group, code, got, want)
			}
		}
	}
	if asked := v.models(); len(asked) != 0 {
		t.Fatalf("the vendor was asked %v", asked)
	}
	// one with a chat model answers as ever
	if code, _, raw := asKey(t, h, "", "POST", "/v1/chat/completions", strings.Replace(routes["/v1/chat/completions"], "%", "group/both", 1)); code != 200 || !slices.Equal(v.models(), []string{"talker"}) {
		t.Fatalf("both: %d %s, asked %v", code, raw, v.models())
	}
	// and one whose chat model the user disabled says that first (#1867)
	if err := provider.DisableModels("relay/talker"); err != nil {
		t.Fatal(err)
	}
	if code, _, raw := asKey(t, h, "", "POST", "/v1/chat/completions", strings.Replace(routes["/v1/chat/completions"], "%", "group/both", 1)); code != 403 || !strings.Contains(string(raw), "disabled") {
		t.Fatalf("both, its chat model disabled: %d %s", code, raw)
	}
}
