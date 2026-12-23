package redact

import (
	"maps"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
)

// memoRules remembers what the rules found in a text. An agent sends
// its whole history on every turn, so without it every turn ran each rule
// over every message before it again: on a long Claude Code session, with
// masking on, most of magpie's CPU went to the rules' regexps (#4353). What
// they find in a text depends on the text, what o covers, the user's own
// rules and the day (dateOK: a date over a year ago can be a birthday),
// and on nothing a request changes, so it is kept by a hash of those. Only
// the hash and the places found are kept, nothing of a value. The shortest
// texts are kept too: a few letters take the rules a microsecond, which is
// ten look-ups, and most of a long chat's texts are short.
const ruleMemoEntries = 1 << 16

var ruleMemo struct {
	sync.Mutex
	cur, old ruleGen
}

// ruleGen is the texts of one generation. The rules find nothing in nearly
// all of them, so a text is only a number: 0 for nothing found, or one
// more than where in found its places are.
type ruleGen struct {
	texts map[ruleKey]uint32
	found [][]span
}

func (g *ruleGen) get(k ruleKey) ([]span, bool) {
	i, ok := g.texts[k]
	if i == 0 {
		return nil, ok
	}
	return g.found[i-1], true
}

func (g *ruleGen) put(k ruleKey, sp []span) {
	if len(sp) == 0 {
		g.texts[k] = 0
		return
	}
	g.found = append(g.found, sp)
	g.texts[k] = uint32(len(g.found))
}

// ruleRuns counts the texts the rules have run over (a test reads it).
var ruleRuns atomic.Uint64

// ruleKey is the first half of a text's hash: 128 bits, as a sentKey's,
// and for the same reason.
type ruleKey [16]byte

// memoRules gives what find does, from the memo where it can: read it, and
// change none of it.
func memoRules(s string, o Options, find func() []span) []span {
	if s == "" {
		return nil
	}
	keys := o.keys
	if keys == nil {
		keys = takeKeys()
		defer giveKeys(keys)
	}
	k := keys.rules(s, &o)
	ruleMemo.Lock()
	sp, ok := ruleMemo.cur.get(k)
	if !ok {
		if sp, ok = ruleMemo.old.get(k); ok {
			ruleAdd(k, sp) // still in use: kept past the next turnover
		}
	}
	ruleMemo.Unlock()
	if ok {
		return sp
	}
	sp = find()
	ruleMemo.Lock()
	ruleAdd(k, slices.Clip(slices.Clone(sp)))
	ruleMemo.Unlock()
	return sp
}

// ruleAdd is called with ruleMemo held. Two generations, as sentMemo
// keeps: when the newer is full it becomes the older.
func ruleAdd(k ruleKey, sp []span) {
	if ruleMemo.cur.texts == nil || len(ruleMemo.cur.texts) >= ruleMemoEntries {
		ruleMemo.old, ruleMemo.cur = ruleMemo.cur, ruleGen{texts: make(map[ruleKey]uint32)}
	}
	ruleMemo.cur.put(k, sp)
}

// appendRuleHeader is what a text's key in ruleMemo hashes before it: the
// day, what o covers and the user's own rules.
func appendRuleHeader(b []byte, day string, o *Options) []byte {
	b = append(b, day...)
	b = append(b, 0)
	b = strconv.AppendBool(b, o.Secrets)
	b = append(b, 0)
	b = strconv.AppendBool(b, o.Personal)
	b = append(b, 0)
	for _, k := range slices.Sorted(maps.Keys(o.Kinds)) {
		b = strconv.AppendQuote(b, k)
		b = append(b, '=')
		b = strconv.AppendBool(b, o.Kinds[k])
		b = append(b, ',')
	}
	b = append(b, 0)
	if o.Secrets {
		for _, r := range o.Rules {
			b = strconv.AppendQuote(b, r.Kind)
			b = append(b, ':')
			b = strconv.AppendQuote(b, r.Prefix)
			b = append(b, ':')
			b = strconv.AppendQuote(b, r.Regex)
			b = append(b, ';')
		}
	}
	return append(b, 0)
}
