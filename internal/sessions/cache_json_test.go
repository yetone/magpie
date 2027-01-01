package sessions

import (
	"bytes"
	"encoding/binary"
	"encoding/gob"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"
	"unsafe"

	"github.com/yetone/magpie/internal/testenv"
)

// oldContribution is a contribution as json.Marshal wrote it until
// 2026-12-23, its tools and blocks maps by id.
type oldContribution struct {
	Request  string                     `json:"request,omitempty"`
	Usage    *claudeUsageVersion        `json:"usage,omitempty"`
	Updated  time.Time                  `json:"updated"`
	Previous []claudeUsageVersion       `json:"previous,omitempty"`
	ReplyDay string                     `json:"reply_day,omitempty"`
	Replied  bool                       `json:"replied,omitempty"`
	Tools    map[string]claudeToolUsage `json:"tools,omitempty"`
	Call     int                        `json:"call"`
	Began    time.Time                  `json:"began"`
	Blocks   map[string]bool            `json:"blocks,omitempty"`
}

type oldWindowEntry struct {
	Key string           `json:"key"`
	M   *oldContribution `json:"m"`
}

func oldWindow(r *claudeUsageState) []oldWindowEntry {
	var out []oldWindowEntry
	for m := r.oldest; m != nil; m = m.newer {
		o := &oldContribution{m.Request, m.Usage, m.Updated, m.Previous, m.ReplyDay, m.Replied, nil, m.Call, m.Began, nil}
		for _, t := range m.Tools {
			if o.Tools == nil {
				o.Tools = map[string]claudeToolUsage{}
			}
			o.Tools[t.ID] = t.Use
		}
		for _, id := range m.Blocks {
			if o.Blocks == nil {
				o.Blocks = map[string]bool{}
			}
			o.Blocks[id] = true
		}
		out = append(out, oldWindowEntry{m.key, o})
	}
	return out
}

// oddStrings are those json.Marshal escapes or replaces, and some it
// writes as they are.
var oddStrings = []string{"", "a", "é 你好", `a "quote" \ back`, "<b>&", "line\nbreak\x00\x1f\x7f", "\u2028\u2029", "bad \xff utf-8", `\`, `"`, "tail\\"}

// everyWindow has every field of a contribution set and left out, several
// requests of one message, ids out of order and strings with escapes.
func everyWindow() *claudeUsageState {
	at := time.Date(2026, 12, 23, 1, 2, 3, 456789, time.UTC)
	east := time.Date(2026, 12, 23, 9, 0, 0, 0, time.FixedZone("", 8*3600))
	use := claudeUsageVersion{At: at, Model: "claude-opus-5-6", Tokens: Tokens{Input: 1, Output: -2, CacheRead: 1 << 40, CacheWrite: 4}}
	hour := use
	hour.At, hour.CacheWrite1h = east, 5
	r := &claudeUsageState{Messages: map[string]*claudeContribution{}}
	r.put("message:1", &claudeContribution{Request: "r1", Usage: &use, Updated: at, Call: 3, Began: east})
	r.put("message:1", &claudeContribution{Request: "r2", Usage: &hour, Updated: east, Previous: []claudeUsageVersion{use, hour}, ReplyDay: "2026-12-23", Replied: true,
		Tools: claudeTools{
			{"t2", claudeToolUsage{At: at, Updated: east, Name: "Bash", Previous: []claudeToolVersion{{"Read", ""}, {"Skill", "pdf"}}}},
			{"t1", claudeToolUsage{Name: "Skill", Skill: "docx"}},
		},
		Call: -1, Blocks: claudeBlockIDs{"uuid:b", "uuid:a", "text"}})
	r.put("message:1", &claudeContribution{Call: 0})
	for i, s := range oddStrings {
		r.put("request:"+s, &claudeContribution{Request: s, Usage: &claudeUsageVersion{Model: s}, ReplyDay: s,
			Tools: claudeTools{{s, claudeToolUsage{Name: s, Skill: s, Previous: []claudeToolVersion{{s, s}}}}}, Blocks: claudeBlockIDs{s, "z"}, Call: i})
	}
	return r
}

func everyIdentity() (out []*CodexIdentity) {
	for _, s := range oddStrings {
		out = append(out, &CodexIdentity{ID: s, Role: "main"}, &CodexIdentity{ID: "id-1", Role: s, ParentSession: s, RootSession: "root"})
	}
	return out
}

func everyMore() (out []moreBlob) {
	for _, s := range oddStrings {
		out = append(out, moreBlob{Task: s, TaskRead: true, SubMeta: &ccSubMeta{AgentType: s, Description: s, ParentAgentID: s}},
			moreBlob{SubMeta: &ccSubMeta{Description: s}}, moreBlob{Task: s}, moreBlob{TaskRead: true},
			moreBlob{StateMore: &StateMore{Named: s, Convs: []string{s}}, Task: s})
	}
	return append(out, moreBlob{})
}

// What is written without json.Marshal is what json.Marshal wrote, byte
// for byte: an older magpie reads the index after a downgrade, and no
// index is written again for it.
func TestCacheJSONIsMarshals(t *testing.T) {
	same := func(name string, got []byte, err error, old any) {
		t.Helper()
		want, werr := json.Marshal(old)
		if err != nil || werr != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: %v %v\n got %s\nwant %s", name, err, werr, got, want)
		}
	}
	w := everyWindow()
	b, err := w.appendJSON(nil)
	same("window", b, err, oldWindow(w))
	b, err = (&claudeUsageState{}).appendJSON(nil)
	same("empty window", b, err, oldWindow(&claudeUsageState{}))
	for _, id := range everyIdentity() {
		b, err := id.appendJSON(nil)
		same("identity", b, err, id)
	}
	for _, m := range everyMore() {
		b, err := m.appendJSON(nil)
		same("more", b, err, m)
	}
	// a time json.Marshal refuses fails the save as it did
	far := &claudeUsageState{Messages: map[string]*claudeContribution{}}
	far.put("k", &claudeContribution{Updated: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)})
	if _, err := far.appendJSON(nil); err == nil {
		t.Error("a year past 9999 was written")
	}
}

