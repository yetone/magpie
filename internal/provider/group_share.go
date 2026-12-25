package provider

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/termsafe"
)

// A routing group shared as text (laincatx on X): one group's routing,
// rules and members, copied from one magpie and pasted into another. It
// says what it is (ShareMark) and in which format (ShareVersion), so a
// magpie can tell it from any other text and one made by a newer magpie
// from one it can read.
const (
	ShareMark    = "routing-group"
	ShareVersion = 1
)

// SharedGroup is the text a group is shared as.
type SharedGroup struct {
	Magpie  string `json:"magpie"`
	Version int    `json:"version"`
	Group   Group  `json:"group"`
	// slug is the id a group made of it asks for, when it goes by another
	// name than Group.Name (Worded)
	slug string
}

// Worded is s named and noted so. A group made of it still goes by the
// id its own name makes: what its author's agents ask for.
func (s SharedGroup) Worded(name, note string) SharedGroup {
	if name = strings.TrimSpace(name); name != "" && name != strings.TrimSpace(s.Group.Name) {
		s.slug, s.Group.Name = cmp.Or(s.slug, GroupSlug(s.Group.Name)), name
	}
	s.Group.Note = note
	return s
}

// ShareGroup is group id as text to paste into another magpie: its
// members as it names them, its patterns, routing, rules, classifier,
// effort, context, levels, fast and off members. A group holds no key or
// account of its own, only provider/model ids, so nothing secret goes with
// it; what is derived (the models its patterns match now, found, hidden,
// switched off) stays behind, and so do the rules that hold by a folder,
// in it or outside it:
// a folder is a path on the sharer's own machine, which names their
// projects and means nothing on another.
func ShareGroup(id string) (string, error) {
	s, err := sharedGroup(id)
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(s)
	return string(out), err
}

// copied is v sharing nothing with it: a rule's time windows are pointers.
func copied[T any](v T) (T, error) {
	var out T
	raw, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return out, err
}

// sharedGroup is group id as ShareGroup shares it.
func sharedGroup(id string) (SharedGroup, error) {
	all := Groups()
	i := slices.IndexFunc(all, func(g Group) bool { return g.ID == id && !g.Hidden })
	if i < 0 {
		return SharedGroup{}, fmt.Errorf("no group %q", id)
	}
	return sharedOf(all[i])
}

// sharedOf is group g as sharedGroup shares it.
func sharedOf(g Group) (SharedGroup, error) {
	g, err := copied(g)
	if err != nil {
		return SharedGroup{}, err
	}
	g.Members, g.Match = ownMembers(g)
	g.Matched = nil
	g.Auto, g.Hidden, g.Disabled, g.Pinned = false, false, false, false
	g.Accounts = nil          // this magpie's accounts: another has its own
	withoutMemberAccounts(&g) // a member's own account too
	g.Keys = nil              // this magpie's gateway keys, the same
	g.Redact = ""             // and whether it masks: the receiver's call
	g.ClassifyImage = false   // and whether its images go to the classifier, the same
	g.Template = ""           // the picks as they are: made of this magpie's models
	g.Seen = nil              // what this magpie found: another finds its own
	g.Former = nil            // the ids it had here: another magpie's requests never asked them
	g.ListedAs = ""           // the name this magpie's agents are given for it
	g.RoutedAt = time.Time{}  // when the user here last changed its routing
	g.BehindAt = nil          // and what it lists ahead of each member
	g.First = ""              // the account here put first: another magpie has its own
	g.Rules = slices.DeleteFunc(g.Rules, Rule.ByFolder)
	return SharedGroup{Magpie: ShareMark, Version: ShareVersion, Group: g}, nil
}

// ShareError is why a text can't be imported as a group, by Why, for the
// GUI to say in the reader's language: "not_shared" (no group shared from
// magpie), "newer" (a format past ShareVersion, in Format), "no_format",
// "unreadable" (Err), "none_here" (none of its models here, in Models).
type ShareError struct {
	Why    string
	Format int
	Models []string
	Err    error
}

func (e *ShareError) Error() string {
	switch e.Why {
	case "newer":
		return fmt.Sprintf("this group was shared from a newer magpie (format %d): update magpie to import it", e.Format)
	case "no_format":
		return "this shared group says no format it is in: copy it again with Copy as text"
	case "unreadable":
		return fmt.Sprintf("this shared group can't be read: %v", e.Err)
	case "none_here":
		return "none of the group's models is in your magpie: " + strings.Join(e.Models, ", ")
	}
	return "this is not a routing group shared from magpie: paste its usemagpie.ai/g/ link, or the text from Copy as text in a group's menu"
}

