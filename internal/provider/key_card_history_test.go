package provider

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
)

// leon38998 on Discord: a ClinePass card added with a key showed its 5
// hours, Weekly and Month bars but no Left over time, where a ChatGPT
// account's card has one: quota history kept a key card's windows only
// when they were a quota group's. Every key card's windows are kept, as an
// account's are: ClinePass's limits and a sub2api key's too.
func TestKeyCardWindowsKeptInHistory(t *testing.T) {
	keyLimitsHome(t)
	clinePassServer(t, &atomic.Bool{})
	cline := clinePassKey
	if err := Save(cline); err != nil {
		t.Fatal(err)
	}
	b := sub2apiUsage(t, true)
	srv, _ := sub2apiServer(t, func() ([]byte, int) { return b, 200 })
	sub := sub2apiKey(t, srv)
	if err := Save(sub); err != nil {
		t.Fatal(err)
	}
	for _, q := range KeyBalances(context.Background()) {
		if (q.Provider == cline.ID || q.Provider == sub.ID) && (q.Error != "" || len(q.Windows) == 0) {
			t.Fatalf("card = %+v", q)
		}
	}
	var h map[string]map[string][]QuotaPoint
	if b := QuotaHistoryData(); len(b) > 0 && json.Unmarshal(b, &h) != nil {
		t.Fatalf("history: %q", b)
	}
	left := func(id, name string) float64 {
		t.Helper()
		pts := h[quotaHistKey(id, "")][name]
		if len(pts) != 1 {
			t.Fatalf("%s's %s in quota history: %+v (history %+v)", id, name, pts, h)
		}
		return pts[0].Left
	}
	for name, want := range map[string]float64{"5 hours": 80, "Weekly": 38, "Month": 70} {
		if got := left(cline.ID, name); got != want {
			t.Errorf("ClinePass %s left %v, want %v", name, got, want)
		}
	}
	for _, name := range []string{"1 day", "7 days"} {
		if got := left(sub.ID, name); got <= 99 || got > 100 {
			t.Errorf("sub2api key's %s left %v, want nearly 100", name, got)
		}
	}
}
