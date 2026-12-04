//go:build !windows

package proc

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// A tree's resident memory counts what its command started too: an
// interactive Claude Code run's command is `magpie claude-tui-helper`, a
// few MiB, with the claude that holds the memory under it (bbfatx on X).
// Here a shell holds nothing much and its child holds 128 MiB.
func TestTreeRSSCountsWhatItStarted(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", `"$0" & wait`, os.Args[0])
	cmd.Env = append(os.Environ(), "MAGPIE_PROC_HOLD=128")
	tree, err := StartTree(cmd)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		tree.Kill()
		_ = tree.Wait()
	})
	// the child is read until it has touched its 128 MiB
	rss, ok := tree.RSS()
	for end := time.Now().Add(30 * time.Second); (!ok || rss < 100<<20) && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
		rss, ok = tree.RSS()
	}
	if !ok || rss < 100<<20 || rss > 1<<30 {
		t.Fatalf("a shell whose child holds 128 MiB holds %d MiB (%v)", rss>>20, ok)
	}
}

// The listing names this process, under its parent, holding something.
func TestResidentsListThisProcess(t *testing.T) {
	rows, err := residents(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(rows, func(r resident) bool { return r.pid == os.Getpid() })
	if i < 0 {
		t.Fatalf("%d isn't in %d processes", os.Getpid(), len(rows))
	}
	if r := rows[i]; r.ppid != os.Getppid() || r.bytes < 1<<20 {
		t.Fatalf("%+v; its parent is %d", r, os.Getppid())
	}
}

func TestSumTree(t *testing.T) {
	rows := []resident{
		{1, 0, 50 << 20},
		{10, 1, 2 << 20},     // the helper
		{11, 10, 900 << 20},  // claude under it
		{12, 11, 30 << 20},   // what claude runs
		{20, 1, 400 << 20},   // another's
		{21, 20, 400 << 20},  // under another's
		{30, 31, 1 << 20},    // a loop of parents
		{31, 30, 1 << 20},    // ...
		{40, 1, 0},           // just exec'd
		{41, 40, 0},          // ...
		{50, 50, 3 << 20},    // its own parent
		{51, 50, 4 << 20},    // under it
		{13, 10, 0},          // a zombie
		{14, 999, 77 << 20},  // its parent not listed
		{15, 14, 7 << 20},    // ...
		{16, 1, 1000 << 20},  // under init, not the helper
		{17, 16, 1000 << 20}, // ...
	}
	for _, c := range []struct {
		root int
		want int64
		ok   bool
	}{
		{10, 932 << 20, true},
		{11, 930 << 20, true},
		{12, 30 << 20, true},
		{30, 2 << 20, true},
		{50, 7 << 20, true},
		{40, 0, false},
		{99, 0, false},
	} {
		if got, ok := sumTree(rows, c.root); got != c.want || ok != c.ok {
			t.Errorf("%d: %d MiB (%v), want %d MiB (%v)", c.root, got>>20, ok, c.want>>20, c.ok)
		}
	}
}

func TestParseResidents(t *testing.T) {
	got := parseResidents("    1     0  12345\n  501     1   2048\nnope\n 7 1\n 8 1 x\n 9 1 -4\n\n")
	want := []resident{{1, 0, 12345 << 10}, {501, 1, 2048 << 10}}
	if !slices.Equal(got, want) {
		t.Fatalf("%+v", got)
	}
}

// /proc/<pid>/stat's command can hold spaces and parentheses; a process
// gone between the listing and the read is left out.
func TestProcResidents(t *testing.T) {
	root := t.TempDir()
	write := func(name, stat string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if stat != "" {
			if err := os.WriteFile(filepath.Join(root, name, "stat"), []byte(stat), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	// the real line of a sleep, rss (field 24) 132 pages
	write("4242", "4242 (sleep) S 4100 4242 4100 34816 4242 4194304 113 0 0 0 0 0 0 0 20 0 1 0 1234567 8388608 132 18446744073709551615 1 1 0 0 0 0 0 0 0 0 0 0 17 3 0 0 0 0 0\n")
	write("4243", "4243 (a) b (c)) R 4242 4242 4100 34816 4242 4194304 113 0 0 0 0 0 0 0 20 0 1 0 1234567 8388608 25600 18446744073709551615 1 1 0 0 0 0 0 0 0 0 0 0 17 3 0 0 0 0 0\n")
	write("4244", "") // gone
	write("4245", "4245 (short) S 1 2 3\n")
	write("self", "1 (x) S 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 99 0\n")
	got, err := procResidents(root, 4096)
	if err != nil {
		t.Fatal(err)
	}
	want := []resident{{4242, 4100, 132 * 4096}, {4243, 4242, 100 << 20}}
	if !slices.Equal(got, want) {
		t.Fatalf("%+v", got)
	}
	if n, ok := sumTree(got, 4242); !ok || n != 132*4096+100<<20 {
		t.Fatalf("%d (%v)", n, ok)
	}
	if _, err := procResidents(filepath.Join(root, "none"), 4096); err == nil {
		t.Fatal("a missing /proc was read")
	}
}

// A listing that never comes back (ps -A in the kernel past its kill, on a
// Mac with a stale NFS mount: mayne_wong on X) doesn't hold the reader:
// the tree's memory is unknown in rssLongest at most, and a reading after
// it, with that one still stuck, is unknown at once.
func TestTreeRSSHungListingHoldsNoCaller(t *testing.T) {
	hang := make(chan struct{})
	old := residents
	residents = func(int) ([]resident, error) {
		<-hang
		return nil, errors.New("never")
	}
	t.Cleanup(func() {
		close(hang)
		residents = old
	})
	cmd := exec.Command("sleep", "30")
	tree, err := StartTree(cmd)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		tree.Kill()
		_ = tree.Wait()
	})
	for i := range 2 {
		done := make(chan bool, 1)
		go func() {
			_, ok := tree.RSS()
			done <- ok
		}()
		select {
		case ok := <-done:
			if ok {
				t.Fatalf("reading %d: a listing that never came gave a reading", i)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("reading %d hasn't returned in 20s", i)
		}
	}
}
