package gateway

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// A key set to serve some of its provider's models only is never a
// candidate for another, whatever the routing; it is one for those, and a
// key without a list of its own is one for every model, as before (#474).
func TestKeyModelsNarrowCandidates(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, mode := range []string{"", provider.Ordered, provider.Rotate, provider.LeastUsed} {
		p := provider.Provider{ID: "narrow", Name: "Narrow", Chat: "https://example.invalid/v1", Key: "first", Keys: []provider.KeyAccount{{Key: "second"}, {Key: "third"}}, Routing: mode}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		keysFor := func(model string) []string {
			got, err := provider.Find(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			var keys []string
			for _, c := range perKey(*got, model, provider.Chat) {
				keys = append(keys, c.p.Key)
			}
			return keys
		}
		// none set: every key for every model, as before
		if got := keysFor("big"); !reflect.DeepEqual(got, []string{"first", "second", "third"}) {
			t.Fatalf("mode=%q unset: %v", mode, got)
		}
		if err := provider.SetAccountModels(p.ID, provider.KeyID("first"), []string{"small"}); err != nil {
			t.Fatal(err)
		}
		if got := keysFor("big"); !reflect.DeepEqual(got, []string{"second", "third"}) {
			t.Fatalf("mode=%q big: %v", mode, got)
		}
		if got := keysFor("small"); !reflect.DeepEqual(got, []string{"first", "second", "third"}) {
			t.Fatalf("mode=%q small: %v", mode, got)
		}
		// every key barred from big: none, never the provider's key all the same
		for _, k := range []string{"second", "third"} {
			if err := provider.SetAccountModels(p.ID, provider.KeyID(k), []string{"small"}); err != nil {
				t.Fatal(err)
			}
		}
		if got := keysFor("big"); len(got) != 0 {
			t.Fatalf("mode=%q all barred: %v", mode, got)
		}
		// all again: as before
		for _, k := range []string{"first", "second", "third"} {
			if err := provider.SetAccountModels(p.ID, provider.KeyID(k), nil); err != nil {
				t.Fatal(err)
			}
		}
		if got := keysFor("big"); !reflect.DeepEqual(got, []string{"first", "second", "third"}) {
			t.Fatalf("mode=%q reset: %v", mode, got)
		}
		if got, _ := provider.Find(p.ID); got.AccountModels != nil {
			t.Fatalf("mode=%q reset kept %v", mode, got.AccountModels)
		}
	}
}

// An account of a subscription set to serve other models only is never
// sent a request for this one: every request goes to the other account,
// the trace telling it left out; with every account barred the request is
// refused with why, not sent to one all the same; unset, both serve it
// again (#474).
func TestAccountModelsNeverChosen(t *testing.T) {
	heads := twoAccounts(t)
	s := New()
	post := func() (int, string) { return pinnedPost(t, s, "/v1/responses", "codex/gpt-5.5", "") }
	if err := provider.SetAccountModels("codex", "Me@example.com", []string{"gpt-5.4-mini"}); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"", provider.Ordered, provider.Rotate, provider.LeastUsed} {
		if err := provider.SetRouting("codex", mode); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 3; i++ {
			*heads = nil
			code, body := post()
			if code != 200 || !strings.Contains(body, "from acct-2") {
				t.Fatalf("mode=%q: %d %s", mode, code, body)
			}
			if len(*heads) != 1 || (*heads)[0].Get("chatgpt-account-id") != "acct-2" {
				t.Fatalf("mode=%q: upstream %v", mode, *heads)
			}
		}
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Order) != 1 || r.Order[0].Who != "spare@example.com" || len(r.Left) != 1 || !r.Left[0].Barred || r.Left[0].Who != "me@example.com" {
		t.Fatalf("trace order %+v left %+v", r.Order, r.Left)
	}
	// the model it is set to serve still goes to it first
	*heads = nil
	if code, body := pinnedPost(t, s, "/v1/responses", "codex/gpt-5.4-mini", ""); code != 200 || len(*heads) != 1 {
		t.Fatalf("its own model: %d %s", code, body)
	}
	if err := provider.SetAccountModels("codex", "spare@example.com", []string{"gpt-5.4-mini"}); err != nil {
		t.Fatal(err)
	}
	*heads = nil
	code, body := post()
	if code != 403 || len(*heads) != 0 || !strings.Contains(body, "gpt-5.5") || !strings.Contains(body, "own list of models") {
		t.Fatalf("all barred: %d %s, upstream %v", code, body, *heads)
	}
	var e struct {
		Error struct{ Message string }
	}
	if json.Unmarshal([]byte(body), &e) != nil || e.Error.Message == "" {
		t.Fatalf("all barred, not an error the client reads: %s", body)
	}
	for _, u := range []string{"me@example.com", "spare@example.com"} {
		if err := provider.SetAccountModels("codex", u, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SetRouting("codex", provider.Rotate); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for i := 0; i < 4; i++ {
		*heads = nil
		if code, body := post(); code != 200 || len(*heads) != 1 {
			t.Fatalf("unset: %d %s", code, body)
		}
		seen[(*heads)[0].Get("chatgpt-account-id")] = true
	}
	if !seen["acct-1"] || !seen["acct-2"] {
		t.Fatalf("unset, rotating, both serve it again: %v", seen)
	}
}

// A model out after every account's list was saved isn't barred on
// every account (xybioinfo on X, 0.1.5295: Codex accounts kept to GPT-6
// and GPT-6.1 models were each "set not to serve" GPT-6.2-Sol, and every
// request for it was refused 403). A list saved before what its picker
// offered was kept goes by release date; one saved since by what it
// offered, so a model seen and left out of every list stays barred.
func TestAccountModelsNewModelNotBarred(t *testing.T) {
	heads := twoAccounts(t)
	// the ChatGPT account's list, as Codex keeps it, and models.dev's days
	var own, rows []string
	for i, m := range [][2]string{{"gpt-6.2-sol", "2026-11-17"}, {"gpt-6.2-astra", "2026-11-17"}, {"gpt-6.1-terra", "2026-10-26"}, {"gpt-6.1-sol", "2026-09-29"}, {"gpt-6-astra", "2026-09-04"}} {
		own = append(own, fmt.Sprintf(`{"slug":%q,"visibility":"list","priority":%d}`, m[0], i+1))
		rows = append(rows, `"`+m[0]+`":{"id":"`+m[0]+`","name":"`+m[0]+`","release_date":"`+m[1]+`","tool_call":true,"reasoning":true,"modalities":{"input":["text"],"output":["text"]},"limit":{"context":400000,"output":128000},"cost":{"input":1,"output":2}}`)
	}
	os.MkdirAll(filepath.Join(os.Getenv("HOME"), ".codex"), 0o700)
	os.WriteFile(filepath.Join(os.Getenv("HOME"), ".codex", "models_cache.json"), []byte(`{"etag":"\"v1\"","models":[`+strings.Join(own, ",")+`]}`), 0o600)
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	if err := os.WriteFile(catalog.CachePath(), []byte(`{"openai":{"id":"openai","name":"OpenAI","models":{`+strings.Join(rows, ",")+`}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	s := New()
	post := func(model string) (int, string) { return pinnedPost(t, s, "/v1/responses", "codex/"+model, "") }
	kept := []string{"gpt-6.1-terra", "gpt-6.1-sol"}
	for _, u := range []string{"me@example.com", "spare@example.com"} {
		if err := provider.SetAccountModels("codex", u, kept); err != nil {
			t.Fatal(err)
		}
	}
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	if seen := p.AccountModelsSeen["me@example.com"]; !slices.Contains(seen, "gpt-6.2-sol") {
		t.Fatalf("what the picker offered isn't kept: %v", p.AccountModelsSeen)
	}
	// as a list saved before 0.1.5433 is kept: no record of what was offered
	p.AccountModelsSeen = nil
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"gpt-6.2-sol", "gpt-6.2-astra"} {
		*heads = nil
		if code, body := post(m); code != 200 || len(*heads) != 1 {
			t.Fatalf("%s, out after every list: %d %s", m, code, body)
		}
	}
	// an older model each list left out stays barred, and says where to
	// let an account serve it
	*heads = nil
	if code, body := post("gpt-6-astra"); code != 403 || len(*heads) != 0 || !strings.Contains(body, "own list of models") || !strings.Contains(body, "All models") {
		t.Fatalf("an older model left out: %d %s", code, body)
	}
	// saved since, gpt-6.2-sol among what the picker offered: left out
	for _, u := range []string{"me@example.com", "spare@example.com"} {
		if err := provider.SetAccountModels("codex", u, kept); err != nil {
			t.Fatal(err)
		}
	}
	*heads = nil
	if code, body := post("gpt-6.2-sol"); code != 403 || len(*heads) != 0 {
		t.Fatalf("a model offered and left out of every list: %d %s", code, body)
	}
}
