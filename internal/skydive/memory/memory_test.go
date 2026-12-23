package memory

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var noon = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

func secs(t time.Time) float64 { return float64(t.Unix()) }

func begin(t *testing.T, s *Store, at time.Time) *Session {
	t.Helper()
	m, err := s.Begin(at, nil)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// told has ChatGPT tell m to keep u, and gives what it hears back.
func told(t *testing.T, m *Session, u map[string]any) map[string]any {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"type": "memory.update", "event_id": "e", "update": u})
	back, pages, ok := m.Take(b)
	if !ok || pages != nil {
		t.Fatalf("an update wasn't taken: %v", ok)
	}
	var got map[string]any
	if err := json.Unmarshal(back, &got); err != nil {
		t.Fatalf("%q: %v", back, err)
	}
	return got
}

func aTask(id int, state string, hidden bool, used time.Time) map[string]any {
	return map[string]any{"id": id, "title": fmt.Sprintf("task <%d>", id), "request": "do it", "state": state, "hidden": hidden,
		"created": secs(used), "last_accessed": secs(used), "submission_id": fmt.Sprintf("sub%d", id)}
}

func note(id string, at, until time.Time) map[string]any {
	return map[string]any{"id": id, "kind": "reasoning", "created": secs(at), "expires_at": secs(until), "ciphertext": "c2VhbGVk"}
}

type snapshot struct {
	Revision int64             `json:"revision"`
	Last     *string           `json:"last_update_id"`
	Next     int64             `json:"next_task_id"`
	Tasks    []json.RawMessage `json:"tasks"`
	Files    []json.RawMessage `json:"files"`
	Rest     *struct {
		IDs  []int64  `json:"ids"`
		Subs []string `json:"submission_ids"`
		Seen int      `json:"visible_count"`
		Size int      `json:"wire_bytes"`
	} `json:"deferred_tasks"`
	RestFiles []struct {
		Task  int64 `json:"task_id"`
		Count int   `json:"count"`
		Size  int   `json:"wire_bytes"`
	} `json:"deferred_files"`
}

type history struct {
	ID        string `json:"id"`
	Number    int64  `json:"number"`
	Remaining int    `json:"remaining_items"`
	Resume    *bool  `json:"resume"`
	Days      int    `json:"retention_days"`
}

func offered(t *testing.T, m *Session) (h history, s snapshot) {
	t.Helper()
	a, b := m.Offer()
	if err := json.Unmarshal(a, &h); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return h, s
}

// read asks for m's history, and gives its pages as they are put together.
func read(t *testing.T, m *Session) [][]json.RawMessage {
	t.Helper()
	_, msgs, ok := m.Take([]byte(`{"type":"memory.history.request","event_id":"e","origin_revision":7,"page_index":0,"stream":"gzip-binary-v1"}`))
	if !ok || msgs == nil {
		t.Fatal("the history wasn't given")
	}
	var out [][]json.RawMessage
	var z []byte
	next := uint32(0)
	for msg := range msgs {
		if len(msg) > 24+piece {
			t.Fatalf("a message of %d bytes", len(msg))
		}
		if r, p := binary.BigEndian.Uint64(msg), binary.BigEndian.Uint64(msg[8:]); r != 7 || p != uint64(len(out)) {
			t.Fatalf("revision %d page %d, want 7 and %d", r, p, len(out))
		}
		i, n := binary.BigEndian.Uint32(msg[16:]), binary.BigEndian.Uint32(msg[20:])
		if i != next {
			t.Fatalf("part %d, want %d", i, next)
		}
		z, next = append(z, msg[24:]...), next+1
		if i+1 < n {
			continue
		}
		r, err := gzip.NewReader(bytes.NewReader(z))
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if len(b) > page {
			t.Fatalf("a page of %d bytes", len(b))
		}
		var l []json.RawMessage
		if err := json.Unmarshal(b, &l); err != nil {
			t.Fatal(err)
		}
		out, z, next = append(out, l), nil, 0
	}
	return out
}

func idOf(b json.RawMessage) string {
	var v struct{ ID json.RawMessage }
	_ = json.Unmarshal(b, &v)
	return strings.Trim(string(v.ID), `"`)
}

func ids(l []json.RawMessage) string {
	var out []string
	for _, b := range l {
		out = append(out, idOf(b))
	}
	return strings.Join(out, " ")
}

func size(l []json.RawMessage) (n int) {
	for _, b := range l {
		n += len(b)
	}
	return n
}

