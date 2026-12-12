package provider

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// A draft's classifier may be a decision model (decide.go): TypeSafe's
// Jev, a vendor's decision API, or a plugin's decision provider such as
// AgentCompass's (its Mode B), which a group's classifier names as
// <provider>/<model> (VantH_off on X: can Smart create use AgentCompass?).
// Such a model holds no conversation, so it is never a member: the
// drafting model is shown the user's usable ones (OfferedDeciders) apart
// from the models, as classifiers only, as TemplateSmart picks one first
// (classifierFor). One the user names that isn't set up here is said in
// unmet.

// draftDecidersMost is how many decision models a draft is shown at most.
const draftDecidersMost = 20

// draftDeciders are the decision models a draft's classifier may be: the
// user's offered ones, cut to draftDecidersMost, those text names first,
// as draftModels keeps the models it names. Cut as offered, a 21st the
// user named was neither shown nor allowed, and said not to be set up
// (#9571, ManTouMT). Named past the cap, each named provider keeps one.
func draftDeciders(offered []Entry, text string) []Entry {
	if len(offered) <= draftDecidersMost {
		return offered
	}
	text = strings.ToLower(text)
	var said [][]string // the words of each decision provider text names
	for _, n := range deciderNames() {
		if slices.ContainsFunc(n.words, func(w string) bool { return hasWord(text, w) }) {
			said = append(said, n.words)
		}
	}
	words := strings.FieldsFunc(text, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '.' && r != '-'
	})
	named := func(e Entry) bool {
		of := strings.ToLower(strings.Join([]string{e.ID, e.Name, e.Model, e.Provider.ID, e.Provider.Name}, " "))
		for _, ws := range said {
			if slices.ContainsFunc(ws, func(w string) bool { return strings.Contains(of, w) }) {
				return true
			}
		}
		id := strings.ToLower(e.ID + " " + e.Name)
		return slices.ContainsFunc(words, func(w string) bool { return len(w) >= 3 && strings.Contains(id, w) })
	}
	var first, more, rest []Entry
	providers := map[string]bool{}
	for _, e := range offered {
		switch {
		case !named(e):
			rest = append(rest, e)
		case !providers[e.Provider.ID]:
			providers[e.Provider.ID] = true
			first = append(first, e)
		default:
			more = append(more, e)
		}
	}
	return slices.Concat(first, more, rest)[:draftDecidersMost]
}

// deciderName is a decision provider a user may name, by the name it is
// said with and the words (lowercase) that name it.
type deciderName struct {
	name  string
	words []string
}

// deciderAliases are decision providers and models a user names by a word
// their provider's name may not hold: a plugin's that no preset is, and
// the decision models' own names.
var deciderAliases = []deciderName{
	{"AgentCompass", []string{"agentcompass", "agent compass"}},
	{"Jev", []string{"jev"}},
	{"System One", []string{"system one", "systemone"}},
}

// deciderNames are the decision providers magpie knows by name: the
// decision-only presets, those set up here (on or not), and the aliases.
func deciderNames() []deciderName {
	var out []deciderName
	add := func(name string, words ...string) {
		var ws []string
		for _, w := range words {
			if w = strings.ToLower(strings.TrimSpace(w)); len(w) >= 3 && !slices.Contains(ws, w) {
				ws = append(ws, w)
			}
		}
		if name != "" && len(ws) > 0 {
			out = append(out, deciderName{name, ws})
		}
	}
	for _, p := range presets {
		if p.Decide != "" && p.Chat == "" && p.Responses == "" && p.Anthropic == "" {
			add(cmp.Or(p.Short, p.Name), p.Name, p.Short, p.ID)
		}
	}
	for _, p := range All() {
		if p.DecideOnly() || p.IsPlugin() && p.Decides() {
			add(cmp.Or(p.Name, p.ID), p.Name, p.ID)
		}
	}
	return append(out, deciderAliases...)
}

// hasWord reports whether s (lowercase) holds w as a word of its own:
// with no letter or digit of the Latin alphabet on either side, so
// "用AgentCompass分流" names AgentCompass and "jevons" names no Jev.
func hasWord(s, w string) bool {
	edge := func(b byte) bool { return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' }
	for i := 0; ; {
		j := strings.Index(s[i:], w)
		if j < 0 {
			return false
		}
		j += i
		if (j == 0 || !edge(s[j-1])) && (j+len(w) == len(s) || !edge(s[j+len(w)])) {
			return true
		}
		i = j + 1
	}
}

// missingDeciders are the decision providers the user's words name that
// none of ds, the decision models offered, is: by its id, name, model or
// provider.
func missingDeciders(text string, ds []Entry) []string {
	text = strings.ToLower(text)
	var out []string
	for _, n := range deciderNames() {
		if !slices.ContainsFunc(n.words, func(w string) bool { return hasWord(text, w) }) {
			continue
		}
		// one said already says this one too: TypeSafe Jev's Jev
		if slices.ContainsFunc(out, func(o string) bool {
			return slices.ContainsFunc(n.words, func(w string) bool { return strings.Contains(strings.ToLower(o), w) })
		}) {
			continue
		}
		met := slices.ContainsFunc(ds, func(e Entry) bool {
			of := strings.ToLower(strings.Join([]string{e.ID, e.Name, e.Model, e.Provider.ID, e.Provider.Name}, " "))
			return slices.ContainsFunc(n.words, func(w string) bool { return strings.Contains(of, w) })
		})
		if !met {
			out = append(out, n.name)
		}
	}
	return out
}

// deciderMissingSay is how a draft's unmet says a decision provider the
// user named isn't set up, in each language the GUI speaks (draftLangs);
// English in any other.
var deciderMissingSay = map[string]string{
	"en":    "%s isn't set up in magpie, so it can't be the classifier",
	"zh":    "%s 还没在 magpie 里装好或登录，不能用作分类器",
	"zh-TW": "%s 還沒在 magpie 裡裝好或登入，不能用作分類器",
	"ja":    "%s は magpie でまだ使える状態ではないため、分類器にできません",
	"de":    "%s ist in magpie nicht eingerichtet und kann daher nicht der Klassifikator sein",
	"ko":    "%s provider는 magpie에 아직 설정되지 않아서 분류기로 쓸 수 없어요",
	"fr":    "%s n'est pas configuré dans magpie et ne peut donc pas servir de classificateur",
	"es":    "%s no está configurado en magpie, así que no puede ser el clasificador",
	"ru":    "%s не настроен в magpie, поэтому не может быть классификатором",
	"pt":    "%s não está configurado no magpie, então não pode ser o classificador",
	"it":    "%s non è configurato in magpie, quindi non può essere il classificatore",
	"vi":    "%s chưa được thiết lập trong magpie nên không thể làm bộ phân loại",
}

// unmetWithDeciders is unmet, with a line for each of missing that no
// line names already, in lang.
func unmetWithDeciders(unmet, missing []string, lang string) []string {
	say := cmp.Or(deciderMissingSay[lang], deciderMissingSay["en"])
	for _, name := range missing {
		if !slices.ContainsFunc(unmet, func(u string) bool { return strings.Contains(strings.ToLower(u), strings.ToLower(name)) }) {
			unmet = append(unmet, fmt.Sprintf(say, name))
		}
	}
	return unmet
}
