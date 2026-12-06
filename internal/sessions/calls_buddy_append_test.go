package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Each Buddy app appends reply updates to its JSONL file. Reading an append
// must not parse the earlier replies again, and a later line of the last
// reply replaces that call even after the continuation was read from disk
func TestBuddyCallsAppendAndResume(t *testing.T) {
	for _, agent := range []string{"workbuddy", "workbuddy-ai", "codebuddy"} {
		t.Run(agent, func(t *testing.T) {
			setup(t)
			path := filepath.Join(t.TempDir(), "44444444-aaaa-4bbb-8ccc-000000000009.jsonl")
			line := func(id string, input int) string {
				return fmt.Sprintf(`{"id":"a9","timestamp":1790503210000,"type":"message","role":"assistant","providerData":{"messageId":%q,"model":"hy3","requestModelId":"hy3","usage":{"inputTokens":%d,"outputTokens":0}},"sessionId":"44444444-aaaa-4bbb-8ccc-000000000009","cwd":"/work/grow"}`, id, input)
			}
			write := func(text string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			initial := line("a", 100) + "\n" + line("b", 200) + "\n"
			write(initial)
			var mu sync.Mutex
			var starts []int64
			scanHook = func(p string, off int64) {
				if p == path {
					mu.Lock()
					starts = append(starts, off)
					mu.Unlock()
				}
			}
			t.Cleanup(func() { scanHook = nil })
			read := func() *callFile {
				t.Helper()
				f := file{agent: agent, path: path, key: agent + ":44444444-aaaa-4bbb-8ccc-000000000009", main: true}
				if !stat(&f) {
					t.Fatal("session not listed")
				}
				mu.Lock()
				starts = nil
				mu.Unlock()
				return readCalls(f)
			}
			check := func(st *callFile, want ...int) {
				t.Helper()
				var got []int
				for _, c := range st.Calls {
					if c.Agent != agent || c.Session != "44444444-aaaa-4bbb-8ccc-000000000009" || c.Model != "hy3" {
						t.Fatalf("lost call identity: %+v", c)
					}
					got = append(got, c.Input)
				}
				if !slices.Equal(got, want) {
					t.Fatalf("call inputs %v, want %v", got, want)
				}
			}
			from := func(want int64) {
				t.Helper()
				mu.Lock()
				got := slices.Clone(starts)
				mu.Unlock()
				if !slices.Equal(got, []int64{want}) {
					t.Fatalf("session scans %v, want only the append from byte %d", got, want)
				}
			}
			before := read()
			check(before, 100, 200)
			end := int64(len(initial))
			appendText(t, path, line("b", 300)+"\n")
			check(read(), 100, 300)
			from(end)
			check(before, 100, 200) // the already published read is immutable
			end += int64(len(line("b", 300)) + 1)

			resetCalls()
			appendText(t, path, line("b", 400)+"\n")
			check(read(), 100, 400)
			from(end)
			resetCalls()
			check(read(), 100, 400) // the replacement is in the shard, too
			end += int64(len(line("b", 400)) + 1)

			// A zero-token usage line still ends the previous reply's run
			text := line("zero", 0) + "\n" + line("b", 500) + "\n"
			appendText(t, path, text)
			check(read(), 100, 400, 500)
			from(end)
			end += int64(len(text))

			partial := line("next", 600)
			appendText(t, path, partial[:70])
			check(read(), 100, 400, 500)
			from(end)
			appendText(t, path, partial[70:]+"\n")
			check(read(), 100, 400, 500, 600)
			from(end)

			write(line("short", 700) + "\n")
			check(read(), 700)
			from(0)
			write(line("overwritten", 800) + "\n" + line("longer", 900) + "\n")
			check(read(), 800, 900)
			from(0)
		})
	}
}

func TestBuddyCallsWaitForWholeLine(t *testing.T) {
	setup(t)
	path := filepath.Join(t.TempDir(), "44444444-aaaa-4bbb-8ccc-000000000009.jsonl")
	line := `{"timestamp":1790503210000,"type":"message","role":"assistant","providerData":{"messageId":"pending","model":"hy3","usage":{"inputTokens":100,"outputTokens":2}}}`
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	f := file{agent: "workbuddy", path: path, key: "workbuddy:44444444-aaaa-4bbb-8ccc-000000000009", main: true}
	if !stat(&f) {
		t.Fatal("session not listed")
	}
	if got := readCalls(f).Calls; len(got) != 0 {
		t.Fatalf("counted a reply before its line was complete: %+v", got)
	}
	appendText(t, path, "\n")
	if !stat(&f) {
		t.Fatal("session not listed after newline")
	}
	if got := readCalls(f).Calls; len(got) != 1 || got[0].Input != 100 || got[0].Output != 2 {
		t.Fatalf("completed reply: %+v", got)
	}
}

// The old whole-file reader rechecked older replies against models.json on
// each append. Keep that behavior when a model changes gateway ownership,
// also when models.json is rewritten at the same size within one tick of
// the file system's clock, so its size and mtime are as they were (#8273:
// red on Linux, whose ext4 stamps writes from a coarse clock); with the
// shard read from disk too, as after a restart. Both writes are given one
// mtime by hand, so every system sees the same stat, and a later one than
// now: a file just written is read again and its bytes compared
// (filememo), and an mtime still to come stays "just written" however slow
// the machine is.
func TestBuddyCallsRecheckGatewayOnAppend(t *testing.T) {
	for _, agent := range []string{"workbuddy", "workbuddy-ai", "codebuddy"} {
		for _, restart := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/restart=%v", agent, restart), func(t *testing.T) {
				setup(t)
				dir := buddyDir(agent)
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				models := filepath.Join(dir, "models.json")
				pin := time.Now().Add(time.Hour)
				if err := os.WriteFile(models, []byte(`[{"id":"relay/hy3","vendor":"magpie"}]`), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(models, pin, pin); err != nil {
					t.Fatal(err)
				}
				before, err := os.Stat(models)
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(t.TempDir(), "44444444-aaaa-4bbb-8ccc-000000000009.jsonl")
				line := `{"timestamp":1790503210000,"type":"message","role":"assistant","providerData":{"messageId":"a","model":"hy3","requestModelId":"custom-local:relay/hy3","usage":{"inputTokens":100,"outputTokens":2}}}` + "\n"
				if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
					t.Fatal(err)
				}
				read := func() []Call {
					t.Helper()
					f := file{agent: agent, path: path, key: agent + ":44444444-aaaa-4bbb-8ccc-000000000009", main: true}
					if !stat(&f) {
						t.Fatal("session not listed")
					}
					return readCalls(f).Calls
				}
				if got := read(); len(got) != 0 {
					t.Fatalf("gateway call counted locally: %+v", got)
				}
				if err := os.WriteFile(models, []byte(`[{"id":"relay/hy3","vendor":"openai"}]`), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(models, pin, pin); err != nil {
					t.Fatal(err)
				}
				if after, err := os.Stat(models); err != nil || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
					t.Fatalf("models.json's stat changed: %v, %v", after, err)
				}
				if restart {
					resetCalls()
				}
				appendText(t, path, "{}\n")
				if got := read(); len(got) != 1 || got[0].Input != 100 {
					t.Fatalf("the model's direct call stayed excluded after configuration changed: %+v", got)
				}
			})
		}
	}
}

