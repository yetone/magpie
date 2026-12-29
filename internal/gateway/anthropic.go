package gateway

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// ---- Anthropic Messages -----------------------------------------------------

// blockSource is where a picture, a video or a document of a block is.
type blockSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

type aBlock struct {
	Type string `json:"type"`
	// text
	Text string `json:"text,omitempty"`
	// image
	Source *blockSource `json:"source,omitempty"`
	// tool_use
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`
	// tool_result
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   json.RawMessage `json:"content,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
	// thinking
	Thinking  string `json:"thinking,omitempty"`
	Signature string `json:"signature,omitempty"`
	// a prompt-cache breakpoint: the prompt up to here is cached
	CacheControl map[string]string `json:"cache_control,omitempty"`
	// sealed: a redacted_thinking or ServerBlock as the upstream wrote it,
	// which goes back as it came (Part.Sealed, #1445, #9689)
	sealed json.RawMessage
	// holds: the blocks of a tool_result built here with images in it. One
	// with neither these nor Content answers with its Text.
	holds []aBlock
}

// ephemeral marks a prompt-cache breakpoint.
var ephemeral = map[string]string{"type": "ephemeral"}

// addedMark is the mark anthropicBody puts on what it marks for the cache:
// Anthropic's default five minutes, or an hour for a request whose turns
// are often further apart (Request.hourMarks) to a Claude model. A 1h write
// costs 2x the input price where a 5m one costs 1.25x, and a read 0.1x or
// less: one turn after a pause of 5 to 60 minutes, read where it would
// have been written again, pays for the dearer writes of dozens of
// requests in quick succession. Every mark it adds has the same TTL, so
// none comes after a shorter one, which Anthropic refuses.
func addedMark(r *Request, model string) map[string]string {
	if r.hourMarks && anthropicModel.MatchString(model) {
		return cacheMark1h()
	}
	return ephemeral
}

type aRequest struct {
	Model        string          `json:"model"`
	System       json.RawMessage `json:"system,omitempty"`
	CacheControl json.RawMessage `json:"cache_control,omitempty"`
	Messages     []struct {
		Role string `json:"role"`
		// read through and dropped within readAnthropicOpts, by readers
		// that copy what they keep: shared with the body (viewRaw), as a
		// copy of every message was more than the body itself again
		Content viewRaw `json:"content"`
	} `json:"messages"`
	Tools []struct {
		Type         string          `json:"type,omitempty"`
		Name         string          `json:"name"`
		Description  string          `json:"description,omitempty"`
		InputSchema  json.RawMessage `json:"input_schema,omitempty"`
		CacheControl json.RawMessage `json:"cache_control,omitempty"`
		DeferLoading bool            `json:"defer_loading,omitempty"`
		// an advisor's (advisor_20260301): the model it runs on
		Model string `json:"model,omitempty"`
		// a web_search tool's domain restrictions
		AllowedDomains []string `json:"allowed_domains,omitempty"`
		BlockedDomains []string `json:"blocked_domains,omitempty"`
	} `json:"tools,omitempty"`
	ToolChoice *struct {
		Type                   string `json:"type"`
		Name                   string `json:"name,omitempty"`
		DisableParallelToolUse bool   `json:"disable_parallel_tool_use,omitempty"`
	} `json:"tool_choice,omitempty"`
	MaxTokens     int      `json:"max_tokens"`
	Temperature   *float64 `json:"temperature,omitempty"`
	TopP          *float64 `json:"top_p,omitempty"`
	StopSequences []string `json:"stop_sequences,omitempty"`
	Stream        bool     `json:"stream,omitempty"`
	Thinking      *struct {
		Type         string `json:"type"`
		BudgetTokens int    `json:"budget_tokens,omitempty"`
	} `json:"thinking,omitempty"`
	OutputConfig *struct {
		Effort string `json:"effort,omitempty"`
		Format *struct {
			Type   string          `json:"type"`
			Schema json.RawMessage `json:"schema"`
		} `json:"format,omitempty"`
	} `json:"output_config,omitempty"`
	Metadata   json.RawMessage `json:"metadata,omitempty"`
	Speed      string          `json:"speed,omitempty"` // "fast": Claude's fast mode
	Safeguards json.RawMessage `json:"safeguards,omitempty"`
}

func parseAnthropic(body []byte) (*Request, error) {
	return parseAnthropicRequest(body, false)
}

func parseAnthropicRequest(body []byte, clientMarks bool) (*Request, error) {
	return readAnthropic(body, clientMarks, false)
}

// readAnthropic is parseAnthropicRequest; for facts (readFacts) it leaves
// out what they never read, as readChat does: the assistant's blocks, the
// tools' outputs, and the copies of raw values a parse kept would need.
func readAnthropic(body []byte, clientMarks, facts bool) (*Request, error) {
	return readAdvised(body, clientMarks, facts, false)
}

// readAdvised is readAnthropic; advised, Claude Code's advisor is one
// magpie runs (advisor_serve.go): its calls and results in the
// conversation are read as the model's tool calls and their results, and
// its instructions stay as Claude Code wrote them.
// anthropicFactBlocks reads the part kinds and text of an Anthropic message
// block array for readFacts without unquoting or copying inline image/video/
// document base64 payloads or tool_result contents. Returns ok=false on any
// unusual casing or type mismatch so the caller falls back to decodeJSON.
func anthropicFactBlocks(arr []byte) ([]Part, bool) {
	return anthropicFactBlocksInto(nil, arr)
}

// arenaTake is a message's parts, appended to arena's spare room, and the
// arena after them. Parts that outgrew the room are in an array of their
// own and leave the arena as it was: growing the arena would copy every
// message's parts before them into a new array, while those messages
// still held the old one.
func arenaTake(arena, parts []Part) (msgParts, after []Part) {
	if len(parts) == 0 {
		return nil, arena
	}
	if room := arena[len(arena):cap(arena)]; len(room) > 0 && &room[0] == &parts[0] {
		after = arena[:len(arena)+len(parts)]
	} else {
		after = arena
	}
	return parts[:len(parts):len(parts)], after
}

func anthropicFactBlocksInto(out []Part, arr []byte) ([]Part, bool) {
	base := len(out)
	for ei := skipJSONSpace(arr, 1); ei < len(arr) && arr[ei] != ']'; {
		es := ei
		ei = skipJSONValue(arr, ei)
		el := arr[es:ei]
		if len(el) == 0 || bytes.Equal(el, []byte("null")) {
			goto nextElem
		}
		if el[0] != '{' {
			return out[:base], false
		}
		{
			var typ, textRaw, sourceRaw []byte
			for ki := skipJSONSpace(el, 1); ki < len(el) && el[ki] != '}'; {
				ks := ki
				ki = skipJSONString(el, ki)
				k := el[ks:ki]
				ki = skipJSONSpace(el, ki)
				ki = skipJSONSpace(el, ki+1) // ':'
				vs := ki
				ki = skipJSONValue(el, ki)
				v := el[vs:ki]
				if len(v) == 0 {
					return out[:base], false
				}
				switch {
				case keyIs(k, "type"):
					if v[0] != '"' && v[0] != 'n' {
						return out[:base], false
					}
					if s, sok := stringBytes(v); sok {
						typ = s
					}
				case keyIs(k, "text"):
					if v[0] != '"' && v[0] != 'n' {
						return out[:base], false
					}
					textRaw = v
				case keyIs(k, "source"):
					if v[0] != '{' && v[0] != 'n' {
						return out[:base], false
					}
					sourceRaw = v
				case keyIs(k, "id"), keyIs(k, "name"), keyIs(k, "tool_use_id"),
					keyIs(k, "thinking"), keyIs(k, "signature"):
					if v[0] != '"' && v[0] != 'n' {
						return out[:base], false
					}
				case keyIs(k, "is_error"):
					if v[0] != 't' && v[0] != 'f' && v[0] != 'n' {
						return out[:base], false
					}
				case keyIs(k, "cache_control"):
					if v[0] != '{' && v[0] != 'n' {
						return out[:base], false
					}
				case keyIs(k, "input"), keyIs(k, "content"):
				case isFoldOnlyKey(k, "type"), isFoldOnlyKey(k, "text"),
					isFoldOnlyKey(k, "source"), isFoldOnlyKey(k, "id"),
					isFoldOnlyKey(k, "name"), isFoldOnlyKey(k, "tool_use_id"),
					isFoldOnlyKey(k, "thinking"), isFoldOnlyKey(k, "signature"),
					isFoldOnlyKey(k, "is_error"), isFoldOnlyKey(k, "cache_control"):
					return out[:base], false
				}
				ki = skipJSONSpace(el, ki)
				if ki >= len(el) || el[ki] != ',' {
					break
				}
				ki = skipJSONSpace(el, ki+1)
			}
			var srcType, srcData, srcURL []byte
			if len(sourceRaw) > 0 && sourceRaw[0] == '{' {
				for si := skipJSONSpace(sourceRaw, 1); si < len(sourceRaw) && sourceRaw[si] != '}'; {
					ss := si
					si = skipJSONString(sourceRaw, si)
					k := sourceRaw[ss:si]
					si = skipJSONSpace(sourceRaw, si)
					si = skipJSONSpace(sourceRaw, si+1) // ':'
					vs := si
					si = skipJSONValue(sourceRaw, si)
					v := sourceRaw[vs:si]
					if len(v) == 0 {
						return out[:base], false
					}
					switch {
					case keyIs(k, "type"):
						if v[0] != '"' && v[0] != 'n' {
							return out[:base], false
						}
						if s, sok := stringBytes(v); sok {
							srcType = s
						}
					case keyIs(k, "media_type"):
						if v[0] != '"' && v[0] != 'n' {
							return out[:base], false
						}
					case keyIs(k, "data"):
						if v[0] != '"' && v[0] != 'n' {
							return out[:base], false
						}
						srcData = v
					case keyIs(k, "url"):
						if v[0] != '"' && v[0] != 'n' {
							return out[:base], false
						}
						srcURL = v
					case isFoldOnlyKey(k, "type"), isFoldOnlyKey(k, "media_type"),
						isFoldOnlyKey(k, "data"), isFoldOnlyKey(k, "url"):
						return out[:base], false
					}
					si = skipJSONSpace(sourceRaw, si)
					if si >= len(sourceRaw) || sourceRaw[si] != ',' {
						break
					}
					si = skipJSONSpace(sourceRaw, si+1)
				}
			}
			switch string(typ) {
			case "text":
				var t string
				if len(textRaw) > 0 && textRaw[0] == '"' {
					var sok bool
					if t, sok = factStringView(textRaw); !sok {
						return out[:base], false
					}
				}
				out = append(out, Part{Kind: Text, Text: t, block: true})
			case "image":
				if len(sourceRaw) > 0 && sourceRaw[0] == '{' {
					out = append(out, Part{Kind: Image, block: true})
				}
			case "video":
				if len(sourceRaw) > 0 && sourceRaw[0] == '{' {
					src := srcData
					if !jsonStringNonEmpty(src) {
						src = srcURL
					}
					if jsonDataNonEmpty(src) {
						out = append(out, Part{Kind: File, block: true})
					}
				}
			case "document":
				if len(sourceRaw) > 0 && sourceRaw[0] == '{' {
					switch {
					case string(srcType) == "text":
						var t string
						if len(srcData) > 0 && srcData[0] == '"' {
							var sok bool
							if t, sok = factStringView(srcData); !sok {
								return out[:base], false
							}
						}
						out = append(out, Part{Kind: Text, Text: t, block: true})
					case string(srcType) == "base64" && jsonStringNonEmpty(srcData):
						out = append(out, Part{Kind: File, block: true})
					case jsonStringNonEmpty(srcURL):
						out = append(out, Part{Kind: File, block: true})
					}
				}
			case "tool_result":
				out = append(out, Part{Kind: ToolResult})
			}
		}
	nextElem:
		ei = skipJSONSpace(arr, ei)
		if ei >= len(arr) || arr[ei] != ',' {
			break
		}
		ei = skipJSONSpace(arr, ei+1)
	}
	return out, true
}

func readAdvised(body []byte, clientMarks, facts, advised bool) (*Request, error) {
	return readAnthropicOpts(body, clientMarks, facts, advised, false, false)
}

