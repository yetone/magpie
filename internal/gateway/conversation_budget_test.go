package gateway

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
)

// choco9527 on Discord (#6541): an agent whose system prompt and tool list
// pass the 64 KiB a recorded turn's input keeps had its short new question
// left out of the recording, so Sessions could neither show nor find it.
// The case is the reporter's own (issue comment 7687083405): a 1 KiB system
// prompt beside 70 KiB, and 40 KiB beside a tool with a 30 KiB description;
// the vendor answers a fixed "OK"; the first question names the session, the
// second turn carries the first as history; a request that only carries the
// turn on after a tool's result must not show the question again as new.
// Every protocol the recorder reads goes through the same budget, each
// tried with its own request shape.
func TestGatewayConversationKeepsQuestionPastLargePrompt(t *testing.T) {
	fresh(t)
	if err := sessions.SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	const blue, green = "请检查蓝色方块 TEST_TURN_6541", "请检查绿色圆形 TEST_NEXT_6541"
	q := strconv.Quote
	tool := func(description string) string {
		return `{"name":"read_file","description":` + q(description) + `,"parameters":{"type":"object","properties":{"path":{"type":"string"}}}}`
	}
	type msg struct{ kind, text string } // user, assistant, call, result
	protocols := []struct {
		name  string
		proto provider.Protocol
		body  func(system, tool string, msgs []msg) string
		reply string
	}{
		{"chat", provider.Chat, func(system, tool string, msgs []msg) string {
			out := []string{`{"role":"system","content":` + q(system) + `}`}
			for _, m := range msgs {
				switch m.kind {
				case "call":
					out = append(out, `{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"read_file","arguments":"{}"}}]}`)
				case "result":
					out = append(out, `{"role":"tool","tool_call_id":"c1","content":`+q(m.text)+`}`)
				default:
					out = append(out, `{"role":"`+m.kind+`","content":`+q(m.text)+`}`)
				}
			}
			return `{"model":"m","messages":[` + strings.Join(out, ",") + `],"tools":[{"type":"function","function":` + tool + `}]}`
		}, `{"choices":[{"message":{"role":"assistant","content":"OK"}}]}`},
		{"anthropic", provider.Anthropic, func(system, tool string, msgs []msg) string {
			var out []string
			for _, m := range msgs {
				switch m.kind {
				case "call":
					out = append(out, `{"role":"assistant","content":[{"type":"tool_use","id":"c1","name":"read_file","input":{}}]}`)
				case "result":
					out = append(out, `{"role":"user","content":[{"type":"tool_result","tool_use_id":"c1","content":`+q(m.text)+`}]}`)
				default:
					out = append(out, `{"role":"`+m.kind+`","content":[{"type":"text","text":`+q(m.text)+`}]}`)
				}
			}
			tool = strings.Replace(tool, `"parameters":`, `"input_schema":`, 1)
			return `{"model":"m","max_tokens":1024,"system":` + q(system) + `,"messages":[` + strings.Join(out, ",") + `],"tools":[` + tool + `]}`
		}, `{"content":[{"type":"text","text":"OK"}]}`},
		{"responses", provider.Responses, func(system, tool string, msgs []msg) string {
			var out []string
			for _, m := range msgs {
				switch m.kind {
				case "call":
					out = append(out, `{"type":"function_call","call_id":"c1","name":"read_file","arguments":"{}"}`)
				case "result":
					out = append(out, `{"type":"function_call_output","call_id":"c1","output":`+q(m.text)+`}`)
				case "user":
					out = append(out, `{"type":"message","role":"user","content":[{"type":"input_text","text":`+q(m.text)+`}]}`)
				default:
					out = append(out, `{"type":"message","role":"assistant","content":[{"type":"output_text","text":`+q(m.text)+`}]}`)
				}
			}
			return `{"model":"m","instructions":` + q(system) + `,"input":[` + strings.Join(out, ",") + `],"tools":[` + strings.Replace(tool, `{"name":`, `{"type":"function","name":`, 1) + `]}`
		}, `{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"OK"}]}]}`},
		{"gemini", provider.Gemini, func(system, tool string, msgs []msg) string {
			var out []string
			for _, m := range msgs {
				switch m.kind {
				case "call":
					out = append(out, `{"role":"model","parts":[{"functionCall":{"name":"read_file","args":{}}}]}`)
				case "result":
					out = append(out, `{"role":"user","parts":[{"functionResponse":{"name":"read_file","response":{"result":`+q(m.text)+`}}}]}`)
				case "user":
					out = append(out, `{"role":"user","parts":[{"text":`+q(m.text)+`}]}`)
				default:
					out = append(out, `{"role":"model","parts":[{"text":`+q(m.text)+`}]}`)
				}
			}
			return `{"systemInstruction":{"parts":[{"text":` + q(system) + `}]},"contents":[` + strings.Join(out, ",") + `],"tools":[{"functionDeclarations":[` + tool + `]}]}`
		}, `{"candidates":[{"content":{"role":"model","parts":[{"text":"OK"}]}}]}`},
	}
	groups := []struct {
		name         string
		system, tool string
		over         bool
	}{
		{"control", strings.Repeat("A", 1<<10), tool("Reads a file."), false},
		{"system-70k", strings.Repeat("A", 70<<10), tool("Reads a file."), true},
		{"system-40k-tool-30k", strings.Repeat("A", 40<<10), tool(strings.Repeat("D", 30<<10)), true},
	}
	for _, p := range protocols {
		for _, g := range groups {
			t.Run(p.name+"/"+g.name, func(t *testing.T) {
				turns := [][]msg{
					{{"user", blue}},
					{{"user", blue}, {"assistant", "OK"}, {"user", green}},
					// the reply came back, then the agent called a tool and sends its result
					{{"user", blue}, {"assistant", "OK"}, {"user", green}, {"assistant", "OK"}, {"call", ""}, {"result", "file body"}},
				}
				session := p.name + "-" + g.name
				at := time.Now()
				for i, msgs := range turns {
					turn := conversationTurn(p.proto, []byte(p.body(g.system, g.tool, msgs)), []byte(p.reply))
					turn.Agent, turn.Session, turn.Time = "agent", session, at.Add(time.Duration(i)*time.Second)
					if err := sessions.SaveGatewayTurn(turn); err != nil {
						t.Fatal(err)
					}
				}
				tr, err := sessions.GatewayTranscript("agent", session)
				if err != nil || tr.Captured != 3 || tr.Cut != g.over {
					t.Fatalf("transcript: captured=%d cut=%v err=%v, want cut=%v", tr.Captured, tr.Cut, err, g.over)
				}
				var said, shown []string
				for _, part := range tr.Parts {
					if part.Role == "system" {
						continue
					}
					shown = append(shown, part.Role+":"+part.Text)
					if part.Role == "user" && part.Kind == "text" {
						said = append(said, part.Text)
					}
				}
				// each question whole, once, in the order asked
				if strings.Join(said, "|") != blue+"|"+green {
					t.Fatalf("recorded questions %q; shown %q", said, shown)
				}
				if i, j := slices.Index(shown, "user:"+blue), slices.Index(shown, "user:"+green); i < 0 || j < i || slices.Index(shown[i:j], "assistant:OK") < 0 {
					t.Fatalf("shown out of order: %q", shown)
				}
				if got := sessions.GatewayTitle("agent", session); got != blue {
					t.Fatalf("title %q, want the first question", got)
				}
				for _, needle := range []string{"TEST_TURN_6541", "TEST_NEXT_6541"} {
					hit, ok, err := sessions.SearchGateway(t.Context(), "agent", session, sessions.NeedleOf(needle))
					if err != nil || !ok || hit.Role != "user" {
						t.Fatalf("%s can't be found as the user's: hit=%+v ok=%v err=%v", needle, hit, ok, err)
					}
				}
			})
		}
	}
}
