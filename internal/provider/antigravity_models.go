package provider

// Antigravity lists some models once for each thinking level it serves
// them at ("gemini-3.7-flash-low", "-medium", "-high", named "Gemini 3.7
// Flash (Low)" …), so a client that also picks an effort had two to pick.
// magpie offers such a family as one model ("gemini-3.7-flash", "Gemini
// 3.7 Flash") with the levels there are, and the gateway asks for the id
// the effort picks (AntigravityVariants).
//
// A family is only ids that are one id with an effort word after it: a
// model named like another but with an id of its own (gemini-3-flash-agent
// is "Gemini 3.5 Flash (High)") stays a model of its own, as does an id
// with no sibling. Which level a variant is at is what Antigravity's name
// for it says, where the names say one each: gemini-3.5-flash-extra-low is
// "(Low)" and gemini-3.5-flash-low "(Medium)"; else its id's word.

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
)

// antigravityEffortWords are the effort words of Antigravity's ids and the
// level each is, longest first.
var antigravityEffortWords = []struct{ word, level string }{
	{"extra-high", "xhigh"}, {"extra-low", "minimal"}, {"xhigh", "xhigh"}, {"minimal", "minimal"},
	{"low", "low"}, {"medium", "medium"}, {"high", "high"},
}

// splitAntigravityID is an id's family and the level its effort word
// says, "" when it has none.
func splitAntigravityID(id string) (family, effort string) {
	for _, e := range antigravityEffortWords {
		// "-"+e.word made a string a word each call: a call to the Usage
		// page counted every logged call against every pool window by it
		if n := len(id) - len(e.word) - 1; n > 0 && id[n] == '-' && id[n+1:] == e.word {
			return id[:n], e.level
		}
	}
	return id, ""
}

// EffortFamily is the model an id with an effort word after it is a level
// of ("gemini-3.8-flash-medium" is gemini-3.8-flash), and the id itself
// when it has none.
func EffortFamily(id string) string {
	f, _ := splitAntigravityID(id)
	return f
}

// antigravityNameEffort is the level a name's last words in brackets say
// ("Gemini 3.7 Flash (High)" is high), and the name without them.
func antigravityNameEffort(name string) (string, string) {
	open := strings.LastIndex(name, " (")
	if open < 0 || !strings.HasSuffix(name, ")") {
		return name, ""
	}
	var level string
	switch strings.ToLower(name[open+2 : len(name)-1]) {
	case "minimal", "extra low":
		level = "minimal"
	case "low":
		level = "low"
	case "medium":
		level = "medium"
	case "high":
		level = "high"
	case "extra high", "xhigh":
		level = "xhigh"
	default:
		return name, ""
	}
	return strings.TrimSpace(name[:open]), level
}

// antigravityNameSpells is whether a name, without the level in brackets,
// is the id's family written out: "Gemini 3.5 Flash Lite" spells
// gemini-3.5-flash-lite, "Gemini 3.7 Flash (Low)" gemini-3.7-flash-low;
// "Gemini 3.5 Flash Lite" doesn't spell gemini-2.5-flash.
func antigravityNameSpells(name, id string) bool {
	n, _ := antigravityNameEffort(name)
	n = strings.Join(strings.Fields(n), "-")
	return n != "" && strings.EqualFold(n, EffortFamily(id))
}

// antigravityEnumNames is whether Antigravity's enum for a model names that
// id itself (MODEL_GOOGLE_GEMINI_2_5_FLASH is gemini-2.5-flash); the
// models it names for themselves have placeholders (MODEL_PLACEHOLDER_M198).
func antigravityEnumNames(enum, id string) bool {
	e, ok := strings.CutPrefix(enum, "MODEL_GOOGLE_")
	return ok && e != "" && strings.EqualFold(e, strings.NewReplacer("-", "_", ".", "_").Replace(id))
}

// antigravityFamily is one family of Antigravity's ids.
type antigravityFamily struct {
	id       string
	variants []catalog.Model
	efforts  []string // each variant's level, "" for the id without one
}

// byEffort is the id for each level, "" the one asked for when no level
// is: the family's id without an effort word, if Antigravity has it; else
// high — what Gemini 3 thinks at when it isn't told a level, so a client
// that asks for none gets what the plain model would give; else the
// highest there is.
func (f *antigravityFamily) byEffort() map[string]string {
	out := map[string]string{}
	for i, v := range f.variants {
		if _, ok := out[f.efforts[i]]; !ok {
			out[f.efforts[i]] = v.ID
		}
	}
	if _, ok := out[""]; !ok {
		out[""] = out["high"]
		for i := len(cursorLevelRank) - 1; i >= 0 && out[""] == ""; i-- {
			out[""] = out[cursorLevelRank[i]]
		}
	}
	return out
}

