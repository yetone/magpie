//go:build linux && !nogui

package gui

import (
	"fmt"
	"image"
	"image/color"
	"log"
	"os"
	"reflect"
	"strings"
	"time"
	"unsafe"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// setTrayTip puts the tooltip on the tray's StatusNotifierItem. Wails
// (v3.0.0-beta.24) leaves SetTooltip on Linux a no-op ("TBD"): the item's
// ToolTip stays the "magpie" it was made with and no NewToolTip is sent, so
// a bar never had the quotas to show (atie on Discord: Omarchy's bar showed
// none on hover with 菜单栏显示额度 on). This sets the property Wails
// exported, through its own prop.Properties (which keeps the (sa(iiay)ss)
// type), and sends NewToolTip from the same connection: waybar reads ToolTip
// again only on that signal, Quickshell on it or PropertiesChanged.
func setTrayTip(tray *application.SystemTray, tip string) bool {
	props := trayProps(tray)
	if props == nil {
		return false
	}
	v := struct {
		V0 string           // icon name
		V1 []application.PX // icon pixmaps
		V2 string           // title: what Omarchy's bar shows, and waybar
		V3 string           // description: waybar only, under the title
	}{V2: sniTip(tip), V1: []application.PX{}}
	if err := props.Set("org.kde.StatusNotifierItem", "ToolTip", dbus.MakeVariant(v)); err != nil {
		log.Println("tray: tooltip:", err)
		return false
	}
	conn, err := dbus.SessionBus() // the connection Wails' tray is on
	if err != nil {
		return false
	}
	if err := conn.Emit("/StatusNotifierItem", "org.kde.StatusNotifierItem.NewToolTip"); err != nil {
		log.Println("tray: tooltip signal:", err)
	}
	return true
}

// trayProps is the item's exported properties inside Wails' Linux tray
// (SystemTray.impl.props), nil once a Wails version keeps them elsewhere.
func trayProps(tray *application.SystemTray) (props *prop.Properties) {
	defer func() {
		if recover() != nil {
			props = nil
		}
	}()
	if tray == nil {
		return nil
	}
	impl := trayImpl(reflect.ValueOf(tray).Elem())
	if !impl.IsValid() {
		return nil
	}
	f := impl.FieldByName("props")
	if !f.IsValid() || f.Type() != reflect.TypeOf((*prop.Properties)(nil)) {
		return nil
	}
	return *(**prop.Properties)(unsafe.Pointer(f.UnsafeAddr()))
}

// trayClick is where the tray host said the icon was clicked, across its
// bar: Wails' Linux tray keeps Activate(x, y)'s coordinates
// (SystemTray.impl.lastClickX) and passes the click handler none. ok is
// false when they aren't there to read.
func trayClick(tray *application.SystemTray) (x int, ok bool) {
	if tray == nil {
		return 0, false
	}
	return clickIn(reflect.ValueOf(tray).Elem())
}

// setTrayPassive takes the tray's StatusNotifierItem out of the bar's tray
// (Status "Passive") while magpie's icon is in Omarchy's bar as its widget,
// and puts it back ("Active") when it isn't. Omarchy's tray and waybar's both
// leave a Passive item out. Wails exports Status read-only and has no Hide
// on Linux, so it is set through Wails' own properties, as the tooltip is,
// and NewStatus is sent for the hosts that read it again only on that.
func setTrayPassive(tray *application.SystemTray, passive bool) (ok bool) {
	props := trayProps(tray)
	if props == nil {
		return false
	}
	status := "Active"
	if passive {
		status = "Passive"
	}
	defer func() {
		if r := recover(); r != nil {
			log.Println("tray: status:", r)
			ok = false
		}
	}()
	props.SetMust("org.kde.StatusNotifierItem", "Status", status)
	conn, err := dbus.SessionBus() // the connection Wails' tray is on
	if err != nil {
		return false
	}
	if err := conn.Emit("/StatusNotifierItem", "org.kde.StatusNotifierItem.NewStatus", status); err != nil {
		log.Println("tray: status signal:", err)
	}
	return true
}

// traySchemeLight says whether the desktop prefers a light colour scheme,
// as xdg-desktop-portal's Settings has it; false for dark, for no
// preference, and when there is no portal to ask.
func traySchemeLight() bool {
	conn, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	obj := conn.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop")
	var v dbus.Variant
	if err := obj.Call("org.freedesktop.portal.Settings.Read", 0, "org.freedesktop.appearance", "color-scheme").Store(&v); err != nil {
		return false
	}
	return portalLight(v)
}

// watchTrayScheme calls f with the new preference each time the desktop's
// colour scheme changes (the portal's SettingChanged), on a connection of
// its own so Wails' signals on the shared one aren't held up by it.
func watchTrayScheme(f func(light bool)) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return
	}
	if err := conn.AddMatchSignal(
		dbus.WithMatchObjectPath("/org/freedesktop/portal/desktop"),
		dbus.WithMatchInterface("org.freedesktop.portal.Settings"),
		dbus.WithMatchMember("SettingChanged"),
	); err != nil {
		conn.Close()
		return
	}
	ch := make(chan *dbus.Signal, 8)
	conn.Signal(ch)
	for s := range ch {
		if len(s.Body) < 3 {
			continue
		}
		ns, _ := s.Body[0].(string)
		key, _ := s.Body[1].(string)
		v, ok := s.Body[2].(dbus.Variant)
		if ns == "org.freedesktop.appearance" && key == "color-scheme" && ok {
			f(portalLight(v))
		}
	}
}

