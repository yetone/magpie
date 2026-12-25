package labels

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filememo"
)

const (
	idA = "0b9c1f0e-7a55-4a53-9a5b-2f5c1c0f0a01"
	idB = "0b9c1f0e-7a55-4a53-9a5b-2f5c1c0f0a02"
)

// computer is a config folder of its own, as another computer has.
func computer(t *testing.T) func(func()) {
	t.Helper()
	dir := t.TempDir()
	return func(do func()) {
		t.Helper()
		t.Setenv("XDG_CONFIG_HOME", dir)
		if !strings.HasPrefix(Path(), dir) {
			t.Fatalf("labels at %s, not in the test's %s", Path(), dir)
		}
		do()
	}
}

func one(agent, id string) [][]Ref { return [][]Ref{{{agent, id}}} }

func mustSet(t *testing.T, s [][]Ref, label string, on bool, at time.Time) string {
	t.Helper()
	l, err := set(s, label, on, at)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func now(t *testing.T) View {
	t.Helper()
	v, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func data(t *testing.T) []byte {
	t.Helper()
	b, err := Data()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSetAndLookUp(t *testing.T) {
	computer(t)(func() {
		if v := now(t); !v.None() || v.Stamp() != "" || len(v.Counts()) != 0 {
			t.Fatalf("labels before any: %+v", v)
		}
		at := time.Now()
		if l := mustSet(t, [][]Ref{{{"claude", idA}}, {{"pi", "7"}}}, "  Work\n on it ", true, at); l != "Work on it" {
			t.Fatalf("kept as %q", l)
		}
		before := now(t).Stamp()
		if l := mustSet(t, one("codex", idB), "work ON it", true, at); l != "Work on it" {
			t.Fatalf("a label differing by case became %q", l)
		}
		mustSet(t, one("claude", idA), "alpha", true, at)
		v := now(t)
		if v.Stamp() == before {
			t.Fatal("the stamp stayed with a new label")
		}
		if got := v.Of("claude", idA); !slices.Equal(got, []string{"alpha", "Work on it"}) {
			t.Fatalf("labels %q", got)
		}
		// a long id is one conversation whatever its agent is called; a
		// short one is its own agent's
		if !v.Has("claude-desktop", idA, "alpha") || !v.Has("pi", "7", "Work on it") || v.Has("dsh", "7", "Work on it") {
			t.Fatalf("matching: %+v", v)
		}
		if got := v.Counts(); !slices.Equal(got, []Count{{"alpha", 1}, {"Work on it", 3}}) {
			t.Fatalf("counts %+v", got)
		}
		// ZCode's requests leave out the prefix its database gives an id
		mustSet(t, one("zcode", "sess_"+idB+"z"), "alpha", true, at)
		if !now(t).Has("zcode", idB+"z", "alpha") {
			t.Fatal("a ZCode request isn't of its labelled session")
		}
		mustSet(t, one("zcode", "sess_"+idB+"z"), "alpha", false, at)
		// taken off under every name it goes by
		mustSet(t, [][]Ref{{{"claude-desktop", idA}}}, "alpha", false, at)
		mustSet(t, [][]Ref{{{"omp", "x"}, {"pi", "7"}}}, "Work on it", false, at)
		v = now(t)
		if v.Has("claude", idA, "alpha") || v.Has("pi", "7", "Work on it") || !v.Has("claude", idA, "Work on it") {
			t.Fatalf("after taking off: %+v", v)
		}
		if got := v.Counts(); !slices.Equal(got, []Count{{"Work on it", 2}}) {
			t.Fatalf("a label no session has is still listed: %+v", got)
		}
		for _, bad := range []string{"", " \n", "\u0007"} {
			if _, err := Set(one("claude", idA), bad, true); err == nil {
				t.Errorf("%q was taken as a label", bad)
			}
		}
		if _, err := Set([][]Ref{{{"claude", ""}}}, "x", true); err == nil {
			t.Error("a session with no id was labelled")
		}
	})
}

// The later change stands whichever way the files are merged, and the
// computers end with the same bytes.
func TestMergeLaterWins(t *testing.T) {
	a, b := computer(t), computer(t)
	at := time.Now()
	var da, db []byte
	a(func() {
		mustSet(t, one("claude", idA), "kept", true, at)
		mustSet(t, one("claude", idA), "moved", true, at)
		mustSet(t, one("claude", idA), "same", true, at.Add(time.Second))
		da = data(t)
	})
	b(func() {
		if err := Merge(da); err != nil {
			t.Fatal(err)
		}
		// this computer's clock is an hour behind: its change was still
		// made after the one it changes
		mustSet(t, one("claude", idA), "moved", false, at.Add(-time.Hour))
		mustSet(t, one("codex", idB), "theirs", true, at)
		db = data(t)
	})
	a(func() {
		if err := Merge(db); err != nil {
			t.Fatal(err)
		}
		v := now(t)
		if !slices.Equal(v.Of("claude", idA), []string{"kept", "same"}) || !v.Has("codex", idB, "theirs") {
			t.Fatalf("after the merge: %+v", v)
		}
		if got := data(t); !bytes.Equal(got, db) {
			t.Fatalf("the two differ:\n%s\n%s", got, db)
		}
		// the old copy again changes nothing
		if err := Merge(da); err != nil {
			t.Fatal(err)
		}
		if now(t).Has("claude", idA, "moved") {
			t.Fatal("an older file brought back a label taken off")
		}
	})
	// at the same moment the label stays, on either side
	for _, mine := range []bool{true, false} {
		computer(t)(func() {
			on := []byte(`{"sessions":{"claude:` + idA + `":{"x":{"at":5000000000000}}}}`)
			off := []byte(`{"sessions":{"claude:` + idA + `":{"x":{"at":5000000000000,"gone":true}}}}`)
			first, second := on, off
			if !mine {
				first, second = off, on
			}
			if Merge(first) != nil || Merge(second) != nil || !now(t).Has("claude", idA, "x") {
				t.Errorf("a tie lost the label (its own first: %v)", mine)
			}
		})
	}
}

func TestMergeDropsWhatIsNoLabel(t *testing.T) {
	computer(t)(func() {
		err := Merge([]byte(`{"sessions":{"noagent":{"x":{"at":1}},":id":{"x":{"at":1}},"claude:":{"x":{"at":1}},` +
			`"claude:7":{"":{"at":1}," y ":{"at":1},"ok":{"at":1},"old":{"at":1,"gone":true}}}}`))
		if err != nil {
			t.Fatal(err)
		}
		if got := string(data(t)); got != `{"sessions":{"claude:7":{"ok":{"at":1}}}}` {
			t.Fatalf("kept %s", got)
		}
		if err := Merge([]byte("{")); err == nil {
			t.Fatal("half a file was merged")
		}
	})
}

func TestTakenOffIsForgottenAfterAYear(t *testing.T) {
	computer(t)(func() {
		mustSet(t, one("claude", idA), "x", true, time.Now().Add(-2*goneFor))
		mustSet(t, one("claude", idA), "x", false, time.Now().Add(-goneFor-time.Hour))
		if got := data(t); got != nil {
			t.Fatalf("still kept: %s", got)
		}
		mustSet(t, one("claude", idA), "x", true, time.Now().Add(-time.Hour))
		mustSet(t, one("claude", idA), "x", false, time.Now())
		if got := string(data(t)); !strings.Contains(got, `"gone":true`) {
			t.Fatalf("just taken off, not remembered: %s", got)
		}
	})
}

// A file that can't be read is not no labels: it is never written over.
func TestUnreadableFileIsKept(t *testing.T) {
	computer(t)(func() {
		if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
			t.Fatal(err)
		}
		half := []byte(`{"sessions":{"claude:7":{"x":{"at`)
		if err := os.WriteFile(Path(), half, 0o600); err != nil {
			t.Fatal(err)
		}
		filememo.DropKind("session-labels")
		_, readErr := Read()
		_, setErr := Set(one("claude", "7"), "y", true)
		_, dataErr := Data()
		mergeErr := Merge([]byte(`{"sessions":{"claude:7":{"z":{"at":1}}}}`))
		if readErr == nil || setErr == nil || dataErr == nil || mergeErr == nil {
			t.Fatalf("errors: read %v, set %v, data %v, merge %v", readErr, setErr, dataErr, mergeErr)
		}
		if b, _ := os.ReadFile(Path()); !bytes.Equal(b, half) {
			t.Fatalf("written over: %s", b)
		}
	})
}

func TestName(t *testing.T) {
	for in, want := range map[string]string{
		"a\tb\n c":                "a b c",
		"路由优化":                    "路由优化",
		strings.Repeat("字", 60):   strings.Repeat("字", MaxName),
		"x\x00y\u202ez":           "xyz",
		"👩\u200d💻 pair":           "👩\u200d💻 pair",
		strings.Repeat("ab ", 14): strings.TrimSpace(strings.Repeat("ab ", 14)[:MaxName]),
		"\xffok":                  "ok",
	} {
		if got := Name(in); got != want {
			t.Errorf("Name(%q) = %q, want %q", in, got, want)
		}
		if n := Name(in); Name(n) != n {
			t.Errorf("Name isn't settled for %q", in)
		}
	}
}
