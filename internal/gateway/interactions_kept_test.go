package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A streamed interaction is said as it comes and nothing of it is kept: its
// steps were held whole until the reply's end, for a reply that never told
// them again.
func TestInteractionsStreamIsNotKept(t *testing.T) {
	chunk := func(part string) string {
		return `data: {"candidates":[{"content":{"role":"model","parts":[` + part + `]}}]}` + "\n\n"
	}
	words := strings.Repeat("some words of it ", 4<<10)
	for name, part := range map[string]string{
		"text":       `{"text":"` + words + `"}`,
		"a thought":  `{"text":"` + words + `","thought":true}`,
		"signatures": `{"thought":true,"thoughtSignature":"` + words + `"}`,
		"a picture":  `{"inlineData":{"mimeType":"image/png","data":"` + strings.Repeat("QUJD", 16<<10) + `"}}`,
		"calls":      `{"functionCall":{"name":"read","args":{"path":"` + words + `"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			x := &ixWriter{w: rec, header: http.Header{"Content-Type": {"text/event-stream"}}, stream: true, summaries: true, open: -1}
			ev := []byte(chunk(part))
			for range 200 {
				x.Write(ev)
			}
			kept, err := json.Marshal(x.steps)
			if err != nil {
				t.Fatal(err)
			}
			if len(kept) > 4<<10 {
				t.Errorf("%d bytes of a stream of %d are kept", len(kept), 200*len(ev))
			}
			x.finish()
			said := rec.Body.String()
			if n := strings.Count(said, "event: step.delta\n"); n != 200 {
				t.Errorf("%d deltas are said, want 200", n)
			}
			steps := 1
			if name == "calls" || name == "signatures" {
				steps = 200
			}
			for i := range steps {
				for _, what := range []string{"start", "stop"} {
					if n := strings.Count(said, fmt.Sprintf(`"event_type":"step.%s","index":%d,`, what, i)) +
						strings.Count(said, fmt.Sprintf(`"event_type":"step.%s","index":%d}`, what, i)); n != 1 {
						t.Fatalf("step %d has %d step.%s", i, n, what)
					}
				}
			}
			if !strings.Contains(said, "event: interaction.completed\n") {
				t.Error("the end isn't said")
			}
		})
	}
}
