package provider

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/termsafe"
)

// SharedModelsMost is how many models SharedGroup.Models has at most, as
// the site takes them (site/groups.js, MAX_MODELS).
const SharedModelsMost = 200

// modelLongest is the longest a model of SharedGroup.Models is
// (site/groups.js, MAX_MEMBER).
const modelLongest = 200

// PublicShare is PublicGroup as it is sent to usemagpie.ai, with the models
// its patterns match here now beside the group (SharedGroup.Models): a
// group by pattern alone names none, so its page and the gallery had
// patterns to show for models (NG_shiyu on X). A model goes by the name
// models.dev, a public list, has for it (catalog.Spelling), whatever its
// provider here lists it as, or as the group names it already (in a weight,
// a rule); of any other, one of a relay of the user's own say, only the
// number goes out. The order the user put a pattern's models in stays here:
// it names them all, and the site keeps none of it.
func PublicShare(id string) (SharedGroup, error) {
	g, err := groupToShare(id)
	if err != nil {
		return SharedGroup{}, err
	}
	s, err := publicOf(g)
	if err != nil {
		return SharedGroup{}, err
	}
	s.Group.Note, s.Group.Placed = "", nil
	s.Models, s.Unnamed = publicModels(g, s.Group)
	return s, nil
}

// publicModels are the models g's patterns match now, as PublicShare names
// them beside public, the group it shares, and how many more there are.
func publicModels(g, public Group) (models []string, unnamed int) {
	if len(g.Matched) == 0 || len(public.Match) == 0 {
		return nil, 0
	}
	// what public says of its models, wherever it does
	named := map[string]bool{}
	public.mapRefs(func(ref string) string { named[ref] = true; return ref })
	matched, at := map[string]bool{}, map[string]Entry{}
	for _, m := range g.Matched {
		matched[m] = true
	}
	for _, e := range providerEntries() {
		if matched[e.ID] {
			at[e.ID] = e
		}
	}
	seen := map[string]bool{} // two of the user's relays are both "custom"
	for _, m := range public.Members {
		seen[m] = true
	}
	for _, m := range g.Members { // in the group's order
		if !matched[m] {
			continue
		}
		ref := publicMember(m)
		pid, _, ok := strings.Cut(ref, "/")
		if e, here := at[m]; ok && here {
			if name := catalog.Spelling(entryKey(e, nil)); name != "" {
				ref = pid + "/" + name
				named[ref] = true
			}
		}
		switch {
		case seen[ref]:
			continue
		case !named[ref] || !listedModel(ref) || len(models) == SharedModelsMost:
			unnamed++
		default:
			models = append(models, ref)
		}
		seen[ref] = true
	}
	return models, unnamed
}

// listedModel is whether ref reads as a model in SharedGroup.Models.
func listedModel(ref string) bool {
	pid, id, ok := strings.Cut(ref, "/")
	return ok && pid != "" && id != "" && len(ref) <= modelLongest && !strings.ContainsAny(ref, " \t\r\n<>\"*") && termsafe.Line(ref) == ref
}

// readModels reads SharedGroup's Models and Unnamed off a shared text. They
// are for showing alone, so what doesn't read as they do is left out, and
// never keeps the group from being imported.
func (s *SharedGroup) readModels(models, unnamed json.RawMessage) {
	var refs []string
	if json.Unmarshal(models, &refs) == nil {
		refs = slices.DeleteFunc(cleanList(refs), func(ref string) bool { return !listedModel(ref) })
		s.Models = refs[:min(len(refs), SharedModelsMost)]
	}
	if json.Unmarshal(unnamed, &s.Unnamed) != nil || s.Unnamed < 0 {
		s.Unnamed = 0
	}
}

// sharedNames are the models shared group s names: its members, then those
// its patterns matched for the one who shared it (Models), each once. Its
// patterns are none of them.
func sharedNames(s SharedGroup) (members, matched []string) {
	members, match := sharedModels(s.Group)
	if len(match) == 0 {
		return members, nil
	}
	return members, slices.DeleteFunc(cleanList(s.Models), func(m string) bool { return !listedModel(m) || slices.Contains(members, m) })
}

// SharedHere is how many of the models a shared group names this magpie can
// serve now, and of how many: what the gallery says of each group, and its
// page and the import preview too (ImportPlan.Serves). of is 0 for a group
// shared before Models was, by pattern alone: it names no model, and a
// pattern isn't one.
func SharedHere(s SharedGroup) (here, of int) { return SharedCounter()(s) }

// SharedCounter is SharedHere of one shared group after another, with this
// magpie's models gone through once.
func SharedCounter() func(SharedGroup) (here, of int) {
	at := modelsHere()
	return func(s SharedGroup) (here, of int) {
		members, matched := sharedNames(s)
		for _, m := range slices.Concat(members, matched) {
			if at.serves(m) {
				here++
			}
		}
		return here, len(members) + len(matched)
	}
}

// heldModels are this magpie's models, to tell whether it serves one a
// shared group names.
type heldModels struct {
	entries []Entry
	all     []Group
	off     func(pid, model string) bool
	ids     map[string]bool // by id
	same    map[string]bool // by the model each is (entryGroupOf)
}

func modelsHere() heldModels {
	h := heldModels{entries: providerEntries(), all: Groups(), off: disabledNow(), ids: map[string]bool{}, same: map[string]bool{}}
	as := settings.Shared().ModelSameAs
	for _, e := range h.entries {
		h.ids[e.ID] = true
		if e.Group == "" {
			h.same[entryGroupOf(e, as)] = true
		}
	}
	return h
}

// serves is whether model m of a shared group can be asked here now. Whose
// it was says nothing: provider ids differ from one user to the next, so
// what counts is the model's own id, after the first "/", read as the
// groups magpie finds read it (AutoGroupOf). The same are another case or
// punctuation, a maker's name in front (OpenRouter's deepseek/deepseek-v4),
// a date or a context window (@1m) behind; not the same are another version, a
// -preview, a -highspeed, or a code name of a vendor's own that models.dev
// doesn't know (Qoder's qmodel_latest: which model that is only its own
// list says, so PublicShare says it by the model's public name).
func (h heldModels) serves(m string) bool {
	m = CanonicalRef(strings.TrimPrefix(strings.TrimSpace(m), "magpie/"))
	m, _ = MemberAccount(m) // another magpie's account, never this one's
	m, _ = memberEffortIn(h.entries, m)
	pid, id, ok := strings.Cut(m, "/")
	switch {
	case !ok:
		return false
	case pid+"/" == GroupPrefix:
		return memberHere(h.entries, h.all, m) != ""
	case h.ids[m] || h.same[AutoGroupOf(pid, id)]:
		return true
	case h.off(pid, id):
		return false
	}
	// one its provider here serves and doesn't list
	p, err := Find(pid)
	return err == nil && p.On() && isModel(h.entries, m)
}
