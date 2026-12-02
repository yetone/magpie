package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// modelsDevOpenCode writes the entries of models.dev's api.json, as it
// was on 2026-12-01, that plugins#1818 turns on: opencode-go marks
// hungerg-free deprecated and lists step-5 and hy4-flash, opencode (Zen)
// marks minimax-m3.1-flash-free deprecated, and DeepSeek marks its
// deepseek-v4-flash deprecated.
func modelsDevOpenCode(t *testing.T) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "modelsdev-opencode-2026-12-01.json"))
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

func availableIDs(p Provider) []string {
	var out []string
	for _, m := range p.Available() {
		out = append(out, m.ID)
	}
	return out
}

// plugins#1818 (AlanWu-lab): an OpenCode Go list fetched while Go still
// listed hungerg-free kept it after Go deprecated it. A model models.dev
// marks deprecated at the gateway's catalog leaves the list, as OpenCode's
// own client leaves it out, whether the gateway's list names it or no list
// was fetched; at Zen too. Another vendor's deprecated mark is read as
// before: the rule is OpenCode's.
func TestOpenCodeDeprecatedLeavesTheList(t *testing.T) {
	autolistHome(t)
	modelsDevOpenCode(t)
	goKey := Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Catalog: "opencode-go", Key: "sk-go",
		Chat: OpenCodeGoChat, Responses: OpenCodeGoChat, Anthropic: OpenCodeGoAnthropic}

	// no list fetched: models.dev's opencode-go less what it deprecated
	got := availableIDs(goKey)
	if slices.Contains(got, "hungerg-free") || !slices.Contains(got, "step-5") || !slices.Contains(got, "glm-5.3") {
		t.Errorf("from models.dev: %v", got)
	}

	// the list fetched before Go took hungerg-free off
	if err := catalog.SaveLive("go", OpenCodeGoChat, []catalog.Model{{ID: "glm-5.3"}, {ID: "hungerg-free", Free: true}, {ID: "beam-free", Free: true}}); err != nil {
		t.Fatal(err)
	}
	// and Zen's free hy4-flash-free after them, asked at Zen
	// (opencode_go_zen.go)
	if got := availableIDs(goKey); !slices.Equal(got, []string{"glm-5.3", "beam-free", "hy4-flash-free"}) {
		t.Errorf("from the fetched list: %v", got)
	}

	zen := Provider{ID: "zen", Name: "OpenCode Zen", Preset: "opencode-zen", Catalog: "opencode", Chat: "https://opencode.ai/zen/v1"}
	if err := catalog.SaveLive("zen", zen.Chat, []catalog.Model{{ID: "minimax-m3.1-flash-free"}, {ID: "hy4-flash-free"}}); err != nil {
		t.Fatal(err)
	}
	if got := availableIDs(zen); !slices.Equal(got, []string{"hy4-flash-free"}) {
		t.Errorf("Zen: %v", got)
	}

	ds := Provider{ID: "ds", Name: "DeepSeek", Preset: "deepseek", Catalog: "deepseek", Key: "sk-ds", Chat: "https://api.deepseek.com/v1"}
	if err := catalog.SaveLive("ds", ds.Chat, []catalog.Model{{ID: "deepseek-v4-flash"}, {ID: "deepseek-v4-pro"}}); err != nil {
		t.Fatal(err)
	}
	if got := availableIDs(ds); !slices.Contains(got, "deepseek-v4-flash") {
		t.Errorf("another vendor's deprecated mark took its model off: %v", got)
	}
}

// goModels answers OpenCode Go's /models with its list as it was fetched,
// signed out, on 2026-12-01: no hungerg-free or hy4-flash-free, step-5
// and hy4-flash in their place.
type goModels struct {
	asked atomic.Int64
	srv   *httptest.Server
}

func newGoModels(t *testing.T) *goModels {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "opencode-go-models-2026-12-01.json"))
	if err != nil {
		t.Fatal(err)
	}
	g := &goModels{}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		at := r.Header.Get("X-Host") + r.URL.Path
		if !strings.HasPrefix(at, "opencode.ai/") || !strings.Contains(at, "/go/") || !strings.HasSuffix(at, "/models") {
			t.Errorf("asked %s", at)
			http.NotFound(w, r)
			return
		}
		g.asked.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.Write(b)
	}))
	t.Cleanup(g.srv.Close)
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = rewrite{g.srv}
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	return g
}

