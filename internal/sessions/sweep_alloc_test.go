package sessions

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// sweepFiles makes n session files' shards in the call cache's folder.
func sweepFiles(tb testing.TB, n int) []file {
	tb.Helper()
	files := make([]file, n)
	if err := os.MkdirAll(callCacheDir(), 0o700); err != nil {
		tb.Fatal(err)
	}
	for i := range files {
		files[i] = file{path: filepath.Join("/home/u/.claude/projects/-home-u-work-project", fmt.Sprintf("%08d-0000-4000-8000-000000000000.jsonl", i)), agent: "claude"}
		if err := os.WriteFile(callCachePath(files[i].path), nil, 0o600); err != nil {
			tb.Fatal(err)
		}
	}
	return files
}

func sweepNow(files []file) {
	callsMu.Lock()
	callSwept = time.Time{}
	callsMu.Unlock()
	pruneCalls(files)
}

// The sweep takes what no session file names, once it is surely left, and
// nothing else in the folder.
func TestSweepTakesOnlyTheUnlisted(t *testing.T) {
	setupCalls(t)
	files := sweepFiles(t, 3)
	root := callCacheDir()
	put := func(name string, age time.Duration) {
		p := filepath.Join(root, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	listed, gone := hashHead(files[0].path), hashHead("/gone.jsonl")
	stay := []string{listed + ".rev", "calls-1.tmp", "other.tmp", "notes.txt", "noext"}
	for _, name := range stay {
		put(name, 0)
	}
	os.Chtimes(filepath.Join(root, "other.tmp"), time.Unix(1, 0), time.Unix(1, 0))
	for _, dir := range []string{"folder.gob", "calls-folder.tmp"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
		stay = append(stay, dir)
	}
	for _, f := range files {
		stay = append(stay, hashHead(f.path)+".gob")
	}
	put(gone+".gob", 0)
	put(gone+".rev", 0)
	put("short.gob", 0)
	put(listed[:32]+".gob", 0) // half a listed name is not it
	put("calls-2.tmp", 2*time.Hour)
	put("gone.pack", 2*time.Minute)

	sweepNow(files)
	var left []string
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		left = append(left, e.Name())
	}
	slices.Sort(stay)
	if !slices.Equal(left, stay) {
		t.Fatalf("after the sweep:\n%s\nwant:\n%s", strings.Join(left, "\n"), strings.Join(stay, "\n"))
	}
}

// Nearly every shard is listed: a sweep makes a name for each as it reads
// the folder, once, and nothing for a session file.
func TestSweepAllocations(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates too")
	}
	setupCalls(t)
	const n = 2000
	files := sweepFiles(t, n)
	sweepNow(files) // the cache's own maps are made
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	sweepNow(files)
	runtime.ReadMemStats(&after)
	// one a shard on macOS, 10 before
	if per := float64(after.Mallocs-before.Mallocs) / n; per > 4 {
		t.Fatalf("a sweep allocated %.1f times a shard, want at most 4", per)
	}
}

func TestHashHead(t *testing.T) {
	for _, s := range []string{"", "a", strings.Repeat("/long/path", 40)} {
		if got, want := hashHead(s), fmt.Sprintf("%x", sha256.Sum256([]byte(s))); got != want {
			t.Fatalf("hashHead(%q) = %s, want %s", s, got, want)
		}
	}
}

// Each session listed asks for its keys and for Orca's name of it: the
// paths they read are made once, and the keys' list once a session.
func TestListedNamesAllocations(t *testing.T) {
	setupCalls(t)
	s := Session{Agent: "claude", ID: "s", Subs: []string{"1", "2", "3", "4"}, Copies: []string{"5"}}
	want := []string{"claude|s", "claude|5", "claude|1", "claude|2", "claude|3", "claude|4"}
	if got := GatewayKeys(s); !slices.Equal(got, want) {
		t.Fatalf("keys %q, want %q", got, want)
	}
	z := Session{Agent: "zcode", ID: "sess_1", Subs: []string{"sess_subagent_agent_2", "3"}}
	want = []string{"zcode|sess_1", "zcode|sess_subagent_agent_2", "zcode|" + zcodeBareID("sess_subagent_agent_2"), "zcode|3", "zcode|1"}
	if got := GatewayKeys(z); !slices.Equal(got, want) {
		t.Fatalf("keys %q, want %q", got, want)
	}
	// what a list looks keys up by is the same keys, until it has one
	for _, s := range []Session{s, z, {Agent: "raft", ID: "r", App: "orca", Copies: []string{"c"}}} {
		want := GatewayKeys(s)
		for most := range len(want) + 1 {
			var got []string
			EachGatewayKey(&s, func(agent, id string) bool {
				got = append(got, agent+"|"+id)
				return len(got) != most
			})
			if most == 0 {
				most = len(want)
			}
			if !slices.Equal(got, want[:most]) {
				t.Fatalf("stopped after %d: keys %q of %q", most, got, want)
			}
		}
	}
	if raceOn {
		return
	}
	// a string a key, and their list
	if n := testenv.AllocsPerRun(200, func() { GatewayKeys(s) }); n > 7 {
		t.Errorf("6 keys took %v allocations, want at most 7", n)
	}
	keys := 0
	if n := testenv.AllocsPerRun(200, func() {
		EachGatewayKey(&s, func(agent, id string) bool { keys += len(agent) + len(id); return true })
	}); n > 0 {
		t.Errorf("6 keys read took %v allocations, want none", n)
	}
	if runtime.GOOS == "windows" {
		return // the environment is read into strings of its own
	}
	if n := testenv.AllocsPerRun(200, func() { callCacheDir() }); n > 0 {
		t.Errorf("the call cache's folder took %v allocations, want none", n)
	}
	if n := testenv.AllocsPerRun(200, func() { OrcaTitleDBPath() }); n > 0 {
		t.Errorf("Orca's store took %v allocations to name, want none", n)
	}
}
