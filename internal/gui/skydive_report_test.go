package gui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/skydive"
	"github.com/yetone/magpie/internal/skydive/record"
)

func (h *skyHost) OpenFolder(p string) error { h.did("folder:" + p); return nil }

// The report says how Skydive is set without a name the user gave anything,
// and what happened in the order it did, whichever record has it.
func TestSkydiveReport(t *testing.T) {
	releasedHome(t)
	at := time.Date(2027, 3, 4, 23, 59, 58, 0, time.UTC)
	line := func(after time.Duration, s string) record.Line { return record.Line{At: at.Add(after), Text: s} }
	p := settings.SkydivePrefs{By: "zq-provider/zq-model", Account: "zq@example.com", Instructions: "zq do", Folder: "/zq/folder", Speed: "zq speed", Language: "zh"}
	got := skydiveReport(at.Add(time.Hour), p, true,
		[]record.Line{line(0, "one"), line(3*time.Second, "four")}, []record.Line{line(time.Second, "two"), line(1500*time.Millisecond, "three")})
	if want := "2027-03-04\n23:59:58.000  one\n23:59:59.000  two\n23:59:59.500  three\n2027-03-05\n00:00:01.000  four\n"; !strings.HasSuffix(got, "\n\n"+want) {
		t.Errorf("not in order:\n%s", got)
	}
	for _, want := range []string{"\nModel: another model\n", "\nAccount: one chosen\n", "\nInstructions: given\n", "\nFolder: given\n", "\nMasking: on\n", "\nLanguage spoken: zh\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "zq") {
		t.Errorf("a name is given away:\n%s", got)
	}
	if err := provider.Save(provider.Provider{ID: "zq", Name: "zq", Preset: "anthropic", Anthropic: "https://api.anthropic.com", Key: "k", Models: []string{"claude-opus-5-5"}}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"zq-claude-opus-5-5", "zq/claude-opus-5-5"} { // a word of the user's before a model's name
		if got := skydiveReport(at, settings.SkydivePrefs{By: "zq/" + id}, false); !strings.Contains(got, "\nModel: another model\n") {
			t.Errorf("%s is given away:\n%s", id, got)
		}
	}
	got = skydiveReport(at, settings.SkydivePrefs{By: "zq/claude-opus-5-5"}, false)
	for _, want := range []string{"\nModel: claude-opus-5-5\n", "\nAccount: whichever magpie picks\n", "\nInstructions: none\n", "\nLanguage spoken: as heard\n", "Nothing has happened since magpie was started.\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
}

// It is saved for the user alone to read, where their downloads go, and shown
// there; only the app's own window can have it made.
func TestSkydiveReportSaved(t *testing.T) {
	s := newSky(t)
	dir := t.TempDir()
	s.desk.saves = func() string { return dir }
	s.ok("/api/skydive/on", `{"on":true}`)
	s.ok("/api/skydive/do", `{"do":"text","text":"zq open the mail"}`)
	s.until("an order", func() bool { return strings.Contains(s.eng.done(), "start") })
	s.eng.note(skydive.Note{Note: "state", State: skydive.Ended, Reason: "refused", Error: "HTTP 429: zq@example.com is used up"})
	s.until("the end", func() bool { return s.desk.session().View().State == skydive.Ended })
	gateway.SkydiveRecord.Add("gateway: TestSkydiveReportSaved")
	s.host.take()
	w := httptest.NewRecorder()
	s.srv.ServeHTTP(w, skyRequest("POST", "/api/skydive/diagnostics", "{}"))
	var out struct{ Path string }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got := s.host.take(); got != "folder:"+dir {
		t.Errorf("it had the window %q", got)
	}
	l, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(l) != 1 || filepath.Base(l[0]) != filepath.Base(out.Path) || !strings.HasPrefix(filepath.Base(l[0]), "skydive-diagnostics-") {
		t.Fatalf("saved %v, told %q", l, out.Path)
	}
	if st, err := os.Stat(l[0]); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", st.Mode(), err)
	}
	b, _ := os.ReadFile(l[0])
	for _, want := range []string{"asked to start", "now ended: refused (HTTP 429)", "gateway: TestSkydiveReportSaved"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %q in\n%s", want, b)
		}
	}
	if strings.Contains(string(b), "zq") {
		t.Errorf("it gives away what was asked, or an account:\n%s", b)
	}
	s.desk.saves = func() string { return filepath.Join(l[0], "no folder") }
	w = httptest.NewRecorder()
	s.srv.ServeHTTP(w, skyRequest("POST", "/api/skydive/diagnostics", "{}"))
	if w.Code < 400 {
		t.Errorf("it couldn't be saved, and the page is told %d %s", w.Code, w.Body)
	}
}
