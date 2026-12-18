package gateway

import (
	"net/http"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// AntigravityFormat is the /v1/models format Antigravity's app reads as its
// remote model catalog (its settings.json's models.listSource).
const AntigravityFormat = "antigravity"

// antigravityModels answers /v1/models?format=antigravity: the models the
// key asking may use, as Antigravity's app (2.29.0) reads a remote catalog,
// {"list": [{"modelId", "displayName", "maxTokens", "maxOutputTokens",
// "supportsImages", "supportsThinking"}]}, fetched with the gateway key as
// a bearer token.
//
// Its gateway discovery (<url>/v1/models) reads a model's id alone and
// gives one its built-in catalog doesn't know the defaults of its family,
// a window of 200K tokens whatever the model's (YujunT46308 on X): no
// field of the OpenAI list is read for it, context_window and
// context_length included. Its catalog (models.listSource, or models.list
// inline) is read first and takes a window per model as maxTokens, and a
// name as displayName, which its picker shows. A field magpie doesn't know
// is left out, and the app's family default stands for it.
//
// The app's picker (2.29.0, the model selector in its main.js) has an
// effort of its own: it gathers the models whose names end "(Low)",
// "(Medium)", "(High)", "(XHigh)" or "(Max)" into one row with a menu of
// those levels, as Google's own catalog names a model's variants (Gemini
// 3.1 Pro (High), (Low)). A model listed once had no effort to pick
// (YujunT46308 on X). So a model with two or more of those levels is
// listed once a level, "<id>:<level>" named "<name> (<Level>)", and the
// app sends the id of the one picked, which the gateway asks for that
// level as it does any model asked at an effort (askedAt).
//
// The app takes no more than AntigravityMenuMax of a gateway's entries,
// so the levels are listed only as far as they fit (antigravityFit).
func antigravityModels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"list": antigravityList(r)})
}

// antigravityList is the catalog antigravityModels gives the key asking,
// in the app's order.
func antigravityList(r *http.Request) []map[string]any {
	shown := catalogFor(r)
	labels := provider.LabelsFor(agentOf(r), shown)
	start := antigravityStartFor(r)
	list := make([]map[string]any, 0, AntigravityMenuMax)
	for _, p := range antigravityFit(shown, start) {
		e := shown[p.i]
		if len(p.levels) == 0 {
			list = append(list, antigravityEntry(e, e.ID, labels[p.i]))
		}
		for _, l := range p.levels {
			list = append(list, antigravityEntry(e, e.ID+":"+l, labels[p.i]+" ("+antigravityLevelNames[l]+")"))
		}
	}
	return list
}

// AntigravityStart is the model Antigravity's app is set to start on
// (its models.defaultModelId, without the level), "" for none of
// magpie's: the agent package reads it from the app's file.
var AntigravityStart func() string

// AntigravityStartWSL is AntigravityStart for the app in WSL mode: the
// model the config.json of a running distro's language server is set to
// start on. Read for a catalog asked from WSL, and for one asked from
// this computer when no file of this computer's says (a mirrored
// distro's server calls 127.0.0.1): the start model read from Windows'
// files alone got no levels in WSL mode unless it came early in the list
// (CyberCaius on Discord).
var AntigravityStartWSL func() string

// AntigravityMenuMax is how many of a gateway's models Antigravity's app
// takes: its language server (2.30.0 on Windows, 2.30 and 2.35.1 on
// macOS) keeps the first 32 entries of the catalog and skips the rest
// ("exceeded the maximum placeholder limit (32); skipped to prevent Model
// enum collision"), the model it is set to start on too. Listed once a
// level, 25 models were some 50 entries, and every one past the 32nd,
// Gemini's among them, was missing from its menu (0xBCD18E on X).
const AntigravityMenuMax = 32

