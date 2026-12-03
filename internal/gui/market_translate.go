package gui

import (
	"context"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
)

// translateAbout translates the market's descriptions with the model
// magpie picks for its own work (memory's reading takes the same,
// distillAuto), sent through the gateway this process serves as
// magpie's own ask: routed, masked and counted. With no such model there
// is nothing to ask, and the GUI shows the originals.
func translateAbout(ctx context.Context, system, user string) (string, error) {
	m := distillAuto()
	if m == "" {
		return "", library.ErrNoModel
	}
	return completeAs(served.Load(), gateway.OwnAgent, ctx, m, "", system, user)
}

func init() { library.SetTranslator(translateAbout) }
