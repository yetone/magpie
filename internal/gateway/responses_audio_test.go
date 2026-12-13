package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// astraMP3 is a recording's base64, as the reporter's client sent one.
const astraMP3 = "SUQzBAAAAAAAI1RTU0UAAAAPAAADTGF2ZjYxLjEuMTAwAAAAAAAAAAAAAAD/"

// keyAstra is an API-key provider (no Codex account) that speaks both
// Responses and Chat Completions and lists gpt-6.3-astra as taking audio
// and gpt-5.5 as taking none. It keeps each body it was sent and answers
// "OK".
func keyAstra(t *testing.T, p provider.Provider) func() []string {
	t.Helper()
	fresh(t)
	var mu sync.Mutex
	var sent []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent = append(sent, r.URL.Path+" "+string(b))
		mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/responses"):
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(
				`data: {"type":"response.created","response":{"id":"resp_1","model":"m","status":"in_progress"}}`,
				`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"OK","annotations":[]}]}}`,
				`data: {"type":"response.completed","response":{"id":"resp_1","object":"response","status":"completed","model":"m","output":[],"usage":{"input_tokens":5,"output_tokens":1,"total_tokens":6}}}`))
		case strings.HasSuffix(r.URL.Path, "/chat/completions") && strings.Contains(string(b), `"stream":true`):
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(
				`data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"OK"},"finish_reason":null}]}`,
				`data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6}}`,
				`data: [DONE]`))
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"c1","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(up.Close)
	if p.Responses != "" {
		p.Responses = up.URL + "/v1"
	}
	if p.Chat != "" {
		p.Chat = up.URL + "/v1"
	}
	p.Key, p.Models = "k", []string{"gpt-6.3-astra", "gpt-5.5"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, up.URL+"/v1", []catalog.Model{
		{ID: "gpt-6.3-astra", InputModalities: []string{"text", "image", "audio"}, OutputModalities: []string{"text"}},
		{ID: "gpt-5.5", InputModalities: []string{"text", "image"}, OutputModalities: []string{"text"}},
	}); err != nil {
		t.Fatal(err)
	}
	if !takesAudio(p.ID, "gpt-6.3-astra") || takesAudio(p.ID, "gpt-5.5") {
		t.Fatalf("the list's input_modalities aren't read: astra %v, gpt-5.5 %v", takesAudio(p.ID, "gpt-6.3-astra"), takesAudio(p.ID, "gpt-5.5"))
	}
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := sent
		sent = nil
		return out
	}
}

// 慕慕珍珍 on Discord: gpt-6.3-astra on an API-key Responses provider
// heard the recording when it was relayed as sent (47,263 bytes), and
// answered NO_AUDIO once the request also declared web_search (922
// bytes): magpie answers the search itself, so it rebuilds the request,
// and the rebuild sent the recording only to a Codex account, telling
// every other provider "[attachment audio/mpeg]". A model whose list says
// it takes audio is sent the recording in OpenAI's Responses shape, on
// every route; one that takes none is still told of it in words.
func TestResponsesAudioSurvivesARebuild(t *testing.T) {
	taken := keyAstra(t, provider.Provider{ID: "relay", Name: "Relay", Responses: "set"})
	want := `"audio_url":"data:audio/mpeg;base64,` + astraMP3 + `"`
	for _, c := range []struct {
		name, model, tools string
		hears              bool
	}{
		{"relayed as sent", "gpt-6.3-astra", ``, true},
		{"web_search taken over", "gpt-6.3-astra", `,"tools":[{"type":"web_search"}]`, true},
		{"a model that takes none", "gpt-5.5", `,"tools":[{"type":"web_search"}]`, false},
	} {
		for _, stream := range []string{"false", "true"} {
			code, out := post(t, "/v1/responses", `{"model":"relay/`+c.model+`","stream":`+stream+`,"input":[{"role":"user","content":[{"type":"input_text","text":"Transcribe this, or say NO_AUDIO."},{"type":"input_audio","audio_url":"data:audio/mpeg;base64,`+astraMP3+`"}]}]`+c.tools+`}`)
			got := taken()
			if code != 200 || len(got) != 1 {
				t.Fatalf("%s (stream %s): %d %s; upstream %v", c.name, stream, code, out, got)
			}
			if c.hears && (!strings.Contains(got[0], want) || strings.Contains(got[0], "[attachment audio")) {
				t.Errorf("%s (stream %s): the recording didn't reach the model as itself, sent %s", c.name, stream, got[0])
			}
			if !c.hears && (strings.Contains(got[0], astraMP3) || !strings.Contains(got[0], "[attachment audio/mpeg]")) {
				t.Errorf("%s (stream %s): a model that takes no audio wasn't told of it in words, sent %s", c.name, stream, got[0])
			}
		}
	}
}

