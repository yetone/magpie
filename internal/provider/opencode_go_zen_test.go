package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// modelsDevZenFree writes models.dev's opencode-go and opencode (Zen)
// entries as api.json had them on 2026-12-02: opencode-go as it was, and
// of Zen's, its free models (deprecated ones among them) and three priced
// ones (glm-5.3, claude-haiku-5-5 and claude-opus-5).
func modelsDevZenFree(t *testing.T) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "modelsdev-opencode-2026-12-02.json"))
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	if err := os.WriteFile(catalog.CachePath(), b, 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
}

// goListed saves OpenCode Go's /models, as it answered on 2026-12-01, as
// the list fetched for provider id at base.
func goListed(t *testing.T, id, base string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "opencode-go-models-2026-12-01.json"))
	if err != nil {
		t.Fatal(err)
	}
	var l struct{ Data []struct{ ID string } }
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	var ms []catalog.Model
	for _, m := range l.Data {
		ms = append(ms, catalog.Model{ID: m.ID})
	}
	if err := catalog.SaveLive(id, base, ms); err != nil {
		t.Fatal(err)
	}
}

// CorrectRoad on X: "magpie 里面的 opencode go 为什么用不了 … 免费 hy4 和
// deepseek 4.1 flash free". OpenCode shows Zen's free models beside a Go
// subscription's; Go serves neither, and an OpenCode Go provider in magpie
// listed Go's models alone. It lists Zen's free models now, the ones
// OpenCode shows (none models.dev marks deprecated), each on the API Zen
// serves it on; Go's own models are as they were, Zen's priced ones aren't
// added, and nothing changes for a provider whose list is off or for Zen.
func TestOpenCodeGoListsZenFreeModels(t *testing.T) {
	autolistHome(t)
	modelsDevZenFree(t)
	goKey := Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Catalog: "opencode-go", Key: "sk-go",
		Chat: OpenCodeGoChat, Responses: OpenCodeGoChat, Anthropic: OpenCodeGoAnthropic}
	goListed(t, "go", OpenCodeGoChat)

	got := availableIDs(goKey)
	for _, id := range []string{"hy4-flash-free", "deepseek-v4.1-flash-free", "big-pickle", "nemotron-3.5-lightning-free"} {
		if !slices.Contains(got, id) {
			t.Errorf("%s, one of Zen's free models, isn't listed: %v", id, got)
		}
		if !goKey.ZenFreeOnGo(id) {
			t.Errorf("%s isn't asked at Zen's free tier", id)
		}
	}
	for _, id := range []string{"glm-5.3", "hy4-flash", "deepseek-v4.1-flash", "iceman-contributor-free"} {
		if !slices.Contains(got, id) {
			t.Errorf("Go's own %s left the list: %v", id, got)
		}
		if goKey.ZenFreeOnGo(id) {
			t.Errorf("Go's own %s is asked at Zen", id)
		}
	}
	for _, id := range []string{"minimax-m3.1-flash-free", "deepseek-v4-flash-free", "grok-code", "claude-opus-5"} {
		if slices.Contains(got, id) {
			t.Errorf("%s (deprecated, or priced at Zen) was added: %v", id, got)
		}
	}
	seen := map[string]bool{}
	for _, id := range got {
		if seen[id] {
			t.Errorf("%s listed twice", id)
		}
		seen[id] = true
	}

	// a Go key's Test asks a model Go serves it, never one the public
	// key answers whatever the key: Zen's free models cost nothing, and
	// with none of Go's own free models listed they came first
	paid := goKey
	paid.ID = "go-paid"
	if err := catalog.SaveLive(paid.ID, OpenCodeGoChat, []catalog.Model{{ID: "glm-5.3"}, {ID: "hy4-flash"}}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(availableIDs(paid), "hy4-flash-free") {
		t.Fatalf("Zen's free models aren't listed: %v", availableIDs(paid))
	}
	if m := paid.testModel(paid, Chat); m != "hy4-flash" && m != "glm-5.3" {
		t.Errorf("Test asks %q", m)
	}

	off := goKey
	off.ListOff = true
	if got := availableIDs(off); slices.Contains(got, "hy4-flash-free") {
		t.Errorf("added to a list the user turned off: %v", got)
	}
	// one Zen serves on Messages is asked there: minimax-m3-free, as
	// models.dev had it before it was deprecated
	os.WriteFile(catalog.CachePath(), []byte(`{"opencode-go":{"id":"opencode-go","models":{}},"opencode":{"id":"opencode","models":{
		"minimax-m3-free":{"id":"minimax-m3-free","cost":{"input":0,"output":0,"cache_read":0},"modalities":{"input":["text"],"output":["text"]},
		"provider":{"npm":"@ai-sdk/anthropic","api":"https://opencode.ai/inference/anthropic/v1"}}}}}`), 0o644)
	catalog.Reset()
	if apis := goKey.ListedAPIs("minimax-m3-free"); !slices.Equal(apis, []Protocol{Anthropic}) {
		t.Errorf("minimax-m3-free is asked on %v, Zen serves it on Messages", apis)
	}

	zen := Provider{ID: "zen", Name: "OpenCode Zen", Preset: "opencode-zen", Catalog: "opencode", Chat: "https://opencode.ai/zen/v1", Key: OpenCodeAnonymousKey}
	if zen.ZenFreeOnGo("hy4-flash-free") {
		t.Error("Zen's own free model read as Zen's on Go")
	}
}