func TestFirstSession(t *testing.T) {
	m := begin(t, Open(filepath.Join(t.TempDir(), "m")), noon)
	h, s := offered(t, m)
	if h.Number != 1 || h.Remaining != 0 || h.Resume == nil || *h.Resume || h.Days != 30 || len(h.ID) != 36 {
		t.Errorf("history %+v", h)
	}
	if s.Revision != 0 || s.Last != nil || s.Next != 1 || s.Tasks == nil || s.Files == nil || s.Rest != nil || s.RestFiles != nil {
		t.Errorf("snapshot %+v", s)
	}
	if p := read(t, m); len(p) != 0 {
		t.Errorf("pages %v of nothing", p)
	}
}

func TestUpdateConfirmed(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "m"))
	m := begin(t, s, noon)
	for i := range 2 {
		got := told(t, m, map[string]any{"update_id": fmt.Sprint("u", i), "base_revision": i, "next_task_id": 2})
		if got["type"] != "memory.updated" || got["update_id"] != fmt.Sprint("u", i) || got["revision"] != float64(i+1) || got["outcome"] != "committed" || got["event_id"] == "" {
			t.Fatalf("%v", got)
		}
		// said again, it is one update still
		if again := told(t, m, map[string]any{"update_id": fmt.Sprint("u", i), "base_revision": i}); again["revision"] != float64(i+1) {
			t.Fatalf("again: %v", again)
		}
	}
	if b, err := os.ReadFile(s.path); err != nil || bytes.Count(b, []byte("\"update_id\"")) != 1 {
		t.Errorf("the file has %s, %v", b, err) // the first is in its head
	}
}

func TestNotOfMemory(t *testing.T) {
	m := begin(t, Open(""), noon)
	for _, s := range []string{`{"type":"computer.commands"}`, `{"type":"input.accepted","text":"\"memory.update\""}`, `{"type":"memory.unheard"}`, `not json "memory.`} {
		if back, pages, ok := m.Take([]byte(s)); ok || back != nil || pages != nil {
			t.Errorf("%s was taken", s)
		}
	}
	back, _, ok := m.Take([]byte(`{"type":"memory.attachment.request","attachment_id":"a1","transfer_id":"t1"}`))
	if !ok || !strings.Contains(string(back), `"attachment_id":"a1"`) || !strings.Contains(string(back), `"transfer_id":"t1"`) || !strings.Contains(string(back), `memory.attachment.unavailable`) {
		t.Errorf("%s", back)
	}
}

// What a session left is what the next one begins with, another process'
// too.
func TestNextSession(t *testing.T) {
	p := filepath.Join(t.TempDir(), "in", "m")
	m := begin(t, Open(p), noon)
	told(t, m, map[string]any{"update_id": "a", "base_revision": 0, "next_task_id": 2,
		"upsert_tasks": []any{aTask(1, "active", false, noon)}, "upsert_files": []any{map[string]any{"id": "f", "owner_task_id": 1}},
		"upsert_items": []any{note("session1/window0/item000001", noon, noon.Add(time.Hour))}})
	told(t, m, map[string]any{"update_id": "b", "base_revision": 1, "next_task_id": 2,
		"upsert_tasks": []any{aTask(1, "done", false, noon)},
		"upsert_items": []any{note("session1/window0/item000002", noon.Add(time.Second), noon.Add(time.Hour))}})
	if i, err := os.Stat(p); err != nil || i.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("%v %v", i, err)
	}
	// the computer went down as a line was written
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"update":{"update_id":"c","base_re`)
	f.Close()

	n := begin(t, Open(p), noon.Add(time.Minute))
	h, s := offered(t, n)
	if h.Number != 2 || h.Remaining != 2 {
		t.Errorf("history %+v", h)
	}
	if s.Revision != 2 || s.Last == nil || *s.Last != "b" || s.Next != 2 || ids(s.Tasks) != "1" || ids(s.Files) != "f" || s.Rest != nil {
		t.Errorf("snapshot %+v", s)
	}
	pages := read(t, n)
	if len(pages) != 1 || ids(pages[0]) != "session1/window0/item000002 session1/window0/item000001" {
		t.Errorf("pages %s", pages)
	}
	// what comes while a session goes on isn't in what it began with
	told(t, n, map[string]any{"update_id": "d", "base_revision": 2, "upsert_items": []any{note("session2/window0/item000001", noon, noon.Add(time.Hour))}})
	if pages := read(t, n); len(pages[0]) != 2 {
		t.Errorf("the history is %d notes, of 2 at its beginning", len(pages[0]))
	}
	if h, _ := offered(t, begin(t, Open(p), noon.Add(time.Minute))); h.Number != 3 || h.Remaining != 3 {
		t.Errorf("a third session: %+v", h)
	}
}