// A Responses request translated for a provider that speaks only Chat
// Completions sends the recording as Chat's input_audio, to a model that
// takes audio; before, every Chat upstream was told of it in words.
func TestResponsesAudioReachesAChatUpstream(t *testing.T) {
	taken := keyAstra(t, provider.Provider{ID: "chatty", Name: "Chatty", Chat: "set"})
	code, out := post(t, "/v1/responses", `{"model":"chatty/gpt-6.3-astra","input":[{"role":"user","content":[{"type":"input_text","text":"Transcribe this."},{"type":"input_audio","audio_url":"data:audio/mpeg;base64,`+astraMP3+`"}]}],"tools":[{"type":"web_search"}]}`)
	got := taken()
	if code != 200 || len(got) != 1 || !strings.HasPrefix(got[0], "/v1/chat/completions ") {
		t.Fatalf("%d %s; upstream %v", code, out, got)
	}
	if want := `{"input_audio":{"data":"` + astraMP3 + `","format":"mp3"},"type":"input_audio"}`; !strings.Contains(got[0], want) || strings.Contains(got[0], "[attachment audio") {
		t.Errorf("sent %s, want %s", got[0], want)
	}
}

// Each Chat Completions vendor that hears audio is sent it as its own API
// reads it: OpenAI's {data, format} (and Gemini's compatible API, which
// reads the same), Mistral's bare base64 string, and DashScope's data:
// URL in data. A model that takes none, and a sound a tool returned, are
// still told of in words.
func TestChatAudioByVendor(t *testing.T) {
	const wav = "UklGRiQAAABXQVZFZm10IBAAAAABAAEAQB8AAIA+AAACABAAZGF0YQAAAAA="
	for _, c := range []struct {
		name, chat, want string
	}{
		{"openai", "https://api.openai.com/v1", `{"input_audio":{"data":"` + wav + `","format":"wav"},"type":"input_audio"}`},
		{"gemini", "https://generativelanguage.googleapis.com/v1beta/openai", `{"input_audio":{"data":"` + wav + `","format":"wav"},"type":"input_audio"}`},
		{"mistral", "https://api.mistral.ai/v1", `{"input_audio":"` + wav + `","type":"input_audio"}`},
		{"dashscope", "https://dashscope.aliyuncs.com/compatible-mode/v1", `{"input_audio":{"data":"data:;base64,` + wav + `","format":"wav"},"type":"input_audio"}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			p := provider.Provider{ID: "v", Name: "V", Chat: c.chat, Key: "k", Models: []string{"hears", "deaf"}}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			if err := catalog.SaveLive("v", c.chat, []catalog.Model{
				{ID: "hears", InputModalities: []string{"text", "audio"}, OutputModalities: []string{"text"}},
				{ID: "deaf", InputModalities: []string{"text"}, OutputModalities: []string{"text"}},
			}); err != nil {
				t.Fatal(err)
			}
			if found, err := provider.Find("v"); err == nil {
				p = *found
			}
			for _, model := range []string{"hears", "deaf"} {
				r, err := parseChat([]byte(`{"model":"v/` + model + `","messages":[{"role":"user","content":[{"type":"text","text":"what is said here?"},{"type":"input_audio","input_audio":{"data":"` + wav + `","format":"wav"}}]}]}`))
				if err != nil {
					t.Fatal(err)
				}
				b, err := buildFor(p, provider.Chat, r, model)
				if err != nil {
					t.Fatal(err)
				}
				s := string(b)
				if model == "hears" && (!strings.Contains(s, c.want) || strings.Contains(s, "[attachment audio")) {
					t.Errorf("%s: sent %s, want %s", model, s, c.want)
				}
				if model == "deaf" && (strings.Contains(s, wav) || !strings.Contains(s, "[attachment audio/wav]")) {
					t.Errorf("%s: sent %s, want it told of in words", model, s)
				}
			}
			// a recording a tool returned is told of in the result's text
			r, err := parseChat([]byte(toolAudioChat("v/hears", wav)))
			if err != nil {
				t.Fatal(err)
			}
			if b, _ := buildFor(p, provider.Chat, r, "hears"); strings.Contains(string(b), wav) {
				t.Errorf("a tool's recording went as audio: %s", b)
			}
		})
	}
}

// Chat's input_audio with a data: URL in data, as DashScope's docs write
// one ("data:;base64,…", no type), is read as a sound of its format; it
// was dropped.
func TestChatAudioDataURLWithoutType(t *testing.T) {
	p, ok := audioPart("", "data:;base64,SUQzBAAA", "mp3")
	if !ok || p.MediaType != "audio/mp3" || p.Data != "SUQzBAAA" {
		t.Errorf("got %+v %v", p, ok)
	}
}
