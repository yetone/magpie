package redact

import (
	"strings"
	"testing"
	"time"
)

// soon fails t when f takes longer than most: the best of three, so a busy
// machine doesn't say it is slow, and one that takes ten times that long
// isn't tried again.
func soon(t *testing.T, what string, most time.Duration, f func()) {
	t.Helper()
	if raceOn {
		most *= 10
	}
	var took time.Duration
	for range 3 {
		at := time.Now()
		f()
		if took = time.Since(at); took <= most {
			return
		} else if took > 10*most {
			break
		}
	}
	t.Errorf("%s took %v, more than %v", what, took, most)
}

// A list of names of which the last alone is told for one ("李娜、刘洋、…,
// 联系人") is read back from it in one pass, however long, and one told in
// the middle reaches both its ends.
func TestLongListOfNamesIsReadBack(t *testing.T) {
	const names = 20_000
	s := strings.Repeat("李娜、", names) + "刘洋"
	last := len(s) - len("刘洋")
	for _, c := range []struct {
		what string
		at   int
	}{
		{"the last told", last},
		{"the first told", 0},
		{"one in the middle told", names / 2 * len("李娜、")},
	} {
		person := []span{{c.at, c.at + len("刘洋"), "PERSON", ByModel, 0.9, false, knownByUnknown, ""}}
		var got []span
		soon(t, "a list of 20,000 names, "+c.what, 2*time.Second, func() { got = zhNameSpans(s, person, false) })
		if len(got) < names {
			t.Errorf("%s: %d names of %d masked", c.what, len(got), names+1)
		}
	}
	// what a list breaks at stays as it was: 李娜 isn't joined to a name
	s = "李娜。王芳、刘洋"
	at := strings.Index(s, "刘洋")
	got := zhNameSpans(s, []span{{at, at + len("刘洋"), "PERSON", ByModel, 0.9, false, knownByUnknown, ""}}, false)
	for _, g := range got {
		if s[g.start:g.end] == "李娜" {
			t.Errorf("李娜 is masked in %q, though nothing joins it to a name", s)
		}
	}
}

// What the model finds now is set beside what a text went with before by
// looking it up, not by reading that whole list for each.
func TestManyValuesFoundLateAreLookedUp(t *testing.T) {
	const values = 100_000
	raw := strings.Repeat("a@b.example ", values)
	size := len("a@b.example ")
	now := make([]span, values)
	kept := make([]span, values)
	for i := range now {
		now[i] = span{i * size, (i+1)*size - 1, "EMAIL", ByModel, 0.9, false, knownByUnknown, ""}
		// the same in the other order, as another build may have written it
		kept[values-1-i] = now[i]
	}
	soon(t, "100,000 values found again", 2*time.Second, func() {
		learnLate(raw, now, kept, Options{Personal: true}, false)
	})
}
