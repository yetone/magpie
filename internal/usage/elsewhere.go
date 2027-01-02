package usage

import (
	"net"
	"net/netip"
	"slices"
	"time"
)

// SessionRef names a session as the gateway's sessions are listed
// (GatewaySession): the agent its calls are counted under and its id.
type SessionRef struct{ Agent, ID string }

// beforeCall is how long before a recorded turn its call may be logged.
const beforeCall = time.Hour

// KeysFromElsewhere are, for each session of want with a call in the log
// since the time beside it, the gateway keys its calls from another
// computer were made with: none for one only this computer's agents had,
// "" for a call with no key. A session with no such call is not in the
// answer, and none is when the log can't be read whole: nobody knows
// where those came from.
//
// A call is another computer's as RemoteCallers has it, one turned away
// too: what it asked is recorded all the same. One kept before the
// address was (no ClientIP) counts when it carried a key, since an agent
// here needs none. This computer's own addresses are this computer's.
func KeysFromElsewhere(want map[SessionRef]time.Time) map[SessionRef][]string {
	if len(want) == 0 {
		return nil
	}
	snapshot := readLogSnapshot()
	if !snapshot.complete() {
		return nil
	}
	var since time.Time
	for _, t := range want {
		if t = t.Add(-beforeCall); since.IsZero() || t.Before(since) {
			since = t
		}
	}
	own := ownAddrs()
	out := map[SessionRef][]string{}
	snapshot.visit(since, func(r Record) {
		if r.Session == "" || r.IsReported() || r.IsProbe() {
			return
		}
		ref := SessionRef{ReportedAs(r.Agent), r.Session}
		if from, ok := want[ref]; !ok || r.Time.Before(from.Add(-beforeCall)) {
			return
		}
		keys := out[ref]
		if fromElsewhere(r, own) && !slices.Contains(keys, r.CallerKeyID) {
			keys = append(keys, r.CallerKeyID)
		}
		out[ref] = keys
	})
	return out
}

func fromElsewhere(r Record, own []netip.Addr) bool {
	if r.Via != "" || r.ClientFwd != "" {
		return true
	}
	if r.ClientIP == "" {
		return r.CallerKeyID != ""
	}
	a, err := netip.ParseAddr(r.ClientIP)
	if err != nil {
		return true
	}
	a = a.Unmap().WithZone("")
	return !a.IsLoopback() && !a.IsUnspecified() && !slices.Contains(own, a)
}

// ownAddrs are this computer's addresses now; swapped in tests.
var ownAddrs = func() []netip.Addr {
	var out []netip.Addr
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok {
				out = append(out, ip.Unmap())
			}
		}
	}
	return out
}
