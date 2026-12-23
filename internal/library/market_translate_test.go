package library

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeTranslator answers each ask as a model would: the items' texts,
// each turned by say, as a JSON array. It counts asks and items.
type fakeTranslator struct {
	asks, items atomic.Int32
	mu          sync.Mutex
	batches     [][]TranslateItem
	say         func(TranslateItem) string
	reply       func([]TranslateItem) string
	hold        chan struct{}
}

func (f *fakeTranslator) call(ctx context.Context, system, user string) (string, error) {
	f.asks.Add(1)
	var items []TranslateItem
	if err := json.Unmarshal([]byte(user), &items); err != nil {
		return "", err
	}
	f.items.Add(int32(len(items)))
	f.mu.Lock()
	f.batches = append(f.batches, items)
	f.mu.Unlock()
	if f.hold != nil {
		<-f.hold
	}
	if f.reply != nil {
		return f.reply(items), nil
	}
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = f.say(it)
	}
	b, _ := json.Marshal(out)
	return "```json\n" + string(b) + "\n```", nil
}

// sandboxTranslate gives the test a translator, a cache folder and no
// translations remembered, and puts all back after.
func sandboxTranslate(t *testing.T, f *fakeTranslator) string {
	t.Helper()
	dir := t.TempDir()
	oldFile, oldTr := translateFile, currentTranslator()
	translateFile = func(lang string) string { return filepath.Join(dir, lang+".json") }
	reset := func() {
		translations.Lock()
		translations.files, translations.asking, translations.rested = nil, nil, nil
		translations.Unlock()
	}
	reset()
	if f != nil {
		SetTranslator(f.call)
	} else {
		SetTranslator(nil)
	}
	t.Cleanup(func() {
		translateFile = oldFile
		SetTranslator(oldTr)
		reset()
	})
	return dir
}

// forgetTranslations drops what is remembered in memory, as a restart
// does: what is on disk is all that's left.
func forgetTranslations() {
	translations.Lock()
	translations.files, translations.asking, translations.rested = nil, nil, nil
	translations.Unlock()
}

func zhSay(it TranslateItem) string { return "译：" + it.Text }

func aboutItems(n int) []TranslateItem {
	out := make([]TranslateItem, n)
	for i := range out {
		out[i] = TranslateItem{Name: fmt.Sprintf("skill-%d", i), Text: fmt.Sprintf("Does thing number %d well.", i)}
	}
	return out
}

func TestTranslateEnglishAsksNothing(t *testing.T) {
	f := &fakeTranslator{say: zhSay}
	sandboxTranslate(t, f)
	for _, lang := range []string{"en", "", "fr", "zh-CN-x"} {
		got := TranslateAbouts(context.Background(), lang, aboutItems(3))
		for i, s := range got {
			if s != "" {
				t.Fatalf("%q: item %d translated as %q", lang, i, s)
			}
		}
	}
	if n := f.asks.Load(); n != 0 {
		t.Fatalf("asked the model %d times for English", n)
	}
}

func TestTranslateNoModelShowsOriginals(t *testing.T) {
	sandboxTranslate(t, nil)
	got := TranslateAbouts(context.Background(), "zh", aboutItems(3))
	for i, s := range got {
		if s != "" {
			t.Fatalf("item %d translated as %q with no model", i, s)
		}
	}
	// a model added later is asked at once: having none rests nothing
	f := &fakeTranslator{say: zhSay}
	SetTranslator(func(ctx context.Context, system, user string) (string, error) {
		return "", ErrNoModel
	})
	TranslateAbouts(context.Background(), "zh", aboutItems(3))
	SetTranslator(f.call)
	got = TranslateAbouts(context.Background(), "zh", aboutItems(3))
	if got[0] != "译：Does thing number 0 well." {
		t.Fatalf("after a model was added: %q", got)
	}
}

func TestTranslateBatchesAndCaps(t *testing.T) {
	f := &fakeTranslator{say: zhSay}
	sandboxTranslate(t, f)
	in := aboutItems(55)
	// one text twice is asked once
	in[54] = in[0]
	got := TranslateAbouts(context.Background(), "zh", in)
	if n := f.items.Load(); n != translateAsk {
		t.Fatalf("asked for %d descriptions, want the cap %d", n, translateAsk)
	}
	f.mu.Lock()
	for _, b := range f.batches {
		if len(b) > translateBatch {
			t.Fatalf("a batch of %d, want at most %d", len(b), translateBatch)
		}
	}
	f.mu.Unlock()
	if n := f.asks.Load(); n != translateAsk/translateBatch {
		t.Fatalf("%d asks, want %d", n, translateAsk/translateBatch)
	}
	for i := range translateAsk {
		if want := zhSay(in[i]); got[i] != want {
			t.Fatalf("item %d: %q, want %q", i, got[i], want)
		}
	}
	if got[54] != zhSay(in[0]) {
		t.Fatalf("the repeated text: %q", got[54])
	}
	for i := translateAsk; i < 54; i++ {
		if got[i] != "" {
			t.Fatalf("item %d past the cap translated: %q", i, got[i])
		}
	}
	// the next call asks for the rest only
	f.asks.Store(0)
	f.items.Store(0)
	got = TranslateAbouts(context.Background(), "zh", in)
	if n := f.items.Load(); n != 54-translateAsk {
		t.Fatalf("second call asked for %d, want %d", n, 54-translateAsk)
	}
	for i := range 54 {
		if got[i] != zhSay(in[i]) {
			t.Fatalf("second call, item %d: %q", i, got[i])
		}
	}
}

