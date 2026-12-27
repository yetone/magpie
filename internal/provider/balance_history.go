package provider

// A key's balance over time (TJHHHH on Discord): each balance magpie reads
// anyway (KeyBalances, a minute apart at most while something asks) is kept
// as a point — when it was read and the amount — so the balance's card can
// draw it, as the subscriptions' windows are (quota_history.go), and say
// when it runs out at the pace it has been spent: a least-squares line
// through the points since the last top-up, over the last balanceFitSpan.
//
// Kept in balance-history.json, by provider and key name: the amount only,
// no key and nothing else of the vendor's. A balance kept from before
// (AsOf), failed, or told as several amounts or a percent (BalanceParts)
// isn't one to keep. A balance in several currencies at once (DeepSeek's
// "$11.12 · ¥-0.05") keeps a line for each currency under a key of its
// own (balanceCurrencies), and its card draws the first one's. Points come at least balanceHistGap apart (a nearer one
// moves the last instead), and a run of the same amount, as shown, is its
// first and last point only. The amount is kept as the vendor gave it, to a
// millionth, where that is known (balanceHeld): the fractions of a cent
// tell one account's keys from two accounts' (balance_shared.go). Points older than balanceHistKept go, and a key keeps
// balanceHistMax.

import (
	"encoding/json"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/lazyre"
)

const (
	balanceHistKept = 45 * 24 * time.Hour
	balanceHistMax  = 4000
	balanceHistGap  = 5 * time.Minute
	// the points a trend is drawn from, and fitted over
	balanceShowSpan = 14 * 24 * time.Hour
	balanceFitSpan  = 7 * 24 * time.Hour
	// a fit needs this many points, this far apart first to last: a day,
	// as a morning's spending carried around the clock runs out days
	// early (skytechfyh, plugins#1845, a window's pace the same way)
	balanceFitPoints = 3
	balanceFitMin    = 24 * time.Hour
	// Only a small rise confirmed to have reversed promptly is a transient
	balanceFitBumpSpan  = 30 * time.Minute
	balanceFitBumpShare = 0.001
	// a runs-out further than this isn't said
	balanceRunsOutMax = 365 * 24 * time.Hour
)

// BalancePoint is one reading of a balance: Amount was left at At.
type BalancePoint struct {
	At     time.Time `json:"at"`
	Amount float64   `json:"amount"`
}

// BalanceTrend is a balance's points over balanceShowSpan, oldest first,
// and the line fitted through the latest of them: spent PerDay a day,
// from FitFrom (the amount FitStart then) to now (FitNow), running out at
// RunsOut, which is never set once the latest point is zero or below. With
// no fit (too few points, or a top-up just now) only Points.
type BalanceTrend struct {
	Points   []BalancePoint `json:"points"`
	FitFrom  *time.Time     `json:"fitFrom,omitempty"`
	FitStart float64        `json:"fitStart,omitempty"`
	FitNow   float64        `json:"fitNow,omitempty"`
	PerDay   float64        `json:"perDay,omitempty"`
	RunsOut  *time.Time     `json:"runsOut,omitempty"`
	// Currency is the sign the points are in ("$"), set when the balance
	// is told in several currencies and the points are only the first's
	Currency string `json:"currency,omitempty"`
}

// balanceHist is the file: key ("provider|user") → points.
type balanceHist map[string][]BalancePoint

var balanceHistMu sync.Mutex

func balanceHistPath() string { return filepath.Join(filepath.Dir(Path()), "balance-history.json") }

// balanceHistShared is the file as last parsed, while it is unchanged
// (filememo), or as magpie last wrote it while the file is that one
// (balanceHistOurs): every usage read gives each balance its trend from
// it, and the file runs to hundreds of KB. It is shared: never changed.
func balanceHistShared() balanceHist {
	path := balanceHistPath()
	if h := balanceHistOurs.of(path); h != nil {
		return h
	}
	h, err := filememo.Read("balance-history", path, func(b []byte) (balanceHist, error) {
		h := balanceHist{}
		if json.Unmarshal(b, &h) != nil || h == nil {
			return balanceHist{}, nil
		}
		return h, nil
	})
	if err != nil || h == nil {
		return balanceHist{}
	}
	return h
}

// balanceHistOurs is the history magpie last wrote and the file it wrote,
// at path. While the file is that one (the same file, size and time), it
// is the history: the file isn't parsed again after each write, nor read
// to check it parses before the next. A write by rename is a new file, so
// another's write is never taken for ours.
// A reading that only moves a key's last point may be kept here and not
// written yet (keep): then h is ahead of the file, and is the history
// still.
var balanceHistOurs ourBalanceHist

