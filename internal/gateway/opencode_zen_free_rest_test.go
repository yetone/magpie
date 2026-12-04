package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// CorrectRoad on X: a Zen free model listed under OpenCode Go
// (deepseek-v4.1-flash-free, asked on Zen's free channel) was served once,
// then answered 429 FreeUsageLimitError, and magpie answered every request
// after with the kept 429. OpenCode itself holds a free model off for as
// long as the refusal says, retry-after-ms first, then Retry-After
// (packages/ai/src/route/executor.ts retryAfterMs, v2.4.4 5b84793fac;
// packages/app/src/session/composer/free-limit-panel.tsx), so magpie's
// rest follows the same headers, is the free model's alone, and the
// user's Go key still serves its paid models. The request itself goes
// gzipped, as OpenCode 2.4.3 and later send it.
func TestZenFreeOnGoLimitRestsAsZenSays(t *testing.T) {
	refusal := `{"type":"error","error":{"type":"FreeUsageLimitError","message":"Free usage limit reached. Free models work in OpenCode."}}`
	for _, c := range []struct {
		name   string
		header http.Header
		want   time.Duration
		by     string
	}{
		{"retry-after", http.Header{"Retry-After": {"120"}}, 2 * time.Minute, "retry-after"},
		{"retry-after-ms", http.Header{"Retry-After-Ms": {"90000"}}, 90 * time.Second, "retry-after"},
		// both said: the milliseconds, as OpenCode reads them
		{"both", http.Header{"Retry-After-Ms": {"45000"}, "Retry-After": {"600"}}, 45 * time.Second, "retry-after"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			writeCatalog(t, zenFreeCatalog)
			keyWindows(t, nil)
			t.Cleanup(provider.OpenCodeGzipForTests(true))
			if err := provider.Save(provider.Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Catalog: "opencode-go", Key: "sk-go-users-own",
				Chat: provider.OpenCodeGoChat, Responses: provider.OpenCodeGoChat, Anthropic: provider.OpenCodeGoAnthropic}); err != nil {
				t.Fatal(err)
			}
			var free, paid int
			s := New()
			s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
				raw, _ := io.ReadAll(r.Body)
				r.Body.Close()
				var m struct{ Model string }
				if err := json.Unmarshal(provider.OpenCodePlain(r.Header, raw), &m); err != nil || r.Header.Get("Content-Encoding") != "gzip" {
					t.Errorf("%s: Content-Encoding %q, body %.20q", r.URL.Path, r.Header.Get("Content-Encoding"), raw)
				}
				if strings.HasSuffix(m.Model, "-free") {
					free++
					if a := r.Header.Get("Authorization"); a != "Bearer sk-go-users-own" || r.URL.Path != "/inference/openai/v1/chat/completions" {
						t.Errorf("free model asked at %s with %q", r.URL.Path, a)
					}
					h := c.header.Clone()
					h.Set("Content-Type", "application/json")
					return &http.Response{StatusCode: 429, Header: h, Body: io.NopCloser(strings.NewReader(refusal))}, nil
				}
				paid++
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
					Body: io.NopCloser(strings.NewReader(streamFor(r.URL.Path, "from go")))}, nil
			})}
			before := time.Now()
			if rec := askGo(s, "deepseek-v4.1-flash-free"); rec.Code != 429 || !strings.Contains(rec.Body.String(), "FreeUsageLimitError") {
				t.Fatalf("free model: %d %s", rec.Code, rec.Body)
			}
			restingUntil.Lock()
			var ids []string
			var until time.Time
			var by string
			for id := range restingUntil.note {
				ids = append(ids, id)
			}
			until, by = restingUntil.m["go/deepseek-v4.1-flash-free"], restingUntil.note["go/deepseek-v4.1-flash-free"].By
			restingUntil.Unlock()
			if len(ids) != 1 || ids[0] != "go/deepseek-v4.1-flash-free" {
				t.Fatalf("resting %v, want the free model alone", ids)
			}
			// as long as Zen said, give or take the request's own time
			if d := until.Sub(before); by != c.by || d < c.want || d > c.want+30*time.Second {
				t.Errorf("rests %s by %q, Zen said %s", d.Round(time.Second), by, c.want)
			}
			// held off locally meanwhile, not asked again
			if rec := askGo(s, "deepseek-v4.1-flash-free"); rec.Code != 429 || free != 1 {
				t.Errorf("free model again: %d, Zen asked %d times", rec.Code, free)
			}
			// the user's Go key still serves its paid model
			if rec := askGo(s, "glm-5.3"); rec.Code != 200 || paid != 1 {
				t.Errorf("glm-5.3: %d %s (Go asked %d times)", rec.Code, rec.Body, paid)
			}
		})
	}
}
