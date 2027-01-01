package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/testenv"
)

// memberNamedAtMade is memberNamedAt as it was: each path looked up in a
// copy of the body as named so far, the name marshalled each time.
func memberNamedAtMade(b []byte, id string, paths []string) []byte {
	if id == "" || !bodyHasBytes(b, modelKey) || !json.Valid(b) {
		return b
	}
	name, _ := json.Marshal(id)
	for _, path := range paths {
		v := gjson.GetBytes(b, path)
		if v.Type != gjson.String || v.Index <= 0 || v.Str == id {
			continue
		}
		out := make([]byte, 0, len(b)+len(name))
		out = append(out, b[:v.Index]...)
		out = append(out, name...)
		b = append(out, b[v.Index+len(v.Raw):]...)
	}
	return b
}

// memberLineAtMade is memberLineAt as it was.
func memberLineAtMade(line []byte, id string, paths []string) []byte {
	rest, ok := bytes.CutPrefix(line, []byte("data:"))
	if !ok {
		return line
	}
	at := len(line) - len(rest)
	trimmed := bytes.TrimLeft(rest, " ")
	at += len(rest) - len(trimmed)
	end := len(line)
	for end > at && (line[end-1] == '\n' || line[end-1] == '\r') {
		end--
	}
	data := line[at:end]
	if len(data) == 0 || data[0] != '{' {
		return line
	}
	named := memberNamedAtMade(data, id, paths)
	if len(named) == len(data) && bytes.Equal(named, data) {
		return line
	}
	out := make([]byte, 0, len(line)+len(named)-len(data))
	out = append(out, line[:at]...)
	out = append(out, named...)
	return append(out, line[end:]...)
}

// memberLinesMade is memberLines as it was: each named line made, then
// copied into the run.
func memberLinesMade(b []byte, name string, paths []string) []byte {
	if name == "" || !bodyHasBytes(b, modelKey) {
		return b
	}
	var out []byte
	for i := 0; i < len(b); {
		j := bytes.IndexByte(b[i:], '\n')
		if j < 0 {
			j = len(b)
		} else {
			j += i + 1
		}
		line := b[i:j]
		named := line
		if bodyHasBytes(line, modelKey) {
			named = memberLineAtMade(line, name, paths)
		}
		if out == nil && !bytes.Equal(named, line) {
			out = append(make([]byte, 0, len(b)+64), b[:i]...)
		}
		if out != nil {
			out = append(out, named...)
		}
		i = j
	}
	if out == nil {
		return b
	}
	return out
}

// memberBodies are bodies and events that name a model, in each
// protocol's places and in the odd ones: escaped, twice, nested, not a
// string, cut short, already the name.
var memberBodies = []string{
	`{"id":"c1","object":"chat.completion.chunk","created":1,"model":"glm-5","choices":[{"index":0,"delta":{"content":"Hi"}}]}`,
	`{"id":"c1","model":"glm-5","choices":[{"delta":{"content":"\"model\":\"x\""}}]}`,
	`{"type":"response.created","response":{"id":"r","model":"gpt-5","output":[]}}`,
	`{"type":"response.completed","model":"top","response":{"model":"gpt-5","usage":{}}}`,
	`{"type":"message_start","message":{"id":"m","type":"message","model":"claude-x","content":[]}}`,
	`{"candidates":[{"content":{"parts":[{"text":"hi"}]}}],"modelVersion":"gemini-3"}`,
	`{"model":"asked","choices":[]}`,
	`{"model":"ma","choices":[]}`,
	`{"model":"a\"b","choices":[]}`,
	`{"model":null,"choices":[]}`,
	`{"model":5}`,
	`{"model":{"model":"inner"}}`,
	`{"model":"first","model":"second"}`,
	`{"Model":"case"}`,
	`{"message":{"model":"m"},"model":"t","response":{"model":"r"},"modelVersion":"v"}`,
	`{"modelVersion":"v","response":{"model":"r"},"message":{"model":"m"},"model":"t"}`,
	`{"model":"glm-5"`,
	`{"model":"glm-5"}}`,
	`{ "model" : "spaced" , "x" : [1,2] }`,
	`{"choices":[{"model":"in array"}]}`,
	`{"model":"中文模型","x":"é"}`,
	`{"model":""}`,
	`{}`,
	`[]`,
	`{"delta":{"text":"no name here"}}`,
}

