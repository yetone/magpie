package sessions

import (
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// A vendor that bills by the hour (DeepSeek's API: 01:00 to 04:00 and
// 06:00 to 10:00 UTC on a weekday, catalog.Peak) bills a call made in its
// peak hours at PeakFactor times its list price. The Sessions page sums a
// session's tokens by model and day, so a call's own time is gone by the
// time it is priced, and a peak-hour DeepSeek session showed the
// off-peak price (#8256). A day keeps, beside its tokens by model, the
// share of them spent in each Peak's hours (day.Peaks), counted when the
// call is: the hours are told by catalog.Peak.At, the rule Usage prices
// each call by (Price.In), and the share is priced at Price.AtPeak, what
// In gives in those hours.
//
// Only a model some vendor may bill by the hour (provider.HourBilled, a
// DeepSeek model) has a share kept, as which Peak its price carries is
// known only when it is priced; every other session keeps what it did.
// A call whose time the file doesn't give (a Droid session's settings
// total, Antigravity's steps, the rest a Live Agent total holds beyond
// its replies) is counted with use, by date alone, and is off-peak: the
// same as Usage, where a call of no known time is not in peak hours
// (Peak.At of a zero time).

// peakKey is the name day.Peaks keeps model's share in k's hours under.
func peakKey(k catalog.Peak, model string) string { return string(k) + ":" + model }

// useAt is use of tokens spent at at, with the share in each Peak's hours
// kept for a model billed by the hour.
func (s *state) useAt(at time.Time, model string, t Tokens) {
	if t.zero() {
		return
	}
	date := dateOf(at)
	s.use(date, model, t)
	if !provider.HourBilled(model) {
		return
	}
	for _, k := range catalog.Peaks {
		if k.At(at) {
			d := s.day(date)
			d.Peaks.at(peakKey(k, model)).add(t)
		}
	}
}

// unuseAt takes back what useAt counted.
func (s *state) unuseAt(at time.Time, model string, t Tokens) {
	date := dateOf(at)
	s.unuse(date, model, t)
	if !provider.HourBilled(model) {
		return
	}
	d := s.Days.of(date)
	if d == nil {
		return
	}
	for _, k := range catalog.Peaks {
		if !k.At(at) {
			continue
		}
		key := peakKey(k, model)
		if i, ok := d.Peaks.find(key); ok {
			d.Peaks[i].v.sub(t)
			if d.Peaks[i].v.zero() {
				d.Peaks.del(key)
			}
		}
	}
}

// peaksOf adds the shares in peak hours d keeps to into, by peakKey.
func peaksOf(into map[string]Tokens, d *day) map[string]Tokens {
	for k, t := range d.Peaks.all() {
		if into == nil {
			into = map[string]Tokens{}
		}
		u := into[k]
		u.add(t)
		into[k] = u
	}
	return into
}

// costIn is what t, a sum of model's calls, costs at p's base price, with
// the share of them made in p's peak hours (peaks, by peakKey) at the
// price those hours bill: what Usage's per-call prices of the same calls
// come to.
func costIn(p catalog.Price, model string, t Tokens, peaks map[string]Tokens) float64 {
	base := p.At(0)
	hot := Tokens{}
	if base.Peak != "" {
		hot = peaks[peakKey(base.Peak, model)]
	}
	if hot.zero() {
		return base.CostSplit(t.Input, t.Output, t.CacheRead, t.CacheWrite, t.CacheWrite1h)
	}
	// never more than the sum: a share is counted with its tokens
	hot = Tokens{Input: min(hot.Input, t.Input), Output: min(hot.Output, t.Output), CacheRead: min(hot.CacheRead, t.CacheRead),
		CacheWrite: min(hot.CacheWrite, t.CacheWrite), CacheWrite1h: min(hot.CacheWrite1h, t.CacheWrite1h)}
	cold := t
	cold.sub(hot)
	peak := base.AtPeak()
	return base.CostSplit(cold.Input, cold.Output, cold.CacheRead, cold.CacheWrite, cold.CacheWrite1h) +
		peak.CostSplit(hot.Input, hot.Output, hot.CacheRead, hot.CacheWrite, hot.CacheWrite1h)
}

// hourBilledIn is whether st holds tokens of a model billed by the hour:
// a parse kept before shares in peak hours were (cacheBeforePeaks) kept
// none of them, so it is read again.
func hourBilledIn(st *state) bool {
	for m := range st.Models.all() {
		if provider.HourBilled(m) {
			return true
		}
	}
	for _, d := range st.Days.all() {
		if d == nil {
			continue
		}
		for m := range d.Models.all() {
			if provider.HourBilled(m) {
				return true
			}
		}
	}
	return false
}
