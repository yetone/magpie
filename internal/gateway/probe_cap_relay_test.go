package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func relayProbeFrames(proto provider.Protocol, mode string) string {
	withoutDone := strings.HasPrefix(mode, "no-done-")
	mode = strings.TrimPrefix(mode, "no-done-")
	withoutStop := strings.HasPrefix(mode, "no-stop-")
	mode = strings.TrimPrefix(mode, "no-stop-")
	if mode == "partial-multi" {
		mode = "multi"
	}
	var frames []string
	if proto == provider.Anthropic {
		frames = probeCapStream("m1")
		if mode == "text" {
			frames = []string{anthStart("m1", 5), `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`, `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"The user says hi"}}`, `{"type":"content_block_stop","index":0}`}
		}
		if mode == "tool" {
			frames = []string{anthStart("m1", 5), `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"tool_probe","name":"echo","input":{}}}`, `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"text\":\"The user says hi\"}"}}`, `{"type":"content_block_stop","index":0}`}
		}
		if mode == "empty" {
			frames = frames[:1]
		}
		if mode == "complete" {
			frames = append(frames, `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`, `{"type":"message_stop"}`)
		}
		if mode == "stopped" {
			frames = append(frames, `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`)
		}
		if mode == "error" {
			frames = append(frames, `{"type":"error","error":{"type":"invalid_request_error","message":"fixture refused this reply"}}`)
		}
	} else {
		frames = []string{
			`{"type":"response.created","sequence_number":0,"response":{"id":"resp_probe","object":"response","created_at":1790000000,"status":"in_progress","model":"m1","output":[],"metadata":{"fixture":"keep"}}}`,
			`{"type":"response.output_item.added","sequence_number":1,"output_index":0,"item":{"id":"rs_probe","type":"reasoning","summary":[]}}`,
			`{"type":"response.reasoning_summary_text.delta","sequence_number":2,"item_id":"rs_probe","output_index":0,"summary_index":0,"delta":"The user says hi"}`,
			`{"type":"response.output_item.done","sequence_number":3,"output_index":0,"item":{"id":"rs_probe","type":"reasoning","status":"completed","summary":[{"type":"summary_text","text":"The user says hi"}]}}`,
		}
		if mode == "text" {
			frames = append(frames[:1],
				`{"type":"response.output_item.added","sequence_number":1,"output_index":0,"item":{"id":"msg_probe","type":"message","role":"assistant","content":[]}}`,
				`{"type":"response.output_text.delta","sequence_number":2,"item_id":"msg_probe","output_index":0,"content_index":0,"delta":"The user says hi"}`,
				`{"type":"response.output_item.done","sequence_number":3,"output_index":0,"item":{"id":"msg_probe","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"The user says hi","annotations":[]}]}}`)
		}
		if mode == "tool" {
			frames = append(frames[:1],
				`{"type":"response.output_item.added","sequence_number":1,"output_index":0,"item":{"id":"fc_probe","type":"function_call","call_id":"call_probe","name":"echo","arguments":""}}`,
				`{"type":"response.function_call_arguments.delta","sequence_number":2,"item_id":"fc_probe","output_index":0,"delta":"{\"text\":\"The user says hi\"}"}`,
				`{"type":"response.output_item.done","sequence_number":3,"output_index":0,"item":{"id":"fc_probe","type":"function_call","status":"completed","call_id":"call_probe","name":"echo","arguments":"{\"text\":\"The user says hi\"}"}}`)
		}
		if mode == "multi" {
			frames = append(frames,
				`{"type":"response.output_item.added","sequence_number":4,"output_index":2,"item":{"id":"msg_second","type":"message","role":"assistant","content":[]}}`,
				`{"type":"response.output_text.delta","sequence_number":5,"item_id":"msg_second","output_index":2,"content_index":3,"delta":"The second output"}`)
		}
		if mode == "empty" {
			frames = frames[:1]
		}
		if mode == "complete" || mode == "stopped" {
			frames = append(frames, `{"type":"response.completed","sequence_number":4,"response":{"id":"resp_probe","object":"response","created_at":1790000000,"status":"completed","model":"m1","output":[],"usage":{"input_tokens":5,"output_tokens":7}}}`)
		}
		if mode == "error" {
			frames = append(frames, `{"type":"response.failed","sequence_number":4,"response":{"id":"resp_probe","error":{"code":"invalid_request_error","message":"fixture refused this reply"}}}`)
		}
	}
	if mode == "no-start" {
		frames = frames[1:]
	}
	var out strings.Builder
	for _, frame := range frames {
		if withoutStop && strings.Contains(frame, `"type":"content_block_stop"`) {
			continue
		}
		if withoutDone && strings.Contains(frame, `"type":"response.output_item.done"`) {
			continue
		}
		out.WriteString("data: " + frame + "\n\n")
	}
	if mode == "many-events" {
		frame := `data: {"type":"ping","padding":"` + strings.Repeat("x", 4096) + "\"}\n\n"
		for range 257 {
			out.WriteString(frame)
		}
	}
	if mode == "half" {
		out.WriteString(`data: {"type":`)
	}
	if mode == "event-only" {
		out.WriteString("event: content_block_delta\n")
	}
	return out.String()
}

