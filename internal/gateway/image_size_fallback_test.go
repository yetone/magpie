package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func TestGroupImageSizeRefusalFailsOverWithoutCoolingMember(t *testing.T) {
	for _, status := range []int{400, 413} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			fresh(t)
			const imagePrefix = "data:image/png;base64,"
			image := func(size int) string { return imagePrefix + strings.Repeat("A", size) }
			request := func(src string) string {
				return `{"model":"group/g","messages":[{"role":"user","content":[{"type":"text","text":"read"},{"type":"image_url","image_url":{"url":"` + src + `"}}]}]}`
			}
			a := &scripted{replies: []reply{
				{200, "", `{"choices":[{"message":{"role":"assistant","content":"from-a"},"finish_reason":"stop"}]}`},
				{status, "", `{"error":{"message":"model \"m\" rejects images larger than 1048576 bytes (got 1400000 bytes)"}}`},
				{200, "", `{"choices":[{"message":{"role":"assistant","content":"from-a"},"finish_reason":"stop"}]}`},
			}}
			b := &scripted{replies: []reply{{200, "", `{"choices":[{"message":{"role":"assistant","content":"from-b"},"finish_reason":"stop"}]}`}}}
			scriptedOn(t, "a", provider.Chat, a)
			scriptedOn(t, "b", provider.Chat, b)
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			s := New()
			if code, body := postAs(t, s, "", request(image(8))); code != 200 || !strings.Contains(body, "from-a") || a.n != 1 || b.n != 0 {
				t.Fatalf("small image: %d %s (a %d, b %d)", code, body, a.n, b.n)
			}
			if code, body := postAs(t, s, "", request(image(1<<20))); code != 200 || !strings.Contains(body, "from-b") || a.n != 2 || b.n != 1 {
				t.Fatalf("large image did not reach sibling: %d %s (a %d, b %d)", code, body, a.n, b.n)
			}
			tries := lastRoute(s).Tries
			if len(tries) != 2 || tries[0].Status != status || tries[0].Rest != nil && tries[0].Rest.By != "off" {
				t.Fatalf("image-size limitation did not fail over without a cooldown: %+v", tries)
			}
			if code, body := postAs(t, s, "", request(image(8))); code != 200 || !strings.Contains(body, "from-a") || a.n != 3 || b.n != 1 {
				t.Fatalf("member did not serve a later small image: %d %s (a %d, b %d)", code, body, a.n, b.n)
			}
		})
	}
}

func TestImageSizeRefusalRetryClassification(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   bool
		size   bool
		count  bool
	}{
		{"image bytes over vendor limit", 400, `{"error":{"message":"model rejects images larger than 1048576 bytes"}}`, true, true, false},
		{"image payload limit", 413, `{"error":{"message":"Maximum image size is 1 MB"}}`, true, true, false},
		{"image size exceeds byte limit", 400, `{"error":{"message":"Image size exceeds 2 MiB"}}`, true, true, false},
		{"ordinary invalid request", 400, `{"error":{"message":"messages: field required"}}`, false, false, false},
		{"invalid image format", 400, `{"error":{"message":"unsupported image format"}}`, false, false, false},
		{"format and unrelated cap in separate sentences", 400, `{"error":{"message":"unsupported image format. Request exceeds the maximum size"}}`, false, false, false},
		{"freepi image count cap (#10284)", 400, `{"error":{"message":"FreePi: send images inline as PNG, JPEG, GIF or WebP (at most 16 new images and 64 in total per request)"}}`, true, false, true},
		{"image count limit", 400, `{"error":{"message":"Maximum images per request is 4"}}`, true, false, true},
		{"image maximum count wording", 400, `{"error":{"message":"images exceed maximum count of 4"}}`, true, false, true},
		{"too many images", 400, `{"error":{"message":"too many images in request"}}`, true, false, true},
		{"chinese image count cap", 400, `{"error":{"message":"单次请求图片数量超过上限，最多支持 10 张图片"}}`, true, false, true},
		{"image count limit at 422", 422, `{"error":{"message":"at most 16 images per request"}}`, true, false, true},
		{"image count with context overflow", 400, `{"error":{"message":"at most 16 images. Request exceeds the model context length"}}`, false, false, false},
		{"image rate limit wording", 400, `{"error":{"message":"images exceeded request rate limit"}}`, true, false, false},
		{"image with context overflow", 413, `{"error":{"message":"Image size is 2 MiB. Request exceeds the model context length"}}`, false, false, false},
		{"generic upstream payload cap", 413, `{"error":{"type":"request_too_large","message":"Request exceeds the maximum size"}}`, false, false, false},
		{"context overflow", 413, `{"error":{"message":"request exceeds the model context length"}}`, false, false, false},
		{"image wording at unauthorized status", 401, `{"error":{"message":"images larger than 1048576 bytes"}}`, true, false, false},
		{"image wording at forbidden status", 403, `{"error":{"message":"images larger than 1048576 bytes"}}`, true, false, false},
		{"image wording at rate limit status", 429, `{"error":{"message":"images larger than 1048576 bytes"}}`, true, false, false},
		{"wrong status for size limit", 422, `{"error":{"message":"images larger than 1048576 bytes"}}`, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := retryable(tc.status, []byte(tc.body)); got != tc.want {
				t.Fatalf("retryable(%d, %s) = %v, want %v", tc.status, tc.body, got, tc.want)
			}
			if got := imageSizeLimitRefused(tc.status, []byte(tc.body)); got != tc.size {
				t.Fatalf("imageSizeLimitRefused(%d, %s) = %v, want %v", tc.status, tc.body, got, tc.size)
			}
			if got := imageCountLimitRefused(tc.status, []byte(tc.body)); got != tc.count {
				t.Fatalf("imageCountLimitRefused(%d, %s) = %v, want %v", tc.status, tc.body, got, tc.count)
			}
		})
	}
}

