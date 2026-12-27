package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

func assertChatFilePDF(t *testing.T, label string, body []byte, wantDataURL string) {
	t.Helper()
	var parsed struct {
		Messages []struct {
			Role    string `json:"role"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
				File *struct {
					FileData string `json:"file_data"`
				} `json:"file"`
			} `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatalf("%s: unmarshal chat body: %v\n%s", label, err, body)
	}
	if len(parsed.Messages) != 1 || len(parsed.Messages[0].Content) != 2 {
		t.Fatalf("%s: unexpected chat messages: %s", label, body)
	}
	filePart := parsed.Messages[0].Content[1]
	if filePart.Type != "file" || filePart.File == nil || filePart.File.FileData != wantDataURL {
		t.Fatalf("%s: expected Chat file part with %q, got %s", label, wantDataURL, body)
	}
	if strings.Contains(string(body), "[attachment application/pdf]") {
		t.Fatalf("%s: should not downgrade inline PDF to attachmentText: %s", label, body)
	}
}

func TestChatPDFToPluginOnlyWhenModelTakesPDF(t *testing.T) {
	fresh(t)

	// Register a Chat-only plugin provider, a remote-magpie provider (with one
	// ChatPDF-advertised model, one non-ChatPDF model whose modalities still
	// list pdf, and one non-PDF model), plus a regular third-party Chat provider.
	plug := provider.PluginForTest("agy-tui-test", "agy-tui")
	plug.Name = "AGY TUI Test"
	plug.Chat = "http://127.0.0.1:1/v1"
	plug.Models = []string{"gemini-4-neon", "claude-opus-5-5"}
	if err := provider.Save(plug); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(plug.ID, plug.Chat, []catalog.Model{
		{ID: "gemini-4-neon", InputModalities: []string{"text", "image", "video", "pdf"}, OutputModalities: []string{"text"}},
		{ID: "claude-opus-5-5", InputModalities: []string{"text", "image"}, OutputModalities: []string{"text"}},
	}); err != nil {
		t.Fatal(err)
	}

	remote := provider.Provider{
		ID:        "remote-magpie-test",
		Name:      "Remote Magpie Test",
		Preset:    provider.RemoteMagpiePreset,
		Chat:      "http://127.0.0.1:3/v1",
		Responses: "http://127.0.0.1:3/v1",
		Anthropic: "http://127.0.0.1:3",
		Key:       "k",
		Models:    []string{"agy-tui/gemini-4-neon", "plain-chat/gemini-4-neon", "agy-tui/claude-opus-5-5"},
	}
	if err := provider.Save(remote); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(remote.ID, remote.Chat, []catalog.Model{
		{ID: "agy-tui/gemini-4-neon", APIs: []string{"chat"}, Prefers: "chat", ChatPDF: true, InputModalities: []string{"text", "image", "video", "pdf"}, OutputModalities: []string{"text"}},
		{ID: "plain-chat/gemini-4-neon", APIs: []string{"chat"}, Prefers: "chat", ChatPDF: false, InputModalities: []string{"text", "image", "pdf"}, OutputModalities: []string{"text"}},
		{ID: "agy-tui/claude-opus-5-5", APIs: []string{"chat"}, Prefers: "chat", ChatPDF: false, InputModalities: []string{"text", "image"}, OutputModalities: []string{"text"}},
	}); err != nil {
		t.Fatal(err)
	}

	plain := provider.Provider{
		ID:     "plain-chat",
		Name:   "Plain Chat",
		Chat:   "http://127.0.0.1:2/v1",
		Key:    "k",
		Models: []string{"gemini-4-neon"},
	}
	if err := provider.Save(plain); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(plain.ID, plain.Chat, []catalog.Model{
		{ID: "gemini-4-neon", InputModalities: []string{"text", "image", "pdf"}, OutputModalities: []string{"text"}},
	}); err != nil {
		t.Fatal(err)
	}

	if !takesPDF(plug.ID, "gemini-4-neon") || takesPDF(plug.ID, "claude-opus-5-5") {
		t.Fatalf("takesPDF mismatch: gemini=%v claude=%v", takesPDF(plug.ID, "gemini-4-neon"), takesPDF(plug.ID, "claude-opus-5-5"))
	}
	if !takesPDF(remote.ID, "agy-tui/gemini-4-neon") || !takesPDF(remote.ID, "plain-chat/gemini-4-neon") || takesPDF(remote.ID, "agy-tui/claude-opus-5-5") {
		t.Fatalf("remote takesPDF mismatch")
	}
	// what this magpie tells the next one (magpie_chat_pdf): its own PDF
	// plugin model and a model the remote magpie says it of, so a third hop
	// keeps the PDF too; never a third-party Chat provider's (#934)
	for _, c := range []struct {
		p     provider.Provider
		model string
		want  bool
	}{
		{plug, "gemini-4-neon", true},
		{plug, "claude-opus-5-5", false},
		{remote, "agy-tui/gemini-4-neon", true},
		{remote, "plain-chat/gemini-4-neon", false},
		{remote, "agy-tui/claude-opus-5-5", false},
		{plain, "gemini-4-neon", false},
	} {
		if got := providerChatPDF(c.p, c.model, takesPDF(c.p.ID, c.model)); got != c.want {
			t.Errorf("%s/%s: told %v, want %v", c.p.ID, c.model, got, c.want)
		}
	}

	const sampleB64 = "JVBERi0xLjQK" // "%PDF-1.4\n"
	cases := []struct {
		name string
		req  func(t *testing.T) *Request
	}{
		{
			name: "anthropic document",
			req: func(t *testing.T) *Request {
				r, err := parseAnthropic([]byte(`{"model":"m","max_tokens":64,"messages":[{"role":"user","content":[{"type":"text","text":"Read it."},{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"` + sampleB64 + `"}}]}]}`))
				if err != nil {
					t.Fatal(err)
				}
				return r
			},
		},
		{
			name: "gemini inline_data",
			req: func(t *testing.T) *Request {
				r, err := parseGemini([]byte(`{"contents":[{"role":"user","parts":[{"text":"Read it."},{"inline_data":{"mime_type":"application/pdf","data":"` + sampleB64 + `"}}]}]}`))
				if err != nil {
					t.Fatal(err)
				}
				return r
			},
		},
		{
			name: "responses input_file",
			req: func(t *testing.T) *Request {
				r, err := parseResponses([]byte(`{"model":"m","input":[{"role":"user","content":[{"type":"input_text","text":"Read it."},{"type":"input_file","filename":"doc.pdf","file_data":"data:application/pdf;base64,` + sampleB64 + `"}]}]}`))
				if err != nil {
					t.Fatal(err)
				}
				return r
			},
		},
		{
			name: "chat file",
			req: func(t *testing.T) *Request {
				r, err := parseChat([]byte(`{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"Read it."},{"type":"file","file":{"filename":"doc.pdf","file_data":"data:application/pdf;base64,` + sampleB64 + `"}}]}]}`))
				if err != nil {
					t.Fatal(err)
				}
				return r
			},
		},
	}

	wantDataURL := "data:application/pdf;base64," + sampleB64
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.req(t)

			// 1. PDF-capable Chat plugin and ChatPDF-advertised remote-magpie model receive a Chat file part.
			for _, dst := range []struct {
				label string
				p     provider.Provider
				model string
			}{
				{"plugin", plug, "gemini-4-neon"},
				{"remote-magpie", remote, "agy-tui/gemini-4-neon"},
			} {
				out, err := buildFor(dst.p, provider.Chat, r, dst.model)
				if err != nil {
					t.Fatalf("buildFor(%s, %s): %v", dst.label, dst.model, err)
				}
				assertChatFilePDF(t, dst.label, out, wantDataURL)
			}

			// 2. Non-PDF models, non-ChatPDF remote models, and regular third-party Chat upstreams stay on attachmentText (#934).
			for _, dst := range []struct {
				label string
				p     provider.Provider
				model string
			}{
				{"plugin non-pdf", plug, "claude-opus-5-5"},
				{"remote non-pdf", remote, "agy-tui/claude-opus-5-5"},
				{"remote third-party chat", remote, "plain-chat/gemini-4-neon"},
				{"plain third-party chat", plain, "gemini-4-neon"},
			} {
				out, err := buildFor(dst.p, provider.Chat, r, dst.model)
				if err != nil {
					t.Fatalf("buildFor(%s, %s): %v", dst.label, dst.model, err)
				}
				if strings.Contains(string(out), sampleB64) || !strings.Contains(string(out), "[attachment application/pdf]") {
					t.Fatalf("%s should get attachmentText, got: %s", dst.label, out)
				}
			}
		})
	}

	// 3. URL-only PDFs (no inline base64 data) stay on attachmentText even on PDF-capable plugins and remote-magpies.
	t.Run("url-only pdf stays attachmentText", func(t *testing.T) {
		r, err := parseGemini([]byte(`{"contents":[{"role":"user","parts":[{"text":"Read it."},{"file_data":{"mime_type":"application/pdf","file_uri":"gs://b/doc.pdf"}}]}]}`))
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name  string
			p     provider.Provider
			model string
		}{
			{"plugin", plug, "gemini-4-neon"},
			{"remote-magpie", remote, "agy-tui/gemini-4-neon"},
		} {
			out, err := buildFor(tc.p, provider.Chat, r, tc.model)
			if err != nil {
				t.Fatalf("buildFor(%s): %v", tc.name, err)
			}
			if strings.Contains(string(out), `"type":"file"`) || !strings.Contains(string(out), "[attachment application/pdf: gs://b/doc.pdf]") {
				t.Fatalf("%s url-only PDF should stay attachmentText, got: %s", tc.name, out)
			}
		}
	})

	// 4. Non-user (assistant) inline PDFs are never emitted as Chat file parts.
	t.Run("assistant inline pdf stays attachmentText", func(t *testing.T) {
		r := &Request{
			Messages: []Message{
				{Role: "user", Parts: []Part{{Kind: Text, Text: "hi"}}},
				{Role: "assistant", Parts: []Part{{Kind: Text, Text: "here"}, {Kind: File, MediaType: "application/pdf", Data: sampleB64}}},
				{Role: "user", Parts: []Part{{Kind: Text, Text: "thanks"}}},
			},
		}
		for _, tc := range []struct {
			name  string
			p     provider.Provider
			model string
		}{
			{"plugin", plug, "gemini-4-neon"},
			{"remote-magpie", remote, "agy-tui/gemini-4-neon"},
		} {
			out, err := buildFor(tc.p, provider.Chat, r, tc.model)
			if err != nil {
				t.Fatalf("buildFor(%s): %v", tc.name, err)
			}
			if strings.Contains(string(out), `"type":"file"`) || strings.Contains(string(out), sampleB64) {
				t.Fatalf("%s assistant PDF should not be sent as Chat file part, got: %s", tc.name, out)
			}
		}
	})
}

