package gateway

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

const bodyArrivalError = `{"error":{"message":"The request body did not arrive in time.","type":"invalid_request_error","code":"invalid_request","param":null}}`

func TestBodyArrivalTimeoutPassing(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		header http.Header
		again  int
		want   bool
		wait   time.Duration
	}{
		{"first retry", 400, bodyArrivalError, nil, 0, true, retryPause},
		{"second retry", 400, bodyArrivalError, nil, 1, true, 2 * retryPause},
		{"retry limit", 400, bodyArrivalError, nil, lastRetries, false, 0},
		{"retry after", 400, bodyArrivalError, http.Header{"Retry-After": {"2"}}, 0, true, 2 * time.Second},
		{"too long", 400, bodyArrivalError, http.Header{"Retry-After": {"3600"}}, 0, false, 0},
		{"remote already retried", 400, bodyArrivalError, http.Header{answeredThereHeader: {"remote"}}, 0, false, 0},
		{"other status", 422, bodyArrivalError, nil, 0, false, 0},
		{"other code", 400, strings.ReplaceAll(bodyArrivalError, "invalid_request\"", "context_length_exceeded\""), nil, 0, false, 0},
		{"other message", 400, `{"error":{"code":"invalid_request","message":"messages: field required"}}`, nil, 0, false, 0},
		{"quoted message", 400, `{"error":{"code":"invalid_request","message":"Invalid prompt: The request body did not arrive in time."}}`, nil, 0, false, 0},
		{"message outside error", 400, `{"error":{"code":"invalid_request","message":"Bad request"},"message":"The request body did not arrive in time."}`, nil, 0, false, 0},
		{"missing code", 400, `{"error":{"message":"The request body did not arrive in time."}}`, nil, 0, false, 0},
		{"plain text", 400, "The request body did not arrive in time.", nil, 0, false, 0},
		{"malformed json", 400, bodyArrivalError[:len(bodyArrivalError)-1], nil, 0, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wait, got := passing(tc.status, tc.header, []byte(tc.body), tc.again)
			if got != tc.want || got && wait != tc.wait {
				t.Fatalf("passing = (%v, %v), want (%v, %v)", wait, got, tc.wait, tc.want)
			}
		})
	}
}

func TestBodyArrivalTimeoutRetriesTheSameMember(t *testing.T) {
	for _, model := range []string{"a/m", "group/g"} {
		for _, tc := range []struct {
			name    string
			replies []reply
			code    int
			calls   int
		}{
			{"recovers", []reply{{400, "", bodyArrivalError}, {200, "", chatOK}}, 200, 2},
			{"bounded", []reply{{400, "", bodyArrivalError}}, 400, 3},
			{"invalid request", []reply{{400, "", `{"error":{"code":"invalid_request","message":"messages: field required"}}`}}, 400, 1},
		} {
			t.Run(tc.name+"/"+model, func(t *testing.T) {
				fresh(t)
				up := &scripted{replies: tc.replies}
				scriptedOn(t, "a", provider.Chat, up)
				if model == "group/g" {
					if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m"}, Routing: provider.Ordered}); err != nil {
						t.Fatal(err)
					}
				}
				code, body := postAs(t, New(), "", `{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`)
				if code != tc.code || up.n != tc.calls {
					t.Fatalf("status %d after %d calls, want %d after %d: %s", code, up.n, tc.code, tc.calls, body)
				}
				if tc.code == 200 && !strings.Contains(body, "hello") {
					t.Fatalf("recovered reply missing: %s", body)
				}
			})
		}
	}
}

func TestBodyArrivalTimeoutFromMessagesIsTriedAgain(t *testing.T) {
	fresh(t)
	up := &scripted{replies: []reply{
		{400, "", bodyArrivalError},
		{200, "", `{"id":"msg-ok","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"hello"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`},
	}}
	scriptedOn(t, "a", provider.Anthropic, up)
	code, body := postAs(t, New(), "", `{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || up.n != 2 || !strings.Contains(body, "hello") {
		t.Fatalf("status %d after %d calls, want a reply after 2 calls: %s", code, up.n, body)
	}
}
