package gui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// skillAsks is a provider's stand-in for the installed skills'
// descriptions: it keeps each request it gets and answers every
// description with a Chinese one that says which it was, or with the status
// failing while that is set.
type skillAsks struct {
	t       *testing.T
	mu      sync.Mutex
	bodies  []string
	models  []string
	failing int
	during  func() // run while a request is being answered
	page    map[string]json.RawMessage
}

// newSkillAsks is that provider set up in a sandbox HOME, TR with the
// models eye (magpie's automatic pick) and picked, and the gateway served.
func newSkillAsks(t *testing.T) *skillAsks { t.Helper(); return newSkillAsksOf(t, "tr") }

// newSkillAsksOf is newSkillAsks with the provider's id: one that fails
// rests by it for the whole test binary.
func newSkillAsksOf(t *testing.T, id string) *skillAsks {
	t.Helper()
	sandboxHome(t)
	a := anotherSkillAsks(t, id, "eye", "picked")
	p, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(id, p.Anthropic, []catalog.Model{{ID: "eye", Images: true}}); err != nil {
		t.Fatal(err)
	}
	prev := served.Swap(gateway.New())
	t.Cleanup(func() { served.Store(prev) })
	return a
}

// anotherSkillAsks is one more such provider, named by its id in capitals.
func anotherSkillAsks(t *testing.T, id string, models ...string) *skillAsks {
	t.Helper()
	a := &skillAsks{t: t}
	up := httptest.NewServer(a)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: id, Name: strings.ToUpper(id), Anthropic: up.URL, Models: models, Key: "k"}); err != nil {
		t.Fatal(err)
	}
	return a
}

