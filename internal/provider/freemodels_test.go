package provider

import "testing"

// FreeModels answers as FreeModel does for every model, by any case of
// its id, one listed twice by its first, one priced or not listed at all,
// and every model of a provider counted free.
func TestFreeModelsAsFreeModel(t *testing.T) {
	prefsHome(t)
	if err := Save(Provider{ID: "fm", Name: "FM", Key: "sk-fm", Chat: "http://127.0.0.1:9/v1"}); err != nil {
		t.Fatal(err)
	}
	liveFree(t, "fm", `{"models":[
		{"id":"free-one","free":true},
		{"id":"paid-one","cost":{"input":3,"output":15}},
		{"id":"Twice","free":true},
		{"id":"twice"},
		{"id":"zero-priced"}
	]}`)
	p, err := Find("fm")
	if err != nil {
		t.Fatal(err)
	}
	counted := *p
	counted.CountFree = true
	models := []string{"free-one", "FREE-ONE", "paid-one", "Twice", "twice", "TWICE", "zero-priced", "nobody-lists-this", ""}
	for _, q := range []Provider{*p, counted} {
		free := q.FreeModels()
		for _, m := range models {
			if got, want := free(m), q.FreeModel(m); got != want {
				t.Errorf("CountFree %v, %q: FreeModels %v, FreeModel %v", q.CountFree, m, got, want)
			}
		}
	}
	if !p.FreeModels()("free-one") || p.FreeModels()("paid-one") {
		t.Fatal("the fixture's free and paid models read alike")
	}
}
