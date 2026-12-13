package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// 辰林鸭 on Discord: a routing group told a 512K window (its own, typed)
// with Kimi K3 in it was listed to Antigravity with maxOutputTokens 512000,
// its window, and every swarm member failed at start: agy keeps the output
// free of the window (its checkpoint limit is maxTokens less the larger of
// maxOutputTokens and 40000, else maxTokens less 40000, and must then fit
// in maxTokens less maxOutputTokens), so nothing was left ("上下文窗口
// 512000 / 最大输出 512000 / 所需上下文预算 472000"). The members are the
// bundled models.dev figures: Kimi K3's 1048576 is a budget its window
// shares, and the group's reply limit is told leaving the window room; a
// Max output typed on the group is told as typed.
func TestAntigravityGroupOutputLeavesRoom(t *testing.T) {
	t.Cleanup(provider.AntigravityBuiltinForTest())
	setup(t, provider.Chat, &fake{})
	if err := provider.Save(provider.Provider{ID: "rk", Name: "RK", Key: "k", Chat: "http://127.0.0.1:1/v1",
		Models: []string{"kimi-k3", "claude-opus-4-8", "gpt-5.5"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("rk", "http://127.0.0.1:1/v1", []catalog.Model{
		{ID: "kimi-k3", Context: 1048576, Output: 1048576},
		{ID: "claude-opus-4-8", Context: 1000000, Output: 128000},
		{ID: "gpt-5.5", Context: 1050000, Output: 128000},
	}); err != nil {
		t.Fatal(err)
	}
	all := []string{"rk/kimi-k3", "rk/claude-opus-4-8", "rk/gpt-5.5"}
	for _, g := range []provider.Group{
		{ID: "swarm", Name: "Swarm", Members: all, Context: 512000},
		{ID: "own", Name: "Own", Members: all, Context: 512000, Output: 64000},
		{ID: "pair", Name: "Pair", Members: all[1:], Context: 512000},
		{ID: "whole", Name: "Whole", Members: all},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest("GET", "/v1/models?format="+AntigravityFormat, nil)
	req.Header.Set("Authorization", "Bearer "+TokenFor("antigravity"))
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, req)
	var got struct {
		List []map[string]any `json:"list"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for id, want := range map[string][2]int{
		provider.GroupPrefix + "swarm": {512000, 128000}, // Kimi K3's 1048576 beside 512000: a quarter of the window
		provider.GroupPrefix + "own":   {512000, 64000},  // typed on the group
		provider.GroupPrefix + "pair":  {512000, 128000}, // Claude's and GPT's own 128000, as listed
		provider.GroupPrefix + "whole": {1050000, 262500},
		"rk/kimi-k3":                   {1048576, 262144}, // its own window, as long as its output
		"rk/claude-opus-4-8":           {1000000, 128000},
	} {
		seen := false
		for _, m := range got.List {
			mid, _ := m["modelId"].(string)
			if mid != id && !strings.HasPrefix(mid, id+":") {
				continue
			}
			seen = true
			window, _ := m["maxTokens"].(float64)
			out, _ := m["maxOutputTokens"].(float64)
			if int(window) != want[0] || int(out) != want[1] {
				t.Errorf("%s: maxTokens %v, maxOutputTokens %v; want %d, %d", mid, m["maxTokens"], m["maxOutputTokens"], want[0], want[1])
			}
			// agy's own check (GetDefaultCheckpointConfigForModel, then
			// ClampCheckpointConfigForModelInfo and its validation)
			limit := int(window) - max(int(out), 40000)
			if limit <= 0 {
				limit = int(window) - 40000
			}
			if limit > int(window)-int(out) {
				t.Errorf("%s: agy's checkpoint limit %d is over its window %d less its output %d", mid, limit, int(window), int(out))
			}
		}
		if !seen {
			t.Errorf("%s not listed: %s", id, rec.Body)
		}
	}
}