// A models.json rewritten once a read has begun, at the same size and
// within the same tick: the read goes by one reading of it, and the stamp
// it keeps is never newer than that reading, so the next append reads the
// session again from the start with the new one.
func TestBuddyCallsModelsChangedMidRead(t *testing.T) {
	setup(t)
	dir := buddyDir("workbuddy")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	models := filepath.Join(dir, "models.json")
	// one mtime, still to come, as in TestBuddyCallsRecheckGatewayOnAppend
	pin := time.Now().Add(time.Hour)
	if err := os.WriteFile(models, []byte(`[{"id":"relay/hy3","vendor":"magpie"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(models, pin, pin); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "44444444-aaaa-4bbb-8ccc-000000000009.jsonl")
	line := func(id string, input int) string {
		return fmt.Sprintf(`{"timestamp":1790503210000,"type":"message","role":"assistant","providerData":{"messageId":%q,"model":"hy3","requestModelId":"custom-local:relay/hy3","usage":{"inputTokens":%d,"outputTokens":2}}}`, id, input) + "\n"
	}
	if err := os.WriteFile(path, []byte(line("a", 100)+line("b", 200)), 0o600); err != nil {
		t.Fatal(err)
	}
	f := file{agent: "workbuddy", path: path, key: "workbuddy:44444444-aaaa-4bbb-8ccc-000000000009", main: true}
	if !stat(&f) {
		t.Fatal("session not listed")
	}
	scanHook = func(p string, off int64) {
		if p == path {
			os.WriteFile(models, []byte(`[{"id":"relay/hy3","vendor":"openai"}]`), 0o600)
			os.Chtimes(models, pin, pin)
		}
	}
	t.Cleanup(func() { scanHook = nil })
	readCalls(f)
	scanHook = nil
	appendText(t, path, "{}\n")
	if !stat(&f) {
		t.Fatal("session not listed")
	}
	var got []int
	for _, c := range readCalls(f).Calls {
		got = append(got, c.Input)
	}
	if !slices.Equal(got, []int{100, 200}) {
		t.Fatalf("after models.json changed mid-read: %v, want both calls read again as the agent's own", got)
	}
}

// models.json is looked at a few times a read of a session, not once a
// line: just after it was written each look reads it whole (filememo).
func TestBuddyCallsReadModelsOncePerRead(t *testing.T) {
	setup(t)
	dir := buddyDir("workbuddy")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	models := filepath.Join(dir, "models.json")
	if err := os.WriteFile(models, []byte(`[{"id":"relay/hy3","vendor":"openai"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "44444444-aaaa-4bbb-8ccc-000000000009.jsonl")
	lines := func(from, n int) string {
		var b []byte
		for i := from; i < from+n; i++ {
			b = fmt.Appendf(b, `{"timestamp":1790503210000,"type":"message","role":"assistant","providerData":{"messageId":"m%d","model":"hy3","requestModelId":"custom-local:relay/hy3","usage":{"inputTokens":%d,"outputTokens":2}}}`+"\n", i, 100+i)
		}
		return string(b)
	}
	if err := os.WriteFile(path, []byte(lines(0, 100)), 0o600); err != nil {
		t.Fatal(err)
	}
	var reads atomic.Int32
	buddyModelsHook = func(d string) {
		if d == dir {
			reads.Add(1)
		}
	}
	t.Cleanup(func() { buddyModelsHook = nil })
	read := func(want int) {
		t.Helper()
		reads.Store(0)
		f := file{agent: "workbuddy", path: path, key: "workbuddy:44444444-aaaa-4bbb-8ccc-000000000009", main: true}
		if !stat(&f) {
			t.Fatal("session not listed")
		}
		if got := len(readCalls(f).Calls); got != want {
			t.Fatalf("%d calls, want %d", got, want)
		}
		if n := reads.Load(); n > 2 {
			t.Fatalf("models.json looked at %d times for one read of the session", n)
		}
	}
	read(100)
	appendText(t, path, lines(100, 100))
	read(200)
}

// A shard the whole-file reader saved before has no carry and no offset.
// It is still used while the file is unchanged, and an append reads the
// file again from the start, once, without counting a call twice: no parser
// version is raised for it, so no other agent's calls are read again.
func TestBuddyCallsOldWholeShardReadAgainOnce(t *testing.T) {
	for _, agent := range []string{"workbuddy", "workbuddy-ai", "codebuddy"} {
		t.Run(agent, func(t *testing.T) {
			setup(t)
			path := filepath.Join(t.TempDir(), "44444444-aaaa-4bbb-8ccc-000000000009.jsonl")
			line := func(id string, input int) string {
				return fmt.Sprintf(`{"timestamp":1790503210000,"type":"message","role":"assistant","providerData":{"messageId":%q,"model":"hy3","usage":{"inputTokens":%d,"outputTokens":2}}}`, id, input) + "\n"
			}
			if err := os.WriteFile(path, []byte(line("a", 100)), 0o600); err != nil {
				t.Fatal(err)
			}
			f := file{agent: agent, path: path, key: agent + ":44444444-aaaa-4bbb-8ccc-000000000009", main: true}
			if !stat(&f) {
				t.Fatal("session not listed")
			}
			st := readCalls(f)
			// what the whole-file reader saved: its calls, the file's size
			// and time, and nothing to read on from
			old := &callFile{Agent: st.Agent, Path: st.Path, Session: st.Session, Calls: slices.Clone(st.Calls), Size: st.Size, Mod: st.Mod}
			writeCalls(old, 0, false)
			resetCalls()
			if current := callParseVersions[agent]; current != 0 {
				t.Fatalf("callParseVersions[%q] = %d: raising it re-keys usage's caches for every user", agent, current)
			}
			var mu sync.Mutex
			var scans []int64
			scanHook = func(p string, off int64) {
				if p == path {
					mu.Lock()
					scans = append(scans, off)
					mu.Unlock()
				}
			}
			t.Cleanup(func() { scanHook = nil })
			if got := readCalls(f).Calls; len(got) != 1 || got[0].Input != 100 {
				t.Fatalf("old shard, file unchanged: %+v", got)
			}
			fh, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			fh.WriteString(line("a", 150) + line("b", 200))
			fh.Close()
			if !stat(&f) {
				t.Fatal("session not listed")
			}
			resetCalls()
			mu.Lock()
			scans = nil
			mu.Unlock()
			got := readCalls(f).Calls
			if len(got) != 2 || got[0].Input != 150 || got[1].Input != 200 {
				t.Fatalf("old shard, file appended: %+v, want a's last line (150) and b (200)", got)
			}
			mu.Lock()
			seen := slices.Clone(scans)
			mu.Unlock()
			if !slices.Equal(seen, []int64{0}) {
				t.Fatalf("old shard read on from %v, want once from the start", seen)
			}
		})
	}
}
