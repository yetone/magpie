package usageapi

import (
	"cmp"
	"slices"

	"github.com/yetone/magpie/internal/usage"
)

// YearRank is one of the five leading IDs by tokens. A blank name is a
// private or unknown label. Its volume still counts, under a generic name.
type YearRank struct {
	Name    string `json:"name"`
	N       int    `json:"n"`
	ByMonth []int  `json:"byMonth,omitempty"`
	Tail    bool   `json:"tail,omitempty"`
}

// YearFavorite is by requests, combining public names. Known is the
// denominator, excluding local sources with no identified provider.
type YearFavorite struct {
	Name   string `json:"name"`
	N      int    `json:"n"`
	Known  int    `json:"known"`
	Tied   int    `json:"tied"`
	Series []int  `json:"series,omitempty"`
}

// YearList is a dimension in one period, with the two token rankings
// computed before cutting either one to the number displayed.
type YearList struct {
	Count    int           `json:"count"`
	Names    int           `json:"names"`
	Ranks    [2][]YearRank `json:"ranks"`
	Favorite *YearFavorite `json:"favorite,omitempty"`
}

// YearDimension holds at most five names and the rest per period and mode,
// regardless of how many different model IDs there were.
type YearDimension struct {
	YearList
	Months [12]YearList `json:"months"`
}

type yearMember struct {
	id, name string
	all      *[12]usage.YearCount
	total    usage.YearCount
}

func (m yearMember) at(month int) usage.YearCount {
	if month < 0 {
		return m.total
	}
	return m.all[month]
}

func volume(c usage.YearCount, withCache int) int {
	return c.Tokens + withCache*c.Cache
}

// RankYear uses public names only. The resolved name is carried separately
// from the ID that groups calls and breaks ties, and no ID is returned.
func RankYear(shares usage.YearShares, name func(string) string) YearDimension {
	members := make([]yearMember, 0, len(shares))
	for id, months := range shares {
		m := yearMember{id: id, name: name(id), all: months}
		for _, c := range months {
			m.total.Calls += c.Calls
			m.total.Tokens += c.Tokens
			m.total.Cache += c.Cache
		}
		members = append(members, m)
	}
	out := YearDimension{YearList: yearList(members, -1)}
	for i := range out.Months {
		out.Months[i] = yearList(members, i)
	}
	return out
}

func yearList(members []yearMember, month int) YearList {
	var out YearList
	known := map[string]int{}
	for _, m := range members {
		c := m.at(month)
		if c.Calls == 0 && c.Tokens == 0 && c.Cache == 0 {
			continue
		}
		out.Count++
		if m.name != "" {
			known[m.name] += c.Calls
		}
	}
	out.Names = len(known)
	best := YearFavorite{}
	for name, n := range known {
		if n == 0 {
			continue
		}
		best.Known += n
		if n > best.N {
			best.N, best.Name, best.Tied = n, name, 1
		} else if n == best.N {
			best.Tied++
			best.Name = min(name, best.Name)
		}
	}
	if best.N > 0 {
		if month < 0 {
			best.Series = make([]int, 12)
			for _, m := range members {
				if m.name == best.Name {
					for i, c := range m.all {
						best.Series[i] += c.Calls
					}
				}
			}
		}
		out.Favorite = &best
	}
	for mode := range out.Ranks {
		slices.SortFunc(members, func(a, b yearMember) int {
			x, y := a.at(month), b.at(month)
			return cmp.Or(cmp.Compare(volume(y, mode), volume(x, mode)), cmp.Compare(y.Calls, x.Calls), cmp.Compare(a.id, b.id))
		})
		var list []YearRank
		for _, m := range members {
			n := volume(m.at(month), mode)
			if n == 0 {
				continue
			}
			if len(list) <= RecapTop {
				row := YearRank{Name: m.name}
				if len(list) == RecapTop {
					row.Name, row.Tail = "", true
				}
				if month < 0 {
					row.ByMonth = make([]int, 12)
				}
				list = append(list, row)
			}
			row := &list[len(list)-1]
			row.N += n
			for i := range row.ByMonth {
				row.ByMonth[i] += volume(m.all[i], mode)
			}
		}
		out.Ranks[mode] = list
	}
	return out
}
