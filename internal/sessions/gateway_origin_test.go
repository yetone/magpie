package sessions

import (
	"slices"
	"testing"
	"time"
)

// A conversation's origin is that of all its turns: the keys those from
// another computer came with, each once, and since when turns don't say
// (#12244). A word for it this magpie doesn't know is another computer.
func TestGatewayOriginOf(t *testing.T) {
	gatewayHome(t)
	if err := SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour)
	save := func(id string, turns ...GatewayTurn) {
		t.Helper()
		for i, turn := range turns {
			turn.Agent, turn.Session, turn.Status = "pi", id, 200
			turn.Time = at.Add(time.Duration(i) * time.Minute)
			turn.Input = []Part{{Role: "user", Kind: "text", Text: "hello"}}
			if err := SaveGatewayTurn(turn); err != nil {
				t.Fatal(err)
			}
		}
	}
	save("here", GatewayTurn{From: FromHere, Key: "k1"}, GatewayTurn{From: FromHere})
	save("there", GatewayTurn{From: FromElsewhere, Key: "k1"}, GatewayTurn{From: FromHere, Key: "k2"},
		GatewayTurn{From: FromElsewhere, Key: "k1"}, GatewayTurn{From: FromElsewhere, Key: "k3"})
	save("no-key", GatewayTurn{From: FromElsewhere})
	save("old", GatewayTurn{From: FromHere}, GatewayTurn{}, GatewayTurn{})
	save("new-word", GatewayTurn{From: "moon", Key: "k4"})
	for _, c := range []struct {
		id     string
		keys   []string
		unsaid time.Time
	}{
		{"here", nil, time.Time{}},
		{"there", []string{"k1", "k3"}, time.Time{}},
		{"no-key", []string{""}, time.Time{}},
		{"old", nil, at.Add(time.Minute)},
		{"new-word", []string{"k4"}, time.Time{}},
		{"never recorded", nil, time.Time{}},
	} {
		o, err := GatewayOriginOf("pi", c.id)
		slices.Sort(o.Keys)
		if err != nil || !slices.Equal(o.Keys, c.keys) || !o.Unsaid.Equal(c.unsaid) {
			t.Errorf("%s: %+v %v, want keys %q, unsaid since %v", c.id, o, err, c.keys, c.unsaid)
		}
	}
}
