package usage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// TestEveryGatewaySessionIsRead: the management page's rows are
// GatewaySessions' of all time, read and not copied, and Find names each by
// its agent and id, a long id included.
func TestEveryGatewaySessionIsRead(t *testing.T) {
	pageHome(t)
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if r := EveryGatewaySession(); r.Len() != 0 || r.Find("codex", "a") != -1 {
		t.Fatalf("%d sessions of no calls", r.Len())
	}
	f, err := os.Create(Path())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Hour).Truncate(time.Second)
	enc := json.NewEncoder(f)
	long := strings.Repeat("long", 60)
	for i := range 40 {
		enc.Encode(Record{Time: now.Add(-time.Duration(i) * time.Minute), Agent: []string{"opencode", "pi"}[i%2], Provider: "p", Model: fmt.Sprint("m", i%3), Session: fmt.Sprint("g", i/2), Input: 10, Status: 200})
	}
	enc.Encode(Record{Time: now, Agent: "pi", Provider: "p", Model: "m", Session: long, Input: 10, Status: 200})
	f.Close()

	want := GatewaySessions(time.Time{}, nil)
	r := EveryGatewaySession()
	if len(want) != 41 || r.Len() != len(want) {
		t.Fatalf("%d sessions, GatewaySessions has %d, want 41", r.Len(), len(want))
	}
	at := map[string]int{}
	for i := range r.Len() {
		at[r.At(i).Agent+"|"+r.At(i).ID] = i
	}
	for _, g := range want {
		i := r.Find(g.Agent, g.ID)
		if i < 0 || i != at[g.Agent+"|"+g.ID] || !reflect.DeepEqual(*r.At(i), g) {
			t.Fatalf("%s %s is at %d", g.Agent, g.ID, i)
		}
	}
	for _, k := range [][2]string{{"codex", "g1"}, {"pi", "g"}, {"pi", ""}, {"", "g1"}} {
		if i := r.Find(k[0], k[1]); i != -1 {
			t.Fatalf("%q is found at %d", k, i)
		}
	}
	if raceOn {
		return
	}
	// looking at them costs nothing more than the ask
	ask := testenv.AllocsPerRun(20, func() { EveryGatewaySession() })
	look := testenv.AllocsPerRun(20, func() {
		r := EveryGatewaySession()
		for i := range r.Len() {
			r.Find(r.At(i).Agent, "g1")
		}
	})
	if look > ask+2 {
		t.Fatalf("%.0f objects to ask, %.0f to look at the 41 sessions too", ask, look)
	}
}
