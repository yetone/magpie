package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A group whose members are a pattern (#766) sends a request to a model the
// pattern matches, picks up one the vendor lists later without the group
// being saved again, and passes over a matched one switched off.
func TestPatternGroupRoutes(t *testing.T) {
	fresh(t)
	a, b := &keyed{}, &keyed{}
	serveOn(t, "or", "ka", []string{"x", "y:free"}, a)
	serveOn(t, "zen", "kb", []string{"z"}, b)
	if err := provider.SaveGroup(provider.Group{Name: "Free", Members: []string{"*:free"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	const req = `{"model":"group/free","messages":[{"role":"user","content":"hi"}]}`
	code, body := postAs(t, s, "", req)
	if code != 200 || !strings.Contains(body, "from ka") || len(b.tried) != 0 {
		t.Fatalf("to or/y:free: %d %s", code, body)
	}
	// another provider's free model, listed after the group was made
	serveOn(t, "zen", "kb", []string{"z", "w:free"}, b)
	g, ms, _ := provider.FindGroup("group/free")
	if len(ms) != 2 || ms[1].Provider.ID != "zen" || ms[1].Model != "w:free" {
		t.Fatalf("members: %+v", ms)
	}
	// the first switched off, the new one answers
	g.Off = []string{"or/y:free"}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	a.tried = nil
	code, body = postAs(t, s, "", req)
	if code != 200 || !strings.Contains(body, "from kb") || len(a.tried) != 0 {
		t.Fatalf("to zen/w:free: %d %s, or tried %v", code, body, a.tried)
	}
	// and /v1/models lists the group
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/v1/models", nil))
	if !strings.Contains(rec.Body.String(), `"group/free"`) {
		t.Fatal("group/free not listed")
	}
}

// A group whose patterns match nothing served now is named as such, not
// answered with every model magpie has.
func TestEmptyPatternGroupSaysSo(t *testing.T) {
	fresh(t)
	if err := provider.SaveGroup(provider.Group{ID: "none", Name: "None", Match: []string{"nobody/*"}}); err != nil {
		t.Fatal(err)
	}
	g, ok := emptyGroup("group/none")
	if !ok {
		t.Fatal("group/none not found as empty")
	}
	if msg := emptyGroupError(g); !strings.Contains(msg, "nobody/*") || !strings.Contains(msg, "match no model") {
		t.Fatal(msg)
	}
}

// NG_shiyu on X: a group kept on two computers, its models found by
// patterns, one of the computers a provider short. A rule that sends to
// that provider's model stays in the group and is passed over: the model
// it names after it answers, else the group's own order. So is a manual
// group's pick. Each is the one asked again once the provider is there.
func TestRulePassesOverPatternModelAway(t *testing.T) {
	fresh(t)
	var asked string
	up := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Model string `json:"model"`
		}
		json.NewDecoder(r.Body).Decode(&q)
		asked = q.Model
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	})
	serveOn(t, "near", "kn", []string{"a", "b"}, up)
	hi := func(use string, more ...string) provider.Rule {
		return provider.Rule{Use: use, More: more, Where: []provider.Cond{{Field: "message", Op: "contains", Value: "hi"}}}
	}
	for _, g := range []provider.Group{
		{ID: "lone", Name: "Lone", Match: []string{"near/*", "far/*"}, Routing: provider.Ordered, Rules: []provider.Rule{hi("far/x")}},
		{ID: "next", Name: "Next", Match: []string{"near/*", "far/*"}, Routing: provider.Ordered, Rules: []provider.Rule{hi("far/x", "near/b")}},
		{ID: "hand", Name: "Hand", Match: []string{"near/*", "far/*"}, Routing: provider.Manual, Pick: "far/x"},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	s := New()
	ask := func(id string) string {
		t.Helper()
		asked = ""
		code, body := postAs(t, s, "", `{"model":"group/`+id+`","messages":[{"role":"user","content":"hi"}]}`)
		if code != 200 {
			t.Fatalf("group/%s: %d %s", id, code, body)
		}
		return asked
	}
	for id, want := range map[string]string{"lone": "a", "next": "b", "hand": "a"} {
		if got := ask(id); got != want {
			t.Errorf("with far away group/%s asked %q, not %q", id, got, want)
		}
	}
	serveOn(t, "far", "kf", []string{"x"}, up)
	for _, id := range []string{"lone", "next", "hand"} {
		if got := ask(id); got != "x" {
			t.Errorf("with far here group/%s asked %q, not x", id, got)
		}
	}
}