// antigravityFit is which of shown the app's catalog lists, and at which
// levels: the first AntigravityMenuMax models, each once, and the levels
// of each (antigravityLevels) as far as the entries left fit, shared so
// that as many models as there is room for get two (an effort menu)
// before any gets a third. A model left without them is listed once by
// its id, and asked at the level picked for the app
// (provider.AgentEffort). The upstream's protocol plays no part: the app
// asks every model on Chat Completions, and the gateway sends the level
// as each upstream takes it.
//
// start, the model the app starts on, comes first: its levels are
// listed whatever else fits, the models after the 32nd it leaves room for
// left out, and it takes the last place when it is past the others. In
// list order alone, a model late in a long list was cut at the 32nd
// entry, Gemini 4 Neon with its Low and Medium only and no High or Extra
// (leslie_luo on Discord), and once the levels went only to whole models
// while they fit, the model in use got none.
func antigravityFit(shown []provider.Entry, start string) []antigravityPick {
	s, own := antigravityOwn(shown, start)
	extra := max(len(own)-1, 0)
	picks := make([]antigravityPick, min(len(shown), AntigravityMenuMax-extra))
	for k := range picks {
		picks[k].i = k
	}
	if s >= len(picks) {
		picks[len(picks)-1].i = s
	}
	room := AntigravityMenuMax - len(picks) - extra
	// the room goes round the models, one level each time round: first a
	// pair each, then a third each, and so on. Given whole, in list order,
	// the first models took every level and the ones after them none, so
	// a provider late in the list (memory on Discord: a Responses one and
	// Claude Code, after the Chat ones) had no effort in the app at all
	wants := make([][]string, len(picks))
	for k := range picks {
		if picks[k].i == s {
			picks[k].levels = own
		} else {
			wants[k] = antigravityWanted(antigravityLevels(shown[picks[k].i].Efforts))
		}
	}
	got := make([]int, len(picks))
	for n := 2; room > 0; n++ {
		grew := false
		for k := range picks {
			if room > 0 && len(wants[k]) >= n {
				got[k], room, grew = n, room-1, true
			}
		}
		if !grew {
			break
		}
	}
	for k := range picks {
		if got[k] > 0 {
			picks[k].levels = antigravityLevels(wants[k][:got[k]])
		}
	}
	return picks
}

// antigravityLevelsWanted is the order a model's levels get room in when
// not every model's fit: the pair the app's picker starts on and the one
// above it, medium and high, then low, then xhigh and max. A model cut
// short keeps the levels most picked, never Low and Medium alone
// (leslie_luo on Discord).
var antigravityLevelsWanted = []string{"medium", "high", "low", "xhigh", "max"}

// antigravityWanted is levels (antigravityLevels) in the order they get
// room in (antigravityLevelsWanted).
func antigravityWanted(levels []string) []string {
	var out []string
	for _, l := range antigravityLevelsWanted {
		if slices.Contains(levels, l) {
			out = append(out, l)
		}
	}
	return out
}

// antigravityOwn is where start is in shown, -1 for nowhere, and the
// levels it is listed at.
func antigravityOwn(shown []provider.Entry, start string) (int, []string) {
	if start == "" {
		return -1, nil
	}
	s := slices.IndexFunc(shown, func(e provider.Entry) bool { return e.ID == start })
	if s < 0 {
		return -1, nil
	}
	return s, antigravityLevels(shown[s].Efforts)
}

// AntigravityMenuModels is how many models the app's menu takes:
// AntigravityMenuMax, less the entries the levels of the model it starts
// on take beyond its first (antigravityFit).
func AntigravityMenuModels() int {
	shown, _ := provider.CatalogFor("antigravity")
	_, own := antigravityOwn(shown, antigravityStartNow())
	return AntigravityMenuMax - max(len(own)-1, 0)
}

// AntigravityUnleveled are the models the app's menu lists once by their
// id though they have levels to pick (antigravityFit gave their levels no
// room), by the names its picker shows them by. Its picker then has no
// effort for them, while the ones before them have, with the same
// efforts on in magpie (Neo on Discord): the Agents page names them.
func AntigravityUnleveled() []string {
	shown, _ := provider.CatalogFor("antigravity")
	var out, labels []string
	for _, p := range antigravityFit(shown, antigravityStartNow()) {
		if len(p.levels) > 0 || antigravityLevels(shown[p.i].Efforts) == nil {
			continue
		}
		if labels == nil {
			labels = provider.LabelsFor("antigravity", shown)
		}
		out = append(out, labels[p.i])
	}
	return out
}

// antigravityStartNow is AntigravityStart's model, "" without one.
func antigravityStartNow() string {
	if AntigravityStart == nil {
		return ""
	}
	return AntigravityStart()
}

