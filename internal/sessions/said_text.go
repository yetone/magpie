package sessions

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A search over every agent's sessions, and a session read, as text an
// agent reads: the sessions MCP server's search_sessions and
// read_session (cryingLiu on X) and `magpie sessions search` / `show`
// (yansheng1003 on X) both write it, each saying how to ask it for more
// in its own words (TextHow).

// TextHow is how the reader of a text asks for more, in the words of
// the tool or command that wrote it.
type TextHow struct {
	// More: how to ask for more hits ("ask for a higher limit, up to
	// 50"), told when fewer than Most were asked for
	More string
	// Most is the most hits one search gives: a search that found that
	// many is told to narrow itself (Narrow), never to ask for more. A
	// reply at the cap said "ask for a higher limit" (cryingLiu on X).
	Most int
	// Narrow: how to ask for fewer sessions ("an agent, days or more
	// words")
	Narrow string
	// Read: how to read a hit's session, a sentence
	Read string
	// From: how to read s on from message n
	From func(s Session, n int) string
	// Whole: how to read s from message n with each message whole, said
	// under a message cut to its first partMax characters
	Whole func(s Session, n int) string
}

const (
	// TextReadChars is how much of a session SessionText gives when not
	// told, and TextReadMost the most it gives
	TextReadChars = 20_000
	TextReadMost  = 100_000
	// textToolChars is what is shown of a tool's call or answer
	textToolChars = 400
	// textLead is how many messages before the found one a read with
	// find starts
	textLead = 3
)

// SessionRef is how a session is named in these texts: agent:id.
func SessionRef(s Session) string { return s.Agent + ":" + s.ID }

// SaidText is what a search found, as text: each session (agent:id,
// title, folder, when) and the words round where it said needle.
func SaidText(found SaidFound, needle string, how TextHow) string {
	var b strings.Builder
	still := found.Listing || found.Indexed < found.Total
	if len(found.Hits) == 0 && still {
		fmt.Fprintf(&b, "No session searched so far says %q.", needle)
	} else if len(found.Hits) == 0 {
		fmt.Fprintf(&b, "No session says %q.", needle)
	} else if len(found.Hits) == 1 {
		fmt.Fprintf(&b, "1 session says %q:\n", needle)
	} else {
		fmt.Fprintf(&b, "%d sessions say %q, the newest first:\n", len(found.Hits), needle)
	}
	for i, h := range found.Hits {
		ss := h.Session
		fmt.Fprintf(&b, "\n%d. %s", i+1, SessionRef(ss))
		if t := cutLine(ss.Title, 120); t != "" {
			fmt.Fprintf(&b, " · %s", t)
		}
		b.WriteString("\n   ")
		if ss.Cwd != "" {
			b.WriteString(ss.Cwd + " · ")
		}
		b.WriteString(ss.Last.Local().Format("2006-01-02 15:04"))
		fmt.Fprintf(&b, "\n   %s: %s[%s]%s\n", h.Hit.Role, strings.TrimLeft(snipTail(flat(h.Hit.Before), 200), " "), flat(h.Hit.Match), strings.TrimRight(snipHead(flat(h.Hit.After), 300), " "))
	}
	if len(found.LeftOut) > 0 {
		fmt.Fprintf(&b, "\nLeft out: %s, the session this search was run from.", strings.Join(found.LeftOut, ", "))
	}
	if found.Cut {
		switch {
		case found.Slow:
			fmt.Fprintf(&b, "\nThere may be more: more sessions may say it than were read in the time a search has. Narrow it: %s.", how.Narrow)
		case how.Most > 0 && len(found.Hits) >= how.Most:
			fmt.Fprintf(&b, "\nThere may be more: %d is the most one search gives. Narrow it: %s.", how.Most, how.Narrow)
		default:
			fmt.Fprintf(&b, "\nThere may be more: %s, or narrow it: %s.", how.More, how.Narrow)
		}
	}
	if found.Listing {
		b.WriteString("\nStill indexing: the sessions to search are still being found; ask again in a minute.")
	} else if found.Total > 0 && found.Indexed < found.Total {
		fmt.Fprintf(&b, "\nStill indexing: %d of %d sessions searched so far; ask again in a minute for the rest.", found.Indexed, found.Total)
	}
	if len(found.Hits) > 0 && how.Read != "" {
		b.WriteString("\n" + how.Read)
	}
	return b.String()
}

