package provider

import "testing"

// FastCheck's Can, which reads the provider once for its list, says what
// CanFast says of each model: on OpenAI's and Anthropic's own APIs, a
// relay the user added by its address (Chat or Responses), a preset's
// provider, a cloud, a subscription, with ids the user gave and a model
// the user said serves Fast.
func TestFastCheckIsCanFast(t *testing.T) {
	signIn(t) // Codex on me@example.com
	rememberLogins(true)
	ps := []Provider{
		{ID: "oa", Name: "OpenAI", Key: "k", Responses: "https://api.openai.com/v1"},
		{ID: "an", Name: "Anthropic", Key: "k", Anthropic: "https://api.anthropic.com"},
		{ID: "rl", Name: "Relay", Key: "k", Responses: "https://relay.example/v1"},
		{ID: "ch", Name: "Chat relay", Key: "k", Chat: "https://chat.example/v1", Anthropic: "https://api.anthropic.com"},
		{ID: "bd", Name: "Bedrock", Key: "k", Anthropic: "https://bedrock-runtime.us-east-1.amazonaws.com"},
		{ID: "ds", Name: "DeepSeek", Preset: "deepseek", Key: "k", Chat: "https://api.deepseek.com/v1"},
		{ID: "an2", Name: "Anthropic only", Key: "k", Anthropic: "https://relay.example"},
	}
	models := []string{"gpt-6.1-sol", "o3", "openai/GPT-6-sol", "claude-opus-5-5", "claude-haiku-4-5", "odd", "luna", ""}
	for i := range ps {
		ps[i].Models = models[:len(models)-1]
		if err := Save(ps[i]); err != nil {
			t.Fatal(err)
		}
	}
	for _, ref := range []string{"rl/odd", "ch/odd", "oa/odd"} {
		if err := SetModelFastOffered(ref, true); err != nil {
			t.Fatal(ref, err)
		}
	}
	for _, ref := range []string{"rl/gpt-6.1-sol", "oa/gpt-6.1-sol", "an/claude-opus-5-5"} {
		if _, _, err := SetModelID(ref, "mine"); err != nil {
			t.Fatal(ref, err)
		}
	}
	codex, _, ok := Resolve("codex/gpt-5.5")
	if !ok || codex.Account == nil {
		t.Fatalf("codex/gpt-5.5 resolves to %+v", codex)
	}
	saved := All()
	var all []Provider
	for _, p := range ps {
		for _, q := range saved {
			if q.ID == p.ID {
				all = append(all, q)
			}
		}
	}
	if len(all) != len(ps) {
		t.Fatalf("%d of %d providers saved", len(all), len(ps))
	}
	all = append(all, codex)
	yes, no := 0, 0
	for _, p := range all {
		c := FastCheckOf(p)
		for _, m := range append(models, "gpt-5.5", "mine") {
			want := CanFast(p, m)
			if got := c.Can(p, m); got != want {
				t.Errorf("%s/%s: Can %v, CanFast %v", p.ID, m, got, want)
			}
			if want {
				yes++
			} else {
				no++
			}
		}
	}
	if yes < 5 || no < 5 {
		t.Fatalf("too few of each answer to tell: %d fast, %d not", yes, no)
	}
}
