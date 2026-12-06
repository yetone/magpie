package sessions

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// spentBy is what one agent's calls since the start come to, as Usage reads
// them: how many, and their tokens.
type spentOf struct{ calls, tokens int }

func spentBy(agent string) spentOf {
	var s spentOf
	for _, c := range Calls(time.Time{}) {
		if c.Agent == agent {
			s.calls++
			s.tokens += c.Input + c.Output + c.CacheRead + c.CacheWrite + c.Reasoning
		}
	}
	return s
}

// agySetup is manageSetup with agy's two conversations (testdata/agy) in
// its folder, a day old.
func agySetup(t *testing.T) string {
	claude, _ := manageSetup(t)
	dir := filepath.Join(filepath.Dir(claude), "home", ".gemini", "antigravity-cli")
	copyTree(t, "testdata/agy", dir)
	ageTree(dir)
	Reset()
	return dir
}

const agyKeptID = "8ac63d53-9162-4a29-af29-bda3428931ae"

// keptFilesOf are the month files of agent's kept calls.
func keptFilesOf(t *testing.T, agent string) []string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(keptCallsDir(), agent, "*.json"))
	return m
}

// naibo303 on Discord: deleting agy sessions on the Sessions page took what
// they spent out of Usage. A session's calls are counted from its files,
// so Delete keeps their numbers first, and Delete forever keeps them too.
func TestDeleteKeepsWhatCallsSpent(t *testing.T) {
	for _, tc := range []struct{ agent, id string }{
		{"agy", agyKeptID},
		{"claude", mgCC},
		{"codex", mgCX},
	} {
		t.Run(tc.agent, func(t *testing.T) {
			agySetup(t)
			before := spentBy(tc.agent)
			if before.calls == 0 {
				t.Fatal("no calls to begin with")
			}
			tr, err := Delete(tc.agent, tc.id)
			if err != nil {
				t.Fatal(err)
			}
			if got := spentBy(tc.agent); got != before {
				t.Fatalf("after Delete: %+v, want %+v", got, before)
			}
			if len(tr.KeptCalls) == 0 || len(keptFilesOf(t, tc.agent)) == 0 {
				t.Fatalf("nothing kept: %+v", tr.KeptCalls)
			}
			if err := Purge(tr.Key); err != nil {
				t.Fatal(err)
			}
			Reset()
			if got := spentBy(tc.agent); got != before {
				t.Fatalf("after Delete forever: %+v, want %+v", got, before)
			}
		})
	}
}

// A kept call holds numbers and ids, never text, a folder or a path.
func TestKeptCallsHoldNoText(t *testing.T) {
	agySetup(t)
	var cwds []string
	for _, c := range Calls(time.Time{}) {
		if c.Agent == "claude" && c.Session == mgCC {
			if c.Cwd != "" {
				cwds = append(cwds, c.Cwd)
			}
		}
	}
	if _, err := Delete("claude", mgCC); err != nil {
		t.Fatal(err)
	}
	files := keptFilesOf(t, "claude")
	if len(files) == 0 {
		t.Fatal("nothing kept")
	}
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string][]map[string]any
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
		for _, c := range doc["calls"] {
			for _, k := range []string{"cwd", "file", "error_text", "ErrorText", "Cwd", "File"} {
				if v, ok := c[k]; ok && v != "" {
					t.Fatalf("%s kept as %v", k, v)
				}
			}
		}
		for _, w := range append(cwds, "projects", ".jsonl") {
			if bytes.Contains(b, []byte(w)) {
				t.Fatalf("%q kept in %s", w, b)
			}
		}
		// Windows only reports the read-only bit, so it can't check Unix mode bits.
		if fi, err := os.Stat(p); err != nil {
			t.Fatal(err)
		} else if runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
			t.Fatalf("kept file mode %v", fi.Mode())
		}
	}
}

// Restore puts the files back and takes their kept calls out, so nothing
// counts twice, and a second delete keeps them again.
func TestRestoreDropsKeptCalls(t *testing.T) {
	for _, tc := range []struct{ agent, id string }{
		{"agy", agyKeptID},
		{"codex", mgCX},
	} {
		t.Run(tc.agent, func(t *testing.T) {
			agySetup(t)
			before := spentBy(tc.agent)
			tr, err := Delete(tc.agent, tc.id)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Restore(tr.Key); err != nil {
				t.Fatal(err)
			}
			if got := spentBy(tc.agent); got != before {
				t.Fatalf("after Restore: %+v, want %+v", got, before)
			}
			Reset()
			if got := spentBy(tc.agent); got != before {
				t.Fatalf("after Restore, read anew: %+v, want %+v", got, before)
			}
			if n := len(keptCallsOf(time.Time{}, tc.agent)); n != 0 {
				t.Fatalf("%d calls still kept", n)
			}
		})
	}
}

