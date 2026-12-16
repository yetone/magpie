package agent

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// The GUI says when Codex's subagent model needs "Codex subagents on any
// model" (zhb10087 on X: nothing said how the switch and the picker go
// together): a GPT lead's subagent task is sealed with the switch off, and
// the gateway puts it only on a model of a ChatGPT account's
// (codexSubagentPick, provider.CodexAccountModel). So each offered model
// says whether it opens such a task, as the gateway judges it: a ChatGPT
// account's yes, another provider's no.
func TestCodexSubagentModelSaysWhatOpensASealedTask(t *testing.T) {
	claims := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	me, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
		"id_token":      claims(map[string]any{"email": "me@example.com"}),
		"access_token":  claims(map[string]any{"exp": time.Now().Add(time.Hour).Unix()}),
		"refresh_token": "r", "account_id": "acct-1"}})
	home, _ := codexHome(t, string(me), "model = \"gpt-a\"\n")
	if err := provider.Save(provider.Provider{ID: "codex", Models: []string{"gpt-a"}}); err != nil {
		t.Fatal(err)
	}
	f := codex(home).Field("subagent_model")
	if f == nil {
		t.Fatal("Codex has no subagent model field")
	}
	seen := map[string]bool{}
	for _, o := range f.Options(nil) {
		seen[o.Value] = true
		if want := o.Group != RoutingGroups && provider.CodexAccountModel(o.Value); o.Opens != want {
			t.Errorf("%s (group %q): opens = %v, the gateway's rule says %v", o.Value, o.Group, o.Opens, want)
		}
	}
	if !seen["codex/gpt-a"] || !seen["fake/m1"] {
		t.Fatalf("offered: %v", seen)
	}
}
