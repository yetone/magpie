package proc

import (
	"context"
	"regexp"
)

// matching reads /proc (list), not pgrep: a container's image often has
// no pgrep, and everything read as not running there.
func matching(ctx context.Context, pattern string) ([]Process, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return pgrep(ctx, pattern)
	}
	ps, err := list(ctx, "")
	if err != nil {
		return nil, err
	}
	var found []Process
	for _, p := range ps {
		if re.MatchString(p.Args) {
			found = append(found, p)
		}
	}
	return found, nil
}