// readAsUnmarshal reads b both ways and says whether it was read directly.
func readAsUnmarshal[T any](t *testing.T, b []byte, read func(*jsonIn) T) bool {
	t.Helper()
	var want T
	werr := json.Unmarshal(b, &want)
	r := &reader{b: append(binary.AppendUvarint(nil, uint64(len(b))), b...), id: "id-1"}
	got := readJSON(r, read)
	if r.bad != (werr != nil) || werr == nil && !reflect.DeepEqual(got, want) {
		gj, _ := json.Marshal(got)
		wj, _ := json.Marshal(want)
		t.Fatalf("%s\nread (failed: %v) %s\nwant (%v) %s", b, r.bad, gj, werr, wj)
	}
	j := jsonIn{r: &reader{}, b: b}
	read(&j)
	return j.done()
}

// The direct reader reads what is written, each value as json.Unmarshal
// reads it, and says of anything else that it can't: every byte changed,
// left out or put in reads as json.Unmarshal reads it, or fails with it.
func TestCacheJSONReadsAsUnmarshal(t *testing.T) {
	small := &claudeUsageState{Messages: map[string]*claudeContribution{}}
	first := everyWindow().oldest
	second := first.newer
	small.put(first.key, first)
	small.put(second.key, second)
	mutate := func(b []byte, read func([]byte)) {
		for i := range b {
			read(append(bytes.Clone(b[:i]), b[i+1:]...))
			for _, c := range []byte("\"\\{}[],:09-.eEnZ \x00\xff") {
				bad := bytes.Clone(b)
				bad[i] = c
				read(bad)
				read(append(append(bytes.Clone(b[:i]), c), b[i:]...))
			}
		}
	}
	whole, _ := everyWindow().appendJSON(nil)
	if !readAsUnmarshal(t, whole, (*jsonIn).window) {
		t.Error("a window as written was not read directly")
	}
	b, _ := small.appendJSON(nil)
	mutate(b, func(b []byte) { readAsUnmarshal(t, b, (*jsonIn).window) })
	for i, id := range everyIdentity() {
		b, _ := id.appendJSON(nil)
		if direct := readAsUnmarshal(t, b, (*jsonIn).identity); !direct && !bytes.ContainsRune(b, '\\') {
			t.Errorf("%s was not read directly", b)
		}
		if i == 7 {
			mutate(b, func(b []byte) { readAsUnmarshal(t, b, (*jsonIn).identity) })
		}
	}
	for i, m := range everyMore() {
		b, _ := m.appendJSON(nil)
		if direct := readAsUnmarshal(t, b, (*jsonIn).more); direct == (m.StateMore != nil) {
			t.Errorf("%s read directly: %v", b, direct)
		}
		if i == 15 {
			mutate(b, func(b []byte) { readAsUnmarshal(t, b, (*jsonIn).more) })
		}
	}
	for _, s := range []string{`null`, `[]`, `[null]`, `[{"key":"k","m":null}]`, `[{"key":"k","m":{"updated":"2026-12-23T00:00:00Z","call":99999999999999999999,"began":"2026-12-23T00:00:00Z"}}]`,
		`[{"key":"k","m":{"updated":"2026-12-23T00:00:00Z","call":-9223372036854775808,"began":"2026-12-23T00:00:00Z","blocks":{"a":false,"b":true}}}]`} {
		readAsUnmarshal(t, []byte(s), (*jsonIn).window)
	}
}

