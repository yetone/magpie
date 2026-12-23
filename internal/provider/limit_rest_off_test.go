package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The editor offers what sets it aside (Rests) to a provider the user added and to a plugin's provider (SenseNova's plugin,
// whose 429s pass in a moment: a user on X), a moved built-in's among
// them, which is a plugin's provider too; never to a preset vendor's or a
// signed-in subscription's.
func TestTakesLimitRestOff(t *testing.T) {
	moved := PluginForTest("cursor", "cursor")
	moved.Account.moved = true
	for _, c := range []struct {
		name string
		p    Provider
		want bool
	}{
		{"a relay of the user's", Provider{ID: "agg", Key: "k", Chat: "http://127.0.0.1:8317/v1"}, true},
		{"a plugin's", PluginAccountForTest("sensenova", "sensenova", "sensenova"), true},
		{"a moved built-in's", moved, true},
		{"a preset's", Provider{ID: "openai", Preset: "openai", Key: "k", Chat: "https://api.openai.com/v1"}, false},
		{"a signed-in subscription's", Provider{ID: "codex", Account: &Account{Agent: "codex", User: "me@example.com"}}, false},
	} {
		if got := c.p.TakesLimitRestOff(); got != c.want {
			t.Errorf("%s: takes it %v, want %v", c.name, got, c.want)
		}
	}
}

// What is saved keeps its meaning (asterwyx on X asked for a third choice
// beside on and off): a provider saved with the switch off never rests, one
// saved with neither field rests for both, and one with both fields, as a
// hand or two versions of magpie may leave it, never rests. Each is written
// back as it was read, and limitRestOff is written for "never" alone, so a
// magpie from before the third choice reads "quota" as resting for both.
func TestLimitRestsAsSaved(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	file := Path()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	const rest = `"key":"k","chat":"http://127.0.0.1:1/v1","models":["m"]`
	if err := os.WriteFile(file, []byte(`{"providers":[
		{"id":"both","name":"Both",`+rest+`},
		{"id":"never","name":"Never",`+rest+`,"limitRestOff":true},
		{"id":"quota","name":"Quota",`+rest+`,"rateRestOff":true},
		{"id":"two","name":"Two",`+rest+`,"limitRestOff":true,"rateRestOff":true}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"both": LimitRestBoth, "never": LimitRestNever, "quota": LimitRestQuota, "two": LimitRestNever}
	check := func(when string) {
		t.Helper()
		for id, v := range want {
			p, err := Find(id)
			if err != nil {
				t.Fatal(err)
			}
			if p.LimitRests() != v || p.RestsOnlySpent() != (v == LimitRestQuota) {
				t.Errorf("%s, %s: rests %s, want %s", when, id, p.LimitRests(), v)
			}
			b, _ := json.Marshal(p)
			if off, rate := strings.Contains(string(b), `"limitRestOff":true`), strings.Contains(string(b), `"rateRestOff":true`); off != (v == LimitRestNever) || rate != (v == LimitRestQuota) {
				t.Errorf("%s, %s: written %s", when, id, b)
			}
		}
	}
	check("read")
	for id := range want {
		p, _ := Find(id)
		if err := Save(*p); err != nil {
			t.Fatal(err)
		}
	}
	check("saved again")
	for _, to := range []string{LimitRestQuota, LimitRestNever, LimitRestBoth} {
		if err := SetLimitRests("both", to); err != nil {
			t.Fatal(err)
		}
		want["both"] = to
		check("set " + to)
	}
	if err := SetLimitRests("both", "sometimes"); err == nil {
		t.Error("took a value it doesn't know")
	}
	check("a refused value")
	if err := Save(Provider{ID: "openai", Name: "OpenAI", Preset: "openai", Key: "k", Chat: "https://api.openai.com/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	if err := SetLimitRests("openai", LimitRestQuota); err == nil {
		t.Error("set for a preset's, which its editor doesn't offer it for")
	}
}
