package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

const duplicateProviderPrefixBody = `{"error":{"message":"Trae CN: the model is not available to this account's plan","type":"permission_error","code":1005,"extra":{"trace":"t-9"}},"request_id":"req-77"}`

func savePrefixProvider(t *testing.T, proto provider.Protocol, body string) {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, body)
	}))
	t.Cleanup(up.Close)
	p := provider.Provider{ID: "trae-cn", Name: "Trae CN", Key: "k", Models: []string{"m"}}
	switch proto {
	case provider.Anthropic:
		p.Anthropic = up.URL
	default:
		p.Chat = up.URL + "/v1"
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
}

func TestSameAPIErrorDoesNotDuplicateProviderPrefix(t *testing.T) {
	fresh(t)
	savePrefixProvider(t, provider.Chat, duplicateProviderPrefixBody)
	code, body := post(t, "/v1/chat/completions", `{"model":"trae-cn/m","messages":[{"role":"user","content":"hi"}]}`)
	var got struct {
		Error struct {
			Message string         `json:"message"`
			Type    string         `json:"type"`
			Code    int            `json:"code"`
			Extra   map[string]any `json:"extra"`
		} `json:"error"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if code != http.StatusForbidden || got.Error.Message != "Trae CN: the model is not available to this account's plan (HTTP 403, 1005, request id req-77)" {
		t.Fatalf("same-api error message: %d %s", code, body)
	}
	if got.Error.Type != "permission_error" || got.Error.Code != 1005 || got.Error.Extra["trace"] != "t-9" || got.RequestID != "req-77" {
		t.Fatalf("same-api fields changed: %s", body)
	}
	if strings.Count(got.Error.Message, "Trae CN:") != 1 {
		t.Fatalf("same-api provider prefix duplicated: %q", got.Error.Message)
	}
}

func TestTranslatedErrorDoesNotDuplicateProviderPrefix(t *testing.T) {
	fresh(t)
	savePrefixProvider(t, provider.Anthropic, `{"type":"error","error":{"type":"permission_error","message":"Trae CN: the model is not available to this account's plan","code":1005,"details":["plan"]},"request_id":"req-77"}`)
	code, body := post(t, "/v1/chat/completions", `{"model":"trae-cn/m","messages":[{"role":"user","content":"hi"}]}`)
	var got struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if code != http.StatusForbidden || got.Error.Message != "Trae CN: the model is not available to this account's plan (HTTP 403, 1005, request id req-77)" {
		t.Fatalf("translated error message: %d %s", code, body)
	}
	if got.Error.Type != "permission_error" {
		t.Fatalf("translated fields changed: %s", body)
	}
	if strings.Count(got.Error.Message, "Trae CN:") != 1 {
		t.Fatalf("translated provider prefix duplicated: %q", got.Error.Message)
	}
}

func TestWriteVendorErrorFromDefaultDoesNotDuplicateProviderPrefix(t *testing.T) {
	p := provider.Provider{Name: "Trae CN"}
	res := &http.Response{
		StatusCode: http.StatusForbidden,
		Status:     "403 Forbidden",
		Header:     http.Header{"Content-Type": {"application/json"}},
	}
	rec := httptest.NewRecorder()
	status := writeVendorErrorFrom(rec, provider.Chat, provider.Chat, p, res, "", []byte(duplicateProviderPrefixBody))
	var got struct {
		Error struct {
			Message string         `json:"message"`
			Type    string         `json:"type"`
			Code    int            `json:"code"`
			Extra   map[string]any `json:"extra"`
		} `json:"error"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if status != http.StatusForbidden || rec.Code != http.StatusForbidden || got.Error.Message != "Trae CN: the model is not available to this account's plan (HTTP 403, 1005, request id req-77)" {
		t.Fatalf("default vendor error: %d/%d %s", status, rec.Code, rec.Body)
	}
	if got.Error.Type != "permission_error" || got.Error.Code != 1005 || got.Error.Extra["trace"] != "t-9" || got.RequestID != "req-77" {
		t.Fatalf("default vendor fields changed: %s", rec.Body)
	}
	if strings.Count(got.Error.Message, "Trae CN:") != 1 {
		t.Fatalf("default vendor prefix duplicated: %q", got.Error.Message)
	}

	rec = httptest.NewRecorder()
	custom := "Trae CN: custom explanation"
	writeVendorErrorFrom(rec, provider.Chat, provider.Chat, p, res, custom, []byte(`{"error":{"message":"the model is unavailable","type":"permission_error"}}`))
	if !strings.Contains(rec.Body.String(), "custom explanation") {
		t.Fatalf("custom message was replaced: %s", rec.Body)
	}
}

func TestProviderErrorPrefixIsExact(t *testing.T) {
	p := provider.Provider{Name: "Trae CN"}
	res := &http.Response{StatusCode: http.StatusBadRequest, Status: "400 Bad Request"}
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{name: "missing", body: `{"error":{"message":"the model is unavailable"}}`, want: "Trae CN: the model is unavailable"},
		{name: "exact", body: `{"error":{"message":"Trae CN: the model is unavailable"}}`, want: "Trae CN: the model is unavailable"},
		{name: "similar", body: `{"error":{"message":"Trae CN-ish: the model is unavailable"}}`, want: "Trae CN: Trae CN-ish: the model is unavailable"},
		{name: "other", body: `{"error":{"message":"Trae: the model is unavailable"}}`, want: "Trae CN: Trae: the model is unavailable"},
		{name: "space", body: `{"error":{"message":"Trae CN : the model is unavailable"}}`, want: "Trae CN: Trae CN : the model is unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := explained(p, "m", res, []byte(tc.body)); got != tc.want {
				t.Fatalf("providerError = %q, want %q", got, tc.want)
			}
		})
	}
}