func (e *ShareError) Unwrap() error { return e.Err }

// Imported is what ImportGroup made of a shared group.
type Imported struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Missing are the models and groups the text names that this magpie
	// has none of, left out of the group: members, and the classifier.
	Missing []string `json:"missing,omitempty"`
	// Instead are the members this magpie has under another provider: the
	// same model (AutoGroupOf), "shared → here"; and the patterns of a
	// provider that isn't here taken from one that is (WithPatterns).
	Instead []string `json:"instead,omitempty"`
	// NoMatch are the patterns that match nothing here now, one of a
	// provider that isn't here kept as written among them, and Patterns
	// what use said of each of those, itself for one the user left so: an
	// import of a later version says the same again (WithPatterns).
	NoMatch  []string          `json:"noMatch,omitempty"`
	Patterns map[string]string `json:"-"`
	// Other are the members sent to another model of this magpie's, the
	// user's pick or the nearest (WithNear), "shared → here".
	Other []string `json:"other,omitempty"`
	// Rules is how many of the group's rules were left out with the
	// member they send to, or the classifier their intent needs, or for
	// holding by a folder of the sharer's.
	Rules int `json:"rules,omitempty"`
	// Replaced: the text's id was a group of the user's, which it
	// replaced (ImportGroupOver) instead of adding another.
	Replaced bool `json:"replaced,omitempty"`
	// Classifier is the classifier magpie picked for the group
	// (pickClassifier) when it could ask none of those the text names,
	// and the group's rules by intent or its effort need one.
	Classifier string `json:"classifier,omitempty"`
}

// UseClassifier is the key of an import's use (ImportShared) that holds
// the user's own pick of the group's classifier, in place of those the
// shared group names: "" for none. No member is named so: a member is
// "<provider>/<model>" or "group/<id>".
const UseClassifier = "classifier"

// ReadShared reads a shared group's text, as copied or pasted from a chat:
// the object may have words or a code fence around it.
func ReadShared(text string) (SharedGroup, error) {
	var s SharedGroup
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	notOne := &ShareError{Why: "not_shared"}
	if start < 0 || end < start {
		return s, notOne
	}
	var probe struct {
		Magpie  string          `json:"magpie"`
		Version int             `json:"version"`
		Group   json.RawMessage `json:"group"`
	}
	if err := json.Unmarshal([]byte(text[start:end+1]), &probe); err != nil || probe.Magpie != ShareMark {
		return s, notOne
	}
	switch {
	case probe.Version > ShareVersion:
		return s, &ShareError{Why: "newer", Format: probe.Version}
	case probe.Version < 1:
		return s, &ShareError{Why: "no_format"}
	}
	if err := json.Unmarshal(probe.Group, &s.Group); err != nil {
		return s, &ShareError{Why: "unreadable", Err: err}
	}
	if err := sharedWork(s.Group); err != nil {
		return s, &ShareError{Why: "unreadable", Err: err}
	}
	s.Magpie, s.Version = probe.Magpie, probe.Version
	s.Group.Name, s.Group.Note = termsafe.Line(s.Group.Name), termsafe.Text(s.Group.Note)
	return s, nil
}

// ImportGroup adds the group a shared text holds as a group of the
// user's, named as it was shared and numbered past a name or id in use,
// so it never replaces a group there is. It is listed last. A member this
// magpie has no provider of is the same model under one it has, where it
// serves it (Instead), else left out (Missing), and with it the rules that
// send to it and its place among the fast and off members. Nothing is
// added when none of its members is left.
func ImportGroup(text string) (Imported, error) { return importGroup(text, false) }

// ImportGroupOver is ImportGroup that, when the text's group id is a group
// of the user's own (not one magpie found, not one removed), replaces that
// group by what the text holds, in its place in the list, rather than
// adding another. Only that group changes. What the text can't carry stays
// as the user has it: the group's accounts, its rules that hold by a
// folder, whether it is switched on and its place among the groups. With
// no such group it adds one, as ImportGroup does.
func ImportGroupOver(text string) (Imported, error) { return importGroup(text, true) }

func importGroup(text string, over bool) (Imported, error) {
	s, err := ReadShared(text)
	if err != nil {
		return Imported{}, err
	}
	return ImportShared(s, nil, over)
}

