package presence

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The objects this client makes, by the ids it gives them. Each connection
// is its own and asks for the same things, so the ids are fixed.
const (
	wlDisplay uint32 = iota + 1 // there from the start
	wlRegistry
	wlListed   // the callback that says every global was listed
	wlSeat     // the keyboard and mouse being watched
	wlNotifier // ext_idle_notifier_v1
	wlAway     // the notification that nobody touched it for a while
	wlTouch    // the one that tells the first touch
)

// watchWayland asks the Wayland desktop, over its socket.
func watchWayland(ctx context.Context, after time.Duration) (<-chan bool, error) {
	var errs []error
	for _, path := range waylandSockets() {
		told, err := watchSocket(ctx, path, after)
		if err == nil {
			return told, nil
		}
		errs = append(errs, fmt.Errorf("wayland %s: %w", path, err))
	}
	if errs == nil {
		return nil, errors.New("no Wayland desktop")
	}
	return nil, errors.Join(errs...)
}

// waylandSockets is where the desktop may listen: $WAYLAND_DISPLAY, or for
// a magpie the desktop didn't start (a user service) every wayland-* socket
// of the user's.
func waylandSockets() []string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = "/run/user/" + strconv.Itoa(os.Getuid())
	}
	if name := os.Getenv("WAYLAND_DISPLAY"); name != "" {
		if filepath.IsAbs(name) {
			return []string{name}
		}
		return []string{filepath.Join(dir, name)}
	}
	found, _ := filepath.Glob(filepath.Join(dir, "wayland-*"))
	var socks []string
	for _, path := range found {
		if !strings.HasSuffix(path, ".lock") {
			socks = append(socks, path)
		}
	}
	return socks
}

func watchSocket(ctx context.Context, path string, after time.Duration) (<-chan bool, error) {
	dial := net.Dialer{Timeout: answerWithin}
	conn, err := dial.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, err
	}
	letGo := context.AfterFunc(ctx, func() { conn.Close() })
	c := &wlConn{conn: conn, r: bufio.NewReader(conn)}
	seat, notifier, err := c.ask(after)
	if err != nil {
		letGo()
		conn.Close()
		return nil, err
	}
	told := make(chan bool)
	go func() {
		defer close(told)
		defer conn.Close()
		defer letGo()
		for {
			from, event, args, err := c.next()
			if err != nil {
				return
			}
			switch {
			case from == wlAway && event == 0: // idled
				if !tell(ctx, told, true) {
					return
				}
			case from == wlAway && event == 1: // resumed
				if !tell(ctx, told, false) {
					return
				}
			case from == wlTouch && event == 1:
				// it would tell every later touch too, and each one
				// would wake magpie
				if c.send(wlTouch, 0) != nil || !tell(ctx, told, false) {
					return
				}
			case from == wlRegistry && event == 1: // global_remove
				if len(args) >= 4 {
					if gone := binary.NativeEndian.Uint32(args); gone == seat || gone == notifier {
						return
					}
				}
			}
		}
	}()
	return told, nil
}

// wlConn speaks Wayland's wire format, as much of it as asking for two
// notifications takes: no file descriptor is ever passed on it.
type wlConn struct {
	conn net.Conn
	r    *bufio.Reader
}