// The report's case (#8184): a plugin answers with its provider's name in
// front of its own words, as Trae CN's does, and the agent reads the name
// once.
func TestPluginErrorWithItsOwnNameSaysItOnce(t *testing.T) {
	var name atomic.Value
	name.Store("")
	pid := besideFake(t, "fake", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"error":{"message":"`+name.Load().(string)+`: the model is not available to this account's plan (code 1005, plan 5)","type":"permission_error","code":1005}}`)
	}))
	p, err := provider.Find(pid)
	if err != nil || p.Name == "" {
		t.Fatalf("Find(%s) = %+v, %v", pid, p, err)
	}
	name.Store(p.Name)
	code, body := post(t, "/v1/chat/completions", `{"model":"`+pid+`/fake-1","messages":[{"role":"user","content":"hi"}]}`)
	var got struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("%d %s", code, body)
	}
	if code != http.StatusForbidden || strings.Count(got.Error.Message, p.Name+":") != 1 || !strings.HasPrefix(got.Error.Message, p.Name+": the model is not available") {
		t.Fatalf("%d %q", code, got.Error.Message)
	}
}

// plugins#1750: a vendor whose stream's error event already names it
// ("Google AI Studio: You've reached your usage limit") is told by name
// once, to the agent and in the call's record, on every route a request
// takes: chat and Responses, streamed or not, Codex's and Anthropic's, a
// provider of the user's own and a plugin's.
func TestStreamErrorWithItsOwnNameSaysItOnce(t *testing.T) {
	var nameVal atomic.Value
	nameVal.Store("")
	up := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"error\":{\"message\":\""+nameVal.Load().(string)+": You've reached your usage limit\",\"type\":\"rate_limit_error\",\"code\":429}}\n\n")
	})
	reqs := map[string][2]string{
		"chat-stream":   {"/v1/chat/completions", `{"model":"MODEL","stream":true,"messages":[{"role":"user","content":"hi"}]}`},
		"chat":          {"/v1/chat/completions", `{"model":"MODEL","messages":[{"role":"user","content":"hi"}]}`},
		"resp-stream":   {"/v1/responses", `{"model":"MODEL","stream":true,"input":"hi"}`},
		"codex-stream":  {CodexPath + "/responses", `{"model":"MODEL","stream":true,"input":"hi"}`},
		"anthro-stream": {"/v1/messages", `{"model":"MODEL","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`},
	}
	for _, kind := range []string{"own", "plugin"} {
		for rname, rq := range reqs {
			t.Run(kind+"/"+rname, func(t *testing.T) {
				var model string
				if kind == "plugin" {
					model = besideFake(t, "fake", up) + "/fake-1"
				} else {
					fresh(t)
					s := httptest.NewServer(up)
					t.Cleanup(s.Close)
					if err := provider.Save(provider.Provider{ID: "gas", Name: "Google AI Studio", Key: "k", Chat: s.URL + "/v1", Models: []string{"m"}}); err != nil {
						t.Fatal(err)
					}
					model = "gas/m"
				}
				p, err := provider.Find(strings.Split(model, "/")[0])
				if err != nil {
					t.Fatal(err)
				}
				nameVal.Store(p.Name)
				srv := New()
				rec := httptest.NewRecorder()
				req := httptest.NewRequest("POST", rq[0], strings.NewReader(strings.Replace(rq[1], "MODEL", model, 1)))
				req.Header.Set("Content-Type", "application/json")
				srv.Handler().ServeHTTP(rec, req)
				body := rec.Body.String()
				if !strings.Contains(body, "usage limit") {
					t.Fatalf("the vendor's words are not told: %d %s", rec.Code, body)
				}
				if n := strings.Count(body, p.Name+": "+p.Name); n != 0 {
					t.Fatalf("the agent is told the name twice: %s", body)
				}
				calls := srv.Recent()
				if len(calls) == 0 {
					t.Fatal("no call recorded")
				}
				for _, c := range calls {
					if c.Error == "" {
						continue
					}
					if n := strings.Count(c.Error, p.Name+":"); n != 1 {
						t.Fatalf("the call's record names %s %d times: %q", p.Name, n, c.Error)
					}
				}
			})
		}
	}
}

