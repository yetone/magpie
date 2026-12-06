package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// xMopf7RF on X: Memory's "Learn from conversations" on a Codex account's
// gpt-6-luna, its reasoning picked at Max, went to the ChatGPT backend at
// xhigh. gpt-6-luna takes max (Codex's own models.json, testdata
// codex-rust-v0.166.0), and the row offers it; the side request asked it
// as a thinking budget, and budgetOf gives xhigh and max the same 32000,
// which the Responses route read back as xhigh. Max now reaches the
// backend as max, and the call is listed at max, asked and sent; every
// other level goes as before. A routing group's member fixed at Max,
// asked from a Messages client without output_config, is the same path
// (withFixedEffort) and goes at max too.
func TestSideMaxReachesCodex(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	codexUpstreamAt(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent = append(sent, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"gpt-6-luna"}}`,
			`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"msg_1","role":"assistant","content":[{"type":"output_text","text":"[]"}]}}`,
			`data: {"type":"response.completed","response":{"id":"r1","status":"completed","output":[],"usage":{"input_tokens":5,"output_tokens":1}}}`))
	})
	if err := provider.Save(provider.Provider{ID: "codex", Models: []string{"gpt-6-luna"}}); err != nil {
		t.Fatal(err)
	}
	// the account's list as the ChatGPT backend gives it, which is what
	// Codex's models.json says of gpt-6-luna
	if err := catalog.SaveLive("codex", provider.CodexBase, []catalog.Model{{ID: "gpt-6-luna", Efforts: []string{"low", "medium", "high", "xhigh", "max"}}}); err != nil {
		t.Fatal(err)
	}
	if lv := ModelEfforts("codex/gpt-6-luna"); !slices.Contains(lv, "max") {
		t.Fatalf("gpt-6-luna's levels %q, which the row offers", lv)
	}
	s := New()
	h := s.Handler()
	ask := func(body []byte) gjson.Result {
		t.Helper()
		r := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(string(body)))
		r.RemoteAddr, r.Host = "127.0.0.1:50000", "127.0.0.1:3425"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("anthropic-version", "2023-06-01")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(sent) == 0 {
			t.Fatal("nothing reached the backend")
		}
		return gjson.Parse(sent[len(sent)-1])
	}
	const plain = `{"model":"codex/gpt-6-luna","max_tokens":4096,"system":"s","messages":[{"role":"user","content":"u"}]}`
	for _, want := range []string{"low", "medium", "high", "xhigh", "max"} {
		q := ask(WithSideEffort([]byte(plain), "codex/gpt-6-luna", want))
		if got := q.Get("reasoning.effort").String(); got != want {
			t.Errorf("picked %s, the backend was sent %q: %s", want, got, q.Raw)
		}
	}
	// the call is listed at the level it went at, asked and sent
	rs := s.Trace(t.Context(), 0, 0).Routes
	if len(rs) == 0 {
		t.Fatal("no call listed")
	}
	last := rs[0]
	for _, r := range rs {
		if r.Time.After(last.Time) {
			last = r
		}
	}
	if last.Effort != "max" || len(last.Tries) == 0 || last.Tries[len(last.Tries)-1].Effort != "max" {
		t.Errorf("listed at %q, tries %+v", last.Effort, last.Tries)
	}

	// a member fixed at max, from a Messages request that asks no level or
	// a budget alone
	for _, in := range []string{plain, `{"model":"codex/gpt-6-luna","max_tokens":40000,"thinking":{"type":"enabled","budget_tokens":10000},"messages":[{"role":"user","content":"u"}]}`} {
		if got := requestEffort(provider.Anthropic, withFixedEffort(provider.Anthropic, []byte(in), "max")); got != "max" {
			t.Errorf("fixed at max from %s: read as %q", in, got)
		}
	}
}

// A Claude that thinks with a budget and before adaptive thinking is sent
// the budget alone, as the searcher asks one (searchBody): output_config's
// effort isn't its. Asked a level a budget can't say, it goes as before.
func TestSideMaxOldClaudeBudgetAlone(t *testing.T) {
	const old = `{"model":"claude-sonnet-4-5","max_tokens":40000,"messages":[{"role":"user","content":"u"}]}`
	got := withFixedEffort(provider.Anthropic, []byte(old), "max")
	if gjson.GetBytes(got, "output_config").Exists() || gjson.GetBytes(got, "thinking.budget_tokens").Int() != 32000 {
		t.Errorf("an older Claude at max was sent %s", got)
	}
	// a level its budget says goes as it did: no output_config beside it
	for _, e := range []string{"low", "medium", "high", "xhigh"} {
		if b := withFixedEffort(provider.Anthropic, []byte(`{"model":"gpt-6-luna","max_tokens":40000,"messages":[]}`), e); gjson.GetBytes(b, "output_config").Exists() {
			t.Errorf("%s was sent %s", e, b)
		}
	}
}
