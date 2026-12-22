package gui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// new_niu_ma on X: an OpenAI key's editor had no Decisions row. It has
// one now, gpt-6-luna in it, with the ids the user added by hand, which a
// Save keeps (and keeps when it leaves them out); the ticked ones are what
// a routing group's classifier picker lists in its System One section
// (groups.decisions), apart from the decision APIs (groups.deciders),
// and the editor's Endpoints shows where they are asked. Nothing is sent
// anywhere: a Save asks no vendor.
func TestDecisionsRowSaved(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	info := func() providerJSON {
		t.Helper()
		p, err := provider.Find("oai")
		if err != nil {
			t.Fatal(err)
		}
		return providerInfo(*p, nil)
	}
	refs := func(rs []modelRef) (out []string) {
		for _, r := range rs {
			out = append(out, r.ID)
		}
		return out
	}
	base := `"id":"oai","name":"OpenAI Decisions API","key":"sk-o","chat":"https://api.openai.com/v1","models":["gpt-6-sol"]`
	post(`{` + base + `,"new":true}`)
	if got := info(); !slices.Equal(got.DecisionModels, []string{"gpt-6-luna"}) || !got.APIModels || got.DecisionsURL != "https://api.openai.com/v1/decisions" {
		t.Fatalf("a new key's row %v, shown %v, at %q", got.DecisionModels, got.APIModels, got.DecisionsURL)
	}
	if got := refs(groupsState().Decisions); !slices.Equal(got, []string{"oai/gpt-6-luna"}) {
		t.Fatalf("the classifier's System One section %v", got)
	}
	post(`{` + base + `,"from":"oai","decisionIds":["gpt-6-luna-pro"],"hiddenApiModels":["gpt-6-luna"]}`)
	got := info()
	if !slices.Equal(got.DecisionModels, []string{"gpt-6-luna", "gpt-6-luna-pro"}) || !slices.Equal(got.DecisionIDs, []string{"gpt-6-luna-pro"}) || !slices.Equal(got.HiddenAPIModels, []string{"gpt-6-luna"}) {
		t.Fatalf("saved row %v, added %v, unticked %v", got.DecisionModels, got.DecisionIDs, got.HiddenAPIModels)
	}
	st := groupsState()
	if got := refs(st.Decisions); !slices.Equal(got, []string{"oai/gpt-6-luna-pro"}) {
		t.Fatalf("the classifier's System One section %v", got)
	}
	if slices.ContainsFunc(st.Deciders, func(r modelRef) bool { return r.Provider == "oai" }) {
		t.Fatalf("a chat key among the decision APIs: %v", refs(st.Deciders))
	}
	// a Save that leaves the row out keeps it
	post(`{` + base + `,"from":"oai"}`)
	if got := info(); !slices.Equal(got.DecisionIDs, []string{"gpt-6-luna-pro"}) {
		t.Fatalf("kept %v", got.DecisionIDs)
	}
}