// End-to-end two-hop check across a remote-magpie upstream:
//  1. PDF-capable Chat-only plugin model receives a Chat file part at both hops.
//  2. Non-PDF plugin model downgrades to "[attachment application/pdf]".
//  3. Regular third-party Chat upstream (even with pdf in InputModalities) does
//     not advertise magpie_chat_pdf and stays on attachmentText (#934).
//  4. Mixed routing group (containing both a PDF plugin and a third-party Chat
//     upstream) still downgrades to attachmentText when routed to the third-party
//     Chat member, preventing raw relay of a translated Chat file part (#934).
func TestRemoteMagpieForwardsInlinePDFAsChatFile(t *testing.T) {
	const sampleB64 = "JVBERi0xLjQK" // "%PDF-1.4\n"
	wantDataURL := "data:application/pdf;base64," + sampleB64

	var mu sync.Mutex
	var pluginBodies, plainBodies, hopBodies [][]byte
	writeChatOK := func(w http.ResponseWriter, body []byte) {
		var req struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(body, &req)
		if req.Model == "" {
			req.Model = "m"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"id":"chatcmpl-1","object":"chat.completion.chunk","model":"`+req.Model+`","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"}}]}`,
			`data: {"id":"chatcmpl-1","object":"chat.completion.chunk","model":"`+req.Model+`","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":2}}`,
			`data: [DONE]`))
	}

	pluginHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		pluginBodies = append(pluginBodies, b)
		mu.Unlock()
		writeChatOK(w, b)
	})

	pluginDir := t.TempDir()
	pluginFile := filepath.Join(pluginDir, "index.mjs")
	pluginSrc := `const ID = process.env.FAKE_ID || "agy-tui-test";
