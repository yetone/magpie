package gateway

import (
	"hash/fnv"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A model can fall into a loop it never leaves: DeepSeek's reasoning went
// on as "Now." "Writing." "Go." "Let me write." "OK." "Producing." … over
// and over, with a word or two changing between rounds, until the reply's
// token limit, and dsh and Pi waited on it the whole time (#1359,
// Moody-Sin). loopGuard reads the reply as the agent is sent it, in any of
// the protocols, and says when its reasoning or its text has become such a
// loop, for the gateway to end the reply with an error the agent can act
// on (holdWriter.cutLoop) rather than let it run on.
//
// The reply is cut into units, its lines and sentences. A loop is a long
// run of units that are nearly all the same few: of the last loopWindow
// units of reasoning, or of text, no more than loopDistinct different
// ones. Ordinary writing doesn't come near it, even when lines repeat:
// code, a table, a list or a log differs from line to line in its names,
// numbers and cells, and a unit with no word in it (a brace, a rule, a
// row of 0x00 or of numbers) isn't counted at all. The cycle need not be exact,
// as the reporter's wasn't ("Here." "Produce." one round, "Final." or
// "Producing." the next).
// An exact cycle is found separately when old, different writing still
// fills the window or the block has more than loopDistinct sentences.
// At least 128 full units repeat a block at least four times. Numeric and
// code-only lines must match too; progress past unitKept bytes counts.
type loopGuard struct {
	pending []byte // what came of an event not yet whole
	think   unitRun
	text    unitRun
	// spoke: the reply has said something the agent acts on, a text or a
	// call, which a reply asked again would say twice
	spoke bool
}

const (
	// loopWindow is how many units of a channel are looked at: 256 of the
	// reporter's lines are about 600 tokens, a moment of a reply that runs
	// to its limit of tens of thousands.
	loopWindow = 256
	// loopDistinct is the most different units the window may hold and
	// still be a loop: the reporter's has 9.
	loopDistinct = 24
	// unitMost is how long a unit grows without a break before it is
	// taken whole, and unitKept how much of it is told apart.
	unitMost = 4096
	unitKept = 256
	// pendingMost bounds an event that never ends, which isn't read.
	pendingMost = 1 << 20
)

// unitRun is one channel's units: its reasoning's, or its text's.
type unitRun struct {
	cur  strings.Builder // the unit being written
	stop bool            // cur ends in a sentence's stop: a space after it ends the unit
	// lettered: cur has a letter in it, for a stop after it to end a
	// sentence
	lettered bool
	ring     [loopWindow]uint64
	n        int // units seen
	counts   map[uint64]*unitCount
	cycle    unitCycle
	// runOn is how many units in a row were cut at unitMost, with no break
	// in them, as the same few words over and over (runOnWords)
	runOn int
}

type unitCount struct {
	n    int
	text string // as it was first written, for the error to quote
	at   int    // when it first came, to quote them in order
}

// loopTrip is what loopGuard found: which channel looped, and on what.
type loopTrip struct {
	reasoning bool
	units     []string // the different units, the most frequent first
	window    int
	// runOn: the loop had no break in it, and units are its words and
	// window how many characters it ran to
	runOn bool
	cycle int // units in a longer exact cycle, 0 for the other checks
}

// feed reads b, the next of the reply as the agent is sent it.
func (g *loopGuard) feed(b []byte) (loopTrip, bool) {
	g.pending = append(g.pending, b...)
	for {
		end := eventEnd(g.pending)
		if end < 0 {
			break
		}
		ev := g.pending[:end]
		think, text := eventWords(ev)
		g.pending = g.pending[end:]
		if think != "" {
			if t, ok := g.think.add(think); ok {
				t.reasoning = true
				return t, true
			}
		}
		if !g.spoke {
			if text != "" {
				g.spoke = true
			} else {
				content, said, reasoning, _ := timingKind(ev)
				g.spoke = said || content && !reasoning
			}
		}
		if text != "" {
			if t, ok := g.text.add(text); ok {
				return t, true
			}
		}
	}
	if len(g.pending) == 0 {
		g.pending = nil
	} else if len(g.pending) > pendingMost {
		g.pending = nil
	}
	return loopTrip{}, false
}

func sseStr(raw []byte) string {
	if s, ok := unquoteJSON(raw); ok {
		return s
	}
	return ""
}

// eventWords is what one event of a reply says, in any protocol: its
// reasoning and its text. Calls, starts, stops and usage say nothing here.
func eventWords(ev []byte) (think, text string) {
	if !bodyHas(ev, `delta`) && !bodyHas(ev, `candidates`) {
		return "", "" // most events that aren't content, without reading them
	}
	_, data := eventPartsBytes(ev)
	raw := trimJSON(data)
	if len(raw) < 2 || raw[0] != '{' || !jsonCheck(raw) {
		return "", ""
	}
	var typRaw, deltaRaw, choicesRaw, candRaw []byte
	eachMember(raw, func(k, v []byte) bool {
		switch {
		case keyIs(k, "type"):
			typRaw = v
		case keyIs(k, "delta"):
			deltaRaw = v
		case keyIs(k, "choices"):
			choicesRaw = v
		case keyIs(k, "candidates"):
			candRaw = v
		}
		return true
	})
	var typ string
	if len(typRaw) > 0 && typRaw[0] == '"' {
		typ = sseStr(typRaw)
	}
	switch typ {
	case "content_block_delta": // Anthropic
		if d := trimJSON(deltaRaw); len(d) >= 2 && d[0] == '{' {
			var dt, tx, th []byte
			eachMember(d, func(k, v []byte) bool {
				switch {
				case keyIs(k, "type"):
					dt = v
				case keyIs(k, "text"):
					tx = v
				case keyIs(k, "thinking"):
					th = v
				}
				return true
			})
			switch sseStr(dt) {
			case "text_delta":
				return "", sseStr(tx)
			case "thinking_delta":
				return sseStr(th), ""
			}
		}
		return "", ""
	case "response.output_text.delta": // Responses
		return "", sseStr(deltaRaw)
	case "response.reasoning_text.delta", "response.reasoning_summary_text.delta":
		return sseStr(deltaRaw), ""
	case "":
	default:
		return "", ""
	}
	var thFirst, txFirst string
	var thBuf, txBuf strings.Builder
	addTh := func(s string) {
		if s == "" {
			return
		}
		if thBuf.Len() > 0 {
			thBuf.WriteString(s)
		} else if thFirst == "" {
			thFirst = s
		} else {
			thBuf.Grow(len(thFirst) + len(s))
			thBuf.WriteString(thFirst)
			thBuf.WriteString(s)
		}
	}
	addTx := func(s string) {
		if s == "" {
			return
		}
		if txBuf.Len() > 0 {
			txBuf.WriteString(s)
		} else if txFirst == "" {
			txFirst = s
		} else {
			txBuf.Grow(len(txFirst) + len(s))
			txBuf.WriteString(txFirst)
			txBuf.WriteString(s)
		}
	}
	if cs := trimJSON(choicesRaw); len(cs) >= 2 && cs[0] == '[' { // Chat Completions
		eachElement(cs, func(el []byte) bool {
			if len(el) < 2 || el[0] != '{' {
				return true
			}
			var dRaw []byte
			eachMember(el, func(k, v []byte) bool {
				if keyIs(k, "delta") {
					dRaw = v
				}
				return true
			})
			if len(dRaw) < 2 || dRaw[0] != '{' {
				return true
			}
			var content, rc, r, rt []byte
			eachMember(dRaw, func(k, v []byte) bool {
				switch {
				case keyIs(k, "content"):
					content = v
				case keyIs(k, "reasoning_content"):
					rc = v
				case keyIs(k, "reasoning"):
					r = v
				case keyIs(k, "reasoning_text"):
					rt = v
				}
				return true
			})
			addTh(cmpStr(cmpStr(sseStr(rc), sseStr(r)), sseStr(rt)))
			addTx(sseStr(content))
			return true
		})
	}
	if cs := trimJSON(candRaw); len(cs) >= 2 && cs[0] == '[' { // Gemini
		eachElement(cs, func(el []byte) bool {
			if len(el) < 2 || el[0] != '{' {
				return true
			}
			var contentRaw []byte
			eachMember(el, func(k, v []byte) bool {
				if keyIs(k, "content") {
					contentRaw = v
				}
				return true
			})
			if len(contentRaw) < 2 || contentRaw[0] != '{' {
				return true
			}
			var partsRaw []byte
			eachMember(contentRaw, func(k, v []byte) bool {
				if keyIs(k, "parts") {
					partsRaw = v
				}
				return true
			})
			if len(partsRaw) < 2 || partsRaw[0] != '[' {
				return true
			}
			eachElement(partsRaw, func(p []byte) bool {
				if len(p) < 2 || p[0] != '{' {
					return true
				}
				var txtRaw, thoughtRaw []byte
				eachMember(p, func(k, v []byte) bool {
					switch {
					case keyIs(k, "text"):
						txtRaw = v
					case keyIs(k, "thought"):
						thoughtRaw = v
					}
					return true
				})
				if len(thoughtRaw) == 4 && string(thoughtRaw) == "true" {
					addTh(sseStr(txtRaw))
				} else {
					addTx(sseStr(txtRaw))
				}
				return true
			})
			return true
		})
	}
	if thBuf.Len() > 0 {
		think = thBuf.String()
	} else {
		think = thFirst
	}
	if txBuf.Len() > 0 {
		text = txBuf.String()
	} else {
		text = txFirst
	}
	return think, text
}

// cmpStr is the first of a and b that isn't empty: a Chat delta carries
// its reasoning in one field or the other, as the vendor names it.
func cmpStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// add reads s, the next of the channel.
func (r *unitRun) add(s string) (loopTrip, bool) {
	for _, c := range s {
		switch {
		case c == '\n':
			if t, ok := r.end(); ok {
				return t, true
			}
			continue
		case r.stop && unicode.IsSpace(c):
			if t, ok := r.end(); ok {
				return t, true
			}
			continue
		}
		r.cur.WriteRune(c)
		switch c {
		case '.', '!', '?':
			// a sentence's stop, not a list's number (1.) or a decimal
			r.stop = r.lettered
		case '。', '！', '？':
			if t, ok := r.end(); ok {
				return t, true
			}
			continue
		default:
			r.stop = false
			r.lettered = r.lettered || unicode.IsLetter(c)
		}
		if r.cur.Len() >= unitMost {
			// a unit this long has had no break: a loop with none in it
			// ("mcp mcp mcp …", #1489) is never 256 of them before the
			// reply's limit, so it is read on its own
			if words, ok := runOnWords(r.cur.String()); ok {
				if r.runOn++; r.runOn >= runOnUnits {
					return loopTrip{units: words, window: r.runOn * unitMost, runOn: true}, true
				}
			} else {
				r.runOn = 0
			}
			if t, ok := r.end(); ok {
				return t, true
			}
			continue
		}
	}
	return loopTrip{}, false
}

// end takes the unit written so far, and says whether the window has
// become a loop with it.
func (r *unitRun) end() (loopTrip, bool) {
	raw := r.cur.String()
	if r.cur.Len() < unitMost {
		// a break; a long unit before it that still runs on keeps the count
		// (a loop broken into lines longer than unitMost)
		if len(raw) < unitMost/8 {
			r.runOn = 0
		} else if _, ok := runOnWords(raw); !ok {
			r.runOn = 0
		}
	}
	r.cur.Reset()
	r.stop, r.lettered = false, false
	key, ok := unitKey(raw)
	r.cycle.add(raw, ok)
	if !ok {
		return loopTrip{}, false
	}
	h := fnv.New64a()
	h.Write([]byte(key))
	sum := h.Sum64()
	if r.counts == nil {
		r.counts = map[uint64]*unitCount{}
	}
	slot := r.n % loopWindow
	if r.n >= loopWindow {
		old := r.ring[slot]
		if c := r.counts[old]; c != nil {
			if c.n--; c.n == 0 {
				delete(r.counts, old)
			}
		}
	}
	r.ring[slot] = sum
	c := r.counts[sum]
	if c == nil {
		text := strings.TrimSpace(raw)
		if utf8.RuneCountInString(text) > 40 {
			text = string([]rune(text)[:40]) + "…"
		}
		c = &unitCount{text: text, at: r.n}
		r.counts[sum] = c
	}
	c.n++
	r.n++
	if len(r.counts) > loopDistinct {
		if period, window := r.cycle.period(); period != 0 {
			return loopTrip{window: window, cycle: period}, true
		}
		return loopTrip{}, false
	}
	if r.n < loopWindow {
		return loopTrip{}, false
	}
	all := make([]*unitCount, 0, len(r.counts))
	for _, c := range r.counts {
		all = append(all, c)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].n != all[j].n {
			return all[i].n > all[j].n
		}
		return all[i].at < all[j].at
	})
	t := loopTrip{window: loopWindow}
	for _, c := range all {
		t.units = append(t.units, c.text)
	}
	return t, true
}