// antigravityStartFor is the model the app that asks r is set to start
// on: a WSL distro's for a request from WSL, else this computer's, else
// a running distro's.
func antigravityStartFor(r *http.Request) string {
	wsl := func() string {
		if AntigravityStartWSL == nil {
			return ""
		}
		return AntigravityStartWSL()
	}
	if fromWSL(r) {
		if s := wsl(); s != "" {
			return s
		}
		return antigravityStartNow()
	}
	if s := antigravityStartNow(); s != "" {
		return s
	}
	return wsl()
}

// antigravityPick is a model the app's catalog lists, shown[i], and the
// levels it is listed at, none for once by its id.
type antigravityPick struct {
	i      int
	levels []string
}

// antigravityLevelNames are the levels the app's picker gathers a model's
// variants by, weakest first as it lists them, each as a name ends.
var antigravityLevelNames = map[string]string{"low": "Low", "medium": "Medium", "high": "High", "xhigh": "XHigh", "max": "Max"}

// antigravityLevels are the levels of efforts the app's picker offers,
// weakest first: none unless two or more (one is no choice, and the app
// shows a model with one by its name, level and all).
func antigravityLevels(efforts []string) []string {
	var out []string
	for _, l := range ByStrength(efforts) {
		l = strings.ToLower(l)
		if antigravityLevelNames[l] != "" && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

// AntigravityModel is the id Antigravity's app is started on for ref, a
// model or routing group of magpie's (without a level): ref at want, fitted
// to the levels the app's picker offers it (antigravityFit), else at the
// level the picker itself starts it on, medium or its weakest; ref as it
// is when the picker offers it none, as its catalog lists it so.
func AntigravityModel(ref, want string) string { return AntigravityListed(ref, ref, want) }

// AntigravityListed is ref as the app's catalog lists it while the app
// starts on start (antigravityFit): at want, fitted to the levels it is
// listed at, else medium or its weakest; by its id alone when it is listed
// once, or not at all. A model the app's settings name for one of its
// tiers (models.tiers) is named so, as one of the catalog's entries.
func AntigravityListed(ref, start, want string) string {
	shown, _ := provider.CatalogFor("antigravity")
	var levels []string
	for _, p := range antigravityFit(shown, start) {
		if shown[p.i].ID == ref {
			levels = p.levels
		}
	}
	if len(levels) == 0 {
		return ref
	}
	l := ""
	if want != "" {
		l = fitEffort(strings.ToLower(want), levels)
	}
	if !slices.Contains(levels, l) {
		l = levels[0]
		if slices.Contains(levels, "medium") {
			l = "medium"
		}
	}
	return ref + ":" + l
}

// antigravityEntry is e as the app's catalog lists it, by id and name.
func antigravityEntry(e provider.Entry, id, name string) map[string]any {
	m := map[string]any{"modelId": id, "displayName": name}
	if e.Context > 0 {
		m["maxTokens"] = e.Context
	}
	if out := antigravityOutput(e); out > 0 {
		m["maxOutputTokens"] = out
	}
	if e.Images {
		m["supportsImages"] = true
	}
	if e.Thinks() {
		m["supportsThinking"] = true
	}
	return m
}

// antigravityOutput is the maxOutputTokens Antigravity is told for e. agy
// keeps the output free of the window: its checkpoint limit is maxTokens
// less the larger of maxOutputTokens and 40000, else maxTokens less 40000,
// and must fit in maxTokens less maxOutputTokens. A vendor's figure as long
// as the window (Kimi K3's 1048576 beside its 1048576), or a routing
// group's longest member's output cut to the group's shorter window, left
// it nothing, and every swarm member failed at start ("上下文窗口 512000 /
// 最大输出 512000 / 所需上下文预算 472000", 辰林鸭 on Discord). A figure
// over three quarters of the window is a budget the request and the reply
// share, and a quarter of the window is told instead; a Max output the
// user typed, on the model or on the group (Entry.OutputSet), is told as
// they typed it, within the window.
func antigravityOutput(e provider.Entry) int {
	out := e.PublishedOutput()
	if !e.OutputSet && e.Context > 0 && out > e.Context/4*3 {
		return e.Context / 4
	}
	return out
}