// plugins#2122 (AlanOpsLab, v0.1.5791): through a routing group the call
// was logged "OpenCode Go: OpenCode Go: Free usage limit reached. …", 906
// group lines against 4 direct. The refusal asked of the vendor named the
// provider once; the doubled name was the held answer's — the refusal
// given again without asking (quotaHeld, timedHeld) — which put the
// provider's name before words that already began with it. A group's
// member is held far more often than a model asked by name, as every
// request to the group lands on it. Each route, by name and through a
// group, out of its allowance (quotaHeld) and rate limited for the time
// the vendor named (timedHeld), names the provider once in the call's
// record, held or not.
func TestHeldErrorWithItsOwnNameSaysItOnce(t *testing.T) {
	cases := []struct {
		name   string
		header map[string]string
		words  string // after "<Name>: "
		typ    string
		held   string // what the held answer says it is
	}{
		// the reporter's words, as OpenCode's free tier says them
		{"allowance", nil, "Free usage limit reached. Free models work in OpenCode (https://opencode.ai); subscribe to OpenCode Go to keep going: https://opencode.ai/go", "FreeUsageLimitError", "out of its allowance: not asked again"},
		{"timed", map[string]string{"Retry-After": "300"}, "Rate limit exceeded, please slow down", "rate_limit_error", "rate limited: not asked again"},
	}
	for _, tc := range cases {
		for _, kind := range []string{"own", "plugin"} {
			for _, route := range []string{"direct", "group"} {
				t.Run(tc.name+"/"+kind+"/"+route, func(t *testing.T) {
					var nameVal atomic.Value
					nameVal.Store("")
					var asked atomic.Int32
					up := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						io.Copy(io.Discard, r.Body)
						asked.Add(1)
						for k, v := range tc.header {
							w.Header().Set(k, v)
						}
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(http.StatusTooManyRequests)
						io.WriteString(w, `{"type":"error","error":{"type":"`+tc.typ+`","message":"`+nameVal.Load().(string)+`: `+tc.words+`"}}`)
					})
					var model string
					if kind == "plugin" {
						model = besideFake(t, "fake", up) + "/fake-1"
					} else {
						fresh(t)
						s := httptest.NewServer(up)
						t.Cleanup(s.Close)
						if err := provider.Save(provider.Provider{ID: "ogo", Name: "OpenCode Go", Key: "k", Chat: s.URL + "/v1", Models: []string{"m"}}); err != nil {
							t.Fatal(err)
						}
						model = "ogo/m"
					}
					p, err := provider.Find(strings.Split(model, "/")[0])
					if err != nil {
						t.Fatal(err)
					}
					nameVal.Store(p.Name)
					if route == "group" {
						if err := provider.SaveGroup(provider.Group{ID: "auto-free", Name: "auto-free", Members: []string{model}}); err != nil {
							t.Fatal(err)
						}
						model = "group/auto-free"
					}
					srv := New()
					for range 3 {
						rec := httptest.NewRecorder()
						req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`))
						req.Header.Set("Content-Type", "application/json")
						srv.Handler().ServeHTTP(rec, req)
						if rec.Code != http.StatusTooManyRequests {
							t.Fatalf("answered %d %s", rec.Code, rec.Body)
						}
						if n := strings.Count(rec.Body.String(), p.Name+": "+p.Name); n != 0 {
							t.Fatalf("the agent is told the name twice: %s", rec.Body)
						}
					}
					heldSeen := false
					for _, c := range srv.Recent() {
						if c.Error == "" {
							continue
						}
						if strings.Contains(c.Error, tc.held) {
							heldSeen = true
						}
						if n := strings.Count(c.Error, p.Name+":"); n != 1 {
							t.Fatalf("the call's record names %s %d times: %q", p.Name, n, c.Error)
						}
						if line, ok := failedCallLine(c, time.Now()); ok && strings.Count(line, p.Name+":") != 1 {
							t.Fatalf("the log names %s twice: %s", p.Name, line)
						}
					}
					// a plugin's provider is signed in, an account: one out of its
					// allowance for a time magpie guessed is asked again (quotaHeld
					// holds keys), so only its fresh refusals are here to count
					if !heldSeen && !(kind == "plugin" && tc.name == "allowance") {
						t.Fatalf("no answer was held (%d asked): %+v", asked.Load(), srv.Recent())
					}
				})
			}
		}
	}
}
