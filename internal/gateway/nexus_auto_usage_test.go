package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// shisheng00 on X: Pi asks Fireworks Nexus for auto, Nexus picks the
// model and its reply names it, and the Usage page's Model speed table
// had one auto row whichever model answered. Through the gateway, as Pi
// sends it, each model auto picked is a row of the table, "auto → glm-5p3"
// in the Models view and at Nexus in the Providers view, with the router
// asked for beside it.
func TestNexusAutoSpeedsByTheModelItPicked(t *testing.T) {
	fresh(t)
	picks := []string{"accounts/fireworks/models/glm-5p3", "accounts/fireworks/models/deepseek-v4p1", "accounts/fireworks/models/glm-5p3"}
	var n atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		served := picks[int(n.Add(1)-1)%len(picks)]
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		chunk := func(s string) { fmt.Fprintf(w, "data: %s\n\n", s); fl.Flush() }
		time.Sleep(20 * time.Millisecond)
		for range 4 {
			chunk(`{"id":"c","model":"` + served + `","choices":[{"index":0,"delta":{"content":"word "}}]}`)
			time.Sleep(20 * time.Millisecond)
		}
		chunk(`{"id":"c","model":"` + served + `","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":1000,"completion_tokens":300}}`)
		chunk("[DONE]")
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "fireworks-nexus", Name: "Fireworks Nexus", Preset: "fireworks-nexus", Key: "fw-k", Models: []string{"auto"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	s := New()
	for range picks {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"fireworks-nexus/auto","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("Authorization", "Bearer "+TokenFor("pi")) // the key magpie writes into Pi's config
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
	}
	waitFor(t, "three calls recorded", func() bool { return len(usage.Load(time.Time{})) == len(picks) })
	for _, r := range usage.Load(time.Time{}) {
		if r.Agent != "pi" || r.Model != "auto" || r.Served == "" || r.TTFT <= 0 {
			t.Fatalf("a call recorded as %+v; want Pi's auto, the model that answered and its first token's wait", r)
		}
	}
	page := usage.QueryPage(usage.All, usage.Filter{}, 0, 50)
	type row struct {
		model, asked string
		n            int
	}
	var models []row
	for _, x := range page.Speeds {
		models = append(models, row{x.Model, x.Asked, x.Requests})
	}
	want := []row{{"accounts/fireworks/models/glm-5p3", "auto", 2}, {"accounts/fireworks/models/deepseek-v4p1", "auto", 1}}
	if fmt.Sprint(sortedRows(models)) != fmt.Sprint(sortedRows(want)) {
		t.Errorf("Model speed, Models: %+v; want %+v", models, want)
	}
	var provs []row
	for _, x := range page.ProviderSpeeds {
		if x.Provider != "fireworks-nexus" {
			t.Errorf("a row at %q", x.Provider)
		}
		provs = append(provs, row{x.Model, x.Asked, x.Tries})
	}
	if fmt.Sprint(sortedRows(provs)) != fmt.Sprint(sortedRows(want)) {
		t.Errorf("Model speed, Providers: %+v; want %+v", provs, want)
	}
}

func sortedRows[T any](rs []T) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = fmt.Sprint(r)
	}
	slices.Sort(out)
	return out
}
