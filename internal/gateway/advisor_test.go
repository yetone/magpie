package gateway

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// advisorTurn is a Claude Code turn with its advisor on, as Claude Code
// 2.1.300 sends it (read from its request to a fake ANTHROPIC_BASE_URL in
// a sandbox HOME, --advisor; the environment text cut short, the agent's
// tools but Read left out): the server tool, and a {role: "system"} message
// holding the advisor's instructions and a tool_addition naming it.
func advisorTurn(model, advisor string) string {
	b, err := os.ReadFile("testdata/claude-code-advisor-turn.json")
	if err != nil {
		panic(err)
	}
	return strings.NewReplacer(`"MODEL"`, `"`+model+`"`, `"ADVISOR"`, `"`+advisor+`"`).Replace(string(b))
}

// Claude Code's advisor names its model as Claude Code names its own: on
// magpie, by magpie's id, which the vendor doesn't know, so the request was
// turned away whole and the advisor never ran (JackChou on Discord). The
// advisor's model now goes as the upstream's own name for it when it is
// the same provider's Claude model; one the upstream can't run (another
// provider's, a vendor's model asked) is run by magpie (advisor_serve.go),
// and one magpie doesn't serve either is left out and the turn still
// answered.
func TestAdvisorModelAsTheUpstreamNamesIt(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	u, url := newBillingUpstream(t)
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "k", Anthropic: url, Models: []string{"claude-opus-5-5", "claude-sonnet-5-5"}},
		{ID: "other", Name: "Other", Key: "k", Anthropic: url, Models: []string{"claude-opus-5-5"}},
		{ID: "ds", Name: "DeepSeek", Key: "k", Anthropic: url, Models: []string{"deepseek-v4.1-flash"}},
		{ID: "dot", Name: "Dotted", Key: "k", Anthropic: url, Models: []string{"claude-opus-5.5", "claude-fable-5.2"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	advisors := func(b string) []string {
		var out []string
		for _, t := range gjson.Get(b, "tools").Array() {
			if strings.HasPrefix(t.Get("type").String(), "advisor_") {
				out = append(out, t.Get("model").String())
			}
		}
		return out
	}
	for _, c := range []struct {
		name, model, advisor, want string // want "" = not sent upstream
		served                     bool   // run by magpie
	}{
		{"same provider", "relay/claude-sonnet-5-5", "relay/claude-opus-5-5", "claude-opus-5-5", false},
		{"1M mark", "relay/claude-sonnet-5-5", "relay/claude-opus-5-5[1m]", "claude-opus-5-5", false},
		{"Claude's own id", "relay/claude-sonnet-5-5", "claude-opus-5-5", "claude-opus-5-5", false},
		{"another provider", "relay/claude-sonnet-5-5", "other/claude-opus-5-5", "", true},
		{"a vendor's model", "ds/deepseek-v4.1-flash", "relay/claude-opus-5-5", "", true},
		{"a model magpie doesn't serve", "ds/deepseek-v4.1-flash", "nobody/claude-opus-5-5", "", false},
		{"2M mark", "relay/claude-sonnet-5-5", "relay/claude-opus-5-5[2m]", "claude-opus-5-5", false},
		// Claude Code is given a dotted id with dashes, and names the
		// advisor so (Refeccd on Discord)
		{"a dotted id as Claude Code names it", "dot/claude-opus-5-5", "dot/claude-fable-5-2", "claude-fable-5.2", false},
	} {
		claudeCodeSends(t, advisorTurn(c.model, c.advisor))
		b := u.last(t)
		got := advisors(b)
		switch {
		case c.want == "" && len(got) != 0, c.want != "" && (len(got) != 1 || got[0] != c.want):
			t.Errorf("%s: advisor sent as %q, want %q: %s", c.name, got, c.want, b)
		}
		if !strings.Contains(b, `"name":"Read"`) {
			t.Errorf("%s: the agent's own tool lost: %s", c.name, b)
		}
		if c.served {
			// offered as the model's own tool, Claude Code's instructions
			// for it as written
			if !strings.Contains(b, `"name":"advisor"`) || !strings.Contains(b, "You have access to an `advisor` tool") || strings.Contains(b, advisorGone) {
				t.Errorf("%s: advisor not offered as magpie's: %s", c.name, b)
			}
			continue
		}
		advisorSaid(t, c.name, b, c.want != "")
	}
}

// advisorSaid checks what an upstream body b tells the model of the
// advisor: with it on (on), Claude Code's instructions and the
// tool_addition naming it as Claude Code sent them; with it left out,
// neither, and Claude Code's own word that it is gone. The rest of the
// message holding them stays.
func advisorSaid(t *testing.T, name, b string, on bool) {
	t.Helper()
	instructions := strings.Contains(b, "You have access to an `advisor` tool")
	ref := false
	gjson.Get(b, "messages").ForEach(func(_, m gjson.Result) bool {
		m.Get("content").ForEach(func(_, blk gjson.Result) bool {
			if blk.Get("type").String() == "tool_addition" && blk.Get("tool.name").String() == "advisor" {
				ref = true
			}
			return true
		})
		return true
	})
	switch {
	case on && (!instructions || !ref):
		t.Errorf("%s: advisor on, but its instructions (%v) or tool_addition (%v) lost: %s", name, instructions, ref, b)
	case !on && (instructions || ref):
		// the model called advisor() as the agent's tool: "No such tool
		// available: advisor" (JackChou on Discord)
		t.Errorf("%s: advisor left out, but its instructions (%v) or tool_addition (%v) still sent: %s", name, instructions, ref, b)
	case !on && !strings.Contains(b, advisorGone):
		t.Errorf("%s: advisor left out without saying so: %s", name, b)
	}
	if !strings.Contains(b, "Today's date is 2026-10-15.") {
		t.Errorf("%s: the system message's own text lost: %s", name, b)
	}
}

// A translation has no advisor to offer: the tool goes with every other
// server tool, and Claude Code's instructions to call it are said to be
// void, so the model doesn't call advisor() as one of the agent's tools
// (JackChou on Discord: "找不到对应工具").
func TestAdvisorLeftOutOnTranslation(t *testing.T) {
	for _, c := range []struct {
		name  string
		api   func(p *provider.Provider, url string)
		model string
	}{
		{"chat", func(p *provider.Provider, url string) { p.Chat = url + "/v1" }, "glm-5.1"},
		{"responses", func(p *provider.Provider, url string) { p.Responses = url + "/v1" }, "gpt-5.5"},
		{"gemini", func(p *provider.Provider, url string) { p.Gemini = url + "/v1beta" }, "gemini-3.5-pro"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			u, url := newBillingUpstream(t)
			p := provider.Provider{ID: "v", Name: "V", Key: "k", Models: []string{c.model}}
			c.api(&p, url)
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			claudeCodeSends(t, advisorTurn("v/"+c.model, "claude-opus-5-5"))
			b := u.last(t)
			if strings.Contains(b, "advisor_") {
				t.Errorf("the advisor server tool sent: %s", b)
			}
			advisorSaid(t, c.name, b, false)
		})
	}
}

