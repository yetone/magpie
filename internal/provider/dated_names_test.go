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

// A relay that names two releases of one model alike, by a name without
// the date their ids differ by, lists and shows each by the name that
// says its date (clt00_1 on X: deepseek-v4.1-flash-1017 and
// deepseek-v4.1-flash-1214, both "DeepSeek V4.1 Flash"), and one no
// catalog knows by its id. The ids requests go by stay, and a name the
// user gave still wins.
func TestDatedReleasesListedApart(t *testing.T) {
	isolateFetchHome(t)
	isolate(t)
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{
	  "openrouter": {"models": {
	    "deepseek/deepseek-v4.1-flash-1017": {"id": "deepseek/deepseek-v4.1-flash-1017", "name": "DeepSeek V4.1 Flash 1017"},
	    "deepseek/deepseek-v4.1-flash-1214": {"id": "deepseek/deepseek-v4.1-flash-1214", "name": "DeepSeek V4.1 Flash 1214"},
	    "deepseek/deepseek-v4.1-flash": {"id": "deepseek/deepseek-v4.1-flash", "name": "DeepSeek V4.1 Flash"}}}}`), 0o644)
	os.WriteFile(catalog.LabsPath(), []byte(`{
	  "deepseek/deepseek-v4.1-flash-1017": {"id": "deepseek/deepseek-v4.1-flash-1017", "name": "DeepSeek V4.1 Flash 1017"},
	  "deepseek/deepseek-v4.1-flash-1214": {"id": "deepseek/deepseek-v4.1-flash-1214", "name": "DeepSeek V4.1 Flash 1214"},
	  "deepseek/deepseek-v4.1-flash": {"id": "deepseek/deepseek-v4.1-flash", "name": "DeepSeek V4.1 Flash"}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"object": "list", "data": [
		  {"id": "deepseek-v4.1-flash", "object": "model", "name": "DeepSeek V4.1 Flash"},
		  {"id": "deepseek-v4.1-flash-1017", "object": "model", "name": "DeepSeek V4.1 Flash"},
		  {"id": "deepseek-v4.1-flash-1214", "object": "model", "name": "DeepSeek V4.1 Flash"},
		  {"id": "deepseek-v4.1-flash-1299", "object": "model", "name": "DeepSeek V4.1 Flash"}]}`))
	}))
	defer fake.Close()
	relay, err := Add(Provider{Name: "Relay", Key: "sk-relay", Chat: fake.URL + "/v1"})
	if err != nil {
		t.Fatal(err)
	}
	p, _ := find(All(), relay)
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		relay + "/deepseek-v4.1-flash":      "DeepSeek V4.1 Flash",
		relay + "/deepseek-v4.1-flash-1017": "DeepSeek V4.1 Flash 1017",
		relay + "/deepseek-v4.1-flash-1214": "DeepSeek V4.1 Flash 1214",
		relay + "/deepseek-v4.1-flash-1299": "deepseek-v4.1-flash-1299",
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
		// a model shown by its id has no name of its own there
		if w := name; shown[ref] != w && (w != ref[len(relay)+1:] || shown[ref] != "") {
			t.Errorf("%s shown as %q, want %q", ref, shown[ref], name)
		}
	}
	if err := SetModelName(relay+"/deepseek-v4.1-flash-1214", "flash"); err != nil {
		t.Fatal(err)
	}
	if n := ShownNames()[relay+"/deepseek-v4.1-flash-1214"]; n != "flash" {
		t.Errorf("the user's name gave way: %q", n)
	}
}

// A relay that names its undated alias after the release it points at
// today lists and shows it as the model, so Usage (which reads
// ShownNames) doesn't keep a release the alias has moved on from
// (shangyuan0818 on Discord: deepseek-v4.1-flash still "DeepSeek V4.1
// Flash 1017" when 1214 came out). An id that says its release keeps it,
// and is not named after another release.
func TestUndatedAliasShownWithoutARelease(t *testing.T) {
	isolateFetchHome(t)
	isolate(t)
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{
	  "openrouter": {"models": {
	    "deepseek/deepseek-v4.1-flash-1017": {"id": "deepseek/deepseek-v4.1-flash-1017", "name": "DeepSeek V4.1 Flash 1017"},
	    "deepseek/deepseek-v4.1-flash-1214": {"id": "deepseek/deepseek-v4.1-flash-1214", "name": "DeepSeek V4.1 Flash 1214"}}},
	  "opencode-go": {"models": {
	    "deepseek-v4.1-flash": {"id": "deepseek-v4.1-flash", "name": "DeepSeek V4.1 Flash 1214"}}},
	  "deepseek": {"models": {
	    "deepseek-flash": {"id": "deepseek-flash", "name": "DeepSeek V4.1 Flash 1214"}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"object": "list", "data": [
		  {"id": "deepseek-v4.1-flash", "object": "model", "name": "DeepSeek V4.1 Flash 1017"},
		  {"id": "deepseek-flash", "object": "model"},
		  {"id": "deepseek-v4.1-flash-1017", "object": "model", "name": "DeepSeek V4.1 Flash 1214"},
		  {"id": "deepseek-v4.1-flash-1214", "object": "model", "name": "DeepSeek V4.1 Flash 1214"}]}`))
	}))
	defer fake.Close()
	relay, err := Add(Provider{Name: "Relay", Key: "sk-relay", Chat: fake.URL + "/v1"})
	if err != nil {
		t.Fatal(err)
	}
	p, _ := find(All(), relay)
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	p, _ = find(All(), relay)
	shown := ShownNames()
	for id, want := range map[string]string{
		"deepseek-v4.1-flash":      "DeepSeek V4.1 Flash",
		"deepseek-flash":           "deepseek-flash", // beside the model whose name it would take
		"deepseek-v4.1-flash-1017": "DeepSeek V4.1 Flash 1017",
		"deepseek-v4.1-flash-1214": "DeepSeek V4.1 Flash 1214",
	} {
		got := ""
		for _, m := range p.Available() {
			if m.ID == id {
				got = m.Name
			}
		}
		if got != want {
			t.Errorf("%s listed as %q, want %q", id, got, want)
		}
		if s := shown[relay+"/"+id]; s != want && (want != id || s != "") {
			t.Errorf("%s shown as %q, want %q", id, s, want)
		}
	}
}
