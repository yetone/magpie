package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// hiddenListBackend stands in for the ChatGPT backend listing gpt-5.5 and,
// hidden as Codex rust-v0.172.0's models.json has it, codex-auto-review.
// It keeps the model of each /responses request and answers it.
func hiddenListBackend(t *testing.T) func() []string {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	listed := `{"slug":"gpt-5.5","display_name":"GPT-5.5","visibility":"list","priority":13,"context_window":272000,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"}],"input_modalities":["text","image"]}`
	review := `{"slug":"codex-auto-review","display_name":"Codex Auto Review","visibility":"hide","priority":43,"context_window":272000,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"max"}],"input_modalities":["text","image"]}`
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			io.WriteString(w, `{"models":[`+listed+`,`+review+`]}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		m := modelOf(b)
		mu.Lock()
		asked = append(asked, m)
		mu.Unlock()
		w.Header()["Content-Type"] = nil // as the backend streams
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"`+m+`"}}`,
			`data: {"type":"response.output_text.delta","delta":"reviewed on `+m+`"}`,
			`data: {"type":"response.completed","response":{"id":"r1","status":"completed","output":[],"usage":{"input_tokens":7,"output_tokens":3}}}`))
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(asked)
	}
}

// devjia on Discord: magpie as a gateway alone, Codex's
// auto_review_model_override set to group/codex-auto-review, a group of
// codex/codex-auto-review alone. The ChatGPT backend serves that model but
// lists it hidden, so the Codex provider's fetched list leaves it out, and
// since #10239 the group skipped it as a model gone from the list: no
// member left, and the review ran on the conversation's model. It is a
// member, with or without picks on the Codex subscription, and the
// review reaches the backend on codex-auto-review. A model really gone
// from the fetched list is still skipped (#10239).
func TestGroupOfCodexAutoReviewIsServed(t *testing.T) {
	for _, c := range []struct {
		name  string
		picks []string
	}{{"no picks", nil}, {"picks", []string{"gpt-5.5"}}} {
		t.Run(c.name, func(t *testing.T) {
			codexSignedIn(t)
			asked := hiddenListBackend(t)
			p, err := provider.Find("codex")
			if err != nil {
				t.Fatal(err)
			}
			ms, err := p.Fetch(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == provider.CodexAutoReview }) {
				t.Fatalf("the fetched list has the hidden codex-auto-review: %v", ms)
			}
			if c.picks != nil {
				if err := provider.SetModels("codex", c.picks); err != nil {
					t.Fatal(err)
				}
			}
			if err := provider.SaveGroup(provider.Group{ID: "codex-auto-review", Name: "codex-auto-review", Members: []string{"codex/codex-auto-review"}}); err != nil {
				t.Fatal(err)
			}
			if _, members, ok := provider.FindGroup("group/codex-auto-review"); !ok || len(members) != 1 || members[0].Provider.ID != "codex" || members[0].Model != provider.CodexAutoReview {
				t.Fatalf("group/codex-auto-review's members: ok=%v %+v", ok, members)
			}
			if _, m, ok := provider.ResolveRoute("codex/codex-auto-review"); !ok || m != provider.CodexAutoReview {
				t.Fatalf("ResolveRoute(codex/codex-auto-review) = %q %v", m, ok)
			}

			// Codex's guardian, its model the override
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"group/codex-auto-review","stream":true,"input":"review this approval"}`))
			req.Header.Set("x-openai-subagent", "guardian")
			req.Header.Set("x-codex-guardian", "reviewer")
			New().Handler().ServeHTTP(rec, req)
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "reviewed on codex-auto-review") {
				t.Fatalf("group/codex-auto-review: %d %q", rec.Code, rec.Body.String())
			}
			if got := asked(); !slices.Equal(got, []string{provider.CodexAutoReview}) {
				t.Fatalf("the backend was asked on %v, want codex-auto-review once", got)
			}

			// a model the backend no longer lists at all is still skipped
			if err := provider.SaveGroup(provider.Group{ID: "gone", Name: "Gone", Members: []string{"codex/gpt-gone", "codex/gpt-5.5"}}); err != nil {
				t.Fatal(err)
			}
			if _, members, ok := provider.FindGroup("group/gone"); !ok || len(members) != 1 || members[0].Model != "gpt-5.5" {
				t.Fatalf("group/gone's members: ok=%v %+v", ok, members)
			}
			if _, _, ok := provider.ResolveRoute("codex/gpt-gone"); ok {
				t.Fatal("ResolveRoute(codex/gpt-gone) = true, want false: the fetched list lacks it")
			}
		})
	}
}
