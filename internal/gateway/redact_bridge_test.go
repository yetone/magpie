package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// A relay that serves Gemini through Anthropic's API (anthropic-genai-
// bridge) signs a model turn whole: its thought signature holds where each
// of the turn's text parts starts and ends, and a turn sent back with a
// text of another length is turned away on every try, with these bodies
// (#9566, xiaoqun666; _iryssss on X).
const (
	bridgeBoundaries = `{"error":{"type":"bad_response_status_code","message":"Error handling request Signed GenAI history no longer matches its text Part boundaries"}}`
	bridgeLayout     = `{"error":{"type":"bad_response_status_code","message":"Error handling request Signed GenAI history contains content outside its Part layout"}}`
)

// bridgeSign is the fake bridge's signature of a turn: its thinking, and
// the length of each of its text parts.
func bridgeSign(thinking string, texts []int) string {
	l := make([]string, len(texts))
	for i, n := range texts {
		l[i] = strconv.Itoa(n)
	}
	return sign(thinking) + "." + strings.Join(l, ",")
}

// fakeBridge answers as the bridge does: each signed assistant turn's text
// parts, and its tool calls' input, are checked against the layout its
// signature holds, and a turn whose text grew past it is "outside its
// Part layout", one whose text moved within it "no longer matches its
// text Part boundaries". It answers with a thinking block, signed, and a
// text of the model's own, which names what it was sent (placeholders and
// all) after own, words of its own the rules mask; with tool, a
// tool_use(Write) of that text in its input in place of the text.
func fakeBridge(own string, tool bool, sent *[]string) *httptest.Server {
	placeholder := regexp.MustCompile(`\{\{[A-Z_]+_[a-z2-7]{8}\}\}`)
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*sent = append(*sent, string(b))
		var req struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if json.Unmarshal(b, &req) != nil {
			w.WriteHeader(400)
			io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"invalid JSON"}}`)
			return
		}
		for _, m := range req.Messages {
			var blocks []map[string]any
			if m.Role != "assistant" || json.Unmarshal(m.Content, &blocks) != nil {
				continue
			}
			var sig, thinking string
			var texts []int
			for _, bl := range blocks {
				switch bl["type"] {
				case "thinking":
					sig, _ = bl["signature"].(string)
					thinking, _ = bl["thinking"].(string)
				case "text":
					s, _ := bl["text"].(string)
					texts = append(texts, len(s))
				case "tool_use":
					in, _ := json.Marshal(bl["input"])
					texts = append(texts, len(in))
				}
			}
			if sig == "" {
				continue
			}
			hm, layout, _ := strings.Cut(sig, ".")
			if hm != sign(thinking) {
				w.WriteHeader(400)
				io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"Invalid `+"`signature`"+` in `+"`thinking`"+` block"}}`)
				return
			}
			var want []int
			total, wantTotal := 0, 0
			for f := range strings.SplitSeq(layout, ",") {
				n, _ := strconv.Atoi(f)
				want = append(want, n)
				wantTotal += n
			}
			for _, n := range texts {
				total += n
			}
			switch {
			case total > wantTotal:
				w.WriteHeader(500)
				io.WriteString(w, bridgeLayout)
				return
			case !slices.Equal(texts, want):
				w.WriteHeader(500)
				io.WriteString(w, bridgeBoundaries)
				return
			}
		}
		ps := placeholder.FindAllString(string(b), -1)
		thinking := "The user named " + strings.Join(ps, " and ") + "."
		text := own + " Sent: " + strings.Join(ps, ", ") + "."
		block, stop := map[string]any{"type": "text", "text": text}, "end_turn"
		n := len(text)
		if tool {
			input := map[string]any{"file_path": "/srv/app/NOTES.md", "content": text}
			in, _ := json.Marshal(input)
			block, stop, n = map[string]any{"type": "tool_use", "id": "toolu_" + strconv.Itoa(len(*sent)), "name": "Write", "input": input}, "tool_use", len(in)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_1", "type": "message", "role": "assistant", "model": "gemini-3-pro",
			"content": []any{
				map[string]any{"type": "thinking", "thinking": thinking, "signature": bridgeSign(thinking, []int{n})},
				block,
			},
			"stop_reason": stop, "usage": map[string]any{"input_tokens": 10, "output_tokens": 5},
		})
	}))
}

