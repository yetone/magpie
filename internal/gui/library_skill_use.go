package gui

import (
	"net/http"
	"time"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/sessions"
)

// skillUseDays is how far back a Library skill's last use is looked for.
const skillUseDays = 30

// skillUsed is a Library skill's use over skillUseDays, for its row.
type skillUsed struct {
	Calls int    `json:"calls"`
	Last  string `json:"last"`          // the date of the latest call
	Ago   int    `json:"ago"`           // the days since: 0 is today
	Now   bool   `json:"now,omitempty"` // a session that called it today is still going
}

// librarySkillUseRoutes: when each of the Library's skills was last called
// up by an agent, for the Skills page's rows (#12176, CHENGJIAHEGOXIS on
// X). It is read from the stats the Sessions page keeps; no file is read
// for it that those don't read.
func librarySkillUseRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/sessions/library-skills", coldTurn(func(rw http.ResponseWriter, r *http.Request) {
		defer sessions.ShareListing()()
		called, err := library.SkillsCalled()
		if err != nil {
			fail(rw, err)
			return
		}
		now := time.Now()
		writeJSON(rw, map[string]any{"days": skillUseDays, "skills": skillsUsed(called, statsFor(skillUseDays).SkillsLast(now), now)})
	}))
}

// skillsUsed is the use, as used has it by the name the agent called, of
// each skill in called (library.SkillsCalled) that was called at all.
func skillsUsed(called map[string][]string, used map[string]sessions.SkillLast, now time.Time) map[string]skillUsed {
	out := map[string]skillUsed{}
	today := now.In(sessions.Local()).Format(time.DateOnly)
	for name, names := range called {
		var u skillUsed
		for _, n := range names {
			k := used[n]
			u.Calls += k.Calls
			u.Last = max(u.Last, k.Last)
			u.Now = u.Now || k.Now
		}
		if u.Calls == 0 || u.Last == "" {
			continue
		}
		u.Ago = max(0, daysBetween(u.Last, today))
		out[name] = u
	}
	return out
}

// daysBetween is how many days after date a day b is; 0 when either isn't
// a date.
func daysBetween(a, b string) int {
	x, err := time.Parse(time.DateOnly, a)
	if err != nil {
		return 0
	}
	y, err := time.Parse(time.DateOnly, b)
	if err != nil {
		return 0
	}
	return int(y.Sub(x) / (24 * time.Hour))
}