// ReadAsk is what part of a session SessionText (and ReadTranscript)
// gives: from message From on when it was asked for, or, with Find, from
// a few messages before where those words were said; MaxChars of it at
// most; each message whole with Whole, else cut to its first partMax
// characters.
type ReadAsk struct {
	Find string
	From int
	// FromSet: From was asked for, 0 too, so it wins over Find. A 0
	// alone can't say it: --from 0 with --find read from the words
	// (#8103). A From over 0 counts as asked without it.
	FromSet  bool
	MaxChars int
	Whole    bool
}

// ErrNotSaid: a read asked to find words its session doesn't hold.
var ErrNotSaid = errors.New("not in the session")

// readHit is where a read with find found the words: the part's number,
// the part itself, whole, and the needle.
type readHit struct {
	n      int
	part   Part
	needle string
}

// readAsked is the transcript ask reads, and the message its text starts
// at: From when asked, else a few before the first part that holds Find,
// which hit is. A Find no part holds is ErrNotSaid: such a read gave the
// session's start as if it were where the words were (cryingLiu on X).
func readAsked(s Session, ask ReadAsk) (Transcript, int, *readHit, error) {
	from := max(ask.From, 0)
	if needle := NeedleOf(ask.Find); needle != "" && !ask.FromSet && from == 0 {
		h, ok, err := findPart(s, needle)
		if err != nil {
			return Transcript{Parts: []Part{}}, 0, nil, err
		}
		if !ok {
			return Transcript{Parts: []Part{}}, 0, nil, ErrNotSaid
		}
		start := max(0, h.n-textLead)
		tr, err := transcriptAfter(s, start, ask.Whole)
		if err == nil && h.n-tr.From >= len(tr.Parts) {
			// the messages before it filled what one read holds
			start = h.n
			tr, err = transcriptAfter(s, start, ask.Whole)
		}
		if err != nil {
			return tr, 0, nil, err
		}
		if i := h.n - tr.From; i < len(tr.Parts) {
			tr.Parts[i] = partRound(h.part, needle, ask.Whole)
		} else {
			tr.Parts = append(tr.Parts, partRound(h.part, needle, ask.Whole))
		}
		return tr, start, &h, nil
	}
	// read from where it is asked: a "more" past a long session's first
	// transcriptMax characters read the same cut start again
	tr, err := transcriptAfter(s, from, ask.Whole)
	return tr, from, nil, err
}

// findPart is the first part of s that holds every word of needle
// (hitIn) that was said, else the first anywhere, as SearchSession finds
// it: numbered as transcriptAfter numbers the parts, and whole, never
// cut, so that words past a long message's first partMax characters, or
// in a tool's answer, are found too.
func findPart(s Session, needle string) (readHit, bool, error) {
	if !Reads(s.Agent) {
		return readHit{}, false, ErrNotRead
	}
	if !HasTranscript(s.Agent) || s.Path == "" {
		return readHit{}, false, ErrNoTranscript
	}
	var first, saidAt readHit
	found, saidFound, n := false, false, 0
	err := readTranscript(s, func(_ bool, p Part) bool {
		p, ok := keepAs(p, true)
		if !ok {
			return true
		}
		n++
		if !searched(p) || found && !said(p) {
			return true
		}
		if _, hit := hitIn(p, needle); hit {
			if !found {
				first, found = readHit{n: n - 1, part: p, needle: needle}, true
			}
			if said(p) {
				saidAt, saidFound = readHit{n: n - 1, part: p, needle: needle}, true
			}
		}
		return !saidFound
	})
	if err != nil {
		return readHit{}, false, err
	}
	if saidFound {
		return saidAt, true, nil
	}
	return first, found, nil
}

