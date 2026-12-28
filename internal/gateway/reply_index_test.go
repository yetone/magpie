package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// A model that makes two calls at once may write their arguments by turns.
// The second call moved the first one's unfinished arguments to a new place,
// which a strings.Builder doesn't allow: the next piece of them ended the
// reply with a panic.
func TestOllamaCallsWrittenByTurns(t *testing.T) {
	fresh(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, c := range []string{
			`{"index":0,"id":"call_a","type":"function","function":{"name":"read_file","arguments":"{\"path\":"}}`,
			`{"index":1,"id":"call_b","type":"function","function":{"name":"list_dir","arguments":"{\"dir\":"}}`,
			`{"index":0,"function":{"arguments":"\"a.go\"}"}}`,
			`{"index":1,"function":{"arguments":"\"src\"}"}}`,
		} {
			io.WriteString(w, `data: {"choices":[{"index":0,"delta":{"tool_calls":[`+c+`]}}]}`+"\n\n")
		}
		io.WriteString(w, `data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(up.Close)
	ollamaPlan(t, up.URL+"/v1")
	h := lanGuard(New().Handler())
	w := ollamaCall(t, h, "/api/chat", `{"model":"plan/seer","messages":[{"role":"user","content":"look"}],"stream":true}`)
	if w.Code != 200 {
		t.Fatalf("%d %.300s", w.Code, w.Body)
	}
	var got []string
	for _, l := range ndjson(t, w.Body.String()) {
		for _, c := range l.Get("message.tool_calls").Array() {
			got = append(got, c.Get("id").String()+" "+c.Get("function.name").String()+c.Get("function.arguments").Raw)
		}
	}
	want := []string{`call_a read_file{"path":"a.go"}`, `call_b list_dir{"dir":"src"}`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the calls came out as %q, want %q", got, want)
	}
}

// The calls of a reply come out in the order of their indexes, and one that
// has none comes after those before it.
func TestOllamaReplyCallsInOrder(t *testing.T) {
	o := &ollamaWriter{w: httptest.NewRecorder(), header: http.Header{}, sse: true, status: 200}
	for _, c := range []string{
		`{"index":7,"function":{"name":"c"}}`,
		`{"index":2,"function":{"name":"b"}}`,
		`{"function":{"name":"d"}}`,
		`{"index":0,"function":{"arguments":"{}"}}`,
		`{"index":7,"function":{"arguments":"{\"x\":1}"}}`,
	} {
		o.Write([]byte(`data: {"choices":[{"index":0,"delta":{"tool_calls":[` + c + `]}}]}` + "\n\n"))
	}
	var got []string
	for _, c := range o.toolCalls() {
		got = append(got, fmt.Sprint(c.Function.Index, c.ID, " ", c.Function.Name, string(c.Function.Arguments)))
	}
	want := []string{"0call_0 b{}", `1call_1 c{"x":1}`, "2call_2 d{}"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// indexedReply is a Chat Completions stream of one tool call with the index
// at.
func indexedReply(at string) string {
	return `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":` + at + `,"id":"call_up","type":"function","function":{"name":"read_file","arguments":"{\"pa"}}]}}]}` + "\n\n" +
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":` + at + `,"function":{"arguments":"th\":\"a.go\"}"}}]}}]}` + "\n\n" +
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}` + "\n\n" +
		"data: [DONE]\n\n"
}

// The gateway numbers a reply's calls from 0 whatever the provider said, so
// the check of a relay sees no other index today. Its reader doesn't count on
// it: 3,000,000 took 315 MB for the calls below it, and -1 was a panic.
func TestRelayCheckIndexTakesNoRoom(t *testing.T) {
	for _, at := range []string{"0", "3000000", "-1"} {
		t.Run(at, func(t *testing.T) {
			var calls []string
			made := madeBy(func() { _, calls, _ = readChatStream([]byte(indexedReply(at))) })
			if len(calls) != 1 || calls[0] != `read_file({"path":"a.go"})` {
				t.Errorf("the call was read as %q", calls)
			}
			if most := uint64(16 << 20); made > most {
				t.Errorf("a reply of one call took %d MB", made>>20)
			}
		})
	}
}
