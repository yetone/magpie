package imgmask

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/ppocr"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// ppTestFiles are PP-OCR's files for the tests that read with it, from
// the folder MAGPIE_PPOCR_DIR names (det.onnx, rec.onnx and rec.yml, as
// pii keeps them): a test never downloads them.
func ppTestFiles() (det, rec, yml string, ok bool) {
	d := os.Getenv("MAGPIE_PPOCR_DIR")
	if d == "" {
		return "", "", "", false
	}
	det, rec, yml = filepath.Join(d, "det.onnx"), filepath.Join(d, "rec.onnx"), filepath.Join(d, "rec.yml")
	for _, p := range []string{det, rec, yml} {
		if _, err := os.Stat(p); err != nil {
			return "", "", "", false
		}
	}
	return det, rec, yml, true
}

// usePPTestFiles has PP-OCR loaded from ppTestFiles, as downloaded.
func usePPTestFiles(t testing.TB) {
	t.Helper()
	det, rec, yml, ok := ppTestFiles()
	if !ok {
		t.Skip("MAGPIE_PPOCR_DIR has no PP-OCR files")
	}
	fakePP(t, true, func() (string, string, string) { return det, rec, yml })
}

// fakePP has PP-OCR on disk or not, its files at files, for the test.
func fakePP(t testing.TB, on bool, files func() (string, string, string)) {
	t.Helper()
	wasOn, wasFiles, wasWanted := ppInstalled, ppFiles, ppWanted
	ppInstalled = func() bool { return on }
	ppWanted = func() bool { return true }
	if files != nil {
		ppFiles = files
	}
	ppUnload()
	purge()
	t.Cleanup(func() {
		ppInstalled, ppFiles, ppWanted = wasOn, wasFiles, wasWanted
		ppUnload()
		purge()
	})
}

// Without PP-OCR on disk, images are read by the system's own reader,
// as before it could be downloaded; once it is, by PP-OCR, on every
// system; and deleted, by the system's own again, PP-OCR let go.
func TestPPOCRWhenDownloaded(t *testing.T) {
	on := false
	fakePP(t, false, func() (string, string, string) {
		d := t.TempDir()
		return filepath.Join(d, "det.onnx"), filepath.Join(d, "rec.onnx"), filepath.Join(d, "rec.yml")
	})
	ppInstalled = func() bool { return on }
	sys := system()
	if got := engine(); got != sys {
		t.Fatalf("not downloaded: read by %v, want the system's %v", got, sys)
	}
	want := ""
	if sys != nil {
		want = sys.Name()
	}
	if got := Available(); got != want {
		t.Fatalf("Available = %q, want %q", got, want)
	}
	on = true
	if _, ok := engine().(ppEngine); !ok || Available() != "PP-OCRv6" {
		t.Fatalf("downloaded: read by %v (%q)", engine(), Available())
	}
	// its files are missing here: the image is unread, and says why
	r := Mask("image/png", blank(t, "png", 40, 40), both)
	if r.Unread == nil || r.Data != blank(t, "png", 40, 40) {
		t.Fatalf("a PP-OCR that can't load: %+v", r.Unread)
	}
	// a loaded one is let go when it is deleted
	pp.mu.Lock()
	pp.r, pp.idle = &ppocr.Reader{}, time.AfterFunc(time.Hour, func() {})
	pp.mu.Unlock()
	on = false
	if got := engine(); got != sys {
		t.Fatalf("deleted: read by %v", got)
	}
	pp.mu.Lock()
	loaded, idle := pp.r, pp.idle
	pp.mu.Unlock()
	if loaded != nil || idle != nil {
		t.Error("PP-OCR stayed loaded after its files went")
	}
}

// Settings › Privacy & Security's "Read images with a local model" turned off has
// images read by the system's own reader with PP-OCR on disk, and lets a
// loaded PP-OCR go; turned on, PP-OCR reads them again. It is off only
// where the user turned it off: with nothing saved, a downloaded PP-OCR
// reads images, as before there was a switch.
func TestPPOCRTurnedOff(t *testing.T) {
	// The settings it saves go to a home of its own. Only this test's:
	// the package's others read images with the system's real reader,
	// and Vision fails in a home with nothing in it.
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	fakePP(t, true, nil)
	ppWanted = func() bool { return !settings.Shared().ImageReaderSystem }
	sys := system()
	if _, ok := engine().(ppEngine); !ok {
		t.Fatalf("nothing saved: read by %T, want PP-OCR", engine())
	}
	pp.mu.Lock()
	pp.r, pp.idle = &ppocr.Reader{}, time.AfterFunc(time.Hour, func() {})
	pp.mu.Unlock()
	if err := settings.SetImageReaderSystem(true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settings.SetImageReaderSystem(false) })
	if got := engine(); got != sys {
		t.Fatalf("turned off: read by %T, want the system's %T", got, sys)
	}
	want := ""
	if sys != nil {
		want = sys.Name()
	}
	if got := Available(); got != want {
		t.Fatalf("turned off: Available = %q, want %q", got, want)
	}
	pp.mu.Lock()
	loaded := pp.r
	pp.mu.Unlock()
	if loaded != nil {
		t.Error("PP-OCR stayed loaded after it was turned off")
	}
	if err := settings.SetImageReaderSystem(false); err != nil {
		t.Fatal(err)
	}
	if _, ok := engine().(ppEngine); !ok || Available() != "PP-OCRv6" {
		t.Fatalf("turned on again: read by %v (%q)", engine(), Available())
	}
}

// What an image was read as is kept by the reader: once PP-OCR is
// downloaded, an image read before by the system's reader is read again
// by PP-OCR, not answered from the other reader's read.
func TestReadsKeptByReader(t *testing.T) {
	a := &fake{lines: []Line{words(10, "contact:", fakeMail)}}
	b := &fake{lines: []Line{words(10, "nothing", "here")}}
	b2 := &named{b, "other"}
	data := blank(t, "png", 300, 60)
	t.Cleanup(SetEngine(a))
	if r := Mask("image/png", data, both); len(r.Hits) != 1 {
		t.Fatalf("hits %v", r.Hits)
	}
	// the reader changes as current's does, with no purge
	engine = func() Engine { return b2 }
	if r := Mask("image/png", data, both); len(r.Hits) != 0 || b.reads.Load() != 1 {
		t.Fatalf("the second reader's read: hits %v, %d reads", r.Hits, b.reads.Load())
	}
	engine = func() Engine { return a }
	Mask("image/png", data, both)
	if a.reads.Load() != 1 {
		t.Errorf("the first reader read it %d times", a.reads.Load())
	}
}

// named is an engine under another name.
type named struct {
	*fake
	name string
}

func (n *named) Name() string { return n.name }

// PP-OCR reads a screenshot's words and their boxes: what it reads is
// told to masking as an engine's lines are.
func TestPPOCRReadsWords(t *testing.T) {
	usePPTestFiles(t)
	m := decoded64(t, screenshot(t, 900, 120, false, "contact: "+fakeMail))
	lines, err := ppEngine{}.Read(rgba(m))
	if err != nil {
		t.Fatal(err)
	}
	box, ok := boxOf(lines, fakeMail)
	if !ok {
		t.Fatalf("no word with the email in %v", lines)
	}
	if !box.In(image.Rect(0, 0, 900, 120)) || box.Dx() < 100 || box.Dy() < 10 {
		t.Errorf("the email's box is %v", box)
	}
}
