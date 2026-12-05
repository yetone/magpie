package gateway

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// a page as background.js's page() writes it, its tree as snapshot.js
// does
func browserPageText(tab, title, url string, tree []string) string {
	return fmt.Sprintf("Tab t%s: %s — %s\n%d refs\n\n%s", tab, title, url, len(tree), strings.Join(tree, "\n"))
}

// a sign-in form, long enough that a field's change is a small part of
// it, as a real page's tree is
func browserFormTree() []string {
	t := []string{
		`- banner`,
		`  - link "Home" [ref=e1]`,
		`  - navigation "Main"`,
	}
	for i := range 30 {
		t = append(t, fmt.Sprintf(`    - link "Section %d" [ref=e%d]`, i, 100+i))
	}
	return append(t,
		`- main`,
		`  - heading "Sign in" [level=1]`,
		`  - form "Sign in"`,
		`    - textbox "Email" [ref=e3]`,
		`    - checkbox "Remember me" [ref=e4]`,
		`    - button "Continue" [ref=e5]`,
		`- contentinfo`,
		`  - link "Privacy" [ref=e6]`,
	)
}

func replaced(tree []string, from, to string) []string {
	out := append([]string(nil), tree...)
	for i, l := range out {
		if l == from {
			out[i] = to
			return out
		}
	}
	panic("no line " + from)
}

// An action's page comes back as what changed since the model read it:
// a field that took a value is one ~ line under the line it is in, an
// element that appeared a + line, one that went a - line; nothing else
// of the page is sent again.
func TestBrowserDiffShowsWhatChanged(t *testing.T) {
	a := browserFormTree()
	b := replaced(a, `    - textbox "Email" [ref=e3]`, `    - textbox "Email" [ref=e3]: "me@example.com"`)
	b = replaced(b, `    - checkbox "Remember me" [ref=e4]`, `    - checkbox "Remember me" [checked] [ref=e4]`)
	b = replaced(b, `  - link "Privacy" [ref=e6]`, `  - link "Terms" [ref=e7]`)
	var p browserPages
	first := p.see("s", browserPageText("1", "Sign in", "https://example.com/login", a), false, true)
	if !strings.Contains(first, `link "Section 29"`) {
		t.Fatalf("the first read of a page wasn't whole:\n%s", first)
	}
	got := p.see("s", "Typed into e3.\n\n"+browserPageText("1", "Sign in", "https://example.com/login#top", b), false, true)
	for _, want := range []string{
		"Typed into e3.\n\nTab t1: Sign in — https://example.com/login#top\n",
		"Changed since you last read this page",
		`  - form "Sign in"` + "\n" + `~     - textbox "Email" [ref=e3]: "me@example.com"` + "\n" + `~     - checkbox "Remember me" [checked] [ref=e4]`,
		`  - contentinfo` + "\n" + `-   - link "Privacy" [ref=e6]` + "\n" + `+   - link "Terms" [ref=e7]`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the answer lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Section 12") || strings.Contains(got, `textbox "Email" [ref=e3]`+"\n") {
		t.Errorf("lines that didn't change were sent again:\n%s", got)
	}
	same := p.see("s", "Clicked e5.\n\n"+browserPageText("1", "Sign in", "https://example.com/login", b), false, true)
	if !strings.Contains(same, "nothing changed") || strings.Contains(same, "Section 1") {
		t.Errorf("an unchanged page wasn't said to be unchanged:\n%s", same)
	}
}

