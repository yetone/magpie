package artifact

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// lanWait waits until ok is, for what it says.
func lanWait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited 20s until %s", what)
		}
	}
}

// lanReaders is how many texts are held now, and for how many answers.
func lanReaders() (texts, readers int) {
	lanAnswers.mu.Lock()
	defer lanAnswers.mu.Unlock()
	for _, t := range lanAnswers.at {
		readers += t.readers
	}
	return len(lanAnswers.at), readers
}

// lanSet has *v be to until the test ends. It is called before onLAN, whose
// server reads it.
func lanSet[T any](t *testing.T, v *T, to T) {
	was := *v
	*v = to
	t.Cleanup(func() { *v = was })
}

// A text is made once for everyone who asks for it meanwhile, a few at a
// time, and what is held of everyone's and of one computer's has an end.
func TestLANTexts(t *testing.T) {
	ada, bo, cy := netip.MustParseAddr("192.168.1.2"), netip.MustParseAddr("192.168.1.3"), netip.MustParseAddr("192.168.1.4")
	s := &lanTexts{}
	ask := func(at string, from netip.Addr, mk func(context.Context) (lanMade, error)) (lanMade, func(), error) {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		return s.get(ctx, at, from, mk)
	}
	of := func(n int) func(context.Context) (lanMade, error) {
		return func(context.Context) (lanMade, error) { return lanMade{b: make([]byte, n)}, nil }
	}

	// two are being made: a third waits, and one who asks for the first
	// gets that one, though who asked first is gone by then
	type answer struct {
		m    lanMade
		done func()
		err  error
	}
	gone, leave := context.WithCancel(context.Background())
	release, made := make(chan struct{}), make(chan answer, 3)
	slow := func(ctx context.Context) (lanMade, error) {
		<-release
		return lanMade{b: []byte("one")}, ctx.Err()
	}
	get := func(ctx context.Context, at string, from netip.Addr, mk func(context.Context) (lanMade, error)) {
		m, done, err := s.get(ctx, at, from, mk)
		made <- answer{m, done, err}
	}
	making := func(n int) func() bool {
		return func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.making == n }
	}
	go get(gone, "1", ada, slow)
	lanWait(t, "the first is being made", making(1))
	go get(context.Background(), "2", bo, slow)
	lanWait(t, "the second is", making(2))
	if _, _, err := ask("3", cy, of(1)); err != errLANBusy {
		t.Errorf("a third at once: %v", err)
	}
	go get(context.Background(), "1", cy, func(context.Context) (lanMade, error) {
		t.Error("the first is made again")
		return lanMade{}, nil
	})
	lanWait(t, "another reads the first", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.at["1"].readers == 2 })
	leave()
	close(release)
	for range 3 {
		if a := <-made; a.err != nil || string(a.m.b) != "one" {
			t.Errorf("%q %v", a.m.b, a.err)
		} else {
			a.done()
			a.done() // once is all it counts
		}
	}

	// what is held: one computer's, then everyone's
	var held []func()
	hold := func(at string, from netip.Addr, n int, want error) {
		t.Helper()
		_, done, err := ask(at, from, of(n))
		if err != want {
			t.Errorf("%s of %s: %v, want %v", at, from, err, want)
		}
		if err == nil {
			held = append(held, done)
		}
	}
	hold("a1", ada, MaxPage, nil)
	hold("a2", ada, MaxPage, nil)
	hold("a3", ada, 1, errLANBusy)
	hold("a1", ada, MaxPage, nil) // the same one costs nothing
	hold("b1", bo, MaxPage, nil)
	hold("b2", bo, MaxPage, nil)
	hold("c1", cy, 1, errLANBusy)
	held[0]()
	hold("c1", cy, 1, errLANBusy) // a1 has a reader left
	held[2]()
	hold("c1", cy, 1, nil)
	for _, done := range held {
		done()
	}

	// one that can't be made says so to each, and is made again
	bad := errors.New("no")
	if _, _, err := ask("x", ada, func(context.Context) (lanMade, error) { return lanMade{}, bad }); err != bad {
		t.Error(err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("a fault is hidden")
			}
		}()
		ask("x", ada, func(context.Context) (lanMade, error) { panic("fault") })
	}()
	hold("x", ada, 3, nil)
	held[len(held)-1]()
	if len(s.at) != 0 || s.held != 0 || len(s.each) != 0 || s.making != 0 {
		t.Errorf("with every answer written: %d texts, %d bytes, %v, %d being made", len(s.at), s.held, s.each, s.making)
	}
}

