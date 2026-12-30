package provider

// A routing group may name its members by pattern as well as by id (#766):
// "openrouter/*:free" is every free model OpenRouter lists, today's and
// next week's, where a list of ids goes stale as the vendor's catalog
// changes and a member left out is lost unsaid.
//
// The patterns are kept beside the members (Group.Match), never written
// into them: what they match is worked out each time the groups are read
// (groupsIn), from the models magpie serves now, so a model the vendor adds
// joins the group and one it drops leaves it without the group being saved
// again. Every reader — the gateway's routing, /v1/models, rules, the
// Routing view, the TUI and the CLI — gets the group from there, so all of
// them see the same members: those the user named, in their order, then
// those the patterns match, in the catalog's order, or in the order the
// user put them in (Group.Placed). A model named and matched both keeps
// the place it was named at.

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dlclark/regexp2"
)

// RegexpPrefix starts a member that is a regular expression over the whole
// "provider/model" id, in any case as a glob is: "re:openrouter/.*:(free|beta)".
// "(?-i)" in it makes case matter from there on: "re:(?-i)openrouter/.*:FREE".
const RegexpPrefix = "re:"

// FreePrefix starts a group's member rule that takes, of the models the
// rest of it matches, only those their catalog marks free (Entry.Free,
// catalog.Model's: the vendor's or its plugin's own word, as the catalog
// was last read): "free:workbuddy/*" is WorkBuddy's free models, today's
// and those its next list marks so (#5903). The flag alone decides: a
// model listed at $0, at a rate of 0, on an account named Free or with
// "free" in its id is not taken for one, and the rule is no promise that
// a request costs nothing — the flag is the catalog's, not the bill's.
// The rest is a glob, a "re:" pattern or an id, matched as on its own.
const FreePrefix = "free:"

// IsPattern reports whether a member as typed is a pattern rather than a
// model's id: a regular expression ("re:…"), a free rule ("free:…") or a
// glob with "*" in it. No vendor's model id has a "*" in it or starts
// with either prefix, so none can be taken for one.
func IsPattern(s string) bool {
	s = strings.TrimSpace(s)
	return strings.HasPrefix(s, FreePrefix) || isIDPattern(s)
}

// isIDPattern is IsPattern for a rule over ids alone, as a provider's
// AutoInclude takes them: a regular expression or a glob.
func isIDPattern(s string) bool {
	return strings.HasPrefix(s, RegexpPrefix) || strings.Contains(s, "*")
}

// matcher is a compiled pattern.
type matcher interface{ MatchString(string) bool }

// patternTimeout bounds one backtracking match over one id: a pattern that
// takes longer matches nothing rather than holding the catalog's read.
const patternTimeout = 100 * time.Millisecond

// backtracking is a pattern Go's regexp can't read, read by regexp2 (match).
// tail is what its cost is kept under (patternTail).
type backtracking struct {
	match func(string) (bool, error)
	tail  string
}

func (b backtracking) MatchString(s string) bool {
	if patternGivenUp(b.tail, time.Now()) {
		return false
	}
	ok, took := b.timed(s)
	if took < patternSlow {
		return ok
	}
	// a computer that is busy or was asleep makes any match look slow: only
	// one slow twice over is the pattern's doing
	if ok, took = b.timed(s); took >= patternSlow {
		patternTook(b.tail, took, time.Now())
	}
	return ok
}

func (b backtracking) timed(s string) (bool, time.Duration) {
	at := time.Now()
	ok, err := b.match(s)
	return err == nil && ok, time.Since(at)
}

// asciiStarMatcher matches an ASCII glob pattern ("*" only, never crossing
// '\n') case-insensitively without compiling a regexp. Any non-ASCII target
// falls back to RE2 so Unicode simple case folding (e.g. 'k' <-> U+212A,
// 's' <-> U+017F) stays identical to regexp "(?i)^...$".
type asciiStarMatcher string