// memberIDs are names put in, some that JSON escapes.
var memberIDs = []string{"asked", "b/glm", "", "a<b>&c", "q\"uote", "line sep", "bad\xffutf8", "中文", "first"}

// memberPathSets are the paths each protocol's replies have, and a path
// given twice.
var memberPathSets = [][]string{
	memberPaths, {"model"}, {"model", "response.model"}, {"model", "message.model"}, {"modelVersion"},
	{"model", "model"}, {"message.model", "model", "message.model"}, {"response.model", "model"},
}

// TestMemberNamedInOnePass: a body, a line and a run of lines are named as
// when each path was looked up in a copy named so far: every body, name
// and protocol's paths, the line in every framing, and a run of them.
func TestMemberNamedInOnePass(t *testing.T) {
	changed := 0
	for _, paths := range memberPathSets {
		for _, id := range memberIDs {
			var run, all []byte
			for _, body := range memberBodies {
				b := []byte(body)
				want := memberNamedAtMade(b, id, paths)
				if got := memberNamedAt(b, id, paths); !bytes.Equal(got, want) {
					t.Errorf("memberNamedAt(%s, %q, %q) = %s, was %s", body, id, paths, got, want)
				}
				if !bytes.Equal(want, b) {
					changed++
				}
				for _, line := range []string{"data: " + body + "\n", "data:" + body + "\r\n", "data:   " + body, "data: " + body + "\n\n", "event: x\n", "data: [DONE]\n", body + "\n", "data:\n", "data: \n"} {
					l := []byte(line)
					if got, want := memberLineAt(l, id, paths), memberLineAtMade(l, id, paths); !bytes.Equal(got, want) {
						t.Errorf("memberLineAt(%q, %q, %q) = %q, was %q", line, id, paths, got, want)
					}
				}
				run = fmt.Appendf(run, "event: e\ndata: %s\n\n", body)
				all = append(all, run...)
			}
			for _, r := range [][]byte{run, all, run[:len(run)/2], run[:len(run)-1], []byte(strings.ReplaceAll(string(run), "\n", "\r\n"))} {
				got, want := memberLines(r, id, paths), memberLinesMade(r, id, paths)
				if !bytes.Equal(got, want) {
					t.Errorf("memberLines(%q, %q) = %q, was %q", id, paths, got, want)
				}
				if bytes.Equal(want, r) && len(r) > 0 && &got[0] != &r[0] {
					t.Errorf("memberLines(%q, %q): a run with nothing named was copied", id, paths)
				}
			}
		}
	}
	if changed < 300 {
		t.Fatalf("only %d bodies named: the cases test little", changed)
	}
}

// TestMemberLinesAllocateOnce: a run of a stream's lines with a model to
// name is made in one allocation, the name written in place, and a run
// with none in no allocation.
func TestMemberLinesAllocateOnce(t *testing.T) {
	run := []byte("data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"glm-5\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Hi\"}}]}\n\n" +
		"data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"glm-5\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\" there\"}}]}\n\n")
	plain := []byte("data: {\"choices\":[{\"delta\":{\"content\":\"Hi\"}}]}\n\n")
	if bytes.Equal(memberLines(run, "z/glm-5", memberPaths), run) {
		t.Fatal("nothing named")
	}
	for name, c := range map[string]struct {
		f    func()
		most float64
	}{
		"named":     {func() { memberLines(run, "z/glm-5", memberPaths) }, 1},
		"none":      {func() { memberLines(plain, "z/glm-5", memberPaths) }, 0},
		"body":      {func() { memberNamedAt(run[6:115], "z/glm-5", []string{"model"}) }, 1},
		"same name": {func() { memberLines(run, "glm-5", memberPaths) }, 0},
	} {
		if n := testenv.AllocsPerRun(50, c.f); n > c.most && !raceOn {
			t.Errorf("%s: %.0f allocations, want at most %.0f", name, n, c.most)
		}
	}
}
