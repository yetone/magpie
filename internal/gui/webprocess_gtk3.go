//go:build linux && cgo && gtk3 && !nogui

package gui

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>

extern void magpieWebProcessGone(guint id, int reason);
extern void magpieWebViewGone(guint id);

static GtkWidget *gone_find_webview(GtkWidget *w) {
	if (WEBKIT_IS_WEB_VIEW(w)) return w;
	if (!GTK_IS_CONTAINER(w)) return NULL;
	GList *kids = gtk_container_get_children(GTK_CONTAINER(w));
	GtkWidget *found = NULL;
	for (GList *l = kids; l != NULL && found == NULL; l = l->next) found = gone_find_webview(GTK_WIDGET(l->data));
	g_list_free(kids);
	return found;
}

static void gone(WebKitWebView *wv, WebKitWebProcessTerminationReason reason, gpointer id) {
	magpieWebProcessGone(GPOINTER_TO_UINT(id), (int)reason);
}

static void view_gone(GtkWidget *wv, gpointer id) {
	magpieWebViewGone(GPOINTER_TO_UINT(id));
}

// watch_gone connects the window's web view's "web-process-terminated"
// once; 0 when it has no web view.
static int watch_gone(void *w, guint id) {
	GtkWidget *wv = gone_find_webview(GTK_WIDGET(w));
	if (wv == NULL) return 0;
	if (g_object_get_data(G_OBJECT(wv), "magpie-gone") == NULL) {
		g_object_set_data(G_OBJECT(wv), "magpie-gone", wv);
		g_signal_connect(wv, "web-process-terminated", G_CALLBACK(gone), GUINT_TO_POINTER(id));
		g_signal_connect(wv, "destroy", G_CALLBACK(view_gone), GUINT_TO_POINTER(id));
	}
	return 1;
}

// reload_page loads the window's page again, in a new web process if its
// own ended; 0 when it has no web view.
static int reload_page(void *w) {
	GtkWidget *wv = gone_find_webview(GTK_WIDGET(w));
	if (wv == NULL) return 0;
	webkit_web_view_reload(WEBKIT_WEB_VIEW(wv));
	return 1;
}
*/
import "C"

import (
	"errors"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// webProcessGone holds each window's handler for its web process ending, by
// the window's id, until its web view is destroyed (lightweight mode lets a
// window go and makes another).
var webProcessGone sync.Map // uint -> func(int)

// onWebProcessGone has f told why w's web process ended (webkitCrashed and
// the rest), each time it does; on the main thread.
func onWebProcessGone(w *application.WebviewWindow, f func(reason int)) error {
	p := w.NativeWindow()
	if p == nil {
		return errors.New("no window")
	}
	webProcessGone.Store(w.ID(), f)
	if C.watch_gone(p, C.guint(w.ID())) == 0 {
		webProcessGone.Delete(w.ID())
		return errors.New("no web view")
	}
	return nil
}

// reloadWebView loads w's page again, the one it is on, which starts a new
// web process when the old one ended; on the main thread. Wails' Reload
// loads its start page instead.
func reloadWebView(w *application.WebviewWindow) error {
	p := w.NativeWindow()
	if p == nil {
		return errors.New("no window")
	}
	if C.reload_page(p) == 0 {
		return errors.New("no web view")
	}
	return nil
}
