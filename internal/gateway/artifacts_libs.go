package gateway

import (
	"errors"
	"net/http"

	"github.com/yetone/magpie/internal/artifact"
)

// ArtifactLibsPath serves bundled offline JavaScript libraries (chart.js,
// grid.js, mermaid.js, marked.js) and optional local overrides from
// ~/.magpie/artifacts/_libs/ without requiring external CDN access.
const ArtifactLibsPath = ArtifactPagePath + "_libs/"

func (s *Server) artifactLib(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	name := r.PathValue("name")
	data, ct, bundled, err := artifact.ReadLib(name, ArtifactLibsPath)
	if errors.Is(err, artifact.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if bundled {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.Header().Set("Content-Type", ct)
	w.Write(data)
}