// ImportShared is importGroup of a group already read (ReadShared), with
// the user's own say on its members: use has a member the group names
// sent to one of this magpie's instead, or left out (""), in place of
// what memberHere finds.
func ImportShared(s SharedGroup, use map[string]string, over bool) (Imported, error) {
	// ReadShared refused it already; a caller that read it another way is
	// held to the same
	if err := sharedWork(s.Group); err != nil {
		return Imported{}, &ShareError{Why: "unreadable", Err: err}
	}
	g, res, err := planShared(s, use, over)
	if err != nil {
		return res, err
	}
	if err := SaveGroup(g); err != nil {
		return res, err
	}
	res.ID, res.Name = g.ID, g.Name
	return res, nil
}

// ImportPlan is what importing a shared group would make here, shown
// before anything is saved: each member the group names and what it is
// here, the rules left out, and the group of the user's it replaces.
type ImportPlan struct {
	Name    string       `json:"name"`
	Note    string       `json:"note,omitempty"`
	Routing string       `json:"routing,omitempty"`
	Match   []string     `json:"match,omitempty"`
	Members []PlanMember `json:"members"`
	// Patterns are the group's own patterns, and what each is here
	Patterns []PlanPattern `json:"patterns,omitempty"`
	// Rules are the group's rules, and Dropped how many of them are left
	// out (Imported.Rules).
	Rules   int `json:"rules,omitempty"`
	Dropped int `json:"dropped,omitempty"`
	// Classifier is the group's first classifier here; Shared is the one
	// the shared group names first, and Picked whether Classifier is
	// magpie's pick in its place (Imported.Classifier). Asks: its rules
	// by intent or its effort need one, so the user may pick it.
	Classifier       string `json:"classifier,omitempty"`
	ClassifierShared string `json:"classifierShared,omitempty"`
	ClassifierPicked bool   `json:"classifierPicked,omitempty"`
	Asks             bool   `json:"asks,omitempty"`
	// Replaces is the user's group importing replaces (over), by id; Was
	// is that group now, and To what importing makes of it, for what
	// changes in it to be shown: nil when it replaces none, To when Empty.
	Replaces string `json:"replaces,omitempty"`
	Was      *Group `json:"was,omitempty"`
	To       *Group `json:"to,omitempty"`
	// Empty: none of its members is here, so nothing would be added
	// (ShareError none_here).
	Empty bool `json:"empty,omitempty"`
}

// PlanMember is one member of a shared group, as this magpie would have
// it: Here itself (Shared), another provider's same model, or "" for
// none. Same are this magpie's members serving the same model, to pick
// from instead.
type PlanMember struct {
	Shared string   `json:"shared"`
	Here   string   `json:"here,omitempty"`
	Same   []string `json:"same,omitempty"`
	// Near is this magpie's model nearest a member it has none of, not
	// even as another provider's same model (nearHere): the GUI's import
	// sends the member to it unless the user picks another or leaves it
	// out (WithNear). "" when nothing here is near, or the member is here.
	Near string `json:"near,omitempty"`
	// Served is whether this magpie serves the member now, as SharedHere
	// counts it: not Here alone, which may be a model of a provider that is
	// off, or another one in its stead.
	Served bool `json:"served,omitempty"`
}

// PlanImport is ImportShared's ImportPlan, saving nothing.
func PlanImport(s SharedGroup, use map[string]string, over bool) ImportPlan {
	g, res, err := planShared(s, use, over)
	plan := ImportPlan{Name: g.Name, Note: g.Note, Routing: g.Routing, Match: g.Match, Members: []PlanMember{}, Patterns: planPatterns(providerEntries(), s.Group, use, replacedPatterns(s.Group, over)), Rules: len(s.Group.Rules), Dropped: res.Rules, Classifier: g.Classifier,
		ClassifierPicked: res.Classifier != "",
		Asks:             s.Group.Effort == EffortAuto || slices.ContainsFunc(s.Group.Rules, func(r Rule) bool { return r.Intent != "" })}
	if cs := s.Group.Classifiers(); len(cs) > 0 {
		plan.ClassifierShared = strings.TrimPrefix(strings.TrimSpace(cs[0]), "magpie/")
	}
	entries, all, off := providerEntries(), Groups(), disabledNow()
	if i := replacedAt(all, s.Group.ID, over); i >= 0 {
		was := all[i]
		was.Members, was.Match = ownMembers(was)
		was.Matched = nil
		plan.Replaces, plan.Was = was.ID, &was
		if err == nil {
			plan.To = &g
		}
	}
	var sErr *ShareError
	if errors.As(err, &sErr) && sErr.Why == "none_here" {
		plan.Empty = true
		plan.Name = strings.TrimSpace(s.Group.Name)
	}
	members, _ := sharedModels(s.Group)
	for _, m := range members {
		m = strings.TrimSpace(m)
		pm := PlanMember{Shared: m, Here: memberHere(entries, all, m), Served: servedHere(entries, all, off, m)}
		if pm.Here == "" {
			pm.Near = nearHere(entries, m)
		}
		if to, ok := use[m]; ok {
			pm.Here = usedHere(entries, all, to)
		}
		pm.Same = sameHere(entries, m)
		plan.Members = append(plan.Members, pm)
	}
	return plan
}

