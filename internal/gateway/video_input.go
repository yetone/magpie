package gateway

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// A video a client gives the model (#6135, #4101) is a File part whose
// media type is video/*: Messages' video block (MiniMax's Anthropic
// endpoint takes one), Chat's video_url, a Chat file or Responses
// input_file of a video, and Gemini's inlineData or fileData of one. It
// goes to the upstream in that API's own shape: a video block on
// Messages, video_url on Chat, inlineData on Gemini's API. Responses has
// none, so a video in the latest turn translated there is turned away
// (unportableVideo), as is one for a model whose source says it takes no
// video (videoInput) or a group with no member that takes one. A video of
// an earlier turn to such a model is told of in words (attachmentText), as
// an image of an earlier turn is to a text-only model.
//
// Before, Messages' video block and Chat's video_url had no case in the
// parsers and were left out: the vendor answered 200 for the words alone
// and the model said it saw no video, or made one up.

// isVideo is whether p is a video the client gave.
func isVideo(p Part) bool {
	return p.Kind == File && strings.HasPrefix(strings.ToLower(p.MediaType), "video/")
}

// isAudio is whether p is a sound the client gave.
func isAudio(p Part) bool {
	return p.Kind == File && strings.HasPrefix(strings.ToLower(p.MediaType), "audio/")
}

// mediaTypeOf returns the normalized MIME type (lowercased, trimmed, without
// parameters such as ";charset=...") of a Part.MediaType string.
func mediaTypeOf(raw string) string {
	mt, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(raw)), ";")
	return strings.TrimSpace(mt)
}

// isPDF is whether p is a PDF the client gave.
func isPDF(p Part) bool {
	return p.Kind == File && mediaTypeOf(p.MediaType) == "application/pdf"
}

// officeMediaTypes are the Office and OpenDocument MIME types that an
// office-capable Chat plugin (capabilities.input.office=true) can receive as
// inline Chat file parts instead of attachmentText.
var officeMediaTypes = map[string]bool{
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   true,
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         true,
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": true,
	"application/msword":                              true,
	"application/vnd.ms-excel":                        true,
	"application/vnd.ms-powerpoint":                   true,
	"application/vnd.oasis.opendocument.text":         true,
	"application/vnd.oasis.opendocument.spreadsheet":  true,
	"application/vnd.oasis.opendocument.presentation": true,
}

// officeExtMediaTypes maps Office file extensions to MIME types as a fallback
// when mime.TypeByExtension returns empty (e.g. minimal containers without
// /etc/mime.types).
var officeExtMediaTypes = map[string]string{
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".doc":  "application/msword",
	".xls":  "application/vnd.ms-excel",
	".ppt":  "application/vnd.ms-powerpoint",
	".odt":  "application/vnd.oasis.opendocument.text",
	".ods":  "application/vnd.oasis.opendocument.spreadsheet",
	".odp":  "application/vnd.oasis.opendocument.presentation",
}

// isOffice is whether p is an Office/OpenDocument file the client gave.
func isOffice(p Part) bool {
	return p.Kind == File && officeMediaTypes[mediaTypeOf(p.MediaType)]
}

// takesOffice is whether the model p serves as model is one its source says
// takes Office documents (Entry.Inputs, as takesPDF reads it): only such a
// plugin model is sent an inline Office file as a Chat file part
// (Request.officeOn).
func takesOffice(id, model string) bool {
	for _, e := range provider.Served() {
		if e.Group == "" && e.Provider.ID == id && e.Model == model {
			return slices.Contains(e.Inputs, "office")
		}
	}
	return false
}

// chatOfficeOn is whether an inline Office file goes as a Chat file part to a
// model of p's that takes Office input on proto (Request.officeOn). Limited to
// Chat plugins and remote magpies whose model list explicitly advertises
// magpie_chat_office so third-party Chat endpoints keep attachmentText (#934).
func chatOfficeOn(p provider.Provider, proto provider.Protocol, model string) bool {
	if proto != provider.Chat {
		return false
	}
	return p.IsPlugin() || p.RemoteChatOffice(model)
}

// entryChatOffice reports whether this magpie can safely receive inline Office
// files as Chat Completions file parts for e (advertised as magpie_chat_office
// to other magpies), mirroring entryChatPDF.
func entryChatOffice(e provider.Entry, members func(string) []provider.Member, hasOffice func(id, model string) bool) bool {
	if e.Group == "" {
		if e.Provider == nil {
			return false
		}
		return providerChatOffice(*e.Provider, e.Model, slices.Contains(e.Inputs, "office"))
	}
	if members == nil || hasOffice == nil {
		return false
	}
	for _, m := range members(e.ID) {
		if providerChatOffice(m.Provider, m.Model, hasOffice(m.Provider.ID, m.Model)) {
			return true
		}
	}
	return false
}

