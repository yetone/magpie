package gateway

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// A plugin's Gemini model on Vertex AI (the GCP AI plugin's project
// endpoint) is asked for its call arguments in pieces when its Chat client
// opted in, as Vertex AI's own provider is (#9072): the Code Assist
// envelope the gateway hands a plugin never carried the flag, so the
// client's opt-in was dropped there. Google's Gemini API doesn't take the
// field, so a plugin sending there is never asked it.
func TestPluginGeminiStreamsArgumentsOnVertex(t *testing.T) {
	bun := testenv.Bun(t)
	fresh(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)

	var mu sync.Mutex
	var bodies []string
	testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if !gjson.GetBytes(b, "toolConfig.functionCallingConfig.streamFunctionCallArguments").Bool() {
			fmt.Fprint(w, "data: "+`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"write","args":{"content":"whole"}}}]},"finishReason":"STOP"}]}`+"\n\n")
			return
		}
		// Google's documented shape: the name once, a string in pieces
		// (cut inside a multi-byte character's word and right after an
		// escape), the string ended by its path alone, then an empty
		// functionCall with no willContinue to end the call.
		for _, c := range []string{
			`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"write","partialArgs":[{"jsonPath":"$.n","numberValue":2}],"willContinue":true}}]}}]}`,
			`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"partialArgs":[{"jsonPath":"$.content","stringValue":"say \"hi\\","willContinue":true}],"willContinue":true}}]}}]}`,
			`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"partialArgs":[{"jsonPath":"$.content","stringValue":"n\" 青","willContinue":true}],"willContinue":true}}]}}]}`,
			`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"partialArgs":[{"jsonPath":"$.content","stringValue":"灯"}],"willContinue":true}}]}}]}`,
			`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{}}]},"finishReason":"STOP"}]}`,
		} {
			fmt.Fprint(w, "data: "+c+"\n\n")
		}
	}))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")

	const tools = `"tools":[{"type":"function","function":{"name":"write","parameters":{"type":"object","properties":{"content":{"type":"string"},"n":{"type":"number"}}}}}],` +
		`"tool_choice":{"type":"function","function":{"name":"write"}}`
	for _, c := range []struct {
		name, base, options string
		want                bool
	}{
		{"vertex", "https://us-central1-aiplatform.googleapis.com/v1beta1/projects/p/locations/us-central1/publishers/google", `"stream":true,` + streamToolConfig, true},
		{"vertex global", "https://aiplatform.googleapis.com/v1beta1/projects/p/locations/global/publishers/google", `"stream":true,` + streamToolConfig, true},
		{"vertex not asked", "https://aiplatform.googleapis.com/v1beta1/projects/p/locations/global/publishers/google", `"stream":true`, false},
		{"vertex whole reply", "https://aiplatform.googleapis.com/v1beta1/projects/p/locations/global/publishers/google", `"stream":false,` + streamToolConfig, false},
		{"gemini api", "https://generativelanguage.googleapis.com/v1beta", `"stream":true,` + streamToolConfig, false},
		{"a relay", "https://relay.example/v1beta", `"stream":true,` + streamToolConfig, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("FAKE_GEMINI_BASE", c.base)
			plugin.Settle()
			if _, err := plugin.Add(ctx, abs); err != nil {
				t.Fatal(err)
			}
			if _, err := plugin.Providers(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := plugin.APIKey(ctx, "fakeco", 0, nil, "k1", plugin.NewAccount); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			bodies = nil
			mu.Unlock()
			rec := vertexPost(New(), "/v1/chat/completions", `{"model":"fakeco/gemini-3.8-flash",`+c.options+`,`+tools+`,
				"messages":[{"role":"user","content":"Write a note."}]}`)
			if rec.Code != http.StatusOK {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
			mu.Lock()
			sent := append([]string(nil), bodies...)
			mu.Unlock()
			if len(sent) != 1 {
				t.Fatalf("the vendor was asked %d times", len(sent))
			}
			fc := gjson.Get(sent[0], "toolConfig.functionCallingConfig")
			if fc.Get("streamFunctionCallArguments").Exists() != c.want || fc.Get("mode").Str != "ANY" || fc.Get("allowedFunctionNames.0").Str != "write" {
				t.Errorf("functionCallingConfig = %s, want streamFunctionCallArguments only if %t, beside tool_choice's mode and name", fc.Raw, c.want)
			}
			if !strings.Contains(c.options, `"stream":true`) {
				return
			}
			var args string
			var pieces int
			if err := readSSE(strings.NewReader(rec.Body.String()), func(_, data string) error {
				for _, call := range gjson.Get(data, "choices.0.delta.tool_calls").Array() {
					if call.Get("index").Int() != 0 {
						t.Errorf("call index %s", call.Get("index").Raw)
					}
					if p := call.Get("function.arguments").Str; p != "" {
						args += p
						pieces++
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			want := `{"content":"whole"}`
			if c.want {
				want = `{"n":2,"content":"say \"hi\\n\" 青灯"}`
				if pieces < 3 {
					t.Errorf("the arguments came in %d pieces, want them as Google streamed them", pieces)
				}
			}
			if args != want || !gjson.Valid(args) {
				t.Errorf("arguments %s, want %s", args, want)
			}
		})
	}
}
