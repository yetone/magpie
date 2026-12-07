package redact

import (
	"crypto/sha256"
	"hash"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"unsafe"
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
	cur, old map[[32]byte][]span
}

// ruleRuns counts the texts of ruleMemoMin bytes or more the rules have
// run over (a test reads it).
var ruleRuns atomic.Uint64

var ruleHashPool = sync.Pool{New: func() any { return sha256.New() }}

func memoRules(s string, o Options, find func() []span) []span {
	if len(s) < ruleMemoMin {
		return find()
	}
	h := ruleHashPool.Get().(hash.Hash)
	h.Reset()
	var hdr [256]byte
	b := dateClock().AppendFormat(hdr[:0], "2006-01-02")
	b = append(b, 0)
	b = strconv.AppendBool(b, o.Secrets)
	b = append(b, 0)
	b = strconv.AppendBool(b, o.Personal)
	b = append(b, 0)
	if len(o.Kinds) > 0 {
		kinds := make([]string, 0, len(o.Kinds))
		for k, on := range o.Kinds {
			var kb [64]byte
			e := strconv.AppendQuote(kb[:0], k)
			e = append(e, '=')
			e = strconv.AppendBool(e, on)
			kinds = append(kinds, string(e))
		}
		slices.Sort(kinds)
		for i, kv := range kinds {
			if i > 0 {
				b = append(b, ',')
			}
			b = append(b, kv...)
		}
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
	b = append(b, 0)
	h.Write(b)
	h.Write(unsafe.Slice(unsafe.StringData(s), len(s)))
	var k [32]byte
	h.Sum(k[:0])
	ruleHashPool.Put(h)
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
func ruleAdd(k [32]byte, sp []span) {
	if ruleMemo.cur == nil || len(ruleMemo.cur) >= ruleMemoEntries {
		ruleMemo.old, ruleMemo.cur = ruleMemo.cur, make(map[[32]byte][]span)
	}
	ruleMemo.cur[k] = sp
}