// The text beside a signed thinking block goes back as the bridge signed
// it, with masking on: what the bridge wrote of its own as it wrote it, the
// values it was sent as their placeholders. Every later turn is answered,
// and no value the user wrote reaches the vendor. Masked in that text, an
// address of its own (9 characters, an 18-character placeholder) grew the
// text past its layout, and a key of its own (32 characters, a
// 19-character placeholder) moved its boundaries.
func TestSignedTurnTextGoesBackAsTheBridgeSignedIt(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	const email = "xiaoqun.dev@gmail.com"
	const secret = "Bk7deviceKey22chars9x"
	for _, c := range []struct {
		name, own string
		tool      bool
	}{
		{"grown", "Write to jo@ab.io for the order.", false},
		{"moved", "Set BARK_KEY=q8Zr4TnW2vLx9KcM3pYh7JdF6sGb5aQe in the app.", false},
		// _iryssss on X (v0.1.6858): the values were in the signed
		// turn's tool_use(Write) input
		{"tool input", "DATABASE_URL=postgres://app:Zq7vR2mXw9Lk@db.internal:5432/prod, alerts to jo@ab.io.", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var sent []string
			up := fakeBridge(c.own, c.tool, &sent)
			defer up.Close()
			if err := provider.Save(provider.Provider{ID: "bridge", Name: "Bridge", Key: "k", Models: []string{"gemini-3-pro"}, Anthropic: up.URL}); err != nil {
				t.Fatal(err)
			}
			if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true}); err != nil {
				t.Fatal(err)
			}
			user := `{"role":"user","content":"BARK_KEY=` + secret + ` and mail me at ` + email + `"}`
			msgs := []string{user}
			for turn := 1; turn <= 3; turn++ {
				code, body := post(t, "/v1/messages", `{"model":"bridge/gemini-3-pro","max_tokens":100,"thinking":{"type":"enabled","budget_tokens":64},"messages":[`+strings.Join(msgs, ",")+`]}`)
				if code != 200 {
					t.Fatalf("turn %d: %d %s\nsent: %s", turn, code, body, sent[len(sent)-1])
				}
				if last := sent[len(sent)-1]; strings.Contains(last, email) || strings.Contains(last, secret) {
					t.Fatalf("turn %d: a value went to the vendor: %s", turn, last)
				}
				var reply struct {
					Content []map[string]any `json:"content"`
				}
				json.Unmarshal([]byte(body), &reply)
				if len(reply.Content) != 2 {
					t.Fatalf("turn %d: %s", turn, body)
				}
				text, _ := reply.Content[1]["text"].(string)
				var toolUse string
				if c.tool {
					in, _ := reply.Content[1]["input"].(map[string]any)
					text, _ = in["content"].(string)
					id, _ := reply.Content[1]["id"].(string)
					toolUse = `,{"role":"user","content":[{"type":"tool_result","tool_use_id":"` + id + `","content":"File created successfully"}]}`
				}
				if turn == 1 && (!strings.Contains(text, email) || !strings.Contains(text, secret) || !strings.HasPrefix(text, c.own)) {
					t.Fatalf("the agent should read its values back in the text: %q", text)
				}
				asst, _ := json.Marshal(map[string]any{"role": "assistant", "content": reply.Content})
				if toolUse != "" {
					msgs = append(msgs, string(asst)+toolUse)
				} else {
					msgs = append(msgs, string(asst), `{"role":"user","content":"go on"}`)
				}
			}
		})
	}
}

// The bridge's 500 for a turn it signed is the request's history, not the
// account's or a moment's: read as no credit, quota or rate limit, asked
// once (not again in place, as a passing 500 is), and no account rests
// for it, so the agent's next request, or another session's, is served.
func TestBridgeSignedHistoryRestsNobody(t *testing.T) {
	for _, b := range []string{bridgeBoundaries, bridgeLayout} {
		if f := failure(500, []byte(b)); f != failOther {
			t.Errorf("%s read as %q", b, f)
		}
		if busy(500, []byte(b)) {
			t.Errorf("busy(500, %s)", b)
		}
		if _, ok := passing(500, http.Header{}, []byte(b), 0); ok {
			t.Errorf("passing(500, %s)", b)
		}
	}
	fresh(t)
	was := retryPause
	retryPause = time.Millisecond
	t.Cleanup(func() { retryPause = was })
	up := &scripted{replies: []reply{
		{500, "application/json", bridgeBoundaries},
		{200, "text/event-stream", anthropicAnswer},
	}}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "bridge", Name: "Bridge", Key: "k", Models: []string{"gemini-3-pro"}, Anthropic: srv.URL}); err != nil {
		t.Fatal(err)
	}
	s := New()
	c := candidate{p: provider.Provider{ID: "bridge", Name: "Bridge"}, model: "gemini-3-pro"}
	for _, b := range []string{bridgeBoundaries, bridgeLayout} {
		if r := s.restAfterMarked(c, 500, http.Header{}, []byte(b), false); r.By != "off" || r.Until.After(time.Now()) {
			t.Errorf("restAfterMarked(500, %s) = %+v", b, r)
		}
	}
	code, body := sendTo(s, "/v1/messages", `{"model":"bridge/gemini-3-pro","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 500 || !strings.Contains(body, "Signed GenAI history") {
		t.Fatalf("status %d: %s", code, body)
	}
	if up.n != 1 {
		t.Fatalf("upstream asked %d times, want 1", up.n)
	}
	r := lastRoute(s)
	if len(r.Tries) != 1 || r.Tries[0].Fail != failOther || r.Tries[0].Rest != nil {
		t.Fatalf("tries: %+v", r.Tries)
	}
	if _, rested := restOf("bridge"); rested {
		t.Fatal("the account rested for the bridge's signed-history refusal")
	}
	if code, body := sendTo(s, "/v1/messages", `{"model":"bridge/gemini-3-pro","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`); code != 200 {
		t.Fatalf("the next request: %d %s", code, body)
	}
}
