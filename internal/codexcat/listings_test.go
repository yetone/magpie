package codexcat

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// CacheListings says of each model what CacheEntries does, the ones magpie
// added left out, and a field of the wrong type read as missing.
func TestCacheListingsAgreeWithEntries(t *testing.T) {
	home := v1Home(t, `{"etag":"W/\"a+magpie-0011\"","models":[
		{"slug":"gpt-6","display_name":"GPT-6","priority":2,"visibility":"list","context_window":272000,"max_context_window":872000,"auto_compact_token_limit":200000},
		{"slug":"gpt-hide","display_name":"Hidden","priority":9,"visibility":"hide"},
		{"slug":"odd","display_name":7,"priority":"first","visibility":true,"context_window":"272K","auto_compact_token_limit":null},
		{"slug":"relay/glm-5","display_name":"GLM-5","priority":30,"visibility":"list"},
		{"slug":"mine","description":"Mine via magpie","visibility":"list"},
		{"display_name":"no slug"}]}`)
	entries, listed := CacheEntries(), CacheListings()
	if len(listed) != len(entries) || len(listed) != 3 {
		t.Fatalf("listings %v, entries %v", listed, entries)
	}
	for slug, e := range entries {
		name, _ := e["display_name"].(string)
		at, _ := e["priority"].(float64)
		vis, _ := e["visibility"].(string)
		if got, want := listed[slug], (CacheListing{name, int(at), vis, tokens(e["context_window"]), tokens(e["max_context_window"]), tokens(e["auto_compact_token_limit"])}); got != want {
			t.Errorf("%s: listing %+v, entry says %+v", slug, got, want)
		}
	}
	// Codex lists again: the next read has the new list
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"), []byte(`{"etag":"W/\"b\"","models":[
		{"slug":"gpt-7","display_name":"GPT-7","priority":1,"visibility":"list"}]}`), 0o644)
	if got := CacheListings(); len(got) != 1 || got["gpt-7"].Name != "GPT-7" {
		t.Fatalf("after Codex listed again: %v", got)
	}
}

// Asked again with the file as it was, CacheListings doesn't read and
// decode Codex's cache again: a request with spawn_agent asks for it each
// turn, and the file is some 600 KB.
func TestCacheListingsReadOnce(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"etag":"W/\"a\"","models":[`)
	for i := range 60 {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"slug":"gpt-%d","display_name":"GPT %d","priority":%d,"visibility":"list","base_instructions":%q}`, i, i, i, strings.Repeat("Follow the instructions. ", 400))
	}
	b.WriteString("]}")
	home := v1Home(t, b.String())
	path := filepath.Join(home, ".codex", "models_cache.json")
	// a time old enough that the bytes aren't compared again on each read
	old := mustStat(t, path).ModTime().Add(-10 * time.Second)
	os.Chtimes(path, old, old)
	if got := CacheListings(); len(got) != 60 {
		t.Fatalf("listed %d", len(got))
	}
	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	const n = 20
	for range n {
		if len(CacheListings()) != 60 {
			t.Fatal("listing changed")
		}
	}
	runtime.ReadMemStats(&m1)
	size := mustStat(t, path).Size()
	per := (m1.TotalAlloc - m0.TotalAlloc) / n
	t.Logf("file %d B; %d B allocated a read", size, per)
	if per > uint64(size)/20 {
		t.Fatalf("each read of an unchanged %d B cache allocated %d B: it is read and decoded again", size, per)
	}
}

func mustStat(t *testing.T, p string) os.FileInfo {
	t.Helper()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi
}
