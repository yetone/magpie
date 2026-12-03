package gui

import (
	"context"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memdistill"
	"github.com/yetone/magpie/internal/provider"
)

// translateAbout translates the market's descriptions with the model
// magpie does its own work with (translateModel), sent through the
// gateway this process serves as magpie's own ask: routed, masked and
// counted. With no such model there is nothing to ask, and the GUI shows
// the originals.
func translateAbout(ctx context.Context, system, user string) (string, error) {
	m, err := translateModel()
	if err != nil {
		return "", err
	}
	if m == "" {
		return "", library.ErrNoModel
	}
	return completeAs(served.Load(), gateway.OwnAgent, ctx, m, "", system, user)
}

// translateModel is the model the market's descriptions are translated
// with, so the user picks it (TonyRL on Discord): the one picked for
// memory's reading while its picker shows (reading or the nightly tidy on),
// else Settings › Models › Image recognition's pick, else the automatic
// one (distillAuto). A pick magpie can't find any more is passed over
// for the next. distill.json that can't be read is an error, not "none
// picked": the originals stay rather than going to a model the user may
// have turned from.
func translateModel() (string, error) {
	st, err := memdistill.Load()
	if err != nil {
		return "", err
	}
	if m := st.Model; m != "" && (st.On || st.Dream) && pickFound(m) {
		return m, nil
	}
	if v := provider.HeldSettings().Vision; v != "" && v != "off" && pickFound(v) {
		return v, nil
	}
	return distillAuto(), nil
}

// pickFound is whether magpie finds the model a pick names (a provider's
// model or a routing group), as gateway's pickedMissing asks.
func pickFound(m string) bool {
	_, _, ok := provider.Resolve(m)
	return ok
}

func init() { library.SetTranslator(translateAbout) }
