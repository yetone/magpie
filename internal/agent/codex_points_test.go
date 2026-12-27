package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// zhDoveLie on X (v0.1.7862, the Codex app): a 1M model, the background
// compaction at its own 65%, 650K, and the normal one at 272K, which always
// came first; 20 times in a session the turn waited for it. The row says
// both points for the model Codex runs, however the normal one is set, says
// when the background one is no sooner, and offers a share that is.
func TestCodexAsyncPoints(t *testing.T) {
	home, _ := codexHome(t, `{"OPENAI_API_KEY":"sk-x"}`, "")
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"), []byte(`{"models":[
		{"slug":"gpt-6","display_name":"GPT-6","priority":1,"visibility":"list","context_window":272000,"max_context_window":872000}]}`), 0o644)
	saveRelay(t, "big", "small", "mystery")
	// a window the user typed: magpie's default 272K gives way to it
	if err := provider.Save(provider.Provider{ID: "typed", Name: "Typed", Key: "k", Chat: "http://127.0.0.1:1/v1",
		Models: []string{"big"}, Contexts: map[string]int{"big": 1000000}}); err != nil {
		t.Fatal(err)
	}
	const (
		onBig   = "model = \"relay/big\"\nmodel_provider = \"magpie\"\n"
		off     = "\n[features]\nasync_compaction = false\n"
		bare    = "\n[features]\nasync_compaction = true\n"
		scoped  = "model_auto_compact_token_limit_scope = \"body_after_prefix\"\n"
		table   = "\n[features.async_compaction]\n"
		percKey = "features.async_compaction.model_async_compact_threshold_percent"
	)
	base := "openai_base_url = \"" + here(home).codexURL() + "\"\n"
	on := settings.Settings{CodexAsyncCompact: true}
	with := func(f func(*settings.Settings)) settings.Settings {
		s := on
		f(&s)
		return s
	}
	late := CodexAsyncPoints{Model: "relay/big", Async: 650000, Normal: 272000, Late: true, Use: 19, Small: 272000, SmallAt: 51680}
	for _, c := range []struct {
		name, config string
		s            settings.Settings
		held         []CodexReader
		want         *CodexAsyncPoints
	}{
		{"the reporter's: 1M compacted at 272K", onBig, on, nil, &late},
		{"the switch off", onBig, settings.Settings{}, nil, nil},
		{"a share that comes first", onBig, with(func(s *settings.Settings) { s.CodexAsyncCompactPercent = 19 }), nil,
			&CodexAsyncPoints{Model: "relay/big", Async: 190000, Normal: 272000}},
		{"a share still too late", onBig, with(func(s *settings.Settings) { s.CodexAsyncCompactPercent = 30 }), nil,
			&CodexAsyncPoints{Model: "relay/big", Async: 300000, Normal: 272000, Late: true, Use: 19}},
		{"a smaller window", "model = \"relay/small\"\nmodel_provider = \"magpie\"\n", on, nil,
			&CodexAsyncPoints{Model: "relay/small", Async: 176800, Normal: 244800}},

		// each way the normal one is set
		{"a window the user typed", "model = \"typed/big\"\nmodel_provider = \"magpie\"\n", on, nil,
			&CodexAsyncPoints{Model: "typed/big", Async: 650000, Normal: 900000}},
		{"272K typed over it", "model = \"typed/big\"\nmodel_provider = \"magpie\"\n", with(func(s *settings.Settings) { s.CompactAt = 272000 }), nil,
			&CodexAsyncPoints{Model: "typed/big", Async: 650000, Normal: 272000, Late: true, Use: 19, Small: 272000, SmallAt: 51680}},
		{"Long conversations at 700K", onBig, with(func(s *settings.Settings) { s.CompactAt = 700000 }), nil,
			&CodexAsyncPoints{Model: "relay/big", Async: 650000, Normal: 700000}},
		{"both at once is too late", onBig, with(func(s *settings.Settings) { s.CompactAt = 650000 }), nil,
			&CodexAsyncPoints{Model: "relay/big", Async: 650000, Normal: 650000, Late: true, Use: 46}},
		{"Full window", onBig, with(func(s *settings.Settings) { s.FullContext = true }), nil,
			&CodexAsyncPoints{Model: "relay/big", Async: 650000, Normal: 900000}},
		{"Default window", onBig, with(func(s *settings.Settings) { s.FullContext, s.DefaultWindow = true, true }), nil,
			&CodexAsyncPoints{Model: "relay/big", Async: 650000, Normal: 900000}},
		{"Codex's own over every agent's", onBig, with(func(s *settings.Settings) {
			s.CompactAt = 700000
			s.AgentCompacts = map[string]settings.AgentCompact{"codex": {At: 400000}, "claude": {At: 100000}}
		}), nil, &CodexAsyncPoints{Model: "relay/big", Async: 650000, Normal: 400000, Late: true, Use: 28, Small: 272000, SmallAt: 76160}},
		{"at 80% of the window", onBig, with(func(s *settings.Settings) {
			s.FullContext, s.AgentCompactPcts = true, map[string]int{"codex": 80}
		}), nil, &CodexAsyncPoints{Model: "relay/big", Async: 650000, Normal: 800000}},
		{"the model's own Compact at", onBig, with(func(s *settings.Settings) { s.ModelCompacts = map[string]int{"relay/big": 800000} }), nil,
			&CodexAsyncPoints{Model: "relay/big", Async: 650000, Normal: 800000}},
		{"its provider's", onBig, with(func(s *settings.Settings) { s.ModelCompacts = map[string]int{"relay/*": 750000} }), nil,
			&CodexAsyncPoints{Model: "relay/big", Async: 650000, Normal: 750000}},
		{"the limit in config.toml", "model_auto_compact_token_limit = 800_000\n" + onBig, on, nil,
			&CodexAsyncPoints{Model: "relay/big", Async: 650000, Normal: 800000}},
		{"the window in config.toml", "model_context_window = 400000\n" + onBig, on, nil,
			&CodexAsyncPoints{Model: "relay/big", Async: 260000, Normal: 272000}},
		{"the limit in the profile picked", "model_auto_compact_token_limit = 800000\nprofile = \"p\"\n" + onBig + "\n[profiles.p]\nmodel_auto_compact_token_limit = 700000\n", on, nil,
			&CodexAsyncPoints{Model: "relay/big", Async: 650000, Normal: 700000}},
		{"the profile's model", "model = \"gpt-6\"\nprofile = \"p\"\n\n[profiles.p]\nmodel = \"relay/small\"\nmodel_provider = \"magpie\"\n", on, nil,
			&CodexAsyncPoints{Model: "relay/small", Async: 176800, Normal: 244800}},

		// the user's own [features.async_compaction] comes before the row
		{"their own share", onBig + table + "enabled = true\nmodel_async_compact_threshold_percent = 20\n", on, nil,
			&CodexAsyncPoints{Model: "relay/big", Async: 200000, Normal: 272000, Own: percKey}},
		{"their own share, too late", onBig + table + "enabled = true\nmodel_async_compact_threshold_percent = 80\n", with(func(s *settings.Settings) { s.CodexAsyncCompactPercent = 19 }), nil,
			&CodexAsyncPoints{Model: "relay/big", Async: 800000, Normal: 272000, Late: true, Own: percKey}},
		{"their own bare true is 65%", onBig + bare, with(func(s *settings.Settings) { s.CodexAsyncCompactPercent = 19 }), nil,
			&CodexAsyncPoints{Model: "relay/big", Async: 650000, Normal: 272000, Late: true, Own: "features.async_compaction"}},
		{"turned off by their own", onBig + off, on, nil, &CodexAsyncPoints{Own: "features.async_compaction"}},
		{"their own table turned off", onBig + table + "enabled = false\n", on, nil, &CodexAsyncPoints{Own: "features.async_compaction.enabled"}},

		// a Codex before 0.163 takes no share: it runs at 65%
		{"an older Codex", onBig, with(func(s *settings.Settings) { s.CodexAsyncCompactPercent = 19 }), []CodexReader{{Kind: "cli", Version: "0.162.1"}},
			&CodexAsyncPoints{Model: "relay/big", Async: 650000, Normal: 272000, Late: true}},

		// Codex on its own provider, through magpie by its base URL
		{"Codex's own model", base + "model = \"gpt-6\"\n", on, nil, &CodexAsyncPoints{Model: "gpt-6", Async: 176800, Normal: 244800}},
		{"its window at most its largest", base + "model_context_window = 1000000\nmodel = \"gpt-6\"\n", on, nil,
			&CodexAsyncPoints{Model: "gpt-6", Async: 566800, Normal: 784800}},
		{"magpie's model beside it", base + "model = \"relay/big\"\n", on, nil, &late},

		// nothing known to say
		{"no window known", "model = \"relay/mystery\"\nmodel_provider = \"magpie\"\n", on, nil, nil},
		{"a model magpie hasn't", "model = \"gone/x\"\nmodel_provider = \"magpie\"\n", on, nil, nil},
		{"no model named", "model_provider = \"magpie\"\n", on, nil, nil},
		{"not through magpie", "model = \"gpt-6\"\n", on, nil, nil},
		{"another provider", base + "model = \"gpt-6\"\nmodel_provider = \"azure\"\n", on, nil, nil},
		{"the limit counted past the prefix", scoped + onBig, on, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte(c.config), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := settings.Save(c.s); err != nil {
				t.Fatal(err)
			}
			provider.Changed()
			setCodexAsyncHeld(t, c.held)
			got := CodexAsyncPointsNow("")
			if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
				t.Fatalf("points %+v; want %+v", got, c.want)
			}
		})
	}
}

// Turned on in magpie, the table magpie wrote is no key of the user's: the
// row's own share is what counts, before and after the sync that writes it.
func TestCodexAsyncPointsOnceWritten(t *testing.T) {
	home, read := codexHome(t, `{"OPENAI_API_KEY":"sk-x"}`, "")
	saveRelay(t, "big")
	codexReadersAre(t, "0.163.0")
	setCodexAsyncHeld(t, nil)
	cx := codex(home)
	if err := cx.Fields[0].Set("relay/big"); err != nil {
		t.Fatal(err)
	}
	setAsyncCompact(t, true, 19)
	want := CodexAsyncPoints{Model: "relay/big", Async: 190000, Normal: 272000}
	if got := CodexAsyncPointsNow(""); got == nil || *got != want {
		t.Fatalf("before the sync: %+v; want %+v", got, want)
	}
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if feature, _ := asyncOf(t, read()); feature.(map[string]any)[codexAsyncPercent] != int64(19) {
		t.Fatalf("not written:\n%s", read())
	}
	if got := CodexAsyncPointsNow(""); got == nil || *got != want {
		t.Fatalf("after it: %+v; want %+v", got, want)
	}
	// a new share, not synced yet
	setAsyncCompact(t, true, 0)
	if got := CodexAsyncPointsNow(""); got == nil || got.Async != 650000 || got.Own != "" || got.Use != 19 {
		t.Fatalf("a share just typed away: %+v", got)
	}
}

// saveRelay adds a relay whose own list says its models' windows: 1M for
// big, 272K for small, none for another.
func saveRelay(t *testing.T, models ...string) {
	t.Helper()
	const url = "http://127.0.0.1:1/v1"
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: url, Models: models}); err != nil {
		t.Fatal(err)
	}
	var live []catalog.Model
	for _, m := range models {
		live = append(live, catalog.Model{ID: m, Context: map[string]int{"big": 1000000, "small": 272000}[m]})
	}
	if err := catalog.SaveLive("relay", url, live); err != nil {
		t.Fatal(err)
	}
}

// setCodexAsyncHeld has the last sync have held the share out for rs, put
// back when the test ends.
func setCodexAsyncHeld(t *testing.T, rs []CodexReader) {
	t.Helper()
	set := func(rs []CodexReader) (was []CodexReader) {
		codexAsyncHeld.Lock()
		defer codexAsyncHeld.Unlock()
		was, codexAsyncHeld.rs = codexAsyncHeld.rs, rs
		return was
	}
	was := set(rs)
	t.Cleanup(func() { set(was) })
}