func TestTranslateCachedOnDisk(t *testing.T) {
	f := &fakeTranslator{say: zhSay}
	dir := sandboxTranslate(t, f)
	in := aboutItems(3)
	TranslateAbouts(context.Background(), "zh", in)
	b, err := os.ReadFile(filepath.Join(dir, "zh.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil || m[translateKey(in[1].Text)] != zhSay(in[1]) {
		t.Fatalf("on disk: %s (%v)", b, err)
	}
	// no temp file left beside it
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if e.Name() != "zh.json" {
			t.Fatalf("left %s", e.Name())
		}
	}
	// after a restart it is read back, and the model isn't asked
	forgetTranslations()
	f.asks.Store(0)
	got := TranslateAbouts(context.Background(), "zh", in)
	if f.asks.Load() != 0 || got[2] != zhSay(in[2]) {
		t.Fatalf("after a restart: asks %d, %q", f.asks.Load(), got)
	}
	// each language its own: German is asked for
	f.say = func(it TranslateItem) string { return "DE " + it.Text }
	got = TranslateAbouts(context.Background(), "de", in)
	if f.asks.Load() != 1 || got[0] != "DE "+in[0].Text {
		t.Fatalf("German: asks %d, %q", f.asks.Load(), got)
	}
	// a changed text is a new key
	f.say = zhSay
	f.asks.Store(0)
	in[0].Text = "Does thing number 0 better."
	got = TranslateAbouts(context.Background(), "zh", in)
	if f.asks.Load() != 1 || got[0] != zhSay(in[0]) || got[1] != zhSay(in[1]) {
		t.Fatalf("a changed text: asks %d, %q", f.asks.Load(), got)
	}
}

// TranslatedAbouts gives what was translated before, from the file after a
// restart too, and asks for nothing.
func TestTranslatedAboutsAsksNothing(t *testing.T) {
	f := &fakeTranslator{say: zhSay}
	sandboxTranslate(t, f)
	in := aboutItems(3)
	TranslateAbouts(context.Background(), "zh", in[:1])
	f.asks.Store(0)
	for _, when := range []string{"in memory", "after a restart"} {
		if got := TranslatedAbouts("zh", in); len(got) != 3 || got[0] != zhSay(in[0]) || got[1] != "" || got[2] != "" {
			t.Fatalf("%s: %q", when, got)
		}
		if got := TranslatedAbouts("en", in); len(got) != 3 || got[0] != "" {
			t.Fatalf("%s, in English: %q", when, got)
		}
		forgetTranslations()
	}
	if n := f.asks.Load(); n != 0 {
		t.Fatalf("%d asks, want none", n)
	}
}

// Korean is asked for, and a Korean answer is a translation: it has none
// of the Chinese and Japanese characters, but Hangul. An answer still in
// English isn't one.
func TestTranslateIntoKorean(t *testing.T) {
	f := &fakeTranslator{say: func(it TranslateItem) string { return "번역: " + it.Text }}
	dir := sandboxTranslate(t, f)
	in := aboutItems(2)
	got := TranslateAbouts(context.Background(), "ko", in)
	if f.asks.Load() != 1 || got[0] != "번역: "+in[0].Text || got[1] != "번역: "+in[1].Text {
		t.Fatalf("asks %d, %q", f.asks.Load(), got)
	}
	if _, err := os.Stat(filepath.Join(dir, "ko.json")); err != nil {
		t.Fatalf("not kept: %v", err)
	}
	f.say = func(it TranslateItem) string { return it.Text }
	if got := TranslateAbouts(context.Background(), "ko", aboutItems(3)[2:]); got[0] != "" {
		t.Fatalf("an English answer kept as Korean: %q", got)
	}
}