func providerChatOffice(p provider.Provider, model string, hasOffice bool) bool {
	if !hasOffice {
		return false
	}
	if p.IsPlugin() {
		return true
	}
	if p.IsRemoteMagpie() {
		return p.RemoteChatOffice(model)
	}
	return !slices.Contains(p.Relayed(model), provider.Chat)
}

// chatHasInlineOffice reports whether a Chat Completions JSON body contains a
// user message with a Chat file part carrying inline Office document data.
func chatHasInlineOffice(body []byte) bool {
	if !bytes.Contains(body, []byte(`"file_data"`)) {
		return false
	}
	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal(body, &req) != nil {
		return false
	}
	for _, m := range req.Messages {
		if m.Role != "user" || len(m.Content) == 0 || m.Content[0] != '[' {
			continue
		}
		var parts []struct {
			Type string `json:"type"`
			File *struct {
				FileData string `json:"file_data"`
				Filename string `json:"filename"`
			} `json:"file"`
		}
		if json.Unmarshal(m.Content, &parts) != nil {
			continue
		}
		for _, pt := range parts {
			if pt.Type != "file" || pt.File == nil || strings.TrimSpace(pt.File.FileData) == "" {
				continue
			}
			fd := strings.TrimSpace(pt.File.FileData)
			if strings.HasPrefix(strings.ToLower(fd), "data:") {
				if meta, _, ok := strings.Cut(fd[len("data:"):], ","); ok {
					if officeMediaTypes[mediaTypeOf(meta)] {
						return true
					}
				}
			} else if ext := strings.ToLower(path.Ext(pt.File.Filename)); officeExtMediaTypes[ext] != "" {
				return true
			}
		}
	}
	return false
}

// chatOfficePart is an inline Office file as a Chat Completions file part.
func chatOfficePart(p Part) map[string]any {
	return map[string]any{
		"type": "file",
		"file": map[string]any{
			"file_data": &joinedText{"data:" + mediaTypeOf(p.MediaType) + ";base64,", p.Data},
		},
	}
}

// takesPDF is whether the model p serves as model is one its source says
// takes PDF (Entry.Inputs, as takesAudio reads it): only such a plugin or
// remote-magpie model is sent an inline PDF as a Chat file part (Request.pdfOn).
func takesPDF(id, model string) bool {
	for _, e := range provider.Served() {
		if e.Group == "" && e.Provider.ID == id && e.Model == model {
			return slices.Contains(e.Inputs, "pdf")
		}
	}
	return false
}

// chatPDFOn is whether an inline PDF goes as a Chat file part to a model of
// p's that takes PDF on proto (Request.pdfOn). Limited to Chat plugins and
// remote magpies whose model list explicitly advertises magpie_chat_pdf:
// third-party Chat endpoints' file part support is uneven (#934), while a
// Chat-only plugin declares capabilities.input.pdf for the Chat route it
// serves and a remote magpie only sets magpie_chat_pdf when its own backend
// safely handles Chat file parts.
func chatPDFOn(p provider.Provider, proto provider.Protocol, model string) bool {
	if proto != provider.Chat {
		return false
	}
	return p.IsPlugin() || p.RemoteChatPDF(model)
}

// entryChatPDF reports whether this magpie can safely receive inline PDFs as
// Chat Completions file parts for e (advertised as magpie_chat_pdf to other
// magpies). Regular third-party Chat upstreams that relay Chat requests raw
// return false (#934). hasPDF looks up whether a non-group member model takes
// PDF input (built once per /v1/models response to avoid rescanning).
func entryChatPDF(e provider.Entry, members func(string) []provider.Member, hasPDF func(id, model string) bool) bool {
	if e.Group == "" {
		if e.Provider == nil {
			return false
		}
		return providerChatPDF(*e.Provider, e.Model, slices.Contains(e.Inputs, "pdf"))
	}
	if members == nil || hasPDF == nil {
		return false
	}
	for _, m := range members(e.ID) {
		if providerChatPDF(m.Provider, m.Model, hasPDF(m.Provider.ID, m.Model)) {
			return true
		}
	}
	return false
}

func providerChatPDF(p provider.Provider, model string, hasPDF bool) bool {
	if !hasPDF {
		return false
	}
	if p.IsPlugin() {
		return true
	}
	if p.IsRemoteMagpie() {
		return p.RemoteChatPDF(model)
	}
	// Backends that do not relay Chat raw (e.g. Gemini-, Anthropic-, or
	// Responses-only providers and subscriptions) always translate inbound
	// Chat file parts via parseChat into their native PDF representation.
	return !slices.Contains(p.Relayed(model), provider.Chat)
}

