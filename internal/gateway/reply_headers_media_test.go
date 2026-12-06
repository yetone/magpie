package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// mediaHeaderVendor serves only a local images/videos API, including the
// model list that lets the video model through to the gateway's routes.
func mediaHeaderVendor(t *testing.T, id string, code int, listed bool) provider.Provider {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		setVendorHeaders(w.Header(), id)
		w.Header().Set("X-First-Only", id)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/models" {
			io.WriteString(w, `{"object":"list","data":[{"id":"gpt-image-1","object":"model"},{"id":"painter-image-preview","object":"model"},{"id":"vid-1","object":"model","kind":"video"}]}`)
			return
		}
		if code != http.StatusOK {
			w.WriteHeader(code)
			io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"vendor rejected this request"}}`)
			return
		}
		switch {
		case r.URL.Path == "/v1/images/generations", r.URL.Path == "/v1/images/edits":
			io.WriteString(w, `{"data":[{"b64_json":"iVBORw0KGgo="}]}`)
		case r.URL.Path == "/v1/chat/completions":
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","images":[{"image_url":{"url":"data:image/png;base64,iVBORw0KGgo="}}]}}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
			io.WriteString(w, `{"id":"vid_1","object":"video","model":"vid-1","status":"queued"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/vid_1":
			io.WriteString(w, `{"id":"vid_1","object":"video","model":"vid-1","status":"completed","progress":100}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/vid_1/content":
			w.Header().Set("Content-Type", "video/mp4")
			io.WriteString(w, "local video bytes")
		default:
			t.Errorf("unexpected media request: %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected fixture path", http.StatusNotFound)
		}
	}))
	t.Cleanup(up.Close)
	p := provider.Provider{ID: id, Name: id, Chat: up.URL + "/v1", Key: "test-key"}
	if listed {
		p.ReplyHeaders = []string{"x-trace-token", "X-First-Only", "Set-Cookie"}
	}
	return saveFetched(t, p)
}

func TestReplyHeadersOnImages(t *testing.T) {
	for _, path := range []string{"/v1/images/generations", "/v1/images/edits"} {
		for _, code := range []int{http.StatusOK, http.StatusBadRequest} {
			t.Run(fmt.Sprintf("%s/%d", path, code), func(t *testing.T) {
				fresh(t)
				mediaHeaderVendor(t, "art", code, true)
				body := `{"model":"art/gpt-image-1","prompt":"a blue bird"`
				if strings.HasSuffix(path, "/edits") {
					body += `,"images":[{"image_url":"data:image/png;base64,iVBORw0KGgo="}]`
				}
				w := httptest.NewRecorder()
				r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body+`}`))
				r.Header.Set("Content-Type", "application/json")
				New().Handler().ServeHTTP(w, r)
				if w.Code != code {
					t.Fatalf("image status %d, want %d: %s", w.Code, code, w.Body.String())
				}
				checkPassed(t, w.Header(), "art")
			})
		}
	}
}

func TestReplyHeadersOnVideos(t *testing.T) {
	for _, phase := range []string{"create", "status", "content"} {
		for _, code := range []int{http.StatusOK, http.StatusBadRequest} {
			t.Run(fmt.Sprintf("%s/%d", phase, code), func(t *testing.T) {
				fresh(t)
				p := mediaHeaderVendor(t, "studio", code, true)
				method, path, body := http.MethodPost, "/v1/videos", `{"model":"studio/vid-1","prompt":"a blue bird"}`
				if phase != "create" {
					method, path, body = http.MethodGet, "/v1/videos/"+customVideoID(p, "vid_1", time.Now()), ""
					if phase == "content" {
						path += "/content"
					}
				}
				w := httptest.NewRecorder()
				r := httptest.NewRequest(method, path, strings.NewReader(body))
				if body != "" {
					r.Header.Set("Content-Type", "application/json")
				}
				New().Handler().ServeHTTP(w, r)
				if w.Code != code {
					t.Fatalf("video status %d, want %d: %s", w.Code, code, w.Body.String())
				}
				checkPassed(t, w.Header(), "studio")
				if phase == "content" && code == http.StatusOK && w.Body.String() != "local video bytes" {
					t.Errorf("video bytes changed: %q", w.Body.String())
				}
			})
		}
	}
}

func TestMediaReplyHeadersBelongToFinalProvider(t *testing.T) {
	for _, media := range []string{"image", "video"} {
		t.Run(media, func(t *testing.T) {
			fresh(t)
			mediaHeaderVendor(t, "first", http.StatusBadGateway, true)
			mediaHeaderVendor(t, "second", http.StatusOK, false)
			model, path := "gpt-image-1", "/v1/images/generations"
			if media == "video" {
				model, path = "vid-1", "/v1/videos"
			}
			if err := provider.SaveGroup(provider.Group{ID: "media", Name: "Media", Members: []string{"first/" + model, "second/" + model}, Routing: "order"}); err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"group/media","prompt":"a blue bird"}`))
			r.Header.Set("Content-Type", "application/json")
			New().Handler().ServeHTTP(w, r)
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "second/") {
				t.Fatalf("second provider did not answer: %d %s", w.Code, w.Body.String())
			}
			if w.Header().Get("X-Request-Id") != "xr-second" || w.Header().Get("X-Oneapi-Request-Id") != "oneapi-second" {
				t.Errorf("final provider ids missing: %v", w.Header())
			}
			for _, key := range []string{"X-Trace-Token", "X-First-Only", "X-Unlisted", "Set-Cookie"} {
				if got := w.Header().Get(key); got != "" {
					t.Errorf("first or forbidden header %s leaked: %q", key, got)
				}
			}
		})
	}
}