// WithNear is use with each member of s this magpie has none of, not
// even as another provider's same model, that use says nothing of, sent
// to its nearest model here (nearHere): what the GUI's preview and
// import take, so a group from the gallery keeps the member and the rules
// that send to it on a model of the same family the user has, which the
// preview shows and the user may change or leave out (an X user: a
// group's deepseek-v4.1-flash was left out, with its three rules, while
// DeepSeek V4 was here). A member nothing here is near stays left out.
func WithNear(s SharedGroup, use map[string]string) map[string]string {
	entries, all := providerEntries(), Groups()
	out := maps.Clone(use)
	members, _ := ownMembers(s.Group)
	for _, m := range members {
		m = strings.TrimSpace(m)
		if _, said := use[m]; said || memberHere(entries, all, m) != "" {
			continue
		}
		if near := nearHere(entries, m); near != "" {
			if out == nil {
				out = map[string]string{}
			}
			out[m] = near
		}
	}
	return out
}

// nearHere is this magpie's model nearest shared member m, for a member
// it has none of: a model of the same family (the id's first word:
// deepseek, gpt, claude), sharing a tier word with it where both name one
// (flash, pro, opus, sol), with the fewest tier words apart, then the
// nearest version, then the first in the Providers order; m's effort goes
// with it. "" for a group, a model that makes images (its kind isn't
// told by its name alone), a family of one letter (o3, m9: too short to
// say a family), or when no model here is of its family.
func nearHere(entries []Entry, m string) string {
	m = CanonicalRef(strings.TrimPrefix(strings.TrimSpace(m), "magpie/"))
	m, _ = MemberAccount(m)
	model, effort := memberEffortIn(entries, m)
	pid, id, ok := strings.Cut(model, "/")
	if !ok || pid+"/" == GroupPrefix || catalog.DrawsID(id) {
		return ""
	}
	want := modelWordsOf(mergeKey(pid, id, nil))
	if len(want.family) < 2 {
		return ""
	}
	best, bestKey := "", [5]int{}
	for _, e := range entries {
		if e.Group != "" || catalog.DrawsID(e.Model) {
			continue
		}
		got := modelWordsOf(entryKey(e, nil))
		if got.family != want.family {
			continue
		}
		shared, apart := 0, 0
		for w := range want.tiers {
			if got.tiers[w] {
				shared++
			} else {
				apart++
			}
		}
		for w := range got.tiers {
			if !want.tiers[w] {
				apart++
			}
		}
		if shared == 0 && len(want.tiers) > 0 && len(got.tiers) > 0 {
			continue // flash for opus, image for chat: another kind of model
		}
		lead, gap, newer := versionsApart(want.version, got.version)
		// lower is nearer, each part before the next
		key := [5]int{-shared, apart, -lead, gap, newer}
		if best == "" || slices.Compare(key[:], bestKey[:]) < 0 {
			best, bestKey = e.ID, key
		}
	}
	if best == "" {
		return ""
	}
	return WithMemberEffort(best, effort)
}

// modelWords is a model's id as nearHere weighs it: its family (the first
// word, without the digits after it: qwen of qwen3), its tier words (the
// words after it of two letters or more), and its version (the numbers in
// it, in order).
type modelWords struct {
	family  string
	tiers   map[string]bool
	version []int
}

