package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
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

// weixinzhuyi on Discord: with an OpenCode Zen provider of their own, the
// OpenCode Go provider still listed every one of Zen's free models, so each
// was there twice. Go lists its own models then, and of Zen's only those
// picked on it; one an agent or a group still names on Go is served as
// before. Zen switched off, serving nothing or gone, Go lists them again,
// and so it does under the user's own Free only or patterns.
func TestOpenCodeGoLeavesFreeModelsToZenBesideIt(t *testing.T) {
	autolistHome(t)
	modelsDevZenFree(t)
	goKey := Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Catalog: "opencode-go", Key: "sk-go",
		Chat: OpenCodeGoChat, Responses: OpenCodeGoChat, Anthropic: OpenCodeGoAnthropic}
	zen := Provider{ID: "zen", Name: "OpenCode Zen", Preset: "opencode-zen", Catalog: "opencode",
		Chat: "https://opencode.ai/zen/v1", Key: OpenCodeAnonymousKey}
	goListed(t, "go", OpenCodeGoChat)
	save := func(p Provider) {
		t.Helper()
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	list := func(id string) []string {
		t.Helper()
		p, err := Find(id)
		if err != nil {
			t.Fatal(err)
		}
		return availableIDs(*p)
	}
	free := []string{"hy4-flash-free", "deepseek-v4.1-flash-free", "big-pickle"}
	want := func(when string, listed bool) {
		t.Helper()
		got := list("go")
		for _, id := range free {
			if slices.Contains(got, id) != listed {
				t.Errorf("%s: %s listed on Go: %v, want %v", when, id, !listed, listed)
			}
		}
		for _, id := range []string{"glm-5.3", "hy4-flash", "iceman-contributor-free"} {
			if !slices.Contains(got, id) {
				t.Errorf("%s: Go's own %s isn't listed: %v", when, id, got)
			}
		}
	}

	save(goKey)
	want("no Zen provider", true)
	second := goKey
	second.ID, second.Key = "go-2", "sk-go-2"
	save(second)
	want("a second Go provider", true)

	save(zen)
	want("a Zen provider beside it", false)
	for _, id := range free {
		if !slices.Contains(list("zen"), id) {
			t.Errorf("%s isn't on Zen's own list", id)
		}
		// an agent's setting or a group's member names it on Go
		p, model, ok := Resolve("go/" + id)
		if !ok || p.ID != "go" || model != id || !p.ZenFreeOnGo(model) {
			t.Errorf("go/%s: %q %q %v, want it asked at Zen's free tier by Go", id, p.ID, model, ok)
		}
		// and its bare id is one provider's now, not both's
		if p, _, ok := Resolve(id); !ok || p.ID != "zen" {
			t.Errorf("%s: %q %v, want zen", id, p.ID, ok)
		}
	}

	picked := goKey
	picked.Models = []string{"glm-5.3", "hy4-flash-free"}
	save(picked)
	got := list("go")
	if !slices.Contains(got, "hy4-flash-free") || slices.Contains(got, "big-pickle") {
		t.Errorf("with hy4-flash-free picked on Go: %v", got)
	}
	p, err := Find("go")
	if err != nil {
		t.Fatal(err)
	}
	if ms := p.Exposed(); len(ms) != 2 || ms[1].ID != "hy4-flash-free" || !ms[1].Free {
		t.Errorf("served with hy4-flash-free picked: %+v", ms)
	}

	rule := goKey
	rule.FreeOnly = true
	save(rule)
	want("Free only on Go", true)
	rule = goKey
	rule.Match = []string{"*-free"}
	save(rule)
	want("patterns on Go", true)

	save(goKey)
	if err := SetOff("zen", true); err != nil {
		t.Fatal(err)
	}
	want("Zen switched off", true)
	if err := SetOff("zen", false); err != nil {
		t.Fatal(err)
	}
	want("Zen on again", false)
	none := zen
	none.NoModels = true
	save(none)
	want("Zen serving no model", true)
	save(zen)
	want("Zen serving again", false)
	if err := Delete("zen"); err != nil {
		t.Fatal(err)
	}
	want("Zen removed", true)
}

// goModelTestAsk is a request a model test sent: where, and with which key.
type goModelTestAsk struct{ url, auth, apiKey, model, enc string }

