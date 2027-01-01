package sessions

import (
	"testing"
	"time"
)

// SkillsLast sums a skill's calls over every session, keeps the newest
// date, and says Now only of a session still going that called it today:
// not of one that stopped, nor of one at work that called it days ago.
func TestSkillsLast(t *testing.T) {
	inZone(t, 8)
	now := time.Date(2026, 8, 7, 12, 0, 0, 0, Local())
	s := func(agent string, ago time.Duration, skills ...nameCount) Summary {
		return Summary{Agent: agent, Last: now.Add(-ago), skills: skills}
	}
	st := Stats{
		Sessions: []Summary{
			s("claude", time.Minute, nameCount{"pdf", 2, "2026-08-07"}, nameCount{"old", 1, "2026-08-02"}),
			s("codex", 2*time.Hour, nameCount{"pdf", 3, "2026-08-06"}, nameCount{"stopped", 1, "2026-08-07"}),
		},
		gateway: []Summary{s("hermes", 3*time.Hour, nameCount{"acme:pdf", 4, "2026-08-05"})},
	}
	got := st.SkillsLast(now)
	want := map[string]SkillLast{
		"pdf":      {5, "2026-08-07", true},
		"old":      {1, "2026-08-02", false},
		"stopped":  {1, "2026-08-07", false},
		"acme:pdf": {4, "2026-08-05", false},
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for n, w := range want {
		if got[n] != w {
			t.Errorf("%s: %+v, want %+v", n, got[n], w)
		}
	}
	// two minutes past midnight, a session at work that called it before
	// midnight is still using it
	night := time.Date(2026, 8, 8, 0, 2, 0, 0, Local())
	st = Stats{Sessions: []Summary{{Agent: "claude", Last: night.Add(-time.Minute), skills: []nameCount{{"pdf", 1, "2026-08-07"}}}}}
	if !st.SkillsLast(night)["pdf"].Now {
		t.Error("a call before midnight ended at midnight")
	}
	if st.SkillsLast(night.Add(time.Hour))["pdf"].Now {
		t.Error("a session an hour quiet is still going")
	}
}