// The list fetched once, when the provider was added, is what kept
// hungerg-free and hy4-flash-free (plugins#1818): an OpenCode Go or Zen
// provider's list is fetched again every OpenCodeListEvery with no
// schedule of the user's, so the models Go took off leave and step-5 and
// hy4-flash come. The user's own schedule, "off" among them, is kept, and
// another provider gets none.
func TestOpenCodeListFetchedOnSchedule(t *testing.T) {
	autolistHome(t)
	modelsDevOpenCode(t)
	t.Cleanup(func() {
		listsTried.Lock()
		clear(listsTried.m)
		listsTried.Unlock()
	})
	g := newGoModels(t)
	if err := catalog.SaveLive("go", OpenCodeGoChat, []catalog.Model{{ID: "glm-5.3"}, {ID: "hungerg-free"}, {ID: "hy4-flash-free"}}); err != nil {
		t.Fatal(err)
	}
	if err := Save(Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Catalog: "opencode-go", Key: "sk-go",
		Chat: OpenCodeGoChat, Responses: OpenCodeGoChat, Anthropic: OpenCodeGoAnthropic}); err != nil {
		t.Fatal(err)
	}
	if err := Save(Provider{ID: "plain", Name: "Plain", Chat: "http://127.0.0.1:1/v1", Key: "sk-plain"}); err != nil {
		t.Fatal(err)
	}
	p, _ := Find("go")
	if p.RefreshSchedule() != OpenCodeListEvery || p.RefreshInterval() != 6*time.Hour {
		t.Fatalf("Go: schedule %q, every %s", p.RefreshSchedule(), p.RefreshInterval())
	}
	if p, _ := Find("plain"); p.RefreshSchedule() != "" {
		t.Fatalf("another provider got a schedule: %q", p.RefreshSchedule())
	}
	now := time.Now()
	if got := refreshDueLists(context.Background(), now.Add(5*time.Hour)); len(got) != 0 {
		t.Fatalf("asked %v before 6 hours", got)
	}
	if got := refreshDueLists(context.Background(), now.Add(6*time.Hour+time.Minute)); !slices.Equal(got, []string{"go"}) || g.asked.Load() == 0 {
		t.Fatalf("after 6 hours asked %v, Go %d times", got, g.asked.Load())
	}
	p, _ = Find("go")
	got := availableIDs(*p)
	if slices.Contains(got, "hungerg-free") {
		t.Errorf("hungerg-free still listed: %v", got)
	}
	// hy4-flash-free is Zen's free model now, listed as Zen's and asked
	// there (opencode_go_zen.go), no longer as Go's
	if !p.ZenFreeOnGo("hy4-flash-free") {
		t.Errorf("hy4-flash-free is still Go's")
	}
	for _, came := range []string{"step-5", "hy4-flash", "glm-5.3"} {
		if !slices.Contains(got, came) {
			t.Errorf("%s not listed: %v", came, got)
		}
	}

	if err := SetRefreshEvery("go", "1d"); err != nil {
		t.Fatal(err)
	}
	if p, _ := Find("go"); p.RefreshSchedule() != "1d" {
		t.Fatalf("the user's 1d: %q", p.RefreshSchedule())
	}
	if err := SetRefreshEvery("go", "off"); err != nil {
		t.Fatal(err)
	}
	if p, _ := Find("go"); p.RefreshEvery != "off" || p.RefreshInterval() != 0 {
		t.Fatalf("off: every %q, interval %s", p.RefreshEvery, p.RefreshInterval())
	}
}

// Go's 410 names the model to use in the deprecated one's place by
// Go's id; the agent asks magpie for it by the provider's. The answer
// says so when the provider lists it, and the agent's model is left as it
// was. Another provider's 410, or one that names nothing, is as it came.
func TestOpenCodeReplacementNamed(t *testing.T) {
	autolistHome(t)
	modelsDevOpenCode(t)
	body := `{"type":"error","error":{"type":"ModelDeprecated","message":"Model hungerg-free has been deprecated. Use step-5 instead."}}`
	goKey := Provider{ID: "opencode-go", Name: "OpenCode Go", Preset: "opencode-go", Catalog: "opencode-go", Key: "sk-go",
		Chat: OpenCodeGoChat, Responses: OpenCodeGoChat, Anthropic: OpenCodeGoAnthropic}
	answer := func(p Provider, status int, b string) string {
		res := &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(b))}
		got, _ := io.ReadAll(OpenCodeReplacement(p, res).Body)
		return string(got)
	}
	got := answer(goKey, http.StatusGone, body)
	if !strings.Contains(got, "Use step-5 instead. magpie serves it as opencode-go/step-5.") || !strings.Contains(got, `"type":"ModelDeprecated"`) {
		t.Errorf("Go: %s", got)
	}
	other := Provider{ID: "relay", Name: "Relay", Key: "sk", Chat: "https://relay.example/v1"}
	if got := answer(other, http.StatusGone, body); got != body {
		t.Errorf("another provider's answer changed: %s", got)
	}
	exo := `{"type":"error","error":{"type":"ModelDeprecated","message":"Model exo-free has been deprecated."}}`
	if got := answer(goKey, http.StatusGone, exo); got != exo {
		t.Errorf("a 410 naming nothing changed: %s", got)
	}
	gone := strings.Replace(body, "step-5", "step-9", 1)
	if got := answer(goKey, http.StatusGone, gone); got != gone {
		t.Errorf("a replacement the provider doesn't list was named: %s", got)
	}
}
