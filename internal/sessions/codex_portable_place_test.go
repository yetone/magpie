package sessions

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filelock"
)

// grownRollout is a rollout of a thread that has gone on for a while: the
// lines of portRolloutLines with nothing to change, and eight more of
// 100,000 bytes, each JSON with spaces after it.
func grownRollout(meta string) (lines []string, item string) {
	all := portRolloutLines("Progress: done.")
	if meta == "" {
		meta = all[0]
	}
	lines = []string{meta, all[1]}
	for range 8 {
		lines = append(lines, spacedLine(all[6]))
	}
	return lines, all[2]
}

func spacedLine(line string) string {
	return line + strings.Repeat(" ", 99_999-len(line))
}

// portPassOver runs a pass over the one rollout at path and says how many bytes
// of it the pass went through.
func portPassOver(t *testing.T, home, path string, left bool) (looked int64, changed bool) {
	t.Helper()
	was := rolloutLooked.Load()
	changed, err := portRollout(context.Background(), home, path, left)
	if err != nil {
		t.Fatal(err)
	}
	return rolloutLooked.Load() - was, changed
}

func addTo(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func bytesIn(t *testing.T, path string) int64 {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Size()
}

// A thread that goes on for days was read from its first line on every
// ten minutes. A pass reads what was written since the one before.
func TestPortPassGoesOnWhereTheLastStopped(t *testing.T) {
	lines, item := grownRollout("")
	home, path := portHome(t, lines, false)
	if n, changed := portPassOver(t, home, path, false); n != bytesIn(t, path) || changed {
		t.Fatalf("first pass: %d bytes of %d, changed %v", n, bytesIn(t, path), changed)
	}
	for range 3 {
		more := lines[1] + "\n" + lines[2] + "\n"
		addTo(t, path, more)
		if n, changed := portPassOver(t, home, path, false); n != int64(len(more)) || changed {
			t.Fatalf("%d bytes looked at, changed %v: %d were added", n, changed, len(more))
		}
	}
	if n, _ := portPassOver(t, home, path, false); n != 0 {
		t.Fatalf("%d bytes looked at of a rollout nothing was added to", n)
	}

	// magpie's item, written after a pass, goes portable all the same
	before := readRollout(t, path)
	addTo(t, path, item+"\n"+lines[1]+"\n")
	if _, changed := portPassOver(t, home, path, false); !changed {
		t.Fatal("magpie's compaction item was left in the rollout")
	}
	got := readRollout(t, path)
	k := len(before)
	if len(got) != k+2 || !slices.Equal(got[:k], before) || got[k+1] != lines[1] {
		t.Fatal("other lines changed")
	}
	if strings.Contains(got[k], "magpie1:") || !strings.Contains(got[k], "Progress: done.") {
		t.Fatalf("the item is %s", got[k])
	}

	// the file written is another: read whole once, then on from there
	if n, changed := portPassOver(t, home, path, false); n != bytesIn(t, path) || changed {
		t.Fatalf("after the rewrite: %d bytes of %d, changed %v", n, bytesIn(t, path), changed)
	}
	addTo(t, path, lines[1]+"\n")
	if n, _ := portPassOver(t, home, path, false); n != int64(len(lines[1])+1) {
		t.Fatalf("%d bytes looked at, %d were added", n, len(lines[1])+1)
	}
}

// What the lines before said still holds for the ones after: whose
// provider the thread was begun on, and that its history is paginated.
func TestPortPassKeepsWhatTheRolloutSaidFirst(t *testing.T) {
	meta := func(provider, more string) string {
		return `{"timestamp":"2026-10-30T07:05:20.118Z","type":"session_meta","payload":{"id":"` + portThread + `","model_provider":"` + provider + `"` + more + `}}`
	}
	reasoning := `{"timestamp":"2026-10-30T07:05:40.551Z","type":"response_item","payload":{"type":"reasoning","id":"rs_18b3f2a9c1d2e3f40000002a","summary":[{"type":"summary_text","text":"First go.mod, then the tests."}],"encrypted_content":null}}`
	for _, c := range []struct {
		name, provider string
		changed        bool
	}{{"openai", "openai", true}, {"their own provider", "openrouter", false}} {
		t.Run(c.name, func(t *testing.T) {
			lines, _ := grownRollout(meta(c.provider, ""))
			home, path := portHome(t, lines, false)
			portPassOver(t, home, path, true)
			addTo(t, path, reasoning+"\n")
			if n, changed := portPassOver(t, home, path, true); changed != c.changed {
				t.Fatalf("changed %v, want %v", changed, c.changed)
			} else if !changed && n != int64(len(reasoning)+1) {
				t.Fatalf("%d bytes looked at, %d were added", n, len(reasoning)+1)
			}
		})
	}
	t.Run("paginated", func(t *testing.T) {
		lines, _ := grownRollout(meta("openai", `,"history_mode":"paginated"`))
		item := portRolloutLines("s")[2] // its message is longer than it is
		home, path := portHome(t, lines, false)
		portPassOver(t, home, path, false)
		// a later session_meta, as a fork copies one, says nothing of it
		addTo(t, path, meta("openai", "")+"\n"+item+"\n")
		ends := lineEnds(t, path)
		if _, changed := portPassOver(t, home, path, false); !changed {
			t.Fatal("magpie's compaction item was left in the rollout")
		}
		if got := lineEnds(t, path); !slices.Equal(got, ends) {
			t.Fatalf("lines moved: %v, were %v", got, ends)
		}
	})
	// a line no form of which is as short stays in a paginated rollout, and
	// only there: a pass that forgot what it is wrote it out for nothing
	bare := `{"timestamp":"2026-10-30T07:05:41.551Z","type":"response_item","payload":{"type":"reasoning","summary":[]}}` + "\n"
	for _, c := range []struct {
		name, more string
		changed    bool
	}{{"nothing shorter", `,"history_mode":"paginated"`, false}, {"longer is fine", "", true}} {
		t.Run(c.name, func(t *testing.T) {
			lines, _ := grownRollout(meta("openai", c.more))
			home, path := portHome(t, lines, false)
			portPassOver(t, home, path, true)
			more := meta("openai", "") + "\n" + bare
			addTo(t, path, more)
			writes := rolloutWrites.Load()
			n, changed := portPassOver(t, home, path, true)
			if changed != c.changed || rolloutWrites.Load() > writes != c.changed {
				t.Fatalf("changed %v, %d written out, want changed %v", changed, rolloutWrites.Load()-writes, c.changed)
			}
			if !changed && n != int64(len(more)) {
				t.Fatalf("%d bytes looked at, %d were added", n, len(more))
			}
			portLooks.Lock()
			defer portLooks.Unlock()
			if _, kept := portLooks.by[portLookKey{path, true}]; kept == changed {
				t.Fatalf("a place kept: %v, the rollout written out anew: %v", kept, changed)
			}
		})
	}
}

// A packed rollout has no place to go on from: it is read whole.
func TestPortPassReadsAPackedOneWhole(t *testing.T) {
	lines, _ := grownRollout("")
	home, path := portHome(t, lines, true)
	// as long as its text: after it a frame a reader skips
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b = binary.LittleEndian.AppendUint32(b, 0x184D2A50)
	b = binary.LittleEndian.AppendUint32(b, 2<<20)
	if err := os.WriteFile(path, append(b, make([]byte, 2<<20)...), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if n, changed := portPassOver(t, home, path, false); changed || n < 8*100_000 {
			t.Fatalf("pass %d looked at %d bytes, changed %v", i+1, n, changed)
		}
	}
}

// A line Codex was still writing is looked at again once it is whole.
func TestPortPassLooksAtALineOnceItIsWhole(t *testing.T) {
	lines, item := grownRollout("")
	home, path := portHome(t, lines, false)
	addTo(t, path, item[:len(item)-40])
	if _, changed := portPassOver(t, home, path, false); changed {
		t.Fatal("half a line was changed")
	}
	addTo(t, path, item[len(item)-40:]+"\n")
	if n, changed := portPassOver(t, home, path, false); !changed {
		t.Fatalf("magpie's compaction item was left in the rollout, %d bytes looked at", n)
	}
}

// A rollout that isn't the one the pass before read, grown, is read whole:
// one written over in place, one put in its place, one cut short.
func TestPortPassReadsAnotherFileWhole(t *testing.T) {
	lines, item := grownRollout("")
	other := slices.Clone(lines)
	other[4] = spacedLine(item) // 200,000 bytes in, between two places prefixHash looks at
	bytesOf := func(lines []string) []byte { return []byte(strings.Join(lines, "\n") + "\n") }
	for _, c := range []struct {
		name  string
		write func(t *testing.T, path string)
	}{
		{"written over", func(t *testing.T, path string) {
			changed := slices.Clone(lines)
			changed[2] = spacedLine(item)
			if err := os.WriteFile(path, bytesOf(changed), 0o640); err != nil {
				t.Fatal(err)
			}
		}},
		{"put in its place", func(t *testing.T, path string) {
			// the bytes prefixHash looks at are the same
			if err := os.WriteFile(path+".new", bytesOf(other), 0o640); err != nil {
				t.Fatal(err)
			}
			n := bytesIn(t, path)
			if prefixHash(path, n) != prefixHash(path+".new", n) {
				t.Fatal("the files differ where prefixHash looks: this tests nothing")
			}
			if err := os.Rename(path+".new", path); err != nil {
				t.Fatal(err)
			}
		}},
		{"cut short", func(t *testing.T, path string) {
			if err := os.WriteFile(path, bytesOf(other[:5]), 0o640); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, path := portHome(t, lines, false)
			portPassOver(t, home, path, false)
			c.write(t, path)
			if n, changed := portPassOver(t, home, path, false); !changed {
				t.Fatalf("magpie's compaction item was left in the rollout, %d bytes looked at", n)
			}
		})
	}
}

// A thread a Codex has open is looked at every pass until it is let go:
// from the line that has to change on.
func TestPortPassOverAnOpenThreadReadsNoMore(t *testing.T) {
	lines, item := grownRollout("")
	n := len(lines)
	lines = append(lines, item, lines[1])
	home, path := portHome(t, lines, false)
	// open for days, with nothing written to it since
	old := time.Now().Add(-3 * portLookFor)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	lf, err := os.OpenFile(filepath.Join(home, "thread-writer-locks", portThread+".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	if got, err := filelock.TryLock(lf); !got || err != nil {
		t.Fatalf("lock: %v %v", got, err)
	}
	top := int64(len(strings.Join(lines[:n], "\n")) + 1 + len(item) + 1)
	for i, want := range []int64{top, int64(len(item) + 1), int64(len(item) + 1)} {
		was := rolloutLooked.Load()
		_, err := portRollout(context.Background(), home, path, false)
		if !errors.Is(err, errRolloutHeld) {
			t.Fatalf("pass %d: %v", i, err)
		}
		if got := rolloutLooked.Load() - was; got != want {
			t.Fatalf("pass %d looked at %d bytes, want %d", i, got, want)
		}
	}
	filelock.Unlock(lf)
	if _, changed := portPassOver(t, home, path, false); !changed {
		t.Fatal("left as it was after the thread was let go")
	}
	if b, _ := os.ReadFile(path); bytes.Contains(b, []byte(`"encrypted_content":"magpie1:`)) {
		t.Fatal("magpie's compaction item was left in the rollout")
	}
}

// The pass for a Codex that no longer goes through magpie changes lines the
// other leaves: it looks at a rollout from the top, wherever the other got.
func TestPortPassLeftHasItsOwnPlace(t *testing.T) {
	lines, _ := grownRollout("")
	lines[3] = spacedLine(`{"timestamp":"2026-10-30T07:05:40.551Z","type":"response_item","payload":{"type":"reasoning","id":"rs_18b3f2a9c1d2e3f40000002a","summary":[{"type":"summary_text","text":"First go.mod, then the tests."}],"encrypted_content":null}}`)
	home, path := portHome(t, lines, false)
	if _, changed := portPassOver(t, home, path, false); changed {
		t.Fatal("magpie's reasoning was written while Codex goes through magpie")
	}
	if _, changed := portPassOver(t, home, path, true); !changed {
		t.Fatal("magpie's reasoning was left in the rollout")
	}
}

// Places are kept for the few rollouts that are growing, not for each of
// the thousands a machine has, nor for good.
func TestPortPassKeepsFewPlaces(t *testing.T) {
	kept := func(path string) bool {
		portLooks.Lock()
		defer portLooks.Unlock()
		_, ok := portLooks.by[portLookKey{path, false}]
		return ok
	}
	lines, _ := grownRollout("")

	home, short := portHome(t, lines[:3], false)
	portPassOver(t, home, short, false)
	home, zst := portHome(t, lines, true)
	portPassOver(t, home, zst, false)
	home, done := portHome(t, lines, false)
	old := time.Now().Add(-2 * portLookFor)
	if err := os.Chtimes(done, old, old); err != nil {
		t.Fatal(err)
	}
	portPassOver(t, home, done, false)
	for _, p := range []string{short, zst, done} {
		if kept(p) {
			t.Errorf("a place kept for %s", filepath.Base(p))
		}
	}

	home, stale := portHome(t, lines, false)
	portPassOver(t, home, stale, false)
	if !kept(stale) {
		t.Fatal("no place kept for a rollout written an hour ago")
	}
	portLooks.Lock()
	l := portLooks.by[portLookKey{stale, false}]
	l.used = old
	portLooks.by[portLookKey{stale, false}] = l
	portLooks.Unlock()
	home, growing := portHome(t, lines, false)
	portPassOver(t, home, growing, false)
	if kept(stale) || !kept(growing) {
		t.Fatalf("kept: the one no pass looked at for two days %v, the one just read %v", kept(stale), kept(growing))
	}
}

// overAfter is a context whose time is up once passes went through at bytes.
type overAfter struct {
	context.Context
	at int64
}

func (c overAfter) Err() error {
	if rolloutLooked.Load() >= c.at {
		return context.DeadlineExceeded
	}
	return nil
}

// portHomeOf is a Codex home with n rollouts of the same lines, an hour old.
func portHomeOf(t *testing.T, n int, lines []string) (home string, paths []string) {
	t.Helper()
	home, first := portHome(t, lines, false)
	b, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(first)
	if err != nil {
		t.Fatal(err)
	}
	paths = []string{first}
	for i := range n - 1 {
		p := filepath.Join(filepath.Dir(first), fmt.Sprintf("rollout-2026-10-20T15-06-%02d-0199f000-0000-7000-8000-%012d.jsonl", i, i))
		if err := os.WriteFile(p, b, 0o640); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, fi.ModTime(), fi.ModTime()); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	return home, paths
}

// A pass is given five minutes. One that ran out of them began again at the
// next, so with more rollouts than five minutes read, a pass was never
// whole: half of every ten minutes went into reading the same ones.
func TestPortPassCutShortIsGoneOnWith(t *testing.T) {
	all := portRolloutLines("Progress: done.")
	home, paths := portHomeOf(t, 4, []string{all[0], all[1], all[6]})
	size := bytesIn(t, paths[0])
	pass := func(cut bool) (looked int64, done bool) {
		t.Helper()
		was := rolloutLooked.Load()
		ctx := context.Background()
		if cut {
			ctx = overAfter{ctx, was + 1}
		}
		res, err := PortCodexRollouts(ctx, home)
		if err != nil || len(res.Rewritten) != 0 || len(res.Held) != 0 {
			t.Fatalf("%+v, %v", res, err)
		}
		return rolloutLooked.Load() - was, res.Done
	}
	for i := range 3 {
		if n, done := pass(true); n != size || done {
			t.Fatalf("pass %d, cut short after a rollout, went through %d bytes, whole %v; want the %d of one it hadn't", i+1, n, done, size)
		}
	}
	if n, done := pass(false); n != size || !done {
		t.Fatalf("the next went through %d bytes, whole %v; want the %d of the one left", n, done, size)
	}
	if n, done := pass(false); n != 0 || !done {
		t.Fatalf("with nothing new a pass went through %d bytes, whole %v", n, done)
	}
}

// What a pass cut short left is found where Codex put it meanwhile.
func TestPortPassFindsWhatItLeftWhereItWent(t *testing.T) {
	all := portRolloutLines("Progress: done.")
	home, paths := portHomeOf(t, 1, []string{all[0], all[1], all[2], all[6]})
	name := filepath.Base(paths[0])
	archive := filepath.Join(home, "archived_sessions")
	if err := os.MkdirAll(archive, 0o755); err != nil {
		t.Fatal(err)
	}
	over := func() {
		t.Helper()
		if res, err := PortCodexRollouts(overAfter{context.Background(), 0}, home); err != nil || res.Done || len(res.Rewritten) != 0 {
			t.Fatalf("a pass without time: %+v, %v", res, err)
		}
	}
	move := func(from, to string) {
		t.Helper()
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	over()
	move(paths[0], filepath.Join(archive, name)) // archived
	over()
	move(filepath.Join(archive, name), paths[0]) // and taken out again
	over()
	move(paths[0], filepath.Join(archive, name))
	res, err := PortCodexRollouts(context.Background(), home)
	if err != nil || !res.Done || !slices.Equal(res.Rewritten, []string{filepath.Join(archive, name)}) {
		t.Fatalf("%+v, %v; want the archived one written", res, err)
	}
}
