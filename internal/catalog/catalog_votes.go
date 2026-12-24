package catalog

import (
	"slices"
	"strings"
)

// tally counts what entries say of models: for each model, by its number
// (votes.of), how many say each thing. The things said of one model are few
// (most of ~3,000 are said two or three), so they are a chain through one
// list rather than a map a model, which was some 20,000 maps a load.
type tally[V comparable] struct {
	head []int32 // by model: its first node, 1 up, or 0 for none
	said []said[V]
}

type said[V comparable] struct {
	what V
	n    int
	next int32
	// by is the last to say it, for what is counted once a provider
	by int32
}

// add counts what for the model who, once more, but not again for the same
// by, one after another. by 0 always counts.
func (t *tally[V]) add(who int32, what V, by int32) {
	for int(who) >= len(t.head) {
		t.head = append(t.head, 0)
	}
	for i := t.head[who]; i != 0; i = t.said[i-1].next {
		if s := &t.said[i-1]; s.what == what {
			if by == 0 || s.by != by {
				s.n++
				s.by = by
			}
			return
		}
	}
	t.said = append(t.said, said[V]{what: what, n: 1, next: t.head[who], by: by})
	t.head[who] = int32(len(t.said))
}

// most is what most say of who, and false when none says anything. before
// says which of two said as often it is.
func (t *tally[V]) most(who int32, before func(a, b V) bool) (V, bool) {
	var best V
	n := 0
	if int(who) >= len(t.head) {
		return best, false
	}
	for i := t.head[who]; i != 0; i = t.said[i-1].next {
		if s := &t.said[i-1]; s.n > n || s.n == n && before(s.what, best) {
			best, n = s.what, s.n
		}
	}
	return best, n > 0
}

// The ties, so the answer doesn't change from run to run.

// listedBefore: the shorter list, then the first in order.
func listedBefore(a, b string) bool {
	if ca, cb := strings.Count(a, ","), strings.Count(b, ","); ca != cb {
		return ca < cb
	}
	return a < b
}

// namedBefore: the shorter name, then the first in order.
func namedBefore(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}

// earlier: of release dates, the day the first of them served it.
func earlier(a, b string) bool { return a < b }

// smaller: of sizes, the one a prompt fits either way.
func smaller(a, b int) bool { return a < b }

// votes is what the catalog's entries say of each model, counted for the
// id each names it by.
type votes struct {
	// at numbers the models, by bare id, and ids are their bare ids by
	// that number; whoOf is an entry's id as written to its model's
	at    map[string]int32
	ids   []string
	whoOf map[string]int32
	// counts are each model's, by number
	counts []modelCounts

	named, stale, dated, levels, kinds tally[string]
	sizes, outs                        tally[int]
	whole                              tally[[2]int]

	// joined are lists as one string, by the list's first (shared)
	joinedLevels, joinedKinds map[*string]string
}

type modelCounts struct {
	spelt, thinks, images, talks int
}

func newVotes() *votes {
	return &votes{at: map[string]int32{}, whoOf: map[string]int32{}, joinedLevels: map[*string]string{}, joinedKinds: map[*string]string{}}
}

// of is the number of the model whose bare id is b.
func (v *votes) of(b string) int32 {
	if i, ok := v.at[b]; ok {
		return i
	}
	i := int32(len(v.ids))
	v.at[b] = i
	v.ids = append(v.ids, b)
	v.counts = append(v.counts, modelCounts{})
	return i
}

// entry is of(bareID(id)): the ids are written alike by many providers, and
// half of them have a path or capitals to take off.
func (v *votes) entry(id string) int32 {
	if i, ok := v.whoOf[id]; ok {
		return i
	}
	i := v.of(bareID(id))
	v.whoOf[id] = i
	return i
}

// joined is f of l, kept for each list l is.
func joined(kept map[*string]string, l []string, f func([]string) []string) string {
	if len(l) == 0 {
		return ""
	}
	if s, ok := kept[&l[0]]; ok {
		return s
	}
	s := strings.Join(f(l), ",")
	kept[&l[0]] = s
	return s
}

func asListed(l []string) []string { return l }
func inOrder(l []string) []string  { return kindOrder(Kinds(l)) }

