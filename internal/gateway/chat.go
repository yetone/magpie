package gateway

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"mime"
	"net"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// ---- OpenAI Chat Completions --------------------------------------------------

type cToolCall struct {
	Index    *int   `json:"index,omitempty"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments,omitempty"`
	} `json:"function"`
	// Gemini's OpenAI-compatible API gives a call's thought signature
	// here, and wants it back (gemini_signature.go)
	ExtraContent json.RawMessage `json:"extra_content,omitempty"`
}

// cMessage is a message of a Chat request.
type cMessage struct {
	Role             string          `json:"role"`
	Content          json.RawMessage `json:"content"`
	ReasoningContent json.RawMessage `json:"reasoning_content,omitempty"`
	Reasoning        json.RawMessage `json:"reasoning,omitempty"`
	ReasoningText    json.RawMessage `json:"reasoning_text,omitempty"`
	ReasoningDetails json.RawMessage `json:"reasoning_details,omitempty"`
	ToolCalls        []cToolCall     `json:"tool_calls,omitempty"`
	ToolCallID       string          `json:"tool_call_id,omitempty"`
}

// cFactMessage is what a parse for facts reads of one: an assistant's words
// and calls, and what a tool answered, are no fact's.
type cFactMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type cRequest struct {
	Model string `json:"model"`
	// a list of cMessage, read one after another (readChat)
	Messages json.RawMessage `json:"messages"`
	Tools    []struct {
		Type string `json:"type"`
		// a custom tool's, flat or in its custom object
		// (chat_custom_tool.go); a field embedded here would have the
		// whole body read by encoding/json (fastjson.go)
		Name        string          `json:"name,omitempty"`
		Description string          `json:"description,omitempty"`
		Format      *chatFormat     `json:"format,omitempty"`
		Custom      *chatCustomTool `json:"custom,omitempty"`
		Function    struct {
			Name        string          `json:"name"`
			Description string          `json:"description,omitempty"`
			Parameters  json.RawMessage `json:"parameters,omitempty"`
			Strict      *bool           `json:"strict,omitempty"`
		} `json:"function"`
	} `json:"tools,omitempty"`
	ToolChoice          json.RawMessage `json:"tool_choice,omitempty"`
	ToolConfig          json.RawMessage `json:"toolConfig,omitempty"`
	ExtraBody           json.RawMessage `json:"extra_body,omitempty"`
	WebSearchOptions    json.RawMessage `json:"web_search_options,omitempty"`
	MaxTokens           int             `json:"max_tokens,omitempty"`
	MaxCompletionTokens int             `json:"max_completion_tokens,omitempty"`
	Temperature         *float64        `json:"temperature,omitempty"`
	TopP                *float64        `json:"top_p,omitempty"`
	Stop                json.RawMessage `json:"stop,omitempty"`
	Stream              bool            `json:"stream,omitempty"`
	ReasoningEffort     string          `json:"reasoning_effort,omitempty"`
	// the level in the other places a relay or a client puts it: new-api
	// and OpenRouter's reasoning object, a Claude client's output_config
	// and thinking budget (chatEffort)
	Reasoning         json.RawMessage `json:"reasoning,omitempty"`
	OutputConfig      json.RawMessage `json:"output_config,omitempty"`
	Thinking          json.RawMessage `json:"thinking,omitempty"`
	ParallelToolCalls *bool           `json:"parallel_tool_calls,omitempty"`
	ServiceTier       string          `json:"service_tier,omitempty"`
	PromptCacheKey    string          `json:"prompt_cache_key,omitempty"`
	ResponseFormat    json.RawMessage `json:"response_format,omitempty"`
	// not a Chat field: OpenCode merges a model's options into its body
	// whichever API it speaks, and a Codex model it asks on Chat is asked
	// on Responses (Request.AccessPrograms)
	AccessPrograms json.RawMessage `json:"access_programs,omitempty"`
}

// chatEffort is the level a Chat request asks: reasoning_effort, and when
// it names none, the places a relay puts the level of a Claude client's
// request it turned into Chat (reasoning.effort, output_config.effort, a
// thinking budget). reasoning_effort, when there, is the client's word.
func chatEffort(c *cRequest) string {
	if e := effortOf(c.ReasoningEffort); e != "" || strings.TrimSpace(c.ReasoningEffort) != "" {
		return e
	}
	var o struct {
		Effort string `json:"effort"`
	}
	for _, raw := range []json.RawMessage{c.Reasoning, c.OutputConfig} {
		if len(raw) > 0 && decodeJSON(raw, &o) == nil {
			if e := effortOf(o.Effort); e != "" {
				return e
			}
		}
	}
	var th struct {
		Type   string `json:"type"`
		Budget int    `json:"budget_tokens"`
	}
	if len(c.Thinking) > 0 && decodeJSON(c.Thinking, &th) == nil && th.Type == "enabled" {
		return effortOfBudget(th.Budget)
	}
	return ""
}

func parseChat(body []byte) (*Request, error) { return readChat(body, false) }

// readChat is parseChat; for facts (readFacts) it leaves out what they
// never read, as readResponses does: the assistant's words and calls, the
// tools' outputs, and the copies of raw values a parse kept would need. A
// plugin's request is read for its work folder on every try (tellWorkPlace),
// and a long conversation's history was most of what that allocated (#3472).
//
// The body is read as a view (decodeJSONView) either way: every message's
// content is read into strings of its own (chatParts, toolOutput,
// stringOrText), so a copy of each raw value first was a second copy of
// the conversation, 12 of the 25 GB readChat allocated in 2.5 hours of a
// user's gateway. The raw values the Request keeps (keep) are copied as
// decodeJSON would have.
func readChat(body []byte, facts bool) (*Request, error) {
	keep := func(raw json.RawMessage) json.RawMessage {
		if facts || len(raw) == 0 || inHeldBody(raw) {
			return raw
		}
		return bytes.Clone(raw)
	}
	body = liftMessageTools(body) // a request handle didn't see (#2322)
	body = shapeChatTools(body)   // and its tools in another API's shape (#2622)
	var c cRequest
	share := shareRaw
	if facts {
		share = shareText
	}
	if err := decodeJSONIn(body, &c, share); err != nil {
		return nil, fmt.Errorf("invalid request: %v", err)
	}
	r := &Request{Model: c.Model, MaxTokens: c.MaxCompletionTokens, Temp: c.Temperature, TopP: c.TopP,
		Stream: c.Stream, Effort: chatEffort(&c), Parallel: c.ParallelToolCalls, Fast: c.ServiceTier == "priority" || c.ServiceTier == "ultrafast", Ultrafast: c.ServiceTier == "ultrafast", Tier: c.ServiceTier,
		CacheKey: c.PromptCacheKey, Format: openAIFormat(c.ResponseFormat), AccessPrograms: keep(c.AccessPrograms)}
	// Only an opt-in on the client's stream, before a whole reply may
	// itself be asked streamed. Leave tool_choice in charge of the mode.
	if c.Stream && (len(c.ToolConfig) > 0 || len(c.ExtraBody) > 0) {
		flag := gjson.GetBytes(c.ToolConfig, "functionCallingConfig.streamFunctionCallArguments")
		if !flag.Exists() {
			flag = gjson.GetBytes(c.ExtraBody, "google.tool_config.function_calling_config.stream_function_call_arguments")
		}
		r.streamFunctionCallArguments = flag.Type == gjson.True
	}
	if r.MaxTokens == 0 {
		r.MaxTokens = c.MaxTokens
	}
	if r.Effort != "" {
		r.Thinking = true
	}
	r.ThinkOff = strings.EqualFold(strings.TrimSpace(c.ReasoningEffort), "none")
	var stop string
	if decodeJSON(c.Stop, &stop) == nil && stop != "" {
		r.Stop = []string{stop}
	} else {
		decodeJSON(c.Stop, &r.Stop)
	}
	var sys []string
	replied := false
	// Each message is read where the one before it was (eachDecoded): the
	// list of them, ~180 bytes each and as much again for a call, was made
	// for each of a request's reads of a conversation and dropped after it.
	var els [][]byte
	switch raw := trimJSON(c.Messages); {
	case len(raw) == 0 || string(raw) == "null":
	case raw[0] == '[':
		list := listElements(raw)
		defer list.done()
		els = list.els
	default:
		return nil, chatMisread(body, errSlowJSON)
	}
	if len(els) > 0 {
		r.Messages = make([]Message, 0, len(els))
	}
	slab := partSlab{left: len(els)}
	system := func(role string, content json.RawMessage) {
		// a rule's system condition reads every one (systemTexts)
		r.systemRaw = append(r.systemRaw, keep(content))
		if replied {
			// One after a reply or a tool's result (ZCode's reminder
			// on each turn and tool round) stays where it came, for
			// the builders to say in that turn (responseInstructions),
			// as a Responses (#502) or Anthropic client's is. Joined
			// into the system prompt, each rewrote the top-level
			// system a Messages upstream caches before the
			// conversation, and every turn was a full cache write
			// with no read (#7204).
			if t := stringOrText(content); t != "" {
				r.Messages = append(r.Messages, Message{Role: role, Parts: slab.of(Part{Kind: Text, Text: t})})
			}
			return
		}
		sys = append(sys, stringOrText(content))
	}
	var said []Part // a message's words, read here and again for the next
	var kept keptReads
	var err error
	if facts {
		// what a tool answered is one part for every such message: a
		// reader of facts asks only whether there is one, and who changes
		// a message's parts makes them its own first (unsignCalls)
		answered := []Part{{Kind: ToolResult}}
		err = eachDecoded(els, share, func(m *cFactMessage) { *m = cFactMessage{} }, func(m *cFactMessage) bool {
			switch m.Role {
			case "system", "developer":
				system(m.Role, m.Content)
			case "user":
				said = chatFactParts(emptied(said), m.Content)
				r.Messages = append(r.Messages, Message{Role: "user", Parts: slab.of(said...)})
			case "assistant":
				replied = true
				r.Messages = append(r.Messages, Message{Role: "assistant"})
			case "tool":
				replied = true
				r.Messages = append(r.Messages, Message{Role: "user", Parts: answered[:1:1]})
			}
			slab.left--
			return true
		})
	} else {
		reuse := func(m *cMessage) { *m = cMessage{ToolCalls: emptied(m.ToolCalls)} }
		err = eachDecoded(els, share, reuse, func(m *cMessage) bool {
			switch m.Role {
			case "system", "developer":
				system(m.Role, m.Content)
			case "user":
				said = chatParts(emptied(said), m.Content)
				r.Messages = append(r.Messages, Message{Role: "user", Parts: slab.of(said...)})
			case "assistant":
				replied = true
				msg := Message{Role: "assistant"}
				// an earlier turn's thinking comes back in any of
				// messageReasoning's spellings, and every upstream that
				// thinks wants it as the thinking part
				think := chatReasoning(m.ReasoningContent, m.Reasoning, m.ReasoningText, m.ReasoningDetails)
				said = chatParts(emptied(said), m.Content)
				sig := textSignature(m.ReasoningDetails, &kept)
				// the turn's parts at their size at once, where three appends
				// grew them (thinking, words, calls) twice or more a turn
				if n := len(said) + len(m.ToolCalls) + boolInt(think != "") + boolInt(sig != ""); n > 0 {
					msg.Parts = slab.take(n)
					if think != "" {
						msg.Parts = append(msg.Parts, Part{Kind: Thinking, Text: think})
					}
					msg.Parts = append(msg.Parts, said...)
				}
				if sig != "" {
					// Gemini's signature on the turn's text, given in
					// reasoning_details (textSigDetail): on the text it signed,
					// or a text of its own when the client kept none
					at := -1
					for j, p := range msg.Parts {
						if p.Kind == Text {
							at = j
						}
					}
					if at >= 0 {
						msg.Parts[at].Signature = sig
					} else {
						msg.Parts = append(msg.Parts, Part{Kind: Text, Signature: sig})
					}
				}
				for _, tc := range m.ToolCalls {
					msg.Parts = append(msg.Parts, Part{Kind: ToolCall, ID: tc.ID, Name: tc.Function.Name, Args: parseArgs(tc.Function.Arguments),
						Signature: googleSignature(tc.ExtraContent)})
				}
				r.Messages = append(r.Messages, msg)
			case "tool":
				replied = true
				out, images, audio := toolOutput(m.Content)
				r.Messages = append(r.Messages, Message{Role: "user", Parts: slab.of(Part{Kind: ToolResult, CallID: m.ToolCallID, Text: out, Images: images, Audio: audio})})
			}
			slab.left--
			return true
		})
	}
	if err != nil {
		return nil, chatMisread(body, err)
	}
	r.System = strings.Join(sys, "\n\n")
	r.WebSearch = len(c.WebSearchOptions) > 0 && string(c.WebSearchOptions) != "null"
	if r.WebSearch {
		r.holdSearchRaw(gjson.ParseBytes(c.WebSearchOptions))
	}
	sitesRead := false
	var google map[int]chatGoogle // read at the first tool with no name
	for i, t := range c.Tools {
		if strings.HasPrefix(t.Type, "web_search") {
			r.WebSearch = true
			if !sitesRead {
				// every one's sites at the first, the list walked once
				sitesRead = true
				gjson.GetBytes(body, "tools").ForEach(func(_, t gjson.Result) bool {
					if strings.HasPrefix(t.Get("type").String(), "web_search") {
						r.holdSearchRaw(t)
					}
					return true
				})
			}
		}
		if t.Function.Name == "" {
			// Google's own tools as Gemini spells them, which LiteLLM's
			// and Gemini's other OpenAI-shaped clients send among the
			// tools — {"googleSearch":{}}, {"url_context":{}} — or by
			// type, {"type":"url_context"}: googleSearch is the web
			// search, the rest go on to a Gemini upstream (GoogleTools).
			// Read as functions, they went out as tools with no name.
			if google == nil {
				google = chatGoogleTools(body, func(i int) bool { return i < len(c.Tools) && c.Tools[i].Function.Name == "" })
			}
			if g, ok := google[i]; ok {
				r.WebSearch = r.WebSearch || g.search
				r.holdSearch(nil, g.blocked)
				r.GoogleTools = append(r.GoogleTools, g.kept...)
				continue
			}
		}
		if t.Type == "custom" {
			// Cursor's ApplyPatch, as a function taking its input
			// (chat_custom_tool.go)
			if ct, ok := chatCustom(chatCustomTool{Name: t.Name, Description: t.Description, Format: t.Format}, t.Custom); ok {
				r.Tools = append(r.Tools, Tool{Name: ct.Name, Description: customDescription(ct), Schema: customSchema})
				if r.Namespaced == nil {
					r.Namespaced = map[string]nsTool{}
				}
				r.Namespaced[ct.Name] = nsTool{Name: ct.Name, Custom: true}
			}
			continue
		}
		if t.Type != "" && t.Type != "function" {
			continue
		}
		r.Tools = append(r.Tools, Tool{Name: t.Function.Name, Description: t.Function.Description, Schema: keep(t.Function.Parameters), Strict: t.Function.Strict != nil && *t.Function.Strict})
	}
	var tc string
	if decodeJSON(c.ToolChoice, &tc) == nil {
		r.ToolChoice = tc
	} else if a, listed, err := allowedToolsOf(c.ToolChoice); err != nil {
		return nil, err
	} else if listed {
		// web_search_options is no tool, and no list says anything of it
		options := len(c.WebSearchOptions) > 0 && string(c.WebSearchOptions) != "null"
		a.narrow(r)
		r.WebSearch = r.WebSearch || options
	} else {
		var o struct {
			Type     string `json:"type"`
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
			// a custom tool's, OpenAI's {"type":"custom","custom":
			// {"name"}} or flat, and a function's flat as Responses
			// names it (Cursor's)
			Custom struct {
				Name string `json:"name"`
			} `json:"custom"`
			Name string `json:"name"`
		}
		if decodeJSON(c.ToolChoice, &o) == nil {
			switch name := cmp.Or(o.Function.Name, o.Custom.Name); {
			case name != "":
				r.ToolChoice = "name:" + name
			case (o.Type == "custom" || o.Type == "function") && o.Name != "":
				r.ToolChoice = "name:" + o.Name
			}
		}
	}
	return r, nil
}

