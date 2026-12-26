package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// summaryUpstream is a Responses upstream that summarises and counts the
// bodies it was sent.
func summaryUpstream(t *testing.T) (url string, count func() int) {
	t.Helper()
	var mu sync.Mutex
	n := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		n++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, summaryReply)
	}))
	t.Cleanup(up.Close)
	return up.URL + "/v1", func() int { mu.Lock(); defer mu.Unlock(); return n }
}

// 0neB1aze on X: Codex's memories can be put on a model of its own, its
// compaction could not. A compaction magpie makes goes on the model set
// for it; unset, it stays on the session's.
func TestCodexCompactOnItsOwnModel(t *testing.T) {
	setup(t, provider.Responses, &fake{t: t})
	sessionURL, session := summaryUpstream(t)
	otherURL, other := summaryUpstream(t)
	for _, p := range []provider.Provider{
		{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Responses: sessionURL},
		{ID: "cheap", Name: "Cheap", Key: "k", Models: []string{"m2"}, Responses: otherURL},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	code, body := codexPost(t, systemCompaction)
	if code != 200 || session() != 1 || other() != 0 {
		t.Fatalf("unset: %d %s; session %d, other %d", code, body, session(), other())
	}
	if err := provider.SetCodexCompactModel("cheap/m2"); err != nil {
		t.Fatal(err)
	}
	code, body = codexPost(t, systemCompaction)
	if code != 200 || session() != 1 || other() != 1 {
		t.Fatalf("set: %d %s; session %d, other %d", code, body, session(), other())
	}
	if sum := compactedText(t, body); !strings.Contains(sum, "SUMMARY") {
		t.Errorf("summary %q", sum)
	}
}

// A compaction a ChatGPT account seals, or one put on such a model, is
// left where it is: only the account that wrote the summary reads it.
func TestCodexCompactToLeavesNative(t *testing.T) {
	fresh(t)
	if err := provider.SetCodexCompactModel("cheap/m2"); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/", nil)
	never := func(string) bool { return false }
	if to := codexCompactTo(r, "fake/m1", true, never); to != "" {
		t.Errorf("a native compaction moved to %s", to)
	}
	if to := codexCompactTo(r, "fake/m1", false, func(string) bool { return true }); to != "" {
		t.Errorf("moved to a model that compacts natively: %s", to)
	}
}

// codexLocalCompaction is the compaction Codex makes itself under a
// provider table of its own (not named "OpenAI"): the conversation, then
// its compaction prompt as the last user message, a plain /responses turn.
var codexLocalCompaction = `{"model":"fake/m1","stream":true,"store":false,"prompt_cache_key":"thread-mahiro",
  "input":[{"type":"message","role":"developer","content":[{"type":"input_text","text":"You are Codex, a coding agent."}]},
  {"type":"message","role":"user","content":[{"type":"input_text","text":"fix the login bug"}]},
  {"type":"message","role":"assistant","content":[{"type":"output_text","text":"I fixed main.go"}]},
  {"type":"message","role":"user","content":[{"type":"input_text","text":` + quote(codexCompactPrompt) + `}]}]}`

// Mahiro on Discord: Codex on a custom provider through magpie's /v1,
// its compaction model set to Terra, compacted on the session's model
// (Astra). Only CodexPath's trigger went on the model set; /v1's trigger
// (codexCompact) and the compaction Codex asks itself (KindCompact) went
// on the model asked. Each goes on the model set now, the Routing page
// says why, and the session's own turns, another agent's compaction and
// an unset model stay on the session's model.
func TestCodexCompactOnItsOwnModelOnV1(t *testing.T) {
	for _, tc := range []struct {
		name, body, subagent string
	}{
		{"compaction_trigger", systemCompaction, ""},
		{"Codex's own compaction", codexLocalCompaction, ""},
		{"Codex's own compaction, marked", codexLocalCompaction, "compact"},
		{"Codex's own compaction quoting compaction_trigger", strings.Replace(codexLocalCompaction, `"fix the login bug"`, `"compaction_trigger"`, 1), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup(t, provider.Responses, &fake{t: t})
			sessionURL, session := summaryUpstream(t)
			otherURL, other := summaryUpstream(t)
			for _, p := range []provider.Provider{
				{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Responses: sessionURL},
				{ID: "cheap", Name: "Cheap", Key: "k", Models: []string{"m2"}, Responses: otherURL},
			} {
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
			}
			s := New()
			ask := func(body, ua, subagent string) {
				t.Helper()
				req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("User-Agent", ua)
				if subagent != "" {
					req.Header.Set("X-Openai-Subagent", subagent)
				}
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, req)
				if rec.Code != 200 {
					t.Fatalf("%d %s", rec.Code, rec.Body)
				}
			}
			const codexUA = "codex_cli_rs/0.171.0 (Mac OS 26.2.0; arm64) iTerm.app/3.6.6"
			ask(tc.body, codexUA, tc.subagent)
			if session() != 1 || other() != 0 {
				t.Fatalf("unset: session %d, other %d", session(), other())
			}
			if err := provider.SetCodexCompactModel("cheap/m2"); err != nil {
				t.Fatal(err)
			}
			ask(tc.body, codexUA, tc.subagent)
			if session() != 1 || other() != 1 {
				t.Fatalf("set: the compaction went on the session's model: session %d, other %d", session(), other())
			}
			if r := lastRoute(s); r.Moved == nil || *r.Moved != (ModelMove{To: "cheap/m2", Why: movedCodexCompact}) {
				t.Fatalf("trace: kind %q moved %+v", r.Kind, r.Moved)
			}
			// a turn of the session stays on its model
			ask(`{"model":"fake/m1","stream":true,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"go on"}]}]}`, codexUA, "")
			if session() != 2 || other() != 1 {
				t.Fatalf("turn: session %d, other %d", session(), other())
			}
			if tc.body == codexLocalCompaction {
				// another agent's compaction is not Codex's to move
				ask(tc.body, "", "")
				if session() != 3 || other() != 1 {
					t.Fatalf("another agent's compaction: session %d, other %d", session(), other())
				}
			}
			// left out of Codex's list, the model picked still does it (#11568)
			if err := provider.SetHiddenModels("codex", []string{"cheap/m2"}); err != nil {
				t.Fatal(err)
			}
			had := session()
			ask(tc.body, codexUA, tc.subagent)
			if session() != had || other() != 2 {
				t.Fatalf("hidden from Codex: session %d (was %d), other %d", session(), had, other())
			}
		})
	}
}

