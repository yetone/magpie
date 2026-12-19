package gui

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/yetone/magpie/internal/imgmask"
	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/settings"
)

// imageReaderJSON is Settings › Privacy & Security's "Read images with a local
// model" (rigentei on X): PP-OCR's state (pii.OCRStatus: on disk, its
// size, a download under way or the last one's error), whether it is on
// (on disk, or downloading, and not turned off: settings.ImageReaderSystem),
// the local models there are to pick (PP-OCR alone for now), the reader
// images are read by now (imgmask.Available) and this system's own
// (imgmask.System), "" for none.
type imageReaderJSON struct {
	pii.Status
	On     bool         `json:"on"`
	Models []pii.Status `json:"models"`
	Reader string       `json:"reader"`
	System string       `json:"system"`
}

// ocrStatus, downloadOCR, cancelOCR, removeOCR, readerNow and systemReader
// are pii's and imgmask's; vars for tests.
var (
	ocrStatus    = pii.OCRStatus
	downloadOCR  = pii.DownloadOCR
	cancelOCR    = pii.CancelOCR
	removeOCR    = pii.RemoveOCR
	readerNow    = imgmask.Available
	systemReader = imgmask.System
)

func imageReaderState() imageReaderJSON {
	m := ocrStatus()
	on := !settings.Load().ImageReaderSystem && (m.Installed || m.Downloading)
	return imageReaderJSON{Status: m, On: on, Models: []pii.Status{m}, Reader: readerNow(), System: systemReader()}
}

// imageReaderRoutes: GET /api/image-reader is its state; POST with
// {"do": "on" | "off" | "pick" | "download" | "cancel" | "remove",
// "model": id} turns it on (images are read by PP-OCR, downloaded first
// where it isn't on disk: each file checked against its pinned sha256,
// and read by it once all are), off (images are read by the system's own
// reader, PP-OCR kept on disk; a download is stopped), picks model (the
// one there is), starts a download, stops one, or deletes PP-OCR's files.
// The local masking model's own remove (privacy-model) leaves it alone.
func imageReaderRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/image-reader", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, imageReaderState())
	})
	mux.HandleFunc("POST /api/image-reader", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Do    string `json:"do"`
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if in.Model != "" && in.Model != ocrStatus().Model {
			fail(rw, fmt.Errorf("unknown local model for images %q", in.Model))
			return
		}
		var err error
		switch in.Do {
		case "on":
			if err = settings.SetImageReaderSystem(false); err == nil && !ocrStatus().Installed {
				err = downloadOCR(func() {})
			}
		case "off":
			cancelOCR()
			err = settings.SetImageReaderSystem(true)
		case "pick":
			// the one model there is: nothing to change yet
			if in.Model == "" {
				err = fmt.Errorf("pick needs a model")
			}
		case "download":
			err = downloadOCR(func() {})
		case "cancel":
			cancelOCR()
		case "remove":
			err = removeOCR()
		default:
			err = fmt.Errorf("do is on, off, pick, download, cancel or remove, not %q", in.Do)
		}
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, imageReaderState())
	})
}
