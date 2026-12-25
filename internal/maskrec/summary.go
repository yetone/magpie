package maskrec

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// dayAgg is what a day's file holds, summed: read once, then kept up as
// Add writes to it.
type dayAgg struct {
	size      int64
	requests  int
	n         int
	warned    int // places a value went as written, the user told
	unread    int // images sent as written, their text not read
	blocked   int // requests held back
	hours     [24]int
	kinds     map[string]int // each place counted
	vals      map[string]*valAgg
	agents    map[string]map[string]int // agent → placeholder → places
	providers map[string]map[string]int
	words     dayWords
	room      []valAgg // for the values to come
}

// dayWords keeps a day's strings side by side in blocks. A day is kept for
// as long as magpie runs, and its strings came one by one out of the lines
// they were read in: thousands of placeholders of 24 bytes, each on a page
// of its own among what those lines left, held 4 MB of memory for 0.1 MB.
type dayWords struct {
	block strings.Builder
	names map[string]string // the few said again and again, each kept once
}

const dayWordsBlock = 8 << 10

func (w *dayWords) keep(s string) string {
	if len(s) > dayWordsBlock/4 {
		return strings.Clone(s)
	}
	if w.block.Cap()-w.block.Len() < len(s) {
		// what was kept in the block before keeps it
		n := min(max(2*w.block.Cap(), 512), dayWordsBlock)
		w.block = strings.Builder{}
		w.block.Grow(max(n, len(s)))
	}
	at := w.block.Len()
	w.block.WriteString(s)
	return w.block.String()[at:]
}

func (w *dayWords) name(s string) string {
	if s == "" {
		return ""
	}
	k, ok := w.names[s]
	if !ok {
		if w.names == nil {
			w.names = map[string]string{}
		}
		k = w.keep(s)
		w.names[k] = k
	}
	return k
}

type valAgg struct {
	place          string // its placeholder, as kept
	kind, by, head string
	len            int
	n, requests    int
	last           time.Time
}

func newDay() *dayAgg {
	return &dayAgg{kinds: map[string]int{}, vals: map[string]*valAgg{}, agents: map[string]map[string]int{}, providers: map[string]map[string]int{}}
}

func (a *dayAgg) add(r Record) {
	a.requests++
	a.n += r.N
	a.hours[r.Time.Local().Hour()] += r.N
	if r.Blocked {
		a.blocked++
	}
	for _, v := range r.Values {
		if v.Action == "warn" { // not masked: told, not kept as one
			a.warned += v.N
			continue
		}
		if v.Action == Unread { // an image sent as written: no value in it
			a.unread += v.N
			continue
		}
		x := a.vals[v.Placeholder]
		if x == nil {
			x = a.newVal()
			*x = valAgg{place: a.words.keep(v.Placeholder), kind: a.words.name(v.Kind), by: a.words.name(v.By), head: a.words.name(v.Head), len: v.Len}
			a.vals[x.place] = x
		} else if x.by == "known" && v.By != "known" {
			x.by = a.words.name(v.By)
		}
		// a map takes the key it is written with, so each is a kept one
		a.kinds[a.words.name(v.Kind)] += v.N
		x.n += v.N
		x.requests++
		if r.Time.After(x.last) {
			x.last = r.Time
		}
		addTo(a.agents, a.words.name(r.Agent), x.place, v.N)
		addTo(a.providers, a.words.name(r.Provider), x.place, v.N)
	}
}

// newVal is the next of the day's values, which sit side by side too.
func (a *dayAgg) newVal() *valAgg {
	if len(a.room) == 0 {
		a.room = make([]valAgg, min(max(len(a.vals), 4), 64))
	}
	x := &a.room[0]
	a.room = a.room[1:]
	return x
}

// addTo counts n places of place under name; both are kept strings.
func addTo(m map[string]map[string]int, name, place string, n int) {
	if name == "" {
		return
	}
	if m[name] == nil {
		m[name] = map[string]int{}
	}
	m[name][place] += n
}

