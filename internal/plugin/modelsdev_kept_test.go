package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// The host kept the whole models.dev catalog it read, ~11 MB of its heap
// for the real one (330 providers, ~10,000 models), to read the entries of
// the providers its plugins sign in to. It keeps those entries: a catalog
// as big grows the heap by far less than the catalog parsed, and the
// plugin's provider still has its models.dev models.
func TestHostKeepsOnlyItsProvidersOfModelsDev(t *testing.T) {
	sandbox(t)
	catalog.Reset()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, err := filepath.Abs("testdata/mdevheap/index.js")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	heap := func() (int, map[string]bool) {
		forgetProviders()
		ps, err := Providers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		n, ids := -1, map[string]bool{}
		for _, p := range ps {
			if p.ID != "heapco" {
				continue
			}
			for _, m := range p.Models {
				ids[m.ID] = true
				if v, ok := strings.CutPrefix(m.ID, "heap-"); ok {
					n, _ = strconv.Atoi(v)
				}
			}
		}
		if n < 0 {
			t.Fatalf("no heap size in %+v", ps)
		}
		return n, ids
	}
	before, _ := heap()

	// a catalog the size of models.dev's: heapco's entry among 330
	// others of 30 models each
	md := map[string]any{"heapco": map[string]any{"id": "heapco", "name": "HeapCo", "models": map[string]any{
		"mdev-heap-model": map[string]any{"id": "mdev-heap-model", "name": "From models.dev"},
	}}}
	for i := range 330 {
		models := map[string]any{}
		for j := range 30 {
			id := fmt.Sprintf("vendor-%d/model-%d", i, j)
			models[id] = map[string]any{
				"id": id, "name": fmt.Sprintf("Model %d of vendor %d", j, i), "family": "family", "attachment": j%2 == 0,
				"reasoning": j%3 == 0, "tool_call": true, "temperature": true, "release_date": "2026-01-02", "last_updated": "2026-02-03",
				"modalities":   map[string]any{"input": []string{"text", "image"}, "output": []string{"text"}},
				"open_weights": false, "cost": map[string]any{"input": 1.25, "output": 10, "cache_read": 0.125},
				"limit": map[string]any{"context": 400000, "output": 128000},
			}
		}
		md[fmt.Sprintf("vendor-%d", i)] = map[string]any{"id": fmt.Sprintf("vendor-%d", i), "name": fmt.Sprintf("Vendor %d", i),
			"env": []string{"VENDOR_API_KEY"}, "npm": "@ai-sdk/openai-compatible", "api": "https://vendor.invalid/v1", "doc": "https://vendor.invalid/docs", "models": models}
	}
	b, err := json.Marshal(md)
	if err != nil {
		t.Fatal(err)
	}
	p := catalog.CachePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(p) })

	after, ids := heap()
	if !ids["mdev-heap-model"] {
		t.Fatalf("heapco's models.dev model isn't listed: %v", ids)
	}
	// the catalog parsed whole is ~3x its bytes on the heap
	if grew := after - before; grew > len(b)/4 {
		t.Fatalf("the heap grew %d bytes, from %d to %d, with a %d-byte catalog: the host keeps all of it", grew, before, after, len(b))
	}
	t.Logf("heap %d → %d with a %d-byte catalog", before, after, len(b))
}