// An offer has the ten last tasks the user sees, oldest first, and counts
// the rest: how many bytes is what is sent of them later, to the byte.
func TestManyTasks(t *testing.T) {
	m := begin(t, Open(""), noon)
	var tasks, files []any
	for i := 1; i <= 14; i++ {
		tasks = append(tasks, aTask(i, "done", i == 13, noon.Add(time.Duration(-i)*time.Minute)))
		files = append(files, map[string]any{"id": fmt.Sprintf("f%02d", i), "owner_task_id": i, "name": "a&b"})
	}
	files = append(files, map[string]any{"id": "f00", "owner_task_id": 2})
	told(t, m, map[string]any{"update_id": "a", "base_revision": 0, "next_task_id": 15, "upsert_tasks": tasks, "upsert_files": files})
	n := begin(t, m.s, noon)
	_, s := offered(t, n)
	if got := ids(s.Tasks); got != "4 5 6 7 8 9 10 11 12 14" {
		t.Errorf("tasks %s", got)
	}
	if got := ids(s.Files); got != "f04 f05 f06 f07 f08 f09 f10 f11 f12 f14" {
		t.Errorf("files %s", got)
	}
	pages := read(t, n)
	if len(pages) != 2 {
		t.Fatalf("%d pages", len(pages))
	}
	if s.Rest == nil || fmt.Sprint(s.Rest.IDs) != "[13 3 2 1]" || fmt.Sprint(s.Rest.Subs) != "[sub1 sub2 sub3 sub13]" || s.Rest.Seen != 3 || s.Rest.Size != size(pages[0]) {
		t.Errorf("rest %+v, %d bytes sent", s.Rest, size(pages[0]))
	}
	if ids(pages[0]) != "13 3 2 1" || ids(pages[1]) != "f01 f00 f02 f03 f13" {
		t.Errorf("pages %s; %s", ids(pages[0]), ids(pages[1]))
	}
	if fmt.Sprint(s.RestFiles) != fmt.Sprintf("[{1 1 %d} {2 2 %d} {3 1 %d} {13 1 %d}]", len(pages[1][0]), size(pages[1][1:3]), len(pages[1][3]), len(pages[1][4])) {
		t.Errorf("files %v", s.RestFiles)
	}
}

func TestOldAndTooMuch(t *testing.T) {
	m := begin(t, Open(""), noon)
	day := 24 * time.Hour
	told(t, m, map[string]any{"update_id": "a", "base_revision": 0, "next_task_id": 4,
		"upsert_tasks": []any{aTask(1, "done", false, noon.Add(-31*day)), aTask(2, "active", false, noon.Add(-29*day)), aTask(3, "queued", false, noon)},
		"upsert_files": []any{map[string]any{"id": "old", "owner_task_id": 1}, map[string]any{"id": "new", "owner_task_id": 2}},
		"upsert_items": []any{note("over", noon.Add(-2*day), noon.Add(-day)), note("kept", noon, noon.Add(day))}})
	n := begin(t, m.s, noon)
	h, s := offered(t, n)
	if ids(s.Tasks) != "2 3" || ids(s.Files) != "new" || h.Remaining != 1 {
		t.Errorf("tasks %s files %s, %d notes", ids(s.Tasks), ids(s.Files), h.Remaining)
	}
	for _, b := range s.Tasks {
		if !strings.Contains(string(b), `"state":"done"`) || !strings.Contains(string(b), `"title":"task`) {
			t.Errorf("a task left in the middle is %s", b)
		}
	}
	// the newest are kept
	var items []any
	for i := range 9 {
		it := note(fmt.Sprint("big", i), noon.Add(time.Duration(i)*time.Second), noon.Add(day))
		it["ciphertext"] = strings.Repeat("0123456789abcdef", 200<<10/16)
		items = append(items, it)
	}
	told(t, n, map[string]any{"update_id": "b", "base_revision": 1, "upsert_items": items})
	o := begin(t, n.s, noon)
	pages := read(t, o)
	var got []string
	for _, p := range pages {
		got = append(got, ids(p))
	}
	if h, _ := offered(t, o); h.Remaining != 5 || strings.Join(got, "|") != "big8|big7|big6|big5|big4" {
		t.Errorf("%d notes: %v", h.Remaining, got)
	}
}

