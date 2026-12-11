package gateway

// GET /v1/magpie/update/{sum}: a release's file this magpie has, by its
// SHA-256, for another magpie that uses this one as a Remote magpie and
// asks here before downloading its update (internal/update/upstream.go;
// KaCli on Discord, a slow network). Only a file of this magpie's own
// whose hash is the one asked for is served (update.Offered): the update
// it holds for its next restart, or the program it runs. The asker checks
// the bytes against the checksum signed for the release, as it checks a
// mirror's, so nothing here is trusted by it; the file is a release's, the
// same bytes GitHub gives anyone. It is given to this computer and, while
// magpie is shared, to a request with a gateway key, as the Library is.

import (
	"net/http"
	"os"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/update"
)

// updateFile answers update.UpstreamPath.
func (s *Server) updateFile(w http.ResponseWriter, r *http.Request) {
	if !local(r) && !sharedWith(r) {
		writeError(w, provider.Chat, http.StatusForbidden, "magpie's update files are given to another machine only when magpie is shared on the local network (Settings → Share on local network) and the request carries its API key (Authorization: Bearer <key> or x-api-key: <key>)")
		return
	}
	p := update.Offered(r.PathValue("sum"))
	if p == "" {
		writeError(w, provider.Chat, http.StatusNotFound, "this magpie has no such file")
		return
	}
	f, err := os.Open(p)
	if err != nil {
		writeError(w, provider.Chat, http.StatusNotFound, "this magpie has no such file")
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		writeError(w, provider.Chat, http.StatusNotFound, "this magpie has no such file")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", fi.ModTime(), f)
}
