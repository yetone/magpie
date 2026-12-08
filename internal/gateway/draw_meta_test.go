package gateway

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// #9153: the Model API's key draws on /images/generations, separately
// from a Muse subscription's /responses, even when /models lists text alone
func TestMetaModelAPIImages(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	var paths []string
	var sent map[string]any
	b64 := base64.StdEncoding.EncodeToString(pngBytes)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v1/images/generations" {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"message":"model is not supported on this endpoint"}}`)
			return
		}
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		io.WriteString(w, `{"created":1,"data":[{"b64_json":"`+b64+`"}],"output_format":"png","usage":{"input_tokens":7,"output_tokens":3,"total_tokens":10}}`)
	}))
	t.Cleanup(up.Close)
	p, err := provider.FromPreset("meta")
	if err != nil {
		t.Fatal(err)
	}
	p.Chat, p.Responses, p.Key = up.URL+"/v1", up.URL+"/v1", "key"
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "muse-spark-1.2"}}); err != nil {
		t.Fatal(err)
	}

	t.Run("offered without a fetched image model", func(t *testing.T) {
		if ds := Drawers(p); !slices.ContainsFunc(ds, func(m catalog.Model) bool {
			return m.ID == "muse-image-1.0" && m.Provider == p.ID
		}) {
			t.Fatalf("Meta's image model is missing from its drawers: %v", ds)
		}
		if slices.ContainsFunc(p.Available(), func(m catalog.Model) bool { return m.ID == "muse-image-1.0" }) {
			t.Fatal("the image model was offered as a chat model")
		}
	})

	t.Run("generations use the images endpoint", func(t *testing.T) {
		code, a, raw := postImages(t, New(), "/v1/images/generations", "application/json", `{"model":"meta/muse-image-1.0","prompt":"a magpie","n":2,"size":"1536x1024","output_format":"png"}`)
		if code != http.StatusOK || len(a.Data) != 1 || a.Data[0].B64 != b64 || a.Usage.Input != 7 || a.Usage.Output != 3 {
			t.Fatalf("Meta image generation: %d %s", code, raw)
		}
		mu.Lock()
		defer mu.Unlock()
		if !slices.Equal(paths, []string{"/v1/images/generations"}) {
			t.Fatalf("Meta was asked at %v", paths)
		}
		if sent["model"] != "muse-image-1.0" || sent["prompt"] != "a magpie" || sent["n"] != float64(2) || sent["size"] != "1536x1024" || sent["output_format"] != "png" {
			t.Fatalf("Meta was sent %v", sent)
		}
	})
}
