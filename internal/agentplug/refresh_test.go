package agentplug

import (
	"sync/atomic"
	"testing"
	"time"
)

func waitRefreshDone(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for refreshing.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if refreshing.Load() {
		t.Fatal("background stamp refresh did not finish")
	}
}

func TestCurrentReturnsCachedAgentsWhileStampRefreshes(t *testing.T) {
	oldCur := cur.Load()
	oldNext := nextCheck.Load()
	oldStamp := stampFunc
	oldLoad := loadFunc
	oldRefreshing := refreshing.Load()
	t.Cleanup(func() {
		waitRefreshDone(t)
		cur.Store(oldCur)
		nextCheck.Store(oldNext)
		stampFunc = oldStamp
		loadFunc = oldLoad
		refreshing.Store(oldRefreshing)
	})

	previous := &set{stamp: "old"}
	cur.Store(previous)
	nextCheck.Store(0)
	started := make(chan struct{})
	release := make(chan struct{})
	stampFunc = func() string {
		close(started)
		<-release
		return "new"
	}
	loadFunc = func(st string) *set { return &set{stamp: st} }
	refreshing.Store(false)

	got := current()
	if got != previous {
		t.Fatalf("current() returned %p, want cached set %p", got, previous)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("background stamp refresh did not start")
	}
	close(release)
	waitRefreshDone(t)
	if got := cur.Load(); got == nil || got.stamp != "new" {
		t.Fatalf("background refresh published %+v, want stamp %q", got, "new")
	}
}

func TestRefreshSkipsLoadWhenStampUnchanged(t *testing.T) {
	oldCur := cur.Load()
	oldNext := nextCheck.Load()
	oldStamp := stampFunc
	oldLoad := loadFunc
	oldRefreshing := refreshing.Load()
	t.Cleanup(func() {
		waitRefreshDone(t)
		cur.Store(oldCur)
		nextCheck.Store(oldNext)
		stampFunc = oldStamp
		loadFunc = oldLoad
		refreshing.Store(oldRefreshing)
	})

	previous := &set{stamp: "same"}
	cur.Store(previous)
	nextCheck.Store(0)
	var loads atomic.Int32
	stampFunc = func() string { return "same" }
	loadFunc = func(st string) *set {
		loads.Add(1)
		return &set{stamp: st}
	}
	refreshing.Store(false)

	if got := current(); got != previous {
		t.Fatalf("current() returned %p, want %p", got, previous)
	}
	waitRefreshDone(t)
	if loads.Load() != 0 {
		t.Fatalf("load called %d times when stamp unchanged, want 0", loads.Load())
	}
	if cur.Load() != previous {
		t.Fatal("unchanged stamp replaced cached set")
	}
}

func TestRefreshDoesNotOverwriteReloadedAgents(t *testing.T) {
	oldCur := cur.Load()
	oldNext := nextCheck.Load()
	oldStamp := stampFunc
	oldLoad := loadFunc
	oldRefreshing := refreshing.Load()
	t.Cleanup(func() {
		waitRefreshDone(t)
		cur.Store(oldCur)
		nextCheck.Store(oldNext)
		stampFunc = oldStamp
		loadFunc = oldLoad
		refreshing.Store(oldRefreshing)
	})

	previous := &set{stamp: "old"}
	reloaded := &set{stamp: "reloaded"}
	cur.Store(previous)
	nextCheck.Store(0)
	started := make(chan struct{})
	release := make(chan struct{})
	stampFunc = func() string {
		close(started)
		<-release
		return "stale-refresh"
	}
	loadFunc = func(st string) *set { return &set{stamp: st} }
	refreshing.Store(false)

	if got := current(); got != previous {
		t.Fatalf("current() returned %p, want cached set %p", got, previous)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("background stamp refresh did not start")
	}
	Reload()
	cur.Store(reloaded)
	close(release)
	waitRefreshDone(t)
	if got := cur.Load(); got != reloaded {
		t.Fatalf("stale refresh replaced reloaded set %p with %p", reloaded, got)
	}
}
