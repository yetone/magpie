package artifact

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact/linktest"
)

// drafted is a visitor's thread on a page with one file, with an agent's
// change to it made and not used.
func drafted(t *testing.T, site *linktest.Site) (a *Artifact, link, tid string) {
	t.Helper()
	a, link = invited(t, site)
	tid = site.Say(link, "", "Ada", "Two, please")
	pull(a)
	if err := KeepDraft(a.ID, tid, "claude", "Two now.", 1, []FileEdit{{OldStr: "one", NewStr: "two"}}); err != nil {
		t.Fatal(err)
	}
	return a, link, tid
}

func missing(err error) bool {
	var e *CommentError
	return errors.As(err, &e) && e.Code == "not_found"
}

func pageOf(t *testing.T, a *Artifact) string {
	t.Helper()
	where, _, err := File(a.ID, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(where)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func threadListed(t *testing.T, a *Artifact, tid string) ListedThread {
	t.Helper()
	a, err := Get(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	ts, _, err := ListAll(a, a.Latest().N)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(ts, func(th ListedThread) bool { return th.ID == tid })
	if i < 0 {
		t.Fatalf("not listed: %+v", ts)
	}
	return ts[i]
}

// A change made for a visitor is no version until the owner uses the one
// they were shown, and the link shows it only once they put it there.
func TestDraftUsedAsShown(t *testing.T) {
	sandbox(t)
	site := linktest.New(t)
	a, _, tid := drafted(t, site)
	if th := threadListed(t, a, tid); th.Draft == nil || !th.Draft.Changes || th.Draft.Said != "Two now." || th.Run == nil || th.Run.State != "done" {
		t.Fatalf("made: %+v %+v", th.Run, th.Draft)
	}
	if now, _ := Get(a.ID); len(now.Versions) != 1 || strings.Contains(pageOf(t, a), "two") {
		t.Fatal("it is a version already")
	}
	d, err := ReadDraft(a.ID, tid)
	if err != nil || d.Version != 1 || !strings.Contains(string(d.Files[Page]), "<p>two") {
		t.Fatalf("shown: %+v %v", d, err)
	}

	// another change in its place since it was shown
	if err := KeepDraft(a.ID, tid, "claude", "", 1, []FileEdit{{OldStr: "one", NewStr: "three"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := UseDraft(a.ID, tid, d.Sum); !errors.Is(err, ErrDraftOld) {
		t.Errorf("a change that wasn't shown: %v", err)
	}
	// a page that went on: the same words changed in another version
	if d, err = ReadDraft(a.ID, tid); err != nil {
		t.Fatal(err)
	}
	if _, err := PublishPage(Publish{ID: a.ID, Page: []byte("<!doctype html><body><p>one<script src=x></script>")}); err != nil {
		t.Fatal(err)
	}
	if _, err := UseDraft(a.ID, tid, d.Sum); !errors.Is(err, ErrDraftOld) {
		t.Errorf("a change shown on another version: %v", err)
	}
	if d, err = ReadDraft(a.ID, tid); err != nil || d.Version != 2 {
		t.Fatalf("shown again: %+v %v", d, err)
	}
	if now, _ := Get(a.ID); len(now.Versions) != 2 {
		t.Fatalf("%d versions", len(now.Versions))
	}
	if a, err = UseDraft(a.ID, tid, d.Sum); err != nil || a.Latest().N != 3 || !a.Latest().Asked || !strings.Contains(pageOf(t, a), "<p>three<script") {
		t.Fatalf("used: %v %+v", err, a)
	}
	if th := threadListed(t, a, tid); th.Draft != nil || th.Run == nil || th.Run.Version != 3 {
		t.Errorf("used: %+v %+v", th.Run, th.Draft)
	}
	if _, err := ReadDraft(a.ID, tid); !missing(err) {
		t.Errorf("there is a change yet: %v", err)
	}

	// a page past the place the change was in
	if err := KeepDraft(a.ID, tid, "claude", "", 3, []FileEdit{{OldStr: "three", NewStr: "four"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := PublishPage(Publish{ID: a.ID, Page: []byte("<!doctype html><body><p>none")}); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadDraft(a.ID, tid); !errors.Is(err, ErrDraftOld) {
		t.Errorf("its place is gone: %v", err)
	}
}

// No ask but the owner's own Update link, of the version they see, puts a
// version a visitor asked for on the link, nor one made after it.
func TestLinkHeldForTheOwner(t *testing.T) {
	sandbox(t)
	site := linktest.New(t)
	a, link, tid := drafted(t, site)
	ctx := context.Background()
	d, err := ReadDraft(a.ID, tid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UseDraft(a.ID, tid, d.Sum); err != nil {
		t.Fatal(err)
	}
	waits := func() int { _, l := listed(t, a); return l.Held }
	asks := map[string]func(context.Context, string) (*Share, error){"share": ShareLatest, "comments": InviteComments}
	for _, after := range []bool{false, true} {
		if after {
			if _, err := PublishPage(Publish{ID: a.ID, Page: []byte("<!doctype html><body><p>my own")}); err != nil {
				t.Fatal(err)
			}
		}
		for name, ask := range asks {
			if _, err := ask(ctx, a.ID); !errors.Is(err, ErrHeld) || strings.Contains(site.Sent(), "<p>two") || strings.Contains(site.Sent(), "my own") {
				t.Fatalf("%s, a version of the owner's after it %v: %v", name, after, err)
			}
		}
	}
	if n := waits(); n != 3 {
		t.Errorf("waits for %d", n)
	}
	if _, err := UpdateLink(ctx, a.ID, 2); !errors.Is(err, ErrConflict) {
		t.Errorf("a version that isn't the newest: %v", err)
	}
	s, err := UpdateLink(ctx, a.ID, 3)
	if err != nil || s.ID != link || s.Version != 3 || s.Comments == nil || !*s.Comments || !strings.Contains(site.Sent(), "my own") {
		t.Fatalf("updated: %+v %v", s, err)
	}
	if n := waits(); n != 0 {
		t.Errorf("waits for %d, updated", n)
	}
	// followed as before
	if _, err := PublishPage(Publish{ID: a.ID, Page: []byte("<!doctype html><body><p>four")}); err != nil {
		t.Fatal(err)
	}
	if s, err := ShareLatest(ctx, a.ID); err != nil || s.Version != 4 {
		t.Errorf("the next version: %+v %v", s, err)
	}
	if err := Unshare(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateLink(ctx, a.ID, 4); err == nil || len(site.Links()) != 0 {
		t.Errorf("a link was made again: %v", err)
	}
}

// A run goes with its thread, and one cut off by magpie's quitting is said
// to have failed.
func TestVisitorRunKept(t *testing.T) {
	sandbox(t)
	site := linktest.New(t)
	a, link, tid := drafted(t, site)
	runs := func() int {
		f, err := readVisitors(a.ID)
		if err != nil {
			t.Fatal(err)
		}
		return len(f.Runs)
	}
	if err := SetVisitorRun(a.ID, tid, &Run{Agent: "claude", State: "working"}); err != nil {
		t.Fatal(err)
	}
	if th := threadListed(t, a, tid); th.Run == nil || th.Draft != nil {
		t.Errorf("sent again: %+v %+v", th.Run, th.Draft)
	}
	was := RunHere
	defer func() { RunHere = was }()
	RunHere = func(string, string) bool { return false }
	if th := threadListed(t, a, tid); th.Run == nil || th.Run.State != "failed" || th.Run.Error == "" {
		t.Errorf("at work nowhere: %+v", th.Run)
	}
	if err := SetVisitorRun(a.ID, tid, nil); err != nil || runs() != 0 || threadListed(t, a, tid).Run != nil {
		t.Errorf("cleared: %v", err)
	}
	if err := SetVisitorRun(a.ID, "none", &Run{Agent: "claude", State: "working"}); !missing(err) || runs() != 0 {
		t.Errorf("a thread that isn't there: %v", err)
	}
	if err := KeepDraft(a.ID, tid, "claude", "", 1, nil); err != nil || runs() != 1 {
		t.Fatal(err)
	}
	if err := DeleteVisitor(context.Background(), a.ID, visitorThread(t, a, tid), ""); err != nil || runs() != 0 {
		t.Errorf("deleted here: %d runs, %v", runs(), err)
	}
	tid = site.Say(link, "", "Bo", "Hi")
	pull(a)
	if err := KeepDraft(a.ID, tid, "claude", "", 1, nil); err != nil {
		t.Fatal(err)
	}
	site.Drop(link)
	os.Remove(filepath.Join(Dir(), a.ID, "visitors.json"))
	if _, err := ReadDraft(a.ID, tid); !missing(err) {
		t.Errorf("no file: %v", err)
	}
}

// What an agent is given of a page for a visitor: its text files, without
// what an endpoint runs.
func TestDraftFiles(t *testing.T) {
	sandbox(t)
	caps, err := ParseCapabilities(json.RawMessage(`{"endpoints":{"openapi":"3.1.0","entry":"run.js","paths":{"/run":{"post":{}}}},"server":{"entry":"reduce.js"}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := PublishPage(Publish{Page: []byte("<!doctype html><body><p>one"), Files: map[string][]byte{
		"a.css": []byte("p{}"), "b.png": {0x89, 'P', 0, 1}, "run.js": []byte("export default 1"), "_Endpoints.js": []byte("export default 1"),
		"reduce.js": []byte("export default 1"), "server.js": []byte("export default 1"),
	}, Capabilities: caps})
	if err != nil {
		t.Fatal(err)
	}
	_, base, files, err := DraftFiles(a.ID)
	if err != nil || base != 1 {
		t.Fatal(base, err)
	}
	if got := slices.Sorted(maps.Keys(files)); !slices.Equal(got, []string{"a.css", Page}) {
		t.Errorf("given %v", got)
	}
	// endpoints it may declare one day would run this one
	a, err = PublishPage(Publish{Page: []byte("<!doctype html><body><p>one"), Files: map[string][]byte{"endpoints.js": []byte("export default 1"), "server.js": []byte("1")}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, files, err = DraftFiles(a.ID); err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(files)); !slices.Equal(got, []string{Page, "server.js"}) {
		t.Errorf("given %v of a page with no server code", got)
	}
}

// What is used is what was shown to the byte, and nothing else of the page
// changes with it. A change to a file that is no text, or isn't there, is
// none.
func TestDraftUsedToTheByte(t *testing.T) {
	sandbox(t)
	site := linktest.New(t)
	a, _, tid := drafted(t, site)
	kept := map[string][]byte{"b.png": {0x89, 'P', 0, 1}, "same.css": []byte("u{}\r\n")}
	given := maps.Clone(kept)
	maps.Copy(given, map[string][]byte{"a.css": []byte("\ufeffp{}\r\nb{}\n\n i{} "), "gone.css": []byte("u{}")})
	if _, err := PublishPage(Publish{ID: a.ID, Files: given}); err != nil {
		t.Fatal(err)
	}
	at := func(name string) []byte {
		t.Helper()
		where, _, err := File(a.ID, 0, name)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(where)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	css := []FileEdit{{Path: "a.css", OldStr: "b{}", NewStr: "b{\u202e}\r"}, {Path: "gone.css", OldStr: "u{}", NewStr: ""}}
	for i, edits := range [][]FileEdit{css, {{OldStr: "one", NewStr: " \r\ntwo\u200b\n"}}} {
		page := at("")
		if err := KeepDraft(a.ID, tid, "claude", "", 2+i, edits); err != nil {
			t.Fatal(err)
		}
		d, err := ReadDraft(a.ID, tid)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			d.Files[Page] = page
			kept["a.css"], kept["gone.css"] = []byte("\ufeffp{}\r\nb{\u202e}\r\n\n i{} "), []byte{}
		} else if kept[Page] = d.Files[Page]; !strings.Contains(string(kept[Page]), "<p> \r\ntwo\u200b\n") {
			t.Fatalf("shown: %q", kept[Page])
		}
		if a, err = UseDraft(a.ID, tid, d.Sum); err != nil || a.Latest().N != 3+i || len(a.Latest().Files) != len(given) {
			t.Fatalf("used: %v %+v", err, a)
		}
		for name, b := range d.Files {
			if name == Page {
				name = ""
			}
			if got := at(name); string(got) != string(b) {
				t.Errorf("%q is %q, shown %q", name, got, b)
			}
		}
		for name, b := range kept {
			if name == Page {
				name = ""
			}
			if got := at(name); string(got) != string(b) {
				t.Errorf("%q is %q, not %q", name, got, b)
			}
		}
	}
	for _, name := range []string{"b.png", "new.js"} {
		if err := KeepDraft(a.ID, tid, "claude", "", 4, []FileEdit{{OldStr: "<p>", NewStr: "<p>x"}, {Path: name, OldStr: "P", NewStr: "Q"}}); err != nil {
			t.Fatal(err)
		}
		if d, err := ReadDraft(a.ID, tid); !errors.Is(err, ErrDraftOld) {
			t.Errorf("%s: %+v %v", name, d, err)
		}
		if _, err := UseDraft(a.ID, tid, ""); !errors.Is(err, ErrDraftOld) {
			t.Errorf("%s, used: %v", name, err)
		}
	}
}
