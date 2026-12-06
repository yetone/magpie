package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A refusal of none inside an HTTP 200 stream gets the same lowest-effort
// retry as an HTTP 400, before any reply reaches the client (#4311).
func TestStreamEffortRefusalRetriesBeforeContent(t *testing.T) {
	for _, up := range []provider.Protocol{provider.Chat, provider.Responses} {
		for _, client := range []struct {
			from               provider.Protocol
			path, body, effort string
			noStatus           bool
		}{
			{provider.Chat, "/v1/chat/completions", `{"model":"fixture/m1","stream":true,"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"none"}`, "none", false},
			{provider.Responses, "/v1/responses", `{"model":"fixture/m1","stream":true,"input":"hi","reasoning":{"effort":"none"}}`, "none", false},
			{provider.Anthropic, "/v1/messages", `{"model":"fixture/m1","stream":true,"max_tokens":8192,"messages":[{"role":"user","content":"hi"}],"thinking":{"type":"disabled"}}`, "none", false},
			{provider.Chat, "/v1/chat/completions", `{"model":"fixture/m1","stream":true,"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"minimal"}`, "minimal", false},
			{provider.Responses, "/v1/responses", `{"model":"fixture/m1","stream":true,"input":"hi","reasoning":{"effort":"minimal"}}`, "minimal", false},
			{provider.Chat, "/v1/chat/completions", `{"model":"fixture/m1","stream":true,"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"none"}`, "none", true},
			{provider.Responses, "/v1/responses", `{"model":"fixture/m1","stream":true,"input":"hi","reasoning":{"effort":"none"}}`, "none", true},
			{provider.Anthropic, "/v1/messages", `{"model":"fixture/m1","stream":true,"max_tokens":8192,"messages":[{"role":"user","content":"hi"}],"thinking":{"type":"disabled"}}`, "none", true},
		} {
			// A translated minimal is already low by effortOf's contract.
			// Only a relayed minimal can reach this refusal unchanged.
			if client.effort == "minimal" && up != client.from {
				continue
			}
			name := string(up) + "/" + string(client.from) + "/" + client.effort
			if client.noStatus {
				name += "/unspecified status"
			}
			t.Run(name, func(t *testing.T) {
				fresh(t)
				var mu sync.Mutex
				var efforts []string
				vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					b, _ := io.ReadAll(r.Body)
					e := bodyEffort(up, b)
					mu.Lock()
					efforts = append(efforts, e)
					mu.Unlock()
					w.Header().Set("Content-Type", "text/event-stream")
					if e == client.effort {
						if up == provider.Chat {
							io.WriteString(w, "data: {\"id\":\"c1\",\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\n")
						} else {
							io.WriteString(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"r1\",\"status\":\"in_progress\"}}\n\n")
						}
						levels := "'low', 'medium', 'high'"
						if client.effort == "minimal" {
							levels = "'none', " + levels
						} else if up != client.from && client.from != provider.Anthropic {
							levels = "'minimal', " + levels
						}
						failure := map[string]any{"message": fmt.Sprintf("Unsupported value: '%s' is not supported. Supported values are: %s.", e, levels)}
						if !client.noStatus {
							failure["type"], failure["code"] = "invalid_request_error", 400
						}
						event := map[string]any{"error": failure}
						if up == provider.Responses {
							event = map[string]any{"type": "response.failed", "response": map[string]any{"id": "r1", "status": "failed", "error": failure}}
						}
						raw, _ := json.Marshal(event)
						fmt.Fprintf(w, "data: %s\n\n", raw)
						return
					}
					if up == provider.Chat {
						io.WriteString(w, chatHi)
					} else {
						io.WriteString(w, responsesHi)
					}
				}))
				defer vendor.Close()
				p := provider.Provider{ID: "fixture", Name: "Fixture", Key: "fixture", Models: []string{"m1"}}
				if up == provider.Chat {
					p.Chat = vendor.URL + "/v1"
				} else {
					p.Responses = vendor.URL + "/v1"
				}
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
				if err := provider.SetModelEfforts("fixture/m1", []string{"none", "minimal", "low", "medium", "high"}); err != nil {
					t.Fatal(err)
				}
				s := New()
				for turn, want := range [][]string{{client.effort, "low"}, {"low"}} {
					mu.Lock()
					efforts = nil
					mu.Unlock()
					res := httptest.NewRecorder()
					s.Handler().ServeHTTP(res, httptest.NewRequest("POST", client.path, strings.NewReader(client.body)))
					var text strings.Builder
					decode := decoder(client.from)
					if err := readSSE(strings.NewReader(res.Body.String()), func(_, data string) error {
						return decode(data, func(ev Event) {
							if ev.Kind == KText {
								text.WriteString(ev.Text)
							}
						})
					}); err != nil {
						t.Fatal(err)
					}
					mu.Lock()
					got := slices.Clone(efforts)
					mu.Unlock()
					if res.Code != 200 || text.String() != "hi" || !slices.Equal(got, want) {
						t.Fatalf("turn %d: status %d, text %q, efforts %v, want %v; %s", turn+1, res.Code, text.String(), got, want, res.Body.String())
					}
					route := lastRoute(s)
					if len(route.Tries) != len(want) || route.Tries[len(route.Tries)-1].Effort != "low" {
						t.Fatalf("turn %d: tries %+v, want %d tries ending at low", turn+1, route.Tries, len(want))
					}
					for _, attempt := range route.Tries {
						if attempt.Rest != nil {
							t.Fatalf("reasoning effort refusal rested the account: %+v", attempt)
						}
					}
				}
				if client.effort == "minimal" {
					// The same error explicitly allows none, so learning the
					// refused level must not disable all reasoning-off values.
					mu.Lock()
					efforts = nil
					mu.Unlock()
					body := withBodyEffort(client.from, []byte(client.body), "none")
					res := httptest.NewRecorder()
					s.Handler().ServeHTTP(res, httptest.NewRequest("POST", client.path, strings.NewReader(string(body))))
					mu.Lock()
					got := slices.Clone(efforts)
					mu.Unlock()
					if res.Code != 200 || !slices.Equal(got, []string{"none"}) {
						t.Fatalf("the supported none was changed after minimal refused: status %d, efforts %v", res.Code, got)
					}
				}
			})
		}
	}
}

