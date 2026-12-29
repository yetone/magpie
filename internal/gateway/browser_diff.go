package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
)

// An action's answer ends with the page after it, the whole tree again:
// up to 30,000 characters on every click, most of it what the model read
// one call before. The gateway remembers the tree each session last read
// of each tab, and answers an action with what changed since (+ added,
// - gone, ~ changed, each under the nearest line above it for where),
// the way Codex's browser answers with a diff of its accessibility tree.
// The whole tree comes instead on a new document, when the changes are
// as long as half of it, after browserDiffRun answers in a row or
// browserDiffAge since the last whole one (a model whose context was
// compacted has lost it), and always for the snapshot action. The
// extension is unchanged: any version's answers are read the same.

// browserDiffRun is how many answers in a row may be changes before one
// is the whole tree again.
const browserDiffRun = 12

// browserDiffAge is how long after the last whole tree a tab's answers
// may be changes.
const browserDiffAge = 10 * time.Minute

// browserDiffKeep is how many tabs' trees the gateway keeps, every
// session's together; the oldest read goes first.
const browserDiffKeep = 256

// browserDiffMost is how many changed lines the diff looks for before it
// gives up and the whole tree is sent: past that a diff is no saving.
const browserDiffMost = 600

// browserPageRe is the head of a page in an answer: its tab and address,
// then its count of refs and a blank line, the tree after
// (background.js's page and browser_snapshot).
// browserDiffText is the longest answer a tree is read out of and kept: the
// extension cuts a tree at 200,000 characters.
const browserDiffText = 1 << 20

var browserPageRe = lazyre.New(`(?m)^Tab t(\d+): (.*)\n(\d+ refs[^\n]*)\n\n`)

// browserCutRe is the line the extension ends a tree cut at its length
// with.
var browserCutRe = lazyre.New(`\n… \(cut at \d+ characters of \d+[^\n]*\)$`)

var browserRefRe = lazyre.New(`\[ref=(e\d+)\]`)

type browserSeen struct {
	doc   string   // the address the tree is of, without its #fragment
	lines []string // the tree as the model last read it
	full  time.Time
	diffs int // answers given as changes since the last whole tree
	at    time.Time
}

type browserPages struct {
	mu   sync.Mutex
	seen map[string]*browserSeen // session + tab → its tree
}

// browserPage is the page an answer's text ends with.
type browserPage struct {
	start, end int // where the tree is in the text
	tab, doc   string
	lines      []string
	cut        string // the extension's note that the tree was cut
}

// browserPageIn finds the page s ends with.
func browserPageIn(s string) (browserPage, bool) {
	if len(s) > browserDiffText {
		return browserPage{}, false
	}
	all := browserPageRe.FindAllStringSubmatchIndex(s, -1)
	if len(all) == 0 {
		return browserPage{}, false
	}
	m := all[len(all)-1]
	p := browserPage{start: m[1], end: len(s), tab: s[m[2]:m[3]]}
	head := s[m[4]:m[5]]
	if i := strings.LastIndex(head, " — "); i >= 0 {
		p.doc, _, _ = strings.Cut(head[i+len(" — "):], "#")
	}
	tree := s[p.start:]
	if c := browserCutRe.FindStringIndex(tree); c != nil {
		p.cut = tree[c[0]+1:]
		tree = tree[:c[0]]
	}
	if tree == "" || strings.HasPrefix(tree, "(the page shows nothing)") {
		p.lines = nil
	} else {
		p.lines = strings.Split(tree, "\n")
	}
	return p, true
}

// seenKey is session's tab's key in pages.
func seenKey(session, tab string) string { return session + "\x00" + tab }

// keep remembers p as the tree read under key; whole says it was sent
// whole, not as changes.
func (b *browserPages) keep(key string, p browserPage, whole bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.seen == nil {
		b.seen = map[string]*browserSeen{}
	}
	now := time.Now()
	s := b.seen[key]
	if s == nil {
		if len(b.seen) >= browserDiffKeep {
			var old string
			var oldAt time.Time
			for k, v := range b.seen {
				if old == "" || v.at.Before(oldAt) {
					old, oldAt = k, v.at
				}
			}
			delete(b.seen, old)
		}
		s = &browserSeen{}
		b.seen[key] = s
	}
	s.doc, s.lines, s.at = p.doc, p.lines, now
	if whole {
		s.full, s.diffs = now, 0
	} else {
		s.diffs++
	}
}

func (b *browserPages) get(key string) *browserSeen {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.seen[key]
	if s == nil {
		return nil
	}
	c := *s
	return &c
}

