package sessions

// Searching what was said: the Sessions page's filter finds a session by a
// word of its conversation, not only by its title, folder, id or model
// (YOU on Discord: gateway sessions are named ses_…, and what was said is
// how they are remembered). Each session's own file is read only as far as
// its first match; a file that doesn't hold the words at all, as bytes, is
// left after one pass without decoding a line of it.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/settings"
)

// Hit is where a session said what was searched for: a few words either
// side of the match, on one line.
type Hit struct {
	Role   string `json:"role"`
	Kind   string `json:"kind"`
	Before string `json:"before"`
	Match  string `json:"match"`
	After  string `json:"after"`
}

const (
	hitBefore = 36  // runes kept before a match
	hitAfter  = 120 // and after it
)

// errFound stops a read at the first match a reader would want.
var errFound = errors.New("found")

// fold is a text lowered rune by rune, so a rune's index in it is its index
// in the text itself.
func fold(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// NeedleOf is a query as it is matched: lowered, its spaces made one.
func NeedleOf(q string) string {
	return fold(strings.Join(strings.Fields(q), " "))
}

// needleTerms are what a needle (NeedleOf) asks one part to hold, each
// somewhere in it: its words, and words in quotes as one phrase, side by
// side. Two words are both words anywhere in the part, not the two side
// by side: cryingLiu on X found "alpha 和 beta" by alpha and by beta, and
// by "alpha beta" not at all. A quote without its pair is a space.
func needleTerms(needle string) []string {
	var out []string
	seen := map[string]bool{}
	put := func(t string) {
		if t = strings.TrimSpace(t); t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	segs := strings.Split(needle, `"`)
	paired := len(segs)%2 == 1
	for i, seg := range segs {
		if i%2 == 1 && (paired || i < len(segs)-1) {
			put(seg)
			continue
		}
		for _, w := range strings.Fields(seg) {
			put(w)
		}
	}
	return out
}

// hitSpan is the most runes a match spans to take in every term: further
// apart, the first of them is the match.
const hitSpan = 80

// matchIn is where in text (its runes, each run of space one) every term
// is, as one match: from the first term to the end of the last when they
// are hitSpan runes or fewer apart, else the first alone; at and n count
// runes. ok is false unless every term is there.
func matchIn(text []rune, terms []string) (at, n int, ok bool) {
	if len(terms) == 0 {
		return 0, 0, false
	}
	low := fold(string(text))
	lo, hi, first := -1, -1, 0
	for i, t := range terms {
		b := strings.Index(low, t)
		if b < 0 {
			return 0, 0, false
		}
		if lo < 0 || b < lo {
			lo, first = b, i
		}
		hi = max(hi, b+len(t))
	}
	at = utf8.RuneCountInString(low[:lo])
	end := utf8.RuneCountInString(low[:hi])
	if end-at > hitSpan {
		end = at + utf8.RuneCountInString(terms[first])
	}
	return at, end - at, true
}

// matchText is matchIn over text, else over text with its URL escapes
// undone (urlUnescaped), its spaces again made one: lucgry on Discord
// found nothing by api.example.com in %2Fapi.example.com. matched is the
// text the match is in.
func matchText(text []rune, terms []string) (matched []rune, at, n int, ok bool) {
	if at, n, ok = matchIn(text, terms); ok {
		return text, at, n, true
	}
	plain, escaped := urlUnescaped(string(text))
	if !escaped {
		return text, 0, 0, false
	}
	matched = []rune(strings.Join(strings.Fields(plain), " "))
	if at, n, ok = matchIn(matched, terms); ok {
		return matched, at, n, true
	}
	return text, 0, 0, false
}

// urlUnescaped is text with each run of URL escapes (%2F, %E4%BD%A0)
// undone, and whether there was one; a run that doesn't make UTF-8 is
// left as it is.
func urlUnescaped(text string) (string, bool) {
	if !strings.Contains(text, "%") {
		return text, false
	}
	hex := func(c byte) (byte, bool) {
		switch {
		case '0' <= c && c <= '9':
			return c - '0', true
		case 'a' <= c && c <= 'f':
			return c - 'a' + 10, true
		case 'A' <= c && c <= 'F':
			return c - 'A' + 10, true
		}
		return 0, false
	}
	var b strings.Builder
	var room [32]byte
	done := 0 // text up to here is in b
	for i := 0; i < len(text); {
		at := strings.IndexByte(text[i:], '%')
		if at < 0 {
			break
		}
		i += at
		// a run is undone together, as one character's bytes are
		j, run := i, room[:0]
		for j+2 < len(text) && text[j] == '%' {
			h, ok1 := hex(text[j+1])
			l, ok2 := hex(text[j+2])
			if !ok1 || !ok2 {
				break
			}
			run = append(run, h<<4|l)
			j += 3
		}
		if len(run) > 0 && utf8.Valid(run) {
			if done == 0 {
				b.Grow(len(text)) // no text is longer for it
			}
			b.WriteString(text[done:i])
			b.Write(run)
			done = j
		}
		i = max(j, i+1)
	}
	if done == 0 {
		return text, false
	}
	b.WriteString(text[done:])
	return b.String(), true
}

// hitIn finds needle (from NeedleOf) in a part's text, every term of it
// (needleTerms) somewhere in the part, its spaces taken as one, and cuts
// the snippet round the match (matchText).
func hitIn(p Part, needle string) (Hit, bool) {
	if needle == "" || p.Text == "" {
		return Hit{}, false
	}
	text, at, n, ok := matchText([]rune(strings.Join(strings.Fields(p.Text), " ")), needleTerms(needle))
	if !ok {
		return Hit{}, false
	}
	from, to := max(0, at-hitBefore), min(len(text), at+n+hitAfter)
	h := Hit{Role: p.Role, Kind: p.Kind, Before: string(text[from:at]), Match: string(text[at : at+n]), After: string(text[at+n : to])}
	if from > 0 {
		h.Before = "…" + strings.TrimLeft(h.Before, " ")
	}
	if to < len(text) {
		h.After = strings.TrimRight(h.After, " ") + "…"
	}
	return h, true
}

// said says whether a part is something the user or the model said, a
// match there worth more than one in a tool's output or the model's thoughts.
func said(p Part) bool {
	return p.Kind == "text" && (p.Role == "user" || p.Role == "assistant")
}

// searched says whether a part is read at all: not the context an agent
// sends before every request, nor an image.
func searched(p Part) bool {
	return p.Role != "system" && p.Kind != "context" && p.Kind != "image"
}

// matcher keeps the best hit of the parts it is told: the first said, else
// the first anywhere.
type matcher struct {
	needle string
	hit    Hit
	found  bool
}

// add takes a part; false once the hit can't be bettered.
func (m *matcher) add(p Part) bool {
	if !searched(p) {
		return true
	}
	if m.found && !said(p) {
		return true
	}
	h, ok := hitIn(p, m.needle)
	if !ok {
		return true
	}
	m.hit, m.found = h, true
	return !said(p)
}

// rawWords are the needle's words an agent's file must hold byte for
// byte, every one of them on the line a part is read from: its terms'
// words (a space in a phrase may be a line break or a run of them in the
// file, but each word is there as typed), of those with nothing JSON
// escapes. A word that may be escaped is left out, not looked for. A
// word is looked for in its pieces between what a URL escapes (/, :, ?,
// =, …), so api.example.com/v1 is looked for as api.example.com and v1
// in a file that holds %2Fapi.example.com%2Fv1 (matchText).
func rawWords(needle string) []string {
	var out []string
	for _, t := range needleTerms(needle) {
	words:
		for _, w := range strings.Fields(t) {
			for _, r := range w {
				if r < 0x20 || r == '"' || r == '\\' || r == '<' || r == '>' || r == '&' || r == 0x2028 || r == 0x2029 || r == utf8.RuneError {
					continue words
				}
				// a letter whose capital lowers to more or fewer bytes, or a
				// writer that escapes what isn't ASCII, could hide it from bytes
				if r >= utf8.RuneSelf && !unicode.Is(unicode.Han, r) && !unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
					continue words
				}
			}
			for _, piece := range strings.FieldsFunc(w, urlEscaped) {
				if !slices.Contains(out, piece) {
					out = append(out, piece)
				}
			}
		}
	}
	return out
}

// urlEscaped says whether a URL may write r escaped: any ASCII but a
// letter, a digit and - _ . ~ (encodeURIComponent writes ! * ' ( ) as
// they are, other writers don't).
func urlEscaped(r rune) bool {
	return r < utf8.RuneSelf && !('a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || strings.ContainsRune("-_.~", r))
}

// rawNeedle is the longest of rawWords, which a file must hold to hold
// the needle at all; "" when none can be told, and the file is read whole.
func rawNeedle(needle string) string {
	long := ""
	for _, w := range rawWords(needle) {
		if len(w) > len(long) {
			long = w
		}
	}
	return long
}

// mayHold says whether a file can hold needle at all, read as bytes in
// lowered chunks; a packed file or one not read says yes.
func mayHold(ctx context.Context, path, needle string) bool {
	if needle == "" || packed(path) {
		return true
	}
	f, err := os.Open(path)
	if err != nil {
		return true
	}
	defer f.Close()
	nb := []byte(needle)
	keep := len(nb) - 1
	buf := make([]byte, scanBuffer(f, 0)+keep)
	have := 0
	for {
		if ctx.Err() != nil {
			return true
		}
		n, err := io.ReadFull(f, buf[have:])
		have += n
		if containsFold(buf[:have], nb) {
			return true
		}
		if err != nil {
			return !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF)
		}
		copy(buf, buf[have-keep:have])
		have = keep
	}
}

// containsFold says whether b holds needle, A–Z in b taken as a–z; needle
// is lowered already, and what in it isn't ASCII is caseless (rawNeedle).
// It copies nothing: candidates are found by the first byte in either case,
// bounding the second search to before the first hit to stay O(N).
func containsFold(b, needle []byte) bool {
	if len(needle) == 0 {
		return true
	}
	first := needle[0]
	upper := first
	if 'a' <= first && first <= 'z' {
		upper = first - 'a' + 'A'
	}
	for len(b) >= len(needle) {
		lim := b[:len(b)-len(needle)+1]
		i := bytes.IndexByte(lim, first)
		if upper != first {
			ulim := lim
			if i >= 0 {
				ulim = lim[:i]
			}
			if k := bytes.IndexByte(ulim, upper); k >= 0 {
				i = k
			}
		}
		if i < 0 {
			return false
		}
		if equalFoldASCII(b[i:i+len(needle)], needle) {
			return true
		}
		b = b[i+1:]
	}
	return false
}

// equalFoldASCII says whether a, with A–Z lowered, is lower.
func equalFoldASCII(a, lower []byte) bool {
	for i, c := range a {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[i] {
			return false
		}
	}
	return true
}

// SearchSession finds needle (from NeedleOf) in what a session said, read
// from its agent's own file; ErrNoTranscript for an agent whose
// conversations aren't read.
func SearchSession(ctx context.Context, s Session, needle string) (Hit, bool, error) {
	return searchSession(ctx, s, needle, false)
}

// searchSession is SearchSession, of only what the user typed (typedPart)
// when typed.
func searchSession(ctx context.Context, s Session, needle string, typed bool) (Hit, bool, error) {
	if !Reads(s.Agent) {
		return Hit{}, false, ErrNotRead
	}
	if !HasTranscript(s.Agent) || s.Path == "" {
		return Hit{}, false, ErrNoTranscript
	}
	raw := rawNeedle(needle)
	// Crew writes non-ASCII text as JSON escapes. Neither the file nor
	// the line can be ruled out by looking for a literal Chinese word.
	if s.Agent == "kirocrew" && len(needle) != utf8.RuneCountInString(needle) {
		raw = ""
	}
	if linesFile(s) && !mayHold(ctx, s.Path, raw) {
		return Hit{}, false, nil
	}
	if err := ctx.Err(); err != nil {
		return Hit{}, false, err
	}
	m := matcher{needle: needle}
	err := readTranscriptOf(s, lineHolding(needle, raw), m.reading(ctx, typed))
	if err == nil {
		err = ctx.Err()
	}
	return m.hit, m.found, err
}

// searchLines is searchSession reading only the lines at of a session whose
// file is added to line by line (saidGrows). Once up is done it no longer
// reads on from a hit for one that was said.
func searchLines(ctx context.Context, s Session, at []saidSpan, needle string, typed bool, up context.Context) (Hit, bool, error) {
	read := claudeContentOf
	if s.Agent == "codex" {
		read = codexContentOf
	}
	m := matcher{needle: needle}
	keep, part := lineHolding(needle, rawNeedle(needle)), m.reading(ctx, typed)
	more := true
	add := func(input bool, p Part) bool {
		more = part(input, p) && more
		return more
	}
	for i := 0; i < len(at) && more && !(m.found && up.Err() != nil); {
		c := Call{Agent: s.Agent, File: s.Path, From: at[i].lo, To: at[i].hi}
		// what is near is read along with it: a read is of 1 MiB
		for i++; i < len(at) && at[i].lo-c.To <= 1<<20 && c.To-c.From < saidReadOnce; i++ {
			c.To = at[i].hi
		}
		err := read(c, keep, nil, add)
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return m.hit, m.found, err
		}
	}
	return m.hit, m.found, nil
}

