package memdistill

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/memory"
)

// crowd saves n memories, 20 to a conversation, so a tidy shows them all,
// each conversation's together (MaxGroup); more is put after each text.
func crowd(t *testing.T, n int, more string) {
	t.Helper()
	at := now().Add(-time.Hour)
	var ms []*memory.Memory
	for i := range n {
		ms = append(ms, &memory.Memory{ID: fmt.Sprintf("m_c%d", i), Text: strings.TrimSpace(fmt.Sprintf("Fact zq%dx holds %s", i, more)), Kind: memory.Fact, Scope: memory.Global, Origin: memory.FromAgent, Status: memory.Active,
			Created: at, Updated: at, Sources: []memory.Source{{Agent: "codex", Session: fmt.Sprintf("c%d", i/20)}}})
	}
	if got, err := memory.Import(ms, nil); got != n || err != nil {
		t.Fatal(got, err)
	}
}

// lone saves a memory no other is like, last touched forty days ago, so a
// tidy shows it by itself.
func lone(id, text string) *memory.Memory {
	at := now().Add(-40 * 24 * time.Hour)
	return &memory.Memory{ID: id, Text: text, Kind: memory.Fact, Scope: memory.Global, Origin: memory.FromAgent, Status: memory.Active, Created: at, Updated: at}
}

// A request says how large a reply its memories need, thinking counted:
// what gzoldou measured over 120 of them (15447 tokens at low, #10705)
// and some to spare. A tidy of one or a few keeps room to think and
// answer in, and memories much longer than usual go fewer a request, so
// that none is given less for its text or more than 120 usual ones are.
func TestDreamReplyRoomFollowsTheNotes(t *testing.T) {
	if n := ReplyRoom(context.Background()); n != 0 {
		t.Fatalf("a request that isn't a tidy's has room %d", n)
	}
	const least, most = 8192, 19200
	for _, c := range []struct {
		name  string
		save  func(t *testing.T)
		rooms []int
		shown []int
	}{
		{"one", func(t *testing.T) {
			// and one of the user's own, which isn't shown: a scope needs two
			own := lone("m_own", "Deploys go through the staging box")
			own.Origin = memory.FromUser
			if n, err := memory.Import([]*memory.Memory{lone("m_one", "Fact zq1x holds"), own}, nil); n != 2 || err != nil {
				t.Fatal(n, err)
			}
		}, []int{least}, []int{1}},
		{"two", func(t *testing.T) { crowd(t, 2, "") }, []int{least}, []int{2}},
		{"ten", func(t *testing.T) { crowd(t, 10, "") }, []int{least}, []int{10}},
		{"sixty", func(t *testing.T) { crowd(t, 60, "") }, []int{9600}, []int{60}},
		{"120 usual", func(t *testing.T) { crowd(t, 120, strings.Repeat("it is so ", 40)) }, []int{most}, []int{120}},
		// 1000 letters each is two and a half usual ones: 40 a request
		{"120 long", func(t *testing.T) { crowd(t, 120, strings.Repeat("a", 980)) }, []int{16000, 16000, 16000}, []int{40, 40, 40}},
		// one group is over a request's share by itself: never split, and
		// given no more than another
		{"40 of MaxText in Chinese", func(t *testing.T) { crowd(t, 40, strings.Repeat("字", memory.MaxText-20)) }, []int{most, most}, []int{20, 20}},
	} {
		t.Run(c.name, func(t *testing.T) {
			newSandbox(t)
			c.save(t)
			var rooms, shown []int
			if _, err := Dream(context.Background(), "a/m", func(ctx context.Context, _, _, _, user string) (string, error) {
				rooms, shown = append(rooms, ReplyRoom(ctx)), append(shown, strings.Count(user, "Fact zq"))
				return `{"merge":[],"stale":[]}`, nil
			}); err != nil {
				t.Fatal(err)
			}
			if fmt.Sprint(shown) != fmt.Sprint(c.shown) {
				t.Fatalf("shown %v memories a request, want %v", shown, c.shown)
			}
			for i, n := range rooms {
				// ids and numbers in the texts differ by a few letters
				if n < c.rooms[i]*98/100 || n > most || n > max(c.rooms[i]*102/100, least) {
					t.Errorf("rooms %v, want %v", rooms, c.rooms)
				}
			}
		})
	}
}