// browserSeePage rewrites the page text ends with as what changed since
// session last read that tab, when that is shorter, and remembers the
// page as read. whole sends it whole whatever was read before (the
// snapshot action), remember false leaves what was read as it was (a
// scoped snapshot, which shows part of the page).
func (b *browserPages) see(session, text string, whole, remember bool) string {
	p, ok := browserPageIn(text)
	if !ok {
		return text
	}
	key := seenKey(session, p.tab)
	if !remember {
		return text
	}
	was := b.get(key)
	out := text
	sent := true // whole
	if !whole && was != nil && was.doc == p.doc && was.diffs < browserDiffRun && time.Since(was.full) < browserDiffAge && len(was.lines) > 0 {
		if d, ok := browserDiff(was.lines, p.lines, p.cut != ""); ok {
			body := text[p.start:]
			if len(d) < len(body)/2 {
				out = text[:p.start] + d
				sent = false
			}
		}
	}
	b.keep(key, p, sent)
	return out
}

// browserDiff is the changes from a to b as the model reads them, or
// false past browserDiffMost changes. cut says b was cut at its length:
// lines gone at its end are past the cut, not off the page.
func browserDiff(a, b []string, cut bool) (string, bool) {
	ops, ok := myers(a, b, browserDiffMost)
	if !ok {
		return "", false
	}
	if cut {
		for len(ops) > 0 && ops[len(ops)-1].kind == '-' {
			ops = ops[:len(ops)-1]
		}
	}
	changed := 0
	for _, o := range ops {
		if o.kind != '=' {
			changed++
		}
	}
	if changed == 0 {
		say := fmt.Sprintf("The page reads as it did when you last read it (%d lines): nothing changed.", len(b))
		if cut {
			say += " (It goes on past what was read.)"
		}
		return say, true
	}
	var out strings.Builder
	out.WriteString("Changed since you last read this page (+ added, - gone, ~ changed, each under the line it is in; the rest is as it was):\n")
	shown := map[int]bool{} // lines of b given as context or as changes
	for i := 0; i < len(ops); {
		if ops[i].kind == '=' {
			i++
			continue
		}
		j := i
		for j < len(ops) && ops[j].kind != '=' {
			j++
		}
		hunk := ops[i:j]
		// where it is: the nearest line above it, in b, that holds it
		first := hunk[0]
		at := first.bi // b's line the hunk comes before or is
		indent := indentOf(lineOf(first, a, b))
		for k := at - 1; k >= 0; k-- {
			if indentOf(b[k]) < indent {
				if !shown[k] {
					out.WriteString("  " + b[k] + "\n")
					shown[k] = true
				}
				break
			}
		}
		// a line that only changed (its value, its state) is one ~ line
		gone := map[string]bool{}
		added := map[string]bool{}
		for _, o := range hunk {
			if r := browserRefRe.FindStringSubmatch(lineOf(o, a, b)); r != nil {
				if o.kind == '-' {
					gone[r[1]] = true
				} else {
					added[r[1]] = true
				}
			}
		}
		for _, o := range hunk {
			line := lineOf(o, a, b)
			ref := ""
			if r := browserRefRe.FindStringSubmatch(line); r != nil {
				ref = r[1]
			}
			switch {
			case o.kind == '-' && ref != "" && added[ref]:
				continue
			case o.kind == '+' && ref != "" && gone[ref]:
				out.WriteString("~ " + line + "\n")
			default:
				out.WriteString(string(o.kind) + " " + line + "\n")
			}
			if o.kind == '+' {
				shown[o.bi] = true
			}
		}
		i = j
	}
	if cut {
		out.WriteString("(The page goes on past what was read: take a snapshot with ref, or interactive, to read the rest.)\n")
	}
	return strings.TrimRight(out.String(), "\n"), true
}

func lineOf(o diffOp, a, b []string) string {
	if o.kind == '-' {
		return a[o.ai]
	}
	return b[o.bi]
}

