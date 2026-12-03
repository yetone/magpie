package gui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
)

// The Library market's descriptions are asked for in the GUI's language
// through /api/library/market/translate: with no model of magpie's own
// nothing is asked and every text comes back "", so the page keeps the
// originals; with one, the page's language and the public name and text
// reach it, and English asks nothing.
func TestMarketTranslateRoute(t *testing.T) {
	sandboxHome(t)
	post := func(body string) []string {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/library/market/translate", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		var out struct{ Texts []string }
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Texts
	}
	ask := `{"lang":"%s","items":[{"name":"pdf","text":"Reads PDFs."},{"name":"notes","text":"Writes notes."}]}`
	zh := strings.Replace(ask, "%s", "zh", 1)

	if _, err := translateAbout(context.Background(), "s", "u"); !errors.Is(err, library.ErrNoModel) {
		t.Fatalf("with no model: %v", err)
	}
	if got := post(zh); len(got) != 2 || got[0] != "" || got[1] != "" {
		t.Fatalf("with no model: %q", got)
	}

	var users []string
	library.SetTranslator(func(ctx context.Context, system, user string) (string, error) {
		users = append(users, user)
		return `["读取 PDF。","写笔记。"]`, nil
	})
	t.Cleanup(func() { library.SetTranslator(translateAbout) })
	if got := post(strings.Replace(ask, "%s", "en", 1)); len(got) != 2 || got[0] != "" || got[1] != "" || len(users) != 0 {
		t.Fatalf("English: %q, asked %q", got, users)
	}
	if got := post(zh); len(got) != 2 || got[0] != "读取 PDF。" || got[1] != "写笔记。" {
		t.Fatalf("zh: %q", got)
	}
	if len(users) != 1 || users[0] != `[{"name":"pdf","text":"Reads PDFs."},{"name":"notes","text":"Writes notes."}]` {
		t.Fatalf("asked %q", users)
	}
	// kept: asked again, nothing goes to the model
	post(zh)
	if len(users) != 1 {
		t.Fatalf("asked again: %q", users)
	}
}
