package provider

import (
	"fmt"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/filememo"
)

// Whether a group's member is a decision model is read from the provider
// as the request holds it, not from a copy of it (Find's, and Resolve's
// under IsDecider): the Routing page asks it of each group's members on
// every load, and each copied the provider's keys, headers and maps to
// read a few fields.
func TestDecidingMemberCopiesNoProvider(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	headers := map[string]string{}
	for i := range 200 {
		headers[fmt.Sprintf("X-Header-%d", i)] = "value"
	}
	if err := Save(Provider{ID: "box", Name: "Box", Key: "k", Chat: "http://127.0.0.1:9/v1", Headers: headers}); err != nil {
		t.Fatal(err)
	}
	if err := Save(Provider{ID: "judge", Name: "Judge", Key: "k", Decide: "http://127.0.0.1:9/decide"}); err != nil {
		t.Fatal(err)
	}
	defer Hold()()
	defer filememo.Hold()()
	if !(Group{Members: []string{"judge/a", "judge/b"}}).Decides() {
		t.Fatal("a group of a decision API's models doesn't decide")
	}
	if (Group{Members: []string{"judge/a", "box/m"}}).Decides() || decidingMember("box/m") || chattingMember("judge/a") {
		t.Fatal("a chat provider's model is taken for a decision model")
	}
	bytes := func(f func()) uint64 {
		least := uint64(0)
		for range 5 {
			var a, b runtime.MemStats
			runtime.ReadMemStats(&a)
			f()
			runtime.ReadMemStats(&b)
			if d := b.TotalAlloc - a.TotalAlloc; least == 0 || d < least {
				least = d
			}
		}
		return least
	}
	found := bytes(func() { Find("box") })
	asked := bytes(func() {
		for i := range 12 {
			decidingMember(fmt.Sprintf("box/m%d", i))
			chattingMember(fmt.Sprintf("box/m%d", i))
		}
	})
	t.Logf("Find copies %d B; 12 members asked %d B", found, asked)
	if asked >= found {
		t.Fatalf("asking 12 members allocates %d B, as much as a copy of the provider (%d B)", asked, found)
	}
	// Resolve's caller still gets a provider of its own to change
	r, model, ok := Resolve("box/m1")
	if !ok || r.ID != "box" || model != "m1" {
		t.Fatalf("Resolve(box/m1) = %s %s %v", r.ID, model, ok)
	}
	r.Headers["X-Header-1"] = "changed"
	if p := lookIn(sharedAll(), "box"); p.Headers["X-Header-1"] != "value" {
		t.Fatal("Resolve's caller wrote into the providers held")
	}
}
