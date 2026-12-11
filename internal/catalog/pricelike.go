package catalog

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/lazyre"
)

// MadeModels are the models their makers sell at a list price, by the
// bare id their maker lists them under: every priced model of the
// providers prefer names (the maker presets), and every model a provider
// that is an API of the model's own maker lists at a price above zero
// (MakerPriced's). One a model (SameModel), the first of prefer's coming
// first, sorted by id. They are what a model no list prices can be
// counted at the price of (Kelen_Yc on X: a relay's
// gemini-4-neon-cc-format at gemini-4-neon's price), so a caller checks
// each against the price it will count, as the catalog can't say which
// spelling a maker's price is looked up by.
func MadeModels(prefer []string) []Model {
	all, at := loadGen()
	key := strings.Join(prefer, "\x00")
	madeMemo.Lock()
	defer madeMemo.Unlock()
	if madeMemo.gen == at && madeMemo.key == key && madeMemo.out != nil {
		return slices.Clone(madeMemo.out)
	}
	seen := map[string]bool{}
	var out []Model
	add := func(pid, id string, m mdModel) {
		b := bareID(id)
		k := SameModel(b)
		if k == "" || seen[k] {
			return
		}
		seen[k] = true
		pr := *m.Cost
		out = append(out, Model{ID: b, Name: m.Name, Provider: pid, Released: m.ReleaseDate, Price: &pr})
	}
	for _, pid := range prefer {
		for _, id := range slices.Sorted(mapKeys(all[pid].Models)) {
			if m := all[pid].Models[id]; m.Cost != nil && !m.Cost.Same(Price{}) {
				add(pid, id, m)
			}
		}
	}
	for _, pid := range slices.Sorted(mapKeys(all)) {
		for _, id := range slices.Sorted(mapKeys(all[pid].Models)) {
			m := all[pid].Models[id]
			maker, _, ok := strings.Cut(m.Canonical, "/")
			if !ok || !ownAPI(pid, maker) || m.Cost == nil || m.Cost.Same(Price{}) {
				continue
			}
			add(pid, id, m)
		}
	}
	slices.SortFunc(out, func(a, b Model) int { return strings.Compare(a.ID, b.ID) })
	madeMemo.gen, madeMemo.key, madeMemo.out = at, key, out
	return slices.Clone(out)
}

