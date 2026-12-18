package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"testing"
)

// magpieSearchNPM answers npm's search for "magpie" as npm does, a page
// of size at a time from "from", out of all; any other text finds
// nothing. fail, when set, is a page offset that answers 502. It counts
// the pages asked.
func magpieSearchNPM(t *testing.T, all []map[string]any, fail int) *int {
	t.Helper()
	var mu sync.Mutex
	asked := new(int)
	fakeNPM(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("text") != "magpie" {
			w.Write([]byte(`{"objects":[],"total":0}`))
			return
		}
		mu.Lock()
		*asked++
		mu.Unlock()
		from, _ := strconv.Atoi(q.Get("from"))
		size, _ := strconv.Atoi(q.Get("size"))
		if fail > 0 && from == fail {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		var objs []any
		for i := from; i < min(from+size, len(all)); i++ {
			objs = append(objs, map[string]any{"package": all[i], "downloads": map[string]any{"weekly": all[i]["weekly"]}})
		}
		b, _ := json.Marshal(map[string]any{"objects": objs, "total": len(all)})
		w.Write(b)
	})
	return asked
}

func magpieFixture() []map[string]any {
	pkg := func(name, desc string, weekly int, kw ...string) map[string]any {
		return map[string]any{"name": name, "version": "1.0.0", "description": desc, "keywords": kw, "weekly": weekly}
	}
	var all []map[string]any
	// a first page of other plugins, so the ones the test looks for are
	// on the second
	for i := range magpiePage {
		all = append(all, pkg(fmt.Sprintf("magpie-filler-%d", i), "a plugin", 1, "magpie-plugin"))
	}
	// npm's own words for packages magpie-community/plugins listed until
	// 12-19 (registry.npmjs.org, 2026-12-19)
	return append(all,
		pkg("@ztxtech/magpie-layer-guard", "Check file placement through Magpie MCP and enforce it with hooks", 40, "layer-guard", "magpie", "magpie-tools", "mcp"),
		pkg("magpie-privacy-cn", "Offline Magpie plugin for Chinese identifiers, verification codes", 30, "magpie", "magpie-plugin", "privacy"),
		pkg("magpie-plugin-mobile", "Pair the Magpie Mobile app to view aggregate gateway usage", 20),
		pkg("magpie-lamplighter", "Magpie plugin that monitors the quotas of Codex, Claude and Gemini", 10, "magpie", "magpie-plugin", "quota"),
		pkg("magpie-privacy-cn-extra", "more privacy", 900, "magpie-plugin", "privacy"),
		// not magpie's: magpie only in its description
		pkg("layer-guard-cli", "a layer guard that works with magpie too", 5000, "layers"),
	)
}

// A plugin published from its author's own repository is found by the
// Plugins page's search, listed or not: magpie-community/plugins lists
// only its own packages since 12-19, and npm's ranking of "<name>
// magpie" missed most of the plugins it had listed.
func TestSearchFindsMagpiePluginsOnNPM(t *testing.T) {
	asked := magpieSearchNPM(t, magpieFixture(), 0)
	names := func(q string) []string {
		t.Helper()
		hits, err := Search(context.Background(), q)
		if err != nil {
			t.Fatalf("Search(%q): %v", q, err)
		}
		var out []string
		for _, h := range hits {
			out = append(out, h.Package)
		}
		return out
	}
	if got := names("layer guard"); !slices.Equal(got, []string{"@ztxtech/magpie-layer-guard"}) {
		t.Errorf("layer guard = %v", got)
	}
	if got := names("Layer-Guard"); !slices.Equal(got, []string{"@ztxtech/magpie-layer-guard"}) {
		t.Errorf("Layer-Guard = %v", got)
	}
	// the package it names comes first, over one downloaded more
	if got := names("magpie-privacy-cn"); len(got) != 2 || got[0] != "magpie-privacy-cn" {
		t.Errorf("magpie-privacy-cn = %v", got)
	}
	if got := names("mobile"); !slices.Equal(got, []string{"magpie-plugin-mobile"}) {
		t.Errorf("mobile = %v", got)
	}
	if got := names("verification codes"); !slices.Equal(got, []string{"magpie-privacy-cn"}) {
		t.Errorf("verification codes = %v", got)
	}
	// a name in two languages, npm having one of them: the most words
	// any package has is enough, and "magpie" is no word to count
	if got := names("Lamplighter 点灯人"); !slices.Equal(got, []string{"magpie-lamplighter"}) {
		t.Errorf("Lamplighter 点灯人 = %v", got)
	}
	if got := names("magpie 点灯人"); len(got) != 0 {
		t.Errorf("magpie 点灯人 = %v", got)
	}
	// two pages, asked once for every search above
	if *asked != 2 {
		t.Errorf("npm's search asked %d times, want 2", *asked)
	}
}

// A page that didn't come is unknown: the pages that came are searched,
// and nothing is kept, so the next search asks again.
func TestSearchMagpieAsksAgainAfterAPageFailed(t *testing.T) {
	asked := magpieSearchNPM(t, magpieFixture(), magpiePage)
	for range 2 {
		hits, err := Search(context.Background(), "filler 7")
		if err != nil || len(hits) == 0 {
			t.Fatalf("Search = %v, %v", hits, err)
		}
	}
	if *asked != 4 {
		t.Errorf("npm's search asked %d times, want 4", *asked)
	}
}
