package sessions

import (
	"cmp"
	"context"
	"time"
)

// YearActivity is the counts behind the recap. Tool and skill names, paths,
// thread IDs and everything said in a session stay out of the result.
type YearActivity struct {
	Sessions     int            `json:"sessions"`
	ToolSessions int            `json:"toolSessions"`
	ToolKinds    int            `json:"toolKinds"`
	SkillKinds   int            `json:"skillKinds"`
	Categories   map[string]int `json:"categories"`
	Tool         []int          `json:"tool"`
	Skill        []int          `json:"skill"`
	Messages     []int          `json:"messages"`
	SessionDays  []int          `json:"sessionDays"`
	Hours        [12][24]int64  `json:"hours"`
}

// ActivityThrough uses the same session and branch ownership, tool
// categories and active seconds as Stats. Its dates are the local calendar
// dates the index records, even when a web viewer is in another zone.
// Reading a finished year must not roll the live stats cache back to it.
func ActivityThrough(ctx context.Context, through time.Time) (YearActivity, error) {
	y, m, d := through.Date()
	end := time.Date(y, m, d, 0, 0, 0, 0, Local())
	days := end.YearDay()
	readHermesAhead()
	storeMu.RLock()
	defer storeMu.RUnlock()
	mu.Lock()
	defer mu.Unlock()
	if err := ctx.Err(); err != nil {
		return YearActivity{}, err
	}
	loadCache()
	defer useDBs()()
	files := allFiles()
	refresh(files, files)
	if err := ctx.Err(); err != nil {
		return YearActivity{}, err
	}
	from := statsFromOf(files)
	from.kept = make([]keptFile, len(from.files))
	for i := range from.files {
		from.kept[i] = keptFileOf(from.files[i])
	}
	from.folder, from.apps = foldersOf(from.kept), appsOf(from.kept)
	stats := statsOfRange(days, end, from, nil, nil, pricer(), codexTitleOf(), orcaTitleOf())
	return activityOf(stats, days, from), ctx.Err()
}

// NoActivity is the year through a day with none of its sessions read: every
// list has its days, all of them empty.
func NoActivity(through time.Time) YearActivity {
	return activityOf(Stats{}, through.YearDay(), &statsFrom{})
}

func activityOf(stats Stats, days int, from *statsFrom) YearActivity {
	out := YearActivity{
		Categories: map[string]int{},
		Tool:       make([]int, days), Skill: make([]int, days), Messages: make([]int, days), SessionDays: make([]int, days),
		Sessions: len(stats.Sessions),
	}
	keys, tools, skills := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i := range stats.Sessions {
		s := &stats.Sessions[i]
		if s.ToolCalls > 0 {
			out.ToolSessions++
		}
		for _, n := range s.tools {
			tools[n.name] = true
		}
		if len(s.skills) != 0 {
			keys[s.Key] = true
		}
		for _, n := range s.skills {
			skills[n.name] = true
		}
		for _, v := range s.Days {
			if v >= 0 && v < days {
				out.SessionDays[v]++
			}
		}
		for _, v := range s.perDay {
			if v.day < 0 || v.day >= days {
				continue
			}
			out.Messages[v.day] += v.messages
			for _, n := range v.tools {
				out.Tool[v.day] += n.n
				out.Categories[n.name] += n.n
			}
		}
	}
	out.ToolKinds, out.SkillKinds = len(tools), len(skills)
	for _, v := range stats.Days {
		at, err := time.Parse(time.DateOnly, v.Date)
		if err != nil {
			continue
		}
		for _, a := range v.Active {
			for _, h := range a.Hours {
				out.Hours[at.Month()-1][hourOf(h)] += msOf(h)
			}
		}
	}
	// The ordinary summaries only retain a skill's last date. Recover
	// the daily counts here from the same deduplicated file views.
	for i := range from.files {
		f := &from.files[i]
		key, st := from.counted(f.key, f.path, cmp.Or(f.usage(), from.kept[i].st))
		if st == nil || !keys[key] {
			continue
		}
		for date, day := range st.Days.all() {
			if date < stats.From || date > stats.To {
				continue
			}
			at, err := time.Parse(time.DateOnly, date)
			if err != nil || at.YearDay() > days {
				continue
			}
			for _, n := range day.Skills.all() {
				out.Skill[at.YearDay()-1] += n
			}
		}
	}
	return out
}