// chatMisread is the error of a body whose messages can't be read, said as
// decoding the body whole says it, with where in the body it is.
func chatMisread(body []byte, err error) error {
	var whole struct {
		Messages []cMessage `json:"messages"`
	}
	if e := json.Unmarshal(body, &whole); e != nil {
		err = e
	}
	return fmt.Errorf("invalid request: %v", err)
}

// chatFactParts adds the part kinds and text of a Chat message to had, for
// readFacts, without unquoting or copying inline image/file/video/audio
// payloads.
func chatFactParts(had []Part, raw json.RawMessage) []Part {
	trimmed := trimJSON(raw)
	if len(trimmed) == 0 {
		return had
	}
	if trimmed[0] == '"' {
		if s, ok := factStringView(trimmed); ok && s != "" {
			return append(had, Part{Kind: Text, Text: s})
		}
		return had
	}
	if trimmed[0] != '[' {
		return had
	}
	out := had
	fallback := false
	eachElement(trimmed, func(el []byte) bool {
		if len(el) == 0 || string(el) == "null" {
			return true
		}
		if el[0] != '{' {
			fallback = true
			return false
		}
		var typ, textRaw, fileRaw, videoRaw, audioRaw, dataRaw, mediaTypeRaw []byte
		eachMember(el, func(k, v []byte) bool {
			switch {
			case keyIs(k, "type"):
				if v[0] != '"' && v[0] != 'n' {
					fallback = true
					return false
				}
				if s, ok := stringBytes(v); ok {
					typ = s
				}
			case keyIs(k, "text"):
				if v[0] != '"' && v[0] != 'n' {
					fallback = true
					return false
				}
				textRaw = v
			case keyIs(k, "file"):
				fileRaw = v
			case keyIs(k, "video_url"):
				videoRaw = v
			case keyIs(k, "input_audio"):
				audioRaw = v
			case keyIs(k, "data"):
				dataRaw = v
			case keyIs(k, "mediaType"):
				mediaTypeRaw = v
			case isFoldOnlyKey(k, "type"), isFoldOnlyKey(k, "text"),
				isFoldOnlyKey(k, "file"), isFoldOnlyKey(k, "video_url"),
				isFoldOnlyKey(k, "input_audio"), isFoldOnlyKey(k, "data"),
				isFoldOnlyKey(k, "mediaType"):
				fallback = true
				return false
			}
			return true
		})
		if fallback {
			return false
		}
		switch string(typ) {
		case "text":
			var t string
			if len(textRaw) > 0 && textRaw[0] == '"' {
				var ok bool
				if t, ok = factStringView(textRaw); !ok {
					fallback = true
					return false
				}
			}
			out = append(out, Part{Kind: Text, Text: t})
		case "image_url":
			out = append(out, Part{Kind: Image})
		case "file":
			var fd, fid []byte
			if len(fileRaw) > 0 && fileRaw[0] == '{' {
				eachMember(fileRaw, func(k, v []byte) bool {
					switch {
					case keyIs(k, "file_data"):
						fd = v
					case keyIs(k, "file_id"):
						fid = v
					case isFoldOnlyKey(k, "file_data"), isFoldOnlyKey(k, "file_id"):
						fallback = true
						return false
					}
					return true
				})
				if fallback {
					return false
				}
			}
			if jsonDataNonEmpty(fd) || jsonStringNonEmpty(fid) {
				out = append(out, Part{Kind: File})
			} else if len(mediaTypeRaw) > 0 && mediaTypeRaw[0] == '"' {
				mt, ok := factStringView(mediaTypeRaw)
				if !ok {
					fallback = true
					return false
				}
				if strings.HasPrefix(strings.ToLower(mt), "video/") && jsonDataNonEmpty(dataRaw) {
					out = append(out, Part{Kind: File})
				}
			}
		case "video_url":
			var u []byte
			if len(videoRaw) > 0 && videoRaw[0] == '{' {
				eachMember(videoRaw, func(k, v []byte) bool {
					switch {
					case keyIs(k, "url"):
						u = v
					case isFoldOnlyKey(k, "url"):
						fallback = true
						return false
					}
					return true
				})
				if fallback {
					return false
				}
			}
			if jsonDataNonEmpty(u) {
				out = append(out, Part{Kind: File})
			}
		case "input_audio":
			var d []byte
			if len(audioRaw) > 0 && audioRaw[0] == '{' {
				eachMember(audioRaw, func(k, v []byte) bool {
					switch {
					case keyIs(k, "data"):
						d = v
					case isFoldOnlyKey(k, "data"):
						fallback = true
						return false
					}
					return true
				})
				if fallback {
					return false
				}
			}
			if jsonStringNonEmpty(d) {
				out = append(out, Part{Kind: File})
			}
		}
		return true
	})
	if fallback {
		return chatParts(had, raw)
	}
	return out
}

// chatParts adds the parts of a message's content to out: a string, or an
// array of parts.
func chatParts(out []Part, raw json.RawMessage) []Part {
	trimmed := trimJSON(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		var s string
		if decodeJSON(raw, &s) == nil {
			if s == "" {
				return out
			}
			return append(out, Part{Kind: Text, Text: s})
		}
	}
	var items []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		ImageURL struct {
			URL    string `json:"url"`
			Detail string `json:"detail"`
		} `json:"image_url"`
		File struct {
			FileData string `json:"file_data"`
			FileID   string `json:"file_id"`
			Filename string `json:"filename"`
		} `json:"file"`
		VideoURL struct {
			URL string `json:"url"`
		} `json:"video_url"`
		InputAudio struct {
			Data   string `json:"data"`
			Format string `json:"format"`
		} `json:"input_audio"`
		// the AI SDK's file part, flat (#4101: ZCode's), whose video
		// alone is read here
		Data      string `json:"data"`
		MediaType string `json:"mediaType"`
		Filename  string `json:"filename"`
	}
	decodeJSON(raw, &items)
	for _, it := range items {
		switch it.Type {
		case "text":
			out = append(out, Part{Kind: Text, Text: it.Text})
		case "image_url":
			im := imagePart(it.ImageURL.URL)
			im.Detail = it.ImageURL.Detail
			out = append(out, im)
		case "file":
			if p, ok := chatFile(it.File.FileData, it.File.FileID, it.File.Filename); ok {
				out = append(out, p)
			} else if strings.HasPrefix(strings.ToLower(it.MediaType), "video/") {
				if v, ok := videoPart(it.Data, it.MediaType, it.Filename); ok {
					out = append(out, v)
				}
			}
		case "video_url":
			// a video, as DashScope's, Kimi's and OpenRouter's Chat take
			// one (#4101, #6135): left out before, and the model answered
			// for the words alone
			if v, ok := videoPart(it.VideoURL.URL, "", ""); ok {
				out = append(out, v)
			}
		case "input_audio":
			// a recording, as OpenAI's Chat takes one ({data, format}):
			// left out before, so Gemini answered for the words alone
			// (Parlevent_ on X); a Gemini upstream is given it inline
			if it.InputAudio.Data != "" {
				out = append(out, Part{Kind: File, MediaType: audioType(it.InputAudio.Format), Data: it.InputAudio.Data})
			}
		}
	}
	return out
}

// audioType is the media type of a Chat input_audio's format: wav and mp3
// are OpenAI's, a type given whole is kept, and the others are taken as
// audio/<format>, as Gemini names them (audio/aac, audio/flac, audio/ogg).
func audioType(format string) string {
	f := strings.ToLower(strings.TrimSpace(format))
	switch {
	case f == "":
		return "audio/wav"
	case strings.Contains(f, "/"):
		return f
	case f == "mpeg":
		return "audio/mp3"
	}
	return "audio/" + f
}

