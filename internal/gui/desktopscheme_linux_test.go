//go:build linux && !nogui

package gui

import (
	"bufio"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// fakePortal is xdg-desktop-portal's Settings on a private bus: Read
// answers from values, wrapped twice as the real one does, or NotFound.
type fakePortal struct {
	mu     sync.Mutex
	values map[string]any // "namespace key" → value
}

func (p *fakePortal) Read(ns, key string) (dbus.Variant, *dbus.Error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok := p.values[ns+" "+key]
	if !ok {
		return dbus.Variant{}, dbus.NewError("org.freedesktop.portal.Error.NotFound", []any{"Requested setting not found"})
	}
	return dbus.MakeVariant(dbus.MakeVariant(v)), nil
}

// privateBus starts a session bus of the test's own, ended with the test.
func privateBus(t *testing.T) string {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("no dbus-daemon")
	}
	ctx, cancel := context.WithCancel(context.Background())
	sock := filepath.Join(t.TempDir(), "bus")
	cmd := exec.CommandContext(ctx, daemon, "--session", "--nofork", "--nopidfile", "--address=unix:path="+sock, "--print-address=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		t.Skip("dbus-daemon:", err)
	}
	t.Cleanup(func() { cancel(); cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("dbus-daemon gave no address: %v", err)
	}
	return strings.TrimSpace(line)
}

func busConn(t *testing.T, addr string) *dbus.Conn {
	t.Helper()
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// servePortal puts p on the bus as the portal; the connection it returns
// sends its signals.
func servePortal(t *testing.T, addr string, p *fakePortal) *dbus.Conn {
	t.Helper()
	conn := busConn(t, addr)
	if err := conn.Export(p, portalPath, "org.freedesktop.portal.Settings"); err != nil {
		t.Fatal(err)
	}
	if r, err := conn.RequestName(portalDest, dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("portal name: %v, %v", r, err)
	}
	return conn
}

// The desktop's scheme is read from the portal at the start and followed
// as it changes (GNOME's dark style switch, HandyWote1 on X): the
// appearance key where the portal has it, GNOME's own where it hasn't, and
// nothing where it has neither.
func TestWatchDesktopScheme(t *testing.T) {
	for _, c := range []struct {
		name    string
		values  map[string]any
		signals [][3]any // namespace, key, value, in order
		want    []desktopScheme
	}{
		{
			name:   "appearance",
			values: map[string]any{portalAppearance + " color-scheme": uint32(1), portalGNOME + " color-scheme": "default"},
			signals: [][3]any{
				{portalGNOME, "color-scheme", "prefer-light"}, // the appearance key is the one followed
				{portalAppearance, "accent-color", uint32(2)},
				{portalAppearance, "color-scheme", uint32(2)},
				{portalAppearance, "color-scheme", uint32(0)},
			},
			want: []desktopScheme{schemeDark, schemeLight, schemeNone},
		},
		{
			name:   "an older portal: GNOME's key",
			values: map[string]any{portalGNOME + " color-scheme": "prefer-dark"},
			signals: [][3]any{
				{portalGNOME, "color-scheme", "default"},
				{portalGNOME, "gtk-theme", "Adwaita-dark"},
				{portalGNOME, "color-scheme", "prefer-light"},
			},
			want: []desktopScheme{schemeDark, schemeNone, schemeLight},
		},
		{
			name:   "no scheme to read",
			values: map[string]any{},
			signals: [][3]any{
				{portalGNOME, "color-scheme", "prefer-dark"}, // GNOME's key only where the portal read it
				{portalAppearance, "color-scheme", uint32(1)},
			},
			want: []desktopScheme{schemeDark},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			addr := privateBus(t)
			portal := servePortal(t, addr, &fakePortal{values: c.values})
			conn := busConn(t, addr)
			got := make(chan desktopScheme, 16)
			read := make(chan struct{}, 1)
			done := make(chan error, 1)
			go func() {
				done <- watchDesktopScheme(conn, func(s desktopScheme) { got <- s }, func() { read <- struct{}{} })
			}()
			// listening, and the first read over, before any change
			select {
			case <-read:
			case <-time.After(10 * time.Second):
				t.Fatal("the first read never ended")
			}
			for _, s := range c.signals {
				if err := portal.Emit(portalPath, "org.freedesktop.portal.Settings.SettingChanged", s[0], s[1], dbus.MakeVariant(s[2])); err != nil {
					t.Fatal(err)
				}
			}
			// Each case's last change is one that is followed, and the
			// signals come in order: once it is in, every one before it
			// has been handled.
			var seen []desktopScheme
			for len(seen) < len(c.want) {
				select {
				case s := <-got:
					seen = append(seen, s)
				case <-time.After(10 * time.Second):
					t.Fatalf("followed %v, want %v", seen, c.want)
				}
			}
			conn.Close()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("still watching after its connection closed")
			}
			for len(got) > 0 {
				seen = append(seen, <-got)
			}
			if !equalSchemes(seen, c.want) {
				t.Errorf("followed %v, want %v", seen, c.want)
			}
		})
	}
}

func equalSchemes(a, b []desktopScheme) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A desktop that names no scheme (XFCE, a portal without the key) doesn't
// hold the window: the start waits for the first read, not for portalAsk.
func TestFollowDesktopSchemeWaitsOnlyForTheRead(t *testing.T) {
	addr := privateBus(t)
	servePortal(t, addr, &fakePortal{values: map[string]any{}})
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)
	start := time.Now()
	followDesktopScheme()
	if d := time.Since(start); d > portalAsk/2 {
		t.Errorf("the start waited %v with no scheme to read", d)
	}
}
