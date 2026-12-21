package proc

import (
	"context"

	"github.com/yetone/magpie/internal/proc/bare"
)

// Ask runs a system tool (ps, lsof, pgrep) for what it prints, and returns
// once ctx ends whether or not the tool has; a tool past its time is left
// to end in the background, and the same question is refused until it has
// (bare.AskWith says why). The command is made as every other here is.
//
// A ctx with no deadline is given ten seconds.
func Ask(ctx context.Context, name string, args ...string) ([]byte, error) {
	return bare.AskWith(ctx, CommandContext, name, args...)
}