// readAnthropicOpts is readAdvised; keepServer keeps the blocks of
// DeepSeek's server tools (ServerBlock), and asSent reads the request to be
// built for a Messages upstream, what the IR has no words for kept as it
// came (Request.asSent, #9906).
func readAnthropicOpts(body []byte, clientMarks, facts, advised, keepServer, asSent bool) (*Request, error) {
	if !asSent && !facts && bodyHas(body, `"tool_definition"`) {
		// a tool Claude Code defines inline, in a tool_addition or in
		// ToolSearch's answer, joins the tools: its block is dropped
		// below, and the model was never offered it
		body = withoutDeferredTools(body)
	}
	decode := decodeJSON
	if facts {
		decode = decodeJSONFacts
	}
	var a aRequest
	if err := decode(body, &a); err != nil {
		return nil, fmt.Errorf("invalid request: %v", err)
	}
	r := &Request{Model: a.Model, System: stringOrText(a.System), MaxTokens: a.MaxTokens,
		Temp: a.Temperature, TopP: a.TopP, Stop: a.StopSequences, Stream: a.Stream, Fast: a.Speed == "fast"}
	if len(a.System) > 0 {
		r.systemRaw = []json.RawMessage{a.System}
	}
	asSent = asSent && !facts
	if asSent {
		r.asSent, r.advisorAt = true, -1
		if sys := trimJSON(a.System); len(sys) > 0 && sys[0] == '[' {
			// the system in its blocks, as long as magpie writes into it
			// nothing of its own (anthropicBody)
			r.systemAsSent, r.systemSaid = sys, r.System
		}
	}
	if !facts {
		r.askedTTL, r.bareTTL = askedCacheTTL(&a)
	}
	if clientMarks {
		var err error
		r.clientCache, err = readClientCache(a)
		if err != nil {
			return nil, err
		}
	}
	r.Safeguards = a.Safeguards
	if string(r.Safeguards) == "null" {
		r.Safeguards = nil
	}
	if len(a.Metadata) > 0 && string(a.Metadata) != "null" {
		r.Metadata = a.Metadata
	}
	if oc := a.OutputConfig; oc != nil && oc.Format != nil && oc.Format.Type == "json_schema" && len(oc.Format.Schema) > 0 {
		r.Format = &Format{Type: "json_schema", Name: formatName, Schema: oc.Format.Schema}
	}
	r.Messages = make([]Message, 0, len(a.Messages))
	var partArena []Part
	if facts && len(a.Messages) > 0 {
		// the parts of the messages read here, not the assistant's (taken
		// as they are, below): a Part is ~390 bytes, and an arena of one
		// for every message, half of them the assistant's, was ~86 KB of
		// a Claude Code request's 2.9 MB, a third of it never used. A
		// message past its room gets an array of its own (arenaTake).
		n := 0
		for _, m := range a.Messages {
			if m.Role != "assistant" {
				n++
			}
		}
		partArena = make([]Part, 0, n+n/4+1)
	}
	// the cards magpie showed, sent back as the client's own calls
	// (ownCardCall): nothing, as the cards are, with their results
	var cardsGone map[string]bool
	// a message's text, decoded into: declared once, as a string a
	// decoder fills lives on the heap, and declared in the loop it was
	// one allocation for every message of every request
	var s string
	// a message's blocks, and each as the client sent it: declared once
	// for the same reason, as each was an allocation for every message
	var blocks []aBlock
	var raws []json.RawMessage
	for mi, m := range a.Messages {
		msg := Message{Role: m.Role}
		cards := 0 // the blocks of such cards in this message
		if facts && m.Role == "assistant" {
			r.Messages = append(r.Messages, msg)
			continue
		}
		s = ""
		trimmed := trimJSON(m.Content)
		if facts && len(trimmed) > 0 && trimmed[0] == '"' {
			if sv, ok := factStringView(trimmed); ok {
				if sv != "" {
					msg.Parts, partArena = arenaTake(partArena, append(partArena[len(partArena):], Part{Kind: Text, Text: sv}))
				}
				r.Messages = append(r.Messages, msg)
				continue
			}
		}
		if facts && !clientMarks && !advised && len(trimmed) > 0 && trimmed[0] == '[' && !bodyHas(trimmed, srvtoolPrefix) {
			if parts, ok := anthropicFactBlocksInto(partArena[len(partArena):], trimmed); ok {
				msg.Parts, partArena = arenaTake(partArena, parts)
				r.Messages = append(r.Messages, msg)
				continue
			}
		}
		if (len(trimmed) == 0 || trimmed[0] != '[') && decodeJSON(m.Content, &s) == nil {
			if s != "" {
				msg.Parts = append(msg.Parts, Part{Kind: Text, Text: s})
			}
		} else {
			blocks, raws = nil, nil
			if err := decode(m.Content, &blocks); err != nil {
				return nil, fmt.Errorf("invalid message content: %v", err)
			}
			// a Part for each block, made once: appended one by one, a
			// message of n blocks grew through log2(n) arrays of ~390-byte
			// Parts
			msg.Parts = make([]Part, 0, len(blocks))
			for i, b := range blocks {
				before := len(msg.Parts)
				switch b.Type {
				case "text":
					msg.Parts = append(msg.Parts, Part{Kind: Text, Text: b.Text, block: true})
				case "image":
					if b.Source != nil {
						msg.Parts = append(msg.Parts, Part{Kind: Image, MediaType: b.Source.MediaType, Data: b.Source.Data, URL: b.Source.URL, block: true})
					}
				case "video":
					// MiniMax's Anthropic endpoint takes a video in the image
					// block's shape (#6135): a File of the video, which every
					// builder sends on or turns away, never leaves out
					if b.Source != nil {
						if v, ok := videoPart(cmp.Or(b.Source.Data, b.Source.URL), cmp.Or(b.Source.MediaType, "video/mp4"), ""); ok {
							v.block = true
							msg.Parts = append(msg.Parts, v)
						}
					}
				case "document":
					// a PDF, say, as the client sent it: dropped whole
					// before, it reached the model only when the request
					// was relayed as sent (#5452). A text source carries
					// the document's words, not base64: they go as text
					switch {
					case b.Source == nil:
					case b.Source.Type == "text":
						msg.Parts = append(msg.Parts, Part{Kind: Text, Text: b.Source.Data, block: true})
					case b.Source.Type == "base64" && b.Source.Data != "":
						msg.Parts = append(msg.Parts, Part{Kind: File, MediaType: b.Source.MediaType, Data: b.Source.Data, block: true})
					case b.Source.URL != "":
						msg.Parts = append(msg.Parts, Part{Kind: File, MediaType: b.Source.MediaType, URL: b.Source.URL, block: true})
					}
				case "tool_use":
					if ownCardCall(b.Name, b.ID) {
						if cardsGone == nil {
							cardsGone = map[string]bool{}
						}
						cardsGone[b.ID] = true
						cards++
						break
					}
					msg.Parts = append(msg.Parts, Part{Kind: ToolCall, ID: anthropicInID(b.ID), Name: b.Name, Args: b.Input, block: true})
				case "tool_result":
					// facts never read the assistant's calls: an id of
					// magpie's is enough there
					if cardsGone[b.ToolUseID] || facts && ownCardID(b.ToolUseID) {
						cards++
						break
					}
					if facts {
						msg.Parts = append(msg.Parts, Part{Kind: ToolResult, CallID: anthropicInID(b.ToolUseID)})
						break
					}
					out, images, audio := toolOutput(b.Content)
					part := Part{Kind: ToolResult, CallID: anthropicInID(b.ToolUseID), Text: out, Images: images, Audio: audio, IsError: b.IsError, Loads: toolRefs(b.Content), block: true}
					if asSent && (bodyHas(b.Content, `"tool_reference"`) || bodyHas(b.Content, `"tool_definition"`)) {
						// ToolSearch's answer, which loads the tools it
						// names where it stands: to Messages as it came
						part.Sealed, part.SealedBy = b.Content, sealDeferred
					}
					msg.Parts = append(msg.Parts, part)
				case "tool_addition", "tool_removal", "tool_reference":
					// Claude Code's deferred tools coming and going: to
					// Messages as they came, and nothing to another API
					if asSent {
						if raws == nil {
							_ = decodeJSON(m.Content, &raws)
						}
						if i < len(raws) {
							msg.Parts = append(msg.Parts, Part{Kind: ServerBlock, Sealed: raws[i], SealedBy: sealDeferred, block: true})
						}
					}
				case "thinking":
					msg.Parts = append(msg.Parts, Part{Kind: Thinking, Text: b.Thinking, Signature: b.Signature, block: true})
				case "server_tool_use":
					// the advisor's call, as magpie gave it (advisor_serve.go)
					if advised && b.Name == advisorTool {
						msg.Parts = append(msg.Parts, Part{Kind: ToolCall, ID: adviceInID(b.ID), Name: advisorTool, Args: json.RawMessage(`{}`), block: true})
					} else if keepServer && !facts && !ownCardID(b.ID) {
						if raws == nil {
							_ = decodeJSON(m.Content, &raws)
						}
						if i < len(raws) {
							msg.Parts = append(msg.Parts, Part{Kind: ServerBlock, Sealed: raws[i], SealedBy: sealAnthropic, block: true})
						}
					}
				case "web_search_tool_result", "web_fetch_tool_result":
					if keepServer && !facts && !ownCardID(b.ToolUseID) {
						if raws == nil {
							_ = decodeJSON(m.Content, &raws)
						}
						if i < len(raws) {
							msg.Parts = append(msg.Parts, Part{Kind: ServerBlock, Sealed: raws[i], SealedBy: sealAnthropic, block: true})
						}
					}
				case "advisor_tool_result", "advisor_tool_result_error":
					if advised {
						text, failed := adviceOf(b.Content)
						msg.Parts = append(msg.Parts, Part{Kind: ToolResult, CallID: adviceInID(b.ToolUseID), Text: text, IsError: failed, block: true})
					}
				case "redacted_thinking":
					// Claude's reasoning its safety systems sealed: it
					// goes back to Messages whole, and is nothing to
					// another API (#1445)
					if raws == nil {
						_ = decodeJSON(m.Content, &raws)
					}
					if i < len(raws) {
						msg.Parts = append(msg.Parts, Part{Kind: Thinking, Sealed: raws[i], SealedBy: sealAnthropic, block: true})
					}
				}
				if clientMarks && !(mi == len(a.Messages)-1 && i == len(blocks)-1) {
					if ttl := cacheTTL(b.CacheControl); ttl != "" {
						if len(msg.Parts) > before && renderedCacheBlock(b) {
							msg.Parts[len(msg.Parts)-1].cache = ttl
						} else {
							r.clientCache.droppedMessages++
						}
					}
				}
			}
			if len(msg.Parts) == 0 {
				msg.Parts = nil // none, as before
			}
		}
		if cards > 0 && len(msg.Parts) == 0 {
			// a message of the cards alone, as Kelivo puts their
			// results, is no message at all
			continue
		}
		if advised && msg.Role == "assistant" {
			r.Messages = append(r.Messages, adviceApart(msg)...)
			continue
		}
		r.Messages = append(r.Messages, msg)
	}
	var rawTools []gjson.Result // the tools as the client sent them, for asSent
	for ti, t := range a.Tools {
		if t.Type != "" && t.Type != "custom" && len(t.InputSchema) == 0 {
			// server-side tools mean nothing elsewhere; web search is
			// noted for those that can search by themselves
			if strings.HasPrefix(t.Type, "web_search") {
				r.WebSearch = true
				if len(t.AllowedDomains) > 0 || len(t.BlockedDomains) > 0 {
					r.WebSearchScoped = true
				}
			}
			if strings.HasPrefix(t.Type, "advisor_") {
				if advised {
					// run by magpie: offered as a tool of the model's
					// own when the reply is asked (advisor_serve.go),
					// where Claude Code put its own
					if asSent && r.Advisor == "" {
						r.advisorAt, r.advisorDeferred = len(r.Tools), t.DeferLoading
					}
					r.Advisor = cmp.Or(r.Advisor, advisorID(t.Model))
					continue
				}
				// Claude Code's advisor: its instructions, which would
				// have the model call a tool it hasn't got (advisor.go)
				for i := range r.Messages {
					for j, pt := range r.Messages[i].Parts {
						if pt.Kind == Text {
							r.Messages[i].Parts[j].Text, _ = advisorGoneIn(pt.Text)
						}
					}
				}
			}
			continue
		}
		if t.Name == placeholderTool {
			// only keeps Anthropic's deferred loading on; never to be
			// called: to Messages as it came, where it was, after
			// magpie's advisor when Claude Code's was before it
			if asSent && r.placeholder == nil {
				if rawTools == nil {
					rawTools = topGet(body, "tools").Array()
				}
				if ti < len(rawTools) {
					r.placeholder, r.placeholderAt = json.RawMessage(rawTools[ti].Raw), len(r.Tools)
					if r.advisorAt >= 0 {
						r.placeholderAt++
					}
				}
			}
			continue
		}
		tool := Tool{Name: t.Name, Description: t.Description, Schema: t.InputSchema, Deferred: t.DeferLoading}
		if asSent && clientMarks && len(t.CacheControl) > 0 {
			var cc map[string]string
			if json.Unmarshal(t.CacheControl, &cc) == nil {
				tool.cache = cacheTTL(cc)
			}
		}
		r.Tools = append(r.Tools, tool)
	}
	if asSent {
		deferredNamed(r)
	}
	if tc := a.ToolChoice; tc != nil {
		switch tc.Type {
		case "auto", "none":
			r.ToolChoice = tc.Type
		case "any":
			r.ToolChoice = "required"
		case "tool":
			r.ToolChoice = "name:" + tc.Name
		}
		if tc.DisableParallelToolUse {
			f := false
			r.Parallel = &f
		}
	}
	// output_config's effort sets how hard the model thinks only when it
	// was asked to think: Claude Code's title requests carry effort but no
	// thinking, and reasoning_effort would turn it on upstream. Beside no
	// thinking, or thinking off, it is kept apart (OutputEffort), for a
	// Claude that reads it so (#6621).
	// between_tools is Sonnet 5.5's thinking off (#1454)
	if th := a.Thinking; th == nil || th.Type != "enabled" && th.Type != "adaptive" {
		r.OutputEffort = outputConfigEffort(body)
	}
	if th := a.Thinking; th != nil && (th.Type == "disabled" || th.Type == "between_tools") {
		r.ThinkOff = true
	} else if th != nil && (th.Type == "enabled" || th.Type == "adaptive") {
		r.Thinking = true
		r.Effort = effortOfBudget(th.BudgetTokens)
		if oc := a.OutputConfig; oc != nil && effortOf(oc.Effort) != "" {
			r.Effort = effortOf(oc.Effort)
		} else if e := turnEffort(body); e != "" {
			// the level of the turn, kept in a message of its own (Claude
			// Desktop's and Claude Code's {role: "system"} message with an
			// output_config), is the one picked; the budget beside it is
			// only nearest to it (a High asked as 31999 read as Max)
			r.Effort = e
		}
	}
	return r, nil
}

// turnEffort is the last effort a message of an Anthropic request carries
// in its own output_config; "" when none does.
func turnEffort(body []byte) string {
	if !bodyHas(body, `"output_config"`) {
		return ""
	}
	last := ""
	for _, e := range gjson.GetBytes(body, "messages.#.output_config.effort").Array() {
		if v := effortOf(e.String()); v != "" {
			last = v
		}
	}
	return last
}

// thinkingOffUnlessAsked says thinking is off when the request doesn't
// mention it. That is what Anthropic's API assumes, but DeepSeek and other
// vendors' Anthropic endpoints think by default, so Claude Code's requests
// for a session title, sent without thinking, spent their tokens thinking.
const thinkingOffSuffix = `"thinking":{"type":"disabled"}}`

func thinkingOffUnlessAsked(body []byte) []byte {
	out, _ := thinkingOffWithLong(body, false)
	return out
}

func thinkingOffUnlessAskedHeld(body []byte) ([]byte, func()) {
	out, pre := thinkingOffWithLong(body, true)
	if pre == nil {
		return out, nil
	}
	return out, holdBodyScoped(out, pre)
}

func thinkingOffWithLong(body []byte, keepLong bool) ([]byte, *heldLong) {
	var oldMembers []memberSpan
	if len(body) >= validMemoMin {
		valid, members := longBody(body)
		if !valid || members == nil {
			return body, nil
		}
		oldMembers = members
		lead := skipJSONSpace(body, 0)
		raw := body[lead:]
		for _, m := range members {
			if keyIs(raw[m.k0:m.k1], "thinking") {
				return body, nil
			}
		}
	} else {
		_, found, ok := topMember(body, "thinking")
		if !ok || found {
			return body, nil
		}
	}
	// added at the end, the rest left byte for byte as the agent sent it
	b := bytes.TrimRight(body, " \t\r\n")
	if len(b) < 2 || b[len(b)-1] != '}' {
		return withFields(body, map[string]any{"thinking": map[string]any{"type": "disabled"}}), nil
	}
	needComma := len(oldMembers) > 0
	if oldMembers == nil {
		needComma = len(bytes.TrimSpace(b[:len(b)-1])) > 1
	}
	extra := len(thinkingOffSuffix)
	if needComma {
		extra++
	}
	out := make([]byte, 0, len(b)-1+extra)
	out = append(out, b[:len(b)-1]...)
	if needComma {
		out = append(out, ',')
	}
	kStart := len(out)
	out = append(out, thinkingOffSuffix...)
	if keepLong && oldMembers != nil {
		lead := skipJSONSpace(out, 0)
		ks := kStart - lead
		ke := ks + len(`"thinking"`)
		vs := ke + 1 // ':'
		ve := len(out) - 1 - lead
		members := make([]memberSpan, len(oldMembers)+1)
		copy(members, oldMembers)
		members[len(oldMembers)] = memberSpan{k0: ks, k1: ke, v0: vs, v1: ve}
		end := len(b) - 1
		return out, longAfter(body, out, members, bodyEdit{at: end, old: len(body) - end, now: len(out) - end})
	}
	return out, nil
}

// anthropicReplaysThinking is whether model, served by host's Messages
// API, wants a thinking block on every assistant turn that calls a tool:
// DeepSeek's Anthropic endpoint, thinking (its default, and when asked),
// refuses a tool_use turn with none, "The `content[].thinking` in the
// thinking mode must be passed back to the API", and turns
// redacted_thinking away as a block it doesn't know (422), checked against
// api.deepseek.com/anthropic on 2026-10-11 (#1611). It takes Claude's
// signed thinking, its own, one with no signature and a space.
func anthropicReplaysThinking(host, model string) bool {
	if host == "api.anthropic.com" || anthropicModel.MatchString(model) {
		return false
	}
	return strings.Contains(host, "deepseek") || strings.Contains(strings.ToLower(model), "deepseek")
}

// withThinkingOnToolTurns gives each assistant message of a Messages
// request that has a tool_use, or that answers tool results alone (DeepSeek
// refuses that one too, checked 2026-10-12, #1822), and no thinking block
// one holding noReasoning, and turns a redacted_thinking block (Claude's, sealed, which
// DeepSeek can't read) into that too, or leaves it out when the message
// has thinking already, for anthropicReplaysThinking. A Claude Code routing
// group that falls from Claude to DeepSeek sends both (#1611). Every other
// message, and a body with nothing to change, goes byte for byte.
func withThinkingOnToolTurns(body []byte) []byte {
	return thinkingAsRead(body, true, false)
}

