package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// codexNamespaced is a long Codex request: its collaboration tools in a
// namespace, and a call to one of them in its input.
func codexNamespaced(words int) []byte {
	body := largeConversation(provider.Responses, "gpt-5.5", words)
	ns := `{"type":"namespace","name":"collaboration","description":"agents","tools":[{"type":"function","name":"spawn_agent","parameters":{"type":"object","properties":{"task":{"type":"string"}}},"strict":false},{"type":"function","name":"wait","parameters":{"type":"object"}}]},`
	call := `{"type":"function_call","namespace":"collaboration","name":"spawn_agent","call_id":"ns1","arguments":"{\"task\":\"look\"}"},`
	body = bytes.Replace(body, []byte(`"tools":[`), []byte(`"tools":[`+ns), 1)
	body = bytes.Replace(body, []byte(`"input":[`), []byte(`"input":[`+call), 1)
	if !json.Valid(body) || !bytes.Contains(body, []byte(`"namespace"`)) {
		panic("not a namespaced request")
	}
	return body
}

// namespacedUnmarshaled is namespacedIn as it was, through json.Unmarshal.
func namespacedUnmarshaled(body []byte) map[string]nsTool {
	var q nsAsk
	if json.Unmarshal(body, &q) != nil {
		return nil
	}
	var items []nsItem
	json.Unmarshal(q.Input, &items)
	named := map[string]nsTool{}
	add := func(space, name string) {
		if space != "" && space != liteNamespace && name != "" {
			named[flatName(space, name)] = nsTool{Namespace: space, Name: name}
		}
	}
	for _, t := range q.Tools {
		if t.Type != "namespace" {
			continue
		}
		for _, nt := range t.Tools {
			if nt.Type == "function" {
				add(t.Name, nt.Name)
			}
		}
	}
	for _, it := range items {
		add(it.Namespace, it.Name)
	}
	if len(named) == 0 {
		return nil
	}
	return named
}

// A Codex request's namespaced functions are read off it in place: what
// json.Unmarshal found, without a copy of its input (each Codex turn to a
// relay copied the whole conversation, ~2 MB of a long one).
func TestNamespacedInReadsInPlace(t *testing.T) {
	body := codexNamespaced(60000)
	got := namespacedIn(body)
	want := map[string]nsTool{
		flatName("collaboration", "spawn_agent"): {Namespace: "collaboration", Name: "spawn_agent"},
		flatName("collaboration", "wait"):        {Namespace: "collaboration", Name: "wait"},
	}
	if !maps.Equal(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
	for _, b := range []string{
		`{"tools":[{"type":"namespace","name":"n","tools":[{"type":"function","name":"f"}]}],"input":"text"}`,
		`{"tools":[{"type":"namespace","name":"n","tools":"x"}],"input":[{"namespace":"m","name":"g"}]}`,
		`{"input":[{"namespace":"m","name":"g"},{"namespace":["x"],"name":"h"},{"namespace":"k","name":"j"}]}`,
		`{"tools":[{"type":"namespace","name":"n"}],"input":[{"namespace":"m","name":"g"}`,
		`{"input":[{"namespace":"m","name":"g"}],"tools":[{"type":"namespace","name":1}]}`,
	} {
		if g, w := namespacedIn([]byte(b)), namespacedUnmarshaled([]byte(b)); !maps.Equal(g, w) {
			t.Fatalf("%s: %v, json.Unmarshal's %v", b, g, w)
		}
	}
	if raceOn {
		return
	}
	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	for range 4 {
		namespacedIn(body)
	}
	runtime.ReadMemStats(&m1)
	if per := (m1.TotalAlloc - m0.TotalAlloc) / 4; per > uint64(len(body)/4) {
		t.Fatalf("reading a %d-byte request's namespaces allocated %d bytes", len(body), per)
	}
}

func BenchmarkNamespacedIn(b *testing.B) {
	for _, words := range []int{30000, 300000} {
		body := codexNamespaced(words)
		b.Run(fmt.Sprint(len(body)>>10, "KB"), func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				namespacedIn(body)
			}
		})
	}
}