// unitCycle keeps full, case-sensitive units for an exact repeating
// block. The low-diversity check's shortened, case-folded keys aren't
// enough here: lines can share a prefix but change in their final cells.
// Non-word units count too, so changing numbers or code-only lines break
// the cycle rather than disappear from the comparison.
type unitCycle struct {
	ring  [loopWindow]uint64
	words [loopWindow]bool
	n     int
}

func (c *unitCycle) add(raw string, word bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return
	}
	h := fnv.New64a()
	h.Write([]byte(s))
	slot := c.n % loopWindow
	c.ring[slot], c.words[slot] = h.Sum64(), word
	c.n++
}

func (c *unitCycle) period() (int, int) {
	for p := 1; p <= loopWindow/4; p++ {
		window := max(loopWindow/2, 4*p)
		if c.n < window {
			continue
		}
		var i int
		for i = 0; i < window-p; i++ {
			if c.ring[(c.n-1-i)%loopWindow] != c.ring[(c.n-1-i-p)%loopWindow] {
				break
			}
		}
		if i == window-p {
			words := 0
			for j := 0; j < window; j++ {
				if c.words[(c.n-1-j)%loopWindow] {
					words++
				}
			}
			if words >= window/2 {
				return p, window // writing, not rules, hex or numeric rows
			}
		}
	}
	return 0, 0
}

