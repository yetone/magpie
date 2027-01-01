package provider

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// scanHome is a HOME of its own for a scan, the scan's state forgotten
// before and after.
func scanHome(tb testing.TB) string {
	tb.Helper()
	isolate(tb)
	home := tb.TempDir()
	tb.Setenv("HOME", home)
	tb.Setenv("USERPROFILE", home)
	tb.Setenv("CLAUDE_CONFIG_DIR", "")
	reset := func() {
		claudeLimitHit.Store(0)
		forgetClaudeRefused()
		claudeTranscripts.Lock()
		claudeTranscripts.started, claudeTranscripts.off, claudeTranscripts.line = false, nil, nil
		claudeTranscripts.Unlock()
	}
	reset()
	tb.Cleanup(reset)
	return filepath.Join(filepath.Dir(claudeCredentialsPath()), "projects")
}

// seedSessions writes n sessions in each of k projects, each a few lines
// long, as Claude Code keeps them.
func seedSessions(tb testing.TB, projects string, k, n int) {
	tb.Helper()
	line := `{"type":"user","message":{"role":"user","content":"go"},"timestamp":"2026-12-01T00:00:00Z"}` + "\n"
	for i := range k {
		dir := filepath.Join(projects, fmt.Sprintf("-Users-me-work-project-%03d", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			tb.Fatal(err)
		}
		for j := range n {
			p := filepath.Join(dir, fmt.Sprintf("0199a1b2-c3d4-7e5f-8a9b-%012d.jsonl", j))
			if err := os.WriteFile(p, []byte(strings.Repeat(line, 1+j%5)), 0o644); err != nil {
				tb.Fatal(err)
			}
		}
	}
}

// A refusal on a line longer than the reader's buffer is read whole, and
// a session deleted and begun again under its name is read from its start.
func TestScanClaudeLongLineAndSessionBegunAgain(t *testing.T) {
	projects := scanHome(t)
	s := filepath.Join(projects, "-a", "s.jsonl")
	writeSession(t, s, `{"type":"user"}`)
	scanClaudeLimits()

	at := time.Now().Add(-time.Second)
	long := strings.Replace(claudeRefusalLine(at), `"uuid":"u"`, `"uuid":"u","pad":"`+strings.Repeat("x", 20000)+`"`, 1)
	writeSession(t, s, long)
	scanClaudeLimits()
	if !claudeLimitHitAfter(at.Add(-time.Millisecond)) {
		t.Fatal("a refusal on a 20 KB line not counted")
	}

	claudeLimitHit.Store(0)
	if err := os.Remove(s); err != nil {
		t.Fatal(err)
	}
	scanClaudeLimits()
	at = time.Now().Add(-time.Second)
	writeSession(t, s, claudeRefusalLine(at))
	scanClaudeLimits()
	if !claudeLimitHitAfter(at.Add(-time.Millisecond)) {
		t.Fatal("a session begun again under a gone one's name not read from its start")
	}
	claudeTranscripts.Lock()
	n := len(claudeTranscripts.off)
	claudeTranscripts.Unlock()
	if n != 1 {
		t.Fatalf("%d sessions kept, want 1", n)
	}
}

// A scan that finds nothing changed makes nothing for a session where the
// system lists a folder with its files' sizes: it ran once a minute, and
// a ReadDir, an lstat and a path a session were ~1.2 MB a scan.
func TestScanClaudeUnchangedMakesNothingASession(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the bulk listing is macOS's")
	}
	projects := scanHome(t)
	const k, n = 20, 30
	seedSessions(t, projects, k, n)
	scanClaudeLimits()
	scanClaudeLimits()
	allocs := testenv.AllocsPerRun(5, scanClaudeLimits)
	if allocs > 4*k+20 {
		t.Fatalf("%.0f allocations a scan of %d unchanged sessions in %d projects, want at most %d", allocs, k*n, k, 4*k+20)
	}
	claudeTranscripts.Lock()
	kept := len(claudeTranscripts.off)
	claudeTranscripts.Unlock()
	if kept != k*n {
		t.Fatalf("%d sessions kept, want %d", kept, k*n)
	}
}

// BenchmarkScanClaudeLimits is the once-a-minute scan of a history like
// a real one (77 projects, ~600 sessions), none written to since.
func BenchmarkScanClaudeLimits(b *testing.B) {
	projects := scanHome(b)
	seedSessions(b, projects, 77, 8)
	scanClaudeLimits()
	b.ReportAllocs()
	for b.Loop() {
		scanClaudeLimits()
	}
}
