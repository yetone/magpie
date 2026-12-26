package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// Bailian's decision model as its API doc gives it (hoky on X: Bailian
// Decision Model answered 404; help.aliyun.com/zh/model-studio/decision-model-api):
// POST https://{WorkspaceId}.<region>.maas.aliyuncs.com/compatible-mode/v1/systemone,
// "Authorization: Bearer $DASHSCOPE_API_KEY", and of the body's model
// "必选 设为 decision-model". The Token Plan's doc
// (token-plan-decision-model) is the same at token-plan.cn-beijing… with
// an sk-sp- key. bailianDocAnswer is that doc's CLI page's answer to its
// noul question, byte for byte (help.aliyun.com/zh/model-studio/cli/decision).
const (
	bailianDocAnswer = `{"model":"decision-model","request_id":"12345678-abcd-1234-abcd-123456789012","answers":{"refund":{"type":"noul","noul":1}},"usage":{"input_tokens":23},"latency_ms":40}`
	// what DashScope answers a model it doesn't serve, the 404 magpie's
	// decision-model-preview had (no real account was asked: this is the
	// shape of its compatible-mode 404s)
	bailianNoModel = `{"error":{"message":"The model ` + "`decision-model-preview`" + ` does not exist or you do not have access to it.","type":"invalid_request_error","param":null,"code":"model_not_found"},"request_id":"x"}`
)

// bailianDocUp is Bailian's System One API as its doc gives it, for every
// region's host: a request that isn't the doc's shape is turned away as
// Bailian would, and each one asked is kept.
type bailianDocUp struct {
	mu    sync.Mutex
	hosts []string
	asked []string // the model of each request answered
}

