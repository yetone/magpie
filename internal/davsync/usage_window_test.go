package davsync

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// maoye_eth on X: the Usage page's All went down day by day. A computer
// keeps SharedDays of its days on the server and takes away the one past
// them, and the others let go of every day the server no longer had, so
// another computer's calls counted 90 days at most and All lost their
// oldest day each day. A day past the window stays where it was brought
// in; one the server lost inside the window still goes.
func TestOtherComputersDaysPastTheWindowStay(t *testing.T) {
	old := usageEvery
	usageEvery = 0
	t.Cleanup(func() { usageEvery = old })
	fake := &usageDAV{fakeDAV: &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true, Agents: true, Usage: true}
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local)
	oldClock := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = oldClock })
	sync := func(t *testing.T) {
		t.Helper()
		if err := Now(ctx); err != nil {
			t.Fatal(err)
		}
		if v := Status(); v.UsageError != "" || !v.Usage {
			t.Fatalf("usage not shared: %+v", v)
		}
	}
	others := func(t *testing.T) (int, int) {
		t.Helper()
		p := usage.QueryPage(usage.All, usage.Filter{Computer: usage.OtherComputers}, 0, 100)
		return p.Total, p.Sum.Input
	}

	// a: a call 80 days ago, one 10 days ago and one today
	a, b := newComputer(t), newComputer(t)
	a.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	usage.Append(call(now.AddDate(0, 0, -80), "deepseek-chat", 100))
	usage.Append(call(now.AddDate(0, 0, -10), "deepseek-chat", 20))
	usage.Append(call(now.Add(-time.Minute), "deepseek-chat", 3))
	sync(t)
	aID, _ := usage.Computer()
	b.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	sync(t)
	if n, in := others(t); n != 3 || in != 123 {
		t.Fatalf("b, a's calls: %d rows, %d in", n, in)
	}

	// 20 days on, a takes its 100-day-old day away from the server
	now = now.AddDate(0, 0, 20)
	a.use(t)
	sync(t)
	for _, f := range fake.usageFiles() {
		if strings.HasPrefix(f, aID+"-"+now.AddDate(0, 0, -100).Format(time.DateOnly)) {
			t.Fatalf("a's day past the window still on the server: %v", fake.usageFiles())
		}
	}
	b.use(t)
	sync(t)
	sync(t)
	if n, in := others(t); n != 3 || in != 123 {
		t.Fatalf("b, after a's oldest day left the server: %d rows, %d in; want 3, 123", n, in)
	}

	// a day inside the window the server lost goes here too
	lost := "/dav/magpie/usage/" + aID + "-" + now.AddDate(0, 0, -30).Format(time.DateOnly) + usageExt
	fake.mu.Lock()
	_, ok := fake.files[lost]
	delete(fake.files, lost)
	fake.mu.Unlock()
	if !ok {
		t.Fatalf("no %s on the server: %v", lost, fake.usageFiles())
	}
	sync(t)
	if n, in := others(t); n != 2 || in != 103 {
		t.Fatalf("b, after the server lost a day in the window: %d rows, %d in; want 2, 103", n, in)
	}
}
