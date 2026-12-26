package catalog

import (
	"encoding/json"
	"iter"
	"slices"
	"strings"
)

// modelSet is one provider's models by their ids, in order of them. The
// catalog has some 10,600 entries, most of them one of a few thousand models
// listed again by another provider, and a map of mdModel took about 290
// bytes for each. A row has the entry's own numbers, and says where in the
// load's tables the rest is. An entry that doesn't fit a row is kept whole
// beside it (whole). A nil set has none.
type modelSet struct {
	rows []modelRow
	t    *tables
}

type modelRow struct {
	key  string
	cost *Price
	// whole is the entry itself, where the rest of the row can't say it
	whole                         *mdModel
	name, date, family, canonical uint32
	context, input, output        int32
	kinds, reasons, sdk           uint16
	status, is                    uint8
}

// what a row's is says.
const (
	rowThinks uint8 = 1 << iota
	rowTemperature
	rowTemperatureSaid
)

// statuses are what models.dev says of an entry (mdModel.Status), by a
// row's status.
var statuses = [...]string{"", "alpha", "beta", "deprecated"}

// takesTemperature is what a row's Temperature points to.
var takesTemperature = [2]bool{false, true}

// tables are what the models of one load have in common, each held once:
// the first of each is the zero value, for what isn't said.
type tables struct {
	strs    []string
	lists   [][]string
	kinds   []mdModalities
	reasons [][]mdReasoning
	sdks    []*mdSDK
}

// tableIndex is where in t each is, while the load is read.
type tableIndex struct {
	t       *tables
	strs    map[string]uint32
	lists   map[sliceOf[string]]uint32
	kinds   map[[2]sliceOf[string]]uint32
	reasons map[sliceOf[mdReasoning]]uint32
	sdks    map[*mdSDK]uint32
}

func newTableIndex() *tableIndex {
	return &tableIndex{
		t:    &tables{strs: []string{""}, lists: [][]string{nil}, kinds: []mdModalities{{}}, reasons: [][]mdReasoning{nil}, sdks: []*mdSDK{nil}},
		strs: map[string]uint32{"": 0}, lists: map[sliceOf[string]]uint32{{}: 0}, kinds: map[[2]sliceOf[string]]uint32{{}: 0},
		reasons: map[sliceOf[mdReasoning]]uint32{{}: 0}, sdks: map[*mdSDK]uint32{nil: 0},
	}
}

// sliceOf tells one shared slice from another, and none from an empty one,
// without reading them.
type sliceOf[T any] struct {
	first *T
	n     int
}

func theSlice[T any](l []T) sliceOf[T] {
	if l == nil {
		return sliceOf[T]{}
	}
	if len(l) == 0 {
		return sliceOf[T]{n: -1}
	}
	return sliceOf[T]{&l[0], len(l)}
}

// placeOf is where v, which is known by k, is in the table all.
func placeOf[K comparable, V any](at map[K]uint32, all *[]V, k K, v V) uint32 {
	i, ok := at[k]
	if !ok {
		i = uint32(len(*all))
		at[k] = i
		*all = append(*all, v)
	}
	return i
}

func (x *tableIndex) str(s string) uint32 { return placeOf(x.strs, &x.t.strs, s, s) }

func (x *tableIndex) list(l []string) uint32 {
	return placeOf(x.lists, &x.t.lists, theSlice(l), l)
}

// row is m, the model of the id key, as a row.
func (x *tableIndex) row(key string, m *mdModel) modelRow {
	status := slices.Index(statuses[:], m.Status)
	kinds := placeOf(x.kinds, &x.t.kinds, [2]sliceOf[string]{theSlice(m.Modalities.Input), theSlice(m.Modalities.Output)}, m.Modalities)
	reasons := placeOf(x.reasons, &x.t.reasons, theSlice(m.Reasoning), m.Reasoning)
	sdk := placeOf(x.sdks, &x.t.sdks, m.Provider, m.Provider)
	r := modelRow{key: key, cost: m.Cost,
		context: int32(m.Limit.Context), input: int32(m.Limit.Input), output: int32(m.Limit.Output),
		kinds: uint16(kinds), reasons: uint16(reasons), sdk: uint16(sdk)}
	if m.ID != key || status < 0 || m.Experimental.Modes != nil ||
		int(r.context) != m.Limit.Context || int(r.input) != m.Limit.Input || int(r.output) != m.Limit.Output ||
		uint32(r.kinds) != kinds || uint32(r.reasons) != reasons || uint32(r.sdk) != sdk {
		whole := *m
		return modelRow{key: key, whole: &whole}
	}
	r.name, r.date, r.family, r.canonical = x.str(m.Name), x.str(m.ReleaseDate), x.str(m.Family), x.str(m.Canonical)
	r.status = uint8(status)
	if m.Thinks {
		r.is |= rowThinks
	}
	if m.Temperature != nil {
		r.is |= rowTemperatureSaid
		if *m.Temperature {
			r.is |= rowTemperature
		}
	}
	return r
}