// chatFile is a Chat Completions file part (a PDF, say) as a file of the
// request's, which a Gemini upstream is given as inline data and the
// others are told of (attachmentText), rather than left out for the model
// to answer as if it had read it (#934). Its data is a data: URL, or the
// bare base64 some clients send; one named only by its OpenAI file id is
// kept as that id.
func chatFile(data, id, name string) (Part, bool) {
	ext := strings.ToLower(path.Ext(name))
	mt, _, _ := strings.Cut(mime.TypeByExtension(ext), ";")
	if mt == "" {
		mt = officeExtMediaTypes[ext]
	}
	switch {
	case strings.HasPrefix(data, "data:"):
		if p := imagePart(data); p.Data != "" {
			return Part{Kind: File, MediaType: cmp.Or(p.MediaType, mt, "application/octet-stream"), Data: p.Data}, true
		}
	case data != "":
		return Part{Kind: File, MediaType: cmp.Or(mt, "application/octet-stream"), Data: data}, true
	}
	if id != "" {
		return Part{Kind: File, MediaType: cmp.Or(mt, "application/octet-stream"), URL: id}, true
	}
	return Part{}, false
}

// imagePart reads a data: URL into an inline image, or keeps the URL.
func imagePart(u string) Part {
	if strings.HasPrefix(u, "data:") {
		if meta, data, ok := strings.Cut(strings.TrimPrefix(u, "data:"), ","); ok {
			mt := strings.TrimSuffix(meta, ";base64")
			return Part{Kind: Image, MediaType: mt, Data: data}
		}
	}
	return Part{Kind: Image, URL: u}
}

// chatImage is an image as a Chat Completions image_url, with the detail
// the client asked for: Chat takes low, high and auto as they are, and
// Responses' original, which Chat lacks, is high, the closest it has.
func chatImage(p Part) map[string]any {
	u := map[string]any{"url": dataText(p)}
	if d := chatDetail(p.Detail); d != "" {
		u["detail"] = d
	}
	return map[string]any{"type": "image_url", "image_url": u}
}

// chatDetail is detail as Chat Completions takes it, or "" for none.
func chatDetail(detail string) string {
	switch d := strings.ToLower(strings.TrimSpace(detail)); d {
	case "low", "high", "auto":
		return d
	case "original":
		return "high"
	}
	return ""
}

// responsesDetail is detail as a Responses input_image takes it: the
// client's own when the API knows it, else auto.
func responsesDetail(detail string) string {
	switch d := strings.ToLower(strings.TrimSpace(detail)); d {
	case "low", "high", "auto", "original":
		return d
	}
	return "auto"
}

func dataURL(p Part) string {
	if p.URL != "" && p.Data == "" {
		return p.URL
	}
	return "data:" + p.MediaType + ";base64," + p.Data
}

// buildChat renders a request for a Chat Completions upstream.
// buildHost is the host a request for p is built for. Cursor's plugin is
// "cursor" (plugin://cursor) moved or not: a moved one's Host is the
// built-in's, for show, which Cursor's is none, and its fast mode was lost
// on every request magpie translated (#1360).
func buildHost(p provider.Provider) string {
	if p.IsPlugin() {
		switch id := p.PluginProvider(); id {
		case "cursor", provider.CommandCodePlanID, "devin", "qoder", "qoder-cn":
			// the plugin's own id, never the built-in's API host a moved
			// account shows (api.commandcode.ai), which lost a moved Command
			// Code Go conversation its reasoning
			return id
		}
	}
	return p.VendorHost()
}

// failedAsText are the plugins whose vendor has no failed mark on a tool
// result: the built-in said it in the text, "Error: " first (devin.go,
// qoder.go), and so the chat request to the plugin says it there too.
var failedAsText = map[string]bool{"devin": true, "qoder": true, "qoder-cn": true}

// chatReplaysReasoning is whether a Chat upstream wants a turn's reasoning
// back in reasoning_content: DeepSeek's models wherever they are served
// (#388), the model named as the provider names it (OpenCode Go's
// deepseek-v4.1-flash, whose host doesn't say so), Command Code's
// plugin, which replays it for a Go key as the built-in did to
// /alpha/generate, Qoder's, which sends it on as Qoder's own client
// does (uk.jent on Discord; plugin 0.2.42), and an official Moonshot or
// Kimi API host (kimiOfficialHost): its thinking models keep a turn's
// reasoning_content on the turns after (Preserved Thinking). Each of
// these is sent noReasoning on a tool turn that has none
// (chatWantsReasoning).
//
// Devin's plugin reads it too (0.1.36, plugins#703) and gives it to a
// model that isn't Claude as the turn's thinking: swe-2 thinks on a tool
// loop's later steps only when the steps before carry theirs. Measured
// 2026-11-25 on swe-2-high through magpie, five read_file steps then the
// next: a streamed Chat request with each step's reasoning_content
// thought 5 of 5, the same without it 0 of 5, and a Codex Responses body
// with each step's reasoning item, built here without it, 0 of 5
// (@Anotiaww on X). Devin is sent no noReasoning: the plugin would give
// swe-2 a thought it never had.
func chatReplaysReasoning(host, model string) bool {
	return chatWantsReasoning(host, model) || host == "devin"
}

// chatWantsReasoning is whether a Chat upstream that has a turn's
// reasoning back (chatReplaysReasoning) wants some on every tool turn,
// noReasoning when the client kept none: DeepSeek refuses a request
// without it (#1462), Command Code's and Qoder's plugins read the space
// as none, and an official Moonshot or Kimi host asks for the field
// back in the same words (thinkingBackRefusal).
func chatWantsReasoning(host, model string) bool {
	return strings.Contains(host, "deepseek") || strings.Contains(strings.ToLower(model), "deepseek") || host == provider.CommandCodePlanID || host == "qoder" || host == "qoder-cn" || kimiOfficialHost(host)
}

// kimiOfficialHost is one of the four official Moonshot or Kimi API
// hosts, whatever its case or port. A hostname with one of their names
// as a label or suffix, and a model whose name contains kimi served from
// there, is not one.
func kimiOfficialHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if name, port, err := net.SplitHostPort(h); err == nil {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
		h = name
	} else if strings.Contains(h, ":") {
		return false
	}
	h = strings.Trim(h, "[]")
	switch h {
	case "api.moonshot.ai", "api.moonshot.cn", "api.kimi.com", "api.kimi.ai":
		return true
	default:
		return false
	}
}

func buildChat(r *Request, model, host string, rejectTemp bool) []byte {
	r = responseInstructions(r)
	turns := joinSplitCalls(r.Messages)
	slab, msgs := newChatSlab(turns)
	say := func(m chatItem) { msgs = append(msgs, slab.msgs.one(m)) }
	if r.System != "" {
		say(chatItem{role: "system", text: r.System})
	}
	replay, wants := chatReplaysReasoning(host, model) || r.replayReasoning, chatWantsReasoning(host, model)
	// MiniMax's own Chat API gives a model's thinking in the text, between
	// <think> tags, and wants it back there on the turns after (its
	// interleaved thinking): the decoder takes it out as thinking (#1267),
	// so it goes back in where it came from. A relay serving MiniMax's
	// models may give the thinking apart and take it back otherwise.
	// api.minimax.cn is MiniMax China's host beside api.minimaxi.com.
	inlineThink := strings.HasSuffix(host, "minimax.io") || strings.HasSuffix(host, "minimaxi.com") || strings.HasSuffix(host, "minimax.cn")
	// Gemini wants each step's thought signature back on its first call
	// (#687), and one it can't check for a step it didn't sign; a route
	// whose backend said it takes no google field gets none (#7935)
	gemini := geminiCompat(host, model) && !r.googleRefused
	// A tool message holds text only, so the images tools returned go to
	// the model in a user message after the tool messages, as the start of
	// the user's own message when one comes next: some models' chat
	// templates turn away two user messages in a row.
	var names map[string]string
	if slab.shown {
		names = map[string]string{}
	}
	var seen []itemPart
	seeLater := func(p *Part) {
		if len(p.Images) == 0 {
			return
		}
		name := names[p.CallID]
		if name == "" {
			name = p.Name
		}
		seen = append(seen, itemPart{text: toolImagesHead(name, provider.BoundCallID(p.CallID))})
		for _, im := range p.Images {
			seen = append(seen, itemPart{media: chatImage(im)})
		}
	}
	showSeen := func() {
		if len(seen) > 0 {
			say(chatItem{role: "user", parts: seen})
			seen = nil
		}
	}
	// afterTool: the last message sent is a tool result, with no message
	// of the user's after it
	afterTool := false
	var content []itemPart // of the turn being read, one array for them all
	for i := range turns {
		m := &turns[i]
		if m.Role == "assistant" {
			showSeen()
			am := chatItem{role: "assistant"}
			think := thoughtIn(m.Parts)
			signed := false
			for j := range m.Parts {
				if p := &m.Parts[j]; p.Kind == ToolCall && p.Signature != "" {
					signed = true
				}
			}
			for j := range m.Parts {
				switch p := &m.Parts[j]; p.Kind {
				case ToolCall:
					id := p.ID
					if id == "" {
						id = "call_" + newID()
					}
					if names != nil {
						names[id] = p.Name
					}
					// an id longer than the 64 characters an upstream
					// behind OpenAI's schema takes (another provider's:
					// Cursor's call-<uuid>-<n>__fc_<uuid>_0 is 87, #6941)
					// goes as provider.BoundCallID has it, as the result
					// answering it does below: the same id the same way
					// every turn, so the pair still matches
					call := itemCall{id: provider.BoundCallID(id), name: p.Name, args: bytesStr(argsOf(*p))}
					if sig := p.Signature; sig != "" && (gemini || r.signer != "" && signerOf(sig) == r.signer) {
						// Gemini's, or a relay's that gave it there
						call.extra = googleExtra(sig)
					} else if gemini && !signed {
						// a later call of a signed step goes without:
						// Gemini signs the first
						call.extra = googleExtra(skipSignature)
					}
					slab.calls.add(call)
				}
			}
			am.calls = slab.calls.made()
			am.text = textIn(m.Parts)
			if think != "" && inlineThink && !(r.Resume && i == len(r.Messages)-1) {
				am.text = "<think>" + think + "</think>\n\n" + am.text
			}
			am.silent = am.text == "" && len(am.calls) > 0
			// a reply cut short and sent back to go on from (Resume) is marked
			// with the upstream's own prefill mode — DeepSeek's prefix, Kimi's
			// partial (continuation.go; an upstream without one is never asked
			// to go on) — and its reasoning goes with it where the upstream
			// reads reasoning_content back, so the going on picks the thought
			// up where it was cut
			if r.Resume && i == len(turns)-1 {
				am.prefill = chatPrefill(host, model)
				if am.prefill != "" {
					am.reasoning = think
				}
			} else if think != "" && replay {
				am.reasoning = think
			} else if wants && (len(am.calls) > 0 || afterTool) {
				// a tool call with no thinking (another model's turn), or a
				// reply to a tool result with none, which DeepSeek turns the
				// whole request away for (#1462, #1822)
				am.reasoning = noReasoning
			}
			afterTool = false
			say(am)
			continue
		}
		clear(content)
		content = content[:0]
		plain := true
		// A turn's tool results all go ahead of its own text and images: a
		// tool message must immediately follow the assistant message whose
		// tool_calls it answers — a strict upstream (Kimi) refuses the
		// request otherwise, 400 "tool_call_id is not found".
		results := 0
		needApart, emptyText := false, false
		addText := func(text string) {
			if text == "" {
				emptyText = true
				return
			}
			if needApart && len(content) > 0 {
				// a message of its own that the read joined to the one
				// before (mergeTurns): a blank line between them, as
				// two messages are apart, or the string runs one into
				// the next (a compaction's summary into the user's
				// newest message)
				content = append(content, itemPart{text: "\n\n", apart: true})
			}
			needApart = false
			content = append(content, itemPart{text: text})
		}
		for j := range m.Parts {
			p := &m.Parts[j]
			if p.starts && len(content) > 0 {
				needApart = true
			}
			switch p.Kind {
			case Text:
				addText(p.Text)
			case File:
				if isVideo(*p) && !r.videoOff {
					plain, needApart = false, false
					content = append(content, itemPart{media: chatVideo(*p)})
					break
				}
				if r.audioOn && isAudio(*p) && p.Data != "" && m.Role == "user" {
					plain, needApart = false, false
					content = append(content, itemPart{media: chatAudioPart(*p, r.chatAudio)})
					break
				}
				if r.pdfOn && isPDF(*p) && p.Data != "" && m.Role == "user" {
					plain, needApart = false, false
					content = append(content, itemPart{media: chatPDFPart(*p)})
					break
				}
				if r.officeOn && isOffice(*p) && p.Data != "" && m.Role == "user" {
					plain, needApart = false, false
					content = append(content, itemPart{media: chatOfficePart(*p)})
					break
				}
				// told of, not carried: Chat upstreams' file support is
				// uneven, and a 400 here loses the whole turn (#934) — the
				// Responses and Messages tongues carry it whole (#5452)
				addText(attachmentText(*p))
			case Image:
				plain, needApart = false, false
				content = append(content, itemPart{media: chatImage(*p)})
			case ToolResult:
				out := p.Text
				if n := len(p.Images); n > 0 {
					note := fmt.Sprintf("[The tool returned %d images; they follow in the next message.]", n)
					if n == 1 {
						note = "[The tool returned an image; it follows in the next message.]"
					}
					if strings.TrimSpace(out) != "" {
						out += "\n\n"
					}
					out += note
				}
				if p.IsError && failedAsText[host] {
					out = "Error: " + out
				}
				// the turn's own text and images are sent after its last part
				say(chatItem{role: "tool", callID: provider.BoundCallID(p.CallID), text: out,
					// Cursor's plugin reads it, as the built-in told Cursor
					// isError; another chat upstream has no such field
					failed: p.IsError && host == "cursor"})
				results++
				seeLater(p)
			}
		}
		if len(content) == 0 && results == 0 && len(seen) == 0 && emptyText {
			content = append(content, itemPart{})
		}
		afterTool = results > 0 && len(content) == 0 && len(seen) == 0
		switch {
		case len(content) == 0:
		case plain && len(seen) == 0:
			say(chatItem{role: "user", text: joinTexts(content)})
		default:
			say(chatItem{role: "user", parts: itemParts(seen, content)})
			seen = nil
		}
	}
	showSeen()
	out := map[string]any{"model": model, "messages": mendedChat(msgs), "stream": r.Stream}
	if r.CacheKey != "" {
		out["prompt_cache_key"] = r.CacheKey
	}
	if r.Stream {
		out["stream_options"] = map[string]any{"include_usage": true}
	}
	// Cursor's plugin reads fast mode here, as the built-in told Cursor;
	// another's chat upstream may not know the tier
	if r.Fast && host == "cursor" {
		out["service_tier"] = "priority"
	}
	if r.OwnTier && r.Tier != "" {
		out["service_tier"] = r.Tier
	}
	if r.MaxTokens > 0 {
		if provider.OpenAIHost(host) {
			out["max_completion_tokens"] = r.MaxTokens
		} else {
			out["max_tokens"] = r.MaxTokens
		}
	}
	if !rejectTemp {
		if r.Temp != nil {
			out["temperature"] = *r.Temp
		}
		if r.TopP != nil {
			out["top_p"] = *r.TopP
		}
	}
	if len(r.Stop) > 0 {
		out["stop"] = r.Stop
	}
	if r.GeminiCompat {
		// Gemini thinks silently unless asked for its thoughts, and a long
		// think read as the first word coming late (Claude Desktop waited
		// 20 s for 你好); reasoning_effort can't be sent with them
		if tc := aiStudioThinking(r, model); tc != nil {
			out["extra_body"] = map[string]any{"google": map[string]any{"thinking_config": tc}}
		} else if r.ThinkOff {
			// Gemini 3 can't stop thinking; it thinks least at minimal,
			// or at its lowest level where it has no minimal
			out["reasoning_effort"] = cmp.Or(r.OffLevel, "minimal")
		} else if r.Effort != "" {
			out["reasoning_effort"] = r.Effort
		}
	} else if r.Effort != "" {
		out["reasoning_effort"] = r.Effort
	}
	if len(r.Tools) > 0 {
		var tools []map[string]any
		for _, t := range r.Tools {
			fn := map[string]any{"name": t.Name, "description": t.Description}
			if len(t.Schema) > 0 {
				fn["parameters"] = t.Schema
			}
			if r.strictSaid {
				fn["strict"] = t.Strict
			}
			tools = append(tools, map[string]any{"type": "function", "function": fn})
		}
		out["tools"] = tools
		switch {
		case r.ToolChoice == "auto" || r.ToolChoice == "none" || r.ToolChoice == "required":
			out["tool_choice"] = r.ToolChoice
		case strings.HasPrefix(r.ToolChoice, "name:"):
			out["tool_choice"] = map[string]any{"type": "function", "function": map[string]any{"name": strings.TrimPrefix(r.ToolChoice, "name:")}}
		}
		if r.Parallel != nil {
			out["parallel_tool_calls"] = *r.Parallel
		}
	}
	if r.Format != nil {
		out["response_format"] = r.Format.chat()
	}
	if r.hostedSearch() && host == "openrouter.ai" {
		// OpenRouter's own search, for any of its models
		out["plugins"] = []map[string]any{r.withSites(map[string]any{"id": "web"})}
	}
	b, _ := marshalBody(out, "messages")
	if r.openCodeOut > 0 {
		b = openCodeChatBody(b, r.openCodeOut)
	}
	return b
}