func TestReplyHeadersOnParallelImages(t *testing.T) {
	fresh(t)
	mediaHeaderVendor(t, "art", http.StatusOK, true)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"art/painter-image-preview","prompt":"a blue bird","n":4}`))
	r.Header.Set("Content-Type", "application/json")
	New().Handler().ServeHTTP(w, r)
	var out struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != http.StatusOK || len(out.Data) != 4 {
		t.Fatalf("parallel drawings: %d %s (%v)", w.Code, w.Body.String(), err)
	}
	checkPassed(t, w.Header(), "art")
}

func TestMediaReplyHeadersForgetKeyWithoutReply(t *testing.T) {
	for _, media := range []string{"image", "video"} {
		t.Run(media, func(t *testing.T) {
			fresh(t)
			model, path := "gpt-image-1", "/v1/images/generations"
			kind := provider.KindImage
			wantPaths := "/v1/images/generations,/v1/chat/completions,/v1/images/generations"
			if media == "video" {
				model, path, kind = "vid-1", "/v1/videos", provider.KindVideo
				wantPaths = "/v1/videos,/v1/videos"
			}
			p := provider.Provider{ID: "media", Name: "Media", Chat: "https://media-headers.invalid/v1", Key: "first", Keys: []provider.KeyAccount{{Key: "second"}}, Routing: provider.Ordered, Models: []string{model}, ReplyHeaders: []string{"X-Trace-Token"}}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: model, Draws: kind == provider.KindImage, Films: kind == provider.KindVideo}}); err != nil {
				t.Fatal(err)
			}
			s := New()
			var paths []string
			s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				paths = append(paths, r.URL.Path)
				if r.URL.Host != "media-headers.invalid" {
					t.Fatalf("unexpected upstream: %s", r.URL)
				}
				if r.Header.Get("Authorization") == "Bearer second" {
					return nil, errors.New("fixture connection failed before a reply")
				}
				h := http.Header{"Content-Type": {"application/json"}}
				setVendorHeaders(h, "first")
				return &http.Response{StatusCode: http.StatusNotFound, Header: h, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"Model is not supported by any configured account in this group"}}`)), Request: r}, nil
			})
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"media/`+model+`","prompt":"a blue bird"}`))
			r.Header.Set("Content-Type", "application/json")
			s.Handler().ServeHTTP(w, r)
			if w.Code != http.StatusBadGateway || strings.Join(paths, ",") != wantPaths {
				t.Fatalf("failed key retry: %d through %v, want %s: %s", w.Code, paths, wantPaths, w.Body.String())
			}
			for _, key := range []string{"X-Request-Id", "X-Oneapi-Request-Id", "X-Trace-Token"} {
				if got := w.Header().Get(key); got != "" {
					t.Errorf("earlier key header %s survived no-reply failure: %q", key, got)
				}
			}
		})
	}
}

func TestParallelImagesKeepSuccessfulReplyHeaders(t *testing.T) {
	for _, failure := range []string{"no-reply", "400", "500", "no-images", "bad-json"} {
		for _, late := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/late-success=%t", failure, late), func(t *testing.T) {
				parallelImageReplyHeaders(t, failure, late, false)
			})
		}
	}
}

func TestParallelImagesKeepFailureReplyHeaders(t *testing.T) {
	parallelImageReplyHeaders(t, "400", false, true)
}

func parallelImageReplyHeaders(t *testing.T, failure string, late, allFailed bool) {
	fresh(t)
	p := provider.Provider{ID: "art", Name: "Art", Chat: "https://parallel-headers.invalid/v1", Key: "key", ReplyHeaders: []string{"X-Trace-Token"}}
	s := New()
	var sent atomic.Int32
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "parallel-headers.invalid" || r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected upstream: %s", r.URL)
			return nil, errors.New("unexpected fixture path")
		}
		h := http.Header{"Content-Type": {"application/json"}}
		setVendorHeaders(h, "drawn")
		first := sent.Add(1) == 1
		if allFailed && first {
			return &http.Response{StatusCode: http.StatusBadRequest, Header: h, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"fixture refused the first drawing"}}`)), Request: r}, nil
		}
		if first == late || allFailed {
			setVendorHeaders(h, "discarded")
			code, body := http.StatusOK, `{"choices":[]}`
			failedAs := failure
			if allFailed {
				failedAs = "no-images"
			}
			switch failedAs {
			case "no-reply":
				return nil, errors.New("fixture connection failed before a reply")
			case "400":
				code, body = http.StatusBadRequest, `{"error":{"message":"fixture refused this drawing"}}`
			case "500":
				code, body = http.StatusInternalServerError, `{"error":{"message":"fixture failed this drawing"}}`
			case "bad-json":
				body = `{broken`
			}
			return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"images":[{"image_url":{"url":"data:image/png;base64,iVBORw0KGgo="}}]}}]}`)), Request: r}, nil
	})
	var heard heardHeaders
	ctx := withReplySink(context.Background(), p.ID, heard.put)
	firstDone := make(chan struct{})
	var started atomic.Int32
	out, code, err := s.eachDrawing(ctx, 2, func(ctx context.Context) (drawn, int, error) {
		if started.Add(1) == 1 {
			defer close(firstDone)
		} else {
			<-firstDone // the second branch starts after the first reply was collected
		}
		return s.drawChat(ctx, p, "painter-image-preview", drawing{N: 1, Prompt: "a blue bird"})
	})
	if allFailed {
		if err == nil || code != http.StatusBadRequest || len(out.Images) != 0 || sent.Load() != 2 {
			t.Fatalf("failed image answer: %d, %d images, %d requests, %v", code, len(out.Images), sent.Load(), err)
		}
	} else if err != nil || code != http.StatusOK || len(out.Images) != 1 || sent.Load() != 2 {
		t.Fatalf("partial image answer: %d, %d images, %d requests, %v", code, len(out.Images), sent.Load(), err)
	}
	h := http.Header{}
	heard.into(h)
	checkPassed(t, h, "drawn")
}

func TestParallelImageReplyHeadersThroughHandler(t *testing.T) {
	fresh(t)
	p := provider.Provider{ID: "art", Name: "Art", Chat: "https://parallel-headers.invalid/v1", Key: "key", Models: []string{"painter-image-preview"}, ReplyHeaders: []string{"X-Trace-Token"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "painter-image-preview", Draws: true}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	var sent atomic.Int32
	arrived := make(chan struct{})
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "parallel-headers.invalid" || r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected upstream: %s", r.URL)
			return nil, errors.New("unexpected fixture path")
		}
		i := sent.Add(1)
		if i == 4 {
			close(arrived)
		}
		select {
		case <-arrived:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
		h := http.Header{"Content-Type": {"application/json"}}
		code, body := http.StatusBadRequest, `{"error":{"message":"fixture refused this drawing"}}`
		setVendorHeaders(h, "discarded")
		if i == 1 {
			code, body = http.StatusOK, `{"choices":[{"message":{"images":[{"image_url":{"url":"data:image/png;base64,iVBORw0KGgo="}}]}}]}`
			setVendorHeaders(h, "drawn")
		}
		return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"art/painter-image-preview","prompt":"a blue bird","n":4}`)).WithContext(ctx)
	r.Header.Set("Content-Type", "application/json")
	s.Handler().ServeHTTP(w, r)
	var out struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != http.StatusOK || len(out.Data) != 1 || sent.Load() != 4 {
		t.Fatalf("parallel partial answer: %d, %d requests, %s (%v)", w.Code, sent.Load(), w.Body.String(), err)
	}
	checkPassed(t, w.Header(), "drawn")
}