// The whole page comes instead: on another address, from the snapshot
// action, when the changes are most of the page, after browserDiffRun
// answers of changes, and in another session or tab; a snapshot of part
// of the page leaves what was read as it was.
func TestBrowserDiffSendsTheWholePageWhenItHelps(t *testing.T) {
	a := browserFormTree()
	b := replaced(a, `    - textbox "Email" [ref=e3]`, `    - textbox "Email" [ref=e3]: "x"`)
	whole := func(s string) bool {
		return strings.Contains(s, `link "Section 29"`) && !strings.Contains(s, "Changed since")
	}
	page := func(tab, url string, tree []string) string { return browserPageText(tab, "T", url, tree) }
	var p browserPages
	p.see("s", page("1", "https://a.example/", a), false, true)
	if got := p.see("s", page("1", "https://a.example/next", b), false, true); !whole(got) {
		t.Errorf("another address came as changes:\n%s", got)
	}
	if got := p.see("s", page("1", "https://a.example/next", a), true, true); !whole(got) {
		t.Errorf("the snapshot action came as changes:\n%s", got)
	}
	if got := p.see("other", page("1", "https://a.example/next", b), false, true); !whole(got) {
		t.Errorf("another session's first read came as changes:\n%s", got)
	}
	if got := p.see("s", page("2", "https://a.example/next", b), false, true); !whole(got) {
		t.Errorf("another tab's first read came as changes:\n%s", got)
	}
	// most of the page changed
	var c []string
	for _, l := range a {
		c = append(c, l+" x")
	}
	if got := p.see("s", page("1", "https://a.example/next", c), false, true); !whole(got) {
		t.Errorf("a page changed throughout came as changes:\n%s", got)
	}
	// a scoped snapshot shows part of the page: what was read stays
	p.see("s", page("1", "https://a.example/next", []string{`- button "Only" [ref=e9]`}), true, false)
	if got := p.see("s", page("1", "https://a.example/next", c), false, true); whole(got) || !strings.Contains(got, "nothing changed") {
		t.Errorf("a ref's snapshot replaced what was read of the page:\n%s", got)
	}
	// a long run of changes ends in the whole page
	p.see("s", page("1", "https://a.example/next", c), true, true)
	n := 0
	for i := range browserDiffRun + 1 {
		tree := c
		if i%2 == 0 {
			tree = replaced(c, a[len(a)-1]+" x", a[len(a)-1]+" y")
		}
		if whole(p.see("s", page("1", "https://a.example/next", tree), false, true)) {
			n = i + 1
			break
		}
	}
	if n != browserDiffRun+1 {
		t.Errorf("the whole page came again after %d answers, want %d", n, browserDiffRun+1)
	}
}

// A tree the extension cut at its length ends early: its lines past the
// cut are not gone from the page.
func TestBrowserDiffKeepsWhatACutLeftOut(t *testing.T) {
	a := browserFormTree()
	b := replaced(a, `    - textbox "Email" [ref=e3]`, `    - textbox "Email" [ref=e3]: "x"`)
	b = b[:len(b)-2]
	var p browserPages
	p.see("s", browserPageText("1", "T", "https://a.example/", a), false, true)
	got := p.see("s", browserPageText("1", "T", "https://a.example/", b)+"\n… (cut at 900 characters of 960: pass interactive: true for only what can be acted on, or ref to read one part)", false, true)
	if !strings.Contains(got, `~     - textbox "Email" [ref=e3]: "x"`) || strings.Contains(got, "- contentinfo") || !strings.Contains(got, "goes on past what was read") {
		t.Errorf("a cut tree's end was read as gone:\n%s", got)
	}
}

func TestMyersIsShortest(t *testing.T) {
	for _, c := range []struct{ a, b string }{
		{"abcabba", "cbabac"}, {"", "abc"}, {"abc", ""}, {"abc", "abc"}, {"axbxc", "abc"}, {"kitten", "sitting"},
	} {
		a, b := strings.Split(c.a, ""), strings.Split(c.b, "")
		if c.a == "" {
			a = nil
		}
		if c.b == "" {
			b = nil
		}
		ops, ok := myers(a, b, 100)
		if !ok {
			t.Fatalf("%q→%q: gave up", c.a, c.b)
		}
		var ga, gb []string
		edits := 0
		for _, o := range ops {
			switch o.kind {
			case '=':
				ga, gb = append(ga, a[o.ai]), append(gb, b[o.bi])
			case '-':
				ga = append(ga, a[o.ai])
				edits++
			case '+':
				gb = append(gb, b[o.bi])
				edits++
			}
		}
		if strings.Join(ga, "") != c.a || strings.Join(gb, "") != c.b {
			t.Errorf("%q→%q: ops make %q→%q", c.a, c.b, strings.Join(ga, ""), strings.Join(gb, ""))
		}
		if want := lcsEdits(a, b); edits != want {
			t.Errorf("%q→%q: %d edits, the shortest is %d", c.a, c.b, edits, want)
		}
	}
	if _, ok := myers(strings.Split("abcdefgh", ""), strings.Split("ABCDEFGH", ""), 4); ok {
		t.Error("a diff past its most edits wasn't given up")
	}
}