// lineHolding says of a line whether it holds every word of needle, so that
// only such a one is decoded: in a long session most lines don't, and a part
// is a line's. nil when raw is "", needle not to be looked for in the bytes.
func lineHolding(needle, raw string) func([]byte) bool {
	if raw == "" {
		return nil
	}
	var words [][]byte
	for _, w := range rawWords(needle) {
		words = append(words, []byte(w))
	}
	return func(b []byte) bool {
		for _, w := range words {
			if !containsFold(b, w) {
				return false
			}
		}
		return true
	}
}

// reading is what a session's reader is given: it tells m of the parts, or
// of what the user typed alone, until m has its hit.
func (m *matcher) reading(ctx context.Context, typed bool) func(bool, Part) bool {
	return func(_ bool, p Part) bool {
		if typed {
			q, ok := typedPart(p)
			if !ok {
				return ctx.Err() == nil
			}
			p = q
		}
		return ctx.Err() == nil && m.add(p)
	}
}

// linesFile says whether s.Path is the file its conversation is written in,
// so that one without the needle's bytes can be passed over unread. An
// OpenCode session's is its info (the messages are elsewhere) or a database,
// and a Cursor chat's a database too, whose newest pages are in its -wal.
// An Antigravity app conversation's is its database, the transcript beside
// it, and a Devin session's may be its database's rows (db#id).
func linesFile(s Session) bool {
	switch s.Agent {
	case "opencode", "zcode", "antigravity", "devin":
		return false
	case "cursor":
		return strings.HasSuffix(s.Path, ".jsonl")
	}
	return true
}