// Claude Desktop sends its advisor model under the alias /v1/models gave it
// (magpie-<n>.anthropic.<model>, mythos-magpie-<n>, anthropic/magpie-<n>,
// desktopTierAlias, with or without :effort and [1m]), or under Claude's own
// tier id before Desktop restarts into a new DesktopTiers pick: advisorTools
// resolves it to the upstream's wire name on the same Anthropic provider, and
// turns cross-provider aliases over to magpie's own advisor runner.
func TestAdvisorDesktopAliasPassthrough(t *testing.T) {
	fresh(t)
	u, url := newBillingUpstream(t)
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "k", Anthropic: url, Models: []string{"claude-opus-5-5", "claude-opus-4-6", "claude-sonnet-5-5"}},
		{ID: "other", Name: "Other", Key: "k", Anthropic: url, Models: []string{"claude-opus-5-5"}},
		{ID: "ds", Name: "DeepSeek", Key: "k", Anthropic: url, Models: []string{"deepseek-v4.1-flash"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, ref := range []string{"relay/claude-opus-5-5", "other/claude-opus-5-5"} {
		if err := provider.SetModelEfforts(ref, []string{"low", "high"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetDesktopTier("opus", "relay/claude-opus-4-6"); err != nil {
		t.Fatal(err)
	}
	if err := SetDesktopTier("sonnet", "relay/claude-opus-4-6"); err != nil {
		t.Fatal(err)
	}
	shared := DesktopTierAliases()["relay/claude-opus-4-6"]
	if len(shared) != 1 {
		t.Fatalf("expected 1 shared tier alias, got %v", shared)
	}
	var relayOpusAlias, otherOpusAlias string
	shown, _ := provider.CatalogFor("claude-desktop")
	for _, e := range shown {
		switch e.ID {
		case "relay/claude-opus-5-5":
			relayOpusAlias = DesktopID(e)
		case "other/claude-opus-5-5":
			otherOpusAlias = DesktopID(e)
		}
	}
	if !strings.HasPrefix(relayOpusAlias, "magpie-") || !strings.HasPrefix(otherOpusAlias, "magpie-") {
		t.Fatalf("unexpected desktop aliases: relay=%q other=%q", relayOpusAlias, otherOpusAlias)
	}
	sendDesktop := func(body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/messages?beta=true", strings.NewReader(body))
		req.Header.Set("User-Agent", "claude-cli/2.1.321 (external, claude-desktop)")
		req.Header.Set("Authorization", "Bearer "+Token)
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
	}
	for _, c := range []struct {
		name, model, advisor, want string
		served                     bool
	}{
		{"same provider desktop alias", "relay/claude-sonnet-5-5", relayOpusAlias, "claude-opus-5-5", false},
		{"same provider desktop alias 1M", "relay/claude-sonnet-5-5", relayOpusAlias + "[1m]", "claude-opus-5-5", false},
		{"same provider desktop alias effort", "relay/claude-sonnet-5-5", relayOpusAlias + ":high[1m]", "claude-opus-5-5", false},
		{"same provider shared tier alias", "relay/claude-sonnet-5-5", shared[0], "claude-opus-4-6", false},
		{"desktop tier pick before restart", "relay/claude-sonnet-5-5", "claude-opus-5-5", "claude-opus-4-6", false},
		{"other provider desktop alias", "relay/claude-sonnet-5-5", otherOpusAlias, "", true},
		{"vendor model with desktop alias", "ds/deepseek-v4.1-flash", relayOpusAlias, "", true},
	} {
		sendDesktop(advisorTurn(c.model, c.advisor))
		b := u.last(t)
		var got []string
		for _, tl := range gjson.Get(b, "tools").Array() {
			if strings.HasPrefix(tl.Get("type").String(), "advisor_") {
				got = append(got, tl.Get("model").String())
			}
		}
		switch {
		case c.want == "" && len(got) != 0, c.want != "" && (len(got) != 1 || got[0] != c.want):
			t.Errorf("%s: advisor sent as %q, want %q: %s", c.name, got, c.want, b)
		}
		if c.served {
			if !strings.Contains(b, `"name":"advisor"`) || !strings.Contains(b, "You have access to an `advisor` tool") || strings.Contains(b, advisorGone) {
				t.Errorf("%s: advisor not offered as magpie's: %s", c.name, b)
			}
			continue
		}
		advisorSaid(t, c.name, b, true)
	}
}

// advisorTurnAt is a Claude Code turn with its advisor on, its system in
// the blocks Claude Code sends (the billing line, the identity, the
// prompt, each cached apart), asked at effort.
func advisorTurnAt(model, advisor, effort string) string {
	return `{"model":"` + model + `","max_tokens":32000,"stream":true,` +
		`"system":[{"type":"text","text":"x-anthropic-billing-header: cc_version=2.1.325.382; cc_entrypoint=cli;"},` +
		`{"type":"text","text":"You are Claude Code, Anthropic's official CLI for Claude.","cache_control":{"type":"ephemeral"}},` +
		`{"type":"text","text":"Today's date is 2026-12-12.","cache_control":{"type":"ephemeral"}}],` +
		`"tools":[{"name":"Read","description":"Reads a file.","input_schema":{"type":"object"}},{"type":"advisor_20260301","name":"advisor","model":"` + advisor + `"}],` +
		`"thinking":{"type":"adaptive"},"output_config":{"effort":"` + effort + `"},` +
		`"messages":[{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}]}`
}

// A routing group was no model of any provider to the advisor: one named
// by a group (auto/claude-opus-5-5, as Claude Code names its own model on
// a found group) was run by magpie even when the group's Claude member was
// on the provider the turn went to, so the turn went out rebuilt, its
// system one block, rather than as Claude Code sent it, and its prompt
// cache missed (kars on Discord). Anthropic runs it now, by the member's
// own name; a group with no Claude member there is still run by magpie.
// Whichever runs it, the prompt's start (tools, then system) is the same
// at every effort.
func TestAdvisorNamedByAGroup(t *testing.T) {
	fresh(t)
	u, url := newBillingUpstream(t)
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "k", Anthropic: url, Models: []string{"claude-opus-5-5", "claude-sonnet-5-5"}},
		{ID: "other", Name: "Other", Key: "k", Anthropic: url, Models: []string{"claude-opus-5-5"}},
		{ID: "ds", Name: "DeepSeek", Key: "k", Anthropic: url, Models: []string{"deepseek-v4.1-flash"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []provider.Group{
		{ID: "mine", Name: "Mine", Members: []string{"ds/deepseek-v4.1-flash", "relay/claude-opus-5-5", "other/claude-opus-5-5"}, Routing: provider.Ordered},
		{ID: "elsewhere", Name: "Elsewhere", Members: []string{"other/claude-opus-5-5"}, Routing: provider.Ordered},
		{ID: "vendor", Name: "Vendor", Members: []string{"relay/claude-sonnet-5-5", "ds/deepseek-v4.1-flash"}, Routing: provider.Ordered},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	found := "group/" + provider.AutoGroupID("claude-opus-5-5")
	if _, ms, ok := provider.FindGroup(found); !ok || len(ms) < 2 {
		t.Fatalf("no found group for claude-opus-5-5: %v %v", ok, ms)
	}
	for _, c := range []struct {
		name, model, advisor, want string // want "" = run by magpie
	}{
		{"a found group's lead and advisor", "auto/claude-opus-5-5", "auto/claude-opus-5-5", "claude-opus-5-5"},
		{"a found group's advisor, 1M", "relay/claude-sonnet-5-5", "auto/claude-opus-5-5[1m]", "claude-opus-5-5"},
		{"a found group's advisor at an effort", "relay/claude-sonnet-5-5", "auto/claude-opus-5-5:high", "claude-opus-5-5"},
		{"a group's Claude member on the provider", "relay/claude-sonnet-5-5", "group/mine", "claude-opus-5-5"},
		{"a group's first Claude member there", "relay/claude-opus-5-5", "group/vendor", "claude-sonnet-5-5"},
		{"a group with no member on the provider", "relay/claude-sonnet-5-5", "group/elsewhere", ""},
		{"a group's advisor for a vendor's model", "ds/deepseek-v4.1-flash", "group/mine", ""},
	} {
		var start string
		for _, effort := range []string{"high", "low", "max"} {
			claudeCodeSends(t, advisorTurnAt(c.model, c.advisor, effort))
			b := u.last(t)
			var native []string
			own := false
			for _, tl := range gjson.Get(b, "tools").Array() {
				if strings.HasPrefix(tl.Get("type").String(), "advisor_") {
					native = append(native, tl.Get("model").String())
				}
				own = own || tl.Get("name").String() == advisorTool && tl.Get("type").String() == ""
			}
			switch {
			case c.want != "" && (len(native) != 1 || native[0] != c.want || own):
				t.Errorf("%s (%s): advisor sent as %q (magpie's own %v), want Anthropic's for %q: %s", c.name, effort, native, own, c.want, b)
			case c.want == "" && (len(native) != 0 || !own):
				t.Errorf("%s (%s): advisor sent as %q (magpie's own %v), want magpie's: %s", c.name, effort, native, own, b)
			}
			if c.want != "" {
				// as Claude Code sent it: the system in its own blocks,
				// each mark where it put it
				if sys := gjson.Get(b, "system").Raw; sys != gjson.Get(advisorTurnAt(c.model, c.advisor, effort), "system").Raw {
					t.Errorf("%s (%s): system not as Claude Code sent it: %s", c.name, effort, sys)
				}
			}
			s := gjson.Get(b, "tools").Raw + gjson.Get(b, "system").Raw
			if start == "" {
				start = s
			} else if s != start {
				t.Errorf("%s: the prompt's start changed with effort %s:\n%s\nwas\n%s", c.name, effort, s, start)
			}
		}
	}
}
