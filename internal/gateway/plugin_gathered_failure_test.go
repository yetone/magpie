package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// A plugin's Responses request that asked for one body is relayed streamed
// and gathered (gathers), and the failure its stream ends with is told as
// the translation tells it (toldWhole), as a Codex account's is (#9902): a
// request the vendor refused as its own fault is a 400 with its code and
// param, asked once; a safety refusal is a refusal: the next account is
// asked and nobody rests; a limit is a 429 and the account rests until the
// reset the event says. Before, each was a 502 api_error, the request was
// asked again and again, and with two accounts one was set aside. The
// first two cases sign in a second account, as a rest shows only when
// another account stands behind the first.
func TestPluginGatheredFailureToldAsTranslated(t *testing.T) {
	created := `event: response.created` + "\n" + `data: {"type":"response.created","response":{"id":"r1","object":"response","status":"in_progress","output":[]}}`
	cases := []struct {
		name  string
		event string
		two   bool
		check func(t *testing.T, pid string, code int, body string, asked int32)
	}{
		{"request at fault",
			`event: response.failed` + "\n" + `data: {"type":"response.failed","response":{"id":"r1","status":"failed","error":{"type":"invalid_request_error","code":"invalid_value","param":"tools[0].type","message":"Invalid value: 'x_lookup'."}}}`, true,
			func(t *testing.T, pid string, code int, body string, asked int32) {
				if code != 400 || !strings.Contains(body, `"invalid_request_error"`) || !strings.Contains(body, `"invalid_value"`) ||
					!strings.Contains(body, `"tools[0].type"`) || !strings.Contains(body, "Invalid value") {
					t.Fatalf("%d %s (asked %d, rests %v)", code, body, asked, liveRests())
				}
				if asked != 1 {
					t.Fatalf("asked %d times, want once", asked)
				}
				if rs := liveRests(); len(rs) > 0 {
					t.Fatalf("set aside by a request at fault: %v", rs)
				}
			}},
		{"safety refusal",
			`event: error` + "\n" + `data: {"type":"error","code":"cyber_policy","message":"` + cyberPolicyMsg + `","param":null}`, true,
			func(t *testing.T, pid string, code int, body string, asked int32) {
				if code != 400 || !strings.Contains(body, "refused this request") || !strings.Contains(body, "cyber_policy") {
					t.Fatalf("%d %s (asked %d, rests %v)", code, body, asked, liveRests())
				}
				if asked != 2 {
					t.Fatalf("asked %d times, want once on each account", asked)
				}
				if rs := liveRests(); len(rs) > 0 {
					t.Fatalf("set aside by a refusal: %v", rs)
				}
			}},
		{"limit said in the stream",
			`event: response.failed` + "\n" + `data: {"type":"response.failed","response":{"id":"r1","status":"failed","error":{"code":"rate_limit_exceeded","message":"Rate limit reached for grok-4.7 on requests per day.","resets_in_seconds":1800}}}`, false,
			func(t *testing.T, pid string, code int, body string, asked int32) {
				if code != 429 || !strings.Contains(body, "rate_limit_exceeded") {
					t.Fatalf("%d %s", code, body)
				}
				restingUntil.Lock()
				defer restingUntil.Unlock()
				for k, u := range restingUntil.m {
					if strings.Contains(k, pid) && u.After(time.Now().Add(25*time.Minute)) && u.Before(time.Now().Add(35*time.Minute)) {
						return
					}
				}
				t.Fatalf("no rest until the said reset: %v", restingUntil.m)
			}},
		{"string error in failed response does not echo instructions",
			`event: response.failed` + "\n" + `data: {"type":"response.failed","response":{"id":"r1","status":"failed","instructions":"Explain rate limits","error":"upstream worker exited"}}`, false,
			func(t *testing.T, pid string, code int, body string, asked int32) {
				if code != 502 || !strings.Contains(body, "upstream worker exited") {
					t.Fatalf("%d %s", code, body)
				}
				if strings.Contains(body, "Explain rate limits") {
					t.Fatalf("caller instructions leaked into error: %s", body)
				}
			}},
		{"top-level string error does not echo instructions",
			`event: error` + "\n" + `data: {"type":"error","instructions":"Explain rate limits","error":"upstream worker exited"}`, false,
			func(t *testing.T, pid string, code int, body string, asked int32) {
				if code != 502 || !strings.Contains(body, "upstream worker exited") {
					t.Fatalf("%d %s", code, body)
				}
				if strings.Contains(body, "Explain rate limits") {
					t.Fatalf("caller instructions leaked into error: %s", body)
				}
			}},
	}
	for _, x := range cases {
		t.Run(x.name, func(t *testing.T) {
			var asked atomic.Int32
			pid := besideFake(t, "grok", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.ReadAll(r.Body)
				asked.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, sse(created, x.event))
			}))
			if x.two {
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()
				if _, err := plugin.APIKey(ctx, "grok", 0, nil, "k2", plugin.NewAccount); err != nil {
					t.Fatal(err)
				}
			}
			body := `{"model":"` + pid + `/fake-resp","stream":false,"input":"hi"}`
			rec := httptest.NewRecorder()
			New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body)))
			x.check(t, pid, rec.Code, rec.Body.String(), asked.Load())
		})
	}
}
