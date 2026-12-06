//go:build linux && cgo && gtk3 && !nogui

package gui

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <stdlib.h>
#ifdef GDK_WINDOWING_WAYLAND
#include <gdk/gdkwayland.h>
#endif

// side_press tells the page which of the mouse's side buttons is down:
// WebKitGTK hands both to it as button 0 (WebEventFactory's buttonForEvent
// knows 1 to 3 only), and backforward.js takes the auxclick that follows as
// this one. Run before WebKit's own handler; the event goes on to it.
static gboolean side_press(GtkWidget *wv, GdkEventButton *e, gpointer data) {
	if (e->type == GDK_BUTTON_PRESS && (e->button == 8 || e->button == 9)) {
		const char *js = e->button == 8 ? "window.magpieSide={b:3,at:performance.now()}" : "window.magpieSide={b:4,at:performance.now()}";
		webkit_web_view_evaluate_javascript(WEBKIT_WEB_VIEW(wv), js, -1, NULL, NULL, NULL, NULL, NULL);
	}
	return FALSE;
}

static GtkWidget *find_webview(GtkWidget *w) {
	if (WEBKIT_IS_WEB_VIEW(w)) return w;
	if (!GTK_IS_CONTAINER(w)) return NULL;
	GList *kids = gtk_container_get_children(GTK_CONTAINER(w));
	GtkWidget *found = NULL;
	for (GList *l = kids; l != NULL && found == NULL; l = l->next) found = find_webview(GTK_WIDGET(l->data));
	g_list_free(kids);
	return found;
}

static void side_buttons(void *w) {
	GtkWidget *wv = find_webview(GTK_WIDGET(w));
	if (wv == NULL || g_object_get_data(G_OBJECT(wv), "magpie-side") != NULL) return;
	g_object_set_data(G_OBJECT(wv), "magpie-side", wv);
	g_signal_connect(wv, "button-press-event", G_CALLBACK(side_press), NULL);
}

static void plain_titlebar(void *w) {
	GtkWidget *bar = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 0);
	gtk_widget_set_no_show_all(bar, TRUE); // kept hidden when the window shows all it holds
	gtk_window_set_titlebar(GTK_WINDOW(w), bar);
}

static void name_window(void *w, char *title) {
	gtk_window_set_title(GTK_WINDOW(w), title);
}

// announce_csd tells KWin the window draws its own frame. GTK 3 tells it
// the opposite for an undecorated window on each realize, and KWin then
// draws its title bar on it.
static void announce_csd(GtkWidget *w, gpointer data) {
#if defined(GDK_WINDOWING_WAYLAND) && GTK_CHECK_VERSION(3, 24, 0)
	GdkWindow *g = gtk_widget_get_window(w);
	if (g != NULL && GDK_IS_WAYLAND_WINDOW(g))
		gdk_wayland_window_announce_csd(g);
#endif
}

static void own_frame(void *w) {
	g_signal_connect_after(w, "realize", G_CALLBACK(announce_csd), NULL);
	if (gtk_widget_get_realized(GTK_WIDGET(w)))
		announce_csd(GTK_WIDGET(w), NULL);
}
*/
import "C"

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// plainTitlebar takes the system's title bar off a window whose page has a
// header of its own. GNOME draws one over it, the name and a close button
// stacked on the tabs; frameless, the window would lose its shadow, rounded
// corners and the edges it is resized by. A hidden widget as its titlebar
// keeps the shadow and the edges and shows no bar: the page's header drags
// it, and has the close button. The corners stay square: GTK 3 rounds only
// a title bar it draws, and doesn't clip the page to the window's corners.
// The main window's page is also told which side button the mouse pressed
// (side_buttons), which WebKitGTK doesn't tell it, for its Back and
// Forward (backforward.js).
func plainTitlebar(w *application.WebviewWindow) {
	application.InvokeSync(func() {
		if p := w.NativeWindow(); p != nil {
			C.plain_titlebar(p)
			C.side_buttons(p)
		}
	})
}

// nameWindow gives a frameless window a title, which Wails leaves unset on
// one; Hyprland tells the panel from the main window by it.
func nameWindow(w *application.WebviewWindow, title string) {
	application.InvokeSync(func() {
		if p := w.NativeWindow(); p != nil {
			t := C.CString(title)
			C.name_window(p, t)
			C.free(unsafe.Pointer(t))
		}
	})
}

// ownFrame keeps a frameless window frameless on KDE Plasma's Wayland
// session (#1283). GTK 3 asks KWin's decoration protocol for a server-drawn
// frame on any window without client-side decorations, an undecorated one
// too, so KWin put its title bar, with a close button, on the quick panel.
// The main window has none since plainTitlebar makes it client-decorated.
// Compositors without that protocol (GNOME, Hyprland) and X11 don't see it.
func ownFrame(w *application.WebviewWindow) {
	application.InvokeSync(func() {
		if p := w.NativeWindow(); p != nil {
			C.own_frame(p)
		}
	})
}
