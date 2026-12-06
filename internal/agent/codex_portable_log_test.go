package agent

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/settings"
)

// plugins#1747: a thread a Codex keeps open for hours is left, and tried
// again, on every pass; the log says so once, not each ten minutes, and
// again only when what is left changes.
func TestCodexPortSaysAnOpenThreadOnce(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".codex")
	locks := filepath.Join(dir, "thread-writer-locks")
	day := filepath.Join(dir, "sessions", "2026", "11", "30")
	for _, d := range []string{locks, day} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const thread = "01a15820-ff81-7840-bb3f-e18771c53aa8"
	path := filepath.Join(day, "rollout-2026-11-30T08-05-20-"+thread+".jsonl")
	line := `{"timestamp":"2026-11-30T00:05:40.551Z","type":"response_item","payload":{"type":"reasoning","id":"rs_18b3f2a9c1d2e3f40000002a","summary":[{"type":"summary_text","text":"先看 go.mod"}],"encrypted_content":null}}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	os.Chtimes(path, old, old)
	lf, err := os.OpenFile(filepath.Join(locks, thread+".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	if got, err := filelock.TryLock(lf); !got || err != nil {
		t.Fatalf("lock: %v %v", got, err)
	}

	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	said := func() int { return strings.Count(buf.String(), "codex rollouts: ") }

	for range 3 {
		portCodexHome(dir, time.Minute, true)
	}
	if n := said(); n != 1 {
		t.Fatalf("three passes over one open thread said it %d times:\n%s", n, buf.String())
	}
	// a pass another magpie's pass keeps from the lock looks at nothing,
	// and the pass after it has nothing new to say
	unlockPass, ok := filelock.Lock(filepath.Join(settings.Dir(), "codex-portable.json.lock"), 0)
	if !ok {
		t.Fatal("the passes' lock is held")
	}
	portCodexHome(dir, time.Minute, true)
	unlockPass()
	portCodexHome(dir, time.Minute, true)
	if n := said(); n != 1 {
		t.Fatalf("a pass kept from the lock made the next say the open thread again:\n%s", buf.String())
	}
	if b, _ := os.ReadFile(path); string(b) != line {
		t.Fatalf("written while a Codex had it open:\n%s", b)
	}

	filelock.Unlock(lf)
	portCodexHome(dir, time.Minute, true)
	if n := said(); n != 2 || !strings.HasSuffix(buf.String(), "codex rollouts: 1 written portable\n") {
		t.Fatalf("the pass after it was let go:\n%s", buf.String())
	}
	portCodexHome(dir, time.Minute, true)
	if n := said(); n != 2 {
		t.Fatalf("a pass with nothing to do said something:\n%s", buf.String())
	}
}
