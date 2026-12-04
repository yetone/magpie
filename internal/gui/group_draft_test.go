package gui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// draftFixture: a provider of two models, and draftModel and draftAsk
// swapped for fakes that answer with answer and keep what they were asked
func draftFixture(t *testing.T, answer string) *[]string {
	sandboxHome(t)
	if err := provider.Save(provider.Provider{ID: "acme", Name: "Acme", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"big", "small"}}); err != nil {
		t.Fatal(err)
	}
	var asked []string
	oldAsk, oldModel := draftAsk, draftModel
	t.Cleanup(func() { draftAsk, draftModel = oldAsk, oldModel })
	draftModel = func() (string, error) { return "acme/small", nil }
	draftAsk = func(_ context.Context, model, _, user string) (string, error) {
		asked = append(asked, model+"\n"+user)
		return answer, nil
	}
	return &asked
}

func postDraft(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	groupRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/draft", strings.NewReader(body)))
	return w
}

// groups/draft answers the draft and the model that made it, asks that
// model with the user's words, and saves nothing: Create does, through
// groups/save.
func TestGroupDraftRoute(t *testing.T) {
	asked := draftFixture(t, `{"name": "Mine", "id": "mine", "summary": "Big first.", "members": ["acme/big", "acme/small"], "routing": "order", "roles": {"acme/big": "hard work"}}`)
	w := postDraft(t, `{"text": "big first, small after", "lang": "en", "zone": "Europe/Berlin"}`)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var got struct {
		Group   provider.Group    `json:"group"`
		Summary string            `json:"summary"`
		Roles   map[string]string `json:"roles"`
		Model   string            `json:"model"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Model != "acme/small" || got.Group.ID != "mine" || got.Group.Routing != provider.Ordered || got.Summary != "Big first." || got.Roles["acme/big"] != "hard work" {
		t.Fatalf("%s", w.Body)
	}
	if len(*asked) != 1 || !strings.HasPrefix((*asked)[0], "acme/small\n") || !strings.Contains((*asked)[0], "big first, small after") || !strings.Contains((*asked)[0], "Europe/Berlin") {
		t.Fatalf("asked %q", *asked)
	}
	for _, g := range provider.Groups() {
		if g.ID == "mine" {
			t.Fatal("the draft was saved")
		}
	}
}

// No model to draft with, or a model's answer refused every time, is an
// error the GUI shows.
func TestGroupDraftRouteFails(t *testing.T) {
	draftFixture(t, `{"name": "Mine", "members": ["nobody/nothing"]}`)
	if w := postDraft(t, `{"text": "anything"}`); w.Code == 200 || !strings.Contains(w.Body.String(), "not ids from the list") {
		t.Fatalf("refused answer: %d %s", w.Code, w.Body)
	}
	draftModel = func() (string, error) { return "", nil }
	if w := postDraft(t, `{"text": "anything"}`); w.Code == 200 || !strings.Contains(w.Body.String(), "no model can draft a group") {
		t.Fatalf("no model: %d %s", w.Code, w.Body)
	}
	draftModel = func() (string, error) { return "", errors.New("memory unreadable") }
	if w := postDraft(t, `{"text": "anything"}`); w.Code == 200 || !strings.Contains(w.Body.String(), "memory unreadable") {
		t.Fatalf("model error: %d %s", w.Code, w.Body)
	}
}

// A draft given a job reports at GET groups/draft?job= the model asked
// and which ask it is, while the draft runs; once it ends, the job is
// gone (204).
func TestGroupDraftJob(t *testing.T) {
	draftFixture(t, "")
	mux := http.NewServeMux()
	groupRoutes(mux)
	poll := func() (int, string) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/groups/draft?job=j1", nil))
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	var seen []string
	answers := []string{`{"name": "Mine", "members": ["nobody/nothing"]}`, `{"name": "Mine", "members": ["acme/big"]}`}
	draftAsk = func(context.Context, string, string, string) (string, error) {
		code, body := poll()
		seen = append(seen, http.StatusText(code)+" "+body)
		a := answers[0]
		answers = answers[1:]
		return a, nil
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/draft", strings.NewReader(`{"text": "big", "job": "j1"}`)))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	want := []string{`OK {"model":"acme/small","try":1}`, `OK {"model":"acme/small","try":2}`}
	if strings.Join(seen, "\n") != strings.Join(want, "\n") {
		t.Errorf("polled while drafting:\n%s\nwant\n%s", strings.Join(seen, "\n"), strings.Join(want, "\n"))
	}
	if code, body := poll(); code != http.StatusNoContent {
		t.Errorf("after the draft: %d %s, want the job gone", code, body)
	}
}
