package gateway

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// tidyVideos is an OpenAI-shaped videos API behind a server that cleans a
// path before it answers, as many do: "/v1/videos/." is "/v1/videos", the
// list of every video of the account.
func tidyVideos(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at := path.Clean(r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if at == "/v1/models" {
			io.WriteString(w, `{"object":"list","data":[{"id":"vid-1","object":"model","kind":"video"}]}`)
			return
		}
		mu.Lock()
		asked = append(asked, r.Method+" "+r.URL.Path)
		mu.Unlock()
		switch at {
		case "/v1/videos":
			io.WriteString(w, `{"object":"list","data":[{"id":"someone-elses","object":"video","status":"completed","model":"vid-1","prompt":"a secret plan"}]}`)
		case "/v1/videos/a/b.c":
			io.WriteString(w, `{"id":"a/b.c","object":"video","status":"completed","progress":100,"model":"vid-1"}`)
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"error":{"message":"no such video"}}`)
		}
	}))
	t.Cleanup(up.Close)
	return up, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), asked...)
	}
}

// A video's id is written by whoever asks after it. One that holds no
// vendor's id, or "." or "..", is no video's: the vendor isn't asked, so
// it can't answer with the list of all its account's videos.
func TestVideoIDNamesOneVideo(t *testing.T) {
	fresh(t)
	up, asked := tidyVideos(t)
	p := saveFetched(t, provider.Provider{ID: "studio", Name: "Studio", Chat: up.URL + "/v1", Key: "sk-studio"})
	h := New().Handler()
	for _, theirs := range []string{".", "..", "./", "/", "../videos", "a/../..", `a\..\..`, " ", ". "} {
		id := customVideoID(p, theirs, time.Now())
		for _, suffix := range []string{"", "/content"} {
			code, _, raw := asKey(t, h, "", "GET", "/v1/videos/"+id+suffix, "")
			if code != 404 || strings.Contains(string(raw), "secret plan") {
				t.Errorf("%q%s: %d %s", theirs, suffix, code, raw)
			}
		}
	}
	if got := asked(); len(got) != 0 {
		t.Errorf("the vendor was asked for %q", got)
	}
	// an id with dots and a slash of its own is one video's still
	code, obj, raw := asKey(t, h, "", "GET", "/v1/videos/"+customVideoID(p, "a/b.c", time.Now()), "")
	if code != 200 || obj["status"] != "completed" {
		t.Errorf("a video's own id: %d %s", code, raw)
	}
}

// The same of a DashScope task's id.
func TestDashScopeTaskNamesOneTask(t *testing.T) {
	for _, task := range []string{".", "..", " ", ". "} {
		if _, got, ok := dashScopeTask(base64.RawURLEncoding.EncodeToString([]byte("wan3.0-video " + task))); ok {
			t.Errorf("%q was read as the task %q", task, got)
		}
	}
	if model, task, ok := dashScopeTask(base64.RawURLEncoding.EncodeToString([]byte("wan3.0-video 0385dc79-5ff8.x"))); !ok || model != "wan3.0-video" || task != "0385dc79-5ff8.x" {
		t.Errorf("a task's own id: %q %q %v", model, task, ok)
	}
}
