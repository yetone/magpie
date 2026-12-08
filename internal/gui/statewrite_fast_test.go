package gui

import (
	"encoding/json"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/yetone/magpie/internal/agent"
)

// fastState is bigState with every tenth option a fast mode is switched
// for by its own agent, and every twentieth by another agent.
func fastState() stateJSON {
	s := bigState()
	for i := range s.Agents {
		opts := s.Agents[i].Fields[0].Options
		for k := range opts {
			switch {
			case k%10 == 0:
				opts[k].FastFor, opts[k].Fast = s.Agents[i].ID, k%20 == 0
			case k%20 == 5:
				opts[k].FastFor = "someone-else"
			}
		}
	}
	return s
}

// A FastFor naming the field's own agent is sent as fastSelf, any other
// as it is, and the agents given are left as they were.
func TestShareOptionsFastForSelf(t *testing.T) {
	s := fastState()
	before := fastState()
	got := shareOptions(s)
	if !reflect.DeepEqual(s, before) {
		t.Fatal("shareOptions changed the state it was given")
	}
	self, other := 0, 0
	for _, o := range got.Options {
		switch o.FastFor {
		case fastSelf:
			self++
		case "someone-else":
			other++
		case "":
		default:
			t.Fatalf("FastFor %q sent", o.FastFor)
		}
	}
	if self != 40*30 || other != 40*15 {
		t.Fatalf("%d options sent fastSelf, %d another agent's", self, other)
	}
	// each field's list, put back as the page does, is the field's own
	for i, a := range got.Agents {
		list := got.OptionLists[a.Fields[0].List-1]
		want := s.Agents[i].Fields[0].Options
		if len(list) != len(want) {
			t.Fatalf("agent %d: %d options, want %d", i, len(list), len(want))
		}
		for k, at := range list {
			o := *got.Options[at]
			if o.FastFor == fastSelf {
				o.FastFor = a.ID
			}
			if !reflect.DeepEqual(o, want[k]) {
				t.Fatalf("agent %d option %d: %+v, want %+v", i, k, o, want[k])
			}
		}
	}
	if b, err := json.Marshal(got); err != nil || strings.Count(string(b), `"fastFor":"*"`) != 40*30 {
		t.Fatalf("encoded: %v", err)
	}
}

// Sharing the lists copies only the options sent as fastSelf: a copy of
// each list that held one was 390 MB of a live magpie's first 15 minutes.
func TestShareOptionsCopiesNoList(t *testing.T) {
	s := fastState()
	shareOptions(s)
	n := 40 * 300
	least := ^uint64(0)
	for range 5 {
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		shareOptions(s)
		runtime.ReadMemStats(&m1)
		least = min(least, m1.TotalAlloc-m0.TotalAlloc)
	}
	// every list copied whole is n options
	if whole := uint64(n) * uint64(unsafe.Sizeof(agent.Option{})); least > whole/3 {
		t.Fatalf("sharing %d options allocated %d bytes; copying every list is %d", n, least, whole)
	}
}

func BenchmarkShareOptions(b *testing.B) {
	s := fastState()
	b.ReportAllocs()
	for b.Loop() {
		shareOptions(s)
	}
}
