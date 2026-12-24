package gui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestPhase23LinuxDragAndDockIconHelpers(t *testing.T) {
	// Drag / no-drag hit-testing shared by Windows, GTK3, and GTK4.
	regs := parseDragRects([]map[string]any{
		{"x": 0, "y": 0, "width": 600, "height": 40, "draggable": true},
		{"x": 520, "y": 4, "width": 72, "height": 32, "draggable": false},
		{"x": 10, "y": 10, "width": 0, "height": 20, "draggable": true},
	})
	if len(regs) != 2 {
		t.Fatalf("expected 2 valid rects, got %d", len(regs))
	}
	if !hitTestDragRegion(100, 20, regs) {
		t.Fatal("point inside titlebar drag rect should be draggable")
	}
	if hitTestDragRegion(540, 20, regs) {
		t.Fatal("point inside no-drag button rect must NOT be draggable")
	}
	if hitTestDragRegion(100, 60, regs) {
		t.Fatal("point below titlebar must NOT be draggable")
	}

	// PNG validation and XDG hicolor dock icon persistence.
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.Set(0, 0, color.RGBA{R: 10, G: 132, B: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	if !isPNGBytes(buf.Bytes()) {
		t.Fatal("expected valid PNG to pass isPNGBytes")
	}
	if isPNGBytes([]byte("<html>not a png</html>")) {
		t.Fatal("spoofed HTML must fail isPNGBytes")
	}

	xdg := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdg)
	name, err := writeLinuxThemeDockIcon(buf.Bytes())
	if err != nil || name != "magpie-artifact" {
		t.Fatalf("writeLinuxThemeDockIcon: name=%q err=%v", name, err)
	}
	iconFile := filepath.Join(xdg, "icons", "hicolor", "256x256", "apps", "magpie-artifact.png")
	st, err := os.Stat(iconFile)
	if err != nil || st.Size() != int64(buf.Len()) {
		t.Fatalf("expected written icon file at %s: st=%v err=%v", iconFile, st, err)
	}

	// Invalid bytes rejected cleanly.
	if _, err := writeLinuxThemeDockIcon([]byte("bad")); err == nil {
		t.Fatal("expected invalid icon bytes to fail")
	}

	// Empty bytes restore default icon and remove custom file.
	resetName, err := writeLinuxThemeDockIcon(nil)
	if err != nil || resetName != "magpie" {
		t.Fatalf("reset dock icon: name=%q err=%v", resetName, err)
	}
	if _, err := os.Stat(iconFile); !os.IsNotExist(err) {
		t.Fatalf("expected custom icon removed after reset, err=%v", err)
	}
}
