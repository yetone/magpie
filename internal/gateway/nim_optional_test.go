package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

func TestNIMUnsupportedParameterList(t *testing.T) {
	request := []byte(`{"enable_thinking":true,"thinking":{"type":"enabled"},"metadata":{"session":"fixture"}}`)
	for _, tt := range []struct {
		name, reply string
		status      int
		want        []string
	}{
		{"report-literal", "NVIDIA NIM: Validation: Unsupported parameter(s): `enable_thinking`", 400, []string{"enable_thinking"}},
		{"parameter-list", "Validation: Unsupported parameter(s): `enable_thinking`, `thinking`", 400, []string{"thinking", "enable_thinking"}},
		{"plural", "Unsupported parameters: enable_thinking, thinking", 422, []string{"thinking", "enable_thinking"}},
		{"case", "UNSUPPORTED PARAMETER(S): `enable_thinking`", 400, []string{"enable_thinking"}},
		{"other-field", "Unsupported parameter(s): `enable_thinking_extra`", 400, nil},
		{"nested-field", "Unsupported parameter(s): `metadata.enable_thinking`", 400, nil},
		{"bare-nested-field", "Unsupported parameters: metadata.enable_thinking", 400, nil},
		{"array-field", "Unsupported parameters: enable_thinking[0]", 400, nil},
		{"nested-location", "Unsupported parameter(s): `enable_thinking` at 'metadata'", 400, nil},
		{"value-error", `{"error":{"message":"Unsupported parameter(s): ` + "`enable_thinking`" + `","code":"unsupported_value"}}`, 400, nil},
		{"input-echo", `{"detail":[{"loc":["body","metadata"],"type":"dict_type","input":"Unsupported parameter(s): ` + "`enable_thinking`" + `"}]}`, 422, nil},
		{"rate-limit", "Unsupported parameter(s): `enable_thinking`", 429, nil},
	} {
		for _, proxy := range []string{"direct", "litellm", "openrouter"} {
			t.Run(tt.name+"/"+proxy, func(t *testing.T) {
				reply := tt.reply
				if proxy != "direct" {
					reply = optionalFieldProxyFault(proxy, reply)
				}
				if got := refusedOptional(tt.status, []byte(reply), request); !slices.Equal(got, tt.want) {
					t.Errorf("refused %v, want %v", got, tt.want)
				}
			})
		}
	}
}

func TestNIMUnsupportedThinkingRetriedWithEffort(t *testing.T) {
	for _, effort := range []string{"high", "max"} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", effort, stream), func(t *testing.T) {
				fresh(t)
				for _, id := range []string{"nim", "other"} {
					if err := provider.Save(provider.Provider{ID: id, Name: id, Preset: "nvidia", Key: "fixture-" + id, Chat: "https://integrate.api.nvidia.com/v1", Models: []string{"deepseek-ai/deepseek-v4.1-flash"}}); err != nil {
						t.Fatal(err)
					}
				}
				var sent [][]byte
				s := New()
				s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					if r.URL.Host != "integrate.api.nvidia.com" || r.URL.Path != "/v1/chat/completions" {
						t.Errorf("reached %s, want configured Chat endpoint", r.URL)
					}
					body, err := io.ReadAll(r.Body)
					if err != nil {
						return nil, err
					}
					sent = append(sent, body)
					rec := httptest.NewRecorder()
					rec.Header().Set("Content-Type", "application/json")
					if r.Header.Get("Authorization") == "Bearer fixture-nim" && gjson.GetBytes(body, "enable_thinking").Exists() {
						rec.WriteHeader(http.StatusBadRequest)
						io.WriteString(rec, "{\"error\":{\"message\":\"Validation: Unsupported parameter(s): `enable_thinking`\",\"type\":\"invalid_request_error\"}}")
					} else if gjson.GetBytes(body, "stream").Bool() {
						rec.Header().Set("Content-Type", "text/event-stream")
						io.WriteString(rec, optionalFieldReply(provider.Chat))
					} else {
						io.WriteString(rec, `{"id":"c1","object":"chat.completion","model":"deepseek-ai/deepseek-v4.1-flash","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":7,"completion_tokens":1}}`)
					}
					return rec.Result(), nil
				})}
				request := fmt.Sprintf(`{"model":"nim/deepseek-ai/deepseek-v4.1-flash","reasoning_effort":%q,"enable_thinking":true,"thinking":{"type":"enabled"},"metadata":{"session":"fixture"},"stream":%t,"messages":[{"role":"user","content":"hi"}]}`, effort, stream)
				for turn, wantCalls := range []int{2, 1} {
					sent = nil
					rec := httptest.NewRecorder()
					s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(request)))
					if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ok") || len(sent) != wantCalls {
						t.Fatalf("turn %d: status %d after %d calls, want 200 after %d: %s", turn+1, rec.Code, len(sent), wantCalls, rec.Body.String())
					}
					last := sent[len(sent)-1]
					if gjson.GetBytes(last, "enable_thinking").Exists() || gjson.GetBytes(last, "reasoning_effort").String() != effort || gjson.GetBytes(last, "thinking.type").String() != "enabled" || gjson.GetBytes(last, "metadata.session").String() != "fixture" {
						t.Errorf("turn %d changed an unrelated field or kept the refused switch: %s", turn+1, last)
					}
				}
				sent = nil
				other := strings.Replace(request, `"model":"nim/`, `"model":"other/`, 1)
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(other)))
				if rec.Code != http.StatusOK || len(sent) != 1 || !gjson.GetBytes(sent[0], "enable_thinking").Bool() {
					t.Errorf("another provider lost the switch: status %d after %d calls", rec.Code, len(sent))
				}
			})
		}
	}
}
