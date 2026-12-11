// desktopscheme_probe opens a GTK 3 window with a WebKitGTK page and, for
// each argument "scheme:want" in turn, has GTK prefer that scheme (the
// settings portal's color-scheme: 0 none, 1 dark, 2 light) and waits up to
// five seconds for the page's prefers-color-scheme to read want ("dark" or
// "light"). It prints what the page read at each step. Built with
// -DMAGPIE_PREFER_DARK it runs magpie's code (desktopscheme_gtk3.h); without
// it, GTK is left as it was, as before magpie set it.
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#ifdef MAGPIE_PREFER_DARK
#include "desktopscheme_gtk3.h"
#endif

static GMainLoop *loop;
static WebKitWebView *view;
static char **steps;
static int nsteps, step, tries;
static char seen[16];

static void next_step(void);

static gboolean ask_again(gpointer data);

static void read_scheme(GObject *v, GAsyncResult *res, gpointer data) {
	GError *err = NULL;
	JSCValue *r = webkit_web_view_evaluate_javascript_finish(WEBKIT_WEB_VIEW(v), res, &err);
	if (r == NULL) {
		fprintf(stderr, "js: %s\n", err ? err->message : "no result");
		g_main_loop_quit(loop);
		return;
	}
	char *s = jsc_value_to_string(r);
	g_snprintf(seen, sizeof seen, "%s", s);
	g_free(s);
	g_object_unref(r);
	const char *want = strchr(steps[step], ':') + 1;
	if (strcmp(seen, want) == 0 || ++tries >= 100) {
		printf("step %s read %s\n", steps[step], seen);
		fflush(stdout);
		step++;
		next_step();
		return;
	}
	g_timeout_add(50, ask_again, NULL);
}

static gboolean ask_again(gpointer data) {
	webkit_web_view_evaluate_javascript(view,
		"matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'",
		-1, NULL, NULL, NULL, read_scheme, NULL);
	return G_SOURCE_REMOVE;
}

static void next_step(void) {
	if (step >= nsteps) {
		g_main_loop_quit(loop);
		return;
	}
	tries = 0;
#ifdef MAGPIE_PREFER_DARK
	magpie_prefer_dark(atoi(steps[step]));
#endif
	ask_again(NULL);
}

static void loaded(WebKitWebView *v, WebKitLoadEvent ev, gpointer data) {
	if (ev == WEBKIT_LOAD_FINISHED)
		next_step();
}

static gboolean timeout(gpointer data) {
	fprintf(stderr, "timed out\n");
	g_main_loop_quit(loop);
	return G_SOURCE_REMOVE;
}

int main(int argc, char **argv) {
	if (argc < 2)
		return 2;
	for (int i = 1; i < argc; i++)
		if (strchr(argv[i], ':') == NULL)
			return 2;
	steps = argv + 1;
	nsteps = argc - 1;
	if (!gtk_init_check(NULL, NULL))
		return 3;
	loop = g_main_loop_new(NULL, FALSE);
	GtkWidget *w = gtk_window_new(GTK_WINDOW_TOPLEVEL);
	gtk_window_set_default_size(GTK_WINDOW(w), 320, 240);
	view = WEBKIT_WEB_VIEW(webkit_web_view_new());
	gtk_container_add(GTK_CONTAINER(w), GTK_WIDGET(view));
	g_signal_connect(view, "load-changed", G_CALLBACK(loaded), NULL);
	gtk_widget_show_all(w);
	webkit_web_view_load_html(view, "<!doctype html><meta name=color-scheme content='light dark'><p>magpie</p>", NULL);
	g_timeout_add_seconds(60, timeout, NULL);
	g_main_loop_run(loop);
	return step == nsteps ? 0 : 1;
}
