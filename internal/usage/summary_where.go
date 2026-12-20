package usage

import "time"

// SummarizeWhere is Summarize of the calls f keeps (#10921): the agent,
// gateway key, model, provider, account, purpose and computer, together.
// The Day, Through and Query of a request page's filter are no part of a
// summary; a filter that keeps everything is Summarize, cached. A
// narrowed one is worked out each time, as a picked range is, so filters
// never pile up in the cache.
//
// It lives out of usage.go so that the request cache's key, which hashes
// rowSource's files, stays as it is (TestRowSourceKeyMovesOnPurpose).
func SummarizeWhere(p Period, f Filter) Summary {
	now := localNow()
	if f == (Filter{}) {
		return indexedSummary(p, now)
	}
	return whereSummary(p, now, f)
}

func whereSummary(p Period, now time.Time, f Filter) Summary {
	p = p.shown()
	snapshot := readLogSnapshot()
	return summarizeKept(p, now, snapshot.first, snapshot.keyProviders, func(fn func(Record)) { snapshot.visit(p.Since(now), fn) },
		func(r *Record) bool { return f.keepsRecord(r, false, "", "") })
}

// summarizeKept is summarizeFrom counting only the calls keep keeps, read
// as the summary reads them: renamed and past the user's clears. The
// first pass, which tells a provider's calls apart, still reads every
// call, so a call is named in its group as it is with no filter. A change
// to summarizeFrom's passes goes here too.
func summarizeKept(p Period, now time.Time, first time.Time, historicalKeys map[string]bool, read func(func(Record)), keep func(*Record) bool) Summary {
	u := newSummaryRun(p, now, first, historicalKeys)
	hosts := newSummaryHosts()
	u.read(read, func(r Record) { hosts.note(r, u.since) })
	keyed := u.keying(hosts)
	counts := u.newCounts()
	u.read(read, func(r Record) {
		if keep(&r) {
			counts.add(u, &keyed, r)
		}
	})
	return counts.summary(u)
}
