package gateway

import (
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/textkeep"
)

// The ring keeps what a conversation's requests say again once, whole or
// cut, and shows each request and reply as it went.
func TestRecentCallsKeepWhatRequestsRepeatOnce(t *testing.T) {
	for name, first := range map[string]int{"whole": 40, "past the cut": 160} {
		t.Run(name, func(t *testing.T) {
			rnd := rand.New(rand.NewPCG(1, 2))
			turn := func(n int) string { // zstd takes about half off
				b := make([]byte, n/2)
				for i := range b {
					b[i] = byte(rnd.Uint32())
				}
				return hex.EncodeToString(b)
			}
			// two conversations, by turns
			var talks [2]strings.Builder
			for i := range talks {
				fmt.Fprintf(&talks[i], `{"system":"talk %d","messages":[`, i)
				for range first {
					talks[i].WriteString(`"` + turn(3000) + `",`)
				}
			}
			s := &Server{}
			var sent, replies []string
			for i := range recentMost {
				talk := &talks[i%2]
				talk.WriteString(`"` + turn(1000) + `",`)
				b := talk.String() + `"end"]}`
				sent, replies = append(sent, b), append(replies, turn(200))
				in, cut := keepText([]byte(b))
				s.record(Call{Route: int64(i + 1), in: in, RequestTruncated: cut, ResponseBody: replies[i],
					wholeIn: []byte(b), wholeOut: []byte(replies[i])}) // an export's, never the ring's
			}
			kept := func(i int) string { return sent[i][:min(len(sent[i]), callBodyLimit)] }
			var size textkeep.Tally
			for _, c := range s.recent {
				if c.RequestBody != "" || c.ResponseBody != "" || c.wholeIn != nil || c.wholeOut != nil {
					t.Fatal("the ring keeps a body as it came")
				}
				size.Add(c.in)
			}
			// each conversation about once, and each request's last block
			if one := len(kept(recentMost - 1)); size.Size() > 2*one+recentMost*16<<10 {
				t.Errorf("%d requests of two conversations keep %d bytes, a request is %d", recentMost, size.Size(), one)
			}
			for i, c := range s.Recent() {
				i = recentMost - 1 - i
				if c.RequestBody != kept(i) || c.RequestTruncated != (len(sent[i]) > callBodyLimit) || c.ResponseBody != replies[i] {
					t.Fatalf("the ring's call %d isn't the call as it went", i)
				}
			}
			if c, ok := s.RouteCall(4); !ok || c.RequestBody != kept(3) || c.ResponseBody != replies[3] {
				t.Error("RouteCall: not the call as it went")
			}
			if c, ok := s.RecentCall(4); !ok || c.RequestBody != kept(3) || c.ResponseBody != replies[3] {
				t.Error("RecentCall: not the call as it went")
			}
			for _, c := range s.RecentRows() {
				if c.withBody().RequestBody != "" || c.withBody().ResponseBody != "" {
					t.Fatal("RecentRows: a row with its bodies")
				}
			}
		})
	}
}

// The Routing page's request is told by the newest call of its route.
func TestRouteCallIsTheNewest(t *testing.T) {
	s := &Server{}
	for _, reply := range []string{"the first reply", "the second reply"} {
		s.record(Call{Route: 7, ResponseBody: reply})
	}
	if c, ok := s.RouteCall(7); !ok || c.ResponseBody != "the second reply" {
		t.Errorf("the call of route 7 is %q, %v, want its newest", c.ResponseBody, ok)
	}
}
