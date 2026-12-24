//go:build linux && cgo && !gtk3 && !nogui

package gui

/*
#cgo pkg-config: gtk4
#include <gtk/gtk.h>

static void artifact_opacity(void *w, double v) {
	gtk_widget_set_opacity(GTK_WIDGET(w), v);
}

static void artifact_to_back(void *w) {
	GdkSurface *s = gtk_native_get_surface(GTK_NATIVE(w));
	if (s != NULL && GDK_IS_TOPLEVEL(s)) gdk_toplevel_lower(GDK_TOPLEVEL(s));
}
*/
import "C"

import "unsafe"

func setArtifactWindowOpacity(win unsafe.Pointer, opacity float64) {
	if win != nil {
		C.artifact_opacity(win, C.double(opacity))
	}
}

// GTK 4 has no window on every workspace.
func setArtifactWindowAllWorkspaces(unsafe.Pointer, bool) {}

func artifactWindowToBack(win unsafe.Pointer) {
	if win != nil {
		C.artifact_to_back(win)
	}
}
