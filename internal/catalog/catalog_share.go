package catalog

import (
	"slices"
	"strconv"
)

// shared has what the loaded catalog's models repeat held once: the JSON
// gives each of ~11k models its own copy of "text", "image", its family,
// its release date, its levels and its SDK's name, and the catalog is kept
// while anything reads it (#2278). A list is shared clipped, so an append
// to one copies it rather than writing into another model's.
type shared struct {
	strs  map[string]string
	lists map[string][]string
	// known are the first strings of the lists held, which is what tells a
	// list held already from another like it
	known map[*string]bool
	sdks  map[string]*mdSDK
	key   []byte
	// models are the tables the models' sets are made over (modelSet)
	models *tableIndex
}

func newShared() *shared {
	return &shared{strs: map[string]string{}, lists: map[string][]string{}, known: map[*string]bool{}, sdks: map[string]*mdSDK{}, models: newTableIndex()}
}

func (h *shared) string(s string) string {
	if s == "" {
		return ""
	}
	if k, ok := h.strs[s]; ok {
		return k
	}
	h.strs[s] = s
	return s
}

// bytes is the string b spells, made only the first time.
func (h *shared) bytes(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	if k, ok := h.strs[string(b)]; ok {
		return k
	}
	s := string(b)
	h.strs[s] = s
	return s
}

func (h *shared) list(l []string) []string {
	if l == nil || len(l) > 0 && h.known[&l[0]] {
		return l
	}
	h.key = h.key[:0]
	for _, s := range l {
		h.key = append(strconv.AppendInt(h.key, int64(len(s)), 10), ':')
		h.key = append(h.key, s...)
	}
	if v, ok := h.lists[string(h.key)]; ok {
		return v
	}
	for i := range l {
		l[i] = h.string(l[i])
	}
	l = slices.Clip(l)
	h.lists[string(h.key)] = l
	if len(l) > 0 {
		h.known[&l[0]] = true
	}
	return l
}

func (h *shared) reasoning(rs *[]mdReasoning) {
	for i := range *rs {
		r := &(*rs)[i]
		r.Type, r.Values = h.string(r.Type), h.list(r.Values)
	}
	*rs = slices.Clip(*rs)
}

func (h *shared) modalities(m *mdModalities) {
	m.Input, m.Output = h.list(m.Input), h.list(m.Output)
}

func (h *shared) sdk(s *mdSDK) *mdSDK {
	if s == nil {
		return nil
	}
	if was, ok := h.sdks[s.NPM]; ok {
		return was
	}
	h.sdks[s.NPM] = s
	return s
}

// catalog shares what m's models repeat, for one encoding/json read. One
// read a piece at a time (catalogReader) shares as it reads.
func (h *shared) catalog(m map[string]mdProvider) {
	for pid, p := range m {
		p.Env = h.list(p.Env)
		ms := make([]readModel, 0, p.Models.len())
		for id, x := range p.Models.all() {
			if x.ID == id {
				x.ID = id // the map's key already holds it
			}
			x.Name, x.ReleaseDate, x.Family, x.Canonical = h.string(x.Name), h.string(x.ReleaseDate), h.string(x.Family), h.string(x.Canonical)
			h.modalities(&x.Modalities)
			h.reasoning(&x.Reasoning)
			x.Provider = h.sdk(x.Provider)
			ms = append(ms, readModel{id, x})
		}
		if p.Models != nil {
			p.Models = h.models.setOf(ms)
		}
		m[pid] = p
	}
}
