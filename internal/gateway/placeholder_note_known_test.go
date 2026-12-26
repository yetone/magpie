package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// scansOf counts the bodies checked byte by byte that f picks, until the test
// ends.
func scansOf(t *testing.T, f func(data []byte) bool) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	told := func(data []byte) {
		if f(data) {
			n.Add(1)
		}
	}
	validScanned.Store(&told)
	t.Cleanup(func() { validScanned.Store(nil) })
	return &n
}

// What is known of a body with the note in it, from the body it was put in,
// is what a reading of it finds: wherever the note goes, the fields, the
// conversation's elements and the words are the same, and it isn't read.
func TestNotedBodyIsKnown(t *testing.T) {
	const ph = "{{HOSTNAME_abcdefgh}}"
	long := strings.Repeat("a long prompt ", 60)
	list := func(row string, n, at int) string {
		var rows []string
		for i := range n {
			said := fmt.Sprint("line ", i, " ", long)
			if i == at {
				said = "at " + ph
			}
			rows = append(rows, fmt.Sprintf(row, said))
		}
		return "[" + strings.Join(rows, ", ") + "]"
	}
	const (
		output = `{"type":"function_call_output","call_id":"t","output":"%s"}`
		said   = `{"type":"message","role":"user","content":[{"type":"input_text","text":"%s"}]}`
		result = `{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"%s"}]}`
		tool   = `{"role":"tool","tool_call_id":"t","content":"%s"}`
		parts  = `{"role":"user","parts":[{"functionResponse":{"name":"f","response":{"r":"%s"}}}]}`
		tools  = `"tools":[{"name":"f","description":"` + ph + `"}]`
	)
	for name, c := range map[string]struct {
		from  provider.Protocol
		body  string
		known bool
	}{
		"after an output":         {provider.Responses, `{"model":"m","instructions":"I","input":` + list(output, 90, 40) + `,"stream":true}`, true},
		"after the last output":   {provider.Responses, ` {"model":"m","input":` + list(output, 90, 89) + ` , "stream":true} `, true},
		"before what is said":     {provider.Responses, `{"model":"m","input":` + list(said, 90, 30) + `,"tools":[]}`, true},
		"before the first said":   {provider.Responses, `{"model":"m","input":` + list(said, 90, 0) + `}`, true},
		"first, for the tools":    {provider.Responses, `{"model":"m",` + tools + `,"input":` + list(said, 90, -1) + `}`, true},
		"an input in words":       {provider.Responses, `{"model":"m","input":"` + ph + strings.Repeat(long, 90) + `","stream":true}`, true},
		"in the system blocks":    {provider.Anthropic, `{"model":"m","system":[{"type":"text","text":"` + ph + `"}],"messages":` + list(result, 90, -1) + `,"stream":true}`, true},
		"in the system words":     {provider.Anthropic, "\n{\"model\":\"m\",\"system\":\"at " + ph + `","messages":` + list(result, 90, -1) + `}`, true},
		"system after the talk":   {provider.Anthropic, `{"messages":` + list(result, 90, -1) + `,"system":"at ` + ph + `","model":"m"}`, true},
		"in a result":             {provider.Anthropic, `{"model":"m","system":"S","messages":` + list(result, 90, 50) + `}`, true},
		"for a null system":       {provider.Anthropic, `{"model":"m","system":null,` + tools + `,"messages":` + list(result, 90, -1) + `}`, true},
		"a system of its own":     {provider.Anthropic, `{"model":"m",` + tools + `,"messages":` + list(result, 90, -1) + `}`, false},
		"in a tool's message":     {provider.Chat, `{"model":"m","messages":` + list(tool, 90, 70) + `}`, true},
		"a first message":         {provider.Chat, `{"model":"m",` + tools + `,"messages":` + list(tool, 90, -1) + `}`, true},
		"in a function's parts":   {provider.Gemini, `{"contents":` + list(parts, 90, 20) + `,"generationConfig":{}}`, true},
		"in the instruction":      {provider.Gemini, `{"systemInstruction":{"parts":[{"text":"` + ph + `"}]},"contents":` + list(parts, 90, -1) + `}`, true},
		"an instruction, for all": {provider.Gemini, `{` + tools + `,"contents":` + list(parts, 90, -1) + `}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			body := []byte(c.body)
			defer holdBodyScoped(body, nil)()
			if !json.Valid(body) {
				t.Fatal("not a request")
			}
			was, _ := heldLongOf(body)
			bodyIndex(body, `"no_such_word"`)
			note := placeholderNoteIn(c.from, body)
			out := note.in(body)
			if !json.Valid(out) || bytes.Count(out, []byte(placeholderNote)) != 1 {
				t.Fatalf("not told once: %.200s", out)
			}
			// the same bytes read for themselves
			own := bytes.Clone(out)
			endOwn := holdBodyScoped(own, nil)
			want, _ := heldLongOf(own)
			endOwn()

			read := scansOf(t, func(data []byte) bool { return bytes.Equal(data, out) })
			known := note.known(body, out)
			if (known != nil) != c.known {
				t.Fatalf("known %v, want %v", known != nil, c.known)
			}
			defer holdBodyScoped(out, known)()
			got, _ := heldLongOf(out)
			if !got.valid || !slices.Equal(got.members, want.members) {
				t.Errorf("fields %v, want %v", got.members, want.members)
			}
			all := func(e heldLong) []int32 { return slices.Concat(e.all().first, e.all().rest) }
			if !was.indexed {
				// a prompt of one string has no elements to know; the list
				// made of it is read when it is asked for
				if got.indexed {
					t.Errorf("a conversation %d-%d known of a string", got.list, got.end)
				}
			} else if !got.indexed || got.list != want.list || got.end != want.end || !slices.Equal(all(got), all(want)) {
				t.Errorf("a conversation %d-%d of %d, want %d-%d of %d", got.list, got.end, len(all(got)), want.list, want.end, len(all(want)))
			}
			for _, w := range []string{
				`"role"`, `"developer"`, `"input_text"`, `"type":"text"`, `"system"`, `"stream"`, `"tools"`, `"no_such_word"`,
				ph, placeholderNote[:30], `"line 89 `, `"functionResponse"`, `"content"`, `]}`,
			} {
				if i, want := bodyIndex(out, w), bytes.Index(out, []byte(w)); i != want {
					t.Errorf("%s at %d, want %d", w, i, want)
				}
			}
			if n := read.Load(); c.known && n != 0 {
				t.Errorf("read whole %d times", n)
			}
		})
	}
}

