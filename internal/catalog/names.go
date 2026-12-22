package catalog

import (
	"slices"
	"strings"
	"unicode"

	"github.com/yetone/magpie/internal/lazyre"
)

// NameFor is the name a model of this id goes by: models.dev's (NameOf),
// else the one its maker's way of naming gives it (guessName), else "".
// Claude Code offers claude-mythos-5-2 before models.dev names it, and
// Anthropic calls it Claude Mythos 5.2 (shangyuan0818 on X).
func NameFor(id string) string { return load().nameFor(id) }

// nameFor is NameFor in this catalog.
func (c *loadedCatalog) nameFor(id string) string {
	if n := c.nameOf(id); n != "" {
		return n
	}
	return guessName(id)
}

// claudeID is an Anthropic model id as Anthropic writes it now: a family,
// a major version, a minor one, and a snapshot date, the last two each
// left out at times (claude-opus-5, claude-haiku-4-5-20251001).
var claudeID = lazyre.New(`^claude-([a-z]+)-(\d{1,2})(?:-(\d{1,2}))?(?:-\d{8})?$`)

// gptID is an OpenAI GPT model id: a version, then the words of a
// variant (gpt-6.2-sol, gpt-5.3-codex-spark).
var gptID = lazyre.New(`^gpt-(\d{1,2}(?:\.\d{1,2})?)((?:-[a-z]+)*)$`)

// guessName is the name the maker of a model of this id gives its models,
// read from the id alone, for the makers that name every model by one
// rule: Anthropic's "Claude <Family> <major>.<minor>" (claude-mythos-5-2 is
// Claude Mythos 5.2) and OpenAI's "GPT-<version> <Variant>" (gpt-6.2-sol
// is GPT-6.2 Sol). "" for any other id: a name made up for one magpie
// can't read is worse than the id.
func guessName(id string) string {
	b := bareID(strings.TrimSpace(id))
	if m := claudeID.Regexp().FindStringSubmatch(b); m != nil {
		n := "Claude " + title(m[1]) + " " + m[2]
		if m[3] != "" {
			n += "." + m[3]
		}
		return n
	}
	if m := gptID.Regexp().FindStringSubmatch(b); m != nil {
		n := "GPT-" + m[1]
		for _, w := range strings.Split(strings.TrimPrefix(m[2], "-"), "-") {
			switch w {
			case "":
			case "mini", "nano":
				// as OpenAI writes them: GPT-5.4 mini, GPT-4.1 nano
				n += " " + w
			default:
				n += " " + title(w)
			}
		}
		return n
	}
	return ""
}

// title is w with its first letter upper case.
func title(w string) string {
	if w == "" {
		return w
	}
	r := []rune(w)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// unrouted is a model's name without the "Maker: " a router puts before
// it ("Anthropic: Claude Mythos 5.2", kilo's; "AionLabs: Aion 3.5"): the
// maker's name is what follows. A name with no such prefix is as given.
func unrouted(name string) string {
	name = strings.TrimSpace(name)
	pre, rest, ok := strings.Cut(name, ": ")
	if !ok || pre == "" || len(pre) > 24 || strings.Count(pre, " ") > 2 {
		return name
	}
	if rest = strings.TrimSpace(rest); rest == "" {
		return name
	}
	return rest
}

// labNames are the names models.dev's lab file gives its models, each
// its maker's own, by the model's SameModel name: "" for one its maker
// calls by its id ("o3"). Of a model's several ids (an alias and its
// dated snapshot), the shortest names it. Without the "(latest)"
// models.dev puts on an alias whose id doesn't say it (Claude Sonnet 4.5,
// not "Claude Sonnet 4.5 (latest)"): Mistral's mistral-large-latest is
// still "Mistral Large (latest)".
func labNames(file map[string]mdModel) map[string]string {
	out := map[string]string{}
	by := map[string]string{}
	for id, x := range file {
		b := bareID(id)
		n := unrouted(x.Name)
		if !strings.Contains(b, "latest") {
			n = strings.TrimSpace(strings.TrimSuffix(n, " (latest)"))
		}
		if n == "" || n != b && strings.EqualFold(n, b) {
			// none given, or the id in the maker's case ("GLM-5"),
			// which the providers' name says as well
			continue
		}
		k := SameModel(b)
		if was, ok := by[k]; ok && (len(was) < len(b) || len(was) == len(b) && was < b) {
			continue
		}
		by[k] = b
		if n == b {
			n = ""
		}
		out[k] = n
	}
	return out
}

// respelled is whether a list's name for a model is the maker's name,
// vendor, written another way: in another case, with "-" or "_" for its
// spaces ("GPT-6.2-Sol", "Deepseek-V4.1-Flash"), or without the maker's
// word before it ("K3" for Kimi K3, "Mythos 5.2" for Claude Mythos 5.2).
// A name that says more than the maker's ("K3.1 Pro Highspeed 2x Usage
// Cost", Cursor's "… @ 300k") is not: it tells models apart.
func respelled(name, vendor string) bool {
	if name == vendor {
		return false
	}
	a, b := nameKey(name), nameKey(vendor)
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	rest, ok := strings.CutSuffix(b, " "+a)
	return ok && rest != "" && !strings.ContainsAny(rest, " 0123456789")
}

// nameKey is a name lowercase, its words parted by single spaces, "-"
// and "_" taken for spaces.
func nameKey(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return r == '-' || r == '_' || unicode.IsSpace(r)
	}), " ")
}

