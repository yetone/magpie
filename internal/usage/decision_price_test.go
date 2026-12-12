package usage

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Norethcy on X: Jev 1.14 calls on OpenCode were counted unpriced, and
// the price sheet asked for a price models.dev lists. Calls recorded
// before are priced once the catalog has v2's decision models, on OpenCode
// Go, on Zen and at TypeSafe, and Zen's free Jev is counted free, not
// unpriced.
func TestRecordedDecisionCallsPricedAfterSync(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("..", "catalog", "testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	v1, v2 := read("models.dev-2026-12-12-opencode-v1.json"), read("models.dev-v2-2026-12-12-opencode-typesafe.json")
	v2On := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api.json":
			w.Write(v1)
		case r.URL.Path == "/experimental/v2.0/api.json" && v2On:
			w.Write(v2)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	restore := catalog.KeepFreshForTest(srv.URL + "/api.json")
	t.Cleanup(restore)
	t.Cleanup(catalog.Reset)
	if err := catalog.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}

	gop, err := provider.FromPreset("opencode-go")
	if err != nil {
		t.Fatal(err)
	}
	gop.Key = "sk-go-test"
	if err := provider.Save(gop); err != nil {
		t.Fatal(err)
	}
	zen, err := provider.FromPreset("opencode-zen")
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(zen); err != nil {
		t.Fatal(err)
	}
	// TypeSafe's own Jev, priced from its maker's v2 catalog
	ts, err := provider.FromPreset("typesafe")
	if err != nil {
		t.Fatal(err)
	}
	ts.Key = "sk-ts-test"
	if err := provider.Save(ts); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	Append(Record{Time: now.Add(-4 * time.Minute), Agent: "claude-code", Provider: gop.ID, Model: "jev-1.14",
		Input: 200_000, Status: 200})
	Append(Record{Time: now.Add(-3 * time.Minute), Agent: "claude-code", Provider: zen.ID, Model: "jev-1.14",
		Input: 100_000, Status: 200})
	Append(Record{Time: now.Add(-2 * time.Minute), Agent: "claude-code", Provider: zen.ID, Model: "jev-1.13-free",
		Input: 50_000, Status: 200})
	Append(Record{Time: now.Add(-90 * time.Second), Agent: "claude-code", Provider: ts.ID, Model: "jev-latest",
		Input: 100_000, Status: 200})
	Append(Record{Time: now.Add(-time.Minute), Agent: "claude-code", Provider: gop.ID, Model: "glm-5.3",
		Input: 10_000, Output: 1_000, Status: 200})
	chat := (10_000*1.4 + 1_000*4.4) / 1e6

	rows, _, _ := Ledger(Month, Filter{})
	if len(rows) != 5 {
		t.Fatalf("rows %d", len(rows))
	}
	if s := Summarize(Month); s.Unpriced != 4 || math.Abs(s.Cost-chat) > 1e-12 {
		t.Fatalf("before v2: cost %v unpriced %d, want %v and 4 (the fixture or the old pricing changed)", s.Cost, s.Unpriced, chat)
	}

	v2On = true
	if err := catalog.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	jev := 400_000 * 0.042 / 1e6
	rows, sum, _ := Ledger(Month, Filter{})
	for _, r := range rows {
		if !r.Priced {
			t.Errorf("%s on %s still unpriced", r.Model, r.Provider)
		}
		if r.Model == "jev-1.13-free" && r.Cost != 0 {
			t.Errorf("the free Jev cost %v", r.Cost)
		}
	}
	if math.Abs(sum.Cost-(chat+jev)) > 1e-12 {
		t.Errorf("ledger cost %v, want %v", sum.Cost, chat+jev)
	}
	if s := Summarize(Month); s.Unpriced != 0 || math.Abs(s.Cost-(chat+jev)) > 1e-12 {
		t.Errorf("after v2: cost %v unpriced %d, want %v and 0", s.Cost, s.Unpriced, chat+jev)
	}
}
