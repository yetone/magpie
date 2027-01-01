package usage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/testenv"
)

// TestGatewayBesideIsWhatNoNativeHolds: the gateway's sessions a list shows
// are found by looking its natives' keys up in the projection, not by a
// set of every key: the same sessions, in the same order, whichever id a
// native goes by there (its own, a copy's, a subagent's, its app's), with
// one deleted from the list left out, and no more than asked for.
func TestGatewayBesideIsWhatNoNativeHolds(t *testing.T) {
	pageHome(t)
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(Path())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Hour).Truncate(time.Second)
	enc := json.NewEncoder(f)
	put := func(agent, id string, i int) {
		enc.Encode(Record{Time: now.Add(-time.Duration(i/2) * time.Minute), Agent: agent, Provider: "p", Model: fmt.Sprint("m", i%3), Session: id, Input: 10, Status: 200})
	}
	for i := range 150 { // more than two words of bits
		put("opencode", fmt.Sprint("g", i), i)
	}
	for i, k := range [][2]string{{"claude", "own"}, {"claude", "copy"}, {"claude", "sub"}, {"orca", "own"}, {"pi", "raft-1"}, {"zcode", "bare"}, {"zcode", "sess_bare"}, {"claude", "nobody's"}} {
		put(k[0], k[1], i)
	}
	f.Close()
	if _, err := sessions.DeleteGateway("opencode", "g3", "", now); err != nil {
		t.Fatal(err)
	}
	native := []sessions.Session{
		{Agent: "claude", ID: "own", App: "orca", Copies: []string{"copy"}, Subs: []string{"sub", "unseen"}},
		{Agent: "raft", ID: "raft-1"}, {Agent: "zcode", ID: "sess_bare"},
		{Agent: "opencode", ID: "g149"}, {Agent: "opencode", ID: "g64"}, {Agent: "opencode", ID: "never sent"},
	}
	keys := map[string]bool{}
	for _, s := range native {
		for _, k := range sessions.GatewayKeys(s) {
			keys[k] = true
		}
	}
	var want []sessions.ExternalSession
	hidden, title := sessions.GatewayHidden(), sessions.GatewayTitler()
	for _, g := range GatewaySessions(time.Time{}, keys) {
		if !hidden(g.Agent, g.ID, g.Last) && !g.SpentNothing() {
			e := g.External()
			e.Title = title(g.Agent, g.ID)
			want = append(want, e)
		}
	}
	if len(want) != 150-3+1 {
		t.Fatalf("%d sessions no native holds, want 148", len(want))
	}
	for _, n := range []int{0, 1, 7, len(want), sessions.All} {
		b := GatewayBeside(native, n)
		all, first := b.All(), want[:min(n, len(want))]
		if len(all) != len(first) || len(all) > 0 && !reflect.DeepEqual(all, first) {
			t.Fatalf("at most %d:\n got %+v\nwant %+v", n, all, first)
		}
		// one at a time, each in the room of the one before
		var room []sessions.ExternalModel
		for i := range b.Len() {
			agent, id := b.Who(i)
			e := b.External(i, room)
			room = e.Models
			if agent != first[i].Agent || id != first[i].ID || !b.Last(i).Equal(first[i].Last) || !b.Start(i).Equal(first[i].Start) || !reflect.DeepEqual(e, first[i]) {
				t.Fatalf("%d:\n got %+v\nwant %+v", i, e, first[i])
			}
		}
	}
	if b := GatewayBeside(nil, sessions.All); b.Len() != 150-1+8 {
		t.Fatalf("beside no list: %d sessions, want 157", b.Len())
	}

	// a poll asks for them each time: nothing for a session, a bit and an
	// index each
	if raceOn {
		return
	}
	many := make([]sessions.Session, 3000)
	for i := range many {
		many[i] = sessions.Session{Agent: "opencode", ID: fmt.Sprint("n", i), Subs: []string{"a", "b"}}
	}
	few := testenv.AllocsPerRun(20, func() { GatewayBeside(native, sessions.All) })
	if n := testenv.AllocsPerRun(20, func() { GatewayBeside(many, sessions.All) }); n > few+20 {
		t.Fatalf("beside 3,000 sessions: %v allocations, beside %d: %v", n, len(native), few)
	}
}

// TestSeenOfIsOfSessions: a row's look at what the gateway sent for its
// session is the list OfSession copies, and takes no memory.
func TestSeenOfIsOfSessions(t *testing.T) {
	pageHome(t)
	now := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(Path())
	if err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(f)
	for i, id := range []string{"a", "a", "copy", "old", "old"} {
		at := now
		if id == "old" {
			at = now.Add(-time.Duration(i) * 24 * time.Hour)
		}
		enc.Encode(Record{Time: at, Agent: "claude", Provider: fmt.Sprint("p", i), Model: "m", Session: id, Input: 10, Status: 200})
	}
	f.Close()
	rows := []sessions.Session{{Agent: "claude", ID: "a"}, {Agent: "claude", ID: "x", Copies: []string{"none", "copy"}}, {Agent: "claude", ID: "old"}, {Agent: "claude", ID: "none"}}
	for at, since := range []time.Time{{}, now.Add(-time.Minute), now.Add(-80 * time.Hour)} {
		x := Vias(since)
		for _, s := range rows {
			seen, own := x.SeenOf(&s), x.OfSession(s)
			if !reflect.DeepEqual(seen, own) {
				t.Fatalf("since %v, %s: seen %+v, of its own %+v", since, s.ID, seen, own)
			}
			// since the third, one of old's two calls is told
			if want := map[string][3]int{"a": {2, 2, 2}, "x": {1, 1, 1}, "old": {2, 0, 1}}[s.ID][at]; len(own) != want || want == 0 && own != nil {
				t.Fatalf("since %v, %s: %+v, want %d", since, s.ID, own, want)
			}
			if len(own) > 0 {
				own[0].Provider = "changed"
				if x.SeenOf(&s)[0].Provider == "changed" {
					t.Fatalf("%s: OfSession's list is the index's own", s.ID)
				}
			}
		}
	}
	x := Vias(time.Time{})
	if n := testenv.AllocsPerRun(100, func() {
		for i := range rows {
			x.SeenOf(&rows[i])
		}
	}); n > 0 && !raceOn {
		t.Fatalf("four rows' looks took %v allocations", n)
	}
}