func TestUpdateInParts(t *testing.T) {
	m := begin(t, Open(""), noon)
	u, _ := json.Marshal(map[string]any{"update_id": "a", "base_revision": 0, "next_task_id": 2, "upsert_tasks": []any{aTask(1, "done", false, noon)}})
	part := func(i int, b []byte) []byte {
		msg := fmt.Sprintf(`{"type":"memory.update","chunk":{"update_id":"a","index":%d,"count":2,"data":%q}}`, i, base64.StdEncoding.EncodeToString(b))
		back, _, ok := m.Take([]byte(msg))
		if !ok {
			t.Fatal("a part wasn't taken")
		}
		return back
	}
	for _, i := range []int{5, -1} {
		if back := part(i, u); back != nil {
			t.Fatalf("part %d of 2: %s", i, back)
		}
	}
	if back := part(1, u[20:]); back != nil {
		t.Fatalf("one part of two: %s", back)
	}
	if back := part(0, u[:20]); !strings.Contains(string(back), `"revision":1`) {
		t.Fatalf("both parts: %s", back)
	}
	if _, s := offered(t, begin(t, m.s, noon)); ids(s.Tasks) != "1" {
		t.Errorf("tasks %s", ids(s.Tasks))
	}
}

// The session begun last is the one that is remembered.
func TestTwoSessions(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "m"))
	a := begin(t, s, noon)
	told(t, a, map[string]any{"update_id": "a", "base_revision": 0, "next_task_id": 2, "upsert_tasks": []any{aTask(1, "done", false, noon)}})
	late, b, idle := begin(t, s, noon), begin(t, s, noon), begin(t, s, noon)
	if h, _ := offered(t, idle); h.Number != 4 {
		t.Errorf("session %d, want 4", h.Number)
	}
	told(t, b, map[string]any{"update_id": "b", "base_revision": 1, "next_task_id": 3, "upsert_tasks": []any{aTask(2, "done", false, noon)}})
	if got := told(t, a, map[string]any{"update_id": "a2", "base_revision": 1, "next_task_id": 9, "upsert_tasks": []any{aTask(8, "done", false, noon)}}); got["revision"] != 2.0 {
		t.Errorf("the one before is told %v", got)
	}
	told(t, late, map[string]any{"update_id": "l", "base_revision": 1, "next_task_id": 8, "upsert_tasks": []any{aTask(7, "done", false, noon)}})
	for _, s := range []*Store{s, Open(s.path)} {
		if _, s := offered(t, begin(t, s, noon)); ids(s.Tasks) != "1 2" || s.Next != 3 {
			t.Errorf("tasks %s next %d", ids(s.Tasks), s.Next)
		}
	}
}

// What is forgotten is not brought back by a session that has it still.
func TestForgotten(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m")
	s := Open(p)
	one := func(id string, n int) map[string]any {
		return map[string]any{"update_id": id, "base_revision": n, "next_task_id": n + 2, "upsert_tasks": []any{aTask(n+1, "done", false, noon)}}
	}
	a := begin(t, s, noon)
	told(t, a, one("a", 0))
	b := begin(t, s, noon)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	told(t, a, one("a2", 1))
	told(t, b, one("b", 1))
	told(t, b, one("b2", 2))
	if _, err := os.Stat(p); err == nil {
		t.Fatal("the file is back")
	}
	c := begin(t, s, noon)
	if h, s := offered(t, c); len(s.Tasks) != 0 || s.Revision != 0 || h.Remaining != 0 {
		t.Fatalf("%+v", s)
	}
	told(t, c, one("c", 0))
	told(t, a, one("a3", 2))
	if _, s := offered(t, begin(t, Open(p), noon)); ids(s.Tasks) != "1" || *s.Last != "c" {
		t.Errorf("tasks %s", ids(s.Tasks))
	}
}