func modelWordsOf(id string) modelWords {
	var w modelWords
	w.tiers = map[string]bool{}
	id = strings.ToLower(id)
	for i := 0; i < len(id); {
		j := i
		switch c := id[i]; {
		case c >= 'a' && c <= 'z':
			for j < len(id) && id[j] >= 'a' && id[j] <= 'z' {
				j++
			}
			switch word := id[i:j]; {
			case w.family == "" && len(w.version) == 0:
				w.family = word
			case len(word) > 1:
				w.tiers[word] = true
			}
		case isDigit(c):
			for j < len(id) && isDigit(id[j]) && j-i < 9 {
				j++
			}
			n, _ := strconv.Atoi(id[i:j])
			w.version = append(w.version, n)
		default:
			j++
		}
		i = j
	}
	return w
}

// versionsApart is how near version b is to a: how many of their first
// numbers agree (lead), how far apart the first that doesn't is (gap),
// and 1 when b is the older there (a newer one is nearer, at one gap).
func versionsApart(a, b []int) (lead, gap, older int) {
	for lead < len(a) && lead < len(b) && a[lead] == b[lead] {
		lead++
	}
	if lead < len(a) && lead < len(b) {
		gap = a[lead] - b[lead]
		if gap > 0 {
			older = 1
		} else {
			gap = -gap
		}
	} else if lead < len(a) || lead < len(b) {
		gap = 1 // 4 for 4.1, or 4.1 for 4: a step apart
	}
	return lead, gap, older
}

// sameModelHere is whether member to of this magpie's is shared member
// m's model under another provider (AutoGroupOf), as memberHere and
// sameHere find one; a routing group never is.
func sameModelHere(entries []Entry, m, to string) bool {
	model := func(id string) (string, string, bool) {
		id, _ = MemberAccount(CanonicalRef(strings.TrimPrefix(strings.TrimSpace(id), "magpie/")))
		id, _ = memberEffortIn(entries, id)
		pid, mid, ok := strings.Cut(id, "/")
		return pid, mid, ok && pid+"/" != GroupPrefix
	}
	ap, am, ok := model(m)
	bp, bm, ok2 := model(to)
	return ok && ok2 && AutoGroupOf(ap, am) == AutoGroupOf(bp, bm)
}

// usedHere is to, a member the user picked for a shared one, when this
// magpie has it; "" when it hasn't, or the user left the member out.
func usedHere(entries []Entry, all []Group, to string) string {
	if to = strings.TrimSpace(to); to == "" || memberHere(entries, all, to) != to {
		return ""
	}
	return to
}

// sameHere are this magpie's members that serve shared member m's model
// (AutoGroupOf), with its effort: what the user may send it to instead.
func sameHere(entries []Entry, m string) []string {
	m = CanonicalRef(strings.TrimPrefix(strings.TrimSpace(m), "magpie/"))
	m, _ = MemberAccount(m)
	model, effort := memberEffortIn(entries, m)
	pid, id, ok := strings.Cut(model, "/")
	if !ok || pid+"/" == GroupPrefix {
		return nil
	}
	same, sameAs := AutoGroupOf(pid, id), settings.Shared().ModelSameAs
	var out []string
	for _, e := range entries {
		if e.Group == "" && entryGroupOf(e, sameAs) == same {
			if to := WithMemberEffort(e.ID, effort); !slices.Contains(out, to) {
				out = append(out, to)
			}
		}
		if len(out) == 12 {
			break
		}
	}
	return out
}

// replacedAt is where in all the group importing a shared one of that id
// replaces (over) is: the user's of that id, -1 for none.
func replacedAt(all []Group, id string, over bool) int {
	id = strings.ToLower(strings.TrimSpace(id))
	return slices.IndexFunc(all, func(o Group) bool { return over && id != "" && o.ID == id && !o.Auto && !o.Hidden })
}

