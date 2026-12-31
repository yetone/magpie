package redact

import (
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// A value masked once is masked again wherever it is in a request, as it
// is, whatever is around it. The rules find a value by what is around it
// (DB_PASSWORD=, a bound an email may not touch), and the vendor answers
// about a placeholder in words of its own: "the password is {{SECRET_…}}",
// "write to {{EMAIL_…}}.". The agent reads the value there (Restore), and
// on the next turn that text comes back in the history, where no rule
// matches it. Matched as known, it goes as the same placeholder again.
//
// What is known is what values holds (in memory only, bounded by
// maxValues): the values of the placeholders made since magpie started,
// for every request alike, since a placeholder is the same for the same
// value whichever conversation it is in.

// minKnown is the shortest value matched as known. Shorter ones (a
// password of three letters in a URL, which the rule takes from its
// user:password@) would turn up all over ordinary text; 8 is what the rule
// for a password in an assignment asks of its value.
const minKnown = 8

type knownValue struct{ v, p, kind string }

// knower is the finder that found a known value, apart from the placeholder
// it happened to get: a plugin's value is not the local model's (MinScore
// and the model's secret checks don't apply to it), and a built-in kind
// shared with a plugin keeps its own switches whichever finder's value it
// is.
type knower uint8

const (
	knownByUnknown knower = iota
	knownByRule
	knownByYours
	knownByPlugin
	knownByModel
)

func (k knower) byName() string {
	switch k {
	case knownByRule:
		return ByRule
	case knownByYours:
		return ByYours
	case knownByPlugin:
		return ByPlugin
	case knownByModel:
		return ByModel
	}
	return ""
}

func knowerFromBy(by string) (knower, bool) {
	switch by {
	case ByRule:
		return knownByRule, true
	case ByYours:
		return knownByYours, true
	case ByPlugin:
		return knownByPlugin, true
	case ByModel:
		return knownByModel, true
	}
	return knownByUnknown, false
}

// knownSource records one finder's span for a known value. Keeping the
// kind apart from the placeholder's kind matters when two finders took the
// same value under different labels: each switch still governs only what
// it actually found.
type knownSource struct {
	kind  string
	cat   string
	by    knower
	score float64
}

var (
	// known are the values matched as known, by their first minKnown
	// bytes; guarded by mu, as values is
	known = map[string][]knownValue{}
	// crowded are those of a start more than knownFew of them have, by it,
	// in place of known's list (crowded.go)
	crowded = map[string]*crowd{}
	// sources are the finders of each known value, by value; a value with
	// no entry (remembered from a sent cache of an earlier build) is
	// covered by coversKind as before. Guarded by mu.
	sources = map[string][]knownSource{}
	// knownBits has a bit for the first four bytes of each known value, so
	// most places in a text are passed over without a map lookup
	knownBits [1 << 14]uint64
	// knownGen changes whenever known does, with mu held; what Scrub
	// remembers is good only at the knownGen it was made at
	knownGen atomic.Uint64
)

// knownTried, set by a test, is told how many values and forks of a crowd
// were gone through to add a value, or for a text.
var knownTried func(n int)

func gram(s string, i int) uint32 {
	g := uint32(s[i]) | uint32(s[i+1])<<8 | uint32(s[i+2])<<16 | uint32(s[i+3])<<24
	return (g * 2654435761) >> 12 // 20 bits
}

// addKnown adds the value of placeholder p; called with mu held. The
// user's own words are left to Options.Words, which match them anywhere
// already, and are only as long as two letters.
func addKnown(p, v string) {
	kind := kindOf(p)
	if kind == "TERM" || len(v) < minKnown {
		return
	}
	head, k := v[:minKnown], knownValue{v, p, kind}
	if c := crowded[head]; c != nil {
		changed, tried := c.add(k)
		if changed {
			knownGen.Add(1)
		}
		if knownTried != nil {
			knownTried(tried)
		}
		return
	}
	few := known[head]
	if knownTried != nil {
		knownTried(len(few))
	}
	for i := range few {
		if few[i].v == v {
			if few[i].better(k) {
				knownGen.Add(1)
			}
			return
		}
	}
	if few = append(few, k); len(few) > knownFew {
		crowded[head] = newCrowd(few)
		delete(known, head)
	} else {
		known[head] = few
	}
	g := gram(v, 0)
	knownBits[g/64] |= 1 << (g % 64)
	knownGen.Add(1)
}

// reindexKnown makes known again from values, after some were let go;
// called with mu held.
func reindexKnown() {
	known = map[string][]knownValue{}
	crowded = map[string]*crowd{}
	knownBits = [1 << 14]uint64{}
	knownGen.Add(1)
	for p, v := range values {
		addKnown(p, v)
	}
}

// kindOf is the kind in a placeholder: SECRET of {{SECRET_abcdefgh}}, or
// a made-up key's (shape.go); called with mu held.
func kindOf(p string) string {
	if k, ok := shapes[p]; ok {
		return k
	}
	if i := strings.LastIndexByte(p, '_'); i > 2 {
		return p[2:i]
	}
	return ""
}

// kindCats are the categories each kind of personal data is found under
// (Options.covers): a user name is under both home folders and user@host.
// A kind not in it is a secret's, the user's rules' among them.
var kindCats = func() map[string][]string {
	m := map[string][]string{}
	for _, r := range rules {
		kinds := r.groups
		if len(kinds) == 0 {
			kinds = []string{r.kind}
		}
		for _, k := range kinds {
			if r.cat != "" && !slices.Contains(m[k], r.cat) {
				m[k] = append(m[k], r.cat)
			}
		}
	}
	// and the model's: a name it found is personal data, not a secret
	for _, k := range modelKinds {
		if c := modelCat(k); c != "" && !slices.Contains(m[k], c) {
			m[k] = append(m[k], c)
		}
	}
	return m
}()

// secretKinds are the built-in rules' kinds that are secrets (no
// category): a plugin that shares one of their labels can't turn them off.
var secretKinds = func() map[string]bool {
	m := map[string]bool{}
	for _, r := range rules {
		if r.cat != "" {
			continue
		}
		kinds := r.groups
		if len(kinds) == 0 {
			kinds = []string{r.kind}
		}
		for _, k := range kinds {
			m[k] = true
		}
	}
	return m
}()

// coversKind says o masks a known value of kind: a personal one when one
// of the categories it is found under is on, any other when o masks
// secrets. A kind the built-in rules know stays on while its own category
// is on, whatever a plugin does with the same label.
func (o Options) coversKind(kind string) bool {
	cats, ok := kindCats[kind]
	for _, c := range cats {
		if o.covers(c) {
			return true
		}
	}
	if secretKinds[kind] {
		return o.Secrets
	}
	plugin := false
	for _, pk := range o.PluginKinds {
		if pk.Kind != kind {
			continue
		}
		plugin = true
		if !pk.Off && o.covers(pk.Cat) {
			return true
		}
	}
	return !ok && !plugin && o.Secrets
}

// coversRuleKind says o masks a known value a built-in or the user's rule
// found as kind: its own categories when it is a personal kind, secrets
// otherwise. A plugin that shares the label has no say in it.
func (o Options) coversRuleKind(kind string) bool {
	if cats, ok := kindCats[kind]; ok {
		for _, c := range cats {
			if o.covers(c) {
				return true
			}
		}
		return false
	}
	return o.Secrets
}

// coversPluginSource says the exact pack category that found a known
// value is still on. A different pack with the same label has no say.
func (o Options) coversPluginSource(src knownSource) bool {
	if src.cat == "" {
		// A cache written before categories were kept cannot name the pack
		// that found this value. While personal data is on, keep hiding it
		// instead of releasing it because a same-label pack is off.
		return o.Personal
	}
	for _, pk := range o.PluginKinds {
		if pk.Kind == src.kind && pk.Cat == src.cat && !pk.Off && o.covers(pk.Cat) {
			return true
		}
	}
	return false
}

// knownPick is the active finder a known value is replayed as. Block wins
// over a normal mask, which wins over Warn, so one finder's Warn can never
// let another active finder's value through.
type knownPick struct {
	v, kind, cat string
	rank         int
	by           knower
	score        float64
}

func (o Options) knownRank(kind string) int {
	switch o.Actions[kind] {
	case Block:
		return 2
	case Warn:
		return 0
	default:
		return 1
	}
}

// knownPickBetter orders active sources deterministically: stronger
// action first, then the kind addKnown chose as canonical while active,
// then explicit finders over the model, then kind, category and score.
func knownPickBetter(a, b knownPick, primary string) bool {
	if a.rank != b.rank {
		return a.rank > b.rank
	}
	ap, bp := a.kind == primary, b.kind == primary
	if ap != bp {
		return ap
	}
	if a.kind != b.kind {
		return a.kind < b.kind
	}
	if a.by != b.by {
		return knownSourceOrder(a.by) > knownSourceOrder(b.by)
	}
	if a.cat != b.cat {
		return a.cat < b.cat
	}
	return a.score > b.score
}

// knownSourceOrder prefers an explicit finder over the local model's
// guesses when both remember the same value under the same kind: a user's
// rule, a rule pack, then magpie's own rule. The model's source is still
// used when it alone remains active.
func knownSourceOrder(by knower) int {
	switch by {
	case knownByYours:
		return 4
	case knownByPlugin:
		return 3
	case knownByRule:
		return 2
	case knownByModel:
		return 1
	default:
		return 0
	}
}

// hasPluginKind says any pack, on or off, declares kind.
func (o Options) hasPluginKind(kind string) bool {
	for _, pk := range o.PluginKinds {
		if pk.Kind == kind {
			return true
		}
	}
	return false
}

// unsourcedPluginKind says kind is a rule pack's label rather than a
// built-in rule's, and we no longer know which pack found its value.
func (o Options) unsourcedPluginKind(kind string) bool {
	if _, ok := kindCats[kind]; ok || secretKinds[kind] {
		return false
	}
	return o.hasPluginKind(kind)
}

// coversUnsourcedKind is coversKind for a value remembered without a
// source. A rule pack's old value stays hidden while personal data is on,
// whichever same-label pack switch is off now.
func (o Options) coversUnsourcedKind(kind string) bool {
	if o.unsourcedPluginKind(kind) {
		return o.Personal
	}
	return o.coversKind(kind)
}

// pickKnown chooses the source a known value is masked as. A built-in
// rule's and a plugin's don't borrow each other's switches; a user
// rule's follows Secrets; and only a value the model found follows the
// model's score and secret checks.
func (o Options) pickKnown(s string, i int, k knownValue, srcs []knownSource, sourced bool) (knownPick, bool) {
	if !sourced {
		if !o.coversUnsourcedKind(k.kind) || k.kind == "PASSWORD" && !passwordAt(s, i, i+len(k.v)) {
			return knownPick{}, false
		}
		by := knownByUnknown
		if o.unsourcedPluginKind(k.kind) {
			by = knownByPlugin
		}
		return knownPick{v: k.v, kind: k.kind, rank: o.knownRank(k.kind), by: by}, true
	}
	var best knownPick
	ok := false
	for _, src := range srcs {
		active := false
		switch src.by {
		case knownByRule:
			active = o.coversRuleKind(src.kind)
		case knownByYours:
			active = o.Secrets
		case knownByPlugin:
			active = o.coversPluginSource(src)
		case knownByModel:
			active = o.coversModelSource(s, i, k, src)
		}
		if !active {
			continue
		}
		// Discard an old false hit before ranking: another finder may
		// explicitly mask this same value under a different label.
		if src.kind == "PASSWORD" && src.by != knownByYours && src.by != knownByPlugin && !passwordAt(s, i, i+len(k.v)) {
			continue
		}
		p := knownPick{v: k.v, kind: src.kind, cat: src.cat, rank: o.knownRank(src.kind), by: src.by, score: src.score}
		if !ok || knownPickBetter(p, best, k.kind) {
			best, ok = p, true
		}
	}
	return best, ok
}

// coversModelSource is coversKnown for a value the local model found at
// src.score, under the switch of what it called it.
func (o Options) coversModelSource(s string, i int, k knownValue, src knownSource) bool {
	if !o.covers(modelCat(src.kind)) {
		return false
	}
	sc := src.score
	if !AtLeast(sc, o.MinScore) {
		return false
	}
	if sc < ruleFound && src.kind == "SECRET" && wordsOnly(k.v) && !assignedSecret(s, i) {
		// words the model alone took for a secret, as modelFits
		// lets go now: what a magpie before it had remembered
		// (drizzle-orm, dniray on Discord, v0.1.1976)
		return false
	}
	if sc < ruleFound && src.kind == "SECRET" && codeName(k.v) && !credentialAt(s, i) {
		// a name in code the model alone took for a secret, as
		// modelFits lets go: Fail2Ban, masked once (as a flag's
		// value, or by a magpie before codeName took it) went as
		// {{SECRET_…}} wherever the user wrote it after (Eiv92wa
		// on X)
		return false
	}
	if sc < ruleFound && src.kind == "SECRET" && fileMode(k.v) {
		// a listing's mode, as modelTakes lets go: a magpie before it
		// had drwxr-xr-x@ masked in every ls -la (DeepStock, #11458)
		return false
	}
	return true
}

// pluginPersonalKind says kind names personal data from a rule pack,
// including a custom label no built-in rule knows. A built-in secret's
// label keeps its secret treatment even if a pack declares the same one.
func (o Options) pluginPersonalKind(kind string) bool {
	if _, ok := kindCats[kind]; ok {
		return true
	}
	if secretKinds[kind] || kind == "TERM" {
		return false
	}
	for _, pk := range o.PluginKinds {
		if pk.Kind == kind {
			return true
		}
	}
	return false
}

// A value the model alone found is known at the score it had: it is
// masked again as known only while the user's slider (Options.MinScore)
// is at or below that. Moving the slider up did nothing to what the model
// had found at a lower score, until magpie started again ("即使把匹配拉到
// 0.95，也是一样行为", _kaichen on X, 10-28). One any other finder found
// (a rule, the user's words or rules) is known whatever the slider says,
// as it was.

// ruleFound is a value's score where no model found it.
const ruleFound = 2

// AtLeast says whether a score reaches the slider's. A model in a plugin
// may answer any number from 0 to 1, held as it was given until its finds
// are read back from their file, which has a float32 of it
// (internal/pii/cache.go): 0.9 is 0.8999999761581421 then, under a slider
// at 0.9 that masked it before the restart (#12081). Both are compared as
// the file holds them, so the same digits are the same score either way.
func AtLeast(score, slider float64) bool { return float32(score) >= float32(slider) }

// scores are the values found, with the model's best score for each
// (ruleFound where anything else found it); guarded by mu.
var scores = map[string]float64{}

// addKnownSourceLocked records one finder's claim on v. mu is held.
func addKnownSourceLocked(v string, src knownSource) {
	more := sources[v]
	for j := range more {
		if more[j].by == src.by && more[j].kind == src.kind && more[j].cat == src.cat {
			if src.score > more[j].score {
				more[j].score = src.score
			}
			return
		}
	}
	// v is a cut of the text it was found in: a clone is kept as the key
	// (a map assignment rewrites the key too), so the whole text is not
	// held for as long as the value is known (#9996)
	sources[strings.Clone(v)] = append(more, src)
}

// noteScores keeps what found's values in s were found at.
func noteScores(s string, found []span) {
	if len(found) == 0 {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if len(scores) >= maxValues {
		// forgotten, a value is known whatever the slider says, as all
		// were before
		scores = map[string]float64{}
	}
	if len(sources) > 2*maxValues {
		live := make(map[string]struct{}, len(values))
		for _, v := range values {
			live[v] = struct{}{}
		}
		for v := range sources {
			if _, ok := live[v]; !ok {
				delete(sources, v)
			}
		}
	}
	for _, f := range found {
		if f.by == ByKnown || f.end-f.start < minKnown {
			continue
		}
		v, sc := s[f.start:f.end], float64(ruleFound)
		if f.by == ByModel && f.score > 0 {
			sc = f.score
		}
		if old, ok := scores[v]; !ok || sc > old {
			// v is a cut of s, the text the value was found in: a clone
			// is kept as the key, so the whole text is not held for as
			// long as the score is (#9996)
			scores[strings.Clone(v)] = sc
		}
		var by knower
		switch f.by {
		case ByRule, ByYours:
			if f.by == ByRule {
				by = knownByRule
			} else {
				by = knownByYours
			}
		case ByPlugin:
			by = knownByPlugin
		case ByModel:
			by = knownByModel
		default:
			continue
		}
		score := f.score
		if by == knownByModel && score <= 0 {
			score = ruleFound
		}
		addKnownSourceLocked(v, knownSource{kind: f.kind, cat: f.cat, by: by, score: score})
	}
}

// knownSpans are where s has a known value o masks (coversKind). Where two
// start at the same place, the longer; one that starts inside another and
// runs on past it is there too, for apply to mask what it has past the
// first (pastUsers). The scan once went on from the end of each value it
// met, so such a value was never found: LisonFan's domain, known from
// their rule's hits, hid the token known as "cn/2dP9…" in
// https://aaa.com.cn/2dP9…vud/, and the token went as written whenever the
// domain did not (#8552, xMopf7RF on X).
func knownSpans(s string, o Options) []span {
	if !o.Secrets && !o.Personal || len(s) < minKnown {
		return nil
	}
	mu.RLock()
	defer mu.RUnlock()
	if len(known) == 0 && len(crowded) == 0 {
		return nil
	}
	var out []span
	var near []knownValue // a crowd's values that may be at i
	tried := 0
	end := 0 // where the values found so far end
	for i := 0; i+minKnown <= len(s); i++ {
		if g := gram(s, i); knownBits[g/64]&(1<<(g%64)) == 0 {
			continue
		}
		var best *knownPick
		head := s[i : i+minKnown]
		here := known[head]
		if c := crowded[head]; c != nil {
			var n int
			near, n = c.startOf(s[i:], near[:0])
			here, tried = near, tried+n
		}
		for _, k := range here {
			tried++
			if !strings.HasPrefix(s[i:], k.v) {
				continue
			}
			srcs, sourced := sources[k.v]
			pick, ok := o.pickKnown(s, i, k, srcs, sourced)
			if !ok {
				continue
			}
			if !sourced {
				sc, scored := scores[k.v]
				if scored && !AtLeast(sc, o.MinScore) {
					continue // the model's alone, under the slider
				}
				if scored && sc < ruleFound && k.kind == "SECRET" && wordsOnly(k.v) && !assignedSecret(s, i) {
					continue
				}
				if scored && sc < ruleFound && k.kind == "SECRET" && codeName(k.v) && !credentialAt(s, i) {
					continue
				}
				if scored && sc < ruleFound && k.kind == "SECRET" && fileMode(k.v) {
					continue
				}
			}
			if best != nil && len(k.v) <= len(best.v) || !standsAlone(pick.kind, s, i, i+len(k.v)) {
				continue
			}
			if pick.cat == "" && pick.by != knownByPlugin && pick.by != knownByYours && packageAt(s, i, i+len(k.v)) {
				// the module an import loads, a manifest's dependency:
				// what masked it before had taken a package's name for a
				// secret (dniray, v0.1.1965)
				continue
			}
			next := pick
			best = &next
		}
		if best != nil && i+len(best.v) > end {
			out = append(out, span{i, i + len(best.v), best.kind, ByKnown, best.score, false, best.by, best.cat})
			end = i + len(best.v)
		}
	}
	if knownTried != nil {
		knownTried(tried)
	}
	return out
}

// standsAlone says s[a:b] is the known value itself, not a piece of a
// longer one: a number with no letter or digit beside it (as the rules
// take one: 9f13800138000abc is a hash's piece), an email that is not part
// of a longer address (though a full stop may end the sentence after it),
// a secret with no letter or digit against it (twelve hex digits a rule of
// the user's took are also in the middle of a hash).
func standsAlone(kind, s string, a, b int) bool {
	before, after := byte(0), byte(0)
	if a > 0 && !afterEscape(s, a) {
		before = s[a-1]
	}
	if b < len(s) {
		after = s[b]
	}
	is := func(c byte, set string) bool { return c != 0 && strings.IndexByte(set, c) >= 0 }
	switch kind {
	case "PHONE", "BANK_CARD", "ID_CARD", "IBAN", "SSN", "PASSPORT", "SERIAL":
		return !is(before, alnum) && !is(after, alnum)
	case "USCC":
		return !is(before, tokenCh) && !is(after, tokenCh)
	case "IP", "MAC":
		// not a piece of a longer address or a version: 1.2.3.45, 1.2.3.4.5
		if is(before, alnum+".:") || is(after, alnum+":") {
			return false
		}
		return after != '.' || b+1 >= len(s) || !is(s[b+1], digits)
	case "USERNAME":
		return nameAlone(s, a, b)
	case "EMAIL":
		if is(before, alnum+"._%+-") || is(after, alnum+"_%+") {
			return false
		}
		// a.b@c.com.cn is another address; a.b@c.com. ends a sentence
		return !is(after, ".-") || b+1 >= len(s) || !is(s[b+1], alnum)
	}
	return !(is(before, alnum) && is(s[a], alnum)) && !(is(after, alnum) && is(s[b-1], alnum))
}

// A text sent before goes again as it went: the model's finds in it and
// the known values found in it the first time it was masked for a route
// are the ones masked in it there from then on. A value that became known
// since is masked in new text only, and so is one the model found in the
// text only since.
//
// An agent sends its whole conversation on every turn, and a vendor
// caches it by its bytes up to a mark (Anthropic's cache_control, the
// prefix OpenAI and DeepSeek cache on their own). A value found by a rule
// in a turn's tool output became known, and the next turn masked it again
// in the system prompt and every earlier message that had it as written:
// the prefix changed at its first block, and a 400K-token conversation was
// written to the cache whole instead of read (audie on Discord: cache_read
// 0 and cache_write 412,081 to 426,782 on four turns, ten seconds apart).
// The local model did the same: a tool's output it hadn't read in the
// request's wait (masking's defaultWait, pii.Partial) went with the rules'
// masking alone, and the next turn, the model having read it, masked a
// name in it, so everything from that message on was a new prompt to the
// vendor (vvrfxyz on X: dsh's cache hits fell with masking on; replayed
// on a Linux CPU, 12% of the history resent was rewritten).
//
// Masking it there keeps nothing from the vendor: the text went to it as
// written. That holds only where it went, so what is remembered is kept
// by Route, the providers the request could reach: on another route (the
// user picked another model, a provider of its own) the text is masked
// with what is known and found now. Within a route of several providers
// (fallbacks, a routing group's members) the text goes to a member that
// may not have had it, in the form any of them could have been sent it
// the first time. A request with no route (a search's query, an
// embedding's input: nothing a vendor caches) keeps the known values it
// first went with, and has the model's finds of now.
//
// What is remembered is a hash of the route, the text and of what o
// covers, keyed by the placeholders' key, and the places masked in it;
// nothing of a value. It is kept on disk too (sent_file.go), so a restart
// or an update sends a conversation going on as it went. A text no longer
// remembered (sentEntries) is masked with what is known and found then; a
// change to what o covers (a kind turned on, the model's threshold, the
// model itself) is another text.
const sentEntries = 1 << 17 // a text's model finds and its known values are two

// What sentSpans remembers of a text: the model's finds in it, the
// known values in it, or the known values in a text of a turn the vendor
// signed where magpie had put them back (putBackAt). sentRestored is a
// value put back where it was (putback.go), and sentSignedAsBefore a
// signed text that goes as magpie sent it before put-backs were kept
// (maskSigned), each with no places.
const (
	sentModel byte = iota + 1
	sentKnown
	sentSigned
	sentRestored
	sentSignedAsBefore
)

var sentMemo struct {
	sync.Mutex
	cur, old sentGen
}

// sentKey is the first half of a text's keyed hash. 128 bits keep the
// texts remembered (2^18 at most) apart as well as 256 do, and a text
// with nothing masked is held in those 16 bytes and no more (hashTable).
type sentKey [16]byte

// sentPlace is a span as the memo keeps it: 24 bytes where a span is 64,
// its kind and finder's name an index into sentNames.
type sentPlace struct {
	start, end uint32
	score      float64
	kind, by   uint16
	cat        uint16
	bare       bool
}

// sentNames are the kinds and finders' names the memo's places name,
// each once; held with sentMemo. They are few (magpie's kinds, the
// user's own rules' and the finders), and never let go: a generation
// kept anywhere names them by index.
var sentNames struct {
	list []string
	at   map[string]uint16
}

// sentName is name's index in sentNames, false when it has no room left.
func sentName(name string) (uint16, bool) {
	if i, ok := sentNames.at[name]; ok {
		return i, true
	}
	if len(sentNames.list) > math.MaxUint16 {
		return 0, false
	}
	if sentNames.at == nil {
		sentNames.at = make(map[string]uint16)
	}
	i := uint16(len(sentNames.list))
	sentNames.list = append(sentNames.list, name)
	sentNames.at[name] = i
	return i, true
}

// sentGen is one generation of the memo. Nine texts in ten have nothing
// masked in them; their value is 0. Text v's places are, else,
// places[at[v-1]:at[v]], every text's in one slice: no slice of its own a
// text, and no map value of a slice's 24 bytes.
type sentGen struct {
	texts  hashTable
	at     []uint32
	places []sentPlace
}

// get is k's places: false when k is not in g; none for a text with
// nothing masked. They are g's own, not to be written.
func (g *sentGen) get(k sentKey) ([]sentPlace, bool) {
	v, ok := g.texts.get(k)
	return g.placesOf(v), ok
}

// placesOf is the places of the text whose value is v.
func (g *sentGen) placesOf(v uint32) []sentPlace {
	if v == 0 {
		return nil
	}
	return g.places[g.at[v-1]:g.at[v]]
}

// put remembers k's places, copied; false when g has no room for them.
func (g *sentGen) put(k sentKey, pl []sentPlace) bool {
	v, ok := g.keep(pl)
	if ok {
		g.texts.put(k, v)
	}
	return ok
}

// keep copies the places of a text and gives its value; false when g has
// no room for them.
func (g *sentGen) keep(pl []sentPlace) (uint32, bool) {
	if len(pl) == 0 {
		return 0, true
	}
	if uint64(len(g.places))+uint64(len(pl)) > math.MaxUint32 || len(g.at) >= math.MaxUint32 {
		return 0, false
	}
	if len(g.at) == 0 {
		g.at = append(g.at, 0)
	}
	g.places = append(g.places, pl...)
	g.at = append(g.at, uint32(len(g.places)))
	return uint32(len(g.at) - 1), true
}

// sentPlaces is sp as the memo keeps it; false when a span can't be kept
// so (a place past 4 GB, no room for a name), and the text isn't
// remembered. Called with sentMemo held.
func sentPlaces(sp []span) ([]sentPlace, bool) {
	if len(sp) == 0 {
		return nil, true
	}
	pl := make([]sentPlace, len(sp))
	for i, s := range sp {
		if s.start < 0 || s.end < s.start || uint64(s.end) > math.MaxUint32 {
			return nil, false
		}
		kind, ok := sentName(s.kind)
		if !ok {
			return nil, false
		}
		by, ok := sentName(s.by)
		if !ok {
			return nil, false
		}
		cat, ok := sentName(s.cat)
		if !ok {
			return nil, false
		}
		pl[i] = sentPlace{start: uint32(s.start), end: uint32(s.end), score: s.score, kind: kind, by: by, cat: cat, bare: s.bare}
	}
	return pl, true
}

// sentSpansOf is pl as spans, a slice of the caller's own. Called with
// sentMemo held.
func sentSpansOf(pl []sentPlace) []span {
	if len(pl) == 0 {
		return nil
	}
	sp := make([]span, len(pl))
	for i, p := range pl {
		sp[i] = span{start: int(p.start), end: int(p.end), kind: sentNames.list[p.kind], by: sentNames.list[p.by], score: p.score, bare: p.bare, cat: sentNames.list[p.cat]}
	}
	return sp
}

// appendSentHeaderV2 is the header previous versions hashed. A text
// remembered by them stays reachable while this build adds no rule packs
// to what it masks.
func appendSentHeaderV2(b []byte, what byte, o Options) []byte {
	b = strconv.AppendInt(b, int64(what), 10)
	b = append(b, 0)
	b = strconv.AppendQuote(b, o.Route)
	b = append(b, 0)
	b = strconv.AppendBool(b, o.Secrets)
	b = append(b, 0)
	b = strconv.AppendBool(b, o.Personal)
	b = append(b, 0)
	if what == sentModel {
		b = strconv.AppendBool(b, o.Model != nil)
		b = append(b, 0)
		b = strconv.AppendBool(b, o.NamesByModel)
		b = append(b, 0)
		b = strconv.AppendFloat(b, o.MinScore, 'g', -1, 64)
		b = append(b, 0)
		b = strconv.AppendQuote(b, o.ModelGeneration)
		b = append(b, 0)
	}
	if len(o.Kinds) > 0 {
		kinds := make([]string, 0, len(o.Kinds))
		for k, on := range o.Kinds {
			if on {
				kinds = append(kinds, k+"=true")
			} else {
				kinds = append(kinds, k+"=false")
			}
		}
		slices.Sort(kinds)
		for i, kv := range kinds {
			if i > 0 {
				b = append(b, ',')
			}
			b = append(b, kv...)
		}
	}
	return append(b, 0)
}

func appendSentHeader(b []byte, what byte, o Options) []byte {
	b = strconv.AppendInt(b, int64(what), 10)
	b = append(b, 0)
	b = strconv.AppendQuote(b, o.Route)
	b = append(b, 0)
	b = strconv.AppendBool(b, o.Secrets)
	b = append(b, 0)
	b = strconv.AppendBool(b, o.Personal)
	b = append(b, 0)
	b = strconv.AppendBool(b, o.Model != nil)
	b = append(b, 0)
	b = strconv.AppendInt(b, int64(len(o.ExtraModels)), 10)
	b = append(b, 0)
	b = strconv.AppendBool(b, o.NamesByModel)
	b = append(b, 0)
	b = strconv.AppendFloat(b, o.MinScore, 'g', -1, 64)
	b = append(b, 0)
	b = strconv.AppendQuote(b, o.ModelGeneration)
	b = append(b, 0)
	kinds := slices.Sorted(maps.Keys(o.Kinds))
	b = strconv.AppendInt(b, int64(len(kinds)), 10)
	b = append(b, 0)
	for _, k := range kinds {
		b = strconv.AppendQuote(b, k)
		b = append(b, 0)
		b = strconv.AppendBool(b, o.Kinds[k])
		b = append(b, 0)
	}
	pks := slices.Clone(o.PluginKinds)
	slices.SortFunc(pks, func(a, b PluginKind) int {
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		if c := strings.Compare(a.Cat, b.Cat); c != 0 {
			return c
		}
		if a.Off == b.Off {
			return 0
		}
		if a.Off {
			return 1
		}
		return -1
	})
	b = strconv.AppendInt(b, int64(len(pks)), 10)
	b = append(b, 0)
	for _, pk := range pks {
		b = strconv.AppendQuote(b, pk.Kind)
		b = append(b, 0)
		b = strconv.AppendQuote(b, pk.Cat)
		b = append(b, 0)
		b = strconv.AppendBool(b, pk.Off)
		b = append(b, 0)
	}
	actions := slices.Sorted(maps.Keys(o.Actions))
	b = strconv.AppendInt(b, int64(len(actions)), 10)
	b = append(b, 0)
	for _, k := range actions {
		b = strconv.AppendQuote(b, k)
		b = append(b, 0)
		b = strconv.AppendQuote(b, o.Actions[k])
		b = append(b, 0)
	}
	catOn := slices.Sorted(maps.Keys(o.CatOn))
	b = strconv.AppendInt(b, int64(len(catOn)), 10)
	b = append(b, 0)
	for _, c := range catOn {
		b = strconv.AppendQuote(b, c)
		b = append(b, 0)
		b = strconv.AppendBool(b, o.CatOn[c])
		b = append(b, 0)
	}
	return b
}

// sentKnownStored keeps the finder that chose a known value's placeholder
// in the on-disk cache's by field, so a restart does not lose which switch
// governed it. Readers of sentKnown turn it back into ByKnown.
func sentKnownStored(sp []span) []span {
	out := make([]span, len(sp))
	for i, s := range sp {
		out[i] = s
		if s.by == ByKnown && s.origin != knownByUnknown {
			if by := s.origin.byName(); by != "" {
				out[i].by = by
			}
		}
	}
	return out
}

// restoreSentKnown turns a cached known value's stored finder back into
// its knownSource, so subsequent texts keep the same switch, including
// after a restart or when plugins share a label. It changes sp, which is
// the caller's own (sentSpansOf).
func restoreSentKnown(s string, o Options, sp []span) []span {
	if len(sp) == 0 {
		return sp
	}
	mu.Lock()
	defer mu.Unlock()
	for i, f := range sp {
		if f.start < 0 || f.end > len(s) || f.start > f.end {
			continue
		}
		v := s[f.start:f.end]
		if f.by == ByKnown {
			if f.cat != "" || o.unsourcedPluginKind(f.kind) {
				addKnownSourceLocked(v, knownSource{kind: f.kind, cat: f.cat, by: knownByPlugin, score: f.score})
				sp[i].origin = knownByPlugin
			}
			continue
		}
		by, ok := knowerFromBy(f.by)
		if !ok {
			continue
		}
		addKnownSourceLocked(v, knownSource{kind: f.kind, cat: f.cat, by: by, score: f.score})
		sp[i].by = ByKnown
		sp[i].origin = by
	}
	return sp
}

// sentKeyFor is s's key in sentMemo, by what is remembered of it and what
// o masks. The keys are kept on disk: what they are made of never changes.
func sentKeyFor(curKey []byte, s string, what byte, o Options, legacy bool) sentKey {
	k := o.keys
	if k == nil {
		k = takeKeys()
		defer giveKeys(k)
	}
	return k.sent(curKey, s, what, &o, legacy)
}

// sentLegacyHeaderSafe says an entry stored under the previous header may
// be reused. That header did not name rule packs: when none are configured,
// the spans it remembers are still the spans this build chooses. Actions
// only change how a chosen span is rendered, not where it is.
func sentLegacyHeaderSafe(o Options) bool {
	return len(o.PluginKinds) == 0 && len(o.ExtraModels) == 0 && len(o.CatOn) == 0
}

// sentPeek is what sentSpans has of s under what, if it has it, and
// nothing found for it when it hasn't: sentSpans then finds and keeps it.
// For a text with no legacy header (sentSigned, sentSignedAsBefore).
func sentPeek(what byte, s string, o Options) ([]span, bool) {
	if !o.Secrets && !o.Personal {
		return nil, false
	}
	sk := sentKeyFor(key(), s, what, o, false)
	sentMemo.Lock()
	loadSent()
	pl, ok := sentMemo.cur.get(sk)
	if !ok {
		if pl, ok = sentMemo.old.get(sk); ok {
			sentAdd(sk, pl) // still in use: kept past the next turnover
		}
	}
	sentMemo.Unlock()
	if !ok {
		return nil, false
	}
	sp := sentSpansOf(pl)
	if slices.ContainsFunc(sp, func(x span) bool { return x.end > len(s) || x.start > x.end }) {
		return nil, false
	}
	if what == sentSigned {
		sp = restoreSentKnown(s, o, sp)
	}
	return sp, true
}

// sentHad says s was masked under what by an earlier magpie: kept under
// the header of now or of before.
func sentHad(what byte, s string, o Options) bool {
	if !o.Secrets && !o.Personal || len(s) < minKnown {
		return false
	}
	curKey := key()
	keys := []sentKey{sentKeyFor(curKey, s, what, o, false)}
	if sentLegacyHeaderSafe(o) {
		keys = append(keys, sentKeyFor(curKey, s, what, o, true))
	}
	sentMemo.Lock()
	defer sentMemo.Unlock()
	loadSent()
	for _, k := range keys {
		if _, ok := sentMemo.cur.get(k); ok {
			return true
		}
		if _, ok := sentMemo.old.get(k); ok {
			return true
		}
	}
	return false
}

// sentMark keeps s under what, with no places.
func sentMark(what byte, s string, o Options) {
	sk := sentKeyFor(key(), s, what, o, false)
	sentMemo.Lock()
	defer sentMemo.Unlock()
	loadSent()
	if _, ok := sentMemo.cur.get(sk); !ok && sentAdd(sk, nil) {
		sentChanged(sk)
	}
}

// sentSpans is find()'s spans (modelSpans or knownSpans, as what says) for
// text going to a vendor: the same as the first time s was masked on
// o.Route under what o covers.
func sentSpans(what byte, s string, o Options, find func() []span) []span {
	knownOnes := what == sentKnown || what == sentSigned
	if !o.Secrets && !o.Personal || knownOnes && len(s) < minKnown {
		if knownOnes {
			return nil
		}
		return find()
	}
	if what == sentModel && ((o.Model == nil && len(o.ExtraModels) == 0) || o.Route == "") {
		// no model: nothing to remember. No route (a search's query, an
		// embedding's input, nothing a vendor caches): what the model
		// finds now, wherever it goes
		return find()
	}
	curKey := key()
	sk := sentKeyFor(curKey, s, what, o, false)
	sentMemo.Lock()
	loadSent()
	pl, ok := sentMemo.cur.get(sk)
	legacy := false
	if !ok {
		if pl, ok = sentMemo.old.get(sk); ok {
			sentAdd(sk, pl) // still in use: kept past the next turnover
		}
	}
	if !ok && what != sentSigned && sentLegacyHeaderSafe(o) {
		legacyKey := sentKeyFor(curKey, s, what, o, true)
		if pl, ok = sentMemo.cur.get(legacyKey); !ok {
			if pl, ok = sentMemo.old.get(legacyKey); ok {
				sentAdd(legacyKey, pl) // still in use
			}
		}
		if ok {
			legacy = true
		}
	}
	var sp []span
	if ok {
		sp = sentSpansOf(pl)
	}
	valid := ok && !slices.ContainsFunc(sp, func(x span) bool { return x.end > len(s) || x.start > x.end })
	if valid && legacy && !knownOnes {
		if _, exists := sentMemo.cur.get(sk); !exists && sentAdd(sk, pl) {
			sentChanged(sk)
		}
	}
	sentMemo.Unlock()
	if valid {
		if knownOnes {
			sp = restoreSentKnown(s, o, sp)
			if legacy {
				stored := sentKnownStored(sp)
				sentMemo.Lock()
				if _, exists := sentMemo.cur.get(sk); !exists {
					if npl, ok := sentPlaces(stored); ok && sentAdd(sk, npl) {
						sentChanged(sk)
					}
				}
				sentMemo.Unlock()
			}
		}
		return sp
	}
	sp = find()
	stored := sp
	if knownOnes {
		stored = sentKnownStored(sp)
	}
	sentMemo.Lock()
	if pl, ok := sentPlaces(stored); ok && sentAdd(sk, pl) {
		sentChanged(sk) // a text new to the file, written for the next start
	}
	sentMemo.Unlock()
	return sp
}

// sentAdd is called with sentMemo held. Two generations, as scrubMemo
// keeps: when the newer is full it becomes the older.
func sentAdd(k sentKey, pl []sentPlace) bool {
	if sentMemo.cur.texts.len() >= sentEntries {
		sentMemo.cur.texts.done()
		sentMemo.old, sentMemo.cur = sentMemo.cur, sentGen{}
	}
	return sentMemo.cur.put(k, pl)
}

// resetSent forgets the texts sent (a test starts from nothing).
func resetSent() {
	sentMemo.Lock()
	defer sentMemo.Unlock()
	sentMemo.cur, sentMemo.old = sentGen{}, sentGen{}
	sentFile.Lock()
	sentFile.fresh, sentFile.lost = nil, true // the file is written whole, without what was let go of
	sentFile.Unlock()
	resetKept()
	resetClean()
}
