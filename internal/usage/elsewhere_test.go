package usage

import (
	"net/netip"
	"os"
	"reflect"
	"runtime"
	"testing"
	"time"
)

// Which gateway keys a session's calls from another computer carried, as
// the log tells it of turns that don't say themselves (#12244).
func TestKeysFromElsewhere(t *testing.T) {
	pageHome(t)
	was := ownAddrs
	ownAddrs = func() []netip.Addr {
		return []netip.Addr{netip.MustParseAddr("192.168.1.2"), netip.MustParseAddr("fe80::2")}
	}
	t.Cleanup(func() { ownAddrs = was })
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	want := map[SessionRef]time.Time{}
	expect := map[SessionRef][]string{}
	add := func(id string, keys []string, rows ...Record) {
		want[SessionRef{"workbuddy", id}] = at
		expect[SessionRef{"workbuddy", id}] = keys
		for _, r := range rows {
			r.Agent, r.Session = "workbuddy", id
			if r.Time.IsZero() {
				r.Time = at
			}
			if r.Status == 0 {
				r.Status, r.Provider, r.Model = 200, "p", "m"
			}
			Append(r)
		}
	}
	add("here", nil, Record{ClientIP: "127.0.0.1"}, Record{ClientIP: "::1", CallerKeyID: "k1"})
	add("here, no address kept", nil, Record{})
	add("here, by its own address", nil, Record{ClientIP: "192.168.1.2", CallerKeyID: "k1"}, Record{ClientIP: "::ffff:192.168.1.2"}, Record{ClientIP: "fe80::2%en0"})
	add("there", []string{"k1", "k2"}, Record{ClientIP: "192.168.1.9", CallerKeyID: "k1"}, Record{ClientIP: "192.168.1.9", CallerKeyID: "k2"}, Record{ClientIP: "192.168.1.10", CallerKeyID: "k1"})
	add("both", []string{"k1"}, Record{ClientIP: "127.0.0.1"}, Record{ClientIP: "192.168.1.9", CallerKeyID: "k1"})
	add("another magpie", []string{"k3"}, Record{ClientIP: "127.0.0.1", Via: "laptop", CallerKeyID: "k3"})
	add("a proxy", []string{""}, Record{ClientIP: "127.0.0.1", ClientFwd: "203.0.113.9"})
	add("a key, no address kept", []string{"k4"}, Record{CallerKeyID: "k4"})
	add("turned away", []string{"k5"}, Record{ClientIP: "192.168.1.9", CallerKeyID: "k5", Status: 429, Rejected: true})
	add("long before", nil, Record{ClientIP: "192.168.1.9", CallerKeyID: "k1", Time: at.Add(-48 * time.Hour)}, Record{ClientIP: "127.0.0.1"})
	// not in the log: where it came from is unknown, never "here"
	want[SessionRef{"workbuddy", "gone"}] = at
	// another agent's session of the same id is another session
	Append(Record{Time: at, Agent: "pi", Session: "here", Provider: "p", Model: "m", Status: 200, ClientIP: "192.168.1.9", CallerKeyID: "k9"})
	if got := KeysFromElsewhere(want); !reflect.DeepEqual(got, expect) {
		for k, v := range expect {
			if g, ok := got[k]; !ok || !reflect.DeepEqual(g, v) {
				t.Errorf("%s: %q %v, want %q", k.ID, g, ok, v)
			}
		}
		t.Fatalf("%d answers, want %d: %v", len(got), len(expect), got)
	}
	if got := KeysFromElsewhere(nil); len(got) != 0 {
		t.Fatalf("nothing asked: %v", got)
	}
}

// A log that can't be read says nothing of any session.
func TestKeysFromElsewhereUnreadLog(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("a file mode doesn't stop the read here")
	}
	pageHome(t)
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	Append(Record{Time: at, Agent: "pi", Session: "s", Provider: "p", Model: "m", Status: 200, ClientIP: "127.0.0.1"})
	if err := os.Chmod(Path(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(Path(), 0o600) })
	if got := KeysFromElsewhere(map[SessionRef]time.Time{{"pi", "s"}: at}); len(got) != 0 {
		t.Fatalf("an unread log answered %v", got)
	}
}
