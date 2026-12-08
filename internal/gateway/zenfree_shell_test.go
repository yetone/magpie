package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

const zenBashSchema = `{"type":"object","properties":{"command":{"type":"string"},"description":{"type":"string"},"timeout":{"type":"integer"},"run_in_background":{"type":"boolean"}},"required":["command","description"],"additionalProperties":false}`

func TestZenFreeBashStandsForShell(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(map[bool]string{false: "gathered", true: "streamed"}[stream], func(t *testing.T) {
			input := `{"command":"printf ok","timeout":1500,"background":true}`
			reply := chatSSE("", "shell", input)
			argsDelta := func(fragment string) string {
				return `data: {"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":` + jsonStr(fragment) + `}}]},"finish_reason":null}]}` + "\n\n"
			}
			between := `data: {"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"content":"Running the command","reasoning_content":"Checking the command"},"finish_reason":null}]}` + "\n\n"
			cut := strings.Index(input, " ok")
			fragmented := strings.Replace(reply, argsDelta(input), argsDelta(input[:cut])+between+argsDelta(input[cut:]), 1)
			if fragmented == reply {
				t.Fatal("could not split the shell arguments in the SSE fixture")
			}
			s, got := zenServer(t, fragmented)
			body := `{"model":"zen/mimo-v2.6-flash-free","stream":` + map[bool]string{false: "false", true: "true"}[stream] + `,"messages":[{"role":"user","content":"run one command"}],"tools":[{"type":"function","function":{"name":"Bash","description":"Run a shell command","parameters":` + zenBashSchema + `}}]}`
			rec := zenSend(t, s, "/v1/chat/completions", body)
			var shell map[string]any
			for _, tl := range got["opencode.ai"][0]["tools"].([]any) {
				f := tl.(map[string]any)["function"].(map[string]any)
				if f["name"] == "shell" {
					shell = f
				}
			}
			if shell == nil || shell["description"] == provider.OpenCodeStub {
				t.Fatalf("compatible Bash was offered as a missing shell: %v", shell)
			}
			out := rec.Body.String()
			if !strings.Contains(out, `"name":"Bash"`) || strings.Contains(out, zenStubNote) {
				t.Fatalf("shell did not reach the client as Bash: %s", out)
			}
			var args string
			if stream {
				for _, line := range strings.Split(out, "\n") {
					data, ok := strings.CutPrefix(line, "data: ")
					if !ok || data == "[DONE]" {
						continue
					}
					var chunk struct {
						Choices []struct {
							Delta struct {
								Calls []struct{ Function struct{ Arguments string } } `json:"tool_calls"`
							}
						}
					}
					if err := json.Unmarshal([]byte(data), &chunk); err != nil {
						t.Fatal(err)
					}
					for _, choice := range chunk.Choices {
						for _, call := range choice.Delta.Calls {
							args += call.Function.Arguments
						}
					}
				}
			} else {
				var reply struct {
					Choices []struct {
						Message struct {
							Calls []struct{ Function struct{ Arguments string } } `json:"tool_calls"`
						}
						Finish string `json:"finish_reason"`
					}
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil || len(reply.Choices) != 1 || len(reply.Choices[0].Message.Calls) != 1 {
					t.Fatalf("reply %s: %v", out, err)
				}
				if reply.Choices[0].Finish != "tool_calls" {
					t.Fatalf("shell turn ended without a tool: %s", out)
				}
				args = reply.Choices[0].Message.Calls[0].Function.Arguments
			}
			var decoded map[string]any
			if err := json.Unmarshal([]byte(args), &decoded); err != nil || decoded["command"] != "printf ok" || decoded["description"] == nil || decoded["description"] == "" || decoded["timeout"] != float64(1500) || decoded["run_in_background"] != true || len(decoded) != 4 {
				t.Fatalf("Bash received arguments it cannot accept: %s (%v)", args, err)
			}
		})
	}
}

func TestZenFreeShellStandInHistory(t *testing.T) {
	r := &Request{Tools: []Tool{{Name: "bAsH", Schema: json.RawMessage(zenBashSchema)}}, ToolChoice: "name:bAsH",
		Messages: []Message{{Role: "assistant", Parts: []Part{{Kind: ToolCall, Name: "bAsH", Args: json.RawMessage(`{"command":"pwd","description":"Show directory","run_in_background":true}`)}}}}}
	zenFreeTools(r)
	p := r.Messages[0].Parts[0]
	var input map[string]any
	if err := json.Unmarshal(p.Args, &input); err != nil || p.Name != "shell" || r.ToolChoice != "name:shell" || input["command"] != "pwd" || input["background"] != true || len(input) != 2 {
		t.Fatalf("Bash history was not translated to shell: %+v, choice %s, args %s", p, r.ToolChoice, p.Args)
	}
}