// A kept month file that doesn't parse counts nothing, and is never wiped:
// the next delete copies it aside before writing.
func TestKeptCallsFileUnreadable(t *testing.T) {
	agySetup(t)
	before := spentBy("agy")
	if _, err := Delete("agy", agyKeptID); err != nil {
		t.Fatal(err)
	}
	files := keptFilesOf(t, "agy")
	if len(files) != 1 {
		t.Fatalf("kept in %v", files)
	}
	bad := []byte(`{"calls":[{"agent":"agy"`)
	if err := os.WriteFile(files[0], bad, 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	os.Chtimes(files[0], later, later)
	got := spentBy("agy")
	if got.calls >= before.calls || got.calls == 0 {
		t.Fatalf("with the file unreadable: %+v, before %+v", got, before)
	}
	if b, _ := os.ReadFile(files[0]); !bytes.Equal(b, bad) {
		t.Fatal("an unreadable file was written over by a read")
	}
	// the other conversation's delete writes the same month
	const other = "2b0e6c1a-1d3e-4f6a-9a51-0f1c2d3e4f5a"
	if _, err := Delete("agy", other); err != nil {
		t.Fatal(err)
	}
	aside, _ := filepath.Glob(files[0] + ".bad-*")
	if len(aside) != 1 {
		t.Fatalf("copied aside: %v", aside)
	}
	if b, _ := os.ReadFile(aside[0]); !bytes.Equal(b, bad) {
		t.Fatalf("aside holds %s", b)
	}
	if after := spentBy("agy"); after.calls == 0 {
		t.Fatal("the second delete's calls weren't kept")
	}
}

// A month file whose last write was cut short reads as its last good
// generation: what it held before that write.
func TestKeptCallsLastGood(t *testing.T) {
	agySetup(t)
	first := 0
	for _, c := range Calls(time.Time{}) {
		if c.Agent == "agy" && c.Session == agyKeptID {
			first++
		}
	}
	if first == 0 {
		t.Fatal("no calls of the session")
	}
	if _, err := Delete("agy", agyKeptID); err != nil {
		t.Fatal(err)
	}
	// the other conversation of the same month: its write keeps the first
	// as the .bak
	if _, err := Delete("agy", "2b0e6c1a-1d3e-4f6a-9a51-0f1c2d3e4f5a"); err != nil {
		t.Fatal(err)
	}
	files := keptFilesOf(t, "agy")
	if len(files) != 1 {
		t.Fatalf("kept in %v", files)
	}
	if _, err := os.Stat(files[0] + ".bak"); err != nil {
		t.Fatal("no last good generation")
	}
	os.WriteFile(files[0], make([]byte, 64), 0o600) // a write cut short
	later := time.Now().Add(time.Minute)
	os.Chtimes(files[0], later, later)
	kept := 0
	for _, c := range Calls(time.Time{}) {
		if c.Agent == "agy" && c.Session != "5c1f0e2d-7a8b-4c9d-8e0f-1a2b3c4d5e6f" {
			kept++
		}
	}
	if kept != first {
		t.Fatalf("%d calls kept, want the first delete's %d", kept, first)
	}
}

// The Requests page and the heatmap read sources one by one: a kept month
// file is one, and reads as the calls kept.
func TestKeptCallsAreASource(t *testing.T) {
	agySetup(t)
	var before []Call
	for _, c := range Calls(time.Time{}) {
		if c.Agent == "claude" && c.Session == mgCC {
			before = append(before, c)
		}
	}
	if _, err := Delete("claude", mgCC); err != nil {
		t.Fatal(err)
	}
	var got []Call
	n := 0
	for _, s := range CallSources() {
		if !strings.HasPrefix(s.Key, "kept:") {
			continue
		}
		n++
		if s.Agent != "claude" || s.Size == 0 || s.Modified.IsZero() {
			t.Fatalf("source %+v", s)
		}
		got = append(got, ReadCallSource(s)...)
	}
	if n == 0 || len(got) != len(before) {
		t.Fatalf("%d sources, %d calls, want %d", n, len(got), len(before))
	}
	msgs := func(cs []Call) []string {
		var out []string
		for _, c := range cs {
			out = append(out, c.Msg)
		}
		slices.Sort(out)
		return out
	}
	if !slices.Equal(msgs(got), msgs(before)) {
		t.Fatalf("kept %v, want %v", msgs(got), msgs(before))
	}
}

// Two calls alike (no message or response id, the same session, time,
// model and tokens) are two calls, and keeping them again keeps no more.
func TestKeptCallsAlikeBothCount(t *testing.T) {
	manageSetup(t)
	at := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	c := Call{Time: at, Agent: "codex", Session: "s", Model: "m", Tokens: Tokens{Input: 10, Output: 1}}
	for range 2 {
		if _, err := keepCallNumbers([]Call{c, c}, ""); err != nil {
			t.Fatal(err)
		}
		if n := len(keptCallsOf(time.Time{}, "codex")); n != 2 {
			t.Fatalf("%d kept, want 2", n)
		}
	}
}
