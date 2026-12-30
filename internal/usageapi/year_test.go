package usageapi

import (
	"strconv"
	"testing"

	"github.com/yetone/magpie/internal/usage"
)

func TestRankYear(t *testing.T) {
	s := usage.YearShares{}
	for i := 1; i <= 8; i++ {
		s[strconv.Itoa(i)] = &[12]usage.YearCount{{Calls: i, Tokens: 10 * i}}
	}
	s["1"][1] = usage.YearCount{Calls: 1, Tokens: 1, Cache: 400}
	d := RankYear(s, func(id string) string {
		switch id {
		case "6", "7":
			return "Same"
		case "8":
			return ""
		}
		return "Model " + id
	})
	if f := d.Favorite; f == nil || f.N != 13 || f.Known != 29 || f.Name != "Same" || f.Series[0] != 13 || f.Series[1] != 0 {
		t.Fatalf("by calls with a known name: %+v", f)
	}
	if d.Months[1].Favorite.Name != "Model 1" || d.Months[2].Favorite != nil {
		t.Errorf("monthly choices: %+v", d.Months[1:3])
	}
	if d.Ranks[0][0].Name != "" || d.Ranks[0][0].N != 80 || d.Ranks[1][0].Name != "Model 1" || d.Ranks[1][0].N != 411 {
		t.Errorf("independent token rankings: %+v", d.Ranks)
	}
	for i, rows := range d.Ranks {
		if len(rows) != RecapTop+1 || !rows[RecapTop].Tail {
			t.Fatalf("top and remaining: %+v", rows)
		}
		var n int
		for _, r := range rows {
			n += r.N
			if r.ByMonth[0]+r.ByMonth[1] != r.N {
				t.Errorf("monthly shares: %+v", r)
			}
		}
		if n != 361+i*400 {
			t.Errorf("including remainder: %d", n)
		}
	}
	tied := RankYear(usage.YearShares{"z": {{Calls: 1}}, "a": {{Calls: 1}}}, func(id string) string { return id })
	if f := tied.Favorite; f.Tied != 2 || f.Name != "a" {
		t.Errorf("tie: %+v", f)
	}
}
