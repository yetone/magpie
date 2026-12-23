package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func piSave(t *testing.T, ps ...provider.Provider) {
	t.Helper()
	for _, p := range ps {
		if p.Name == "" {
			p.Name = p.ID
		}
		if p.Key == "" {
			p.Key = "k"
		}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
}

func piGroups(t *testing.T, gs ...provider.Group) {
	t.Helper()
	for _, g := range gs {
		g.Name = g.ID
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
}

// piWritten are the entries of the models.json written for Pi set to model,
// every model asked on api, or each on its own for "".
func piWritten(t *testing.T, home, model, api string) map[string]map[string]any {
	t.Helper()
	a := pi(home)
	if err := a.Field("model").Set("magpie/" + model); err != nil {
		t.Fatal(err)
	}
	if api != "" {
		if err := a.Field("protocol").Set(api); err != nil {
			t.Fatal(err)
		}
	}
	return piCacheEntries(t, home)
}

// wantPiCache checks entries' promptCache: {short}, {short, long} or none.
func wantPiCache(t *testing.T, entries map[string]map[string]any, want map[string][]float64) {
	t.Helper()
	for ref, w := range want {
		e, ok := entries[ref]
		if !ok {
			t.Errorf("%s isn't in models.json: %v", ref, keysOf(entries))
			continue
		}
		var c any
		switch len(w) {
		case 1:
			c = map[string]any{"short": w[0]}
		case 2:
			c = map[string]any{"short": w[0], "long": w[1]}
		}
		if got := e["promptCache"]; !reflect.DeepEqual(got, c) {
			t.Errorf("%s (api %v): promptCache %v, want %v", ref, e["api"], got, c)
		}
	}
}

// fysly on X: Pi warms a model's cache only when the model declares how
// long it lasts, and none of the models they had through magpie did. Kimi
// publishes five minutes for K3 and K3.1 Pro on its own API, so those say
// so, with the price of a cache read Pi weighs a replay by. Not the Kimi
// models it publishes none for, the same name at a relay or on a Kimi Code
// membership, another vendor's model, or a provider with a second key: a
// conversation's first request isn't kept to its key until it is answered,
// and each organization has its own cache.
func TestPiKimiPromptCache(t *testing.T) {
	short, none := []float64{300}, []float64(nil)
	want := map[string][]float64{
		"moonshot/kimi-k3":                 short,
		"moonshot/kimi-k3.1-pro":           short,
		"moonshot/kimi-k3.1-pro-highspeed": short,
		"moonshot/kimi-k2.7-code":          none,
		"moonshot/kimi-k3.2-flash":         none,
		"cn/kimi-k3":                       short,
		"one-on/kimi-k3":                   short,
		"two/kimi-k3":                      none,
		"relay/kimi-k3":                    none,
		"relay/moonshotai/kimi-k3":         none,
		"code/kimi-k3":                     none,
		"deepseek/deepseek-v4":             none,
		"claude-key/claude-opus-5-5":       {300, 3600},
	}
	for _, api := range []string{"", "openai-completions", "openai-responses", "anthropic-messages"} {
		t.Run(api, func(t *testing.T) {
			home := syncHome(t)
			if err := os.WriteFile(catalog.CachePath(), []byte(`{"moonshotai":{"id":"moonshotai","models":{
				"kimi-k3":{"id":"kimi-k3","reasoning":true,"cost":{"input":3,"output":15,"cache_read":0.3,"cache_write":3}},
				"kimi-k3.1-pro":{"id":"kimi-k3.1-pro","reasoning":true,"cost":{"input":2,"output":10,"cache_read":0.2,"cache_write":2}},
				"kimi-k3.1-pro-highspeed":{"id":"kimi-k3.1-pro-highspeed","reasoning":true,"cost":{"input":4,"output":20,"cache_read":0.2,"cache_write":4}}}}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			catalog.Reset()
			kimi := provider.Provider{ID: "moonshot", Preset: "moonshot", Catalog: "moonshotai", Chat: "https://api.moonshot.ai/v1", Anthropic: "https://api.moonshot.ai/anthropic",
				Models: []string{"kimi-k3", "kimi-k3.1-pro", "kimi-k3.1-pro-highspeed", "kimi-k2.7-code", "kimi-k3.2-flash"}}
			cn := provider.Provider{ID: "cn", Preset: "moonshot-cn", Catalog: "moonshotai", Chat: "https://api.moonshot.cn/v1", Anthropic: "https://api.moonshot.cn/anthropic", Models: []string{"kimi-k3"}}
			two, off := kimi, kimi
			two.ID, two.Models, two.Keys = "two", []string{"kimi-k3"}, []provider.KeyAccount{{Key: "k2"}}
			off.ID, off.Models, off.Keys = "one-on", []string{"kimi-k3"}, []provider.KeyAccount{{Key: "k2", Off: true}}
			piSave(t, kimi, cn, two, off,
				provider.Provider{ID: "relay", Chat: "https://relay.example/v1", Models: []string{"kimi-k3", "moonshotai/kimi-k3"}},
				provider.Provider{ID: "code", Chat: "https://api.kimi.com/coding/v1", Models: []string{"kimi-k3"}},
				provider.Provider{ID: "deepseek", Chat: "https://api.deepseek.com/v1", Models: []string{"deepseek-v4"}},
				provider.Provider{ID: "claude-key", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5"}})
			w := want
			if api != "" && api != "anthropic-messages" {
				// the gateway asks it on Messages and marks five minutes
				w = map[string][]float64{}
				for k, v := range want {
					w[k] = v
				}
				w["claude-key/claude-opus-5-5"] = short
			}
			entries := piWritten(t, home, "moonshot/kimi-k3", api)
			wantPiCache(t, entries, w)
			for _, ref := range []string{"moonshot/kimi-k3", "moonshot/kimi-k3.1-pro", "moonshot/kimi-k3.1-pro-highspeed", "cn/kimi-k3"} {
				if c, _ := entries[ref]["cost"].(map[string]any); c == nil || c["cacheRead"] == nil || c["cacheRead"] == 0.0 {
					t.Errorf("%s: cost %v has no price of a cache read, so Pi warms nothing", ref, entries[ref]["cost"])
				}
				// Pi doesn't replay a Messages request that thinks on a budget
				if got := entries[ref]["api"]; api == "" && got != nil {
					t.Errorf("%s is asked on %v, want Chat", ref, got)
				}
			}
		})
	}
}

// A Claude Pi asks on Chat, by hand or in a provider that lists it there,
// is asked on Messages by the gateway where the provider has them, which
// marks the prompt for five minutes; at a relay of Chat alone nobody marks
// it. One asked for a thinking budget (before Claude's adaptive thinking)
// has none on Chat: at one token the budget goes, and the cache with it.
func TestPiClaudeOnChatPromptCache(t *testing.T) {
	home := syncHome(t)
	piSave(t,
		provider.Provider{ID: "both", Chat: "http://127.0.0.1:2/v1", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5", "claude-sonnet-4-5", "glm-5.3"}},
		provider.Provider{ID: "chat", Chat: "http://127.0.0.1:2/v1", Models: []string{"claude-opus-5-5"}},
		provider.Provider{ID: "gpt", Responses: "http://127.0.0.1:2/v1", Models: []string{"gpt-6-sol"}})
	wantPiCache(t, piWritten(t, home, "both/claude-opus-5-5", "openai-completions"), map[string][]float64{
		"both/claude-opus-5-5":   {300},
		"both/claude-sonnet-4-5": nil,
		"both/glm-5.3":           nil,
		"chat/claude-opus-5-5":   nil,
		"gpt/gpt-6-sol":          nil,
	})
	wantPiCache(t, piWritten(t, home, "both/claude-opus-5-5", "anthropic-messages"), map[string][]float64{
		"both/claude-opus-5-5":   {300, 3600},
		"both/claude-sonnet-4-5": {300, 3600},
		"both/glm-5.3":           nil,
		"chat/claude-opus-5-5":   nil,
		"gpt/gpt-6-sol":          nil,
	})
}

// A group declares the shortest its members keep a cache, and only where
// each one's is known: a replay may reach any of them. Beside a Claude one
// of an unknown lifetime leaves it Claude's five minutes (#5037). Its name
// is only a name: a group called gpt-best of a DeepSeek declares nothing.
// Beside a Gemini at Google's own API it declares none: the gateway raises a
// small reply limit there, so a replay is a real turn.
// In turn, the next message goes to another member, which hasn't what a
// replay kept.
func TestPiGroupPromptCacheByMembers(t *testing.T) {
	home := syncHome(t)
	kimi := provider.Provider{ID: "moonshot", Preset: "moonshot", Chat: "https://api.moonshot.ai/v1", Models: []string{"kimi-k3", "kimi-k3.1-pro"}}
	keys := provider.Provider{ID: "keys", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5"}, Keys: []provider.KeyAccount{{Key: "k2"}}}
	turns := keys
	turns.ID, turns.Routing = "turns", provider.Rotate
	stays := turns
	stays.ID, stays.Affinity = "stays", provider.AffinitySession
	piSave(t, kimi, keys, turns, stays,
		provider.Provider{ID: "ap", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5", "claude-sonnet-5"}},
		provider.Provider{ID: "oa", Responses: "http://127.0.0.1:2/v1", Models: []string{"gpt-6-sol", "gpt-6.2-astra"}},
		provider.Provider{ID: "google", Chat: "https://generativelanguage.googleapis.com/v1beta/openai", Models: []string{"gemini-4-hydrogen"}},
		provider.Provider{ID: "ds", Chat: "http://127.0.0.1:2/v1", Models: []string{"deepseek-v4"}})
	piGroups(t,
		provider.Group{ID: "kimi-one", Members: []string{"moonshot/kimi-k3"}},
		provider.Group{ID: "kimi-two", Members: []string{"moonshot/kimi-k3", "moonshot/kimi-k3.1-pro"}},
		provider.Group{ID: "kimi-ds", Members: []string{"moonshot/kimi-k3", "ds/deepseek-v4"}},
		provider.Group{ID: "claudes", Members: []string{"ap/claude-opus-5-5", "ap/claude-sonnet-5"}},
		provider.Group{ID: "claude-ds", Members: []string{"ap/claude-opus-5-5", "ds/deepseek-v4"}},
		provider.Group{ID: "both-gpt", Members: []string{"oa/gpt-6-sol", "oa/gpt-6.2-astra"}},
		provider.Group{ID: "claude-gemini", Members: []string{"ap/claude-opus-5-5", "google/gemini-4-hydrogen"}},
		provider.Group{ID: "gpt-ds", Members: []string{"oa/gpt-6-sol", "ds/deepseek-v4"}},
		provider.Group{ID: "gpt-best", Members: []string{"ds/deepseek-v4"}},
		provider.Group{ID: "claude-best", Members: []string{"ds/deepseek-v4"}},
		provider.Group{ID: "in-turn", Members: []string{"ap/claude-opus-5-5", "ap/claude-sonnet-5"}, Routing: provider.Rotate},
		provider.Group{ID: "in-turn-stays", Members: []string{"ap/claude-opus-5-5", "ap/claude-sonnet-5"}, Routing: provider.Rotate, Affinity: provider.AffinitySession},
		provider.Group{ID: "in-turn-keys", Members: []string{"keys/claude-opus-5-5"}, Routing: provider.Rotate})
	wantPiCache(t, piWritten(t, home, "ap/claude-opus-5-5", ""), map[string][]float64{
		"group/kimi-one":        {300},
		"group/kimi-two":        nil,
		"group/kimi-ds":         nil,
		"group/claudes":         {300},
		"group/claude-ds":       {300},
		"group/both-gpt":        {300},
		"group/claude-gemini":   nil,
		"group/gpt-best":        nil,
		"group/claude-best":     nil,
		"group/in-turn":         nil,
		"group/in-turn-stays":   {300},
		"group/in-turn-keys":    nil,
		"keys/claude-opus-5-5":  {300, 3600},
		"turns/claude-opus-5-5": nil,
		"stays/claude-opus-5-5": {300, 3600},
		"oa/gpt-6-sol":          {300},
		"ds/deepseek-v4":        nil,
	})
	for _, api := range []string{"anthropic-messages", "openai-responses"} {
		wantPiCache(t, piWritten(t, home, "ap/claude-opus-5-5", api), map[string][]float64{
			"group/gpt-best":    nil,
			"group/gpt-ds":      nil,
			"group/claude-best": nil,
			"group/claudes":     {300},
			"group/kimi-ds":     nil,
		})
	}
}

// A Claude subscription answers through Claude Code, which takes no reply
// limit: each replay would run a whole turn on it. Neither its models nor a
// group it is in declare a lifetime, on whatever API Pi asks.
func TestPiClaudeSubscriptionHasNoPromptCache(t *testing.T) {
	home := syncHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	exp := strconv.FormatInt(time.Now().Add(time.Hour).UnixMilli(), 10)
	writeFile(t, filepath.Join(home, ".claude", ".credentials.json"), `{"claudeAiOauth":{"accessToken":"sk-ant-oat01-x","refreshToken":"sk-ant-ort01-x","expiresAt":`+exp+`,"subscriptionType":"max","scopes":["user:inference","user:profile"]}}`)
	writeFile(t, filepath.Join(home, ".claude.json"), `{"oauthAccount":{"emailAddress":"own@example.com"},"additionalModelOptionsCache":[{"value":"claude-opus-5-5","label":"O"}]}`)
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
	if p, err := provider.Find("claude"); err != nil || p.Account == nil {
		t.Fatalf("no Claude sign-in in the sandbox: %v", err)
	}
	piSave(t, provider.Provider{ID: "ap", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5"}})
	piGroups(t,
		provider.Group{ID: "with-sub", Members: []string{"ap/claude-opus-5-5", "claude/claude-opus-5-5"}},
		provider.Group{ID: "key-only", Members: []string{"ap/claude-opus-5-5"}})
	for _, api := range []string{"", "anthropic-messages", "openai-completions"} {
		t.Run(api, func(t *testing.T) {
			entries := piWritten(t, home, "ap/claude-opus-5-5", api)
			wantPiCache(t, entries, map[string][]float64{"claude/claude-opus-5-5": nil, "group/with-sub": nil, "group/key-only": {300}})
			if entries["ap/claude-opus-5-5"]["promptCache"] == nil {
				t.Errorf("the API key's Claude lost its own")
			}
		})
	}
}

// Kiro's plugin sends no reply limit to its vendor, so a replay runs a whole
// turn there; another of the community's plugins with a Claude on Messages
// is warmed as before. Antigravity's keeps the limit for a Claude alone, and
// a Gemini of it the user named as one isn't one. What somebody else's
// plugin sends isn't known here, so neither its models nor a group with one
// are (#11199).
func TestPiUncappedPluginHasNoPromptCache(t *testing.T) {
	home := syncHome(t)
	background := plugin.ListInBackground(false)
	t.Cleanup(func() {
		plugin.Settle()
		plugin.ListInBackground(background)
	})
	const kiro, other, theirs = "@magpie-community/opencode-kiro-auth@0.1.9", "@magpie-community/opencode-other-auth@1.0.0", "opencode-theirs-auth@1.0.0"
	const agy = "@magpie-community/opencode-antigravity-auth@0.1.0"
	writeFile(t, filepath.Join(settings.Dir(), "plugins.json"), `{"plugins":[{"spec":"`+kiro+`"},{"spec":"`+other+`"},{"spec":"`+theirs+`"},{"spec":"`+agy+`"}]}`)
	writeFile(t, plugin.AuthPath(), `{"kiro":{"type":"api","key":"fixture-only"},"other":{"type":"api","key":"fixture-only"},"theirs":{"type":"api","key":"fixture-only"},"antigravity":{"type":"api","key":"fixture-only"}}`)
	models := []plugin.Model{{ID: "claude-opus-5-5", Name: "Claude Opus 5.5", NPM: "@ai-sdk/anthropic"}}
	gemini := plugin.Model{ID: "gemini-4-neon", Name: "Gemini 4 Neon", NPM: "@ai-sdk/google"}
	plugin.UseCached([]plugin.Provider{
		{ID: "kiro", Spec: kiro, Name: "Kiro", Models: models},
		{ID: "antigravity", Spec: agy, Name: "Antigravity", Models: append([]plugin.Model{gemini}, models...)},
		{ID: "other", Spec: other, Name: "Other", Models: models},
		{ID: "theirs", Spec: theirs, Name: "Theirs", Models: append([]plugin.Model{gemini}, models...)}})
	if _, _, err := provider.SetModelID("antigravity/gemini-4-neon", "claude-fast"); err != nil {
		t.Fatal(err)
	}
	piSave(t, provider.Provider{ID: "ap", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5"}})
	piGroups(t,
		provider.Group{ID: "with-other", Members: []string{"ap/claude-opus-5-5", "other/claude-opus-5-5"}},
		provider.Group{ID: "with-antigravity", Members: []string{"ap/claude-opus-5-5", "antigravity/claude-opus-5-5"}},
		provider.Group{ID: "with-its-gemini", Members: []string{"ap/claude-opus-5-5", "antigravity/claude-fast"}},
		provider.Group{ID: "with-theirs", Members: []string{"ap/claude-opus-5-5", "theirs/claude-opus-5-5"}},
		provider.Group{ID: "with-their-gemini", Members: []string{"ap/claude-opus-5-5", "theirs/gemini-4-neon"}})
	entries := piWritten(t, home, "ap/claude-opus-5-5", "")
	want := map[string][]float64{"kiro/claude-opus-5-5": nil, "other/claude-opus-5-5": {300, 3600}, "ap/claude-opus-5-5": {300, 3600},
		"theirs/claude-opus-5-5": nil, "group/with-other": {300}, "group/with-antigravity": {300}, "group/with-its-gemini": nil, "group/with-theirs": nil, "group/with-their-gemini": nil}
	wantPiCache(t, entries, want)
	if got := entries["kiro/claude-opus-5-5"]["api"]; got != "anthropic-messages" {
		t.Errorf("Kiro's Claude is asked on %v, want anthropic-messages as before", got)
	}
}

// xiangsam (#10396): a group with a Claude of another magpie's agy-cli was
// told to Pi as cached for five minutes, and 89 of the 178 replays Pi sent
// read nothing: the plugin there keeps a live session, as the one here does.
// What serves a model behind a remote magpie is judged as it is here, by the
// path it lists the model under. A group's isn't told: the providers of its
// members at most (magpie_cards), not their models or how it routes them.
func TestPiRemoteMagpiePromptCache(t *testing.T) {
	home := syncHome(t)
	ids := []string{"agy-cli/claude-opus-5-5", "agy-cli-plugin/claude-opus-5-5", "claude/claude-opus-5-5", "codex/gpt-6-sol", "openai/gpt-6-sol", "anthropic/claude-opus-5-5",
		"home/agy-cli/claude-opus-5-5", "group/told-agy", "group/claude-told-key", "group/claude-untold"}
	piSave(t, provider.Provider{ID: "office", Preset: provider.RemoteMagpiePreset, Chat: "http://127.0.0.1:2", Models: ids},
		provider.Provider{ID: "ap", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5"}})
	office, err := provider.Find("office")
	if err != nil {
		t.Fatal(err)
	}
	messages, responses := []string{"anthropic"}, []string{"chat", "responses"}
	if err := catalog.SaveLive("office", office.Chat, []catalog.Model{
		{ID: "agy-cli/claude-opus-5-5", APIs: messages, Prefers: "anthropic"},
		{ID: "agy-cli-plugin/claude-opus-5-5", APIs: messages, Prefers: "anthropic"},
		{ID: "claude/claude-opus-5-5", APIs: messages, Prefers: "anthropic"},
		{ID: "codex/gpt-6-sol", APIs: responses, Prefers: "responses"},
		{ID: "openai/gpt-6-sol", APIs: responses, Prefers: "responses"},
		{ID: "anthropic/claude-opus-5-5", APIs: messages, Prefers: "anthropic"},
		{ID: "home/agy-cli/claude-opus-5-5", APIs: messages, Prefers: "anthropic"},
		{ID: "group/told-agy", APIs: messages, Prefers: "anthropic", Cards: []string{"anthropic", "agy-cli"}, CardsTold: true},
		{ID: "group/claude-told-key", APIs: messages, Prefers: "anthropic", Cards: []string{"anthropic"}, CardsTold: true},
		{ID: "group/claude-untold", APIs: messages, Prefers: "anthropic"},
	}); err != nil {
		t.Fatal(err)
	}
	piGroups(t,
		provider.Group{ID: "remote-agy", Members: []string{"office/agy-cli/claude-opus-5-5"}},
		provider.Group{ID: "mixed-agy", Members: []string{"ap/claude-opus-5-5", "office/agy-cli/claude-opus-5-5"}},
		provider.Group{ID: "mixed-codex", Members: []string{"ap/claude-opus-5-5", "office/codex/gpt-6-sol"}},
		provider.Group{ID: "mixed-key", Members: []string{"ap/claude-opus-5-5", "office/openai/gpt-6-sol"}})
	entries := piWritten(t, home, "ap/claude-opus-5-5", "")
	wantPiCache(t, entries, map[string][]float64{
		"office/agy-cli/claude-opus-5-5":        nil,
		"office/agy-cli-plugin/claude-opus-5-5": nil,
		"office/claude/claude-opus-5-5":         nil,
		"office/codex/gpt-6-sol":                nil,
		"office/openai/gpt-6-sol":               {300},
		"office/anthropic/claude-opus-5-5":      {300, 3600},
		"office/group/claude-told-key":          nil,
		"office/home/agy-cli/claude-opus-5-5":   nil,
		"office/group/told-agy":                 nil,
		"office/group/claude-untold":            nil,
		"group/remote-agy":                      nil,
		"group/mixed-agy":                       nil,
		"group/mixed-codex":                     nil,
		"group/mixed-key":                       {300},
	})
}

// piRemote saves the Remote magpie office with models, by their ids there,
// each on the API its kind is asked on.
func piRemote(t *testing.T, ids ...string) {
	t.Helper()
	piSave(t, provider.Provider{ID: "office", Preset: provider.RemoteMagpiePreset, Chat: "http://127.0.0.1:2", Models: ids})
	office, err := provider.Find("office")
	if err != nil {
		t.Fatal(err)
	}
	var list []catalog.Model
	for _, id := range ids {
		m := catalog.Model{ID: id, APIs: []string{"chat"}, Prefers: "chat"}
		switch {
		case strings.Contains(id, "claude"):
			m.APIs, m.Prefers = []string{"anthropic"}, "anthropic"
		case strings.Contains(id, "gpt"):
			m.APIs, m.Prefers = []string{"chat", "responses"}, "responses"
		}
		list = append(list, m)
	}
	if err := catalog.SaveLive("office", office.Chat, list); err != nil {
		t.Fatal(err)
	}
}

// A model on another magpie whose replay can't be told to be one token
// leaves its group none, beside a Claude too (#11199): a Gemini at Google's
// API there has a small reply limit raised (thinksByDefault), and that
// magpie tells the model's name and its provider's, not the API behind it.
// A Claude and a GPT under a provider it names keep theirs. A group there,
// or behind it, may hold any of them. A group here finds such a member
// through a group in it, and under another name the user gave the model.
func TestPiGroupWithARemoteModelPromptCache(t *testing.T) {
	home := syncHome(t)
	const c = "ap/claude-opus-5-5"
	piRemote(t, "google/gemini-4-neon", "google/gemini-4-hydrogen", "deepseek/deepseek-v4", "glm/glm-5.3", "moonshot/kimi-k3",
		"anthropic/claude-opus-5-5", "openai/gpt-6-sol", "codex/gpt-6-sol", "group/claude", "auto/claude-opus-5-5", "home/group/claude", "home/anthropic/claude-opus-5-5")
	piSave(t, provider.Provider{ID: "ap", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5"}})
	for ref, id := range map[string]string{"office/google/gemini-4-hydrogen": "anthropic/claude-fast", "office/codex/gpt-6-sol": "openai/gpt-fast"} {
		if _, _, err := provider.SetModelID(ref, id); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string][]float64{
		"group/alone":                           {300},
		"group/nested-gemini":                   nil,
		"group/off-gemini":                      {300},
		"office/anthropic/claude-opus-5-5":      {300, 3600},
		"office/home/anthropic/claude-opus-5-5": {300, 3600},
		"office/openai/gpt-6-sol":               {300},
		"office/group/claude":                   nil,
		"office/auto/claude-opus-5-5":           nil,
		"office/home/group/claude":              nil,
		"office/anthropic/claude-fast":          nil,
		"office/openai/gpt-fast":                nil,
	}
	gs := []provider.Group{
		{ID: "alone", Members: []string{c}},
		{ID: "off-gemini", Members: []string{c, "office/google/gemini-4-neon"}, Off: []string{"office/google/gemini-4-neon"}},
	}
	for id, m := range map[string]struct {
		ref   string
		cache []float64
	}{
		"gemini": {"office/google/gemini-4-neon", nil}, "deepseek": {"office/deepseek/deepseek-v4", nil}, "glm": {"office/glm/glm-5.3", nil}, "kimi": {"office/moonshot/kimi-k3", nil},
		"renamed": {"office/anthropic/claude-fast", nil}, "renamed-codex": {"office/openai/gpt-fast", nil},
		"group": {"office/group/claude", nil}, "auto": {"office/auto/claude-opus-5-5", nil}, "chained-group": {"office/home/group/claude", nil},
		"claude": {"office/anthropic/claude-opus-5-5", []float64{300}}, "chained-claude": {"office/home/anthropic/claude-opus-5-5", []float64{300}}, "gpt": {"office/openai/gpt-6-sol", []float64{300}},
	} {
		gs = append(gs, provider.Group{ID: "with-" + id, Members: []string{c, m.ref}})
		want["group/with-"+id] = m.cache
	}
	piGroups(t, gs...)
	piGroups(t, provider.Group{ID: "nested-gemini", Members: []string{"group/alone", "group/with-gemini"}})
	wantPiCache(t, piWritten(t, home, c, ""), want)
	// nor on an API picked for all of Pi's models
	for ref, w := range want {
		if w != nil {
			delete(want, ref)
		}
	}
	for _, api := range []string{"anthropic-messages", "openai-completions", "openai-responses"} {
		wantPiCache(t, piWritten(t, home, c, api), want)
	}
}

// What a member is, however it is set up (#11199): a Gemini at Google under
// a provider of another name, or itself renamed to a Claude's, is still one
// whose small limit is raised, and a Claude under another name still a
// Claude, though not on Chat: translated by that name it thinks on a budget,
// which a replay has no room for. A member switched off, or not the one
// picked by hand, is asked nothing. What a member's provider falls back to
// isn't the group's.
func TestPiGroupPromptCacheByWhatAMemberIs(t *testing.T) {
	home := syncHome(t)
	const c, g = "ap/claude-opus-5-5", "googly/gemini-4-neon"
	google := "https://generativelanguage.googleapis.com/v1beta/openai"
	piSave(t,
		provider.Provider{ID: "ap", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5", "claude-sonnet-5"}},
		provider.Provider{ID: "ds", Chat: "http://127.0.0.1:2/v1", Models: []string{"deepseek-v4"}},
		provider.Provider{ID: "googly", Name: "Anthropic", Chat: google, Models: []string{"gemini-4-neon"}},
		provider.Provider{ID: "falls", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5"}, Fallback: []string{g}})
	if _, _, err := provider.SetModelID("ap/claude-sonnet-5", "daily"); err != nil {
		t.Fatal(err)
	}
	piGroups(t,
		provider.Group{ID: "gemini", Members: []string{c, g}},
		provider.Group{ID: "off", Members: []string{c, g}, Off: []string{g}},
		provider.Group{ID: "picked-claude", Members: []string{c, g}, Routing: provider.Manual, Pick: c},
		provider.Group{ID: "picked-gemini", Members: []string{c, g}, Routing: provider.Manual, Pick: g},
		provider.Group{ID: "daily", Members: []string{"ap/daily", "ds/deepseek-v4"}},
		provider.Group{ID: "falls", Members: []string{"falls/claude-opus-5-5"}})
	piGroups(t,
		provider.Group{ID: "in-gemini", Members: []string{"group/gemini"}},
		provider.Group{ID: "in-off", Members: []string{"group/off"}})
	wantPiCache(t, piWritten(t, home, c, ""), map[string][]float64{
		"group/gemini":          nil,
		"group/in-gemini":       nil,
		"group/off":             {300},
		"group/in-off":          {300},
		"group/picked-claude":   {300},
		"group/picked-gemini":   nil,
		"ap/daily":              {300, 3600},
		"group/daily":           nil,
		"group/falls":           {300},
		"falls/claude-opus-5-5": nil,
	})
	wantPiCache(t, piWritten(t, home, c, "anthropic-messages"), map[string][]float64{"ap/daily": {300, 3600}, "group/daily": {300}, "group/gemini": nil})
}

// A model asked by itself goes on to its provider's fallbacks, or every
// provider's, when that provider is out of its allowance, and each replay
// with it: one whose replay is a turn leaves the model none (#11199).
func TestPiFallbackPromptCache(t *testing.T) {
	home := syncHome(t)
	const c = "ap/claude-opus-5-5"
	claude := provider.Provider{ID: "to-gemini", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5"}, Fallback: []string{"google/gemini-4-neon"}}
	cheap := claude
	cheap.ID, cheap.Fallback = "to-deepseek", []string{"ds/deepseek-v4"}
	piSave(t, claude, cheap,
		provider.Provider{ID: "ap", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5"}},
		provider.Provider{ID: "ds", Chat: "http://127.0.0.1:2/v1", Models: []string{"deepseek-v4"}},
		provider.Provider{ID: "google", Chat: "https://generativelanguage.googleapis.com/v1beta/openai", Models: []string{"gemini-4-neon"}})
	wantPiCache(t, piWritten(t, home, c, ""), map[string][]float64{
		c:                             {300, 3600},
		"to-gemini/claude-opus-5-5":   nil,
		"to-deepseek/claude-opus-5-5": {300, 3600},
	})
	st := settings.Load()
	st.Fallback = []string{"google/gemini-4-neon"}
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	wantPiCache(t, piWritten(t, home, c, ""), map[string][]float64{c: nil, "to-deepseek/claude-opus-5-5": nil})
}

// Only the group asked says where a conversation stays. Kept with who
// cached it, it stays there whatever way a group in it, or a member's
// provider, picks. Free to move at each turn it goes where one that asks in
// turn leads, and its replay to another member or key than the turn's
// (#11199; TestPiReplayOfAMemberInTurn is the gateway's side).
func TestPiGroupPromptCacheWithAMemberInTurn(t *testing.T) {
	home := syncHome(t)
	const c = "ap/claude-opus-5-5"
	piSave(t,
		provider.Provider{ID: "ap", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5", "claude-sonnet-5"}},
		provider.Provider{ID: "turns", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5"}, Keys: []provider.KeyAccount{{Key: "k2"}}, Routing: provider.Rotate},
		provider.Provider{ID: "keys", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5"}, Keys: []provider.KeyAccount{{Key: "k2"}}})
	piGroups(t,
		provider.Group{ID: "in-turn", Members: []string{c, "ap/claude-sonnet-5"}, Routing: provider.Rotate},
		provider.Group{ID: "in-order", Members: []string{c, "ap/claude-sonnet-5"}, Routing: provider.Ordered})
	want := map[string][]float64{}
	var gs []provider.Group
	for id, a := range map[string]struct {
		affinity string
		cache    []float64
	}{"auto": {"", []float64{300}}, "session": {provider.AffinitySession, []float64{300}}, "turn": {provider.AffinityTurn, nil}, "off": {provider.AffinityOff, nil}} {
		for m, ref := range map[string]string{"group": "group/in-turn", "keys": "turns/claude-opus-5-5"} {
			gs = append(gs, provider.Group{ID: m + "-" + id, Members: []string{ref}, Routing: provider.Ordered, Affinity: a.affinity})
			want["group/"+m+"-"+id] = a.cache
		}
		// nothing in these is asked in turn
		gs = append(gs, provider.Group{ID: "plain-" + id, Members: []string{"group/in-order", "keys/claude-opus-5-5"}, Routing: provider.Ordered, Affinity: a.affinity})
		want["group/plain-"+id] = []float64{300}
	}
	piGroups(t, gs...)
	wantPiCache(t, piWritten(t, home, c, ""), want)
}
