package gui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// glmLevels are glm-5.4's levels on Zhipu as its list gives them: no none.
var glmLevels = []string{"low", "medium", "high", "max"}

// glmCutChat is #8874's cut reply on Chat Completions: all of max_tokens
// spent thinking, no text, stopped at its length.
func glmCutChat(limit int64) string {
	b, _ := json.Marshal(map[string]any{"id": "c1", "object": "chat.completion", "model": "glm-5.4",
		"choices": []map[string]any{{"index": 0, "message": map[string]any{"role": "assistant", "content": "", "reasoning_content": "Let me look at each note in turn. n1 and n2 both say"}, "finish_reason": "length"}},
		"usage":   map[string]any{"prompt_tokens": 900, "completion_tokens": limit, "total_tokens": 900 + limit, "completion_tokens_details": map[string]any{"reasoning_tokens": limit}}})
	return string(b)
}

// glmCutMessages is #8874's cut reply on Anthropic's Messages API, as the
// reporter replayed one: a single thinking block, stopped at max_tokens,
// no text block.
func glmCutMessages(limit int64) string {
	b, _ := json.Marshal(map[string]any{"id": "msg_1", "type": "message", "role": "assistant", "model": "glm-5.4",
		"content":     []map[string]any{{"type": "thinking", "thinking": "Let me look at each note in turn. n1 and n2 both say", "signature": ""}},
		"stop_reason": "max_tokens", "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": 900, "output_tokens": limit}})
	return string(b)
}

func answerMessages(text string) string {
	b, _ := json.Marshal(map[string]any{"id": "msg_1", "type": "message", "role": "assistant", "model": "glm-5.4",
		"content":     []map[string]any{{"type": "text", "text": text}},
		"stop_reason": "end_turn", "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": 900, "output_tokens": 3}})
	return string(b)
}

// sideOffGateway is a gateway served to this process with provider p, its
// model glm-5.4 at levels.
func sideOffGateway(t *testing.T, p provider.Provider, base string, levels []string) {
	t.Helper()
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	p.Models, p.Key = []string{"glm-5.4"}, "k"
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, base, []catalog.Model{{ID: "glm-5.4", Reasoning: true, Efforts: levels}}); err != nil {
		t.Fatal(err)
	}
	prev := served.Swap(gateway.New())
	t.Cleanup(func() { served.Store(prev) })
}

// glm-5.4 on Chat, a model that thinks at any level it is sent and fills
// any reply limit with it, and doesn't think with no reasoning field
// (ApocalypseYun's probe, #8874): memory's default asks it with thinking
// off, which for a model without none is no field, at the plain 4096,
// and it answers the first time. Before, the default fitted none to its
// lowest level and asked low with 8192, every reply cut.
func TestSideCallDefaultIsOffOnChat(t *testing.T) {
	sandboxHome(t)
	var u ownAskUp
	up := u.server(t, func(path string, body map[string]any) string {
		if _, ok := body["reasoning_effort"]; ok {
			return glmCutChat(int64(body["max_tokens"].(float64)))
		}
		return chatReply(`{"merge":[]}`, "stop")
	})
	sideOffGateway(t, provider.Provider{ID: "zp", Name: "Zhipu", Chat: up.URL + "/v1"}, up.URL+"/v1", glmLevels)
	got, err := completeVia(served.Load(), context.Background(), "zp/glm-5.4", "", "s", "u")
	if err != nil || got != `{"merge":[]}` {
		t.Fatalf("%q %v", got, err)
	}
	_, bodies := u.take()
	if len(bodies) != 1 {
		t.Fatalf("asked %d times: %v", len(bodies), bodies)
	}
	if e, ok := bodies[0]["reasoning_effort"]; ok || bodies[0]["max_tokens"] != float64(4096) {
		t.Fatalf("thinking off was sent as reasoning_effort %v, max_tokens %v", e, bodies[0]["max_tokens"])
	}
}

// The same model on Anthropic's Messages API is sent thinking disabled,
// which glm-5.4 takes (#8874's 64-token probe), at the plain 4096.
func TestSideCallDefaultIsOffOnMessages(t *testing.T) {
	sandboxHome(t)
	var u ownAskUp
	up := u.server(t, func(path string, body map[string]any) string {
		if th, _ := body["thinking"].(map[string]any); th["type"] == "disabled" {
			return answerMessages(`{"merge":[]}`)
		}
		return glmCutMessages(int64(body["max_tokens"].(float64)))
	})
	sideOffGateway(t, provider.Provider{ID: "zpa", Name: "Zhipu", Anthropic: up.URL}, up.URL, glmLevels)
	got, err := completeVia(served.Load(), context.Background(), "zpa/glm-5.4", "", "s", "u")
	if err != nil || got != `{"merge":[]}` {
		t.Fatalf("%q %v", got, err)
	}
	_, bodies := u.take()
	if len(bodies) != 1 || bodies[0]["max_tokens"] != float64(4096) {
		t.Fatalf("asked %v", bodies)
	}
}