func TestRelayedProbeCapEndsAtLength(t *testing.T) {
	for _, proto := range []provider.Protocol{provider.Anthropic, provider.Responses} {
		cases := []struct {
			name, mode string
			cap        int
			inferred   bool
		}{
			{"one", "short", 1, true},
			{"reported", "short", 16, true},
			{"upper-bound", "short", 1024, true},
			{"text", "text", 16, true},
			{"tool", "tool", 16, true},
			{"past-bound", "short", 1025, false},
			{"uncapped", "short", 0, false},
			{"empty", "empty", 16, false},
			{"complete", "complete", 16, false},
			{"error", "error", 16, false},
			{"abrupt", "abrupt", 16, false},
			{"half-event", "half", 16, false},
			{"event-name-only", "event-only", 16, false},
			{"cancelled", "cancelled", 16, false},
			{"no-start", "no-start", 16, false},
			{"stopped", "stopped", 16, false},
			{"many-events", "many-events", 16, false},
		}
		if proto == provider.Responses {
			for _, mode := range []string{"no-done-thinking", "no-done-text", "no-done-tool", "no-done-multi", "partial-multi"} {
				cases = append(cases, struct {
					name, mode string
					cap        int
					inferred   bool
				}{mode, mode, 16, false})
			}
		} else {
			for _, mode := range []string{"no-stop-thinking", "no-stop-text", "no-stop-tool"} {
				cases = append(cases, struct {
					name, mode string
					cap        int
					inferred   bool
				}{mode, mode, 16, false})
			}
		}
		for _, tc := range cases {
			t.Run(string(proto)+"/"+tc.name, func(t *testing.T) {
				fresh(t)
				p := provider.Provider{ID: "up", Name: "UP", Key: "fixture-key", Models: []string{"m1"}}
				path, capField := "/v1/messages", "max_tokens"
				if proto == provider.Anthropic {
					p.Anthropic = "https://relay-probe.invalid"
				} else {
					p.Responses = "https://relay-probe.invalid/v1"
					path, capField = "/v1/responses", "max_output_tokens"
				}
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
				wire := relayProbeFrames(proto, tc.mode)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				var calls atomic.Int32
				s := New()
				s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
					calls.Add(1)
					if r.URL.Host != "relay-probe.invalid" || r.URL.Path != path {
						t.Errorf("unexpected probe request: %s", r.URL)
					}
					var body io.Reader = strings.NewReader(wire)
					if tc.mode == "abrupt" {
						body = io.MultiReader(body, failedBodyReader{})
					}
					if tc.mode == "cancelled" {
						body = &relayProbeCancelReader{Reader: body, cancel: cancel}
					}
					return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(body), Request: r}, nil
				})
				body := `{"model":"up/m1","stream":true,"messages":[{"role":"user","content":"hi"}],"input":"hi"`
				if tc.cap != 0 {
					body += fmt.Sprintf(`,"%s":%d`, capField, tc.cap)
				}
				r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body+`}`)).WithContext(ctx)
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set(provider.WaitHeader, "1")
				w := httptest.NewRecorder()
				s.Handler().ServeHTTP(w, r)
				if calls.Load() != 1 || w.Code != http.StatusOK {
					t.Fatalf("probe reply: %d after %d requests: %s", w.Code, calls.Load(), w.Body.String())
				}
				var terminal []map[string]any
				openBlocks := map[float64]bool{}
				readSSE(strings.NewReader(w.Body.String()), func(_, data string) error {
					var event map[string]any
					if err := json.Unmarshal([]byte(data), &event); err != nil {
						t.Errorf("client received invalid event %q: %v", data, err)
						return nil
					}
					if typ, _ := event["type"].(string); lastEvent(typ) {
						terminal = append(terminal, event)
					}
					if proto == provider.Anthropic {
						index, _ := event["index"].(float64)
						switch event["type"] {
						case "content_block_start":
							openBlocks[index] = true
						case "content_block_stop":
							delete(openBlocks, index)
						case "message_delta", "message_stop":
							if len(openBlocks) != 0 {
								t.Errorf("client received a message ending with open blocks: %v", openBlocks)
							}
						}
					}
					return nil
				})
				if tc.mode == "cancelled" {
					if len(terminal) != 0 || strings.Contains(w.Body.String(), `"stop_reason":"max_tokens"`) || strings.Contains(w.Body.String(), `"status":"incomplete"`) {
						t.Errorf("cancelled reply given a synthetic end: %s", w.Body.String())
					}
					return
				}
				if len(terminal) != 1 {
					t.Fatalf("expected one terminal event, got %d: %s", len(terminal), w.Body.String())
				}
				end := terminal[0]
				if tc.inferred {
					if proto == provider.Anthropic {
						if end["type"] != "message_stop" || !strings.Contains(w.Body.String(), `"stop_reason":"max_tokens"`) {
							t.Errorf("short Anthropic probe lacks its length ending: %s", w.Body.String())
						}
					} else {
						resp, _ := end["response"].(map[string]any)
						details, _ := resp["incomplete_details"].(map[string]any)
						metadata, _ := resp["metadata"].(map[string]any)
						output, _ := resp["output"].([]any)
						if end["type"] != "response.incomplete" || end["sequence_number"] != float64(4) || resp["id"] != "resp_probe" || resp["created_at"] != float64(1790000000) || resp["status"] != "incomplete" || details["reason"] != "max_output_tokens" || metadata["fixture"] != "keep" || len(output) != 1 {
							t.Fatalf("short Responses probe lost its native tail: %s", w.Body.String())
						}
						item, _ := output[0].(map[string]any)
						wantID := "rs_probe"
						if tc.mode == "text" {
							wantID = "msg_probe"
						} else if tc.mode == "tool" {
							wantID = "fc_probe"
						}
						if item["id"] != wantID || !strings.Contains(w.Body.String(), "The user says hi") {
							t.Errorf("native response output changed: %v", item)
						}
					}
				} else if tc.mode == "complete" || tc.mode == "stopped" && proto == provider.Responses {
					want := map[provider.Protocol]string{provider.Anthropic: "message_stop", provider.Responses: "response.completed"}[proto]
					if end["type"] != want {
						t.Errorf("complete reply changed: %s", w.Body.String())
					}
				} else if end["type"] != "error" && end["type"] != "response.failed" {
					t.Errorf("non-probe cut/error treated as length: terminal=%v, bytes=%d", end["type"], w.Body.Len())
				}
			})
		}
	}
}

