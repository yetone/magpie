package gateway

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"
)

// affinity.json is written a conversation at a time: it reads back as
// the latest sticksKept conversations answered within stickKeep, each as
// it was, keys a JSON string must escape included, and the gateway reads
// it back after a restart. A write of as many as it keeps no longer
// copies each and marshals a map of them (about 9 MB a write).
func TestSticksWrittenAConversationAtATime(t *testing.T) {
	fresh(t)
	sticks.Lock()
	sticks.m = map[string]stick{}
	now := time.Now().Round(0)
	want := map[string]savedStick{}
	for i := range sticksKept + 300 {
		k := fmt.Sprintf("claude|%064x", i)
		switch i {
		case 1:
			k = "codex|\"quoted\" <b>&</b> \\ é 中文  \n"
		case 2:
			k = "" // an empty key
		}
		st := stick{rest: fmt.Sprint("rest-", i%40), who: fmt.Sprintf("p%d/a%d", i%7, i%13), model: "m", turn: i % 50,
			at: now.Add(-time.Duration(i) * time.Minute), cacheRead: i, cacheWrite: i % 3, stoodIn: i%5 == 0, probed: i%3 == 0}
		if i%2 == 0 {
			st.effort = "high"
			st.hour = hourCache{tokens: i * 3, at: now.Add(-time.Duration(i) * time.Second)}
		}
		sticks.m[k] = st
		if i < sticksKept {
			want[k] = savedStick{st.rest, st.who, st.model, st.effort, st.turn, st.at, st.cacheRead, st.cacheWrite, st.hour.tokens, st.hour.at, st.stoodIn, st.pin, st.probed, st.turnFor, st.summed, st.moved}
		}
	}
	// past stickKeep: not written
	sticks.m["old"] = stick{who: "x", at: now.Add(-stickKeep - time.Hour)}
	sticks.Unlock()

	saveSticks()
	b, err := os.ReadFile(sticksPath())
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]savedStick
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("%d conversations written, want %d", len(got), len(want))
	}
	for k, w := range want {
		g, ok := got[k]
		if !ok || g.Rest != w.Rest || g.Who != w.Who || g.Model != w.Model || g.Effort != w.Effort || g.Turn != w.Turn ||
			!g.At.Equal(w.At) || g.CacheRead != w.CacheRead || g.CacheWrite != w.CacheWrite || g.CacheHour != w.CacheHour ||
			!g.CacheHourAt.Equal(w.CacheHourAt) || g.StoodIn != w.StoodIn {
			t.Fatalf("%q written as %+v, want %+v", k, g, w)
		}
	}
	// as json.Marshal of the map wrote it, field for field
	one, _ := json.Marshal(want[fmt.Sprintf("claude|%064x", 4)])
	var raw map[string]json.RawMessage
	json.Unmarshal(b, &raw)
	if string(raw[fmt.Sprintf("claude|%064x", 4)]) != string(one) {
		t.Fatalf("a conversation written as %s, json.Marshal gives %s", raw[fmt.Sprintf("claude|%064x", 4)], one)
	}

	// read back after a restart, through the gateway's own reader
	sticks.Lock()
	sticks.m = map[string]stick{}
	sticks.from, sticks.mod = "", time.Time{}
	st, ok := stickOf("codex|\"quoted\" <b>&</b> \\ é 中文  \n")
	sticks.Unlock()
	if !ok || st.who != want["codex|\"quoted\" <b>&</b> \\ é 中文  \n"].Who {
		t.Fatalf("an escaped key not read back: %+v %v", st, ok)
	}

	// the write's budget is checked off -race: there sync.Pool drops what
	// json.Encoder's encode states keep, and each conversation allocates
	// afresh (2.6 MB on every round, alone too; TestMarshalBodyAllocatesTwoBodies
	// skips for the same reason)
	if raceOn {
		return
	}
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	saveSticks()
	runtime.ReadMemStats(&m1)
	if n := m1.TotalAlloc - m0.TotalAlloc; n > 2<<20 {
		t.Fatalf("a write of %d conversations allocated %d bytes", len(want), n)
	}
}
