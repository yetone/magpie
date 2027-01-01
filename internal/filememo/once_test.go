package filememo

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// A request asks over and over what one look at the disk says: it is
// looked at once in it, and again by the next request, after magpie's own
// write, one another process was seen to make, and a second; and every
// time while no request holds anything.
func TestOnceARequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var o Once[int]
		looks := 0
		get := func(key string) int { return o.Get(key, func() int { looks++; return looks }) }
		want := func(what string, key string, n int) {
			t.Helper()
			if got := get(key); got != n || looks != n {
				t.Fatalf("%s: answer %d after %d looks, want %d", what, got, looks, n)
			}
		}
		want("nothing held", "a", 1)
		want("nothing held, again", "a", 2)
		done := Hold()
		want("held", "a", 3)
		want("held, again", "a", 3)
		want("another folder", "b", 4)
		want("another folder, again", "b", 4)
		Forget()
		want("written", "b", 5)
		want("written, again", "b", 5)
		Look("/nowhere")
		want("seen written", "b", 6)
		Again()
		want("changed", "b", 7)
		done2 := Hold()
		want("the next request", "b", 8)
		want("the next request, again", "b", 8)
		done()
		want("one of the two done", "b", 8)
		time.Sleep(heldFor)
		want("a second on", "b", 9)
		done2()
		want("none held", "b", 10)
		want("none held, again", "b", 11)
	})
}

// A look begun before a write, or by a request before this one, that ends
// after the look made since doesn't take its place.
func TestOnceKeepsTheLaterLook(t *testing.T) {
	defer Hold()()
	var o Once[string]
	old := o.Get("k", func() string {
		Forget()
		if v := o.Get("k", func() string { return "new" }); v != "new" {
			t.Fatalf("looked in the middle: %q", v)
		}
		return "old"
	})
	if old != "old" {
		t.Fatalf("the slow look's own answer: %q", old)
	}
	if v := o.Get("k", func() string { return "again" }); v != "new" {
		t.Fatalf("after the slow look: %q, want new", v)
	}
}

// What is kept costs its asker no memory.
func TestOnceHeldAllocatesNothing(t *testing.T) {
	defer Hold()()
	var o Once[string]
	look := func() string { return "v" }
	if n := testenv.AllocsPerRun(100, func() { o.Get("k", look) }); n != 0 {
		t.Fatalf("%.0f allocations", n)
	}
}
