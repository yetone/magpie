package memory

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func imported(id, text, scope string, at time.Time) *Memory {
	return &Memory{ID: id, Text: text, Kind: Fact, Scope: scope, Origin: FromImported, Status: Candidate, Created: at, Updated: at,
		Sources: []Source{{Agent: "claude-mem", At: at}}}
}

// An import adds what isn't here, in one change, as it was then; again,
// it adds nothing. What the user deleted doesn't come back, and a text
// already in the scope, in any state, isn't added twice.
func TestImportAddsOnlyWhatIsNew(t *testing.T) {
	fresh(t)
	then := time.Date(2025, 6, 1, 8, 0, 0, 0, time.UTC)
	mine := save(t, "Use tabs.", Preference, Global)
	if _, err := SetStatus(Archived, mine.ID); err != nil {
		t.Fatal(err)
	}
	proj := &Project{Key: "github.com/acme/widgets", Name: "widgets", Roots: []string{"/src/widgets"}}
	batch := func() []*Memory {
		return []*Memory{
			imported("m_cm1", "The API answers in UTC", "project:github.com/acme/widgets", then),
			imported("m_cm2", "Releases go out on Fridays", Global, then.Add(time.Hour)),
			imported("m_cm3", "use tabs", Global, then),                        // the user's, archived
			imported("m_cm4", "Releases go out on Fridays.", Global, then),     // the same text twice in one import
			imported("m_cm5", "", Global, then),                                // no text
			imported("bad/id", "A file name can't hold this id", Global, then), // not an id
		}
	}
	if n, err := Importable(batch()); n != 2 || err != nil {
		t.Fatalf("importable %d %v", n, err)
	}
	if n, err := Import(batch(), []*Project{proj, {Key: "github.com/other/unused", Name: "unused"}}); n != 2 || err != nil {
		t.Fatalf("first import %d %v", n, err)
	}
	all, ps, _ := All()
	if len(all) != 3 {
		t.Fatalf("%d memories, want 3", len(all))
	}
	m := get(t, "m_cm1")
	if m.Origin != FromImported || m.Status != Candidate || !m.Created.Equal(then) || !m.Updated.Equal(then) || len(m.Sources) != 1 {
		t.Fatalf("%+v", m)
	}
	if ps["github.com/acme/widgets"] == nil || ps["github.com/other/unused"] != nil {
		t.Fatalf("projects %v", ps)
	}
	if n, err := Import(batch(), nil); n != 0 || err != nil {
		t.Fatalf("again: %d %v", n, err)
	}
	if err := Remove("m_cm1"); err != nil {
		t.Fatal(err)
	}
	if n, err := Import(batch(), nil); n != 0 || err != nil {
		t.Fatalf("after deleting one: %d %v", n, err)
	}
	if _, err := Get("m_cm1"); err != ErrNotFound {
		t.Fatal("a deleted memory came back")
	}
	if st, _ := Stats(1); st.Days[len(st.Days)-1].Created[FromImported] != 2 {
		t.Fatalf("counted %+v", st.Days[len(st.Days)-1])
	}
}

// An imported memory waits under To review for as long as the user lets
// it: a month on, Prune leaves it where it was. One the user kept, then
// archived, goes as any other.
func TestPruneLeavesImportsWaiting(t *testing.T) {
	at := fresh(t)
	then := at.AddDate(-1, 0, 0)
	if n, err := Import([]*Memory{imported("m_cmA", "Waits", Global, then), imported("m_cmB", "Dropped", Global, then)}, nil); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	if _, err := SetStatus(Archived, "m_cmB"); err != nil {
		t.Fatal(err)
	}
	*at = at.Add(2*Keep + time.Hour)
	p, err := Prune()
	if err != nil || p.Archived != 0 || p.Removed != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	if get(t, "m_cmA").Status != Candidate {
		t.Fatal("an import waiting for review was set aside")
	}
}

// An import's files are written as one batch, and the temp files a
// crashed write left beside them still go once it is through; one beside
// a file it didn't write stays.
func TestImportReapsStaleTemps(t *testing.T) {
	fresh(t)
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	for _, n := range []string{".m_cmA.md.1.tmp", ".m_cmZ.md.2.tmp"} {
		if err := os.WriteFile(filepath.Join(Dir(), n), []byte("half"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Join(Dir(), n), old, old); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2025, 6, 1, 8, 0, 0, 0, time.UTC)
	if n, err := Import([]*Memory{imported("m_cmA", "One", Global, at), imported("m_cmB", "Two", Global, at)}, nil); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	if _, err := os.Stat(filepath.Join(Dir(), ".m_cmA.md.1.tmp")); err == nil {
		t.Error("a stale temp beside an imported file stayed")
	}
	if _, err := os.Stat(filepath.Join(Dir(), ".m_cmZ.md.2.tmp")); err != nil {
		t.Error("another file's temp went")
	}
}

// An import is added a chunk at a time, every one of it, and a memory
// whose file is broken (the user's, half typed) is left as it is: the
// import ends with the rest, instead of trying it again and again.
func TestImportInChunks(t *testing.T) {
	fresh(t)
	defer func(n int) { importChunk = n }(importChunk)
	importChunk = 2
	save(t, "first", Fact, Global) // the folder
	bad := "---\nkind: [fact\n---\nhalf typed"
	handWrite(t, mdOf("m_cm3"), bad)
	at := time.Date(2025, 6, 1, 8, 0, 0, 0, time.UTC)
	var ms []*Memory
	for _, id := range []string{"m_cm1", "m_cm2", "m_cm3", "m_cm4", "m_cm5", "m_cm6"} {
		ms = append(ms, imported(id, "Text of "+id, Global, at))
	}
	// a reader is served between chunks, and sees what is in so far
	defer func(f func(int)) { between = f }(between)
	var seen []int
	between = func(added int) {
		all, _, err := All()
		if err != nil {
			t.Fatal(err)
		}
		seen = append(seen, added, len(all))
	}
	if n, err := Import(ms, nil); n != 5 || err != nil {
		t.Fatalf("imported %d %v", n, err)
	}
	if want := []int{2, 3, 4, 5, 5, 6}; !slices.Equal(seen, want) {
		t.Fatalf("added, then read, after each chunk: %v, want %v", seen, want)
	}
	between = func(int) {}
	if all, _, _ := All(); len(all) != 6 {
		t.Fatalf("%d memories, want 6", len(all))
	}
	if s := readFile(t, mdOf("m_cm3")); s != bad {
		t.Fatalf("written over: %q", s)
	}
	if n, err := Import(ms, nil); n != 0 || err != nil {
		t.Fatalf("again: %d %v", n, err)
	}
}
