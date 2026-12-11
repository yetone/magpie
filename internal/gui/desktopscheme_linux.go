//go:build linux && !nogui

package gui

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// The window's pages follow the desktop's light or dark (HandyWote1 on X:
// GNOME on Wayland set to dark, Appearance on System, and the window stayed
// light). The page decides by prefers-color-scheme, which WebKitGTK answers
// from GTK alone: dark for gtk-application-prefer-dark-theme, or a theme
// named "-dark". GNOME (42 and later) and KDE say dark in the settings
// portal's color-scheme instead, which GTK 3 never reads, so the pages
// stayed light there. followDesktopScheme reads the portal and sets GTK's
// gtk-application-prefer-dark-theme to it, from the start and each time it
// changes; WebKitGTK repaints every page as it notices. With no preference,
// or no portal (XFCE, a bare X11), GTK keeps its own value and its theme
// decides as before. Settings › Appearance's Light and Dark still win in
// the page (data-theme).

// The portal's namespaces and key, and its object.
const (
	portalAppearance = "org.freedesktop.appearance"
	portalGNOME      = "org.gnome.desktop.interface"
	portalSchemeKey  = "color-scheme"
	portalDest       = "org.freedesktop.portal.Desktop"
	portalPath       = "/org/freedesktop/portal/desktop"
)

// portalAsk is how long the first read waits on the portal: a portal
// started on demand answers in a moment, and one that hangs mustn't hold
// the window.
const portalAsk = 3 * time.Second

// readDesktopScheme asks the portal for the desktop's colour scheme:
// org.freedesktop.appearance's, else GNOME's own key, for a portal that
// predates the first (gnome says whether it was GNOME's). ok is false when
// neither could be read.
func readDesktopScheme(conn *dbus.Conn) (s desktopScheme, gnome, ok bool) {
	obj := conn.Object(portalDest, portalPath)
	for _, ns := range []string{portalAppearance, portalGNOME} {
		ctx, cancel := context.WithTimeout(context.Background(), portalAsk)
		var v dbus.Variant
		err := obj.CallWithContext(ctx, "org.freedesktop.portal.Settings.Read", 0, ns, portalSchemeKey).Store(&v)
		cancel()
		if err != nil {
			continue
		}
		if s, ok := portalScheme(v); ok {
			return s, ns == portalGNOME, true
		}
	}
	return schemeNone, false, false
}

// watchDesktopScheme calls f with the desktop's colour scheme once, as the
// portal has it then, and again each time it changes, until conn closes.
// It listens before it reads, so a change in between isn't lost. GNOME's
// own key is followed only where the portal has no appearance key. read is
// called once the first read is over, answered or not.
func watchDesktopScheme(conn *dbus.Conn, f func(desktopScheme), read func()) error {
	if err := conn.AddMatchSignal(
		dbus.WithMatchObjectPath(portalPath),
		dbus.WithMatchInterface("org.freedesktop.portal.Settings"),
		dbus.WithMatchMember("SettingChanged"),
	); err != nil {
		return err
	}
	ch := make(chan *dbus.Signal, 8)
	conn.Signal(ch)
	defer conn.RemoveSignal(ch)
	s, gnome, ok := readDesktopScheme(conn)
	if ok {
		f(s)
	}
	read()
	for sig := range ch {
		if len(sig.Body) < 3 {
			continue
		}
		ns, _ := sig.Body[0].(string)
		key, _ := sig.Body[1].(string)
		v, isVariant := sig.Body[2].(dbus.Variant)
		if key != portalSchemeKey || !isVariant || (ns != portalAppearance && !(ns == portalGNOME && gnome)) {
			continue
		}
		if s, ok := portalScheme(v); ok {
			f(s)
		}
	}
	return nil
}

// followDesktopScheme has GTK, and so every page WebKitGTK draws, prefer
// the desktop's dark or light: once before the first window if the portal
// answers in time, and on each change after. Its connection is its own,
// so Wails' signals on the shared one aren't held up by it.
func followDesktopScheme() {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return
	}
	first := make(chan struct{})
	go func() {
		defer conn.Close()
		var once sync.Once
		read := func() { once.Do(func() { close(first) }) }
		defer read()
		if err := watchDesktopScheme(conn, gtkPreferDark, read); err != nil {
			log.Println("desktop scheme:", err)
		}
	}()
	// The read is queued for GTK's main loop ahead of the windows (it
	// runs before Wails makes them), so a window opens in the desktop's
	// scheme. Past portalAsk the window opens as GTK has it, and repaints
	// when the answer comes.
	select {
	case <-first:
	case <-time.After(portalAsk):
	}
}