// setTrayBirds puts the bird at every size it is drawn for (trayLinux) in
// the item's IconPixmap, in the colour for the desktop's scheme, and sends
// NewIcon. Wails (v3.0.0-beta.24) sends one pixmap, the icon it was given,
// and the host scales it: GNOME's AppIndicator takes the smallest pixmap of
// 16px a scale or more, Quickshell the smallest that fits and KDE the
// nearest, so each gets the size hinted for it; XFCE and waybar take the
// largest and scale it down, as before. Those hosts read the colour
// straight, as KDE's own does: Wails sent it premultiplied, which dimmed
// every soft edge. swaybar reads it premultiplied (trayHostsPremultiply),
// so it gets it so. false until the tray is up.
func setTrayBirds(tray *application.SystemTray, light bool) (ok bool) {
	props := trayProps(tray)
	if props == nil {
		return false
	}
	premul := trayHostsPremultiply()
	var px []application.PX
	for _, b := range linuxTrayBirds(linuxTrayColour(light)) {
		px = append(px, trayPixmap(b, premul))
	}
	if len(px) == 0 {
		return false
	}
	defer func() {
		if r := recover(); r != nil {
			log.Println("tray: icon:", r)
			ok = false
		}
	}()
	props.SetMust("org.kde.StatusNotifierItem", "IconPixmap", px)
	conn, err := dbus.SessionBus() // the connection Wails' tray is on
	if err != nil {
		return false
	}
	if err := conn.Emit("/StatusNotifierItem", "org.kde.StatusNotifierItem.NewIcon"); err != nil {
		log.Println("tray: icon signal:", err)
	}
	return true
}

// trayPixmap is an image as a StatusNotifierItem pixmap: ARGB32 in
// network byte order, the colour straight, or premultiplied for a host
// that reads it so. A pixel with no alpha has no colour either way:
// swaybar hands the bytes to cairo as they are, and a transparent pixel
// that kept the bird's white painted white over the bar, so the whole
// square was white (thanh_thi56364 on X, sway with i3status-rs).
func trayPixmap(img *image.NRGBA, premul bool) application.PX {
	b := img.Bounds()
	pix := make([]byte, 0, b.Dx()*b.Dy()*4)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.NRGBAAt(x, y)
			switch {
			case c.A == 0:
				c = color.NRGBA{}
			case premul:
				c.R, c.G, c.B = mulAlpha(c.R, c.A), mulAlpha(c.G, c.A), mulAlpha(c.B, c.A)
			}
			pix = append(pix, c.A, c.R, c.G, c.B)
		}
	}
	return application.PX{W: b.Dx(), H: b.Dy(), Pix: pix}
}