// ask finds the seat and the notifier among what the desktop offers and
// asks to be told of both; it returns their names in the registry.
func (c *wlConn) ask(after time.Duration) (seat, notifier uint32, err error) {
	if err := c.conn.SetDeadline(time.Now().Add(answerWithin)); err != nil {
		return 0, 0, err
	}
	if err := errors.Join(
		c.send(wlDisplay, 1, wlRegistry), // get_registry
		c.send(wlDisplay, 0, wlListed),   // sync
	); err != nil {
		return 0, 0, err
	}
	var version uint32
	var hasSeat, hasNotifier bool
	for {
		from, event, args, err := c.next()
		if err != nil {
			return 0, 0, err
		}
		if from == wlListed {
			break
		}
		if from != wlRegistry || event != 0 {
			continue
		}
		name, iface, v, err := global(args)
		switch {
		case err != nil:
			return 0, 0, err
		case iface == "wl_seat" && !hasSeat:
			seat, hasSeat = name, true
		case iface == "ext_idle_notifier_v1" && !hasNotifier:
			notifier, version, hasNotifier = name, min(v, 2), true
		}
	}
	if !hasSeat || !hasNotifier {
		return 0, 0, errors.New("the desktop doesn't tell when it is idle (ext-idle-notify-v1)")
	}
	// from version 2 on, the notification that a video playing doesn't hold
	// back: whether somebody is there is all that is asked
	notify := uint16(1) // get_idle_notification
	if version >= 2 {
		notify = 2 // get_input_idle_notification
	}
	return seat, notifier, errors.Join(
		c.send(wlRegistry, 0, seat, "wl_seat", uint32(1), wlSeat),
		c.send(wlRegistry, 0, notifier, "ext_idle_notifier_v1", version, wlNotifier),
		c.send(wlNotifier, notify, wlAway, uint32(after.Milliseconds()), wlSeat),
		// idle after 1ms, so its first "resumed" is the next touch
		c.send(wlNotifier, notify, wlTouch, uint32(1), wlSeat),
		c.conn.SetDeadline(time.Time{}),
	)
}

// send writes one request; its args are uint32s and strings.
func (c *wlConn) send(to uint32, request uint16, args ...any) error {
	var b bytes.Buffer
	put := func(v uint32) { b.Write(binary.NativeEndian.AppendUint32(nil, v)) }
	put(to)
	put(0) // the size, once it is known
	for _, a := range args {
		switch a := a.(type) {
		case uint32:
			put(a)
		case string:
			put(uint32(len(a) + 1))
			b.WriteString(a)
			b.Write(make([]byte, 4-len(a)%4)) // its NUL, and up to a whole word
		default:
			return fmt.Errorf("a %T can't be sent", a)
		}
	}
	msg := b.Bytes()
	binary.NativeEndian.PutUint32(msg[4:], uint32(len(msg))<<16|uint32(request))
	_, err := c.conn.Write(msg)
	return err
}

// next reads one event. The desktop's own error, after which it hangs up,
// is returned as one.
func (c *wlConn) next() (from uint32, event uint16, args []byte, err error) {
	var head [8]byte
	if _, err := io.ReadFull(c.r, head[:]); err != nil {
		return 0, 0, nil, err
	}
	from = binary.NativeEndian.Uint32(head[:])
	word := binary.NativeEndian.Uint32(head[4:])
	event = uint16(word)
	size := int(word >> 16)
	if size < len(head) || size%4 != 0 {
		return 0, 0, nil, fmt.Errorf("an event of %d bytes", size)
	}
	args = make([]byte, size-len(head))
	if _, err := io.ReadFull(c.r, args); err != nil {
		return 0, 0, nil, err
	}
	if from == wlDisplay && event == 0 {
		why := ""
		if len(args) > 8 {
			why, _, _ = wlString(args[8:])
		}
		return 0, 0, nil, fmt.Errorf("the desktop refused: %q", why)
	}
	return from, event, args, nil
}

// global reads a wl_registry.global: a name, an interface, its version.
func global(args []byte) (name uint32, iface string, version uint32, err error) {
	if len(args) >= 8 {
		name = binary.NativeEndian.Uint32(args)
		var rest []byte
		if iface, rest, err = wlString(args[4:]); err == nil && len(rest) >= 4 {
			return name, iface, binary.NativeEndian.Uint32(rest), nil
		}
	}
	return 0, "", 0, errors.New("a global that can't be read")
}

// wlString reads a string off b: its length with the NUL, then the bytes
// up to a whole word.
func wlString(b []byte) (s string, rest []byte, err error) {
	if len(b) >= 4 {
		n := uint64(binary.NativeEndian.Uint32(b))
		if whole := (n + 3) / 4 * 4; n > 0 && whole <= uint64(len(b)-4) {
			return string(b[4 : 4+n-1]), b[4+whole:], nil
		}
	}
	return "", nil, errors.New("a string that can't be read")
}
