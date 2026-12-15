package gui

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// libraryUnusedRoutes: the Library's MCP servers with no call through the
// router in 30 days (library.UnusedServers), offered on its MCP page to
// switch off or take out in one go (gandli on X). Switching off and
// taking out are the page's own (servers/on, servers/remove-all).
func libraryUnusedRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/library/servers/unused", func(rw http.ResponseWriter, r *http.Request) {
		last, ok := usage.ServerLastUsed()
		idle := library.UnusedServers(last, ok, serversSynced(), time.Now())
		if idle == nil {
			idle = []library.UnusedServer{}
		}
		writeJSON(rw, map[string]any{"servers": idle})
	})
}

// serversSynced is whether the library's MCP servers are synced with
// another computer, whose agents call them through its own router; a
// sync setup that is there but can't be read is taken as synced.
func serversSynced() bool {
	if _, err := os.Stat(filepath.Join(settings.Dir(), "sync.json")); errors.Is(err, fs.ErrNotExist) {
		return false
	}
	c, on := davsync.Load()
	if !on {
		return true
	}
	return (c.Library == nil || *c.Library) && (c.MCP == nil || *c.MCP)
}