// planShared is the group ImportShared saves, and what it made of the
// shared one, saving nothing.
func planShared(s SharedGroup, use map[string]string, over bool) (Group, Imported, error) {
	g, err := copied(s.Group) // s is the caller's
	if err != nil {
		return g, Imported{}, err
	}
	g.Accounts = nil        // another magpie's accounts, never this one's
	g.Keys = []string{}     // its gateway keys too; over, the user's are kept below
	g.Redact = ""           // whether it masks is the receiver's call, never a text's
	g.ClassifyImage = false // and whether its images go to the classifier
	g.Template = ""         // the picks as written, made of the sender's models
	g.Former = nil          // the sender's old ids: a request here asking one means another group
	g.RoutedAt, g.BehindAt = time.Time{}, nil
	g.First = ""              // an account of the sender's put first
	withoutMemberAccounts(&g) // and a member's own account (a text made before ShareGroup dropped them)
	entries := providerEntries()
	all := Groups()
	var res Imported
	// what each member the text names is here: itself, another provider's
	// same model, or "" for none
	here := map[string]string{}
	place := func(m string) string {
		m = strings.TrimSpace(m)
		if to, ok := here[m]; ok {
			return to
		}
		to := memberHere(entries, all, m)
		if u, ok := use[m]; ok {
			to = usedHere(entries, all, u)
		}
		here[m] = to
		switch {
		case to == "":
			res.Missing = append(res.Missing, m)
		case to != m && sameModelHere(entries, m, to):
			res.Instead = append(res.Instead, m+" → "+to)
		case to != m:
			res.Other = append(res.Other, m+" → "+to)
		}
		return to
	}
	members, match := ownMembers(g)
	g.Members = nil
	for _, m := range members {
		if to := place(m); to != "" && !slices.Contains(g.Members, to) {
			g.Members = append(g.Members, to)
		}
	}
	g.Match, g.Matched = match, nil
	plans := planPatterns(entries, s.Group, use, replacedPatterns(s.Group, over))
	instead := g.standIns(entries, plans)
	for _, p := range plans {
		if p.Here != p.Shared {
			res.Instead = append(res.Instead, p.Shared+" → "+p.Here)
		}
		if p.Models == 0 {
			res.NoMatch = append(res.NoMatch, p.Here)
		}
		if p.Gone && use[p.Shared] == p.Here {
			if res.Patterns == nil {
				res.Patterns = map[string]string{}
			}
			res.Patterns[p.Shared] = p.Here
		}
	}
	if len(g.Members) == 0 && len(g.Match) == 0 {
		return g, res, &ShareError{Why: "none_here", Models: res.Missing}
	}
	// what the group says of a model, a weight, a rule, its place, is said
	// here of the one said gives: a member's as this magpie has it, and a
	// model's a pattern matches, itself or another provider's same model
	// here. One a pattern takes that isn't here keeps what is said of it
	// for when it is (Group.away): a group kept on two computers (NG_shiyu
	// on X) lost it on the one with a provider less, and sharing it from
	// there lost it for both. "" for any other
	in := append(slices.Clone(g.Members), matchesIn(entries, g)...)
	said := func(m string) string {
		m = strings.TrimSpace(m)
		to, named := here[m]
		if !named && m != "" && !IsPattern(m) {
			to = memberHere(entries, all, m)
			if own := instead(m); own != "" {
				if m = own; slices.Contains(in, own) {
					to = own
				}
			}
		}
		if slices.Contains(in, to) {
			return to
		}
		if m = cleanMember(entries, m); g.away(entries, m) {
			return m
		}
		return ""
	}
	kept := func(list []string) []string {
		var out []string
		for _, m := range list {
			if to := said(m); to != "" && !slices.Contains(out, to) {
				out = append(out, to)
			}
		}
		return out
	}
	g.Off, g.Fast = kept(g.Off), slices.DeleteFunc(kept(g.Fast), func(f string) bool {
		// the same model under another provider may have no fast mode
		model, _ := memberEffortIn(entries, f)
		p, id, ok := resolveIn(entries, model)
		return ok && !CanFast(p, id)
	})
	g.Ultra = slices.DeleteFunc(kept(g.Ultra), func(f string) bool { return !slices.Contains(g.Fast, f) })
	g.Standard, g.Placed = kept(g.Standard), kept(g.Placed)
	g.renameWeights(said)
	g.Caps = renamedWeights(g.Caps, said)
	g.EffortMaps = renamedEffortMaps(g.EffortMaps, said)
	g.GroupEfforts = renamedGroupEfforts(g.GroupEfforts, said)
	if g.Routing != Manual && len(in) > 0 && !slices.ContainsFunc(in, func(m string) bool { return !slices.Contains(g.Off, m) }) {
		// the ones it sent to are gone: those left are on
		g.Off = slices.DeleteFunc(g.Off, func(m string) bool { return slices.Contains(in, m) })
	}
	g.Pick, g.Review = said(g.Pick), said(g.Review)
	mine := replacedAt(all, g.ID, over)
	// rules by intent, or an effort picked per turn, ask a classifier
	asks := g.Effort == EffortAuto || slices.ContainsFunc(g.Rules, func(r Rule) bool { return r.Intent != "" })
	if pick, ok := use[UseClassifier]; ok {
		// the user's own pick, in place of the shared ones: "" none
		pick = strings.TrimPrefix(strings.TrimSpace(pick), "magpie/")
		if pick == GroupPrefix+g.ID || pick != "" && classifierWhy(pick) != nil {
			pick = ""
		}
		g.SetClassifiers([]string{pick})
	} else {
		// each classifier as this magpie has it, and can ask: one it
		// hasn't, one it can't ask now (its provider or group switched
		// off; kawa_tsura on X: its import failed with "magpie knows no
		// model ... to classify with"), or the group itself, is left out
		// of the list
		g.MapClassifiers(func(c string) string {
			to := place(c)
			if to == GroupPrefix+g.ID {
				return ""
			}
			if to != "" && classifierWhy(to) != nil {
				if !slices.Contains(g.Members, to) && !slices.Contains(res.Missing, c) {
					res.Missing = append(res.Missing, c)
				}
				return ""
			}
			return to
		})
		if asks && g.Classifier == "" {
			// none of them left: the user's own of the group it replaces,
			// else magpie's pick, so its rules by intent still hold
			if mine >= 0 {
				g.SetClassifiers(slices.DeleteFunc(all[mine].Classifiers(), func(c string) bool { return classifierWhy(c) != nil }))
			}
			if g.Classifier == "" {
				g.Classifier = pickClassifier(entries, append(slices.Clone(g.Members), matchesIn(entries, g)...))
				res.Classifier = g.Classifier
			}
		}
	}
	var rules []Rule
	for _, r := range g.Rules {
		// each model it sends to as this magpie has it; one it hasn't is
		// left out of the rule, and a rule left with none goes
		r.MapUses(said)
		// a folder is the sharer's path, never this machine's
		if r.Use == "" || (r.Intent != "" && g.Classifier == "") || r.ByFolder() {
			res.Rules++
			continue
		}
		rules = append(rules, r)
	}
	g.Rules = rules
	if g.Classifier == "" {
		g.Effort = "" // nothing to rate a turn with
	}
	name := strings.TrimSpace(g.Name)
	if name == "" {
		name = "Shared group"
	}
	if mine >= 0 {
		// the user's group of that id: its name stays free of the others'
		// names, and what the text can't carry stays as it is
		old := all[mine]
		g.Name, _ = freeGroupName(slices.DeleteFunc(slices.Clone(all), func(o Group) bool { return o.ID == old.ID }), name, old.ID)
		g.ID = old.ID
		g.Accounts = old.Accounts
		g.Keys = slices.Clone(old.Keys)
		g.Redact = old.Redact
		g.ClassifyImage = old.ClassifyImage
		// its folder rules, each where it was: the first rule that holds
		// is the one followed
		for i, r := range old.Rules {
			if !r.ByFolder() {
				continue
			}
			r.MapUses(func(u string) string {
				if slices.Contains(in, u) || g.away(entries, u) {
					return u
				}
				return ""
			})
			if r.Use != "" && (r.Intent == "" || g.Classifier != "") {
				g.Rules = slices.Insert(g.Rules, min(i, len(g.Rules)), r)
			}
		}
		g.Auto, g.Hidden, g.Disabled, g.Pinned = false, false, false, false
		res.Replaced = true
		return g, res, nil
	}
	g.Name, g.ID = freeGroupName(all, name, s.slug)
	g.Auto, g.Hidden, g.Disabled, g.Pinned = false, false, false, false
	return g, res, nil
}

