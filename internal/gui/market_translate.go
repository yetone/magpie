package gui

import (
	"cmp"
	"context"

	"github.com/yetone/magpie/internal/access"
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

// skillAbouts answers a page asking for the descriptions of the skills
// installed in the Library in its language (GoldenLoaf12h on X). An
// installed skill can be the user's own, private one, so these have a
// question of their own (settings.TranslateSkills), over their list, and a
// yes is for the provider it named (skillsTo): with none for the one they
// would go to now, nothing goes to a model, and the page is told which it
// would be. What a yes had translated stays (kept); before any, no
// translation is given, one the market's yes had made included. A no is
// kept, and Translation turned off is off for these too. settings.json
// that can't be read is no answer: nothing is sent, and the page isn't
// told to ask, since the user may have said no. What goes out is the
// descriptions' text alone: a name the page sent is dropped here.
func skillAbouts(ctx context.Context, lang string, items []library.TranslateItem) map[string]any {
	texts := make([]library.TranslateItem, len(items))
	for i, it := range items {
		texts[i].Text = it.Text
	}
	out := map[string]any{"texts": make([]string, len(items))}
	s, err := settings.SharedChecked()
	if err != nil {
		out["unanswered"] = true
		return out
	}
	if s.Translate == "off" {
		out["off"] = true
		return out
	}
	to, _ := skillsTo(s)
	may := skillsMay(s, to)
	got := make([]string, len(texts))
	if skillsKept(s) {
		out["kept"] = true
		if may == settings.SkillsTranslated {
			got = library.TranslateAboutsBy(ctx, translateSkill, lang, texts)
		} else {
			got = library.TranslatedAbouts(lang, texts)
		}
		out["texts"] = got
	}
	left := func(i int) bool { return got[i] == "" && library.NeedsTranslation(lang, texts[i].Text) }
	switch may {
	case settings.SkillsTranslated:
		// none of them came: the page leaves the rest of its list for later
		// rather than asking a model that isn't answering for each
		needs, none := false, true
		for i, it := range texts {
			if library.NeedsTranslation(lang, it.Text) {
				needs, none = true, none && left(i)
			}
		}
		if needs && none {
			out["failed"] = true
		}
	case settings.SkillsAsWritten:
		if out["kept"] == nil {
			out["off"] = true
		}
	default:
		out["unanswered"] = true
		for i := range texts {
			if to.id != "" && left(i) {
				name, by := modelSaid(to.ref())
				out["ask"] = map[string]string{"to": to.id, "model": to.ref(), "name": name, "provider": by}
				break
			}
		}
	}
	return out
}

// skillsDest is where the installed skills' descriptions would go: the
// provider's id and its model, and, when a routing group was picked, the
// accounts the group holds them to.
type skillsDest struct {
	id, model string
	// picked: the user named the model itself in Settings
	picked bool
	hold   func(access.Identity) access.Identity
}

// ref is the model's id, "<provider>/<model>".
func (d skillsDest) ref() string { return d.id + "/" + d.model }

// skillsTo is where they would go now: to the model picked in Settings,
// else Automatic's, whatever the listings' own question was answered; the
// zero skillsDest when magpie has none. Always one provider's model: a
// routing group is its first member, since its others can be providers the
// user wasn't asked about.
func skillsTo(s settings.Settings) (skillsDest, error) { return skillsToWith(s, translateAuto) }

// skillsToWith is skillsTo with Automatic's model from auto.
func skillsToWith(s settings.Settings, auto func() (string, error)) (skillsDest, error) {
	ref, picked := s.Translate, true
	if ref == "" || ref == "off" || !pickFound(ref) {
		var err error
		if ref, err = auto(); err != nil || ref == "" {
			return skillsDest{}, err
		}
		picked = false
	}
	return skillsAt(ref, picked), nil
}

// skillsAt is skillsTo for the model ref names.
func skillsAt(ref string, picked bool) skillsDest {
	p, model, ok := provider.Resolve(ref)
	if !ok {
		return skillsDest{}
	}
	d := skillsDest{id: p.ID, model: model, picked: picked, hold: func(who access.Identity) access.Identity { return who }}
	if g, ms, ok := provider.FindGroup(ref); ok {
		d.picked = false // which provider it lands on isn't the user's pick
		d.hold = func(who access.Identity) access.Identity {
			who = who.HeldToGroup(cmp.Or(g.Name, g.ID), g.Accounts)
			for _, m := range ms {
				if m.Provider.ID == p.ID && m.Model == model {
					if m.Account != "" {
						who = who.HeldToGroup(cmp.Or(g.Name, g.ID), []string{m.Account})
					}
					break
				}
			}
			return who
		}
	}
	return d
}

// skillsKept is whether the user said yes for some provider, one removed
// since included: what was translated is shown then, whichever is used now.
func skillsKept(s settings.Settings) bool {
	for _, said := range s.TranslateSkills {
		if said != settings.SkillsAsWritten {
			return true
		}
	}
	return false
}

// skillsMay is whether the installed skills' descriptions may go to d:
// SkillsTranslated, SkillsAsWritten, or "", the user is asked. The answer
// is d's provider's own. With none for it, a model the user picked in
// Settings after a yes is their choice of where they go; and after a no
// alone, they want none translated, whichever provider it would be.
func skillsMay(s settings.Settings, d skillsDest) string {
	if said := s.TranslateSkills[d.id]; said == settings.SkillsTranslated || said == settings.SkillsAsWritten {
		return said
	}
	switch kept := skillsKept(s); {
	case kept && d.picked:
		return settings.SkillsTranslated
	case !kept && len(s.TranslateSkills) > 0:
		return settings.SkillsAsWritten
	}
	return ""
}

// skillsState is Translation's row in Settings on the installed skills'
// descriptions: where they would go now (nothing when magpie has no
// model), whether they may (skillsMay), and whether what was translated is
// shown (skillsKept).
type skillsState struct {
	To       string `json:"to,omitempty"`
	Model    string `json:"model,omitempty"`
	Name     string `json:"name,omitempty"`
	Provider string `json:"provider,omitempty"`
	Said     string `json:"said,omitempty"`
	Kept     bool   `json:"kept,omitempty"`
}

// skillsStateOf is s's skillsState, auto being Automatic's model.
func skillsStateOf(s settings.Settings, auto string) skillsState {
	to, _ := skillsToWith(s, func() (string, error) { return auto, nil })
	st := skillsState{Said: skillsMay(s, to), Kept: skillsKept(s)}
	if to.id != "" {
		st.To, st.Model = to.id, to.ref()
		st.Name, st.Provider = modelSaid(st.Model)
	}
	return st
}

// translateSkill is translateAbout for the installed skills' descriptions,
// under their own answer, read again for each ask: one taken back while a
// list is being translated stops what hasn't gone yet. The ask is held to
// the provider answered about, as a gateway key held to its models is
// (access.Identity.Models): one that fails hands it to none of its
// fallbacks, nor to the one every provider's requests go on to.
func translateSkill(ctx context.Context, system, user string) (string, error) {
	s, err := settings.SharedChecked()
	if err != nil || s.Translate == "off" {
		return "", library.ErrNoModel
	}
	to, err := skillsTo(s)
	if err != nil {
		return "", err
	}
	if to.id == "" || skillsMay(s, to) != settings.SkillsTranslated {
		return "", library.ErrNoModel
	}
	ctx = access.WithIdentity(ctx, to.hold(access.Identity{Models: []string{to.id + "/*"}}))
	return completeAs(served.Load(), gateway.OwnAgent, gateway.TranslateAgent, ctx, to.ref(), "", system, user)
}

// modelSaid is a model's name and its provider's (a routing group's alone),
// for a question to name where something would go.
func modelSaid(id string) (name, by string) {
	for _, e := range provider.Catalog() {
		if e.ID == id {
			if e.Group != "" {
				return cmp.Or(e.Name, e.Group), ""
			}
			return cmp.Or(e.Name, e.Model), cmp.Or(e.Provider.Shown(), e.Provider.ID)
		}
	}
	p, m, _ := provider.Resolve(id)
	return cmp.Or(m, id), cmp.Or(p.Shown(), p.ID)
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
