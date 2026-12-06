package memembed

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/pii/guard"
	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// fake reads a text as the topics it names, in either language: what a
// real model does for a search across languages, without its 135 MB.
type fake struct {
	calls   atomic.Int32
	started chan<- struct{}
	resume  <-chan struct{}
}

var topics = [][]string{
	{"release", "ship", "上线", "发布"},
	{"tabs", "indent", "缩进"},
	{"port", "端口"},
}

func (f *fake) Embed(text string) []float32 {
	f.calls.Add(1)
	if f.resume != nil {
		select {
		case f.started <- struct{}{}:
		default:
		}
		<-f.resume
	}
	v := make([]float32, guard.EmbedDim)
	v[len(v)-1] = 0.5 // something in common, as real texts have
	for i, words := range topics {
		for _, w := range words {
			if strings.Contains(strings.ToLower(text), w) {
				v[i] = 1
			}
		}
	}
	var sq float64
	for _, x := range v {
		sq += float64(x) * float64(x)
	}
	for i := range v {
		v[i] /= float32(math.Sqrt(sq))
	}
	return v
}

// sandbox points memembed and memory at a folder of the test's own, with
// the model's files on disk at their sizes (sparse) and a fake model.
func sandbox(t *testing.T, installed bool) *fake {
	t.Helper()
	d := t.TempDir()
	oldRoot, oldState, oldMem, oldLoad := Root, StatePath, memory.Path, loadModel
	Root = func() string { return filepath.Join(d, "model") }
	StatePath = func() string { return filepath.Join(d, "memory-semantic.json") }
	memory.Path = func() string { return filepath.Join(d, "memory.json") }
	f := &fake{}
	loadModel = func(string) (embedder, error) { return f, nil }
	t.Cleanup(func() {
		Root, StatePath, memory.Path, loadModel = oldRoot, oldState, oldMem, oldLoad
		unload()
		store.mu.Lock()
		store.v = nil
		store.mu.Unlock()
		setIndexFailure(nil)
	})
	if installed {
		installModelFiles(t)
		b := []byte(`{"on":true}`)
		if err := os.WriteFile(StatePath(), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func installModelFiles(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range files {
		path := filepath.Join(dir(), filepath.Base(p.path))
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, p.size); err != nil {
			t.Fatal(err)
		}
	}
}

func save(t *testing.T, text, status string) *memory.Memory {
	t.Helper()
	k, sc := memory.Fact, memory.Global
	m, _, err := memory.Save(memory.Input{Text: &text, Kind: &k, Scope: &sc, Status: &status}, memory.FromUser, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func ids(hs []memory.Hit) []string {
	out := []string{}
	for _, h := range hs {
		out = append(out, h.Text)
	}
	return out
}

// A search finds what means the same in other words and another language,
// beside what holds its words; switched off, by words alone.
func TestSearchFindsByMeaning(t *testing.T) {
	sandbox(t, true)
	save(t, "Releases go out on Tuesdays", memory.Active)
	save(t, "Use tabs, never spaces", memory.Active)
	save(t, "A busy port is someone else's", memory.Active)
	hits, err := memory.Search(memory.Query{Text: "什么时候上线"})
	if err != nil || len(hits) != 1 || hits[0].Text != "Releases go out on Tuesdays" {
		t.Fatalf("%v %v", ids(hits), err)
	}
	// found both ways ahead of found one way: "never" is in one, and
	// both mean 缩进
	save(t, "Indent Go files with tabs", memory.Active)
	hits, _ = memory.Search(memory.Query{Text: "never 缩进"})
	if got := ids(hits); len(got) != 2 || got[0] != "Use tabs, never spaces" || got[1] != "Indent Go files with tabs" {
		t.Fatalf("%v", got)
	}
	// one common word ranks as high as the nearest in meaning; the nearer
	// in meaning goes first, though the other is newer
	save(t, "Never delete images when freeing disk space", memory.Active)
	hits, _ = memory.Search(memory.Query{Text: "when do we release"})
	if got := ids(hits); len(got) != 2 || got[0] != "Releases go out on Tuesdays" {
		t.Fatalf("%v", got)
	}
	if err := Set(false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(Root()); !os.IsNotExist(err) {
		t.Fatalf("the model is still there: %v", err)
	}
	if hits, _ := memory.Search(memory.Query{Text: "什么时候上线"}); len(hits) != 0 {
		t.Fatalf("off, by meaning: %v", ids(hits))
	}
}

// Index reads what a search can return and has no vector for its text:
// once, again when its text changes, and the old text's vector goes. The
// vectors are kept on disk, and a file cut short is read as none.
func TestIndexReadsOnce(t *testing.T) {
	f := sandbox(t, true)
	a := save(t, "Releases go out on Tuesdays", memory.Active)
	save(t, "Use tabs", memory.Candidate)
	save(t, "Old port rule", memory.Archived)
	if n, err := Index(context.Background()); err != nil || n != 2 {
		t.Fatalf("%d %v", n, err)
	}
	if n, _ := Index(context.Background()); n != 0 || f.calls.Load() != 2 {
		t.Fatalf("read again: %d, %d calls", n, f.calls.Load())
	}
	text := "Releases go out on Wednesdays"
	if _, err := memory.Edit(a.ID, memory.Input{Text: &text}, true); err != nil {
		t.Fatal(err)
	}
	if n, _ := Index(context.Background()); n != 1 {
		t.Fatalf("edited: %d", n)
	}
	if st := Now(); st.Read != 2 || st.Of != 2 || !st.On || !st.Installed {
		t.Fatalf("%+v", st)
	}
	path := filepath.Join(dir(), "vectors.bin")
	if got := len(readVecs(path)); got != 2 {
		t.Fatalf("on disk: %d", got)
	}
	b, _ := os.ReadFile(path)
	if err := os.WriteFile(path, b[:len(b)-1], 0o644); err != nil {
		t.Fatal(err)
	}
	if got := len(readVecs(path)); got != 0 {
		t.Fatalf("cut short: %d", got)
	}
}

// What another magpie read is seen here: the app beside magpie serve
// --web reads a memory into vectors.bin, and serve's count has it and its
// Index doesn't read it again. Before, vectors.bin was read once a
// process, so serve showed 2/3 until it restarted and read the memory
// again itself (#6113).
func TestAnotherMagpiesVectorsRead(t *testing.T) {
	f := sandbox(t, true)
	save(t, "Releases go out on Tuesdays", memory.Active)
	save(t, "Use tabs", memory.Candidate)
	if n, err := Index(context.Background()); err != nil || n != 2 {
		t.Fatalf("%d %v", n, err)
	}
	c := save(t, "The gateway listens on 3425", memory.Active)
	if st := Now(); st.Read != 2 || st.Of != 3 {
		t.Fatalf("before the other magpie read it: %+v", st)
	}
	// the other magpie: what it read from the file, and the new one
	path := filepath.Join(dir(), "vectors.bin")
	other := &vecs{path: path, m: readVecs(path)}
	other.m[key(c)] = make([]float32, guard.EmbedDim)
	if err := other.save(); err != nil {
		t.Fatal(err)
	}
	if st := Now(); st.Read != 3 || st.Of != 3 {
		t.Fatalf("the other magpie's vectors unseen: %+v", st)
	}
	if n, err := Index(context.Background()); err != nil || n != 0 || f.calls.Load() != 2 {
		t.Fatalf("read again what the other magpie read: %d %v, %d calls", n, err, f.calls.Load())
	}
}

func TestNowReturnsWhileIndexEmbeds(t *testing.T) {
	f := sandbox(t, true)
	started := make(chan struct{}, 1)
	resume := make(chan struct{})
	f.started, f.resume = started, resume
	save(t, "Releases go out on Tuesdays", memory.Active)

	ctx, cancel := context.WithCancel(context.Background())
	indexDone := make(chan struct{})
	go func() {
		Keep(ctx, time.Hour)
		close(indexDone)
	}()
	var release sync.Once
	unblock := func() { release.Do(func() { close(resume) }) }
	nowDone := make(chan Status, 1)
	var gotNow bool
	var startedNow bool
	t.Cleanup(func() {
		cancel()
		unblock()
		select {
		case <-indexDone:
		case <-time.After(3 * time.Second):
			t.Error("Keep did not stop after cancellation")
		}
		if startedNow && !gotNow {
			select {
			case <-nowDone:
			case <-time.After(3 * time.Second):
				t.Error("Now did not return after the index ended")
			}
		}
	})
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("Index did not reach the fake embedder")
	}
	startedNow = true
	go func() { nowDone <- Now() }()
	var st Status
	select {
	case st = <-nowDone:
		gotNow = true
	case <-time.After(2 * time.Second):
		t.Fatal("Now waited for the in-progress index")
	}
	if !st.Reading {
		t.Fatalf("Now while embedding = %+v, want Reading", st)
	}
	cancel()
	unblock()
	select {
	case <-indexDone:
	case <-time.After(3 * time.Second):
		t.Fatal("Keep did not stop after cancellation")
	}
	if st := Now(); st.Reading || st.Failed != "" {
		t.Fatalf("status after canceled index = %+v", st)
	}
}

func TestKeepFailureClearsAfterPoke(t *testing.T) {
	f := sandbox(t, true)
	started := make(chan struct{}, 1)
	resume := make(chan struct{})
	f.started, f.resume = started, resume
	first := save(t, "Releases go out on Tuesdays", memory.Active)

	ctx, cancel := context.WithCancel(context.Background())
	keepDone := make(chan struct{})
	go func() {
		Keep(ctx, time.Hour)
		close(keepDone)
	}()
	var release sync.Once
	unblock := func() { release.Do(func() { close(resume) }) }
	t.Cleanup(func() {
		cancel()
		unblock()
		select {
		case <-keepDone:
		case <-time.After(3 * time.Second):
			t.Error("Keep did not stop after cancellation")
		}
	})
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("Index did not reach the fake embedder")
	}
	brokenVectors := filepath.Join(dir(), "vectors.bin")
	if err := os.Mkdir(brokenVectors, 0o755); err != nil {
		t.Fatal(err)
	}
	unblock()
	waitFor(t, "index failure", func() bool { return Now().Failed != "" })
	if err := os.Remove(brokenVectors); err != nil {
		t.Fatal(err)
	}
	installModelFiles(t)
	save(t, "Use tabs instead of spaces", memory.Active)
	Poke()
	waitFor(t, "successful retry", func() bool {
		st := Now()
		return st.Failed == "" && !st.Reading && st.Read == 2 && st.Of == 2
	})
	if _, err := memory.Edit(first.ID, memory.Input{Status: ptr(memory.Archived)}, true); err != nil {
		t.Fatal(err)
	}
	setIndexFailure(fmt.Errorf("older failed read"))
	if n, err := Index(context.Background()); n != 0 || err != nil {
		t.Fatalf("prune after a failed read: indexed %d, error %v", n, err)
	}
	if st := Now(); st.Failed != "" || st.Read != 1 || st.Of != 1 {
		t.Fatalf("status after successful prune = %+v", st)
	}
	cancel()
	select {
	case <-keepDone:
	case <-time.After(3 * time.Second):
		t.Fatal("Keep did not stop after cancellation")
	}
}

func ptr[T any](v T) *T { return &v }

func waitFor(t *testing.T, what string, ready func() bool) {
	t.Helper()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		if ready() {
			return
		}
		select {
		case <-tick.C:
		case <-timer.C:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// With the model not on disk, or a switch file that can't be read, a
// search is by words and nothing is loaded.
func TestNotThereIsWords(t *testing.T) {
	f := sandbox(t, false)
	save(t, "Releases go out on Tuesdays", memory.Active)
	if hits, _ := memory.Search(memory.Query{Text: "上线"}); len(hits) != 0 || f.calls.Load() != 0 {
		t.Fatalf("%v, %d calls", ids(hits), f.calls.Load())
	}
	if err := os.WriteFile(StatePath(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if On() {
		t.Fatal("a broken switch file is on")
	}
}
