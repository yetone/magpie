package pii

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

// PP-OCR, the text reader for images (rigentei on X): PaddleOCR's
// PP-OCRv6 small detection and recognition models (Apache-2.0), which
// internal/imgmask reads an image's words with once they are on disk, on
// every system, in place of the system's own reader (Tesseract on Linux,
// none in the Docker image). It is run in magpie's own process by
// internal/ppocr, so nothing native is downloaded. Its files are kept
// beside the masking models (Root), go with them when they are moved,
// and are fetched from Hugging Face at the revisions their sha256 were
// pinned at, from the publisher's own listing.

const ocrFolder = "pp-ocr"

// ocrFile is a pinned file of a Hugging Face repo, saved as name.
type ocrFile struct {
	repo, rev, path, name string
	size                  int64
	sha                   string
}

var ocrFiles = []ocrFile{
	{"PaddlePaddle/PP-OCRv6_small_det_onnx", "28fe5895c24fd108c19eb3e8479f4ab385fbfc62", "inference.onnx", "det.onnx", 9880512, "d73e0058b7a8086bbd57f3d10b8bcd4ff95363f67e06e2762b5e814fe9c9410e"},
	{"PaddlePaddle/PP-OCRv6_small_rec_onnx", "b8f84f0b80c529de40b4fbb3544b84fa7233a513", "inference.onnx", "rec.onnx", 21159378, "5435fd747c9e0efe15a96d0b378d5bd157e9492ed8fd80edf08f30d02fa24634"},
	{"PaddlePaddle/PP-OCRv6_small_rec_onnx", "b8f84f0b80c529de40b4fbb3544b84fa7233a513", "inference.yml", "rec.yml", 150579, "ab078671bb49f06228eadccd34f1bb501e157f7a047095ffb943ba81512c77d1"},
}

// OCRName is the reader's name, as Settings and the log show it.
const OCRName = "PP-OCRv6"

var ocrBase = "https://huggingface.co/"

func ocrURL(f ocrFile) string { return ocrBase + f.repo + "/resolve/" + f.rev + "/" + f.path }

// ocrRoot is where PP-OCR's files are kept: a folder per pinned set
// (ocrDir), so a new pin's files never mix with an old one's.
var ocrRoot = func() string { return filepath.Join(Root(), ocrFolder) }

func ocrDir() string { return filepath.Join(ocrRoot(), ocrFiles[0].rev[:6]+ocrFiles[1].rev[:6]) }

func ocrSize() int64 {
	var n int64
	for _, f := range ocrFiles {
		n += f.size
	}
	return n
}

// OCRFiles are the paths of the detection model, the recognition model
// and the recognition model's inference.yml.
func OCRFiles() (det, rec, yml string) {
	d := ocrDir()
	return filepath.Join(d, ocrFiles[0].name), filepath.Join(d, ocrFiles[1].name), filepath.Join(d, ocrFiles[2].name)
}

// OCRInstalled says every file is on disk at its size (each was checked
// against its sha256 before it was renamed into place).
func OCRInstalled() bool {
	d := ocrDir()
	for _, f := range ocrFiles {
		fi, err := os.Stat(filepath.Join(d, f.name))
		if err != nil || fi.Size() != f.size {
			return false
		}
	}
	return true
}

var odl dlState

// OCRStatus is PP-OCR's state: on disk, its size, and a download under
// way or the last one's error.
func OCRStatus() Status {
	s := Status{Model: ocrFolder, Name: OCRName, ManagedWeights: true, Supported: true, Installed: OCRInstalled(), Size: ocrSize()}
	odl.fill(&s)
	return s
}

// DownloadOCR fetches PP-OCR's files in the background, each checked
// against its sha256, and calls done once all are on disk. One already
// under way is left to go on; what one stopped fetched is taken up.
func DownloadOCR(done func()) error {
	if err := downloadable(); err != nil {
		return err
	}
	return odl.run(ocrSize(), ocrInstall, done)
}

// CancelOCR stops PP-OCR's download, keeping what it fetched.
func CancelOCR() { odl.stop() }

// RemoveOCR deletes PP-OCR's files; images are read by the system's own
// reader again.
func RemoveOCR() error {
	if moving() {
		return errMoving
	}
	odl.stop()
	for i := 0; i < 100 && dlBusy(&odl); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	odl.mu.Lock()
	odl.err = ""
	odl.mu.Unlock()
	return os.RemoveAll(ocrRoot())
}

func ocrInstall(ctx context.Context) error {
	if err := os.MkdirAll(ocrDir(), 0o755); err != nil {
		return err
	}
	var base int64
	for _, f := range ocrFiles {
		path := filepath.Join(ocrDir(), f.name)
		if fi, err := os.Stat(path); err != nil || fi.Size() != f.size {
			var n atomic.Int64
			stop := make(chan struct{})
			go func() {
				t := time.NewTicker(200 * time.Millisecond)
				defer t.Stop()
				for {
					select {
					case <-stop:
						return
					case <-t.C:
						odl.done.Store(base + n.Load())
					}
				}
			}()
			err := fetch(ctx, ocrURL(f), path, f.size, f.sha, &n)
			close(stop)
			if err != nil {
				return fmt.Errorf("downloading %s: %w", f.name, err)
			}
		}
		base += f.size
		odl.done.Store(base)
	}
	// the folders of sets pinned before
	es, _ := os.ReadDir(ocrRoot())
	for _, e := range es {
		if e.IsDir() && e.Name() != filepath.Base(ocrDir()) {
			os.RemoveAll(filepath.Join(ocrRoot(), e.Name()))
		}
	}
	return nil
}