// setOf is a set of ms; of two with one id, the last.
func (x *tableIndex) setOf(ms []readModel) *modelSet {
	order := make([]int32, len(ms))
	for i := range order {
		order[i] = int32(i)
	}
	slices.SortFunc(order, func(a, b int32) int {
		if c := strings.Compare(ms[a].id, ms[b].id); c != 0 {
			return c
		}
		return int(a - b)
	})
	last := func(i int) bool { return i+1 == len(order) || ms[order[i]].id != ms[order[i+1]].id }
	n := 0
	for i := range order {
		if last(i) {
			n++
		}
	}
	s := &modelSet{rows: make([]modelRow, 0, n), t: x.t}
	for i, at := range order {
		if last(i) {
			s.rows = append(s.rows, x.row(ms[at].id, &ms[at].m))
		}
	}
	return s
}

// clip lets go of the room left over for more, once a load is read.
func (t *tables) clip() {
	t.strs, t.lists, t.kinds = slices.Clone(t.strs), slices.Clone(t.lists), slices.Clone(t.kinds)
	t.reasons, t.sdks = slices.Clone(t.reasons), slices.Clone(t.sdks)
}

func (s *modelSet) len() int {
	if s == nil {
		return 0
	}
	return len(s.rows)
}

// get is the model of this id, as models.dev writes the id.
func (s *modelSet) get(id string) (mdModel, bool) {
	lo, hi := 0, s.len()
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		switch c := strings.Compare(s.rows[mid].key, id); {
		case c == 0:
			return s.at(mid), true
		case c < 0:
			lo = mid + 1
		default:
			hi = mid
		}
	}
	return mdModel{}, false
}

// one is get's model, or one that says nothing.
func (s *modelSet) one(id string) mdModel {
	m, _ := s.get(id)
	return m
}

// all are the models with their ids, in order of them.
func (s *modelSet) all() iter.Seq2[string, mdModel] {
	return func(yield func(string, mdModel) bool) {
		for i := range s.len() {
			if !yield(s.rows[i].key, s.at(i)) {
				return
			}
		}
	}
}

// at is the i-th model.
func (s *modelSet) at(i int) mdModel {
	r := &s.rows[i]
	if r.whole != nil {
		return *r.whole
	}
	m := mdModel{ID: r.key, Name: s.t.strs[r.name], ReleaseDate: s.t.strs[r.date], Status: statuses[r.status],
		Family: s.t.strs[r.family], Thinks: r.is&rowThinks != 0, Reasoning: s.t.reasons[r.reasons],
		Modalities: s.t.kinds[r.kinds], Cost: r.cost, Canonical: s.t.strs[r.canonical], Provider: s.t.sdks[r.sdk]}
	if r.is&rowTemperatureSaid != 0 {
		m.Temperature = &takesTemperature[r.is&rowTemperature/rowTemperature]
	}
	m.Limit.Context, m.Limit.Input, m.Limit.Output = int(r.context), int(r.input), int(r.output)
	return m
}

// familyAt is the i-th model's family, without the rest of it.
func (s *modelSet) familyAt(i int) string {
	r := &s.rows[i]
	if r.whole != nil {
		return r.whole.Family
	}
	return s.t.strs[r.family]
}

// UnmarshalJSON reads a set as encoding/json reads a map of the models, for
// a catalog the reader leaves to it (catalogReader) and in tests: one read
// into a set that has some adds to them.
func (s *modelSet) UnmarshalJSON(b []byte) error {
	var m map[string]mdModel
	if s.len() > 0 {
		m = s.asMap()
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*s = *newTableIndex().setOfMap(m)
	return nil
}

func (s *modelSet) asMap() map[string]mdModel {
	if s == nil {
		return nil
	}
	m := make(map[string]mdModel, s.len())
	for id, x := range s.all() {
		m[id] = x
	}
	return m
}

func (x *tableIndex) setOfMap(m map[string]mdModel) *modelSet {
	ms := make([]readModel, 0, len(m))
	for id, y := range m {
		ms = append(ms, readModel{id, y})
	}
	return x.setOf(ms)
}
