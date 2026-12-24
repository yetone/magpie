package gateway

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// The models a routing group can have besides chat models are offered from
// one list (cheez_ai on X): each kind's, with the ones unticked in the
// provider's editor or disabled in Settings said so. Each is read by a
// group as the same kind (MediaMember; an image model by drawsModel), and
// those offered are the ones /v1/models lists by kind.
func TestMediaModels(t *testing.T) {
	fresh(t)
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-5.5"},
			HiddenDrawers: []string{"gpt-image-1"}, HiddenVideomakers: []string{"sora-1"}, HiddenAPIModels: []string{"text-embedding-3-large", "tts-old"}},
		{ID: "off", Name: "Off", Key: "k", Chat: "http://127.0.0.1:2/v1", Off: true},
		{ID: "none", Name: "None", Key: "k", Chat: "http://127.0.0.1:3/v1", NoModels: true}, // Select none
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{
			{ID: "gpt-5.5"}, {ID: "gpt-image-2", Name: "GPT Image 2", Draws: true}, {ID: "gpt-image-1", Draws: true},
			{ID: "sora-2", Films: true}, {ID: "sora-1", Films: true},
			{ID: "text-embedding-3-small", Serves: catalog.ServesEmbedding}, {ID: "text-embedding-3-large", Serves: catalog.ServesEmbedding},
			{ID: "rerank-1", Serves: catalog.ServesRerank}, {ID: "rerank-off", Serves: catalog.ServesRerank},
			{ID: "tts-1", Serves: catalog.ServesSpeech}, {ID: "tts-old", Serves: catalog.ServesSpeech},
			{ID: "whisper-1", Serves: catalog.ServesTranscription},
		}); err != nil {
			t.Fatal(err)
		}
	}
	set := settings.Load()
	set.DisabledModels = []string{"relay/rerank-off"}
	if err := settings.Save(set); err != nil {
		t.Fatal(err)
	}

	member := func(ref string) string { // the kind a group reads ref as
		pid, model, _ := strings.Cut(ref, "/")
		if p, err := provider.Find(pid); err == nil && drawsModel(*p, model) {
			return provider.KindImage
		}
		_, _, kind, _ := MediaMember(ref)
		return kind
	}
	got := map[string]MediaModel{}
	for _, m := range MediaModels() {
		if _, twice := got[m.ID]; twice {
			t.Errorf("%s is there twice", m.ID)
		}
		got[m.ID] = m
		if kind := member(m.ID); !m.Disabled && kind != m.Kind {
			t.Errorf("%s is offered as %q, a group's member reads as %q", m.ID, m.Kind, kind)
		}
	}
	for id, want := range map[string]MediaModel{
		"gpt-image-2": {Kind: provider.KindImage}, "gpt-image-1": {Kind: provider.KindImage, Unticked: true},
		"sora-2": {Kind: provider.KindVideo}, "sora-1": {Kind: provider.KindVideo, Unticked: true},
		"text-embedding-3-small": {Kind: catalog.ServesEmbedding}, "text-embedding-3-large": {Kind: catalog.ServesEmbedding, Unticked: true},
		"rerank-1": {Kind: catalog.ServesRerank}, "rerank-off": {Kind: catalog.ServesRerank, Disabled: true},
		"tts-1": {Kind: catalog.ServesSpeech}, "tts-old": {Kind: catalog.ServesSpeech, Unticked: true},
		"whisper-1": {Kind: catalog.ServesTranscription},
	} {
		m, ok := got["relay/"+id]
		if !ok {
			t.Errorf("relay/%s isn't there", id)
			continue
		}
		if m.Kind != want.Kind || m.Unticked != want.Unticked || m.Disabled != want.Disabled || m.Offered() != (!want.Unticked && !want.Disabled) {
			t.Errorf("relay/%s: %+v, want %+v", id, m, want)
		}
		if m.Provider != "relay" || m.ProviderName != "Relay" || m.Name == "" {
			t.Errorf("relay/%s: %+v", id, m)
		}
	}
	if n := got["relay/gpt-image-2"].Name; n != "GPT Image 2" {
		t.Errorf("gpt-image-2 is named %q", n)
	}
	if _, ok := got["relay/gpt-5.5"]; ok {
		t.Error("a chat model is among them")
	}

	w := httptest.NewRecorder()
	New().Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models?kind=image,video,embedding,rerank,speech,transcription", nil))
	var l struct{ Data []struct{ ID string } }
	if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var listed, offered []string
	for _, m := range l.Data {
		listed = append(listed, m.ID)
	}
	for id, m := range got {
		if m.Offered() {
			offered = append(offered, id)
		}
	}
	slices.Sort(listed)
	slices.Sort(offered)
	if listed = slices.Compact(listed); !slices.Equal(offered, listed) {
		t.Errorf("offered:\n%v\n/v1/models lists by kind:\n%v", offered, listed)
	}
}

// A model the user gave an id of its own, typed in by hand or said the kind
// of is offered by the id a group's member names it by, and a group of it
// alone is one the speech API is asked by.
func TestMediaModelsByTheirListedID(t *testing.T) {
	fresh(t)
	s, sp := speakerUp(t)
	voice, err := provider.Find("voice")
	if err != nil {
		t.Fatal(err)
	}
	p := provider.Provider{ID: "relay", Name: "Relay", Key: voice.Key, Chat: voice.Chat, Models: []string{"chat", "my-tts", "voice", "tts-1"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "chat"}, {ID: "voice"}, {ID: "tts-1", Serves: catalog.ServesSpeech}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelKind("relay/voice", provider.KindSpeech); err != nil {
		t.Fatal(err)
	}
	if _, _, err := provider.SetModelID("relay/tts-1", "say"); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range MediaModels() {
		if m.Provider != p.ID {
			continue
		}
		ids = append(ids, m.ID)
		if m.Kind != catalog.ServesSpeech {
			t.Errorf("%s is offered as %q", m.ID, m.Kind)
		}
		if _, _, kind, ok := MediaMember(m.ID); !ok || kind != m.Kind {
			t.Errorf("%s: a group's member reads as %q (%v)", m.ID, kind, ok)
		}
	}
	for _, id := range []string{"relay/my-tts", "relay/voice", "relay/say"} {
		if !slices.Contains(ids, id) {
			t.Errorf("%s isn't there: %v", id, ids)
		}
	}
	if slices.Contains(ids, "relay/tts-1") {
		t.Errorf("the vendor's id is offered beside the user's own: %v", ids)
	}
	for _, id := range []string{"my-tts", "voice", "say"} {
		if err := provider.SaveGroup(provider.Group{ID: "g-" + id, Name: id, Members: []string{"relay/" + id}}); err != nil {
			t.Fatal(err)
		}
		if !GroupMakesMedia("group/g-" + id) {
			t.Errorf("a group of relay/%s is none of an API that is no chat", id)
		}
		if code, _, got := postSpeech(t, s, "/v1/audio/speech", `{"model":"group/g-`+id+`","input":"hi","voice":"alloy"}`); code != 200 || !bytes.Equal(got, mp3) {
			t.Errorf("a group of relay/%s: %d %s", id, code, got)
			continue
		}
		if id == "say" {
			continue // the audio API sends a model's listed id, not the vendor's own
		}
		sent, _ := sp.got()
		var asked struct{ Model string }
		if err := json.Unmarshal(sent[len(sent)-1], &asked); err != nil || asked.Model != id {
			t.Errorf("a group of relay/%s asked the vendor for %q", id, asked.Model)
		}
	}
}
