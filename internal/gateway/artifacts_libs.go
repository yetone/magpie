package gateway

import (
	"errors"
	"log"
	"net/http"

	"github.com/yetone/magpie/internal/artifact"
)

// ArtifactLibsPath serves bundled offline JavaScript libraries (chart.js,
// grid.js, mermaid.js, marked.js) and optional local overrides from
// ~/.magpie/artifacts/_libs/ without requiring external CDN access.
const ArtifactLibsPath = ArtifactPagePath + "_libs/"

// artifactLib serves one library as artifactPage serves an artifact's
// files: to a browser on this computer at its own name, or to one that
// may read an artifact's page from elsewhere (keyedFrom), and under the
// page's sandbox: a file of the user's, an SVG say, opened in a tab of its
// own runs no script at the gateway's origin, which needs no key here.
// The manifest names the user's own files to a program on this computer
// alone: any website's sandboxed frame reads what an artifact's does.
func (s *Server) artifactLib(w http.ResponseWriter, r *http.Request) {
	reader := !local(r)
	if reader && !keyedFrom(r) || !reader && !loopbackHost(r.Host) {
		http.Error(w, "an artifact's libraries are read by a browser on this computer, at "+URL(), http.StatusForbidden)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", artifactPageCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	// the page asks from its sandbox's opaque origin
	h.Set("Access-Control-Allow-Origin", "*")
	mine := !reader && r.Header.Get("Origin") == ""
	data, ct, bundled, err := artifact.ReadLib(r.PathValue("name"), ArtifactLibsPath, mine)
	if errors.Is(err, artifact.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		log.Printf("artifact library: %v", err)
		http.Error(w, "the library can't be read", http.StatusInternalServerError)
		return
	}
	if bundled {
		h.Set("Cache-Control", "public, max-age=3600")
	} else {
		h.Set("Cache-Control", "no-store")
	}
	h.Set("Content-Type", ct)
	w.Write(data)
}
