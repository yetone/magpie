package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// What only reads providers.json on a poll or a request (the Kiro mover
// on each Providers page poll, whether a search API can answer on each
// /v1/models and turn, which usage cards are shown) reads the parse kept
// until the file changes, not a parse of its own; a change saved since
// is read at once.
func TestPollReadsParseProvidersOncePerFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	plugin.UseCached(nil)
	if err := Save(Provider{ID: "kiro", Name: "Kiro", Key: "k1"}); err != nil {
		t.Fatal(err)
	}
	reads := map[string]func(){
		"kiroKey":        func() { kiroKey() },
		"MoveCandidates": func() { MoveCandidates() },
		"SearchAPIs":     func() { SearchAPIs() },
		"SearchKeyOf":    func() { _, _ = SearchKeyOf("tavily", "x") },
		"visibleQuotas":  func() { visibleQuotas(nil) },
		"missingIn":      func() { missingIn("auto-x") },
	}
	for name, read := range reads {
		read()
		before := fileReads.Load()
		for range 3 {
			read()
		}
		if n := fileReads.Load() - before; n != 0 {
			t.Errorf("%s parsed providers.json %d times for 3 reads of an unchanged file, want 0", name, n)
		}
	}
	if err := Save(Provider{ID: "kiro", Name: "Kiro", Key: "k2"}); err != nil {
		t.Fatal(err)
	}
	if got := kiroKey(); got != "k2" {
		t.Fatalf("kiroKey after a save = %q, want k2", got)
	}
}