// SearchGateway finds needle in what magpie recorded of a gateway session,
// the parts as its transcript shows them.
func SearchGateway(ctx context.Context, agent, id, needle string) (Hit, bool, error) {
	if err := ctx.Err(); err != nil {
		return Hit{}, false, err
	}
	if !gatewayMayHold(ctx, agent, id, needle) {
		return Hit{}, false, ctx.Err()
	}
	m := matcher{needle: needle}
	_, _, err := readGatewayParts(agent, id, func(_ bool, p Part) bool {
		if ctx.Err() != nil {
			return false
		}
		p, ok := keep(p)
		if !ok {
			return true
		}
		return m.add(p)
	})
	if err != nil {
		return Hit{}, false, err
	}
	if ctx.Err() != nil && !m.found {
		return Hit{}, false, ctx.Err()
	}
	return m.hit, m.found, nil
}

func gatewaySessionPaths(agent, id string) ([]string, error) {
	cutoff := gatewayCutoff(settings.Shared(), time.Now())
	root := gatewayDir()
	gatewayMu.Lock()
	defer gatewayMu.Unlock()
	days, err := gatewayDays(root, cutoff)
	if err != nil {
		return nil, err
	}
	ident := gatewayIdentity(agent, id)
	var paths []string
	for _, day := range days {
		dir := filepath.Join(root, day, ident)
		entries, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.Type().IsRegular() && (strings.HasSuffix(e.Name(), ".json") || e.Name() == "turns.jsonl") {
				paths = append(paths, filepath.Join(dir, e.Name()))
			}
		}
	}
	return paths, nil
}

