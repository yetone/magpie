package provider

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// An account's or key's own list of models is the user's pick from the
// models the provider had then, not a rule about models to come
// (xybioinfo on X, magpie 0.1.5295: two Codex accounts kept to GPT-6
// and GPT-6.1 models, and GPT-6.2-Sol and GPT-6.2-Astra, out after, were
// "set not to serve" on every account: Test models failed, and every
// request was refused 403).

// datedCatalog is models.dev's openai list as the tests read it: the
// reporter's models on their release days (models.dev, 2026-11-28),
// and one with no day.
func datedCatalog(t *testing.T) {
	t.Helper()
	row := func(id, day string) string {
		d := ""
		if day != "" {
			d = `"release_date":"` + day + `",`
		}
		return `"` + id + `":{"id":"` + id + `","name":"` + id + `",` + d + `"tool_call":true,"modalities":{"input":["text"],"output":["text"]},"limit":{"context":400000,"output":128000},"cost":{"input":1,"output":2}}`
	}
	var rows []string
	for _, r := range [][2]string{{"gpt-5.5", "2026-04-23"}, {"gpt-6-astra", "2026-09-04"}, {"gpt-6.1-sol", "2026-09-29"}, {"gpt-6.1-terra", "2026-10-26"},
		{"gpt-6.2-sol", "2026-11-17"}, {"gpt-6.2-astra", "2026-11-17"}, {"gpt-undated", ""}} {
		rows = append(rows, row(r[0], r[1]))
	}
	body := `{"openai":{"id":"openai","name":"OpenAI","models":{` + strings.Join(rows, ",") + `}}}`
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
}

// newModelKeys is a relay of OpenAI's models with two keys, each with a list of
// its own, as AccountServes reads it: lists, and what each was picked
// from.
func newModelKeys(t *testing.T, lists, seen map[string][]string) Provider {
	t.Helper()
	am, sm := map[string][]string{}, map[string][]string{}
	for k, v := range lists {
		am[keyID(k)] = v
	}
	for k, v := range seen {
		sm[keyID(k)] = v
	}
	if len(sm) == 0 {
		sm = nil
	}
	p := Provider{ID: "relay", Chat: "https://relay.example/v1", Catalog: "openai", Key: "sk-1", Keys: []KeyAccount{{Key: "sk-2"}},
		AccountModels: am, AccountModelsSeen: sm}
	if !slices.ContainsFunc(p.Available(), func(m catalog.Model) bool { return m.ID == "gpt-6.2-sol" }) {
		t.Fatalf("the provider doesn't list gpt-6.2-sol: %v", p.Available())
	}
	return p
}

var picked = []string{"gpt-6-astra", "gpt-6.1-sol", "gpt-6.1-terra"}

// A model none of the lists was picked from is served when every list
// leaves it out; one the user saw and left un-ticked is not, nor one the
// provider doesn't list.
func TestAccountModelsNewModelServed(t *testing.T) {
	claudeHome(t)
	datedCatalog(t)
	p := newModelKeys(t, map[string][]string{"sk-1": {"gpt-6-astra"}, "sk-2": {"gpt-6-astra", "gpt-6.1-sol"}},
		map[string][]string{"sk-1": picked, "sk-2": picked})
	for _, k := range []string{"sk-1", "sk-2"} {
		if !p.AccountServes(keyID(k), "gpt-6.2-sol") {
			t.Errorf("%s: a model added since its list was saved is barred", k)
		}
		for _, m := range []string{"gpt-6.1-terra", "not-listed"} {
			if p.AccountServes(keyID(k), m) {
				t.Errorf("%s: %s, offered and left out by every list, or not listed, is served", k, m)
			}
		}
	}
	if !p.AccountServes(keyID("sk-2"), "gpt-6.1-sol") || p.AccountServes(keyID("sk-1"), "gpt-6.1-sol") {
		t.Error("gpt-6.1-sol goes to sk-2 alone, as before")
	}
	// routing has it as AccountServes does
	if out, _, barred, _ := p.KeysFor("gpt-6.2-sol", nil); len(out) != 2 || len(barred) != 0 {
		t.Fatalf("keys for a new model: %d asked, %d barred", len(out), len(barred))
	}
	if out, _, barred, _ := p.KeysFor("gpt-6.1-terra", nil); len(out) != 0 || len(barred) != 2 {
		t.Fatalf("keys for a model left out: %d asked, %d barred", len(out), len(barred))
	}
	if !p.keysBarred("gpt-6.1-terra") || p.keysBarred("gpt-6.2-sol") {
		t.Fatal("keysBarred, which picks the test's words, reads it otherwise")
	}
}

