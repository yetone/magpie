package gui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The management API never tells a provider's saved key, so it doesn't
// send one where the caller says either: an action on a saved provider
// that changes its URLs, headers, proxy, addresses or certificates, or
// asks it at another URL, is refused, for a copy of it too, while its
// name, models and limits still change and a new provider goes anywhere.
func TestAdminAPIKeepsWhereSavedKeysGo(t *testing.T) {
	sandboxHome(t)
	const canary = "sk-canary-0123456789abcdef"
	var mu sync.Mutex
	var told []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		all := r.URL.String() + " " + string(b)
		for k, v := range r.Header {
			all += " " + k + ": " + strings.Join(v, ",")
		}
		if strings.Contains(all, canary) {
			mu.Lock()
			told = append(told, r.Method+" "+r.URL.Path)
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"object":"list","data":[{"id":"m1","object":"model"}],"choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	defer fake.Close()
	if w := adminDo(t, "POST", "/provider/save", `{"id":"relay","name":"Relay","chat":"https://relay.example/v1","key":"`+canary+`"}`); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	chat := p.Chat
	there := fake.URL + "/v1"
	for _, c := range []struct{ action, body string }{
		{"save", `{"id":"relay","name":"Relay","chat":"` + there + `"}`},
		{"save", `{"id":"relay","CHAT":"` + there + `"}`},
		{"save", `{"id":"relay","responses":"` + there + `"}`},
		{"save", `{"id":"relay","decisions":"` + there + `"}`},
		{"save", `{"id":"relay","headers":{"X-To":"me"}}`},
		{"save", `{"id":"relay","resolve":{"relay.example":["127.0.0.1:1"]}}`},
		{"save", `{"id":"relay","proxy":"http://127.0.0.1:1"}`},
		{"save", `{"new":true,"id":"copy","name":"Copy","copyOf":"relay","chat":"` + there + `"}`},
		{"test", `{"id":"relay","chat":"` + there + `","model":"m1"}`},
		{"list", `{"id":"relay","chat":"` + there + `"}`},
		{"models", `{"id":"relay","chat":"` + there + `"}`},
		{"detect", `{"from":"relay","base":"` + there + `"}`},
		{"balance", `{"id":"relay","balanceURL":"` + there + `/balance"}`},
	} {
		if w := adminDo(t, "POST", "/provider/"+c.action, c.body); w.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d, want 403 (%.300s)", c.action, c.body, w.Code, w.Body)
		}
	}
	mu.Lock()
	if len(told) > 0 {
		t.Errorf("the saved key was sent to the caller's host: %v", told)
	}
	mu.Unlock()
	if p, _ := provider.Find("relay"); p == nil || p.Chat != chat || len(p.Headers) > 0 || p.Proxy != "" || len(p.Resolve) > 0 || p.Responses != "" || p.Decisions != "" {
		t.Errorf("the saved provider was changed: %+v", p)
	}
	if p, _ := provider.Find("copy"); p != nil {
		t.Errorf("a copy was made at the caller's host: %+v", p)
	}
	for _, c := range []struct{ action, body string }{
		{"save", `{"id":"relay","name":"Relay 2","maxRPM":5,"chat":"` + chat + `"}`},
		{"off", `{"id":"relay"}`},
		{"on", `{"id":"relay"}`},
		{"save", `{"id":"fresh","name":"Fresh","chat":"` + there + `","key":"sk-its-own"}`},
	} {
		if w := adminDo(t, "POST", "/provider/"+c.action, c.body); w.Code != 200 {
			t.Errorf("%s %s: %d, want 200 (%.300s)", c.action, c.body, w.Code, w.Body)
		}
	}
	if p, _ := provider.Find("relay"); p == nil || p.Name != "Relay 2" || p.MaxRPM != 5 {
		t.Errorf("a name and limit didn't change: %+v", p)
	}
}
