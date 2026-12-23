package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

func TestMsgSet(t *testing.T) {
	for _, n := range []int{0, 1, 2, 7, 8, 1000} {
		s := newMsgSet(n)
		if s.has(msgHash("other")) {
			t.Fatalf("a set for %d holds what it wasn't given", n)
		}
		for i := range n {
			m := msgHash(fmt.Sprint("msg_", i))
			if s.has(m) {
				t.Fatalf("message %d of %d is there before it was added", i, n)
			}
			s.add(m)
			s.add(m)
		}
		for i := range n {
			if !s.has(msgHash(fmt.Sprint("msg_", i))) {
				t.Fatalf("message %d of %d is gone", i, n)
			}
		}
		if s.has(msgHash("other")) {
			t.Fatalf("a set of %d holds what it wasn't given", n)
		}
	}
}

// The advice is worked out again each minute the Context tab is open, over
// every call of the range: from the calls held, none of them copied. It
// copied each four times over, 1.5 GB for 510k calls.
func TestTuneCopiesNoCalls(t *testing.T) {
	proj := claudeProject(t)
	t0 := time.Now().Add(-20 * time.Hour).Truncate(time.Second)
	line := func(b *strings.Builder, f, i int, model string, fail bool) {
		ts := t0.Add(time.Duration(f)*time.Hour + time.Duration(i)*time.Second).UTC().Format("2006-01-02T15:04:05.000Z")
		if fail {
			fmt.Fprintf(b, `{"type":"assistant","uuid":"e-%d-%d","timestamp":"%s","isApiErrorMessage":true,"error":"overloaded","message":{"id":"msg_e%d_%d","role":"assistant","model":"<synthetic>","content":[{"type":"text","text":"API Error: 529"}],"usage":{"input_tokens":0,"output_tokens":0}},"sessionId":"s%d","cwd":"/work/app"}`+"\n", f, i, ts, f, i, f)
			return
		}
		fmt.Fprintf(b, `{"type":"assistant","uuid":"u-%d-%d","timestamp":"%s","message":{"id":"msg_%d_%d","role":"assistant","model":"%s","content":[{"type":"text","text":"hi"}],"usage":{"input_tokens":5,"cache_creation_input_tokens":1000,"cache_read_input_tokens":%d,"output_tokens":200}},"requestId":"req_%d_%d","sessionId":"s%d","cwd":"/work/app"}`+"\n",
			f, i, ts, f, i, model, 20000+i*50, f, i, f)
	}
	const files, each = 8, 2000
	for f := range files {
		var b strings.Builder
		if f > 0 { // resumed: the end of the file before, copied
			line(&b, f-1, each-2, "claude-opus-5", false)
			line(&b, f-1, each-1, "claude-opus-5", false)
		}
		for i := range each {
			line(&b, f, i, "claude-opus-5", i == 700)
			if i == 700 {
				line(&b, f, i, "claude-opus-5", false)
			}
		}
		p := filepath.Join(proj, fmt.Sprintf("%08d-0000-0000-0000-000000000000.jsonl", f))
		os.WriteFile(p, []byte(b.String()), 0o644)
		at := t0.Add(time.Duration(f)*time.Hour + each*time.Second)
		os.Chtimes(p, at, at)
	}
	since := time.Now().AddDate(0, 0, -7)
	by := tuneCallsSince(since)
	if n := by["claude"].Len(); n != files*each {
		t.Fatalf("%d calls, want %d", n, files*each)
	}
	if n := len(by["claude"]); n != files {
		t.Fatalf("%d runs for %d files whose calls stand together", n, files)
	}
	// since in the middle of the third file: what came before is left out
	mid := tuneCallsSince(t0.Add(2*time.Hour + 500*time.Second))
	if n, want := mid["claude"].Len(), (files-3)*each+each-500; n != want {
		t.Fatalf("%d calls since the middle of a file, want %d", n, want)
	}
	home := t.TempDir()
	if got := adviseOf(by, 7, home); len(got.Agents) != 1 || got.Agents[0].Calls != files*each {
		t.Fatalf("advice %+v", got)
	}
	if raceOn {
		return // what is allocated is measured without the race detector
	}
	r := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			adviseOf(tuneCallsSince(since), 7, home)
		}
	})
	perCall := float64(r.AllocedBytesPerOp()) / (files * each)
	t.Logf("%.0f bytes a call, %d allocations", perCall, r.AllocsPerOp())
	// the messages seen (16 to 32), the replay (12) and the growths (8 for
	// each part of the calls looked at)
	if perCall > 90 {
		t.Errorf("working the advice out makes %.0f bytes a call, more than 90", perCall)
	}
}

// claudeProject is a project's folder in a Claude Code home of the test's
// own, no calls kept from another test.
func claudeProject(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	cc := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cc)
	t.Setenv("CODEX_HOME", t.TempDir())
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	tuneKept.Lock()
	tuneKept.files = map[string]tuneFile{}
	tuneKept.Unlock()
	t.Cleanup(func() {
		tuneKept.Lock()
		tuneKept.files = map[string]tuneFile{}
		tuneKept.Unlock()
	})
	proj := filepath.Join(cc, "projects", "-work-app")
	os.MkdirAll(proj, 0o755)
	return proj
}

// A message copied into a later file is the earlier one's, wherever in the
// later file it stands, and whether or not the call failed there: the calls
// around it are counted, each once.
func TestTuneCountsACopiedMessageOnce(t *testing.T) {
	proj := claudeProject(t)
	t0 := time.Now().Add(-5 * time.Hour).Truncate(time.Second)
	write := func(f int, ids ...string) {
		var b strings.Builder
		var at time.Time
		for i, id := range ids {
			at = t0.Add(time.Duration(f)*time.Hour + time.Duration(i)*time.Second)
			failed, model := "", "claude-opus-5"
			if name, ok := strings.CutSuffix(id, "!"); ok {
				id, failed = name, `"isApiErrorMessage":true,"error":"overloaded",`
			}
			fmt.Fprintf(&b, `{"type":"assistant","uuid":"u-%d-%d","timestamp":"%s",%s"message":{"id":"%s","role":"assistant","model":"%s","content":[{"type":"text","text":"hi"}],"usage":{"input_tokens":%d,"output_tokens":20}},"sessionId":"s%d","cwd":"/work/app"}`+"\n",
				f, i, at.UTC().Format("2006-01-02T15:04:05.000Z"), failed, id, model, 1000*(f+1)+i, f)
		}
		p := filepath.Join(proj, fmt.Sprintf("%08d-0000-0000-0000-000000000000.jsonl", f))
		os.WriteFile(p, []byte(b.String()), 0o644)
		os.Chtimes(p, at, at)
	}
	write(0, "m1", "m2", "m3!")
	write(1, "m4", "m2", "m5", "m6", "m3", "m7", "m1")
	cs := tuneCallsSince(time.Now().AddDate(0, 0, -1))["claude"]
	var got []int32
	for _, run := range cs {
		for _, c := range run {
			got = append(got, c.Prompt)
		}
	}
	if want := []int32{1000, 1001, 2000, 2002, 2003, 2005}; !slices.Equal(got, want) {
		t.Errorf("counts the calls of %v tokens, want %v", got, want)
	}
	// what stands together is one part: m1 m2, m4, m5 m6, m7
	if len(cs) != 4 {
		t.Errorf("%d parts, want 4", len(cs))
	}
}
