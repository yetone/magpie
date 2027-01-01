package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// #12019: with "Hold back requests the local model hasn't read in full"
// on, a request goes nowhere before the local model has read it, on every
// protocol; here the model isn't on the computer yet. Without the choice
// the rules mask it and it goes, and with the model off there is nothing
// to wait for.
func TestRequestHeldBackUntilTheModelReadsIt(t *testing.T) {
	var got atomic.Value
	var hit atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit.Add(1)
		b, _ := io.ReadAll(r.Body)
		got.Store(string(b))
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"c1","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}))
	defer up.Close()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	const ask = "write to lin.yue@northwind-labs.io about the order"
	for path, body := range map[string]string{
		"/v1/chat/completions": `{"model":"fake/m1","messages":[{"role":"user","content":"` + ask + `"}]}`,
		"/v1/responses":        `{"model":"fake/m1","input":[{"role":"user","content":[{"type":"input_text","text":"` + ask + `"}]}]}`,
		"/v1/messages":         `{"model":"fake/m1","max_tokens":64,"messages":[{"role":"user","content":"` + ask + `"}]}`,
	} {
		t.Run(path, func(t *testing.T) {
			send := func(st settings.Settings) (int, string, int32) {
				t.Helper()
				st.Redact, st.RedactPersonal = true, true
				if err := settings.Save(st); err != nil {
					t.Fatal(err)
				}
				before := hit.Load()
				rec := httptest.NewRecorder()
				New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
				return rec.Code, rec.Body.String(), hit.Load() - before
			}
			for _, st := range []settings.Settings{{RedactModelStrict: true}, {RedactModelStrict: true, RedactModel: true}} {
				code, said, sent := send(st)
				if code != http.StatusServiceUnavailable || sent != 0 || !strings.Contains(said, "nothing was sent") {
					t.Fatalf("turned on %v: %d, sent %d times: %s", st.RedactModel, code, sent, said)
				}
			}
			for name, st := range map[string]settings.Settings{"not held back": {}, "the model off": {RedactModelStrict: true, RedactModelOff: true}} {
				code, said, sent := send(st)
				if code != 200 || sent != 1 {
					t.Fatalf("%s: %d, sent %d times: %s", name, code, sent, said)
				}
				if b, _ := got.Load().(string); strings.Contains(b, "lin.yue") || !strings.Contains(b, "about the order") {
					t.Fatalf("%s: sent %s", name, b)
				}
			}
		})
	}
}