// partRound is the found part as a read keeps it: cut to partMax runes
// round the words, not to its first partMax, unless whole.
func partRound(p Part, needle string, whole bool) Part {
	n := utf8.RuneCountInString(p.Text)
	if whole || n <= partMax {
		return p
	}
	text, shown := hitWindow(p.Text, needle, partMax, 4*partMax)
	p.Text, p.Cut = text, p.Cut+n-shown
	return p
}

// textChars is the most characters a read gives, asked for most.
func textChars(most int) int {
	if most <= 0 {
		most = TextReadChars
	}
	return min(max(most, 1000), TextReadMost)
}

// ReadTranscript is the part of s's conversation ask asks for, as
// SessionText reads it, for a reader that takes the parts themselves
// (magpie sessions show --json): from message From on, else, with Find,
// from a few before the part that holds the words. With MaxChars it
// holds the parts up to that many characters of text (at least one, the
// found one with Find, cut round its words when it alone is more),
// starting where SessionText's text would, and is Cut when more follow;
// Next says where they start. Without it, it holds what one read does,
// transcriptMax.
func ReadTranscript(s Session, ask ReadAsk) (Transcript, error) {
	tr, from, hit, err := readAsked(s, ask)
	if err != nil || ask.MaxChars <= 0 {
		return tr, err
	}
	if skip := from - tr.From; skip > 0 && skip <= len(tr.Parts) {
		tr.Parts, tr.From = tr.Parts[skip:], from
	}
	most := textChars(ask.MaxChars)
	if hit != nil {
		i := hit.n - tr.From
		p := tr.Parts[i]
		if len(p.Text) > most {
			n := utf8.RuneCountInString(p.Text)
			text, shown := hitWindow(p.Text, hit.needle, most, most)
			p.Text, p.Cut = text, p.Cut+n-shown
		}
		size, lo, hi := len(p.Text), i, i+1
		for lo > 0 && size+len(tr.Parts[lo-1].Text) <= most {
			lo--
			size += len(tr.Parts[lo].Text)
		}
		for hi < len(tr.Parts) && size+len(tr.Parts[hi].Text) <= most {
			size += len(tr.Parts[hi].Text)
			hi++
		}
		parts := slices.Clone(tr.Parts[lo:hi])
		parts[i-lo] = p
		tr.Cut = tr.Cut || hi < len(tr.Parts)
		tr.Parts, tr.From = parts, tr.From+lo
		return tr, nil
	}
	size := 0
	for i, p := range tr.Parts {
		if size += len(p.Text); size > most && i > 0 {
			tr.Parts, tr.Cut = tr.Parts[:i], true
			break
		}
	}
	return tr, nil
}