// signedThinkingWanted is whether p's Messages API turns a request away
// for a thinking block that doesn't say its signature: OpenRouter's, whose
// request schema has it as a string for every model ("Invalid Anthropic
// Messages API request"), empty being one. dsh keeps the thinking of a
// model that signs none without the field (cxzlw on Discord: 209 of the
// 223 blocks of one request). A Claude model checks what the signature
// says, and is sent no unsigned thinking (withoutForeignThinking).
func signedThinkingWanted(p provider.Provider, model string) bool {
	return !anthropicModel.MatchString(model) &&
		(p.VendorHost() == "openrouter.ai" || provider.HostOf(p.Base(provider.Anthropic)) == "openrouter.ai")
}

// thinkingAsRead is withThinkingOnToolTurns where the upstream replays a
// turn's thinking, and, where it wants it signed (signedThinkingWanted),
// gives each of the client's thinking blocks with no signature, or a null
// one, an empty one. The rest goes byte for byte.
func thinkingAsRead(body []byte, replays, signs bool) []byte {
	replays = replays && (bodyHas(body, `"tool_use"`) || bodyHas(body, `"redacted_thinking"`))
	signs = signs && thinkingTyped(body)
	if !replays && !signs {
		return body
	}
	// every decode shares body's bytes, and every write is marshalRaw's,
	// json.Marshal's bytes without its reflection: a Claude Code turn of
	// a few hundred KB was copied whole four times over and written
	// twice by encoding/json, on each try of the request
	var q map[string]json.RawMessage
	var msgs []json.RawMessage
	if decodeJSONView(body, &q) != nil || decodeJSONView(q["messages"], &msgs) != nil {
		return body
	}
	space := noReasoningBlock()
	changed := false
	// afterTool: the message before is the user's tool results alone
	afterTool := false
	for i, raw := range msgs {
		var m map[string]json.RawMessage
		var role string
		var blocks []json.RawMessage
		if decodeJSONView(raw, &m) != nil || decodeJSONView(m["role"], &role) != nil {
			afterTool = false
			continue
		}
		if role != "assistant" {
			afterTool = decodeJSONView(m["content"], &blocks) == nil && len(blocks) > 0 &&
				!slices.ContainsFunc(blocks, func(b json.RawMessage) bool {
					var t struct {
						Type string `json:"type"`
					}
					return decodeJSONView(b, &t) != nil || t.Type != "tool_result"
				})
			continue
		}
		after := afterTool
		afterTool = false
		if decodeJSONView(m["content"], &blocks) != nil {
			continue
		}
		var out []json.RawMessage
		thought, called, edited := false, false, false
		for _, b := range blocks {
			var t struct {
				Type string `json:"type"`
			}
			decodeJSONView(b, &t)
			switch t.Type {
			case "thinking":
				thought = true
				if signs {
					if nb, ok := unsignedThinking(b); ok {
						b, edited = nb, true
					}
				}
			case "tool_use":
				called = true
			case "redacted_thinking":
				if !replays {
					break
				}
				edited = true
				if thought {
					continue
				}
				b, thought = space, true
			}
			out = append(out, b)
		}
		if replays && (called || after) && !thought {
			out = append([]json.RawMessage{space}, out...)
			edited = true
		}
		if !edited {
			continue
		}
		// written as it is: the request's one write below compacts it
		m["content"] = rawList(out)
		msgs[i], changed = sortedRawObject(m), true
	}
	if !changed {
		return body
	}
	if nb, ok := writeWithMessages(q, msgs); ok {
		return nb
	}
	q["messages"], _ = marshalJSON(msgs)
	nb, err := marshalJSON(q)
	if err != nil {
		return body
	}
	return nb
}

// sortedRawObject is m's members in key order, its keys quoted as
// encoding/json quotes them, each value as it is.
func sortedRawObject(m map[string]json.RawMessage) json.RawMessage {
	keys := make([]string, 0, len(m))
	n := 2
	for k, v := range m {
		keys = append(keys, k)
		n += len(k) + len(v) + 4
	}
	slices.Sort(keys)
	out := make([]byte, 0, n)
	out = append(out, '{')
	for i, k := range keys {
		if i > 0 {
			out = append(out, ',')
		}
		out, _ = appendJSONKey(out, k, true) // a string always quotes
		out = append(out, ':')
		out = append(out, m[k]...)
	}
	return append(out, '}')
}

// writeWithMessages is marshalJSON(q) with msgs, json.Marshal's bytes,
// as its messages, in one write: each message compacted where it goes.
func writeWithMessages(q map[string]json.RawMessage, msgs []json.RawMessage) (_ []byte, ok bool) {
	keys := make([]string, 0, len(q))
	n := 2
	for k, v := range q {
		keys = append(keys, k)
		if n += len(k) + 4; k != "messages" {
			n += len(v)
		}
	}
	for _, m := range msgs {
		n += len(m) + 1
	}
	slices.Sort(keys)
	dst := make([]byte, 0, n)
	dst = append(dst, '{')
	for i, k := range keys {
		if i > 0 {
			dst = append(dst, ',')
		}
		if dst, ok = appendJSONKey(dst, k, true); !ok {
			return nil, false
		}
		dst = append(dst, ':')
		if k != "messages" {
			if dst, ok = appendRawJSON(dst, q[k], true); !ok {
				return nil, false
			}
			continue
		}
		dst = append(dst, '[')
		for j, m := range msgs {
			if j > 0 {
				dst = append(dst, ',')
			}
			if dst, ok = appendRawJSON(dst, m, true); !ok {
				return nil, false
			}
		}
		dst = append(dst, ']')
	}
	return append(dst, '}'), true
}

// noReasoningBlock is the thinking block withThinkingOnToolTurns gives a
// tool turn that has none.
var noReasoningBlock = sync.OnceValue(func() json.RawMessage {
	b, _ := json.Marshal(aBlock{Type: "thinking", Thinking: noReasoning})
	return b
})

// anthropicModel is one of Anthropic's own models, which think only when asked,
// so a request for one is left as the agent sent it.
var anthropicModel = lazyre.New(`(?i)(?:^|[/.:-])claude-`)

// alwaysThinks is a vendor refusing to turn a model's thinking off: Z.ai's
// GLM-5.3 answers 1210, "…always engages in thinking…", or, in Chinese
// (ZCode's GLM-5.3-Flash), "该模型始终支持思考，不可关闭" (#699); DashScope's
// own glm-5.3 answers "The value of the enable_thinking parameter is
// restricted to True." MiniMax's MiniMax-M3.1-Flash-Preview answers
// "…requires adaptive thinking; thinking.type="disabled" (including
// reasoning.effort=none) is not allowed (2013)", and Volcengine Ark's
// glm-5.3 "thinking.type `disabled` is not supported by this model"
// (#1141). Kimi Code (China)'s K3.1 answers "…does not support disabled
// thinking mode" (#3739). MiniMax-M4 answers its own name and "requires
// adaptive thinking" alone, on every API, for thinking disabled or effort
// none (platform.minimax.io/docs/guides/text-generation, Limitations:
// `model "MiniMax-M4" requires adaptive thinking`; xMopf7RF on X): read
// only where thinking was asked off, where it can't mean the budget
// adaptiveNeededRefusal is about.
var alwaysThinks = lazyre.New(`(?i)always engages in thinking|thinking (?:can ?not|can't) be (?:disabled|turned off)|enable_thinking[^"]{0,60}restricted to true|始终(?:支持|开启|启用)?思考|思考[^"]{0,20}(?:不可|无法|不能)关闭|requires adaptive thinking|thinking\.type \x60disabled\x60 is not supported by this model|does not support disabled thinking mode`)

// refusesThinkingOff is an Anthropic endpoint turning away a request
// with thinking turned off (thinking.type disabled): a model that always
// thinks (alwaysThinks), OpenRouter's mandatory reasoning, a Claude that
// takes no disabled (thinkingOffRefused), or a relay reading disabled as
// reasoning effort none and turning that level away by naming the ones
// it takes: Sub2API's gpt-6.1-sol, "gpt-6.1-sol does not support reasoning
// effort \"none\"; use low, medium, high, xhigh or max" (#1465).
func refusesThinkingOff(b []byte) bool {
	// alwaysThinks' words are matched decoded, too (#1678): 思考 escaped as \uXXXX
	return alwaysThinks.Match(wordsOf(b)) || mandatoryReasoning.Match(b) || thinkingOffRefused.Match(b) ||
		effortLevelsNamed.Match(b) && noneQuoted.Match(b)
}

// ThinksOnlyWhenAsked is a model that takes thinking turned off on the
// Messages API whatever its levels: one of Anthropic's own (anthropicModel,
// or a relay's opus-5.5). Another vendor's model there takes it off only
// when none is among its levels; without it, it always thinks, and GLM-5.3
// turns thinking disabled away (#699).
func ThinksOnlyWhenAsked(model string) bool {
	return anthropicModel.MatchString(model) || claudeVersion.MatchString(strings.ToLower(model))
}

// withoutThinkingOff is body with its thinking left to the model, when it
// says thinking is off; false when it doesn't.
func withoutThinkingOff(body []byte) ([]byte, bool) {
	var q map[string]json.RawMessage
	var th struct {
		Type string `json:"type"`
	}
	if decodeJSON(body, &q) != nil || decodeJSON(q["thinking"], &th) != nil || th.Type != "disabled" {
		return nil, false
	}
	delete(q, "thinking")
	out, err := marshalJSON(q)
	return out, err == nil
}

// withLeastEffort is body, its thinking off taken away for a model that
// can't stop thinking (withoutThinkingOff) or turned on at the least
// budget for one that must think (withThinkingEnabled), asking in
// output_config.effort for the lowest level the model thinks at
// (onEffort): the nearest it comes to the thinking off the request asked
// for. Left to itself, such a model thinks at its own default, the
// highest on GLM-5.4 and MiniMax-M4, for a title or an auto mode check
// (xMopf7RF on X). Only where the effort is read there: a model that
// takes it so (outputEffortAt), or a request that carries one already, as
// Claude Code's titles and auto mode checks do, whose level beside
// thinking off asked nothing of the thinking.
func withLeastEffort(p provider.Provider, model string, body []byte) []byte {
	if !outputEffortAt(p.VendorHost(), model) && !topGet(body, "output_config").Get("effort").Exists() {
		return body
	}
	var v struct {
		OutputConfig map[string]any `json:"output_config"`
	}
	if decodeJSON(body, &v) != nil {
		return body
	}
	oc := v.OutputConfig
	if oc == nil {
		oc = map[string]any{}
	}
	oc["effort"] = onEffort(p, model)
	return withFields(body, map[string]any{"output_config": oc})
}

// claudeVersion finds the family's version in a Claude model id however a
// relay spells it: claude-opus-4-6, claude-opus-5, anthropic.claude-sonnet-4.6-v1,
// a relay's opus-5.5, claude-fable-5-1, or the old order, claude-3-7-sonnet.
var claudeVersion = lazyre.New(`(?:^|[^a-z0-9])(?:claude-)?(?:opus|sonnet|haiku|fable|mythos)-(\d{1,2})(?:[-.](\d{1,2}))?(?:[^0-9]|$)|claude-(\d+)(?:[-.](\d))?-(?:opus|sonnet|haiku)`)

// adaptiveOnly is a Claude model from 4.6 on, which thinks adaptively:
// claude-opus-5-5 refuses thinking.type=enabled with a budget ("requires
// adaptive thinking"), as do Fable and Mythos 5 and 5.1, whose adaptive
// thinking is always on, so how hard it thinks goes in output_config.effort.
func adaptiveOnly(model string) bool {
	major, minor, ok := claudeVersionOf(model)
	return ok && (major > 4 || major == 4 && minor >= 6)
}

// claudeTakesEffort is a Claude that takes output_config.effort, with
// thinking on or not, without a beta header: every Claude from 4.6 on
// (platform.claude.com/docs/en/build-with-claude/effort: "Because effort
// applies to every output token, it works with or without thinking").
// Opus 4.5 takes it only under effort-2025-11-24, and older ones turn it
// away, so they are sent none they weren't sent before.
func claudeTakesEffort(model string) bool { return adaptiveOnly(model) }

// noXhigh is a Claude that thinks only adaptively but has no xhigh effort,
// Opus and Sonnet 4.6, so it is asked max in its place. Every later one
// takes xhigh (platform.claude.com/docs/en/build-with-claude/effort), and
// max there spends without limit.
func noXhigh(model string) bool {
	major, minor, ok := claudeVersionOf(model)
	return ok && major == 4 && minor == 6
}

// claudeVersionOf is a Claude model's version as claudeVersion reads it;
// ok is false for a model it doesn't read as a Claude.
func claudeVersionOf(model string) (major, minor int, ok bool) {
	m := claudeVersion.FindStringSubmatch(strings.ToLower(model))
	if m == nil {
		return 0, 0, false
	}
	v := m[1:3]
	if m[3] != "" {
		v = m[3:5]
	}
	major, _ = strconv.Atoi(v[0])
	minor, _ = strconv.Atoi(v[1])
	return major, minor, true
}

// adaptiveThinking is an Anthropic request as a model that thinks only
// adaptively takes it: thinking.type=enabled with a budget — sent by an
// agent that doesn't know the model (its name in magpie, an alias, or a
// group's member, mapped to the vendor's later), or by magpie fitting an
// effort to it — goes as thinking.type=adaptive, with the budget as the
// effort it is nearest in output_config.effort unless one is there (Keenc
// on Discord: claude-opus-5-5 answered 400). Read off the model the body
// is sent with, the vendor's own name; any other request, older Claudes'
// included, goes as it came, and "disabled" stays. The thinking enabled
// shows (display "summarized" by default) is still shown: Opus 4.7 and
// later leave it out of adaptive thinking unless asked (#1485), so it is
// asked for unless the request names its own display. A provider that
// refuses display has it taken out after (withoutRefusedShapes).
func adaptiveThinking(body []byte) []byte {
	if !adaptiveOnly(topGet(body, "model").String()) {
		return body
	}
	return asAdaptive(body)
}

// asAdaptive is body's thinking "enabled" made adaptive as adaptiveThinking
// makes it, whatever the model's name: for a model its upstream said takes
// thinking adaptively alone (adaptiveNeededRefusal).
func asAdaptive(body []byte) []byte {
	th := topGet(body, "thinking")
	if th.Get("type").String() != "enabled" {
		return body
	}
	thinking := map[string]any{"type": "adaptive", "display": "summarized"}
	if d := th.Get("display"); d.Exists() {
		thinking["display"] = d.Value()
	}
	fields := map[string]any{"thinking": thinking}
	// a level a turn's message carries is the one asked: a top-level effort
	// made of the budget would be read first by the next magpie, and by
	// parseAnthropicRequest, over it (a High asked as 31999 went on as max;
	// DIYgod on X)
	if topGet(body, "output_config").Get("effort").String() == "" && turnEffort(body) == "" {
		if e := effortOfBudget(int(th.Get("budget_tokens").Int())); e != "" {
			if e == "xhigh" {
				e = "max" // a budget can't tell xhigh from max (budgetOf), and 4.6 has no xhigh
			}
			oc, _ := topGet(body, "output_config").Value().(map[string]any)
			if oc == nil {
				oc = map[string]any{}
			}
			oc["effort"] = e
			fields["output_config"] = oc
		}
	}
	return withFields(body, fields)
}