// A compaction its provider seals is left on the model asked, whoever
// asks: /responses/compact, and a trigger still in the body (asked of a
// provider that compacts natively). Only the writer reads its item (#1099).
func TestCodexCompactServedLeavesSealed(t *testing.T) {
	fresh(t)
	for _, p := range []provider.Provider{
		{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Responses: "http://127.0.0.1:1/v1"},
		{ID: "cheap", Name: "Cheap", Key: "k", Models: []string{"m2"}, Responses: "http://127.0.0.1:1/v1"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SetCodexCompactModel("cheap/m2"); err != nil {
		t.Fatal(err)
	}
	s := New()
	codex := func() *http.Request {
		r := httptest.NewRequest("POST", "/v1/responses", nil)
		r.Header.Set("User-Agent", "codex_cli_rs/0.171.0")
		return r
	}
	local := []byte(codexLocalCompaction)
	if to := s.codexCompactServed(codex(), "", KindCompact, "fake/m1", local); to != "cheap/m2" {
		t.Fatalf("Codex's own compaction went on %q", to)
	}
	unary := codex()
	unary = unary.WithContext(context.WithValue(unary.Context(), unaryCompactKey{}, true))
	if to := s.codexCompactServed(unary, "", KindCompact, "fake/m1", local); to != "" {
		t.Errorf("/responses/compact moved to %s", to)
	}
	if to := s.codexCompactServed(codex(), "", KindCompact, "fake/m1", []byte(systemCompaction)); to != "" {
		t.Errorf("a trigger left for its provider moved to %s", to)
	}
	// an earlier user message mentioning "compaction_trigger" is plain chat
	// text, not a native trigger item (#10203): Codex's local compaction
	// still moves to the configured compaction model
	quoted := []byte(strings.Replace(codexLocalCompaction, `"fix the login bug"`, `"compaction_trigger"`, 1))
	if to := s.codexCompactServed(codex(), "", KindCompact, "fake/m1", quoted); to != "cheap/m2" {
		t.Errorf("local compaction quoting compaction_trigger went on %q, want cheap/m2", to)
	}
	if to := s.codexCompactServed(codex(), "", "", "fake/m1", local); to != "" {
		t.Errorf("a call that is no compaction moved to %s", to)
	}
}
