package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Claude Desktop shows a gateway model of 1M tokens or more twice, its
// plain entry and a "1M context window" one it adds itself (#1272: 21
// models made 34 entries). With DesktopLongest on, such a model is listed
// by its "[1m]" id alone, so Desktop's menu has one entry per model, told
// as the 1M one by the "1M context window" Desktop gives its own (a lone
// "[1m]" row was shown as the plain model: 杰多夫 on Discord). One past
// 200K and under 1M (872K) is listed by its "[1m]" id whether or not
// (RQuantum198888 on X: Desktop 5.11492 runs a plain id at 200K, and
// offers no 1M entry for it), described by its own size and told its own
// window, and a request on either id, or on the plain id a session was
// saved with, is still served.
func TestClaudeDesktopLongestOnly(t *testing.T) {
	f := &fake{reply: sse(
		`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":1,"output_tokens":0}}}`,
		`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)}
	up := setup(t, provider.Anthropic, f)
	p := provider.Provider{ID: "vend", Name: "Vend", Key: "k", Anthropic: up.URL, Models: []string{"deepseek-v4-pro", "exo-free", "claude-opus-4-8"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	for model, n := range map[string]int{"deepseek-v4-pro": 1_048_576, "exo-free": 872_000, "claude-opus-4-8": 1_000_000} {
		now, err := provider.Find(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := provider.SetContext(*now, model, n); err != nil {
			t.Fatal(err)
		}
	}
	type row struct {
		ID       string `json:"id"`
		MaxInput int    `json:"max_input_tokens"`
		Said     string `json:"description"`
	}
	list := func() map[string]row {
		t.Helper()
		req := httptest.NewRequest("GET", "/v1/models?limit=1000", nil)
		req.Header.Set("x-api-key", TokenFor("claude-desktop"))
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		var out struct{ Data []row }
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		got := map[string]row{}
		for _, d := range out.Data {
			got[DesktopCatalogID(strings.TrimSuffix(d.ID, "[1m]"))] = d
		}
		return got
	}
	// the entries Desktop's menu makes of the list: one per row, and one
	// more for a row of 1M or more whose id has no "[1m]"
	entries := func(rows map[string]row) int {
		n := 0
		for _, r := range rows {
			n++
			if r.MaxInput >= 1_000_000 && !strings.HasSuffix(r.ID, "[1m]") {
				n++
			}
		}
		return n
	}

	off := list()
	if entries(off) != len(off)+2 {
		t.Fatalf("off: %d entries of %d rows, want two 1M extras: %v", entries(off), len(off), off)
	}
	for id, r := range off {
		if strings.HasSuffix(r.ID, "[1m]") != (id == "vend/exo-free") {
			t.Fatalf("off: %s listed as %s", id, r.ID)
		}
	}

	s := settings.Load()
	s.DesktopLongest = true
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	on := list()
	if entries(on) != len(on) || len(on) != len(off) {
		t.Fatalf("on: %d entries of %d rows (off had %d rows): %v", entries(on), len(on), len(off), on)
	}
	for id, want := range map[string]string{
		"vend/deepseek-v4-pro": off["vend/deepseek-v4-pro"].ID + "[1m]",
		"vend/claude-opus-4-8": off["vend/claude-opus-4-8"].ID + "[1m]",
		"vend/exo-free":        off["vend/exo-free"].ID,
		"fake/m1":              off["fake/m1"].ID,
	} {
		if r := on[id]; r.ID != want {
			t.Errorf("on: %s listed as %q, want %q", id, r.ID, want)
		}
	}
	// a row Desktop names after its catalog says its provider as well
	// (desktopSaidBy)
	said := func(r row, long bool) string {
		var s []string
		switch {
		case long && r.MaxInput < 1_000_000:
			s = append(s, "872K context window")
		case long:
			s = append(s, "1M context window")
		}
		if strings.Contains(r.ID, ".anthropic.") {
			s = append(s, "Vend")
		}
		return strings.Join(s, " · ")
	}
	for id, r := range on {
		if want := said(r, strings.HasSuffix(r.ID, "[1m]")); r.Said != want {
			t.Errorf("on: %s (%s) described %q, want %q", id, r.ID, r.Said, want)
		}
	}
	for id, r := range off {
		if want := said(r, strings.HasSuffix(r.ID, "[1m]")); r.Said != want {
			t.Errorf("off: %s (%s) described %q, want %q", id, r.ID, r.Said, want)
		}
	}
	if r := on["vend/exo-free"]; r.MaxInput != 872_000 {
		t.Errorf("exo-free's window told as %d, want its own 872000", r.MaxInput)
	}

	// the 1M id and the plain id an older session holds both reach the model
	exo := strings.TrimSuffix(on["vend/exo-free"].ID, "[1m]")
	for _, id := range []string{on["vend/deepseek-v4-pro"].ID, off["vend/deepseek-v4-pro"].ID, exo + "[1m]", exo} {
		f.calls = 0
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"`+id+`","max_tokens":10,"stream":true,"tools":[{"name":"t","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("x-api-key", TokenFor("claude-desktop"))
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		var sent struct{ Model string }
		want := "deepseek-v4-pro"
		if strings.HasPrefix(id, exo) {
			want = "exo-free"
		}
		if rec.Code != 200 || f.calls != 1 || json.Unmarshal(f.got, &sent) != nil || sent.Model != want {
			t.Fatalf("%s: %d %s, %d calls, sent %s", id, rec.Code, rec.Body, f.calls, f.got)
		}
	}
}

// #10077: an ordered routing group with an explicit 500K window whose first
// available member is Claude (directly or via a nested subgroup) is shown to
// Claude Desktop under its group alias, not a native Claude model id. Without
// "[1m]" Claude Code clamped it to Desktop's 200K cap. A 200K group and a
// single Claude model stay unchanged, and both the "[1m]" alias and the bare
// alias route to the group's first member.
func TestClaudeDesktopMidWindowGroupWithClaudeFirst(t *testing.T) {
	f := &fake{reply: sse(
		`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":1,"output_tokens":0}}}`,
		`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)}
	up := setup(t, provider.Anthropic, f)
	p := provider.Provider{
		ID: "vend", Name: "Vend", Key: "k", Anthropic: up.URL,
		Models:   []string{"claude-sonnet-5-5", "gpt-6"},
		Contexts: map[string]int{"claude-sonnet-5-5": 500_000, "gpt-6": 500_000},
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	for _, g := range []provider.Group{
		{ID: "claude-first", Name: "Claude First", Routing: provider.Ordered, Members: []string{"vend/claude-sonnet-5-5", "vend/gpt-6"}, Context: 500_000},
		{ID: "non-claude-first", Name: "Non-Claude First", Routing: provider.Ordered, Members: []string{"vend/gpt-6", "vend/claude-sonnet-5-5"}, Context: 500_000},
		{ID: "sub-claude", Name: "Sub Claude", Routing: provider.Ordered, Members: []string{"vend/claude-sonnet-5-5"}, Context: 500_000},
		{ID: "nested-claude", Name: "Nested Claude", Routing: provider.Ordered, Members: []string{"group/sub-claude", "vend/gpt-6"}, Context: 500_000},
		{ID: "claude-200k", Name: "Claude 200K", Routing: provider.Ordered, Members: []string{"vend/claude-sonnet-5-5", "vend/gpt-6"}, Context: 200_000},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	type row struct {
		ID       string `json:"id"`
		MaxInput int    `json:"max_input_tokens"`
		Said     string `json:"description"`
	}
	req := httptest.NewRequest("GET", "/v1/models?limit=1000", nil)
	req.Header.Set("x-api-key", TokenFor("claude-desktop"))
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, req)
	var out struct{ Data []row }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	got := map[string]row{}
	for _, d := range out.Data {
		got[DesktopCatalogID(strings.TrimSuffix(d.ID, "[1m]"))] = d
	}

	for _, id := range []string{"group/claude-first", "group/non-claude-first", "group/nested-claude"} {
		r, ok := got[id]
		if !ok {
			t.Fatalf("%s missing from /v1/models: %v", id, got)
		}
		if !strings.HasSuffix(r.ID, "[1m]") {
			t.Errorf("%s listed as %q, want [1m] suffix", id, r.ID)
		}
		if r.MaxInput != 500_000 || r.Said != "500K context window" {
			t.Errorf("%s: max_input=%d desc=%q, want 500000 and %q", id, r.MaxInput, r.Said, "500K context window")
		}
	}
	for _, id := range []string{"group/claude-200k", "vend/claude-sonnet-5-5"} {
		r, ok := got[id]
		if !ok {
			t.Fatalf("%s missing from /v1/models: %v", id, got)
		}
		if strings.HasSuffix(r.ID, "[1m]") {
			t.Errorf("%s listed as %q, want no [1m] suffix", id, r.ID)
		}
	}

	// Both the [1m] group alias and the bare alias route to the first member.
	cf := got["group/claude-first"].ID
	bare := strings.TrimSuffix(cf, "[1m]")
	for _, id := range []string{cf, bare} {
		f.calls = 0
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"`+id+`","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("x-api-key", TokenFor("claude-desktop"))
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		var sent struct{ Model string }
		if rec.Code != 200 || f.calls != 1 || json.Unmarshal(f.got, &sent) != nil || sent.Model != "claude-sonnet-5-5" {
			t.Fatalf("%s: %d %s, %d calls, sent %s", id, rec.Code, rec.Body, f.calls, f.got)
		}
	}
}
