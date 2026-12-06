package plugin

import (
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

func TestKeepListedMarksTheListItKept(t *testing.T) {
	last := []Provider{{
		ID:     "office",
		Spec:   "acme",
		Models: []Model{{ID: "good"}},
		Accounts: []Account{{
			Key:    "main",
			Models: []string{"good"},
		}},
	}}

	got := keepListed([]Provider{{
		ID:       "office",
		Spec:     "acme",
		FellBack: true,
		Models:   []Model{{ID: "fallback"}},
	}}, last)
	if !got[0].ListKept {
		t.Fatal("the provider's kept list isn't marked")
	}
	if ids := modelIDs(got[0].Models); !slices.Equal(ids, []string{"good"}) {
		t.Fatalf("kept models %v", ids)
	}

	got = keepListed([]Provider{{
		ID:     "office",
		Spec:   "acme",
		Models: []Model{{ID: "good"}},
		Accounts: []Account{{
			Key:      "main",
			Models:   []string{"fallback"},
			FellBack: true,
		}},
	}}, last)
	if !got[0].Accounts[0].ListKept {
		t.Fatal("the account's kept list isn't marked")
	}
	if ids := got[0].Accounts[0].Models; !slices.Equal(ids, []string{"good"}) {
		t.Fatalf("kept account models %v", ids)
	}
}

func modelIDs(models []Model) []string {
	ids := make([]string, 0, len(models))
	for _, model := range models {
		ids = append(ids, model.ID)
	}
	return ids
}

// The mark is the relist loop's alone: a fell-back answer whose list was
// kept is the same list as the one before, so nothing is told of a change
// (OnListed) and the file on disk is the same, as before the mark (#8475).
// Written, it made each fell-back answer, and the good one after it, a
// change of list.
func TestKeptListIsNoChange(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	UseCached(nil)
	t.Cleanup(func() { Told(); UseCached(nil) })
	var n atomic.Int64
	onListedMu.Lock()
	was := onListed
	onListed = []func(){func() { n.Add(1) }}
	onListedMu.Unlock()
	t.Cleanup(func() { onListedMu.Lock(); onListed = was; onListedMu.Unlock() })
	good := func() []Provider {
		return []Provider{{ID: "office", Spec: "acme", Name: "Office", Models: []Model{{ID: "good"}}}}
	}
	commitProviders(good(), nil)
	Told()
	disk, err := os.ReadFile(providersPath())
	if err != nil {
		t.Fatal(err)
	}
	kept := commitProviders([]Provider{{ID: "office", Spec: "acme", Name: "Office", FellBack: true, Models: []Model{{ID: "fallback"}}}}, nil)
	Told()
	if !kept[0].ListKept {
		t.Fatal("the kept list isn't marked for the relist loop")
	}
	if got := n.Load(); got != 1 {
		t.Fatalf("a kept list was told as a change: %d", got)
	}
	if b, err := os.ReadFile(providersPath()); err != nil || string(b) != string(disk) {
		t.Fatalf("a kept list changed the file: %v\n%s\nwas\n%s", err, b, disk)
	}
	commitProviders(good(), nil)
	Told()
	if got := n.Load(); got != 1 {
		t.Fatalf("the good list after a kept one was told as a change: %d", got)
	}
}