// #10284: a member's per-request image-count cap (e.g. FreePi's 16 new / 64 total)
// fails over to the next member in the group without cooling the member or
// retrying its sibling keys.
func TestGroupImageCountRefusalFailsOverWithoutCoolingMember(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	var keys []string
	const freepi400 = `{"error":{"message":"FreePi: send images inline as PNG, JPEG, GIF or WebP (at most 16 new images and 64 in total per request)"}}`
	var callN int
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		callN++
		n := callN
		keys = append(keys, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, freepi400)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"from-a"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(a.Close)
	if err := provider.Save(provider.Provider{ID: "a", Name: "FreePi", Key: "k1", Keys: []provider.KeyAccount{{Name: "Second", Key: "k2"}},
		Chat: a.URL + "/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	b := &scripted{replies: []reply{{200, "", `{"choices":[{"message":{"role":"assistant","content":"from-b"},"finish_reason":"stop"}]}`}}}
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	req := `{"model":"group/g","messages":[{"role":"user","content":[{"type":"text","text":"read"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]}]}`
	if code, body := postAs(t, s, "", req); code != 200 || !strings.Contains(body, "from-b") || b.n != 1 {
		t.Fatalf("many-image request did not reach sibling: %d %s (b %d)", code, body, b.n)
	}
	tries := lastRoute(s).Tries
	if len(tries) != 2 || tries[0].Status != 400 || tries[0].Rest != nil && tries[0].Rest.By != "off" {
		t.Fatalf("image-count refusal did not fail over without cooldown: %+v", tries)
	}
	mu.Lock()
	gotKeys := append([]string(nil), keys...)
	mu.Unlock()
	if len(gotKeys) != 1 {
		t.Fatalf("provider a sibling key was also tried: %v", gotKeys)
	}
	// A subsequent request with fewer images still hits member a immediately.
	if code, body := postAs(t, s, "", req); code != 200 || !strings.Contains(body, "from-a") || b.n != 1 {
		t.Fatalf("member a was cooled after image-count refusal: %d %s (b %d)", code, body, b.n)
	}
}

// An image over a model's size cap is over it on each of the provider's
// keys (#7870): the next member is asked, not the same model on the
// provider's second key.
func TestImageSizeRefusalSkipsTheProvidersOtherKeys(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	var keys []string
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		keys = append(keys, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, `{"error":{"message":"model \"m\" rejects images larger than 1048576 bytes (got 1400000 bytes)"}}`)
	}))
	t.Cleanup(a.Close)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k1", Keys: []provider.KeyAccount{{Name: "Second", Key: "k2"}},
		Chat: a.URL + "/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	b := &scripted{replies: []reply{{200, "", `{"choices":[{"message":{"role":"assistant","content":"from-b"},"finish_reason":"stop"}]}`}}}
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":[{"type":"text","text":"read"},{"type":"image_url","image_url":{"url":"data:image/png;base64,`+strings.Repeat("A", 1<<20)+`"}}]}]}`)
	mu.Lock()
	defer mu.Unlock()
	if code != 200 || !strings.Contains(body, "from-b") || len(keys) != 1 || b.n != 1 {
		t.Fatalf("%d %s (a's keys %v, b %d): the image went to the provider's other key", code, body, keys, b.n)
	}
}