export const TestPDFPlugin = async () => ({
  config: async (cfg) => {
    cfg.provider = cfg.provider ?? {};
    cfg.provider[ID] = {
      name: "AGY TUI Test",
      npm: "@ai-sdk/openai-compatible",
      api: "https://fake.invalid/v1",
      models: {
        "gemini-4-neon": {
          name: "Gemini 4 Neon",
          limit: { context: 1048576, output: 65536 },
          modalities: { input: ["text", "image", "video", "pdf"], output: ["text"] },
          capabilities: { attachment: true, input: { text: true, image: true, video: true, pdf: true }, output: { text: true } },
        },
        "claude-opus-5-5": {
          name: "Claude Opus",
          limit: { context: 200000, output: 16384 },
          modalities: { input: ["text", "image"], output: ["text"] },
          capabilities: { attachment: true, input: { text: true, image: true, pdf: false }, output: { text: true } },
        },
      },
    };
  },
  auth: {
    provider: ID,
    methods: [{ type: "api", label: "API key" }],
    loader: async () => ({
      apiKey: "k1",
      fetch: async (input, init) => {
        const u = new URL(typeof input === "string" ? input : input.url);
        const root = String(process.env.FAKE_BASE).replace(/\/v1$/, "");
        const headers = new Headers(init?.headers);
        if (process.env.FAKE_RUN) headers.set("X-Fake-Run", process.env.FAKE_RUN);
        return fetch(root + u.pathname + u.search, { ...init, headers });
      },
    }),
  },
});
`
	if err := os.WriteFile(pluginFile, []byte(pluginSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	pid := besideFakeAt(t, "agy-tui-test", pluginFile, pluginHandler)

	plainUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		plainBodies = append(plainBodies, b)
		mu.Unlock()
		writeChatOK(w, b)
	}))
	t.Cleanup(plainUp.Close)

	plain := provider.Provider{
		ID:     "plain-chat",
		Name:   "Plain Chat",
		Chat:   plainUp.URL + "/v1",
		Key:    "k",
		Models: []string{"gemini-4-neon"},
	}
	if err := provider.Save(plain); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(plain.ID, plain.Chat, []catalog.Model{
		{ID: "gemini-4-neon", InputModalities: []string{"text", "image", "pdf"}, OutputModalities: []string{"text"}},
	}); err != nil {
		t.Fatal(err)
	}

	// Mixed routing group on the remote magpie: plain-chat comes first in order
	// while the group also contains the PDF-capable plugin.
	if err := provider.SaveGroup(provider.Group{
		ID:      "mixed-pdf",
		Name:    "Mixed PDF",
		Routing: provider.Ordered,
		Members: []string{"plain-chat/gemini-4-neon", pid + "/gemini-4-neon"},
	}); err != nil {
		t.Fatal(err)
	}
	// Mixed plugin group on the remote magpie: non-PDF plugin model comes first
	// while the group also contains the PDF-capable plugin model.
	if err := provider.SaveGroup(provider.Group{
		ID:      "mixed-plugin-pdf",
		Name:    "Mixed Plugin PDF",
		Routing: provider.Ordered,
		Members: []string{pid + "/claude-opus-5-5", pid + "/gemini-4-neon"},
	}); err != nil {
		t.Fatal(err)
	}

	s := New()
	t.Cleanup(s.client.CloseIdleConnections)
	h := s.Handler()
	remoteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions" {
			b, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(strings.NewReader(string(b)))
			mu.Lock()
			hopBodies = append(hopBodies, b)
			mu.Unlock()
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(remoteSrv.Close)

	id, err := provider.Add(provider.Provider{
		ID:     "office",
		Name:   "Office",
		Preset: provider.RemoteMagpiePreset,
		Chat:   strings.TrimPrefix(remoteSrv.URL, "http://"),
	})
	if err != nil {
		t.Fatal(err)
	}
	office, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := office.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}

	if !office.RemoteChatPDF(pid + "/gemini-4-neon") {
		t.Fatalf("expected RemoteChatPDF=true for remote PDF plugin model")
	}
	if office.RemoteChatPDF(pid + "/claude-opus-5-5") {
		t.Fatalf("expected RemoteChatPDF=false for remote non-PDF plugin model")
	}
	if office.RemoteChatPDF("plain-chat/gemini-4-neon") {
		t.Fatalf("expected RemoteChatPDF=false for remote third-party Chat model")
	}
	if !office.RemoteChatPDF("group/mixed-pdf") {
		t.Fatalf("expected RemoteChatPDF=true for remote group with a PDF plugin member")
	}

	geminiBody := `{"contents":[{"role":"user","parts":[{"text":"Read it."},{"inlineData":{"mimeType":"application/pdf","data":"` + sampleB64 + `"}}]}]}`
	sendGemini := func(model string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1beta/models/"+model+":streamGenerateContent?alt=sse", strings.NewReader(geminiBody))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("gemini->%s status=%d body=%s", model, rec.Code, rec.Body.String())
		}
	}

	// 1. PDF-capable plugin behind remote-magpie keeps the inline PDF as a Chat file part end-to-end.
	sendGemini(id + "/" + pid + "/gemini-4-neon")
	mu.Lock()
	if len(hopBodies) != 1 || len(pluginBodies) != 1 {
		mu.Unlock()
		t.Fatalf("case 1: expected 1 hop and 1 plugin body, got hops=%d plugins=%d", len(hopBodies), len(pluginBodies))
	}
	hop1, plug1 := hopBodies[0], pluginBodies[0]
	mu.Unlock()
	assertChatFilePDF(t, "case 1 inter-magpie hop", hop1, wantDataURL)
	assertChatFilePDF(t, "case 1 plugin backend", plug1, wantDataURL)

	// 2. Non-PDF plugin model behind remote-magpie stays on attachmentText.
	sendGemini(id + "/" + pid + "/claude-opus-5-5")
	mu.Lock()
	if len(hopBodies) != 2 || len(pluginBodies) != 2 {
		mu.Unlock()
		t.Fatalf("case 2: expected 2 hops and 2 plugin bodies, got hops=%d plugins=%d", len(hopBodies), len(pluginBodies))
	}
	hop2, plug2 := hopBodies[1], pluginBodies[1]
	mu.Unlock()
	for name, b := range map[string][]byte{"case 2 hop": hop2, "case 2 plugin": plug2} {
		if strings.Contains(string(b), sampleB64) || !strings.Contains(string(b), "[attachment application/pdf]") {
			t.Fatalf("%s should downgrade inline PDF to attachmentText, got: %s", name, b)
		}
	}

	// 3. Regular third-party Chat upstream behind remote-magpie (even with pdf modality) stays on attachmentText (#934).
	sendGemini(id + "/plain-chat/gemini-4-neon")
	mu.Lock()
	if len(hopBodies) != 3 || len(plainBodies) != 1 {
		mu.Unlock()
		t.Fatalf("case 3: expected 3 hops and 1 plain body, got hops=%d plain=%d", len(hopBodies), len(plainBodies))
	}
	hop3, plain1 := hopBodies[2], plainBodies[0]
	mu.Unlock()
	for name, b := range map[string][]byte{"case 3 hop": hop3, "case 3 plain-chat": plain1} {
		if strings.Contains(string(b), `"type":"file"`) || strings.Contains(string(b), sampleB64) || !strings.Contains(string(b), "[attachment application/pdf]") {
			t.Fatalf("%s must not send Chat file part to third-party Chat upstream (#934), got: %s", name, b)
		}
	}

	// 4. Mixed routing group routed to the third-party Chat member downgrades on the remote hop before hitting plain-chat (#934).
	sendGemini(id + "/group/mixed-pdf")
	mu.Lock()
	if len(hopBodies) != 4 || len(plainBodies) != 2 {
		mu.Unlock()
		t.Fatalf("case 4: expected 4 hops and 2 plain bodies, got hops=%d plain=%d", len(hopBodies), len(plainBodies))
	}
	hop4, plain2 := hopBodies[3], plainBodies[1]
	mu.Unlock()
	assertChatFilePDF(t, "case 4 inter-magpie hop", hop4, wantDataURL)
	if strings.Contains(string(plain2), `"type":"file"`) || strings.Contains(string(plain2), sampleB64) || !strings.Contains(string(plain2), "[attachment application/pdf]") {
		t.Fatalf("case 4 mixed-group plain-chat member must receive attachmentText (#934), got: %s", plain2)
	}

	// 5. Mixed plugin group routed to a non-PDF plugin model downgrades on the remote hop before hitting the plugin.
	sendGemini(id + "/group/mixed-plugin-pdf")
	mu.Lock()
	if len(hopBodies) != 5 || len(pluginBodies) != 3 {
		mu.Unlock()
		t.Fatalf("case 5: expected 5 hops and 3 plugin bodies, got hops=%d plugins=%d", len(hopBodies), len(pluginBodies))
	}
	hop5, plug3 := hopBodies[4], pluginBodies[2]
	mu.Unlock()
	assertChatFilePDF(t, "case 5 inter-magpie hop", hop5, wantDataURL)
	if strings.Contains(string(plug3), `"type":"file"`) || strings.Contains(string(plug3), sampleB64) || !strings.Contains(string(plug3), "[attachment application/pdf]") {
		t.Fatalf("case 5 mixed-plugin-group non-PDF member must receive attachmentText, got: %s", plug3)
	}

	// 6. Direct Chat client sending a Chat file part to plain-chat stays relayed raw (guard applies only to cross-protocol remote-magpie translations).
	chatBody := `{"model":"plain-chat/gemini-4-neon","stream":true,"messages":[{"role":"user","content":[{"type":"text","text":"Read it."},{"type":"file","file":{"file_data":"` + wantDataURL + `"}}]}]}`
	recDirect := httptest.NewRecorder()
	reqDirect := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(chatBody))
	reqDirect.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(recDirect, reqDirect)
	if recDirect.Code != http.StatusOK {
		t.Fatalf("direct chat->plain-chat status=%d body=%s", recDirect.Code, recDirect.Body.String())
	}
	mu.Lock()
	if len(plainBodies) != 3 {
		mu.Unlock()
		t.Fatalf("case 6: expected 3 plain bodies, got %d", len(plainBodies))
	}
	plainDirect := plainBodies[2]
	mu.Unlock()
	assertChatFilePDF(t, "case 6 direct chat passthrough", plainDirect, wantDataURL)
}
