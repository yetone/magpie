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

// windowStyles are the stylesheets only those pages wear. What of them the
// panel's tabs wear too is in app.css, but for the saved groups' (saved.js
// asks for routing.css before it draws them).
var windowStyles = []string{
	"plugins/routing/routing.css",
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
	out := make([]byte, 0, len(page))
	for line := range bytes.Lines(page) {
		if name, ok := tagFile(line, `<script src="`); ok && slices.Contains(windowScripts, name) {
			line = bytes.Replace(line, []byte(`<script `), []byte(`<script type="late" `), 1)
		}
		if name, ok := tagFile(line, `<link rel="stylesheet" href="`); ok && slices.Contains(windowStyles, name) {
			line = bytes.Replace(line, []byte(`rel="stylesheet"`), []byte(`rel="late"`), 1)
		}
		out = append(out, line...)
		if name, ok := tagFile(line, `<script src="`); ok && name == "app.js" {
			out = append(out, versionedPage([]byte(`<script src="panelparts.js"></script>`+"\n"))...)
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
