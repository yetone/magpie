package artifact

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func sandbox(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old := Dir
	Dir = func() string { return dir }
	// before the folder goes: Windows won't remove a data.db still open
	t.Cleanup(func() {
		// a shared copy's asset sync ends with the test
		assetSyncs.Wait()
		Dir = old
		CloseDBs()
	})
	return dir
}

func read(t *testing.T, id string, n int, name string) string {
	t.Helper()
	p, _, err := File(id, n, name)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPublishKeepsEveryVersion(t *testing.T) {
	sandbox(t)
	a, err := PublishPage(Publish{Page: []byte("<!doctype html><title>Q3 &amp; Q4</title><p>one"), Title: "ignored",
		Files: map[string][]byte{"style.css": []byte("p{}"), "img/a.svg": []byte("<svg/>")}})
	if err != nil {
		t.Fatal(err)
	}
	if !ValidID(a.ID) || a.Title != "Q3 & Q4" || a.Latest().N != 1 {
		t.Fatalf("made %+v", a)
	}
	// an update that leaves a file out keeps it; nil takes one away
	b, err := PublishPage(Publish{ID: a.ID, Page: []byte("<!doctype html><p>two"), Base: 1,
		Files: map[string][]byte{"img/a.svg": nil, "data.json": []byte("[]")}})
	if err != nil {
		t.Fatal(err)
	}
	if b.ID != a.ID || b.Latest().N != 2 || b.Title != "Q3 & Q4" {
		t.Fatalf("updated %+v", b)
	}
	if got := strings.Join(b.Latest().Files, ","); got != "data.json,style.css" {
		t.Fatalf("version 2 holds %s", got)
	}
	if read(t, a.ID, 1, "") != "<!doctype html><title>Q3 &amp; Q4</title><p>one" || read(t, a.ID, 0, Page) != "<!doctype html><p>two" {
		t.Fatal("the pages aren't each version's own")
	}
	if read(t, a.ID, 2, "style.css") != "p{}" || read(t, a.ID, 1, "img/a.svg") != "<svg/>" {
		t.Fatal("a file wasn't kept")
	}
	if _, _, err := File(a.ID, 2, "img/a.svg"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a removed file is still served: %v", err)
	}
	// with no page, the one before is kept
	c, err := PublishPage(Publish{ID: a.ID, Files: map[string][]byte{"style.css": []byte("p{color:red}")}})
	if err != nil {
		t.Fatal(err)
	}
	if read(t, c.ID, 3, "") != "<!doctype html><p>two" || read(t, c.ID, 2, "style.css") != "p{}" || read(t, c.ID, 3, "style.css") != "p{color:red}" {
		t.Fatal("version 3 isn't version 2 with the new style")
	}
}

func TestPublishOverNewerVersionRefused(t *testing.T) {
	sandbox(t)
	a, _ := PublishPage(Publish{Page: []byte("one")})
	PublishPage(Publish{ID: a.ID, Page: []byte("two")})
	if _, err := PublishPage(Publish{ID: a.ID, Page: []byte("mine"), Base: 1}); !errors.Is(err, ErrConflict) {
		t.Fatalf("a publish built on version 1 went over version 2: %v", err)
	}
	if got := read(t, a.ID, 0, ""); got != "two" {
		t.Fatalf("the page is %q", got)
	}
}

// A magpie killed while publishing leaves the version's folder without
// meta.json knowing of it. The page keeps its last version, and takes the
// next one; it took none, for good. A folder just written may be another
// magpie's, whose publish is under way: it is left alone.
func TestPublishAfterOneCutShort(t *testing.T) {
	dir := sandbox(t)
	a, err := PublishPage(Publish{Page: []byte("one")})
	if err != nil {
		t.Fatal(err)
	}
	left := filepath.Join(dir, a.ID, "v2")
	if err := os.Mkdir(left, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(left, Page), []byte("<h1>tw"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := read(t, a.ID, 0, ""); got != "one" {
		t.Fatalf("the page is %q", got)
	}
	if _, err := PublishPage(Publish{ID: a.ID, Page: []byte("two")}); err == nil {
		t.Error("a publish went over the folder another is writing")
	}
	old := time.Now().Add(-2 * leftFor)
	if err := os.Chtimes(left, old, old); err != nil {
		t.Fatal(err)
	}
	if b, err := PublishPage(Publish{ID: a.ID, Page: []byte("two")}); err != nil || b.Latest().N != 2 {
		t.Fatalf("the next version: %v", err)
	}
	if got := read(t, a.ID, 0, ""); got != "two" {
		t.Fatalf("the page is %q", got)
	}
}

func TestPathsStayInside(t *testing.T) {
	sandbox(t)
	for _, p := range []string{"../x", "/etc/passwd", `..\x`, "a/../../x", "C:/x", ".git/config", "a/.env", "index.html", "", "a\x00b"} {
		if _, err := PublishPage(Publish{Page: []byte("p"), Files: map[string][]byte{p: []byte("x")}}); err == nil {
			t.Errorf("published a file at %q", p)
		}
	}
	a, _ := PublishPage(Publish{Page: []byte("p"), Files: map[string][]byte{`sub\x.css`: []byte("x")}})
	if a == nil || a.Latest().Files[0] != "sub/x.css" {
		t.Fatalf("a backslash path wasn't kept as sub/x.css: %+v", a)
	}
	for _, name := range []string{"../meta.json", "../../" + a.ID + "/meta.json", "/" + a.ID} {
		if _, _, err := File(a.ID, 0, name); err == nil {
			t.Errorf("served %q", name)
		}
	}
	if _, _, err := File("../x", 0, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("an id that climbs out was read: %v", err)
	}
}

func TestListAndDelete(t *testing.T) {
	dir := sandbox(t)
	a, _ := PublishPage(Publish{Page: []byte("a"), Title: "First"})
	b, _ := PublishPage(Publish{Page: []byte("b"), Title: "Second"})
	PublishPage(Publish{ID: a.ID, Page: []byte("a2")})
	// a folder with no meta.json (a publish cut short) isn't listed
	os.MkdirAll(filepath.Join(dir, strings.Repeat("a", 26)), 0o700)
	l, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(l) != 2 || l[0].ID != a.ID || l[1].ID != b.ID || l[0].Title != "First" {
		t.Fatalf("listed %+v", l)
	}
	if err := Delete(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, a.ID)); !os.IsNotExist(err) {
		t.Fatal("the artifact's folder is still there")
	}
	if _, err := Get(a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got a deleted artifact: %v", err)
	}
	if err := Delete(a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted it twice: %v", err)
	}
}

// The list's order says which artifact was published last, even when the
// clock stands still between the publishes: the stamps never tie, so the
// order never falls to the ids, which are random (#7755 — the list of two
// artifacts published in the same millisecond was a coin toss, and the
// CLI's list with it, #7757).
func TestListOrderSurvivesAClockThatStandsStill(t *testing.T) {
	sandbox(t)
	was := clock
	clock = func() time.Time { return time.Date(2026, 11, 26, 1, 0, 0, 0, time.UTC) }
	defer func() { clock = was }()
	a, _ := PublishPage(Publish{Page: []byte("a"), Title: "First"})
	b, _ := PublishPage(Publish{Page: []byte("b"), Title: "Second"})
	PublishPage(Publish{ID: a.ID, Page: []byte("a2")})
	l, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(l) != 2 {
		t.Fatalf("listed %+v", l)
	}
	if l[0].Updated.Equal(l[1].Updated) {
		t.Fatalf("the stamps tie, so the order is the ids': %+v", l)
	}
	if l[0].ID != a.ID || l[1].ID != b.ID {
		t.Fatalf("listed %+v, want %s first", l, a.ID)
	}
}

// Pages published in one millisecond are listed in the order they were
// published, newest first, not by their random ids (#7755, #7757); a
// clock that went back doesn't put a publish behind the last one.
func TestListFollowsPublishOrder(t *testing.T) {
	sandbox(t)
	at := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	old := clock
	clock = func() time.Time { return at }
	t.Cleanup(func() { clock = old })
	var ids []string
	for i := range 8 {
		if i == 6 {
			at = at.Add(-time.Hour)
		}
		a, err := PublishPage(Publish{Page: []byte{'a' + byte(i)}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append([]string{a.ID}, ids...)
	}
	l, err := List()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range l {
		got = append(got, a.ID)
	}
	if !slices.Equal(got, ids) {
		t.Fatalf("listed %v, want newest first %v", got, ids)
	}
}

func TestLimits(t *testing.T) {
	sandbox(t)
	if _, err := PublishPage(Publish{Page: bytes.Repeat([]byte("x"), MaxPage+1)}); !errors.Is(err, ErrTooLarge) {
		t.Error("published a page over the limit")
	}
	if _, err := PublishPage(Publish{Page: []byte{0xff, 0xfe}}); !errors.Is(err, ErrInvalid) {
		t.Error("published a page that isn't UTF-8")
	}
	many := map[string][]byte{}
	for i := 0; i <= MaxFiles; i++ {
		many[strings.Repeat("f", 1+i%5)+string(rune('a'+i%26))+"/"+string(rune('a'+i/26))+".txt"] = []byte("x")
	}
	var fl *FileLimit
	if _, err := PublishPage(Publish{Page: []byte("p"), Files: many}); !errors.As(err, &fl) || !errors.Is(err, ErrInvalid) || fl.Max != MaxFiles {
		t.Errorf("published more files than a version holds: %v", err)
	}
	if _, err := PublishPage(Publish{Page: []byte("p"), Files: map[string][]byte{"../x": []byte("1")}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a path outside: %v", err)
	}
	if _, err := PublishPage(Publish{Page: []byte("p"), Files: map[string][]byte{"a": []byte("1"), "a/b": []byte("2")}}); !errors.Is(err, ErrInvalid) {
		t.Error("published a file and a folder of one name")
	}
	if _, err := PublishPage(Publish{ID: "nope"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("updated an artifact that isn't there: %v", err)
	}
}

func TestServedWrapsFragmentsOnly(t *testing.T) {
	whole := []byte("<!DOCTYPE html><html><body>x</body></html>")
	if !bytes.Equal(Served(whole), whole) {
		t.Error("a page with its doctype was changed")
	}
	if got := string(Served([]byte("<!-- made by --> <!doctype html><p>x"))); got != "<!-- made by --> <!doctype html><p>x" {
		t.Errorf("a doctype after a comment was missed: %q", got)
	}
	frag := string(Served([]byte("<h1>Hi</h1>")))
	for _, want := range []string{"<!doctype html>", `<meta charset="utf-8">`, `name="viewport"`, "<h1>Hi</h1>", "<title>"} {
		if !strings.Contains(frag, want) {
			t.Errorf("a fragment served without %s: %s", want, frag)
		}
	}
	if got := string(Served([]byte("<html><body>x"))); !strings.HasPrefix(got, "<!doctype html>\n<html>") {
		t.Errorf("a page with <html> but no doctype: %q", got)
	}
}

func TestTitles(t *testing.T) {
	sandbox(t)
	a, _ := PublishPage(Publish{Page: []byte("<p>no title"), Title: "  Sales\n report  "})
	if a.Title != "Sales report" {
		t.Errorf("title %q", a.Title)
	}
	b, _ := PublishPage(Publish{ID: a.ID, Page: []byte("<p>still none")})
	if b.Title != "Sales report" {
		t.Errorf("an update with no title lost the one before: %q", b.Title)
	}
	c, _ := PublishPage(Publish{Page: []byte("x")})
	if c.Title != "Untitled" {
		t.Errorf("title %q", c.Title)
	}
}

// IfMatch holds each named file to the sha the writer read (nil: absent),
// against the newest version, whatever Base says; a mismatch refuses the
// whole publish, naming every path that moved, sorted.
func TestPublishIfMatch(t *testing.T) {
	sandbox(t)
	sum := func(s string) *string { h := sha256.Sum256([]byte(s)); x := hex.EncodeToString(h[:]); return &x }
	a, err := PublishPage(Publish{Page: []byte("p"), Files: map[string][]byte{"a.txt": []byte("a1"), "b.txt": []byte("b1")}})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok, err := FileSHA(a.ID, 1, "a.txt"); err != nil || !ok || got != *sum("a1") {
		t.Fatalf("FileSHA: %q %v %v", got, ok, err)
	}
	if got, ok, _ := FileSHA(a.ID, 1, ""); !ok || got != *sum("p") {
		t.Fatalf("the page's sha: %q %v", got, ok)
	}
	if _, ok, err := FileSHA(a.ID, 1, "nope.txt"); ok || err != nil {
		t.Fatalf("a missing file: %v %v", ok, err)
	}
	// another writer changes b (version 2)
	if _, err := PublishPage(Publish{ID: a.ID, Files: map[string][]byte{"b.txt": []byte("b2")}}); err != nil {
		t.Fatal(err)
	}
	// a's sha still matches: it lands, over version 2
	b, err := PublishPage(Publish{ID: a.ID, Files: map[string][]byte{"a.txt": []byte("a2")}, IfMatch: map[string]*string{"a.txt": sum("a1")}})
	if err != nil || b.Latest().N != 3 || read(t, a.ID, 3, "b.txt") != "b2" || read(t, a.ID, 3, "a.txt") != "a2" {
		t.Fatalf("a matching publish: %v", err)
	}
	_, err = PublishPage(Publish{ID: a.ID, Files: map[string][]byte{"b.txt": []byte("b3"), "c.txt": []byte("c"), "a.txt": nil},
		IfMatch: map[string]*string{"b.txt": sum("b1"), "c.txt": nil, "a.txt": sum("a1")}})
	var fc *FileConflict
	if !errors.As(err, &fc) || !errors.Is(err, ErrConflict) || fc.Newest != 3 || len(fc.Paths) != 2 {
		t.Fatalf("a mismatch: %v %+v", err, fc)
	}
	if fc.Paths[0].Path != "a.txt" || *fc.Paths[0].Actual != *sum("a2") || fc.Paths[1].Path != "b.txt" || *fc.Paths[1].Expected != *sum("b1") || *fc.Paths[1].Actual != *sum("b2") {
		t.Fatalf("the paths: %+v", fc.Paths)
	}
	if c, _ := Get(a.ID); c.Latest().N != 3 {
		t.Fatalf("the refused publish was written: %+v", c.Latest())
	}
}

// Each new version is told to the artifact's watchers.
func TestPublishTellsTheVersion(t *testing.T) {
	sandbox(t)
	a, _ := PublishPage(Publish{Page: []byte("p")})
	ch, stop := Watch(a.ID)
	defer stop()
	if _, err := PublishPage(Publish{ID: a.ID, Page: []byte("q")}); err != nil {
		t.Fatal(err)
	}
	select {
	case c := <-ch:
		if c.Version != 2 || c.Paths != nil && len(c.Paths) > 0 {
			t.Fatalf("told: %+v", c)
		}
	default:
		t.Fatal("the version wasn't told")
	}
}
