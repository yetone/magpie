package gui

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestYearVideo(t *testing.T) {
	sandboxHome(t)
	dir := t.TempDir()
	old := pageImageDir
	pageImageDir = func() string { return dir }
	clearLimit := func() { pageImages.Lock(); delete(pageImages.at, windowImages); pageImages.Unlock() }
	clearLimit()
	t.Cleanup(func() { pageImageDir = old; clearLimit() })
	web, desktop := http.NewServeMux(), http.NewServeMux()
	usageRoutes(web, webHost{})
	usageRoutes(desktop, folderOnly{})
	save := func(handler http.Handler, b []byte) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/usage/recap/video?year=2026", bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/octet-stream")
		handler.ServeHTTP(w, r)
		return w.Code
	}
	webm := []byte("\x1a\x45\xdf\xa3\x9f\x42\x82\x84webm")
	mp4 := []byte("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isommp42")
	// MediaRecorder on macOS emits an ISO5 movie without an mp4* brand.
	webkit := []byte("\x00\x00\x00\x1cftypiso5\x00\x00\x00\x01isomiso5hlsf\x00\x00\x04\x56moov")
	if usageVideoType(webkit) != ".mp4" || usageVideoType(webkit[:28]) != "" {
		t.Error("WebKit's ISO5 movie should be saved as MP4, but not an incomplete header")
	}
	if usageVideoType(mp4) != ".mp4" || save(web, webm) == 200 || save(desktop, []byte("text")) != 415 {
		t.Fatal("unrecognized movie or allowed browser save")
	}
	if save(desktop, webm) != 200 || save(desktop, webm) != 429 {
		t.Fatal("a single save in the window")
	}
	clearLimit()
	if save(desktop, append(webm, 'x')) != 200 {
		t.Fatal("second save")
	}
	for i, name := range []string{"magpie-2026.webm", "magpie-2026-2.webm"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || len(got) != len(webm)+i || !bytes.HasPrefix(got, webm) {
			t.Errorf("%s: %d, %v", name, len(got), err)
		}
	}
}