// SharedHere is how many of a shared group's models this magpie can serve
// now, and of how many: what the gallery shows of each group. A member is
// here when its provider serves it, or another one the same model. A
// pattern counts as one, here when it matches a model as it would be
// imported (WithPatterns; g's ID is the group here it was imported as, ""
// for none, and kept what its patterns were taken as), so a full count
// hides none that matches nothing. of is 0 for a
// group with nothing here that names no model, only whose ("custom/*" of a
// provider this magpie hasn't; NG_shiyu on X, told of 0/0 models), and for
// one whose patterns could take long to match: nobody asked for it yet, a
// look at the gallery is enough.
func SharedHere(g Group, kept map[string]string) (here, of int) {
	members, match := sharedModels(g)
	if sharedWork(g) != nil || slices.ContainsFunc(match, onlyBacktracking) {
		return 0, 0
	}
	entries, all, off := providerEntries(), Groups(), disabledNow()
	for _, m := range members {
		if servedHere(entries, all, off, m) {
			here++
		}
	}
	names := len(members) > 0
	for _, p := range asImported(entries, g, kept) {
		if p.Models > 0 {
			here++
		}
		names = names || patternNames(p.Shared)
	}
	if here == 0 && !names {
		return 0, 0
	}
	return here, len(members) + len(match)
}

