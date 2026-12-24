package catalog

import (
	"slices"
	"strings"
	"testing"
)

// Yi_timeL on X: the range of thinking levels a gateway key may use. A level
// above it goes at the strongest it holds, one below it, thinking off among
// those, at the weakest, and a model with no level inside it at the nearest
// that isn't above it, else at its lowest.
func TestEffortRangeFits(t *testing.T) {
	five := []string{"low", "medium", "high", "xhigh", "max"}
	for _, c := range []struct {
		r      EffortRange
		asked  string
		levels []string
		want   string
	}{
		{EffortRange{}, "max", five, "max"},
		{EffortRange{}, "none", five, "none"},
		{EffortRange{Max: "high"}, "max", five, "high"},
		{EffortRange{Max: "high"}, "medium", five, "medium"},
		{EffortRange{Max: "high"}, "none", five, "none"},
		{EffortRange{Max: "high"}, "", five, ""},
		{EffortRange{Max: "high"}, "ultra", nil, "high"},
		{EffortRange{Max: "high"}, "persistent", five, "high"},
		{EffortRange{Min: "medium"}, "low", five, "medium"},
		{EffortRange{Min: "medium"}, "none", five, "medium"},
		{EffortRange{Min: "medium"}, "none", nil, "medium"},
		{EffortRange{Min: "medium"}, "max", five, "max"},
		{EffortRange{Min: "low", Max: "high"}, "max", []string{"low", "medium"}, "medium"},
		// none of the model's levels is in the range: the nearest under its top
		{EffortRange{Min: "medium", Max: "high"}, "xhigh", []string{"low", "xhigh"}, "low"},
		{EffortRange{Min: "high"}, "none", []string{"low", "medium"}, "medium"},
		// nor any under it: the model's lowest
		{EffortRange{Max: "low"}, "max", []string{"high", "max"}, "high"},
		// a level the range holds and the model hasn't, by the nearest it has
		{EffortRange{Max: "high"}, "high", []string{"low", "xhigh"}, "low"},
	} {
		if got := c.r.Fit(c.asked, c.levels); got != c.want {
			t.Errorf("%+v, %q of %v: %q, want %q", c.r, c.asked, c.levels, got, c.want)
		}
	}
	for _, c := range []struct {
		r            EffortRange
		levels, want string
	}{
		{EffortRange{}, "none low high", "none low high"},
		{EffortRange{Max: "high"}, "none low medium high xhigh max", "none low medium high"},
		{EffortRange{Min: "low", Max: "high"}, "none minimal low medium high xhigh", "low medium high"},
		{EffortRange{Min: "xhigh"}, "none low high", "high"},
		{EffortRange{Max: "low"}, "high max", "high"},
		{EffortRange{Max: "low"}, "", ""},
	} {
		if got := strings.Join(c.r.Of(strings.Fields(c.levels)), " "); got != c.want {
			t.Errorf("%+v of %s: %s, want %s", c.r, c.levels, got, c.want)
		}
	}
}

func TestEffortRangeCleaned(t *testing.T) {
	for _, c := range [][4]string{{"", "", "", ""}, {"any", "ANY", "", ""}, {"low", "High", "low", "high"}, {"off", "medium", "", "medium"}, {"none", "", "", ""}, {"high", "high", "high", "high"}} {
		r, err := CleanEffortRange(c[0], c[1])
		if err != nil || r != (EffortRange{Min: c[2], Max: c[3]}) {
			t.Errorf("%v: %+v %v", c, r, err)
		}
	}
	for _, c := range [][2]string{{"high", "low"}, {"turbo", ""}, {"", "turbo"}, {"", "off"}, {"", "none"}, {"--help", ""}} {
		if r, err := CleanEffortRange(c[0], c[1]); err == nil {
			t.Errorf("%v was taken as %+v", c, r)
		}
	}
}

// A key issued under another never reaches past it.
func TestEffortRangeWithinItsIssuers(t *testing.T) {
	outer := EffortRange{Min: "low", Max: "high"}
	for _, c := range [][2]EffortRange{
		{{}, outer},
		{{Max: "max"}, outer},
		{{Min: "none", Max: "medium"}, {Min: "low", Max: "medium"}},
		{{Min: "medium"}, {Min: "medium", Max: "high"}},
		{{Min: "xhigh", Max: "max"}, {Min: "high", Max: "high"}},
		{{Max: "minimal"}, {Min: "low", Max: "low"}},
	} {
		if got := c[0].Within(outer); got != c[1] {
			t.Errorf("%+v within %+v: %+v, want %+v", c[0], outer, got, c[1])
		}
	}
	// every pair of ranges: never a level the outer one holds back
	ends := append([]string{""}, EffortRank[1:]...)
	for _, a := range ends {
		for _, b := range ends {
			for _, c := range ends {
				for _, d := range ends {
					in, err1 := CleanEffortRange(a, b)
					out, err2 := CleanEffortRange(c, d)
					if err1 != nil || err2 != nil {
						continue
					}
					got := in.Within(out)
					if slices.ContainsFunc(EffortRank, func(l string) bool { return got.Holds(l) && !out.Holds(l) }) {
						t.Fatalf("%+v within %+v is %+v", in, out, got)
					}
				}
			}
		}
	}
}
