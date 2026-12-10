package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The session being written keeps its window beside larger ones idle for a
// while: ranked by size alone, eight of them took every slot and the one
// in use was read whole again on each line it got.
func TestWrittenWindowOutranksLargerIdle(t *testing.T) {
	now := time.Now()
	var pool []revisionCandidate
	for i := 0; i < revisionFiles; i++ {
		pool = append(pool, revisionCandidate{path: fmt.Sprint("idle-", i), mod: now.Add(-23 * time.Minute).UnixNano(), size: 700 << 20, weight: claudeRevisionEntries, bounded: true})
	}
	pool = append(pool, revisionCandidate{path: "written", mod: now.Add(-2 * time.Second).UnixNano(), size: 109 << 20, weight: claudeRevisionEntries, bounded: true})
	if keep := retainedRevisions(pool, now); !keep["written"] || len(keep) != revisionFiles {
		t.Fatal("larger idle sessions displaced the one being written", keep)
	}
}

// idleBeside writes revisionFiles Claude sessions of idleLines lines each,
// last changed 40 minutes ago, and one of activeLines lines changed now,
// whose path it returns.
func idleBeside(t testing.TB, d callDirs, idleLines, activeLines int) string {
	at := time.Now().UTC().Add(-time.Hour)
	text := `[{"type":"text","text":"` + strings.Repeat("x", 4<<10) + `"}]`
	write := func(path, prefix string, n int) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for i := 0; i < n; i++ {
			b.Write(claudeUsageLine(at.Add(time.Duration(i)*time.Millisecond), fmt.Sprint(prefix, i), "", "m", Tokens{Input: 1, Output: 2}, text, true))
			b.WriteByte('\n')
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	idle := time.Now().Add(-40 * time.Minute)
	for i := 0; i < revisionFiles; i++ {
		p := filepath.Join(d.claude, "projects", "fixture", fmt.Sprintf("idle-%d.jsonl", i))
		write(p, fmt.Sprint("idle", i, "-"), idleLines)
		if err := os.Chtimes(p, idle, idle); err != nil {
			t.Fatal(err)
		}
	}
	active := filepath.Join(d.claude, "projects", "fixture", "active.jsonl")
	write(active, "active-", activeLines)
	return active
}

func TestWrittenSessionResumesBesideLargerIdle(t *testing.T) {
	for _, sourceReader := range []bool{false, true} {
		t.Run(fmt.Sprint("source-reader=", sourceReader), func(t *testing.T) {
			d := setupCalls(t)
			active := idleBeside(t, d, 64, 16)
			read := func() {
				List(0)
				if sourceReader {
					for _, s := range CallSources() {
						ReadCallSource(s)
					}
				} else {
					Calls(time.Time{})
				}
			}
			read()
			var mu sync.Mutex
			var from []int64
			scanHook = func(p string, off int64) {
				if p == active {
					mu.Lock()
					from = append(from, off)
					mu.Unlock()
				}
			}
			t.Cleanup(func() { scanHook = nil })
			for i := 0; i < 3; i++ {
				appendText(t, active, string(claudeUsageLine(time.Now().UTC(), fmt.Sprint("new-", i), "", "m", Tokens{Input: 1, Output: 2}, "", true))+"\n")
				read()
			}
			mu.Lock()
			defer mu.Unlock()
			if len(from) == 0 {
				t.Fatal("the written session was not read")
			}
			for _, off := range from {
				if off == 0 {
					t.Fatal("the written session was read again from its first line", from)
				}
			}
			if got := cache[active].Models.of("m"); got != (Tokens{Input: 19, Output: 38}) {
				t.Fatal(got)
			}
		})
	}
}

// BenchmarkWrittenSessionAmongIdle is one line added to a 16 MB session
// being written, read for the list, beside eight 24 MB ones idle for 40
// minutes.
func BenchmarkWrittenSessionAmongIdle(b *testing.B) {
	d := setupCalls(b)
	active := idleBeside(b, d, 5800, 3900)
	List(0)
	Calls(time.Time{})
	var scanned atomic.Int64
	scanHook = func(p string, off int64) {
		if p == active {
			if st, err := os.Stat(p); err == nil {
				scanned.Add(st.Size() - off)
			}
		}
	}
	b.Cleanup(func() { scanHook = nil })
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f, err := os.OpenFile(active, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			b.Fatal(err)
		}
		f.Write(append(claudeUsageLine(time.Now().UTC(), fmt.Sprint("new-", i), "", "m", Tokens{Input: 1, Output: 2}, "", true), '\n'))
		f.Close()
		List(0)
	}
	b.ReportMetric(float64(scanned.Load())/float64(b.N)/(1<<20), "MB-read/op")
}
