package gateway

import (
	"reflect"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// infiniter on Discord: one of nine keys, its allowance spent, stopped
// for an hour. No request is sent with it until the hour is up; then it
// is a candidate again, with nothing done by hand.
func TestKeyTimedStopComesBack(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	now := time.Now()
	t.Cleanup(provider.OffClockForTest(func() time.Time { return now }))
	p := provider.Provider{ID: "nine-keys", Name: "Nine", Chat: "https://example.invalid/v1", Key: "first", Keys: []provider.KeyAccount{{Key: "spent"}, {Key: "third"}}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	candidates := func() []string {
		t.Helper()
		got, err := provider.Find(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		var keys []string
		for _, c := range perKey(*got, "model", provider.Chat) {
			keys = append(keys, c.p.Key)
		}
		return keys
	}
	until := now.Add(time.Hour)
	if err := provider.SetKeyOffFor(p.ID, provider.KeyID("spent"), until); err != nil {
		t.Fatal(err)
	}
	if got := candidates(); !reflect.DeepEqual(got, []string{"first", "third"}) {
		t.Fatalf("stopped: %v", got)
	}
	now = until.Add(-time.Minute)
	if got := candidates(); !reflect.DeepEqual(got, []string{"first", "third"}) {
		t.Fatalf("a minute before its time: %v", got)
	}
	now = until
	if got := candidates(); !reflect.DeepEqual(got, []string{"first", "spent", "third"}) {
		t.Fatalf("at its time: %v", got)
	}
}
