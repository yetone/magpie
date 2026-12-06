package catalog

import (
	"strings"
	"unicode"

	"github.com/yetone/magpie/internal/lazyre"
)

// NameFor is the name a model of this id goes by: models.dev's (NameOf),
// else the one its maker's way of naming gives it (guessName), else "".
// Claude Code offers claude-mythos-5-2 before models.dev names it, and
// Anthropic calls it Claude Mythos 5.2 (shangyuan0818 on X).
func NameFor(id string) string {
	if n := NameOf(id); n != "" {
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
