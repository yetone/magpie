package backup

import (
	"os"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/labels"
)

// The labels put on sessions go in a backup with its usage, and only then;
// put back, they join the labels there.
func TestBackupCarriesSessionLabels(t *testing.T) {
	const id = "0b9c1f0e-7a55-4a53-9a5b-2f5c1c0f0a01"
	set := func(label string) {
		t.Helper()
		if _, err := labels.Set([][]labels.Ref{{{Agent: "claude", ID: id}}}, label, true); err != nil {
			t.Fatal(err)
		}
	}
	has := func(want ...string) {
		t.Helper()
		v, err := labels.Read()
		if got := v.Of("claude", id); err != nil || !slices.Equal(got, want) {
			t.Fatalf("labels %q (%v), want %q", got, err, want)
		}
	}
	home(t)
	set("from the backup")
	b, err := Collect(false, "test")
	if err != nil {
		t.Fatal(err)
	}
	plain, err := Seal(b, "pass")
	if err != nil {
		t.Fatal(err)
	}
	if err := WithUsage(&b); err != nil {
		t.Fatal(err)
	}
	if len(b.Usage.Labels) == 0 {
		t.Fatal("no labels in the usage part")
	}
	full, err := Seal(b, "pass")
	if err != nil {
		t.Fatal(err)
	}
	// labels that can't be read are said, not left out
	if err := os.WriteFile(labels.Path(), []byte(`{"sess`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WithUsage(&b); err == nil {
		t.Fatal("a backup was made without the labels it can't read")
	}

	home(t)
	set("here")
	restore := func(sealed []byte, p Parts) {
		t.Helper()
		o, err := Open(sealed, "pass")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Restore(o, p); err != nil {
			t.Fatal(err)
		}
	}
	restore(plain, All)
	has("here")
	restore(full, Parts{})
	has("here")
	restore(full, All)
	has("from the backup", "here")
}