// An effort retry must not duplicate text or a call the client already
// has, rewrite another error, override errors=pass, or repeat at low.
func TestStreamEffortRefusalRetryBoundaries(t *testing.T) {
	const failure = `data: {"error":{"message":"Unsupported reasoning effort. Supported values are: 'low', 'medium', 'high'.","type":"invalid_request_error","code":400}}` + "\n\n"
	for _, c := range []struct {
		name, effort, reply, text string
		pass                      bool
		calls                     int
	}{
		{"after text", "none", `data: {"id":"c1","choices":[{"delta":{"content":"keep this text"}}]}` + "\n\n" + failure, "keep this text", false, 1},
		{"after call", "none", `data: {"id":"c1","choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_one","type":"function","function":{"name":"read_file","arguments":"{}"}}]}}]}` + "\n\n" + failure, "read_file", false, 1},
		{"no levels named", "none", `data: {"error":{"message":"invalid max_tokens","type":"invalid_request_error","code":400}}` + "\n\n", "", false, 1},
		{"higher effort", "high", failure, "", false, 1},
		{"errors pass", "none", failure, "", true, 1},
		{"low is refused too", "none", failure, "", false, 2},
	} {
		for _, path := range []string{"/v1/chat/completions", "/v1/responses"} {
			t.Run(c.name+path, func(t *testing.T) {
				f := &fake{t: t, reply: c.reply}
				up := setup(t, provider.Chat, f)
				if c.pass {
					if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: up.URL + "/v1", Models: []string{"m1"}, PassErrors: true}); err != nil {
						t.Fatal(err)
					}
				}
				if err := provider.SetModelEfforts("fake/m1", []string{"none", "low", "medium", "high"}); err != nil {
					t.Fatal(err)
				}
				body := fmt.Sprintf(`{"model":"fake/m1","stream":true,"messages":[{"role":"user","content":"hi"}],"reasoning_effort":%q}`, c.effort)
				if path == "/v1/responses" {
					body = fmt.Sprintf(`{"model":"fake/m1","stream":true,"input":"hi","reasoning":{"effort":%q}}`, c.effort)
				}
				s := New()
				res := httptest.NewRecorder()
				s.Handler().ServeHTTP(res, httptest.NewRequest("POST", path, strings.NewReader(body)))
				if f.calls != c.calls || !strings.Contains(res.Body.String(), c.text) {
					t.Fatalf("asked %d times, want %d, response %d %s", f.calls, c.calls, res.Code, res.Body.String())
				}
				if c.calls == 1 && bodyEffort(provider.Chat, f.got) != c.effort {
					t.Fatalf("changed the effort on a request that must not retry: %s", f.got)
				}
				if c.calls == 2 && bodyEffort(provider.Chat, f.got) != "low" {
					t.Fatalf("the second refusal was not at low: %s", f.got)
				}
			})
		}
	}
}

