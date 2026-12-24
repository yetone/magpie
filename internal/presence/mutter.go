package presence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	mutterName  = "org.gnome.Mutter.IdleMonitor"
	mutterIface = "org.gnome.Mutter.IdleMonitor"
	mutterPath  = dbus.ObjectPath("/org/gnome/Mutter/IdleMonitor/Core")
)

// watchMutter asks GNOME, over the session bus.
func watchMutter(ctx context.Context, after time.Duration) (<-chan bool, error) {
	told, err := watchBus(ctx, after)
	if err != nil {
		return nil, fmt.Errorf("gnome: %w", err)
	}
	return told, nil
}

func watchBus(ctx context.Context, after time.Duration) (_ <-chan bool, err error) {
	// a bus of its own: the signals asked for here are this watch's alone,
	// told in the order they were sent
	bus, err := dbus.SessionBusPrivateNoAutoStartup(dbus.WithContext(ctx),
		dbus.WithSignalHandler(dbus.NewSequentialSignalHandler()))
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			bus.Close()
		}
	}()
	// the handshake has no time limit of its own
	slow := time.AfterFunc(answerWithin, func() { bus.Close() })
	if err = bus.Auth(nil); err == nil {
		err = bus.Hello()
	}
	if !slow.Stop() && err == nil {
		err = errors.New("the session bus took too long to answer")
	}
	if err != nil {
		return nil, err
	}
	m := mutter{ctx: ctx, bus: bus}
	var there bool
	if err := m.call(bus.BusObject(), "org.freedesktop.DBus.NameHasOwner", &there, mutterName); err != nil {
		return nil, err
	}
	if !there {
		return nil, errors.New("Mutter isn't running")
	}
	heard := make(chan *dbus.Signal, 8)
	bus.Signal(heard)
	for _, match := range [][]dbus.MatchOption{
		{dbus.WithMatchSender(mutterName), dbus.WithMatchObjectPath(mutterPath), dbus.WithMatchInterface(mutterIface), dbus.WithMatchMember("WatchFired")},
		{dbus.WithMatchSender("org.freedesktop.DBus"), dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, mutterName)},
	} {
		if err := m.within(func(ctx context.Context) error { return bus.AddMatchSignalContext(ctx, match...) }); err != nil {
			return nil, err
		}
	}
	away, err := m.watch("AddIdleWatch", uint64(after.Milliseconds()))
	if err != nil {
		return nil, err
	}
	touch, err := m.watch("AddUserActiveWatch")
	if err != nil {
		return nil, err
	}
	told := make(chan bool)
	go func() {
		defer close(told)
		defer bus.Close()
		for s := range heard {
			if s.Name == "org.freedesktop.DBus.NameOwnerChanged" {
				return // Mutter ended, and its watches with it
			}
			var id uint32
			if s.Name != mutterIface+".WatchFired" || dbus.Store(s.Body, &id) != nil {
				continue
			}
			switch id {
			case away:
				if !tell(ctx, told, true) {
					return
				}
				// a watch for the next touch tells one and is gone
				next, err := m.watch("AddUserActiveWatch")
				if err != nil {
					return
				}
				touch = next
			case touch:
				if !tell(ctx, told, false) {
					return
				}
			}
		}
	}()
	return told, nil
}

type mutter struct {
	ctx context.Context
	bus *dbus.Conn
}

func (m mutter) watch(method string, args ...any) (id uint32, err error) {
	err = m.call(m.bus.Object(mutterName, mutterPath), mutterIface+"."+method, &id, args...)
	return id, err
}

func (m mutter) call(on dbus.BusObject, method string, into any, args ...any) error {
	return m.within(func(ctx context.Context) error {
		// asking starts nothing that isn't there
		return on.CallWithContext(ctx, method, dbus.FlagNoAutoStart, args...).Store(into)
	})
}

func (m mutter) within(f func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(m.ctx, answerWithin)
	defer cancel()
	return f(ctx)
}
