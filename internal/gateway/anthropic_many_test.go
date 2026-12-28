package gateway

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// A reply of many blocks is decoded in time in line with their number, and
// a signature sent in many pieces is joined once.
func TestManyBlocksAreDecodedOnce(t *testing.T) {
	n, most := 40_000, 5*time.Second
	if raceOn {
		n = 4_000 // each event costs more than ten times as much there
	}
	t.Run("blocks", func(t *testing.T) {
		d := &anthropicDecoder{server: map[int]bool{}, whole: map[int]bool{}}
		start, calls := time.Now(), 0
		for i := range n {
			for _, data := range []string{
				fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":"c%d","name":"read","input":{}}}`, i, i),
				fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":"{}"}}`, i),
				fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i),
			} {
				if err := d.decode(data, func(ev Event) {
					if ev.Kind == KToolStart {
						calls++
					}
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
		if took := time.Since(start); took > most {
			t.Errorf("%d blocks took %v", n, took)
		}
		if calls != n {
			t.Errorf("%d calls, want %d", calls, n)
		}
	})
	t.Run("a signature", func(t *testing.T) {
		piece := strings.Repeat("s", 40)
		var c collector
		made := madeBy(func() {
			c.add(Event{Kind: KThink, Text: "so"})
			for range n {
				c.add(Event{Kind: KSig, Text: piece})
			}
		})
		if made > 64<<20 {
			t.Errorf("%d MB allocated for a signature of %d bytes", made>>20, n*len(piece))
		}
		if r := c.finish(); len(r.Parts) != 1 || r.Parts[0].Signature != strings.Repeat(piece, n) {
			t.Error("the signature isn't what was sent")
		}
	})
}