// ---- a gateway session's title ----------------------------------------------

// gatewayTitles keeps a recorded session's title by the file it was read
// from: its first line is written once and never again.
var gatewayTitles sync.Map // path -> string

// gatewayIdentityTitles keeps a resolved non-empty title by root, oldest
// active day, and identity so repeated listings skip gatewayMu and ReadDir.
var gatewayIdentityTitles sync.Map // "root\x00firstDay\x00ident" -> string

const gatewayTitleLines = 8

// GatewayTitle is what a gateway session was first asked, made one short
// line, from the first turns magpie recorded of it; "" when it recorded
// none or nothing the user wrote.
// A listing of many asks GatewayTitler, or ReadGatewayRecords, once.
func GatewayTitle(agent, id string) string { return GatewayTitler()(agent, id) }

// GatewayTitler is GatewayTitle for a listing's many sessions: whether
// magpie recorded anything at all is asked once, not once a session. A
// Stat and the folder's name for each of ~5000 gateway sessions on each
// poll were ~80 MB of 90 s of polls (#2278).
func GatewayTitler() func(agent, id string) string {
	root := gatewayDir()
	if _, err := os.Stat(root); err != nil {
		// nothing recorded at all, as for most
		return func(string, string) string { return "" }
	}
	// which days each session was recorded on, read once a listing, when
	// its first title is asked: kept for ever (wangdepan on X), there may be
	// years of day folders, more than each session can look in
	cutoff := gatewayCutoff(settings.Shared(), time.Now())
	var once sync.Once
	var where map[string][]string
	return func(agent, id string) string {
		if agent == "" || id == "" {
			return ""
		}
		once.Do(func() { where = gatewayWhere(root, cutoff) })
		return gatewayTitleIn(root, where[gatewayIdentity(agent, id)], agent, id)
	}
}