// tidyCut runs a tidy, the user's or the nightly one, whose requests are
// answered or cut by cut(i), i the request's number, and gives how many
// went.
func tidyCut(byHand bool, model string, cut func(i int) bool) (int, error) {
	n := 0
	_, err := dream(context.Background(), model, func(context.Context, string, string, string, string) (string, error) {
		n++
		if cut(n) {
			return "", Cut{Err: errors.New("cut at its length")}
		}
		return `{"merge":[],"stale":[]}`, nil
	}, byHand)
	return n, err
}

func all(int) bool  { return true }
func none(int) bool { return false }

// A request the model spends its whole limit on is left for the next
// night, the rest go on, and what they answered stands (gzoldou lost 19
// answered requests to a cut 20th, #10705).
func TestDreamCutLeavesTheRest(t *testing.T) {
	sb := newSandbox(t)
	defer func(n int) { perAsk = n }(perAsk)
	perAsk = 20
	crowd(t, 80, "")
	n, err := tidyCut(false, "a/m", func(i int) bool { return i == 2 })
	st, _ := Load()
	if err != nil || n != 4 || len(st.Tidied) != 3 || !st.Dreamt.Equal(sb.at) || st.DreamError != "" || st.DreamSpent || st.DreamCut != nil {
		t.Fatalf("%d requests, %v, %+v", n, err, st)
	}
	if n, err = tidyCut(false, "a/m", none); err != nil || n != 1 {
		t.Fatalf("the next night showed %d requests, %v", n, err)
	}
}

// A model that fills any limit is asked twice a night, however many
// requests wait; what one between two cuts answered still stands.
func TestDreamSecondCutEndsTheNight(t *testing.T) {
	for _, c := range []struct {
		name          string
		cut           func(i int) bool
		asked, tidied int
	}{
		{"every one cut", all, 2, 0},
		{"one answered between", func(i int) bool { return i != 2 }, 3, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			newSandbox(t)
			defer func(n int) { perAsk = n }(perAsk)
			perAsk = 20
			crowd(t, 80, "") // four requests
			n, err := tidyCut(false, "a/m", c.cut)
			st, _ := Load()
			if n != c.asked || len(st.Tidied) != c.tidied || (err == nil) != (c.tidied > 0) {
				t.Fatalf("%d requests, want %d, %v, %d shown, want %d", n, c.asked, err, len(st.Tidied), c.tidied)
			}
		})
	}
}

// nights is a sandbox where the nightly tidy is on, two requests' worth
// of memories wait for it, and the hourly tick asks a/auto.
type nights struct {
	*sandbox
	t *testing.T
	// the model a tick finds; empty a magpie with none
	auto string
}

func newNights(t *testing.T) *nights {
	t.Helper()
	sb := newSandbox(t)
	sb.at = time.Date(2026, 11, 10, 4, 0, 0, 0, time.Local)
	old := perAsk
	perAsk = 40
	t.Cleanup(func() { perAsk = old })
	crowd(t, 80, "")
	if _, err := change(func(s *State) { s.Dream, s.DreamSince = true, sb.at.Add(-48*time.Hour) }); err != nil {
		t.Fatal(err)
	}
	return &nights{sb, t, "a/auto"}
}

// wait ticks every hour for up to days, tidying when it is due with every
// request ended by say, and gives how many nights it took to be due: -1
// never. Each tick reads the state from its file, as a magpie just
// started does.
func (n *nights) wait(days int, say func(i int) bool) int {
	n.t.Helper()
	from := n.at
	for h := 1; h <= 24*days; h++ {
		n.at = from.Add(time.Duration(h) * time.Hour)
		st, err := Load()
		if err != nil {
			n.t.Fatal(err)
		}
		if dreamDue(st, func() string { return n.auto }, n.at) {
			if asked, _ := tidyCut(false, n.auto, say); asked == 0 {
				n.t.Fatal("due, and nothing was asked")
			}
			// back at four in the morning of the night it ran
			n.at = time.Date(n.at.Year(), n.at.Month(), n.at.Day(), 4, 0, 0, 0, time.Local)
			return int(n.at.Sub(from).Round(24*time.Hour) / (24 * time.Hour))
		}
	}
	return -1
}

