package redact

import (
	"maps"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
)

// memoRules remembers what the rules found in a long text. An agent sends
// its whole history on every turn, so without it every turn ran each rule
// over every message before it again: on a long Claude Code session, with
// masking on, most of magpie's CPU went to the rules' regexps (#4353). What
// they find in a text depends on the text, what o covers, the user's own
// rules and the day (dateOK: a date over a year ago can be a birthday),
// and on nothing a request changes, so it is kept by a hash of those. Only
// the hash and the places found are kept, nothing of a value.
const (
	ruleMemoMin     = 256 // a shorter text costs less to read than to look up
	ruleMemoEntries = 1 << 16
)

var ruleMemo struct {
	sync.Mutex
	cur, old map[ruleKey][]span
}

// ruleRuns counts the texts of ruleMemoMin bytes or more the rules have
// run over (a test reads it).
var ruleRuns atomic.Uint64

// ruleKey is the first half of a text's hash: 128 bits, as a sentKey's,
// and for the same reason.
type ruleKey [16]byte

func memoRules(s string, o Options, find func() []span) []span {
	if len(s) < ruleMemoMin {
		return find()
	}
	keys := o.keys
	if keys == nil {
		keys = takeKeys()
		defer giveKeys(keys)
	}
	k := keys.rules(s, &o)
	ruleMemo.Lock()
	sp, ok := ruleMemo.cur[k]
	if !ok {
		if sp, ok = ruleMemo.old[k]; ok {
			ruleAdd(k, sp) // still in use: kept past the next turnover
		}
	}
	ruleMemo.Unlock()
	if ok {
		return slices.Clone(sp)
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
	if ruleMemo.cur == nil || len(ruleMemo.cur) >= ruleMemoEntries {
		ruleMemo.old, ruleMemo.cur = ruleMemo.cur, make(map[ruleKey][]span)
	}
	ruleMemo.cur[k] = sp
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
