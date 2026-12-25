package gateway

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// manyURLs answers with n images, each at a URL of its own.
func manyURLs(n int) string {
	var data []map[string]string
	for i := range n {
		data = append(data, map[string]string{"url": fmt.Sprintf("http://files.test/bird.png?i=%d", i)})
	}
	b, _ := json.Marshal(map[string]any{"created": 1, "model": "m", "data": data})
	return string(b)
}

// A vendor's answer names the images to download, as many as it likes, and
// all of them are held at once to be answered inline. Only so many are
// asked for, and only so many bytes kept; the others are answered by their
// URLs, none dropped.
func TestAnswersImagesAreFetchedWithinBounds(t *testing.T) {
	const named = maxAnswerImages + 9
	b64 := base64.StdEncoding.EncodeToString(pngBytes)
	for _, c := range []struct {
		name  string
		bytes int
		want  int
	}{
		{"by count", maxAnswerBytes, maxAnswerImages},
		// the second goes past the bytes: no third is asked for
		{"by size", len(pngBytes) + 1, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			was := maxAnswerBytes
			maxAnswerBytes = c.bytes
			t.Cleanup(func() { maxAnswerBytes = was })

			s, px := relayed(t, func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, manyURLs(named))
			})
			px.files["/bird.png"] = pngBytes
			setCodexImages(t, "relay/gpt-image-2.5-sunburst")

			judge := func(what, answer string, asked int) {
				t.Helper()
				data := gjson.Get(answer, "data").Array()
				if len(data) != named {
					t.Fatalf("%s: %d images of %d: %.300s", what, len(data), named, answer)
				}
				if asked != c.want {
					t.Errorf("%s: %d images were asked for, not %d", what, asked, c.want)
				}
				for i, d := range data {
					in, u := d.Get("b64_json").String(), d.Get("url").String()
					if i < c.want && (in != b64 || u != "") {
						t.Errorf("%s: image %d isn't inline: %.200s", what, i, d.Raw)
					}
					if i >= c.want && (in != "" || u != fmt.Sprintf("http://files.test/bird.png?i=%d", i)) {
						t.Errorf("%s: image %d isn't at its URL: %.200s", what, i, d.Raw)
					}
				}
			}

			w := codexBackendCall(t, s, "/images/generations", `{"model":"gpt-image-2","prompt":"a magpie"}`)
			n := len(px.got())
			judge("Codex's drawing", w.Body.String(), n)

			_, _, raw := postImages(t, s, "/v1/images/generations", "application/json",
				`{"model":"relay/gpt-image-2.5-sunburst","prompt":"a magpie","response_format":"b64_json"}`)
			judge("/v1/images", raw, len(px.got())-n)

			asked := 0
			client := publicClient
			publicClient = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
				asked++
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(pngBytes))), Request: r}, nil
			})}
			t.Cleanup(func() { publicClient = client })
			rec := &replyRecorder{header: http.Header{}}
			io.WriteString(&rec.body, manyURLs(named))
			said, _ := json.Marshal(s.imageMCPDrawn(rec, "", "http://127.0.0.1:3425", ""))
			if asked != c.want {
				t.Errorf("generate_image: %d images were asked for, not %d", asked, c.want)
			}
			for i := range named {
				at := fmt.Sprintf("keeps it at http://files.test/bird.png?i=%d for", i)
				if told := strings.Contains(string(said), at); told != (i >= c.want) {
					t.Errorf("generate_image: image %d, told of its URL: %v", i, told)
				}
			}
		})
	}
}
