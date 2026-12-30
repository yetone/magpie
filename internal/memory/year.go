package memory

import "time"

// ActivityBetween reads the retained counters only. It never reads the
// memory text or backfills activity from the dates of surviving memories.
// An absent day before the retained interval is different from a zero.
func ActivityBetween(first, last string) ([]StatDay, error) {
	statsMu.Lock()
	s, err := readStats()
	statsMu.Unlock()
	if err != nil || s.Since == "" {
		return nil, err
	}
	t := now()
	start := max(first, s.Since, dayOf(t.AddDate(0, 0, -keepDays+1)))
	end := min(last, dayOf(t))
	if start > end {
		return nil, nil
	}
	at, err := time.Parse(time.DateOnly, start)
	if err != nil {
		return nil, err
	}
	var out []StatDay
	for ; dayOf(at) <= end && len(out) < keepDays; at = at.AddDate(0, 0, 1) {
		k := dayOf(at)
		sd := StatDay{Date: k, Recorded: true}
		if d := s.Days[k]; d != nil {
			sd.Day = *d
			// The stats file is local input. Pass only the known
			// counters through, even if another writer added keys.
			sd.Created = countersFor(d.Created, FromUser, FromAgent, FromInferred, FromImported)
			sd.Cleaned = countersFor(d.Cleaned, ByYou, ByAgent, ByExpiry, ByTidy)
		}
		out = append(out, sd)
	}
	return out, nil
}

func countersFor(src map[string]int, keys ...string) map[string]int {
	var out map[string]int
	for _, k := range keys {
		if n := src[k]; n > 0 {
			if out == nil {
				out = make(map[string]int)
			}
			out[k] = n
		}
	}
	return out
}