// snapshotted is whether a bare id ends in a snapshot's date, which
// SameModel leaves out (snapshotDate).
func snapshotted(b string) bool {
	i := strings.LastIndexAny(b, "-@")
	return i > 0 && snapshotDate(b[i+1:])
}

// Qoder's mode ids are opaque. Even a key made up entirely of digits
// says nothing about the release in the provider's name (#11059).
var qoderModeID = lazyre.New(`^mode-[[:xdigit:]]{32}$`)

// stamps are the dates and release numbers in a model's id that tell it
// from the model's other releases: a run of four or more digits after the
// id's first word (deepseek-v4.1-flash-1214's 1214, Ark's 261017,
// claude-haiku-4-5-20251001's date, qwen3-30b-a3b-instruct-2507's 2507),
// and OpenAI's dashed date as one (gpt-4o-2024-08-06's 20240806). A
// version's dots (v4.1), a size (30b) and a window mark ([1m]) are none.
func stamps(id string) []string {
	if !hasRun4(id) || qoderModeID.MatchString(id) {
		return nil // most ids: nothing to cut up
	}
	b, _ := unmarked(bareID(id))
	var out []string
	if k, ok := undated(b); ok {
		out = append(out, strings.ReplaceAll(b[len(k)+1:], "-", ""))
		b = k
	}
	first := true
	for _, w := range strings.FieldsFunc(b, func(r rune) bool {
		return r == '-' || r == '_' || r == '@' || r == ':' || unicode.IsSpace(r)
	}) {
		if !first && len(w) >= 4 && strings.Trim(w, "0123456789") == "" {
			out = append(out, w)
		}
		first = false
	}
	return out
}

// carries is whether a model's name says every stamp of its id: the
// digits, as the name writes them ("GPT-4o (2024-08-06)" for 20240806,
// "Mistral Large 24.11" for 2411), or a snapshot date's month and day
// alone ("DeepSeek V4.1 Flash 1017" for Ark's 261017).
func carries(name string, st []string) bool {
	var all []byte
	var runs []string
	run := -1
	for i := 0; i <= len(name); i++ {
		if i < len(name) && digit(name[i]) {
			all = append(all, name[i])
			if run < 0 {
				run = i
			}
			continue
		}
		if run >= 0 {
			runs = append(runs, name[run:i])
			run = -1
		}
	}
	for _, s := range st {
		if strings.Contains(string(all), s) {
			continue
		}
		if (len(s) == 6 || len(s) == 8) && snapshotDate(s) && slices.Contains(runs, s[len(s)-4:]) {
			continue
		}
		return false
	}
	return true
}