type ourBalanceHist struct {
	sync.Mutex
	path string
	fi   os.FileInfo
	h    balanceHist
}

// ours is whether the file at path is still the one magpie wrote; o is
// locked.
func (o *ourBalanceHist) ours(path string) bool {
	if o.fi == nil || o.path != path {
		return false
	}
	fi, err := os.Stat(path)
	return err == nil && os.SameFile(fi, o.fi) && fi.Size() == o.fi.Size() && fi.ModTime().Equal(o.fi.ModTime())
}

// of is the history magpie wrote or kept at path while the file is still
// the one it wrote, or nil.
func (o *ourBalanceHist) of(path string) balanceHist {
	o.Lock()
	defer o.Unlock()
	if !o.ours(path) {
		return nil
	}
	return o.h
}

// keep has h be the history at path without writing it, if the file is
// still the one magpie wrote; false when it has to be written.
func (o *ourBalanceHist) keep(path string, h balanceHist) bool {
	o.Lock()
	defer o.Unlock()
	if !o.ours(path) {
		return false
	}
	o.h = h
	return true
}

// readBalanceHist is the file for a caller to change and write: a copy of
// balanceHistShared, each key's points its own.
func readBalanceHist() balanceHist {
	h := balanceHistShared()
	out := make(balanceHist, len(h))
	for k, pts := range h {
		out[k] = slices.Clone(pts)
	}
	return out
}

// writeBalanceHist writes h as the file. h is the caller's no more: it is
// kept as what the file holds (balanceHistOurs) and never changed.
func writeBalanceHist(h balanceHist) {
	b, err := json.Marshal(h)
	if err != nil {
		return
	}
	path := balanceHistPath()
	// readBalanceHist reads a file that doesn't parse as no history: it is
	// kept aside before it is written over, and not written over when it
	// can't be. The file magpie wrote last parses.
	if balanceHistOurs.of(path) == nil && lastgood.KeepUnparsed(path, lastgood.Into[balanceHist]) != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	err = writeFileAtomic(path, b)
	fi, serr := os.Stat(path)
	o := &balanceHistOurs
	o.Lock()
	o.path, o.fi, o.h = path, nil, nil
	if err == nil && serr == nil && fi.Size() == int64(len(b)) {
		o.fi, o.h = fi, h
	}
	o.Unlock()
}

// addBalancePoint puts n after pts, the last moved to it when near, or in
// a run of the same amount.
func addBalancePoint(pts []BalancePoint, n BalancePoint) []BalancePoint {
	k := len(pts)
	if k > 0 && !n.At.After(pts[k-1].At) {
		return pts
	}
	if k >= 2 {
		p1, p2 := pts[k-2], pts[k-1]
		flat := sameCents(n.Amount, p2.Amount) && sameCents(p2.Amount, p1.Amount)
		// a top-up, or the first spending after one, keeps its point
		if flat || n.At.Sub(p1.At) < balanceHistGap && n.Amount <= p2.Amount && p2.Amount <= p1.Amount {
			pts[k-1] = n
			return pts
		}
	}
	return append(pts, n)
}

// balancePointsOf is the points q's balance makes, by the key each is kept
// under, if it is one to keep: one under the card's key, or, told in
// several currencies, one for each under the card's key and the currency.
func balancePointsOf(q SubscriptionQuota, now time.Time) map[string]BalancePoint {
	// an estimate counted down from a balance typed is no reading
	if q.Error != "" || q.AsOf != nil || q.Estimate != nil || q.Provider == "" || q.Balance == "" || len(q.BalanceParts) > 0 {
		return nil
	}
	at := now
	if q.ReadAt != nil && !q.ReadAt.After(now) {
		at = *q.ReadAt
	}
	at = at.UTC().Truncate(time.Second)
	key := quotaHistKey(q.Provider, q.User)
	if cs := balanceCurrencies(q.Balance); cs != nil {
		out := map[string]BalancePoint{}
		for _, c := range cs {
			out[currencyHistKey(key, c.Sign)] = BalancePoint{At: at, Amount: c.N}
		}
		return out
	}
	n, ok := balanceHeld(q)
	if !ok {
		return nil
	}
	return map[string]BalancePoint{key: {At: at, Amount: n}}
}

// currencyAmount is one amount of a balance told in several currencies:
// its sign as shown ("$", "CNY ") and its number.
type currencyAmount struct {
	Sign string
	N    float64
}

var currencyPart = lazyre.New(`^([^\d-]+?)(-?\d[\d,]*(?:\.\d+)?)$`)

