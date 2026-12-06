package gui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memdistill"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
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

// TonyRL on Discord: the market's descriptions were always translated
// with the automatic model, whatever the user picked. They go to the
// model picked for memory's reading while its picker shows (reading or
// the nightly tidy on), else to Settings › Models › Image recognition's
// pick, else to the automatic one; a pick magpie can't find any more is
// passed over, and Image recognition turned off leaves the automatic one.
func TestMarketTranslatedWithThePickedModel(t *testing.T) {
	sandboxHome(t)
	var mu sync.Mutex
	var asked []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Model string }
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		asked = append(asked, body.Model)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"`+body.Model+`","content":[{"type":"text","text":"[\"读取 PDF。\"]"}],"stop_reason":"end_turn","usage":{"input_tokens":9,"output_tokens":3}}`)
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "tr", Name: "TR", Anthropic: up.URL, Models: []string{"eye", "picked", "reader"}, Key: "k"}); err != nil {
		t.Fatal(err)
	}
	// eye alone sees, so it is the automatic pick
	if err := catalog.SaveLive("tr", up.URL, []catalog.Model{{ID: "eye", Images: true}}); err != nil {
		t.Fatal(err)
	}
	if got := distillAuto(); got != "tr/eye" {
		t.Fatalf("automatic pick %q, want tr/eye", got)
	}
	prev := served.Swap(gateway.New())
	t.Cleanup(func() { served.Store(prev) })
	vision := func(v string) {
		t.Helper()
		st := settings.Load()
		st.Vision = v
		if err := settings.Save(st); err != nil {
			t.Fatal(err)
		}
	}
	memPick := func(on, dream bool, m string) {
		t.Helper()
		if _, err := memdistill.Set(on, m); err != nil {
			t.Fatal(err)
		}
		if _, err := memdistill.SetDream(dream); err != nil {
			t.Fatal(err)
		}
	}
	sentTo := func(what string) string {
		t.Helper()
		mu.Lock()
		asked = nil
		mu.Unlock()
		if reply, err := translateAbout(context.Background(), "s", `[{"name":"pdf","text":"Reads PDFs."}]`); err != nil || reply != `["读取 PDF。"]` {
			t.Fatalf("%s: %q %v", what, reply, err)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(asked) != 1 {
			t.Fatalf("%s: asked %q", what, asked)
		}
		return asked[0]
	}

	if got := sentTo("nothing picked"); got != "eye" {
		t.Fatalf("nothing picked: sent to %q, want the automatic eye", got)
	}
	vision("tr/picked")
	if got := sentTo("Image recognition picked"); got != "picked" {
		t.Fatalf("Image recognition picked: sent to %q, want picked", got)
	}
	memPick(true, false, "tr/reader")
	if got := sentTo("memory's reading picked"); got != "reader" {
		t.Fatalf("memory's reading picked: sent to %q, want reader", got)
	}
	memPick(false, true, "tr/reader")
	if got := sentTo("the nightly tidy's pick"); got != "reader" {
		t.Fatalf("picked under the nightly tidy: sent to %q, want reader", got)
	}
	// reading and the tidy off, the picker isn't shown: its pick drives nothing
	memPick(false, false, "tr/reader")
	if got := sentTo("memory off"); got != "picked" {
		t.Fatalf("memory off: sent to %q, want Image recognition's picked", got)
	}
	// picks magpie can't find any more are passed over
	memPick(true, false, "gone/reader")
	vision("gone/picked")
	if got := sentTo("picks gone"); got != "eye" {
		t.Fatalf("picks gone: sent to %q, want the automatic eye", got)
	}
	vision("off")
	if got := sentTo("Image recognition off"); got != "eye" {
		t.Fatalf("Image recognition off: sent to %q, want the automatic eye", got)
	}
}
