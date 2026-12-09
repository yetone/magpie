package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// thinkEye is a vendor's Chat or Messages API with a model that sees and
// thinks: asked within 4096 tokens it spends them all thinking and says
// nothing; refuse, when set, answers 400 to a body without a reasoning
// field. Every body sent is kept.
type thinkEye struct {
	mu     sync.Mutex
	bodies []gjson.Result
	refuse string
}

func (u *thinkEye) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	q := gjson.ParseBytes(b)
	u.mu.Lock()
	u.bodies = append(u.bodies, q)
	u.mu.Unlock()
	if u.refuse != "" && !q.Get("reasoning_effort").Exists() {
		w.WriteHeader(400)
		io.WriteString(w, u.refuse)
		return
	}
	cut, n := q.Get("max_tokens").Int() <= 4096, q.Get("max_tokens").String()
	w.Header().Set("Content-Type", "text/event-stream")
	if strings.HasSuffix(r.URL.Path, "/messages") {
		block, delta, stop := `{"type":"text","text":""}`, `{"type":"text_delta","text":"A red square."}`, "end_turn"
		if cut {
			block, delta, stop = `{"type":"thinking","thinking":"","signature":""}`, `{"type":"thinking_delta","thinking":"Let me look"}`, "max_tokens"
		}
		io.WriteString(w, sse(
			`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","content":[],"usage":{"input_tokens":900,"output_tokens":0}}}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":`+block+`}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":`+delta+`}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
			`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"`+stop+`"},"usage":{"output_tokens":`+n+`}}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`))
		return
	}
	msg, finish := `"content":"A red square."`, "stop"
	if cut {
		msg, finish = `"content":"","reasoning_content":"Let me look"`, "length"
	}
	// a vendor's Chat is asked with stream false (askVisionWith's own)
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"id":"c","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant",`+msg+`},"finish_reason":"`+finish+`"}],"usage":{"prompt_tokens":900,"completion_tokens":`+n+`}}`)
}

func (u *thinkEye) take() []gjson.Result {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := u.bodies
	u.bodies = nil
	return out
}

// thinkEyeVendor saves provider id, served by u on Chat, or on Messages
// when messages, with its model "seer" that sees, at levels low and high.
func thinkEyeVendor(t *testing.T, id string, u *thinkEye, messages bool) {
	t.Helper()
	srv := httptest.NewServer(u)
	t.Cleanup(srv.Close)
	p, base := provider.Provider{ID: id, Name: id, Key: "k", Models: []string{"seer"}}, srv.URL
	if messages {
		p.Anthropic = base
	} else {
		p.Chat, base = base+"/v1", base+"/v1"
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(id, base, []catalog.Model{{ID: "seer", Images: true, ImageInput: imageInputBool(true), Reasoning: true, Efforts: []string{"low", "high"}}}); err != nil {
		t.Fatal(err)
	}
}

// Image recognition's default asks with thinking off (#8878). A model
// that thinks anyway until its reply is cut, or whose vendor refuses off
// (GLM-5.3-Flash's words, #699), is asked again at its least level with
// room, and remembered: the next image goes there at once. On Chat the
// gateway fails the cut (cutVoidFailed); on Messages it comes back as an
// empty reply stopped at its length.
func TestVisionOffThatThinksIsRemembered(t *testing.T) {
	for _, c := range []struct {
		name, refuse string
		messages     bool
	}{
		{name: "chat cut"},
		{name: "messages cut", messages: true},
		{name: "chat refused", refuse: `{"error":{"message":"该模型始终支持思考，不可关闭","type":"invalid_request_error"}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			u := &thinkEye{refuse: c.refuse}
			thinkEyeVendor(t, "te", u, c.messages)
			s := New()
			for i, want := range []int{2, 1} {
				said, err := s.askVision(context.Background(), "te/seer", "data:image/png;base64,aGVsbG8=")
				if err != nil || said != "A red square." {
					t.Fatalf("image %d: %q %v", i, said, err)
				}
				sent := u.take()
				if len(sent) != want {
					t.Fatalf("image %d asked %d times, want %d: %v", i, len(sent), want, sent)
				}
				if last := sent[len(sent)-1]; last.Get("max_tokens").Int() <= 4096 {
					t.Fatalf("image %d last asked %s", i, last.Raw)
				}
			}
			if s.SideOffTaken(s.AskProtocol("te/seer"), "te/seer") {
				t.Fatal("not remembered")
			}
		})
	}
}
