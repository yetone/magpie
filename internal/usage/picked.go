package usage

import "strings"

// A router model asks the vendor to pick the model: Fireworks Nexus's
// auto, OpenRouter's openrouter/auto, Copilot's and Cursor's auto, another
// magpie's group/<id>. The request names the router, and the reply names
// the model that answered (Record.Served). The Usage page's Models list
// counts such calls by the model that answered, each router's apart, so
// the models behind one auto are told apart (shisheng00 on X: Fireworks
// Nexus's auto was one row whichever model answered).
//
// It lives outside rowSource's and logSource's files: the summary is
// worked out from the rows as they are, so no session file's rows and no
// log block is made again for it.

// routerNames are the bare names (bareModel) that ask a vendor's router to
// pick, as catalog's routerIDs has them: no vendor gives a model these.
var routerNames = map[string]bool{"auto": true, "default": true, "free": true}

// pickedArrow joins a router to the model it picked, in a Models group's
// ID and the name the page shows: "auto → accounts/fireworks/models/…".
const pickedArrow = " → "

// Picked is the model a router answered with: served, when sent asked a
// router to pick (routerNames, or another magpie's group) and served names
// a model, not the router itself; "" for any other call, a model asked by
// its own name and answered under it, dated or not, included.
func Picked(sent, served string) string {
	sent, served = strings.TrimSpace(sent), strings.TrimSpace(served)
	if sent == "" || served == "" || SameSpelled(sent, served) {
		return ""
	}
	if !routerNames[bareModel(sent)] && !remoteGroup(sent) {
		return ""
	}
	if routerNames[bareModel(served)] || remoteGroup(served) {
		return "" // the router named itself: no model was told
	}
	return served
}

// pickedKey is a Models group's key and model for a call of model at
// prov that answered as served, model given as the summary counts it
// (UsageAlias'd): "prov/model" and model for a model asked by its own
// name, "prov/router → picked" and the picked one for a router's call,
// alias applied to both.
func pickedKey(prov, model, served string, alias func(string) string) (key, shown string) {
	asked := model
	if alias != nil {
		model = alias(model)
	}
	p := Picked(asked, served)
	if p == "" {
		return prov + "/" + model, model
	}
	if alias != nil {
		p = alias(p)
	}
	return prov + "/" + model + pickedArrow + p, p
}

// Asked is the router a Models group's calls asked for, when its Model is
// the model the router picked (Picked); "" for a group of a model asked by
// its own name.
func (g Group) Asked() string {
	if g.Provider == "" || g.Model == "" {
		return ""
	}
	rest, ok := strings.CutPrefix(g.ID, g.Provider+"/")
	if !ok {
		return ""
	}
	if g.Host != "" {
		rest = strings.TrimSuffix(rest, " @ "+g.Host)
	}
	asked, ok := strings.CutSuffix(rest, pickedArrow+g.Model)
	if !ok || asked == "" {
		return ""
	}
	return asked
}

// PickedName is how a Models group is named: its model, or the router
// and the model it picked, "auto → kimi-k2p6".
func (g Group) PickedName() string {
	if a := g.Asked(); a != "" {
		return a + pickedArrow + g.Model
	}
	return g.Model
}