// inside says whether part's bytes are s's own.
func partOf(s, part string) bool {
	from, at := uintptr(unsafe.Pointer(unsafe.StringData(s))), uintptr(unsafe.Pointer(unsafe.StringData(part)))
	return at >= from && at+uintptr(len(part)) <= from+uintptr(len(s))
}

// idIndex is a kept index of n Codex threads and n of Claude Code's
// subagents, as most of a long history's files are.
func idIndex(t *testing.T, n int) (cacheFile, []byte) {
	t.Helper()
	at := time.Date(2026, 12, 23, 1, 2, 3, 0, time.UTC)
	files := map[string]*state{}
	for i := range n {
		id := fmt.Sprintf("0199%04d-aaaa-bbbb-cccc-%012d", i%7, i)
		files["/codex/rollout-2026-12-23T01-02-03-"+id+".jsonl"] = &state{Agent: "codex", ID: id, Cwd: "/w", Title: "a title of its own " + id, Start: at, Last: at, Model: "gpt-5.5",
			CodexIdentity: &CodexIdentity{ID: id, Role: "subagent", ParentSession: "parent", RootSession: "root"}}
		files["/claude/subagents/agent-"+id+".jsonl"] = &state{Agent: "claude", ID: "agent-" + id, Cwd: "/w", Start: at, Last: at,
			AgentOnly: &AgentOnly{Task: "a task of its own " + id, TaskRead: true, SubMeta: &ccSubMeta{AgentType: "Explore", Description: "look " + id, ParentAgentID: "a1"}}}
	}
	c := cacheFile{Version: cacheVersion, Zone: "z", Parsers: map[string]int{}, Files: files}
	var b bytes.Buffer
	if err := encodeCache(&b, c); err != nil {
		t.Fatal(err)
	}
	return c, b.Bytes()
}

// A state read from the index holds its id, and its Codex identity's, in
// its file's name: each was a string of its own, ~96 bytes a session.
func TestCacheIDsAreTheirFilesNames(t *testing.T) {
	c, b := idIndex(t, 50)
	got, ok := readCacheBinary(b)
	if !ok || !reflect.DeepEqual(got.Files, c.Files) {
		t.Fatal("the index doesn't read back")
	}
	for key, st := range got.Files {
		if !partOf(key, st.ID) {
			t.Fatalf("%s holds its id %s apart", key, st.ID)
		}
		if id := st.CodexIdentity; id != nil && !partOf(key, id.ID) {
			t.Fatalf("%s holds its identity's id %s apart", key, id.ID)
		}
	}
	for _, c := range [][3]string{{"/a/id-1.jsonl", "id-1", "y"}, {"/a/b.jsonl", "id-1", ""}, {"", "x", ""}, {"x", "", ""}, {"abab", "ab", "y"}, {"ab", "abc", ""}} {
		s := sameString(c[0], []byte(c[1]))
		if s != c[1] || (c[2] == "y") != (s != "" && partOf(c[0], s)) {
			t.Errorf("sameString(%q, %q) = %q", c[0], c[1], s)
		}
	}
}

// The index is read and written without reflection. Reading made 26 things
// a file of a long history and writing 2.2, whatever few of them changed.
func TestCacheReadAndSaveMakeLittle(t *testing.T) {
	if raceOn {
		t.Skip("the race detector counts otherwise")
	}
	unraised(t)
	const n = 500
	c, b := idIndex(t, n)
	read := testenv.AllocsPerRun(5, func() {
		if _, ok := readCacheBinary(b); !ok {
			t.Fatal("not read")
		}
	}) / (2 * n)
	save := testenv.AllocsPerRun(5, func() {
		var out bytes.Buffer
		out.Grow(2 * len(b))
		if err := encodeCache(&out, c); err != nil {
			t.Fatal(err)
		}
	}) / (2 * n)
	t.Logf("%.2f made a file read, %.2f a file written", read, save)
	if read > 12 {
		t.Errorf("reading the index made %.1f things a file", read)
	}
	if save > 0.5 {
		t.Errorf("writing the index made %.1f things a file", save)
	}
}