// CorrectRoad on X, the second report: on an OpenCode Go provider the
// model test (测试模型) of deepseek-v4.1-flash-free, which the provider
// lists as one of Zen's free models, said "400 · Model
// deepseek-v4.1-flash-free isn't included in OpenCode Go", while
// OpenCode itself answered it. The gateway asked it at Zen's free tier;
// the test asked Go with the user's Go key. It asks where the gateway
// asks now: Zen's free tier, with the user's key. Go's own models stay on
// Go with the key, and a free model Go's stale list still has, which Go
// turns away, is asked once more at Zen, as the gateway asks it.
func TestOpenCodeGoModelTestAsksZenFreeAtZen(t *testing.T) {
	autolistHome(t)
	modelsDevZenFree(t)
	// the bodies gzipped, as OpenCode 2.4.3 and later send them: the retry
	// at Zen reads the model from the gzipped body
	t.Cleanup(OpenCodeGzipForTests(true))
	var mu sync.Mutex
	var asked []goModelTestAsk
	refuseKey := false // Zen's free tier turns the user's key away
	rt := openCodeTransport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		model := gjson.GetBytes(OpenCodePlain(r.Header, b), "model").String()
		mu.Lock()
		asked = append(asked, goModelTestAsk{r.URL.Host + r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("x-api-key"), model, r.Header.Get("Content-Encoding")})
		refuse := refuseKey
		mu.Unlock()
		h := http.Header{"Content-Type": {"application/json"}}
		reply, status := `{"id":"c","object":"chat.completion","model":"`+model+`","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`, 200
		if refuse && !strings.HasPrefix(r.URL.Path, "/inference/go/") && r.Header.Get("Authorization") != "Bearer "+OpenCodeAnonymousKey {
			reply, status = `{"type":"error","error":{"type":"AuthError","message":"Invalid API key."}}`, 401
		}
		if strings.HasPrefix(r.URL.Path, "/inference/go/") && model != "glm-5.3" {
			// Go's refusal as the reporter's screenshot has it
			reply, status = `{"type":"error","error":{"type":"ModelError","message":"Model `+model+` isn't included in OpenCode Go. See the models it includes at https://opencode.ai/console/go"}}`, 400
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(reply)), Request: r}, nil
	})
	oldT, oldC := http.DefaultTransport, http.DefaultClient.Transport
	http.DefaultTransport, http.DefaultClient.Transport = rt, rt
	t.Cleanup(func() { http.DefaultTransport, http.DefaultClient.Transport = oldT, oldC })
	take := func() []goModelTestAsk {
		mu.Lock()
		defer mu.Unlock()
		a := asked
		for _, x := range a {
			if x.enc != "gzip" {
				t.Errorf("%s asked at %s with Content-Encoding %q", x.model, x.url, x.enc)
			}
		}
		asked = nil
		return a
	}

	goKey := Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Catalog: "opencode-go", Key: "sk-go-users-own",
		Chat: OpenCodeGoChat, Responses: OpenCodeGoChat, Anthropic: OpenCodeGoAnthropic}
	if err := Save(goKey); err != nil {
		t.Fatal(err)
	}
	goListed(t, "go", OpenCodeGoChat)
	p, _ := Find("go")
	if !p.ZenFreeOnGo("deepseek-v4.1-flash-free") {
		t.Fatal("deepseek-v4.1-flash-free isn't one of Zen's free models on Go")
	}

	for _, m := range []string{"deepseek-v4.1-flash-free", "hy4-flash-free"} {
		r := p.TestModels(context.Background(), []string{m})[0]
		a := take()
		if !r.OK {
			t.Errorf("%s: %+v (asked %+v)", m, r, a)
			continue
		}
		if len(a) != 1 || a[0].url != "opencode.ai/inference/openai/v1/chat/completions" || a[0].auth != "Bearer sk-go-users-own" ||
			a[0].apiKey != "" || a[0].model != m {
			t.Errorf("%s asked %+v", m, a)
		}
	}
	r := p.TestModels(context.Background(), []string{"glm-5.3"})[0]
	if a := take(); !r.OK || len(a) != 1 || a[0].url != "opencode.ai/inference/go/openai/v1/chat/completions" || a[0].auth != "Bearer sk-go-users-own" {
		t.Errorf("glm-5.3: %+v asked %+v", r, a)
	}

	// Go's list as fetched before it dropped hy4-flash-free: asked at Go,
	// turned away, and asked at Zen's free tier with the user's key
	stale := goKey
	stale.ID = "go-stale"
	if err := Save(stale); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(stale.ID, OpenCodeGoChat, []catalog.Model{{ID: "glm-5.3"}, {ID: "hy4-flash-free"}}); err != nil {
		t.Fatal(err)
	}
	q, _ := Find(stale.ID)
	if q.ZenFreeOnGo("hy4-flash-free") {
		t.Fatal("a model Go's own list has is read as Zen's alone")
	}
	r = q.TestModels(context.Background(), []string{"hy4-flash-free"})[0]
	a := take()
	if !r.OK || len(a) != 2 || a[0].url != "opencode.ai/inference/go/openai/v1/chat/completions" || a[0].auth != "Bearer sk-go-users-own" ||
		a[1].url != "opencode.ai/inference/openai/v1/chat/completions" || a[1].auth != "Bearer sk-go-users-own" {
		t.Errorf("hy4-flash-free on a stale list: %+v asked %+v", r, a)
	}

	// a key Zen's free tier turns away: asked again signed out, as the
	// gateway asks it (RetryZenFreePublic)
	mu.Lock()
	refuseKey = true
	mu.Unlock()
	r = p.TestModels(context.Background(), []string{"deepseek-v4.1-flash-free"})[0]
	a = take()
	if !r.OK || len(a) != 2 || a[0].auth != "Bearer sk-go-users-own" || a[1].auth != "Bearer "+OpenCodeAnonymousKey ||
		a[1].url != a[0].url || strings.Contains(a[1].auth+a[1].apiKey, "sk-go") {
		t.Errorf("key turned away: %+v asked %+v", r, a)
	}
}
