//go:build linux && cgo && !gtk3 && !nogui

package gui

/*
#cgo pkg-config: gtk4
#include <gtk/gtk.h>
#include <stdlib.h>

typedef struct {
	int x, y, w, h, draggable;
} mp_gtk4_drag_rect;

typedef struct {
	int count;
	mp_gtk4_drag_rect rects[];
} mp_gtk4_drag_list;

static int mp_gtk4_point_in_drag(mp_gtk4_drag_list *list, double x, double y) {
	if (!list || list->count <= 0) return 0;
	int ix = (int)x, iy = (int)y;
	int in_drag = 0;
	for (int i = 0; i < list->count; i++) {
		mp_gtk4_drag_rect *r = &list->rects[i];
		if (ix >= r->x && ix < r->x + r->w && iy >= r->y && iy < r->y + r->h) {
			if (!r->draggable) return 0;
			in_drag = 1;
		}
	}
	return in_drag;
}

static void mp_gtk4_drag_pressed(GtkGestureClick *gesture, gint n_press, gdouble x, gdouble y, gpointer user_data) {
	(void)n_press;
	GtkWidget *widget = GTK_WIDGET(user_data);
	if (!widget) return;
	mp_gtk4_drag_list *list = (mp_gtk4_drag_list *)g_object_get_data(G_OBJECT(widget), "mp-drag-rects");
	if (!mp_gtk4_point_in_drag(list, x, y)) return;
	GdkSurface *surf = gtk_native_get_surface(GTK_NATIVE(widget));
	if (!surf || !GDK_IS_TOPLEVEL(surf)) return;
	GdkEvent *ev = gtk_gesture_get_last_event(GTK_GESTURE(gesture), gtk_gesture_get_last_updated_sequence(GTK_GESTURE(gesture)));
	if (!ev) return;
	GdkDevice *dev = gdk_event_get_device(ev);
	guint32 ts = gdk_event_get_time(ev);
	if (dev) gdk_toplevel_begin_move(GDK_TOPLEVEL(surf), dev, 1, x, y, ts);
}

static void artifact_gtk4_set_drag_regions(void *w, const mp_gtk4_drag_rect *rects, int count) {
	if (!w) return;
	if (!rects || count <= 0) {
		g_object_set_data(G_OBJECT(w), "mp-drag-rects", NULL);
		return;
	}
	mp_gtk4_drag_list *list = (mp_gtk4_drag_list *)g_malloc(sizeof(mp_gtk4_drag_list) + sizeof(mp_gtk4_drag_rect) * (size_t)count);
	list->count = count;
	for (int i = 0; i < count; i++) list->rects[i] = rects[i];
	g_object_set_data_full(G_OBJECT(w), "mp-drag-rects", list, g_free);
	if (!g_object_get_data(G_OBJECT(w), "mp-drag-hooked")) {
		g_object_set_data(G_OBJECT(w), "mp-drag-hooked", GINT_TO_POINTER(1));
		GtkGesture *g = gtk_gesture_click_new();
		gtk_gesture_single_set_button(GTK_GESTURE_SINGLE(g), 1);
		gtk_event_controller_set_propagation_phase(GTK_EVENT_CONTROLLER(g), GTK_PHASE_CAPTURE);
		g_signal_connect(g, "pressed", G_CALLBACK(mp_gtk4_drag_pressed), w);
		gtk_widget_add_controller(GTK_WIDGET(w), GTK_EVENT_CONTROLLER(g));
	}
}

static void artifact_gtk4_clear_drag_regions(void *w) {
	if (w) g_object_set_data(G_OBJECT(w), "mp-drag-rects", NULL);
}

static void artifact_gtk4_set_default_icon_name(const char *name) {
	gtk_window_set_default_icon_name(name);
}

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

func setArtifactWindowDragRegions(win unsafe.Pointer, regs []map[string]any) {
	if win == nil {
		return
	}
	parsed := parseDragRects(regs)
	if len(parsed) == 0 {
		C.artifact_gtk4_clear_drag_regions(win)
		return
	}
	crects := make([]C.mp_gtk4_drag_rect, len(parsed))
	for i, r := range parsed {
		drag := C.int(0)
		if r.Draggable {
			drag = 1
		}
		crects[i] = C.mp_gtk4_drag_rect{
			x: C.int(r.X), y: C.int(r.Y), w: C.int(r.Width), h: C.int(r.Height), draggable: drag,
		}
	}
	C.artifact_gtk4_set_drag_regions(win, &crects[0], C.int(len(crects)))
}

func clearArtifactWindowDragRegions(win unsafe.Pointer) {
	if win != nil {
		C.artifact_gtk4_clear_drag_regions(win)
	}
}

func nativeSetDockIcon(pngBytes []byte) error {
	name, err := writeLinuxThemeDockIcon(pngBytes)
	if err != nil {
		return err
	}
	cs := C.CString(name)
	defer C.free(unsafe.Pointer(cs))
	C.artifact_gtk4_set_default_icon_name(cs)
	return nil
}
