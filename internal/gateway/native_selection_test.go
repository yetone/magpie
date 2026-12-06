package gateway

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func TestNativeModelSelection(t *testing.T) {
	for _, c := range []struct {
		name, method, path, body string
		ark, none, disabled      bool
		models                   []string
		want                     int
		upstream                 string
	}{
		{name: "none-chat", method: "POST", path: "v1/chat/completions", body: `{"model":"m"}`, none: true, want: 403},
		{name: "none-responses", method: "POST", path: "v1/responses", body: `{"model":"m"}`, none: true, want: 403},
		{name: "none-messages", method: "POST", path: "v1/messages", body: `{"model":"m"}`, none: true, want: 403},
		{name: "none-models", method: "GET", path: "v1/models", none: true, want: 403},
		{name: "none-put", method: "PUT", path: "v1/files/f", body: "opaque", none: true, want: 403},
		{name: "none-patch", method: "PATCH", path: "v1/files/f", body: "opaque", none: true, want: 403},
		{name: "none-delete", method: "DELETE", path: "v1/files/f", none: true, want: 403},
		{name: "unpicked", method: "POST", path: "v1/chat/completions", body: `{"model":"m"}`, want: 200, upstream: "/v1/chat/completions"},
		{name: "picked", method: "POST", path: "v1/chat/completions", body: `{"model":"m"}`, models: []string{"m"}, want: 200, upstream: "/v1/chat/completions"},
		{name: "picked-after-none", method: "POST", path: "v1/chat/completions", body: `{"model":"m"}`, none: true, models: []string{"m"}, want: 200, upstream: "/v1/chat/completions"},
		{name: "disabled", method: "POST", path: "v1/chat/completions", body: `{"model":"m"}`, models: []string{"m"}, disabled: true, want: 403},
		{name: "ark-none-chat", method: "POST", path: "api/v3/chat/completions", body: `{"model":"m"}`, ark: true, none: true, want: 403},
		{name: "ark-none-models", method: "GET", path: "v1/models", ark: true, none: true, want: 403},
		{name: "ark-none-image", method: "POST", path: "images/generations", body: `{"model":"m","prompt":"x"}`, ark: true, none: true, want: 200, upstream: "/api/v3/images/generations"},
		{name: "ark-none-video-create", method: "POST", path: "contents/generations/tasks", body: `{"model":"m","content":[]}`, ark: true, none: true, want: 200, upstream: "/api/v3/contents/generations/tasks"},
		{name: "ark-none-video-list", method: "GET", path: "contents/generations/tasks", ark: true, none: true, want: 200, upstream: "/api/v3/contents/generations/tasks"},
		{name: "ark-none-video-get", method: "GET", path: "contents/generations/tasks/cgt-1", ark: true, none: true, want: 200, upstream: "/api/v3/contents/generations/tasks/cgt-1"},
		{name: "ark-none-video-delete", method: "DELETE", path: "contents/generations/tasks/cgt-1", ark: true, none: true, want: 200, upstream: "/api/v3/contents/generations/tasks/cgt-1"},
		{name: "ark-none-wrong-method", method: "PUT", path: "images/generations", body: `{"model":"m"}`, ark: true, none: true, want: 403},
		{name: "ark-none-disabled-image", method: "POST", path: "images/generations", body: `{"model":"m","prompt":"x"}`, ark: true, none: true, disabled: true, want: 403},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			id := "selection"
			if c.ark {
				id = "ark"
			}
			was := isArk
			isArk = func(p provider.Provider) bool { return p.ID == "ark" }
			t.Cleanup(func() { isArk = was })
			saveVendor(t, provider.Provider{ID: id, Name: "Selection", Chat: "https://selection.test/api/v3", Key: "native-key", NoModels: c.none, Models: c.models})
			if c.disabled {
				if err := provider.SetDisabledModels([]string{id + "/m"}); err != nil {
					t.Fatal(err)
				}
			}
			s := New()
			asked := 0
			s.client.Transport = countTransport(func(r *http.Request) (*http.Response, error) {
				asked++
				if r.Method != c.method || r.URL.Host != "selection.test" || r.URL.Path != c.upstream || r.Header.Get("Authorization") != "Bearer native-key" {
					t.Errorf("upstream request: %s %s, authorization %q", r.Method, r.URL, r.Header.Get("Authorization"))
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"id":"cgt-1","items":[]}`)), Request: r}, nil
			})
			h := lanGuard(s.Handler())
			rec := nativeDo(h, c.method, "http://127.0.0.1:3425"+NativePath+id+"/"+c.path, "127.0.0.1:50000", c.body)
			if rec.Code != c.want {
				t.Errorf("response: %d %s, want %d", rec.Code, rec.Body, c.want)
			}
			wantAsked := 0
			if c.upstream != "" {
				wantAsked = 1
			}
			if asked != wantAsked {
				t.Errorf("upstream requests: %d, want %d", asked, wantAsked)
			}
		})
	}
}
