package catalog

import (
	"reflect"
	"testing"
)

// Going through every provider's list leaves none of them behind: a page
// that lists every model kept 330 providers' for good, though the user has
// a few.
func TestProviderPassingKeepsNothing(t *testing.T) {
	writeCatalog(t, `{
		"a": {"id": "a", "name": "A", "models": {"m1": {"id": "m1", "name": "M1", "limit": {"context": 1000, "output": 100}, "modalities": {"input": ["text"], "output": ["text"]}}}},
		"b": {"id": "b", "name": "B", "models": {"m2": {"id": "m2", "name": "M2", "release_date": "2026-01-01", "limit": {"context": 2000, "output": 100}, "modalities": {"input": ["text", "image"], "output": ["text"]}}}}
	}`)
	mine := ProviderShared("a")
	for _, id := range Providers() {
		if got := ProviderPassing(id); len(got) != 1 {
			t.Fatalf("%s lists %d models, want 1", id, len(got))
		}
	}
	if got := ProviderPassing("a"); &got[0] != &mine[0] {
		t.Error("a list already kept was made again")
	}
	builtMu.RLock()
	_, kept := built["b"]
	builtMu.RUnlock()
	if kept {
		t.Error("a list only passed over is kept")
	}
	if got, want := ProviderPassing("b"), ProviderShared("b"); !reflect.DeepEqual(got, want) {
		t.Errorf("passed over %+v, asked for %+v", got, want)
	}
	if got := ProviderPassing("nobody"); len(got) != 0 {
		t.Errorf("a provider the catalog has none of lists %+v", got)
	}
}
