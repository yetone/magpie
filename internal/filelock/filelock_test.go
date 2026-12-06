package filelock

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestLockHolder is the other magpie of TestLockAcrossProcesses: it takes
// the lock, says so, and holds it until it is killed.
func TestLockHolder(t *testing.T) {
	path := os.Getenv("MAGPIE_FILELOCK_HOLD")
	if path == "" {
		t.Skip("run by TestLockAcrossProcesses")
	}
	if _, held := Lock(path, time.Second); !held {
		t.Fatal("not held")
	}
	os.Stdout.WriteString("locked\n")
	time.Sleep(time.Minute)
}

// Another magpie holding the lock is waited for, up to the wait and no
// longer; once it ends, however it ends, the lock is free again; and a
// Mutex holds it while it is held itself.
func TestLockAcrossProcesses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f.json.lock")
	holder := exec.Command(os.Args[0], "-test.run=^TestLockHolder$", "-test.count=1")
	holder.Env = append(os.Environ(), "MAGPIE_FILELOCK_HOLD="+path)
	out, _ := holder.StdoutPipe()
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { holder.Process.Kill(); holder.Wait() })
	if line, _ := bufio.NewReader(out).ReadString('\n'); line != "locked\n" {
		t.Fatalf("the other magpie: %q", line)
	}

	start := time.Now()
	unlock, held := Lock(path, 300*time.Millisecond)
	unlock()
	if held || time.Since(start) < 300*time.Millisecond {
		t.Fatalf("held %v after %v, while another magpie held it", held, time.Since(start))
	}

	holder.Process.Kill()
	holder.Wait()
	unlock, held = Lock(path, 5*time.Second)
	if !held {
		t.Fatal("not held after the other magpie ended")
	}
	unlock()

	m := Mutex{Path: func() string { return path }}
	m.Lock()
	if unlock, held := Lock(path, 50*time.Millisecond); held {
		unlock()
		t.Fatal("taken while a Mutex held it")
	}
	m.Unlock()
	unlock, held = Lock(path, time.Second)
	if !held {
		t.Fatal("not free after the Mutex let go")
	}
	unlock()
}

// #1665: each take asked the system to make the lock file's folder before
// it opened the file, ~190 times in a Windows start's first 25s, each one
// work an antivirus filter driver adds its own to. The folder is made only
// when it is missing.
func TestLockMakesFolderOnlyWhenMissing(t *testing.T) {
	made := 0
	was := mkdirAll
	mkdirAll = func(p string, m os.FileMode) error { made++; return was(p, m) }
	t.Cleanup(func() { mkdirAll = was })

	path := filepath.Join(t.TempDir(), "new", "f.json.lock")
	unlock, held := Lock(path, time.Second)
	if !held {
		t.Fatal("not held in a folder not there yet")
	}
	unlock()
	if made != 1 {
		t.Fatalf("missing folder made %d times, want 1", made)
	}
	m := Mutex{Path: func() string { return path }}
	for range 20 {
		m.Lock()
		m.Unlock()
	}
	if made != 1 {
		t.Fatalf("20 takes in a folder that is there made it %d more times", made-1)
	}
}

// #9274: a file whose wait ran out is waited for stuckWait, not the whole
// wait again, until a take gets it: the TUI's start took caller-keys.json's
// lock three times before it drew, 10s each while another magpie held it.
// Once a take gets it, the next one waits the whole wait again.
func TestLockStuckHolderWaitedOutOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f.json.lock")
	holder := exec.Command(os.Args[0], "-test.run=^TestLockHolder$", "-test.count=1")
	holder.Env = append(os.Environ(), "MAGPIE_FILELOCK_HOLD="+path)
	out, _ := holder.StdoutPipe()
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { holder.Process.Kill(); holder.Wait() })
	if line, _ := bufio.NewReader(out).ReadString('\n'); line != "locked\n" {
		t.Fatalf("the other magpie: %q", line)
	}
	was := stuckWait
	stuckWait = 100 * time.Millisecond
	t.Cleanup(func() { stuckWait = was })

	start := time.Now()
	if _, held := Lock(path, 500*time.Millisecond); held || time.Since(start) < 500*time.Millisecond {
		t.Fatalf("held %v after %v, while another magpie held it", held, time.Since(start))
	}
	for range 3 {
		start = time.Now()
		if _, held := Lock(path, time.Minute); held {
			t.Fatal("held while another magpie held it")
		}
		if took := time.Since(start); took < stuckWait || took > 10*time.Second {
			t.Fatalf("waited %v for a file whose last wait ran out, want stuckWait (%v)", took, stuckWait)
		}
	}

	holder.Process.Kill()
	holder.Wait()
	unlock, held := Lock(path, 5*time.Second)
	if !held {
		t.Fatal("not held after the other magpie ended")
	}
	unlock()
	// taken again: the whole wait is waited once more
	m := Mutex{Path: func() string { return path }}
	m.Lock()
	start = time.Now()
	if unlock, held := Lock(path, 500*time.Millisecond); held {
		unlock()
		t.Fatal("taken while a Mutex held it")
	}
	if took := time.Since(start); took < 500*time.Millisecond {
		t.Fatalf("waited %v after a take got it, want the whole 500ms", took)
	}
	m.Unlock()
}