// day is the sum of path, read again only when it has changed size.
func day(path string) *dayAgg {
	fi, err := os.Stat(path)
	if err != nil {
		return newDay()
	}
	if store.days == nil {
		store.days = map[string]*dayAgg{}
	}
	if a := store.days[path]; a != nil && a.size == fi.Size() {
		return a
	}
	a := newDay()
	a.size = read(path, a.add)
	store.days[path] = a
	return a
}

// Day is one day's count.
type Day struct {
	Day      string `json:"day"`
	Requests int    `json:"requests"`
	N        int    `json:"n"`        // values swapped, each place counted
	Distinct int    `json:"distinct"` // different values
}

// Count is a kind's, an agent's or a provider's share.
type Count struct {
	Name     string `json:"name"`
	N        int    `json:"n"`
	Distinct int    `json:"distinct"`
}

// Seen is one different value, as the record has it.
type Seen struct {
	Placeholder string    `json:"p"`
	Kind        string    `json:"kind"`
	By          string    `json:"by"`
	Head        string    `json:"head,omitempty"`
	Len         int       `json:"len"`
	N           int       `json:"n"`
	Requests    int       `json:"requests"`
	Last        time.Time `json:"last"`
	// Restarted: last masked before this magpie started (Before), so
	// what it stood for went with the magpie before, not let go for
	// newer values
	Restarted bool `json:"restarted,omitempty"`
	// Allowed: on Never mask now (filled by the GUI layer from settings and
	// the masker's memory; maskrec itself holds neither values nor settings)
	Allowed bool `json:"allowed,omitempty"`
}

// Summary is what masking did over some days.
type Summary struct {
	Days       []Day          `json:"days"` // oldest first, each day of them
	Requests   int            `json:"requests"`
	N          int            `json:"n"`
	Distinct   int            `json:"distinct"`
	Warned     int            `json:"warned,omitempty"`  // places a value went as written, the user told
	Unread     int            `json:"unread,omitempty"`  // images sent as written, their text not read
	Blocked    int            `json:"blocked,omitempty"` // requests held back
	PutBack    int            `json:"putBack"`
	NotPutBack int            `json:"notPutBack"`
	Hours      [24]int        `json:"hours"` // places, by the hour of the day
	Kinds      []Count        `json:"kinds"`
	By         map[string]int `json:"by"` // different values by the finder that found each
	Agents     []Count        `json:"agents"`
	Providers  []Count        `json:"providers"`
	Values     []Seen         `json:"values"` // the most masked first, at most topValues
	Since      string         `json:"since,omitempty"`
	// Checked: each agent's turns masking looked over, or that went as
	// written to a model set to go unmasked, nothing masked or not
	Checked []Looked `json:"checked"`
}

const topValues = 60

// Sum is the summary of the days days up to today.
func Sum(days int) Summary {
	store.mu.Lock()
	defer store.mu.Unlock()
	if days <= 0 {
		days = 7
	}
	now := clock().Local()
	dir := Dir()
	out := Summary{By: map[string]int{}}
	if fs := files(dir); len(fs) > 0 {
		out.Since = fs[0].day
	}
	var dayNames []string
	vals := map[string]*Seen{}
	kinds := map[string]*Count{}
	kindVals := map[string]map[string]bool{}
	who := map[string]map[string]int{}
	whom := map[string]map[string]int{}
	for i := days - 1; i >= 0; i-- {
		d := now.AddDate(0, 0, -i).Format(dayForm)
		dayNames = append(dayNames, d)
		var a *dayAgg
		if inTest() {
			a = memDay(d)
		} else {
			a = day(filepath.Join(dir, d+".jsonl"))
		}
		out.Days = append(out.Days, Day{Day: d, Requests: a.requests, N: a.n, Distinct: len(a.vals)})
		out.Requests += a.requests
		out.N += a.n
		out.Warned += a.warned
		out.Unread += a.unread
		out.Blocked += a.blocked
		for h, n := range a.hours {
			out.Hours[h] += n
		}
		for k, n := range a.kinds {
			if kinds[k] == nil {
				kinds[k] = &Count{Name: k}
				kindVals[k] = map[string]bool{}
			}
			kinds[k].N += n
		}
		for p, v := range a.vals {
			mergeSeen(vals, p, v)
			kindVals[v.kind][p] = true
		}
		merge(who, a.agents)
		merge(whom, a.providers)
	}
	out.Distinct = len(vals)
	for _, s := range vals {
		s.Restarted = s.Last.Before(started)
		out.By[s.By]++
		out.Values = append(out.Values, *s)
	}
	out.Values = rankSeen(out.Values)
	for k, c := range kinds {
		c.Distinct = len(kindVals[k])
		out.Kinds = append(out.Kinds, *c)
	}
	out.Kinds = ranked(out.Kinds)
	out.Agents = counts(who)
	out.Providers = counts(whom)
	out.Checked = lookedOver(dayNames)
	out.PutBack, out.NotPutBack = restoredOver(dayNames)
	return out
}