// translatedFromRemoteMagpie reports whether r arrived from another magpie
// that translated a non-Chat client request (e.g. Gemini, Anthropic, or
// Responses) onto the current endpoint.
func translatedFromRemoteMagpie(r *http.Request) bool {
	api := callerOf(r).api
	return api != "" && api != provider.Chat
}

// chatHasInlinePDF reports whether a Chat Completions JSON body contains a
// user message with a Chat file part carrying inline data (file_data).
func chatHasInlinePDF(body []byte) bool {
	if !bytes.Contains(body, []byte(`"file_data"`)) {
		return false
	}
	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal(body, &req) != nil {
		return false
	}
	for _, m := range req.Messages {
		if m.Role != "user" || len(m.Content) == 0 || m.Content[0] != '[' {
			continue
		}
		var parts []struct {
			Type string `json:"type"`
			File *struct {
				FileData string `json:"file_data"`
			} `json:"file"`
		}
		if json.Unmarshal(m.Content, &parts) != nil {
			continue
		}
		for _, pt := range parts {
			if pt.Type == "file" && pt.File != nil && strings.HasPrefix(strings.ToLower(strings.TrimSpace(pt.File.FileData)), "data:application/pdf") {
				return true
			}
		}
	}
	return false
}

// chatPDFPart is an inline PDF as a Chat Completions file part.
func chatPDFPart(p Part) map[string]any {
	return map[string]any{
		"type": "file",
		"file": map[string]any{
			"file_data": &joinedText{"data:application/pdf;base64,", p.Data},
		},
	}
}

// takesAudio is whether the model p serves as model is one its source
// says takes audio (Entry.Inputs, as videoInput reads it): only such a
// model is sent a sound as itself (Request.audioOn).
func takesAudio(id, model string) bool {
	for _, e := range provider.Served() {
		if e.Group == "" && e.Provider.ID == id && e.Model == model {
			return slices.Contains(e.Inputs, "audio")
		}
	}
	return false
}

// hearsOn is whether a sound goes as itself to a model of p's that takes
// audio on proto (Request.audioOn). Messages carries one to a plugin's
// model only: Anthropic's own API has no audio block, and a vendor or
// relay speaking Messages may turn one away. Responses carries it as
// OpenAI's API reads it (its ResponseInputAudioURL), which a Codex account
// reads too, and Chat Completions as chatAudioOf says p reads it. Mistral's
// Responses API is left out: nothing says how it reads a sound. Gemini's
// inlineData carries one whatever the model (buildGemini).
func hearsOn(p provider.Provider, proto provider.Protocol) bool {
	switch proto {
	case provider.Anthropic:
		return p.IsPlugin()
	case provider.Responses:
		return !p.MistralResponses()
	case provider.Chat:
		return true
	}
	return false
}

// chatAudioShape is how a Chat Completions API reads an input_audio part.
type chatAudioShape uint8

const (
	// chatAudioOpenAI is OpenAI's {"data": base64, "format": "wav"|"mp3"},
	// which Gemini's OpenAI-compatible API and most relays read too.
	chatAudioOpenAI chatAudioShape = iota
	// chatAudioMistral is Mistral's input_audio, the base64 as a string
	// (its SDK's AudioChunk).
	chatAudioMistral
	// chatAudioDashScope is DashScope's, OpenAI's with a data: URL in
	// data ("data:;base64,…", as Qwen-Omni's docs send a local file).
	chatAudioDashScope
)

// chatAudioOf is the input_audio shape p's Chat Completions API reads.
func chatAudioOf(p provider.Provider) chatAudioShape {
	switch {
	case isMistral(p):
		return chatAudioMistral
	case dashScope(p):
		return chatAudioDashScope
	}
	return chatAudioOpenAI
}

// chatAudioPart is a sound given inline as a Chat Completions input_audio
// in shape.
func chatAudioPart(p Part, shape chatAudioShape) map[string]any {
	switch shape {
	case chatAudioMistral:
		return map[string]any{"type": "input_audio", "input_audio": p.Data}
	case chatAudioDashScope:
		return map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": &joinedText{"data:;base64,", p.Data}, "format": audioFormat(p.MediaType)}}
	}
	return map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": p.Data, "format": audioFormat(p.MediaType)}}
}

// audioFormat is a Chat input_audio's format for an audio media type, the
// reverse of audioType: mp3 for audio/mpeg and audio/mp3, wav for WAV's
// types, else the subtype (flac, ogg).
func audioFormat(mediaType string) string {
	mt, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(mediaType)), ";")
	sub := strings.TrimPrefix(strings.TrimPrefix(mt, "audio/"), "x-")
	switch sub {
	case "mpeg", "mp3", "mpga", "mpeg3":
		return "mp3"
	case "wav", "wave", "vnd.wave":
		return "wav"
	}
	return sub
}