// unhidden is the name a model is shown by when the name its list gives
// it hides a date or release of its id (clt00_1 on X: a list that named
// deepseek-v4.1-flash-1017 and deepseek-v4.1-flash-1214 "DeepSeek V4.1
// Flash" both showed two models no one could tell apart, or one whose
// release no one could see). A name its maker gives that very id stands,
// though it leaves the date out (Anthropic's Claude Haiku 4.5 for
// claude-haiku-4-5-20251001, Volcengine's DeepSeek V4.1 Flash for
// deepseek-v4-1-flash-260910): the maker has one model by that name.
// Otherwise the maker's name when it says the date (DeepSeek V4.1 Flash
// 1214), else the id; but a snapshot's date alone (SameModel's, the same
// model to magpie) gives way only to a name that says it. ok is false
// when name stands.
func unhidden(cat *loadedCatalog, id, name string) (string, bool) {
	if name == "" || name == id {
		return "", false
	}
	st := stamps(id)
	if len(st) == 0 || carries(name, st) {
		return "", false
	}
	n := cat.nameFor(id)
	switch {
	case n != "" && nameKey(n) == nameKey(name):
		return "", false
	case n != "" && carries(n, st):
		return n, true
	}
	for _, s := range st {
		if !snapshotDate(s) && !carries(name, []string{s}) {
			return id, true
		}
	}
	return "", false
}

// hasRun4 is whether s has four digits in a row.
func hasRun4(s string) bool {
	n := 0
	for i := 0; i < len(s); i++ {
		if !digit(s[i]) {
			n = 0
			continue
		}
		if n++; n == 4 {
			return true
		}
	}
	return false
}

// overdated is a model's name without the dates and releases it says that
// its id doesn't, and whether it says any: a list or models.dev row that
// names deepseek-v4.1-flash, an alias that follows DeepSeek's newest
// release, "DeepSeek V4.1 Flash 1017" (shangyuan0818 on Discord: Usage
// still said 1017 when 1214 came out) is DeepSeek V4.1 Flash; one that
// names deepseek-v4.1-flash-1017 "DeepSeek V4.1 Flash 1214" says another
// release than its own. A snapshot's date is lent to no other id. What
// counts is a run of four, six or eight digits after the name's first
// word, or a dashed date (2026-02-15), standing alone; one is the id's
// when the id's digits have it, or a date's month and day (OpenRouter's
// qwen3.5-plus-02-15, "Qwen3.5 Plus 2026-02-15"). A version (V4.1), a
// size (235B) and any other number stand.
func overdated(id, name string) (string, bool) {
	if !hasRun4(name) || qoderModeID.MatchString(id) {
		return "", false
	}
	var own []byte
	for i := 0; i < len(id); i++ {
		if digit(id[i]) {
			own = append(own, id[i])
		}
	}
	has := func(s string) bool { return strings.Contains(string(own), s) }
	sep := func(c byte) bool { return c == ' ' || c == '-' || c == '_' }
	type cut struct{ from, to int }
	var cuts []cut
	for i := 0; i < len(name); {
		if !digit(name[i]) || i > 0 && digit(name[i-1]) {
			i++
			continue
		}
		j := i
		for j < len(name) && digit(name[j]) {
			j++
		}
		d, end := name[i:j], j
		if j-i == 4 && j+6 <= len(name) && name[j] == '-' && name[j+3] == '-' &&
			digit(name[j+1]) && digit(name[j+2]) && digit(name[j+4]) && digit(name[j+5]) {
			// a dashed date, as one
			d, end = d+name[j+1:j+3]+name[j+4:j+6], j+6
		}
		next := i + 1
		if end > i+1 {
			next = end
		}
		switch {
		case len(d) != 4 && len(d) != 6 && len(d) != 8:
		case i == 0 || !(sep(name[i-1]) || name[i-1] == '('):
			// the name's first word, or part of a word: V4.1's, GPT-4o's
		case end < len(name) && !(sep(name[end]) || name[end] == ')'):
		case has(d) || snapshotDate(d) && has(d[len(d)-4:]):
		default:
			from, to := i, end
			if name[i-1] == '(' && to < len(name) && name[to] == ')' {
				from, to = from-1, to+1
			}
			for from > 0 && sep(name[from-1]) {
				from--
			}
			cuts = append(cuts, cut{from, to})
		}
		i = next
	}
	if len(cuts) == 0 {
		return "", false
	}
	var b strings.Builder
	at := 0
	for _, c := range cuts {
		if c.from < at {
			c.from = at
		}
		b.WriteString(name[at:c.from])
		at = c.to
	}
	b.WriteString(name[at:])
	out := strings.Join(strings.Fields(b.String()), " ")
	out = strings.ReplaceAll(strings.ReplaceAll(out, "( ", "("), " )", ")")
	out = strings.TrimSpace(strings.ReplaceAll(out, "()", ""))
	out = strings.Trim(out, " -_")
	if out == "" {
		return "", false
	}
	return out, true
}
