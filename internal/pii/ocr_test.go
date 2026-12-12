package pii

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ocrSandbox keeps PP-OCR's files in a folder of the test's own, fetched
// from fake pins.
func ocrSandbox(t *testing.T) {
	t.Helper()
	d := t.TempDir()
	wasRoot, wasFiles, wasBase := ocrRoot, ocrFiles, ocrBase
	ocrRoot = func() string { return filepath.Join(d, ocrFolder) }
	t.Cleanup(func() {
		CancelOCR()
		for deadline := time.Now().Add(30 * time.Second); dlBusy(&odl) && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
		}
		ocrRoot, ocrFiles, ocrBase = wasRoot, wasFiles, wasBase
		odl.mu.Lock()
		odl.err = ""
		odl.mu.Unlock()
	})
}

// DownloadOCR fetches each file from its repo at its pinned revision,
// checked against its pin: a file whose bytes don't match is not kept,
// and PP-OCR isn't installed until every file is. A folder of a set
// pinned before goes once this one is in, and RemoveOCR deletes it all.
func TestOCRDownload(t *testing.T) {
	ocrSandbox(t)
	body := map[string][]byte{
		"/o/det/resolve/aaaaaa1/inference.onnx": []byte("detect"),
		"/o/rec/resolve/bbbbbb2/inference.onnx": []byte("recognise"),
		"/o/rec/resolve/bbbbbb2/inference.yml":  []byte("dict"),
	}
	f := &files{m: map[string][]byte{}}
	for k, v := range body {
		f.m[k] = v
	}
	s := httptest.NewServer(f)
	defer s.Close()
	ocrBase = s.URL + "/"
	ocrFiles = []ocrFile{
		{"o/det", "aaaaaa1", "inference.onnx", "det.onnx", 6, sum([]byte("detect"))},
		{"o/rec", "bbbbbb2", "inference.onnx", "rec.onnx", 9, sum([]byte("recognise"))},
		{"o/rec", "bbbbbb2", "inference.yml", "rec.yml", 4, sum([]byte("dict"))},
	}
	os.MkdirAll(filepath.Join(ocrRoot(), "old"), 0o755)
	wait := func() Status {
		t.Helper()
		done := make(chan struct{})
		if err := DownloadOCR(func() { close(done) }); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			select {
			case <-done:
				return OCRStatus()
			default:
			}
			if st := OCRStatus(); !st.Downloading && st.Error != "" {
				return st
			}
			if time.Now().After(deadline) {
				t.Fatalf("not done: %+v", OCRStatus())
			}
		}
	}
	f.mu.Lock()
	f.m["/o/rec/resolve/bbbbbb2/inference.onnx"] = []byte("recognize")
	f.mu.Unlock()
	if st := wait(); !strings.Contains(st.Error, "checksum") || st.Installed || OCRInstalled() {
		t.Fatalf("a file that doesn't match its pin: %+v", st)
	}
	f.mu.Lock()
	f.m["/o/rec/resolve/bbbbbb2/inference.onnx"] = body["/o/rec/resolve/bbbbbb2/inference.onnx"]
	f.mu.Unlock()
	st := wait()
	if st.Error != "" || !st.Installed || st.Done != st.Total || st.Total != 19 || st.Size != 19 {
		t.Fatalf("OCRStatus = %+v", st)
	}
	det, rec, yml := OCRFiles()
	for p, want := range map[string]string{det: "detect", rec: "recognise", yml: "dict"} {
		if b, _ := os.ReadFile(p); string(b) != want {
			t.Errorf("%s = %q, want %q", filepath.Base(p), b, want)
		}
	}
	if _, err := os.Stat(filepath.Join(ocrRoot(), "old")); err == nil {
		t.Error("the older set's folder was left")
	}
	if err := RemoveOCR(); err != nil || OCRInstalled() {
		t.Fatalf("RemoveOCR: %v", err)
	}
	if _, err := os.Stat(ocrRoot()); !os.IsNotExist(err) {
		t.Errorf("%s left: %v", ocrRoot(), err)
	}
}

// TestOCRFilesAreThePublishers checks each pinned file against the
// publisher's own listing of its repo at the pinned revision (Hugging
// Face's tree, kept in testdata): its path, its size, and for a file
// kept in LFS its sha256. inference.yml is in git, listed by its blob
// id: the copy in internal/ppocr's testdata is checked to be that blob,
// and its sha256 to be the pin.
func TestOCRFilesAreThePublishers(t *testing.T) {
	type entry struct {
		Path string `json:"path"`
		OID  string `json:"oid"`
		Size int64  `json:"size"`
		LFS  *struct {
			OID  string `json:"oid"`
			Size int64  `json:"size"`
		} `json:"lfs"`
	}
	listing := func(name string) map[string]entry {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		var es []entry
		if err := json.Unmarshal(b, &es); err != nil {
			t.Fatal(err)
		}
		m := map[string]entry{}
		for _, e := range es {
			m[e.Path] = e
		}
		return m
	}
	trees := map[string]map[string]entry{
		"PaddlePaddle/PP-OCRv6_small_det_onnx@28fe5895c24fd108c19eb3e8479f4ab385fbfc62": listing("pp-ocr-det-tree.json"),
		"PaddlePaddle/PP-OCRv6_small_rec_onnx@b8f84f0b80c529de40b4fbb3544b84fa7233a513": listing("pp-ocr-rec-tree.json"),
	}
	for _, f := range ocrFiles {
		tree := trees[f.repo+"@"+f.rev]
		if tree == nil {
			t.Errorf("%s at %s: no listing kept", f.repo, f.rev)
			continue
		}
		e, ok := tree[f.path]
		switch {
		case !ok:
			t.Errorf("%s has no %s", f.repo, f.path)
		case e.Size != f.size:
			t.Errorf("%s/%s: pinned %d bytes, listed %d", f.repo, f.path, f.size, e.Size)
		case e.LFS != nil && e.LFS.OID != f.sha:
			t.Errorf("%s/%s: pinned %s, listed %s", f.repo, f.path, f.sha, e.LFS.OID)
		case e.LFS == nil:
			b, err := os.ReadFile(filepath.Join("..", "ppocr", "testdata", f.path))
			if err != nil {
				t.Fatal(err)
			}
			h := sha1.New()
			fmt.Fprintf(h, "blob %d\x00", len(b))
			h.Write(b)
			if got := hex.EncodeToString(h.Sum(nil)); got != e.OID {
				t.Errorf("%s/%s: the copy kept is blob %s, listed %s", f.repo, f.path, got, e.OID)
			}
			if got := sum(b); got != f.sha {
				t.Errorf("%s/%s: pinned %s, the listed blob's is %s", f.repo, f.path, f.sha, got)
			}
		}
	}
}
