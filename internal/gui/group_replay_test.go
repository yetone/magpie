package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// groups/replay runs the group it is sent, drafted and unsaved, over the
// requests the routing history kept, and saves nothing: a long request
// goes to the member its rule names, a short one to no rule.
func TestGroupReplayRoute(t *testing.T) {
	sandboxHome(t)
	if err := provider.Save(provider.Provider{ID: "acme", Name: "Acme", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"big", "small"}}); err != nil {
		t.Fatal(err)
	}
	dir := gateway.HistoryDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	var lines []string
	for i, n := range []int{80_000, 2_000} {
		b, _ := json.Marshal(gateway.Route{Time: now.Add(time.Duration(i) * time.Second), Agent: "claude", Session: "s" + string(rune('a'+i)), Prompt: &gateway.Prompt{Tokens: n, Turns: 1}})
		lines = append(lines, string(b))
	}
	if err := os.WriteFile(filepath.Join(dir, now.Format("2006-01-02")+".jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/replay", strings.NewReader(`{"group": {"id": "draft", "name": "Draft", "members": ["acme/small", "acme/big"], "routing": "order", "rules": [{"use": "acme/big", "tokens": 50000}]}}`)))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var got gateway.ReplayResult
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Requests != 2 || got.Scope != "all" || got.Fallback != 1 || got.FallbackTo != "acme/small" || len(got.Members) != 1 || got.Members[0] != (gateway.ReplayCount{Member: "acme/big", N: 1}) {
		t.Fatalf("%s", w.Body)
	}
	if got.Rows[0].Tokens != 2_000 || got.Rows[1].Use != "acme/big" || got.Rows[1].Rule != 1 {
		t.Fatalf("rows %s", w.Body)
	}
	for _, g := range provider.Groups() {
		if g.ID == "draft" {
			t.Fatal("the draft was saved")
		}
	}
	// a group that can't be is said so
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/replay", strings.NewReader(`{"group": {"id": "draft", "name": "Draft"}}`)))
	if w.Code == 200 {
		t.Fatalf("a group with no members: %d %s", w.Code, w.Body)
	}
}

// A draft whose classifier is a decision model (AgentCompass's Mode B,
// VantH_off on X) is tried on recent requests as any other: groups/draft
// answers it, and groups/replay takes the same group, its intent turns
// left to the classifier as they come, nothing asked and nothing saved.
func TestGroupReplayDraftWithDecisionClassifier(t *testing.T) {
	const cl = "agentcompass/agentcompass-systemone"
	draftFixture(t, `{"name": "By task", "summary": "AgentCompass judges each turn.", "members": ["acme/big", "acme/small"], "routing": "order",
		"rules": [{"use": "acme/big", "intent": "a hard task"}, {"use": "acme/small", "intent": "an easy task"}], "classifier": "`+cl+`"}`)
	if err := provider.Save(provider.Provider{ID: "agentcompass", Name: "AgentCompass", Key: "k", Decide: "http://127.0.0.1:1/v1", Models: []string{"agentcompass-systemone"}}); err != nil {
		t.Fatal(err)
	}
	dir := gateway.HistoryDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	b, _ := json.Marshal(gateway.Route{Time: now, Agent: "claude", Session: "s", Prompt: &gateway.Prompt{Tokens: 2_000, Turns: 1}})
	if err := os.WriteFile(filepath.Join(dir, now.Format("2006-01-02")+".jsonl"), append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	w := postDraft(t, `{"text": "按任务难度挑模型", "lang": "zh"}`)
	if w.Code != 200 {
		t.Fatalf("draft: %d %s", w.Code, w.Body)
	}
	var d struct {
		Group json.RawMessage `json:"group"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil || !strings.Contains(string(d.Group), cl) {
		t.Fatalf("draft %s: want %s as its classifier", w.Body, cl)
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/replay", strings.NewReader(`{"group": `+string(d.Group)+`}`)))
	if w.Code != 200 {
		t.Fatalf("replay: %d %s", w.Code, w.Body)
	}
	var got gateway.ReplayResult
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Requests != 1 || got.Classifier != cl || got.Decided != 1 {
		t.Fatalf("replay %s: want the turn left to %s", w.Body, cl)
	}
	for _, g := range provider.Groups() {
		if g.Name == "By task" {
			t.Fatal("the draft was saved")
		}
	}
}

// A draft's models found by its patterns are tried on recent requests as
// the gateway routes them (Jiabubu on Discord): first where the user
// placed them, not left out for the models it names.
func TestGroupReplayRouteMatched(t *testing.T) {
	sandboxHome(t)
	if err := provider.Save(provider.Provider{ID: "acme", Name: "Acme", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"big", "small"}}); err != nil {
		t.Fatal(err)
	}
	dir := gateway.HistoryDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	b, _ := json.Marshal(gateway.Route{Time: now, Agent: "claude", Session: "s", Prompt: &gateway.Prompt{Tokens: 2_000, Turns: 1}})
	if err := os.WriteFile(filepath.Join(dir, now.Format("2006-01-02")+".jsonl"), append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	for body, first := range map[string]string{
		`{"group": {"id": "draft", "name": "Draft", "match": ["acme/*"], "routing": "order"}}`:                                                                 "acme/big",
		`{"group": {"id": "draft", "name": "Draft", "match": ["acme/*"], "placed": ["acme/small", "acme/big"], "routing": "order"}}`:                           "acme/small",
		`{"group": {"id": "draft", "name": "Draft", "members": ["acme/big"], "match": ["acme/s*"], "placed": ["acme/small", "acme/big"], "routing": "order"}}`: "acme/small",
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/replay", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		var got gateway.ReplayResult
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Requests != 1 || got.FallbackTo != first {
			t.Fatalf("%s: %s", body, w.Body)
		}
	}
}
