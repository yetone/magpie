package gui

import (
	"bytes"
	"slices"
)

// The tray's panel loads the window's page (/?mode=panel), each script and
// stylesheet of it: what only the window's pages need came to about a
// tenth of its process's memory and a seventh of the CPU its start took. It is
// served with those late, and panelparts.js, which only the panel's page
// has, reads them once the panel wants them after all.
//
// The window itself starts without the scripts of its two largest pages, the
// Library's and Routing's, and without the stylesheets that a single page
// wears, which are read as that page is first opened (windowparts.js).

// windowScripts are the page's scripts that the panel starts without. The
// Routing page's own draws the panel's Routing tab too, and is read as that
// tab is wanted; the rest, before a page of the window's opens in the panel.
var windowScripts = []string{
	"plugins/sessions/client.js",
	"plugins/library/artifacts.js",
	"plugins/library/abouts.js",
	"plugins/library/client.js",
	"plugins/routing/client.js",
	"plugins/skydive/client.js",
	"plugins.js",
	"pluginpages.js",
	"context.js",
	"plugins/redact/page.js",
	"plugins/redact/demo.js",
	"plugins/skydive/page.js",
	"plugins/routing/settings.js",
	"plugins/routing/sharecard.js",
	"plugins/routing/proof.js",
}

// pageScripts are the scripts that the window starts without, too: each is
// read as a page of its own is first opened.
var pageScripts = []string{
	"plugins/library/artifacts.js",
	"plugins/library/client.js",
	"plugins/routing/client.js",
}

// windowStyles are the stylesheets the panel's tabs don't wear: those of
// the window's pages (pageStyles), of Settings, and what other pages have of
// Routing's. saved.js asks for that one before it draws the saved groups.
var windowStyles = slices.Concat(sharedStyles, pageStyles)

var sharedStyles = []string{
	"plugins/routing/shared.css",
	"plugins/redact/settings.css",
}

// pageStyles are the stylesheets that only one page of the window wears each:
// the window reads them as that page is first opened. What another page wears
// of them, a sheet, a setting or the panel, is in the shared.css or
// settings.css beside them, or in app.css.
var pageStyles = []string{
	"plugins/routing/routing.css",
	"plugins/library/library.css",
	"plugins/sessions/sessions.css",
	"plugins/redact/redact.css",
	"plugins/skydive/page.css",
}

// panelPage is the page, as servedPage gives it, for the panel: each of its
// late scripts is of a type no engine reads or runs, and each late
// stylesheet a link of a kind none follows (one that is disabled, Chromium
// reads ahead all the same). Both keep their place and the address of their
// content, for panelparts.js. It is made for each load, of which a panel
// has one: kept, it would weigh on the server for good.
func panelPage(page []byte) []byte {
	return partsPage(page, windowScripts, windowStyles, "app.js", "panelparts.js")
}

// mainPage is the page for the window, and for a browser's `magpie web`.
// windowparts.js stands after the last of its late scripts, ahead of app.js:
// a window that opens on one of their pages has them run where they stood.
func mainPage(page []byte) []byte {
	return partsPage(page, pageScripts, pageStyles, pageScripts[len(pageScripts)-1], "windowparts.js")
}

// partsPage is the page with these scripts and stylesheets late, and after
// the script named the loader (lateparts.js) and what says when it reads.
func partsPage(page []byte, scripts, styles []string, after, parts string) []byte {
	out := make([]byte, 0, len(page)+1024)
	for line := range bytes.Lines(page) {
		script, isScript := tagFile(line, `<script src="`)
		if isScript && slices.Contains(scripts, script) {
			line = bytes.Replace(line, []byte(`<script `), []byte(`<script type="late" `), 1)
		}
		if name, ok := tagFile(line, `<link rel="stylesheet" href="`); ok && slices.Contains(styles, name) {
			line = bytes.Replace(line, []byte(`rel="stylesheet"`), []byte(`rel="late"`), 1)
		}
		out = append(out, line...)
		if isScript && script == after {
			for _, name := range []string{"lateparts.js", parts} {
				out = append(out, versionedPage([]byte(`<script src="`+name+`"></script>`+"\n"))...)
			}
		}
	}
	return out
}

// tagFile is the file a line of the page names in the tag it opens with,
// without the ?v= of its content's hash.
func tagFile(line []byte, tag string) (string, bool) {
	rest, ok := bytes.CutPrefix(line, []byte(tag))
	if !ok {
		return "", false
	}
	at := bytes.IndexAny(rest, `?"`)
	if at < 0 {
		return "", false
	}
	return string(rest[:at]), true
}
