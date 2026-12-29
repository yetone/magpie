package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// A list a caller or a vendor wrote is told apart by a set: no value of it is
// held against each of those before.
func TestManyValuesAreToldApartInOneWalk(t *testing.T) {
	const n = 100_000
	names := make([]string, 0, n+1)
	for i := range n {
		names = append(names, fmt.Sprintf("made.up.value.of.one.length.%08d", i))
	}
	names = append(names, names[0])

	t.Run("a request's include", func(t *testing.T) {
		r := &Request{Include: names, Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "hi"}}}}}
		var body []byte
		inOneGo(t, "a request's include", func() { body = buildResponses(r, "m", "api.example.com", false) })
		var out struct {
			Include []string `json:"include"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Include) != n || out.Include[0] != names[0] || out.Include[n-1] != names[n-1] {
			t.Errorf("%d of the %d includes went", len(out.Include), n)
		}
	})
	t.Run("a reply's searches", func(t *testing.T) {
		said := strings.Join(names, "; ")
		var g map[string]any
		inOneGo(t, "a reply's searches", func() { g = grounding([]Part{{Kind: Search, Text: said}}) })
		if q, _ := g["webSearchQueries"].([]string); len(q) != n || q[0] != names[0] || q[n-1] != names[n-1] {
			t.Errorf("%d of the %d searches were told", len(q), n)
		}
	})
	t.Run("what a summary's reply had", func(t *testing.T) {
		out := make([]compactOutput, 0, len(names))
		for _, name := range names {
			out = append(out, compactOutput{Type: "function_call", Name: name})
		}
		var said string
		inOneGo(t, "what a summary's reply had", func() { said = answeredWith(out) })
		if got := strings.Count(said, "function_call "); got != n {
			t.Errorf("%d of the %d calls were told", got, n)
		}
	})
}
