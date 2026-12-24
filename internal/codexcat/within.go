package codexcat

import "github.com/yetone/magpie/internal/catalog"

// Within leaves entries, Codex's own and magpie's, the levels a gateway key's
// range lets it use (access.Key.EffortMax): the ones Codex's picker offers,
// Ultra and Persistent among them, and the one a session starts at. An entry
// that lists none stays so.
func Within(entries []any, held catalog.EffortRange) {
	if held.Open() {
		return
	}
	for _, e := range entries {
		switch o := e.(type) {
		case map[string]any:
			listed, _ := o["supported_reasoning_levels"].([]any)
			named := func(l any) string {
				m, _ := l.(map[string]any)
				ef, _ := m["effort"].(string)
				return ef
			}
			efforts := make([]string, len(listed))
			for i, l := range listed {
				efforts[i] = named(l)
			}
			of := held.Of(efforts)
			if len(of) < len(listed) {
				o["supported_reasoning_levels"] = levelsIn(listed, of, named)
			}
			if d, _ := o["default_reasoning_level"].(string); d != "" {
				o["default_reasoning_level"] = held.Fit(d, efforts)
			}
		case *model:
			efforts := make([]string, len(o.Efforts))
			for i, l := range o.Efforts {
				efforts[i] = l.Effort
			}
			of := held.Of(efforts)
			if len(of) < len(o.Efforts) {
				o.Efforts = levelsIn(o.Efforts, of, func(l level) string { return l.Effort })
			}
			if o.DefaultEffort != nil {
				d := held.Fit(*o.DefaultEffort, efforts)
				o.DefaultEffort = &d
			}
		}
	}
}

// levelsIn are the listed whose level is one of efforts.
func levelsIn[L any](listed []L, efforts []string, named func(L) string) []L {
	kept := make([]L, 0, len(efforts))
	for _, l := range listed {
		for _, e := range efforts {
			if named(l) == e {
				kept = append(kept, l)
				break
			}
		}
	}
	return kept
}
