package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// agy on the app's gateway looks the model it is set to up by the
// catalog's displayName, and one magpie doesn't list becomes the app's
// start model when listed, else the catalog's first entry (agy 1.5.24,
// "model alias %q resolved to %q"): Melvin's "Gemini 4 Hydrogen (XHigh)"
// was answered by a Claude routing group with nothing said. That request
// is refused, naming both; agy's own pick of a listed model, and the
// app's requests, go through.
func TestAgyFallbackRefused(t *testing.T) {
	f := &fake{t: t, reply: sse(`data: {"choices":[{"delta":{"content":"ok"}}]}`, `data: [DONE]`)}
	up := setup(t, provider.Chat, f)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: up.URL + "/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	alias, start := "", ""
	old := AgySaved
	AgySaved = func() (string, string) { return alias, start }
	t.Cleanup(func() { AgySaved = old })

	req := httptest.NewRequest("GET", "/v1/models?format="+AntigravityFormat, nil)
	req.Header.Set("Authorization", "Bearer "+TokenFor("antigravity"))
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, req)
	var cat struct {
		List []map[string]any `json:"list"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cat); err != nil || len(cat.List) < 2 {
		t.Fatalf("catalog: %d %s", rec.Code, rec.Body)
	}
	first, second := cat.List[0], cat.List[1]
	agyUA := "antigravity/cli/1.5.24 (aidev_client; os_type=" + runtime.GOOS + "; arch=arm64; cl=1; auth_method=gateway)"
	ask := func(ua string, model any) (int, string) {
		t.Helper()
		f.calls = 0
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"`+model.(string)+`","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("Authorization", "Bearer "+TokenFor("antigravity"))
		req.Header.Set("User-Agent", ua)
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}

	alias = "Gemini 4 Hydrogen (XHigh)"
	code, body := ask(agyUA, first["modelId"])
	if code != 400 || !strings.Contains(body, alias) || !strings.Contains(body, first["displayName"].(string)) || f.calls != 0 {
		t.Fatalf("agy's fallback onto the first entry: %d %s (upstream asked %d times)", code, body, f.calls)
	}
	// a model agy was started on by --model is not its fallback
	if code, body := ask(agyUA, second["modelId"]); code != 200 {
		t.Errorf("agy asking for a listed model: %d %s", code, body)
	}
	// the app's own requests, and agy elsewhere (another system's files)
	if code, body := ask("antigravity/hub/2.35.1 (aidev_client; os_type="+runtime.GOOS+")", first["modelId"]); code != 200 {
		t.Errorf("the app: %d %s", code, body)
	}
	if code, body := ask(strings.Replace(agyUA, "os_type="+runtime.GOOS, "os_type=plan9", 1), first["modelId"]); code != 200 {
		t.Errorf("agy on another system: %d %s", code, body)
	}
	// with the app's start model listed, that is the fallback
	start = second["modelId"].(string)
	if code, _ := ask(agyUA, second["modelId"]); code != 400 {
		t.Errorf("agy's fallback onto the app's start model: %d", code)
	}
	if code, body := ask(agyUA, first["modelId"]); code != 200 {
		t.Errorf("agy asking for the first entry while it falls back to the start model: %d %s", code, body)
	}
	// set to a listed model, agy asks for it
	start, alias = "", first["displayName"].(string)
	if code, body := ask(agyUA, first["modelId"]); code != 200 {
		t.Errorf("agy set to the first entry: %d %s", code, body)
	}
	// nothing known of agy's model
	alias = ""
	if code, body := ask(agyUA, first["modelId"]); code != 200 {
		t.Errorf("agy's model unknown: %d %s", code, body)
	}
}