type relayProbeCancelReader struct {
	io.Reader
	cancel context.CancelFunc
}

func (r *relayProbeCancelReader) Read(b []byte) (int, error) {
	n, err := r.Reader.Read(b)
	if err == io.EOF {
		r.cancel()
	}
	return n, err
}

func TestRelayedGeminiProbeStillCut(t *testing.T) {
	for _, cap := range []int{16, 1024} {
		t.Run(fmt.Sprint(cap), func(t *testing.T) {
			fresh(t)
			p := provider.Provider{ID: "up", Name: "UP", Key: "k", Models: []string{"m1"}, Gemini: "https://relay-probe.invalid/v1beta"}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			s := New()
			var calls atomic.Int32
			s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				if r.URL.Host != "relay-probe.invalid" || r.URL.Path != "/v1beta/models/m1:streamGenerateContent" {
					t.Errorf("unexpected Gemini probe: %s", r.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"The user says hi"}]}}],"usageMetadata":{"candidatesTokenCount":5}}` + "\n\n")), Request: r}, nil
			})
			body := fmt.Sprintf(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"maxOutputTokens":%d}}`, cap)
			r := httptest.NewRequest(http.MethodPost, "/v1beta/models/up/m1:streamGenerateContent?alt=sse", strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set(provider.WaitHeader, "1")
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if calls.Load() != 1 || w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "ended before it was complete") || strings.Contains(w.Body.String(), "MAX_TOKENS") {
				t.Fatalf("Gemini cut probe given a length end: %d after %d calls: %s", w.Code, calls.Load(), w.Body.String())
			}
		})
	}
}