// Nothing a session is told to keep once it has quit is kept, by it or by
// an older one that is told to later; ChatGPT hears that it is. What there
// was is what the next begins with, and that one keeps its own.
func TestQuit(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m")
	s := Open(p)
	one := func(id string, n int) map[string]any {
		return map[string]any{"update_id": id, "base_revision": n, "next_task_id": n + 2, "upsert_tasks": []any{aTask(n+1, "done", false, noon)}}
	}
	older := begin(t, s, noon)
	a := begin(t, s, noon)
	told(t, a, one("a", 0))
	is := func(when string) {
		t.Helper()
		for name, s := range map[string]*Store{"the gateway": s, "after a restart": Open(p)} {
			if _, got := offered(t, begin(t, s, noon)); ids(got.Tasks) != "1" || *got.Last != "a" || got.Revision != 1 {
				t.Errorf("%s, %s: tasks %s, the last %s", when, name, ids(got.Tasks), *got.Last)
			}
		}
	}
	a.Quit()
	if got := told(t, a, one("a2", 1)); got["outcome"] != "committed" || got["revision"] != 2.0 {
		t.Errorf("ChatGPT was told %v", got)
	}
	is("quit")
	told(t, older, one("o", 0))
	is("an older one told to")
	never := begin(t, s, noon)
	never.Quit()
	told(t, never, one("n", 1))
	is("quit before its first")
	b := begin(t, s, noon)
	told(t, b, one("b", 1))
	told(t, a, one("a3", 2))
	for name, s := range map[string]*Store{"the gateway": s, "after a restart": Open(p)} {
		if _, got := offered(t, begin(t, s, noon)); ids(got.Tasks) != "2 1" && ids(got.Tasks) != "1 2" || *got.Last != "b" {
			t.Errorf("the next one's, %s: tasks %s, the last %s", name, ids(got.Tasks), *got.Last)
		}
	}

	// one with no file has nothing to quit
	c := begin(t, Open(""), noon)
	told(t, c, one("c", 0))
	c.Quit()
	if got := told(t, c, one("c2", 1)); got["outcome"] != "committed" || got["revision"] != 2.0 {
		t.Errorf("ChatGPT was told %v", got)
	}
}

// A file that can't be read isn't written over.
func TestUnreadable(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m")
	if err := os.Mkdir(p, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(p).Begin(noon, nil); err == nil {
		t.Error("a memory that can't be read was taken for an empty one")
	}
}

// What goes to ChatGPT is masked, and the file has what was written.
func TestMasked(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m")
	mask := &Mask{
		Mask: func(l []string) ([]string, error) {
			out := slices.Clone(l)
			for i := range out {
				out[i] = strings.ReplaceAll(out[i], `bob "b"`, "{{NAME}}")
			}
			return out, nil
		},
		Restore: func(s string) string { return strings.ReplaceAll(s, "{{NAME}}", `bob \"b\"`) },
	}
	m, err := Open(p).Begin(noon, mask)
	if err != nil {
		t.Fatal(err)
	}
	k := aTask(1, "done", false, noon)
	k["request"], k["title"] = "write to {{NAME}}", "{{NAME}}"
	it := note("i", noon, noon.Add(time.Hour))
	it["text"] = "to {{NAME}} & co"
	told(t, m, map[string]any{"update_id": "a", "base_revision": 0, "upsert_tasks": []any{k}})
	told(t, m, map[string]any{"update_id": "b", "base_revision": 1, "upsert_items": []any{it}})
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), "{{NAME}}") || strings.Count(string(b), `bob \"b\"`) != 3 {
		t.Errorf("the file has %s", b)
	}
	n, err := Open(p).Begin(noon, mask)
	if err != nil {
		t.Fatal(err)
	}
	_, snap := n.Offer()
	pages := read(t, n)
	if got := string(snap) + fmt.Sprintf("%s", pages); strings.Contains(got, "bob") || strings.Count(got, "{{NAME}}") != 3 || !strings.Contains(got, "to {{NAME}} & co") {
		t.Errorf("sent %s", got)
	}
	if _, err := Open(p).Begin(noon, &Mask{Mask: func([]string) ([]string, error) { return nil, io.EOF }}); err != io.EOF {
		t.Errorf("what couldn't be masked: %v", err)
	}
}

