package proc

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
)

// Matching lists the processes whose command line matches pattern, an
// extended regexp, as pgrep -f does; only Linux says their command lines
// too. An error says the system couldn't be asked, not that nothing
// matches.
func Matching(ctx context.Context, pattern string) ([]Process, error) { return matching(ctx, pattern) }

func pgrep(ctx context.Context, pattern string) ([]Process, error) {
	out, err := Ask(ctx, "pgrep", "-f", pattern)
	var none *exec.ExitError
	if errors.As(err, &none) && none.ExitCode() == 1 {
		// pgrep's own answer for no match
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ps []Process
	for _, f := range strings.Fields(string(out)) {
		if pid, err := strconv.Atoi(f); err == nil {
			ps = append(ps, Process{PID: pid})
		}
	}
	return ps, nil
}
