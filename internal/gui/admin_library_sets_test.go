package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/library"
)

// Linked sets are managed in magpie only: the management API adds a set
// with a text of its own, however the body spells its fields, and lists
// one linked to a file by its name; the page links, reads and saves it.
func TestAdminAPILinkedSetsAreManagedInMagpieOnly(t *testing.T) {
	h := sandboxHome(t)
	lib := access.Identity{KeyID: "k-lib", KeyName: "Provision", Library: access.AdminAny}
	const text = "Kept in dotfiles."
	f := filepath.Join(h, "dotfiles", "team.md")
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(text+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fj, _ := json.Marshal(f)
	save := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		return adminAs(t, lib, "POST", "/library/instructions/save", strings.ReplaceAll(body, "FILE", string(fj)))
	}
	// sets are those of an answer, by id
	sets := func(w *httptest.ResponseRecorder) map[string]library.SetView {
		t.Helper()
		var v struct{ Instructions library.InstructionsView }
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		out := map[string]library.SetView{}
		for _, s := range v.Instructions.Sets {
			out[s.ID] = s
		}
		return out
	}
	untold := func(what string, w *httptest.ResponseRecorder) {
		t.Helper()
		if strings.Contains(w.Body.String(), text) || strings.Contains(w.Body.String(), "dotfiles") {
			t.Errorf("%s: %s", what, w.Body)
		}
	}

	if w := save(`{"create":{"id":"plain","name":"Plain"},"texts":{"plain":"Answer in plain words."},"agents":[]}`); sets(w)["plain"].Text != "Answer in plain words." {
		t.Fatalf("a set with its own text: %s", w.Body)
	}
	for _, body := range []string{
		`{"create":{"id":"team","name":"Team","file":FILE}}`,
		`{"create":{"id":"team","name":"Team","File":FILE}}`,
		`{"Create":{"ID":"team","Name":"Team","FILE":FILE}}`,
		`{"create":{"id":"team","name":"Team","file":""},"CREATE":{"id":"team","name":"Team","file":FILE}}`,
		`{"create":{"id":"team","name":"Team","file":FILE},"texts":{"team":"New."}}`,
	} {
		w := save(strings.ReplaceAll(body, `"FILE":`, `"\u0046ILE":`))
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "in magpie") {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if s := sets(adminAs(t, lib, "GET", "/library/instructions", "")); len(s) != 2 { // the first one, and plain
		t.Errorf("the sets after: %+v", s)
	}

	// linked in the page
	app := Handler(nil, nil)
	page := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest("POST", "/api/library/instructions/save", strings.NewReader(strings.ReplaceAll(body, "FILE", string(fj)))))
		return rec
	}
	if s := sets(page(`{"create":{"id":"team","name":"Team","file":FILE}}`))["team"]; s.Text != text || s.File != f || s.Managed {
		t.Fatalf("linked in the page: %+v", s)
	}
	w := adminAs(t, lib, "GET", "/library/instructions", "")
	untold("GET", w)
	if s := sets(w)["team"]; s.Name != "Team" || !s.Managed {
		t.Errorf("listed as %+v", s)
	}
	for _, body := range []string{
		`{"texts":{"team":"New."}}`,
		`{"rename":{"id":"team","name":"Other"}}`,
		`{"setsOn":{"team":true}}`,
		`{"activate":"team"}`,
		`{"setAgents":{"team":["codex"]}}`,
		`{"remove":"team"}`,
	} {
		w := save(body)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "managed in magpie") {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
		untold(body, w)
	}
	// beside it, the rest is saved as before
	w = save(`{"texts":{"plain":"Shorter."},"rename":{"id":"plain","name":"House"},"setsOn":{"plain":true}}`)
	untold("a save", w)
	if s := sets(w); s["plain"].Text != "Shorter." || s["plain"].Name != "House" || !s["plain"].On || !s["team"].Managed {
		t.Errorf("saved beside it: %+v", s)
	}
	if s := sets(save(`{"remove":"plain"}`)); s["plain"].ID != "" || s["team"].Name != "Team" {
		t.Errorf("removed beside it: %+v", s)
	}
	if b, err := os.ReadFile(f); err != nil || string(b) != text+"\n" {
		t.Errorf("the user's file: %q %v", b, err)
	}
	if s := sets(page(`{"texts":{"team":"New."}}`))["team"]; s.Text != "New." {
		t.Errorf("saved in the page: %+v", s)
	}
}
