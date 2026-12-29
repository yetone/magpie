package imgmask

import (
	"fmt"
	"image"
	"os"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/ppocr"
	"github.com/yetone/magpie/internal/settings"
)

// PP-OCR, downloaded from Settings → Privacy & Security (pii.DownloadOCR), reads
// images on every system once its files are on disk, in place of the
// system's own reader: Linux has only Tesseract, where it is installed,
// and the Docker image has none. It is loaded on the first image read and
// let go after ppIdle with none, as the masking models are.

// ppInstalled and ppFiles are pii's, ppWanted Settings › Privacy & Security's
// "Read images with a local model" (off: settings.ImageReaderSystem);
// vars for tests.
var (
	ppInstalled = pii.OCRInstalled
	ppFiles     = pii.OCRFiles
	ppWanted    = func() bool { return !settings.Shared().ImageReaderSystem }
)

// ppIdle is how long PP-OCR stays loaded with no image to read.
var ppIdle = 5 * time.Minute

// pp is PP-OCR loaded: the reader, and the timer that lets it go.
var pp struct {
	mu   sync.Mutex
	r    *ppocr.Reader
	idle *time.Timer
}

// ppEngine is the engine images are read by while PP-OCR is on disk.
type ppEngine struct{}

func (ppEngine) Name() string { return pii.OCRName }

func (ppEngine) Read(img *image.RGBA) ([]Line, error) {
	r, err := ppLoad()
	if err != nil {
		return nil, err
	}
	got, err := r.Read(img)
	if err != nil {
		return nil, err
	}
	lines := make([]Line, 0, len(got))
	for _, l := range got {
		line := make(Line, len(l))
		for i, w := range l {
			line[i] = Word{Text: w.Text, Box: w.Box, Space: w.Space, Edges: w.Edges, Turn: w.Turn}
		}
		lines = append(lines, line)
	}
	return lines, nil
}

// ppLoad is PP-OCR's reader, loaded from its files when it isn't; the
// idle timer starts again on each call.
func ppLoad() (*ppocr.Reader, error) {
	pp.mu.Lock()
	defer pp.mu.Unlock()
	if pp.r == nil {
		det, rec, yml := ppFiles()
		var bs [3][]byte
		for i, p := range []string{det, rec, yml} {
			b, err := os.ReadFile(p)
			if err != nil {
				return nil, fmt.Errorf("loading %s: %w", pii.OCRName, err)
			}
			bs[i] = b
		}
		r, err := ppocr.New(bs[0], bs[1], bs[2])
		if err != nil {
			return nil, fmt.Errorf("loading %s: %w", pii.OCRName, err)
		}
		pp.r = r
	}
	if pp.idle == nil {
		pp.idle = time.AfterFunc(ppIdle, ppUnload)
	} else {
		pp.idle.Reset(ppIdle)
	}
	return pp.r, nil
}

// ppUnload lets PP-OCR go; an image being read finishes with the reader
// it has.
func ppUnload() {
	pp.mu.Lock()
	pp.r = nil
	if pp.idle != nil {
		pp.idle.Stop()
		pp.idle = nil
	}
	pp.mu.Unlock()
}

// current is the engine images are read by now: PP-OCR while it is on
// disk and not turned off, else the system's own (nil when it has none).
// Deleting PP-OCR, or turning it off, lets it go.
func current() Engine {
	if ppInstalled() && ppWanted() {
		return ppEngine{}
	}
	pp.mu.Lock()
	loaded := pp.r != nil
	pp.mu.Unlock()
	if loaded {
		ppUnload()
	}
	return system()
}
