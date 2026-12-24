package presence

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// runtimeDir is a user's runtime folder with no desktop and no bus in it.
// Its path is short: a socket's may have 104 characters on a Mac.
func runtimeDir(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("neither desktop runs on Windows")
	}
	dir, err := os.MkdirTemp("/tmp", "mp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(dir, "no-bus"))
	return dir
}

type offer struct {
	name    uint32
	iface   string
	version uint32
}

// request is one a client made: who it was sent to, its number, its bytes.
type request struct {
	to   uint32
	op   uint16
	args []byte
}

func words(v ...uint32) []byte {
	var b []byte
	for _, w := range v {
		b = binary.NativeEndian.AppendUint32(b, w)
	}
	return b
}

// text is a string on the wire, padded as the protocol wants.
func text(s string) []byte {
	b := append(words(uint32(len(s)+1)), s...)
	b = append(b, 0)
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

// compositor is a Wayland desktop as far as asking when it is idle goes.
type compositor struct {
	t    *testing.T
	conn net.Conn
	asks chan request // every request after the globals were listed
}

func (d *compositor) event(from uint32, event uint16, args []byte) {
	d.t.Helper()
	b := append(words(from, uint32(8+len(args))<<16|uint32(event)), args...)
	if _, err := d.conn.Write(b); err != nil {
		d.t.Errorf("the desktop couldn't tell: %v", err)
	}
}

func (d *compositor) nextAsk() request {
	d.t.Helper()
	select {
	case r, ok := <-d.asks:
		if !ok {
			d.t.Fatal("the client hung up")
		}
		return r
	case <-time.After(long):
		d.t.Fatal("the client asked nothing")
	}
	return request{}
}

func (d *compositor) wantAsk(to uint32, op uint16, args ...[]byte) {
	d.t.Helper()
	r := d.nextAsk()
	if want := bytes.Join(args, nil); r.to != to || r.op != op || !bytes.Equal(r.args, want) {
		d.t.Fatalf("asked %d.%d % x, want %d.%d % x", r.to, r.op, r.args, to, op, want)
	}
}

// wayland serves one client on a socket at path.
func wayland(t *testing.T, path string, offers ...offer) <-chan *compositor {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	up := make(chan *compositor, 1)
	var conn net.Conn
	go func() {
		defer close(ended)
		var err error
		if conn, err = l.Accept(); err != nil {
			return
		}
		d := &compositor{t: t, conn: conn, asks: make(chan request, 16)}
		defer close(d.asks)
		listed := false
		for {
			head := make([]byte, 8)
			if _, err := io.ReadFull(conn, head); err != nil {
				return
			}
			to, word := binary.NativeEndian.Uint32(head), binary.NativeEndian.Uint32(head[4:])
			r := request{to: to, op: uint16(word), args: make([]byte, word>>16-8)}
			if _, err := io.ReadFull(conn, r.args); err != nil {
				return
			}
			if listed {
				d.asks <- r
				continue
			}
			id := binary.NativeEndian.Uint32(r.args)
			switch {
			case to == 1 && r.op == 1: // get_registry
				for _, o := range offers {
					d.event(id, 0, slices.Concat(words(o.name), text(o.iface), words(o.version)))
				}
			case to == 1 && r.op == 0: // sync
				d.event(id, 0, words(0))
				d.event(1, 1, words(id)) // delete_id
				listed = true
				up <- d
			default:
				t.Errorf("asked %d.%d before the globals were listed", to, r.op)
			}
		}
	}()
	t.Cleanup(func() {
		l.Close()
		if conn != nil {
			conn.Close()
		}
		<-ended
	})
	return up
}

// niri's own list, in part, with the two that matter apart from each other
func offers(notifier uint32) []offer {
	return []offer{
		{1, "wl_compositor", 6},
		{4, "wl_output", 4},
		{7, "wl_seat", 9},
		{8, "wl_seat", 9},
		{31, "ext_idle_notifier_v1", notifier},
		{32, "zwp_idle_inhibit_manager_v1", 1},
	}
}

func watching(t *testing.T, notifier uint32) (*compositor, <-chan bool, context.CancelFunc) {
	t.Helper()
	dir := runtimeDir(t)
	t.Setenv("WAYLAND_DISPLAY", "wayland-1")
	up := wayland(t, filepath.Join(dir, "wayland-1"), offers(notifier)...)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	told, err := Watch(ctx, 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return <-up, told, cancel
}

func TestWaylandTellsAwayAndTouch(t *testing.T) {
	for _, c := range []struct {
		name            string
		offered, bound  uint32
		notificationAsk uint16
	}{
		{"since version 2 whatever a video holds off", 2, 2, 2},
		{"version 1", 1, 1, 1},
		{"a version after the ones known", 5, 2, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, told, _ := watching(t, c.offered)
			d.wantAsk(2, 0, words(7), text("wl_seat"), words(1, 4))
			d.wantAsk(2, 0, words(31), text("ext_idle_notifier_v1"), words(c.bound, 5))
			d.wantAsk(5, c.notificationAsk, words(6, 120_000, 4))
			d.wantAsk(5, c.notificationAsk, words(7, 1, 4))

			d.event(4, 0, words(3))      // the seat's capabilities
			d.event(4, 1, text("seat0")) // and its name
			d.event(7, 0, nil)           // nobody touches it for a moment
			d.event(7, 1, nil)           // and then somebody does
			wantTold(t, told, false, "at the first touch")
			d.wantAsk(7, 0) // no word of every later one

			d.event(6, 0, nil)
			wantTold(t, told, true, "after a while")
			d.event(6, 1, nil)
			wantTold(t, told, false, "back again")
			d.event(6, 0, nil)
			wantTold(t, told, true, "away again")

			d.conn.Close()
			wantOver(t, told, "the desktop ended")
			wantLeft(t, d.asks, "the desktop ended")
		})
	}
}

func TestWaylandWatchEnds(t *testing.T) {
	t.Run("with its seat", func(t *testing.T) {
		d, told, _ := watching(t, 2)
		d.event(2, 1, words(8)) // the other seat, unplugged
		d.event(2, 1, words(4))
		d.event(6, 0, nil)
		wantTold(t, told, true, "another global gone")
		d.event(2, 1, words(7))
		wantOver(t, told, "the seat gone")
		wantLeft(t, d.asks, "the seat gone")
	})
	t.Run("with the notifier", func(t *testing.T) {
		d, told, _ := watching(t, 2)
		d.event(2, 1, words(31))
		wantOver(t, told, "the notifier gone")
	})
	t.Run("with an error of the desktop's", func(t *testing.T) {
		d, told, _ := watching(t, 2)
		d.event(1, 0, slices.Concat(words(5, 0), text("no such object")))
		wantOver(t, told, "refused")
	})
	t.Run("with its context", func(t *testing.T) {
		d, told, cancel := watching(t, 2)
		cancel()
		wantOver(t, told, "canceled")
		wantLeft(t, d.asks, "canceled")
	})
}

func TestWaylandCantTell(t *testing.T) {
	t.Run("no desktop at all", func(t *testing.T) {
		runtimeDir(t)
		_, err := Watch(t.Context(), time.Minute)
		if err == nil || !strings.Contains(err.Error(), "no Wayland desktop") || !strings.Contains(err.Error(), "gnome: ") {
			t.Fatalf("err = %v, want both reasons", err)
		}
	})
	t.Run("a desktop without the protocol", func(t *testing.T) {
		dir := runtimeDir(t)
		wayland(t, filepath.Join(dir, "wayland-0"), offer{7, "wl_seat", 9})
		_, err := Watch(t.Context(), time.Minute)
		if err == nil || !strings.Contains(err.Error(), "ext-idle-notify-v1") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("what isn't Wayland", func(t *testing.T) {
		dir := runtimeDir(t)
		l, err := net.Listen("unix", filepath.Join(dir, "wayland-0"))
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		go func() {
			if c, err := l.Accept(); err == nil {
				defer c.Close()
				io.WriteString(c, "HTTP/1.1 400 Bad Request\r\n\r\n")
				io.Copy(io.Discard, c)
			}
		}()
		if _, err = Watch(t.Context(), time.Minute); err == nil || !strings.Contains(err.Error(), "wayland-0") {
			t.Fatalf("err = %v", err)
		}
	})
}

// A magpie the desktop didn't start doesn't know its socket's name; one
// left by a desktop that crashed is passed over
func TestWaylandFoundWithoutItsName(t *testing.T) {
	dir := runtimeDir(t)
	dead, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "wayland-0")})
	if err != nil {
		t.Fatal(err)
	}
	dead.SetUnlinkOnClose(false)
	dead.Close()
	for _, name := range []string{"wayland-0.lock", "wayland-1.lock"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	up := wayland(t, filepath.Join(dir, "wayland-1"), offers(2)...)
	told, err := Watch(t.Context(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	d := <-up
	d.event(6, 0, nil)
	wantTold(t, told, true, "after a while")
}

func TestWireTurnsAwayWhatCantBeRead(t *testing.T) {
	for _, b := range [][]byte{nil, words(1), words(0), words(9, 0), words(0xffffffff, 0, 0)} {
		if s, _, err := wlString(b); err == nil {
			t.Errorf("wlString(% x) = %q", b, s)
		}
	}
	for _, b := range [][]byte{nil, words(1), words(1, 5, 0), slices.Concat(words(1), text("wl_seat"))} {
		if _, s, _, err := global(b); err == nil {
			t.Errorf("global(% x) = %q", b, s)
		}
	}
}