// vote is what one entry says of a model, counted for the id it names it
// by: its window, reply limit, thinking, images, levels and name. One vote
// a provider for each list it gives a model: a gateway listing it under
// each host it routes to (llmgateway's deepinfra/…, xiaomi/…) votes its
// levels once, not once a host. by is the provider's number, from 1; its
// entries for one model are voted together.
func (v *votes) vote(who int32, own string, by int32, x *mdModel) {
	b := v.ids[who]
	if routerIDs[b] {
		return
	}
	c := &v.counts[who]
	c.spelt++
	// a router's "Anthropic: Claude Mythos 5.2" is the maker's name with
	// the router's prefix (kilo, helicone): counted as the name it prefixes
	if n := unrouted(x.Name); n != "" && n != own && n != b {
		// a name that says a release its id doesn't (lyceum's "DeepSeek
		// V4.1 Flash 1017" for deepseek-v4.1-flash) is the model's name
		// without it, and counts only where no entry names the model
		// without one
		to := &v.named
		if c, ok := overdated(b, n); ok {
			to, n = &v.stale, c
		}
		if n != own && n != b {
			to.add(who, n, 0)
		}
	}
	if x.ReleaseDate != "" {
		v.dated.add(who, x.ReleaseDate, 0)
	}
	// This vote answers what the catalog lists for the model across
	// providers. A verified provider's toggle support is applied only when
	// that provider itself is queried; it must not leak into relays or
	// aggregates.
	e := x.efforts("")
	if len(e) > 0 {
		v.levels.add(who, joined(v.joinedLevels, e, asListed), by)
	}
	if x.Thinks || len(e) > 0 {
		c.thinks++
	} else {
		c.thinks--
	}
	if slices.Contains(x.Modalities.Input, "image") {
		c.images++
	} else {
		c.images--
	}
	if talks(x) {
		c.talks++
	} else {
		c.talks--
	}
	if x.Modalities.Input != nil {
		v.kinds.add(who, joined(v.joinedKinds, x.Modalities.Input, inOrder), by)
	}
	if w := x.window(); w > 0 {
		v.sizes.add(who, w, 0)
	}
	if in, ctx := Window(x.Limit.Input), Window(x.Limit.Context); in > 0 && ctx > in {
		v.whole.add(who, [2]int{in, ctx}, 0)
	}
	if o := x.Limit.Output; o > 0 {
		v.outs.add(who, o, 0)
	}
}

// wholesOf are the windows most give who beside each of its input limits,
// or nil for none.
func (v *votes) wholesOf(who int32) map[int]int {
	t := &v.whole
	if int(who) >= len(t.head) || t.head[who] == 0 {
		return nil
	}
	out := map[int]int{}
	for i := t.head[who]; i != 0; i = t.said[i-1].next {
		a, beaten := &t.said[i-1], false
		for j := t.head[who]; j != 0; j = t.said[j-1].next {
			b := &t.said[j-1]
			beaten = beaten || b.what[0] == a.what[0] && (b.n > a.n || b.n == a.n && b.what[1] < a.what[1])
		}
		if !beaten {
			out[a.what[0]] = a.what[1]
		}
	}
	return out
}

