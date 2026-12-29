package gateway

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A request that names Codex's spawn_agent, or its model catalog, 20,000
// times had the whole list of models written into each: 1.4 MB asked of the
// gateway went on as 273 MB, and a longer one took what memory there is.
func TestSpawnListIsWrittenInAFewPlaces(t *testing.T) {
	const n = 20_000
	var models []string
	for i := range 300 {
		models = append(models, fmt.Sprintf("a-model-of-some-name-%d", i))
	}
	many := func(one string) string { return strings.TrimSuffix(strings.Repeat(one+",", n), ",") }
	tool := `{"type":"function","name":"spawn_agent","description":"Available model overrides","parameters":{"type":"object","properties":{"model":{"type":"string"}}}}`
	exec := `{"type":"custom","name":"exec","description":"ALL_TOOLS"}`
	ask := func(input, tools string) string {
		return `{"model":"fake/m1","stream":true,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}` + input + `],"tools":[` + tools + `]}`
	}
	for _, c := range []struct {
		name, body string
		v1         bool
	}{
		{"tools", ask("", many(tool)), false},
		{"a namespace's tools", ask("", `{"type":"namespace","name":"agents","description":"d","tools":[`+many(tool)+`]}`), false},
		{"found by a search", ask(`,{"type":"tool_search_output","call_id":"c1","status":"completed","tools":[`+many(tool)+`]}`, tool), false},
		{"catalogs", ask(`,{"type":"message","role":"developer","content":[`+many(`{"type":"input_text","text":"<model_catalog>\n- `+"`x`"+`\n</model_catalog>"}`)+`]}`, tool), false},
		{"Code Mode's exec", ask("", many(exec)), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{t: t, reply: sse(`data: {"type":"response.created","response":{"id":"r1"}}`,
				`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":9,"output_tokens":2}}}`)}
			up := setup(t, provider.Responses, f)
			if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Responses: up.URL + "/v1", Models: append([]string{"m1"}, models...)}); err != nil {
				t.Fatal(err)
			}
			if c.v1 {
				if err := provider.SetCodexAgentsV1(true); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { provider.SetCodexAgentsV1(false) })
			}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(c.body))
			req.Header.Set("User-Agent", "codex_cli_rs/0.169.0")
			New().Handler().ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Fatalf("%d %.300s", rec.Code, rec.Body)
			}
			sent := string(f.got)
			t.Logf("%d bytes asked, %d sent on", len(c.body), len(sent))
			if !strings.Contains(sent, "fake/a-model-of-some-name-7") {
				t.Errorf("no models named in what went on: %.300s", sent)
			}
			if most := len(c.body) + 4<<20; len(sent) > most {
				t.Errorf("%d bytes became %d", len(c.body), len(sent))
			}
		})
	}
}
