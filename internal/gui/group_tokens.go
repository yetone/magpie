package gui

import (
	"net/http"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// groupTokenDays is how many days a group's card draws its tokens over:
// two weeks, so the last seven are said beside the seven before them.
const groupTokenDays = 14

// groupTokens is each routing group's tokens, day by day, over the last
// groupTokenDays days, oldest first: the input and output of the calls
// that asked for it (group/<id>, a found group's auto/<model>), cache
// traffic aside, as the Usage page and a window's whole (WindowHolds)
// count tokens. A group's card on the Routing page draws them as a small
// chart and says the last seven days' sum, beside what its plans are
// reckoned to have left. A try handed on to another, one never sent and a
// call of no tokens are left out, as the savings leave them.
type groupTokens struct {
	Days   []string           `json:"days"`   // YYYY-MM-DD, the computer's own days
	Groups map[string][]int64 `json:"groups"` // by group id, one a day; only groups with a token
}

var groupTokensRead struct {
	sync.Mutex
	at  time.Time
	out *groupTokens
}

// groupTokenUse is groupTokens as of now, read again at most once a
// minute (savingsKept): the page asks each time it draws the groups.
func groupTokenUse(now time.Time) groupTokens {
	groupTokensRead.Lock()
	defer groupTokensRead.Unlock()
	if o := groupTokensRead.out; o != nil && now.Sub(groupTokensRead.at) >= 0 && now.Sub(groupTokensRead.at) < savingsKept {
		return *o
	}
	out := sumGroupTokens(now)
	groupTokensRead.at, groupTokensRead.out = now, &out
	return out
}

func sumGroupTokens(now time.Time) groupTokens {
	loc := now.Location()
	y, m, d := now.Date()
	first := time.Date(y, m, d-(groupTokenDays-1), 0, 0, 0, 0, loc)
	out := groupTokens{Days: make([]string, groupTokenDays), Groups: map[string][]int64{}}
	index := make(map[string]int, groupTokenDays)
	for i := range groupTokenDays {
		day := time.Date(y, m, d-(groupTokenDays-1)+i, 0, 0, 0, 0, loc).Format(time.DateOnly)
		out.Days[i] = day
		index[day] = i
	}
	usage.Visit(first, func(r usage.Record) {
		n := int64(r.Input) + int64(r.Output)
		if r.HandedOn || r.IsRejected() || n <= 0 {
			return
		}
		id, ok := savingGroupOf(r.Requested)
		if !ok {
			return
		}
		i, ok := index[r.Time.In(loc).Format(time.DateOnly)]
		if !ok {
			return // before the first day, or a clock ahead of today
		}
		days := out.Groups[id]
		if days == nil {
			days = make([]int64, groupTokenDays)
			out.Groups[id] = days
		}
		days[i] += n
	})
	return out
}

func groupTokensRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/usage/groups", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, groupTokenUse(usage.Clock()))
	})
}
