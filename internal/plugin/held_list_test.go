package plugin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/filememo"
)

// A request asks some eight times whether the plugins changed. plugins.json
// and bun's files are looked at once for it: another magpie's change is
// seen by the next request, this one's own at once, and one noted already,
// by the loop or by the change itself, isn't taken for another.
func TestListLookedAtOnceARequest(t *testing.T) {
	storeSandbox(t)
	t.Cleanup(func() { listSeen.Lock(); listSeen.set = false; listSeen.Unlock(); hostStale.Store(false) })
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(Dir(), "bun.lock"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeList(t, `{"plugins":[{"spec":"@magpie-community/opencode-x-auth"}]}`)
	write("1")
	seeList(true)

	done := filememo.Hold()
	defer done()
	before, seen := ListStamp(), SeenStamp()
	if checkList() {
		t.Fatal("changed before anything was")
	}
	write("22") // another magpie's update
	if ListStamp() != before || SeenStamp() != seen {
		t.Fatal("looked at the plugins again within the request")
	}
	if SeenStampNow() == seen || seenStamp() == seen {
		t.Fatal("a look of now is the request's")
	}
	// the loop has noted the change (noticeList) and hasn't told of it yet:
	// the request under way still has the look from before it, which is no
	// other change
	now := seenStamp()
	listSeen.Lock()
	listSeen.stamp = now
	listSeen.Unlock()
	if ListStamp() != before {
		t.Fatal("the request doesn't hold its look")
	}
	if checkList() {
		t.Fatal("the look from before the change was taken for another change")
	}

	write("333")
	next := filememo.Hold()
	defer next()
	if ListStamp() == before {
		t.Fatal("the next request goes by the plugins as they were")
	}
	if !checkList() {
		t.Fatal("the next request doesn't notice another magpie's change")
	}

	// this magpie's own, bun's file written with nothing told of it
	was := ListStamp()
	write("4444")
	seeList(true)
	if ListStamp() == was {
		t.Fatal("the request goes by the plugins as they were before magpie's own change")
	}
	if checkList() {
		t.Fatal("magpie's own change was taken for another magpie's")
	}
}