// videoPart is a video by its data: URL, bare base64 or address, with the
// media type the client named, else the one its data: URL or its name's
// extension says, else video/mp4; false for one with nothing in it.
func videoPart(src, mediaType, name string) (Part, bool) {
	if src == "" {
		return Part{}, false
	}
	if strings.HasPrefix(src, "data:") {
		p := imagePart(src)
		if p.Data == "" {
			return Part{}, false
		}
		return Part{Kind: File, MediaType: cmp.Or(mediaType, p.MediaType, videoByName(name), "video/mp4"), Data: p.Data}, true
	}
	if strings.Contains(src, "://") {
		at, _, _ := strings.Cut(src, "?")
		return Part{Kind: File, MediaType: cmp.Or(mediaType, videoByName(cmp.Or(name, at)), "video/mp4"), URL: src}, true
	}
	return Part{Kind: File, MediaType: cmp.Or(mediaType, videoByName(name), "video/mp4"), Data: src}, true
}

// videoByName is the video media type a file's name says, "" for none.
func videoByName(name string) string {
	mt, _, _ := strings.Cut(mime.TypeByExtension(strings.ToLower(path.Ext(name))), ";")
	if strings.HasPrefix(mt, "video/") {
		return mt
	}
	return ""
}

// videoInput is whether the model p serves as model takes video, from the
// kinds its source listed (Entry.Inputs: a plugin's capabilities, a model
// list's input_modalities, models.dev); nil when it listed none.
func videoInput(id, model string) *bool {
	for _, e := range provider.Served() {
		if e.Group == "" && e.Provider.ID == id && e.Model == model {
			if e.Inputs == nil {
				return nil
			}
			takes := slices.Contains(e.Inputs, "video")
			return &takes
		}
	}
	return nil
}

// noVideo is whether the model is known to take no video.
func noVideo(id, model string) bool {
	v := videoInput(id, model)
	return v != nil && !*v
}

// currentVideo is whether the request's latest user message gives the
// model a video, the one it is asked about now.
func currentVideo(r *Request) bool {
	for i := len(r.Messages) - 1; i >= 0; i-- {
		if m := r.Messages[i]; m.Role == "user" {
			return slices.ContainsFunc(m.Parts, isVideo)
		}
	}
	return false
}

// hasCurrentVideo is currentVideo of a body as the client sent it. Most
// bodies name no video at all and are not parsed.
func hasCurrentVideo(from provider.Protocol, body []byte) bool {
	if !bodyHas(body, "video") {
		return false
	}
	f := parsedOf(from, body, false, false)
	return f.ok && f.video
}

// videoRefused is what the agent is told of a video for a model, or a
// group, that takes none.
func videoRefused(model, group string) string {
	if group != "" {
		return fmt.Sprintf("model %q does not support video input: no model of the routing group %s takes video. Add a member that takes video, or send frames as images", model, group)
	}
	return fmt.Sprintf("model %q does not support video input: its model list doesn't say it takes video. Send frames as images, or pick a model that takes video", model)
}

// unportableVideo is the 400 for a video in the latest turn translated to
// an API that has no way to carry one; "" when it can be carried.
func unportableVideo(to provider.Protocol, r *Request) string {
	if to != provider.Responses || !currentVideo(r) {
		return ""
	}
	return "this request gives the model a video, which the Responses API has no way to carry; send it on Chat, Messages or Gemini's API, or send frames as images"
}

// chatVideo is a video as Chat's video_url part, the shape the Chat APIs
// that take video read (DashScope's Qwen, Kimi, Zhipu, OpenRouter, vLLM).
func chatVideo(p Part) map[string]any {
	return map[string]any{"type": "video_url", "video_url": map[string]any{"url": dataText(p)}}
}

// videoBlock is a video as a Messages video block, the image block's shape
// under another type: MiniMax's Anthropic endpoint reads it.
func videoBlock(p Part) aBlock {
	b := imageBlock(p)
	b.Type = "video"
	return b
}

// videoFileType is the video media type of a Responses input_file, by its
// data: URL's type or its name; "" for a file that is not a video.
func videoFileType(src, name string) string {
	if rest, ok := strings.CutPrefix(src, "data:"); ok {
		mt, _, _ := strings.Cut(rest, ";")
		mt, _, _ = strings.Cut(mt, ",")
		if strings.HasPrefix(strings.ToLower(mt), "video/") {
			return strings.ToLower(mt)
		}
		if mt != "" {
			return ""
		}
	}
	at, _, _ := strings.Cut(src, "?")
	if strings.Contains(src, "://") {
		return cmp.Or(videoByName(name), videoByName(at))
	}
	return videoByName(name)
}

// anyPart is whether any message of the request has a part that
// `is` holds for (isVideo, isAudio).
func anyPart(r *Request, is func(Part) bool) bool {
	for _, m := range r.Messages {
		if slices.ContainsFunc(m.Parts, is) {
			return true
		}
	}
	return false
}