// lanReader asks for the page at url and reads nothing of the answer.
func lanReader(t *testing.T, at string) net.Conn {
	t.Helper()
	u, _ := url.Parse(at)
	c, err := net.Dial("tcp4", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.(*net.TCPConn).SetReadBuffer(8 << 10)
	fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: %s\r\n\r\n", u.Path, u.Host)
	return c
}

// Many who read one large page at once, or don't read it, are answered from
// one copy.
func TestLANAnswersShareTheirText(t *testing.T) {
	sandbox(t)
	onLAN(t)
	const size = 8 << 20
	frame := lanFrameURL(t, lanShared(t, lanPublish(t, "Big", "<!doctype html><p>"+strings.Repeat("a word ", size/7))))
	heap := func() int64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC() // what the first finished with
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	before := heap()
	var open []net.Conn
	for range 30 {
		open = append(open, lanReader(t, frame))
	}
	lanWait(t, "all 30 are being answered", func() bool { _, n := lanReaders(); return n == 30 })
	if n, _ := lanReaders(); n != 1 {
		t.Errorf("30 readers of one page have %d copies", n)
	}
	if grew := heap() - before; grew > 3*size {
		t.Errorf("30 readers of a page of %d MB hold %d MB", size>>20, grew>>20)
	}
	for _, c := range open {
		c.Close()
	}
	lanWait(t, "nothing is held for those who left", func() bool { n, _ := lanReaders(); return n == 0 })
}

// An answer has a time to be read in, in all: reading a little now and then
// doesn't add to it.
func TestLANAnswersEnd(t *testing.T) {
	sandbox(t)
	if d := lanAnswerIn(MaxPage); d < 90*time.Second || d > 2*time.Minute {
		t.Errorf("a page of %d MB may take %s", MaxPage>>20, d)
	}
	lanSet(t, &lanAnswerIn, func(int64) time.Duration { return 700 * time.Millisecond })
	onLAN(t)
	c := lanReader(t, lanFrameURL(t, lanShared(t, lanPublish(t, "Big", "<!doctype html><p>"+strings.Repeat("a word ", 2<<20)))))
	go func() {
		// 400 KB a second: more than half a minute for all of it
		for b := make([]byte, 8<<10); ; time.Sleep(20 * time.Millisecond) {
			if _, err := io.ReadFull(c, b); err != nil {
				return
			}
		}
	}()
	lanWait(t, "it is being answered", func() bool { n, _ := lanReaders(); return n == 1 })
	for end := time.Now().Add(12 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if n, _ := lanReaders(); n == 0 {
			return
		}
		if time.Now().After(end) {
			t.Fatal("an answer that was to take 0.7s goes on after 12s")
		}
	}
}

// A file is as large as it is sent: one whose libraries' addresses make it
// larger than a page may be isn't, and isn't made to find out.
func TestLANTextTooLarge(t *testing.T) {
	sandbox(t)
	onLAN(t)
	css := []byte(strings.Repeat("@import '/a/_libs/x.css';\n", 40<<10))
	deep := strings.Repeat("a/", 230) + "x.css"
	a, err := PublishPage(Publish{Title: "Plan", Page: []byte("<!doctype html><p>one"), Files: map[string][]byte{"x.css": css, deep: css}})
	if err != nil {
		t.Fatal(err)
	}
	frame := lanFrameURL(t, lanShared(t, a))
	if got := lanGet(t, frame+"x.css"); got.status != 200 || strings.Count(got.body, "@import './_libs/x.css';\n") != 40<<10 {
		t.Errorf("beside the page: %d, %d bytes", got.status, len(got.body))
	}
	// as the site has them
	text := `"/a/_libs/a.js" '/a/_libs/_no' /a/_libs//a/_libs/B /a/_libs/9/a/_libs/z /a/_libs/`
	if b, err := lanLibRefs([]byte(text), "x/y.js"); err != nil || string(b) != string(sharedLibRefRe.ReplaceAll([]byte(text), []byte("../_libs/$1"))) {
		t.Errorf("%s %v", b, err)
	}
	var was, is runtime.MemStats
	runtime.ReadMemStats(&was)
	got := lanGet(t, frame+deep)
	runtime.ReadMemStats(&is)
	if got.status != 422 || !strings.Contains(got.body, "too large") {
		t.Errorf("230 folders down: %d, %d bytes", got.status, len(got.body))
	}
	if used := int64(is.TotalAlloc - was.TotalAlloc); used > MaxPage {
		t.Errorf("refusing it took %d MB", used>>20)
	}
}

// The page's files, the libraries it names and the comments are each made
// ready under a turn. Without one a guest is told to come back, and what
// needs none is answered all the while.
func TestLANTurns(t *testing.T) {
	dir := sandbox(t)
	if err := errors.Join(os.MkdirAll(filepath.Join(dir, "_libs"), 0o700), os.WriteFile(filepath.Join(dir, "_libs", "mine.js"), []byte("window.mine = 1"), 0o600)); err != nil {
		t.Fatal(err)
	}
	lanSet(t, &lanTurn, 300*time.Millisecond)
	onLAN(t)
	a, err := PublishPage(Publish{Title: "Plan", Page: []byte(`<!doctype html><script src="/a/_libs/mine.js"></script><p>one`), Files: map[string][]byte{"app.js": []byte("1")}})
	if err != nil {
		t.Fatal(err)
	}
	link := lanShared(t, a)
	frame := lanFrameURL(t, link)
	asks := map[string]func() lanAnswer{
		"the page":     func() lanAnswer { return lanGet(t, frame) },
		"a file":       func() lanAnswer { return lanGet(t, frame+"app.js") },
		"a library":    func() lanAnswer { return lanGet(t, frame+"_libs/mine.js") },
		"the comments": func() lanAnswer { return lanDo(t, "POST", link+"comments", `{"op":"list"}`) },
	}
	release := make(chan struct{})
	for i := range lanMaking {
		go func() {
			_, done, err := lanAnswers.get(context.Background(), fmt.Sprint(i), netip.MustParseAddr("192.168.1.9"), func(context.Context) (lanMade, error) { <-release; return lanMade{}, nil })
			if err == nil {
				done()
			}
		}()
	}
	lanWait(t, "every turn is taken", func() bool { n, _ := lanReaders(); return n == lanMaking })
	for what, ask := range asks {
		if got := ask(); got.status != 503 {
			t.Errorf("%s, with no turn: %d %.80s", what, got.status, got.body)
		}
	}
	if view, now := lanGet(t, link), lanGet(t, link+"now"); view.status != 200 || now.status != 200 {
		t.Errorf("the view %d, what is new %d", view.status, now.status)
	}
	close(release)
	lanWait(t, "the turns are free", func() bool { n, _ := lanReaders(); return n == 0 })
	for what, ask := range asks {
		if got := ask(); got.status != 200 {
			t.Errorf("%s: %d %.80s", what, got.status, got.body)
		}
	}

	// those who ask together share one: here it is one the test made
	l, _ := LANShared(a.ID)
	for at, what := range map[string]string{
		"file/" + l.ID + "/1/app.js":               "a file",
		"lib/true/mine.js":                         "a library",
		"said/" + l.ID + "/1/1/" + LinkStamp(a.ID): "the comments",
	} {
		_, done, err := lanAnswers.get(context.Background(), at, netip.MustParseAddr("192.168.1.9"), func(context.Context) (lanMade, error) { return lanMade{b: []byte(`"shared"`)}, nil })
		if err != nil {
			t.Fatal(err)
		}
		if got := asks[what](); got.body != `"shared"` {
			t.Errorf("%s is made for each: %.80s", what, got.body)
		}
		done()
	}
	if err := UnshareLAN(a.ID); err != nil {
		t.Fatal(err)
	}
	link = lanShared(t, a)
	frame = lanFrameURL(t, link)
	l, _ = LANShared(a.ID)
	_, done, err := lanAnswers.get(context.Background(), "libs/"+l.ID+"/1", netip.MustParseAddr("192.168.1.9"), func(context.Context) (lanMade, error) { return lanMade{libs: map[string]bool{}}, nil })
	if err != nil {
		t.Fatal(err)
	}
	if got := asks["a library"](); got.status != 404 {
		t.Errorf("the version is read for its libraries for each: %d", got.status)
	}
	done()
}

// What runs on this computer for a page is its owner's to read: a guest is
// told there is no such file.
func TestLANServerCode(t *testing.T) {
	sandbox(t)
	onLAN(t)
	caps, err := ParseCapabilities([]byte(`{"endpoints":{"openapi":"3.1.0","entry":"run/go.js","paths":{"/run":{"post":{}}}},"server":{"entry":"run/reduce.js"},"user":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	code := []string{"run/go.js", "_endpoints.js", "server/Endpoints.js", "api/endpoints.js", "run/reduce.js", "_server.js", "Server.js"}
	files := map[string][]byte{"endpoints.json": []byte("{}"), "server/data.csv": []byte("a,b"), "app.js": []byte("1")}
	for _, name := range code {
		files[name] = []byte("const key = 'hidden'")
	}
	a, err := PublishPage(Publish{Title: "Plan", Page: []byte("<!doctype html><p>one"), Files: files, Capabilities: caps})
	if err != nil {
		t.Fatal(err)
	}
	frame := lanFrameURL(t, lanShared(t, a))
	for _, name := range append(code, "./_endpoints.js", "x/../_server.js", "run//go.js", "run%2Fgo.js") {
		if got := lanGet(t, frame+name); got.status == 200 || strings.Contains(got.body, "hidden") {
			t.Errorf("%s: %d %.60s", name, got.status, got.body)
		}
	}
	for _, name := range []string{"endpoints.json", "server/data.csv", "app.js"} {
		if got := lanGet(t, frame+name); got.status != 200 {
			t.Errorf("%s: %d", name, got.status)
		}
	}
	// a page that declares neither may have scripts of its own by those names,
	// but not by the ones with a _
	own := map[string]int{"server.js": 200, "endpoints.js": 200, "api/endpoints.js": 200, "_endpoints.js": 404, "_server.js": 404}
	files = map[string][]byte{}
	for name := range own {
		files[name] = []byte("1")
	}
	b, err := PublishPage(Publish{Title: "Notes", Page: []byte("<!doctype html><p>two"), Files: files})
	if err != nil {
		t.Fatal(err)
	}
	frame = lanFrameURL(t, lanShared(t, b))
	for name, want := range own {
		if got := lanGet(t, frame+name); got.status != want {
			t.Errorf("%s of a page with no server code: %d, want %d", name, got.status, want)
		}
	}
}

// A guest reads the title of the version the link shows, not of one that
// waits for the user.
func TestLANTitle(t *testing.T) {
	sandbox(t)
	onLAN(t)
	a := lanPublish(t, "", "<!doctype html><title>First</title><p>one")
	title := "Plan"
	if _, err := SetMeta(a.ID, MetaPatch{Title: &title}); err != nil {
		t.Fatal(err)
	}
	link := lanShared(t, a)
	says := func(want string) {
		t.Helper()
		if got := lanGet(t, link); !strings.Contains(got.body, "<title>"+want+"</title>") || !strings.HasPrefix(want, "Raise") && strings.Contains(got.body, "Raise") {
			_, at, _ := strings.Cut(got.body, "<title>")
			t.Errorf("the view is of %.40q, want %q", at, want)
		}
	}
	says("Plan")
	publish := func(title string, asked bool) {
		t.Helper()
		var err error
		if a, err = PublishPage(Publish{ID: a.ID, Title: title, Page: []byte("<!doctype html><p>" + title), Asked: asked}); err != nil {
			t.Fatal(err)
		}
	}
	publish("Raise", true)
	says("Plan")
	publish("Raise, again", false)
	says("Plan")
	// one from before versions kept a title has its page's
	func() {
		defer lock()()
		m, err := readMeta(a.ID)
		if err != nil {
			t.Fatal(err)
		}
		m.Versions[0].Title = ""
		if err := writeMeta(m); err != nil {
			t.Fatal(err)
		}
	}()
	says("First")
	if _, err := UpdateLink(context.Background(), a.ID, 3); err != nil {
		t.Fatal(err)
	}
	says("Raise, again")
}

// A page is served on the network it was shared on alone: on another it
// isn't, back on the first it is again, and shared on the new one it has a
// link of its own.
func TestLANNetwork(t *testing.T) {
	sandbox(t)
	onLAN(t)
	home, office := lanLoop, []netip.Prefix{netip.MustParsePrefix("127.0.0.1/24")}
	move := func(to []netip.Prefix, ok func() bool) {
		t.Helper()
		lanNow.Store(&to)
		kickLAN()
		lanWait(t, "the pages are served on "+to[0].String(), ok)
	}
	serves := func(link string) func() bool { return func() bool { return lanGet(t, link).status == 200 } }
	a, b := lanPublish(t, "Plan", "<!doctype html><p>one"), lanPublish(t, "Menu", "<!doctype html><p>two")
	link := lanShared(t, a)
	frame, u := lanFrameURL(t, link), func() *url.URL { u, _ := url.Parse(link); return u }()
	l, _ := LANShared(a.ID)
	if !l.at(netip.MustParsePrefix("127.0.0.9/8")) || l.at(office[0]) || l.at(netip.MustParsePrefix("10.0.0.1/8")) {
		t.Errorf("shared on %v", l.Nets)
	}

	move(office, func() bool {
		c, err := net.Dial("tcp4", u.Host)
		if err == nil {
			c.Close()
		}
		return err != nil
	})
	if st := lanState(t, a); !st.On || !st.Away || st.Down || st.Cant != "" || len(st.URLs) != 0 {
		t.Errorf("on another network: %+v", st)
	}
	menu := lanShared(t, b)
	at := func(s string) string {
		v, _ := url.Parse(s)
		m, _ := url.Parse(menu)
		v.Host = m.Host
		return v.String()
	}
	for what, got := range map[string]lanAnswer{
		"the view": lanGet(t, at(link)), "the page": lanGet(t, at(frame)), "who I am": lanGet(t, at(link)+"now"),
		"the comments": lanDo(t, "POST", at(link)+"comments", `{"op":"list"}`),
	} {
		if got.status != 404 {
			t.Errorf("%s, on another network: %d", what, got.status)
		}
	}

	move(home, serves(link))
	if st := lanState(t, a); st.Away || len(st.URLs) != 1 || st.URLs[0] != link {
		t.Errorf("back on the first: %+v, was %s", st, link)
	}
	if got := lanGet(t, at(menu)); got.status != 404 {
		t.Errorf("the one shared on the other: %d", got.status)
	}

	move(office, serves(menu))
	again := lanShared(t, a)
	if again == link || !serves(again)() || lanGet(t, at(link)).status != 404 {
		t.Errorf("shared on the new network at %s, was %s", again, link)
	}
	if err := ShareLAN(a.ID); err != nil || lanState(t, a).URLs[0] != again {
		t.Errorf("shared twice on one network, it has another link: %v", err)
	}
	move(home, func() bool {
		c, err := net.Dial("tcp4", u.Host)
		if err == nil {
			c.Close()
		}
		return err != nil
	})
	if got := lanGet(t, link).status; got == 200 {
		t.Error("the first link opens again")
	}
}

// A guest who comes back without a cookie is a new one, from the same
// computer: that has its own count, and the computer isn't written down.
func TestLANCommentsFromOneComputer(t *testing.T) {
	sandbox(t)
	onLAN(t)
	a := lanPublish(t, "Plan", "<!doctype html><p>one")
	link := lanShared(t, a)
	l, _ := LANShared(a.ID)
	first := (&lanVisitor{t: t, link: link}).named("Ada").say("one", "")
	one := visitorThread(t, a, first).Comments[0]
	here, err := lanFrom(l.ID, netip.MustParseAddr("127.0.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	other, _ := lanFrom(l.ID, netip.MustParseAddr("127.0.0.2"))
	elsewhere, _ := lanFrom("another", netip.MustParseAddr("127.0.0.1"))
	if here == other || here == elsewhere {
		t.Error("two computers, or two links, have one mark")
	}
	b, err := os.ReadFile(filepath.Join(Dir(), a.ID, "visitors.json"))
	if f, _ := readVisitors(a.ID); err != nil || f.From[one.ID] != here || strings.Contains(string(b), "127.0.0.1") {
		t.Errorf("kept of where it came from: %v %v", f.From, err)
	}
	fill := func(n int, from string) {
		t.Helper()
		if err := changeVisitors(a.ID, func(f *visitorsFile) bool {
			f.Threads, f.From = f.Threads[:1], map[string]string{one.ID: here}
			for i := range n {
				c := one
				c.ID, c.Author = newID(), fmt.Sprint("guest", i/9)
				f.Threads[0].Comments = append(f.Threads[0].Comments[:i+1:i+1], c)
				f.From[c.ID] = from
			}
			return true
		}); err != nil {
			t.Fatal(err)
		}
	}
	says := func() (int, string) {
		n, out := (&lanVisitor{t: t, link: link}).named("Bo").ask("comments", map[string]any{"op": "create", "text": "more"})
		e, _ := out["error"].(map[string]any)
		return n, fmt.Sprint(e["code"])
	}
	fill(lanCommentsFrom-2, here)
	if n, code := says(); n != 200 {
		t.Errorf("the last of one computer's: %d %s", n, code)
	}
	if n, code := says(); n != 429 || code != "limit_reached" {
		t.Errorf("one more of a computer that has %d: %d %s", lanCommentsFrom, n, code)
	}
	fill(lanCommentsFrom, other)
	if n, code := says(); n != 200 {
		t.Errorf("with another computer's %d: %d %s", lanCommentsFrom, n, code)
	}
	fill(lanCommentsFrom-1, here)
	if err := changeVisitors(a.ID, func(f *visitorsFile) bool {
		f.Threads[0].Comments = f.Threads[0].Comments[:1]
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if f, _ := readVisitors(a.ID); len(f.From) != 1 {
		t.Errorf("comments that are gone are counted: %d", len(f.From))
	}
	if n, code := says(); n != 200 {
		t.Errorf("with the others deleted: %d %s", n, code)
	}
}

// A connection that asked for what isn't there is closed: it has no link.
func TestLANConnectionOfNoLink(t *testing.T) {
	sandbox(t)
	onLAN(t)
	link := lanShared(t, lanPublish(t, "Plan", "<!doctype html><p>one"))
	u, _ := url.Parse(link)
	for path, closed := range map[string]bool{u.Path: false, "/nothing-of-the-kind/": true, "/": true} {
		c, err := net.Dial("tcp4", u.Host)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: %s\r\n\r\n", path, u.Host)
		in := bufio.NewReader(c)
		res, err := http.ReadResponse(in, nil)
		if err != nil {
			t.Fatal(path, err)
		}
		io.Copy(io.Discard, res.Body)
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: %s\r\n\r\n", path, u.Host)
		if _, err := in.ReadByte(); (err != nil) != closed || os.IsTimeout(err) {
			t.Errorf("%.8s: %d, then %v", path, res.StatusCode, err)
		}
		c.Close()
	}
	if b, err := json.Marshal(lanState(t, lanPublish(t, "Two", "<!doctype html>"))); err != nil || strings.Contains(string(b), "away") {
		t.Errorf("a page not shared: %s %v", b, err)
	}
}