// withThinkingBudget fills in thinking.budget_tokens on an Anthropic Messages
// body whose thinking.type is "enabled" without a positive budget_tokens (e.g.
// ZCode 4.2's bundled deepseek-flash rule emits {"thinking":{"type":"enabled"},
// "output_config":{"effort":"low"}} and strict Messages upstreams like
// PackyCode reject it with 400 "enabled.budget_tokens: Field required",
// #10995). Runs after thinkingAsTaken so adaptive-only Claudes become adaptive
// without a budget, and clamps the budget below max_tokens when set.
func withThinkingBudget(body []byte) []byte {
	th := topGet(body, "thinking")
	if th.Get("type").String() != "enabled" {
		return body
	}
	if bt := th.Get("budget_tokens"); bt.Exists() && bt.Int() > 0 {
		return body
	}
	budget := budgetOf(effortOf(outputConfigEffort(body)))
	if maxTokens := int(topGet(body, "max_tokens").Int()); maxTokens > 0 && budget >= maxTokens {
		if maxTokens > 2048 {
			budget = maxTokens - 1024
		} else if maxTokens > 1024 {
			budget = maxTokens - 1
		} else {
			return body
		}
	}
	thinking, _ := th.Value().(map[string]any)
	if thinking == nil {
		thinking = map[string]any{"type": "enabled"}
	}
	thinking["budget_tokens"] = budget
	return withFields(body, map[string]any{"thinking": thinking})
}

// claudeLine finds a Claude model's family and version however a relay
// spells it: claude-sonnet-5-5, claude-sonnet-5.5, a relay's sonnet-5.5,
// Bedrock's anthropic.claude-sonnet-5-5-v1:0, Vertex's
// claude-sonnet-5-5@20261001, claude-fable-5-1.
var claudeLine = lazyre.New(`(?:^|[^a-z0-9])(?:claude-)?(opus|sonnet|haiku|fable|mythos)-(\d{1,2})(?:[-.](\d{1,2}))?(?:[^0-9]|$)`)

// thinkingOff is how a Claude model takes thinking turned off.
type thinkingOff int

const (
	offUnknown      thinkingOff = iota // not a model these rules know: as sent
	offTaken                           // thinking.type=disabled at any effort
	offUpToHigh                        // disabled at effort high or below: Opus 5, Haiku 5.5
	offBetweenTools                    // disabled refused, between_tools asked for: Sonnet 5.5
	offNever                           // thinking can't be turned off: Opus 5.5, Fable 5, Mythos 5
)

// thinkingOffOf is how model takes thinking turned off, from Anthropic's
// own rules: Sonnet 5.5 answers disabled with 400 "To turn thinking off on
// this model, send "thinking": {"type": "between_tools"}…" and takes
// between_tools at effort high or below; Opus 5.5 and the Fable and
// Mythos models refuse disabled at every effort, so thinking is left out
// (they think adaptively); Opus 5 and Haiku 5.5 refuse it at xhigh and
// max. Every other Claude takes it as sent, and between_tools on none of
// them. A model of a later line than these is offUnknown, left as sent.
func thinkingOffOf(model string) thinkingOff {
	m := claudeLine.FindStringSubmatch(strings.ToLower(model))
	if m == nil {
		return offUnknown
	}
	major, _ := strconv.Atoi(m[2])
	minor, _ := strconv.Atoi(m[3])
	family := m[1]
	switch {
	case family == "fable" || family == "mythos":
		if major == 5 {
			return offNever
		}
	case major < 5:
		return offTaken
	case major == 5 && minor == 0:
		if family == "opus" {
			return offUpToHigh
		}
		return offTaken // Sonnet 5, Haiku 5
	case major == 5 && minor == 5:
		switch family {
		case "sonnet":
			return offBetweenTools
		case "opus":
			return offNever
		case "haiku":
			return offUpToHigh
		}
	}
	return offUnknown
}

