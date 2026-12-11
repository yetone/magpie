package gateway

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// #1421 (LoneFireBlossom): an agent that retries and fails over by itself
// reads a failure's status, which a held stream it was sent the 200 of
// can no longer give it. Settings' KeepHeldAfter is how long, in seconds,
// such a stream waits before its 200 and keepalives: unset is magpie's
// own (keepHeldAfter, 80ms here), so a wait for a slot past it ends as
// the stream's error; a value of the user's waits that long, and -1
// never, so the same wait ends as a status the agent can read.
func TestKeepHeldAfterIsTheUsers(t *testing.T) {
	for _, x := range []struct {
		name string
		set  *int
		kept bool
	}{
		{"unset", nil, true},
		{"30s", ptr(30), false},
		{"never", ptr(-1), false},
	} {
		t.Run(x.name, func(t *testing.T) {
			one := 1
			v := &streamVendor{block: make(chan struct{})}
			defer close(v.block)
			gw := queueGateway(t, v, func(p *provider.Provider) { p.MaxConcurrency, p.QueueWait = &one, 1 })
			st := settings.Load()
			st.KeepHeldAfter = x.set
			if err := settings.Save(st); err != nil {
				t.Fatal(err)
			}
			go askHeard(gw, queueAsks[2].path, queueAsks[2].body, nil)
			waitSeen(t, v, 1) // the first has the slot
			start := time.Now()
			code, body, _, err := askHeard(gw, queueAsks[2].path, queueAsks[2].body, nil)
			if err != nil {
				t.Fatal(err)
			}
			if x.kept && (code != 200 || !strings.Contains(body, ": keepalive") || !strings.Contains(body, "event: error")) {
				t.Fatalf("waited out = %d %q, want keepalives, then the stream's error", code, body)
			}
			if !x.kept && (code == 200 || strings.Contains(body, "keepalive") || !strings.Contains(body, "requests at once is its limit")) {
				t.Fatalf("waited out = %d %q after %v, want the limit as a status, no keepalive", code, body, time.Since(start))
			}
		})
	}
}