func TestNativeVideoReplyHeadersComeFromStatus(t *testing.T) {
	fresh(t)
	var statusCalls, assetCalls atomic.Int32
	var up *httptest.Server
	up = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/plan/v3/contents/generations/tasks/native-task":
			statusCalls.Add(1)
			setVendorHeaders(w.Header(), "status")
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"status":"succeeded","model":"doubao-seedance-2.0-mini","content":{"video_url":"`+up.URL+`/asset.mp4"}}`)
		case "/asset.mp4":
			assetCalls.Add(1)
			setVendorHeaders(w.Header(), "asset")
			w.Header().Set("X-Asset-Only", "untrusted")
			w.Header().Set("Content-Type", "video/mp4")
			io.WriteString(w, "native video bytes")
		default:
			t.Errorf("unexpected native video request: %s", r.URL.Path)
			http.Error(w, "unexpected fixture path", http.StatusNotFound)
		}
	}))
	t.Cleanup(up.Close)
	p, err := provider.FromPreset("volcengine")
	if err != nil {
		t.Fatal(err)
	}
	p.ID, p.Key = "native", "key"
	p.Chat, p.Responses, p.Anthropic = up.URL+"/api/plan/v3", up.URL+"/api/plan/v3", up.URL+"/api/plan"
	p.ReplyHeaders = []string{"X-Trace-Token", "X-Asset-Only"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	id := videoID(p, "native-task", time.Now())
	for _, suffix := range []string{"", "/content"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/videos/"+id+suffix, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("native video %s: %d %s", suffix, w.Code, w.Body.String())
		}
		checkPassed(t, w.Header(), "status")
		if got := w.Header().Get("X-Asset-Only"); got != "" {
			t.Errorf("asset URL impersonated the provider: %q", got)
		}
		if suffix == "/content" && w.Body.String() != "native video bytes" {
			t.Errorf("native content changed: %q", w.Body.String())
		}
	}
	if statusCalls.Load() != 2 || assetCalls.Load() != 1 {
		t.Fatalf("native video queried status %d and asset %d times", statusCalls.Load(), assetCalls.Load())
	}
}