// thinkingOffAsTaken is an Anthropic request that turns thinking off, as
// the model it is sent to takes that (thinkingOffOf). Claude Code turns
// thinking off for auto mode's classifier and its side queries whenever
// it can't tell the model refuses it — a model reached through a gateway
// is one — and magpie turns it off itself when fitting an effort of none
// or a budget that doesn't fit; claude-sonnet-5-5 answered every one of
// them 400 (#1454). Sonnet 5.5 is sent between_tools, alone in thinking,
// with an effort above high asked as high; Opus 5.5, Fable and Mythos are
// sent no thinking, at effort low unless one is asked, with the room a
// thinking model needs on top of a short reply, as Claude Code gives it
// (classifierRoom); Opus 5 and Haiku 5.5 are asked effort high in place
// of xhigh or max. between_tools sent to a model that doesn't take it goes
// as disabled, or as no thinking where disabled is refused too. model is
// the vendor's name of it: the body's, or, for Bedrock and Vertex, whose
// body names none, the request path's. Any other request, other vendors'
// models' and older Claudes' included, goes byte for byte as it came.
func thinkingOffAsTaken(body []byte, path string) []byte {
	t := topGet(body, "thinking").Get("type").String()
	if t != "disabled" && t != "between_tools" {
		return body
	}
	model := topGet(body, "model").String()
	if model == "" {
		model = path
	}
	rule := thinkingOffOf(model)
	effort := outputConfigEffort(body) // a turn's own level counts too
	aboveHigh := effort == "xhigh" || effort == "max"
	var thinking map[string]any // nil: left out
	effortTo := ""
	switch rule {
	case offTaken:
		if t == "disabled" {
			return body
		}
		thinking = map[string]any{"type": "disabled"}
	case offUpToHigh:
		if t == "disabled" && !aboveHigh {
			return body
		}
		thinking = map[string]any{"type": "disabled"}
		if aboveHigh {
			effortTo = "high"
		}
	case offBetweenTools:
		if th := topGet(body, "thinking"); t == "between_tools" && len(th.Map()) == 1 && !aboveHigh {
			return body
		}
		// between_tools takes no other field (display, budget_tokens)
		thinking = map[string]any{"type": "between_tools"}
		if aboveHigh {
			effortTo = "high"
		}
	case offNever:
		if effort == "" {
			effortTo = "low"
		}
	default:
		return body
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var q map[string]any
	if dec.Decode(&q) != nil {
		return body
	}
	if thinking != nil {
		q["thinking"] = thinking
	} else {
		delete(q, "thinking")
		if n := topGet(body, "max_tokens").Int(); n > 0 && n < classifierRoom {
			q["max_tokens"] = n + classifierRoom
		}
	}
	if effortTo != "" {
		oc, _ := q["output_config"].(map[string]any)
		if oc == nil {
			oc = map[string]any{}
		}
		oc["effort"] = effortTo
		q["output_config"] = oc
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false) // <, > and & as the agent wrote them
	if enc.Encode(q) != nil {
		return body
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}

// asksBetweenTools is Sonnet 5.5's answer to thinking turned off, asking
// for between_tools: "To turn thinking off on this model, send "thinking":
// {"type": "between_tools"} instead of {"type": "disabled"}" as relays
// pass it on (#1454), or the API's "Use "thinking.type.between_tools" for
// the lowest thinking setting".
var asksBetweenTools = lazyre.New(`(?i)between_tools\W+instead of|use\W+thinking\.type\.between_tools`)

// thinkingOffRefused is a Claude refusing thinking turned off at any
// effort, as Opus 5.5 does: ""thinking.type.disabled" is not supported for
// this model. Use "thinking.type.adaptive"…", or a relay saying no more
// than "unsupported thinking.type" to it (#9833). refusesThinkingOff
// reads it only for a request that turned thinking off, so the type it
// names is disabled.
var thinkingOffRefused = lazyre.New(`(?i)thinking\.type\.disabled\W+is not supported|\bunsupported thinking[._ ]type\b`)

// withBetweenTools is body with its thinking turned off as Sonnet 5.5
// asks it, at effort high at most; false when body doesn't turn it off.
func withBetweenTools(body []byte) ([]byte, bool) {
	if topGet(body, "thinking").Get("type").String() != "disabled" {
		return nil, false
	}
	fields := map[string]any{"thinking": map[string]any{"type": "between_tools"}}
	if e := outputConfigEffort(body); e == "xhigh" || e == "max" {
		oc, _ := topGet(body, "output_config").Value().(map[string]any)
		if oc == nil {
			oc = map[string]any{}
		}
		oc["effort"] = "high"
		fields["output_config"] = oc
	}
	return withFields(body, fields), true
}

// samplingRefused is a Claude that answers temperature, top_p or top_k
// with a 400, by Anthropic's rules: Opus 4.7, 4.8, 5 and 5.5, Fable 5 and
// Mythos 5 refuse them at any value; Sonnet 5 and 5.5 refuse a value but
// their default; Haiku 5.5 takes only temperature 1 and top_p 0.99, never
// both, and no top_k ("`temperature` is deprecated for this model", #1454).
// Left out, each model samples at its default. Older Claudes, Haiku 4.5
// and Opus 4.6 among them, take all three; a later line than these is
// left as sent.
func samplingRefused(model string) bool {
	m := claudeLine.FindStringSubmatch(strings.ToLower(model))
	if m == nil {
		return false
	}
	major, _ := strconv.Atoi(m[2])
	minor, _ := strconv.Atoi(m[3])
	switch m[1] {
	case "fable", "mythos":
		return major == 5
	case "opus":
		return major == 4 && minor >= 7 || major == 5 && (minor == 0 || minor == 5)
	case "sonnet":
		return major == 5 && (minor == 0 || minor == 5)
	case "haiku":
		return major == 5 && minor == 5
	}
	return false
}

// samplingAsTaken is an Anthropic request without temperature, top_p and
// top_k when the model it is sent to refuses them (samplingRefused):
// Claude Code's auto mode classifier, and magpie's own classifiers, ask at
// temperature 0. model is the vendor's name, from the body or, for
// Bedrock and Vertex, the path. Any other request goes byte for byte as it
// came.
func samplingAsTaken(body []byte, path string) []byte {
	if !hasSampling(body) {
		return body
	}
	model := topGet(body, "model").String()
	if model == "" {
		model = path
	}
	if !samplingRefused(model) {
		return body
	}
	return withoutFields(body, "temperature", "top_p", "top_k")
}

func hasSampling(body []byte) bool {
	return topGet(body, "temperature").Exists() || topGet(body, "top_p").Exists() || topGet(body, "top_k").Exists()
}

// samplingDeprecated is a Claude refusing a sampling parameter, as Haiku
// 5.5 does: "`temperature` is deprecated for this model." (and `top_p`,
// `top_k`), or an upstream in OpenAI's words, as Copilot answers its Auto
// pick: "Unsupported parameter: 'temperature' is not supported with this
// model." (plugins#2053). It captures the field and which of the two it
// says (fixedRefused).
var samplingDeprecated = lazyre.New("(?i)\\b(temperature|top_p|top_k)`?\\W+is (deprecated|not supported) (?:for|with) this model")

// AdaptiveThinking is adaptiveOnly for agents told how to ask a model: a
// Claude that takes thinking.type=adaptive and an effort, never a budget.
func AdaptiveThinking(model string) bool { return adaptiveOnly(model) }

// effortInOutputConfig is a model that takes how hard it thinks from
// output_config.effort, beside thinking turned on, as ZCode asks it: Z.ai's
// GLM-5.2 and GLM-5.3 on their Anthropic endpoints. A budget alone leaves
// them at their own default. MiniMax's MiniMax-M3.1-Flash and its
// -Preview, which think at low…max (MiniMax Code's catalog: forced_on),
// are asked the same way as MiniMax Code asks them: a budget alone gave
// medium to max one budget under an 8192 cap, so the level was lost
// (shin4 on plugins#316). MiniMax-M4 takes it there too, at low…max, max
// its default (platform.minimax.io/docs/guides/text-generation: the
// Anthropic API's effort is output_config.effort), and GLM-5.4 is GLM-5.3's
// successor on the same reasoning levels (max, high, low), so a title or
// an auto mode check asked at the least reaches them at it, not at their
// default max (xMopf7RF on X).
//
// GPT models are asked so too, on whatever Messages endpoint serves them (a
// relay the user set up): a relay that maps Messages onto OpenAI reads the
// level from output_config.effort, and a budget alone left every request at
// its default, medium (zxz8009195489 on Discord, 2026-11-04).
var effortInOutputConfig = lazyre.New(`(?i)glm-5\.[2-4](?:$|[-.:/\[])|minimax-m(?:3\.1-flash|4)(?:$|[-.:/\[])|(?:^|[^a-z0-9])gpt-\d`)

// deepseekHost is DeepSeek's own API, whose Anthropic endpoint
// (api.deepseek.com/anthropic) takes the effort in output_config.
const deepseekHost = provider.DeepSeekHost

// isDeepSeekAnthropic is whether the request goes to DeepSeek's own
// Anthropic endpoint, whose shape is checked against the host, not the
// preset: a "deepseek" provider pointed at another host is that host's
// shape, and it learns from that endpoint's refusals as any other does.
func isDeepSeekAnthropic(p provider.Provider, to provider.Protocol) bool {
	return provider.HostOf(p.Base(to)) == deepseekHost
}

// deepseekEfforts are the levels DeepSeek's models think at: its thinking
// guide maps minimal to low, medium and xhigh to high, and ultra to max.
// A budget a client sent is fitted to them when the model's own list is
// unknown, so 32000 (max, as budgetOf gives it) asks max, not xhigh,
// which DeepSeek would read as high.
var deepseekEfforts = []string{"low", "high", "max"}

// outputEffortAt is effortInOutputConfig for a model at host: those
// models anywhere, and every model on DeepSeek's own endpoint. DeepSeek's
// Anthropic API docs (api-docs.deepseek.com/guides/anthropic_api, read
// 2026-10-23) list thinking as "Supported (budget_tokens is ignored)" and
// output_config as "Only effort is supported", and its thinking guide
// (guides/thinking_mode) names output_config.effort as the Anthropic
// format's effort control: a budget alone left DSH's low and max at
// DeepSeek's default, high (#3298). Another host serving a DeepSeek model
// is not covered by those docs and goes as it did.
func outputEffortAt(host, model string) bool {
	return host == deepseekHost || effortInOutputConfig.MatchString(model)
}

// AdaptiveWithEffort is, for agents told how to ask a model, one of
// effortInOutputConfig's that takes thinking adaptive with its level in
// output_config.effort: Z.ai's GLM-5.2 and GLM-5.3 (tried live on GLM-5.3,
// 10-24: max thought about three times high's). An agent whose budget
// can't say max (pi-ai clamps it to high's) asks them so. MiniMax's
// M3.1-Flash isn't, until it is tried (#3496).
func AdaptiveWithEffort(model string) bool { return glmOutputEffort.MatchString(model) }

// AsksAdaptively is a model an agent on pi-ai (dsh's and Pi's) asks on
// Anthropic's Messages API with compat.forceAdaptiveThinking: thinking
// adaptive, its level in output_config.effort. Without the switch pi-ai
// sends a budget, and its budget path clamps xhigh and max to high's 16384
// (clampReasoning). It is one of:
//   - a Claude that thinks only adaptively (AdaptiveThinking), which turns
//     a budget away;
//   - Z.ai's GLM-5.2 and GLM-5.3 (AdaptiveWithEffort), whose Max reached
//     them as high (01huadalang on Discord, 10-24);
//   - a Gemini 3 or later (geminiGeneration), which is asked a level, never
//     a budget: geminiLevelBody turns a budget sent to a relay into this
//     same shape, and agy-cli's plugin reads output_config.effort first. Its
//     xhigh reached agy-cli/gemini-4-hydrogen as high (#6778).
//
// pi-ai still sends thinking disabled for reasoning off with the switch on,
// so a model that can stop thinking still does.
func AsksAdaptively(model string) bool {
	return adaptiveOnly(model) || AdaptiveWithEffort(model) || geminiGeneration(strings.ToLower(model)) >= 3
}

// glmOutputEffort is effortInOutputConfig's Z.ai half that takes
// thinking adaptive: GLM-5.4 isn't, until it is tried.
var glmOutputEffort = lazyre.New(`(?i)glm-5\.[23](?:$|[-.:/\[])`)

// withOutputEffort is body asking, in output_config.effort, for the level
// of levels nearest the reasoning it asks for; body when it asks for none.
// Thinking asked for adaptively (DSH asks these models so, its Max not
// clamped to a high budget) stays adaptive: Z.ai takes it with the level.
func withOutputEffort(body []byte, levels []string) []byte {
	e := requestEffort(provider.Anthropic, body)
	var v struct {
		OutputConfig map[string]any `json:"output_config"`
	}
	if e == "" || decodeJSON(body, &v) != nil {
		return body
	}
	oc := v.OutputConfig
	if oc == nil {
		oc = map[string]any{}
	}
	oc["effort"] = fitEffort(e, levels)
	return withFields(body, map[string]any{"output_config": oc})
}

// imageBlock is an image as an Anthropic block: inline, or by its URL.
func imageBlock(p Part) aBlock {
	b := aBlock{Type: "image"}
	b.Source = &blockSource{}
	if p.URL != "" && p.Data == "" {
		b.Source.Type, b.Source.URL = "url", p.URL
	} else {
		b.Source.Type, b.Source.MediaType, b.Source.Data = "base64", p.MediaType, p.Data
	}
	return b
}

// interruptedTool is what an unanswered call gets, as pairToolMessages and
// pairToolItems make for the Chat and Responses paths.
const interruptedTool = "[The result of this tool call is unavailable: the turn was interrupted.]"

// anthropicBodyThinks reports whether anthropicBody enables thinking
// (adaptive or enabled with a budget) for r on model.
func anthropicBodyThinks(r *Request, model string) bool {
	if r.ThinkOff || (!r.Thinking && r.Effort == "") {
		return false
	}
	return adaptiveOnly(model) || r.MaxTokens <= 0 || r.MaxTokens > 2048
}

// buildAnthropic renders a request for an Anthropic-style upstream.
func buildAnthropic(r *Request, model string) []byte {
	return anthropicBody(r, model, "", false)
}

// anthropicBody is buildAnthropic; with replay, for an upstream that wants
// a turn's thinking back (anthropicReplaysThinking), thinking with no
// signature goes as its text instead of being left out. host is the
// upstream's (outputEffortAt).
func anthropicBody(r *Request, model, host string, replay bool) []byte {
	if !r.asSent {
		// a system turn of another API's conversation goes in the system,
		// or as a reminder once replied; a Messages client's own stays
		// where it put it (asSent), as its relayed request goes
		r = responseInstructions(r)
	}
	if r.Format != nil && r.Format.schema() == nil {
		// output_config.format takes a schema only: any JSON object is
		// asked for in words
		r = r.inSystem()
	}
	turns := newTurnBlocks(r.Messages)
	var results, rest []aBlock // the message's in hand
	for _, m := range r.Messages {
		results, rest = results[:0], rest[:0]
		for i := range m.Parts {
			p := &m.Parts[i]
			switch p.Kind {
			case Text:
				if strings.TrimSpace(p.Text) != "" {
					rest = append(rest, aBlock{Type: "text", Text: p.Text, CacheControl: partMark(p.cache)})
				}
			case File:
				if isVideo(*p) && !r.videoOff {
					b := videoBlock(*p)
					b.CacheControl = partMark(p.cache)
					rest = append(rest, b)
					break
				}
				if isAudio(*p) && p.Data != "" && r.audioOn && m.Role == "user" {
					// the video block's shape under its own type, the
					// user's and inline: agy-cli's plugin takes no sound
					// by its address, nor one in the model's turn
					b := imageBlock(*p)
					b.Type, b.CacheControl = "audio", partMark(p.cache)
					rest = append(rest, b)
					break
				}
				if p.MediaType == "application/pdf" && p.Data != "" {
					// the file itself, in Messages' own tongue (#5452): a
					// base64 document takes a PDF only, so any other file
					// is still told of rather than turned away with a 400
					rest = append(rest, aBlock{Type: "document", Source: &blockSource{Type: "base64", MediaType: p.MediaType, Data: p.Data}})
				} else {
					rest = append(rest, aBlock{Type: "text", Text: attachmentText(*p)})
				}
			case Image:
				b := imageBlock(*p)
				b.CacheControl = partMark(p.cache)
				rest = append(rest, b)
			case ToolCall:
				// Anthropic takes a tool_use id only of [A-Za-z0-9_-]:
				// another vendor's call (Devin's "Bash:0#…") goes as
				// anthropicOutID makes it, its result named the same
				rest = append(rest, aBlock{Type: "tool_use", ID: anthropicOutID(p.ID), Name: p.Name, Input: argsOf(*p), CacheControl: partMark(p.cache)})
			case ToolResult:
				b := aBlock{Type: "tool_result", ToolUseID: anthropicOutID(p.CallID), IsError: p.IsError, CacheControl: partMark(p.cache)}
				if raw := resultAsSent(r, *p); raw != nil {
					// ToolSearch's answer, as Claude Code sent it
					b.Content = raw
				} else if len(p.Images) > 0 {
					// a tool_result holds images beside its text
					if strings.TrimSpace(p.Text) != "" {
						b.holds = append(b.holds, aBlock{Type: "text", Text: p.Text})
					}
					for _, im := range p.Images {
						b.holds = append(b.holds, imageBlock(im))
					}
				} else {
					b.Text = p.Text
				}
				results = append(results, b)
			case Thinking:
				if p.sealedBy(sealAnthropic) {
					rest = append(rest, aBlock{Type: "redacted_thinking", sealed: p.Sealed})
				} else if p.Signature != "" {
					rest = append(rest, aBlock{Type: "thinking", Thinking: p.Text, Signature: p.Signature})
				} else if replay && p.Text != "" {
					rest = append(rest, aBlock{Type: "thinking", Thinking: p.Text})
				}
			case ServerBlock:
				// DeepSeek's own API alone gets them back (serverBlocks)
				if r.serverBlocks && p.SealedBy == sealAnthropic && len(p.Sealed) > 0 {
					rest = append(rest, aBlock{Type: gjson.GetBytes(p.Sealed, "type").String(), sealed: p.Sealed})
				}
				// and Claude Code's deferred tools coming and going, to
				// Messages as they came (asSent)
				if r.asSent && p.SealedBy == sealDeferred && len(p.Sealed) > 0 {
					rest = append(rest, aBlock{Type: gjson.GetBytes(p.Sealed, "type").String(), sealed: p.Sealed})
				}
			}
		}
		role := m.Role
		if role != "assistant" && !(r.asSent && role == "system") {
			// a message of role system stays one only as the client sent
			// it to a Messages upstream (asSent): where the upstream turns
			// it away, forwardOnce learns and sends it as Claude Code's
			// relayed request goes (shapeTurnSystem)
			role = "user"
		}
		turns.add(role, results, rest)
	}
	// a conversation a client left with its exchange broken — a call whose
	// turn was interrupted, a result whose call it dropped — is mended, as
	// the Chat and Responses paths mend theirs, where Anthropic refuses it
	msgs := pairToolBlocks(turns.done())
	// Anthropic caches a prompt only up to a block marked for it, which a
	// request from another API (Codex's, a Chat client's) never has: the
	// conversation so far is marked at its last block, so the next turn,
	// which only adds to it, reads it from the cache; thinking can't be
	// marked. Two marks at most, with the one Claude's sign-in adds kept
	// within Anthropic's four. A request that brought cache_control of its
	// own (parseTranslated, #4571) is rebuilt with those instead: the
	// blocks the client marked stand marked again (the parts loop), the
	// tail and the system take the client's ttl, and none of magpie's own
	// are added — a mark the client put on thinking, which Anthropic does
	// not mark, or on a block the rebuild drops is left out. A request
	// that marks nothing (one that only mentions the field in its text)
	// is magpie's to mark, as before.
	mark := addedMark(r, model)
	var tail, systemMark map[string]string
	if c := r.clientCache; c == nil || c.count == 0 {
		tail, systemMark = mark, mark
	} else {
		if c.tail != "" {
			tail = cacheMark(c.tail)
		}
		if n := len(c.system); n > 0 {
			// the system's blocks are one text block in the rebuild: a
			// fixed system needs only its end marked, the last mark's ttl
			systemMark = cacheMark(c.system[n-1].TTL)
		}
	}
	if n := len(msgs); n > 0 && tail != nil {
		c := msgs[n-1].Content
		for i := len(c) - 1; i >= 0; i-- {
			if len(c[i].sealed) > 0 && deferredBlock(c[i].Type) && bytes.Contains(c[i].sealed, cacheControlField) {
				// the client's own tail mark, on a block that goes as it
				// came (asSent): one more would pass Anthropic's four
				break
			}
			if c[i].Type != "thinking" && c[i].Type != "redacted_thinking" && len(c[i].sealed) == 0 {
				c[i].CacheControl = tail
				break
			}
		}
	}
	// an assistant turn made only of unsigned thinking is nothing to Anthropic
	out := map[string]any{"model": model, "messages": msgs, "stream": r.Stream}
	if sys := systemAsSent(r, ownSystemMark(r, systemMark)); sys != nil {
		// the system in the client's blocks, its marks where it put them
		// (asSent): joined into one, Claude Code's billing line ran into
		// its identity line, which no relayed turn's prompt began with
		out["system"] = sys
	} else if r.System != "" {
		// the tools and system prompt, the same every turn, are cached
		// apart from the conversation
		out["system"] = []any{&aBlock{Type: "text", Text: r.System, CacheControl: systemMark}}
	}
	maxTokens := r.MaxTokens
	if maxTokens <= 0 {
		maxTokens = defaultMaxTokens // the model's own is filled in before (askedOutput)
	}
	// a client that turned reasoning off — Codex's or a Chat client's
	// effort none, which Effort reads as low — is sent thinking off, not a
	// low budget: it was thinking at 4096 tokens while the log said none
	// (#1636). A model that won't stop thinking is asked again as before
	// (forwardTranslated); thinkingOffAsTaken fits off to each Claude
	think := anthropicBodyThinks(r, model)
	if r.ThinkOff {
		out["thinking"] = map[string]any{"type": "disabled"}
	}
	if think && adaptiveOnly(model) {
		// Opus 4.7 and later leave the thinking text out unless asked
		// (display "omitted" by default), and a Chat or Responses client
		// that asked to reason would see none of it; OpenAI is asked for
		// its summary and the Claude subscription for summarized alike
		out["thinking"] = map[string]any{"type": "adaptive", "display": "summarized"}
		if e := r.Effort; e != "" {
			if e == "xhigh" && noXhigh(model) {
				e = "max"
			}
			out["output_config"] = map[string]any{"effort": e}
		}
	} else if think {
		budget := budgetOf(r.Effort)
		if r.MaxTokens > 0 {
			// the client's cap is what the model can write (Pi sends the
			// model's own output limit): the budget fits under it, leaving
			// room for the answer, as a raised max_tokens past what the
			// model takes is refused with a 400
			budget = min(budget, maxTokens-1024)
		} else if maxTokens < budget+4096 {
			maxTokens = budget + 4096
		}
		out["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
		if r.Effort != "" && outputEffortAt(host, model) {
			out["output_config"] = map[string]any{"effort": r.Effort}
		}
	} else if r.Temp != nil {
		out["temperature"] = *r.Temp
	} else if r.TopP != nil {
		out["top_p"] = *r.TopP
	}
	if e := r.OutputEffort; !think && e != "" && claudeTakesEffort(model) {
		// the effort a client sent with thinking off or not asked, which
		// such a Claude reads with or without thinking: dropped, it ran
		// at its default, and Opus 5.5, asked thinking off, at low (#6621)
		if e == "xhigh" && noXhigh(model) {
			e = "max"
		}
		out["output_config"] = map[string]any{"effort": e}
	}
	if s := r.Format.schema(); len(s) > 0 {
		oc, _ := out["output_config"].(map[string]any)
		if oc == nil {
			oc = map[string]any{}
		}
		oc["format"] = map[string]any{"type": "json_schema", "schema": s}
		out["output_config"] = oc
	}
	out["max_tokens"] = maxTokens
	if len(r.Stop) > 0 {
		out["stop_sequences"] = r.Stop
	}
	if len(r.Metadata) > 0 {
		out["metadata"] = r.Metadata
	}
	if len(r.Safeguards) > 0 && anthropicModel.MatchString(model) {
		// auto mode's review, which Claude alone does (automode.go)
		out["safeguards"] = r.Safeguards
	}
	// a history of calls with no tools to go with it, which Anthropic
	// turns away ("must define tools", undeclared_tools.go): each tool
	// it called is declared, and none of them may be called
	rTools := r.Tools
	stubbed := false
	if len(rTools) == 0 && !r.WebSearch {
		for _, n := range historyCallNames(r) {
			rTools = append(rTools, Tool{Name: n, Description: stubToolDescription})
			stubbed = true
		}
	}
	if len(rTools) > 0 || r.WebSearch {
		var tools []map[string]any
		placeholder := func(i int) {
			if r.asSent && r.placeholder != nil && i == min(r.placeholderAt, len(rTools)) {
				if t := toolAsSent(r.placeholder); t != nil {
					tools = append(tools, t)
				}
			}
		}
		for i, t := range rTools {
			placeholder(i)
			schema := t.Schema
			if len(schema) == 0 {
				schema = json.RawMessage(`{"type":"object","properties":{}}`)
			} else {
				schema = objectSchema(schema)
			}
			tool := map[string]any{"name": t.Name, "description": t.Description, "input_schema": schema}
			if r.asSent && t.Deferred {
				// loaded where ToolSearch, or a tool_addition, says, and
				// no part of the prompt's start until then
				tool["defer_loading"] = true
			}
			if r.asSent && t.cache != "" {
				tool["cache_control"] = cacheMark(t.cache)
			}
			tools = append(tools, tool)
		}
		placeholder(len(rTools))
		if r.System == "" && systemMark != nil {
			// the last tool the prompt starts with: a deferred one is
			// none of it
			for i := len(tools) - 1; i >= 0; i-- {
				if !deferredEntry(tools[i]) {
					tools[i]["cache_control"] = systemMark
					break
				}
			}
		}
		if r.WebSearch {
			tools = append(tools, map[string]any{"type": "web_search_20250305", "name": "web_search", "max_uses": 5})
		}
		out["tools"] = tools
		var tc map[string]any
		switch {
		case stubbed || r.ToolChoice == "none":
			tc = map[string]any{"type": "none"}
		case r.ToolChoice == "auto" || r.ToolChoice == "":
			if r.Parallel != nil && !*r.Parallel {
				tc = map[string]any{"type": "auto"}
			}
		case r.ToolChoice == "required":
			tc = map[string]any{"type": "any"}
		case strings.HasPrefix(r.ToolChoice, "name:"):
			tc = map[string]any{"type": "tool", "name": strings.TrimPrefix(r.ToolChoice, "name:")}
		}
		if tc != nil {
			if r.Parallel != nil && !*r.Parallel && tc["type"] != "none" {
				tc["disable_parallel_tool_use"] = true
			}
			out["tool_choice"] = tc
		}
	}
	b, _ := marshalBody(out, "messages")
	return b
}

// pairToolBlocks mends the tool exchange of a request built for a Messages
// upstream, as pairToolMessages does for a Chat one (#554) and
// pairToolItems for a relayed Responses request (#1341): Anthropic refuses
// a tool_use the next message's tool_results don't answer ("`tool_use` ids
// were found without `tool_result` blocks immediately after") and a
// tool_result naming a call it never saw ("unexpected `tool_use_id` found
// in `tool_result` blocks") — an interrupted turn or a client that dropped
// its calls leaves both behind, and a relay serving Claude over Messages
// passes the refusal on. A call left unanswered gets a synthetic result in
// the user message that follows, or one of its own where none does; an
// answer to no call becomes a text block, keeping what it said. A
// well-formed exchange is built exactly as it was.
func pairToolBlocks(msgs []aMessage) []aMessage {
	out := make([]aMessage, 0, len(msgs))
	var pending []string // the calls of the assistant message in hand

	// synthetic is a call's missing result
	synthetic := func(id string) aBlock {
		return aBlock{Type: "tool_result", ToolUseID: id, Text: interruptedTool, IsError: true}
	}
	// closeExchange answers the calls still open and ends the exchange
	closeExchange := func() {
		if len(pending) == 0 {
			return
		}
		blocks := make([]aBlock, len(pending))
		for i, id := range pending {
			blocks[i] = synthetic(id)
		}
		out = append(out, aMessage{Role: "user", Content: blocks})
		pending = pending[:0]
	}
	for _, m := range msgs {
		if m.Role == "system" {
			// a client's own system message, kept (asSent): no part of
			// the exchange
			out = append(out, m)
			continue
		}
		if m.Role == "assistant" {
			closeExchange()
			for i := range m.Content {
				if b := &m.Content[i]; b.Type == "tool_use" {
					pending = append(pending, b.ID)
				}
			}
			// words written after a call go before it (callsLast): a
			// Responses turn's message item after its function_call
			m.Content = blocksCallsLast(m.Content)
			out = append(out, m)
			continue
		}
		if answersCalls(m.Content, pending) {
			out = append(out, aMessage{Role: "user", Content: m.Content})
			pending = pending[:0]
			continue
		}
		open := make(map[string]bool, len(pending)) // the calls no result answered yet
		for _, id := range pending {
			open[id] = true
		}
		var kept, rest []aBlock
		for _, b := range m.Content {
			if b.Type != "tool_result" {
				rest = append(rest, b)
				continue
			}
			unanswered, called := open[b.ToolUseID]
			if !called {
				// answers no call of the exchange in hand — one another
				// request carried, that closed already, or never there
				rest = append(rest, resultSaid(b)...)
				continue
			}
			if !unanswered {
				continue // a second answer: the first stands
			}
			open[b.ToolUseID] = false
			kept = append(kept, b)
		}
		for _, id := range pending {
			if open[id] {
				kept = append(kept, synthetic(id))
			}
		}
		out = append(out, aMessage{Role: "user", Content: append(kept, rest...)})
		pending = pending[:0]
	}
	closeExchange()
	return out
}

// blocksCallsLast is callsLast for a built message's blocks: the ones
// after its first call that are neither a call, thinking, nor a sealed
// server block (ServerBlock) go before that call, an empty text block
// left out; blocks with none such come back as they are. Keeping sealed
// server blocks in place preserves DeepSeek's parallel search+tool_use
// segment order (e.g. [thinking, text, server_tool_use, tool_use,
// web_search_tool_result]) so DeepSeek does not treat a tool_use after
// web_search_tool_result as a new segment missing thinking (#9689). Only
// DeepSeek's own Anthropic API sets Request.serverBlocks, so other
// upstreams never carry sealed non-thinking blocks and stay unchanged.
func blocksCallsLast(blocks []aBlock) []aBlock {
	if callsLastAlready(blocks) {
		return blocks
	}
	var head, calls []aBlock
	called := false
	for _, b := range blocks {
		switch {
		case b.Type == "tool_use":
			called = true
			calls = append(calls, b)
		case !called:
			head = append(head, b)
		case b.Type == "thinking" || b.Type == "redacted_thinking" || len(b.sealed) > 0:
			calls = append(calls, b)
		default:
			if b.Type == "text" && strings.TrimSpace(b.Text) == "" {
				continue
			}
			head = append(head, b)
		}
	}
	return append(head, calls...)
}

// resultSaid is what a tool_result that answers no call keeps: its text as
// a text block, its images beside it as they came.
func resultSaid(b aBlock) []aBlock {
	if len(b.holds) > 0 {
		return b.holds
	}
	s := b.Text
	if len(b.Content) == 0 || json.Unmarshal(b.Content, &s) == nil {
		if strings.TrimSpace(s) == "" {
			s = "Tool result received."
		}
		return []aBlock{{Type: "text", Text: s}}
	}
	var blocks []aBlock
	if len(b.Content) > 0 && json.Unmarshal(b.Content, &blocks) == nil && len(blocks) > 0 {
		return blocks
	}
	return []aBlock{{Type: "text", Text: "Tool result received."}}
}

// anthropicDecoder keeps Anthropic's own web searches as search events,
// never calls of the client's. A tool_use block whose start carries its
// whole input, as a relay in front of another vendor's model may send it
// with no input_json_delta after
// (蓝猫 on Discord), keeps that input; Anthropic's own start has an empty
// one, its deltas after.
type anthropicDecoder struct {
	server map[int]bool
	whole  map[int]bool // the blocks whose start carried their input
	marked int          // how many blocks the two hold (mark)
	// Inputs are accumulated by block index, then matched to results by
	// the server tool's id, which may arrive after another search's call
	searchInputs map[int]*strings.Builder
	searches     map[string]*strings.Builder
	// Raw upstream server_tool_use blocks kept for multi-round replay
	serverRaw   map[int]string
	serverInput map[int]*strings.Builder
}

func (d *anthropicDecoder) decode(data string, emit func(Event)) error {
	// a server tool's block is no event yet, so replyKept hasn't counted it
	if max(d.marked, len(d.serverRaw)) > placesMost {
		return errPlacesTooMany()
	}
	if d.plain() && !strings.Contains(data, "content_block_start") && !strings.Contains(data, `\u`) {
		// no block of the server's or with its input whole is open, and
		// this is no block's start: nothing below would act on it, and
		// reading it here was a second whole decode of every delta
		return decodeAnthropic(data, emit)
	}
	var ev struct {
		Type         string `json:"type"`
		Index        int    `json:"index"`
		ContentBlock aBlock `json:"content_block"`
		Delta        struct {
			Type        string `json:"type"`
			PartialJSON string `json:"partial_json"`
		} `json:"delta"`
	}
	if decodeJSON([]byte(data), &ev) == nil {
		switch ev.Type {
		case "content_block_start":
			d.mark(d.server, ev.Index, ev.ContentBlock.Type == "server_tool_use")
			d.mark(d.whole, ev.Index, false)
			delete(d.searchInputs, ev.Index)
			delete(d.serverRaw, ev.Index)
			delete(d.serverInput, ev.Index)
			if b := ev.ContentBlock; b.Type == "server_tool_use" {
				if raw := gjson.Get(data, "content_block").Raw; raw != "" {
					if d.serverRaw == nil {
						d.serverRaw = map[int]string{}
						d.serverInput = map[int]*strings.Builder{}
					}
					d.serverRaw[ev.Index] = raw
					if !fullInput(b.Input) {
						d.serverInput[ev.Index] = &strings.Builder{}
					}
				}
			}
			if b := ev.ContentBlock; b.Type == "server_tool_use" && (b.Name == "web_search" || b.Name == "deepseek_web_search") && b.ID != "" {
				track := true
				if b.Name == "deepseek_web_search" && fullInput(b.Input) {
					if act := gjson.GetBytes(b.Input, "action").String(); act != "" && act != "search" {
						track = false
					}
				}
				if track {
					if d.searches == nil {
						d.searchInputs = map[int]*strings.Builder{}
						d.searches = map[string]*strings.Builder{}
					}
					input := &strings.Builder{}
					if fullInput(b.Input) {
						input.Write(b.Input)
						d.mark(d.whole, ev.Index, true)
					}
					d.searchInputs[ev.Index], d.searches[b.ID] = input, input
				}
			}
			if b := ev.ContentBlock; b.Type == "web_fetch_tool_result" {
				delete(d.searches, b.ToolUseID)
				if raw := gjson.Get(data, "content_block").Raw; raw != "" {
					emit(Event{Kind: KServerBlock, Name: sealAnthropic, Text: raw})
				}
				return nil
			}
			if b := ev.ContentBlock; b.Type == "web_search_tool_result" {
				if raw := gjson.Get(data, "content_block").Raw; raw != "" {
					emit(Event{Kind: KServerBlock, Name: sealAnthropic, Text: raw})
				}
				input := d.searches[b.ToolUseID]
				delete(d.searches, b.ToolUseID)
				if input == nil {
					return nil
				}
				var query struct {
					Action  string   `json:"action"`
					Query   string   `json:"query"`
					Queries []string `json:"queries"`
				}
				var results []struct {
					Type string `json:"type"`
					Hit
				}
				if decodeJSON([]byte(input.String()), &query) != nil || decodeJSON(b.Content, &results) != nil || results == nil {
					return nil // an error result is no completed search
				}
				if query.Action != "" && query.Action != "search" {
					return nil
				}
				q := query.Query
				if q == "" && len(query.Queries) > 0 {
					q = strings.Join(query.Queries, "; ")
				}
				hits := make([]Hit, 0, len(results))
				for _, r := range results {
					if r.Type == "web_search_result" && r.URL != "" {
						hits = append(hits, r.Hit)
					}
				}
				emit(Event{Kind: KSearch, Text: q, Hits: hits})
				return nil
			}
			if ev.ContentBlock.Type == "tool_use" && fullInput(ev.ContentBlock.Input) {
				if err := decodeAnthropic(data, emit); err != nil {
					return err
				}
				d.mark(d.whole, ev.Index, true)
				emit(Event{Kind: KToolArgs, Text: string(ev.ContentBlock.Input)})
				return nil
			}
		case "content_block_delta", "content_block_stop":
			if d.server[ev.Index] {
				if ev.Delta.Type == "input_json_delta" {
					if input := d.searchInputs[ev.Index]; input != nil && !d.whole[ev.Index] {
						input.WriteString(ev.Delta.PartialJSON)
					}
					if sb := d.serverInput[ev.Index]; sb != nil {
						sb.WriteString(ev.Delta.PartialJSON)
					}
				}
				if ev.Type == "content_block_stop" {
					delete(d.searchInputs, ev.Index)
					if raw := d.serverRaw[ev.Index]; raw != "" {
						delete(d.serverRaw, ev.Index)
						if sb := d.serverInput[ev.Index]; sb != nil {
							delete(d.serverInput, ev.Index)
							if in := strings.TrimSpace(sb.String()); in != "" && json.Valid([]byte(in)) {
								if _, found, ok := topMember([]byte(raw), "input"); ok && found {
									raw = string(withTopValue([]byte(raw), "input", []byte(in)))
								} else {
									raw = string(withFields([]byte(raw), map[string]any{"input": json.RawMessage(in)}))
								}
							}
						}
						emit(Event{Kind: KServerBlock, Name: sealAnthropic, Text: raw})
					}
				}
				return nil
			}
			if d.whole[ev.Index] && ev.Delta.Type == "input_json_delta" {
				return nil // the input came whole already
			}
		}
	}
	return decodeAnthropic(data, emit)
}

// plain is whether no open block needs this decoder: none is the
// server's own, none had its input whole at its start. It is asked at
// every event, so they are counted, not looked through.
func (d *anthropicDecoder) plain() bool { return d.marked == 0 }

// mark puts block i in of, one of server and whole, or takes it out.
func (d *anthropicDecoder) mark(of map[int]bool, i int, on bool) {
	if of[i] == on {
		return
	}
	if on {
		of[i] = true
		d.marked++
	} else {
		delete(of, i)
		d.marked--
	}
}

// fullInput says whether a tool_use start's input is the call's own: an
// object with something in it.
func fullInput(in json.RawMessage) bool {
	var m map[string]any
	return decodeJSON(in, &m) == nil && len(m) > 0
}

// decodeAnthropic turns an Anthropic event stream into events.
func decodeAnthropic(data string, emit func(Event)) error {
	if e, ok := anthropicDeltaInPlace(data); ok {
		emit(e)
		return nil
	}
	return decodeAnthropicDecoded(data, emit)
}

// deltaCountsPrompt is whether a message_delta, data, with usage u,
// counts the reply's prompt, so its input, cache reads and writes stand
// for the reply's in place of message_start's (Usage.restart), a zero
// among them too. It does when its usage names input_tokens, at 0 too,
// and its input, cache reads and writes come to more than 0. A
// message_start may hold another magpie's estimate (startUsage), all of
// it as input; a message_delta that then counts the prompt as read from
// the cache, input 0, left the estimate standing as input beside the
// read: a chained magpie's Chat client was told the estimate and the
// read as its prompt, near twice the context, and compacted at half its
// window, and the ledger booked the estimate as input (plugins#2699).
// One naming no input_tokens (output alone, or the cache alone, as
// Grok Build's upstream did, start_usage.go) or counting 0 in all three
// leaves message_start's counts, the estimate too, as they were.
func deltaCountsPrompt(data []byte, u aUsage) bool {
	if u.InputTokens+u.CacheReadInputTokens+u.CacheCreationInputTokens == 0 {
		return false
	}
	usage, found, ok := topMember(data, "usage")
	if !found || !ok {
		return false
	}
	_, named, _ := topMember(usage, "input_tokens")
	return named
}

// decodeAnthropicDecoded is decodeAnthropic by decoding the event whole.
func decodeAnthropicDecoded(data string, emit func(Event)) error {
	var ev struct {
		Type    string `json:"type"`
		Message struct {
			ID    string `json:"id"`
			Model string `json:"model"`
			Usage aUsage `json:"usage"`
		} `json:"message"`
		Index        int `json:"index"`
		ContentBlock struct {
			Type string `json:"type"`
			ID   string `json:"id"`
			Name string `json:"name"`
			Text string `json:"text"`
			// thinking
			Thinking  string `json:"thinking"`
			Signature string `json:"signature"`
		} `json:"content_block"`
		Delta struct {
			Type            string  `json:"type"`
			Text            string  `json:"text"`
			PartialJSON     string  `json:"partial_json"`
			Thinking        string  `json:"thinking"`
			EstimatedTokens *int    `json:"estimated_tokens"`
			Signature       string  `json:"signature"`
			StopReason      string  `json:"stop_reason"`
			StopSequence    *string `json:"stop_sequence"`
			// auto mode's review of the reply's calls (automode.go)
			SafeguardResults json.RawMessage `json:"safeguard_results"`
			StopDetails      json.RawMessage `json:"stop_details"`
		} `json:"delta"`
		Usage aUsage `json:"usage"`
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := decodeJSON([]byte(data), &ev); err != nil {
		// keep going: pings and unknown shapes are harmless, but an
		// error in a shape of its own is still the reply's end (#1933)
		if e, ok := carriedError(data); ok {
			emit(e)
		}
		return nil
	}
	switch ev.Type {
	case "message_start":
		emit(Event{Kind: KStart, MsgID: ev.Message.ID, Model: ev.Message.Model, Usage: ev.Message.Usage.usage()})
	case "content_block_start":
		switch ev.ContentBlock.Type {
		case "tool_use":
			emit(Event{Kind: KToolStart, ID: ev.ContentBlock.ID, Name: ev.ContentBlock.Name})
		case "text":
			if ev.ContentBlock.Text != "" {
				emit(Event{Kind: KText, Text: ev.ContentBlock.Text})
			}
		case "thinking":
			// a block of its own, even signed with no text in it, or
			// right after another (#1445)
			emit(Event{Kind: KThinkStart})
			if ev.ContentBlock.Thinking != "" {
				emit(Event{Kind: KThink, Text: ev.ContentBlock.Thinking})
			}
			if ev.ContentBlock.Signature != "" {
				emit(Event{Kind: KSig, Name: sealAnthropic, Text: ev.ContentBlock.Signature})
			}
		case "redacted_thinking":
			// sealed whole: it goes on as it came, to Messages only
			var whole struct {
				Block json.RawMessage `json:"content_block"`
			}
			if decodeJSON([]byte(data), &whole) == nil && len(whole.Block) > 0 {
				emit(Event{Kind: KSealed, Name: sealAnthropic, Text: string(whole.Block)})
			}
		}
	case "content_block_delta":
		switch ev.Delta.Type {
		case "text_delta":
			emit(Event{Kind: KText, Text: ev.Delta.Text})
		case "input_json_delta":
			emit(Event{Kind: KToolArgs, Text: ev.Delta.PartialJSON})
		case "thinking_delta":
			emit(Event{Kind: KThink, Text: ev.Delta.Thinking, Estimated: ev.Delta.EstimatedTokens})
		case "signature_delta":
			emit(Event{Kind: KSig, Name: sealAnthropic, Text: ev.Delta.Signature})
		}
	case "message_delta":
		if ev.Delta.StopReason != "" {
			emit(Event{Kind: KStop, Stop: stopFromAnthropic(ev.Delta.StopReason), AnthropicStop: ev.Delta.StopReason, StopSequence: ev.Delta.StopSequence})
		}
		var review json.RawMessage
		if r := ev.Delta.SafeguardResults; len(r) > 0 && string(r) != "null" {
			review = r
		}
		u := ev.Usage.usage()
		u.restart = deltaCountsPrompt([]byte(data), ev.Usage)
		emit(Event{Kind: KUsage, Usage: u, SafeguardResults: review, StopDetails: stopDetails(ev.Delta.StopDetails)})
	case "error":
		code, status, said := filterRefused(data)
		if status == 0 {
			// its type and words, not its message alone: an
			// overloaded_error said in other words failed as a 502 (#9421)
			status = eventStatus(data)
		}
		emit(Event{Kind: KError, Text: provider.SaidTyped(cmp.Or(ev.Error.Message, ev.Error.Type, streamErrorText(data)), []byte(data)), Code: code, Status: status, Said: said,
			Resets: saidResets(data, time.Now()), VendorCode: streamErrorCode(data, code), ErrType: streamErrType(data)})
	}
	return nil
}

type aUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	// CacheCreation splits the cache writes by how long they are kept,
	// which Anthropic bills apart: 1.25× input for 5 minutes, 2× for an
	// hour
	CacheCreation *aCacheCreation `json:"cache_creation,omitempty"`
	// CacheUnknown: a plugin's usage saying its vendor gave no cache
	// counts (magpie_cache_unknown), so the zero above is not a miss:
	// Kiro caches but tells only credits, never tokens (zeewell on X).
	// anthropic() leaves it false: only another magpie is told
	// (usage_marks.go).
	CacheUnknown bool `json:"magpie_cache_unknown,omitempty"`
	// OutputTokensDetails says how many of the output tokens were
	// thinking, as Copilot counts them on a message_delta: the reasoning
	// count the other protocols' usage carries (completion_tokens_details,
	// Gemini's thoughtsTokenCount) and the Claude subscription's cliUsage
	// reads from Claude Code. A vendor that leaves it out is told by its
	// stream (hidesReasoning, #4545)
	OutputTokensDetails *aOutputDetails `json:"output_tokens_details,omitempty"`
	// ServerToolUse says how many web searches the reply ran with its
	// provider's own tool, as Anthropic tells them (#5448, #9584); none
	// run, no field
	ServerToolUse *aServerToolUse `json:"server_tool_use,omitempty"`
	// Iterations lists the reply's sampling steps when a server-side tool
	// ran one of its own: Anthropic's advisor tool. The counts above are
	// the executor's alone; an advisor_message entry is the advisor
	// model's call, billed at its rates and in no total above (#6977).
	// It is read, never told: anthropic() leaves it out.
	Iterations []aIteration `json:"iterations,omitempty"`
	// Quota: as cUsage's. It is read, never told: anthropic() leaves it
	// out.
	Quota json.RawMessage `json:"quota,omitempty"`
	// Estimated: how much of the counts above a plugin told the client
	// without its vendor counting them for this reply, as cUsage's
	// MagpieEstimated, the cache too: the agy-cli plugin's tool drained
	// from a generation that already ran is told that generation's
	// window as read, which Claude Code reads as how full its context
	// is, while no model call ran for it (plugins#1917, #8773). Told,
	// never booked (Usage.real). anthropic() leaves it out: only another
	// magpie is told (usage_marks.go).
	Estimated *aCounts `json:"magpie_estimated,omitempty"`
	// Deferred: what a plugin or multi-call turn counted of earlier
	// upstream calls the counts above leave out, as cUsage's
	// MagpieDeferred: agy-cli's reply that spans two native calls tells
	// the latest call's prompt, the context's size, and the earlier
	// call's comes here. Booked in Usage.billed and told apart as
	// usage.magpie_deferred (billable, never context; #9584).
	Deferred *aCounts `json:"magpie_deferred,omitempty"`
	// MagpieSearches: as cUsage's, read into Usage.searches and told as
	// server_tool_use.web_search_requests; anthropic() leaves this field 0.
	MagpieSearches int `json:"magpie_searches,omitempty"`
}

// aCounts is a plugin's private count of a reply's tokens, in Anthropic's
// names (aUsage's Estimated and Deferred).
type aCounts struct {
	InputTokens              int             `json:"input_tokens"`
	OutputTokens             int             `json:"output_tokens"`
	CacheReadInputTokens     int             `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int             `json:"cache_creation_input_tokens"`
	CacheCreation            *aCacheCreation `json:"cache_creation,omitempty"`
}

// usage is c as magpie counts, nil when it counts nothing.
func (c *aCounts) usage() *Usage {
	if c == nil {
		return nil
	}
	u := Usage{Input: max(c.InputTokens, 0), Output: max(c.OutputTokens, 0),
		CacheRead: max(c.CacheReadInputTokens, 0), CacheWrite: max(c.CacheCreationInputTokens, 0)}
	if cc := c.CacheCreation; cc != nil {
		m5, h := max(cc.Ephemeral5m, 0), max(cc.Ephemeral1h, 0)
		u.CacheWrite = max(u.CacheWrite, m5+h)
		u.CacheWrite1h = min(h, u.CacheWrite)
	}
	if u == (Usage{}) {
		return nil
	}
	return &u
}

func (u *Usage) aCounts() *aCounts {
	if u == nil || u.Input+u.Output+u.CacheRead+u.CacheWrite == 0 {
		return nil
	}
	out := &aCounts{InputTokens: u.Input, OutputTokens: u.Output,
		CacheReadInputTokens: u.CacheRead, CacheCreationInputTokens: u.CacheWrite}
	if h := min(u.CacheWrite1h, u.CacheWrite); h > 0 {
		out.CacheCreation = &aCacheCreation{Ephemeral5m: u.CacheWrite - h, Ephemeral1h: h}
	}
	return out
}

// aIteration is one entry of usage.iterations: "message" for the
// executor's own sampling, "advisor_message" for an advisor call, with
// the model that ran it.
type aIteration struct {
	Type                     string          `json:"type"`
	Model                    string          `json:"model,omitempty"`
	InputTokens              int             `json:"input_tokens"`
	OutputTokens             int             `json:"output_tokens"`
	CacheReadInputTokens     int             `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int             `json:"cache_creation_input_tokens"`
	CacheCreation            *aCacheCreation `json:"cache_creation,omitempty"`
}

type aCacheCreation struct {
	Ephemeral5m int `json:"ephemeral_5m_input_tokens"`
	Ephemeral1h int `json:"ephemeral_1h_input_tokens"`
}

type aOutputDetails struct {
	ThinkingTokens int `json:"thinking_tokens"`
}

type aServerToolUse struct {
	WebSearchRequests int `json:"web_search_requests"`
}

func (u aUsage) usage() Usage {
	out := Usage{Input: u.InputTokens, Output: u.OutputTokens, CacheRead: u.CacheReadInputTokens, CacheWrite: u.CacheCreationInputTokens, cacheUnknown: u.CacheUnknown,
		Counted: quotaModel(u.Quota)}
	if c := u.CacheCreation; c != nil {
		out.cacheCreationReported = true
		out.cacheCreationHasCounts = c.Ephemeral5m+c.Ephemeral1h > 0
		out.CacheWrite = max(out.CacheWrite, c.Ephemeral5m+c.Ephemeral1h)
		out.CacheWrite1h = c.Ephemeral1h
	}
	if d := u.OutputTokensDetails; d != nil {
		out.Reasoning = d.ThinkingTokens
	}
	if u.ServerToolUse != nil && u.ServerToolUse.WebSearchRequests > 0 {
		out.searches = u.ServerToolUse.WebSearchRequests
	}
	if u.MagpieSearches > out.searches {
		out.searches = u.MagpieSearches
	}
	out.Estimated, out.Deferred = u.Estimated.usage(), u.Deferred.usage()
	// the list is cumulative, so one with no advisor call in it says
	// nothing that replaces an earlier one's
	if len(u.Iterations) > 0 {
		a := &advisedUse{}
		for _, it := range u.Iterations {
			if it.Type != "advisor_message" {
				continue
			}
			use := aUsage{InputTokens: it.InputTokens, OutputTokens: it.OutputTokens, CacheReadInputTokens: it.CacheReadInputTokens,
				CacheCreationInputTokens: it.CacheCreationInputTokens, CacheCreation: it.CacheCreation}.usage()
			// a copy: a stream's reader decodes an event where it lies
			// (sniffOnce.decode), and this outlives it
			a.calls = append(a.calls, advisorCall{served: strings.Clone(it.Model), use: use})
		}
		if len(a.calls) > 0 {
			out.advised = a
		}
	}
	return out
}

// anthropic is the usage as Anthropic says it, the cache writes split by
// how long they are kept when upstream reported TTLs or some were for an
// hour, and the thinking among the output tokens when the upstream counted
// its reasoning.
func (u Usage) anthropic() aUsage {
	out := aUsage{InputTokens: u.Input, OutputTokens: u.Output, CacheReadInputTokens: u.CacheRead, CacheCreationInputTokens: u.CacheWrite}
	if h := min(u.CacheWrite1h, u.CacheWrite); u.cacheCreationReported || h > 0 {
		out.CacheCreation = &aCacheCreation{Ephemeral5m: u.CacheWrite - h, Ephemeral1h: h}
	}
	if u.Reasoning > 0 {
		out.OutputTokensDetails = &aOutputDetails{ThinkingTokens: u.Reasoning}
	}
	if u.searches > 0 {
		out.ServerToolUse = &aServerToolUse{WebSearchRequests: u.searches}
	}
	out.Deferred = u.Deferred.aCounts()
	if u.marked {
		out.Estimated, out.CacheUnknown = u.Estimated.aCounts(), u.cacheUnknown
	}
	return out
}

func stopFromAnthropic(s string) string {
	switch s {
	case "max_tokens", "model_context_window_exceeded":
		// the second is Claude 4.5+ running into its context window
		// before max_tokens: the reply is cut short all the same
		return "length"
	case "tool_use",
		// an Anthropic-shaped relay in front of another vendor's model,
		// passing on OpenAI's reasons as they came (蓝猫 on Discord)
		"tool_calls", "function_call":
		return "tool"
	case "length":
		return "length"
	case "refusal", "content_filter", "content-filter":
		return "filter"
	}
	return "stop"
}

func stopToAnthropic(s string) string {
	switch s {
	case "length":
		return "max_tokens"
	case "tool":
		return "tool_use"
	case "filter":
		return "refusal"
	}
	return "end_turn"
}

// anthropicStop is the reply's Messages stop_reason and stop_sequence: a
// Messages reason the shared Stop vocabulary folds (stop_sequence,
// pause_turn, model_context_window_exceeded) comes back as it was, unless
// a later event or a tool call read from the text changed the ending.
// Other APIs' finish reasons get the usual Messages mapping.
func (res Result) anthropicStop() (string, *string) {
	stop := stopToAnthropic(res.Stop)
	switch res.AnthropicStop {
	case "stop_sequence", "pause_turn", "model_context_window_exceeded":
		if stopFromAnthropic(res.AnthropicStop) == res.Stop {
			stop = res.AnthropicStop
		}
	}
	if stop == "stop_sequence" {
		return stop, res.StopSequence
	}
	return stop, nil
}

// anthropicEncoder writes events as an Anthropic event stream.
type anthropicEncoder struct {
	id    string
	w     *sseWriter
	model string
	index int
	open  Kind // kind of the open content block, "" when none
	args  bool // the open tool block got arguments
	// fresh: a thinking block began upstream (KThinkStart), to be opened
	// apart from the one open with what it says first
	fresh   bool
	started bool
	pinged  time.Time // the last ping keepalive sent
	col     collector
	// cite cuts the text said after a search into lines, each naming a
	// page found its own block with citations (search_cite.go); cited:
	// the open text block is such a line's
	cite  citer
	cited bool
	// req is the client's request: whether message_start tells its
	// estimated prompt when the upstream counted none by then (startUsage),
	// and whether the counts say which are estimates (marked)
	req *Request
	// out is the buffer deltaOf writes each delta into, kept for the next
	out []byte
}

// anthropicID is a reply's id as Anthropic's API gives one, msg_…: an
// OpenAI-shaped upstream's chatcmpl-… (a plugin's provider, a relay) reads
// as a built-in's does.
func anthropicID(id string) string {
	if id == "" {
		return "msg_" + newID()
	}
	if strings.HasPrefix(id, "msg_") {
		return id
	}
	return "msg_" + strings.TrimPrefix(id, "chatcmpl-")
}

// Anthropic's Messages API, and Claude Code with it, takes a tool_use id
// only of [A-Za-z0-9_-]: Claude Code drops a call whose id has another
// character, and the turn fails "could not be parsed" (#1304). Other
// vendors' ids can have one (Devin's "Bash:0#a65b…", a plugin's or a
// relay's), so a call's id goes to an Anthropic client as anthropicOutID
// makes it, and an id that comes back in the client's request is turned
// back by anthropicInID, so the upstream that made the call gets its own
// id on the next turn. An id that is already
// safe goes both ways byte for byte, and Devin's "dv_…" ids, safe already,
// are not encoded twice.
const anthropicIDMark = "mp_"

func anthropicOutID(id string) string {
	if id == "" {
		return id
	}
	return safeCallID(anthropicIDMark, id)
}

func anthropicInID(id string) string {
	// an id a relayed reply's was salted to (saltCallID, #4910) goes to a
	// translated upstream as the client holds it: unique, and safe as it
	// is, where decoding it would hand the upstream the salt's NUL
	if _, salted := unsaltCallID(id); salted {
		return id
	}
	return rawCallID(anthropicIDMark, id)
}

// safeCallID is id as one of [A-Za-z0-9_-] only: an id with another
// character, or one beginning with mark, is mark and its base64url, which
// rawCallID turns back; any other id is itself. It keeps no state, so an
// id comes back the same from any request, after any restart.
func safeCallID(mark, id string) string {
	if safeIDChars.MatchString(id) && !strings.HasPrefix(id, mark) {
		return id
	}
	return mark + base64.RawURLEncoding.EncodeToString([]byte(id))
}

// rawCallID is the id safeCallID was given for id, or id itself when
// safeCallID didn't make it.
func rawCallID(mark, id string) string {
	if !strings.HasPrefix(id, mark) || !safeIDChars.MatchString(id) {
		return id
	}
	raw, err := base64.RawURLEncoding.DecodeString(id[len(mark):])
	if err != nil || len(raw) == 0 || !utf8.Valid(raw) || safeCallID(mark, string(raw)) != id {
		return id
	}
	return string(raw)
}

var safeIDChars = lazyre.New(`^[A-Za-z0-9_-]+$`)

func (e *anthropicEncoder) start(ev Event) {
	if e.started {
		return
	}
	e.started = true
	id := anthropicID(ev.MsgID)
	e.id = id
	model := ev.Model
	if model == "" {
		model = e.model
	}
	e.w.event("message_start", map[string]any{"type": "message_start", "message": map[string]any{
		"id": id, "type": "message", "role": "assistant", "model": model, "content": []any{},
		"stop_reason": nil, "stop_sequence": nil, "usage": startUsage(ev.Usage, e.req)}})
}

func (e *anthropicEncoder) close() {
	if e.open == "" {
		return
	}
	if e.open == ToolCall && !e.args {
		e.w.event("content_block_delta", map[string]any{"type": "content_block_delta", "index": e.index,
			"delta": map[string]any{"type": "input_json_delta", "partial_json": "{}"}})
	}
	e.w.event("content_block_stop", map[string]any{"type": "content_block_stop", "index": e.index})
	e.index++
	e.open = ""
}

func (e *anthropicEncoder) openBlock(k Kind, block map[string]any) {
	if e.open == k && k != ToolCall {
		return
	}
	e.close()
	e.args, e.fresh = false, false
	block["type"] = map[Kind]string{Text: "text", Thinking: "thinking", ToolCall: "tool_use"}[k]
	e.w.event("content_block_start", map[string]any{"type": "content_block_start", "index": e.index, "content_block": block})
	e.open = k
}

// thinking makes the open block a thinking block: the one open, unless a
// new one has begun since (KThinkStart).
func (e *anthropicEncoder) thinking() {
	if e.fresh {
		e.close()
		e.fresh = false
	}
	// signed empty where it starts, as Anthropic's own stream starts one:
	// its signature_delta, if any, comes before the block's stop, and a
	// client that reads the field as required (Grok Build) turns a block
	// without it away (thinking_signature.go). The block's map is made
	// only to open one: made for every piece, it was garbage at once.
	if e.open != Thinking {
		e.openBlock(Thinking, map[string]any{"thinking": "", "signature": ""})
	}
}

// openText makes the open block a text block, as openBlock does, with
// the block's map made only when one opens.
func (e *anthropicEncoder) openText() {
	if e.open != Text {
		e.openBlock(Text, map[string]any{"text": ""})
	}
}

func (e *anthropicEncoder) delta(d map[string]any) {
	e.w.event("content_block_delta", map[string]any{"type": "content_block_delta", "index": e.index, "delta": d})
}

// deltaOf is delta of {field: text, "type": kind}, written as json.Marshal
// writes those maps (keys in order) into a buffer the encoder keeps: a
// reply's every piece of text, thinking or tool arguments made two maps
// and a Marshal of them, sorting their keys by reflection.
func (e *anthropicEncoder) deltaOf(field, kind, text string) {
	const head = "event: content_block_delta\ndata: {\"delta\":{\""
	const tail = `,"type":"content_block_delta"}` + "\n\n"
	b := slices.Grow(e.out[:0], len(head)+len(field)+2+jsonStringSize(text)+
		len(`,"type":""},"index":`)+len(kind)+20+len(tail))
	b = append(b, head...)
	b = append(b, field...)
	b = append(b, '"', ':')
	b = appendJSONString(b, text)
	b = append(b, `,"type":"`...)
	b = append(b, kind...)
	b = append(b, `"},"index":`...)
	b = strconv.AppendInt(b, int64(e.index), 10)
	b = append(b, tail...)
	e.out = b
	e.w.raw(b)
}

// sayCited says a line of text after a search (citer): a line that cites
// a page is a text block of its own, its citations first, as Anthropic's
// stream gives them (citations_delta); one that cites none goes on in the
// open text block unless that block cites; the whitespace left at the end
// (tail) goes on whatever text block is open.
func (e *anthropicEncoder) sayCited(text string, cites []map[string]any, tail bool) {
	switch {
	case len(cites) > 0:
		e.close()
		e.openBlock(Text, map[string]any{"text": ""})
		e.cited = true
		for _, c := range cites {
			e.delta(map[string]any{"type": "citations_delta", "citation": c})
		}
	case tail && e.open == Text:
	default:
		if e.cited {
			e.close()
		}
		e.openText()
		e.cited = false
	}
	e.deltaOf("text", "text_delta", text)
}

func (e *anthropicEncoder) event(ev Event) {
	if ev.Kind != KStart && !e.started {
		e.start(Event{})
	}
	switch ev.Kind {
	case KText, KUsage, KStart, KTextSig, KStop, KAlive:
	default:
		// anything else ends the text: its last line is said
		e.cite.flush(e.sayCited)
	}
	switch ev.Kind {
	case KStart:
		e.start(ev)
	case KText:
		if ev.Text == "" {
			return
		}
		if e.cite.on() {
			e.cite.feed(ev.Text, e.sayCited)
			break
		}
		e.openText()
		e.deltaOf("text", "text_delta", ev.Text)
	case KThinkStart:
		// opened with what it says first: one that says nothing isn't
		e.fresh = true
		e.col.add(ev)
		return
	case KThink:
		if ev.Text == "" {
			if ev.Estimated == nil {
				return
			}
			// an empty thinking delta that carries the vendor's progress
			// count goes to the client as it came: the live beat that says
			// the think is moving, not silence (#5390)
			e.thinking()
			e.delta(map[string]any{"type": "thinking_delta", "thinking": "", "estimated_tokens": *ev.Estimated})
			return
		}
		e.thinking()
		if ev.Estimated == nil {
			e.deltaOf("thinking", "thinking_delta", ev.Text)
			break
		}
		e.delta(map[string]any{"type": "thinking_delta", "thinking": ev.Text, "estimated_tokens": *ev.Estimated})
	case KSig:
		// a block signed with no text goes as it came, signed (#1445)
		if e.open == Thinking || e.fresh {
			e.thinking()
			e.deltaOf("signature", "signature_delta", ev.Text)
		}
	case KSealed:
		if ev.Name == sealAnthropic {
			// a redacted_thinking block, whole as Anthropic wrote it
			e.close()
			e.fresh = false
			e.w.event("content_block_start", map[string]any{"type": "content_block_start", "index": e.index, "content_block": json.RawMessage(ev.Text)})
			e.w.event("content_block_stop", map[string]any{"type": "content_block_stop", "index": e.index})
			e.index++
		}
	case KToolStart:
		id := ev.ID
		if id == "" {
			id = "toolu_" + newID()
		}
		e.openBlock(ToolCall, map[string]any{"id": anthropicOutID(id), "name": ev.Name, "input": map[string]any{}})
	case KToolArgs:
		if e.open == ToolCall && ev.Text != "" {
			e.args = true
			e.deltaOf("partial_json", "input_json_delta", ev.Text)
		}
	case KSearch:
		// as Anthropic's own web search tells it, which Claude Code's
		// WebSearch counts and takes its links from
		e.close()
		id := "srvtoolu_" + newID()
		query, _ := json.Marshal(map[string]string{"query": ev.Text})
		e.w.event("content_block_start", map[string]any{"type": "content_block_start", "index": e.index,
			"content_block": map[string]any{"type": "server_tool_use", "id": id, "name": "web_search", "input": map[string]any{}}})
		e.delta(map[string]any{"type": "input_json_delta", "partial_json": string(query)})
		e.w.event("content_block_stop", map[string]any{"type": "content_block_stop", "index": e.index})
		e.index++
		e.w.event("content_block_start", map[string]any{"type": "content_block_start", "index": e.index,
			"content_block": searchResultBlock(id, ev.Hits)})
		e.cite.hits = append(e.cite.hits, ev.Hits...)
		e.w.event("content_block_stop", map[string]any{"type": "content_block_stop", "index": e.index})
		e.index++
	case KFetch:
		// as Anthropic's own web_fetch tells it: its call with the URL,
		// then the page read (search_fetch_card.go)
		e.close()
		id := fetchCardID()
		e.w.event("content_block_start", map[string]any{"type": "content_block_start", "index": e.index,
			"content_block": fetchCallBlock(id, ev.Text, false)})
		e.delta(map[string]any{"type": "input_json_delta", "partial_json": ev.Text})
		e.w.event("content_block_stop", map[string]any{"type": "content_block_stop", "index": e.index})
		e.index++
		e.w.event("content_block_start", map[string]any{"type": "content_block_start", "index": e.index,
			"content_block": fetchResultBlock(id, ev.Hits, ev.Code)})
		e.w.event("content_block_stop", map[string]any{"type": "content_block_stop", "index": e.index})
		e.index++
	case KAdvice:
		// as Anthropic's own advisor tells it: its call, then its result
		e.close()
		e.w.event("content_block_start", map[string]any{"type": "content_block_start", "index": e.index,
			"content_block": map[string]any{"type": "server_tool_use", "id": ev.ID, "name": advisorTool, "input": map[string]any{}}})
		e.delta(map[string]any{"type": "input_json_delta", "partial_json": ""})
		e.w.event("content_block_stop", map[string]any{"type": "content_block_stop", "index": e.index})
		e.index++
		e.w.event("content_block_start", map[string]any{"type": "content_block_start", "index": e.index,
			"content_block": adviceBlock(ev.ID, ev.Text, ev.Code)})
		e.w.event("content_block_stop", map[string]any{"type": "content_block_stop", "index": e.index})
		e.index++
	case KError:
		e.close()
		failed := map[string]any{"type": streamErrorType(ev), "message": ev.Text}
		if code := cmp.Or(ev.Code, ev.VendorCode); code != "" {
			// preserve the upstream error type, including refusals, and
			// the vendor's own code for any other: insufficient_quota is
			// an account out of credit, where its type alone said a rate
			// limit (#9421)
			failed["code"] = code
		}
		saidError(failed, ev.Said)
		resetsSaid(failed, ev.Resets)
		e.w.event("error", map[string]any{"type": "error", "error": failed})
	}
	e.col.add(ev)
}

// keepalive is Anthropic's own: a ping event, which its SDKs skip and
// Claude Code's stream watchdog counts, at most one each pingEvery
// (Claude Code counts 30 in a row); a comment in between. Before
// message_start it is a comment too: the SDKs' MessageStream fails on
// any event before it ("Unexpected event order, got ping before
// message_start"), and Anthropic sends none.
func (e *anthropicEncoder) keepalive() {
	if !e.started || !e.pinged.IsZero() && time.Since(e.pinged) < pingEvery {
		e.w.comment("keepalive")
		return
	}
	e.pinged = time.Now()
	e.w.event("ping", map[string]any{"type": "ping"})
}

func (e *anthropicEncoder) finish() {
	if !e.started {
		e.start(Event{})
	}
	e.cite.flush(e.sayCited)
	e.close()
	res := e.col.finish()
	res.Usage.marked = e.req != nil && e.req.marked
	stop, sequence := res.anthropicStop()
	delta := map[string]any{"stop_reason": stop, "stop_sequence": sequence}
	if len(res.SafeguardResults) > 0 {
		delta["safeguard_results"] = res.SafeguardResults
	}
	if len(res.StopDetails) > 0 {
		delta["stop_details"] = res.StopDetails
	}
	e.w.event("message_delta", map[string]any{"type": "message_delta",
		"delta": delta,
		"usage": res.Usage.anthropic()})
	e.w.event("message_stop", map[string]any{"type": "message_stop"})
}

// renderAnthropic is the non-streaming reply.
func renderAnthropic(res Result, model string) []byte {
	content := []any{}
	var cite citer
	for _, p := range res.Parts {
		switch p.Kind {
		case Text:
			if p.Text == "" && p.Signature != "" {
				continue // only Gemini's signature, which is Gemini's
			}
			if cite.on() {
				content = append(content, citedBlocks(&cite, p.Text)...)
				continue
			}
			content = append(content, map[string]any{"type": "text", "text": p.Text})
		case Thinking:
			switch {
			case p.sealedBy(sealAnthropic):
				content = append(content, p.Sealed)
			case p.Text == "" && p.Signature == "":
				// another API's sealed reasoning, nothing to Messages
			default:
				content = append(content, map[string]any{"type": "thinking", "thinking": p.Text, "signature": p.Signature})
			}
		case ToolCall:
			id := p.ID
			if id == "" {
				id = "toolu_" + newID()
			}
			content = append(content, map[string]any{"type": "tool_use", "id": anthropicOutID(id), "name": p.Name, "input": argsOf(p)})
		case Search:
			id := "srvtoolu_" + newID()
			content = append(content,
				map[string]any{"type": "server_tool_use", "id": id, "name": "web_search", "input": map[string]any{"query": p.Text}},
				searchResultBlock(id, p.Hits))
			cite.hits = append(cite.hits, p.Hits...)
		case Fetch:
			id := fetchCardID()
			content = append(content, fetchCallBlock(id, p.Text, true), fetchResultBlock(id, p.Hits, p.Name))
		case Advice:
			content = append(content,
				map[string]any{"type": "server_tool_use", "id": p.ID, "name": advisorTool, "input": map[string]any{}},
				adviceBlock(p.ID, p.Text, p.Name))
		}
	}
	id := anthropicID(res.ID)
	if res.Model != "" {
		model = res.Model
	}
	stop, sequence := res.anthropicStop()
	reply := map[string]any{"id": id, "type": "message", "role": "assistant", "model": model,
		"content": content, "stop_reason": stop, "stop_sequence": sequence, "usage": res.Usage.anthropic()}
	if len(res.SafeguardResults) > 0 {
		reply["safeguard_results"] = res.SafeguardResults
	}
	if len(res.StopDetails) > 0 {
		reply["stop_details"] = res.StopDetails
	}
	b, _ := json.Marshal(reply)
	return b
}

// citedBlocks are the text blocks of text said after a search, as the
// stream's sayCited makes them.
func citedBlocks(c *citer, text string) []any {
	var blocks []any
	var open map[string]any // the last text block, while it may go on
	cited := false
	var said growing
	say := func(t string, cites []map[string]any, tail bool) {
		switch {
		case len(cites) > 0:
			open = map[string]any{"type": "text", "text": t, "citations": cites}
			blocks = append(blocks, open)
			cited = true
			return
		case tail && open != nil, open != nil && !cited:
			open["text"] = said.add(open["text"].(string), "", t)
			return
		}
		open = map[string]any{"type": "text", "text": t}
		blocks = append(blocks, open)
		cited = false
	}
	c.feed(text, say)
	c.flush(say)
	return blocks
}

// searchResultBlock is a web_search_tool_result block of the pages a
// search found.
func searchResultBlock(id string, hits []Hit) map[string]any {
	results := []map[string]any{}
	for _, h := range hits {
		// never the searcher's encrypted_content: it is sealed for the
		// vendor that searched, and the client would send it to another
		var age any
		if h.PageAge != "" {
			age = h.PageAge
		}
		results = append(results, map[string]any{"type": "web_search_result", "title": h.Title, "url": h.URL,
			"encrypted_content": "", "page_age": age})
	}
	return map[string]any{"type": "web_search_tool_result", "tool_use_id": id, "content": results}
}

// idSeq keeps ids made within one tick of the clock apart: Windows'
// clock moves in steps of up to 15.6ms and macOS's in microseconds, so
// the parallel calls of one Gemini chunk all got the same id.
var idSeq atomic.Uint32

// idClock is where newID reads the time; a test holds it still to stand in
// for a coarse clock.
var idClock = time.Now

func newID() string {
	return fmt.Sprintf("%x%08x", idClock().UnixNano(), idSeq.Add(1))
}

// objectSchema is a tool's input schema with no anyOf, oneOf or allOf at
// its root, which Anthropic's API refuses ("input_schema does not support
// oneOf, allOf, or anyOf at the top level"): Codex's codex_app
// automation_update has one, and Claude models behind Factory answered 400
// to every request offering it (#646). A schema that has none is sent as
// it came.
func objectSchema(schema json.RawMessage) json.RawMessage {
	if !bodyHas(schema, `Of"`) {
		return schema
	}
	var m map[string]any
	if decodeJSON(schema, &m) != nil || !provider.ObjectRoot(m) {
		return schema
	}
	b, err := json.Marshal(m)
	if err != nil {
		return schema
	}
	return b
}

// stopDetails is a reply's stop_details, or nil when it had none.
func stopDetails(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return raw
}
