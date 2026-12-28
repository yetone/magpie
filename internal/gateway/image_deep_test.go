package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// inResults is inner in n tool results in one another, as proto writes them.
func inResults(proto provider.Protocol, inner string, n int) string {
	if proto == provider.Gemini {
		return inLevels(`{"functionResponse":{"name":"look","response":{"a":1},"parts":[`, inner, `]}}`, n)
	}
	return inLevels(`{"type":"tool_result","tool_use_id":"toolu_x","content":[`, inner, `]}`, n)
}

// An image in tool results in one another was looked for by finding each
// level's blocks' ends anew, all that is inside read once a level: a
// megabyte of text and an image 4,000 deep took five seconds of CPU.
func TestDeepToolResultsAreReadInOneGo(t *testing.T) {
	up := setup(t, provider.Chat, &fake{t: t})
	up.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, `{"error":{"message":"no","type":"invalid_request_error"}}`)
	})
	h := New().Handler()
	size := 2 * deepSize()
	fill := func(block string) string { return strings.Repeat(block+",", max(1, size/len(block))) }
	for _, c := range []struct {
		name, path, body, block, image string
		proto                          provider.Protocol
		deep                           int
	}{
		{"tool_result", "/v1/messages",
			`{"model":"fake/m1","max_tokens":64,"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":[{"type":"tool_use","id":"toolu_x","name":"look","input":{}}]},{"role":"user","content":[%s]}]}`,
			`{"type":"text","text":"%s"}`, `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}}`,
			provider.Anthropic, 4000},
		{"functionResponse", "/v1beta/models/fake/m1:generateContent",
			`{"contents":[{"role":"user","parts":[{"text":"hi"}]},{"role":"model","parts":[{"functionCall":{"name":"look","args":{}}}]},{"role":"user","parts":[%s]}]}`,
			`{"text":"%s"}`, `{"inlineData":{"mimeType":"image/png","data":"iVBORw0KGgo="}}`,
			provider.Gemini, 3000},
	} {
		for _, words := range []string{strings.Repeat("x", size), "x"} {
			body := fmt.Sprintf(c.body, inResults(c.proto, fill(fmt.Sprintf(c.block, words))+c.image, c.deep))
			inOneGo(t, fmt.Sprintf("%s %d deep, texts of %d", c.name, c.deep, len(words)), func() {
				noRests()
				r := httptest.NewRequest("POST", c.path, strings.NewReader(body))
				r.Header.Set("Content-Type", "application/json")
				h.ServeHTTP(httptest.NewRecorder(), r)
			})
		}
	}
}

// A tool's image is found in its result as before, and the look and the
// swap stop at the same depth.
func TestImagesInToolResultsAreStillFound(t *testing.T) {
	for proto, image := range map[provider.Protocol]string{
		provider.Anthropic: `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGk="}}`,
		provider.Gemini:    `{"inlineData":{"mimeType":"image/png","data":"aGk="}}`,
	} {
		for n := range imagesDeep + 3 {
			blocks := "[" + inResults(proto, image, n) + "]"
			found := 0
			out, swapped, err := swapImageBlocks(proto, json.RawMessage(blocks), true, false, true, imagesDeep, func(at imageAt) (json.RawMessage, error) {
				found++
				if at.Tool != (n > 0) {
					t.Errorf("%s, %d deep: Tool is %v", proto, n, at.Tool)
				}
				return json.RawMessage(`{"text":"gone"}`), nil
			})
			want := n <= imagesDeep
			if err != nil || swapped != want || (found == 1) != want || anyImageIn(proto, []byte(blocks), imagesDeep) != want {
				t.Errorf("%s, %d deep: swapped %v, found %d, %v", proto, n, swapped, found, err)
			}
			if !json.Valid(out) || strings.Contains(string(out), "gone") != want || !want && string(out) != blocks {
				t.Errorf("%s, %d deep: %s", proto, n, out)
			}
		}
	}
}
