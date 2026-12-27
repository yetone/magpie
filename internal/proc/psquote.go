package proc

import "strings"

// PowerShellQuote is s as one string of a PowerShell line, in single
// quotes, where nothing in it is run or expanded. PowerShell takes the
// curly single quotes for ' too, so any of the five ends the string, and
// each is written twice to stand for itself. A folder may be named with
// them: with ' alone doubled, resuming a session in one called
//
//	repo’;calc;‘
//
// ran the calc (#8048). Every PowerShell line magpie makes quotes with it.
func PowerShellQuote(s string) string {
	return "'" + strings.NewReplacer(
		"'", "''",
		"‘", "‘‘",
		"’", "’’",
		"‚", "‚‚",
		"‛", "‛‛",
	).Replace(s) + "'"
}
