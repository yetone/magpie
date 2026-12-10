package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A failed try's request is sized only when the answer could be about
// its length: a 429, a 5xx or a 400 about something else never reads
// the whole request again. An answer that is about length still sizes
// it, once, and a request that can't be read is never too long.
func TestTooLongUnsaidSizesOnlyWhenAsked(t *testing.T) {
	plain := provider.Provider{ID: "deepseek", Name: "DeepSeek", Contexts: map[string]int{"m": 2000}}
	devin := provider.PluginForTest("devin", "devin")
	devin.Name, devin.Contexts = "Devin", map[string]int{"m": 2000}
	qoder := provider.PluginForTest("qoder", "qoder")
	qoder.Name, qoder.Contexts = "Qoder", map[string]int{"m": 2000}
	for _, x := range []struct {
		p      provider.Provider
		status int
		body   string
	}{
		{plain, 429, `{"error":{"message":"rate limited"}}`},
		{plain, 502, `{"error":{"message":"Bad Gateway"}}`},
		{plain, 503, `{"error":{"message":"overloaded"}}`},
		{plain, 500, `{"error":{"message":"internal error"}}`},
		{plain, 400, `{"error":{"message":"invalid tool schema"}}`},
		{devin, 429, `{"error":{"message":"rate limited"}}`},
	} {
		sized := 0
		size := func() int { sized++; return 3000 }
		if said, ok := tooLongUnsaidOf(x.p, "m", size, 0, x.status, []byte(x.body)); ok {
			t.Errorf("%s %d: told as too long: %s", x.p.ID, x.status, said)
		}
		if sized != 0 {
			t.Errorf("%s %d %s: the request was sized %d times for an answer not about length", x.p.ID, x.status, x.body, sized)
		}
	}
	for _, x := range []struct {
		p      provider.Provider
		status int
		body   string
	}{
		{devin, 502, `{"error":{"message":"We are currently experiencing capacity issues"}}`},
		{qoder, 400, `{"error":{"message":"Error in upstream response"}}`},
	} {
		sized := 0
		size := func() int { sized++; return 3000 }
		said, ok := tooLongUnsaidOf(x.p, "m", size, 0, x.status, []byte(x.body))
		if !ok || !strings.Contains(said, "prompt is too long") {
			t.Errorf("%s %d: past the window: %q %v", x.p.ID, x.status, said, ok)
		}
		if sized != 1 {
			t.Errorf("%s %d: sized %d times, want once", x.p.ID, x.status, sized)
		}
		if said, ok := tooLongUnsaidOf(x.p, "m", func() int { return -1 }, 0, x.status, []byte(x.body)); ok {
			t.Errorf("%s %d: an unreadable request told as too long: %s", x.p.ID, x.status, said)
		}
	}
}
