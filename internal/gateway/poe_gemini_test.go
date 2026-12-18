package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// Poe maps a Gemini bot's tool schemas to Google's own and turns the
// request away over the type written beside a nullable anyOf, as
// Copilot's Gemini does (#4374): poe/gemini-4-hydrogen answered web_run's
// q, an anyOf of array and null with the type beside it, 502 "Internal
// server error" seven times over, and took the same anyOf without the
// type, one field changed against Poe's own /v1/chat/completions
// (Benson-mk, #10591). The union goes to Poe as its client wrote it, its
// branches typed as ever; a Gemini schema served by anyone else keeps the
// type Vertex needs beside it.
func TestPoeGeminiNullableUnionUntyped(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", testenv.TempDir(t))
	t.Setenv("XDG_CACHE_HOME", testenv.TempDir(t))
	got := map[string]string{}
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		got[r.URL.Host] = string(b)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(`{"id":"c","object":"chat.completion","model":"gemini-4-hydrogen","choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`))}, nil
	})}
	for _, p := range []provider.Provider{
		{ID: "poe", Name: "Poe", Key: "k", Chat: "https://api.poe.com/v1", Models: []string{"gemini-4-hydrogen"}},
		{ID: "elsewhere", Name: "Elsewhere", Key: "k", Chat: "https://elsewhere.test/v1", Models: []string{"gemini-4-hydrogen"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	// the reporter's #10591 web_run, its stream left out: the reply is
	// read the same way
	for _, c := range []struct{ id, host string }{{"poe", "api.poe.com"}, {"elsewhere", "elsewhere.test"}} {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(
			`{"model":"`+c.id+`/gemini-4-hydrogen","store":false,`+
				`"input":[{"role":"user","content":"Reply with exactly OK. Do not call tools."}],`+
				`"tools":[{"type":"function","name":"web_run","description":"Web search","parameters":{"type":"object","properties":{`+
				`"q":{"anyOf":[{"type":"array","items":{"type":"string"}},{"type":"null"}]}},`+
				`"additionalProperties":false}}]}`)))
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", c.id, rec.Code, rec.Body)
		}
		b := got[c.host]
		if b == "" {
			t.Fatalf("%s: no request captured", c.id)
		}
		typed := strings.Contains(b, `"q":{"type":"array","anyOf"`)
		if c.id == "poe" {
			if typed {
				t.Errorf("Poe was sent a type beside q's anyOf: %s", b)
			}
			if !strings.Contains(b, `"q":{"anyOf"`) {
				t.Errorf("Poe was sent q without its anyOf: %s", b)
			}
		} else if !typed {
			t.Errorf("another provider was sent q without the type beside its anyOf: %s", b)
		}
		if !strings.Contains(b, `"items":{"type":"string"}`) || !strings.Contains(b, `"type":"null"`) {
			t.Errorf("%s: a branch of q lost its type: %s", c.id, b)
		}
	}
}
