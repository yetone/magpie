package artifact

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact/linktest"
)

// computers are stores side by side: use makes the one named the store in
// use, with nothing of the last one's still open.
func computers(t *testing.T) (use func(name string)) {
	t.Helper()
	root := sandbox(t)
	return func(name string) {
		CloseDBs()
		dir := filepath.Join(root, name)
		Dir = func() string { return dir }
	}
}

// pageAt is the page at id as a list has it.
func pageAt(t *testing.T, id string) PageHere {
	t.Helper()
	all, failed, err := PagesHere(0)
	if err != nil || len(failed) > 0 {
		t.Fatalf("pages here: %v %v", failed, err)
	}
	for _, p := range all {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no page at %s", id)
	return PageHere{}
}

// shelf is the versions' files on a server, by print.
type shelf map[string][]byte

func (s shelf) put(t *testing.T, id string) PageHere {
	t.Helper()
	p := pageAt(t, id)
	if err := OfferPage(id, p.Goes); err != nil {
		t.Fatal(err)
	}
	for _, print := range p.Listed().Prints {
		if p.Gaps[print] || s[print] != nil {
			continue
		}
		v, err := VersionFile(id, print)
		if err != nil {
			t.Fatal(err)
		}
		if s[print], err = json.Marshal(v); err != nil {
			t.Fatal(err)
		}
		for i := range v.Parts {
			if s[partOn(print, i)], err = VersionPart(id, print, i); err != nil {
				t.Fatal(err)
			}
		}
	}
	return p
}

func partOn(print string, i int) string { return fmt.Sprintf("%s.%d", print, i) }

func (s shelf) get(_ context.Context, print string) (v CarriedVersion, err error) {
	b, ok := s[print]
	if !ok {
		return v, fmt.Errorf("the server has no file of %s", print)
	}
	if err := json.Unmarshal(b, &v); err != nil || v.Parts == 0 {
		return v, err
	}
	return v, v.TakeParts(print, func(i int) ([]byte, error) {
		b, ok := s[partOn(print, i)]
		if !ok {
			return nil, fmt.Errorf("the server has no part %d of %s", i+1, print)
		}
		return b, nil
	})
}

func (s shelf) take(id string, p PageHere) (int, error) {
	return TakePage(context.Background(), id, p.Listed(), p.Gaps, p.Meta, s.get)
}

func (s shelf) mustTake(t *testing.T, id string, p PageHere, want int) {
	t.Helper()
	if n, err := s.take(id, p); err != nil || n != want {
		t.Fatalf("%d versions came, want %d: %v", n, want, err)
	}
}

// file is what version print's own file on the server holds, by content.
func (s shelf) files(t *testing.T, print string) []string {
	t.Helper()
	v, err := s.get(context.Background(), print)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, b := range v.Files {
		out = append(out, string(b))
	}
	slices.Sort(out)
	return out
}

func publish(t *testing.T, p Publish) *Artifact {
	t.Helper()
	a, err := PublishPage(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func mustGet(t *testing.T, id string) *Artifact {
	t.Helper()
	a, err := Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func rawCaps(m map[string]string) Capabilities {
	c := Capabilities{}
	for k, v := range m {
		c[k] = json.RawMessage(v)
	}
	return c
}

// tree is every file under dir, by path, with its content.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if e.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		b, err := os.ReadFile(p)
		out[rel] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

const planPage = "<!doctype html><title>Plan</title><p>"

// A page is the same one on another computer: every version with its number,
// time, label, agent and files, and what it is called. A version's own file
// holds only what no version before it had, and the folder the agent worked
// in stays where it is.
func TestPageCarried(t *testing.T) {
	use := computers(t)
	srv := shelf{}
	s := func(v string) *string { return &v }

	use("a")
	a := publish(t, Publish{
		Page: []byte(planPage + "one"), Files: map[string][]byte{"a/one.txt": []byte("first"), "two.css": []byte("second")},
		Description: "What is next", Label: "draft", Agent: "codex", Cwd: t.TempDir(), Contract: "0.2.110",
		Icon: s("chart"), SessionContext: s("keep it short"), Capabilities: rawCaps(map[string]string{"db": "{}"}),
	})
	publish(t, Publish{ID: a.ID, Page: []byte(planPage + "two"), Agent: "claude"})
	publish(t, Publish{ID: a.ID, Files: map[string][]byte{"three.txt": []byte("first"), "two.css": nil}, Agent: "claude"})
	yes, folder := true, "Work"
	if _, err := SetMeta(a.ID, MetaPatch{Folder: &folder, Pinned: &yes}); err != nil {
		t.Fatal(err)
	}
	was := mustGet(t, a.ID)
	p := srv.put(t, a.ID)
	if len(p.Prints) != 3 || p.Goes != 3 || len(p.Gaps) > 0 || p.ID != a.ID || p.Of != a.ID {
		t.Fatalf("listed as %+v", p)
	}
	for i, want := range [][]string{{planPage + "one", "first", "second"}, {planPage + "two"}, nil} {
		if got := srv.files(t, p.Prints[i]); !slices.Equal(got, want) {
			t.Errorf("version %d's file holds %q, want %q", i+1, got, want)
		}
	}

	use("b")
	srv.mustTake(t, a.ID, p, 3)
	got := mustGet(t, a.ID)
	if got.Title != was.Title || got.Description != was.Description || got.Icon != "chart" || got.Folder != "Work" || got.SessionContext != "keep it short" || got.Pinned || got.Archived ||
		!got.Created.Equal(was.Created) || !got.Updated.Equal(was.Versions[2].At) {
		t.Errorf("came as %+v, was %+v", got, was)
	}
	for i, v := range was.Versions {
		g := got.Versions[i]
		if v.Cwd = ""; !reflect.DeepEqual(g, v) {
			t.Errorf("version %d came as\n%+v\nwas\n%+v", v.N, g, v)
		}
	}
	for n, want := range map[int]map[string]string{
		1: {Page: planPage + "one", "a/one.txt": "first", "two.css": "second"},
		2: {Page: planPage + "two", "a/one.txt": "first", "two.css": "second"},
		3: {Page: planPage + "two", "a/one.txt": "first", "three.txt": "first"},
	} {
		for name, body := range want {
			if b := read(t, a.ID, n, name); b != body {
				t.Errorf("version %d's %s came as %q, want %q", n, name, b, body)
			}
		}
	}
	there := pageAt(t, a.ID)
	if !slices.Equal(there.Prints, p.Prints) || there.Goes != 3 || there.Offered != 3 || there.Meta != p.Meta {
		t.Errorf("listed there as %+v, here %+v", there, p)
	}
	srv.mustTake(t, a.ID, p, 0)

	// on from there, and back
	publish(t, Publish{ID: a.ID, Page: []byte(planPage + "four"), Agent: "gemini"})
	p = srv.put(t, a.ID)
	use("a")
	srv.mustTake(t, a.ID, p, 1)
	got = mustGet(t, a.ID)
	if len(got.Versions) != 4 || got.Latest().N != 4 || got.Latest().Agent != "gemini" || read(t, a.ID, 4, Page) != planPage+"four" || read(t, a.ID, 4, "three.txt") != "first" {
		t.Errorf("back as %+v", got.Latest())
	}
	if !got.Pinned || got.Versions[0].Cwd == "" {
		t.Errorf("what this computer keeps went: pinned %v, folder %q", got.Pinned, got.Versions[0].Cwd)
	}
}

// A version too big to go is on its own computer only, and the ones after it
// are whole without it: the next holds what only it had. On the other
// computer the numbers stay, with that one missing.
func TestPageCarriedOverAGap(t *testing.T) {
	use := computers(t)
	was := MaxCarried
	MaxCarried = 110
	t.Cleanup(func() { MaxCarried = was })
	srv := shelf{}
	x, y := strings.Repeat("x", 60), strings.Repeat("y", 60)

	use("a")
	a := publish(t, Publish{Page: []byte(planPage + "1")})
	publish(t, Publish{ID: a.ID, Files: map[string][]byte{"x": []byte(x), "y": []byte(y)}})
	publish(t, Publish{ID: a.ID, Page: []byte(planPage + "3"), Files: map[string][]byte{"y": nil}})
	first := publish(t, Publish{Page: []byte(planPage + "big"), Files: map[string][]byte{"x": []byte(x), "y": []byte(y)}})
	publish(t, Publish{ID: first.ID, Files: map[string][]byte{"y": nil}})
	p, q := srv.put(t, a.ID), srv.put(t, first.ID)
	if len(p.Gaps) != 1 || !p.Gaps[p.Prints[1]] || p.Goes != 3 {
		t.Fatalf("listed as %+v", p)
	}
	if got := srv.files(t, p.Prints[2]); !slices.Equal(got, []string{planPage + "3", x}) {
		t.Errorf("the version after holds %q", got)
	}

	use("b")
	srv.mustTake(t, a.ID, p, 2)
	got := mustGet(t, a.ID)
	if len(got.Versions) != 2 || got.Versions[0].N != 1 || got.Versions[1].N != 3 || read(t, a.ID, 3, "x") != x {
		t.Fatalf("came as %+v", got.Versions)
	}
	srv.mustTake(t, first.ID, q, 1)
	if got := mustGet(t, first.ID); len(got.Versions) != 1 || got.Versions[0].N != 2 || read(t, first.ID, 2, Page) != planPage+"big" {
		t.Errorf("one whose first is too big came as %+v", got.Versions)
	}
	if there := pageAt(t, a.ID); !slices.Equal(there.Prints, p.Prints) || !maps.Equal(there.Gaps, p.Gaps) {
		t.Errorf("listed there as %+v, here %+v", there, p)
	}
	if _, err := VersionFile(a.ID, p.Prints[1]); !errors.Is(err, ErrNotFound) {
		t.Errorf("a file of the version it doesn't have: %v", err)
	}
	publish(t, Publish{ID: a.ID, Page: []byte(planPage + "4")})
	p = srv.put(t, a.ID)

	use("a")
	srv.mustTake(t, a.ID, p, 1)
	if v := mustGet(t, a.ID).Latest(); v.N != 4 || read(t, a.ID, 4, "x") != x {
		t.Errorf("the next is %+v", v)
	}
	// the newest is too big: the page goes as it was before
	publish(t, Publish{ID: a.ID, Files: map[string][]byte{"p": []byte(x + "p"), "q": []byte(y + "q")}})
	p = srv.put(t, a.ID)
	if len(p.Prints) != 5 || p.Goes != 4 || len(p.Listed().Prints) != 4 {
		t.Errorf("the newest too big: listed as %+v", p)
	}
	publish(t, Publish{ID: a.ID, Files: map[string][]byte{"p": nil}})
	if p = srv.put(t, a.ID); p.Goes != 6 {
		t.Errorf("small enough again: %d of 6 go", p.Goes)
	}
	use("b")
	srv.mustTake(t, a.ID, p, 1)
	if v := mustGet(t, a.ID).Latest(); v.N != 6 || read(t, a.ID, 6, "q") != y+"q" {
		t.Errorf("the one after is %+v", v)
	}
}

// A version a visitor asked for waits for Update link on every computer: a
// link the page is shared at from another one stays where it is too, also
// where that version was too big to come and only the next one did.
func TestPageCarriedWaitsForUpdateLink(t *testing.T) {
	for _, big := range []bool{false, true} {
		t.Run(fmt.Sprintf("too big %v", big), func(t *testing.T) {
			use := computers(t)
			site := linktest.New(t)
			ctx := context.Background()
			was := MaxCarried
			MaxCarried = 110
			t.Cleanup(func() { MaxCarried = was })
			srv := shelf{}

			use("a")
			a := publish(t, Publish{Page: []byte(planPage + "one")})
			p := srv.put(t, a.ID)
			use("b")
			srv.mustTake(t, a.ID, p, 1)
			if s, err := ShareLatest(ctx, a.ID); err != nil || s.Version != 1 {
				t.Fatalf("shared: %+v %v", s, err)
			}
			use("a")
			publish(t, Publish{ID: a.ID, Page: []byte(planPage + "two")})
			p = srv.put(t, a.ID)
			use("b")
			srv.mustTake(t, a.ID, p, 1)
			if s, err := ShareLatest(ctx, a.ID); err != nil || s.Version != 2 {
				t.Fatalf("a version nobody asked for: %+v %v", s, err)
			}

			use("a")
			ask := Publish{ID: a.ID, Page: []byte(planPage + "wanted"), Asked: true}
			if big {
				ask.Files = map[string][]byte{"x": []byte(strings.Repeat("x", 60)), "y": []byte(strings.Repeat("y", 60))}
			}
			publish(t, ask)
			next := Publish{ID: a.ID, Label: "next"}
			if big {
				next.Files = map[string][]byte{"y": nil}
			} else {
				next.Files = map[string][]byte{"z": []byte("z")}
			}
			publish(t, next)
			p = srv.put(t, a.ID)
			if p.Goes != 4 || p.Gaps[p.Prints[2]] != big {
				t.Fatalf("listed as %+v", p)
			}
			use("b")
			srv.mustTake(t, a.ID, p, 4-2-len(p.Gaps))
			if s, err := ShareLatest(ctx, a.ID); !errors.Is(err, ErrHeld) || strings.Contains(site.Sent(), "wanted") {
				t.Fatalf("put on the link by itself: %+v %v", s, err)
			}
			if s, err := Shared(a.ID); err != nil || s == nil || s.Version != 2 {
				t.Fatalf("the link shows %+v %v", s, err)
			}
			if v := mustGet(t, a.ID).Version(2); v.Title != "Plan" {
				t.Errorf("the version on the link has the title %q", v.Title)
			}
			if s, err := UpdateLink(ctx, a.ID, 4); err != nil || s.Version != 4 || !strings.Contains(site.Sent(), "wanted") {
				t.Fatalf("Update link: %+v %v", s, err)
			}
			publish(t, Publish{ID: a.ID, Page: []byte(planPage + "five")})
			if s, err := ShareLatest(ctx, a.ID); err != nil || s.Version != 5 {
				t.Errorf("the one after: %+v %v", s, err)
			}
		})
	}
}

// What doesn't come whole, or isn't what a magpie publishes, changes
// nothing: the page stays as it was, and one that wasn't here still isn't.
func TestTakePageRefuses(t *testing.T) {
	use := computers(t)
	srv := shelf{}
	use("a")
	a := publish(t, Publish{Page: []byte(planPage + "one"), Files: map[string][]byte{"one.txt": []byte("first")}})
	p := srv.put(t, a.ID)
	v1 := p.Prints[0]
	of, page := a.ID, []byte(planPage+"two")
	use("b")
	srv.mustTake(t, a.ID, p, 1)
	root := filepath.Dir(Dir())
	was := tree(t, root)

	type version struct {
		record
		files map[string][]byte
		raw   func([]byte) []byte
	}
	put := func(v *version, name string, body []byte) {
		f := carriedFile{Path: name, SHA: shaOf(body), Size: int64(len(body))}
		v.files[f.SHA] = body
		if name == "" {
			v.Page = f
		} else {
			v.Files = append(v.Files, f)
		}
	}
	named := func(names ...string) func(*version) {
		return func(v *version) {
			for _, n := range names {
				put(v, n, []byte("x"))
			}
		}
	}
	for name, spoil := range map[string]func(*version){
		"nothing wrong":                    nil,
		"other than its name says":         func(v *version) { v.raw = func(b []byte) []byte { return append(b, ' ') } },
		"not a record":                     func(v *version) { v.raw = func([]byte) []byte { return []byte("null and void") } },
		"a file missing":                   func(v *version) { put(v, "two.txt", []byte("x")); delete(v.files, v.Files[0].SHA) },
		"the page missing":                 func(v *version) { v.files = nil },
		"a file cut short":                 func(v *version) { put(v, "two.txt", []byte("whole")); v.files[v.Files[0].SHA] = []byte("who") },
		"another size":                     func(v *version) { put(v, "two.txt", []byte("x")); v.Files[0].Size = 2 },
		"a size below nothing":             func(v *version) { put(v, "two.txt", []byte("x")); v.Files[0].Size = -1 },
		"another page's":                   func(v *version) { v.Of = newID() },
		"another version before":           func(v *version) { v.Parent = fakePrint("other") },
		"a file of a version never listed": func(v *version) { put(v, "two.txt", []byte("x")); v.Files[0].In = fakePrint("other") },
		"a file the version before hasn't": func(v *version) {
			put(v, "two.txt", []byte("x"))
			v.Files[0].In = v.Parent
			delete(v.files, v.Files[0].SHA)
		},
		"a number no page gets to":         func(v *version) { v.N = 1 << 30 },
		"a page with a name":               func(v *version) { v.Page.Path = "page.html" },
		"a page that isn't text":           func(v *version) { put(v, "", []byte{0xff, 0xfe}) },
		"above the folder":                 named("../two.txt"),
		"above the folder, further in":     named("a/../../two.txt"),
		"from the root":                    named("/two.txt"),
		"from a drive":                     named("C:/two.txt"),
		"with a backslash":                 named(`a\two.txt`),
		"hidden":                           named(".two"),
		"in a hidden folder":               named(".git/config"),
		"the page's own":                   named(Page),
		"the runtime's":                    named("_api/two.txt"),
		"not as published":                 named("a//two.txt"),
		"with a line break":                named("two\n.txt"),
		"no name":                          func(v *version) { put(v, "x", []byte("x")); v.Files[0].Path = "" },
		"the same name twice":              named("two.txt", "two.txt"),
		"out of order":                     named("b.txt", "a.txt"),
		"a file that is a folder too":      named("a", "a/b"),
		"a folder and a file, one between": named("a", "a-b", "a/c"),
		"more files than a page may have": func(v *version) {
			for i := range MaxFiles + 1 {
				put(v, fmt.Sprintf("f%04d", i), []byte("x"))
			}
		},
		"bigger than a file may be": func(v *version) { put(v, "two.txt", []byte("x")); v.Files[0].Size = MaxFile + 1 },
	} {
		// after the version here, and as the first of a page that isn't here
		for _, before := range [][]string{{v1}, nil} {
			v := &version{record: record{Of: of, N: len(before) + 1, At: time.Now().UTC()}, files: map[string][]byte{}}
			id := of
			if before == nil {
				id = newID()
				v.Of = id
			} else {
				v.Parent = v1
			}
			put(v, "", page)
			made := v.Of
			if spoil != nil {
				spoil(v)
			}
			b, err := json.Marshal(v.record)
			if err != nil {
				t.Fatal(err)
			}
			print := printOf(b)
			if v.raw != nil {
				if b = v.raw(b); name == "not a record" {
					print = printOf(b)
				}
			}
			get := func(context.Context, string) (CarriedVersion, error) {
				return CarriedVersion{Record: b, Files: v.files}, nil
			}
			n, err := TakePage(context.Background(), id, Line{Of: made, Prints: append(slices.Clone(before), print)}, nil, PageMeta{Title: "x"}, get)
			if spoil == nil {
				if err != nil || n != 1 {
					t.Fatalf("a good one: %d came, %v", n, err)
				}
				if before == nil {
					os.RemoveAll(folder(id))
				} else {
					was = tree(t, root) // it has two versions from here on
					v1 = p.Prints[0]
				}
				continue
			}
			if err == nil || n != 0 {
				t.Errorf("%s (after %d versions): %d came, no error", name, len(before), n)
			}
		}
		if spoil == nil {
			// back to one version, for the others to come after
			os.RemoveAll(folder(of))
			srv.mustTake(t, of, p, 1)
			was = tree(t, root)
			continue
		}
		now := tree(t, root)
		for f, b := range now {
			if o, ok := was[f]; !ok {
				t.Errorf("%s: left %s behind", name, f)
			} else if o != b {
				t.Errorf("%s: changed %s", name, f)
			}
		}
		for f := range was {
			if _, ok := now[f]; !ok {
				t.Errorf("%s: %s is gone", name, f)
			}
		}
		was = now
	}

	// a list that names what no magpie makes is refused before anything is
	// asked for
	for _, l := range []Line{{Of: "../x", Prints: []string{v1}}, {Of: of, Prints: []string{"../../x"}}} {
		asked := false
		if _, err := TakePage(context.Background(), of, l, nil, PageMeta{}, func(context.Context, string) (CarriedVersion, error) {
			asked = true
			return CarriedVersion{}, errors.New("asked")
		}); err == nil || asked {
			t.Errorf("%+v: %v, asked %v", l, err, asked)
		}
	}
}

// The versions before one that doesn't come whole are there; what is
// published here while another's version is on its way is kept, and that one
// waits.
func TestTakePagePartly(t *testing.T) {
	use := computers(t)
	srv := shelf{}
	use("a")
	a := publish(t, Publish{Page: []byte(planPage + "1")})
	publish(t, Publish{ID: a.ID, Page: []byte(planPage + "2")})
	publish(t, Publish{ID: a.ID, Page: []byte(planPage + "3")})
	p := srv.put(t, a.ID)
	third := srv[p.Prints[2]]
	delete(srv, p.Prints[2])

	use("b")
	if n, err := srv.take(a.ID, p); n != 2 || err == nil {
		t.Fatalf("%d came: %v", n, err)
	}
	if got := mustGet(t, a.ID); got.Latest().N != 2 || read(t, a.ID, 2, Page) != planPage+"2" {
		t.Fatalf("the page is at %+v", got.Latest())
	}
	srv[p.Prints[2]] = third
	n, err := TakePage(context.Background(), a.ID, p.Listed(), nil, p.Meta, func(ctx context.Context, print string) (CarriedVersion, error) {
		publish(t, Publish{ID: a.ID, Page: []byte(planPage + "mine")})
		return srv.get(ctx, print)
	})
	if n != 0 || !errors.Is(err, ErrPageChanged) {
		t.Fatalf("over a version published meanwhile: %d came, %v", n, err)
	}
	if got := mustGet(t, a.ID); len(got.Versions) != 3 || read(t, a.ID, 3, Page) != planPage+"mine" {
		t.Errorf("the page is %+v", got.Versions)
	}
	if _, err := srv.take(a.ID, p); !errors.Is(err, ErrPageChanged) {
		t.Errorf("another line than the one here: %v", err)
	}
}

// What the page at an address had before it was deleted, when the delete was
// cut short, is not the one's that comes there.
func TestTakePageStartsWithNothing(t *testing.T) {
	use := computers(t)
	srv := shelf{}
	use("a")
	a := publish(t, Publish{Page: []byte(planPage + "1")})
	p := srv.put(t, a.ID)
	use("b")
	srv.mustTake(t, a.ID, p, 1)
	fillPage(t, a.ID)
	if err := os.Remove(filepath.Join(folder(a.ID), metaName)); err != nil {
		t.Fatal(err)
	}
	srv.mustTake(t, a.ID, p, 1)
	startsEmpty(t, a.ID)
}

// Every capability magpie knows, and every setting of the ones that go, is
// either carried or said here to stay: a new one stays until somebody
// decides.
func TestCarriedCapsAreNamed(t *testing.T) {
	stay := []string{
		"artifact", "assets", "call", "camera", "comments", "desktop", "dictation", "downloads", "embed", "files",
		"geolocation", "mcp", "microphone", "midi", "motion", "network", "notifications", "paste", "reads", "sample",
		"screenshare", "self", "session", "speech", "trace", "tts", "ui",
	}
	for _, name := range capabilityNames {
		if _, goes := carriedCaps[name]; goes == slices.Contains(stay, name) {
			t.Errorf("%s: say whether it goes with a page to the user's other computers", name)
		}
	}
	configs := map[string]any{"db": DBConfig{}, "endpoints": EndpointsConfig{}, "room": RoomConfig{}, "server": ServerConfig{}, "user": UserConfig{}}
	staySettings := []string{"endpoints.schedules"}
	for name, keys := range carriedCaps {
		if configs[name] == nil {
			t.Errorf("%s: name its config here", name)
			continue
		}
		var all []string
		for f := range reflect.TypeOf(configs[name]).Fields() {
			key, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			all = append(all, key)
			if slices.Contains(keys, key) == slices.Contains(staySettings, name+"."+key) {
				t.Errorf("%s.%s: say whether it goes with a page to the user's other computers", name, key)
			}
		}
		for _, k := range keys {
			if !slices.Contains(all, k) {
				t.Errorf("%s has no setting %s", name, k)
			}
		}
	}
	for _, name := range []string{"one-from-a-later-magpie", "mcp"} {
		if c, left := carriedOf(rawCaps(map[string]string{name: "{}"})); len(c) > 0 || !slices.Equal(left, []string{name}) {
			t.Errorf("%s: goes as %v, left %v", name, c, left)
		}
	}
	if c, left := carriedOf(rawCaps(map[string]string{"db": `{"rules":[],"later":1}`})); string(c["db"]) != `{"rules":[]}` || !slices.Equal(left, []string{"db.later"}) {
		t.Errorf("a setting of a later magpie: goes as %s, left %v", c["db"], left)
	}
}

// jsonKeys are the names of T's fields as they are written.
func jsonKeys[T any]() []string {
	var out []string
	for f := range reflect.TypeFor[T]().Fields() {
		key, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		out = append(out, key)
	}
	slices.Sort(out)
	return out
}

// What goes to the other computers is a list of what does. A field added to a
// page or a version stays behind until it is said here that it goes, and
// nothing in the page's folder goes that no version has as its file: who may
// open the page on this computer's network, a shared link's token.
func TestPageCarriesOnlyWhatIsNamed(t *testing.T) {
	for _, l := range []struct {
		name        string
		all         []string
		goes, stays []string
	}{
		{"a page's meta.json", jsonKeys[Artifact](),
			[]string{"description", "folder", "icon", "sessionContext", "title", "versions"},
			[]string{"archived", "created", "id", "pinned", "updated"}},
		{"a version of meta.json", jsonKeys[Version](),
			[]string{"agent", "asked", "at", "capabilities", "contract", "files", "label", "left", "n"},
			[]string{"cwd", "filesDir", "size", "title"}},
		{"what a page is called on the server", jsonKeys[PageMeta](),
			[]string{"description", "folder", "icon", "rev", "sessionContext", "title"}, nil},
		{"a version on the server", jsonKeys[record](),
			[]string{"agent", "asked", "at", "caps", "contract", "files", "label", "left", "n", "of", "page", "parent"}, nil},
		{"a file of a version on the server", jsonKeys[carriedFile](), []string{"in", "path", "sha", "size"}, nil},
		{"a version's file on the server", jsonKeys[CarriedVersion](), []string{"files", "part", "parts", "record"}, []string{"-"}},
		{"a line on the server", jsonKeys[Line](), []string{"line", "of"}, nil},
	} {
		if named := slices.Sorted(slices.Values(slices.Concat(l.goes, l.stays))); !slices.Equal(l.all, named) {
			t.Errorf("%s has %v, and named here are %v: say whether each goes to the user's other computers, and keep back what is about this one", l.name, l.all, named)
		}
	}
}

// compactCaps are caps as they are written, without meta.json's indents.
func compactCaps(t *testing.T, caps Capabilities) Capabilities {
	t.Helper()
	out := Capabilities{}
	for name, raw := range caps {
		var b bytes.Buffer
		if err := json.Compact(&b, raw); err != nil {
			t.Fatal(err)
		}
		out[name] = b.Bytes()
	}
	return out
}

// A page comes without what reaches something of the computer it was made
// on, and says so. What it was given here since, it keeps with the next
// version from there.
func TestPageCarriedWithoutWhatItMayReach(t *testing.T) {
	use := computers(t)
	srv := shelf{}
	project := t.TempDir()
	all := map[string]string{
		"db": `{}`, "mcp": `{"servers":["linear"]}`, "sample": `{}`, "files": `{}`,
		"endpoints": `{"entry":"api.js","schedules":[{"name":"daily"}]}`,
	}
	use("a")
	a := publish(t, Publish{Page: []byte(planPage + "1"), Capabilities: rawCaps(all), Cwd: project})
	p := srv.put(t, a.ID)
	for _, b := range srv {
		if bytes.Contains(b, []byte(project)) {
			t.Error("the folder it reads went with it")
		}
	}

	use("b")
	srv.mustTake(t, a.ID, p, 1)
	v := mustGet(t, a.ID).Latest()
	if want := rawCaps(map[string]string{"db": `{}`, "endpoints": `{"entry":"api.js"}`}); !reflect.DeepEqual(compactCaps(t, v.Capabilities), want) || v.FilesDir != "" || v.Cwd != "" {
		t.Errorf("came with %s, folder %q", v.Capabilities, v.FilesDir)
	}
	if want := []string{"endpoints.schedules", "files", "mcp", "sample"}; !slices.Equal(v.Left, want) {
		t.Errorf("says it was left without %v, want %v", v.Left, want)
	}
	// published on without a word on them, the next version is left without
	// them too, and is not taken there for one that gave them up
	publish(t, Publish{ID: a.ID, Page: []byte(planPage + "2")})
	if v := mustGet(t, a.ID).Latest(); !slices.Equal(v.Left, []string{"endpoints.schedules", "files", "mcp", "sample"}) {
		t.Errorf("the next one says %v", v.Left)
	}
	p = srv.put(t, a.ID)

	use("a")
	srv.mustTake(t, a.ID, p, 1)
	v = mustGet(t, a.ID).Latest()
	if v.Capabilities["mcp"] == nil || v.Capabilities["sample"] == nil || v.FilesDir != project || !strings.Contains(string(v.Capabilities["endpoints"]), "daily") || len(v.Left) > 0 {
		t.Errorf("back where it was made: %s, folder %q, left %v", v.Capabilities, v.FilesDir, v.Left)
	}
	// it gives one up, which the other never had: nothing there comes of it
	caps := rawCaps(all)
	delete(caps, "sample")
	caps["mcp"] = json.RawMessage(`{"servers":["linear","mail"]}`)
	publish(t, Publish{ID: a.ID, Page: []byte(planPage + "3"), Capabilities: caps, Cwd: project})
	p = srv.put(t, a.ID)

	use("b")
	own := rawCaps(map[string]string{"db": `{}`, "mcp": `{"servers":["notes"]}`})
	// what was given here before that came
	b := mustGet(t, a.ID)
	b.Latest().Capabilities = own
	if err := writeMeta(b); err != nil {
		t.Fatal(err)
	}
	srv.mustTake(t, a.ID, p, 1)
	v = mustGet(t, a.ID).Latest()
	if string(compactCaps(t, v.Capabilities)["mcp"]) != `{"servers":["notes"]}` || v.Capabilities["files"] != nil || !slices.Equal(v.Left, []string{"endpoints.schedules", "files"}) {
		t.Errorf("came with %s, left %v", v.Capabilities, v.Left)
	}
}

// A page deleted on another computer goes; one that has something of its own
// here, or a shared link, is archived, once, and is back with a new version.
func TestPageAway(t *testing.T) {
	use := computers(t)
	srv := shelf{}
	use("a")
	a := publish(t, Publish{Page: []byte(planPage + "1"), Capabilities: rawCaps(map[string]string{"db": "{}"})})
	p := srv.put(t, a.ID)
	last := p.Prints[0]
	for name, own := range map[string]func(){
		"nothing": func() {},
		"a document": func() {
			db, err := OpenDB(a.ID, 0, Viewer{Agent: true})
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Set("votes/one", map[string]any{"n": 1}); err != nil {
				t.Fatal(err)
			}
		},
		"an upload": func() {
			if _, err := UploadAsset(a.ID, png, "image/png"); err != nil {
				t.Fatal(err)
			}
		},
		"a comment": func() {
			if _, err := StartThread(a.ID, NewThread{Text: "bigger", Author: "me", Version: 1}); err != nil {
				t.Fatal(err)
			}
		},
		"a secret": func() {
			if _, err := SetEndpointEnv(a.ID, map[string]string{"KEY": "v"}); err != nil {
				t.Fatal(err)
			}
		},
		"a shared link": func() {
			if err := writeShare(a.ID, &Share{ID: "s", URL: "https://magpieusercontent.com/s", Token: "t", Version: 1}); err != nil {
				t.Fatal(err)
			}
		},
		"a link on the local network": func() { lanPut(t, a.ID, LANShare{ID: "l", Token: "lan", Upto: 1}, 0) },
		"a visitor's comment, its link stopped": func() {
			if err := changeVisitors(a.ID, func(f *visitorsFile) bool {
				f.Threads = append(f.Threads, Thread{ID: "v", Link: "l", Comments: []Comment{{ID: "c", Author: "Ada", Text: "bigger"}}})
				return true
			}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		use(name)
		srv.mustTake(t, a.ID, p, 1)
		own()
		if err := PageAway(a.ID, fakePrint("another")); !errors.Is(err, ErrPageChanged) {
			t.Errorf("%s: removed there before the version here: %v", name, err)
		}
		if err := PageAway(a.ID, last); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := Get(a.ID)
		if name == "nothing" {
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("a page with nothing of its own is still here: %v", err)
			}
			if _, err := os.Lstat(folder(a.ID)); err == nil {
				t.Error("its folder is still here")
			}
			continue
		}
		if err != nil || !got.Archived || !pageAt(t, a.ID).Kept {
			t.Errorf("one with %s: %+v, %v", name, got, err)
			continue
		}
		no := false
		if _, err := SetMeta(a.ID, MetaPatch{Archived: &no}); err != nil {
			t.Fatal(err)
		}
		if err := PageAway(a.ID, last); err != nil || mustGet(t, a.ID).Archived {
			t.Errorf("one with %s, taken out of the archive, is archived again: %v", name, err)
		}
	}

	use("a")
	publish(t, Publish{ID: a.ID, Page: []byte(planPage + "2")})
	p = srv.put(t, a.ID)
	use("a comment")
	yes := true
	if _, err := SetMeta(a.ID, MetaPatch{Archived: &yes}); err != nil {
		t.Fatal(err)
	}
	srv.mustTake(t, a.ID, p, 1)
	if got := mustGet(t, a.ID); got.Archived || pageAt(t, a.ID).Kept {
		t.Error("published to again on the other computer, it is still in the archive")
	}
	if ts, err := Threads(a.ID); err != nil || len(ts) != 1 {
		t.Errorf("its comment: %v %v", ts, err)
	}
	// published to here since it was removed there: it stays
	use("a document")
	publish(t, Publish{ID: a.ID, Page: []byte(planPage + "mine")})
	if err := PageAway(a.ID, last); err != nil && !errors.Is(err, ErrPageChanged) {
		t.Fatal(err)
	}
	if got := mustGet(t, a.ID); got.Archived || len(got.Versions) != 2 {
		t.Errorf("one published to here since: %+v", got)
	}
}

// A page removed here is noted for the computers it was given to, as far as
// it was, and only while the pages sync.
func TestDeleteNoted(t *testing.T) {
	use := computers(t)
	use("a")
	gone := func(on bool) []Line {
		t.Helper()
		_, g, err := CarryPages(on)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	twoOf := func(offered int) (string, PageHere) {
		a := publish(t, Publish{Page: []byte(planPage + newID())})
		publish(t, Publish{ID: a.ID, Page: []byte(planPage + newID())})
		p := pageAt(t, a.ID)
		if err := OfferPage(a.ID, offered); err != nil {
			t.Fatal(err)
		}
		return a.ID, p
	}
	gone(false)
	id, _ := twoOf(2)
	if err := Delete(id); err != nil {
		t.Fatal(err)
	}
	if g := gone(true); len(g) > 0 {
		t.Errorf("noted while the pages don't sync: %v", g)
	}
	id, _ = twoOf(0)
	if err := Delete(id); err != nil {
		t.Fatal(err)
	}
	if g := gone(true); len(g) > 0 {
		t.Errorf("one no other computer was given: %v", g)
	}
	id, p := twoOf(1)
	if err := Delete(id); err != nil {
		t.Fatal(err)
	}
	if g := gone(true); len(g) != 1 || g[0].Of != id || !slices.Equal(g[0].Prints, p.Prints[:1]) {
		t.Errorf("noted as %v, want the first version of %s", g, id)
	}
	if err := OfferPage(id, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("offering a page that is gone: %v", err)
	}
}

// fillPage puts something in every store that is kept by a page's id.
func fillPage(t *testing.T, id string) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a := mustGet(t, id)
	a.Latest().Capabilities = rawCaps(map[string]string{"db": "{}", "server": "{}", "assets": "{}"})
	must(writeMeta(a))
	db, err := OpenDB(id, 0, Viewer{Agent: true})
	must(err)
	must(db.Set("votes/one", map[string]any{"n": 1}))
	_, err = UploadAsset(id, png, "image/png")
	must(err)
	img, err := SaveCommentImage(id, png, "image/png")
	must(err)
	_, err = StartThread(id, NewThread{Text: "bigger", Author: "me", Version: a.Latest().N, Images: []string{img}})
	must(err)
	must(writeShare(id, &Share{ID: "s", URL: "https://magpieusercontent.com/s", Token: "t", Version: 1}))
	me, err := lanComputer()
	must(err)
	must(writeLAN(id, LANShare{ID: "l", Token: "lan", Upto: 1, Computer: me}))
	must(SetDesktopTier(id, DesktopTierFull))
	app, err := DesktopAppDataDir(id)
	must(err)
	must(os.WriteFile(filepath.Join(app, "saved.txt"), []byte("mine"), 0o600))
	_, err = SetEndpointEnv(id, map[string]string{"KEY": "secret"})
	must(err)
	at := time.Now().UTC().Truncate(time.Second)
	appendScheduleLog(id, EndpointScheduleRun{Schedule: "daily", Path: "/x", RanAt: at})
	must(markScheduleRun(id, at, nil, "daily"))
	must(changeVisitors(id, func(f *visitorsFile) bool { f.Share = "s"; return true }))
	_, err = SessionAppend(id, SessionMessage{Role: "user", Text: "hello"})
	must(err)
	_, err = SetCommentWatch(id, true, false, "codex")
	must(err)
	_, err = PutServerFile(id, 0, "state.txt", "", "kept")
	must(err)
	must(os.MkdirAll(RunsDir(id), 0o700))
	must(os.WriteFile(filepath.Join(RunsDir(id), "notes.md"), []byte("run"), 0o600))
}

// kept is what each store has for the page at id, by the store's name: as
// fillPage left it, or empty.
func kept(t *testing.T, id string) map[string]bool {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	docs, _, err := dbTotals(id)
	must(err)
	assets, _, err := Assets(id)
	must(err)
	threads, err := Threads(id)
	must(err)
	images, _ := os.ReadDir(filepath.Join(folder(id), commentImagesDir))
	share, err := Shared(id)
	must(err)
	lan, err := LANShared(id)
	must(err)
	tier, err := GetDesktopTier(id)
	must(err)
	_, appErr := os.Stat(filepath.Join(folder(id), desktopAppDir, "saved.txt"))
	env, err := readEndpointEnvUnlocked(id)
	must(err)
	logs, err := EndpointScheduleLogs(id)
	must(err)
	last, err := scheduleLast(id)
	must(err)
	visitors, err := readVisitors(id)
	must(err)
	said, err := SessionMessages(id, "")
	must(err)
	watch, err := GetCommentWatch(id)
	must(err)
	_, runErr := os.Stat(filepath.Join(RunsDir(id), "notes.md"))
	return map[string]bool{
		"documents": docs == 1, "uploads": len(assets) == 1, "comments": len(threads) == 1, "comment images": len(images) == 1,
		"shared link": share != nil && share.Token == "t", "link on the local network": lan != nil && lan.Token == "lan", "desktop tier": tier == DesktopTierFull, "app data": appErr == nil,
		"secrets": env["KEY"] == "secret", "schedule log": len(logs) == 1, "schedules' last runs": !last["daily"].IsZero(),
		"visitors": visitors.Share == "s", "sessions": len(said) == 1, "watching": watch.Watching, "server state": serverBytes(id) > 0,
		"its agents' runs": runErr == nil,
	}
}

func startsEmpty(t *testing.T, id string) {
	t.Helper()
	for store, has := range kept(t, id) {
		// a run without a folder isn't the page's: RunsDir goes with a move
		if has && store != "its agents' runs" {
			t.Errorf("the page that came to %s has the %s of the one before", id, store)
		}
	}
}

// All that this computer keeps for a page moves with it, and the page that
// comes to its old address has none of it.
func TestMovePage(t *testing.T) {
	use := computers(t)
	srv := shelf{}
	use("a")
	a := publish(t, Publish{Page: []byte(planPage + "1"), Agent: "codex"})
	first := srv.put(t, a.ID)
	use("b")
	srv.mustTake(t, a.ID, first, 1)
	publish(t, Publish{ID: a.ID, Page: []byte(planPage + "theirs"), Agent: "claude"})
	theirs := srv.put(t, a.ID)

	use("a")
	publish(t, Publish{ID: a.ID, Page: []byte(planPage + "mine"), Agent: "claude"})
	fillPage(t, a.ID)
	for store, has := range kept(t, a.ID) {
		if !has {
			t.Fatalf("the test puts nothing in: %s", store)
		}
	}
	mine := pageAt(t, a.ID)
	pageTok, err := PageToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	busy, told := true, ""
	hooks := moveHooks
	t.Cleanup(func() { moveHooks = hooks })
	OnMovePage(func(id string) bool { return busy && id == a.ID }, func(old, id string) { told = old + " " + id })
	to := mine.Line.ID(Marks{mine.Prints[1]: true})
	if err := MovePage(a.ID, to, "Mac mini"); !errors.Is(err, ErrPageBusy) {
		t.Fatalf("moved while in use: %v", err)
	}
	busy = false
	before := tree(t, folder(a.ID))
	if err := MovePage(a.ID, to, "Mac mini"); err != nil {
		t.Fatal(err)
	}
	if told != a.ID+" "+to {
		t.Errorf("told of %q", told)
	}
	if _, err := Get(a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the old address still has it: %v", err)
	}
	for store, has := range kept(t, to) {
		if !has {
			t.Errorf("it moved without its %s", store)
		}
	}
	got := mustGet(t, to)
	if got.ID != to || len(got.Versions) != 2 || read(t, to, 2, Page) != planPage+"mine" {
		t.Errorf("moved as %+v", got)
	}
	if now := pageAt(t, to); !slices.Equal(now.Prints, mine.Prints) || now.Of != a.ID {
		t.Errorf("its line is %+v, was %+v", now.Line, mine.Line)
	}
	after := tree(t, folder(to))
	for f := range before {
		if _, ok := after[f]; !ok && !strings.HasPrefix(f, dataName) {
			t.Errorf("%s didn't go with it", f)
		}
	}
	// and nothing by the old address is left anywhere, but where the page's
	// line and the move itself are kept
	for f, b := range tree(t, Dir()) {
		rel, inPage := strings.CutPrefix(filepath.ToSlash(f), to+"/")
		if f == carryName || inPage && (rel == pageSyncName || strings.HasPrefix(rel, recordsDir+"/")) {
			continue
		}
		if strings.Contains(f, a.ID) || strings.Contains(b, a.ID) {
			t.Errorf("%s is still about the old address", f)
		}
	}

	srv.mustTake(t, a.ID, theirs, 2)
	if read(t, a.ID, 2, Page) != planPage+"theirs" {
		t.Error("the page at the old address isn't theirs")
	}
	startsEmpty(t, a.ID)
	if _, err := os.Lstat(RunsDir(a.ID)); err == nil {
		t.Error("the runs of the page that moved are still at the old address")
	}
	// a tab of the page that moved reaches nothing of the one that came
	if PageTokenOK(a.ID, pageTok) {
		t.Error("the token from before the move holds for the page that came")
	}
	tok, err := PageToken(a.ID)
	if err != nil || !PageTokenOK(a.ID, tok) || PageTokenOK(to, tok) || PageTokenOK(to, pageTok) {
		t.Errorf("a new token: %v", err)
	}
	if err := MovePage(a.ID, to, ""); err == nil || errors.Is(err, ErrPageBusy) {
		t.Errorf("moved onto another page: %v", err)
	}
	if MovedTo(a.ID) != to || MovedTo(to) != "" {
		t.Errorf("moved to %q", MovedTo(a.ID))
	}
}

// A magpie that was stopped in the middle of a move ends it the next time,
// wherever it was.
func TestMoveEndsAfterAStop(t *testing.T) {
	for name, half := range map[string]func(t *testing.T, old, to string){
		"nothing done yet": func(*testing.T, string, string) {},
		"the folder has its new name": func(t *testing.T, old, to string) {
			if err := os.Rename(folder(old), folder(to)); err != nil {
				t.Fatal(err)
			}
		},
		"its runs are still at the old one": func(t *testing.T, old, to string) {
			if err := os.Rename(folder(old), folder(to)); err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(folder(to), metaName)
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, bytes.ReplaceAll(b, []byte(old), []byte(to)), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			sandbox(t)
			a := publish(t, Publish{Page: []byte(planPage + "1"), Agent: "codex"})
			fillPage(t, a.ID)
			line := pageAt(t, a.ID)
			to := line.Line.ID(Marks{line.Prints[0]: true})
			CloseDBs()
			unlock := lock()
			err := changeCarry(func(c *carryState) {
				c.Moving = map[string]PageMoved{a.ID: {To: to, At: time.Now(), Agents: []string{"codex"}}}
			})
			unlock()
			if err != nil {
				t.Fatal(err)
			}
			half(t, a.ID, to)
			if p := pageAt(t, to); !slices.Equal(p.Prints, line.Prints) {
				t.Errorf("its line is %+v, was %+v", p.Line, line.Line)
			}
			for store, has := range kept(t, to) {
				if !has {
					t.Errorf("without its %s", store)
				}
			}
			if _, err := os.Lstat(folder(a.ID)); err == nil {
				t.Error("the old folder is still there")
			}
			c, err := readCarry()
			if err != nil || len(c.Moving) > 0 || c.Moved[a.ID].To != to {
				t.Errorf("noted as %+v, %v", c, err)
			}
		})
	}
}

// Whatever is kept by a page's id is in the page's own folder or in RunsDir,
// which MovePage and Delete take whole.
func TestPageStoresAreInItsFolder(t *testing.T) {
	// what else is made from the store's folder, and isn't one page's
	allowed := []string{
		`return filepath.Join(Dir(), carryName)`, `return filepath.Join(Dir(), runsDir, id)`, `return filepath.Join(Dir(), id)`,
		`return filepath.Join(Dir(), shareConfigName)`, `return filepath.Join(Dir(), lanIndexName)`, `filepath.Join(Dir(), secretName)`, `filepath.Join(Dir(), ".lock")`,
		`filepath.Join(Dir(), "_libs")`, `filepath.Join(Dir(), "_libs", name)`,
		// a version's files on their way here in parts, until it is taken or
		// given up (DropParts): by their record's hash, no page's yet
		`filepath.Join(Dir(), incomingDir, print)`, `filepath.Join(Dir(), incomingDir)`,
		// the gateway's, in the page's folder
		`filepath.Join(artifact.Dir(), artID, "desktop_install.json")`, `filepath.Join(artifact.Dir(), artID, "os-install")`,
	}
	uses := regexp.MustCompile(`\bJoin\((artifact\.)?Dir\(\)`)
	seen := map[string]bool{}
	for _, glob := range []string{"*.go", "../gateway/artifact*.go", "../gui/artifact*.go", "../cli/artifact*.go", "../davsync/pages.go"} {
		files, err := filepath.Glob(glob)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for i, l := range strings.Split(string(b), "\n") {
				if !uses.MatchString(l) {
					continue
				}
				ok := false
				for _, a := range allowed {
					if strings.Contains(l, a) {
						ok, seen[a] = true, true
					}
				}
				if !ok {
					t.Errorf("%s:%d: %s\nIs it kept by a page's id? Then put it in the page's folder, or have MovePage and Delete take it along, and add it here.", f, i+1, strings.TrimSpace(l))
				}
			}
		}
	}
	for _, a := range allowed {
		if !seen[a] {
			t.Errorf("no more in the code: %s", a)
		}
	}
}

// What a page is called follows the last change, the same way on every
// computer, two changes at once included.
func TestTakeMeta(t *testing.T) {
	use := computers(t)
	srv := shelf{}
	title := func(id, s string) {
		t.Helper()
		if _, err := SetMeta(id, MetaPatch{Title: &s}); err != nil {
			t.Fatal(err)
		}
	}
	use("a")
	a := publish(t, Publish{Page: []byte("<!doctype html><p>1"), Title: "Plan"})
	p := srv.put(t, a.ID)
	use("b")
	srv.mustTake(t, a.ID, p, 1)
	title(a.ID, "Plan B")
	b := pageAt(t, a.ID)
	if b.Meta.Rev <= p.Meta.Rev {
		t.Fatalf("a change here is revision %d, after %d", b.Meta.Rev, p.Meta.Rev)
	}
	use("a")
	if err := TakeMeta(a.ID, b.Meta); err != nil || mustGet(t, a.ID).Title != "Plan B" {
		t.Errorf("the title is %q: %v", mustGet(t, a.ID).Title, err)
	}
	if now := pageAt(t, a.ID); now.Meta != b.Meta {
		t.Errorf("listed as %+v, there as %+v", now.Meta, b.Meta)
	}
	if err := TakeMeta(a.ID, p.Meta); err != nil || mustGet(t, a.ID).Title != "Plan B" {
		t.Errorf("an older one put back %q: %v", mustGet(t, a.ID).Title, err)
	}
	// both at once: the same one on both
	title(a.ID, "Plan C")
	c := pageAt(t, a.ID)
	use("b")
	title(a.ID, "Plan D")
	d := pageAt(t, a.ID)
	if err := TakeMeta(a.ID, c.Meta); err != nil {
		t.Fatal(err)
	}
	there := mustGet(t, a.ID).Title
	use("a")
	if err := TakeMeta(a.ID, d.Meta); err != nil {
		t.Fatal(err)
	}
	if here := mustGet(t, a.ID).Title; here != there {
		t.Errorf("%q here and %q there", here, there)
	}
	// changed here, and not looked at since: not written over by one that
	// didn't know
	title(a.ID, "Plan E")
	stale := pageAt(t, a.ID).Meta
	title(a.ID, "Plan F")
	if err := TakeMeta(a.ID, stale); err != nil || mustGet(t, a.ID).Title != "Plan F" {
		t.Errorf("the change made since is now %q: %v", mustGet(t, a.ID).Title, err)
	}
}

// A page that doesn't read is said, by its title when that does, and keeps
// none of the others back.
func TestPagesHereUnread(t *testing.T) {
	sandbox(t)
	good := publish(t, Publish{Page: []byte(planPage + "1")})
	noMeta := publish(t, Publish{Page: []byte(planPage + "2")})
	noLine := publish(t, Publish{Page: []byte("<!doctype html><title>Numbers</title>")})
	for p, body := range map[string]string{filepath.Join(folder(noMeta.ID), metaName): "{", pageSyncPath(noLine.ID): "{"} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	all, failed, err := PagesHere(0)
	if err != nil || len(all) != 1 || all[0].ID != good.ID {
		t.Fatalf("%+v %v", all, err)
	}
	said := map[string]string{}
	for _, f := range failed {
		if f.Err == nil {
			t.Errorf("%s: no reason", f.ID)
		}
		said[f.ID] = f.Title
	}
	if want := map[string]string{noMeta.ID: "", noLine.ID: "Numbers"}; !maps.Equal(said, want) {
		t.Errorf("said %v, want %v", said, want)
	}
}

// An agent that published the page that moved is told once; from then on
// the address is another computer's page, which it hasn't read. One that
// only published there, or not at all, is told nothing.
func TestMovedForToldOnce(t *testing.T) {
	use := computers(t)
	srv := shelf{}
	use("a")
	a := publish(t, Publish{Page: []byte(planPage + "1"), Agent: "gemini"})
	p := srv.put(t, a.ID)
	use("b")
	srv.mustTake(t, a.ID, p, 1)
	publish(t, Publish{ID: a.ID, Page: []byte(planPage + "2"), Agent: "codex"})
	publish(t, Publish{ID: a.ID, Page: []byte(planPage + "3")})
	mine := pageAt(t, a.ID)
	to := mine.Line.ID(Marks{mine.Prints[1]: true})
	if _, ok := MovedFor(a.ID, "codex"); ok {
		t.Error("told before it moved")
	}
	if err := MovePage(a.ID, to, "Mac mini"); err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"gemini", "claude"} {
		if m, ok := MovedFor(a.ID, agent); ok || MovedUnread(a.ID, agent) {
			t.Errorf("%s never published it here, and is told %+v", agent, m)
		}
	}
	for _, agent := range []string{"codex", ""} {
		if MovedUnread(a.ID, agent) {
			t.Errorf("%q: unread before it was told", agent)
		}
		if m, ok := MovedFor(a.ID, agent); !ok || m.To != to || m.By != "Mac mini" {
			t.Errorf("%q is told %+v, %v", agent, m, ok)
		}
		if m, ok := MovedFor(a.ID, agent); ok {
			t.Errorf("%q is told twice: %+v", agent, m)
		}
		if !MovedUnread(a.ID, agent) {
			t.Errorf("%q: the page there now counts as read", agent)
		}
		if err := ReadMoved(a.ID, agent); err != nil || MovedUnread(a.ID, agent) {
			t.Errorf("%q has read it: %v", agent, err)
		}
	}
}

// A page of this computer that names one that moved means that one, where
// it is now; another computer's, and one published since, the page at the
// address.
func TestOwnTarget(t *testing.T) {
	use := computers(t)
	srv := shelf{}
	use("a")
	board := publish(t, Publish{Page: []byte(planPage + "board")})
	from := publish(t, Publish{Page: []byte(planPage + "reads it, there")})
	p, q := srv.put(t, board.ID), srv.put(t, from.ID)
	use("b")
	srv.mustTake(t, board.ID, p, 1)
	srv.mustTake(t, from.ID, q, 1)
	reads := publish(t, Publish{Page: []byte(planPage + "reads it, here")})
	publish(t, Publish{ID: board.ID, Page: []byte(planPage + "mine")})
	mine := pageAt(t, board.ID)
	to := mine.Line.ID(Marks{mine.Prints[1]: true})
	if got := OwnTarget(mustGet(t, reads.ID), 1, board.ID); got != board.ID {
		t.Errorf("before it moved: %s", got)
	}
	old := clock
	clock = func() time.Time { return old().Add(2 * time.Second) }
	t.Cleanup(func() { clock = old })
	if err := MovePage(board.ID, to, ""); err != nil {
		t.Fatal(err)
	}
	clock = func() time.Time { return old().Add(4 * time.Second) }
	publish(t, Publish{ID: reads.ID, Page: []byte(planPage + "reads it, since")})
	for _, c := range []struct {
		id   string
		n    int
		want string
	}{{reads.ID, 1, to}, {reads.ID, 2, board.ID}, {from.ID, 1, board.ID}} {
		if got := OwnTarget(mustGet(t, c.id), c.n, board.ID); got != c.want {
			t.Errorf("version %d of %s means %s, want %s", c.n, c.id, got, c.want)
		}
	}
	if got := OwnTarget(mustGet(t, reads.ID), 1, from.ID); got != from.ID {
		t.Errorf("one that didn't move: %s", got)
	}
}

// parted has versions with more than 100 bytes of files go in parts of 40,
// and gives what is here of ones still on their way.
func parted(t *testing.T) (incoming func() []string) {
	was, part := MaxCarried, PartSize
	MaxCarried, PartSize = 100, 40
	t.Cleanup(func() { MaxCarried, PartSize = was, part })
	return func() []string {
		ents, err := os.ReadDir(filepath.Join(Dir(), incomingDir))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		var out []string
		for _, e := range ents {
			out = append(out, e.Name())
		}
		return out
	}
}

// bigShelf is the server of a page whose second version has more files than
// go in one file, let through by a higher limit.
func bigShelf(t *testing.T) (srv shelf, id string, p PageHere) {
	t.Helper()
	srv = shelf{}
	id = publish(t, Publish{Page: []byte(planPage + "1")}).ID
	publish(t, Publish{ID: id, Page: []byte(planPage + "2"), Files: map[string][]byte{
		"x": []byte(strings.Repeat("0123456789", 7)), "y": []byte(strings.Repeat("abcdefg", 9)), "empty": nil, "same": []byte(strings.Repeat("abcdefg", 9)),
	}})
	return srv, id, p
}

// A version bigger than goes in one file goes where the limit was raised, in
// parts that come together again byte for byte, and one at the limit stays
// the one file it was.
func TestPageCarriedInParts(t *testing.T) {
	use := computers(t)
	incoming := parted(t)
	use("a")
	_, id, _ := bigShelf(t)
	page := func(most int64) PageHere {
		t.Helper()
		ps, failed, err := PagesHere(most)
		if err != nil || len(failed) > 0 || len(ps) != 1 {
			t.Fatalf("%v %v %v", ps, failed, err)
		}
		return ps[0]
	}
	if p := page(0); p.Goes != 1 || !p.Gaps[p.Prints[1]] {
		t.Fatalf("without a higher limit it is listed as %+v", p)
	}
	if p := page(MaxCarried + 20); p.Goes != 1 || !p.Gaps[p.Prints[1]] {
		t.Fatalf("with a higher one it is bigger than it is listed as %+v", p)
	}
	p := page(1 << 20)
	if p.Goes != 2 || len(p.Gaps) > 0 {
		t.Fatalf("with one it is listed as %+v", p)
	}
	if p := page(0); p.Goes != 1 || !p.Gaps[p.Prints[1]] {
		t.Fatalf("lowered before it went it is listed as %+v", p)
	}
	page(1 << 20)
	srv := shelf{}
	for i, print := range p.Prints {
		v, err := VersionFile(id, print)
		if err != nil {
			t.Fatal(err)
		}
		if (v.Parts > 0) != (i == 1) || (v.Files != nil) != (i == 0) {
			t.Fatalf("version %d is %d parts and %d files", i+1, v.Parts, len(v.Files))
		}
		srv[print], _ = json.Marshal(v)
		for n := range v.Parts {
			b, err := VersionPart(id, print, n)
			if err != nil || len(b) != 40 && n+1 < v.Parts || len(b) == 0 {
				t.Fatalf("part %d has %d bytes: %v", n+1, len(b), err)
			}
			srv[partOn(print, n)] = b
		}
		if _, err := VersionPart(id, print, v.Parts); v.Parts > 0 && !errors.Is(err, ErrNotFound) {
			t.Fatalf("one past the last: %v", err)
		}
	}
	if err := OfferPage(id, 2); err != nil {
		t.Fatal(err)
	}
	// every list has it now: a lower limit takes it back from none
	if p := page(0); p.Goes != 2 || len(p.Gaps) > 0 {
		t.Fatalf("lowered after it went it is listed as %+v", p)
	}
	want := tree(t, versionDir(id, 2))

	use("b")
	srv.mustTake(t, id, p, 2)
	if got := tree(t, versionDir(id, 2)); !maps.Equal(got, want) {
		t.Errorf("version 2 came as %v, want %v", got, want)
	}
	if n := incoming(); len(n) > 0 {
		t.Errorf("still here of the way: %v", n)
	}
}

// A version whose parts stop coming goes on where it stopped, one with a
// part that isn't what was put is refused and asked for afresh, and one no
// longer wanted leaves nothing.
func TestPageTakenInParts(t *testing.T) {
	use := computers(t)
	incoming := parted(t)
	use("a")
	srv, id, _ := bigShelf(t)
	if _, _, err := PagesHere(1 << 20); err != nil {
		t.Fatal(err)
	}
	ps, _, _ := PagesHere(1 << 20)
	p := ps[0]
	big := p.Prints[1]
	for _, print := range p.Prints {
		v, err := VersionFile(id, print)
		if err != nil {
			t.Fatal(err)
		}
		srv[print], _ = json.Marshal(v)
		for n := range v.Parts {
			srv[partOn(print, n)], _ = VersionPart(id, print, n)
		}
	}

	use("b")
	third := srv[partOn(big, 2)]
	delete(srv, partOn(big, 2))
	if n, err := srv.take(id, p); n != 1 || err == nil {
		t.Fatalf("without a part %d came: %v", n, err)
	}
	if got := incoming(); !slices.Equal(got, []string{big}) {
		t.Fatalf("here of the way: %v", got)
	}
	// the ones that came aren't asked for again
	first := srv[partOn(big, 0)]
	delete(srv, partOn(big, 0))
	srv[partOn(big, 2)] = append([]byte("?"), third[1:]...)
	if n, err := srv.take(id, p); n != 0 || err == nil {
		t.Fatalf("with a wrong part %d came: %v", n, err)
	}
	if got := incoming(); len(got) > 0 {
		t.Fatalf("a wrong part is kept: %v", got)
	}
	srv[partOn(big, 0)], srv[partOn(big, 2)] = first, third[1:]
	if n, err := srv.take(id, p); n != 0 || err == nil {
		t.Fatalf("with a short part %d came: %v", n, err)
	}
	if err := DropParts(func(p string) bool { return p == big }); err != nil || len(incoming()) != 1 {
		t.Fatalf("one still wanted went: %v", err)
	}
	if err := DropParts(func(string) bool { return false }); err != nil || len(incoming()) > 0 {
		t.Fatalf("one no longer wanted stays: %v", err)
	}
	if got := mustGet(t, id); len(got.Versions) != 1 {
		t.Fatalf("a version came with wrong parts: %+v", got.Versions)
	}
	srv[partOn(big, 2)] = third
	srv.mustTake(t, id, p, 1)
	if got := read(t, id, 2, "same"); got != strings.Repeat("abcdefg", 9) {
		t.Errorf("version 2 has %q", got)
	}

	// a file that says other parts than its files have
	for _, bad := range []func(v *CarriedVersion){
		func(v *CarriedVersion) { v.Parts++ },
		func(v *CarriedVersion) { v.Part = 0 },
		func(v *CarriedVersion) { v.Part = mostPart + 1; v.Parts = 1 },
		func(v *CarriedVersion) { v.Record = append(v.Record[:len(v.Record):len(v.Record)], ' ') },
	} {
		v := CarriedVersion{}
		if err := json.Unmarshal(srv[big], &v); err != nil {
			t.Fatal(err)
		}
		bad(&v)
		if err := v.TakeParts(big, func(int) ([]byte, error) { t.Error("a part was asked for"); return nil, nil }); err == nil {
			t.Errorf("%d parts of %d were taken", v.Parts, v.Part)
		}
	}
}