// A live session's window is copied for every appended line read: a few
// lists and its map, not each contribution's own.
func TestClaudeWindowCloneMakesFew(t *testing.T) {
	if raceOn {
		t.Skip("the race detector counts otherwise")
	}
	r := &claudeUsageState{}
	at := time.Date(2026, 12, 23, 1, 2, 3, 0, time.UTC)
	for i := range 200 {
		m := r.message(fmt.Sprint("m", i), fmt.Sprint("r", i))
		m.Usage = &claudeUsageVersion{At: at, Model: "m"}
		m.Tools = append(m.Tools, claudeToolCall{fmt.Sprint("t", i), claudeToolUsage{Name: "Bash"}})
		m.Blocks = append(m.Blocks, fmt.Sprint("uuid:", i))
		r.finish(m)
	}
	var kept *claudeUsageState
	if made := testenv.AllocsPerRun(20, func() { kept = r.clone() }); made > 20 {
		t.Errorf("copying a window of %d messages made %.0f things", len(kept.Messages), made)
	}
}

// A copy of a window is its own: what changes in one, of a message of
// several requests too, is not in the other.
func TestClaudeWindowCloneIsApart(t *testing.T) {
	r := everyWindow()
	was, _ := r.appendJSON(nil)
	c := r.clone()
	if now, _ := c.appendJSON(nil); !bytes.Equal(now, was) {
		t.Fatalf("copied as\n%s\nwant\n%s", now, was)
	}
	seen := map[*claudeContribution]bool{}
	for m := r.oldest; m != nil; m = m.newer {
		seen[m] = true
	}
	n := 0
	for key, first := range c.Messages {
		for m := first; m != nil; m = m.branch {
			if seen[m] || m.key != key {
				t.Fatalf("%q holds the first window's %q", key, m.key)
			}
			n++
		}
	}
	if n != len(seen) {
		t.Fatalf("%d contributions copied of %d", n, len(seen))
	}
	for m := c.oldest; m != nil; m = m.newer {
		if m.Usage != nil {
			m.Usage.Input = 99
		}
		m.Previous = append(m.Previous, claudeUsageVersion{Model: "added"})
		for i := range m.Tools {
			m.Tools[i].Use.Name = "changed"
		}
		m.Tools = append(m.Tools, claudeToolCall{ID: "added"})
		m.Blocks = append(m.Blocks, "added")
	}
	for i := range 2 * claudeRevisionEntries {
		c.finish(c.message(fmt.Sprint("new", i), ""))
	}
	if now, _ := r.appendJSON(nil); !bytes.Equal(now, was) {
		t.Fatalf("the first window became\n%s\nwas\n%s", now, was)
	}
	if c.Messages["message:1"] != nil {
		t.Fatal("the copy evicted nothing: it tests nothing")
	}
}

// A call window kept in gob, before 2026-12-08, had its tools and blocks as
// maps, and is still read: without it a session is read from its first
// line again.
func TestGobRevisionsWithMapsAreRead(t *testing.T) {
	r := everyWindow()
	type entry struct {
		Key string
		M   *oldContribution
	}
	old := struct {
		Off         int64
		ContentHash string
		CompactMs   int64
		Window      []entry
	}{77, "hash", 5, nil}
	for _, e := range oldWindow(r) {
		old.Window = append(old.Window, entry(e))
	}
	var b bytes.Buffer
	if err := gob.NewEncoder(&b).Encode(old); err != nil {
		t.Fatal(err)
	}
	var got callRevisions
	if !decodeGobRevisions(b.Bytes(), &got) {
		t.Fatal("not read")
	}
	if got.Off != 77 || got.ContentHash != "hash" || got.CompactMs != 5 {
		t.Fatalf("read as %+v", got)
	}
	was, _ := r.appendJSON(nil)
	if now, _ := claudeWindowOf(got.Window).appendJSON(nil); !bytes.Equal(now, was) {
		t.Fatalf("read as\n%s\nwas\n%s", now, was)
	}
}
