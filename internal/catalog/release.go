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
	c := load()
	k, date := sameModelDated(id)
	if date != "" {
		r := k + "-" + date[len(date)-4:]
		if c.releasedOn()[r][isoDate(date)] {
			return c.spellingOr(r)
		}
		return ""
	}
	for _, pid := range catalogs {
		if s, ok := c.releasesOf(pid)[k]; ok {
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
	once sync.Once
	on   map[string]map[string]bool
	mu   sync.Mutex
	by   map[string]map[string]string
}

// releasedOn is the days each model came out on (releases.on).
func (c *loadedCatalog) releasedOn() map[string]map[string]bool {
	c.releases.once.Do(func() {
		on := map[string]map[string]bool{}
		for _, p := range c.mdev {
			for _, m := range p.Models.all() {
				if _, _, ok := strings.Cut(m.Canonical, "/"); !ok || m.ReleaseDate == "" {
					continue
				}
				k := SameModel(m.Canonical)
				if on[k] == nil {
					on[k] = map[string]bool{}
				}
				on[k][m.ReleaseDate] = true
			}
		}
		c.releases.on = on
	})
	return c.releases.on
}

// releasesOf is, for the models.dev provider pid, the release each of its ids
// that leaves the release's number off is, by the id's SameModel: where
// the entry's canonical_model_id and its name both are that id with a
// four-digit number after it. An id two entries say different releases
// of says none.
func (c *loadedCatalog) releasesOf(pid string) map[string]string {
	x := &c.releases
	x.mu.Lock()
	defer x.mu.Unlock()
	if v, ok := x.by[pid]; ok {
		return v
	}
	v, torn := map[string]string{}, map[string]bool{}
	for key, m := range c.mdev[pid].Models.all() {
		if _, _, ok := strings.Cut(m.Canonical, "/"); !ok {
			continue
		}
		b, date := sameModelDated(key)
		canon := SameModel(m.Canonical)
		if date != "" || b == "" || !numbered(b, canon) || SameModel(m.Name) != canon {
			continue
		}
		s := c.spellingOr(canon)
		if was, ok := v[b]; ok && was != s {
			torn[b] = true
		}
		v[b] = s
	}
	for b := range torn {
		delete(v, b)
	}
	if x.by == nil {
		x.by = map[string]map[string]string{}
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
