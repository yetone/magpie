package usage

import (
	"fmt"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// A settled key names each chunk in the bytes it always has: the key is
// kept on disk, and another one counts every settled day again.
func TestChunkNamedAsWritten(t *testing.T) {
	for i, at := range []time.Time{{}, time.Unix(0, -5), time.Date(2026, 9, 28, 1, 2, 3, 4, time.UTC)} {
		c := &rowChunk{Computer: fmt.Sprint("mac", i), Count: i * 1234567, Latest: at}
		c.Source.Path = fmt.Sprintf("/s/%d\x00会话", i)
		want := fmt.Sprintf("\x01%d\x00%s\x00%d\x00%d\x00%s\x00", i, c.Computer, c.Count, c.Latest.UnixNano(), c.Source.Path)
		if got := string(appendChunkName([]byte("was")[:0], i, c)); got != want {
			t.Fatalf("named %q, want %q", got, want)
		}
	}
}

// Naming the settled days of a long history costs nothing a chunk whose
// digest is kept: every page and heatmap read does it for each of them.
func TestHeatSettledKeyAllocations(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates too")
	}
	pageHome(t)
	cut := time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC)
	const n = 400
	set := make([]*rowChunk, n)
	for i := range set {
		c := &rowChunk{serial: 1<<62 | uint64(i)}
		c.Source.Agent, c.Source.Key, c.Source.Path = "codex", "k", fmt.Sprintf("/s/%04d", n-i)
		c.add(Row{Record: Record{Time: cut.Add(-time.Hour), Agent: "codex", Model: "m", Input: i}}, "msg", int64(i), false)
		set[i] = c
	}
	key := func() {
		if _, ok := heatSettledKey(heatDiskRef{root: "r", meta: "m"}, cut, time.Time{}, Filter{}, nil, [3][]*rowChunk{set}, heatSum{}); !ok {
			t.Fatal("not named")
		}
	}
	key() // each digest is made and kept
	if per := testenv.AllocsPerRun(20, key) / n; per > 1 {
		t.Fatalf("%.2f allocations a chunk, want at most 1", per)
	}
}