// A level picked for memory goes at that level; a reply it leaves cut
// with nothing said is asked once more with thinking off, at 4096 and
// temperature 0. Room above 4096 for the thinking is asked only where the
// budget reaches the model: on Messages (budget_tokens), not on Chat,
// where only the level goes and glm-5.4 filled any room (#8874).
func TestSideCallCutAskedAgainWithThinkingOff(t *testing.T) {
	for _, c := range []struct {
		name      string
		p         provider.Provider
		firstRoom float64
	}{
		{"chat", provider.Provider{ID: "zp", Name: "Zhipu"}, 4096},
		{"messages", provider.Provider{ID: "zpa", Name: "Zhipu"}, 4096 + 24000},
	} {
		t.Run(c.name, func(t *testing.T) {
			sandboxHome(t)
			var u ownAskUp
			up := u.server(t, func(path string, body map[string]any) string {
				limit := int64(body["max_tokens"].(float64))
				if strings.HasSuffix(path, "/chat/completions") {
					if _, ok := body["reasoning_effort"]; ok {
						return glmCutChat(limit)
					}
					return chatReply(`{"merge":[]}`, "stop")
				}
				if th, _ := body["thinking"].(map[string]any); th["type"] == "disabled" {
					return answerMessages(`{"merge":[]}`)
				}
				return glmCutMessages(limit)
			})
			p := c.p
			base := up.URL
			if c.name == "chat" {
				p.Chat, base = up.URL+"/v1", up.URL+"/v1"
			} else {
				p.Anthropic = up.URL
			}
			sideOffGateway(t, p, base, glmLevels)
			got, err := completeVia(served.Load(), context.Background(), p.ID+"/glm-5.4", "high", "s", "u")
			if err != nil || got != `{"merge":[]}` {
				t.Fatalf("%q %v", got, err)
			}
			_, bodies := u.take()
			if len(bodies) != 2 {
				t.Fatalf("asked %d times: %v", len(bodies), bodies)
			}
			first, again := bodies[0], bodies[1]
			if first["max_tokens"] != c.firstRoom {
				t.Errorf("high was asked with max_tokens %v, want %v", first["max_tokens"], c.firstRoom)
			}
			if again["max_tokens"] != float64(4096) || again["temperature"] != float64(0) {
				t.Errorf("asked again with %v", again)
			}
			if c.name == "chat" && first["reasoning_effort"] != "high" {
				t.Errorf("the picked level went as %v", first["reasoning_effort"])
			}
			if _, ok := again["reasoning_effort"]; ok {
				t.Errorf("asked again with reasoning_effort %v", again["reasoning_effort"])
			}
			if th, _ := again["thinking"].(map[string]any); c.name == "messages" && th["type"] != "disabled" {
				t.Errorf("asked again with thinking %v", again["thinking"])
			}
		})
	}
}

// A model that thinks with thinking turned off until its reply is cut
// (one that always thinks, as #6731's deepseek-v4.1-flash) is asked at its
// least level with room for it, and remembered: the next call goes there
// at once, not through a cut first.
func TestSideCallOffThatThinksIsRemembered(t *testing.T) {
	sandboxHome(t)
	var u ownAskUp
	up := u.server(t, func(path string, body map[string]any) string {
		limit := int64(body["max_tokens"].(float64))
		if limit <= 4142 {
			return glmCutChat(limit)
		}
		return chatReply(`{"merge":[]}`, "stop")
	})
	sideOffGateway(t, provider.Provider{ID: "ds", Name: "DS", Chat: up.URL + "/v1"}, up.URL+"/v1", []string{"low", "high"})
	for i, want := range []int{2, 1} {
		got, err := completeVia(served.Load(), context.Background(), "ds/glm-5.4", "", "s", "u")
		if err != nil || got != `{"merge":[]}` {
			t.Fatalf("call %d: %q %v", i, got, err)
		}
		_, bodies := u.take()
		if len(bodies) != want {
			t.Fatalf("call %d asked %d times, want %d: %v", i, len(bodies), want, bodies)
		}
		last := bodies[len(bodies)-1]
		if last["reasoning_effort"] != "low" || last["max_tokens"] != float64(8192) {
			t.Fatalf("call %d last asked %v", i, last)
		}
	}
}

