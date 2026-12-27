package codexcat

// The window and the compact limit magpie writes in each entry of Codex's
// catalog, and from them the two points Codex compacts at: its normal
// compaction, which the turn waits for, and its background one, which goes
// on beside it ([features.async_compaction], internal/agent/codex_async.go).
// An entry comes from one of three places (entriesAt), and each says its
// window and limit here, so Sizes, which gives them without making the
// entry, can't say others than Codex reads.

import (
	"cmp"
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// AsyncPercent is the share of a model's window past which Codex starts its
// background compaction when its config names none (codex-rs core/src/config,
// DEFAULT_ASYNC_COMPACTION_THRESHOLD_PERCENT, rust-v0.163.0 to v0.180.0).
const AsyncPercent = 65

// NormalAt is where Codex's normal compaction starts on a model of window
// and limit (its auto_compact_token_limit, 0 for none): the limit, at 90%
// of the window at most (codex-rs ModelInfo::auto_compact_token_limit). 0
// when neither is known.
func NormalAt(window, limit int) int {
	if window <= 0 {
		return max(0, limit)
	}
	most := window * 9 / 10
	if limit > 0 {
		return min(limit, most)
	}
	return most
}

// AsyncAt is where the background one starts at percent of window. Codex
// takes the share of the whole window, not of the 95% of it a turn may
// fill, and never starts it past NormalAt, so it helps only below that.
func AsyncAt(window, percent int) int { return window * percent / 100 }

// AsyncShare is a share that has the background compaction start well
// before the normal one, ok false where no whole percent does. It stands to
// NormalAt as Codex's own 65% does to its own 90%, rounded down: the room
// Codex leaves a background compaction to finish in on a model with no
// limit of its own, 28% of the normal point or a little more. On a 1M
// window compacted at 272K that is 19%, 190K: 82K of room.
func AsyncShare(window, limit int) (percent int, ok bool) {
	if window <= 0 {
		return 0, false
	}
	normal := NormalAt(window, limit)
	// + 1: normal was rounded down, which would make 64% of a window
	// that isn't a multiple of ten
	percent = max(1, (normal+1)*AsyncPercent*100/90/window)
	return percent, AsyncAt(window, percent) < normal
}

// Sizes is the window Codex counts model m of magpie's by (its
// context_window, else its max_context_window), the most a config's
// model_context_window makes of it, and its auto_compact_token_limit, as
// entriesAt writes them in Codex's catalog; 0 where its entry has none.
// work is the settings for Codex (Settings.ForAgent).
func Sizes(m catalog.Model, work settings.Settings) (window, most, limit int) {
	if slug, ok := OwnSlug(m); ok {
		if l, ok := CacheListings()[slug]; ok {
			e := l.sizes()
			ownSizes(e, m, work)
			return SizesOf(e)
		}
	}
	var raw *entrySizes
	if len(m.Codex) > 0 && json.Unmarshal(m.Codex, &raw) == nil && raw != nil {
		window, most, limit = raw.tokens()
		e := CacheListing{Context: window, MaxContext: most, Compact: limit}.sizes()
		listedSizes(e, m, work)
		return SizesOf(e)
	}
	c, l := madeSizes(m, work)
	if c != nil {
		window = *c
	}
	if l != nil {
		limit = *l
	}
	return window, 0, limit
}

// entrySizes is an entry's window and limit; any, as CacheEntries reads
// them: a field of another type is that field missing.
type entrySizes struct {
	Context    any `json:"context_window"`
	MaxContext any `json:"max_context_window"`
	Compact    any `json:"auto_compact_token_limit"`
}

func (s entrySizes) tokens() (window, most, limit int) {
	return tokens(s.Context), tokens(s.MaxContext), tokens(s.Compact)
}

func tokens(v any) int {
	switch v := v.(type) {
	case float64:
		return max(0, int(v))
	case int:
		return max(0, v)
	}
	return 0
}

// sizes is l's window and limit as an entry of Codex's cache has them.
func (l CacheListing) sizes() map[string]any {
	e := map[string]any{}
	for k, n := range map[string]int{"context_window": l.Context, "max_context_window": l.MaxContext, "auto_compact_token_limit": l.Compact} {
		if n > 0 {
			e[k] = float64(n)
		}
	}
	return e
}

// OwnSizes is the entry of one of Codex's own models, its slug, window and
// limit alone, for the caller to put the user's on (provider.CodexNativeSizes); nil
// when Codex's cache has no such model.
func OwnSizes(slug string) map[string]any {
	l, ok := CacheListings()[slug]
	if !ok {
		return nil
	}
	e := l.sizes()
	e["slug"] = slug
	return e
}

// SizesOf is the window, the most and the limit entry e says, as Sizes.
func SizesOf(e map[string]any) (window, most, limit int) {
	most = tokens(e["max_context_window"])
	return cmp.Or(tokens(e["context_window"]), most), most, tokens(e["auto_compact_token_limit"])
}

// ownSizes puts the window and limit of m on e, the entry of Codex's own it
// is reached as.
func ownSizes(e map[string]any, m catalog.Model, work settings.Settings) {
	// the window as magpie resolves it — the one the user set,
	// else the account's list's — not the cache's, which is what
	// magpie last handed Codex (#674)
	Window(e, m.Context, 0)
	// and where the user has Codex compact it, at the percent
	// picked for Codex, as the entries magpie makes say it: the
	// threshold set on the model or its provider, else the Compact
	// at picked for Codex, which holds on Codex's own models too;
	// under magpie's default another magpie's model keeps the
	// limit that magpie gave it, as listedEntry keeps it.
	// hxy920830 on X: a Remote magpie's codex/gpt-6.2-astra, 872K
	// window, took this branch from the local Codex's cache and
	// lost both the remote's 272K and the local 272K picked, so
	// Codex ran it toward 90% of 872K
	at := cmp.Or(m.Compact, work.CompactTyped())
	if at == 0 && !strings.HasPrefix(m.ID, "codex/") {
		at = listedLimit(m.Codex)
	}
	Compacts(e, settings.AtPercent(at, work.CompactPercent("codex")), true)
}

// listedSizes puts them on e, the entry m's vendor lists for Codex.
func listedSizes(e map[string]any, m catalog.Model, work settings.Settings) {
	if c := m.Context; c > 0 {
		// the window magpie resolves (the user's, else this entry's own),
		// and where the user has Codex compact it, theirs alone: not
		// magpie's default working window, as the vendor said its own
		Window(e, c, 0)
		w := c
		if m.Compact > 0 {
			w = min(c, m.Compact)
		} else if work.CompactAt > 0 {
			w = work.Working(c)
		}
		// and the percent of it the user picked for Codex
		// (AgentCompactPcts)
		w = settings.AtPercent(w, work.CompactPercent("codex"))
		if w < c {
			e["auto_compact_token_limit"] = w
		}
	} else if w, p := m.Compact, work.CompactPercent("codex"); w > 0 || work.CompactAt > 0 && !work.FullContext || p > 0 && p < 100 {
		w = cmp.Or(w, work.CompactAt)
		if w == 0 || p > 0 && p < 100 {
			// the percent picked is of the vendor's own window, else of
			// the threshold the user set
			if n, ok := e["context_window"].(float64); ok && n > 0 && (w == 0 || int(n) < w) {
				w = int(n)
			}
			w = settings.AtPercent(w, p)
		}
		// no window magpie knows: the user's threshold still holds,
		// under the vendor's own window and limit where it says them
		if n, ok := e["context_window"].(float64); ok && n > 0 && int(n) <= w {
			w = 0
		}
		if l, ok := e["auto_compact_token_limit"].(float64); ok && l > 0 && int(l) < w {
			w = 0
		}
		if w > 0 {
			e["auto_compact_token_limit"] = w
		}
	}
}

// madeSizes is the window and limit of the entry magpie makes for m, nil
// where it says none.
func madeSizes(m catalog.Model, work settings.Settings) (context, limit *int) {
	if c := m.Context; c > 0 {
		// the model's or its provider's threshold, else the one for
		// every model (#876), which by default holds an OpenAI model
		// to the window Codex's own catalog does (Working: GPT-6.1
		// Terra's 500K, @flower__daisy on X); one at or above c is
		// its whole window.
		// A DeepSeek model too, though DeepSeek's own Codex setup
		// compacts at none of its 1M: magpie's 272K came of a
		// DeepSeek report (e950eb080: turns of ~550K waited 70-90s
		// for a first token), and Full window or the model's own
		// Compact at gives it the whole window
		w := Working(work, m.ID, c)
		if m.Compact > 0 {
			w = min(c, m.Compact)
		}
		context = &c
		// at the percent of that window the user picked for Codex
		// (AgentCompactPcts), the whole window's under Full window:
		// Codex has no percent of its own, only this limit in tokens
		if p := work.CompactPercent("codex"); p > 0 && p < 100 {
			w = settings.AtPercent(w, p)
		}
		if w < c {
			limit = &w
		}
	} else if w := cmp.Or(m.Compact, unknownWorking(work, m.ID)); w > 0 {
		// a window magpie doesn't know (a relay listing none, a
		// model models.dev lacks): Codex compacts at no point on an
		// entry with neither a window nor a limit, and after the
		// vendor's "too long" it only errors again until a manual
		// /compact (jiangguochao666 on X). The threshold alone is
		// one Codex compacts at (ModelInfo::auto_compact_token_limit)
		w = settings.AtPercent(w, work.CompactPercent("codex"))
		limit = &w
	}
	return context, limit
}
