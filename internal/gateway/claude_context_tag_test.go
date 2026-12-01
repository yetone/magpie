package gateway

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// A conversation billion-context (bili) sends through magpie goes on in its
// run (#8189). bili sits between Claude Code and magpie and starts the text
// of every message with its tag, the reply's too, but only from the request
// after the one the reply answered: the run kept its reply as it said it,
// the next turn came back with it tagged, and each turn was told to a new
// Claude Code, ~201K written to the 1h cache again with 27,555 read. The
// bodies are bili 0.1.217's own, as it sent them to a fake upstream.
func TestContextTaggedConversationGoesOnInItsRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for Claude Code")
	}
	dir := t.TempDir()
	ev := func(e string) string { return `echo '{"type":"stream_event","event":` + e + `}'` }
	script := `#!/bin/sh
n=0
while read -r line; do
  n=$((n+1))
  ` + ev(`{"type":"message_start","message":{"id":"m'$n'","model":"claude-opus-5-5","usage":{"input_tokens":1}}}`) + `
  if [ $n = 1 ]; then
    ` + ev(`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`) + `
    ` + ev(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Looking at it:"}}`) + `
    ` + ev(`{"type":"content_block_stop","index":0}`) + `
    ` + ev(`{"type":"content_block_start","index":1,"content_block":{"type":"thinking","thinking":"","signature":""}}`) + `
    ` + ev(`{"type":"content_block_delta","index":1,"delta":{"type":"thinking_delta","thinking":"the rest"}}`) + `
    ` + ev(`{"type":"content_block_delta","index":1,"delta":{"type":"signature_delta","signature":"sig"}}`) + `
    ` + ev(`{"type":"content_block_stop","index":1}`) + `
    ` + ev(`{"type":"content_block_start","index":2,"content_block":{"type":"text","text":""}}`) + `
    ` + ev(`{"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"Here is the answer."}}`) + `
    ` + ev(`{"type":"content_block_stop","index":2}`) + `
  else
    ` + ev(`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`) + `
    ` + ev(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pid '$$' turn '$n'"}}`) + `
    ` + ev(`{"type":"content_block_stop","index":0}`) + `
  fi
  ` + ev(`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`) + `
  ` + ev(`{"type":"message_stop"}`) + `
  echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
done
`
	testenv.Program(t, filepath.Join(dir, "claude"), script)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	runsEndWithTest(t, dir)
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	s := New()
	t.Cleanup(s.subscription.abortAll)
	p := provider.Provider{ID: "claude", Account: &provider.Account{Agent: "claude", User: "u"}}
	ask := func(msgs []string) []struct{ Type, Text string } {
		t.Helper()
		body := `{"model":"claude-opus-5-5","max_tokens":100,"system":"be brief","tools":[{"name":"read","input_schema":{"type":"object"}}],"messages":[` + strings.Join(msgs, ",") + `]}`
		rec := httptest.NewRecorder()
		var u Usage
		if code, msg := s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, p, "claude-opus-5-5", []byte(body), &u); code != 200 {
			t.Fatalf("%d %s", code, msg)
		}
		var res struct {
			Content []struct{ Type, Text string } `json:"content"`
		}
		if json.Unmarshal(rec.Body.Bytes(), &res) != nil || len(res.Content) == 0 {
			t.Fatalf("no answer: %s", rec.Body)
		}
		return res.Content
	}
	// what bili makes of a message: its tag, a newline, the text
	ref := 0
	tagged := func(tokens, text string) string {
		ref++
		return `<acp tokens="` + tokens + `" type="text" time="2026-12-01 13:58:42">m` + strconv.Itoa(100000 + ref)[1:] + "</acp>\n" + text
	}
	user := func(text string) string {
		return `{"role":"user","content":[{"type":"text","text":` + strconv.Quote(tagged("984", text)) + `}]}`
	}
	// the reply as bili sends it back: each text block tagged
	reply := func(blocks []struct{ Type, Text string }) string {
		var parts []string
		for _, b := range blocks {
			switch b.Type {
			case "text":
				parts = append(parts, `{"type":"text","text":`+strconv.Quote(tagged("9", b.Text))+`}`)
			case "thinking":
				parts = append(parts, `{"type":"thinking","thinking":"the rest","signature":"sig"}`)
			}
		}
		return `{"role":"assistant","content":[` + strings.Join(parts, ",") + `]}`
	}

	conv := []string{user("hi")}
	first := ask(conv)
	if len(first) != 3 {
		t.Fatalf("the first reply: %+v", first)
	}
	pid := ""
	for turn := 2; turn <= 3; turn++ {
		conv = append(conv, reply(first), user("and? "+strconv.Itoa(turn)))
		got := ask(conv)
		if len(got) != 1 || !strings.HasSuffix(got[0].Text, " turn "+strconv.Itoa(turn)) {
			t.Fatalf("turn %d went to a new Claude Code: %+v\n%s", turn, got, logs.String())
		}
		if p := strings.Fields(got[0].Text)[1]; pid != "" && p != pid {
			t.Fatalf("turn %d in another run: %s, %s", turn, pid, p)
		} else {
			pid = p
		}
		first = got
	}
	if strings.Contains(logs.String(), "no run here has had this conversation") {
		t.Fatalf("log:\n%s", logs.String())
	}
}

// The tag is bili's: its name and attributes as acpTag writes them, at
// the start of a message's text, and nothing else is taken out.
func TestWithoutContextTag(t *testing.T) {
	for in, want := range map[string]string{
		"<acp tokens=\"984\" type=\"text\" time=\"2026-12-01 13:58:42\">m00001</acp>\nhi": "hi",
		"<acp tokens=\"1.2K\" type=\"text\">m00012</acp>\nhi":                             "hi",
		"<acp tokens=\"34K\" type=\"Bash\">m123456</acp>\nfile1":                          "file1",
		"<acp tokens=\"9\" type=\"text\">m00002</acp>":                                    "",
		"see <acp tokens=\"9\" type=\"text\">m00002</acp>\nhi":                            "see <acp tokens=\"9\" type=\"text\">m00002</acp>\nhi",
		"<acp tokens=\"9\" type=\"text\">hello</acp>\nhi":                                 "<acp tokens=\"9\" type=\"text\">hello</acp>\nhi",
		"<acp ref=m00002>hi": "<acp ref=m00002>hi",
		"plain":              "plain",
	} {
		if got := withoutContextTag(in); got != want {
			t.Errorf("withoutContextTag(%q) = %q, want %q", in, got, want)
		}
	}
}
