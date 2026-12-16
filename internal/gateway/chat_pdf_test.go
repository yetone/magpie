package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

func TestChatPDFToPluginOnlyWhenModelTakesPDF(t *testing.T) {
	fresh(t)

	// Register a Chat-only plugin provider with one PDF-capable model and one
	// non-PDF model, plus a regular non-plugin Chat provider that also lists pdf.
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

			// 1. PDF-capable Chat plugin receives a standard Chat file part.
			out, err := buildFor(plug, provider.Chat, r, "gemini-4-neon")
			if err != nil {
				t.Fatalf("buildFor(plugin, gemini): %v", err)
			}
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
			if err := json.Unmarshal(out, &parsed); err != nil {
				t.Fatalf("unmarshal built chat body: %v\n%s", err, out)
			}
			if len(parsed.Messages) != 1 || len(parsed.Messages[0].Content) != 2 {
				t.Fatalf("unexpected built chat messages: %s", out)
			}
			filePart := parsed.Messages[0].Content[1]
			if filePart.Type != "file" || filePart.File == nil || filePart.File.FileData != wantDataURL {
				t.Fatalf("expected Chat file part with %q, got %s", wantDataURL, out)
			}
			if strings.Contains(string(out), "[attachment application/pdf]") {
				t.Fatalf("should not downgrade inline PDF to attachmentText: %s", out)
			}

			// 2. Non-PDF model on the same plugin still receives attachmentText.
			outClaude, err := buildFor(plug, provider.Chat, r, "claude-opus-5-5")
			if err != nil {
				t.Fatalf("buildFor(plugin, claude): %v", err)
			}
			if strings.Contains(string(outClaude), sampleB64) || !strings.Contains(string(outClaude), "[attachment application/pdf]") {
				t.Fatalf("non-PDF model should get attachmentText, got: %s", outClaude)
			}

			// 3. Regular non-plugin Chat upstream stays on attachmentText (#934).
			outPlain, err := buildFor(plain, provider.Chat, r, "gemini-4-neon")
			if err != nil {
				t.Fatalf("buildFor(plain, gemini): %v", err)
			}
			if strings.Contains(string(outPlain), sampleB64) || !strings.Contains(string(outPlain), "[attachment application/pdf]") {
				t.Fatalf("non-plugin Chat upstream should keep attachmentText, got: %s", outPlain)
			}
		})
	}

	// 4. URL-only PDFs (no inline base64 data) stay on attachmentText even on PDF-capable plugins.
	t.Run("url-only pdf stays attachmentText", func(t *testing.T) {
		r, err := parseGemini([]byte(`{"contents":[{"role":"user","parts":[{"text":"Read it."},{"file_data":{"mime_type":"application/pdf","file_uri":"gs://b/doc.pdf"}}]}]}`))
		if err != nil {
			t.Fatal(err)
		}
		out, err := buildFor(plug, provider.Chat, r, "gemini-4-neon")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), `"type":"file"`) || !strings.Contains(string(out), "[attachment application/pdf: gs://b/doc.pdf]") {
			t.Fatalf("url-only PDF should stay attachmentText, got: %s", out)
		}
	})

	// 5. Non-user (assistant) inline PDFs are never emitted as Chat file parts.
	t.Run("assistant inline pdf stays attachmentText", func(t *testing.T) {
		r := &Request{
			Messages: []Message{
				{Role: "user", Parts: []Part{{Kind: Text, Text: "hi"}}},
				{Role: "assistant", Parts: []Part{{Kind: Text, Text: "here"}, {Kind: File, MediaType: "application/pdf", Data: sampleB64}}},
				{Role: "user", Parts: []Part{{Kind: Text, Text: "thanks"}}},
			},
		}
		out, err := buildFor(plug, provider.Chat, r, "gemini-4-neon")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), `"type":"file"`) || strings.Contains(string(out), sampleB64) {
			t.Fatalf("assistant PDF should not be sent as Chat file part, got: %s", out)
		}
	})
}