// madeMemo is the MadeModels last made, for the catalog loaded at gen and
// the prefer list key: a menu opened again doesn't walk every provider's
// list.
var madeMemo struct {
	sync.Mutex
	gen int
	key string
	out []Model
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// likeTail is a word a relay or a proxy writes onto the end of a model's
// id to name how it serves it, not which model it is: a format
// (gemini-4-neon-cc-format, Claude Code's), a reasoning level or thinking
// switch (claude-opus-5-5-medium-thinking), a speed, a channel. Each comes
// off only while what is left is not a model the caller knows, so a
// model whose own id ends so (qwen3-max, gpt-6-astra-pro) is found as
// itself first.
var likeTail = lazyre.New(`[-_](?:cc|format|compat|openai|anthropic|claude|gemini|oai|thinking|think|nothinking|nothink|non-thinking|no-thinking|reasoning|reasoner|nonreasoning|none|minimal|low|medium|high|xhigh|max|extra|fast|turbo-mode|free|search|online|latest|beta|preview|exp|experimental|std|standard|official|direct|api|chat|cc-format)$`)

// Likeliest is the model of known (bare ids, as MadeModels gives them) that
// a model no list prices most likely is, so it can be counted at that
// one's price: a relay's renaming taken off — its id as known (any
// vendor's prefix, a bracketed tag, a window mark, a level in brackets or
// after a colon off), then words written onto its end (likeTail), then a
// channel's word before it (nyro-gpt-5.5, claude-deepseek-v4.1-flash) —
// else the longest known id it begins with, when what follows names no
// other version ("claude-opus-5-5-x" is not claude-opus-5), else the
// nearest version of its own line (mimo-v2.5-pro, mimo-v2.6-pro's). False
// when none of them is. It is a guess the user is shown and confirms,
// never a price on its own.
func Likeliest(id string, known []string) (string, bool) {
	byID := make(map[string]string, len(known))
	bySame := make(map[string]string, len(known))
	for _, k := range known {
		l := strings.ToLower(k)
		if _, had := byID[l]; !had {
			byID[l] = k
		}
		if s := SameModel(l); s != "" {
			if _, had := bySame[s]; !had {
				bySame[s] = k
			}
		}
	}
	look := func(c string) (string, bool) {
		if c == "" {
			return "", false
		}
		if k, ok := byID[c]; ok {
			return k, true
		}
		k, ok := bySame[SameModel(c)]
		return k, ok
	}
	b := strings.TrimSpace(bareID(id))
	if r, ok := unprofiled(b); ok {
		b = r
	}
	if t, ok := untagged(b); ok {
		b = t
	}
	b, _ = unmarked(b)
	if i := strings.IndexByte(b, '('); i > 0 && strings.HasSuffix(b, ")") {
		b = b[:i]
	}
	if i := strings.IndexByte(b, ':'); i > 0 {
		b = b[:i]
	}
	b = strings.Trim(b, " -_.")
	if b == "" {
		return "", false
	}
	// each spelling, the words off its end one at a time, and each of
	// those with a channel's word off its start
	var forms []string
	for c := b; c != ""; {
		forms = append(forms, c)
		loc := likeTail.FindStringIndex(c)
		if loc == nil || loc[0] == 0 {
			break
		}
		c = c[:loc[0]]
	}
	for _, c := range forms {
		if k, ok := look(c); ok {
			return k, true
		}
	}
	for _, c := range forms {
		for _, pre := range []string{"claude-", channelPrefix.FindString(c)} {
			if rest, ok := strings.CutPrefix(c, pre); ok && pre != "" && strings.ContainsAny(rest, "0123456789") {
				if k, ok := look(rest); ok {
					return k, true
				}
			}
		}
	}
	if k, ok := longestBefore(forms, byID); ok {
		return k, true
	}
	return nearestKin(forms[len(forms)-1], byID)
}

// longestBefore is the longest known id one of forms begins with, where
// what follows it is no version of its own: set apart by "-", "_" or "."
// and starting with a letter (gemini-4-neon in gemini-4-neon-xyz), or a
// letter written straight after a version (hy4 in hy4std). A digit after
// the break is another version (claude-opus-5-5-x is not claude-opus-5),
// and a known id with no digit in it (gpt, claude) names no model.
func longestBefore(forms []string, byID map[string]string) (string, bool) {
	best := ""
	for _, c := range forms {
		for l := range byID {
			if len(l) >= len(c) || len(l) <= len(best) || !strings.HasPrefix(c, l) || !strings.ContainsAny(l, "0123456789") {
				continue
			}
			next := c[len(l)]
			switch {
			case next == '-' || next == '_' || next == '.':
				if len(c) == len(l)+1 || !letter(c[len(l)+1]) {
					continue
				}
			case letter(next) && digit(l[len(l)-1]):
			default:
				continue
			}
			best = l
		}
	}
	if best == "" {
		return "", false
	}
	return byID[best], true
}

func letter(c byte) bool { return c >= 'a' && c <= 'z' }

// nearestKin is the known id of the same line as b with the nearest
// version (versionless): mimo-v2.5-pro is nearest mimo-v2.6-pro, of
// mimo-v2.6-pro and mimo-v2-pro. Of two as near, the newer.
func nearestKin(b string, byID map[string]string) (string, bool) {
	shape, ok := versionless(b)
	if !ok {
		return "", false
	}
	want := versions(b)
	best, bestD := "", math.Inf(1)
	var bestV []float64
	for l := range byID {
		if s, ok := versionless(l); !ok || s != shape {
			continue
		}
		v := versions(l)
		if len(v) != len(want) {
			continue
		}
		d := 0.0
		for i := range v {
			d += math.Abs(v[i] - want[i])
		}
		if d < bestD || d == bestD && (slices.Compare(v, bestV) > 0 || slices.Equal(v, bestV) && l < best) {
			best, bestD, bestV = l, d, v
		}
	}
	if best == "" {
		return "", false
	}
	return byID[best], true
}

// versions are the version parts of an id, as versionless finds them:
// mimo-v2.5-pro's 2.5.
func versions(b string) []float64 {
	var out []float64
	for _, s := range strings.Split(b, "-") {
		v := strings.TrimPrefix(s, "v")
		if v != "" && strings.Trim(v, "0123456789.") == "" && v[0] != '.' {
			f, err := strconv.ParseFloat(strings.TrimRight(v, "."), 64)
			if err != nil {
				// 5.1.2: the first two parts
				parts := strings.SplitN(v, ".", 3)
				f, _ = strconv.ParseFloat(strings.Join(parts[:min(2, len(parts))], "."), 64)
			}
			out = append(out, f)
		}
	}
	return out
}