// cut is the tidy done now and cut.
func (n *nights) cut(byHand bool) {
	n.t.Helper()
	asked, err := tidyCut(byHand, n.auto, all)
	st, _ := Load()
	if err == nil || asked != mostCut || !st.DreamSpent || st.DreamCut == nil || !st.Dreamt.IsZero() || len(st.Tidied) != 0 {
		n.t.Fatalf("%d requests, %v, %+v", asked, err, st)
	}
}

// A second cut ends a night's asking, so a model that fills any limit
// costs two of them, and a tidy that got nothing else is left longer each
// time: a night, two, four, then a week. Before, it was asked again every
// hour.
func TestDreamCutIsLeftLongerEachTime(t *testing.T) {
	n := newNights(t)
	n.cut(false)
	for i, want := range []int{1, 2, 4, 7, 7, 7} {
		if got := n.wait(9, all); got != want {
			t.Fatalf("after cut %d it waited %d nights, want %d", i+1, got, want)
		}
	}
	// answered at last, it is nightly again
	if got := n.wait(9, none); got != 7 {
		t.Fatalf("waited %d nights", got)
	}
	st, _ := Load()
	if st.DreamCut != nil || st.DreamSpent || st.DreamError != "" || Dreams(st, n.at.Add(time.Hour)) || !Dreams(st, n.at.Add(24*time.Hour)) {
		t.Fatalf("after one went through: %+v", st)
	}
}

// What the last ones were cut at being gone, the wait starts again from a
// night: another model, another level, other memories, or the user's own
// Tidy now. The same model put in again, or a few memories more, are not
// another tidy, and nothing makes it due twice in a night.
func TestDreamCutStartsAgain(t *testing.T) {
	more := func(t *testing.T, from, n int) {
		t.Helper()
		var ms []*memory.Memory
		for i := range n {
			m := lone(fmt.Sprintf("m_n%d", from+i), fmt.Sprintf("Fact zq%dy holds", from+i))
			m.Sources = []memory.Source{{Agent: "codex", Session: fmt.Sprintf("n%d", i/20)}}
			ms = append(ms, m)
		}
		if got, err := memory.Import(ms, nil); got != n || err != nil {
			t.Fatal(got, err)
		}
	}
	for _, c := range []struct {
		name   string
		change func(t *testing.T, n *nights)
		first  int // nights until the next, cut again, and until the one after
		second int
	}{
		{"nothing", func(*testing.T, *nights) {}, 7, 7},
		{"the same model picked again", func(t *testing.T, n *nights) {
			if _, err := Set(false, "a/picked"); err != nil {
				t.Fatal(err)
			}
		}, 7, 7},
		{"another model", func(t *testing.T, n *nights) {
			if _, err := Set(false, "a/other"); err != nil {
				t.Fatal(err)
			}
		}, 1, 1},
		{"another level", func(t *testing.T, n *nights) {
			if _, err := SetEffort("low"); err != nil {
				t.Fatal(err)
			}
		}, 1, 1},
		{"a few memories more", func(t *testing.T, n *nights) { more(t, 0, 5) }, 7, 7},
		{"most memories others", func(t *testing.T, n *nights) {
			all, _, err := memory.All()
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range all {
				if err := memory.Remove(m.ID); err != nil {
					t.Fatal(err)
				}
			}
			more(t, 100, 80)
		}, 1, 1},
		{"Tidy now", func(t *testing.T, n *nights) { n.cut(true) }, 1, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			n := newNights(t)
			if _, err := Set(false, "a/picked"); err != nil {
				t.Fatal(err)
			}
			n.cut(false)
			for range 3 {
				n.wait(9, all)
			}
			c.change(t, n)
			if st, _ := Load(); dreamDue(st, func() string { return n.auto }, n.at.Add(time.Hour)) {
				t.Fatal("due again an hour later")
			}
			if got := n.wait(9, all); got != c.first {
				t.Fatalf("waited %d nights, want %d", got, c.first)
			}
			if got := n.wait(9, all); got != c.second {
				t.Fatalf("then waited %d nights, want %d", got, c.second)
			}
		})
	}
	// with no model picked, the one a tick finds is what may be another;
	// none at all is not
	n := newNights(t)
	n.cut(false)
	for range 3 {
		n.wait(9, all)
	}
	n.auto = ""
	if got := n.wait(2, all); got != -1 {
		t.Fatalf("no model: due after %d nights", got)
	}
	n.auto = "a/new"
	if got := n.wait(9, all); got != 0 {
		t.Fatalf("another model of the tick's own waited %d nights more", got)
	}
}

