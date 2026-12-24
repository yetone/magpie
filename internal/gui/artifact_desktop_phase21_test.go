package gui

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestPhase21DragRegionHitTest(t *testing.T) {
	regs := parseDragRects([]map[string]any{
		{"x": 0, "y": 0, "width": 800, "height": 40, "draggable": true},
		{"x": 740, "y": 4, "width": 50, "height": 32, "draggable": false},
	})
	if !hitTestDragRegion(100, 20, regs) {
		t.Fatal("expected titlebar drag region hit at (100,20)")
	}
	if hitTestDragRegion(760, 20, regs) {
		t.Fatal("expected no-drag button inside titlebar at (760,20) to exclude drag")
	}
	if hitTestDragRegion(100, 80, regs) {
		t.Fatal("expected point outside drag region at (100,80) to return false")
	}
}

func TestPhase21X11OpacityAndPortalAccelerator(t *testing.T) {
	if got := x11OpacityCardinal(0); got != 0 {
		t.Fatalf("opacity 0: got %#x", got)
	}
	if got := x11OpacityCardinal(1); got != 0xffffffff {
		t.Fatalf("opacity 1: got %#x", got)
	}
	if got := x11OpacityCardinal(0.5); got < 0x7f000000 || got > 0x81000000 {
		t.Fatalf("opacity 0.5 out of range: %#x", got)
	}

	if trig, ok := formatPortalAccelerator("CommandOrControl+Shift+K"); !ok || trig != "<Control><Shift>k" {
		t.Fatalf("expected <Control><Shift>k, got %q ok=%v", trig, ok)
	}
	if trig, ok := formatPortalAccelerator("F5"); !ok || trig != "f5" {
		t.Fatalf("expected f5, got %q ok=%v", trig, ok)
	}
	if _, ok := formatPortalAccelerator("K"); ok {
		t.Fatal("bare printable key without modifier must be refused")
	}
}

func TestPhase21BuildICOFromPNG(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	img.Set(0, 0, color.NRGBA{R: 10, G: 132, B: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	ico, w, h, err := buildICOFromPNG(buf.Bytes())
	if err != nil {
		t.Fatalf("buildICOFromPNG failed: %v", err)
	}
	if w != 16 || h != 16 {
		t.Fatalf("expected 16x16, got %dx%d", w, h)
	}
	if len(ico) != 22+buf.Len() {
		t.Fatalf("unexpected ICO size %d", len(ico))
	}
	if binary.LittleEndian.Uint16(ico[2:4]) != 1 || binary.LittleEndian.Uint16(ico[4:6]) != 1 {
		t.Fatalf("invalid ICO header: %x", ico[:6])
	}
	if _, _, _, err := buildICOFromPNG([]byte("not a png")); err == nil {
		t.Fatal("expected error for invalid PNG bytes")
	}
}