// mulAlpha is v premultiplied by a, rounded.
func mulAlpha(v, a uint8) uint8 {
	return uint8((uint(v)*uint(a) + 127) / 255)
}

// premultipliedHosts are the tray hosts, by process name, that read an
// item's pixmap as premultiplied: swaybar makes a CAIRO_FORMAT_ARGB32
// surface of the bytes as they come (swaybar/tray/item.c reload_sni, sway
// 1.9 to 1.12) and draws it OVER the bar. Every other host the bird is
// drawn for (GNOME's AppIndicator, KDE, XFCE, waybar, Quickshell) reads it
// straight.
var premultipliedHosts = map[string]bool{"swaybar": true}

// trayHostsPremultiply says whether every StatusNotifierHost on the
// session bus reads pixmaps premultiplied (hostsPremultiply); false with
// none, or when one can't be told.
func trayHostsPremultiply() bool {
	conn, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	var names []string
	if conn.BusObject().Call("org.freedesktop.DBus.ListNames", 0).Store(&names) != nil {
		return false
	}
	var comms []string
	for _, n := range names {
		if !trayHostName(n) {
			continue
		}
		var pid uint32
		if conn.BusObject().Call("org.freedesktop.DBus.GetConnectionUnixProcessID", 0, n).Store(&pid) != nil {
			comms = append(comms, "") // unknown: read straight
			continue
		}
		b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
		comms = append(comms, strings.TrimSpace(string(b)))
	}
	return hostsPremultiply(comms)
}

// hostsPremultiply says whether the hosts named (by process) all read
// pixmaps premultiplied: one IconPixmap is read by every host, and a
// straight one is what the others are drawn right from. With swaybar
// beside a straight host, swaybar gets straight colour too: its soft edges
// come out at the bird's full colour, but its transparent pixels stay
// clear (trayPixmap).
func hostsPremultiply(comms []string) bool {
	for _, c := range comms {
		if !premultipliedHosts[c] {
			return false
		}
	}
	return len(comms) > 0
}

// trayHostName says whether a bus name is a StatusNotifierHost's, as
// hosts name themselves (org.kde. or org.freedesktop.
// StatusNotifierHost-<pid>).
func trayHostName(n string) bool {
	return strings.HasPrefix(n, "org.kde.StatusNotifierHost-") ||
		strings.HasPrefix(n, "org.freedesktop.StatusNotifierHost-")
}

// watchTrayHosts calls f each time a StatusNotifierHost comes or goes
// (NameOwnerChanged), on a connection of its own as watchTrayScheme's: a
// swaybar started after magpie, or a bar swapped for another, gets the
// pixmap it reads.
func watchTrayHosts(f func()) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return
	}
	if err := conn.AddMatchSignal(
		dbus.WithMatchSender("org.freedesktop.DBus"),
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
	); err != nil {
		conn.Close()
		return
	}
	ch := make(chan *dbus.Signal, 16)
	conn.Signal(ch)
	for s := range ch {
		if len(s.Body) < 1 {
			continue
		}
		if n, _ := s.Body[0].(string); trayHostName(n) {
			f()
		}
	}
}

// keepTrayBirds gives the tray every size of the bird (setTrayBirds) once
// it is up, a moment after the app has started, as dropTrayName waits for
// it, in the colour for the scheme the desktop prefers by then, and again
// each time a tray host comes or goes (watchTrayHosts).
func keepTrayBirds(tray *application.SystemTray) {
	for range 120 {
		if setTrayBirds(tray, traySchemeLight()) {
			go watchTrayHosts(func() { setTrayBirds(tray, traySchemeLight()) })
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}
