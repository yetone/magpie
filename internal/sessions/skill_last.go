package sessions

import "time"

// skillNowFor is how long after its latest activity a session is still
// taken to be going, for SkillLast.Now.
const skillNowFor = 5 * time.Minute

// SkillLast is when a skill was last called up in a range's sessions.
type SkillLast struct {
	Calls int    // in the range's sessions
	Last  string // the date of the latest, yyyy-mm-dd, in Local
	// Now is whether a session that called it up today is still going.
	// Calls are kept by day, not by the minute, so this is the session's
	// being at work, not the call's being a moment ago.
	Now bool
}

// SkillsLast is SkillLast of every skill st's sessions called up, by the
// name the agent called it (`plugin:skill` for a Claude plugin's).
func (st Stats) SkillsLast(now time.Time) map[string]SkillLast {
	out := map[string]SkillLast{}
	// the date skillNowFor ago, so a call before midnight still counts
	// just after it
	since := now.Add(-skillNowFor)
	day := since.In(Local()).Format(time.DateOnly)
	st.eachSession(func(s *Summary) {
		going := s.Last.After(since)
		for _, sc := range s.skills {
			k := out[sc.name]
			k.Calls += sc.n
			k.Last = max(k.Last, sc.last)
			k.Now = k.Now || going && sc.last >= day
			out[sc.name] = k
		}
	})
	return out
}
