package gateway

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Only official Images API drawings get the shorter interval: changing the
// host check to a suffix, or selecting every drawing, breaks these cases.
func TestOpenAIImagesPingPolicyScope(t *testing.T) {
	for _, tc := range []struct {
		name, url, want string
		drawing         bool
	}{
		{"generation", "https://api.openai.com/v1/images/generations", "images", true},
		{"edit", "https://api.openai.com/v1/images/edits", "images", true},
		{"host case and port", "https://API.OPENAI.COM:443/v1/images/edits", "images", true},
		{"query", "https://api.openai.com/v1/images/generations?request=1", "images", true},
		{"relay", "https://relay.example/v1/images/generations", "draws", true},
		{"deceptive host", "https://api.openai.com.example/v1/images/edits", "draws", true},
		{"other openai endpoint", "https://api.openai.com/v1/chat/completions", "draws", true},
		{"other images endpoint", "https://api.openai.com/v1/images/variations", "draws", true},
		{"ordinary request", "https://api.openai.com/v1/images/generations", "any", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply := func(name string) http.RoundTripper {
				return roundTripFunc(func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(name))}, nil
				})
			}
			transport := drawsApart{any: reply("any"), draws: reply("draws"), openAIImages: reply("images")}
			ctx := context.Background()
			if tc.drawing {
				var cancel context.CancelFunc
				ctx, cancel = drawWithin(ctx, time.Minute)
				defer cancel()
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, tc.url, nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := transport.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			body, err := io.ReadAll(res.Body)
			if err != nil || string(body) != tc.want {
				t.Fatalf("transport answered %q, %v; want %q", body, err, tc.want)
			}
		})
	}
}