// A tidy that failed for another reason is tried on the next tick, as it
// was, and doesn't make the wait after a cut one longer. One that failed
// so after a request was cut cost a reply limit: the next night, and the
// count stays.
func TestDreamFailureDoesNotLengthenTheWait(t *testing.T) {
	n := newNights(t)
	fail := func(after int) {
		t.Helper()
		i := 0
		if _, err := dream(context.Background(), n.auto, func(context.Context, string, string, string, string) (string, error) {
			if i++; i <= after {
				return "", Cut{Err: errors.New("cut at its length")}
			}
			return "", errors.New("429: slow down")
		}, false); err == nil {
			t.Fatal("a 429 went through")
		}
		if st, _ := Load(); st.DreamSpent || !strings.Contains(st.DreamError, "429") {
			t.Fatalf("a 429 is told as %+v", st)
		}
	}
	due := func() bool {
		st, _ := Load()
		return dreamDue(st, func() string { return n.auto }, n.at.Add(time.Hour))
	}
	fail(0)
	if !due() {
		t.Fatal("a 429 waits for the night")
	}
	n.cut(false)
	n.wait(9, all) // cut twice in a row
	n.at = n.at.AddDate(0, 0, 2)
	for range 5 {
		fail(0)
		if !due() {
			t.Fatal("a 429 after cut ones waits for the night")
		}
	}
	if st, _ := Load(); st.DreamCut.Row != 2 {
		t.Fatalf("429s made the row %d", st.DreamCut.Row)
	}
	fail(1)
	if st, _ := Load(); due() || st.DreamCut.Row != 2 {
		t.Fatalf("cut, then a 429: due %v, %+v", due(), st.DreamCut)
	}
	n.cut(false)
	if st, _ := Load(); st.DreamCut.Row != 3 {
		t.Fatalf("a third cut made the row %d", st.DreamCut.Row)
	}
	// the user's own Tidy now starts it again even when it fails so
	if _, err := Dream(context.Background(), n.auto, func(context.Context, string, string, string, string) (string, error) {
		return "", errors.New("429: slow down")
	}); err == nil {
		t.Fatal("a 429 went through")
	}
	if got := n.wait(9, all); got != 1 {
		t.Fatalf("after a Tidy now it waited %d nights", got)
	}
}

// The requests of one reading, and of one tidy, share whether a picked level
// was lowered; the next reading or tidy begins at the picked level again
// (#11807).
func TestRoundIsOneReadingOrTidy(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	for i := range 3 {
		sb.session(fmt.Sprint("s", i), time.Hour+time.Duration(i)*time.Minute, fmt.Sprint("n", i), "more")
	}
	var seen []bool
	lowers := func(complete Complete) Complete {
		return func(ctx context.Context, model, effort, system, user string) (string, error) {
			seen = append(seen, Lowered(ctx))
			Lower(ctx)
			return complete(ctx, model, effort, system, user)
		}
	}
	if res, err := ReadAll(context.Background(), "a/m", lowers(sb.complete)); err != nil || res.Read != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	if len(seen) != 3 || seen[0] || !seen[1] || !seen[2] {
		t.Errorf("a reading's requests began lowered: %v", seen)
	}
	defer func(n int) { perAsk = n }(perAsk)
	perAsk = 20
	crowd(t, 60, "")
	for _, name := range []string{"a tidy", "the next tidy"} {
		seen = nil
		if _, err := Dream(context.Background(), "a/m", lowers(func(context.Context, string, string, string, string) (string, error) {
			return `{"merge":[],"drop":[]}`, nil
		})); err != nil {
			t.Fatal(name, err)
		}
		if name == "a tidy" && len(seen) < 2 {
			t.Fatalf("%s asked %d times", name, len(seen))
		}
		for i, low := range seen {
			if low != (i > 0) {
				t.Errorf("%s's requests began lowered: %v", name, seen)
				break
			}
		}
	}
	// outside a round nothing is remembered
	Lower(context.Background())
	if Lowered(context.Background()) {
		t.Error("lowered outside a round")
	}
}