// SessionText is s's conversation as text: the prompts, the replies and
// the tools called, shortened, each message numbered. With Find, the
// part that holds the words is shown first of all, cut round them when
// it is more than the read gives: a read with max_chars cut it off
// after the messages before it (cryingLiu on X).
func SessionText(s Session, ask ReadAsk, how TextHow) (string, error) {
	tr, from, hit, err := readAsked(s, ask)
	if errors.Is(err, ErrNotSaid) {
		return "", fmt.Errorf("%w: no message or tool call in %s holds every word of %q. Read it from the start: %s", ErrNotSaid, SessionRef(s), strings.TrimSpace(ask.Find), how.From(s, 0))
	}
	if err != nil {
		return "", err
	}
	most := textChars(ask.MaxChars)

	var b strings.Builder
	b.WriteString(SessionRef(s))
	if t := cutLine(s.Title, 200); t != "" {
		b.WriteString(" · " + t)
	}
	b.WriteString("\n")
	if s.Cwd != "" {
		b.WriteString(s.Cwd + " · ")
	}
	fmt.Fprintf(&b, "%s to %s\n", s.Start.Local().Format("2006-01-02 15:04"), s.Last.Local().Format("2006-01-02 15:04"))
	line := func(n int, p Part) string {
		l := partText(n, p, ask.Whole)
		if p.Cut > 0 && !ask.Whole && how.Whole != nil && l != "" && (p.Kind == "text" || p.Kind == "context") {
			l += fmt.Sprintf("(cut: %d more characters of this message; %s)\n", p.Cut, how.Whole(s, n))
		}
		return l
	}
	if hit != nil {
		return hitText(&b, s, tr, hit, ask, how, most, line), nil
	}
	if from > tr.From {
		fmt.Fprintf(&b, "(messages before %d left out)\n", from)
	} else if tr.From > 0 {
		fmt.Fprintf(&b, "(messages before %d left out)\n", tr.From)
	}
	end := tr.From
	for i, p := range tr.Parts {
		n := tr.From + i
		if n < from {
			continue
		}
		l := line(n, p)
		if l == "" {
			end = n + 1
			continue
		}
		if b.Len()+len(l) > most && end > from {
			fmt.Fprintf(&b, "\n(more: %s)", how.From(s, n))
			return b.String(), nil
		}
		b.WriteString(l)
		end = n + 1
	}
	if tr.Cut {
		fmt.Fprintf(&b, "\n(the rest is longer than is read at once: %s)", how.From(s, end))
	}
	return b.String(), nil
}

// hitText writes a read with find after its head (b): the found part,
// cut round its words to fit most; then as many of the textLead
// messages before it as fit, and the messages after it while they fit.
func hitText(b *strings.Builder, s Session, tr Transcript, hit *readHit, ask ReadAsk, how TextHow, most int, line func(int, Part) string) string {
	i := hit.n - tr.From
	// room for the notes round it: what was left out, and more
	room := max(most-b.Len()-160, 200)
	found := hitLine(s, hit, ask.Whole, room, how, line)
	size, lo := b.Len()+len(found), i
	var lead []string
	for lo > 0 {
		l := line(tr.From+lo-1, tr.Parts[lo-1])
		if size+len(l) > most-80 {
			break
		}
		lo--
		size += len(l)
		lead = append([]string{l}, lead...)
	}
	if n := tr.From + lo; n > 0 {
		fmt.Fprintf(b, "(messages before %d left out)\n", n)
	}
	for _, l := range lead {
		b.WriteString(l)
	}
	b.WriteString(found)
	end := hit.n + 1
	for k := i + 1; k < len(tr.Parts); k++ {
		n := tr.From + k
		l := line(n, tr.Parts[k])
		if l == "" {
			end = n + 1
			continue
		}
		if b.Len()+len(l) > most {
			fmt.Fprintf(b, "\n(more: %s)", how.From(s, n))
			return b.String()
		}
		b.WriteString(l)
		end = n + 1
	}
	if tr.Cut {
		fmt.Fprintf(b, "\n(the rest is longer than is read at once: %s)", how.From(s, end))
	}
	return b.String()
}

// hitLine is the found part as a read shows it, whole when it fits room
// and the words are in what is shown of it; else cut round the words,
// to room bytes and, for a tool's call or answer, textToolChars, with
// what was left out said.
func hitLine(s Session, hit *readHit, whole bool, room int, how TextHow, line func(int, Part) string) string {
	p, n := hit.part, hit.n
	text := strings.Join(strings.Fields(p.Text), " ")
	tool := p.Kind == "tool_use" || p.Kind == "tool_result"
	runes := utf8.RuneCountInString(text)
	// what a read shows of a part it didn't find in: the whole of it, a
	// message's first partMax runes or a tool's first textToolChars
	most := runes
	switch {
	case whole:
	case tool:
		most = min(runes, textToolChars)
	default:
		most = min(runes, partMax)
	}
	if most == runes && p.Kind != "thinking" {
		if l := line(n, p); l != "" && len(l) <= room {
			return l
		}
	}
	window, shown := hitWindow(text, hit.needle, most, max(room-120, 100))
	var l string
	switch p.Kind {
	case "tool_use":
		l = fmt.Sprintf("\n[%d] %s called %s: %s\n", n, p.Role, p.Name, window)
	case "tool_result":
		l = fmt.Sprintf("[%d] tool answered: %s\n", n, window)
	case "thinking":
		l = fmt.Sprintf("\n[%d] %s thought: %s\n", n, p.Role, window)
	default:
		l = fmt.Sprintf("\n[%d] %s:\n%s\n", n, p.Role, window)
	}
	if left := runes - shown; left > 0 && how.Whole != nil {
		l += fmt.Sprintf("(cut round the words: %d more characters of this message; %s)\n", left, how.Whole(s, n))
	}
	return l
}