// pairToolMessages mends the tool exchange of a Chat request's messages
// for upstreams that validate it strictly — Kimi answers a mismatch with
// 400 "tool_call_id is not found" or "an assistant message with
// 'tool_calls' must be followed by tool messages…", and OpenAI-style
// upstreams refuse the same shapes. It runs on every request built for a
// Chat upstream (Zed's xAI path included), and on a Chat client's own
// body relayed whose exchange doesn't pair (toolPairsOut).
//
//   - the tool messages answering an assistant's tool_calls go in the
//     calls' order (an agent returns parallel results out of order);
//   - a second answer to the same call is dropped: the first answer
//     stands;
//   - a tool message answering no pending call — its call was answered
//     and flushed already, compacted away, or never there — becomes a
//     user message, so the result survives with no made-up call and no
//     id used twice, the way the Responses path's orphanedToolOutputs
//     turns an output without a call into a user message;
//   - a call left unanswered gets a synthetic error result, so the turn
//     can go on (an interrupted turn leaves its call pending); a turn's
//     calls split over consecutive assistant messages were joined into
//     one by joinSplitCalls before, so they are pending together (#1275);
//   - an assistant message with nothing in it — no text, no calls, no
//     reasoning — is dropped inside a pending exchange, where it would
//     sit between calls and their answers. One with neither text nor
//     calls was taken out before, wherever it stood
//     (withoutSilentAssistants, #2599);
//   - a system or developer message between the calls and their tool
//     messages goes after them: DeepSeek takes it for the message after
//     the calls and refuses the request ("tool_use ids were found
//     without tool_result blocks immediately after"), and read as the
//     turn after them it gave the calls synthetic results and the real
//     ones went as user text.
func pairToolMessages(msgs []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(msgs))
	var pending []string          // calls of the last assistant message with tool_calls
	order := map[string]int{}     // a pending call's place among them
	answered := map[string]bool{} // pending calls a tool message answered
	var tools []map[string]any    // answers to pending, held for sorting
	var held []map[string]any     // system messages after pending's calls

	flushTools := func() {
		if len(tools) == 0 {
			return
		}
		sort.SliceStable(tools, func(i, j int) bool {
			return order[toolMsgID(tools[i])] < order[toolMsgID(tools[j])]
		})
		out = append(out, tools...)
		tools = nil
	}
	flushPending := func() {
		flushTools()
		for _, id := range pending {
			if !answered[id] {
				out = append(out, map[string]any{"role": "tool", "tool_call_id": id,
					"content": "[The result of this tool call is unavailable: the turn was interrupted.]"})
			}
		}
		pending, order, answered = nil, map[string]int{}, map[string]bool{}
		out = append(out, held...)
		held = nil
	}
	// toolAsUser turns a tool message that answers no pending call into a
	// user message carrying its result. A user message just emitted takes
	// the text in, so two user messages never stand in a row (some
	// models' chat templates turn them away).
	var said growing // the user message out ends with, while it takes more in
	toolAsUser := func(m map[string]any) {
		text := contentText(m["content"])
		if strings.TrimSpace(text) == "" {
			text = "Tool result received."
		}
		if n := len(out); n > 0 && out[n-1]["role"] == "user" {
			if s, ok := out[n-1]["content"].(string); ok {
				out[n-1]["content"] = said.add(s, "\n\n", text)
				return
			}
		}
		out = append(out, map[string]any{"role": "user", "content": text})
	}

	for _, m := range msgs {
		switch m["role"] {
		case "assistant":
			calls, _ := m["tool_calls"].([]map[string]any)
			if len(calls) == 0 {
				if len(pending) > 0 && emptyAssistant(m) {
					// dropped before it can sit between the pending
					// calls and their answers; the exchange stays open
					continue
				}
				flushPending()
				out = append(out, m)
				continue
			}
			flushPending()
			out = append(out, m)
			for i, c := range calls {
				id, _ := c["id"].(string)
				pending = append(pending, id)
				order[id] = i
			}
		case "tool":
			id := toolMsgID(m)
			if _, ok := order[id]; !ok {
				// answers no pending call: the exchange in flight
				// closes first, so the user message never breaks its
				// adjacency, and the id is used nowhere else
				flushPending()
				toolAsUser(m)
				continue
			}
			if answered[id] {
				continue // a second answer: the first stands
			}
			answered[id] = true
			tools = append(tools, m)
		case "system", "developer":
			if len(pending) > 0 {
				// between the calls and their tool messages, which must
				// follow them at once (DeepSeek, Kimi): it goes after
				// them, and the results it stood before stay results
				held = append(held, m)
				continue
			}
			out = append(out, m)
		default:
			flushPending()
			out = append(out, m)
		}
	}
	flushPending()
	return out
}

