package edit

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// piModels is a models file the shape of Pi's, magpie's provider holding
// n models, JSONC and with a BOM, older than a write could be told from.
func piModels(t testing.TB, n int) (string, int) {
	var b strings.Builder
	b.WriteString("\ufeff{\n  // magpie's\n  \"providers\": {\n    \"magpie\": {\n      \"api\": \"anthropic-messages\",\n      \"models\": [\n")
	for i := range n {
		fmt.Fprintf(&b, "        {\"id\": \"vendor/model-%d\", \"name\": \"Model %d, the long name it shows\", \"contextWindow\": 200000, \"cost\": {\"input\": 3, \"output\": 15}},\n", i, i)
	}
	b.WriteString("      ],\n    },\n    \"o\\u0074her\": {\"api\": null, \"n\": 0, \"off\": false},\n  },\n  \"a.b\": 1,\n}\n")
	path := filepath.Join(t.TempDir(), "models.json")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	return path, b.Len()
}

// HasJSON answers as GetJSON's ok does, for an object, an array, a
// string, null, false, zero, a key written with an escape, a dot in a key
// and what isn't there, and copies none of the value it finds: an
// agent's row asks it of magpie's provider, models and all, each poll.
func TestHasJSONAsGetJSON(t *testing.T) {
	path, size := piModels(t, 300)
	for _, k := range []string{
		"providers", "providers.magpie", "providers.magpie.models", "providers.magpie.models.299.id",
		"providers.magpie.api", "providers.other", "providers.other.api", "providers.other.n",
		"providers.other.off", "a\\.b", "a.b", "providers.magpie.models.300", "providers.nobody",
		"providers.magpie.api.x", "", "providers.magpie.models.#",
	} {
		_, want := GetJSON(path, k)
		if got := HasJSON(path, k); got != want {
			t.Errorf("%q: HasJSON %v, GetJSON's ok %v", k, got, want)
		}
	}
	for _, p := range []string{filepath.Join(t.TempDir(), "none.json"), filepath.Join(t.TempDir(), "empty.json")} {
		if strings.HasSuffix(p, "empty.json") {
			if err := os.WriteFile(p, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if HasJSON(p, "providers") {
			t.Errorf("%s: has providers", filepath.Base(p))
		}
	}

	const looks = 20
	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	for range looks {
		if !HasJSON(path, "providers.magpie") {
			t.Fatal("magpie's provider not found")
		}
	}
	runtime.ReadMemStats(&m1)
	if per, limit := (m1.TotalAlloc-m0.TotalAlloc)/looks, uint64(size/50); per > limit {
		t.Errorf("a look for magpie's provider in a %d KB file allocates %d bytes, over %d", size>>10, per, limit)
	}
}