// A Messages vendor that turns thinking disabled away (GLM-5.3-Flash's
// literal words, #699) is asked at the model's least level with room, and remembered.
func TestSideCallOffRefusedIsRemembered(t *testing.T) {
	sandboxHome(t)
	var u ownAskUp
	var mu sync.Mutex
	refused := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		u.mu.Lock()
		u.bodies = append(u.bodies, body)
		u.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		th, _ := body["thinking"].(map[string]any)
		switch {
		case th["type"] == "disabled":
			mu.Lock()
			refused++
			mu.Unlock()
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"该模型始终支持思考，不可关闭"}}`)
		case th["type"] == "enabled":
			io.WriteString(w, answerMessages(`{"merge":[]}`))
		default:
			io.WriteString(w, glmCutMessages(int64(body["max_tokens"].(float64))))
		}
	}))
	t.Cleanup(up.Close)
	sideOffGateway(t, provider.Provider{ID: "z53", Name: "Zhipu", Anthropic: up.URL}, up.URL, []string{"low", "high", "max"})
	for i := range 2 {
		got, err := completeVia(served.Load(), context.Background(), "z53/glm-5.4", "", "s", "u")
		if err != nil || got != `{"merge":[]}` {
			t.Fatalf("call %d: %q %v", i, got, err)
		}
		_, bodies := u.take()
		last := bodies[len(bodies)-1]
		if th, _ := last["thinking"].(map[string]any); th["type"] != "enabled" || last["max_tokens"] != float64(8192) {
			t.Fatalf("call %d last asked %v", i, last)
		}
		if i == 1 && len(bodies) != 1 {
			t.Fatalf("the second call asked %d times: %v", len(bodies), bodies)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if refused != 1 {
		t.Fatalf("thinking off was refused %d times, want once", refused)
	}
}

// A side call's vendor has sideWait to answer; past it the call counts as
// cut. At a picked level it is asked again with thinking off; with
// thinking off already it fails, naming the wait, and off isn't given up
// for a slow vendor.
func TestSideCallWaitIsBounded(t *testing.T) {
	sandboxHome(t)
	old := sideWait
	sideWait = 300 * time.Millisecond
	t.Cleanup(func() { sideWait = old })
	var u ownAskUp
	var mu sync.Mutex
	hang := true
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		u.mu.Lock()
		u.bodies = append(u.bodies, body)
		u.mu.Unlock()
		mu.Lock()
		h := hang
		mu.Unlock()
		if _, thinks := body["reasoning_effort"]; thinks || h {
			// a model thinking on: no answer until magpie stops waiting
			select {
			case <-r.Context().Done():
			case <-time.After(time.Minute):
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, chatReply(`{"merge":[]}`, "stop"))
	}))
	t.Cleanup(up.Close)
	sideOffGateway(t, provider.Provider{ID: "zp", Name: "Zhipu", Chat: up.URL + "/v1"}, up.URL+"/v1", glmLevels)

	// thinking off, and the vendor answers nothing: an error naming the
	// wait, asked once
	_, err := completeVia(served.Load(), context.Background(), "zp/glm-5.4", "", "s", "u")
	if err == nil || !strings.Contains(err.Error(), "no answer in") {
		t.Fatalf("a vendor that never answered gave %v", err)
	}
	if _, bodies := u.take(); len(bodies) != 1 {
		t.Fatalf("asked %d times with thinking off: %v", len(bodies), bodies)
	}
	if !served.Load().SideOffTaken(provider.Chat, "zp/glm-5.4") {
		t.Fatal("a slow vendor's model was remembered as thinking with thinking off")
	}

	// a picked level that runs out of time: asked again with it off
	mu.Lock()
	hang = false
	mu.Unlock()
	got, err := completeVia(served.Load(), context.Background(), "zp/glm-5.4", "high", "s", "u")
	if err != nil || got != `{"merge":[]}` {
		t.Fatalf("%q %v", got, err)
	}
	_, bodies := u.take()
	if len(bodies) != 2 || bodies[0]["reasoning_effort"] != "high" || bodies[1]["temperature"] != float64(0) {
		t.Fatalf("asked %v", bodies)
	}
	if _, ok := bodies[1]["reasoning_effort"]; ok {
		t.Fatalf("asked again with reasoning_effort %v", bodies[1]["reasoning_effort"])
	}
}

// A Chat vendor whose list names none but turns it away: the gateway
// asks it again at the least level, and the next side call goes there at
// once, with room.
func TestSideCallChatNoneRefusedIsRemembered(t *testing.T) {
	sandboxHome(t)
	var u ownAskUp
	var mu sync.Mutex
	refused := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		u.mu.Lock()
		u.bodies = append(u.bodies, body)
		u.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch body["reasoning_effort"] {
		case "none":
			mu.Lock()
			refused++
			mu.Unlock()
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"message":"Invalid reasoning_effort 'none': supported values are 'low', 'medium' and 'high'","type":"invalid_request_error","param":"reasoning_effort"}}`)
		case "low":
			io.WriteString(w, chatReply(`{"merge":[]}`, "stop"))
		default:
			io.WriteString(w, glmCutChat(int64(body["max_tokens"].(float64))))
		}
	}))
	t.Cleanup(up.Close)
	sideOffGateway(t, provider.Provider{ID: "cn", Name: "CN", Chat: up.URL + "/v1"}, up.URL+"/v1", []string{"none", "low", "medium", "high"})
	for i := range 2 {
		got, err := completeVia(served.Load(), context.Background(), "cn/glm-5.4", "", "s", "u")
		if err != nil || got != `{"merge":[]}` {
			t.Fatalf("call %d: %q %v", i, got, err)
		}
		_, bodies := u.take()
		last := bodies[len(bodies)-1]
		// the first is answered by the gateway's own fall back to the
		// least level, at the limit it was sent
		if last["reasoning_effort"] != "low" || i == 1 && (len(bodies) != 1 || last["max_tokens"] != float64(8192)) {
			t.Fatalf("call %d asked %v", i, bodies)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if refused != 1 {
		t.Fatalf("none was refused %d times, want once", refused)
	}
}
