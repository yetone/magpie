package gateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/provider"
)

// deepList is a JSON array of wide ones, down arrays down: laid out, each
// stands behind two spaces for every one of them.
func deepList(down, wide int) string {
	return strings.Repeat("[", down) + strings.Repeat("1,", wide-1) + "1" + strings.Repeat("]", down)
}

// A request's calls are shown laid out, and what they hold is its sender's:
// eight of 10 KB each took 240 MB, and one of a megabyte takes gigabytes.
func TestDeepArgumentsAreShownAsSent(t *testing.T) {
	const calls = 8
	args := deepList(3_000, 2_000)
	quoted, _ := json.Marshal(args)
	var claude, chat []string
	for range calls {
		claude = append(claude, `{"type":"tool_use","id":"c1","name":"read","input":`+args+`}`)
		chat = append(chat, `{"id":"c1","type":"function","function":{"name":"read","arguments":`+string(quoted)+`}}`)
	}
	plain := `{"type":"tool_use","id":"c2","name":"read","input":{"path":"a.txt","lines":[1,2]}}`
	for _, c := range []struct {
		proto provider.Protocol
		body  string
		plain string
	}{
		{provider.Anthropic, `{"model":"m","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":[` + strings.Join(claude, ",") + `]}]}`,
			`{"model":"m","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":[` + plain + `]}]}`},
		{provider.Chat, `{"model":"m","messages":[{"role":"user","content":"hi"},{"role":"assistant","tool_calls":[` + strings.Join(chat, ",") + `]}]}`,
			`{"model":"m","messages":[{"role":"user","content":"hi"},{"role":"assistant","tool_calls":[{"id":"c2","type":"function","function":{"name":"read","arguments":"{\"path\":\"a.txt\",\"lines\":[1,2]}"}}]}]}`},
	} {
		said := func(body string) (texts []string) {
			pt, ok := promptTextOf(c.proto, []byte(body), 1, PartChat, true, 0)
			if !ok {
				t.Fatalf("%s: no text of the prompt", c.proto)
			}
			for _, it := range pt.Items {
				for _, pc := range it.Pieces {
					texts = append(texts, pc.Text)
				}
			}
			return texts
		}
		n, deep := 0, 0
		for _, text := range said(c.body) {
			n += len(text)
			if strings.Count(text, "[") == 3_000 && strings.Count(text, "1") == 2_000 {
				deep++
			}
		}
		if deep != calls || n > 70<<20 {
			t.Errorf("%s: %d of %d calls shown, in %d MB, of a request of %d KB", c.proto, deep, calls, n>>20, len(c.body)>>10)
		}
		want := "{\n  \"path\": \"a.txt\",\n  \"lines\": [\n    1,\n    2\n  ]\n}"
		if all := strings.Join(said(c.plain), "\x00"); !strings.Contains(all, want) {
			t.Errorf("%s: a plain call isn't laid out: %q", c.proto, all)
		}
	}
}

// What a page's endpoint answers, or a script run beside it, may be deep
// too: the agent gets it in one line then.
func TestDeepEndpointAnswerIsOneLine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	caps, err := artifact.ParseCapabilities(json.RawMessage(`{"db": {}, "endpoints": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := artifact.PublishPage(artifact.Publish{Page: []byte("<!doctype html><title>EP</title><p>ep</p>"), Capabilities: caps})
	if err != nil {
		t.Fatal(err)
	}
	ran := func(code string) string {
		args, _ := json.Marshal(map[string]any{"id": a.ID, "action": "run_script", "code": code})
		said, err := artifactEndpointsToolCall(context.Background(), args)
		if err != nil {
			t.Fatal(err)
		}
		return said
	}
	if said := ran(`let a = Array(2000).fill(1); for (let i = 0; i < 2000; i++) a = [a]; return a`); strings.Count(said, "1") < 2000 || len(said) > 1<<20 {
		t.Errorf("a deep answer takes %d KB: %.200s", len(said)>>10, said)
	}
	if said := ran(`return {a: [1]}`); !strings.Contains(said, "\"a\": [\n") {
		t.Errorf("a plain answer isn't laid out: %s", said)
	}
}
