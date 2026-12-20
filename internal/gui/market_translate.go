package gui

import (
	"context"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memdistill"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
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
	return completeAs(served.Load(), gateway.OwnAgent, gateway.TranslateAgent, ctx, m, "", system, user)
}

// translateModel is the model the market's descriptions are translated
// with, so the user picks it: the one picked for it in Settings › Models
// (settings.Translate, Timzevk on X), "" when that is off, else
// translateAuto's once the user said yes to it (translateAsks). A pick
// magpie can't find any more is passed over.
func translateModel() (string, error) {
	switch v := settings.Shared().Translate; {
	case v == "off", translateAsks():
		return "", nil
	case v != "" && pickFound(v):
		return v, nil
	}
	return translateAuto()
}

// translateAuto is the model translateModel falls back on, the one
// Settings shows as Automatic (TonyRL on Discord): the one picked for
// memory's reading while its picker shows (reading or the nightly tidy
// on), else Settings › Models › Image recognition's pick, else the
// automatic one (distillAuto). A pick magpie can't find any more is
// passed over for the next. distill.json that can't be read is an error,
// not "none picked": the originals stay rather than going to a model the
// user may have turned from.
func translateAuto() (string, error) { return translateAutoWith("") }

// translateAutoWith is translateAuto reusing visionAuto when already computed
// (settingsState), avoiding a second AutoVision() pass.
func translateAutoWith(visionAuto string) (string, error) {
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
	if visionAuto != "" {
		return visionAuto, nil
	}
	return distillAuto(), nil
}

// translateOff is whether the listings are shown as written, translation
// turned off in Settings: what was translated before isn't shown either.
func translateOff() bool { return settings.Shared().Translate == "off" }

// translateAsks is whether the listings wait for the user's answer:
// nothing picked in Settings and no yes given where the listings ask
// (settings.TranslateOK). Until then nothing is sent to a model for them,
// and no translation made before is shown (freefcw on X: "不要擅自发起请求，
// 这不是你的本职工作，必须征询用户的意见").
func translateAsks() bool {
	s := settings.Shared()
	return s.Translate == "" && !s.TranslateOK
}

// translateMissing is the Translate the user picked when magpie can't
// find it any more, for the row to say; "" otherwise.
func translateMissing(v string) string {
	if v != "" && v != "off" && !pickFound(v) {
		return v
	}
	return ""
}

// pickFound is whether magpie finds the model a pick names (a provider's
// model or a routing group), as gateway's pickedMissing asks.
func pickFound(m string) bool {
	_, _, ok := provider.Resolve(m)
	return ok
}

func init() { library.SetTranslator(translateAbout) }
