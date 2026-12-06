package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/codexsummary"
	"github.com/yetone/magpie/internal/provider"
)

// canlee886 on X: Codex App on a ChatGPT Plus account, with a cap set in
// magpie and credits off, so the account was held though ChatGPT still
// had allowance. The thread was switched to Grok, then to Azure, and
// every turn stopped at once on "Compaction interrupted" and "You've hit
// your usage limit", with no request on the Routing page. Codex compacts
// a thread on the model it is leaving before the first turn on the new
// one (model_downshift), on CodexPath too, and that went to the held
// account: refused, every turn, as the old model stays Codex's previous
// one until a compaction gets through. It is compacted locally now, and
// the refusal magpie gave the old model's compaction has its row on the
// Routing page, not only in the usage log.
func TestCodexPathCappedLeavingModelCompactsLocally(t *testing.T) {
	codexSignedIn(t)
	b := newResetBackend(t)
	if err := provider.SetAccountCap("codex", "me@example.com", 80); err != nil {
		t.Fatal(err)
	}
	capUsage(t, map[string]float64{"me@example.com": 85})
	meta := `{"session_id":"th1","thread_id":"th1","turn_id":"tu1","request_kind":"compaction","compaction":{"trigger":"auto","reason":"model_downshift","implementation":"responses_compaction_v2","phase":"pre_turn","strategy":"memento"}}`
	cm, _ := json.Marshal(map[string]string{"x-codex-turn-metadata": meta})
	body := `{"model":"gpt-5.5","stream":true,"prompt_cache_key":"th1","client_metadata":` + string(cm) + `,"input":[` +
		`{"type":"message","role":"user","content":[{"type":"input_text","text":"build the parser"}]},` +
		`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"the parser is built"}]},` +
		`{"type":"compaction_trigger"}]}`
	s := New()
	h := s.Handler()
	// the next turns ask it again: each is answered (no guard holds it)
	for i := range 4 {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer chatgpt-token")
		req.Header.Set("chatgpt-account-id", "acct-1")
		req.Header.Set(turnMetadataHeader, meta)
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("try %d: %d %s", i, rec.Code, rec.Body.String())
		}
		summary := ""
		for _, l := range strings.Split(rec.Body.String(), "\n") {
			d, ok := strings.CutPrefix(l, "data: ")
			if !ok || gjson.Get(d, "type").Str != "response.output_item.done" {
				continue
			}
			if msg, ours := codexsummary.Message(gjson.Get(d, "item.encrypted_content").Str); ours {
				j, _ := json.Marshal(msg)
				summary = string(j)
			}
		}
		if !strings.Contains(summary, "build the parser") || !strings.Contains(summary, "the parser is built") {
			t.Fatalf("try %d: no local summary of the thread: %q\n%s", i, summary, rec.Body.String())
		}
	}
	if tried, _ := b.seen(); tried != "" {
		t.Fatalf("the account held at its cap was asked: %v", tried)
	}
	// the held account's refusal is on the Routing page, with why
	s.trace.mu.Lock()
	defer s.trace.mu.Unlock()
	n := 0
	for _, r := range s.trace.routes {
		if r.Done && r.Status == 429 && r.Error != "" {
			n++
		}
	}
	if n != 4 {
		var got []string
		for _, r := range s.trace.routes {
			j, _ := json.Marshal(map[string]any{"model": r.Model, "kind": r.Kind, "done": r.Done, "status": r.Status, "error": r.Error})
			got = append(got, string(j))
		}
		t.Fatalf("%d refused rows on the Routing page, want 4: %v", n, got)
	}
}

// A request serve answers itself before routing it (an unknown model, a
// switched-off one, an account held at its cap...) has its row on the
// Routing page, as in the usage log, with the status and why. Before, it
// was in the usage log alone.
func TestTurnedAwayRequestHasARoute(t *testing.T) {
	s := New()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"nobody-serves-this","messages":[{"role":"user","content":"hi"}]}`))
	s.Handler().ServeHTTP(rec, req)
	if rec.Code < 400 {
		t.Fatalf("an unknown model answered %d %s", rec.Code, rec.Body.String())
	}
	s.trace.mu.Lock()
	defer s.trace.mu.Unlock()
	for _, r := range s.trace.routes {
		if r.Model == "nobody-serves-this" && r.Done && r.Status == rec.Code && r.Error != "" {
			return
		}
	}
	var got []string
	for _, r := range s.trace.routes {
		got = append(got, r.Model)
	}
	t.Fatalf("no finished row for the refused request (%d): %v", rec.Code, got)
}
