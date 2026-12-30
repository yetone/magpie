package gui

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// The desktop webview cannot download blob URLs. A twelve-second clip
// at 12.5 Mbps takes about 19 MB. Accept only a short video from the
// window, with neither a path nor an extension supplied by the page.
// Web readers download in their browser and have no such route.
const maxUsageVideo = 32 << 20

func saveUsageVideo(rw http.ResponseWriter, r *http.Request) {
	year, err := strconv.Atoi(r.URL.Query().Get("year"))
	if err != nil || year < 1 || year > 9999 {
		http.Error(rw, "invalid year", http.StatusBadRequest)
		return
	}
	if r.Header.Get("Content-Type") != "application/octet-stream" {
		http.Error(rw, "expected video bytes", http.StatusUnsupportedMediaType)
		return
	}
	if r.ContentLength > maxUsageVideo {
		http.Error(rw, "video too large", http.StatusRequestEntityTooLarge)
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(rw, r.Body, maxUsageVideo))
	if err != nil {
		if _, tooBig := err.(*http.MaxBytesError); tooBig {
			http.Error(rw, "video too large", http.StatusRequestEntityTooLarge)
			return
		}
		fail(rw, err)
		return
	}
	ext := usageVideoType(b)
	if ext == "" {
		http.Error(rw, "expected an MP4 or WebM video", http.StatusUnsupportedMediaType)
		return
	}
	if !pageImageAllowed(windowImages, time.Now()) {
		http.Error(rw, "too many exports", http.StatusTooManyRequests)
		return
	}
	path, err := writeUsageVideo(pageImageDir(), year, ext, b)
	if err != nil {
		fail(rw, err)
		return
	}
	writeJSON(rw, map[string]string{"path": tilde(path)})
}

func usageVideoType(b []byte) string {
	// WebKit writes ftyp iso5, compatible with isom, iso5 and hlsf,
	// then moov. DetectContentType expects an explicit mp4* brand.
	if len(b) >= 36 && bytes.HasPrefix(b, []byte("\x00\x00\x00\x1cftypiso5")) &&
		bytes.Equal(b[16:28], []byte("isomiso5hlsf")) && bytes.Equal(b[32:36], []byte("moov")) {
		return ".mp4"
	}
	if http.DetectContentType(b) == "video/mp4" {
		return ".mp4"
	}
	// EBML header, DocType "webm".
	if bytes.HasPrefix(b, []byte{0x1a, 0x45, 0xdf, 0xa3}) &&
		bytes.Contains(b[:min(len(b), 256)], []byte("\x42\x82\x84webm")) {
		return ".webm"
	}
	return ""
}

func writeUsageVideo(dir string, year int, ext string, b []byte) (string, error) {
	base := fmt.Sprintf("magpie-%04d", year)
	for i := 1; ; i++ {
		name := base
		if i > 1 {
			name += fmt.Sprintf("-%d", i)
		}
		path := filepath.Join(dir, name+ext)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(b)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(path)
			return "", err
		}
		return path, nil
	}
}
