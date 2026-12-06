package usage

// Plus adds d's calls, tokens, cost and timings to t, the way a summary
// sums its groups. It lives outside rowSource's files, so what uses it
// changes no session file's rows.
func (t *Totals) Plus(d Totals) { t.plus(&d) }
