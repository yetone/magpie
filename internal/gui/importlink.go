package gui

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/groupshare"
	"github.com/yetone/magpie/internal/libshare"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// An import link (magpie://import?…, see provider.ParseImport) is parsed
// here, parked under a random id, and the window opens on the Providers tab
// with that id; the page fetches it once and asks the user before saving
// anything.

type importJSON struct {
	Provider provider.Provider `json:"provider"`
	Error    string            `json:"error,omitempty"`
	Replaces string            `json:"replaces,omitempty"` // the name of the provider it would replace
}

var imports = struct {
	sync.Mutex
	m map[string]importJSON
}{m: map[string]importJSON{}}

func stashImport(link string) string {
	var in importJSON
	if plugin.IsLink(link) {
		// one that names no package (pluginView opens the rest): the
		// dialog says why
		if _, err := plugin.ParseLink(link); err != nil {
			in.Error = err.Error()
		}
	} else if _, ok := groupView(link, time.Time{}); !ok && isGroupLink(link) {
		in.Error = "this link names no routing group shared on usemagpie.ai: copy it again from the group's page"
	} else if _, id := libshare.LinkID(link); id == "" && isLibLink(link) {
		in.Error = "this link names nothing shared on usemagpie.ai: copy it again from its page"
	} else if p, err := provider.ParseImport(link); err != nil {
		in.Error = err.Error()
	} else {
		in.Provider = p
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	imports.Lock()
	imports.m[id] = in
	imports.Unlock()
	return id
}

// pluginLinks is when the last plugin link opened the window: a page that
// hands the system link after link has the first one, then one each
// pluginLinkGap at most, never a window that keeps jumping to a sheet.
var pluginLinks = struct {
	sync.Mutex
	at time.Time
}{}

const pluginLinkGap = 2 * time.Second

// pluginView is the window's address for a magpie://plugin link: Plugins,
// with the package's sheet open over it (plugins.js). ok is false for a
// link that names no package (stashImport says why) or one that came too
// soon after the last.
func pluginView(link string, now time.Time) (view string, ok bool) {
	name, err := plugin.ParseLink(link)
	if err != nil {
		return "", false
	}
	pluginLinks.Lock()
	defer pluginLinks.Unlock()
	if d := now.Sub(pluginLinks.at); !pluginLinks.at.IsZero() && d >= 0 && d < pluginLinkGap {
		return "", true
	}
	pluginLinks.at = now
	return "plugins&plugin=" + url.QueryEscape(name), true
}

// groupView is the window's address for a link to a routing group shared
// on usemagpie.ai (magpie://group?id=…, the Open in magpie of its page):
// Routing, with its import preview over it (routing's client.js). ok is
// false for any other link, and, opening nothing, for one that came too
// soon after the last, as pluginView.
func groupView(link string, now time.Time) (view string, ok bool) {
	if !isGroupLink(link) {
		return "", false
	}
	id := groupshare.LinkID(link)
	if id == "" {
		return "", false // stashImport says it can't be read
	}
	pluginLinks.Lock()
	defer pluginLinks.Unlock()
	if d := now.Sub(pluginLinks.at); !pluginLinks.at.IsZero() && d >= 0 && d < pluginLinkGap {
		return "", true
	}
	pluginLinks.at = now
	return "groups&shared=" + id, true
}

// libView is the window's address for a link to a rule or a set of
// instructions shared on usemagpie.ai (magpie://rule?id=…,
// magpie://instructions?id=…, the Open in magpie of its page): the
// Library's tab of that kind with its market open on the item (the
// library's client.js). ok is false for any other link, and, opening
// nothing, for one that came too soon after the last, as pluginView.
func libView(link string, now time.Time) (view string, ok bool) {
	if !isLibLink(link) {
		return "", false
	}
	kind, id := libshare.LinkID(link)
	if id == "" {
		return "", false // stashImport says it can't be read
	}
	pluginLinks.Lock()
	defer pluginLinks.Unlock()
	if d := now.Sub(pluginLinks.at); !pluginLinks.at.IsZero() && d >= 0 && d < pluginLinkGap {
		return "", true
	}
	pluginLinks.at = now
	return "library&libshared=" + kind + ":" + id, true
}

// isLibLink reports whether link is a magpie://rule or
// magpie://instructions link, one that names an item or not.
func isLibLink(link string) bool {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || !strings.EqualFold(u.Scheme, provider.Scheme) {
		return false
	}
	host := strings.ToLower(u.Host + strings.Trim(u.Opaque+u.Path, "/"))
	return host == "rule" || host == "instructions"
}

// isGroupLink reports whether link is a magpie://group link, one that
// names a group or not.
func isGroupLink(link string) bool {
	u, err := url.Parse(strings.TrimSpace(link))
	return err == nil && strings.EqualFold(u.Scheme, provider.Scheme) && strings.EqualFold(u.Host+strings.Trim(u.Opaque+u.Path, "/"), "group")
}

// ImportLink is the link among a launch's arguments, if any.
func ImportLink(args []string) string {
	for _, a := range args {
		if strings.HasPrefix(strings.ToLower(a), provider.Scheme+":") {
			return a
		}
	}
	return ""
}

func importRoutes(mux *http.ServeMux) {
	// Read once: the key is in there, and a reload should not ask again.
	mux.HandleFunc("GET /api/import/{id}", func(rw http.ResponseWriter, r *http.Request) {
		imports.Lock()
		in, ok := imports.m[r.PathValue("id")]
		delete(imports.m, r.PathValue("id"))
		imports.Unlock()
		if !ok {
			http.NotFound(rw, r)
			return
		}
		if in.Error == "" {
			if old, err := provider.Find(in.Provider.ID); err == nil {
				in.Replaces = old.Name
			}
		}
		writeJSON(rw, in)
	})
	// fetch the picture a link named, once the user has the dialog open. The
	// URL is validated again in provider.FetchIcon: this handler only ever
	// fetches into the icons folder and answers with the reference.
	mux.HandleFunc("POST /api/import/icon", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ URL string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		icon, err := provider.FetchIcon(r.Context(), in.URL)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]string{"icon": icon})
	})
}
