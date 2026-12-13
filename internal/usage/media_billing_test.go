package usage

import (
	"math"
	"testing"
	"time"
)

// tmr11235 on X: transcriptions and images were counted at no cost. A
// media call the gateway costed by what it made costs that though it
// counted no tokens; one it couldn't cost, answered, is unpriced rather
// than $0; one refused, or a chat that counted nothing, is neither. Every
// sum Usage, the heatmap and Sessions show agrees.
func TestMediaCallsPricedOrUnpriced(t *testing.T) {
	reportedHome(t)
	at := time.Now().Add(-time.Hour)
	own := 0.04
	Append(Record{Time: at, Agent: "claude", Provider: "studio", Model: "grok-imagine-image", Operation: "generate_content", Status: 200, Session: "s1", OwnCost: &own})
	Append(Record{Time: at.Add(time.Second), Agent: "claude", Provider: "studio", Model: "painter-x", Operation: "generate_content", Status: 200, Session: "s1"})
	Append(Record{Time: at.Add(2 * time.Second), Agent: "claude", Provider: "studio", Model: "whisper-x", Operation: "transcriptions", Status: 200, Session: "s1"})
	// refused by the vendor, and a chat that counted nothing: neither
	Append(Record{Time: at.Add(3 * time.Second), Agent: "claude", Provider: "studio", Model: "painter-x", Operation: "generate_content", Status: 400, Session: "s1"})
	Append(Record{Time: at.Add(4 * time.Second), Agent: "claude", Provider: "studio", Model: "chatty", Status: 200, Session: "s1"})

	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	page := QueryPage(All, Filter{}, 0, 50)
	if !near(page.Sum.Cost, 0.04) || page.Sum.Unpriced != 2 {
		t.Errorf("requests page: $%v, %d unpriced; want $0.04, 2", page.Sum.Cost, page.Sum.Unpriced)
	}
	for _, r := range page.Rows {
		if r.Model == "grok-imagine-image" && (!r.Priced || !near(r.Cost, 0.04)) {
			t.Errorf("the image's row: priced %v at %v", r.Priced, r.Cost)
		}
	}
	if _, sum, _ := Ledger(All, Filter{}); !near(sum.Cost, 0.04) || sum.Unpriced != 2 {
		t.Errorf("ledger: $%v, %d unpriced", sum.Cost, sum.Unpriced)
	}
	if s := Summarize(All); !near(s.Cost, 0.04) || s.Unpriced != 2 {
		t.Errorf("summary: $%v, %d unpriced", s.Cost, s.Unpriced)
	}
	cost, unpriced := 0.0, 0
	for _, d := range HeatmapOf(Filter{}).Days {
		cost, unpriced = cost+d.Cost, unpriced+d.Unpriced
	}
	if !near(cost, 0.04) || unpriced != 2 {
		t.Errorf("heatmap: $%v, %d unpriced", cost, unpriced)
	}
	ss := GatewaySessions(time.Time{}, nil)
	if len(ss) != 1 || !near(ss[0].Cost, 0.04) || ss[0].Unpriced != 2 {
		t.Errorf("gateway sessions: %+v", ss)
	}
}