// SeenValues is every distinct value over the days days up to today that match
// takes (nil takes all), ranked most-masked first, at most topValues. Unlike
// Sum.Values it filters before capping to topValues, so searching or hiding
// Never-mask entries still finds values ranked past the top 60. match runs
// after the store's lock is released.
func SeenValues(days int, match func(Seen) bool) []Seen {
	if days <= 0 {
		days = 7
	}
	now := clock().Local()
	dir := Dir()
	vals := map[string]*Seen{}
	store.mu.Lock()
	for i := days - 1; i >= 0; i-- {
		d := now.AddDate(0, 0, -i).Format(dayForm)
		var a *dayAgg
		if inTest() {
			a = memDay(d)
		} else {
			a = day(filepath.Join(dir, d+".jsonl"))
		}
		for p, v := range a.vals {
			mergeSeen(vals, p, v)
		}
	}
	store.mu.Unlock()
	out := []Seen{}
	for _, s := range vals {
		s.Restarted = s.Last.Before(started)
		if match == nil || match(*s) {
			out = append(out, *s)
		}
	}
	return rankSeen(out)
}

func mergeSeen(vals map[string]*Seen, p string, v *valAgg) {
	s := vals[p]
	if s == nil {
		s = &Seen{Placeholder: p, Kind: v.kind, By: v.by, Head: v.head, Len: v.len}
		vals[p] = s
	} else if s.By == "known" && v.by != "known" {
		s.By = v.by
	}
	s.N += v.n
	s.Requests += v.requests
	if v.last.After(s.Last) {
		s.Last = v.last
	}
}

func rankSeen(vs []Seen) []Seen {
	sort.Slice(vs, func(i, j int) bool {
		a, b := vs[i], vs[j]
		if a.N != b.N {
			return a.N > b.N
		}
		return a.Placeholder < b.Placeholder
	})
	if len(vs) > topValues {
		vs = vs[:topValues]
	}
	return vs
}

func merge(into, from map[string]map[string]int) {
	for name, ps := range from {
		if into[name] == nil {
			into[name] = map[string]int{}
		}
		for p, n := range ps {
			into[name][p] += n
		}
	}
}

func counts(m map[string]map[string]int) []Count {
	var out []Count
	for name, ps := range m {
		c := Count{Name: name, Distinct: len(ps)}
		for _, n := range ps {
			c.N += n
		}
		out = append(out, c)
	}
	return ranked(out)
}

func ranked(cs []Count) []Count {
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].N != cs[j].N {
			return cs[i].N > cs[j].N
		}
		return cs[i].Name < cs[j].Name
	})
	if cs == nil {
		cs = []Count{}
	}
	return cs
}

// memDay is day d of the records in memory, for a test binary that writes
// none to disk.
func memDay(d string) *dayAgg {
	a := newDay()
	for _, r := range store.snips {
		if r.Time.Local().Format(dayForm) == d {
			r.Snips = nil
			a.add(r)
		}
	}
	return a
}