// balanceCurrencies is a balance's amounts when it is told in several
// currencies, each a sign and a number, apart by " · " as readDeepSeek
// writes them ("$11.12 · ¥-0.05"), in the order shown; nil for one amount,
// or for anything else ("$3 · 2 keys", the same sign twice).
func balanceCurrencies(s string) []currencyAmount {
	parts := strings.Split(s, " · ")
	if len(parts) < 2 {
		return nil
	}
	var out []currencyAmount
	seen := map[string]bool{}
	for _, p := range parts {
		m := currencyPart.FindStringSubmatch(strings.TrimSpace(p))
		if m == nil {
			return nil
		}
		sign := strings.TrimSpace(m[1])
		n, err := strconv.ParseFloat(strings.ReplaceAll(m[2], ",", ""), 64)
		if sign == "" || seen[sign] || err != nil || !isAmount(n) {
			return nil
		}
		seen[sign] = true
		out = append(out, currencyAmount{m[1], n})
	}
	return out
}

// currencyHistKey is where one currency of a card's balance is kept.
func currencyHistKey(key, sign string) string { return key + "|" + strings.TrimSpace(sign) }

// noteBalanceHistory keeps the balance each card among qs tells, and gives
// every card with a balance its trend, on qs itself. A balance estimated
// from one typed (Estimate) is neither kept nor given one.
//
// It runs about once a minute, and a run of the same amount moves its
// last point each time. Only the keys a reading changes are copied, and a
// reading that only moves last points is kept in memory (balanceHistOurs)
// and written with the next change that adds or drops a point, or once
// balanceHistWriteEvery has passed since the last write: a stop loses at
// most that long of a last point's move.
func noteBalanceHistory(qs []SubscriptionQuota, now time.Time) {
	balanceHistMu.Lock()
	defer balanceHistMu.Unlock()
	shared := balanceHistShared()
	var h balanceHist // shared, copied at the first change; its keys changed are its own
	mustWrite := false
	cur := func() balanceHist {
		if h != nil {
			return h
		}
		return shared
	}
	for _, q := range qs {
		pts := balancePointsOf(q, now)
		if card := quotaHistKey(q.Provider, q.User); len(pts) > 1 && len(cur()[card]) > 0 {
			// the card's own line, kept before its currencies were told
			// apart, took whichever came first in a read and can't be
			// split again: it goes
			if h == nil {
				h = maps.Clone(shared)
			}
			delete(h, card)
			mustWrite = true
		}
		for key, p := range pts {
			before := cur()[key]
			k := len(before)
			after := addBalancePoint(slices.Clone(before), p)
			if len(after) == k && (k == 0 || after[k-1] == before[k-1]) {
				continue // nothing to keep
			}
			if len(after) != k {
				mustWrite = true
			}
			if h == nil {
				h = maps.Clone(shared)
			}
			h[key] = after
		}
	}
	if h != nil {
		path := balanceHistPath()
		if mustWrite || now.Sub(balanceHistWrote) >= balanceHistWriteEvery || now.Before(balanceHistWrote) || !balanceHistOurs.keep(path, h) {
			cut := now.Add(-balanceHistKept)
			for key, pts := range h {
				i, _ := slices.BinarySearchFunc(pts, cut, func(p BalancePoint, t time.Time) int { return p.At.Compare(t) })
				pts = pts[i:]
				if len(pts) > balanceHistMax {
					pts = pts[len(pts)-balanceHistMax:]
				}
				if len(pts) == 0 {
					delete(h, key)
				} else if len(pts) != len(h[key]) {
					h[key] = slices.Clip(pts)
				}
			}
			writeBalanceHist(h)
			balanceHistWrote = now
		}
	}
	h = cur()
	for i, q := range qs {
		if q.Balance == "" || len(q.BalanceParts) > 0 || q.Estimate != nil {
			continue
		}
		key := quotaHistKey(q.Provider, q.User)
		cs := balanceCurrencies(q.Balance)
		if cs != nil {
			key = currencyHistKey(key, cs[0].Sign)
		}
		qs[i].BalanceTrend = balanceTrend(h[key], now)
		if cs != nil && qs[i].BalanceTrend != nil {
			qs[i].BalanceTrend.Currency = cs[0].Sign
		}
	}
}

// balanceHistWriteEvery is the most often a reading that only moves last
// points is written; balanceHistWrote is when magpie last wrote the
// history, by the reading's time. balanceHistMu holds both.
const balanceHistWriteEvery = balanceHistGap

var balanceHistWrote time.Time