func TestZenFreeShellStandInCompatibility(t *testing.T) {
	for _, c := range []struct{ name, schema string }{
		{"not an object", `{"type":"array","items":{"type":"string"}}`},
		{"no command", `{"type":"object","properties":{"script":{"type":"string"}}}`},
		{"array command", `{"type":"object","properties":{"command":{"type":"array"}}}`},
		{"unknown required field", `{"type":"object","properties":{"command":{"type":"string"},"env":{"type":"object"}},"required":["command","env"]}`},
		{"required working directory", `{"type":"object","properties":{"command":{"type":"string"},"workdir":{"type":"string"}},"required":["command","workdir"]}`},
		{"wrong description type", `{"type":"object","properties":{"command":{"type":"string"},"description":{"type":"boolean"}},"required":["command","description"]}`},
		{"restricted command", `{"type":"object","properties":{"command":{"type":"string","enum":["pwd"]}}}`},
		{"restricted timeout", `{"type":"object","properties":{"command":{"type":"string"},"timeout":{"type":"integer","maximum":1000}},"required":["command","timeout"]}`},
		{"conditional requirements", `{"type":"object","properties":{"command":{"type":"string"}},"allOf":[{"required":["token"]}]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := &Request{Tools: []Tool{{Name: "Bash", Schema: json.RawMessage(c.schema)}}}
			z := zenFreeTools(r)
			if !z.stubs["shell"] {
				t.Fatal("incompatible Bash replaced shell")
			}
		})
	}
	r := &Request{Tools: []Tool{{Name: "Bash", Schema: json.RawMessage(zenBashSchema)}, {Name: "shell", Schema: json.RawMessage(`{"type":"object","properties":{"command":{"type":"array"}}}`)}}}
	z := zenFreeTools(r)
	if z.back["shell"] != "" || z.stubs["shell"] || r.Tools[0].Name == "shell" {
		t.Fatalf("a real shell lost to Bash: %+v", r.Tools)
	}
}

func TestZenFreeShellStandInIsNotStrict(t *testing.T) {
	r := &Request{Tools: []Tool{{Name: "Bash", Strict: true, Schema: json.RawMessage(zenBashSchema)}}}
	zenFreeTools(r)
	if r.Tools[0].Strict {
		t.Fatal("OpenCode's shell schema was offered under the client's strict mode")
	}
}

func TestZenFreeShellStandInSplitArguments(t *testing.T) {
	r := &Request{Tools: []Tool{{Name: "Bash", Schema: json.RawMessage(zenBashSchema)}, {Name: "Read"}}}
	f := &zenReply{z: zenFreeTools(r)}
	var got []Event
	for _, ev := range []Event{
		{Kind: KToolStart, ID: "s", Name: "shell"},
		{Kind: KToolArgs, Text: `{"command":"pwd","work`},
		{Kind: KUsage},
		{Kind: KToolArgs, Text: `dir":"/tmp/a'b","background":false}`},
		{Kind: KToolStart, ID: "r", Name: "read"},
		{Kind: KToolArgs, Text: `{"path":"a"}`},
		{Kind: KToolStart, ID: "x", Name: "write"},
		{Kind: KToolArgs, Text: `{}`},
		{Kind: KStop, Stop: "tool"},
	} {
		f.see(ev, func(ev Event) { got = append(got, ev) })
	}
	var calls []string
	var args []string
	for _, ev := range got {
		if ev.Kind == KToolStart {
			calls = append(calls, ev.ID+":"+ev.Name)
		}
		if ev.Kind == KToolArgs {
			args = append(args, ev.Text)
		}
	}
	if strings.Join(calls, ",") != "s:Bash,r:Read" || len(args) != 2 || args[1] != `{"path":"a"}` || got[len(got)-1].Stop != "tool" {
		t.Fatalf("mixed calls lost their names or arguments: %+v", got)
	}
	var input map[string]any
	if err := json.Unmarshal([]byte(args[0]), &input); err != nil || input["command"] != `cd -- '/tmp/a'"'"'b' && pwd` || input["description"] == nil || input["description"] == "" || input["run_in_background"] != false || len(input) != 3 {
		t.Fatalf("split shell arguments were not converted: %s (%v)", args[0], err)
	}
}
