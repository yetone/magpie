package davsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

const pagesAt = "/dav/magpie/artifacts/"

// pagesDAV is a server the computers of a test sync their Artifacts pages
// through.
type pagesDAV struct {
	*usageDAV
	t   *testing.T
	cfg Config
	// refuse is what a request for a file of the pages is answered, but for
	// 0, and served is called once one was answered as it should be
	refuse func(method, name string) int
	served func(method, name string)
	asked  []string
}

func newPagesDAV(t *testing.T) *pagesDAV {
	t.Helper()
	pagesSkipped = false
	t.Cleanup(func() { pagesSkipped = true })
	t.Cleanup(artifact.CloseDBs)
	d := &pagesDAV{t: t, usageDAV: &usageDAV{fakeDAV: &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}}}
	srv := httptest.NewServer(d)
	t.Cleanup(srv.Close)
	d.cfg = Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Pages: true}
	return d
}

func (d *pagesDAV) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name, ok := strings.CutPrefix(r.URL.Path, pagesAt)
	if ok {
		d.mu.Lock()
		d.asked = append(d.asked, r.Method+" "+name)
		refuse := d.refuse
		d.mu.Unlock()
		if refuse != nil {
			if code := refuse(r.Method, name); code != 0 {
				w.WriteHeader(code)
				return
			}
		}
	}
	if r.Method == "MKCOL" { // a server makes no folder in one that isn't there
		d.mu.Lock()
		above := d.dirs[urlDir(strings.TrimSuffix(r.URL.Path, "/"))]
		d.mu.Unlock()
		if !above {
			w.WriteHeader(http.StatusConflict)
			return
		}
	}
	d.usageDAV.ServeHTTP(w, r)
	if ok && d.served != nil {
		d.served(r.Method, name)
	}
}

func usePages(t *testing.T, c computer) {
	t.Helper()
	artifact.CloseDBs()
	c.use(t)
}

// computer is a new computer that syncs with d, set as c says.
func (d *pagesDAV) computer(c Config) computer {
	d.t.Helper()
	pc := newComputer(d.t)
	usePages(d.t, pc)
	if err := Configure(c); err != nil {
		d.t.Fatal(err)
	}
	return pc
}

func pagesSaid() Pages {
	if v := Status(); v.PagesSaid != nil {
		return *v.PagesSaid
	}
	return Pages{}
}

// sync is a sync asked for on c, and what its status says of the pages.
func (d *pagesDAV) sync(c computer) Pages {
	d.t.Helper()
	usePages(d.t, c)
	if err := SyncNow(context.Background()); err != nil {
		d.t.Fatal(err)
	}
	return pagesSaid()
}

// quiet syncs each of cs, with nothing to say of the pages.
func (d *pagesDAV) quiet(cs ...computer) {
	d.t.Helper()
	for i, c := range cs {
		if say := d.sync(c); !say.none() {
			d.t.Fatalf("sync %d of the pages says %+v", i+1, say)
		}
	}
}

// byItself is a sync nobody asked for.
func (d *pagesDAV) byItself(c computer) Pages {
	d.t.Helper()
	usePages(d.t, c)
	if err := Now(context.Background()); err != nil {
		d.t.Fatal(err)
	}
	return pagesSaid()
}

// requests are the ones made of the pages' folders since the last call, that
// begin with one of methods.
func (d *pagesDAV) requests(methods ...string) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := slices.DeleteFunc(d.asked, func(r string) bool {
		return !slices.ContainsFunc(methods, func(m string) bool { return strings.HasPrefix(r, m+" ") })
	})
	d.asked = nil
	return out
}

// settle syncs cs, again and again in that order, until none of them writes
// anything.
func (d *pagesDAV) settle(cs ...computer) {
	d.t.Helper()
	for range 6 {
		d.requests()
		d.quiet(cs...)
		if len(d.requests("PUT", "DELETE")) == 0 {
			return
		}
	}
	d.t.Fatal("the computers never have the same")
}

// on is the pages' files on the server with ext, by name.
func (d *pagesDAV) on(ext string) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for p := range d.files {
		if name, ok := strings.CutPrefix(p, pagesAt); ok && strings.HasSuffix(name, ext) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// list is the name of c's list on the server.
func (d *pagesDAV) list(c computer) string {
	usePages(d.t, c)
	id, _ := usage.Computer()
	return strings.TrimPrefix(string(pagesLists), "artifacts/") + "/" + id + pagesExt
}

// away takes the file name off the server, until back is called.
func (d *pagesDAV) away(name string) (back func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := pagesAt + name
	b, ok := d.files[p]
	tag := d.etags[p]
	delete(d.files, p)
	return func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if _, again := d.files[p]; ok && !again {
			d.files[p], d.etags[p] = b, tag
		}
	}
}

// set puts b in the place of the file name.
func (d *pagesDAV) set(name string, b []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.n++
	d.files[pagesAt+name], d.etags[pagesAt+name] = b, fmt.Sprintf(`"%d"`, d.n)
}

func (d *pagesDAV) body(name string) []byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.files[pagesAt+name]
}

const pageOf = "<!doctype html><title>Plan</title><p>"