func (m asciiStarMatcher) MatchString(s string) bool {
	if isASCIIString(s) {
		return asciiStarMatchFold(string(m), s)
	}
	return compileGlobRegexp(string(m)).MatchString(s)
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func asciiFoldEq(a, b byte) bool {
	if a == b {
		return true
	}
	if a >= 'A' && a <= 'Z' {
		a += 'a' - 'A'
	}
	if b >= 'A' && b <= 'Z' {
		b += 'a' - 'A'
	}
	return a == b
}

func asciiStarMatchFold(pat, s string) bool {
	pi, si := 0, 0
	star, match := -1, 0
	for si < len(s) {
		if pi < len(pat) && pat[pi] == '*' {
			star = pi
			match = si
			pi++
		} else if pi < len(pat) && asciiFoldEq(pat[pi], s[si]) {
			pi++
			si++
		} else if star >= 0 && s[match] != '\n' {
			match++
			si = match
			pi = star + 1
		} else {
			return false
		}
	}
	for pi < len(pat) && pat[pi] == '*' {
		pi++
	}
	return pi == len(pat)
}

func compileGlobRegexp(p string) *regexp.Regexp {
	parts := strings.Split(p, "*")
	for i, s := range parts {
		parts[i] = regexp.QuoteMeta(s)
	}
	return regexp.MustCompile("(?i)^" + strings.Join(parts, ".*") + "$")
}

// compilePattern is a pattern as the regexp it means. A glob's "*" is any
// run of characters, "/" too, and the rest is the id as spelt, in any case
// ("openrouter/*:free", "*-free"); a regexp must match the whole id, in any
// case as a glob does unless it says "(?-i)" (usrname1833 on Discord).
func compilePattern(p string) (matcher, error) {
	if re, ok := strings.CutPrefix(p, RegexpPrefix); ok {
		if strings.TrimSpace(re) == "" {
			return nil, fmt.Errorf("%q has no regular expression after %s", p, RegexpPrefix)
		}
		x, err := regexp.Compile("(?i)^(?:" + re + ")$")
		if err == nil {
			return x, nil
		}
		// What Go's regexp can't read, a lookahead most often (maer8824 on
		// Discord: "re:(?!.*flash).*glm.*", glm but not flash), is read as
		// the GUI's preview reads it, with backtracking: a pattern Go reads
		// is never read this way, so its matches stay what they were.
		y, err2 := regexp2.Compile("(?i)^(?:"+re+")\\z", regexp2.None)
		if err2 != nil {
			return nil, fmt.Errorf("%q is not a regular expression magpie can read: %v", p, err)
		}
		y.MatchTimeout = patternTimeout
		return backtracking{match: y.MatchString, tail: patternTail(re)}, nil
	}
	if isASCIIString(p) {
		return asciiStarMatcher(p), nil
	}
	return compileGlobRegexp(p), nil
}

// rule is a group's pattern compiled: the ids it matches, and with free
// set only the models among them their catalog marks free (FreePrefix).
type rule struct {
	ids  matcher
	free bool
}

// takes reports whether the rule puts e in its group.
func (r rule) takes(e Entry) bool {
	return (!r.free || e.Free) && r.ids.MatchString(e.ID)
}

// compileRule is a group's pattern as the rule it means: a "free:" one's
// scope is compiled as a pattern of its own, and each model it matches
// must be marked free besides.
func compileRule(p string) (rule, error) {
	scope, free := strings.CutPrefix(p, FreePrefix)
	if !free {
		x, err := compilePattern(p)
		return rule{ids: x}, err
	}
	scope = strings.TrimSpace(scope)
	switch {
	case scope == "":
		return rule{}, fmt.Errorf("%q names no models after %s: free:workbuddy/* is WorkBuddy's models its catalog marks free", p, FreePrefix)
	case strings.HasPrefix(scope, FreePrefix):
		return rule{}, fmt.Errorf("%q says %s twice", p, FreePrefix)
	}
	x, err := compilePattern(scope)
	return rule{ids: x, free: true}, err
}

// CleanExcludes cleans a group's Exclude list: each item is either a pattern
// (glob with *, "re:", or "free:") validated like Match, or an exact
// "provider/model" id kept out of the group's pool. Empty entries are skipped
// and duplicates removed.
func CleanExcludes(in []string) ([]string, error) {
	var out []string
	for _, raw := range in {
		p := strings.TrimPrefix(strings.TrimSpace(raw), "magpie/")
		if scope, ok := strings.CutPrefix(p, FreePrefix); ok {
			p = FreePrefix + strings.TrimPrefix(strings.TrimSpace(scope), "magpie/")
		}
		if p == "" {
			continue
		}
		if IsPattern(p) {
			if _, err := compileRule(p); err != nil {
				return nil, err
			}
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
			continue
		}
		if !slices.ContainsFunc(out, func(x string) bool { return !IsPattern(x) && strings.EqualFold(x, p) }) {
			out = append(out, p)
		}
	}
	return out, nil
}

// excludeMatcher reports whether entry e is excluded by any entry in excludes
// (exact case-insensitive provider/model id or compiled pattern rule).
func excludeMatcher(excludes []string) func(Entry) bool {
	if len(excludes) == 0 {
		return nil
	}
	var rules []rule
	var exact []string
	for _, raw := range excludes {
		p := strings.TrimPrefix(strings.TrimSpace(raw), "magpie/")
		if p == "" {
			continue
		}
		if IsPattern(p) {
			if r, err := compileRule(p); err == nil {
				rules = append(rules, r)
			}
		} else {
			exact = append(exact, p)
		}
	}
	if len(rules) == 0 && len(exact) == 0 {
		return nil
	}
	return func(e Entry) bool {
		for _, id := range exact {
			if strings.EqualFold(e.ID, id) {
				return true
			}
		}
		return slices.ContainsFunc(rules, func(r rule) bool { return r.takes(e) })
	}
}

// IsExcluded reports whether member id is excluded by g.Exclude (by exact
// case-insensitive match or pattern match against the member or its base
// provider/model id).
func (g Group) IsExcluded(id string) bool {
	if len(g.Exclude) == 0 || id == "" {
		return false
	}
	base, _ := MemberAccount(id)
	base, _ = MemberFast(base)
	base, _ = MemberEffort(base)
	for _, raw := range g.Exclude {
		p := strings.TrimPrefix(strings.TrimSpace(raw), "magpie/")
		if p == "" {
			continue
		}
		if IsPattern(p) {
			if PatternMatches(p, id) || (base != id && PatternMatches(p, base)) {
				return true
			}
			continue
		}
		if strings.EqualFold(id, p) || (base != id && strings.EqualFold(base, p)) {
			return true
		}
	}
	return false
}

// CleanPatterns are a group's patterns as they are kept: trimmed, each
// once, every one one magpie can read.
func CleanPatterns(in []string) ([]string, error) {
	var out []string
	for _, p := range in {
		p, err := CleanPattern(p)
		if err != nil {
			return nil, err
		}
		if p == "" || slices.Contains(out, p) {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

// NotPatternError is CleanPattern's error for a model's id typed where a
// pattern goes.
type NotPatternError struct{ ID string }

func (e NotPatternError) Error() string {
	return fmt.Sprintf("%q is a model's id, not a pattern: a pattern has a * in it, or starts with %s or %s", e.ID, RegexpPrefix, FreePrefix)
}

// CleanPattern is one pattern as a group keeps it: trimmed, a "magpie/"
// before the id taken off, as an agent lists magpie's models; "" for
// none. Its error is a NotPatternError for a model's id, else why
// magpie can't read it. The group editor asks it of what is typed
// (groups/patterns), so it reads a pattern as the gateway will.
func CleanPattern(p string) (string, error) {
	p = strings.TrimPrefix(strings.TrimSpace(p), "magpie/")
	if scope, ok := strings.CutPrefix(p, FreePrefix); ok {
		p = FreePrefix + strings.TrimPrefix(strings.TrimSpace(scope), "magpie/")
	}
	if p == "" {
		return "", nil
	}
	if !IsPattern(p) {
		return "", NotPatternError{p}
	}
	if _, err := compileRule(p); err != nil {
		return "", err
	}
	return p, nil
}

// PatternModels are the models served now one clean pattern matches, in
// the catalog's order, as a group's patterns find them (matchesIn).
func PatternModels(p string) []string {
	return matchesIn(providerEntries(), Group{Match: []string{p}})
}

// PatternMeant is, for a clean pattern that matches no model served now,
// the one its writer most likely meant, with the models that one
// matches: a pattern matches the whole provider/model id, so one written
// over a model's name ("glm*", "re:^glm"), a regular expression written
// as grep reads one, anywhere in the id ("re:glm", "re:claude-.*"), or
// one typed without its "re:" ("glm.*") matches nothing (justforlxz on
// X). "" when p matches a model, or none of those does. It is offered
// where a pattern is typed (groups/patterns, magpie group add) and
// beside one that matches nothing; a group's saved pattern is never
// read as it: what it matches stays what was written.
func PatternMeant(p string) (string, []string) {
	return patternMeantIn(providerEntries(), p)
}

func patternMeantIn(entries []Entry, p string) (string, []string) {
	if len(matchesIn(entries, Group{Match: []string{p}})) > 0 {
		return "", nil
	}
	free, scope := "", p
	if s, ok := strings.CutPrefix(p, FreePrefix); ok {
		free, scope = FreePrefix, strings.TrimSpace(s)
	}
	for _, alt := range meantForms(scope) {
		alt = free + alt
		if alt == p {
			continue
		}
		if _, err := compileRule(alt); err != nil {
			continue
		}
		if m := matchesIn(entries, Group{Match: []string{alt}}); len(m) > 0 {
			return alt, m
		}
	}
	return "", nil
}

// meantForms are the readings PatternMeant tries of a pattern's scope,
// the nearest first: a glob over a model's name, then a regular
// expression matched anywhere in the id but where it says ^ or $ (a ^
// before a name with no "/" in it is its start).
func meantForms(scope string) []string {
	var out []string
	re, isRe := strings.CutPrefix(scope, RegexpPrefix)
	if !isRe {
		if !strings.Contains(scope, "/") {
			out = append(out, "*/"+scope)
		}
		if !strings.ContainsAny(scope, `.^$\()[]|+?{}`) {
			return out
		}
		re = scope // a regular expression typed without its re:
	}
	re = strings.TrimSpace(re)
	start := strings.HasPrefix(re, "^")
	re = strings.TrimPrefix(re, "^")
	end := strings.HasSuffix(re, "$") && !strings.HasSuffix(re, `\$`)
	if end {
		re = strings.TrimSuffix(re, "$")
	}
	if re == "" {
		return out
	}
	if strings.Contains(re, "|") {
		re = "(?:" + re + ")"
	}
	tail := ".*"
	if end || strings.HasSuffix(re, ".*") {
		tail = ""
	}
	if start && !strings.Contains(re, "/") {
		out = append(out, RegexpPrefix+".*/"+re+tail)
	}
	lead := ".*"
	if start || strings.HasPrefix(re, ".*") {
		lead = ""
	}
	if !isRe || lead+tail != "" {
		out = append(out, RegexpPrefix+lead+re+tail)
	}
	return out
}

// PatternMatches reports whether a pattern matches a "provider/model" id.
// A free rule's scope is matched (FreePrefix): the flag is the model's,
// not its id's, and a caller asks this of a model the rule took.
func PatternMatches(pattern, id string) bool {
	if scope, free := strings.CutPrefix(pattern, FreePrefix); free {
		scope = strings.TrimSpace(scope)
		if scope == "" || strings.HasPrefix(scope, FreePrefix) {
			return false
		}
		pattern = scope
	}
	if !strings.HasPrefix(pattern, RegexpPrefix) && isASCIIString(pattern) && isASCIIString(id) {
		return asciiStarMatchFold(pattern, id)
	}
	r, err := compilePattern(pattern)
	return err == nil && r.MatchString(id)
}

// matchesIn are the models g's patterns match among entries — the models
// served now, never a group — in the catalog's order, but those the group
// names itself: a model named at an effort of its own is not matched again
// at the group's.
func matchesIn(entries []Entry, g Group) []string {
	if len(g.Match) == 0 {
		return nil
	}
	var res []rule
	for _, p := range g.Match {
		if r, err := compileRule(p); err == nil {
			res = append(res, r)
		}
	}
	named := map[string]bool{}
	for _, id := range g.Members {
		m, _ := memberEffortIn(entries, id)
		named[m] = true
	}
	excluded := excludeMatcher(g.Exclude)
	var out []string
	for _, e := range entries {
		if named[e.ID] || slices.Contains(out, e.ID) || (excluded != nil && excluded(e)) {
			continue
		}
		if slices.ContainsFunc(res, func(r rule) bool { return r.takes(e) }) {
			out = append(out, e.ID)
		}
	}
	return out
}

// withMatches is a stored group as it is read: the members its patterns
// match now after those it names (Matched says which they are), or in
// the order the user put them in (Placed).
func withMatches(entries []Entry, g Group) Group {
	if len(g.Match) == 0 {
		return g
	}
	g.Matched = matchesIn(entries, g)
	g.Members = placedIn(append(slices.Clone(g.Members), g.Matched...), g.Placed)
	return g
}

// AsRead is g as CheckGroup keeps it, read as the gateway reads its
// groups (groupsIn): the models its patterns match now among its
// members, after those it names or where the user placed them. A preview
// of where a draft's requests would go (groups/plan, groups/replay) is
// of this, or a pattern's models are left out of it while the gateway
// routes to them (Jiabubu on Discord).
func AsRead(g Group) Group {
	return withMatches(providerEntries(), g.own())
}

// placedIn are members in the order placed has them: those it names
// first, as it has them, then the rest in their own order — a model a
// pattern matches since it was placed, at the end. One placed that isn't
// a member now is left out.
func placedIn(members, placed []string) []string {
	if len(placed) == 0 {
		return members
	}
	in := make(map[string]bool, len(members))
	for _, m := range members {
		in[m] = true
	}
	out := make([]string, 0, len(members))
	for _, p := range placed {
		if in[p] {
			out = append(out, p)
			delete(in, p)
		}
	}
	for _, m := range members {
		if in[m] {
			out = append(out, m)
			delete(in, m)
		}
	}
	return out
}

// away reports whether id is a model one of g's patterns takes that isn't
// here now: no provider here serves it, as when the group was made on
// another computer with a provider this one hasn't (NG_shiyu on X), or
// its provider is switched off for a while. It is no member (Matched),
// so requests pass it over, and what the group says of it, a rule, a
// weight, its place, stays for when it is here. A model g names itself
// is none: that one is a member, here or not. A free rule's scope decides
// (PatternMatches): whether a model not here is free, nothing here knows.
func (g *Group) away(entries []Entry, id string) bool {
	if len(g.Match) == 0 || id == "" || IsGroupRef(id) || IsPattern(id) || g.IsExcluded(id) {
		return false
	}
	if _, acct := MemberAccount(id); acct != "" {
		return false
	}
	if _, effort := memberEffortIn(entries, id); effort != "" {
		return false // a pattern's model goes at the group's reasoning
	}
	if slices.ContainsFunc(entries, func(e Entry) bool { return e.ID == id }) {
		return false // here, and its patterns don't take it
	}
	for _, m := range g.Members {
		if named, _ := memberEffortIn(entries, m); named == id {
			return false // named at a reasoning of its own (matchesIn)
		}
	}
	return slices.ContainsFunc(g.Match, func(p string) bool { return PatternMatches(p, id) })
}

// holds reports whether what g says of id is kept: id is a member, or a
// model of its patterns' that is away.
func (g *Group) holds(entries []Entry, id string) bool {
	return slices.Contains(g.Members, id) || g.away(entries, id)
}

// placedAway is order with the ids of before that are away put back, each
// after the one it followed there: an order saved where a pattern's model
// isn't here keeps that model's place. order as it is when none is.
func placedAway(order, members, before []string, away func(string) bool) []string {
	if !slices.ContainsFunc(before, away) {
		return order
	}
	if order == nil {
		order = members
	}
	out, at := slices.Clone(order), 0
	for _, id := range before {
		if i := slices.Index(out, id); i >= 0 {
			at = i + 1
		} else if away(id) {
			out = slices.Insert(out, at, id)
			at++
		}
	}
	return out
}

// placedOver is the Placed a group is saved with: its members (named
// first, then the matched) in the order placed before (the caller's, or
// the one stored), with those the caller names (given) put in the places
// those have, in the caller's order. So the named are reordered as the
// caller says and the pattern's stay where they were placed; a model
// named since goes after the last one named, one matched since last.
// nil when that is the members' own order.
func placedOver(members, before, given []string) []string {
	if len(before) == 0 {
		return nil
	}
	sent := map[string]bool{}
	var order []string
	for _, m := range given {
		if !sent[m] && slices.Contains(members, m) {
			sent[m] = true
			order = append(order, m)
		}
	}
	var seq []string
	for _, m := range before {
		if slices.Contains(members, m) && !slices.Contains(seq, m) {
			seq = append(seq, m)
		}
	}
	for _, m := range order {
		if !slices.Contains(seq, m) {
			at := len(seq)
			for at > 0 && !sent[seq[at-1]] {
				at--
			}
			seq = slices.Insert(seq, at, m)
		}
	}
	seq = placedIn(members, seq)
	for i, j := 0, 0; i < len(seq); i++ {
		if sent[seq[i]] {
			seq[i] = order[j]
			j++
		}
	}
	if slices.Equal(seq, members) {
		return nil
	}
	return seq
}

// ownMembers are the members a group names itself and its patterns, from a
// group as it was read: the members its patterns matched (Matched) are
// left out, so that saving a group never writes today's matches into it,
// and a pattern typed among the members is taken as one.
func ownMembers(g Group) (members, match []string) {
	match = slices.Clone(g.Match)
	for _, m := range g.Members {
		switch m = strings.TrimSpace(m); {
		case slices.Contains(g.Matched, m):
		case IsPattern(m):
			match = append(match, m)
		default:
			members = append(members, m)
		}
	}
	return members, match
}

// stored is the group as providers.json keeps it: without what its
// patterns matched when it was read.
func (g Group) stored() Group {
	if len(g.Matched) == 0 {
		return g
	}
	g.Members = slices.DeleteFunc(slices.Clone(g.Members), func(m string) bool { return slices.Contains(g.Matched, m) })
	g.Matched = nil
	return g
}

// PatternHit is one of a group's patterns and how many of the models
// served now it matches.
type PatternHit struct {
	Pattern string `json:"pattern"`
	Models  int    `json:"models"`
	// Meant is, for one that matches nothing, the pattern its writer most
	// likely meant (PatternMeant), when that one matches a model
	Meant string `json:"meant,omitempty"`
}

// PatternHits are the group's patterns, each with the number of models it
// matches now — those the group names itself as well — so that one that
// matches nothing is said, not left an empty group.
func PatternHits(g Group) []PatternHit {
	if len(g.Match) == 0 {
		return nil
	}
	entries := providerEntries()
	out := make([]PatternHit, 0, len(g.Match))
	for _, p := range g.Match {
		h := PatternHit{Pattern: p}
		if r, err := compileRule(p); err == nil {
			for _, e := range entries {
				if r.takes(e) {
					h.Models++
				}
			}
			if h.Models == 0 {
				h.Meant, _ = patternMeantIn(entries, p)
			}
		}
		out = append(out, h)
	}
	return out
}
