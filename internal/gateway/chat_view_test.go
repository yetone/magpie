package gateway

import (
	"bytes"
	"encoding/json"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// chatHistory is a Chat request of turns rounds: a system prompt in parts,
// the user's ask, then for each round an assistant turn that thinks and
// calls a tool, and the tool's long output, with tools, a response format
// and access programs beside them.
func chatHistory(turns int) []byte {
	var b strings.Builder
	b.WriteString(`{"model":"m","messages":[{"role":"system","content":[{"type":"text","text":"be <b>brief</b>"}]},{"role":"user","content":"fix it"}`)
	for i := range turns {
		id := strconv.Itoa(i)
		b.WriteString(`,{"role":"assistant","content":"looking","reasoning_content":"think ` + id + `","tool_calls":[{"id":"c` + id + `","type":"function","function":{"name":"read","arguments":"{\"path\":\"a` + id + `.go\"}"}}]}`)
		b.WriteString(`,{"role":"tool","tool_call_id":"c` + id + `","content":"` + strings.Repeat(`line é of the file\n`, 120) + `"}`)
		b.WriteString(`,{"role":"developer","content":"reminder ` + id + `"}`)
	}
	b.WriteString(`],"tools":[{"type":"function","function":{"name":"read","description":"reads","parameters":{"type":"object","properties":{"path":{"type":"string"}}}}}],`)
	b.WriteString(`"response_format":{"type":"json_schema","json_schema":{"name":"r","schema":{"type":"object"}}},"access_programs":["p1"],"stream":true}`)
	return []byte(b.String())
}

// A Chat parse reads the body as a view and copies only what the Request
// keeps: nothing in it changes when the body's bytes are written over
// after, as a route's rewrite of an unheld body may.
func TestReadChatKeepsNoBodyBytes(t *testing.T) {
	body := chatHistory(6)
	want, err := parseChat(bytes.Clone(body))
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseChat(body)
	if err != nil {
		t.Fatal(err)
	}
	for i := range body {
		body[i] = 'x'
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the parse changed with its body:\n%+v\n%+v", got, want)
	}
	if len(got.systemRaw) != 7 || len(got.Tools) != 1 || string(got.Tools[0].Schema) == "" ||
		string(got.AccessPrograms) != `["p1"]` || got.Format == nil || string(got.Format.Schema) != `{"type":"object"}` {
		t.Fatalf("parse: %d system, tools %+v, programs %s, format %+v", len(got.systemRaw), got.Tools, got.AccessPrograms, got.Format)
	}
}

// Each message's content is read into strings of its own, so a parse
// allocates about one copy of the conversation and the parts around it
// (2.3 times this body), where a copy of every raw value before those
// strings, a map for each assistant turn and parts grown turn by turn
// made it 3.9 times.
func TestReadChatCopiesTheConversationOnce(t *testing.T) {
	body := chatHistory(200)
	if _, err := parseChat(body); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	const runs = 5
	for range runs {
		parseChat(body)
	}
	runtime.ReadMemStats(&after)
	if per := (after.TotalAlloc - before.TotalAlloc) / runs; per > uint64(len(body))*11/4 {
		t.Fatalf("a parse of a %d-byte body allocated %d bytes", len(body), per)
	}
}

// parseArgs checks the arguments where they lie, with json.Valid's
// grammar: what it keeps as an object and what it wraps are as before.
func TestParseArgsAsJSONValid(t *testing.T) {
	for _, s := range []string{``, ` `, `{}`, `{"a":1}`, ` {"a":[1,2]} `, `{"a":1} x`, `{"a":}`, `[1]`, `"s"`, `{`, `{"a":"é"}`, `{"a":"\x01"}`, "{\"a\":\"\xff\"}", `nope`} {
		got := parseArgs(s)
		var want json.RawMessage
		switch t := strings.TrimSpace(s); {
		case t == "":
			want = json.RawMessage("{}")
		case json.Valid([]byte(t)) && strings.HasPrefix(t, "{"):
			want = json.RawMessage(t)
		default:
			want, _ = json.Marshal(map[string]string{"input": t})
		}
		if !bytes.Equal(got, want) {
			t.Errorf("parseArgs(%q) = %s, want %s", s, got, want)
		}
	}
}

func BenchmarkReadChat(b *testing.B) {
	body := chatHistory(200)
	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		parseChat(body)
	}
}
