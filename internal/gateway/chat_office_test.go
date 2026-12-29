package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

func TestChatOfficeToPluginOnlyWhenModelTakesOffice(t *testing.T) {
	fresh(t)

	// Plugin with one Office+PDF model, one PDF-only model (simulating older
	// agy-tui or PDF-only plugins), and one image-only model.
	plug := provider.PluginForTest("agy-tui-office-test", "agy-tui")
	plug.Name = "AGY TUI Office Test"
	plug.Chat = "http://127.0.0.1:1/v1"
	plug.Models = []string{"gemini-4-neon", "gemini-pdf-only", "claude-opus-5-5"}
	if err := provider.Save(plug); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(plug.ID, plug.Chat, []catalog.Model{
		{ID: "gemini-4-neon", InputModalities: []string{"text", "image", "video", "pdf", "office"}, OutputModalities: []string{"text"}},
		{ID: "gemini-pdf-only", InputModalities: []string{"text", "image", "video", "pdf"}, OutputModalities: []string{"text"}},
		{ID: "claude-opus-5-5", InputModalities: []string{"text", "image"}, OutputModalities: []string{"text"}},
	}); err != nil {
		t.Fatal(err)
	}

	// Regular non-plugin Chat upstream that even lists "office" stays on attachmentText (#934).
	plain := provider.Provider{
		ID:     "plain-chat-office",
		Name:   "Plain Chat",
		Chat:   "http://127.0.0.1:2/v1",
		Key:    "k",
		Models: []string{"gemini-4-neon"},
	}
	if err := provider.Save(plain); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(plain.ID, plain.Chat, []catalog.Model{
		{ID: "gemini-4-neon", InputModalities: []string{"text", "image", "pdf", "office"}, OutputModalities: []string{"text"}},
	}); err != nil {
		t.Fatal(err)
	}

	if !takesOffice(plug.ID, "gemini-4-neon") || takesOffice(plug.ID, "gemini-pdf-only") || takesOffice(plug.ID, "claude-opus-5-5") {
		t.Fatalf("takesOffice mismatch: neon=%v pdfOnly=%v claude=%v",
			takesOffice(plug.ID, "gemini-4-neon"),
			takesOffice(plug.ID, "gemini-pdf-only"),
			takesOffice(plug.ID, "claude-opus-5-5"))
	}

	const sampleZipB64 = "UEsDBAoAAAAAA" // "PK\x03\x04..."
	const xlsxMIME = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	const docxMIME = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	const pptxMIME = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	const xlsMIME = "application/vnd.ms-excel"
	const odsMIME = "application/vnd.oasis.opendocument.spreadsheet"

	cases := []struct {
		name     string
		wantMIME string
		req      func(t *testing.T) *Request
	}{
		{
			name:     "gemini inline_data xlsx",
			wantMIME: xlsxMIME,
			req: func(t *testing.T) *Request {
				r, err := parseGemini([]byte(`{"contents":[{"role":"user","parts":[{"text":"Analyze."},{"inline_data":{"mime_type":"` + xlsxMIME + `","data":"` + sampleZipB64 + `"}}]}]}`))
				if err != nil {
					t.Fatal(err)
				}
				return r
			},
		},
		{
			name:     "anthropic document docx with uppercase mime and params",
			wantMIME: docxMIME,
			req: func(t *testing.T) *Request {
				r, err := parseAnthropic([]byte(`{"model":"m","max_tokens":64,"messages":[{"role":"user","content":[{"type":"text","text":"Summarize."},{"type":"document","source":{"type":"base64","media_type":"APPLICATION/VND.OPENXMLFORMATS-OFFICEDOCUMENT.WORDPROCESSINGML.DOCUMENT; charset=binary","data":"` + sampleZipB64 + `"}}]}]}`))
				if err != nil {
					t.Fatal(err)
				}
				return r
			},
		},
		{
			name:     "responses input_file pptx",
			wantMIME: pptxMIME,
			req: func(t *testing.T) *Request {
				r, err := parseResponses([]byte(`{"model":"m","input":[{"role":"user","content":[{"type":"input_text","text":"Read deck."},{"type":"input_file","filename":"deck.pptx","file_data":"data:` + pptxMIME + `;base64,` + sampleZipB64 + `"}]}]}`))
				if err != nil {
					t.Fatal(err)
				}
				return r
			},
		},
		{
			name:     "chat file bare base64 with xlsx filename fallback",
			wantMIME: xlsxMIME,
			req: func(t *testing.T) *Request {
				r, err := parseChat([]byte(`{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"Check."},{"type":"file","file":{"filename":"report.xlsx","file_data":"` + sampleZipB64 + `"}}]}]}`))
				if err != nil {
					t.Fatal(err)
				}
				return r
			},
		},
		{
			name:     "gemini inline_data legacy xls",
			wantMIME: xlsMIME,
			req: func(t *testing.T) *Request {
				r, err := parseGemini([]byte(`{"contents":[{"role":"user","parts":[{"text":"Read."},{"inline_data":{"mime_type":"` + xlsMIME + `","data":"` + sampleZipB64 + `"}}]}]}`))
				if err != nil {
					t.Fatal(err)
				}
				return r
			},
		},
		{
			name:     "gemini inline_data ods",
			wantMIME: odsMIME,
			req: func(t *testing.T) *Request {
				r, err := parseGemini([]byte(`{"contents":[{"role":"user","parts":[{"text":"Read."},{"inline_data":{"mime_type":"` + odsMIME + `","data":"` + sampleZipB64 + `"}}]}]}`))
				if err != nil {
					t.Fatal(err)
				}
				return r
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.req(t)
			wantDataURL := "data:" + tc.wantMIME + ";base64," + sampleZipB64

			// 1. Office-capable Chat plugin receives standard Chat file part.
			out, err := buildFor(plug, provider.Chat, r, "gemini-4-neon")
			if err != nil {
				t.Fatalf("buildFor(plugin, gemini-4-neon): %v", err)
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
			if strings.Contains(string(out), "[attachment ") {
				t.Fatalf("should not downgrade inline Office file to attachmentText: %s", out)
			}

			// 2. PDF-only plugin model (no "office" capability) stays on attachmentText.
			outPDFOnly, err := buildFor(plug, provider.Chat, r, "gemini-pdf-only")
			if err != nil {
				t.Fatalf("buildFor(plugin, gemini-pdf-only): %v", err)
			}
			if strings.Contains(string(outPDFOnly), sampleZipB64) || !strings.Contains(string(outPDFOnly), "[attachment ") {
				t.Fatalf("PDF-only model should stay on attachmentText, got: %s", outPDFOnly)
			}

			// 3. Non-office model on the same plugin stays on attachmentText.
			outClaude, err := buildFor(plug, provider.Chat, r, "claude-opus-5-5")
			if err != nil {
				t.Fatalf("buildFor(plugin, claude): %v", err)
			}
			if strings.Contains(string(outClaude), sampleZipB64) || !strings.Contains(string(outClaude), "[attachment ") {
				t.Fatalf("non-office model should get attachmentText, got: %s", outClaude)
			}

			// 4. Regular non-plugin Chat upstream stays on attachmentText (#934).
			outPlain, err := buildFor(plain, provider.Chat, r, "gemini-4-neon")
			if err != nil {
				t.Fatalf("buildFor(plain, gemini): %v", err)
			}
			if strings.Contains(string(outPlain), sampleZipB64) || !strings.Contains(string(outPlain), "[attachment ") {
				t.Fatalf("non-plugin Chat upstream should keep attachmentText, got: %s", outPlain)
			}
		})
	}

	// 5. URL-only Office files stay on attachmentText even on office-capable plugins.
	t.Run("url-only office stays attachmentText", func(t *testing.T) {
		r, err := parseGemini([]byte(`{"contents":[{"role":"user","parts":[{"text":"Read."},{"file_data":{"mime_type":"` + xlsxMIME + `","file_uri":"gs://b/sheet.xlsx"}}]}]}`))
		if err != nil {
			t.Fatal(err)
		}
		out, err := buildFor(plug, provider.Chat, r, "gemini-4-neon")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), `"type":"file"`) || !strings.Contains(string(out), "[attachment "+xlsxMIME+": gs://b/sheet.xlsx]") {
			t.Fatalf("url-only Office file should stay attachmentText, got: %s", out)
		}
	})

	// 6. Assistant inline Office files are never emitted as Chat file parts.
	t.Run("assistant inline office stays attachmentText", func(t *testing.T) {
		r := &Request{
			Messages: []Message{
				{Role: "user", Parts: []Part{{Kind: Text, Text: "hi"}}},
				{Role: "assistant", Parts: []Part{{Kind: Text, Text: "here"}, {Kind: File, MediaType: xlsxMIME, Data: sampleZipB64}}},
				{Role: "user", Parts: []Part{{Kind: Text, Text: "thanks"}}},
			},
		}
		out, err := buildFor(plug, provider.Chat, r, "gemini-4-neon")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), `"type":"file"`) || strings.Contains(string(out), sampleZipB64) {
			t.Fatalf("assistant Office file should not be sent as Chat file part, got: %s", out)
		}
	})

	// 7. Non-office binary MIME types (e.g. application/zip) still stay on attachmentText.
	t.Run("non-office zip stays attachmentText", func(t *testing.T) {
		r, err := parseGemini([]byte(`{"contents":[{"role":"user","parts":[{"text":"Read."},{"inline_data":{"mime_type":"application/zip","data":"` + sampleZipB64 + `"}}]}]}`))
		if err != nil {
			t.Fatal(err)
		}
		out, err := buildFor(plug, provider.Chat, r, "gemini-4-neon")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), `"type":"file"`) || !strings.Contains(string(out), "[attachment application/zip]") {
			t.Fatalf("plain zip should stay attachmentText, got: %s", out)
		}
	})

	// 8. Remote-magpie capability propagation (magpie_chat_office), group
	// aggregation, and chatHasInlineOffice relay downgrade detection.
	t.Run("remote magpie chat_office propagation and relay guard", func(t *testing.T) {
		remote := provider.Provider{
			ID:        "remote-office",
			Name:      "Remote Magpie",
			Preset:    provider.RemoteMagpiePreset,
			Chat:      "http://127.0.0.1:3/v1",
			Responses: "http://127.0.0.1:3/v1",
			Anthropic: "http://127.0.0.1:3",
			Key:       "rk",
			Models:    []string{"agy-tui/gemini-4-neon", "plain-chat/gemini-4-neon", "agy-tui/claude-opus-5-5"},
		}
		if err := provider.Save(remote); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(remote.ID, remote.Chat, []catalog.Model{
			{ID: "agy-tui/gemini-4-neon", APIs: []string{"chat"}, Prefers: "chat", ChatOffice: true, InputModalities: []string{"text", "image", "video", "pdf", "office"}, OutputModalities: []string{"text"}},
			{ID: "plain-chat/gemini-4-neon", APIs: []string{"chat"}, Prefers: "chat", ChatOffice: false, InputModalities: []string{"text", "image", "office"}, OutputModalities: []string{"text"}},
			{ID: "agy-tui/claude-opus-5-5", APIs: []string{"chat"}, Prefers: "chat", ChatOffice: false, InputModalities: []string{"text", "image"}, OutputModalities: []string{"text"}},
		}); err != nil {
			t.Fatal(err)
		}

		if !remote.RemoteChatOffice("agy-tui/gemini-4-neon") || remote.RemoteChatOffice("plain-chat/gemini-4-neon") || remote.RemoteChatOffice("agy-tui/claude-opus-5-5") {
			t.Fatalf("RemoteChatOffice mismatch")
		}
		if !chatOfficeOn(remote, provider.Chat, "agy-tui/gemini-4-neon") || chatOfficeOn(remote, provider.Chat, "plain-chat/gemini-4-neon") {
			t.Fatalf("chatOfficeOn mismatch for remote-magpie")
		}

		r, err := parseGemini([]byte(`{"contents":[{"role":"user","parts":[{"text":"Check."},{"inline_data":{"mime_type":"` + xlsxMIME + `","data":"` + sampleZipB64 + `"}}]}]}`))
		if err != nil {
			t.Fatal(err)
		}
		outRemoteOK, err := buildFor(remote, provider.Chat, r, "agy-tui/gemini-4-neon")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(outRemoteOK), `"type":"file"`) || !strings.Contains(string(outRemoteOK), xlsxMIME) {
			t.Fatalf("remote ChatOffice model should receive Chat file part, got: %s", outRemoteOK)
		}
		outRemoteNo, err := buildFor(remote, provider.Chat, r, "plain-chat/gemini-4-neon")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(outRemoteNo), sampleZipB64) || !strings.Contains(string(outRemoteNo), "[attachment "+xlsxMIME+"]") {
			t.Fatalf("remote non-ChatOffice model should stay on attachmentText, got: %s", outRemoteNo)
		}

		// Group advertisement: true if any member safely accepts Office files.
		groupEntry := provider.Entry{ID: "group/mixed-office", Group: "mixed-office"}
		members := func(id string) []provider.Member {
			return []provider.Member{
				{Provider: plain, Model: "gemini-4-neon"},
				{Provider: plug, Model: "gemini-4-neon"},
			}
		}
		hasOffice := func(id, model string) bool { return takesOffice(id, model) }
		if !entryChatOffice(groupEntry, members, hasOffice) {
			t.Fatalf("expected mixed group with office plugin member to advertise magpie_chat_office")
		}
		plainOnlyGroup := func(id string) []provider.Member {
			return []provider.Member{{Provider: plain, Model: "gemini-4-neon"}}
		}
		if entryChatOffice(groupEntry, plainOnlyGroup, hasOffice) {
			t.Fatalf("expected plain third-party Chat group not to advertise magpie_chat_office")
		}

		// chatHasInlineOffice detects both data: URLs and bare base64 + Office filename,
		// while ignoring PDFs and non-office files.
		if !chatHasInlineOffice(outRemoteOK) {
			t.Fatalf("chatHasInlineOffice should detect data: Office file part")
		}
		bareBody := []byte(`{"model":"m","messages":[{"role":"user","content":[{"type":"file","file":{"filename":"q4.xlsx","file_data":"` + sampleZipB64 + `"}}]}]}`)
		if !chatHasInlineOffice(bareBody) {
			t.Fatalf("chatHasInlineOffice should detect bare base64 Office file part by filename")
		}
		pdfBody := []byte(`{"model":"m","messages":[{"role":"user","content":[{"type":"file","file":{"file_data":"data:application/pdf;base64,JVBERi0="}}]}]}`)
		if chatHasInlineOffice(pdfBody) {
			t.Fatalf("chatHasInlineOffice should not match PDF file parts")
		}
		zipBody := []byte(`{"model":"m","messages":[{"role":"user","content":[{"type":"file","file":{"file_data":"data:application/zip;base64,` + sampleZipB64 + `"}}]}]}`)
		if chatHasInlineOffice(zipBody) {
			t.Fatalf("chatHasInlineOffice should not match plain application/zip")
		}
	})
}