// gatewayWhere is each recorded session's days after cutoff, by its
// identity, oldest first.
func gatewayWhere(root string, cutoff time.Time) map[string][]string {
	gatewayIndexReads.Add(1)
	where := map[string][]string{}
	days, _ := gatewayDays(root, cutoff)
	for i := len(days) - 1; i >= 0; i-- {
		entries, _ := os.ReadDir(filepath.Join(root, days[i]))
		for _, e := range entries {
			if e.IsDir() {
				where[e.Name()] = append(where[e.Name()], days[i])
			}
		}
	}
	return where
}

// gatewayTitleIn is the title of a session recorded on days (oldest first).
func gatewayTitleIn(root string, days []string, agent, id string) string {
	if len(days) == 0 {
		return ""
	}
	ident := gatewayIdentity(agent, id)
	idKey := root + "\x00" + days[0] + "\x00" + ident
	if t, ok := gatewayIdentityTitles.Load(idKey); ok {
		return t.(string)
	}
	gatewayMu.Lock()
	defer gatewayMu.Unlock()
	for _, day := range days {
		dir := filepath.Join(root, day, ident)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var names []string
		for _, e := range entries {
			if e.Type().IsRegular() && (strings.HasSuffix(e.Name(), ".json") || e.Name() == "turns.jsonl") {
				names = append(names, e.Name())
			}
		}
		// the per-turn files of before are older than a day's turns.jsonl
		sort.Slice(names, func(i, j int) bool {
			if (names[i] == "turns.jsonl") != (names[j] == "turns.jsonl") {
				return names[j] == "turns.jsonl"
			}
			return names[i] < names[j]
		})
		for _, name := range names {
			path := filepath.Join(dir, name)
			if t, ok := gatewayTitles.Load(path); ok {
				if ts := t.(string); ts != "" {
					gatewayIdentityTitles.Store(idKey, ts)
					return ts
				}
				continue
			}
			t, whole := gatewayFileTitle(path, agent, id)
			if t != "" || whole {
				gatewayTitles.Store(path, t)
			}
			if t != "" {
				gatewayIdentityTitles.Store(idKey, t)
				return t
			}
		}
	}
	return ""
}

// gatewayFileTitle reads a recorded file's first turns for the user's first
// words; whole says the answer won't change as the file grows.
func gatewayFileTitle(path, agent, id string) (title string, whole bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", false
	}
	end, err := gatewayCompleteSize(f, info.Size())
	if err != nil {
		return "", false
	}
	scan := bufio.NewScanner(io.LimitReader(f, end))
	scan.Buffer(make([]byte, 64<<10), gatewayTurnMax+1)
	lines := 0
	for scan.Scan() {
		lines++
		var turn GatewayTurn
		if json.Unmarshal(scan.Bytes(), &turn) == nil && turn.Agent == agent && turn.Session == id {
			if t := firstAsked(turn.Input); t != "" {
				return t, true
			}
		}
		if lines >= gatewayTitleLines {
			return "", true
		}
	}
	return "", !strings.HasSuffix(path, ".jsonl")
}

// firstAsked is the first thing the user wrote in a request: not a tag an
// agent wraps its context in, nor an image.
func firstAsked(parts []Part) string {
	for _, p := range parts {
		if p.Role != "user" || p.Kind != "text" {
			continue
		}
		s := strings.TrimSpace(p.Text)
		if typed, _, ok := wbTyped(s); ok && strings.HasPrefix(s, "<") {
			// WorkBuddy's context and the user's words in one block
			s = typed
		}
		if s == "" || strings.HasPrefix(s, "<") || strings.HasPrefix(s, "# AGENTS.md") || s == "[image]" {
			continue
		}
		if t := untagged(s); t != "" {
			return t
		}
	}
	return ""
}
