package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
)

// kimiWorkSent is what the fake vendor behind a plugin provider id was sent
// for one chat request on model, temperature 0.1 and top_p 1 as VS Code
// Copilot's chat sends them.
func kimiWorkSent(t *testing.T, id, model string) string {
	t.Helper()
	t.Setenv("FAKE_KIMI_WORK", "1")
	var mu sync.Mutex
	var sent []string
	pid := besideFake(t, id, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent = append(sent, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	body := `{"model":"` + pid + `/` + model + `","stream":true,"messages":[{"role":"user","content":"hi"}],"temperature":0.1,"top_p":1}`
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 1 {
		t.Fatalf("the vendor was asked %d times", len(sent))
	}
	return sent[0]
}

// Kimi Work's agent-gw locks temperature and top_p on Work's models as Kimi
// Code does ("kimi work 插件要求temperature 必须为1", ousfifty on X), so the
// Kimi Work plugin is sent neither: Kimi fills in what the model wants.
func TestKimiWorkPluginDropsLockedSampling(t *testing.T) {
	for _, model := range []string{"k3d1-agent", "k2d8-preview"} {
		t.Run(model, func(t *testing.T) {
			got := kimiWorkSent(t, "kimi-work", model)
			if gjson.Get(got, "temperature").Exists() || gjson.Get(got, "top_p").Exists() {
				t.Errorf("Kimi Work was sent the sampling fields: %s", got)
			}
			if gjson.Get(got, "messages.0.content").String() != "hi" {
				t.Errorf("Kimi Work wasn't sent the turn: %s", got)
			}
		})
	}
}

// Another plugin's models keep the user's sampling, the same names too:
// the rule is Kimi's, not a name's.
func TestOtherPluginKeepsSampling(t *testing.T) {
	got := kimiWorkSent(t, "fakeco", "k3d1-agent")
	if gjson.Get(got, "temperature").Raw != "0.1" || gjson.Get(got, "top_p").Raw != "1" {
		t.Errorf("another plugin lost the user's sampling: %s", got)
	}
}
