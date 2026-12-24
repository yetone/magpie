package presence

import (
	"bufio"
	"context"
	"encoding/binary"
	"net"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// gnome is a session bus with Mutter's IdleMonitor on it, or without.
type gnome struct {
	t    *testing.T
	conn net.Conn
	mu   sync.Mutex // one message at a time
	asks chan []any // each call after Hello: its member, then its args
	ids  uint32     // the last watch's
	gone bool       // Mutter isn't there
}

func (g *gnome) send(m *dbus.Message) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := m.EncodeTo(g.conn, binary.LittleEndian); err != nil {
		g.t.Errorf("the bus couldn't answer: %v", err)
	}
}

func headers(body []any, h map[dbus.HeaderField]any) *dbus.Message {
	m := &dbus.Message{Headers: map[dbus.HeaderField]dbus.Variant{}, Body: body}
	for k, v := range h {
		m.Headers[k] = dbus.MakeVariant(v)
	}
	if len(body) > 0 {
		m.Headers[dbus.FieldSignature] = dbus.MakeVariant(dbus.SignatureOf(body...))
	}
	return m
}

func (g *gnome) signal(sender string, path dbus.ObjectPath, iface, member string, body ...any) {
	m := headers(body, map[dbus.HeaderField]any{
		dbus.FieldSender: sender, dbus.FieldPath: path, dbus.FieldInterface: iface, dbus.FieldMember: member,
	})
	m.Type = dbus.TypeSignal
	g.send(m)
}

func (g *gnome) fired(id uint32) {
	g.signal(":1.7", "/org/gnome/Mutter/IdleMonitor/Core", "org.gnome.Mutter.IdleMonitor", "WatchFired", id)
}

func (g *gnome) wantAsk(want ...any) {
	g.t.Helper()
	select {
	case got, ok := <-g.asks:
		if !ok {
			g.t.Fatalf("the client left the bus, want %v", want)
		}
		if !reflect.DeepEqual(got, want) {
			g.t.Fatalf("asked %v, want %v", got, want)
		}
	case <-time.After(long):
		g.t.Fatalf("the client didn't ask %v", want)
	}
}

func (g *gnome) serve() {
	defer close(g.asks)
	r := bufio.NewReader(g.conn)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		say := "ERROR"
		switch f := strings.Fields(strings.TrimLeft(line, "\x00")); {
		case len(f) == 1 && f[0] == "AUTH":
			say = "REJECTED EXTERNAL"
		case len(f) > 1 && f[1] == "EXTERNAL":
			say = "OK 1234deadbeef"
		case len(f) == 1 && f[0] == "BEGIN":
			say = ""
		}
		if say == "" {
			break
		}
		if _, err := g.conn.Write([]byte(say + "\r\n")); err != nil {
			return
		}
	}
	for {
		m, err := dbus.DecodeMessage(r)
		if err != nil {
			return
		}
		member, _ := m.Headers[dbus.FieldMember].Value().(string)
		var body []any
		switch member {
		case "Hello":
			body = []any{":1.9"}
		case "NameHasOwner":
			body = []any{!g.gone}
		case "AddIdleWatch", "AddUserActiveWatch":
			g.ids++
			body = []any{g.ids}
		}
		if member == "AddMatch" {
			g.asks <- []any{member}
		} else if member != "Hello" {
			g.asks <- append([]any{member}, m.Body...)
		}
		reply := headers(body, map[dbus.HeaderField]any{
			dbus.FieldSender: "org.freedesktop.DBus", dbus.FieldReplySerial: m.Serial(),
		})
		reply.Type = dbus.TypeMethodReply
		g.send(reply)
	}
}

func sessionBus(t *testing.T, gone bool) <-chan *gnome {
	t.Helper()
	path := filepath.Join(runtimeDir(t), "bus")
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+path)
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	up := make(chan *gnome, 1)
	ended := make(chan struct{})
	var conn net.Conn
	go func() {
		defer close(ended)
		var err error
		if conn, err = l.Accept(); err != nil {
			return
		}
		g := &gnome{t: t, conn: conn, asks: make(chan []any, 16), gone: gone}
		up <- g
		g.serve()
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

func watchingGnome(t *testing.T) (*gnome, <-chan bool, context.CancelFunc) {
	t.Helper()
	up := sessionBus(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	told, err := Watch(ctx, 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	g := <-up
	g.wantAsk("NameHasOwner", "org.gnome.Mutter.IdleMonitor")
	g.wantAsk("AddMatch")
	g.wantAsk("AddMatch")
	g.wantAsk("AddIdleWatch", uint64(120_000)) // 1
	g.wantAsk("AddUserActiveWatch")            // 2
	return g, told, cancel
}

func TestGnomeTellsAwayAndTouch(t *testing.T) {
	g, told, _ := watchingGnome(t)
	g.fired(2)
	wantTold(t, told, false, "at the first touch")
	g.fired(1)
	wantTold(t, told, true, "after a while")
	g.wantAsk("AddUserActiveWatch") // 3: a watch for a touch tells one
	g.fired(99)                     // somebody else's
	g.fired(3)
	wantTold(t, told, false, "back again")
	g.fired(1)
	wantTold(t, told, true, "away again")
	g.wantAsk("AddUserActiveWatch")

	g.signal("org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "NameOwnerChanged",
		"org.gnome.Mutter.IdleMonitor", ":1.7", "")
	wantOver(t, told, "Mutter ended")
	wantLeft(t, g.asks, "Mutter ended")
}

func TestGnomeWatchEnds(t *testing.T) {
	t.Run("with the bus", func(t *testing.T) {
		g, told, _ := watchingGnome(t)
		g.conn.Close()
		wantOver(t, told, "the bus ended")
	})
	t.Run("with its context", func(t *testing.T) {
		g, told, cancel := watchingGnome(t)
		cancel()
		wantOver(t, told, "canceled")
		wantLeft(t, g.asks, "canceled")
	})
}

func TestGnomeIsntThere(t *testing.T) {
	up := sessionBus(t, true)
	_, err := Watch(t.Context(), time.Minute)
	if err == nil || !strings.Contains(err.Error(), "Mutter isn't running") {
		t.Fatalf("err = %v", err)
	}
	g := <-up
	g.wantAsk("NameHasOwner", "org.gnome.Mutter.IdleMonitor")
	wantLeft(t, g.asks, "Mutter isn't there")
}
