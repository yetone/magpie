package memory

import (
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTyped(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
	now := time.Now()
	add := func(at time.Time, texts ...string) {
		t.Helper()
		for _, s := range texts {
			if err := AddTyped(s, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	is := func(at time.Time, want ...string) {
		t.Helper()
		if got := Typed(at); !slices.Equal(got, want) {
			t.Fatalf("got %.200q, not %.200q", got, want)
		}
	}
	is(now)
	add(now.Add(-29*24*time.Hour), "a")
	add(now, "b", "c", "b")
	is(now, "b", "c", "a") // each once, where it was last
	is(now.Add(2*24*time.Hour), "b", "c")

	// so many, and so much
	for i := range typedMost + 5 {
		add(now, strconv.Itoa(i))
	}
	if got := Typed(now); len(got) != typedMost || got[0] != "104" || got[typedMost-1] != "5" {
		t.Fatalf("%d kept, from %q", len(got), got[0])
	}
	half, whole := strings.Repeat("x", typedBytes/2), strings.Repeat("y", typedBytes+1)
	add(now, "z", half, half[1:]+"w")
	is(now, half[1:]+"w", half)
	add(now, whole)
	is(now, whole)

	if i, err := os.Stat(typedPath()); err != nil {
		t.Error(err)
	} else if m := i.Mode().Perm(); m != 0o600 && runtime.GOOS != "windows" {
		t.Errorf("others can read it: %v", m)
	}
	if err := os.WriteFile(typedPath(), []byte("{half"), 0o600); err != nil {
		t.Fatal(err)
	}
	is(now)
	if err := AddTyped("d", now); err == nil {
		t.Error("what couldn't be read was written over")
	}
	if err := Forget(); err != nil {
		t.Fatal(err)
	}
	add(now, "d")
	is(now, "d")
}
