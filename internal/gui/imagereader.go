package gui

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/yetone/magpie/internal/imgmask"
	"github.com/yetone/magpie/internal/pii"
)

// imageReaderJSON is Settings › Privacy's PP-OCR (pii.OCRStatus): on disk,
// its size, and a download under way or the last one's error; with the
// reader images are read by now (imgmask.Available) and this system's
// own (imgmask.System), "" for none.
type imageReaderJSON struct {
	pii.Status
	Reader string `json:"reader"`
	System string `json:"system"`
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
	return imageReaderJSON{Status: ocrStatus(), Reader: readerNow(), System: systemReader()}
}

// imageReaderRoutes: GET /api/image-reader is PP-OCR's state; POST with
// {"do": "download" | "cancel" | "remove"} starts its download in the
// background (each file checked against its pinned sha256; images are
// read by it once all are on disk), stops one, or deletes its files
// (images are read by the system's own reader again). The local masking
// model's own remove (privacy-model) leaves it alone.
func imageReaderRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/image-reader", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, imageReaderState())
	})
	mux.HandleFunc("POST /api/image-reader", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Do string `json:"do"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		var err error
		switch in.Do {
		case "download":
			err = downloadOCR(func() {})
		case "cancel":
			cancelOCR()
		case "remove":
			err = removeOCR()
		default:
			err = fmt.Errorf("do is download, cancel or remove, not %q", in.Do)
		}
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, imageReaderState())
	})
}
