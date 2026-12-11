package gui

import (
	"net/http"

	"github.com/yetone/magpie/internal/ramuse"
)

// GET /api/ram: what this magpie holds in RAM, for Settings › About
// (windy on Discord: 2.5 GB in Activity Monitor and climbing, and which
// part of magpie is it). Its own process, the window's web processes, the
// plugin host and what else it started, each as Activity Monitor counts
// it, and its Go heap by the part of magpie that allocated it. The page
// asks when About is shown or on a click, never on a poll; `magpie heap`
// prints the same.
func ramAPI(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ram", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Cache-Control", "no-store")
		u, err := ramuse.Read()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, u)
	})
}
