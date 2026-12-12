package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/pii"
)

// /api/image-reader is PP-OCR's state with the reader images are read by
// now and the system's own, and its do runs PP-OCR's download, cancel
// and remove, and nothing for a do it doesn't know.
func TestImageReaderRoutes(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	var did []string
	st := pii.Status{Model: "pp-ocr", Supported: true, ManagedWeights: true, Size: 31190469}
	was := []any{ocrStatus, downloadOCR, cancelOCR, removeOCR, readerNow, systemReader}
	t.Cleanup(func() {
		ocrStatus, downloadOCR, cancelOCR, removeOCR = was[0].(func() pii.Status), was[1].(func(func()) error), was[2].(func()), was[3].(func() error)
		readerNow, systemReader = was[4].(func() string), was[5].(func() string)
	})
	ocrStatus = func() pii.Status { return st }
	downloadOCR = func(func()) error {
		did = append(did, "download")
		st.Downloading, st.Total = true, st.Size
		return nil
	}
	cancelOCR = func() { did = append(did, "cancel"); st.Downloading = false }
	removeOCR = func() error { did = append(did, "remove"); st.Installed = false; return nil }
	readerNow = func() string {
		if st.Installed {
			return pii.OCRName
		}
		return ""
	}
	systemReader = func() string { return "" }
	srv := webPageHandler(t, webHost{func() {}}, nil)
	do := func(method, body string) (int, imageReaderJSON) {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(method, "/api/image-reader", strings.NewReader(body)))
		var out imageReaderJSON
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if code, got := do("GET", ""); code != http.StatusOK || got.Model != "pp-ocr" || got.Size != st.Size || got.Reader != "" || got.System != "" {
		t.Fatalf("state: %d %+v", code, got)
	}
	if code, got := do("POST", `{"do":"download"}`); code != http.StatusOK || !got.Downloading || got.Total != st.Size {
		t.Fatalf("download: %d %+v", code, got)
	}
	if code, got := do("POST", `{"do":"cancel"}`); code != http.StatusOK || got.Downloading {
		t.Fatalf("cancel: %d %+v", code, got)
	}
	st.Installed = true
	if code, got := do("GET", ""); code != http.StatusOK || got.Reader != pii.OCRName {
		t.Fatalf("downloaded: %d %+v", code, got)
	}
	if code, got := do("POST", `{"do":"remove"}`); code != http.StatusOK || got.Installed || got.Reader != "" {
		t.Fatalf("remove: %d %+v", code, got)
	}
	if code, _ := do("POST", `{"do":"delete"}`); code == http.StatusOK {
		t.Fatalf("a do it doesn't know: %d", code)
	}
	if strings.Join(did, " ") != "download cancel remove" {
		t.Errorf("ran %v", did)
	}
}

// Deleting the local masking models (privacy-model's remove) leaves
// PP-OCR's files, which read images, not text; its own remove deletes
// them.
func TestPrivacyModelRemoveKeepsPPOCR(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("LOCALAPPDATA", filepath.Join(h, "AppData", "Local"))
	det, _, _ := pii.OCRFiles()
	if !strings.HasPrefix(det, h) {
		t.Fatalf("PP-OCR's files at %s, outside the test's home", det)
	}
	if err := os.MkdirAll(filepath.Dir(det), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(det, []byte("detect"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := webPageHandler(t, webHost{func() {}}, nil)
	post := func(path, body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", path, body, rec.Code, rec.Body)
		}
	}
	post("/api/privacy-model", `{"do":"remove"}`)
	if _, err := os.Stat(det); err != nil {
		t.Fatalf("the masking models' remove deleted PP-OCR: %v", err)
	}
	post("/api/image-reader", `{"do":"remove"}`)
	if _, err := os.Stat(det); !os.IsNotExist(err) {
		t.Fatalf("PP-OCR's remove left its files: %v", err)
	}
}