// Where a list that's on serves the new model, it goes there, and the
// others keep to their lists; a key that's off serves nothing for it.
func TestAccountModelsNewModelGoesWhereServed(t *testing.T) {
	claudeHome(t)
	datedCatalog(t)
	seen := map[string][]string{"sk-1": picked, "sk-2": picked}
	// sk-2 held every model it was picked from (Select all available):
	// it takes the new ones beside them, and sk-1 keeps to its list
	p := newModelKeys(t, map[string][]string{"sk-1": {"gpt-6-astra"}, "sk-2": picked}, seen)
	if !p.AccountServes(keyID("sk-2"), "gpt-6.2-sol") || p.AccountServes(keyID("sk-1"), "gpt-6.2-sol") {
		t.Fatal("a new model: the list that held all takes it, the other is passed over")
	}
	// a key with no list of its own serves every model
	p = newModelKeys(t, map[string][]string{"sk-1": {"gpt-6-astra"}}, seen)
	if p.AccountServes(keyID("sk-1"), "gpt-6.2-sol") || !p.AccountServes(keyID("sk-2"), "gpt-6.2-sol") {
		t.Fatal("sk-1 served a new model sk-2, on every model, serves")
	}
	// sk-2 off: sk-1 is the one that's on
	p.Keys[0].Off = true
	if !p.AccountServes(keyID("sk-1"), "gpt-6.2-sol") {
		t.Fatal("with the key that serves it off, the new model is barred everywhere")
	}
}

// A list saved before what it was picked from was kept goes by
// models.dev's dates: a model released after every model in the list is
// new to it; an older one, or one with no date, was left out.
func TestAccountModelsNewModelByDate(t *testing.T) {
	claudeHome(t)
	datedCatalog(t)
	// the reporter's lists: two accounts' worth, as keys
	p := newModelKeys(t, map[string][]string{"sk-1": picked, "sk-2": picked}, nil)
	for _, k := range []string{"sk-1", "sk-2"} {
		for _, m := range []string{"gpt-6.2-sol", "gpt-6.2-astra"} {
			if !p.AccountServes(keyID(k), m) {
				t.Errorf("%s: %s, out after its list, is barred", k, m)
			}
		}
		for _, m := range []string{"gpt-5.5", "gpt-undated", "not-listed"} {
			if p.AccountServes(keyID(k), m) {
				t.Errorf("%s: %s, not newer than its list, is served", k, m)
			}
		}
	}
	// a list of undated models says nothing about a dated one
	p = newModelKeys(t, map[string][]string{"sk-1": {"gpt-undated"}, "sk-2": {"gpt-undated"}}, nil)
	if p.AccountServes(keyID("sk-1"), "gpt-6.2-sol") {
		t.Fatal("a list of undated models read a dated one as new")
	}
}

// Saving a list keeps what the picker offered; clearing it drops it.
func TestSetAccountModelsKeepsWhatWasOffered(t *testing.T) {
	claudeHome(t)
	datedCatalog(t)
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example/v1", Catalog: "openai", Key: "sk-1", Keys: []KeyAccount{{Key: "sk-2"}}}); err != nil {
		t.Fatal(err)
	}
	if err := SetAccountModels("relay", keyID("sk-1"), []string{"gpt-6-astra"}, "img-1"); err != nil {
		t.Fatal(err)
	}
	if err := SetAccountModels("relay", keyID("sk-2"), []string{"gpt-6-astra"}); err != nil {
		t.Fatal(err)
	}
	p, _ := Find("relay")
	seen := p.AccountModelsSeen[keyID("sk-1")]
	for _, m := range []string{"gpt-6-astra", "gpt-6.2-sol", "img-1"} {
		if !slices.Contains(seen, m) {
			t.Fatalf("seen %v lacks %s", seen, m)
		}
	}
	if p.AccountServes(keyID("sk-1"), "gpt-6.2-sol") {
		t.Fatal("gpt-6.2-sol, offered and left out by every list, is served")
	}
	if err := SetAccountModels("relay", keyID("sk-1"), nil); err != nil {
		t.Fatal(err)
	}
	p, _ = Find("relay")
	if p.AccountModelsSeen[keyID("sk-1")] != nil || p.AccountModels[keyID("sk-1")] != nil || p.AccountModelsSeen[keyID("sk-2")] == nil {
		t.Fatalf("cleared, kept %v %v", p.AccountModels, p.AccountModelsSeen)
	}
}
