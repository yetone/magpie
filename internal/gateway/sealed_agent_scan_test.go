package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// hasSealedAgentMessageListed is hasSealedAgentMessage as it was: the body
// decoded, its input listed and every item decoded.
func hasSealedAgentMessageListed(body []byte) bool {
	var request map[string]json.RawMessage
	if decodeJSONView(body, &request) != nil {
		return false
	}
	items, isList := inputList(request["input"])
	if !isList {
		return false
	}
	for _, raw := range items {
		if sealedAgentItem(raw) {
			return true
		}
	}
	return false
}

// hasSealedAgentMessage answers as the listing it replaces did, for agent
// messages sealed or not, a type spelt with escapes or under a key in
// other case, items that aren't objects, and inputs that aren't lists.
func TestHasSealedAgentMessageAsListed(t *testing.T) {
	const sealed = `"gAAAAABoXyZ_abc-123=="`
	// a backslash, built so no editor or tool unescapes the cases below
	esc := string(rune(92))
	agent := func(typ, payload string) string {
		return `{"` + typ + `":"agent_message","content":[{"type":"input_text","text":"Message Type: MESSAGE"},{"type":"encrypted_content","encrypted_content":` + payload + `}]}`
	}
	items := []string{
		`{"type":"message","role":"user","content":[{"type":"input_text","text":"hi \"agent_message\""}]}`,
		`{"type":"message","role":"user","content":"caf` + esc + `u00e9"}`,
		`{"type":"function_call","name":"agent_message","arguments":"{}","call_id":"c1"}`,
		agent("type", sealed),
		agent("type", `"not sealed"`),
		agent("TYPE", sealed),
		agent("Type", sealed),
		`{"type":"agent` + esc + `u005fmessage","content":[{"type":"encrypted_content","encrypted_content":` + sealed + `}]}`,
		`{"type":"` + esc + `u0061gent_message","content":[{"type":"encrypted_content","encrypted_content":` + sealed + `}]}`,
		`{"type":"agent_message","content":null}`,
		`{"type":"agent_message","content":"text"}`,
		`{"type":"agent_message","content":[]}`,
		`{"type":1,"content":[{"type":"encrypted_content","encrypted_content":` + sealed + `}]}`,
		`{"type":"agent_message","type":"message","content":[{"type":"encrypted_content","encrypted_content":` + sealed + `}]}`,
		`{"type":"message","type":"agent_message","content":[{"type":"encrypted_content","encrypted_content":` + sealed + `}]}`,
		`"agent_message"`,
		`["agent_message"]`,
		`null`,
		`7`,
	}
	var bodies []string
	for i, a := range items {
		bodies = append(bodies, `{"model":"m","input":[`+a+`]}`)
		for _, b := range items[i:] {
			bodies = append(bodies,
				`{"model":"m","input":[`+a+`,`+b+`]}`,
				`{"input":[ `+b+` , `+a+` ],"stream":true}`)
		}
	}
	bodies = append(bodies,
		`{"input":null}`, `{"input":"agent_message"}`, `{"input":[]}`, `{"input":{}}`, `{}`, `[]`, `null`, ``, `{"input":[`,
		`{"input":[`+agent("type", sealed)+`],"input":[]}`,
		`{"input":[],"input":[`+agent("type", sealed)+`]}`,
		`{"INPUT":[`+agent("type", sealed)+`]}`,
		`{"input":[`+agent("type", sealed)+`]} x`,
	)
	// past validMemoMin, where the body's members are read once and kept
	pad := `,"instructions":"` + strings.Repeat("x", 70_000) + `"`
	for _, a := range items[3:9] {
		bodies = append(bodies, `{"model":"m","input":[`+a+`]`+pad+`}`)
	}
	n := 0
	for _, b := range bodies {
		want := hasSealedAgentMessageListed([]byte(b))
		if got := hasSealedAgentMessage([]byte(b)); got != want {
			t.Errorf("%.200s: %v, listed %v", b, got, want)
		}
		if want {
			n++
		}
	}
	if n == 0 || n == len(bodies) {
		t.Fatalf("%d of %d bodies sealed: the cases don't tell the two apart", n, len(bodies))
	}
}

// A long Codex request with no agent message is answered without listing
// its input or decoding its items: each item decoded, it cost ~560 KB.
func TestHasSealedAgentMessageDecodesNoItem(t *testing.T) {
	body := largeConversation(provider.Responses, "m", 75_000)
	if hasSealedAgentMessage(body) {
		t.Fatal("no agent message in it")
	}
	if n := allocatedEach(func() { hasSealedAgentMessage(body) }); n > 4<<10 {
		t.Fatalf("%d bytes to find no agent message in a %d KB request", n, len(body)>>10)
	}
	// a sealed agent message among them is still found
	sealed := strings.Replace(string(body), `"input":[`, fmt.Sprintf(`"input":[{"type":"agent_message","content":[{"type":"encrypted_content","encrypted_content":%q}]},`, "gAAAAABoXyZ_abc"), 1)
	if !hasSealedAgentMessage([]byte(sealed)) {
		t.Fatal("the sealed agent message was missed")
	}
}

// A Codex turn holding no agent message, as written or escaped, is told
// so off a look through its bytes, without walking its input's items.
func TestHasSealedAgentMessageWalksNoItem(t *testing.T) {
	body := largeConversation(provider.Responses, "m", 75_000)
	if mayBeAgentMessage(body) {
		t.Skip("the fixture has an ASCII escape")
	}
	walked := 0
	was := sealedWalk
	sealedWalk = func(body []byte, f func([]byte) bool) bool { walked++; return was(body, f) }
	defer func() { sealedWalk = was }()
	if hasSealedAgentMessage(body) || walked != 0 {
		t.Fatalf("walked the input %d times for a turn with no agent message", walked)
	}
	sealed := strings.Replace(string(body), `"input":[`, `"input":[{"type":"agent_message","content":[{"type":"encrypted_content","encrypted_content":"gAAAAABoXyZ_abc"}]},`, 1)
	if !hasSealedAgentMessage([]byte(sealed)) || walked != 1 {
		t.Fatalf("a sealed agent message: walked %d", walked)
	}
}

func BenchmarkHasSealedAgentMessage(b *testing.B) {
	body := largeConversation(provider.Responses, "m", 75_000)
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for b.Loop() {
		hasSealedAgentMessage(body)
	}
}
