package provider

import (
	"slices"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/catalog"
)

// A ChatGPT account's own list keeps the Cyber programs the backend offers
// it on each model (available_access_programs.cyber), those Codex knows
// only: a program a newer backend adds is left out, as codex-rs leaves it.
func TestParseCodexModelsCyber(t *testing.T) {
	ms := parseCodexModels([]byte(`{"models":[
		{"slug":"gpt-6.3-astra","available_access_programs":{"cyber":["standard","daybreak_blue","daybreak_dusk"],"daybreak_availability":"available"}},
		{"slug":"gpt-6.1-sol","available_access_programs":{"cyber":["standard"],"daybreak_availability":"enrollment_required"}},
		{"slug":"gpt-6-luna"}]}`))
	if len(ms) != 3 {
		t.Fatalf("%+v", ms)
	}
	if !slices.Equal(ms[0].Cyber, []string{"standard", "daybreak_blue"}) || !slices.Equal(ms[1].Cyber, []string{"standard"}) || ms[2].Cyber != nil {
		t.Fatalf("cyber: %q %q %q", ms[0].Cyber, ms[1].Cyber, ms[2].Cyber)
	}
}

// IcyLiqu1d on X: an account with Daybreak had its models listed and no
// way to turn Daybreak on or off. The editor's choice goes on each request
// to a ChatGPT account as Codex's /daybreak sends it (codex-rs
// select_saved): On, the Daybreak program that account's list offers the
// model, blue before red; Off, standard; nothing for a model or account
// whose list offers nothing for the choice, nor when left Automatic. The
// client's own program gives way to the choice, the rest of the body
// stays as it was.
func TestCodexDaybreakChoice(t *testing.T) {
	sandboxHome(t)
	save := func(user string, ms []catalog.Model) {
		t.Helper()
		if err := catalog.SaveLive(accountModels("codex", user), CodexBase, ms); err != nil {
			t.Fatal(err)
		}
	}
	save("blue@example.com", []catalog.Model{
		{ID: "gpt-6.3-astra", Cyber: []string{"standard", "daybreak_red", "daybreak_blue"}},
		{ID: "gpt-daybreak-red-latest", Cyber: []string{"daybreak_red"}},
		{ID: "gpt-6-luna"},
	})
	save("plain@example.com", []catalog.Model{{ID: "gpt-6.3-astra", Cyber: []string{"standard"}}})
	blue := Provider{ID: "codex", Account: &Account{Agent: "codex", User: "blue@example.com", body: func(b []byte) []byte { return b }}}
	plain := Provider{ID: "codex", Account: &Account{Agent: "codex", User: "plain@example.com", body: func(b []byte) []byte { return b }}}
	unlisted := Provider{ID: "codex", Account: &Account{Agent: "codex", User: "new@example.com", body: func(b []byte) []byte { return b }}}

	const astra = `{"input":"hi","model":"gpt-6.3-astra","stream":true}`
	for _, c := range []struct {
		name, choice string
		p            Provider
		body, want   string // want "" is the body as it came
	}{
		{"automatic", "", blue, astra, ""},
		{"automatic keeps the client's", "", blue, `{"access_programs":{"cyber":"standard"},"model":"gpt-6.3-astra"}`, ""},
		{"on", "on", blue, astra, `{"access_programs":{"cyber":"daybreak_blue"},"input":"hi","model":"gpt-6.3-astra","stream":true}`},
		{"on, red only", "on", blue, `{"model":"gpt-daybreak-red-latest"}`, `{"access_programs":{"cyber":"daybreak_red"},"model":"gpt-daybreak-red-latest"}`},
		{"on over the client's standard", "on", blue, `{"access_programs":{"cyber":"standard","other":1},"model":"gpt-6.3-astra"}`, `{"access_programs":{"cyber":"daybreak_blue","other":1},"model":"gpt-6.3-astra"}`},
		{"on, a model offering none", "on", blue, `{"model":"gpt-6-luna"}`, ""},
		{"on, an account without it", "on", plain, astra, ""},
		{"on, a list never fetched", "on", unlisted, astra, ""},
		{"off", "off", blue, `{"access_programs":{"cyber":"daybreak_blue"},"model":"gpt-6.3-astra"}`, `{"access_programs":{"cyber":"standard"},"model":"gpt-6.3-astra"}`},
		{"off, Daybreak only", "off", blue, `{"model":"gpt-daybreak-red-latest"}`, ""},
		{"off, already standard", "off", plain, `{"access_programs": {"cyber":"standard"},"model":"gpt-6.3-astra"}`, ""},
	} {
		if err := SetCodexDaybreak(c.choice); err != nil {
			t.Fatal(err)
		}
		if CodexDaybreak() != c.choice {
			t.Fatalf("%s: CodexDaybreak() = %q after setting %q", c.name, CodexDaybreak(), c.choice)
		}
		want := c.want
		if want == "" {
			want = c.body
		}
		got := string(c.p.Prepare([]byte(c.body)))
		if got != want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, want)
		}
		if !gjson.Valid(got) {
			t.Errorf("%s: not JSON: %s", c.name, got)
		}
	}
	if err := SetCodexDaybreak("sometimes"); err == nil {
		t.Error("an unknown choice was saved")
	}

	// the editor's row: shown when a signed-in account's list offers
	// Daybreak, or a choice is set; Automatic is "auto"
	if err := SetCodexDaybreak(""); err != nil {
		t.Fatal(err)
	}
	savedCodexLogins(t, savedCodex(t, "plain@example.com", "ws-plain", "r1", true))
	if got := CodexDaybreakShown(); got != "" {
		t.Errorf("no account offers Daybreak, the row shows %q", got)
	}
	savedCodexLogins(t, savedCodex(t, "plain@example.com", "ws-plain", "r1", true), savedCodex(t, "blue@example.com", "ws-blue", "r2", true))
	if got := CodexDaybreakShown(); got != "auto" {
		t.Errorf("an account offers Daybreak, the row shows %q", got)
	}
	savedCodexLogins(t, savedCodex(t, "plain@example.com", "ws-plain", "r1", true))
	if err := SetCodexDaybreak("off"); err != nil {
		t.Fatal(err)
	}
	if got := CodexDaybreakShown(); got != "off" {
		t.Errorf("a set choice with no account offering it shows %q", got)
	}
	if err := SetCodexDaybreak("sometimes"); err == nil {
		t.Error("an unknown choice was saved")
	}

	// a plugin's account, or another agent's, is never touched
	if err := SetCodexDaybreak("on"); err != nil {
		t.Fatal(err)
	}
	claude := Provider{ID: "claude", Account: &Account{Agent: "claude", User: "blue@example.com", body: func(b []byte) []byte { return b }}}
	if got := string(claude.Prepare([]byte(astra))); got != astra {
		t.Errorf("a Claude account's request was changed: %s", got)
	}
}
