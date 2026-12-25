package gateway

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
)

// Looks come fast in tests: a test's end waits for the last one.
func init() { desktopWatchEvery = 20 * time.Millisecond }

// watchedDesktops are the pages looked at because of what they have going on
// the computer.
func watchedDesktops() (all []*desktopState) {
	desktopStatesMu.Lock()
	defer desktopStatesMu.Unlock()
	for _, st := range desktopStates {
		st.mu.Lock()
		if st.watched {
			all = append(all, st)
		}
		st.mu.Unlock()
	}
	return all
}

// endDesktop ends what the test's page id has going on the computer, and
// waits for its last look: one that came later would read artifact.Dir and
// HOME as the next test sets them (#11444).
func endDesktop(t *testing.T, id string) {
	t.Helper()
	st := desktopStateOf(id, nil)
	st.end()
	for end := time.Now().Add(20 * time.Second); slices.Contains(watchedDesktops(), st); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Errorf("20s after its end, the page %s is still looked at", id)
			return
		}
	}
}

// kept is what the computer still has of the pages'.
func (f *fakeDesktopBridge) kept() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var has []string
	for _, k := range []struct {
		name string
		on   bool
	}{{"key", len(f.shortcuts) > 0}, {"tray", f.trayHandle != "" && !f.trayRemoved}, {"badge", f.dockBadge != ""}, {"icon", f.dockIcon != ""}} {
		if k.on {
			has = append(has, k.name)
		}
	}
	return strings.Join(has, " ")
}

func waitKept(t *testing.T, f *fakeDesktopBridge, want, why string) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); f.kept() != want; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s: the computer has the page's %q, want %q", why, f.kept(), want)
		}
	}
}

// deskKept is a page with App, open in a tab until leave, that has a key, a
// tray icon and the Dock.
func deskKept(t *testing.T, alone time.Duration) (id string, bridge *fakeDesktopBridge, leave func()) {
	t.Helper()
	was, wasAlone := desktopWatchEvery, desktopAlone
	t.Cleanup(func() { desktopWatchEvery, desktopAlone = was, wasAlone })
	desktopWatchEvery, desktopAlone = 10*time.Millisecond, alone
	bridge = &fakeDesktopBridge{}
	SetDesktopHostBridge(bridge)
	t.Cleanup(func() { SetDesktopHostBridge(nil) })
	id, _, call := deskPage(t)
	setTier(t, id, artifact.DesktopTierApp)
	_, leave = desktopStateOf(id, nil).subscribe()
	t.Cleanup(leave)
	for _, c := range [][]any{
		{"globalShortcut", "register", "gs", "Cmd+Shift+K"},
		{"tray", "set", "tray", map[string]any{"title": "M"}},
		{"app", "setDockBadge", "3"},
		{"app", "setDockIcon", "data:image/png;base64,iVBORw0KGgo="},
	} {
		if code, _ := call(c[0].(string), c[1].(string), c[2:]...); code != "" {
			t.Fatalf("%v: %s", c, code)
		}
	}
	return id, bridge, leave
}

const deskAll = "key tray badge icon"

// A key goes on answering in every app, and a tray icon and the Dock go on
// saying what the page wrote, unless magpie takes them back when the page's
// last tab closes.
func TestDesktopNothingOutlivesTheLastTab(t *testing.T) {
	_, bridge, leave := deskKept(t, 50*time.Millisecond)
	time.Sleep(200 * time.Millisecond)
	waitKept(t, bridge, deskAll, "a tab has the page open")
	leave()
	waitKept(t, bridge, "", "the last tab closed")
}

func TestDesktopNothingOutlivesTheArtifact(t *testing.T) {
	id, bridge, _ := deskKept(t, time.Hour)
	time.Sleep(100 * time.Millisecond)
	waitKept(t, bridge, deskAll, "the page is open")
	if err := artifact.Delete(id); err != nil {
		t.Fatal(err)
	}
	waitKept(t, bridge, "", "the artifact deleted")
}

// Another magpie, or the command line, takes App back: this one has the key.
func TestDesktopKeysEndWithAppTakenBackElsewhere(t *testing.T) {
	id, bridge, _ := deskKept(t, time.Hour)
	setTier(t, id, artifact.DesktopTierDefault)
	waitKept(t, bridge, "tray badge icon", "App taken back elsewhere")
}

// There is one Dock: what a page takes off it is what it put there.
func TestDesktopDockIsTheLastPages(t *testing.T) {
	bridge := &fakeDesktopBridge{}
	SetDesktopHostBridge(bridge)
	t.Cleanup(func() { SetDesktopHostBridge(nil) })
	id, _, _ := deskPage(t)
	b, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>Other</title><p>native"),
		Capabilities: artifact.Capabilities{"desktop": json.RawMessage(`{}`)},
		Cwd:          t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	first, second := desktopStateOf(id, nil), desktopStateOf(b.ID, nil)
	t.Cleanup(func() { endDesktop(t, b.ID) })
	first.setDock(&desktopDock.badge, "1")
	first.setDock(&desktopDock.icon, "one")
	second.setDock(&desktopDock.badge, "2")
	first.setDock(&desktopDock.badge, "")
	if bridge.dockBadge != "2" || bridge.dockIcon != "one" {
		t.Errorf("a page took another's badge away: %q, icon %q", bridge.dockBadge, bridge.dockIcon)
	}
	first.end()
	if bridge.dockBadge != "2" || bridge.dockIcon != "" {
		t.Errorf("the first page ended: badge %q, icon %q", bridge.dockBadge, bridge.dockIcon)
	}
	second.end()
	if bridge.dockBadge != "" {
		t.Errorf("the second page ended: badge %q", bridge.dockBadge)
	}
}

// The page ends while the system is being given its key and its tray icon:
// there was nothing to take back yet, and both would have stayed.
func TestDesktopKeyGivenAsThePageEnds(t *testing.T) {
	id, _, call := deskPage(t)
	setTier(t, id, artifact.DesktopTierApp)
	end := func() { desktopStateOf(id, nil).end() }
	bridge := &fakeDesktopBridge{registering: end, showing: end}
	SetDesktopHostBridge(bridge)
	t.Cleanup(func() { SetDesktopHostBridge(nil) })
	if code, v := call("globalShortcut", "register", "gs", "Cmd+Shift+K"); code != "" || v != false {
		t.Errorf("the key was registered: %q %v", code, v)
	}
	call("tray", "set", "tray", map[string]any{"title": "M"})
	if has := bridge.kept(); has != "" {
		t.Errorf("the computer has the page's %q", has)
	}
}