// runOnUnits is how many units cut at unitMost in a row, each the same
// few words over and over, are a loop: some 2,000 tokens of it.
const runOnUnits = 2

// runOnWords says whether s, written with no break, is the same few words
// over and over ("mcp mcp mcp …", #1489, or "mcpmcpmcp…"), or one round
// of a longer piece repeated exactly, and which. A long line of prose,
// code, JSON, base64 or a table row has many different words (its names,
// numbers and cells) or none, and doesn't repeat itself byte for byte.
func runOnWords(s string) ([]string, bool) {
	if !hasWord(s) {
		return nil, false
	}
	// one piece repeated, at least four rounds of it: a word or a few with
	// no space between, or a clause or a paragraph of any length up to a
	// quarter of the unit (a round of more than runOnDistinct words, or of
	// Chinese, too long for the count of its words below)
	for p := 1; 4*p <= len(s); p++ {
		i := p
		for i < len(s) && s[i] == s[i-p] {
			i++
		}
		if i == len(s) {
			start := 0
			for start < p && !utf8.RuneStart(s[start]) {
				start++
			}
			if p > 64 {
				// a long round: the start of one, which the error quotes
				round := []rune(strings.TrimSpace(s[start : start+p]))
				if len(round) > 40 {
					return []string{string(round[:40]) + "…"}, true
				}
				return []string{string(round)}, true
			}
			// a few rounds of it, which a word cut anywhere is whole in
			end := min(start+3*p, len(s))
			for end < len(s) && !utf8.RuneStart(s[end]) {
				end++
			}
			return []string{strings.TrimSpace(s[start:end])}, true
		}
	}
	counts := map[string]int{}
	var order []string
	words := 0
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '_'
	}) {
		words++
		if counts[w]++; counts[w] == 1 {
			order = append(order, w)
		}
		if len(counts) > runOnDistinct {
			return nil, false
		}
	}
	if words*32 < len(s) {
		return nil, false // a few long words: not read as a loop
	}
	sort.SliceStable(order, func(i, j int) bool { return counts[order[i]] > counts[order[j]] })
	return order, true
}

// runOnDistinct is the most different words a run-on loop has.
const runOnDistinct = 8

// unitKey is what tells a unit apart from others, and whether it counts:
// its words, without case or its closing stop. A unit with no word in it
// — a brace, a rule, box drawing, a row of numbers or hex — is no
// sentence, and is left out.
func unitKey(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimRightFunc(s, func(c rune) bool {
		return strings.ContainsRune(".!?。！？,，;；:：…", c) || unicode.IsSpace(c)
	})
	if !hasWord(s) {
		return "", false
	}
	s = strings.ToLower(s)
	if len(s) > unitKept {
		s = s[:unitKept]
	}
	return s, true
}

// hasWord says whether s has a word in it: a run of letters with no digit
// in it (Now, Writing, 好), not 0x00, v2 or a hash.
func hasWord(s string) bool {
	letters, digits := false, false
	for _, c := range s + " " {
		if unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' {
			letters = letters || unicode.IsLetter(c)
			digits = digits || unicode.IsDigit(c)
			continue
		}
		if letters && !digits {
			return true
		}
		letters, digits = false, false
	}
	return false
}
