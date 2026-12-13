package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// A relay listing one model under two spellings of its id names both as
// the model's maker does, where each showed its id (shangyuan0818 on
// Discord, 12-14: deepseek/deepseek-v4.1-flash beside
// deepseek-v4.1-flash, gemini-4-hydrogen beside google/gemini-4-hydrogen;
// Claude's were named). So does a provider magpie knows only from
// models.dev, whose row names a model by its id (Alibaba Cloud China's
// vanchin/deepseek-v4.1-flash). The ids requests go by stay, and a name
// the user gave still wins.
func TestModelsSpeltApartReadByTheirName(t *testing.T) {
	isolateFetchHome(t)
	isolate(t)
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{
	  "alibaba-cn": {"models": {
	    "deepseek-v4.1-flash": {"id": "deepseek-v4.1-flash", "name": "DeepSeek V4.1 Flash"},
	    "vanchin/deepseek-v4.1-flash": {"id": "vanchin/deepseek-v4.1-flash", "name": "vanchin/deepseek-v4.1-flash"}}},
	  "google": {"models": {
	    "gemini-4-hydrogen": {"id": "gemini-4-hydrogen", "name": "Gemini 4 Hydrogen"}}}}`), 0o644)
	os.WriteFile(catalog.LabsPath(), []byte(`{
	  "deepseek/deepseek-v4.1-flash": {"id": "deepseek/deepseek-v4.1-flash", "name": "DeepSeek V4.1 Flash"},
	  "google/gemini-4-hydrogen": {"id": "google/gemini-4-hydrogen", "name": "Gemini 4 Hydrogen"}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"object": "list", "data": [
		  {"id": "deepseek/deepseek-v4.1-flash", "object": "model"},
		  {"id": "deepseek-v4.1-flash", "object": "model"},
		  {"id": "gemini-4-hydrogen", "object": "model"},
		  {"id": "google/gemini-4-hydrogen", "object": "model", "name": "google/gemini-4-hydrogen"},
		  {"id": "claude-opus-5-5", "object": "model"}]}`))
	}))
	defer fake.Close()
	relay, err := Add(Provider{Name: "Relay", Key: "sk-relay", Chat: fake.URL + "/v1"})
	if err != nil {
		t.Fatal(err)
	}
	host, err := Add(Provider{Name: "Host", Key: "sk-host", Chat: "http://127.0.0.1:9/v1", Catalog: "alibaba-cn"})
	if err != nil {
		t.Fatal(err)
	}
	p, _ := find(All(), relay)
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		relay + "/deepseek/deepseek-v4.1-flash": "DeepSeek V4.1 Flash",
		relay + "/deepseek-v4.1-flash":          "DeepSeek V4.1 Flash",
		relay + "/gemini-4-hydrogen":            "Gemini 4 Hydrogen",
		relay + "/google/gemini-4-hydrogen":     "Gemini 4 Hydrogen",
		relay + "/claude-opus-5-5":              "Claude Opus 5.5",
		host + "/deepseek-v4.1-flash":           "DeepSeek V4.1 Flash",
		host + "/vanchin/deepseek-v4.1-flash":   "DeepSeek V4.1 Flash",
	}
	got := map[string]string{}
	for _, p := range All() {
		for _, m := range p.Available() {
			got[p.ID+"/"+m.ID] = m.Name
		}
	}
	shown := ShownNames()
	for ref, name := range want {
		if got[ref] != name {
			t.Errorf("%s listed as %q, want %q", ref, got[ref], name)
		}
		if shown[ref] != name {
			t.Errorf("%s shown as %q, want %q", ref, shown[ref], name)
		}
	}
	if err := SetModelName(relay+"/deepseek-v4.1-flash", "flash"); err != nil {
		t.Fatal(err)
	}
	if n := ShownNames()[relay+"/deepseek-v4.1-flash"]; n != "flash" {
		t.Errorf("the user's name gave way: %q", n)
	}
}
