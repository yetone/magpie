package usage

import (
	"strings"
	"sync"
)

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
	if sent == "" || served == "" || sent == served {
		// a model answered under the name it was asked by: SameSpelled,
		// or a group or name with no bare model, which picks none either
		return ""
	}
	// it is asked of every row a page's cells count, with a handful of
	// pairs in a whole ledger, and bareModel's patterns took a quarter of
	// a search's first pairing of 300k rows
	k := [2]string{sent, served}
	pickedMemo.RLock()
	p, ok := pickedMemo.m[k]
	pickedMemo.RUnlock()
	if ok {
		return p
	}
	p = picked(sent, served)
	pickedMemo.Lock()
	if len(pickedMemo.m) >= pickedMemoSize || pickedMemo.m == nil {
		pickedMemo.m = make(map[[2]string]string, 64)
	}
	// the strings are kept past the row they came from: copies, so a
	// chunk's rows are not held by the memo
	pickedMemo.m[[2]string{strings.Clone(sent), strings.Clone(served)}] = strings.Clone(p)
	pickedMemo.Unlock()
	return p
}

// pickedMemo is Picked's answers by the pair asked, emptied when it holds
// pickedMemoSize, so a ledger of many names costs no more than before.
var pickedMemo struct {
	sync.RWMutex
	m map[[2]string]string
}

const pickedMemoSize = 4096

// pickedWorking, when set, is called each time Picked works a pair out.
var pickedWorking func()

func picked(sent, served string) string {
	if pickedWorking != nil {
		pickedWorking()
	}
	if SameSpelled(sent, served) {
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

// usageModelKey is the case-normalized aggregation key for model after
// applying any explicit usage alias (#10290). Call pricing still runs on
// the record's verbatim Model before this key is built.
func usageModelKey(model string, alias func(string) string) string {
	if alias != nil {
		model = alias(model)
	}
	return strings.ToLower(model)
}

// pickedKey is a Models group's key and model for a call of model at
// prov that answered as served, model given as the summary counts it
// (UsageAlias'd and case-folded): "prov/model" and model for a model asked
// by its own name, "prov/router → picked" and the picked one for a router's
// call, alias and case folding applied to both.
func pickedKey(prov, model, served string, alias func(string) string) (key, shown string) {
	name, shown := pickedName(model, served, alias)
	return prov + "/" + name, shown
}

// pickedName is pickedKey's key after its "prov/", which ends in shown.
func pickedName(model, served string, alias func(string) string) (name, shown string) {
	p := Picked(model, served)
	model = usageModelKey(model, alias)
	if p == "" {
		return model, model
	}
	p = usageModelKey(p, alias)
	return model + pickedArrow + p, p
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
