//go:build linux && cgo && gtk3 && !nogui

package gui

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>

static void artifact_opacity(void *w, double v) {
	gtk_widget_set_opacity(GTK_WIDGET(w), v);
}

static void artifact_everywhere(void *w, int on) {
	if (on) gtk_window_stick(GTK_WINDOW(w));
	else gtk_window_unstick(GTK_WINDOW(w));
}

static void artifact_to_back(void *w) {
	GdkWindow *g = gtk_widget_get_window(GTK_WIDGET(w));
	if (g != NULL) gdk_window_lower(g);
}
*/
import "C"

import "unsafe"

func setArtifactWindowOpacity(win unsafe.Pointer, opacity float64) {
	if win != nil {
		C.artifact_opacity(win, C.double(opacity))
	}
}

func setArtifactWindowAllWorkspaces(win unsafe.Pointer, on bool) {
	if win == nil {
		return
	}
	flag := C.int(0)
	if on {
		flag = 1
	}
	C.artifact_everywhere(win, flag)
}

func artifactWindowToBack(win unsafe.Pointer) {
	if win != nil {
		C.artifact_to_back(win)
	}
}
