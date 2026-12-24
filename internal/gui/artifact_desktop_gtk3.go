//go:build linux && cgo && gtk3 && !nogui

package gui

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <stdlib.h>

typedef struct {
	int x, y, w, h, draggable;
} mp_gtk3_drag_rect;

typedef struct {
	int count;
	mp_gtk3_drag_rect rects[];
} mp_gtk3_drag_list;

static int mp_gtk3_point_in_drag(mp_gtk3_drag_list *list, double x, double y) {
	if (!list || list->count <= 0) return 0;
	int ix = (int)x, iy = (int)y;
	int in_drag = 0;
	for (int i = 0; i < list->count; i++) {
		mp_gtk3_drag_rect *r = &list->rects[i];
		if (ix >= r->x && ix < r->x + r->w && iy >= r->y && iy < r->y + r->h) {
			if (!r->draggable) return 0;
			in_drag = 1;
		}
	}
	return in_drag;
}

static gboolean mp_gtk3_button_press(GtkWidget *widget, GdkEventButton *ev, gpointer user_data) {
	(void)user_data;
	if (!ev || ev->type != GDK_BUTTON_PRESS || ev->button != 1) return FALSE;
	mp_gtk3_drag_list *list = (mp_gtk3_drag_list *)g_object_get_data(G_OBJECT(widget), "mp-drag-rects");
	if (!mp_gtk3_point_in_drag(list, ev->x, ev->y)) return FALSE;
	gtk_window_begin_move_drag(GTK_WINDOW(widget), (gint)ev->button, (gint)ev->x_root, (gint)ev->y_root, ev->time);
	return TRUE;
}

static void artifact_gtk3_set_drag_regions(void *w, const mp_gtk3_drag_rect *rects, int count) {
	if (!w) return;
	if (!rects || count <= 0) {
		g_object_set_data(G_OBJECT(w), "mp-drag-rects", NULL);
		return;
	}
	mp_gtk3_drag_list *list = (mp_gtk3_drag_list *)g_malloc(sizeof(mp_gtk3_drag_list) + sizeof(mp_gtk3_drag_rect) * (size_t)count);
	list->count = count;
	for (int i = 0; i < count; i++) list->rects[i] = rects[i];
	g_object_set_data_full(G_OBJECT(w), "mp-drag-rects", list, g_free);
	if (!g_object_get_data(G_OBJECT(w), "mp-drag-hooked")) {
		g_object_set_data(G_OBJECT(w), "mp-drag-hooked", GINT_TO_POINTER(1));
		gtk_widget_add_events(GTK_WIDGET(w), GDK_BUTTON_PRESS_MASK);
		g_signal_connect(G_OBJECT(w), "button-press-event", G_CALLBACK(mp_gtk3_button_press), NULL);
	}
}

static void artifact_gtk3_clear_drag_regions(void *w) {
	if (w) g_object_set_data(G_OBJECT(w), "mp-drag-rects", NULL);
}

static int artifact_gtk3_set_default_icon(const unsigned char *bytes, size_t len) {
	if (!bytes || len == 0) {
		gtk_window_set_default_icon_list(NULL);
		return 1;
	}
	GdkPixbufLoader *loader = gdk_pixbuf_loader_new();
	if (!loader) return 0;
	GError *err = NULL;
	gboolean ok = gdk_pixbuf_loader_write(loader, (const guchar *)bytes, (gsize)len, &err);
	if (err) { g_error_free(err); err = NULL; }
	gboolean closed = gdk_pixbuf_loader_close(loader, &err);
	if (err) { g_error_free(err); err = NULL; }
	int applied = 0;
	if (ok && closed) {
		GdkPixbuf *pb = gdk_pixbuf_loader_get_pixbuf(loader);
		if (pb) {
			gtk_window_set_default_icon(pb);
			applied = 1;
		}
	}
	g_object_unref(loader);
	return applied;
}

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

import (
	"fmt"
	"unsafe"
)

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

func setArtifactWindowDragRegions(win unsafe.Pointer, regs []map[string]any) {
	if win == nil {
		return
	}
	parsed := parseDragRects(regs)
	if len(parsed) == 0 {
		C.artifact_gtk3_clear_drag_regions(win)
		return
	}
	crects := make([]C.mp_gtk3_drag_rect, len(parsed))
	for i, r := range parsed {
		drag := C.int(0)
		if r.Draggable {
			drag = 1
		}
		crects[i] = C.mp_gtk3_drag_rect{
			x: C.int(r.X), y: C.int(r.Y), w: C.int(r.Width), h: C.int(r.Height), draggable: drag,
		}
	}
	C.artifact_gtk3_set_drag_regions(win, &crects[0], C.int(len(crects)))
}

func clearArtifactWindowDragRegions(win unsafe.Pointer) {
	if win != nil {
		C.artifact_gtk3_clear_drag_regions(win)
	}
}

func nativeSetDockIcon(pngBytes []byte) error {
	if len(pngBytes) == 0 {
		C.artifact_gtk3_set_default_icon(nil, 0)
		return nil
	}
	if !isPNGBytes(pngBytes) {
		return fmt.Errorf("invalid PNG icon data")
	}
	if C.artifact_gtk3_set_default_icon((*C.uchar)(unsafe.Pointer(&pngBytes[0])), C.size_t(len(pngBytes))) == 0 {
		return fmt.Errorf("failed to decode GTK3 dock icon")
	}
	return nil
}
