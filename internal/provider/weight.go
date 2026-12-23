package provider

// A weight (a key's, an account's or a group member's, under Weighted
// routing) takes one decimal place, 0.1–MaxKeyWeight (whqtian on Discord:
// one weighing 0.5 takes one request for every two a member left at 1
// takes, with none of the others touched).
//
// A weight with a decimal is kept twice, as a usage cap with one is
// (account_caps.go). The field every weight was in holds its whole part,
// rounded down and never below 1: an older magpie decodes it as a whole
// number, and a decimal there would make it refuse all of providers.json.
// The field beside it (KeyWeightTenths, KeyAccount.WeightTenths,
// AccountWeightTenths, Group.WeightTenths) holds the weight in tenths, 25
// for 2.5. An older magpie routes by the whole part alone and drops the
// tenths when it next saves; tenths whose whole part isn't the one beside
// them were left by an edit there, and the whole one is the weight.

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// MinWeight and MaxKeyWeight are the least and the most a weight can be.
const (
	MinWeight    = 0.1
	MaxKeyWeight = 1000
)

// WeightTenths is w in tenths, as rounds count it: at least one.
func WeightTenths(w float64) int { return max(int(math.Round(w*10)), 1) }

// weightOK says whether w is a weight that can be set, once rounded to one
// decimal place.
func weightOK(w float64) bool {
	return !math.IsNaN(w) && math.Round(w*10) >= 1 && math.Round(w*10) <= MaxKeyWeight*10
}

// splitWeight is w as it is kept: its whole part, 0 for 1 (the default,
// left out), and its tenths, 0 when it has no decimal.
func splitWeight(w float64) (whole, tenths int) {
	t := WeightTenths(w)
	if whole = t / 10; whole <= 1 {
		whole = 0
	}
	if t%10 != 0 {
		tenths = t
	}
	return whole, tenths
}

// joinWeight is the weight kept as whole and tenths: 1 for none.
func joinWeight(whole, tenths int) float64 {
	whole = max(whole, 1)
	if tenths%10 != 0 && tenths > 0 && max(tenths/10, 1) == whole && tenths <= MaxKeyWeight*10 {
		return float64(tenths) / 10
	}
	return float64(whole)
}

// splitWeights is ws as they are kept, 1 left out; nil for none.
func splitWeights(ws map[string]float64) (whole, tenths map[string]int) {
	put := func(m *map[string]int, k string, n int) {
		if n == 0 {
			return
		}
		if *m == nil {
			*m = map[string]int{}
		}
		(*m)[k] = n
	}
	for k, w := range ws {
		a, b := splitWeight(w)
		put(&whole, k, a)
		put(&tenths, k, b)
	}
	return whole, tenths
}

// joinWeights is the weights kept as whole and tenths; nil for none.
func joinWeights(whole, tenths map[string]int) map[string]float64 {
	if len(whole)+len(tenths) == 0 {
		return nil
	}
	out := make(map[string]float64, len(whole)+len(tenths))
	for k, w := range whole {
		out[k] = joinWeight(w, tenths[k])
	}
	for k, t := range tenths {
		if _, ok := whole[k]; !ok {
			out[k] = joinWeight(0, t)
		}
	}
	return out
}

// FormatWeight is w as the user reads it: 3, 0.5.
func FormatWeight(w float64) string {
	return strconv.FormatFloat(float64(WeightTenths(w))/10, 'f', -1, 64)
}

// ParseWeight reads a weight as the CLI takes it: a number from MinWeight
// to MaxKeyWeight with at most one decimal place (a comma is read as the
// point), or default (-, 0) for 1.
func ParseWeight(s string) (float64, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "default", "-", "0":
		return 1, nil
	}
	if capTyped.MatchString(s) {
		if n, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64); err == nil && weightOK(n) {
			return n, nil
		}
	}
	return 0, fmt.Errorf("a weight is a number from %v to %d with at most one decimal, or default, not %q", MinWeight, MaxKeyWeight, s)
}
