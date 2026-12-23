package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/lastgood"
)

// Each magpie names its own answers: two releases have two keys, one
// release has the same key at every start, and a build whose version is
// the same as another's is told apart by its file.
func TestCacheKeyNamesTheBuild(t *testing.T) {
	freshCache(t)
	was := Build
	t.Cleanup(func() { Build = was })
	key := func(v string) string { Build = v; return CacheKey() }
	if key("0.1.7225") == key("0.1.7226") {
		t.Error("two releases have one key: what the older answered stands under the newer's rules")
	}
	for _, v := range []string{"0.1.7225", "v0.1.7225"} {
		if k := key(v); !strings.HasSuffix(k, "|"+v) {
			t.Errorf("a release's key = %q; want its version alone at the end", k)
		}
	}
	if ownFile() == "" {
		t.Fatal("this test's own file can't be told")
	}
	for _, v := range []string{"dev", "v0.1.7225-3-gabcdef0", "v0.1.7225-dirty", "", "v0.1", "0.1.x"} {
		if k := key(v); !strings.HasSuffix(k, "|"+v+"@"+ownFile()) {
			t.Errorf("Build %q: key = %q; want the build's file in it", v, k)
		}
	}
}

// Unread is about files DiskKey names that can't be read now: there and
// broken, or read for the key kept and gone since. A machine that never had
// one has nothing to wait for, and a copy that parses is the file.
func TestUnread(t *testing.T) {
	freshCache(t)
	shipped(t, true)
	if Unread(DiskKey()) || Unread("") {
		t.Fatal("a machine with no catalog waits for one")
	}
	put := func(p, b string) {
		t.Helper()
		if err := writeWhole(p, []byte(b), time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{CachePath(), LabsPath(), V2Path(), KeptPath()} {
		never := DiskKey()
		put(p, lastGood)
		had := DiskKey()
		if Unread(had) || Unread(never) {
			t.Fatalf("%s reads", p)
		}
		for what, spoil := range map[string]func(){
			"cut short": func() { put(p, `{"openai":{"id":"ope`) },
			"empty":     func() { put(p, "") },
			"gone":      func() { os.Remove(p) },
		} {
			spoil()
			if !Unread(had) {
				t.Errorf("%s %s reads", p, what)
			}
			if Unread(never) != (what != "gone") {
				t.Errorf("%s %s, never read before: unread %v", p, what, Unread(never))
			}
			put(lastgood.Bak(p), lastGood)
			if Unread(had) {
				t.Errorf("%s %s has a copy and doesn't read", p, what)
			}
			os.Remove(lastgood.Bak(p))
		}
		os.Remove(p)
	}
	// the key of a file that is there but couldn't be opened is none
	if Unread("stat:12:34|missing|missing|missing|dev@") {
		t.Error("waits for a file no key says was read")
	}
	// nor is a key from before what makers last charged was in it
	if Unread("missing|missing|missing|0.1.7229") {
		t.Error("waits for a record no magpie before this one kept")
	}
}

// CacheKey is what KeyedBy says of DiskKey, which nothing changes.
func TestKeyedBy(t *testing.T) {
	freshCache(t)
	was := keyedBy.Load()
	t.Cleanup(func() { keyedBy.Store(was) })
	keyedBy.Store(nil)
	disk := DiskKey()
	if CacheKey() != disk {
		t.Errorf("CacheKey %s, DiskKey %s", CacheKey(), disk)
	}
	KeyedBy(func(k string) string { return "held:" + k })
	if CacheKey() != "held:"+disk || DiskKey() != disk {
		t.Errorf("CacheKey %s, DiskKey %s", CacheKey(), DiskKey())
	}
}

// TierEra is TierTimes read the other way: a time in each rate's days.
func TestTierEra(t *testing.T) {
	n := 0
	for k, rates := range tierTimes {
		for era, r := range rates {
			at, ok := TierEra(k[0], strings.ToUpper(k[1]), era)
			if x, got := TierTimes(k[0], k[1], at); !ok || got != era || x != r.Times {
				t.Errorf("%v era %d at %v (%v): %v times, era %d; want %v", k, era, at, ok, x, got, r.Times)
			}
			n++
		}
		for _, era := range []int{-1, len(rates)} {
			if _, ok := TierEra(k[0], k[1], era); ok {
				t.Errorf("%v has an era %d", k, era)
			}
		}
	}
	if n == 0 {
		t.Fatal("no dated tier")
	}
	if _, ok := TierEra("gpt-6-astra", "priority", 0); ok {
		t.Error("a tier with no dates has an era")
	}
}

// The copy kept beside a catalog is of the same bytes, fetched again or
// not, so what answers when the file breaks is what the file said.
func TestCopyFollowsTheFile(t *testing.T) {
	freshCache(t)
	body := lastGood
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api.json" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body))
	}))
	defer srv.Close()
	pointAt(t, srv.URL+"/api.json")
	for _, b := range []string{lastGood, lastGood, strings.Replace(lastGood, "}", " }", 1)} {
		body = b
		if err := Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
		file, _ := os.ReadFile(CachePath())
		bak, _ := os.ReadFile(lastgood.Bak(CachePath()))
		if string(file) != b || string(bak) != b {
			t.Fatalf("the file has %d bytes, its copy %d, of %d fetched", len(file), len(bak), len(b))
		}
	}
}