func (a *skillAsks) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var body struct {
		Model    string
		Messages []struct{ Content json.RawMessage }
	}
	json.Unmarshal(b, &body)
	a.mu.Lock()
	a.bodies = append(a.bodies, string(b))
	a.models = append(a.models, body.Model)
	failing, during := a.failing, a.during
	a.mu.Unlock()
	if during != nil {
		during()
	}
	w.Header().Set("Content-Type", "application/json")
	if failing != 0 {
		if failing == http.StatusTooManyRequests || failing == http.StatusServiceUnavailable {
			w.Header().Set("Retry-After", "3600") // not worth waiting for
		}
		w.WriteHeader(failing)
		io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"no"}}`)
		return
	}
	said := ""
	if len(body.Messages) > 0 {
		var parts []struct{ Text string }
		if json.Unmarshal(body.Messages[0].Content, &said) != nil && json.Unmarshal(body.Messages[0].Content, &parts) == nil {
			for _, p := range parts {
				said += p.Text
			}
		}
	}
	var items []struct{ Text string }
	if s, e := strings.Index(said, "["), strings.LastIndex(said, "]"); s >= 0 && e > s {
		json.Unmarshal([]byte(said[s:e+1]), &items)
	}
	var zh []string
	for _, it := range items {
		zh = append(zh, "译文："+it.Text)
	}
	text, _ := json.Marshal(zh)
	out, _ := json.Marshal(map[string]any{"id": "msg_1", "type": "message", "role": "assistant", "model": body.Model,
		"content": []any{map[string]string{"type": "text", "text": string(text)}}, "stop_reason": "end_turn",
		"usage": map[string]int{"input_tokens": 9, "output_tokens": 3}})
	w.Write(out)
}

// took is the requests since the last took.
func (a *skillAsks) took() (bodies, models []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	bodies, models = a.bodies, a.models
	a.bodies, a.models = nil, nil
	return bodies, models
}

// none fails the test when anything was asked since the last took.
func (a *skillAsks) none(when string) {
	a.t.Helper()
	if b, _ := a.took(); len(b) != 0 {
		a.t.Fatalf("%s: a model was asked: %q", when, b)
	}
}

type skillAnswer struct {
	Texts                         []string
	Ask                           *struct{ To, Model, Name, Provider string }
	Unanswered, Off, Failed, Kept bool
}

func (a *skillAsks) post(path, body string) (skillAnswer, int) {
	a.t.Helper()
	rec := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
	var out skillAnswer
	json.Unmarshal(rec.Body.Bytes(), &out)
	return out, rec.Code
}

// save is Settings saving body, with what it has in the fields that a save
// without them clears, as the page sends them.
func (a *skillAsks) save(body string) {
	a.t.Helper()
	var sent map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		a.t.Fatal(err)
	}
	if a.page == nil {
		a.page = map[string]json.RawMessage{}
	}
	for _, k := range []string{"vision", "fallback"} {
		if v, ok := sent[k]; ok {
			a.page[k] = v
		} else if v, ok := a.page[k]; ok {
			sent[k] = v
		}
	}
	b, _ := json.Marshal(sent)
	if _, code := a.post("/api/settings", string(b)); code != http.StatusOK {
		a.t.Fatalf("settings %s: %d", b, code)
	}
}

// asked is the route's answer for these descriptions, the installed
// skills' or a market's.
func (a *skillAsks) asked(installed bool, texts ...string) skillAnswer {
	a.t.Helper()
	items := make([]map[string]string, len(texts))
	for i, s := range texts {
		items[i] = map[string]string{"text": s}
	}
	b, _ := json.Marshal(map[string]any{"lang": "zh", "items": items, "installed": installed})
	got, code := a.post("/api/library/market/translate", string(b))
	if code != http.StatusOK || len(got.Texts) != len(texts) {
		a.t.Fatalf("%d %+v", code, got)
	}
	return got
}

const pdfAbout, notesAbout = "Reads PDF files and pulls the text out of them.", "Writes notes about what was said in a meeting."

// GoldenLoaf12h on X asked for the installed skills' descriptions in the
// GUI's language, as the market's are. They can be the user's own,
// private skills, so they wait for a yes of their own: until it nothing is
// sent and no translation is given, the market's yes and what it already
// had translated included, and the page is told which model it would be. A
// yes translates them with one request for the lot, and asks again for
// nothing it has: a changed description alone is asked for anew.
func TestSkillAboutsAskFirst(t *testing.T) {
	a := newSkillAsks(t)
	translateYes(t)
	// the market has this one already, by its own yes
	if got := a.asked(false, pdfAbout); got.Texts[0] != "译文："+pdfAbout {
		t.Fatalf("the market's: %+v", got)
	}
	a.took()

	got := a.asked(true, pdfAbout, notesAbout)
	if !got.Unanswered || got.Texts[0] != "" || got.Texts[1] != "" {
		t.Fatalf("not answered: %+v", got)
	}
	if got.Kept || got.Ask == nil || got.Ask.To != "tr" || got.Ask.Model != "tr/eye" || got.Ask.Name != "eye" || got.Ask.Provider != "TR" {
		t.Fatalf("not answered, the model it would be: %+v", got.Ask)
	}
	if _, err := translateSkill(t.Context(), "s", "u"); err == nil {
		t.Fatal("translateSkill asked with no answer")
	}
	a.none("not answered")

	// already in Chinese: nothing to ask the user about
	if got := a.asked(true, "读取 PDF 文件并提取其中的文字。"); got.Ask != nil || !got.Unanswered {
		t.Fatalf("already in Chinese: %+v", got)
	}

	a.save(`{"translateSkills":{"tr":"yes"}}`)
	got = a.asked(true, pdfAbout, notesAbout, "读取 PDF 文件并提取其中的文字。")
	if got.Texts[0] != "译文："+pdfAbout || got.Texts[1] != "译文："+notesAbout || got.Texts[2] != "" || got.Failed {
		t.Fatalf("yes: %+v", got)
	}
	bodies, models := a.took()
	if len(bodies) != 1 || models[0] != "eye" {
		t.Fatalf("yes: asked %q of %q, want one request to eye", bodies, models)
	}
	// the market's is there already: one description is translated once,
	// and so is a skill's for a market that lists it later
	if strings.Contains(bodies[0], pdfAbout) || strings.Contains(bodies[0], "读取") {
		t.Fatalf("asked for what it has or what needs none: %s", bodies[0])
	}
	a.asked(true, pdfAbout, notesAbout)
	if got := a.asked(false, notesAbout); got.Texts[0] != "译文："+notesAbout {
		t.Fatalf("the market lists it too: %+v", got)
	}
	a.none("asked again, unchanged")

	changed := notesAbout + " Then sends them."
	if got := a.asked(true, pdfAbout, changed); got.Texts[1] != "译文："+changed {
		t.Fatalf("changed: %+v", got)
	}
	if bodies, _ := a.took(); len(bodies) != 1 || !strings.Contains(bodies[0], changed) || strings.Contains(bodies[0], pdfAbout) {
		t.Fatalf("changed: asked %q", bodies)
	}
}

// The answer about the installed skills and the market's are two answers:
// neither is a yes, or a no, to the other. A no is kept, and nothing is
// sent or shown after it; Translation turned off is off for both,
// whatever was answered.
func TestSkillAboutsAnswerIsItsOwn(t *testing.T) {
	a := newSkillAsks(t)

	// yes here: the market still asks
	a.save(`{"translateSkills":{"tr":"yes"}}`)
	if settings.Load().TranslateOK {
		t.Fatal("the skills' yes answered the market's question")
	}
	if got := a.asked(false, pdfAbout); got.Ask == nil || got.Texts[0] != "" {
		t.Fatalf("the market, after the skills' yes: %+v", got)
	}
	a.none("the market, not answered")
	if got := a.asked(true, pdfAbout); got.Texts[0] == "" {
		t.Fatalf("yes: %+v", got)
	}
	a.took()

	// a save from another page keeps it
	a.save(`{"theme":"dark"}`)
	if v := settings.Load().TranslateSkills["tr"]; v != settings.SkillsTranslated {
		t.Fatalf("after another page's save: %q", v)
	}

	// no: kept, not asked again, and what was translated isn't shown; the
	// market's yes says nothing here, nor this no there
	a.save(`{"translateSkills":{"tr":"no"}}`)
	a.save(`{"translateOK":true}`)
	if v := settings.Load().TranslateSkills["tr"]; v != settings.SkillsAsWritten {
		t.Fatalf("after the market's yes: %q", v)
	}
	if got := a.asked(true, pdfAbout, notesAbout); !got.Off || got.Ask != nil || got.Unanswered || got.Texts[0] != "" {
		t.Fatalf("no: %+v", got)
	}
	a.none("no")
	if got := a.asked(false, notesAbout); got.Texts[0] == "" {
		t.Fatalf("the market, after the skills' no: %+v", got)
	}
	a.took()

	// Off is off for all of it, a yes given before included
	a.save(`{"translateSkills":{"tr":"yes"}}`)
	a.save(`{"translate":"off"}`)
	if got := a.asked(true, pdfAbout, "Draws charts from a table."); !got.Off || got.Ask != nil || got.Texts[0] != "" {
		t.Fatalf("off: %+v", got)
	}
	a.none("off")

	// a model picked for the listings isn't a yes here either, and is the
	// one asked for once there is
	a.save(`{"translate":"tr/picked","translateSkills":null}`)
	if got := a.asked(true, "Draws charts from a table."); got.Ask == nil || got.Ask.Model != "tr/picked" || got.Texts[0] != "" {
		t.Fatalf("a model picked: %+v", got)
	}
	a.none("a model picked, not answered")
	a.save(`{"translateSkills":{"tr":"yes"}}`)
	a.asked(true, "Draws charts from a table.")
	if _, models := a.took(); len(models) != 1 || models[0] != "picked" {
		t.Fatalf("a model picked: asked %q", models)
	}

	// anything else is refused, not taken as a yes
	if _, code := a.post("/api/settings", `{"translateSkills":{"tr":"sure"}}`); code == http.StatusOK {
		t.Fatal(`"sure" was saved`)
	}
}

// settings.json that can't be read, or is half-written, is not a yes: the
// user may have said no. Nothing is sent, nothing translated is shown, the
// page isn't told to ask, and an answer doesn't write the file over.
func TestSkillAboutsUnreadableSettings(t *testing.T) {
	a := newSkillAsks(t)
	a.save(`{"translateSkills":{"tr":"yes"}}`)
	if got := a.asked(true, pdfAbout); got.Texts[0] == "" {
		t.Fatalf("yes: %+v", got)
	}
	a.took()
	whole, err := os.ReadFile(settings.Path())
	if err != nil {
		t.Fatal(err)
	}
	half := whole[:len(whole)/2]
	if err := os.WriteFile(settings.Path(), half, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := a.asked(true, pdfAbout, notesAbout); !got.Unanswered || got.Ask != nil || got.Off || got.Texts[0] != "" || got.Texts[1] != "" {
		t.Fatalf("half-written: %+v", got)
	}
	if _, err := translateSkill(t.Context(), "s", "u"); err == nil {
		t.Fatal("translateSkill asked by settings it couldn't read")
	}
	a.none("half-written")
	if _, code := a.post("/api/settings", `{"translateSkills":{"tr":"yes"}}`); code == http.StatusOK {
		t.Fatal("an answer was saved over settings that couldn't be read")
	}
	if now, _ := os.ReadFile(settings.Path()); string(now) != string(half) {
		t.Fatalf("written over: %s", now)
	}

	// whole again: the yes is still there
	if err := os.WriteFile(settings.Path(), whole, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := a.asked(true, pdfAbout); got.Texts[0] == "" {
		t.Fatalf("whole again: %+v", got)
	}
}

// Only the descriptions go out: a name a page sends with one is dropped,
// and what Masking hides in any request is hidden in these, and back in
// the translation.
func TestSkillAboutsSendOnlyTheDescription(t *testing.T) {
	a := newSkillAsks(t)
	a.save(`{"translateSkills":{"tr":"yes"},"redact":true}`)
	const key = "sk-ant-" + "api03-Zq8rT2vWx5yB7nM4kLp9sD3fGh6jKc1aQe0uIo8PzXwVtRbNmYsHdFgJkLqWe2Rt5Yu7Io9Pa3Sd6Fg8Hj1Kl4Zx-AbCdEfAA"
	about := "Signs in to the build server with " + key + " and reads its log."
	got, code := a.post("/api/library/market/translate", `{"lang":"zh","installed":true,"items":[{"name":"acme-payroll-internal","text":"`+about+`","path":"/Users/me/secret-project","note":"my own note"}]}`)
	if code != http.StatusOK || len(got.Texts) != 1 || got.Texts[0] != "译文："+about {
		t.Fatalf("%d %+v", code, got)
	}
	bodies, _ := a.took()
	if len(bodies) != 1 || !strings.Contains(bodies[0], "Signs in to the build server with ") {
		t.Fatalf("asked %q", bodies)
	}
	for _, s := range []string{key, "acme-payroll-internal", "secret-project", "my own note"} {
		if strings.Contains(bodies[0], s) {
			t.Fatalf("%q went out: %s", s, bodies[0])
		}
	}
}

// Many skills go in a few requests, never one each; a model that fails is
// told to the page and not asked for them again right away; and a no given
// while a list is being translated stops what hasn't gone yet.
func TestSkillAboutsManyFailedAndStopped(t *testing.T) {
	a := newSkillAsks(t)
	a.save(`{"translateSkills":{"tr":"yes"}}`)
	many := func(what string) []string {
		out := make([]string, 40)
		for i := range out {
			out[i] = "Skill number " + string(rune('A'+i%26)) + string(rune('a'+i/26)) + " " + what + "."
		}
		return out
	}
	for i, s := range a.asked(true, many("draws a chart")...).Texts {
		if s == "" {
			t.Fatalf("description %d of 40 has none", i)
		}
	}
	if b, _ := a.took(); len(b) != 4 {
		t.Fatalf("40 descriptions took %d requests, want 4", len(b))
	}

	a.mu.Lock()
	a.failing = http.StatusBadRequest
	a.mu.Unlock()
	if got := a.asked(true, "Reads the weather."); !got.Failed || got.Texts[0] != "" {
		t.Fatalf("failing: %+v", got)
	}
	if b, _ := a.took(); len(b) == 0 {
		t.Fatal("failing: nothing was asked")
	}
	a.mu.Lock()
	a.failing = 0
	a.mu.Unlock()
	if got := a.asked(true, "Reads the weather."); got.Texts[0] != "" {
		t.Fatalf("right after a failure: %+v", got)
	}
	a.none("right after a failure")

	// two requests run at once: the no comes with the first, so at most
	// those two went of the four
	var once sync.Once
	stopped := make(chan struct{})
	a.mu.Lock()
	a.during = func() {
		once.Do(func() {
			st := settings.Load()
			st.TranslateSkills = map[string]string{"tr": settings.SkillsAsWritten}
			if err := settings.Save(st); err != nil {
				t.Error(err)
			}
			close(stopped)
		})
		<-stopped
	}
	a.mu.Unlock()
	a.asked(true, many("mends a bicycle")...)
	if b, _ := a.took(); len(b) > 2 {
		t.Fatalf("a no while translating: %d requests went", len(b))
	}
}

// A yes is for the provider the question named. When Automatic lands on
// another, nothing is sent to it: what was translated stays, and the page
// is told to ask, naming the new one. Its no is kept beside the first
// one's yes, and each is asked about once. A provider removed takes its
// yes with it, not what it translated.
func TestSkillAboutsYesIsForItsProvider(t *testing.T) {
	a := newSkillAsks(t)
	b := anotherSkillAsks(t, "sp", "s")
	none := func(when string) { t.Helper(); a.none(when); b.none(when) }
	a.save(`{"translateSkills":{"tr":"yes"}}`)
	if got := a.asked(true, pdfAbout); got.Texts[0] == "" || !got.Kept || got.Unanswered {
		t.Fatalf("yes: %+v", got)
	}
	a.took()

	// Automatic moves: Image recognition's pick is what it follows
	a.save(`{"vision":"sp/s"}`)
	got := a.asked(true, pdfAbout, notesAbout)
	if got.Texts[0] != "译文："+pdfAbout || got.Texts[1] != "" || !got.Kept || !got.Unanswered {
		t.Fatalf("moved: %+v", got)
	}
	if got.Ask == nil || got.Ask.To != "sp" || got.Ask.Model != "sp/s" || got.Ask.Name != "s" || got.Ask.Provider != "SP" {
		t.Fatalf("moved, who the question names: %+v", got.Ask)
	}
	if _, err := translateSkill(t.Context(), "s", "u"); err == nil {
		t.Fatal("translateSkill asked a provider that has no yes")
	}
	none("moved, not answered")
	// with none left to translate there is nothing to ask the user
	if got := a.asked(true, pdfAbout); got.Ask != nil || got.Texts[0] == "" {
		t.Fatalf("moved, all of them translated: %+v", got)
	}

	// no to it: kept, not asked again, and what was translated stays
	a.save(`{"translateSkills":{"sp":"no"}}`)
	if v := settings.Load().TranslateSkills; v["tr"] != settings.SkillsTranslated || v["sp"] != settings.SkillsAsWritten {
		t.Fatalf("an answer about one changed the other's: %v", v)
	}
	if got := a.asked(true, pdfAbout, notesAbout); got.Ask != nil || got.Off || got.Texts[0] == "" || got.Texts[1] != "" {
		t.Fatalf("no to the second: %+v", got)
	}
	none("no to the second")

	// back on the first, its yes is still there
	a.save(`{"vision":""}`)
	if got := a.asked(true, notesAbout); got.Texts[0] == "" || got.Unanswered {
		t.Fatalf("back on the first: %+v", got)
	}
	if bodies, _ := a.took(); len(bodies) != 1 {
		t.Fatalf("back on the first: %d requests, want 1", len(bodies))
	}
	// and the second is still not asked about
	a.save(`{"vision":"sp/s"}`)
	const charts = "Draws charts from a table."
	if got := a.asked(true, charts); got.Ask != nil {
		t.Fatalf("asked about the second twice: %+v", got.Ask)
	}
	a.save(`{"translateSkills":{"sp":"yes"}}`)
	if got := a.asked(true, charts); got.Texts[0] == "" {
		t.Fatalf("yes to the second: %+v", got)
	}
	if bodies, _ := b.took(); len(bodies) != 1 {
		t.Fatalf("yes to the second: %d requests to it, want 1", len(bodies))
	}
	none("yes to the second")

	// removed, with image recognition off it first (#11601), and another one
	// later under its id: asked about, with what it translated still there
	a.save(`{"vision":""}`)
	if err := provider.Delete("sp"); err != nil {
		t.Fatal(err)
	}
	c := anotherSkillAsks(t, "sp", "s")
	a.save(`{"vision":"sp/s"}`)
	got = a.asked(true, charts, "Mends a bicycle.")
	if got.Texts[0] == "" || got.Texts[1] != "" || got.Ask == nil || got.Ask.To != "sp" {
		t.Fatalf("another provider under the id: %+v", got)
	}
	none("another provider under the id")
	c.none("another provider under the id")
}

// With one yes given and no other, the removed provider's translations
// still show.
func TestSkillAboutsStayWhenTheirProviderIsRemoved(t *testing.T) {
	a := newSkillAsks(t)
	b := anotherSkillAsks(t, "sp", "s")
	a.save(`{"translateSkills":{"tr":"yes"}}`)
	a.asked(true, pdfAbout)
	a.took()
	if err := provider.Delete("tr"); err != nil {
		t.Fatal(err)
	}
	a.save(`{"vision":"sp/s"}`)
	got := a.asked(true, pdfAbout, notesAbout)
	if got.Texts[0] == "" || got.Texts[1] != "" || got.Ask == nil || got.Ask.To != "sp" {
		t.Fatalf("its provider removed: %+v", got)
	}
	a.none("its provider removed")
	b.none("its provider removed")
}

// A model the user picks in Translation's row after a yes is their own
// choice of where the descriptions go: no question. Before any yes it is
// not one, and a no to its provider holds against it too.
func TestSkillAboutsAModelPickedAfterAYes(t *testing.T) {
	a := newSkillAsks(t)
	b := anotherSkillAsks(t, "sp", "s")
	a.save(`{"translate":"sp/s"}`)
	if got := a.asked(true, pdfAbout); got.Ask == nil || got.Ask.To != "sp" || got.Texts[0] != "" {
		t.Fatalf("picked, no yes yet: %+v", got)
	}
	b.none("picked, no yes yet")
	a.save(`{"translate":"","translateSkills":{"tr":"yes"}}`)
	a.save(`{"translate":"sp/s"}`)
	if got := a.asked(true, pdfAbout); got.Ask != nil || got.Unanswered || got.Texts[0] == "" {
		t.Fatalf("picked after a yes: %+v", got)
	}
	if bodies, _ := b.took(); len(bodies) != 1 {
		t.Fatalf("picked after a yes: %d requests to it, want 1", len(bodies))
	}
	a.save(`{"translateSkills":{"sp":"no"}}`)
	if got := a.asked(true, notesAbout); got.Ask != nil || got.Texts[0] != "" {
		t.Fatalf("picked, its provider refused: %+v", got)
	}
	b.none("picked, its provider refused")
	a.none("never picked")

	// a routing group picked isn't a provider picked: the one it lands on
	// is asked about
	c := anotherSkillAsks(t, "th", "m")
	if err := provider.SaveGroup(provider.Group{ID: "both", Name: "Both", Members: []string{"th/m", "tr/eye"}}); err != nil {
		t.Fatal(err)
	}
	a.save(`{"translate":"group/both"}`)
	if got := a.asked(true, notesAbout); got.Ask == nil || got.Ask.To != "th" || got.Ask.Model != "th/m" || got.Texts[0] != "" {
		t.Fatalf("a group picked: %+v", got)
	}
	c.none("a group picked")
	a.none("a group picked")
	a.save(`{"translate":"sp/s"}`)

	// a no alone is a no to all of it, whichever provider it would be
	a.save(`{"translateSkills":null}`)
	a.save(`{"translateSkills":{"tr":"no"}}`)
	if got := a.asked(true, notesAbout); !got.Off || got.Ask != nil {
		t.Fatalf("a no alone, another provider: %+v", got)
	}
	b.none("a no alone, another provider")
}

// The provider answered about fails: its descriptions stay as written.
// They go to none of its fallbacks, to none of those every provider's
// requests go on to, and to no other member of a routing group, where the
// market's listings, which are public, do go.
func TestSkillAboutsGoToNoBackup(t *testing.T) {
	n := 0
	for _, c := range []struct {
		name string
		set  func(t *testing.T, a *skillAsks, id string)
	}{
		{"its own fallback", func(t *testing.T, a *skillAsks, id string) {
			p, err := provider.Find(id)
			if err != nil {
				t.Fatal(err)
			}
			p.Fallback = []string{"sp/s"}
			if err := provider.Save(*p); err != nil {
				t.Fatal(err)
			}
		}},
		{"every provider's fallback", func(t *testing.T, a *skillAsks, id string) {
			a.save(`{"fallback":["sp/s"]}`)
		}},
		{"a group's next member", func(t *testing.T, a *skillAsks, id string) {
			if err := provider.SaveGroup(provider.Group{ID: "both", Name: "Both", Members: []string{id + "/eye", "sp/s"}}); err != nil {
				t.Fatal(err)
			}
			a.save(`{"translate":"group/both"}`)
		}},
		{"a group's next member, picked for Image recognition", func(t *testing.T, a *skillAsks, id string) {
			if err := provider.SaveGroup(provider.Group{ID: "both", Name: "Both", Members: []string{id + "/eye", "sp/s"}}); err != nil {
				t.Fatal(err)
			}
			a.save(`{"vision":"group/both"}`)
		}},
	} {
		for _, status := range []int{http.StatusTooManyRequests, http.StatusUnauthorized, http.StatusServiceUnavailable} {
			t.Run(c.name+" "+http.StatusText(status), func(t *testing.T) {
				n++
				id := fmt.Sprint("tr", n)
				a := newSkillAsksOf(t, id)
				b := anotherSkillAsks(t, "sp", "s")
				translateYes(t)
				c.set(t, a, id)
				// a description that failed isn't asked for again for a
				// while, in the next case here either
				pdf, notes := pdfAbout+" "+t.Name(), notesAbout+" "+t.Name()
				if got := a.asked(true, pdf); got.Ask == nil || got.Ask.To != id || got.Ask.Model != id+"/eye" || got.Ask.Provider != strings.ToUpper(id) {
					t.Fatalf("who the question names: %+v", got.Ask)
				}
				a.save(`{"translateSkills":{"` + id + `":"yes"}}`)
				a.mu.Lock()
				a.failing = status
				a.mu.Unlock()
				if got := a.asked(true, pdf); !got.Failed || got.Texts[0] != "" {
					t.Fatalf("failing: %+v", got)
				}
				if bodies, _ := a.took(); len(bodies) == 0 {
					t.Fatal("failing: the provider wasn't asked")
				}
				// and while it rests after that
				a.asked(true, notes)
				b.none("the provider failed")
				// the listings' own ask is handed on in the same settings, so
				// there is a backup to go to
				if got := a.asked(false, "Draws charts from a table."); got.Texts[0] == "" {
					t.Fatalf("a listing, handed on: %+v", got)
				}
				if bodies, _ := b.took(); len(bodies) == 0 {
					t.Fatal("a listing: the backup wasn't asked")
				}
			})
		}
	}
}

// Translation's row in Settings says where the installed skills'
// descriptions would go now and what was answered about it.
func TestSkillAboutsStateInSettings(t *testing.T) {
	a := newSkillAsks(t)
	anotherSkillAsks(t, "sp", "s")
	for _, c := range []struct {
		save string
		want skillsState
	}{
		{`{"theme":"dark"}`, skillsState{To: "tr", Model: "tr/eye", Name: "eye", Provider: "TR"}},
		{`{"translateSkills":{"tr":"no"}}`, skillsState{To: "tr", Model: "tr/eye", Name: "eye", Provider: "TR", Said: "no"}},
		{`{"translateSkills":{"tr":"yes"}}`, skillsState{To: "tr", Model: "tr/eye", Name: "eye", Provider: "TR", Said: "yes", Kept: true}},
		{`{"vision":"sp/s"}`, skillsState{To: "sp", Model: "sp/s", Name: "s", Provider: "SP", Kept: true}},
		{`{"translateSkills":{"sp":"no"}}`, skillsState{To: "sp", Model: "sp/s", Name: "s", Provider: "SP", Said: "no", Kept: true}},
	} {
		a.save(c.save)
		if got := settingsState().TranslateSkillsTo; got != c.want {
			t.Fatalf("after %s: %+v, want %+v", c.save, got, c.want)
		}
	}
}
