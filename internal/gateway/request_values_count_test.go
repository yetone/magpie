package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// The count is of values, not of what strings hold, wherever it decides.
func TestValuesIn(t *testing.T) {
	for _, c := range []struct {
		name, body string
		want       int
	}{
		{"none", ``, 0},
		{"a form", `--b, [{`, 0},
		{"few", `{"a":[1,2,3]}`, 4},
		{"spaces first", " \n[1,2]", 2},
		{"text", `{"a":"` + strings.Repeat(`,[{`, 100) + `"}`, 1},
		{"escapes", `{"a":"\\\",,,,,,,,,,,,,,","b\\":1,"c":[{}]}`, 5},
		{"cut inside a string", `[1,",,,,,,,,,,`, 2},
		{"many", `[` + manyOf("0", 600_000) + `]`, 600_000},
		{"much text of many", `["` + strings.Repeat(strings.Repeat("a", 90)+",", 600_000) + `"]`, 1},
	} {
		if got := valuesIn([]byte(c.body)); got != c.want {
			t.Errorf("%s: %d values, want %d", c.name, got, c.want)
		}
	}
}

// A conversation costs its length, as before, and is far from the most.
func TestAConversationCostsItsLength(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"model":"m","input":[`)
	const turns = 5_000
	for i := range turns {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"type":"message","role":"user","content":[{"type":"input_text","text":"` + strings.Repeat("func f(a, b int) { return []int{a, b} }\\n", 20) + `"}]}`)
		b.WriteString(`,{"type":"function_call","call_id":"call_0123456789","name":"shell","arguments":"{\"command\":[\"bash\",\"-lc\",\"ls -la internal\"],\"timeout\":1000}"}`)
		b.WriteString(`,{"type":"function_call_output","call_id":"call_0123456789","output":"` + strings.Repeat("drwxr-xr-x  5 a  staff  160 Dec 29 12:00 internal\\n", 10) + `"}`)
	}
	b.WriteString(`]}`)
	body := []byte(b.String())
	if got := bodyCost(body); got != int64(len(body)) {
		t.Errorf("a conversation of %d bytes and %d values costs %d", len(body), valuesIn(body), got)
	}
	if err := tooManyValues(body, valuesMost); err != nil {
		t.Error(err)
	}
	if n := valuesIn(body); n > valuesMost/4 {
		t.Errorf("%d turns of three items hold %d values", turns, n)
	}
}

func TestValuesMostOf(t *testing.T) {
	for path, want := range map[string]int{
		"/v1/responses": valuesMost, "/v1/chat/completions": valuesMost, "/v1/messages": valuesMost,
		"/v1/embeddings": retrievedMost, "/v1/rerank": retrievedMost, "/openai/v1/embeddings": retrievedMost,
	} {
		if got := valuesMostOf(httptest.NewRequest("POST", path, nil)); got != want {
			t.Errorf("%s: %d, want %d", path, got, want)
		}
	}
}
