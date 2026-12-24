package gui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"time"

	"github.com/klauspost/compress/gzip"
	"github.com/yetone/magpie/internal/artifact"
)

// readmeMermaid serves the Mermaid a README's diagrams are drawn with
// (assets/mdmermaid.js), at the address it has always had: the copy that
// artifact pages load, unpacked as it is asked for and let go after. The
// window had a second copy of its own, 0.9 MB of every download. A page
// asks once, so an unchanged file is a 304 without unpacking it.
func readmeMermaid(rw http.ResponseWriter, r *http.Request) {
	gz, err := artifact.MermaidGz()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	sum := sha256.Sum256(gz)
	etag := `"` + hex.EncodeToString(sum[:12]) + `"`
	rw.Header().Set("ETag", etag)
	rw.Header().Set("Cache-Control", "no-cache")
	servedAs(rw, "mermaid.min.js")
	var js []byte
	if r.Header.Get("If-None-Match") != etag {
		zr, err := gzip.NewReader(bytes.NewReader(gz))
		if err == nil {
			js, err = io.ReadAll(zr)
		}
		if err != nil {
			http.Error(rw, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	http.ServeContent(rw, r, "", time.Time{}, bytes.NewReader(js))
}