func TestTranslateBadFileIsNotCached(t *testing.T) {
	f := &fakeTranslator{say: zhSay}
	dir := sandboxTranslate(t, f)
	os.WriteFile(filepath.Join(dir, "zh.json"), []byte(`{"half`), 0o644)
	got := TranslateAbouts(context.Background(), "zh", aboutItems(2))
	if f.asks.Load() != 1 || got[1] != zhSay(aboutItems(2)[1]) {
		t.Fatalf("over a half-written file: asks %d, %q", f.asks.Load(), got)
	}
	// and the file is whole again
	forgetTranslations()
	f.asks.Store(0)
	TranslateAbouts(context.Background(), "zh", aboutItems(2))
	if f.asks.Load() != 0 {
		t.Fatal("the rewritten file wasn't read back")
	}
}

func TestTranslateOddAnswersKeepTheOriginal(t *testing.T) {
	long := strings.Repeat("长", 500)
	cases := map[string]func([]TranslateItem) string{
		"empty":       func([]TranslateItem) string { return "" },
		"prose":       func([]TranslateItem) string { return "Sure! Here are the translations you asked for." },
		"too few":     func([]TranslateItem) string { return `["一"]` },
		"not strings": func(its []TranslateItem) string { return `[{"a":1},{"b":2}]` },
		"blank":       func([]TranslateItem) string { return `["", "  "]` },
		"too long":    func([]TranslateItem) string { return `["` + long + `","` + long + `"]` },
		"untranslated": func(its []TranslateItem) string {
			b, _ := json.Marshal([]string{its[0].Text, its[1].Text})
			return string(b)
		},
		"thinking only": func([]TranslateItem) string { return `<think>["一","二"]</think>` },
	}
	for name, reply := range cases {
		t.Run(name, func(t *testing.T) {
			f := &fakeTranslator{reply: reply}
			dir := sandboxTranslate(t, f)
			got := TranslateAbouts(context.Background(), "zh", aboutItems(2))
			if got[0] != "" || got[1] != "" {
				t.Fatalf("kept %q", got)
			}
			if b, err := os.ReadFile(filepath.Join(dir, "zh.json")); err == nil {
				var m map[string]string
				json.Unmarshal(b, &m)
				if len(m) != 0 {
					t.Fatalf("cached %s", b)
				}
			}
			// it rests: asked again only after translateRest
			f.asks.Store(0)
			TranslateAbouts(context.Background(), "zh", aboutItems(2))
			if f.asks.Load() != 0 {
				t.Fatal("asked again at once after an odd answer")
			}
		})
	}
}

func TestTranslateStripsAroundTheAnswer(t *testing.T) {
	f := &fakeTranslator{reply: func([]TranslateItem) string {
		return "<think>[\"no\"]</think>Here you go:\n```json\n[\"第一\\n行\", \"「第二」​\"]\n```\nHope it helps."
	}}
	sandboxTranslate(t, f)
	got := TranslateAbouts(context.Background(), "zh", aboutItems(2))
	if got[0] != "第一 行" || got[1] != "第二" {
		t.Fatalf("%q", got)
	}
}

func TestTranslateAsksOnceForTwoCallers(t *testing.T) {
	f := &fakeTranslator{say: zhSay, hold: make(chan struct{})}
	sandboxTranslate(t, f)
	in := aboutItems(3)
	var wg sync.WaitGroup
	res := make([][]string, 2)
	wg.Add(1)
	go func() { defer wg.Done(); res[0] = TranslateAbouts(context.Background(), "zh", in) }()
	// the first ask is in flight before the second caller comes
	for f.asks.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	waiting := make(chan struct{})
	waitingOnAsk = func() { close(waiting) }
	t.Cleanup(func() { waitingOnAsk = nil })
	wg.Add(1)
	go func() { defer wg.Done(); res[1] = TranslateAbouts(context.Background(), "zh", in) }()
	<-waiting
	close(f.hold)
	wg.Wait()
	if n := f.asks.Load(); n != 1 {
		t.Fatalf("%d asks for one text set", n)
	}
	for c := range res {
		for i := range in {
			if res[c][i] != zhSay(in[i]) {
				t.Fatalf("caller %d item %d: %q", c, i, res[c][i])
			}
		}
	}
}

func TestTranslateSendsOnlyNameAndText(t *testing.T) {
	var system, user string
	SetTranslator(nil)
	sandboxTranslate(t, nil)
	SetTranslator(func(ctx context.Context, s, u string) (string, error) {
		system, user = s, u
		return `["一"]`, nil
	})
	TranslateAbouts(context.Background(), "zh", []TranslateItem{{Name: "pdf", Text: "Reads PDFs."}})
	if user != `[{"name":"pdf","text":"Reads PDFs."}]` {
		t.Fatalf("user prompt %s", user)
	}
	if !strings.Contains(system, "Simplified Chinese") || !strings.Contains(system, "JSON array") {
		t.Fatalf("system prompt %s", system)
	}
}