func lcsEdits(a, b []string) int {
	d := make([][]int, len(a)+1)
	for i := range d {
		d[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				d[i][j] = d[i+1][j+1] + 1
			} else {
				d[i][j] = max(d[i+1][j], d[i][j+1])
			}
		}
	}
	return len(a) + len(b) - 2*d[0][0]
}

// Through the gateway: the snapshot action is whole, a click after it
// answers with the change, and a ref gone stale comes with the page as it
// is now, so the model picks again without a snapshot of its own.
func TestBrowserActionsAnswerWithTheChanges(t *testing.T) {
	fresh(t)
	s := New()
	srv := httptest.NewServer(lanGuard(s.Handler()))
	t.Cleanup(srv.Close)
	a := browserFormTree()
	b := replaced(a, `    - checkbox "Remember me" [ref=e4]`, `    - checkbox "Remember me" [checked] [ref=e4]`)
	var mu sync.Mutex
	var tools []string
	fakeExtension(t, srv.URL, func(_, _, tool string, args map[string]any) any {
		mu.Lock()
		tools = append(tools, tool)
		n := len(tools)
		mu.Unlock()
		text := func(s string) any { return map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}} }
		switch {
		case tool == "browser_snapshot" && n == 1:
			return text(browserPageText("7", "Sign in", "https://example.com/login", a))
		case tool == "browser_snapshot":
			return text(browserPageText("7", "Sign in", "https://example.com/login", b))
		case tool == "browser_click" && args["ref"] == "e4":
			return text("Clicked e4.\n\n" + browserPageText("7", "Sign in", "https://example.com/login", b))
		case tool == "browser_click":
			return map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": "STALE_REF: e99 isn't on the page now.\nTake a snapshot and use a ref from it."}}}
		}
		return text("?")
	})
	browserConnected(t, s)
	h := lanGuard(s.Handler())
	call := func(args map[string]any) imageReply {
		return readImageReply(t, browserPost(h, "127.0.0.1:5000", imageToolCall("browser", args)))
	}
	if got := call(map[string]any{"action": "snapshot"}).Result.Content[0].Text; !strings.Contains(got, "Section 29") {
		t.Fatalf("the first snapshot wasn't whole:\n%s", got)
	}
	m := call(map[string]any{"action": "click", "ref": "e4"})
	got := m.Result.Content[0].Text
	if m.Result.IsError || !strings.Contains(got, `~     - checkbox "Remember me" [checked] [ref=e4]`) || strings.Contains(got, "Section 3") {
		t.Fatalf("the click's answer wasn't the change:\n%s", got)
	}
	m = call(map[string]any{"action": "click", "ref": "e99"})
	got = m.Result.Content[0].Text
	if !m.Result.IsError || !strings.HasPrefix(got, "STALE_REF: e99") || !strings.Contains(got, "nothing changed") || strings.Contains(got, "Take a snapshot") {
		t.Fatalf("a stale ref's failure didn't come with the page:\n%s", got)
	}
	m = call(map[string]any{"action": "snapshot"})
	if got := m.Result.Content[0].Text; !strings.Contains(got, "Section 29") {
		t.Fatalf("the snapshot action wasn't whole:\n%s", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := "browser_snapshot browser_click browser_click browser_snapshot browser_snapshot"; strings.Join(tools, " ") != want {
		t.Errorf("the extension was asked %v, want %s", tools, want)
	}
}

// The run action carries out a script's steps one by one, in the tab the
// run names, gives the script each step's answer and browser.find's refs,
// and ends with the page after it as changes; it refuses a run inside a
// run.
func TestBrowserRunChainsTheSteps(t *testing.T) {
	fresh(t)
	s := New()
	srv := httptest.NewServer(lanGuard(s.Handler()))
	t.Cleanup(srv.Close)
	a := browserFormTree()
	b := replaced(a, `    - textbox "Email" [ref=e3]`, `    - textbox "Email" [ref=e3]: "me@example.com"`)
	type step struct {
		tool string
		args map[string]any
	}
	var mu sync.Mutex
	var steps []step
	fakeExtension(t, srv.URL, func(_, _, tool string, args map[string]any) any {
		mu.Lock()
		steps = append(steps, step{tool, args})
		n := len(steps)
		mu.Unlock()
		text := func(s string) any { return map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}} }
		tree := b
		if n == 1 {
			tree = a
		}
		switch tool {
		case "browser_snapshot":
			if args["interactive"] == true {
				return text(browserPageText("7", "Sign in", "https://example.com/login", []string{`- textbox "Email" [ref=e3]`, `- button "Continue" [ref=e5]`, `- link "Continue as guest" [ref=e8]`}))
			}
			return text(browserPageText("7", "Sign in", "https://example.com/login", tree))
		case "browser_type":
			return text("Typed into e3.\n\n" + browserPageText("7", "Sign in", "https://example.com/login", b))
		}
		return text("?")
	})
	browserConnected(t, s)
	h := lanGuard(s.Handler())
	call := func(args map[string]any) imageReply {
		return readImageReply(t, browserPost(h, "127.0.0.1:5000", imageToolCall("browser", args)))
	}
	call(map[string]any{"action": "snapshot", "tab": "t7"})
	m := call(map[string]any{"action": "run", "tab": "t7", "args": map[string]any{"email": "me@example.com"}, "code": `
		const typed = await browser.type({ref: "e3", text: args.email});
		const found = await browser.find("Continue");
		console.log(typed.split("\n")[0]);
		return found.map((f) => f.ref);
	`})
	var all []string
	for _, c := range m.Result.Content {
		all = append(all, c.Text)
	}
	got := strings.Join(all, "\n")
	if m.Result.IsError || !strings.Contains(got, `"e5",`) || !strings.Contains(got, `"e8"`) || !strings.Contains(got, "Typed into e3.") || !strings.Contains(got, "The page after the code:") || !strings.Contains(got, `~     - textbox "Email" [ref=e3]: "me@example.com"`) {
		t.Fatalf("the run's answer:\n%s", got)
	}
	if strings.Contains(got, "Section 3") {
		t.Errorf("the run's answer sent the whole page:\n%s", got)
	}
	mu.Lock()
	var seen []string
	for _, st := range steps[1:] {
		seen = append(seen, st.tool)
		if st.args["tab"] != "t7" {
			t.Errorf("%s went to tab %v, not the run's t7", st.tool, st.args["tab"])
		}
	}
	mu.Unlock()
	if want := "browser_type browser_snapshot browser_snapshot"; strings.Join(seen, " ") != want {
		t.Errorf("the run asked the extension %v, want %s", seen, want)
	}
	m = call(map[string]any{"action": "run", "code": `return await browser.run({code: "return 1"})`})
	if got := m.Result.Content[0].Text; !m.Result.IsError || !strings.Contains(got, "can't run another") {
		t.Errorf("a run inside a run wasn't refused:\n%s", got)
	}
	m = call(map[string]any{"action": "run"})
	if !m.Result.IsError || !strings.Contains(m.Result.Content[0].Text, "run needs code") {
		t.Errorf("a run without code: %+v", m.Result)
	}
}
