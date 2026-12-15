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
	"github.com/yetone/magpie/internal/settings"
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

// "Read images with a local model": on downloads PP-OCR where it isn't
// on disk and keeps nothing turned off; off stops a download and keeps
// images on the system's reader with PP-OCR on disk (settings'
// ImageReaderSystem), which on gives back without a download; pick takes
// the one model there is and refuses another. With nothing saved, a
// PP-OCR on disk is on, as it was before there was a switch.
func TestImageReaderOnOff(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	var did []string
	st := pii.Status{Model: "pp-ocr", Name: pii.OCRName, Supported: true, ManagedWeights: true, Size: 31190469}
	was := []any{ocrStatus, downloadOCR, cancelOCR, readerNow, systemReader}
	t.Cleanup(func() {
		ocrStatus, downloadOCR, cancelOCR = was[0].(func() pii.Status), was[1].(func(func()) error), was[2].(func())
		readerNow, systemReader = was[3].(func() string), was[4].(func() string)
	})
	ocrStatus = func() pii.Status { return st }
	downloadOCR = func(func()) error { did = append(did, "download"); st.Downloading = true; return nil }
	cancelOCR = func() { did = append(did, "cancel"); st.Downloading = false }
	readerNow = func() string { return "" }
	systemReader = func() string { return "Vision" }
	srv := webPageHandler(t, webHost{func() {}}, nil)
	do := func(method, body string, want int) imageReaderJSON {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(method, "/api/image-reader", strings.NewReader(body)))
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, body, rec.Code, rec.Body)
		}
		var out imageReaderJSON
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	if got := do("GET", "", 200); got.On || len(got.Models) != 1 || got.Models[0].Model != "pp-ocr" || got.Models[0].Name != pii.OCRName {
		t.Fatalf("not downloaded: %+v", got)
	}
	if got := do("POST", `{"do":"on"}`, 200); !got.On || !got.Downloading {
		t.Fatalf("on: %+v", got)
	}
	if got := do("POST", `{"do":"off"}`, 200); got.On || got.Downloading || !settings.Load().ImageReaderSystem {
		t.Fatalf("off while downloading: %+v, saved %v", got, settings.Load().ImageReaderSystem)
	}
	st.Installed = true
	if got := do("GET", "", 200); got.On {
		t.Fatalf("turned off, on disk: %+v", got)
	}
	if got := do("POST", `{"do":"on"}`, 200); !got.On || settings.Load().ImageReaderSystem {
		t.Fatalf("on again: %+v", got)
	}
	do("POST", `{"do":"pick","model":"pp-ocr"}`, 200)
	do("POST", `{"do":"pick","model":"tesseract"}`, http.StatusBadRequest)
	if strings.Join(did, " ") != "download cancel" {
		t.Errorf("ran %v: on with PP-OCR on disk downloads nothing", did)
	}
	// a user who downloaded PP-OCR before there was a switch
	if err := settings.Save(settings.Settings{}); err != nil {
		t.Fatal(err)
	}
	if got := do("GET", "", 200); !got.On {
		t.Fatalf("nothing saved, on disk: %+v", got)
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