func (u *bailianDocUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := r.Header.Get("X-Host")
	if !strings.HasSuffix(host, ".maas.aliyuncs.com") || r.Method != http.MethodPost || r.URL.Path != "/compatible-mode/v1/systemone" {
		http.NotFound(w, r)
		return
	}
	if a := r.Header.Get("Authorization"); a != "Bearer sk-ws" && a != "Bearer sk-sp-1" {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"Invalid API-key provided.","type":"invalid_request_error","code":"invalid_api_key"}}`)
		return
	}
	var q struct {
		Model     string                    `json:"model"`
		State     any                       `json:"state"`
		Questions map[string]map[string]any `json:"questions"`
	}
	b, _ := io.ReadAll(r.Body)
	if json.Unmarshal(b, &q) != nil || q.State == nil || len(q.Questions) == 0 {
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	if q.Model != "decision-model" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, bailianNoModel)
		return
	}
	u.mu.Lock()
	u.hosts, u.asked = append(u.hosts, host), append(u.asked, q.Model)
	u.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, bailianDocAnswer)
}

func bailianDocHome(t *testing.T) *bailianDocUp {
	t.Helper()
	isolate(t)
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	up := &bailianDocUp{}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = rewrite{srv}
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	return up
}

// Every plan of the preset, each region's workspace host as the doc lists
// it and the Token Plan's, is asked decision-model on its own host by
// the editor's Test (DetectDecide), Fetch models (fetchDecide), the
// provider's test (the CLI's `provider test` too) and Test models.
func TestBailianDecisionAsTheDocSays(t *testing.T) {
	up := bailianDocHome(t)
	want := map[string]string{
		"cn-beijing":     "ws-1.cn-beijing.maas.aliyuncs.com",
		"ap-southeast-1": "ws-1.ap-southeast-1.maas.aliyuncs.com",
		"us-east-1":      "ws-1.us-east-1.maas.aliyuncs.com",
		"eu-central-1":   "ws-1.eu-central-1.maas.aliyuncs.com",
		"ap-northeast-1": "ws-1.ap-northeast-1.maas.aliyuncs.com",
		"cn-hongkong":    "ws-1.cn-hongkong.maas.aliyuncs.com",
		"token-plan":     "token-plan.cn-beijing.maas.aliyuncs.com",
	}
	pr := Preset("bailian-decision")
	if len(pr.Regions) != len(want) {
		t.Fatalf("plans: %+v", pr.Regions)
	}
	for _, r := range pr.Regions {
		host, ok := want[r.ID]
		if !ok {
			t.Fatalf("a plan the doc doesn't list: %+v", r)
		}
		p := Provider{ID: "bd-" + r.ID, Name: "Bailian Decision Model", Preset: pr.ID, Key: "sk-ws",
			Decide: strings.ReplaceAll(r.Decide, WorkspaceID, "ws-1")}
		if r.ID == "token-plan" {
			p.Key = "sk-sp-1"
		}
		if HostOf(p.Decide) != host {
			t.Fatalf("%s at %s, want %s", r.ID, p.Decide, host)
		}
		n := len(up.asked)
		if d := p.DetectDecide(context.Background(), ""); !d.OK || d.Model != "decision-model" {
			t.Fatalf("%s: Test: %+v", r.ID, d)
		}
		ms, err := p.fetchDecide(context.Background())
		if err != nil || len(ms) != 1 || ms[0].ID != "decision-model" {
			t.Fatalf("%s: Fetch models: %+v %v", r.ID, ms, err)
		}
		if rs := p.Test(context.Background()); len(rs) != 1 || !rs[0].OK || rs[0].Model != "decision-model" {
			t.Fatalf("%s: the provider's test: %+v", r.ID, rs)
		}
		if rs := p.TestModels(context.Background(), []string{"decision-model"}); len(rs) != 1 || !rs[0].OK {
			t.Fatalf("%s: Test models: %+v", r.ID, rs)
		}
		if len(up.asked) != n+4 || up.hosts[len(up.hosts)-1] != host {
			t.Fatalf("%s: asked %v at %v", r.ID, up.asked[n:], up.hosts[n:])
		}
	}
	if f, ok := decideFactOf("decision-model"); !ok || f.context != 268_288 {
		t.Fatalf("decision-model's window: %+v", f)
	}
}

// An account saved before 12-15 names the preview id: as the models
// picked for it, in its cached list, and in a routing group's classifier
// ("bailian-decision/decision-model-preview"). Each is the decision model
// now, listed as decision-model and asked as it, by every route.
func TestBailianDecisionSavedPreview(t *testing.T) {
	up := bailianDocHome(t)
	const preview = "decision-model-preview"
	ws := Provider{ID: "bailian-decision", Name: "Bailian Decision Model", Preset: "bailian-decision", Key: "sk-ws",
		Decide: "https://ws-1.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", Models: []string{preview}}
	if err := Save(ws); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(ws.ID, ws.Decide, []catalog.Model{{ID: preview, Name: "Decision model (preview)"}}); err != nil {
		t.Fatal(err)
	}
	plan, err := FromPreset("bailian-token-plan")
	if err != nil {
		t.Fatal(err)
	}
	plan.Key = "sk-sp-1"
	if err := Save(plan); err != nil {
		t.Fatal(err)
	}
	saved, err := Find(ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(saved.Models, []string{"decision-model"}) {
		t.Fatalf("picked %v", saved.Models)
	}
	if saved.Jev() != "decision-model" {
		t.Fatalf("asked as %s", saved.Jev())
	}
	if ms := saved.decideListed(); len(ms) != 1 || ms[0].ID != "decision-model" || ms[0].Name != "Decision model" {
		t.Fatalf("listed: %+v", ms)
	}
	var offered []string
	for _, e := range Deciders() {
		offered = append(offered, e.ID+"="+e.Model)
	}
	if !slices.Contains(offered, ws.ID+"/decision-model=decision-model") || slices.ContainsFunc(offered, func(s string) bool { return strings.Contains(s, preview) }) {
		t.Fatalf("offered %v", offered)
	}
	for _, asked := range []string{ws.ID + "/" + preview, ws.ID + "/decision-model", plan.ID + "/" + preview, plan.ID + "/decision-model"} {
		if _, m, err := RouteDecider(asked); err != nil || m != "decision-model" {
			t.Fatalf("route %s: %s %v", asked, m, err)
		}
	}
	if !plan.DecidesModel(preview) || !plan.OnlyDecides(preview) {
		t.Fatalf("the Token Plan's saved classifier is no decision model")
	}
	n := len(up.asked)
	if err := saved.AskSystemOne(context.Background(), preview); err != nil {
		t.Fatal(err)
	}
	if rs := saved.TestModels(context.Background(), []string{preview}); len(rs) != 1 || !rs[0].OK {
		t.Fatalf("Test models %s: %+v", preview, rs)
	}
	if err := plan.AskSystemOne(context.Background(), preview); err != nil {
		t.Fatal(err)
	}
	if len(up.asked) != n+3 {
		t.Fatalf("asked %v", up.asked[n:])
	}
	// a dated snapshot or a fine-tune is the user's own id, and any other
	// vendor's decision model goes as it was named
	if got := saved.DecideModelSent("decision-model-preview-2026-09-24"); got != "decision-model-preview-2026-09-24" {
		t.Fatalf("snapshot sent as %s", got)
	}
	if got := (&Provider{Decide: "https://decide.example.com/v1"}).DecideModelSent(preview); got != preview {
		t.Fatalf("another vendor's %s sent as %s", preview, got)
	}
}
