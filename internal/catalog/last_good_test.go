package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/lastgood"
)

// labsGood is what models.dev's lab list says of a model the provider
// catalog (lastGood) has not.
const labsGood = `{"openai/gpt-6.1-lab":{"id":"gpt-6.1-lab","limit":{"context":400000}}}`

// A catalog file cut short, zeroed or gone answers from the copy kept when
// it was fetched, the same prices as before; and the shipped or OpenCode's
// catalog isn't asked, which may price a call otherwise. One an older
// magpie fetched has its copy made by keepCopies.
func TestBrokenCatalogAnswersFromItsCopy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api.json":
			w.Write([]byte(lastGood))
		case r.URL.Path == "/models.json":
			w.Write([]byte(labsGood))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	for how, kept := range map[string]func(t *testing.T){
		"fetched": func(t *testing.T) {
			pointAt(t, srv.URL+"/api.json")
			if err := Sync(context.Background()); err != nil {
				t.Fatal(err)
			}
		},
		"an older magpie's": func(t *testing.T) {
			for p, b := range map[string]string{CachePath(): lastGood, LabsPath(): labsGood} {
				if err := writeWhole(p, []byte(b), time.Time{}); err != nil {
					t.Fatal(err)
				}
			}
			keepCopies()
		},
	} {
		for what, spoil := range map[string]func(p string) error{
			"cut short": func(p string) error { return os.WriteFile(p, []byte(`{"openai":{"id":"ope`), 0o644) },
			"zeroed":    func(p string) error { return os.WriteFile(p, make([]byte, len(lastGood)), 0o644) },
			"empty":     func(p string) error { return os.WriteFile(p, nil, 0o644) },
			"gone":      os.Remove,
		} {
			t.Run(how+"/"+what, func(t *testing.T) {
				freshCache(t)
				shipped(t, true)
				t.Cleanup(func() { labsTried.Store(false); v2Tried.Store(false) })
				kept(t)
				for _, p := range []string{CachePath(), LabsPath()} {
					if err := spoil(p); err != nil {
						t.Fatal(err)
					}
				}
				Reset()
				if pr, ok := PriceOf("openai", "gpt-6.1-sol"); !ok || pr.Output != 10 {
					t.Errorf("price = %+v, %v; want the $10 fetched", pr, ok)
				}
				if _, ok := PriceOf("anthropic", "claude-haiku-4-5"); ok {
					t.Error("the shipped catalog answered beside a copy of the fetched one")
				}
				if n := ContextOf("gpt-6.1-lab"); n != 400000 {
					t.Errorf("the lab catalog's window = %d; want 400000", n)
				}
			})
		}
	}
}

// A file that can't be read makes no copy, and leaves the one there is.
func TestNoCopyOfABrokenCatalog(t *testing.T) {
	freshCache(t)
	bak := lastgood.Bak(CachePath())
	if err := writeWhole(CachePath(), []byte(`{"openai":{"id":"ope`), time.Time{}); err != nil {
		t.Fatal(err)
	}
	keepCopies()
	if there(bak) {
		t.Fatal("a file cut short was copied")
	}
	keepCopy(CachePath(), []byte(lastGood))
	keepCopies()
	if b, _ := os.ReadFile(bak); string(b) != lastGood {
		t.Fatalf("the good copy became %q", b)
	}
}

// v2's list answers from its copy too: OpenRouter's embedding models are
// in it alone.
func TestBrokenV2AnswersFromItsCopy(t *testing.T) {
	freshCache(t)
	for p, from := range map[string]string{CachePath(): embeddingsV1_11_23, V2Path(): embeddingsV2_11_23} {
		b, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		if err := writeWhole(p, b, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	keepCopies()
	Reset()
	const id = "qwen/qwen3-embedding-8b"
	want, ok := PriceOf("openrouter", id)
	if !ok || want.Input <= 0 {
		t.Fatalf("v2's price = %+v, %v: the test's file isn't read", want, ok)
	}
	if err := os.WriteFile(V2Path(), []byte(`{"openrouter":{`), 0o644); err != nil {
		t.Fatal(err)
	}
	Reset()
	if pr, ok := PriceOf("openrouter", id); !ok || pr.Input != want.Input {
		t.Fatalf("with v2's file cut short: %+v, %v; want $%v", pr, ok, want.Input)
	}
}

// Seed writes a file that is gone again from its copy, dated as the copy
// is, not from the older one magpie ships with.
func TestSeedRestoresTheCopy(t *testing.T) {
	freshCache(t)
	shipped(t, true)
	at := bundledAt
	t.Cleanup(func() { bundledAt = at })
	bundledAt = time.Now().Add(-30 * 24 * time.Hour)
	if err := writeWhole(CachePath(), []byte(lastGood), time.Time{}); err != nil {
		t.Fatal(err)
	}
	keepCopies()
	day := time.Now().Add(-24 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(lastgood.Bak(CachePath()), day, day); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(CachePath()); err != nil {
		t.Fatal(err)
	}
	Seed()
	if b, _ := os.ReadFile(CachePath()); string(b) != lastGood {
		t.Fatalf("restored as %.60q; want the copy", b)
	}
	if st, err := os.Stat(CachePath()); err != nil || !st.ModTime().Equal(day) {
		t.Fatalf("dated %v, %v; want the copy's %v", st, err, day)
	}
	// a copy older than the shipped one isn't: that one is newer
	old := bundledAt.Add(-time.Hour)
	if err := os.Chtimes(lastgood.Bak(CachePath()), old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(CachePath()); err != nil {
		t.Fatal(err)
	}
	Seed()
	if b, _ := os.ReadFile(CachePath()); string(b) == lastGood {
		t.Fatal("a copy older than the shipped catalog was restored")
	}
}