// A masked request's body with the note in it isn't gone over from its first
// byte to its last: it was, on every turn of a conversation once one value of
// it was masked.
func TestNotedRequestIsKnown(t *testing.T) {
	const key = "sk-proj-abcdEFGH1234ijklMNOP5678qrst"
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sent, _ := io.ReadAll(r.Body); !bytes.Contains(sent, []byte(placeholderNote)) || bytes.Contains(sent, []byte(key)) {
			t.Errorf("sent %.300s", sent)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"held1","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
	}))
	defer up.Close()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"held1"}, Anthropic: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	read := scansOf(t, func(data []byte) bool {
		return bytes.HasPrefix(data, []byte(`{"model"`)) && bytes.Contains(data, []byte(placeholderNote))
	})
	code, body := post(t, "/v1/messages", `{"model":"fake/held1","max_tokens":10,"system":[{"type":"text","text":"Be brief."}],"messages":[{"role":"user","content":"`+
		strings.Repeat("a long prompt ", 6000)+`"},{"role":"assistant","content":"ok"},{"role":"user","content":"my key is `+key+`"}]}`)
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if n := read.Load(); n != 0 {
		t.Errorf("the body with the note in it read whole %d times", n)
	}
}

// Once a request is answered its body is told to the hooks as it came, not
// checked byte by byte again to see whether it asked for a stream.
func TestHookedReplyReadsNoBody(t *testing.T) {
	for _, stream := range []bool{true, false} {
		body := fmt.Appendf(nil, `{"model":%q,"input":"%s","stream":%v}`, t.Name(), strings.Repeat("a long prompt ", 6000), stream)
		end := holdBodyScoped(body, nil)
		rec := httptest.NewRecorder()
		w, done := gatewayResponse(rec, httptest.NewRequest("POST", "/v1/responses", nil), provider.Responses, body, nil)
		io.WriteString(w, `{"status":"completed"}`)
		end()
		read := scansOf(t, func(data []byte) bool { return bytes.Equal(data, body) })
		done()
		if n := read.Load(); n != 0 {
			t.Errorf("stream %v: the body read whole %d times after the reply", stream, n)
		}
		if rec.Flushed != stream {
			t.Errorf("stream %v: flushed %v", stream, rec.Flushed)
		}
	}
}

// A Responses stream's completed response is the reply the hooks are told,
// however its event is written; another event's isn't.
func TestGatewayReplyOfResponses(t *testing.T) {
	event := func(s string) string { return "data: " + s + "\n\n" }
	started := event(`{"type":"response.created","response":{"id":"r","status":"in_progress","output":[]}}`)
	delta := event(`{"type":"response.output_text.delta","item_id":"i","output_index":0,"content_index":0,"delta":"the words response.completed"}`)
	for name, c := range map[string]struct{ body, want string }{
		"completed": {started + delta + event(`{"type":"response.completed","response":{"id":"r","status":"completed","output":[]}}`), `{"id":"r","status":"completed","output":[]}`},
		"escaped":   {started + event(`{"type":"\u0072esponse.completed","response":{"id":"r2","status":"completed","output":[]}}`), `{"id":"r2","status":"completed","output":[]}`},
		"cut off":   {started + delta, ""},
		"not JSON":  {started + event(`{"type":"response.output_text.delta","delta":`) + event(`{"type":"response.completed","response":{"id":"r"}}`), ""},
	} {
		got, err := gatewayReply(provider.Responses, []byte(c.body))
		if (err != nil) != (c.want == "") || string(got) != c.want {
			t.Errorf("%s: %s %v, want %s", name, got, err, c.want)
		}
	}
}
