package agent

// Where Codex's two compactions start on the model it runs now. The
// background one (codex_async.go) is a share of that model's window, the
// normal one a count of tokens, set in Long conversations, on the provider
// or the model, or in Codex's own config, so neither row says which comes
// first: on a 1M window the background one's 65% is 650K, a normal limit of
// 272K always came before it, and every compaction was one the turn waited
// for (zhDoveLie on X: 20 of them in one session, 105 s each, half of the
// time). Settings' row and Codex's sheet's say both.

import (
	"slices"
	"strconv"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// CodexAsyncPoints is what the row says while background compaction is on.
type CodexAsyncPoints struct {
	// Model is the one Codex's config runs; Async and Normal are where the
	// background compaction and the normal one start on it, in tokens. All
	// are left out where magpie can't tell the model's window.
	Model  string `json:"model,omitempty"`
	Async  int    `json:"async,omitempty"`
	Normal int    `json:"normal,omitempty"`
	// Late: the background one comes no sooner, so it never starts
	Late bool `json:"late,omitempty"`
	// Use is a share that has it start early enough (codexcat.AsyncShare),
	// left out where the share isn't magpie's to give: a config that sets
	// its own (Own), or a Codex that takes none (CodexAsyncHeld)
	Use int `json:"use,omitempty"`
	// Small is the smallest window among the models Codex is offered that
	// Use would have compact at less than half of what they do now, and
	// SmallAt where: the share is one for every model
	Small   int `json:"small,omitempty"`
	SmallAt int `json:"smallAt,omitempty"`
	// Own is the key of the user's in config.toml that comes before
	// magpie's (codexAsyncOwn)
	Own string `json:"own,omitempty"`
}

// CodexAsyncPointsNow is where this machine's Codex (home "" is the user's)
// compacts now, as magpie's settings and its config stand; nil while
// background compaction is off, where Codex doesn't run through magpie,
// which then writes none of it, and where there is nothing magpie knows to
// say. It reads files alone.
func CodexAsyncPointsNow(home string) *CodexAsyncPoints {
	st := settings.Load()
	if !st.CodexAsyncCompact {
		return nil
	}
	path := hostCodexConfig(home)
	model, on := codexRuns(path)
	if on != magpieID {
		// on its own provider, through magpie by its base URL
		top, _ := edit.GetTOMLTop(path, "model_provider")
		if on != "" && on != "openai" || top == magpieID || !codex(tuneHome(home)).Routed() {
			return nil
		}
	}
	defer provider.Hold()()

	held := len(CodexAsyncHeld()) > 0
	percent := st.CodexAsyncCompactPercent
	if held || percent == 0 {
		percent = codexcat.AsyncPercent
	}
	var out CodexAsyncPoints
	if out.Own = codexAsyncOwn(home); out.Own != "" {
		percent = codexAsyncOwnPercent(path, out.Own)
	}
	quiet := func() *CodexAsyncPoints {
		if out.Own == "" {
			return nil
		}
		return &CodexAsyncPoints{Own: out.Own}
	}
	if percent == 0 || model == "" || codexLimitAfterPrefix(path) {
		return quiet()
	}

	sizes := codexSizes(home, on == magpieID, st.ForAgent("codex"))
	window, limit := sizes(model)
	if window <= 0 {
		return quiet()
	}
	out.Model = model
	out.Async, out.Normal = codexcat.AsyncAt(window, percent), codexcat.NormalAt(window, limit)
	out.Late = out.Async >= out.Normal
	if !out.Late || held || out.Own != "" {
		return &out
	}
	if use, ok := codexcat.AsyncShare(window, limit); ok {
		out.Use = use
		for _, m := range codexOffered(on == magpieID, model) {
			if m.Context <= 0 || m.Context >= window || out.Small > 0 && m.Context >= out.Small {
				continue
			}
			w, l := sizes(m.ID)
			if at := codexcat.AsyncAt(w, use); w > 0 && w < window && at*2 < min(codexcat.AsyncAt(w, percent), codexcat.NormalAt(w, l)) {
				out.Small, out.SmallAt = w, at
			}
		}
	}
	return &out
}

// codexAsyncOwnPercent is the share Codex starts its background compaction
// at by the user's own key in the config at path, own (codexAsyncOwn): 0
// when that key keeps it off, or says a share Codex takes none of.
func codexAsyncOwnPercent(path, own string) int {
	feature, _, err := codexAsyncNow(path)
	if err != nil {
		return 0
	}
	switch f := feature.(type) {
	case bool:
		if f {
			return codexcat.AsyncPercent
		}
	case map[string]any:
		// the table magpie turned on has the user's share; one of theirs
		// alone is on only where it says so
		if on, _ := f["enabled"].(bool); !on && own != codexAsyncTable+"."+codexAsyncPercent {
			return 0
		}
		p, has := f[codexAsyncPercent]
		if !has {
			return codexcat.AsyncPercent
		}
		if n, _ := p.(int64); n >= 1 && n <= 100 {
			return int(n)
		}
	}
	return 0
}

// codexLimitAfterPrefix is whether the config at path has Codex count its
// limit past the conversation's opening alone
// (model_auto_compact_token_limit_scope): the normal point is then no fixed
// count of tokens to set beside the background one's.
func codexLimitAfterPrefix(path string) bool {
	return codexSet(path, "model_auto_compact_token_limit_scope") == "body_after_prefix"
}

// codexSizes gives the window Codex counts a model by and the limit of its
// normal compaction, as the list magpie hands it says them and with what
// its own config sets over that (codex-rs models-manager
// with_config_overrides); 0 where magpie doesn't know. A slug of Codex's own
// is looked for among its own models first, where magpie isn't its provider
// (asProvider), as in the list the gateway hands it (codexMerged).
func codexSizes(home string, asProvider bool, work settings.Settings) func(model string) (window, limit int) {
	overWindow, overLimit := 0, 0
	for _, h := range CodexCompactHeld(home) { // the profile's after the top's
		n, _ := strconv.Atoi(h.Value)
		if h.Key == codexCompactKey {
			overLimit = n
		} else {
			overWindow = n
		}
	}
	native := provider.CodexNativeSizes(true)
	return func(model string) (window, limit int) {
		most := 0
		if e := codexcat.OwnSizes(model); e != nil && !asProvider {
			native(e)
			window, most, limit = codexcat.SizesOf(e)
		} else {
			ms := sharedModelsWith("codex", model)
			i := slices.IndexFunc(ms, func(m catalog.Model) bool { return m.ID == model })
			if i < 0 {
				return 0, 0
			}
			window, most, limit = codexcat.Sizes(ms[i], work)
		}
		if overWindow > 0 {
			if window = overWindow; most > 0 {
				window = min(window, most)
			}
		}
		if overLimit > 0 {
			limit = overLimit
		}
		return window, limit
	}
}

// codexOffered is the models in Codex's picker: magpie's, and its own where
// magpie isn't its provider, less those the user took out of it.
func codexOffered(asProvider bool, now string) []catalog.Model {
	ms := sharedModels("codex")
	if asProvider {
		return ms
	}
	hidden, left := provider.CodexNativeHidden(), provider.CodexOwnLeftOut(now)
	for _, m := range ownCodex() {
		if !hidden[m.ID] && (left == nil || !left(m.ID)) {
			ms = append(ms, m)
		}
	}
	return ms
}