// balanceTrend is pts' trend at now, nil with fewer than two points shown.
func balanceTrend(pts []BalancePoint, now time.Time) *BalanceTrend {
	i, _ := slices.BinarySearchFunc(pts, now.Add(-balanceShowSpan), func(p BalancePoint, t time.Time) int { return p.At.Compare(t) })
	shown := slices.Clone(pts[i:])
	if len(shown) < 2 {
		return nil
	}
	tr := &BalanceTrend{Points: shown}
	start, _ := slices.BinarySearchFunc(shown, now.Add(-balanceFitSpan), func(p BalancePoint, t time.Time) int { return p.At.Compare(t) })
	fit := balanceFitReadings(shown[start:])
	if len(fit) < balanceFitPoints || fit[len(fit)-1].At.Sub(fit[0].At) < balanceFitMin {
		return tr
	}
	// least squares, time in days from the fit's first point
	t0 := fit[0].At
	var sx, sy, sxx, sxy float64
	for _, p := range fit {
		x := p.At.Sub(t0).Hours() / 24
		sx, sy, sxx, sxy = sx+x, sy+p.Amount, sxx+x*x, sxy+x*p.Amount
	}
	n := float64(len(fit))
	den := n*sxx - sx*sx
	if den <= 0 {
		return tr
	}
	slope := (n*sxy - sx*sy) / den
	icept := (sy - slope*sx) / n
	if !isAmount(slope) || !isAmount(icept) {
		return tr // amounts kept from before isAmount was asked of them
	}
	from := t0
	xNow := now.Sub(t0).Hours() / 24
	tr.FitFrom, tr.FitStart, tr.FitNow = &from, round4(icept), round4(icept+slope*xNow)
	tr.PerDay = round4(-slope)
	// a balance read at zero or below is used up already: no day it runs
	// out on is said, though the line fitted through the readings before
	// still meets zero ahead (nb5p on Discord: ¥-0.03 "runs out in 2 days")
	if slope < 0 && fit[len(fit)-1].Amount > 0 {
		days := -icept / slope // where the line meets zero
		if days > (balanceFitSpan+balanceRunsOutMax).Hours()/24 {
			return tr // past any day said, and maybe past what a Duration holds
		}
		out := t0.Add(time.Duration(days * 24 * float64(time.Hour)))
		if out.Before(now) {
			out = now
		}
		if out.Sub(now) <= balanceRunsOutMax {
			out = out.UTC().Truncate(time.Second)
			tr.RunsOut = &out
		}
	}
	return tr
}

// balanceFitReadings keeps the decline since the last top-up for the fit
// Confirmed brief rebounds stay in the chart but are left out of the fit
func balanceFitReadings(points []BalancePoint) []BalancePoint {
	fit := make([]BalancePoint, 0, len(points))
	for i := 0; i < len(points); i++ {
		point := points[i]
		// a rise within the rounding is none: a balance kept in cents, and
		// from then on with its fractions
		if len(fit) > 0 && point.Amount > fit[len(fit)-1].Amount+balanceCent/2+1e-9 {
			baseline := fit[len(fit)-1].Amount
			ceiling := baseline + math.Abs(baseline)*balanceFitBumpShare
			deadline := point.At.Add(balanceFitBumpSpan)
			if point.Amount <= ceiling {
				for j := i + 1; j < len(points); j++ {
					if points[j].At.After(deadline) || points[j].Amount > ceiling {
						break
					}
					if points[j].Amount <= baseline {
						i, point = j, points[j]
						break
					}
				}
			}
			if point.Amount > baseline {
				fit = fit[:0]
			}
		}
		fit = append(fit, point)
	}
	return fit
}

func round4(v float64) float64 { return roundTo(v, 1e4) }

// noteCardHistory keeps what an account's cards among qs tell over time:
// each window's share (noteQuotaHistory) and, for a card that tells a
// balance and no window, its balance, with the trend set on that card as
// KeyBalances sets it on a key's. A plugin's account told by a balance
// alone (Raccoon's credits when its bills don't add up to the balance)
// had no curve on the Usage page, where every other card has one
// (corddis_114 on Discord). A card with windows keeps its windows' curve
// alone.
//
// agy's cards are noted as every other: magpie reads the account agy is
// on by itself (agy_auto_read.go), and a reading the user asked for is a
// reading too. Left out since 7bba71a7fa, when agy was read only when
// asked, their cards had no curve, and a stale replica's window
// (quota_stale.go) went to the card as read (tmr11235 on X).
func noteCardHistory(qs []SubscriptionQuota, now time.Time) {
	noteQuotaHistory(qs, now)
	var idx []int
	for i, q := range qs {
		if q.Balance != "" && len(q.Windows) == 0 && len(q.BalanceParts) == 0 {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 {
		return
	}
	sub := make([]SubscriptionQuota, len(idx))
	for j, i := range idx {
		sub[j] = qs[i]
	}
	noteBalanceHistory(sub, now)
	for j, i := range idx {
		qs[i].BalanceTrend = sub[j].BalanceTrend
	}
}