func indentOf(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

// diffOp is one line of a diff: kept (=), gone from a (-) or added in b
// (+); ai and bi are where it is in each (bi, for a gone line, is the
// line of b it comes before).
type diffOp struct {
	kind   byte
	ai, bi int
}

// myers is the shortest edit from a to b (Myers' O(ND) diff), or false
// when it takes more than most edits.
func myers(a, b []string, most int) ([]diffOp, bool) {
	n, m := len(a), len(b)
	// the common start and end are kept as they are, cheaply
	pre := 0
	for pre < n && pre < m && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < n-pre && suf < m-pre && a[n-1-suf] == b[m-1-suf] {
		suf++
	}
	ca, cb := a[pre:n-suf], b[pre:m-suf]
	N, M := len(ca), len(cb)
	var mid []diffOp
	switch {
	case N == 0:
		for j := range M {
			mid = append(mid, diffOp{'+', pre, pre + j})
		}
	case M == 0:
		for i := range N {
			mid = append(mid, diffOp{'-', pre + i, pre})
		}
	default:
		lim := min(N+M, most)
		// trace[d] is v as it was before step d, kept from -d-1 to d+1:
		// all that step reads
		off := lim + 1
		v := make([]int, 2*lim+3)
		var trace [][]int
		found := false
		for d := 0; d <= lim && !found; d++ {
			trace = append(trace, append([]int(nil), v[off-d-1:off+d+2]...))
			for k := -d; k <= d; k += 2 {
				var x int
				if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
					x = v[off+k+1]
				} else {
					x = v[off+k-1] + 1
				}
				y := x - k
				for x < N && y < M && ca[x] == cb[y] {
					x++
					y++
				}
				v[off+k] = x
				if x >= N && y >= M {
					found = true
					break
				}
			}
		}
		if !found {
			return nil, false
		}
		// back through the trace, from the end
		x, y := N, M
		for d := len(trace) - 1; d >= 0; d-- {
			vd := trace[d]
			at := func(k int) int { return vd[k+d+1] }
			k := x - y
			var pk int
			if k == -d || (k != d && at(k-1) < at(k+1)) {
				pk = k + 1
			} else {
				pk = k - 1
			}
			px := at(pk)
			py := px - pk
			for x > px && y > py {
				x--
				y--
				mid = append(mid, diffOp{'=', pre + x, pre + y})
			}
			if d > 0 {
				if x == px {
					y--
					mid = append(mid, diffOp{'+', pre + x, pre + y})
				} else {
					x--
					mid = append(mid, diffOp{'-', pre + x, pre + y})
				}
			}
		}
		for i, j := 0, len(mid)-1; i < j; i, j = i+1, j-1 {
			mid[i], mid[j] = mid[j], mid[i]
		}
	}
	ops := make([]diffOp, 0, pre+len(mid)+suf)
	for i := range pre {
		ops = append(ops, diffOp{'=', i, i})
	}
	ops = append(ops, mid...)
	for i := range suf {
		ops = append(ops, diffOp{'=', n - suf + i, m - suf + i})
	}
	return ops, true
}

// browserStaleRe is a failure whose ref no longer names one element: the
// page as it is now comes with it, so the model picks a ref from it
// without another call.
var browserStaleRe = lazyre.New(`^(STALE_REF|AMBIGUOUS):`)

// browserSee gives result, an answer of tool to session, its page as what
// changed since session last read the tab, and a ref that failed the page
// as it is now.
func (s *Server) browserSee(r *http.Request, session, tool string, args json.RawMessage, result map[string]any) {
	var a struct {
		Interactive bool
		Ref, Tab    string
	}
	json.Unmarshal(args, &a)
	prefix := session
	if c := s.browser.forSession(session); c != nil {
		prefix += "\x00" + c.id // two browsers number their tabs apart
	}
	content, _ := result["content"].([]any)
	if result["isError"] == true {
		if len(content) == 0 {
			return
		}
		first, _ := content[0].(map[string]any)
		say, _ := first["text"].(string)
		if first == nil || !browserStaleRe.MatchString(say) {
			return
		}
		snap := map[string]any{}
		if a.Tab != "" {
			snap["tab"] = a.Tab
		}
		sargs, _ := json.Marshal(snap)
		out, err := s.browser.call(r.Context(), session, "browser_snapshot", sargs)
		if err != nil {
			return
		}
		var now struct {
			Content []struct{ Type, Text string }
			IsError bool
		}
		if json.Unmarshal(out, &now) != nil || now.IsError || len(now.Content) == 0 || now.Content[0].Type != "text" {
			return
		}
		page := s.browser.pages.see(prefix, now.Content[0].Text, false, true)
		// the extension's advice to take a snapshot is answered here
		for _, hint := range []string{"\nTake a snapshot and use a ref from it.", "\nTake a snapshot and pick one."} {
			say = strings.Replace(say, hint, "", 1)
		}
		first["text"] = say + "\n\nThe page now, no snapshot needed: pick the ref from it.\n" + page
		return
	}
	whole := tool == "browser_snapshot"
	remember := !whole || (!a.Interactive && a.Ref == "")
	for _, c := range content {
		m, ok := c.(map[string]any)
		if !ok || m["type"] != "text" {
			continue
		}
		if t, ok := m["text"].(string); ok {
			if _, has := browserPageIn(t); has {
				m["text"] = s.browser.pages.see(prefix, t, whole, remember)
			}
		}
	}
}