// contentText is a Chat message content's text: the string, or its text
// parts joined, as a relayed client's tool message may hold them.
func contentText(c any) string {
	switch c := c.(type) {
	case string:
		return c
	case []any:
		var parts []string
		for _, p := range c {
			if pm, _ := p.(map[string]any); pm != nil {
				if t, _ := pm["text"].(string); t != "" {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// toolMsgID is a tool message's tool_call_id.
func toolMsgID(m map[string]any) string {
	id, _ := m["tool_call_id"].(string)
	return id
}

// emptyAssistant reports whether an assistant message carries nothing:
// no text, no tool calls, no reasoning.
func emptyAssistant(m map[string]any) bool {
	if calls, ok := m["tool_calls"].([]map[string]any); ok && len(calls) > 0 {
		return false
	}
	if s, _ := m["reasoning_content"].(string); strings.TrimSpace(s) != "" {
		return false
	}
	s, _ := m["content"].(string)
	return strings.TrimSpace(s) == ""
}

// silentAssistant reports whether a Chat message is an assistant turn
// that says nothing: no content or only blank text, and no tool_calls or
// function_call. It is what an agent keeps of a reply the user cut off
// before it said anything — only its thinking, an empty text, nothing —
// and DeepSeek, Kimi and the like turn the whole request away over it,
// "Invalid assistant message: content or tool_calls must be set", on
// every later turn of the conversation (#2599). reasoning_content is not
// content to them. A prefill to go on from (prefix, partial), a refusal
// and an audio reply say something and stay.
func silentAssistant(m map[string]any) bool {
	if m["role"] != "assistant" {
		return false
	}
	if m["prefix"] == true || m["partial"] == true || m["function_call"] != nil || m["audio"] != nil {
		return false
	}
	if s, _ := m["refusal"].(string); s != "" {
		return false
	}
	switch c := m["tool_calls"].(type) {
	case []map[string]any:
		if len(c) > 0 {
			return false
		}
	case []any:
		if len(c) > 0 {
			return false
		}
	case nil:
	default:
		return false
	}
	switch c := m["content"].(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(c) == ""
	case []any:
		for _, p := range c {
			pm, _ := p.(map[string]any)
			if t, _ := pm["text"].(string); pm == nil || pm["type"] != "text" || strings.TrimSpace(t) != "" {
				return false
			}
		}
		return true
	case []map[string]any:
		for _, pm := range c {
			if t, _ := pm["text"].(string); pm["type"] != "text" || strings.TrimSpace(t) != "" {
				return false
			}
		}
		return true
	}
	return false
}

// withoutSilentAssistants leaves out of a Chat request's messages every
// assistant turn that says nothing (silentAssistant), and joins the user
// messages it stood between into one, as toolAsUser joins: some models'
// chat templates turn away two user messages in a row. Nothing of the cut
// turn reaches the model, as nothing of it reached the user. Every
// strict-template rule stays kept: a tool message still follows the turn
// with its call, and a tool message followed by the user's is what an
// agent sends whenever the user writes after a tool result. It reports
// whether it changed anything; the messages are edited in place.
func withoutSilentAssistants(msgs []map[string]any) ([]map[string]any, bool) {
	if !slices.ContainsFunc(msgs, silentAssistant) {
		return msgs, false
	}
	out := make([]map[string]any, 0, len(msgs))
	dropped := false
	own := -1 // the message of out that is a copy joined onto already
	var said growing
	for _, m := range msgs {
		if silentAssistant(m) {
			dropped = true
			continue
		}
		if n := len(out); dropped && n > 0 && m["role"] == "user" && out[n-1]["role"] == "user" {
			if joined, ok := joinedUserContent(out[n-1]["content"], m["content"], &said, own == n-1); ok {
				if own != n-1 {
					own, out[n-1] = n-1, maps.Clone(out[n-1])
				}
				out[n-1]["content"] = joined
				continue
			}
		}
		dropped = false
		out = append(out, m)
	}
	return out, true
}

// joinedUserContent is two user messages' content as one: two texts with a
// blank line between them, else the parts of the first and then the
// second's, a text becoming a text part. said is where the texts are
// joined; own says that a was made here, so its parts may be added to where
// they are.
func joinedUserContent(a, b any, said *growing, own bool) (any, bool) {
	as, aText := a.(string)
	bs, bText := b.(string)
	if aText && bText {
		return said.add(as, "\n\n", bs), true
	}
	parts := func(c any) ([]any, bool) {
		switch c := c.(type) {
		case string:
			if strings.TrimSpace(c) == "" {
				return nil, true
			}
			return []any{map[string]any{"type": "text", "text": c}}, true
		case []any:
			return c, true
		case []map[string]any:
			out := make([]any, len(c))
			for i, p := range c {
				out[i] = p
			}
			return out, true
		}
		return nil, false
	}
	ap, aok := parts(a)
	bp, bok := parts(b)
	if !aok || !bok {
		return nil, false
	}
	if !own {
		ap = slices.Clip(ap)
	}
	return append(ap, bp...), true
}

// aiStudioHost is Google AI Studio's Gemini API, whose OpenAI-compatible
// endpoint gives the model's thoughts only when asked for them.
const aiStudioHost = "generativelanguage.googleapis.com"

// geminiCompat reports whether a Chat upstream at host serving model is
// Gemini's OpenAI-compatible API: AI Studio's own, or for a Gemini model a
// proxy on this machine or the LAN, which is most often one in front of it
// (X @saoyan25's). A relay elsewhere is not assumed to pass thinking_config
// on, or to take it.
func geminiCompat(host, model string) bool {
	if host == aiStudioHost {
		return true
	}
	if !strings.Contains(strings.ToLower(model), "gemini") {
		return false
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

// thinkingEffort moves the level the new Kimi Code (2.x) asks a Chat
// request for, inside its thinking switch ({"type":"enabled","effort":
// "high"}, #333), to reasoning_effort: where kimi-cli put it, beside
// thinking's type, and where the gateway and every other Chat API read it.
// A request that says reasoning_effort itself is left as it is.
func thinkingEffort(body []byte) []byte {
	if !bodyHas(body, `"effort"`) {
		return body
	}
	var v struct {
		ReasoningEffort *string        `json:"reasoning_effort"`
		Thinking        map[string]any `json:"thinking"`
	}
	if decodeJSON(body, &v) != nil || v.ReasoningEffort != nil {
		return body
	}
	effort, _ := v.Thinking["effort"].(string)
	if effort == "" {
		return body
	}
	delete(v.Thinking, "effort")
	return withFields(body, map[string]any{"reasoning_effort": effort, "thinking": v.Thinking})
}

// cacheKeyCamel names OpenCode 1's camelCase promptCacheKey, which it
// writes into a Chat body when its provider sets setCacheKey (#5468), as
// the prompt_cache_key every Chat API reads: a key of the request's own,
// for every route, and no field an upstream doesn't know. A
// prompt_cache_key the body has already is the one kept.
func cacheKeyCamel(body []byte) []byte {
	if !bodyHas(body, `"promptCacheKey"`) {
		return body
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil {
		return body
	}
	key, ok := m["promptCacheKey"]
	if !ok {
		return body
	}
	delete(m, "promptCacheKey")
	if _, has := m["prompt_cache_key"]; !has && key != nil {
		m["prompt_cache_key"] = key
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false) // <, > and & as the agent wrote them
	if enc.Encode(m) != nil {
		return body
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}

// thinkingConfigRefused is Gemini's thinking_config as unfit remembers a
// model on a provider that refused it: per model so a local multi-backend
// router (OmniRoute, #7821) keeps asking its real Gemini routes for thoughts
// after one backend such as Poe turns google away.
func thinkingConfigRefused(model string) string { return "thinking_config\x00" + model }

// googleFieldsRefused is unfit's note that a Gemini-looking route's backend
// takes no google field at all (Poe's "does not support these request
// fields: google", #7821): it isn't Gemini's API, so its tool calls go
// without the thought signatures Gemini reads from extra_content.google,
// which the same backend turns away or fails on after a tool round
// (#7935). Per model, as thinkingConfigRefused is. A refusal of
// thinking_config alone (extra_body, thinking) isn't this: a proxy in
// front of Gemini that won't take one still needs the signatures, which
// Gemini 3 turns a tool round away without.
func googleFieldsRefused(model string) string { return "google\x00" + model }

// refusesGoogleFields recognizes an upstream turning a request away for a
// field named google, the way Poe refuses Gemini's fields behind a local
// router (#7821, #7935). Google's own API never says it has no google
// field.
func refusesGoogleFields(status int, body []byte) bool {
	if !badRequest(status) {
		return false
	}
	var fault any
	if decodeJSON(body, &fault) != nil {
		fault = string(body)
	}
	return unsupportedOptionalField(fault, "google")
}

// gemini3Levels are the levels Gemini 3 thinks at, of which a model may
// take only some (gemini-3.8-flash has no minimal): those it is asked at
// where its own aren't known.
var gemini3Levels = []string{"minimal", "low", "medium", "high"}

// gemini4Levels are the levels Gemini 4 and later think at where a model's
// own aren't known (Google's thinking reference lists MINIMAL, LOW, MEDIUM,
// HIGH, XHIGH).
var gemini4Levels = []string{"minimal", "low", "medium", "high", "xhigh"}

// geminiLevelRefused is Gemini turning away a thinking level the model
// hasn't, which names thinking but isn't thinking_config turned away
// (refusesThinkingConfig): gemini-3.8-flash's 400 "Thinking level MINIMAL
// is not supported for this model. Please retry with other thinking level."
// at AI Studio's OpenAI-compatible API, and "Thinking level is unsupported:
// THINKING_LEVEL_MINIMAL" at Vertex AI's, for reasoning_effort minimal and
// thinking_level minimal alike; and gemini-3.1-pro-preview's
// "thinking_level MINIMAL is not supported by this model" at its
// generateContent.
var geminiLevelRefused = lazyre.New(`(?i)thinking[ _]level\W+(?:(minimal|low|medium|high|xhigh)\W+is not supported|is unsupported\W+thinking_level_(minimal|low|medium|high|xhigh))`)

// geminiRefusedLevel is the thinking level Gemini turned away in body
// (geminiLevelRefused), or "".
func geminiRefusedLevel(body []byte) string {
	m := geminiLevelRefused.FindSubmatch(body)
	if m == nil {
		return ""
	}
	return strings.ToLower(string(m[1]) + string(m[2]))
}

// refusesThinkingConfig recognizes an upstream turning a request away for
// the thinking_config it was sent, by its error naming it — or refusing the
// unwrapped top-level google field when a local router forwarded extra_body's
// contents to a backend that doesn't know it (#7821).
func refusesThinkingConfig(status int, body []byte) bool {
	if !badRequest(status) {
		return false
	}
	b := bytes.ToLower(body)
	if bodyHas(b, "extra_body") || bodyHas(b, "thinking") || bodyHas(b, "include_thoughts") {
		return true
	}
	var fault any
	if decodeJSON(body, &fault) != nil {
		fault = string(body)
	}
	return unsupportedOptionalField(fault, "google")
}

// aiStudioThinking is the thinking_config asking Gemini for its thoughts at
// the effort the client asked, for a client that asked to see them: a level
// for Gemini 3 and later (xhigh from Gemini 4, matching generateContent's
// thinkingConfig), a budget for 2.x (the steps Google maps reasoning_effort
// to).
func aiStudioThinking(r *Request, model string) map[string]any {
	if !r.Thinking || r.ThinkOff || r.Effort == "none" {
		return nil
	}
	tc := map[string]any{"include_thoughts": true}
	m := strings.ToLower(model)
	level := r.Effort
	switch level {
	case "xhigh", "max":
		if geminiGeneration(m) >= 4 {
			level = "xhigh"
		} else {
			level = "high"
		}
	case "minimal", "low", "medium", "high":
	default:
		return tc // the model's own
	}
	if strings.Contains(m, "gemini-2") {
		tc["thinking_budget"] = map[string]int{"minimal": 1024, "low": 1024, "medium": 8192, "high": 24576}[level]
	} else {
		tc["thinking_level"] = level
	}
	return tc
}

// creditMost is the most credits one request is believed to have cost: a
// figure past it is none a plan has, and a sum of two such is no number,
// which the Usage page's answer can't be written with.
const creditMost = 1e12

type cUsage struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	TotalTokens         int `json:"total_tokens"`
	PromptTokensDetails *struct {
		CachedTokens     int `json:"cached_tokens"`
		CacheWriteTokens int `json:"cache_write_tokens"` // OpenRouter's
	} `json:"prompt_tokens_details,omitempty"`
	CompletionTokensDetails *struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details,omitempty"`
	// ReasoningTokens is Copilot's count of them, at the top of its usage
	// beside completion_tokens, which counts them too (probed live on
	// gemini-4-hydrogen: "completion_tokens":88, "reasoning_tokens":48)
	ReasoningTokens int `json:"reasoning_tokens"`
	// what others say was read from their cache, when prompt_tokens_details
	// doesn't: DeepSeek's hits, Moonshot's cached_tokens, Mistral's
	// num_cached_tokens (its older top-level count, which its API still
	// sends beside or instead of prompt_tokens_details, counted in
	// prompt_tokens as OpenAI's is), and Anthropic's own names from relays
	// in front of Claude
	PromptCacheHitTokens     int `json:"prompt_cache_hit_tokens"`
	CachedTokens             int `json:"cached_tokens"`
	NumCachedTokens          int `json:"num_cached_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	// Credit is what WorkBuddy says the request cost in its plan's credits
	Credit *float64 `json:"credit"`
	// Quota is the quota WorkBuddy says it counted the request against;
	// its model is Usage.Counted (quotaModel). Raw, so a quota of another
	// shape spoils none of the counts above. It is read, never told.
	Quota json.RawMessage `json:"quota,omitempty"`
	// what a plugin's step or multi-call turn collected of earlier calls
	// (the Cursor plugin's usage events that showed late, yetone/magpie#1053):
	// billed with the step and told apart as magpie_deferred (billable,
	// never context, #9584), never added to prompt_tokens, which a client
	// reads as how full its context is
	MagpieDeferred *cCounts `json:"magpie_deferred,omitempty"`
	// MagpieEstimated: how much of prompt_tokens and completion_tokens
	// above a plugin estimated, because its vendor gave no count for the
	// step yet (the Cursor plugin's tool steps with its "Estimate tool
	// steps" option, plugins#1615): told to the client, which reads
	// prompt_tokens as how full its context is, and never booked, as the
	// vendor's real count comes later as a step's magpie_deferred.
	// Another magpie names the cache in it too, for a plugin whose
	// estimate has one (aUsage's Estimated). chat() leaves it out: only
	// another magpie is told (usage_marks.go)
	MagpieEstimated *cCounts `json:"magpie_estimated,omitempty"`
	// MagpieCacheUnknown: a plugin's usage saying its vendor gave no cache
	// counts, as aUsage's CacheUnknown, so the zero is not a miss: Trae's
	// token_usage naming no cache field (yetone/magpie#3991, #3979).
	// chat() leaves it out: only another magpie is told
	// (usage_marks.go).
	MagpieCacheUnknown bool `json:"magpie_cache_unknown"`
	// MagpieSearches: how many web searches a plugin's vendor ran inside
	// this reply (the Cursor plugin's web_search_tool_call completions,
	// #9584). Read into Usage.searches and searchTally, and told on every
	// Chat reply under the same name (chat(); a relayed one as it came,
	// toldSearches): for billing only, never context, left out at zero.
	MagpieSearches int `json:"magpie_searches"`
}

// cCounts is a private count of a reply's tokens in Chat's names (cUsage's
// MagpieDeferred and MagpieEstimated): prompt_tokens takes in the cache.
type cCounts struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	CachedTokens     int `json:"cached_tokens"`
	CacheWriteTokens int `json:"cache_write_tokens"`
}

// usage is c as magpie counts, nil when it counts nothing.
func (c *cCounts) usage() *Usage {
	if c == nil || c.PromptTokens+c.CompletionTokens <= 0 {
		return nil
	}
	return &Usage{Input: max(c.PromptTokens-c.CachedTokens-c.CacheWriteTokens, 0), Output: max(c.CompletionTokens, 0),
		CacheRead: max(c.CachedTokens, 0), CacheWrite: max(c.CacheWriteTokens, 0)}
}

// chatCounts is u in Chat's names, nil when it counts nothing.
func (u *Usage) chatCounts() *cCounts {
	if u == nil || u.prompt()+u.Output <= 0 {
		return nil
	}
	return &cCounts{PromptTokens: u.prompt(), CompletionTokens: u.Output, CachedTokens: u.CacheRead, CacheWriteTokens: u.CacheWrite}
}

func (u cUsage) usage() Usage {
	out, _ := u.counted()
	return out
}

// counted is the usage, and whether prompt_tokens took in what was read
// from the cache and written to it (OpenAI's way, and every other's but
// a relay's in Anthropic's names that counts less than its cache).
func (u cUsage) counted() (Usage, bool) {
	out := Usage{Output: u.CompletionTokens, cacheUnknown: u.MagpieCacheUnknown, searches: max(u.MagpieSearches, 0)}
	if d := u.PromptTokensDetails; d != nil {
		out.CacheRead, out.CacheWrite = d.CachedTokens, d.CacheWriteTokens
	}
	for _, n := range []int{u.PromptCacheHitTokens, u.CachedTokens, u.NumCachedTokens} {
		if out.CacheRead == 0 {
			out.CacheRead = n
		}
	}
	whole := true // prompt_tokens counts what was cached too, as OpenAI's does
	if out.CacheRead == 0 && out.CacheWrite == 0 {
		out.CacheRead, out.CacheWrite = u.CacheReadInputTokens, u.CacheCreationInputTokens
		// Anthropic's names, and less than they come to: counted as
		// Anthropic counts, only what was neither read nor written
		whole = u.PromptTokens >= out.CacheRead+out.CacheWrite
	}
	out.Input = u.PromptTokens
	if whole {
		out.Input = max(u.PromptTokens-out.CacheRead-out.CacheWrite, 0)
	}
	if u.CompletionTokensDetails != nil {
		out.Reasoning = u.CompletionTokensDetails.ReasoningTokens
	}
	if out.Reasoning == 0 {
		out.Reasoning = u.ReasoningTokens
	}
	if c := u.Credit; c != nil && *c >= 0 && *c <= creditMost {
		out.Credits = c
	}
	out.Counted = quotaModel(u.Quota)
	out.Deferred, out.Estimated = u.MagpieDeferred.usage(), u.MagpieEstimated.usage()
	return out, whole
}

// streamed is a chunk's usage as the reply's so far: a stream that counts
// its prompt on more than one chunk tells it once (promptCount).
func (u cUsage) streamed(p *promptCount) Usage {
	out, whole := u.counted()
	if !whole {
		return out
	}
	return p.fit(out, u.PromptTokens)
}

func (u Usage) chat() map[string]any {
	in := u.prompt()
	out := map[string]any{"prompt_tokens": in, "completion_tokens": u.Output, "total_tokens": in + u.Output,
		"prompt_tokens_details":     map[string]any{"cached_tokens": u.CacheRead, "cache_write_tokens": u.CacheWrite},
		"completion_tokens_details": map[string]any{"reasoning_tokens": u.Reasoning}}
	if d := u.Deferred; d != nil && d.prompt()+d.Output > 0 {
		out["magpie_deferred"] = map[string]any{"prompt_tokens": d.prompt(), "completion_tokens": d.Output,
			"cached_tokens": d.CacheRead, "cache_write_tokens": d.CacheWrite}
	}
	if u.marked {
		if e := u.Estimated.chatCounts(); e != nil {
			out["magpie_estimated"] = e
		}
		if u.cacheUnknown {
			out["magpie_cache_unknown"] = true
		}
	}
	// the web searches that ran in this reply (Usage.searches, page
	// fetches not among them), which Chat has no field of its own for:
	// told as magpie_searches, the name a plugin's relayed reply carries
	// (#9584), for billing only, never context, left out at zero
	if u.searches > 0 {
		out["magpie_searches"] = u.searches
	}
	return out
}

// chatDecoder turns a Chat Completions stream into events. Tool calls come
// as indexed fragments; it tracks which one is open.
//
// Events give a call's arguments to the call started last, but Chat may
// send the fragments of several calls by turns (index 0, 1, 0, 1…): read
// as one call after another, two calls came out as six, the last four
// with no name and pieces of the arguments (mysterious_dove). So the open
// call streams as it comes, and a call that starts while the open one's
// arguments aren't yet whole JSON is held, by its index, and given whole,
// in index order, when the reply ends.
type chatDecoder struct {
	started   bool
	tool      int       // index of the open tool call, -1 for none
	toolID    string    // id of the open tool call, as some relays repeat it on every fragment
	toolName  string    // and its name
	toolWhole jsonWhole // where the open call's arguments stand in their JSON
	toolDone  bool      // they are whole JSON: a call that starts now comes after it
	held      []*heldCall
	heldAt    map[int]*heldCall // the last call held at each index
	choice    string            // index of the first choice seen; an empty string means none yet
	prompt    promptCount
	// Gemini's OpenAI-compatible API, asked for thoughts, may give them
	// in the text as a leading <thought>…</thought>, and MiniMax's Chat
	// API (#1267), like the open models served without a reasoning
	// parser, as a leading <think>…</think>: lead holds the text while it
	// could still be such a tag's start, thought is being inside one, and
	// thoughtClose is the tag that ends it
	lead         string
	leads        growing // where lead is joined
	leadBlank    int     // how much of lead, from its front, is white space
	thought      bool
	thoughtClose string
	// code is where the thinking is in Markdown code, where a close tag is
	// an example written out, not the close (#2634: "使用 `<think>…</think>`
	// 标签" cut the reply at the example's close)
	code mdCode
	past bool // the reply's text has begun; no tag is looked for now
	// trim is a thinking block just closed: the line breaks after its
	// close are left out of the answer, in whatever chunk they come
	trim bool
}

// runMost is the longest run of backticks or tildes held back to see where
// it ends.
const runMost = 64 << 10

// leadSpace is the white space a leading block of thinking may come
// after: a relay writing Windows line ends puts "\r\n" before its <think>
// (grok2api_python's grok-3-search: "\r\n<think>…</think>\r\n").
const leadSpace = " \t\r\n"

// thoughtTags are the tags a leading block of thinking comes between in a
// Chat reply's text, by its opening tag.
var thoughtTags = map[string]string{"<thought>": "</thought>", "<thinking>": "</thinking>", "<think>": "</think>"}

// text sends a piece of the reply's text, a leading <thought>, <thinking> or
// <think> block of it as thinking.
func (d *chatDecoder) text(s string, emit func(Event)) {
	if !d.past && !d.thought {
		d.lead = d.leads.add(d.lead, "", s)
		lead := strings.TrimLeft(d.lead[d.leadBlank:], leadSpace)
		d.leadBlank = len(d.lead) - len(lead)
		for open := range thoughtTags {
			if len(lead) < len(open) && strings.HasPrefix(open, lead) {
				return
			}
		}
		open := ""
		for o := range thoughtTags {
			if strings.HasPrefix(lead, o) {
				open = o
			}
		}
		if open == "" {
			d.past = true
			s, d.lead = d.lead, ""
			emit(Event{Kind: KText, Text: s})
			return
		}
		s, d.lead, d.thought, d.thoughtClose = strings.TrimPrefix(lead, open), "", true, thoughtTags[open]
	}
	thoughtClose := d.thoughtClose
	if d.thought {
		// a run of markers without an end isn't waited for
		run := len(d.lead) > runMost
		s = d.lead + s
		d.lead = ""
		if i, keep := d.code.find(s, thoughtClose, run); i >= 0 {
			if i > 0 {
				emit(Event{Kind: KThink, Text: s[:i]})
			}
			d.thought, d.past, d.trim = false, true, true
			s = s[i+len(thoughtClose):]
		} else {
			// the end of it may be the close tag, or a run of backticks,
			// begun
			if t := s[:len(s)-keep]; t != "" {
				emit(Event{Kind: KThink, Text: t})
			}
			d.lead = s[len(s)-keep:]
			return
		}
	}
	if d.trim {
		if s = strings.TrimLeft(s, "\r\n"); s != "" {
			d.trim = false
		}
	}
	if s != "" {
		emit(Event{Kind: KText, Text: s})
	}
}

// mdCode follows whether text read piece by piece is in Markdown code: an
// inline span, taken to end with its line, or a fenced block of backticks
// or tildes (~~~, which only a run of tildes closes; plugins#2866).
type mdCode struct {
	span    int  // the backticks the open inline span began with; 0 for none
	fence   int  // the markers the open fenced block began with; 0 for none
	fenceCh byte // the open fenced block's marker, '`' or '~'
	mid     bool // past the line's leading spaces
}

// find gives where close is first outside code in s, read on from the
// pieces before, or -1 and how many bytes at the end of s are held back
// for the next piece: a close tag or a run of fence markers that may go
// on there. Unless last, that is; then nothing is held. A tilde is code
// only as a fence at a line's start; it never opens an inline span.
// Keep the think-tags middleware's findClose the same.
func (m *mdCode) find(s, close string, last bool) (at, hold int) {
	for j := 0; j < len(s); {
		switch c := s[j]; {
		case c == '`' || c == '~' && !m.mid && m.span == 0:
			k := j
			for k < len(s) && s[k] == c {
				k++
			}
			if k == len(s) && !last {
				return -1, len(s) - j
			}
			switch n := k - j; {
			case m.fence > 0:
				if !m.mid && c == m.fenceCh && n >= m.fence {
					m.fence, m.fenceCh = 0, 0
				}
			case m.span > 0:
				if c == '`' && n == m.span {
					m.span = 0
				}
			case !m.mid && n >= 3:
				m.fence, m.fenceCh = n, c
			case c == '`':
				m.span = n
			}
			m.mid = true
			j = k
		case c == '\n':
			m.span, m.mid = 0, false
			j++
		case c == ' ' || c == '\t':
			j++
		case c == '<' && m.span == 0 && m.fence == 0:
			if strings.HasPrefix(s[j:], close) {
				return j, 0
			}
			if !last && strings.HasPrefix(close, s[j:]) {
				return -1, len(s) - j
			}
			m.mid = true
			j++
		default:
			m.mid = true
			j++
		}
	}
	return -1, 0
}

// afterThought is t without a leading thinking block (any of thoughtTags,
// as a streamed reply's is read), a whole reply's thinking where its API
// leaves it in the text; t when it has none. No opening tag is a prefix of
// another's whole tag, so at most one matches.
func afterThought(t string) string {
	lead := strings.TrimLeft(t, leadSpace)
	for open, end := range thoughtTags {
		rest, ok := strings.CutPrefix(lead, open)
		if !ok {
			continue
		}
		var m mdCode
		if i, _ := m.find(rest, end, true); i >= 0 {
			return strings.TrimSpace(rest[i+len(end):])
		}
		return t
	}
	return t
}

// markedThought sends a piece of text Gemini marked as a thought
// (extra_content.google.thought) as thinking. AI Studio's OpenAI-compatible
// API may still wrap it in <thought> tags, and mark only the chunk with the
// opening one: "<thought>…" marked, then "</thought>接下来我将调用 probe"
// not (#2098). The tags are read as text's are, so that the close is
// found in the unmarked chunk and left out of the answer; a marked chunk
// that could be no tag's start is thinking as it is.
func (d *chatDecoder) markedThought(s string, emit func(Event)) {
	if s == "" {
		return
	}
	tagged := d.thought || d.lead != ""
	if lead := strings.TrimLeft(s, leadSpace); !tagged && !d.past {
		tagged = lead == ""
		for open := range thoughtTags {
			tagged = tagged || strings.HasPrefix(lead, open) || strings.HasPrefix(open, lead)
		}
	}
	if !tagged {
		emit(Event{Kind: KThink, Text: s})
		return
	}
	d.text(s, func(ev Event) {
		if ev.Kind == KText {
			ev.Kind = KThink
		}
		emit(ev)
	})
}

// end gives back what text was held to see whether a tag began.
func (d *chatDecoder) end(emit func(Event)) {
	if d.lead == "" {
		return
	}
	k := KText
	if d.thought {
		k = KThink
	}
	emit(Event{Kind: k, Text: d.lead})
	d.lead, d.leadBlank = "", 0
}

func (d *chatDecoder) decode(data string, emit func(Event)) error {
	if strings.TrimSpace(data) == "[DONE]" {
		d.giveHeld(emit)
		return nil
	}
	if d.started {
		if p, ok := chatDeltaInPlace(data); ok {
			d.piece(p, emit)
			return d.heldMany()
		}
	}
	if err := d.decodeWhole(data, emit); err != nil {
		return err
	}
	return d.heldMany()
}

// heldMany is the error of a reply holding more calls than one has: a call
// held is no event yet, so replyKept hasn't counted it.
func (d *chatDecoder) heldMany() error {
	if len(d.held) > placesMost {
		return errPlacesTooMany()
	}
	return nil
}

// decodeWhole is decode by decoding the chunk whole.
func (d *chatDecoder) decodeWhole(data string, emit func(Event)) error {
	var ch struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Choices []struct {
			Index json.RawMessage `json:"index"`
			Delta struct {
				Content          json.RawMessage `json:"content"`
				ReasoningContent string          `json:"reasoning_content"`
				Reasoning        string          `json:"reasoning"`
				ReasoningText    string          `json:"reasoning_text"`
				ToolCalls        []cToolCall     `json:"tool_calls"`
				// Vertex AI's OpenAI-compatible API marks a chunk of
				// Gemini's thoughts here, the thought its content
				ExtraContent struct {
					Google struct {
						Thought bool `json:"thought"`
					} `json:"google"`
				} `json:"extra_content"`
			} `json:"delta"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage        *cUsage `json:"usage"`
		MagpieSearch *struct {
			Query string `json:"query"`
			Hits  []Hit  `json:"hits"`
		} `json:"magpie_search"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := decodeJSON([]byte(data), &ch); err != nil {
		// an error in a shape of its own, {"error":"…"}, is still the
		// reply's end, not a chunk to pass over (#1933)
		if e, ok := carriedError(data); ok {
			emit(e)
		}
		return nil
	}
	if ch.Error != nil {
		code, status, said := filterRefused(data)
		if status == 0 {
			// its code and words, not its message alone (#9421)
			status = eventStatus(data)
		}
		emit(Event{Kind: KError, Text: provider.SaidTyped(cmp.Or(ch.Error.Message, streamErrorText(data)), []byte(data)), Code: code, Status: status, Said: said,
			Resets: saidResets(data, time.Now()), VendorCode: streamErrorCode(data, code), ErrType: streamErrType(data)})
		return nil
	}
	if !d.started {
		d.started, d.tool = true, -1
		// most streams count the prompt only at their end, but one that
		// counts it on its first chunk tells it at the start, as
		// Anthropic's message_start does (#1887)
		var prompt Usage
		if ch.Usage != nil && ch.Usage.PromptTokens > 0 {
			u := ch.Usage.streamed(&d.prompt)
			prompt = Usage{Input: u.Input, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, Estimated: u.Estimated}
		}
		emit(Event{Kind: KStart, MsgID: ch.ID, Model: ch.Model, Usage: prompt})
	}
	if ch.MagpieSearch != nil {
		var hits []Hit
		for _, h := range ch.MagpieSearch.Hits {
			if h.URL != "" {
				hits = append(hits, h)
			}
		}
		q := strings.TrimSpace(ch.MagpieSearch.Query)
		if q != "" || len(hits) > 0 {
			d.end(emit)
			emit(Event{Kind: KSearch, Text: q, Hits: hits})
		}
	}
	for _, c := range ch.Choices {
		// Translation has one reply: lock onto the first readable choice
		// index. A missing, null, or malformed index says nothing about
		// which choice this chunk belongs to, so it cannot select or reject
		// one. Passthrough still relays every choice unchanged.
		if !d.ours(c.Index) {
			continue
		}
		// Some relays send the same thought under both names; one is enough.
		t := c.Delta.ReasoningContent
		if t == "" {
			t = c.Delta.Reasoning
		}
		if t == "" {
			t = c.Delta.ReasoningText
		}
		// Mistral's content may be typed parts, its thinking among them
		// (#483): a chunk that couldn't be read as a string lost both
		var content string
		if text, think, ok := partsText(c.Delta.Content); ok {
			t += think
			content = text
		} else {
			decodeJSON(c.Delta.Content, &content)
		}
		if c.Delta.ExtraContent.Google.Thought {
			d.said(t, "", emit)
			d.markedThought(content, emit)
		} else {
			d.said(t, content, emit)
		}
		if len(c.Delta.ToolCalls) > 0 {
			d.end(emit)
		}
		for i, tc := range c.Delta.ToolCalls {
			idx := i
			if tc.Index != nil {
				idx = *tc.Index
			}
			d.toolCall(idx, tc, emit)
		}
		if c.FinishReason != "" {
			d.end(emit)
			d.giveHeld(emit)
			emit(Event{Kind: KStop, Stop: stopFromChat(c.FinishReason)})
		}
	}
	if ch.Usage != nil && (ch.Usage.PromptTokens > 0 || ch.Usage.CompletionTokens > 0 || ch.Usage.MagpieDeferred != nil || ch.Usage.Credit != nil || ch.Usage.MagpieSearches > 0) {
		emit(Event{Kind: KUsage, Usage: ch.Usage.streamed(&d.prompt)})
	}
	return nil
}

// ours is whether a choice of this index is the reply's: translation has
// one reply, the first readable choice index. A missing, null, or
// malformed index says nothing about which choice a chunk belongs to, so
// it cannot select or reject one.
func (d *chatDecoder) ours(index json.RawMessage) bool {
	if i, ok := chatChoiceIndex(index); ok {
		if d.choice == "" {
			d.choice = i
		} else if i != d.choice {
			return false
		}
	}
	return true
}

// said gives a choice's reasoning, then its text.
func (d *chatDecoder) said(think, text string, emit func(Event)) {
	if think != "" {
		emit(Event{Kind: KThink, Text: think})
		if !d.thought && d.lead == "" {
			// a reply whose thinking has a field of its own doesn't
			// also give it in its text: a <think> there is the
			// model's words (#2634)
			d.past = true
		}
	}
	if text != "" {
		d.text(text, emit)
	}
}

// piece is a chunk chatDeltaInPlace read: one choice of reasoning or
// text, or a piece of a call's arguments, no finish; given as
// decodeWhole gives it.
func (d *chatDecoder) piece(p chatPiece, emit func(Event)) {
	if !d.ours(p.index) {
		return
	}
	d.said(p.think, p.text, emit)
	if p.call {
		d.end(emit)
		var tc cToolCall
		tc.Function.Arguments = p.callArgs
		d.toolCall(p.callAt, tc, emit)
	}
}

// heldCall is a tool call held back: until the reply ends when its
// fragments came by turns with another's, or until a fragment names it
// when it began without a name.
type heldCall struct {
	index int
	id    string // the id the upstream gave
	sig   string // Gemini's signature on it
	name  string
	args  strings.Builder
}

// toolCall reads one fragment of a tool call, the call at index idx. A
// fragment carrying the id its call already goes by (some relays repeat it
// on every fragment, where the spec sends it only on the first) or none
// continues the latest call of its index; a new id or a new index starts
// the next one.
//
// A call may begin with its id alone and be named by a later fragment
// (#11235). It is held till then, since the client is told a call's name
// as it starts, and streams on from there; one never named goes out when
// the reply ends, for namelessEncoder to leave out.
func (d *chatDecoder) toolCall(idx int, tc cToolCall, emit func(Event)) {
	args := tc.Function.Arguments
	newID := func(id string) bool { return tc.ID != "" && tc.ID != id }
	// looked up, not looked for: a fragment that begins a call read every
	// call held before it, and a reply may begin a million
	if h := d.heldAt[idx]; h != nil {
		unnamed := h.name == ""
		if !newID(h.id) || unnamed && h.id == "" {
			h.args.WriteString(args)
			if unnamed {
				h.id = cmp.Or(h.id, tc.ID)
				h.sig = cmp.Or(h.sig, googleSignature(tc.ExtraContent))
				h.name = tc.Function.Name
				if h.name != "" && len(d.held) == 1 && (d.tool < 0 || d.toolDone) {
					d.held, d.heldAt = nil, nil
					d.open(h, emit)
				}
			}
			return
		}
	}
	if d.tool >= 0 && idx == d.tool && !newID(d.toolID) {
		d.toolArgs(args, emit)
		return
	}
	// the open call's id and name again at another index, while its
	// arguments are still coming and no call is held: the same call. The
	// Devin plugin opens an index for each of Devin's frames that names the
	// tool, under the id Devin gave it; read as a second call it was held
	// to the reply's end, and the agent's input stopped mid-call. Said in
	// the log, in words that name nothing of the call, so how often it
	// comes can be counted
	if d.tool >= 0 && !d.toolDone && len(d.held) == 0 && tc.ID != "" && tc.ID == d.toolID && tc.Function.Name == d.toolName {
		log.Printf("chat: a tool call's id and name came again at another index before its arguments were whole; read as the same call")
		d.tool = idx
		d.toolArgs(args, emit)
		return
	}
	h := &heldCall{index: idx, id: tc.ID, sig: googleSignature(tc.ExtraContent), name: tc.Function.Name}
	h.args.WriteString(args)
	if h.name == "" || len(d.held) > 0 || d.tool >= 0 && !d.toolDone {
		if d.heldAt == nil {
			d.heldAt = map[int]*heldCall{}
		}
		d.held, d.heldAt[idx] = append(d.held, h), h
		return
	}
	d.open(h, emit)
}

// open starts a call the client is given as it comes.
func (d *chatDecoder) open(h *heldCall, emit func(Event)) {
	d.tool, d.toolID, d.toolName, d.toolWhole, d.toolDone = h.index, h.id, h.name, jsonWhole{}, false
	emit(Event{Kind: KToolStart, ID: h.sent(), Name: h.name})
	d.toolArgs(h.args.String(), emit)
}

// sent is the id the client is given: a call Gemini signed goes with an id
// carrying the signature, which comes back with it.
func (h *heldCall) sent() string { return signedID(h.id, h.sig) }

// toolArgs gives a piece of the open call's arguments.
func (d *chatDecoder) toolArgs(args string, emit func(Event)) {
	if args == "" {
		return
	}
	d.toolDone = d.toolWhole.feed(args)
	emit(Event{Kind: KToolArgs, Text: args})
}

// giveHeld gives the calls held, each whole, in index order.
func (d *chatDecoder) giveHeld(emit func(Event)) {
	if len(d.held) == 0 {
		return
	}
	slices.SortStableFunc(d.held, func(a, b *heldCall) int { return a.index - b.index })
	for _, h := range d.held {
		emit(Event{Kind: KToolStart, ID: h.sent(), Name: h.name})
		if h.args.Len() > 0 {
			emit(Event{Kind: KToolArgs, Text: h.args.String()})
		}
	}
	d.held, d.heldAt = nil, nil
	d.tool, d.toolID, d.toolName, d.toolWhole, d.toolDone = -1, "", "", jsonWhole{}, false
}

// chatChoiceIndex accepts numeric indexes and numeric strings without
// changing how a missing or unreadable index is handled. JSON numbers such
// as 1.0 and 1 are the same choice.
func chatChoiceIndex(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", false
	}
	// nearly every chunk says 0: a lone digit is its own index, where
	// the decodes below made an error, a number and a string of it on
	// every chunk of a reply
	if len(raw) == 1 && raw[0] >= '0' && raw[0] <= '9' {
		return string(raw), true // one byte: a static string, no allocation
	}
	var text string
	if decodeJSON(raw, &text) == nil {
		raw = json.RawMessage(text)
	}
	var n json.Number
	if decodeJSON(raw, &n) != nil {
		return "", false
	}
	index, err := n.Int64()
	if err != nil {
		var f float64
		if decodeJSON(raw, &f) != nil || f < 0 || f != float64(int64(f)) {
			return "", false
		}
		index = int64(f)
	}
	if index < 0 {
		return "", false
	}
	return fmt.Sprint(index), true
}

func stopFromChat(s string) string {
	switch s {
	case "length":
		return "length"
	case "tool_calls", "function_call":
		return "tool"
	case "content_filter", "content-filter", "sensitive": // "sensitive": Zhipu's filter
		return "filter"
	}
	return "stop"
}

func stopToChat(s string) string {
	switch s {
	case "length":
		return "length"
	case "tool":
		return "tool_calls"
	case "filter":
		return "content_filter"
	}
	return "stop"
}

// chatEncoder writes events as a Chat Completions stream.
type chatEncoder struct {
	w       *sseWriter
	model   string
	id      string
	created int64
	started bool
	tool    int
	sigs    int // reasoning_details entries given
	col     collector
	// named are the request's custom tools, whose calls are given their
	// input as arguments (chat_custom_tool.go), and custom the open
	// call's to one
	named  map[string]nsTool
	custom chatCustomArgs
	marked bool // Request.marked
	// out is the array each delta's chunk is written in, again for the
	// next: what it is written to copies what it keeps, as a Writer does
	out []byte
}

func (e *chatEncoder) chunk(delta map[string]any, finish any, usage any) {
	choices := []map[string]any{}
	if delta != nil || finish != nil {
		if delta == nil {
			delta = map[string]any{}
		}
		choices = append(choices, map[string]any{"index": 0, "delta": delta, "finish_reason": finish})
	}
	e.w.event("", map[string]any{"id": e.id, "object": "chat.completion.chunk", "created": e.created,
		"model": e.w.modelName(e.model), "choices": choices, "usage": usage})
}

// deltaChunk writes the chunk chunk writes for a delta of one string,
// byte for byte: the reply's text, its reasoning (lead, the delta up to
// the string), or a call's arguments (tool, its index; -1 for the other
// two). These are nearly every event of a translated stream, and each was
// a map in a slice in a map, marshalled through reflection: ~30
// allocations an event, two thirds of what a long reply translated to
// Chat allocated.
func (e *chatEncoder) deltaChunk(lead, text string, tool int) {
	const head = `data: {"choices":[{"delta":`
	const mid = `,"finish_reason":null,"index":0}],"created":`
	const tail = `,"object":"chat.completion.chunk","usage":null}` + "\n\n"
	model := e.w.modelName(e.model)
	b := slices.Grow(e.out[:0], len(head)+len(lead)+jsonStringSize(text)+len(mid)+20+
		len(`},"index":}]}`)+20+len(`,"id":`)+jsonStringSize(e.id)+len(`,"model":`)+jsonStringSize(model)+len(tail))
	b = append(b, head...)
	b = append(b, lead...)
	b = appendJSONString(b, text)
	if tool >= 0 {
		b = append(b, `},"index":`...)
		b = strconv.AppendInt(b, int64(tool), 10)
		b = append(b, `}]}`...)
	} else {
		b = append(b, '}')
	}
	b = append(b, mid...)
	b = strconv.AppendInt(b, e.created, 10)
	b = append(b, `,"id":`...)
	b = appendJSONString(b, e.id)
	b = append(b, `,"model":`...)
	b = appendJSONString(b, model)
	b = append(b, tail...)
	e.out = b
	e.w.raw(b)
}

func (e *chatEncoder) start(ev Event) {
	if e.started {
		return
	}
	e.started, e.tool = true, -1
	e.id, e.created = ev.MsgID, time.Now().Unix()
	if e.id == "" {
		e.id = "chatcmpl-" + newID()
	}
	if !strings.HasPrefix(e.id, "chatcmpl-") {
		e.id = "chatcmpl-" + e.id
	}
	if ev.Model != "" {
		e.model = ev.Model
	}
	e.chunk(map[string]any{"role": "assistant", "content": ""}, nil, nil)
}

func (e *chatEncoder) event(ev Event) {
	if ev.Kind != KStart && !e.started {
		e.start(Event{})
	}
	switch ev.Kind {
	case KStart:
		e.start(ev)
	case KText:
		if ev.Text != "" {
			e.deltaChunk(`{"content":`, ev.Text, -1)
		}
	case KThink:
		if ev.Text != "" {
			e.deltaChunk(`{"reasoning_content":`, ev.Text, -1)
		}
	case KTextSig:
		// Gemini's signature on its text, in reasoning_details for the
		// client to send back with the turn (textSigDetail)
		if ev.Text != "" {
			e.chunk(map[string]any{"reasoning_details": []any{textSigDetail(ev.Text, e.sigs)}}, nil, nil)
			e.sigs++
		}
	case KToolStart:
		e.endCustom()
		e.tool++
		e.custom.on = customTool(e.named, ev.Name)
		id := ev.ID
		if id == "" {
			id = "call_" + newID()
		}
		e.chunk(map[string]any{"tool_calls": []map[string]any{{"index": e.tool, "id": id, "type": "function",
			"function": map[string]any{"name": ev.Name, "arguments": ""}}}}, nil, nil)
	case KToolArgs:
		if e.tool >= 0 && ev.Text != "" {
			text := ev.Text
			if e.custom.on {
				// a custom tool's input, as it is read out of the
				// arguments
				if text = e.custom.feed(text); text == "" {
					break
				}
			}
			e.deltaChunk(`{"tool_calls":[{"function":{"arguments":`, text, e.tool)
		}
	case KError:
		e.custom = chatCustomArgs{}
		failed := map[string]any{"message": ev.Text, "type": streamErrorType(ev)}
		if code := cmp.Or(ev.Code, ev.VendorCode); code != "" {
			// preserve the upstream error type, including refusals, and
			// the vendor's own code for any other (#9421)
			failed["code"] = code
		}
		saidError(failed, ev.Said)
		resetsSaid(failed, ev.Resets)
		e.w.event("", map[string]any{"error": failed})
	}
	e.col.add(ev)
}

// keepalive is an SSE comment, as OpenAI-compatible servers keep a Chat
// Completions stream alive; its readers skip one.
func (e *chatEncoder) keepalive() { e.w.comment("keepalive") }

// endCustom gives the rest of the open custom tool call's input, which
// its arguments gave only once read whole.
func (e *chatEncoder) endCustom() {
	if !e.custom.on {
		return
	}
	if rest := e.custom.end(); rest != "" && e.tool >= 0 {
		e.deltaChunk(`{"tool_calls":[{"function":{"arguments":`, rest, e.tool)
	}
}

func (e *chatEncoder) finish() {
	if !e.started {
		e.start(Event{})
	}
	e.endCustom()
	res := e.col.finish()
	res.Usage.marked = e.marked
	e.chunk(nil, stopToChat(res.Stop), nil)
	e.chunk(nil, nil, res.Usage.chat())
	e.w.event("", "[DONE]")
}

// renderChat is the non-streaming reply; a call to one of named's
// custom tools is given its input as its arguments (chat_custom_tool.go).
func renderChat(res Result, model string, named map[string]nsTool) []byte {
	msg := map[string]any{"role": "assistant", "content": nil}
	var calls []map[string]any
	var said []string
	think := thoughtIn(res.Parts)
	var details []any
	for _, p := range res.Parts {
		switch p.Kind {
		case Text:
			if p.Signature != "" {
				// Gemini's signature on its text, in reasoning_details for
				// the client to send back with the turn (textSigDetail)
				details = append(details, textSigDetail(p.Signature, len(details)))
			}
			if p.Text == "" && p.Signature != "" {
				continue // only the signature
			}
			said = append(said, p.Text)
		case ToolCall:
			id := p.ID
			if id == "" {
				id = "call_" + newID()
			}
			args := argsString(p)
			if customTool(named, p.Name) {
				args = chatCustomCall(string(p.Args))
			}
			calls = append(calls, map[string]any{"id": id, "type": "function",
				"function": map[string]any{"name": p.Name, "arguments": args}})
		}
	}
	if len(said) > 0 {
		msg["content"] = strings.Join(said, "")
	}
	if len(calls) > 0 {
		msg["tool_calls"] = calls
	}
	if think != "" {
		msg["reasoning_content"] = think
	}
	if len(details) > 0 {
		msg["reasoning_details"] = details
	}
	id := res.ID
	if id == "" {
		id = newID()
	}
	if !strings.HasPrefix(id, "chatcmpl-") {
		id = "chatcmpl-" + id
	}
	if res.Model != "" {
		model = res.Model
	}
	b, _ := json.Marshal(map[string]any{"id": id, "object": "chat.completion", "created": time.Now().Unix(), "model": model,
		"choices": []map[string]any{{"index": 0, "message": msg, "finish_reason": stopToChat(res.Stop)}},
		"usage":   res.Usage.chat()})
	return b
}

// chatGoogle is one of a Chat request's tools that is Google's own.
type chatGoogle struct {
	search  bool
	blocked []string // the sites googleSearch leaves out (excludeDomains)
	kept    []json.RawMessage
}

// chatGoogleTools is which of body's tools are Google's own, by their place,
// of those unnamed says to look at. The list is walked once: each tool asked
// for by its place was found from the body's start, and a request of 100,000
// tools with no name kept a core busy for minutes.
func chatGoogleTools(body []byte, unnamed func(i int) bool) map[int]chatGoogle {
	out, i := map[int]chatGoogle{}, -1
	gjson.GetBytes(body, "tools").ForEach(func(_, t gjson.Result) bool {
		i++
		if unnamed(i) {
			if search, kept, ok := chatGoogleTool(t); ok {
				g := chatGoogle{search: search, kept: kept}
				if search {
					var held Request
					for _, name := range []string{"googleSearch", "google_search", "googleSearchRetrieval", "google_search_retrieval"} {
						held.holdSearchRaw(t.Get(name))
					}
					g.blocked = held.SearchBlocked
				}
				out[i] = g
			}
		}
		return true
	})
	return out
}

// chatGoogleTool reads a Chat request's tool that is one of Google's own,
// keyed by its name ({"googleSearch":{}}) or typed with it
// ({"type":"url_context"}, its settings under the same name if any): ok
// when it is one.
func chatGoogleTool(t gjson.Result) (search bool, kept []json.RawMessage, ok bool) {
	var m map[string]json.RawMessage
	if !t.IsObject() || json.Unmarshal([]byte(t.Raw), &m) != nil {
		return false, nil, false
	}
	if typ := snakeToCamel(t.Get("type").String()); typ != "" {
		if !googleSearchTools[typ] && !googleToolNames[typ] {
			return false, nil, false
		}
		v := m[t.Get("type").String()]
		if len(v) == 0 {
			v = m[typ]
		}
		search, kept = googleTools(map[string]json.RawMessage{typ: v}, true)
		return search, kept, true
	}
	delete(m, "type")
	search, kept = googleTools(m, true)
	return search, kept, search || len(kept) > 0
}