// writePage publishes words as the page id's next version, or as a new page,
// on the computer in use, with files.
func writePage(t *testing.T, id, words string, files ...string) *artifact.Artifact {
	t.Helper()
	p := artifact.Publish{ID: id, Page: []byte(pageOf + words), Agent: "codex"}
	for i := 0; i+1 < len(files); i += 2 {
		if p.Files == nil {
			p.Files = map[string][]byte{}
		}
		p.Files[files[i]] = []byte(files[i+1])
	}
	a, err := artifact.PublishPage(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// pagesOf are the pages of the computer, by address: the number and words of
// each version.
func pagesOf(t *testing.T, c computer) map[string]string {
	t.Helper()
	usePages(t, c)
	all, failed, err := artifact.PagesHere(0)
	if err != nil || len(failed) > 0 {
		t.Fatalf("pages here: %v %v", failed, err)
	}
	out := map[string]string{}
	for _, p := range all {
		a, err := artifact.Get(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		var vs []string
		for _, v := range a.Versions {
			vs = append(vs, fmt.Sprintf("%d %s", v.N, strings.TrimPrefix(fileOf(t, p.ID, v.N, artifact.Page), pageOf)))
		}
		if a.Archived {
			vs = append(vs, "archived")
		}
		out[p.ID] = strings.Join(vs, ", ")
	}
	return out
}

func fileOf(t *testing.T, id string, n int, name string) string {
	t.Helper()
	p, _, err := artifact.File(id, n, name)
	if err != nil {
		t.Fatalf("%s of version %d: %v", name, n, err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (d *pagesDAV) want(c computer, who string, want map[string]string) {
	d.t.Helper()
	if got := pagesOf(d.t, c); !maps.Equal(got, want) {
		d.t.Errorf("%s has %v, want %v", who, got, want)
	}
}

// lastPrint is the print of the newest version of the page at id here.
func lastPrint(t *testing.T, id string) string {
	t.Helper()
	all, _, err := artifact.PagesHere(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		if p.ID == id {
			return p.Prints[len(p.Prints)-1]
		}
	}
	t.Fatalf("no page at %s", id)
	return ""
}

func versionOn(print string) string {
	return string(pageFolder(print)[len("artifacts/"):]) + "/" + print + pageExt
}

func shorter(t *testing.T, v *time.Duration, to time.Duration) {
	t.Helper()
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// cheez_ai and Sn0wl3r0ker on X: a page published on one computer is on the
// other after its next sync, at the same address with every version, and a
// version published there comes back. All of it is sealed on the server, and
// with nothing new nothing is written.
func TestSyncPages(t *testing.T) {
	d := newPagesDAV(t)
	a := d.computer(d.cfg)
	id := writePage(t, "", "one", "style.css", "p{}").ID
	d.quiet(a)
	if l, v := d.on(pagesExt), d.on(pageExt); len(l) != 1 || len(v) != 1 || l[0] != d.list(a) {
		t.Fatalf("on the server: lists %v, versions %v", l, v)
	}
	for _, f := range slices.Concat(d.on(pagesExt), d.on(pageExt)) {
		if s := string(d.body(f)); strings.Contains(s, "Plan") || strings.Contains(s, id) || strings.Contains(s, "style.css") {
			t.Errorf("%s isn't sealed: %.200s", f, s)
		}
	}

	b := d.computer(d.cfg)
	d.quiet(b)
	d.want(b, "b", map[string]string{id: "1 one"})
	if css := fileOf(t, id, 1, "style.css"); css != "p{}" {
		t.Errorf("its file came as %q", css)
	}
	writePage(t, id, "two")
	d.quiet(b, a)
	d.want(a, "a", map[string]string{id: "1 one, 2 two"})
	if css := fileOf(t, id, 2, "style.css"); css != "p{}" {
		t.Errorf("version 2 has the file as %q", css)
	}

	d.settle(b, a)
	if got := d.byItself(a); !got.none() {
		t.Errorf("a says %+v", got)
	}
	if r := d.requests("PROPFIND", "GET", "PUT", "DELETE"); len(r) > 0 {
		t.Errorf("a sync a moment later asked for the pages: %v", r)
	}
	// one published since goes with the next, whoever asked for it
	writePage(t, id, "three")
	d.byItself(a)
	if r := slices.Compact(d.requests("PUT")); len(r) != 2 { // the first of its letter is put again once its folder is made
		t.Errorf("a new version put %v, want its file and a's list", r)
	}
	d.quiet(b)
	d.want(b, "b", map[string]string{id: "1 one, 2 two, 3 three"})
}

// Everything the server gets, opened: nothing in it is of a file in the page's
// folder that no version has as its own, or of a field of meta.json this
// magpie doesn't know, and a new version from there leaves both computers'
// files as they are.
func TestSyncPagesOnlyWhatIsNamed(t *testing.T) {
	d := newPagesDAV(t)
	a, b := d.computer(d.cfg), d.computer(d.cfg)
	usePages(t, a)
	id := writePage(t, "", "one", "style.css", "p{}").ID
	const secret = "tok-of-this-computer"
	own := []string{"share.json", "lan.json", "lan/keys.json", "v1/.lan.json"}
	plant := func() {
		t.Helper()
		for _, name := range own {
			p := filepath.Join(artifact.Dir(), id, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(`{"id":"s","url":"https://magpieusercontent.com/s","version":1,"token":"`+secret+`"}`), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	plant()
	// one a later magpie keeps in meta.json itself
	meta := filepath.Join(artifact.Dir(), id, "meta.json")
	was, err := os.ReadFile(meta)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(was, &m); err != nil {
		t.Fatal(err)
	}
	m["lan"] = map[string]any{"token": secret}
	m["versions"].([]any)[0].(map[string]any)["lan"] = secret
	now, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(meta, now, 0o600); err != nil {
		t.Fatal(err)
	}

	server := func() {
		t.Helper()
		opened := 0
		for _, f := range slices.Concat(d.on(pagesExt), d.on(pageExt)) {
			plain, err := unseal(d.body(f), d.cfg.Passphrase)
			if err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			all := string(plain)
			if strings.HasSuffix(f, pageExt) {
				var v artifact.CarriedVersion
				if err := json.Unmarshal(plain, &v); err != nil || len(v.Record) == 0 {
					t.Fatalf("%s: %v", f, err)
				}
				all += string(v.Record)
				for _, b := range v.Files {
					all += string(b)
				}
				opened++
			}
			if strings.Contains(all, secret) || strings.Contains(all, `"lan"`) || strings.Contains(all, "magpieusercontent") {
				t.Errorf("%s has what is this computer's own: %.300s", f, all)
			}
		}
		if opened == 0 {
			t.Error("no version on the server")
		}
	}
	d.quiet(a)
	server()
	d.quiet(b)
	for _, name := range own {
		if _, err := os.Lstat(filepath.Join(artifact.Dir(), id, filepath.FromSlash(name))); err == nil {
			t.Errorf("%s came with the page", name)
		}
	}
	plant()
	usePages(t, a)
	writePage(t, id, "two")
	d.quiet(a, b)
	server()
	d.want(b, "b", map[string]string{id: "1 one, 2 two"})
	for _, name := range own {
		if got, err := os.ReadFile(filepath.Join(artifact.Dir(), id, filepath.FromSlash(name))); err != nil || !strings.Contains(string(got), secret) {
			t.Errorf("b's own %s after a new version came: %s %v", name, got, err)
		}
	}

	keys := func(v any) (out []string) {
		for f := range reflect.TypeOf(v).Fields() {
			key, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			out = append(out, f.Name+" "+key)
		}
		return out
	}
	if got, want := slices.Concat(keys(pageList{}), keys(listedPage{})), []string{
		"Computer computer", "Name name", "Pages pages", "Gone gone", "Marks marks",
		"Line ", "Gaps gaps", "Meta meta", "Data data",
	}; !slices.Equal(got, want) {
		t.Errorf("a computer's list has %v, named here are %v: say whether each is for the user's other computers", got, want)
	}
}

// A page of the same address published to on two computers that hadn't seen
// each other's: both are kept, on every computer the same way, whatever the
// order they sync in. The version that is on the server first keeps the
// address; only when both got there without seeing each other the print
// decides. A third computer sees only the result, or one side of it first.
func TestSyncPagesTwoLines(t *testing.T) {
	const tie = "tie"
	// A, B and C are the computers' syncs, a and b ones that see no other's
	// list, as when the two write in one moment
	for order, keeps := range map[string]string{
		"AB": "a", "BA": "b", "ACB": "a", "BCA": "b", "CBCA": "b",
		"ab": tie, "ba": tie, "aCb": tie, "bCa": tie, "abC": tie, "bCaC": tie,
	} {
		for _, rest := range []string{"ABC", "CBA", "BCA"} {
			t.Run(order+" then "+rest, func(t *testing.T) {
				d := newPagesDAV(t)
				pcs := map[string]computer{}
				pcs["A"] = d.computer(d.cfg)
				id := writePage(t, "", "one").ID
				d.quiet(pcs["A"])
				for _, c := range []string{"B", "C"} {
					pcs[c] = d.computer(d.cfg)
					d.quiet(pcs[c])
				}
				prints := map[string]string{}
				for _, c := range []string{"A", "B"} {
					usePages(t, pcs[c])
					who := strings.ToLower(c)
					writePage(t, id, "of "+who)
					prints[who] = lastPrint(t, id)
				}
				for _, s := range strings.Split(order, "") {
					c := strings.ToUpper(s)
					if s == c {
						d.quiet(pcs[c])
						continue
					}
					var back []func()
					for o, pc := range pcs {
						if o != c {
							back = append(back, d.away(d.list(pc)))
						}
					}
					d.quiet(pcs[c])
					for _, f := range back {
						f()
					}
				}
				var all []computer
				for _, c := range strings.Split(rest, "") {
					all = append(all, pcs[c])
				}
				d.settle(all...)

				first := keeps
				if keeps == tie {
					first = "a"
					if prints["b"] < prints["a"] {
						first = "b"
					}
				}
				other := map[string]string{"a": "b", "b": "a"}[first]
				got := pagesOf(t, pcs["A"])
				if len(got) != 2 || got[id] != "1 one, 2 of "+first {
					t.Fatalf("a has %v, want the address %s to be %s's", got, id, first)
				}
				var to string
				for at, vs := range got {
					if at != id {
						to = at
						if vs != "1 one, 2 of "+other {
							t.Errorf("the other page is %q", vs)
						}
					}
				}
				d.want(pcs["B"], "b", got)
				d.want(pcs["C"], "c", got)
				usePages(t, pcs[strings.ToUpper(other)])
				if artifact.MovedTo(id) != to {
					t.Errorf("%s's page went to %q, want %q", other, artifact.MovedTo(id), to)
				}
				usePages(t, pcs[strings.ToUpper(first)])
				if m := artifact.MovedTo(id); m != "" {
					t.Errorf("%s's page kept its address and is said to have gone to %q", first, m)
				}

				// each goes on publishing to its own
				usePages(t, pcs["A"])
				own := map[string]string{first: id, other: to}
				writePage(t, own["a"], "a again")
				usePages(t, pcs["B"])
				writePage(t, own["b"], "b again")
				d.settle(all...)
				want := map[string]string{own["a"]: "1 one, 2 of a, 3 a again", own["b"]: "1 one, 2 of b, 3 b again"}
				for c, pc := range pcs {
					d.want(pc, c, want)
				}
			})
		}
	}
}

// A page is made by a, and gets its second version from b. a turns the pages
// off: a computer that comes after still gets both, as b keeps on the server
// what its own versions need. The pages stay where they are.
func TestSyncPagesOneLeaves(t *testing.T) {
	shorter(t, &pagesSweep, 0)
	shorter(t, &pagesKept, 0)
	d := newPagesDAV(t)
	a := d.computer(d.cfg)
	id := writePage(t, "", "one", "one.txt", "first").ID
	alone := writePage(t, "", "a's own").ID
	d.quiet(a)
	b := d.computer(d.cfg)
	// all of a's goes just as b has read the first page, before b's list
	// names it: b puts that one there itself
	left := false
	d.served = func(method, name string) {
		if method == http.MethodGet && strings.HasSuffix(name, pageExt) && !left {
			left = true
			for _, f := range append(d.on(pageExt), d.on(pagesExt)...) {
				d.away(f)
			}
		}
	}
	d.sync(b)
	d.served = nil
	has := pagesOf(t, b)
	if len(has) != 1 {
		t.Fatalf("b has %v, want the one it read", has)
	}
	for got := range has {
		if f := d.on(pageExt); !slices.Equal(f, []string{versionOn(lastPrint(t, got))}) || len(d.on(pagesExt)) != 1 {
			t.Errorf("b names the page and the server has %v %v", f, d.on(pagesExt))
		}
	}
	d.sync(a)
	d.sync(a)
	d.settle(a, b)
	usePages(t, b)
	writePage(t, id, "two")
	d.quiet(b)

	usePages(t, a)
	off := d.cfg
	off.Pages = false
	if err := Configure(off); err != nil {
		t.Fatal(err)
	}
	d.requests()
	d.quiet(a)
	if l := d.on(pagesExt); len(l) != 1 || l[0] != d.list(b) {
		t.Errorf("lists on the server: %v, want b's alone", l)
	}
	d.want(a, "a", map[string]string{id: "1 one", alone: "1 a's own"})
	d.requests()
	d.quiet(a)
	if r := d.requests("PROPFIND", "GET", "PUT", "DELETE"); len(r) > 0 {
		t.Errorf("with the pages off a asks for %v", r)
	}
	d.settle(b)
	d.want(b, "b", map[string]string{id: "1 one, 2 two", alone: "1 a's own"})

	c := d.computer(d.cfg)
	d.quiet(c)
	d.want(c, "c", map[string]string{id: "1 one, 2 two", alone: "1 a's own"})
	if s := fileOf(t, id, 2, "one.txt"); s != "first" {
		t.Errorf("the file of version 1 is %q in version 2", s)
	}

	// the last ones to leave take everything with them
	for _, pc := range []computer{b, c} {
		usePages(t, pc)
		if err := Configure(off); err != nil {
			t.Fatal(err)
		}
		d.quiet(pc)
		d.want(pc, "one that left", map[string]string{id: "1 one, 2 two", alone: "1 a's own"})
	}
	if f := slices.Concat(d.on(pagesExt), d.on(pageExt)); len(f) > 0 {
		t.Errorf("still on the server: %v", f)
	}
}

// A version too big to go is said on the computer it is on, and the ones
// after it go whole, with what they have from it.
func TestSyncPagesTooBig(t *testing.T) {
	old := artifact.MaxCarried
	artifact.MaxCarried = 4 << 10
	t.Cleanup(func() { artifact.MaxCarried = old })
	d := newPagesDAV(t)
	a := d.computer(d.cfg)
	id := writePage(t, "", "one").ID
	b := d.computer(d.cfg)
	d.quiet(a, b)
	usePages(t, a)
	writePage(t, id, strings.Repeat("big ", 2<<10), "kept.txt", "from two")
	if say := d.sync(a); !slices.Equal(say.TooBig, []string{"Plan"}) || len(say.Failed) > 0 || say.Left > 0 {
		t.Errorf("a says %+v, want the page's name", say)
	}
	d.quiet(b)
	d.want(b, "b", map[string]string{id: "1 one"})
	usePages(t, a)
	writePage(t, id, "three")
	d.quiet(a, b)
	d.want(b, "b", map[string]string{id: "1 one, 3 three"})
	if s := fileOf(t, id, 3, "kept.txt"); s != "from two" {
		t.Errorf("version 3's file came as %q", s)
	}
	d.settle(a, b)
	// b's list says the same of the gap: a computer that comes once a is
	// gone has it too
	d.away(d.list(a))
	c := d.computer(d.cfg)
	d.quiet(c)
	d.want(c, "c", map[string]string{id: "1 one, 3 three"})
}

// inParts has versions with more than 4 KB of files go in parts of 2 KB,
// where the limit was raised.
func inParts(t *testing.T) {
	most, part := artifact.MaxCarried, artifact.PartSize
	artifact.MaxCarried, artifact.PartSize = 4<<10, 2<<10
	t.Cleanup(func() { artifact.MaxCarried, artifact.PartSize = most, part })
}

func setPageMB(t *testing.T, c computer, mb int) {
	t.Helper()
	usePages(t, c)
	if err := SetPageMB(mb); err != nil {
		t.Fatal(err)
	}
}

// A version too big to go goes once its computer lets bigger ones, in parts
// with its own file last, and comes to the others whatever they let: a part
// at a time where a round has room for no more, up and down.
func TestSyncPagesBigInParts(t *testing.T) {
	inParts(t)
	d := newPagesDAV(t)
	a := d.computer(d.cfg)
	big := strings.Repeat("0123456789abcdef", 7<<6) // 7 KB: 4 parts with the page's own
	id := writePage(t, "", "one", "big.txt", big).ID
	if say := d.sync(a); !slices.Equal(say.TooBig, []string{"Plan"}) || say.Left > 0 || len(d.on(partExt)) > 0 {
		t.Fatalf("before, a says %+v", say)
	}
	// quiet, so that nothing but the raised limit makes a look again
	d.byItself(a)
	d.requests()
	d.byItself(a)
	if r := d.requests("PROPFIND", "GET", "PUT"); len(r) > 0 {
		t.Fatalf("before, with nothing changed a asks for %v", r)
	}
	setPageMB(t, a, 128)
	if say := pagesSaid(); len(say.TooBig) > 0 || say.Left != 1 {
		t.Errorf("with the limit raised a says %+v", say)
	}
	shorter(t, &pagesRound, 0)
	for i := 1; i <= 4; i++ {
		say := d.byItself(a) // asked for by nobody: the raised limit is enough
		if left := min(4-i, 1); say.Left != left || len(say.Failed)+len(say.TooBig) > 0 {
			t.Fatalf("a's round %d says %+v, want %d left", i, say, left)
		}
		if p, f := d.on(partExt), d.on(pageExt); len(p) != i || len(f) != max(i-3, 0) {
			t.Fatalf("after a's round %d the server has %v and %v", i, p, f)
		}
	}
	// (the first is asked for again once its folder is made)
	puts := slices.Compact(slices.DeleteFunc(d.requests("PUT"), func(r string) bool { return strings.HasSuffix(r, pagesExt) }))
	if len(puts) != 5 || !strings.HasSuffix(puts[4], pageExt) || slices.ContainsFunc(puts[:4], func(r string) bool { return !strings.HasSuffix(r, partExt) }) {
		t.Errorf("a put %v", puts)
	}
	d.byItself(a)
	if r := d.requests("PROPFIND", "GET", "PUT"); len(r) > 0 {
		t.Errorf("with nothing left a asks for %v", r)
	}

	b := d.computer(d.cfg)
	for i := 1; i <= 4; i++ {
		if say := d.byItself(b); (say.Left > 0) != (i < 4) || len(say.Failed) > 0 {
			t.Fatalf("b's round %d says %+v", i, say)
		}
	}
	d.want(b, "b", map[string]string{id: "1 one"})
	if s := fileOf(t, id, 1, "big.txt"); s != big {
		t.Errorf("the big file came with %d bytes, want %d", len(s), len(big))
	}
	if gets := slices.DeleteFunc(d.requests("GET"), func(r string) bool { return !strings.HasSuffix(r, partExt) }); len(gets) != 4 {
		t.Errorf("b read %v", gets)
	}
	// lowered again, it stays on the server and here
	setPageMB(t, a, 32)
	pagesRound = time.Minute
	d.settle(a, b)
	if p, f := d.on(partExt), d.on(pageExt); len(p) != 4 || len(f) != 1 {
		t.Errorf("with the limit lowered the server has %v and %v", p, f)
	}
	usePages(t, a)
	writePage(t, id, "two", "big.txt", big+"!")
	if say := d.sync(a); !slices.Equal(say.TooBig, []string{"Plan"}) {
		t.Errorf("the next too big says %+v", say)
	}
}

// The parts of a big version leave the server with it, and the ones a
// computer began to put stay for it to go on; a part the server lost is put
// again.
func TestSyncPagesPartsLeave(t *testing.T) {
	inParts(t)
	d := newPagesDAV(t)
	a := d.computer(d.cfg)
	setPageMB(t, a, 128)
	big := strings.Repeat("0123456789abcdef", 7<<6)
	id := writePage(t, "", "one", "big.txt", big).ID
	b := d.computer(d.cfg)
	d.quiet(a, b, a)
	parts := d.on(partExt)
	if len(parts) != 4 {
		t.Fatalf("the server has %v", parts)
	}

	// lost
	d.away(parts[2])
	shorter(t, &pagesEvery, 0)
	shorter(t, &pagesSweep, 0)
	// a look through the files only notes what it finds, for the next sync
	swept := func() {
		t.Helper()
		d.quiet(a, b)
		d.settle(a, b)
	}
	swept()
	if got := d.on(partExt); !slices.Equal(got, parts) {
		t.Errorf("a part the server lost: %v, want %v", got, parts)
	}
	d.want(d.computer(d.cfg), "c", map[string]string{})

	// begun on another computer that went away: kept a while, then gone
	own, _, _ := strings.Cut(parts[0], ".")
	other := own[:3] + strings.Repeat("e", len(own)-3) + ".1-3" + partExt
	d.set(other, []byte("x"))
	shorter(t, &pagesKept, 0)
	swept()
	if !slices.Contains(d.on(partExt), other) {
		t.Error("the parts another computer may still be putting went")
	}
	shorter(t, &partsKept, 0)
	swept()
	if got := d.on(partExt); !slices.Equal(got, parts) {
		t.Errorf("the server has %v, want %v", got, parts)
	}

	// removed
	usePages(t, a)
	if err := artifact.Delete(id); err != nil {
		t.Fatal(err)
	}
	swept()
	if got := slices.Concat(d.on(partExt), d.on(pageExt)); len(got) > 0 {
		t.Errorf("of a page that was removed the server has %v", got)
	}

	// off, with a version on its way
	usePages(t, a)
	writePage(t, "", "again", "big.txt", big+"!")
	shorter(t, &pagesRound, 0)
	d.byItself(a)
	if got := d.on(partExt); len(got) != 1 {
		t.Fatalf("after a round the server has %v", got)
	}
	d.settleOne(a)
	if got := d.on(partExt); len(got) != 4 {
		t.Fatalf("the version goes on as %v", got)
	}
	usePages(t, a)
	off := d.cfg
	off.Pages = false
	if err := Configure(off); err != nil {
		t.Fatal(err)
	}
	pagesRound = time.Minute
	d.sync(a)
	if got := slices.Concat(d.on(partExt), d.on(pageExt)); len(got) > 0 {
		t.Errorf("once a's pages don't sync the server has %v", got)
	}
}

// settleOne has c sync by itself until nothing is left to go.
func (d *pagesDAV) settleOne(c computer) {
	d.t.Helper()
	for range 20 {
		if d.byItself(c).Left == 0 {
			return
		}
	}
	d.t.Fatal("it never ends")
}

// A page removed on one computer goes from the others, archived where it has
// something of its own, and its files leave the server while the other
// pages' stay. A computer that was away brings it back only with a version
// nobody had seen.
func TestSyncPagesRemoved(t *testing.T) {
	d := newPagesDAV(t)
	a := d.computer(d.cfg)
	id, stays := writePage(t, "", "one").ID, writePage(t, "", "stays").ID
	d.quiet(a)
	var pcs []computer
	for range 4 {
		pcs = append(pcs, d.computer(d.cfg))
		d.quiet(pcs[len(pcs)-1])
	}
	b, data, away, wrote := pcs[0], pcs[1], pcs[2], pcs[3]
	usePages(t, data)
	if _, err := artifact.StartThread(id, artifact.NewThread{Text: "bigger", Author: "me", Version: 1}); err != nil {
		t.Fatal(err)
	}
	usePages(t, a)
	print := lastPrint(t, id)
	if err := artifact.Delete(id); err != nil {
		t.Fatal(err)
	}
	d.quiet(a, b, data)
	only := map[string]string{stays: "1 stays"}
	d.want(a, "a", only)
	d.want(b, "b", only)
	d.want(data, "the one with a comment", map[string]string{id: "1 one, archived", stays: "1 stays"})

	func() { // the lists of the ones away still name it
		shorter(t, &pagesSweep, 0)
		d.quiet(b)
		if !slices.Contains(d.on(pageExt), versionOn(print)) {
			t.Error("its file went at once")
		}
		shorter(t, &pagesKept, 0)
		d.quiet(b)
		if f := d.on(pageExt); len(f) != 1 || f[0] == versionOn(print) {
			t.Errorf("a day later the versions on the server are %v, want the other page's", f)
		}
	}()
	d.quiet(away)
	d.want(away, "the one that was away", only)
	d.settle(a, b, data, away)
	d.want(a, "a", only)

	usePages(t, wrote)
	writePage(t, id, "two")
	d.quiet(wrote, a, data)
	for who, pc := range map[string]computer{"the one that wrote": wrote, "a": a, "the one with a comment": data} {
		d.want(pc, who, map[string]string{id: "1 one, 2 two", stays: "1 stays"})
	}
	d.settle(a, b, data, away, wrote)
}

// What isn't known is no removal: another computer's list that is gone, cut
// short, sealed with another passphrase or not to be read just now takes no
// page and no file with it.
func TestSyncPagesUnknown(t *testing.T) {
	shorter(t, &pagesSweep, 0)
	shorter(t, &pagesKept, 0)
	d := newPagesDAV(t)
	a := d.computer(d.cfg)
	id := writePage(t, "", "one").ID
	d.quiet(a)
	b := d.computer(d.cfg)
	d.quiet(b)
	usePages(t, a)
	late := writePage(t, "", "not at b yet").ID
	d.quiet(a)
	list := d.list(a)
	whole := d.body(list)
	files := d.on(pageExt)
	if len(files) != 2 {
		t.Fatalf("versions on the server: %v", files)
	}
	other, err := sealedJSON(pageList{}, "another horse")
	if err != nil {
		t.Fatal(err)
	}
	none, err := sealedJSON(pageList{Computer: "0123456789abcdef"}, d.cfg.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{
		"cut short": whole[:len(whole)/2], "empty": {}, "not a list": []byte("<html>"),
		"sealed with another passphrase": other, "of another computer": none,
	} {
		d.set(list, body)
		for range 2 {
			if say := d.sync(b); len(say.Failed) != 1 || say.Failed[0].Why == "" {
				t.Errorf("%s: b says %+v", name, say)
			}
		}
		d.want(b, "b with a's list "+name, map[string]string{id: "1 one"})
		if f := d.on(pageExt); !slices.Equal(f, files) {
			t.Errorf("a's list %s: the versions on the server are %v, were %v", name, f, files)
		}
	}
	d.set(list, whole)
	d.refuse = func(method, name string) int {
		if method == http.MethodGet && name == list {
			return http.StatusInternalServerError
		}
		return 0
	}
	if say := d.sync(b); say.Error == "" {
		t.Errorf("a's list not to be read: b says %+v", say)
	}
	d.refuse = nil
	d.want(b, "b with a's list not to be read", map[string]string{id: "1 one"})
	if f := d.on(pageExt); !slices.Equal(f, files) {
		t.Errorf("the versions on the server are %v, were %v", f, files)
	}

	// gone: b's stay, and a puts all it has there again
	d.away(list)
	d.quiet(b)
	d.want(b, "b without a's list", map[string]string{id: "1 one"})
	d.sync(a)
	d.settle(a, b)
	d.want(b, "b", map[string]string{id: "1 one", late: "1 not at b yet"})
}

// nobodyRemoved is that no list on the server says a page was removed.
func (d *pagesDAV) nobodyRemoved() {
	d.t.Helper()
	for _, f := range d.on(pagesExt) {
		var l pageList
		b, err := unseal(d.body(f), d.cfg.Passphrase)
		if err == nil {
			err = json.Unmarshal(b, &l)
		}
		if err != nil || len(l.Gone) > 0 {
			d.t.Errorf("%s says %v were removed, %v", f, l.Gone, err)
		}
	}
}

// A page is removed when someone removed it, and only then: a computer whose
// store is gone, empty, on a drive that isn't there, not to be read, or an
// older one put back has the others remove nothing, the server keeps every
// file, though no other computer has the pages, and all of them come in
// again.
func TestSyncPagesStoreLost(t *testing.T) {
	aside := func(t *testing.T, dir string) (back func()) {
		t.Helper()
		if err := os.Rename(dir, dir+" aside"); err != nil {
			t.Fatal(err)
		}
		return func() {
			if err := errors.Join(os.Remove(dir), os.Rename(dir+" aside", dir)); err != nil {
				t.Fatal(err)
			}
		}
	}
	half := func(t *testing.T, p string) (back func()) {
		t.Helper()
		b, err := os.ReadFile(p)
		if err == nil {
			err = os.WriteFile(p, b[:len(b)/2], 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		return func() {
			if err := os.WriteFile(p, b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	restore := func(t *testing.T, from, to string) {
		t.Helper()
		if err := errors.Join(os.RemoveAll(to), os.CopyFS(to, os.DirFS(from))); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		// lose does it to the store dir, and gives what mends it, for one
		// nothing can come into; home is the computer's, and old both as
		// they were before most of the pages
		lose func(t *testing.T, dir, id, home, old string) (mend func())
	}{
		{"gone", func(t *testing.T, dir, _, _, _ string) func() {
			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
			return nil
		}},
		{"empty", func(t *testing.T, dir, _, _, _ string) func() {
			if err := errors.Join(os.RemoveAll(dir), os.Mkdir(dir, 0o700)); err != nil {
				t.Fatal(err)
			}
			return nil
		}},
		{"moved by hand", func(t *testing.T, dir, _, _, _ string) func() {
			aside(t, dir)
			return nil
		}},
		{"without a page's folder", func(t *testing.T, dir, id, _, _ string) func() {
			if err := os.RemoveAll(filepath.Join(dir, id)); err != nil {
				t.Fatal(err)
			}
			return nil
		}},
		{"an older one", func(t *testing.T, dir, _, home, old string) func() {
			rel, err := filepath.Rel(home, dir)
			if err != nil {
				t.Fatal(err)
			}
			restore(t, filepath.Join(old, rel), dir)
			return nil
		}},
		{"of an older backup of the whole computer", func(t *testing.T, _, _, home, old string) func() {
			restore(t, old, home)
			return nil
		}},
		{"on a drive that isn't there", func(t *testing.T, dir, _, _, _ string) func() {
			back := aside(t, dir)
			if err := os.Symlink(filepath.Join(t.TempDir(), "drive", "artifacts"), dir); err != nil {
				os.Rename(dir+" aside", dir)
				t.Skipf("no links here: %v", err)
			}
			return back
		}},
		{"a file", func(t *testing.T, dir, _, _, _ string) func() {
			back := aside(t, dir)
			if err := os.WriteFile(dir, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return back
		}},
		{"not to be read", func(t *testing.T, dir, _, _, _ string) func() {
			mend := func() { os.Chmod(dir, 0o700) }
			t.Cleanup(mend)
			if err := os.Chmod(dir, 0); err != nil {
				t.Fatal(err)
			}
			if _, err := os.ReadDir(dir); err == nil {
				t.Skip("it can be read all the same")
			}
			return mend
		}},
		{"with its index cut short", func(t *testing.T, dir, _, _, _ string) func() {
			return half(t, filepath.Join(dir, ".carry.json"))
		}},
		{"with a page's meta.json cut short", func(t *testing.T, dir, id, _, _ string) func() {
			return half(t, filepath.Join(dir, id, "meta.json"))
		}},
		{"with a page's sync.json cut short", func(t *testing.T, dir, id, _, _ string) func() {
			return half(t, filepath.Join(dir, id, "sync.json"))
		}},
	} {
		for _, others := range []string{"", ", and no other computer"} {
			t.Run(tc.name+others, func(t *testing.T) {
				d := newPagesDAV(t)
				a := d.computer(d.cfg)
				dir := artifact.Dir()
				id := writePage(t, "", "one", "one.txt", "first").ID
				d.quiet(a)
				artifact.CloseDBs()
				old := filepath.Join(t.TempDir(), "old")
				if err := os.CopyFS(old, os.DirFS(string(a))); err != nil {
					t.Fatal(err)
				}
				usePages(t, a)
				writePage(t, id, "two")
				writePage(t, id, "three")
				other := writePage(t, "", "other").ID
				whole := map[string]string{id: "1 one, 2 two, 3 three", other: "1 other"}
				d.quiet(a)
				var b computer
				if others == "" {
					b = d.computer(d.cfg)
					d.settle(a, b)
				}
				files := d.on(pageExt)
				if len(files) != 4 {
					t.Fatalf("versions on the server: %v", files)
				}

				// a version a round, and a file no list names leaves at once
				shorter(t, &pagesRound, 0)
				shorter(t, &pagesSweep, 0)
				shorter(t, &pagesKept, 0)
				same := func(when string) {
					t.Helper()
					if f := d.on(pageExt); !slices.Equal(f, files) {
						t.Errorf("%s the versions on the server are %v, were %v", when, f, files)
					}
					d.nobodyRemoved()
					if others == "" {
						d.sync(b)
						d.want(b, "b, "+when, whole)
					}
				}
				usePages(t, a)
				mend := tc.lose(t, dir, id, string(a), old)
				for i := range 6 {
					if say := d.sync(a); mend != nil && say.Error == "" && len(say.Failed) == 0 {
						t.Errorf("a says nothing of it: %+v", say)
					}
					same(fmt.Sprintf("after a's sync %d", i+1))
				}
				if mend != nil {
					usePages(t, a)
					mend()
					d.sync(a)
				}
				d.want(a, "a", whole)
				if one := fileOf(t, id, 3, "one.txt"); one != "first" {
					t.Errorf("its file is %q", one)
				}
				same("in the end")
				d.settle(a)
			})
		}
	}
}

// With the store lost and the files off the server too, there is nothing to
// wait for: the list lets go of the page, and the status of what it said.
func TestSyncPagesLostOnBoth(t *testing.T) {
	d := newPagesDAV(t)
	a := d.computer(d.cfg)
	gone, stays := writePage(t, "", "one").ID, writePage(t, "", "stays").ID
	f := versionOn(lastPrint(t, gone))
	d.quiet(a)
	if err := os.RemoveAll(filepath.Join(artifact.Dir(), gone)); err != nil {
		t.Fatal(err)
	}
	d.away(f)
	if say := d.sync(a); len(say.Failed) != 1 || say.Failed[0].Title != "Plan" {
		t.Errorf("a says %+v, want the page it couldn't have", say)
	}
	d.settle(a)
	d.want(a, "a", map[string]string{stays: "1 stays"})
	d.nobodyRemoved()
}

// A new computer that syncs the pages has none, and that says nothing of the
// others': theirs stay, and come to it.
func TestSyncPagesNewComputer(t *testing.T) {
	shorter(t, &pagesSweep, 0)
	shorter(t, &pagesKept, 0)
	d := newPagesDAV(t)
	a := d.computer(d.cfg)
	id := writePage(t, "", "one").ID
	writePage(t, id, "two")
	whole := map[string]string{id: "1 one, 2 two"}
	d.quiet(a)
	files := d.on(pageExt)
	c := d.computer(d.cfg)
	d.refuse = func(method, name string) int { // it gets none of them yet
		if method == http.MethodGet && strings.HasSuffix(name, pageExt) {
			return http.StatusInternalServerError
		}
		return 0
	}
	for range 3 {
		d.sync(c)
		d.sync(a)
		d.want(c, "the new one", map[string]string{})
		d.want(a, "a", whole)
	}
	if f := d.on(pageExt); !slices.Equal(f, files) {
		t.Errorf("the versions on the server are %v, were %v", f, files)
	}
	d.nobodyRemoved()
	d.refuse = nil
	d.settle(c, a)
	d.want(c, "the new one", whole)
	d.want(a, "a", whole)
	d.nobodyRemoved()
}

// The same the other way: a server that is empty, lost part of what it had,
// has it cut short, or can't be read takes no page off a computer, and has
// all of them again once it can be written.
func TestSyncPagesServerLost(t *testing.T) {
	lose := func(d *pagesDAV, ext string) {
		for _, f := range d.on(ext) {
			d.away(f)
		}
	}
	refuse := func(code int, methods ...string) func(*pagesDAV) {
		return func(d *pagesDAV) {
			d.refuse = func(method, _ string) int {
				if slices.Contains(methods, method) {
					return code
				}
				return 0
			}
		}
	}
	for name, do := range map[string]func(d *pagesDAV){
		"emptied": func(d *pagesDAV) {
			d.mu.Lock()
			defer d.mu.Unlock()
			clear(d.files)
			clear(d.etags)
			clear(d.dirs)
			d.dirs["/dav"] = true
		},
		"without the pages' folder": func(d *pagesDAV) {
			d.mu.Lock()
			defer d.mu.Unlock()
			at := strings.TrimSuffix(pagesAt, "/")
			maps.DeleteFunc(d.files, func(p string, _ []byte) bool { return strings.HasPrefix(p, pagesAt) })
			maps.DeleteFunc(d.dirs, func(p string, _ bool) bool { return strings.HasPrefix(p+"/", at+"/") })
		},
		"without the lists":    func(d *pagesDAV) { lose(d, pagesExt) },
		"without the versions": func(d *pagesDAV) { lose(d, pageExt) },
		"with the lists cut short": func(d *pagesDAV) {
			for _, f := range d.on(pagesExt) {
				d.set(f, d.body(f)[:len(d.body(f))/2])
			}
		},
		"with the lists empty": func(d *pagesDAV) {
			for _, f := range d.on(pagesExt) {
				d.set(f, nil)
			}
		},
		"listing no folder":      refuse(http.StatusNotFound, "PROPFIND"),
		"not listing":            refuse(http.StatusInternalServerError, "PROPFIND"),
		"not letting it be read": refuse(http.StatusForbidden, "PROPFIND", http.MethodGet),
		"answering nothing":      refuse(http.StatusServiceUnavailable, "PROPFIND", http.MethodGet, http.MethodPut, http.MethodDelete, "MKCOL"),
	} {
		t.Run(name, func(t *testing.T) {
			d := newPagesDAV(t)
			a := d.computer(d.cfg)
			id := writePage(t, "", "one", "one.txt", "first").ID
			writePage(t, id, "two")
			b := d.computer(d.cfg)
			d.quiet(a, b)
			other := writePage(t, "", "b's").ID
			d.settle(a, b)
			whole := map[string]string{id: "1 one, 2 two", other: "1 b's"}
			shorter(t, &pagesSweep, 0)
			shorter(t, &pagesKept, 0)
			do(d)
			for range 3 {
				d.sync(a)
				d.want(a, "a", whole)
				d.sync(b)
				d.want(b, "b", whole)
			}
			d.nobodyRemoved()
			d.refuse = nil
			for range 2 {
				d.sync(a)
				d.sync(b)
			}
			d.settle(a, b)
			c := d.computer(d.cfg)
			d.quiet(c)
			for who, pc := range map[string]computer{"a": a, "b": b, "a new one": c} {
				d.want(pc, who+" in the end", whole)
			}
			d.nobodyRemoved()
		})
	}
}

// An emptied server has the versions again with the next syncs, not only the
// lists that name them: a new computer gets every page at once.
func TestSyncPagesServerEmptied(t *testing.T) {
	d := newPagesDAV(t)
	a := d.computer(d.cfg)
	id := writePage(t, "", "one", "one.txt", "first").ID
	writePage(t, id, "two")
	b := d.computer(d.cfg)
	d.quiet(a, b)
	other := writePage(t, "", "b's").ID
	d.settle(a, b)
	files := d.on(pageExt)
	if len(files) != 3 {
		t.Fatalf("versions on the server: %v", files)
	}
	d.mu.Lock()
	clear(d.files)
	clear(d.etags)
	clear(d.dirs)
	d.dirs["/dav"] = true
	d.mu.Unlock()
	d.quiet(a, b)
	if f := d.on(pageExt); !slices.Equal(f, files) {
		t.Errorf("the versions on the server are %v, were %v", f, files)
	}
	c := d.computer(d.cfg)
	d.quiet(c)
	for who, pc := range map[string]computer{"a": a, "b": b, "a new one": c} {
		d.want(pc, who, map[string]string{id: "1 one, 2 two", other: "1 b's"})
	}
}

// A version is shown only once all of it is there: with its file cut short
// or missing the page stays as it was, and the status names it. It is tried
// again an hour later, or with a sync asked for.
func TestSyncPagesPartly(t *testing.T) {
	d := newPagesDAV(t)
	a := d.computer(d.cfg)
	id := writePage(t, "", "one").ID
	d.quiet(a)
	b := d.computer(d.cfg)
	d.quiet(b)
	usePages(t, a)
	writePage(t, id, "two", "more.txt", "more")
	f := versionOn(lastPrint(t, id))
	d.quiet(a)
	whole := d.body(f)
	for name, body := range map[string][]byte{"cut short": whole[:len(whole)/2], "empty": {}} {
		d.set(f, body)
		if say := d.sync(b); len(say.Failed) != 1 || say.Failed[0].Title != "Plan" || say.Failed[0].Why == "" {
			t.Errorf("%s: b says %+v", name, say)
		}
		d.want(b, "b with the file "+name, map[string]string{id: "1 one"})
	}
	d.away(f)
	if say := d.sync(b); len(say.Failed) != 1 {
		t.Errorf("missing: b says %+v", say)
	}
	d.set(f, whole)
	// not at once by itself, and what is wrong is still said
	shorter(t, &pagesEvery, 0)
	d.requests()
	if say := d.byItself(b); len(say.Failed) != 1 {
		t.Errorf("by itself: b says %+v", say)
	}
	if r := d.requests("GET"); slices.Contains(r, "GET "+f) {
		t.Errorf("tried again at once: %v", r)
	}
	d.quiet(b)
	d.want(b, "b", map[string]string{id: "1 one, 2 two"})
}

// A computer that follows the server brings the others' pages in, puts none
// of its own, and tells nobody of the ones it removes.
func TestSyncPagesFollowing(t *testing.T) {
	d := newPagesDAV(t)
	a := d.computer(d.cfg)
	id, gone := writePage(t, "", "one").ID, writePage(t, "", "gone").ID
	d.quiet(a)
	follows := d.cfg
	follows.FollowServer = true
	b := d.computer(follows)
	own := writePage(t, "", "b's own").ID
	d.requests()
	d.quiet(b)
	d.want(b, "b", map[string]string{id: "1 one", gone: "1 gone", own: "1 b's own"})
	usePages(t, b)
	if err := artifact.Delete(gone); err != nil {
		t.Fatal(err)
	}
	writePage(t, id, "two of b")
	d.quiet(b, b)
	d.want(b, "b", map[string]string{id: "1 one, 2 two of b", own: "1 b's own"})
	if r := d.requests("PUT", "DELETE"); len(r) > 0 {
		t.Errorf("b wrote %v", r)
	}
	d.quiet(a)
	d.want(a, "a", map[string]string{id: "1 one", gone: "1 gone"})

	// a's next version keeps the address, on b too
	usePages(t, a)
	writePage(t, id, "two of a")
	d.quiet(a, b)
	got := pagesOf(t, b)
	to := artifact.MovedTo(id)
	if want := (map[string]string{id: "1 one, 2 two of a", to: "1 one, 2 two of b", own: "1 b's own"}); !maps.Equal(got, want) {
		t.Errorf("b has %v, want %v", got, want)
	}
	// and when it follows no more, what it removed isn't said to be
	if err := SetFollowServer(false); err != nil {
		t.Fatal(err)
	}
	d.quiet(b, a)
	d.want(a, "a", map[string]string{id: "1 one, 2 two of a", gone: "1 gone", to: "1 one, 2 two of b", own: "1 b's own"})
}

// A round that is over its time begins no other version, and the next goes
// on: the page is there with the versions that came.
func TestSyncPagesInParts(t *testing.T) {
	d := newPagesDAV(t)
	a := d.computer(d.cfg)
	id := writePage(t, "", "one").ID
	writePage(t, id, "two")
	writePage(t, id, "three")
	shorter(t, &pagesRound, 0)
	for i, left := range []int{1, 1, 0} {
		if say := d.byItself(a); say.Left != left || len(say.Failed)+len(say.TooBig) > 0 {
			t.Errorf("a's round %d says %+v, want %d left", i+1, say, left)
		}
		if f := d.on(pageExt); len(f) != i+1 {
			t.Errorf("after a's round %d the server has %v", i+1, f)
		}
	}
	d.requests()
	d.byItself(a)
	if r := d.requests("PROPFIND", "GET", "PUT"); len(r) > 0 {
		t.Errorf("with nothing left a asks for %v", r)
	}
	b := d.computer(d.cfg)
	for i, want := range []string{"1 one", "1 one, 2 two", "1 one, 2 two, 3 three"} {
		if say := d.byItself(b); (say.Left > 0) != (i < 2) || len(say.Failed) > 0 {
			t.Errorf("b's round %d says %+v", i+1, say)
		}
		d.want(b, "b", map[string]string{id: want})
	}
}

// What a page is called goes with it, whoever changed it last; whether it is
// pinned doesn't. A page with data says on the other computers which one has
// it, and one without says nothing.
func TestSyncPagesCalled(t *testing.T) {
	d := newPagesDAV(t)
	a := d.computer(d.cfg)
	set := func(c computer, id, title string) {
		t.Helper()
		usePages(t, c)
		yes := true
		if _, err := artifact.SetMeta(id, artifact.MetaPatch{Title: &title, Pinned: &yes}); err != nil {
			t.Fatal(err)
		}
	}
	at := func(c computer, id string) (title, dataAt string, pinned bool) {
		t.Helper()
		usePages(t, c)
		all, _, err := artifact.PagesHere(0)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range all {
			if p.ID == id {
				page, err := artifact.Get(id)
				if err != nil {
					t.Fatal(err)
				}
				return page.Title, p.DataAt, page.Pinned
			}
		}
		t.Fatalf("no page at %s", id)
		return "", "", false
	}
	id, plain := writePage(t, "", "one").ID, writePage(t, "", "plain").ID
	if _, err := artifact.StartThread(id, artifact.NewThread{Text: "bigger", Author: "me", Version: 1}); err != nil {
		t.Fatal(err)
	}
	_, name := usage.Computer()
	b := d.computer(d.cfg)
	d.quiet(a, b)
	if _, dataAt, _ := at(b, id); dataAt != name {
		t.Errorf("its data is said to be on %q, want %q", dataAt, name)
	}
	if _, dataAt, _ := at(b, plain); dataAt != "" {
		t.Errorf("a page without data is said to have some on %q", dataAt)
	}
	if _, dataAt, _ := at(a, id); dataAt != "" {
		t.Errorf("the computer that has the data says it is on %q", dataAt)
	}
	set(a, id, "Plan of a")
	d.quiet(a, b)
	if title, _, pinned := at(b, id); title != "Plan of a" || pinned {
		t.Errorf("at b it is called %q, pinned %v", title, pinned)
	}
	set(b, id, "Plan of b")
	d.quiet(b, a)
	if title, _, _ := at(a, id); title != "Plan of b" {
		t.Errorf("at a it is called %q", title)
	}
	d.settle(a, b)
}

// Off unless turned on, a computer set up before there was the choice too:
// nothing of the pages is asked for or put.
func TestSyncPagesOffFirst(t *testing.T) {
	d := newPagesDAV(t)
	c := d.cfg
	c.Pages = false
	a := d.computer(c)
	writePage(t, "", "one")
	d.quiet(a)
	b, err := os.ReadFile(path("sync.json"))
	if err != nil || strings.Contains(string(b), `"pages"`) {
		t.Errorf("sync.json names the pages: %s %v", b, err)
	}
	if r := d.requests("PROPFIND", "GET", "PUT", "MKCOL"); len(r) > 0 || len(d.on("")) > 0 {
		t.Errorf("asked for %v", r)
	}
	if v := Status(); v.Pages || v.PagesSaid != nil {
		t.Errorf("the status says %v %+v", v.Pages, v.PagesSaid)
	}
	if _, err := os.Stat(settings.Dir()); err != nil {
		t.Fatal(err)
	}
}

// Sync turned off and on again puts no version a second time.
func TestSyncPagesOnAgain(t *testing.T) {
	d := newPagesDAV(t)
	a := d.computer(d.cfg)
	id := writePage(t, "", "one").ID
	writePage(t, id, "two")
	d.quiet(a)
	if err := Off(); err != nil {
		t.Fatal(err)
	}
	if err := Configure(d.cfg); err != nil {
		t.Fatal(err)
	}
	d.requests()
	d.quiet(a)
	for _, r := range d.requests("PUT") {
		if strings.HasSuffix(r, pageExt) {
			t.Errorf("put again: %s", r)
		}
	}
	d.want(a, "a", map[string]string{id: "1 one, 2 two"})
}

// Every kind of server keeps the pages in folders of their own: put, read,
// listed and taken off again.
func TestSyncPagesEveryServer(t *testing.T) {
	shorter(t, &pagesSweep, 0)
	shorter(t, &pagesKept, 0)
	pagesSkipped = false
	t.Cleanup(func() { pagesSkipped = true })
	t.Cleanup(artifact.CloseDBs)
	versions := func(names []string) int {
		return len(slices.DeleteFunc(names, func(n string) bool { return !strings.HasSuffix(n, pageExt) }))
	}
	for kind, server := range map[string]func(t *testing.T) (c Config, has func() int){
		"S3": func(t *testing.T) (Config, func() int) {
			f, srv := newFakeS3(t)
			return f.config(srv), func() int {
				f.mu.Lock()
				defer f.mu.Unlock()
				return versions(slices.Collect(maps.Keys(f.objects)))
			}
		},
		"Azure": func(t *testing.T) (Config, func() int) {
			f, srv := newFakeAzure(t)
			return f.config(srv), func() int {
				f.mu.Lock()
				defer f.mu.Unlock()
				return versions(slices.Collect(maps.Keys(f.blobs)))
			}
		},
		"Google Drive": func(t *testing.T) (Config, func() int) {
			f, _ := newFakeDrive(t)
			return Config{URL: "gdrive://ada@example.com/magpie sync", Password: fakeRefresh, Passphrase: "correct horse"}, func() int {
				f.mu.Lock()
				defer f.mu.Unlock()
				var names []string
				for _, file := range f.files {
					if !file.trashed {
						names = append(names, file.name)
					}
				}
				return versions(names)
			}
		},
		"GitHub": func(t *testing.T) (Config, func() int) {
			f := newGithubFixture(t)
			return githubConfig(), func() int {
				f.mu.Lock()
				defer f.mu.Unlock()
				return versions(slices.Collect(maps.Keys(f.objects)))
			}
		},
	} {
		t.Run(kind, func(t *testing.T) {
			c, has := server(t)
			c.Pages = true
			d := &pagesDAV{t: t, cfg: c}
			a := d.computer(c)
			id := writePage(t, "", "one").ID
			writePage(t, id, "two")
			d.quiet(a)
			if has() != 2 {
				t.Errorf("%d versions there, want 2", has())
			}
			b := d.computer(c)
			d.quiet(b)
			d.want(b, "b", map[string]string{id: "1 one, 2 two"})
			usePages(t, b)
			writePage(t, id, "three")
			d.quiet(b, a)
			d.want(a, "a", map[string]string{id: "1 one, 2 two, 3 three"})
			if err := artifact.Delete(id); err != nil {
				t.Fatal(err)
			}
			d.quiet(a, b, b)
			d.want(b, "b", map[string]string{})
			if has() != 0 {
				t.Errorf("%d versions of a page removed are still there", has())
			}
		})
	}
}

// A list is what a magpie writes, or it is none: nothing it names is looked
// for under another name than a version's.
func TestPageListChecked(t *testing.T) {
	const me, of = "0123456789abcdef", "abcdefghijklmnopqrstuvwxyz"
	v := func(s string) string { return strings.Repeat(s, 32) }
	line := func(prints ...string) artifact.Line { return artifact.Line{Of: of, Prints: prints} }
	good := func() pageList {
		return pageList{Computer: me, Name: "Mac", Pages: []listedPage{{Line: line(v("a"), v("b")), Gaps: []string{v("a")}}},
			Gone: []artifact.Line{line(v("c"))}, Marks: []string{v("b")}}
	}
	l := good()
	if b, err := json.Marshal(l); err != nil || l.check(me) != nil {
		t.Fatalf("%s: %v %v", b, err, l.check(me))
	}
	for name, change := range map[string]func(*pageList){
		"another computer's":       func(l *pageList) { l.Computer = "fedcba9876543210" },
		"a page that is no id":     func(l *pageList) { l.Pages[0].Of = "../x" },
		"a version that is a path": func(l *pageList) { l.Pages[0].Prints[1] = "../../x" },
		"a version twice":          func(l *pageList) { l.Pages[0].Prints[1] = v("a") },
		"a page of no version":     func(l *pageList) { l.Pages[0].Prints = nil },
		"its newest left out":      func(l *pageList) { l.Pages[0].Gaps = []string{v("b")} },
		"a gap of another page":    func(l *pageList) { l.Pages[0].Gaps = []string{v("d")} },
		"a removed page of none":   func(l *pageList) { l.Gone[0].Prints = nil },
		"a removed one no id":      func(l *pageList) { l.Gone[0].Of = "x" },
		"a mark that is no print":  func(l *pageList) { l.Marks = []string{"x"} },
	} {
		l := good()
		if change(&l); l.check(me) == nil {
			t.Errorf("%s: taken", name)
		}
	}
}
