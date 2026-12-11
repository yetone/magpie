// desktopscheme_gtk3.h: GTK's dark preference set to the desktop's, in C
// so that the native probe in testdata compiles the same code the app runs.
#include <gtk/gtk.h>

// magpie_prefer_dark sets gtk-application-prefer-dark-theme for scheme, the
// settings portal's color-scheme: 1 dark, 2 light, 0 (no preference) the
// value GTK had before magpie first set it, from the user's settings.ini or
// XSETTINGS. WebKitGTK listens to the setting and repaints its pages'
// prefers-color-scheme. Returns -1 when GTK has no display, 0 when the
// setting was as wanted already, 1 when it was set.
static int magpie_prefer_dark(int scheme) {
	static gboolean have_own = FALSE, own = FALSE;
	if (!gtk_init_check(NULL, NULL))
		return -1;
	GtkSettings *s = gtk_settings_get_default();
	if (s == NULL)
		return -1;
	gboolean now = FALSE;
	g_object_get(s, "gtk-application-prefer-dark-theme", &now, NULL);
	if (!have_own) {
		own = now;
		have_own = TRUE;
	}
	gboolean want = scheme == 1 ? TRUE : scheme == 2 ? FALSE : own;
	if (now == want)
		return 0;
	g_object_set(s, "gtk-application-prefer-dark-theme", want, NULL);
	return 1;
}

static gboolean magpie_prefer_dark_idle(gpointer data) {
	magpie_prefer_dark(GPOINTER_TO_INT(data));
	return G_SOURCE_REMOVE;
}

// magpie_prefer_dark_later runs magpie_prefer_dark on GTK's main loop, from
// any thread: ahead of Wails' windows when it is queued before they are
// made (G_PRIORITY_HIGH, as magpie_font_dpi_first).
static void magpie_prefer_dark_later(int scheme) {
	g_idle_add_full(G_PRIORITY_HIGH, magpie_prefer_dark_idle, GINT_TO_POINTER(scheme), NULL);
}