// An account failure can quote the same supported levels, and ordinary
// request errors can use low and medium without refusing reasoning.
func TestStreamOtherFailuresDoNotLearnEffort(t *testing.T) {
	for _, c := range []struct {
		name, message string
		status        int
	}{
		{"unauthorized", "Unsupported value: 'none' is not supported. Supported values are: 'low', 'medium', 'high'.", 401},
		{"forbidden", "Unsupported value: 'none' is not supported. Supported values are: 'low', 'medium', 'high'.", 403},
		{"rate limited", "Unsupported value: 'none' is not supported. Supported values are: 'low', 'medium', 'high'.", 429},
		{"unavailable", "Unsupported value: 'none' is not supported. Supported values are: 'low', 'medium', 'high'.", 503},
		{"business request", "Inventory priority must be low, medium or high", 400},
		{"business without status", "Unsupported shipping priority. Supported values are: 'low', 'medium', 'high'.", 0},
	} {
		for _, path := range []string{"/v1/chat/completions", "/v1/responses"} {
			t.Run(c.name+path, func(t *testing.T) {
				fresh(t)
				var mu sync.Mutex
				var efforts []string
				refuse := true
				vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					b, _ := io.ReadAll(r.Body)
					mu.Lock()
					efforts = append(efforts, bodyEffort(provider.Chat, b))
					fail := refuse
					refuse = false
					mu.Unlock()
					w.Header().Set("Content-Type", "text/event-stream")
					if fail {
						e := map[string]any{"message": c.message}
						if c.status != 0 {
							e["status"] = c.status
						}
						raw, _ := json.Marshal(map[string]any{"error": e})
						fmt.Fprintf(w, "data: %s\n\n", raw)
						return
					}
					io.WriteString(w, chatHi)
				}))
				defer vendor.Close()
				if err := provider.Save(provider.Provider{ID: "fixture", Name: "Fixture", Key: "fixture", Chat: vendor.URL + "/v1", Models: []string{"m1"}}); err != nil {
					t.Fatal(err)
				}
				if err := provider.SetModelEfforts("fixture/m1", []string{"none", "low", "medium", "high"}); err != nil {
					t.Fatal(err)
				}
				body := `{"model":"fixture/m1","stream":true,"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"none"}`
				if path == "/v1/responses" {
					body = `{"model":"fixture/m1","stream":true,"input":"hi","reasoning":{"effort":"none"}}`
				}
				s := New()
				for turn := range 2 {
					// A legitimate account rest must not hide the next request's
					// effort; this check isolates the learned parameter refusal.
					noRests()
					res := httptest.NewRecorder()
					s.Handler().ServeHTTP(res, httptest.NewRequest("POST", path, strings.NewReader(body)))
					mu.Lock()
					got := slices.Clone(efforts)
					efforts = nil
					mu.Unlock()
					if len(got) == 0 {
						t.Fatalf("turn %d made no upstream request: %d %s", turn+1, res.Code, res.Body.String())
					}
					for _, effort := range got {
						if effort != "none" {
							t.Fatalf("turn %d changed reasoning after another failure: efforts %v; %s", turn+1, got, res.Body.String())
						}
					}
					if turn == 1 && (res.Code != 200 || !strings.Contains(res.Body.String(), "hi")) {
						t.Fatalf("next turn did not recover: %d %s", res.Code, res.Body.String())
					}
				}
			})
		}
	}
}
