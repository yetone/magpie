package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// repeatedIDLoop plays a vendor whose call ids repeat across
// conversations, as Kimi's Chat API's count up from functions.Read:0 in
// each: every conversation's first step thinks about its own topic (its
// first user message) and makes the same call under the same id; the
// step after the tool result answers with text. Chat or Messages, by the
// path asked; streamed or whole, as asked on Chat. Each request is kept
// by its conversation's topic.
type repeatedIDLoop struct {
	mu  sync.Mutex
	got map[string][]byte // topic → the last request of its conversation
}

const repeatedCallID = "functions.read_file:0"

// repeatedThought is what the vendor thinks before its call in the
// conversation about topic.
func repeatedThought(topic string) string { return "Thinking privately about " + topic + "." }

func (u *repeatedIDLoop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var q struct {
		Stream   bool              `json:"stream"`
		Messages []json.RawMessage `json:"messages"`
	}
	json.Unmarshal(body, &q)
	topic, lastTool := "", false
	for _, raw := range q.Messages {
		m := gjson.ParseBytes(raw)
		if m.Get("role").String() == "system" {
			continue
		}
		if topic == "" {
			topic = m.Get("content").String()
		}
		lastTool = m.Get("role").String() == "tool" || strings.Contains(m.Get("content").Raw, `"tool_result"`)
	}
	u.mu.Lock()
	if u.got == nil {
		u.got = map[string][]byte{}
	}
	u.got[topic] = body
	u.mu.Unlock()
	think, _ := json.Marshal(repeatedThought(topic))
	if strings.HasSuffix(r.URL.Path, "/messages") {
		w.Header().Set("Content-Type", "application/json")
		if lastTool {
			io.WriteString(w, `{"id":"msg_2","type":"message","role":"assistant","model":"deepseek-v4.1-flash","content":[{"type":"text","text":"Done."}],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":9,"output_tokens":2}}`)
			return
		}
		io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"deepseek-v4.1-flash","content":[`+
			`{"type":"thinking","thinking":`+string(think)+`,"signature":"sig"},`+
			`{"type":"tool_use","id":"`+repeatedCallID+`","name":"read_file","input":{"path":"main.go"}}],`+
			`"stop_reason":"tool_use","stop_sequence":null,"usage":{"input_tokens":9,"output_tokens":3}}`)
		return
	}
	if !q.Stream {
		w.Header().Set("Content-Type", "application/json")
		if lastTool {
			io.WriteString(w, `{"id":"x","object":"chat.completion","model":"kimi-k2.6","choices":[{"index":0,"message":{"role":"assistant","content":"Done."},"finish_reason":"stop"}],"usage":{"prompt_tokens":9,"completion_tokens":2}}`)
			return
		}
		io.WriteString(w, `{"id":"x","object":"chat.completion","model":"kimi-k2.6","choices":[{"index":0,"message":{"role":"assistant","content":"","reasoning_content":`+string(think)+`,"tool_calls":[{"id":"`+repeatedCallID+`","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"main.go\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":9,"completion_tokens":3}}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	chunk := func(delta, finish string) string {
		return `data: {"id":"x","object":"chat.completion.chunk","model":"kimi-k2.6","choices":[{"index":0,"delta":` + delta + `,"finish_reason":` + finish + `}]}` + "\n\n"
	}
	if lastTool {
		io.WriteString(w, chunk(`{"role":"assistant","content":"Done."}`, `"stop"`)+"data: [DONE]\n\n")
		return
	}
	io.WriteString(w, chunk(`{"role":"assistant","content":null,"reasoning_content":`+string(think)+`}`, "null")+
		chunk(`{"tool_calls":[{"index":0,"id":"`+repeatedCallID+`","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"main.go\"}"}}]}`, "null")+
		chunk(`{}`, `"tool_calls"`)+"data: [DONE]\n\n")
}

func (u *repeatedIDLoop) last(topic string) []byte {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.got[topic]
}

// hnss on X: two agents' conversations about different topics at once,
// on one routing group ("Never stuck"), and one of them was shown
// something of the other's. The reasoning magpie gives back to a client
// that keeps none was remembered by key and agent alone, and found by
// the call's id and name: a vendor whose ids repeat across conversations
// (Kimi's functions.Read:0) had one conversation's thinking put into the
// other's next request, on Chat (id and name) and on Messages (id, name
// and the same input). Two conversations of one agent, at once, on the
// group, are each given back only their own.
func TestRecalledReasoningStaysInItsConversation(t *testing.T) {
	setup(t, provider.Chat, &fake{})
	up := &repeatedIDLoop{}
	us := httptest.NewServer(up)
	defer us.Close()
	if err := provider.Save(provider.Provider{ID: "kimi", Name: "Kimi", Key: "k", Chat: us.URL + "/v1",
		Models: []string{"kimi-k2.6"}, ReplayReasoning: true}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "ds", Name: "DeepSeek", Key: "k", Anthropic: us.URL + "/anthropic",
		Models: []string{"deepseek-v4.1-flash"}}); err != nil {
		t.Fatal(err)
	}
	// the shape TemplateSteady makes, in order; its members as written
	// (a group following the template takes the catalog's)
	for _, g := range []provider.Group{
		{ID: "never-stuck", Name: "Never stuck", Routing: provider.Ordered, Members: []string{"kimi/kimi-k2.6"}},
		{ID: "never-stuck-2", Name: "Never stuck 2", Routing: provider.Ordered, Members: []string{"ds/deepseek-v4.1-flash"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	key := TokenFor("opencode")
	topics := []string{"where is the login bug?", "plan my trip to Kyoto"}

	// both conversations at once, each step of the two together
	both := func(t *testing.T, ask func(topic string) (int, string)) {
		var wg sync.WaitGroup
		for _, topic := range topics {
			wg.Go(func() {
				if code, reply := ask(topic); code != 200 {
					t.Errorf("%q: %d %s", topic, code, reply)
				}
			})
		}
		wg.Wait()
		if t.Failed() {
			t.FailNow()
		}
	}

	t.Run("chat", func(t *testing.T) {
		for _, stream := range []bool{true, false} {
			srv := New()
			opening := func(topic string) string {
				return fmt.Sprintf(`{"role":"system","content":"You are OpenCode."},{"role":"user","content":%q}`, topic)
			}
			both(t, func(topic string) (int, string) {
				return grokBuildAsks(t, srv, key, fmt.Sprintf(`{"model":"group/never-stuck","stream":%t,%s,"messages":[%s]}`, stream, grokTools, opening(topic)))
			})
			both(t, func(topic string) (int, string) {
				return grokBuildAsks(t, srv, key, fmt.Sprintf(`{"model":"group/never-stuck","stream":%t,%s,"messages":[%s,
					{"role":"assistant","content":"","tool_calls":[{"id":%q,"type":"function","function":{"name":"read_file","arguments":"{\"path\":\"main.go\"}"}}]},
					{"role":"tool","tool_call_id":%q,"content":"package main"}]}`, stream, grokTools, opening(topic), repeatedCallID, repeatedCallID))
			})
			for _, topic := range topics {
				if got := reasoningSent(t, up.last(topic)); got != repeatedThought(topic) {
					t.Errorf("stream %t: the conversation about %q went with reasoning %q, want its own %q", stream, topic, got, repeatedThought(topic))
				}
			}
		}
	})

	t.Run("messages", func(t *testing.T) {
		srv := New()
		history := func(topic string, turns string) string {
			return fmt.Sprintf(`{"model":"group/never-stuck-2","max_tokens":32000,"thinking":{"type":"enabled","budget_tokens":16000},
				"tools":[{"name":"read_file","input_schema":{"type":"object","properties":{"path":{"type":"string"}}}}],
				"messages":[{"role":"user","content":%q}%s]}`, topic, turns)
		}
		both(t, func(topic string) (int, string) { return messagesClient(t, srv, key, history(topic, "")) })
		both(t, func(topic string) (int, string) {
			return messagesClient(t, srv, key, history(topic, fmt.Sprintf(`,
				{"role":"assistant","content":[{"type":"tool_use","id":%q,"name":"read_file","input":{"path":"main.go"}}]},
				{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"content":"package main"}]}`, repeatedCallID, repeatedCallID)))
		})
		for _, topic := range topics {
			th, _ := sentThinkingOf(t, up.last(topic), repeatedCallID)
			if len(th) != 1 || gjson.Get(th[0], "thinking").String() != repeatedThought(topic) {
				t.Errorf("the conversation about %q went with thinking %v, want its own %q", topic, th, repeatedThought(topic))
			}
		}
	})
}
