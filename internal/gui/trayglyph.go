//go:build !nogui

package gui

import (
	"bytes"
	"embed"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"sort"

	"github.com/godbus/dbus/v5"
)

// A Linux bar's tray icon is the menu bar's bird alone, in one colour on
// transparency, as the icons beside it are (ylorn on Discord): the app's
// own icon, a coloured bird on a white tile, stood out in a row of them, and
// a bar that tints its icons to the theme by their alpha made the tile a
// solid block. A bar that doesn't tint shows the colour given: light, as
// most bars are dark, unless the desktop prefers light (traySchemeLight).
var (
	trayGlyphLight = color.NRGBA{0xff, 0xff, 0xff, 0xff}
	trayGlyphDark  = color.NRGBA{0x1f, 0x1f, 0x1f, 0xff}
)

// trayGlyph is trayIcon, the bird's silhouette (a black glyph on
// transparency), in c: each pixel keeps the glyph's alpha. trayIcon itself
// when it can't be read, which is still a silhouette.
func trayGlyph(c color.NRGBA) []byte {
	return tintedPNG(trayIcon, c)
}

// tintedPNG is the glyph png in c, png itself when it can't be read.
func tintedPNG(glyph []byte, c color.NRGBA) []byte {
	src, err := png.Decode(bytes.NewReader(glyph))
	if err != nil {
		return glyph
	}
	var buf bytes.Buffer
	if png.Encode(&buf, tinted(src, c)) != nil {
		return glyph
	}
	return buf.Bytes()
}

// tinted is a glyph in c: each pixel keeps the glyph's alpha.
func tinted(src image.Image, c color.NRGBA) *image.NRGBA {
	b := src.Bounds()
	out := image.NewNRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			a := color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA).A
			out.SetNRGBA(x, y, color.NRGBA{c.R, c.G, c.B, uint8(uint(a) * uint(c.A) / 0xff)})
		}
	}
	return out
}

// trayLinux is the Linux tray's bird at each size a bar draws it at,
// hinted for that size (build/icon/gen.go tray-linux): the belly's ring a
// pixel wide at least and on the pixel grid. Scaled down from the Mac's
// 44px bird, the ring was a quarter of a pixel at GNOME's 16 and vanished
// (everyxlol on X: 低分屏 GNOME 下托盘图标中喜鹊肚子那里的细线直接没了).
//
//go:embed traylinux/*.png
var trayLinux embed.FS

// linuxTrayBirds is trayLinux's birds in c, smallest first.
func linuxTrayBirds(c color.NRGBA) []*image.NRGBA {
	names, _ := fs.Glob(trayLinux, "traylinux/*.png")
	var out []*image.NRGBA
	for _, n := range names {
		b, err := trayLinux.ReadFile(n)
		if err != nil {
			continue
		}
		src, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			continue
		}
		out = append(out, tinted(src, c))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Bounds().Dx() < out[j].Bounds().Dx() })
	return out
}

// trayIconFor is the tray's icon on goos, and whether it is a template
// image the system tints (the Mac's menu bar): the bird alone on the Mac
// and Linux (linuxTrayIcon, light saying the desktop prefers a light
// scheme), the app's coloured icon in Windows' tray, which shows apps' own.
func trayIconFor(goos string, light bool) (icon []byte, template bool) {
	switch goos {
	case "darwin":
		return trayIcon, true
	case "linux":
		return linuxTrayIcon(light), false
	}
	return winTrayIcon, false
}

// linuxTrayIcon is the glyph for a desktop whose colour scheme preference
// (the portal's org.freedesktop.appearance color-scheme) is light or not:
// dark only where light is asked for; "no preference" or one that can't be
// read is light, the bars of GNOME, Omarchy and waybar's own style being
// dark. It is the largest of trayLinux's birds, the one icon Wails hands
// the bar until setTrayBirds has given it every size.
func linuxTrayIcon(light bool) []byte {
	c := linuxTrayColour(light)
	names, _ := fs.Glob(trayLinux, "traylinux/bird-64.png")
	if len(names) == 1 {
		if b, err := trayLinux.ReadFile(names[0]); err == nil {
			return tintedPNG(b, c)
		}
	}
	return trayGlyph(c)
}

// linuxTrayColour is the bird's colour on a desktop that prefers a light
// scheme or not (linuxTrayIcon).
func linuxTrayColour(light bool) color.NRGBA {
	if light {
		return trayGlyphDark
	}
	return trayGlyphLight
}

// portalLight reads the portal's color-scheme value as linuxTrayIcon takes
// it: light only for 2 (prefer light). Settings.Read wraps the value in a
// second variant and ReadOne and SettingChanged don't, so either is
// unwrapped; anything else is no preference.
func portalLight(v dbus.Variant) bool {
	for range 2 {
		if in, ok := v.Value().(dbus.Variant); ok {
			v = in
		}
	}
	n, ok := v.Value().(uint32)
	return ok && n == 2
}
