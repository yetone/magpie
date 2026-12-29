package gateway

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// loadedEach is what loadedAs made of a result, one tool at a time.
func loadedEach(p Part, offered map[string]bool) string {
	text := p.Text
	for _, n := range p.Loads {
		if offered[n] {
			text = strings.ReplaceAll(text, toolLoadedText(n), toolLoadedText(bridgeName(n)))
		}
	}
	return text
}

// A result naming many tools it loads was gone through from its start for
// each: 30,000 lines, 30,000 times.
func TestLoadedToolsSaidInOneReading(t *testing.T) {
	const many = 30000
	var tools, refs strings.Builder
	for i := range many {
		if i > 0 {
			tools.WriteByte(',')
			refs.WriteByte(',')
		}
		fmt.Fprintf(&tools, `{"name":"t%d","input_schema":{"type":"object"}}`, i)
		fmt.Fprintf(&refs, `{"type":"tool_reference","tool_name":"t%d"}`, i)
	}
	req, err := parseAnthropic([]byte(`{"model":"claude-opus-5-5","max_tokens":100,"tools":[` + tools.String() + `],"messages":[
		{"role":"user","content":"go"},
		{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"t0","input":{}}]},
		{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":[` + refs.String() + `]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	last := req.Messages[len(req.Messages)-1].Parts
	inOneGo(t, "30,000 tools loaded by one result", func() {
		live := withLoadedNames(last, req.Tools)
		if len(live) != 1 || strings.Count(live[0].Text, toolLoadedText(bridgeName("t29999"))) != 1 || strings.Contains(live[0].Text, "Tool t") {
			t.Fatalf("told %.300q", live[0].Text)
		}
	})

	r := rand.New(rand.NewSource(1))
	words := []string{"Tool ", " is loaded and can be called now.", "Read", "a b", "Gone", "\n", "Tool Read is loaded and can be called now.", "Tool a b is loaded and can be called now.", "Tool Gone is loaded and can be called now.", "x"}
	for range 20000 {
		var b strings.Builder
		for range r.Intn(8) {
			b.WriteString(words[r.Intn(len(words))])
		}
		p, offered := Part{Text: b.String(), Loads: []string{"Read", "a b", "Gone", "Read"}}, map[string]bool{"Read": true, "a b": true}
		if got, want := loadedAs(p, offered), loadedEach(p, offered); got != want {
			t.Fatalf("%q\n said as %q\nwant %q", b.String(), got, want)
		}
	}
}
