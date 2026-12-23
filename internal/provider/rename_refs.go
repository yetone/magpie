package provider

import (
	"errors"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/settings"
)

// A provider whose id becomes another — renamed (Rename), or a copy folded
// into another (Fold) — is named by the new id everywhere it was picked or
// listed by the old one (#8934): a model picked for a job, a searcher, the
// models turned off, the tray's and the Usage page's cards, an agent's
// windows, a relay's check-in, and outside this package, the gateway
// keys' models and accounts (access), the memory reader's model
// (memdistill) and the automatic picks held (gateway). A ref left on the old id still routes
// (Resolve falls back to Was), but every place that compares ids missed
// it: the picker showed the pick gone, a disabled model came back on,
// and a key held to the provider's accounts let every account through.
// An id the user had picked before this was done is healed at start
// (HealRenamed).

var renameHooks []func(from, to string) error

// OnRename has f told each provider id that becomes another: on a rename,
// a fold, and at start for every id a provider had (HealRenamed). For the
// stores outside this package that keep a provider's id; registered in
// an init.
func OnRename(f func(from, to string) error) { renameHooks = append(renameHooks, f) }

// renamedElsewhere tells every OnRename hook that from is to now.
func renamedElsewhere(from, to string) error {
	var errs []error
	for _, f := range renameHooks {
		if err := f(from, to); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// MovedRef is ref with from's provider as to: a model's id
// ("provider/model", "provider/*", "magpie/provider/model"), or, when
// bare, the provider's id alone. Letter case aside, as ids are lower
// case and some lists are matched ignoring it.
func MovedRef(ref, from, to string, bare bool) string {
	if from == "" || to == "" || from == to {
		return ref
	}
	if bare && strings.EqualFold(ref, from) {
		return to
	}
	pre, rest := "", ref
	if r, ok := strings.CutPrefix(ref, "magpie/"); ok {
		pre, rest = "magpie/", r
	}
	if len(rest) > len(from) && rest[len(from)] == '/' && strings.EqualFold(rest[:len(from)], from) {
		return pre + to + rest[len(from):]
	}
	return ref
}

// MoveList is MovedRef over xs, each once, first place kept; nil and
// false when none moved, so a caller writes nothing.
func MoveList(xs []string, move func(string) string) ([]string, bool) {
	if !slices.ContainsFunc(xs, func(x string) bool { return move(x) != x }) {
		return xs, false
	}
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		if x = move(x); !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out, true
}

// moveKeys gives m's keys as move has them. A key the map has under the
// new name already keeps its value: it is the one read now, set since,
// and the old one goes.
func moveKeys[V any](m map[string]V, move func(string) string) bool {
	moved := false
	for k, v := range m {
		n := move(k)
		if n == k {
			continue
		}
		delete(m, k)
		if _, ok := m[n]; !ok {
			m[n] = v
		}
		moved = true
	}
	return moved
}

// moveProviderRefs gives every setting that names from by its id, outside
// the per-model maps (RenamePerModel) and the pickers' lists
// (renameModelPrefs), to instead, and says whether one moved.
func moveProviderRefs(s *settings.Settings, from, to string) bool {
	changed := false
	ref := func(bare bool) func(string) string {
		return func(x string) string { return MovedRef(x, from, to, bare) }
	}
	// "<provider>|<account>", "<provider>|<group>", "<provider>|plan"
	piped := func(x string) string {
		if id, rest, ok := strings.Cut(x, "|"); ok && strings.EqualFold(id, from) {
			return to + "|" + rest
		}
		if strings.EqualFold(x, from) {
			return to
		}
		return x
	}
	exact := func(x string) string {
		if strings.EqualFold(x, from) {
			return to
		}
		return x
	}
	one := func(p *string, move func(string) string) {
		if n := move(*p); n != *p {
			*p, changed = n, true
		}
	}
	list := func(p *[]string, move func(string) string) {
		if out, ok := MoveList(*p, move); ok {
			*p, changed = out, true
		}
	}
	if mapJobModels(s, ref(false)) {
		changed = true
	}
	// a searcher is a provider alone too
	one(&s.Searcher, ref(true))
	list(&s.SearcherThen, ref(true))
	// an exact id or a glob, against "<provider>/<model>" and the bare
	// model's id: only a provider's prefix is the provider's
	list(&s.DisabledModels, ref(false))
	list(&s.TrayUsages, piped)
	one(&s.TrayUsage, piped)
	list(&s.UsageCardsHidden, piped)
	list(&s.UsageWindowsHidden, piped)
	list(&s.UsageOrder, exact)
	list(&s.PanelUsageHidden, exact)
	if moveKeys(s.TrayWindows, exact) {
		changed = true
	}
	for _, m := range s.AgentContexts {
		if moveKeys(m, ref(false)) {
			changed = true
		}
	}
	if moveKeys(s.UsageBound, exact) {
		changed = true
	}
	for k, v := range s.UsageBound {
		if n := exact(v); n != v {
			s.UsageBound[k], changed = n, true
		}
	}
	// whether the installed skills' descriptions may go to it: the
	// provider the user answered about, by its new id
	if moveKeys(s.TranslateSkills, exact) {
		changed = true
	}
	// a relay's check-in: on by its id, and its own time of day by
	// "relay:<id>", with the zone it was set in
	if moveKeys(s.RelayCheckins, exact) {
		changed = true
	}
	relay := func(x string) string {
		if id, ok := strings.CutPrefix(x, relayCheckinBy("")); ok && strings.EqualFold(id, from) {
			return relayCheckinBy(to)
		}
		return x
	}
	if moveKeys(s.CheckinAtOf, relay) {
		changed = true
	}
	if moveKeys(s.ClockZones, func(x string) string {
		if k, ok := strings.CutPrefix(x, settings.ClockCheckinOf("")); ok {
			return settings.ClockCheckinOf(relay(k))
		}
		return x
	}) {
		changed = true
	}
	for i := range s.UsageCleared {
		one(&s.UsageCleared[i].Provider, exact)
	}
	// in the same group on the Providers page under its new id, unless a
	// fold's target is in one already: a provider is in one group at most
	grouped := false
	for _, g := range s.ProviderGroups {
		grouped = grouped || slices.Contains(g.Members, to)
	}
	for i := range s.ProviderGroups {
		g := &s.ProviderGroups[i]
		// taken out of a group's rule by hand, under its new id too
		for k := 0; k < len(g.Out); k++ {
			if x := exact(g.Out[k]); x != g.Out[k] {
				if slices.Contains(g.Out, x) {
					g.Out = slices.Delete(g.Out, k, k+1)
					k--
				} else {
					g.Out[k] = x
				}
				changed = true
			}
		}
		for k := 0; k < len(g.Members); k++ {
			if exact(g.Members[k]) == g.Members[k] || g.Members[k] == to {
				continue
			}
			if grouped {
				g.Members = slices.Delete(g.Members, k, k+1)
				k--
			} else {
				g.Members[k], grouped = to, true
			}
			changed = true
		}
	}
	return changed
}

// mapJobModels maps the model picked for each job (a model's id; a
// group's never moves), for a provider's rename and a model's new id alike.
func mapJobModels(s *settings.Settings, move func(string) string) bool {
	changed := false
	for _, p := range []*string{
		&s.Vision, &s.Translate, &s.ImageGen, &s.VideoGen, &s.SpeechToText, &s.TextToSpeech, &s.RedactRouteTo,
		&s.CodexTitles, &s.CodexDescriptions, &s.CodexPredictions, &s.CodexSuggestions,
		&s.CodexAutoReview, &s.CodexImages, &s.CodexSubagentModel, &s.CodexCompactModel,
		&s.AgySubagentModel, &s.DesktopSubagentModel, &s.DshCompactModel,
		&s.GroupDraft,
	} {
		if n := move(*p); n != *p {
			*p, changed = n, true
		}
	}
	return changed
}

// errNothingMoved has settings.Edit write nothing.
var errNothingMoved = errors.New("nothing moved")

// HealRenamed names every provider by the id it has now wherever the user
// picked or listed it by one it had (Renamed): what a rename or a fold
// before #8934 left on the old id. Run at start; each store is written
// only when something in it moved, and one that can't be read is left as
// it is. The per-model maps and the pickers' lists were moved on rename
// already and aren't read again: a key there under the old id beside one
// under the new could only be written over.
func HealRenamed() error {
	moves := Renamed()
	if len(moves) == 0 {
		return nil
	}
	olds := make([]string, 0, len(moves))
	for old := range moves {
		olds = append(olds, old)
	}
	slices.Sort(olds)
	err := settings.Edit(func(s *settings.Settings) error {
		changed := false
		for _, old := range olds {
			if moveProviderRefs(s, old, moves[old]) {
				changed = true
			}
		}
		if !changed {
			return errNothingMoved
		}
		return nil
	})
	if errors.Is(err, errNothingMoved) {
		err = nil
	}
	errs := []error{err}
	for _, old := range olds {
		errs = append(errs, renamedElsewhere(old, moves[old]))
	}
	return errors.Join(errs...)
}
