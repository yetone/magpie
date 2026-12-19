package catalog

import (
	"strings"
	"sync"
)

// Release is the release of a model, numbered by its month and day
// ("deepseek-v4.1-flash-1214"), that a provider's id is when the id
// doesn't say it as the release's own does: models.dev's spelling of it
// (Spelling), "" when nothing says so. Two ways:
//
//   - An id with a snapshot date (SameModel drops it) on the day models.dev
//     says a release of the same model came out: Volcengine's
//     deepseek-v4-1-flash-261214 is deepseek-v4.1-flash-1214, released
//     2026-12-14, and its -261017 is -1017, not the undated
//     deepseek-v4.1-flash of 09-10 that SameModel alone would make it
//     (cheez_ai on X). A date no release came out on stays the model's:
//     claude-opus-5-5-20260801 is claude-opus-5-5.
//   - An id without the release's number, where the provider's own catalogs
//     (models.dev ids, first match wins) say that very id is the release
//     twice over: its canonical_model_id is the release and so is the name
//     it gives it. OpenCode Go lists DeepSeek V4.1 Flash 1214 as
//     deepseek-v4.1-flash, named "DeepSeek V4.1 Flash 1214", and the
//     Volcengine Coding Plan its 0731 release of V4 Flash as
//     deepseek-v4-flash. Where the two disagree (prime's V4 Flash named
//     "0423", canonical the undated model) nothing is said.
//
// A model's name without a version ("deepseek-flash") is never a release
// here: the release it points at moves (DeepSeek's went from 1017 to
// 1214), and vendors point it at different ones at once.
func Release(catalogs []string, id string) string {
	if id == "" {
		return ""
	}
	all, at := loadGen()
	k, date := sameModelDated(id)
	x := releasesOf(all, at)
	if date != "" {
		r := k + "-" + date[len(date)-4:]
		if x.on[r][isoDate(date)] {
			return spellingOr(r)
		}
		return ""
	}
	for _, c := range catalogs {
		if s, ok := x.of(all, c)[k]; ok {
			return s
		}
	}
	return ""
}

// isoDate is a snapshot date (snapshotDate) as models.dev writes a
// release's: 261214 and 20261214 are 2026-12-14.
func isoDate(d string) string {
	if len(d) == 6 {
		d = "20" + d
	}
	return d[0:4] + "-" + d[4:6] + "-" + d[6:8]
}

// releases is what Release reads, built once a load: the days each model
// models.dev names as an entry's canonical_model_id came out on (by its
// SameModel id), and, by models.dev provider, the release each of its ids
// that leaves the number off is.
type releases struct {
	on map[string]map[string]bool
	mu sync.Mutex
	by map[string]map[string]string
}

var releaseIndex struct {
	sync.Mutex
	gen int
	x   *releases
}

// releasesOf is the release index of the load at.
func releasesOf(all map[string]mdProvider, at int) *releases {
	releaseIndex.Lock()
	defer releaseIndex.Unlock()
	if releaseIndex.x != nil && releaseIndex.gen == at {
		return releaseIndex.x
	}
	x := &releases{on: map[string]map[string]bool{}, by: map[string]map[string]string{}}
	for _, p := range all {
		for _, m := range p.Models {
			if _, _, ok := strings.Cut(m.Canonical, "/"); !ok || m.ReleaseDate == "" {
				continue
			}
			c := SameModel(m.Canonical)
			if x.on[c] == nil {
				x.on[c] = map[string]bool{}
			}
			x.on[c][m.ReleaseDate] = true
		}
	}
	releaseIndex.gen, releaseIndex.x = at, x
	return x
}

// of is, for the models.dev provider pid, the release each of its ids
// that leaves the release's number off is, by the id's SameModel: where
// the entry's canonical_model_id and its name both are that id with a
// four-digit number after it. An id two entries say different releases
// of says none.
func (x *releases) of(all map[string]mdProvider, pid string) map[string]string {
	x.mu.Lock()
	defer x.mu.Unlock()
	if v, ok := x.by[pid]; ok {
		return v
	}
	v, torn := map[string]string{}, map[string]bool{}
	for key, m := range all[pid].Models {
		if _, _, ok := strings.Cut(m.Canonical, "/"); !ok {
			continue
		}
		b, date := sameModelDated(key)
		c := SameModel(m.Canonical)
		if date != "" || b == "" || !numbered(b, c) || SameModel(m.Name) != c {
			continue
		}
		s := spellingOr(c)
		if was, ok := v[b]; ok && was != s {
			torn[b] = true
		}
		v[b] = s
	}
	for b := range torn {
		delete(v, b)
	}
	x.by[pid] = v
	return v
}

// numbered is whether c (a SameModel id) is b with a four-digit release
// number after it: deepseek-v4-1-flash-1214 of deepseek-v4-1-flash. b has
// a version in it, a digit, so a name without one ("deepseek-flash") is
// no release's.
func numbered(b, c string) bool {
	n, ok := strings.CutPrefix(c, b+"-")
	return ok && len(n) == 4 && strings.Trim(n, "0123456789") == "" &&
		strings.ContainsAny(b, "0123456789")
}
