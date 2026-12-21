package usage

import (
	"encoding/binary"
	"hash/maphash"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

var sourcesSeed = maphash.MakeSeed()

// SourcesStamp is a number for everything a summary of p (SummarizeTopIn,
// SummarizeAllTopIn) reads its rows from, as it stands now: the gateway's
// log (LogVersion), the agents' session files (sessions.CallsStamp), the
// user's clears and the days kept from other computers. Prices, providers,
// settings and the day are the caller's state key (SummaryStateKey). Two
// summaries of p in the same state and of the same stamp are the same, so
// an open Usage page keeps the one it has while nothing was written,
// instead of summing the period again at every poll.
//
// ok is false when there is no such number: a picked range or a rolling
// window (whose start moves with the clock), a synthetic log, or a log not
// read to its end.
func SourcesStamp(p Period, zone *time.Location) (stamp uint64, ok bool) {
	if p.IsRange() || p.Last() > 0 || LogCalls != nil {
		return 0, false
	}
	version, ok := LogVersion()
	if !ok {
		return 0, false
	}
	var h maphash.Hash
	h.SetSeed(sourcesSeed)
	var b [8]byte
	num := func(v uint64) {
		binary.LittleEndian.PutUint64(b[:], v)
		h.Write(b[:])
	}
	num(version)
	h.WriteString(readCleared().key)
	num(sessions.CallsStamp())
	if zone == nil {
		zone = Zone("")
	}
	kept, some := sharedSources(p.Since(Clock().In(zone)))
	if some {
		num(1)
	}
	for _, s := range kept {
		num(uint64(len(s.path)))
		h.WriteString(s.path)
		num(uint64(s.size))
		num(uint64(s.mod.UnixNano()))
	}
	return h.Sum64(), true
}
