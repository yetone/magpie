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
