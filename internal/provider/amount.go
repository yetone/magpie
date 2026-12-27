package provider

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// amountMost is past any amount a vendor can mean, and so far from a
// float64's end that what magpie reckons with one (times a million, a line
// fitted through a month of them) is a number still.
const amountMost = 1e100

// isAmount says n is a number an amount can be: not NaN, not an infinity,
// and none so large that reckoning with it gives one. encoding/json writes
// neither, and refuses the whole value that holds one: a card with one took
// every other card's history with it, and the page's answer.
func isAmount(n float64) bool { return math.Abs(n) <= amountMost }

// parseAmount is a number told as text. strconv.ParseFloat alone takes
// "NaN" and "Infinity" for numbers too.
func parseAmount(s string) (float64, bool) {
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return n, err == nil && isAmount(n)
}

// roundTo is v to the nearest 1/per; v itself when it is too large to have
// a part that small.
func roundTo(v, per float64) float64 {
	if math.Abs(v) >= 1<<53 {
		return v
	}
	return math.Round(v*per) / per
}

// soundCard is q, just read, as one that can be written down. A time past
// the year 9999 (a reset told in microseconds, read as milliseconds) is one
// encoding/json refuses, as it does NaN and the infinities: with one such
// card the page's answer, and the file of every account's last reading,
// went unwritten whole. Such a time is left out; a card that still can't be
// written says so in place of its numbers.
func soundCard(q SubscriptionQuota) SubscriptionQuota {
	written := func() bool { _, err := json.Marshal(q); return err == nil }
	if written() {
		return q
	}
	q.Windows = slices.Clone(q.Windows)
	for i := range q.Windows {
		w := &q.Windows[i]
		soundTimes(&w.ResetsAt, &w.StartsAt, &w.RunsOutAt, &w.AheadUntil, &w.SpentSince, &w.NotReadSince)
	}
	soundTimes(&q.Until, &q.SignInEnds)
	if written() {
		return q
	}
	return SubscriptionQuota{
		Provider: q.Provider, Name: q.Name, Icon: q.Icon, Plan: q.Plan, User: q.User, Key: q.Key,
		SignInKey: q.SignInKey, Kind: q.Kind, From: q.From, Wallet: q.Wallet, SeeAt: q.SeeAt,
		Windows: []QuotaWindow{}, Error: "the reply holds a number that can't be right", readSeq: q.readSeq,
	}
}

// soundTimes sets each time that can't be written as JSON to none.
func soundTimes(ts ...**time.Time) {
	for _, t := range ts {
		if *t != nil {
			if _, err := (*t).MarshalJSON(); err != nil {
				*t = nil
			}
		}
	}
}
