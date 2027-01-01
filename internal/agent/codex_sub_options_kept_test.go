package agent

import (
	"encoding/base64"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// Codex's subagent and compaction model fields offer every model magpie
// serves Codex. Both are read for the Agents and Providers pages each
// poll, and each read built the list anew from the catalog: ~11% of what
// a Providers page poll allocated. The list is kept while the catalog's
// stamp stays, as viaMagpie's is; a provider saved since is offered, and
// only the subagent field's models say they open a sealed task.
func TestCodexSubOptionsKept(t *testing.T) {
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
	var models []string
	for i := range 100 {
		models = append(models, "m"+strconv.Itoa(i))
	}
	if err := provider.Save(provider.Provider{ID: "oa", Name: "OA", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: models}); err != nil {
		t.Fatal(err)
	}
	a := codex(home)
	sub, compact := a.Field("subagent_model"), a.Field("compact_model")
	if sub == nil || compact == nil {
		t.Fatal("Codex has no subagent or compaction model field")
	}
	offered := func(f *Field) map[string]Option {
		out := map[string]Option{}
		for _, o := range f.Options(nil) {
			out[o.Value] = o
		}
		return out
	}
	s, c := offered(sub), offered(compact)
	if _, ok := s["oa/m42"]; !ok {
		t.Fatalf("subagent model doesn't offer oa's models: %v", s)
	}
	if !s["codex/gpt-a"].Opens || c["codex/gpt-a"].Opens {
		t.Fatalf("codex/gpt-a opens: subagent %v, compaction %v; want true, false", s["codex/gpt-a"].Opens, c["codex/gpt-a"].Opens)
	}
	for _, f := range []*Field{sub, compact} {
		if n := testenv.AllocsPerRun(20, func() { f.Options(nil) }); n > 20 {
			t.Errorf("%s's options read again with nothing changed allocate %.0f times, want them kept", f.Key, n)
		}
	}
	if err := provider.Save(provider.Provider{ID: "ob", Name: "OB", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"new-one"}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := offered(compact)["ob/new-one"]; !ok {
		t.Fatal("a provider saved since isn't offered for compaction")
	}
	if _, ok := offered(sub)["ob/new-one"]; !ok {
		t.Fatal("a provider saved since isn't offered for subagents")
	}
}
