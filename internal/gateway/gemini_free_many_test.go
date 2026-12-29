package gateway

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// manyFree is a request for a Gemini model whose one tool has n parameters of
// any value, and manyArgs a call's arguments with a value for each.
func manyFree(n int, before, after string) string {
	var b strings.Builder
	b.WriteString(before)
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"p%d":{}`, i)
	}
	return b.String() + after
}

func manyArgs(n int) string {
	var b strings.Builder
	b.WriteByte('{')
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `\"p%d\":\"[%d]\"`, i, i)
	}
	return b.String() + "}"
}

const geminiChatAsk = `{"model":"fake/gemini-3-pro","stream":true,"messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"put","parameters":{"type":"object","properties":{`

// saidAsGemini is what a client is told of a Gemini model's streamed reply.
func saidAsGemini(t *testing.T, path, ask, reply string) (int, string) {
	t.Helper()
	up := setup(t, provider.Chat, &fake{t: t, reply: reply, ctype: "text/event-stream"})
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: up.URL + "/v1", Models: []string{"gemini-3-pro"}}); err != nil {
		t.Fatal(err)
	}
	return post(t, path, ask)
}

// A call's arguments were read through once for each parameter of any value
// its tool declares: 30,000 of them, each given, took over a minute.
func TestGeminiManyFreeParametersReadOnce(t *testing.T) {
	const n = 30_000
	args := manyArgs(n)
	stream := `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"put","arguments":"` + args + `"}}]}}]}` + "\n\n" +
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}` + "\n\ndata: [DONE]\n\n"
	chat := manyFree(n, geminiChatAsk, `}}}}]}`)
	msg := manyFree(n, `{"model":"fake/gemini-3-pro","stream":true,"max_tokens":9,"messages":[{"role":"user","content":"hi"}],"tools":[{"name":"put","input_schema":{"type":"object","properties":{`, `}}}]}`)
	for _, c := range []struct{ name, path, ask string }{
		{"relayed", "/v1/chat/completions", chat},
		{"translated", "/v1/messages", msg},
	} {
		t.Run(c.name, func(t *testing.T) {
			inOneGo(t, "a call with 30,000 values", func() {
				code, got := saidAsGemini(t, c.path, c.ask, stream)
				if want := fmt.Sprintf(`\"p%d\":[%d]`, n-1, n-1); code != 200 || !strings.Contains(got, want) {
					t.Fatalf("%d, no %s in %d bytes: %.300s", code, want, len(got), got)
				}
			})
		})
	}
}

// Each choice that ended went through every call held for any choice. Their
// arguments are cut short, so each is held until its choice ends.
func TestGeminiManyHeldCallsLetGoAtOnce(t *testing.T) {
	const n = 40_000
	tools := freeObjectPathsOf([]byte(manyFree(1, geminiChatAsk, `}}}}]}`)))
	if len(tools) != 1 {
		t.Fatalf("%d tools with a free object", len(tools))
	}
	inOneGo(t, "40,000 held calls", func() {
		tidy, said := &freeTidy{proto: provider.Chat, sse: true, tools: tools}, 0
		say := func(ev string) {
			said += bytes.Count(tidy.write([]byte(ev+"\n\n")), []byte(`{\"p0\":\"[`))
		}
		for i := range n {
			say(fmt.Sprintf(`data: {"choices":[{"index":%d,"delta":{"tool_calls":[{"index":0,"id":"c%d","type":"function","function":{"name":"put","arguments":"{\"p0\":\"[%d]\""}}]}}]}`, i, i, i))
		}
		if said != 0 {
			t.Fatalf("%d calls weren't held", said)
		}
		for i := range n {
			say(fmt.Sprintf(`data: {"choices":[{"index":%d,"delta":{},"finish_reason":"tool_calls"}]}`, i))
		}
		if said != n {
			t.Fatalf("%d calls came", said)
		}
	})
}

// A call's place in its choice goes back as the provider said it, a whole
// number or not: one that wasn't lost the event that ends the reply. The
// arguments here are cut short, so they are held to that event.
func TestGeminiHeldCallKeepsItsIndex(t *testing.T) {
	ask := manyFree(1, geminiChatAsk, `}}}}]}`)
	for _, idx := range []string{`0`, `"0"`, `1.5`} {
		_, got := saidAsGemini(t, "/v1/chat/completions", ask,
			`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":`+idx+`,"id":"c1","type":"function","function":{"name":"put","arguments":"{\"p0\":\"[1]\""}}]}}]}`+"\n\n"+
				`data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
		if !strings.Contains(got, `{\"p0\":\"[1]\"`) || !strings.Contains(got, `"finish_reason":"tool_calls"`) || strings.Count(got, `"index":`+idx) < 2 {
			t.Errorf("index %s: %s", idx, got)
		}
	}
}
