package davsync

import (
	"context"
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/usage"
)

// The labels put on sessions go with shared usage (cheez_ai on X), sealed,
// a file a computer: each computer ends with the labels of both, one taken
// off on either is off on both, and the same labels are not put twice.
func TestSessionLabelsSharedBetweenComputers(t *testing.T) {
	old := usageEvery
	usageEvery = 0
	t.Cleanup(func() { usageEvery = old })
	fake := &usageDAV{fakeDAV: &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true, Usage: true}
	sync := func(t *testing.T) {
		t.Helper()
		if err := Now(context.Background()); err != nil {
			t.Fatal(err)
		}
		if v := Status(); v.UsageError != "" {
			t.Fatalf("usage not shared: %+v", v)
		}
	}
	const id = "0b9c1f0e-7a55-4a53-9a5b-2f5c1c0f0a01"
	set := func(t *testing.T, label string, on bool) {
		t.Helper()
		if _, err := labels.Set([][]labels.Ref{{{Agent: "claude", ID: id}}}, label, on); err != nil {
			t.Fatal(err)
		}
	}
	want := func(t *testing.T, who string, ls ...string) {
		t.Helper()
		v, err := labels.Read()
		if err != nil {
			t.Fatal(err)
		}
		if got := v.Of("claude", id); !slices.Equal(got, ls) {
			t.Fatalf("%s has %q, want %q", who, got, ls)
		}
	}
	// the labels' files on the server, with their versions
	files := func() map[string]string {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		out := map[string]string{}
		for p, etag := range fake.etags {
			if _, ok := fake.files[p]; ok && strings.HasSuffix(p, labelsExt) {
				out[p] = etag
			}
		}
		return out
	}

	a, b := newComputer(t), newComputer(t)
	a.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	sync(t)
	if f := files(); len(f) != 0 {
		t.Fatalf("no labels, yet files of them: %v", f)
	}
	set(t, "Sorting secrets", true)
	sync(t)
	if f := files(); len(f) != 1 {
		t.Fatalf("a's labels on the server: %v", f)
	}
	for p := range files() {
		if s := string(fake.files[p]); strings.Contains(s, "Sorting") || strings.Contains(s, id) {
			t.Fatalf("not sealed: %.200s", s)
		}
	}

	b.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	set(t, "b's", true)
	sync(t)
	want(t, "b", "b's", "Sorting secrets")
	set(t, "Sorting secrets", false)
	sync(t)
	a.use(t)
	sync(t)
	want(t, "a", "b's")
	// both the same now: nothing more is put
	b.use(t)
	sync(t)
	before := files()
	sync(t)
	a.use(t)
	sync(t)
	if after := files(); len(before) != 2 || !maps.Equal(before, after) {
		t.Fatalf("the same labels put again: %v, then %v", before, after)
	}

	// a's own file unreadable: said, and neither it nor its copy on the
	// server is written over
	half := []byte(`{"sessions":{"claude:`)
	if err := os.WriteFile(labels.Path(), half, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Now(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v := Status(); !strings.Contains(v.UsageError, "session-labels.json") {
		t.Fatalf("a labels file that can't be read isn't said: %q", v.UsageError)
	}
	if got, _ := os.ReadFile(labels.Path()); string(got) != string(half) || !maps.Equal(before, files()) {
		t.Fatalf("written over: %s, %v", got, files())
	}
	// with usage not shared, no label goes
	c := newComputer(t)
	c.use(t)
	off := cfg
	off.Usage = false
	if err := Configure(off); err != nil {
		t.Fatal(err)
	}
	set(t, "c's", true)
	if err := SyncNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	want(t, "c", "c's")
	if f := files(); len(f) != 2 {
		t.Fatalf("usage off, yet labels were put: %v", f)
	}
}

// Labels that can't be read hold back nothing but themselves: the days an
// older magpie shared still get their repositories in the same sync.
func TestUnreadableLabelsHoldBackNothingElse(t *testing.T) {
	d, cfg := newRepoDAV(t)
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local)
	clock := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = clock })
	a := newComputer(t)
	a.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	repotest.Clone(t, filepath.Join(string(a), "app"), "https://github.com/acme/app.git")
	for i := range 5 {
		ran(t, fmt.Sprintf("days-%d", i), filepath.Join(string(a), "app"), now.AddDate(0, 0, -i).Add(-time.Hour), 100+i)
	}
	if err := round(t); err != nil {
		t.Fatal(err)
	}
	id, _ := usage.Computer()
	d.older(t, id)
	if err := os.WriteFile(labels.Path(), []byte(`{"sessions":{"claude:`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := round(t); err == nil || !strings.Contains(err.Error(), "session-labels.json") {
		t.Fatalf("a labels file that can't be read isn't said: %v", err)
	}
	named := 0
	for _, r := range d.repos(t, id) {
		if r == "github.com/acme/app" {
			named++
		}
	}
	if named != 5 {
		t.Fatalf("%d of 5 days got their repositories", named)
	}
}
