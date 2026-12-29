package skillscan

import "slices"

// With is r and more as one report: what was read of a folder, and what
// was read beside it of one of the many that name it. r stays as it is.
func (r *Report) With(more *Report) *Report {
	if more == nil || len(more.Findings) == 0 && more.More == 0 {
		return r
	}
	list := make([]Finding, 0, len(r.Findings)+len(more.Findings))
	for _, warn := range []bool{true, false} {
		other := func(f Finding) bool { return (f.Level == Warn) != warn }
		had := slices.DeleteFunc(slices.Clone(r.Findings), other)
		// the files that weren't read at all are said after those that were
		end := len(had)
		for end > 0 && had[end-1].Kind == Unread {
			end--
		}
		list = append(list, had[:end]...)
		list = append(list, slices.DeleteFunc(slices.Clone(more.Findings), other)...)
		list = append(list, had[end:]...)
	}
	return (&Report{Findings: list, More: r.More + more.More, Off: r.Off}).First(perSkill)
}

// First is r with at most n of its findings listed, the others counted.
func (r *Report) First(n int) *Report {
	if len(r.Findings) <= n {
		return r
	}
	return &Report{Findings: slices.Clone(r.Findings[:n]), More: r.More + len(r.Findings) - n, Off: r.Off}
}