// model is the family as one model: named as Antigravity names its
// variants, without the level; with the levels there are, lowest first;
// holding what the least of its variants does.
func (f *antigravityFamily) model() catalog.Model {
	def := f.byEffort()[""]
	var m catalog.Model
	for _, v := range f.variants {
		if v.ID == def {
			m = v
		}
	}
	m.ID, m.Efforts = f.id, nil
	m.Name, _ = antigravityNameEffort(m.Name)
	if m.Name == "" || m.Name == def {
		m.Name = f.id
	}
	for _, v := range f.variants {
		if v.Context > 0 && (m.Context == 0 || v.Context < m.Context) {
			m.Context = v.Context
		}
		if v.Output > 0 && (m.Output == 0 || v.Output < m.Output) {
			m.Output = v.Output
		}
		m.Images = m.Images && v.Images
	}
	for _, l := range cursorLevelRank {
		if slices.Contains(f.efforts, l) {
			m.Efforts = append(m.Efforts, l)
		}
	}
	return m
}

// antigravityFamilies are the families of a list of Antigravity's ids, in
// the order the list first has them.
func antigravityFamilies(raw []catalog.Model) []*antigravityFamily {
	var out []*antigravityFamily
	by := map[string]*antigravityFamily{}
	for _, m := range raw {
		id, _ := splitAntigravityID(m.ID)
		f := by[id]
		if f == nil {
			f = &antigravityFamily{id: id}
			by[id] = f
			out = append(out, f)
		}
		f.variants = append(f.variants, m)
	}
	for _, f := range out {
		// the level each name says, if each says one and no two the same
		var named []string
		for _, v := range f.variants {
			if _, l := antigravityNameEffort(v.Name); l != "" && !slices.Contains(named, l) {
				named = append(named, l)
			}
		}
		for _, v := range f.variants {
			_, l := splitAntigravityID(v.ID)
			if len(named) == len(f.variants) {
				_, l = antigravityNameEffort(v.Name)
			}
			f.efforts = append(f.efforts, l)
		}
	}
	return out
}

// collapseAntigravityModels is Antigravity's list with each family one
// model; a family of one keeps Antigravity's id and name. Antigravity
// names no -tiered id (gemini-3.7-flash-tiered: one id that thinks at the
// level the request asks), so an agent's list showed it as its bare id,
// magpie/antigravity/gemini-3.7-flash-tiered (EZN7L2C3, #955): it is
// named for the model it is a tier of, "Gemini 3.7 Flash (Tiered)", and
// any other model Antigravity leaves unnamed by its id. It thinks at the
// levels that model has, and says so: with none, Pi, Codex and the rest
// offered no effort for it (PapainTea on X), while sent low, medium or
// high it thinks ~650, ~3800 or ~10000 tokens on one question.
func collapseAntigravityModels(raw []catalog.Model) []catalog.Model {
	var out []catalog.Model
	for _, f := range antigravityFamilies(raw) {
		if len(f.variants) == 1 {
			out = append(out, f.variants[0])
			continue
		}
		out = append(out, f.model())
	}
	byID := map[string]catalog.Model{}
	for _, m := range out {
		byID[m.ID] = m
	}
	for i, m := range out {
		b, tiered := strings.CutSuffix(m.ID, "-tiered")
		base, ok := byID[b]
		if tiered && ok && len(m.Efforts) == 0 {
			out[i].Efforts = slices.Clone(base.Efforts)
		}
		if m.Name != "" {
			continue
		}
		out[i].Name = m.ID
		if tiered && ok && base.Name != "" && base.Name != b {
			out[i].Name = base.Name + " (Tiered)"
		}
	}
	return out
}

// AntigravityVariants are Antigravity's ids a model magpie offers stands
// for, by level, "" the default; ok is false for a model that stands for
// none, which goes to Antigravity as it is.
func AntigravityVariants(model string) (map[string]string, bool) {
	raw, _, ok := catalog.Live("antigravity")
	if !ok {
		return nil, false
	}
	return antigravityVariantsIn(raw, model)
}

func antigravityVariantsIn(raw []catalog.Model, model string) (map[string]string, bool) {
	for _, f := range antigravityFamilies(raw) {
		if f.id == model && len(f.variants) > 1 {
			return f.byEffort(), true
		}
	}
	return nil, false
}

// AntigravityBase is the model magpie offers for one of Antigravity's ids
// at a level ("gemini-3.7-flash-low" is gemini-3.7-flash at low), and that
// level; ok is false for an id that is itself a model magpie offers, or
// that no family has. Picks and agents' models saved before the families
// were one model still name these ids.
func AntigravityBase(id string) (base, effort string, ok bool) {
	raw, _, live := catalog.Live("antigravity")
	if !live {
		return "", "", false
	}
	return antigravityBaseIn(raw, id)
}

func antigravityBaseIn(raw []catalog.Model, id string) (string, string, bool) {
	for _, f := range antigravityFamilies(raw) {
		if len(f.variants) < 2 {
			continue
		}
		for i, v := range f.variants {
			if v.ID == id && id != f.id {
				return f.id, f.efforts[i], true
			}
		}
	}
	return "", "", false
}

// antigravityPicks are the user's picks of Antigravity's models with each
// of its ids at a level the model magpie offers for it, in the order
// picked, each once.
func antigravityPicks(ids []string) []string {
	raw, _, live := catalog.Live("antigravity")
	if !live {
		return ids
	}
	var out []string
	for _, id := range ids {
		if base, _, ok := antigravityBaseIn(raw, id); ok {
			id = base
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