// hitWindow is text (on one line) cut round where needle is in it, to
// most runes and bytes bytes at most, the match whole and as much on
// each side as fits, "…" where it was cut; and how many of text's runes
// it shows.
func hitWindow(text, needle string, most, bytes int) (string, int) {
	r := []rune(strings.Join(strings.Fields(text), " "))
	at, n, ok := matchIn(r, needleTerms(needle))
	if !ok {
		at, n = 0, 0
	}
	lo, hi := at, at+n
	size := len(string(r[lo:hi]))
	for left := true; ; left = !left {
		grew := false
		for _, side := range []bool{left, !left} {
			if hi-lo >= most {
				break
			}
			if side && lo > 0 && size+utf8.RuneLen(r[lo-1]) <= bytes {
				lo--
				size += utf8.RuneLen(r[lo])
				grew = true
				break
			}
			if !side && hi < len(r) && size+utf8.RuneLen(r[hi]) <= bytes {
				size += utf8.RuneLen(r[hi])
				hi++
				grew = true
				break
			}
		}
		if !grew {
			break
		}
	}
	out := string(r[lo:hi])
	if lo > 0 {
		out = "…" + strings.TrimLeft(out, " ")
	}
	if hi < len(r) {
		out = strings.TrimRight(out, " ") + "…"
	}
	return out, hi - lo
}

// partText is one part as SessionText shows it: a tool's call or answer
// on one line, shortened, unless whole.
func partText(n int, p Part, whole bool) string {
	text := strings.TrimSpace(p.Text)
	if whole && text != "" {
		switch p.Kind {
		case "tool_use":
			return fmt.Sprintf("\n[%d] %s called %s:\n%s\n", n, p.Role, p.Name, text)
		case "tool_result":
			return fmt.Sprintf("[%d] tool answered:\n%s\n", n, text)
		}
	}
	switch p.Kind {
	case "text", "context":
		if text == "" {
			return ""
		}
		return fmt.Sprintf("\n[%d] %s:\n%s\n", n, p.Role, text)
	case "thinking":
		return ""
	case "tool_use":
		return fmt.Sprintf("\n[%d] %s called %s: %s\n", n, p.Role, p.Name, cutLine(text, textToolChars))
	case "tool_result":
		return fmt.Sprintf("[%d] tool answered: %s\n", n, cutLine(text, textToolChars))
	case "image":
		return fmt.Sprintf("\n[%d] %s: (an image)\n", n, p.Role)
	}
	return ""
}

// cutLine is text on one line, cut to most runes.
func cutLine(text string, most int) string {
	return snipHead(strings.Join(strings.Fields(text), " "), most)
}

// flat is text on one line, each run of white space one space, its ends
// kept: the words round a match stay apart from it.
func flat(text string) string {
	var b strings.Builder
	space := false
	for _, r := range text {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	if space {
		b.WriteByte(' ')
	}
	return b.String()
}

// snipHead is text's first most runes; snipTail its last.
func snipHead(text string, most int) string {
	if r := []rune(text); len(r) > most {
		return string(r[:most]) + "…"
	}
	return text
}

func snipTail(text string, most int) string {
	if r := []rune(text); len(r) > most {
		return "…" + string(r[len(r)-most:])
	}
	return text
}
