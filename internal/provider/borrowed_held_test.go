package provider

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/testenv"
)

// The Providers page lists every relay's models, and the relays a user
// adds list the same ones: each asked borrowedEfforts again for each
// relay, through the catalog's spellings, its maker's line and the
// suffixes a proxy adds. While what it is worked out from is held, an id
// is worked out once, and each caller still gets its own copy; a catalog
// read again gives the levels it has now.
func TestBorrowedEffortsWorkedOutOncePerHold(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(levels string) {
		t.Helper()
		if err := os.WriteFile(catalog.CachePath(), []byte(`{
		  "anthropic": {"models": {
		    "claude-opus-5-5": {"id":"claude-opus-5-5","reasoning":true,"reasoning_options":[{"type":"effort","values":[`+levels+`]}]}}}
		}`), 0o644); err != nil {
			t.Fatal(err)
		}
		catalog.Reset()
	}
	write(`"low","medium","high","xhigh","max"`)
	t.Cleanup(catalog.Reset)

	const id = "claude-opus-5-5-high" // a proxy's name for the model at high
	want := []string{"low", "medium", "high", "xhigh", "max"}
	if got := borrowedEfforts(id); !slices.Equal(got, want) {
		t.Fatalf("outside a hold: %v, want %v", got, want)
	}

	release := Hold()
	defer release()
	if got := borrowedEfforts(id); !slices.Equal(got, want) {
		t.Fatalf("in a hold: %v, want %v", got, want)
	}
	// a caller writing into its copy changes nobody else's
	got := borrowedEfforts(id)
	got[0] = "changed"
	if again := borrowedEfforts(id); !slices.Equal(again, want) {
		t.Fatalf("after a caller wrote into its copy: %v, want %v", again, want)
	}
	if !raceOn {
		// the copy alone: worked out again, the lookups allocate more
		if n := testenv.AllocsPerRun(50, func() { borrowedEfforts(id) }); n > 1 {
			t.Errorf("an id asked again in a hold allocates %v times, want the copy alone", n)
		}
	}

	write(`"low","high"`)
	if got := borrowedEfforts(id); !slices.Equal(got, []string{"low", "high"}) {
		t.Fatalf("after the catalog was read again: %v, want [low high]", got)
	}
}