// count makes of c's providers what is known of each model by its bare id,
// whoever serves it: images, inputs, windows and the rest. Nothing else
// reads c yet.
func (c *loadedCatalog) count(labFile map[string]mdModel, held *shared) {
	m := c.mdev
	v := newVotes()
	c.listed = map[string]bool{}
	c.canonical = map[string]bool{}
	by := int32(0)
	for _, p := range m {
		by++
		for id, x := range p.Models {
			who := v.entry(id)
			c.listed[v.ids[who]] = true
			if strings.Contains(x.Canonical, "/") {
				c.canonical[v.ids[v.entry(x.Canonical)]] = true
			}
			OneHourFor(id, x.Cost)
			v.vote(who, id, by, &x)
		}
	}
	// and a model no catalog lists by its id, one entries only name as
	// their canonical_model_id (#1520), takes their word for it too: its
	// window, thinking, images and name are the model's, whoever serves it.
	// One listed by its id keeps the answers it has, so nothing known
	// changes.
	for _, p := range m {
		by++
		for id, x := range p.Models {
			if !strings.Contains(x.Canonical, "/") {
				continue
			}
			if who := v.entry(x.Canonical); !c.listed[v.ids[who]] {
				v.vote(who, id, by, &x)
			}
		}
	}
	// and a model no provider lists at all, only its lab (models.dev's
	// models.json): a gated one, as Claude Mythos 5.1 is since models.dev
	// took it out of anthropic's list, that a vendor's own list or the
	// account's still serves (iebb on Discord). Its lab file holds what is
	// the model's on every host — name, window, reply limit, thinking,
	// images — and no price. One a provider lists keeps its answers.
	c.labs = map[string]mdModel{}
	for id, x := range labFile {
		who := v.entry(id)
		b := v.ids[who]
		if c.listed[b] || c.canonical[b] {
			continue
		}
		if x.ID == "" {
			x.ID = id
		}
		if _, ok := c.labs[b]; !ok || id < c.labs[b].ID {
			c.labs[b] = x
		}
		by++
		v.vote(who, b, by, &x)
	}
	for b := range c.labs {
		c.listed[b] = true
	}

	c.windows, c.wholes, c.outputs = map[string]int{}, map[string]map[int]int{}, map[string]int{}
	c.inputs, c.efforts = map[string][]string{}, map[string][]string{}
	c.names, c.dates = map[string]string{}, map[string]string{}
	c.thinks, c.images, c.mute = map[string]bool{}, map[string]bool{}, map[string]bool{}
	lists := map[string][]string{}
	split := func(l string) []string {
		out, ok := lists[l]
		if !ok {
			out = held.list(strings.Split(l, ","))
			lists[l] = out
		}
		return out
	}
	for i, id := range v.ids {
		who := int32(i)
		if w, ok := v.sizes.most(who, smaller); ok {
			c.windows[id] = w
		}
		if in := v.wholesOf(who); in != nil {
			c.wholes[id] = in
		}
		if o, ok := v.outs.most(who, smaller); ok {
			c.outputs[id] = o
		}
		if l, _ := v.kinds.most(who, listedBefore); l != "" {
			c.inputs[id] = split(l)
		}
		if l, ok := v.levels.most(who, listedBefore); ok {
			c.efforts[id] = split(l)
		}
		if n, ok := v.named.most(who, namedBefore); ok {
			c.names[id] = n
		} else if n, ok := v.stale.most(who, namedBefore); ok {
			c.names[id] = n
		}
		if d, ok := v.dated.most(who, earlier); ok {
			c.dates[id] = d
		}
		if v.counts[i].thinks > 0 {
			c.thinks[id] = true
		}
		if v.counts[i].images > 0 {
			c.images[id] = true
		}
		if v.counts[i].talks < 0 {
			c.mute[id] = true
		}
	}
	labMedia(c.inputs, labFile)

	// the lab's name is its maker's, over what the providers serving the
	// model call it: OpenAI's "o3", not a host's "OpenAI o3"; Mistral's
	// "Mistral Large", not "Large" (shangyuan0818 on X) by every spelling
	// of it (SameModel): kiro's claude-sonnet-4.5 is Claude Sonnet 4.5 as
	// anthropic's claude-sonnet-4-5 is. One its lab names by its very id,
	// "o3", is called by its id. A snapshot's dated id is named by those
	// listing it: Volcengine's deepseek-v4-1-flash-261017 is "DeepSeek V4.1
	// Flash 1017", not the lab's undated model.
	lab := labNames(labFile)
	c.normal = map[string]string{}
	for i, id := range v.ids {
		n := v.counts[i].spelt
		if n == 0 {
			continue // a router's, or named and never voted
		}
		k := SameModel(id)
		if was, ok := c.normal[k]; !ok || n > v.counts[v.at[was]].spelt || n == v.counts[v.at[was]].spelt && id < was {
			c.normal[k] = id
		}
		if len(lab) == 0 || snapshotted(id) {
			continue
		}
		if n, ok := lab[k]; ok && n != "" {
			if cut, ok := overdated(id, n); ok {
				n = cut
			}
			c.names[id] = n
		} else if ok {
			delete(c.names, id)
		}
	}
	c.labKinEfforts()
}