// servedHere is whether shared member m, or the same model of another
// provider, can be asked here now: memberHere has a member of a provider
// that is off, or that lists no such model, as it is.
func servedHere(entries []Entry, all []Group, off func(pid, model string) bool, m string) bool {
	to := memberHere(entries, all, m)
	if to == "" {
		return false
	}
	model, _ := memberEffortIn(entries, to)
	if strings.HasPrefix(model, GroupPrefix) || slices.ContainsFunc(entries, func(e Entry) bool { return e.ID == model }) {
		return true
	}
	// one it serves and doesn't list
	if pid, id, ok := strings.Cut(model, "/"); ok && !off(pid, id) {
		if p, err := Find(pid); err == nil && p.On() && isModel(entries, model) {
			return true
		}
	}
	return len(sameHere(entries, m)) > 0
}

// sharedModels are the members and patterns of shared group g, each pattern
// once: two of the sharer's own providers are both "custom/*".
func sharedModels(g Group) (members, match []string) {
	members, match = ownMembers(g)
	return members, cleanList(match)
}

// patternTakes is how many models here pattern p matches.
func patternTakes(entries []Entry, p string) int {
	r, err := compileRule(p)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if r.takes(e) {
			n++
		}
	}
	return n
}

// patternNames is whether a shared group's pattern says which models it is
// for: not when it is every one of a provider that isn't here, or can't be
// read.
func patternNames(p string) bool {
	r, err := compileRule(p)
	if err != nil {
		return false
	}
	pid, _, ok := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(p, FreePrefix)), RegexpPrefix), "^"), "/")
	if !ok || Slug(pid) != pid || !r.takes(Entry{ID: pid + "/\x00", Free: true}) {
		return true
	}
	_, err = Find(pid)
	return err == nil
}

// memberHere is what member m of a shared group is in this magpie: m
// itself when it has the provider (or the group), else the same model
// (AutoGroupOf) under the first provider here that serves it, in the
// Providers order; "" when none does. A member's own effort goes with it.
func memberHere(entries []Entry, all []Group, m string) string {
	m = CanonicalRef(strings.TrimPrefix(strings.TrimSpace(m), "magpie/"))
	m, _ = MemberAccount(m) // another magpie's account, never this one's
	model, effort := memberEffortIn(entries, m)
	if gid, ok := strings.CutPrefix(model, GroupPrefix); ok {
		// one magpie found here under another id since is the same
		// model's still (linkedSub)
		if _, ok := linkedSub(entries, all, gid); ok {
			return m
		}
		return ""
	}
	pid, id, ok := strings.Cut(model, "/")
	if !ok {
		return ""
	}
	if _, err := Find(pid); err == nil || isModel(entries, model) {
		return m
	}
	same, sameAs := AutoGroupOf(pid, id), settings.Shared().ModelSameAs
	for _, e := range entries {
		if e.Group == "" && entryGroupOf(e, sameAs) == same {
			return WithMemberEffort(e.ID, effort)
		}
	}
	return ""
}

// pickClassifier is the classifier magpie picks for an imported group
// that can ask none of those it names, as the Smart template picks its
// own (classifierFor): a decision API (Jev) when one is on, else the
// cheapest priced model that doesn't reason when it costs no more than
// the group's cheapest model of members, else that model. "" when it has
// none this magpie can ask.
func pickClassifier(entries []Entry, members []string) string {
	ms := ratedIn(entries)
	var low *rated
	for _, m := range members {
		model, _ := memberEffortIn(entries, m)
		i := slices.IndexFunc(ms, func(r rated) bool { return r.e.ID == model })
		if i >= 0 && (low == nil || ms[i].out > 0 && (low.out == 0 || ms[i].out < low.out)) {
			low = &ms[i]
		}
	}
	ds := OfferedDeciders(nil)
	to := ""
	switch {
	case low != nil:
		to = classifierFor(ms, ds, *low)
	case len(ds) > 0:
		to = ds[0].ID
	}
	if to == "" || classifierWhy(to) != nil {
		return ""
	}
	return to
}
