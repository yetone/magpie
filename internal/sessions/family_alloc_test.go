package sessions

import (
	"fmt"
	"runtime"
	"testing"
)

// madeFiles puts n files with a state each in the cache, as of made, and
// takes them out again when the test ends.
func madeFiles(t *testing.T, n int, made func(i int) (file, *state)) []file {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	if cache == nil {
		cache = map[string]*state{}
	}
	fs := make([]file, n)
	for i := range fs {
		f, st := made(i)
		f.path = fmt.Sprintf("/made/%s/%d.jsonl", t.Name(), i)
		fs[i], cache[f.path] = f, st
	}
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for _, f := range fs {
			delete(cache, f.path)
		}
	})
	return fs
}

// bytesOf is what one run of f allocates.
func bytesOf(f func()) uint64 {
	const runs = 5
	f() // what is made once
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	for range runs {
		f()
	}
	runtime.ReadMemStats(&b)
	return (b.TotalAlloc - a.TotalAlloc) / runs
}

// Which files start alike is asked again whenever a session grows. It wrote
// each file's agent, distro and message as one string, and grew its lists and
// map from nothing: 1.8 MB an ask over a few thousand sessions.
func TestFamiliesJudgedInTheRoomTheyTake(t *testing.T) {
	if raceOn {
		t.Skip("allocations differ under -race")
	}
	const n = 4000
	fs := madeFiles(t, n, func(i int) (file, *state) {
		return file{agent: "claude", key: fmt.Sprint("claude:", i), main: true},
			&state{StateMore: &StateMore{Root: fmt.Sprintf("root-%032d", i), Leaf: "leaf"}}
	})
	mu.Lock()
	defer mu.Unlock()
	got := bytesOf(func() { ccFamilyJudged(fs) })
	if got > n*150 {
		t.Errorf("%d bytes for %d files, %d each; want 150 at most", got, n, got/n)
	}
	t.Log(got/n, "bytes a file")
}

// One message's id in two agents' files, or in two distros' ones, joins
// nothing: only one place's files are copies of one another.
func TestFamiliesAreOfOnePlace(t *testing.T) {
	places := []file{{agent: "claude"}, {agent: "qoder"}, {agent: "claude", more: &fileMore{wsl: "Ubuntu"}}, {agent: "claude", more: &fileMore{wsl: "Debian"}}}
	fs := madeFiles(t, 2*len(places), func(i int) (file, *state) {
		f := places[i%len(places)]
		f.key, f.main = fmt.Sprint(f.agent, ":", i), true
		st := &state{StateMore: &StateMore{Root: "one-root", Leaf: "leaf"}}
		if i >= len(places) {
			st.Root, st.Compacts = fmt.Sprint("own-", i), []string{"other", "one-root"}
		}
		return f, st
	})
	mu.Lock()
	defer mu.Unlock()
	groups, _ := ccStartAlike(fs)
	if len(groups) != len(places) {
		t.Fatalf("%d groups, want one for each of %d places", len(groups), len(places))
	}
	for _, g := range groups {
		if len(g) != 2 || g[0].f.agent != g[1].f.agent || g[0].f.m().wsl != g[1].f.m().wsl {
			t.Errorf("a group of %d files, of more than one place", len(g))
		}
	}
}

// The message uuids read of a file stay while it starts like another, and go
// once it doesn't; another caller's files are left as they are.
func TestFamilyUUIDsGoWithTheFamily(t *testing.T) {
	fs := madeFiles(t, 4, func(i int) (file, *state) {
		root := fmt.Sprint("alone-", i)
		if i < 2 {
			root = "the-same"
		}
		return file{agent: "claude", key: fmt.Sprint("claude:", i), main: true},
			&state{StateMore: &StateMore{Root: root, Leaf: root}}
	})
	mu.Lock()
	defer mu.Unlock()
	defer ccFamiliesForget()
	for _, f := range fs {
		ccUUIDMemo[f.path] = &ccUUIDs{set: uuidSet{}, mod: f.mod.UnixNano()}
	}
	ccFamilyJudged(fs[:3])
	for i, kept := range []bool{true, true, false, true} {
		if _, ok := ccUUIDMemo[fs[i].path]; ok != kept {
			t.Errorf("file %d: its uuids kept %v, want %v", i, ok, kept)
		}
	}
}

// A session's subagents are listed at every poll: a list made once, not
// grown to its size over and over, and none for a session without any.
func TestSubagentsListedInTheRoomTheyTake(t *testing.T) {
	const n = 600
	fs := madeFiles(t, n, func(i int) (file, *state) {
		return file{agent: "opencode", main: i == 0}, &state{}
	})
	mu.Lock()
	defer mu.Unlock()
	s := Session{Agent: "opencode"}
	if got := subagentsOf(s, fs[:1]); got != nil {
		t.Errorf("a session of one file has the subagents %v", got)
	}
	if got := subagentsOf(s, fs); len(got) != n-1 || cap(got) > n {
		t.Errorf("%d subagents in room for %d, want %d in as much", len(got), cap(got), n-1)
	}
}