// What ChatGPT wrote where nothing is masked anew (a file's name, a note's
// parts, a member of a task's this doesn't know) is kept as it came: put
// back there, the value would go to it in the clear the next time.
func TestMaskedElsewhere(t *testing.T) {
	mask := &Mask{
		Mask: func(l []string) ([]string, error) {
			out := slices.Clone(l)
			for i := range out {
				out[i] = strings.ReplaceAll(out[i], "bob", "{{NAME}}")
			}
			return out, nil
		},
		Restore: func(s string) string { return strings.ReplaceAll(s, "{{NAME}}", "bob") },
	}
	left := func(id string, base, n int) map[string]any {
		k := aTask(n, "done", false, noon)
		k["request"], k["plan"], k["Reason"] = "write to {{NAME}}", map[string]any{"text": "ask {{NAME}}"}, "{{NAME}} asked"
		it := note("i"+id, noon, noon.Add(time.Hour))
		it["text"], it["content"] = "told {{NAME}}", []any{map[string]any{"text": "{{NAME}} said so"}}
		f := map[string]any{"id": "f" + id, "owner_task_id": n, "name": "{{NAME}}.pdf", "title": "{{NAME}}", "text": "of {{NAME}}"}
		return map[string]any{"update_id": id, "base_revision": base, "next_task_id": n + 1,
			"upsert_tasks": []any{k}, "upsert_items": []any{it}, "upsert_files": []any{f}}
	}
	p := filepath.Join(t.TempDir(), "m")
	m, err := Open(p).Begin(noon, mask)
	if err != nil {
		t.Fatal(err)
	}
	told(t, m, left("a", 0, 1)) // the whole of the file is written
	told(t, m, left("b", 1, 2)) // and this is added to it
	b, _ := os.ReadFile(p)
	if n, held := strings.Count(string(b), "bob"), strings.Count(string(b), "{{NAME}}"); n != 4 || held != 12 {
		t.Errorf("the file has %d values and %d in their place, want 4 and 12: %s", n, held, b)
	}
	// twice: a session that goes on from a file writes it whole again
	for i, id := range []string{"c", "d"} {
		n, err := Open(p).Begin(noon, mask)
		if err != nil {
			t.Fatal(err)
		}
		_, snap := n.Offer()
		got := string(snap) + fmt.Sprintf("%s", read(t, n))
		if strings.Contains(got, "bob") || strings.Count(got, "{{NAME}}") != 8*(2+i) {
			t.Errorf("session %d began with %s", i, got)
		}
		told(t, n, left(id, 2+i, 3+i))
	}
}

func TestTasks(t *testing.T) {
	for _, p := range []string{"", filepath.Join(t.TempDir(), "in", "t")} {
		k := OpenTasks(p)
		if got := k.Last(noon); len(got) != 0 {
			t.Fatalf("%v", got)
		}
		if err := k.Add(Task{At: noon.Add(-31 * 24 * time.Hour), Asked: "old"}); err != nil {
			t.Fatal(err)
		}
		if got := k.Last(noon); len(got) != 0 {
			t.Errorf("told of %v", got)
		}
		for i := range 12 {
			if err := k.Add(Task{At: noon.Add(time.Duration(i) * time.Second), Asked: fmt.Sprint(i, strings.Repeat("é", 400))}); err != nil {
				t.Fatal(err)
			}
		}
		if p != "" {
			k = OpenTasks(p)
		}
		got := k.Last(noon)
		if len(got) != 10 || !strings.HasPrefix(got[0].Asked, "2é") || !strings.HasPrefix(got[9].Asked, "11é") || len([]rune(got[0].Asked)) != wordsMost+1 {
			t.Errorf("%d tasks: %v", len(got), got)
		}
	}
	p := filepath.Join(t.TempDir(), "t")
	os.WriteFile(p, []byte(`[{"asked":"a"`), 0o600)
	if err := OpenTasks(p).Add(Task{At: noon, Asked: "b"}); err == nil {
		t.Error("a file that can't be read was written over")
	}
}

func TestBook(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
	var b Book
	s := b.Store("acc", "", "plain")
	if s != b.Store("acc", "", "plain") || s == b.Store("acc", "", "masked") || s == b.Store("acc", "key k", "plain") {
		t.Error("whose memory is whose")
	}
	told(t, begin(t, s, noon), map[string]any{"update_id": "a", "base_revision": 0})
	k := b.Tasks("v", "")
	if err := k.Add(Task{At: time.Now(), Asked: "x"}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-31 * 24 * time.Hour)
	if err := os.Chtimes(s.path, old, old); err != nil {
		t.Fatal(err)
	}
	if b = (Book{}); len(b.Tasks("v", "").Last(time.Now())) != 1 {
		t.Error("the task isn't there")
	}
	if _, err := os.Stat(s.path); err == nil {
		t.Error("a file nobody added to in a month is there")
	}
	if err := Forget(); err != nil {
		t.Fatal(err)
	}
	if len(k.Last(time.Now())) != 0 {
		t.Error("the task isn't forgotten")
	}
}
