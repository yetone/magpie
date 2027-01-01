package gateway

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/claudeseal"
	"github.com/yetone/magpie/internal/provider"
)

// ---- OpenAI Responses -------------------------------------------------------

type rItem struct {
	Type    string          `json:"type,omitempty"`
	Role    string          `json:"role,omitempty"`
	Content json.RawMessage `json:"content,omitempty"`
	// function_call / function_call_output
	ID        string          `json:"id,omitempty"`
	CallID    string          `json:"call_id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Namespace string          `json:"namespace,omitempty"`
	Arguments rArgs           `json:"arguments,omitempty"`
	Input     string          `json:"input,omitempty"` // custom_tool_call's
	Output    json.RawMessage `json:"output,omitempty"`
	Status    string          `json:"status,omitempty"`
	// tool_search_output: the tools Codex's search found, which the model
	// may call from then on
	Tools []rTool `json:"tools,omitempty"`
	// input_file as a standalone item: its file_data and filename sit on
	// the item itself, flat (a PDF the client drops straight into the
	// input array, #5452)
	FileData string `json:"file_data,omitempty"`
	FileID   string `json:"file_id,omitempty"`
	Filename string `json:"filename,omitempty"`
	// configuration_update's: an effort changed mid-thread
	Reasoning *struct {
		Effort string `json:"effort"`
	} `json:"reasoning,omitempty"`
	// reasoning
	Summary          []rText `json:"summary,omitempty"`
	EncryptedContent string  `json:"encrypted_content,omitempty"`
	// web_search_call
	Action *struct {
		Query   string `json:"query"`
		Sources []struct {
			URL string `json:"url"`
		} `json:"sources"`
	} `json:"action,omitempty"`
}

// rArgs is a call's arguments: a JSON string on a function_call, an object
// on Codex's tool_search_call.
type rArgs string

func (a *rArgs) UnmarshalJSON(b []byte) error {
	var s string
	if decodeJSON(b, &s) == nil {
		*a = rArgs(s)
	} else if string(b) != "null" {
		*a = rArgs(b)
	}
	return nil
}

type rText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// nestedName is the function a tool_choice names in Chat's shape, which a
// client declaring its tools so uses there too (#12015).
type nestedName struct {
	Name string `json:"name"`
}

type rTool struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
	Strict      *bool           `json:"strict,omitempty"`
	Function    *struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
		Strict      *bool           `json:"strict"`
	} `json:"function,omitempty"`
	Tools     []rTool  `json:"tools,omitempty"` // a namespace's
	Execution string   `json:"execution,omitempty"`
	Format    *rFormat `json:"format,omitempty"` // a custom tool's
	// ExternalWebAccess is a web_search tool's mode: false is Codex's
	// "cached", true its "live"
	ExternalWebAccess json.RawMessage `json:"external_web_access,omitempty"`
	// Filters / AllowedDomains / BlockedDomains scope a web_search tool by domain.
	Filters *struct {
		AllowedDomains []string `json:"allowed_domains,omitempty"`
		BlockedDomains []string `json:"blocked_domains,omitempty"`
	} `json:"filters,omitempty"`
	AllowedDomains []string `json:"allowed_domains,omitempty"`
	BlockedDomains []string `json:"blocked_domains,omitempty"`
}

// rFormat is what a custom (freeform) tool's input is: "text", or a
// "grammar" in a syntax ("lark", "regex") with its definition.
type rFormat struct {
	Type       string `json:"type"`
	Syntax     string `json:"syntax,omitempty"`
	Definition string `json:"definition,omitempty"`
}

// A custom tool takes free text, not JSON: Codex's apply_patch and, for
// the models its catalog puts in code mode (gpt-6.1-sol, gpt-6-luna…),
// exec, through which every other tool of Codex's is called (#534: offered
// none, the model said it had only the collaboration and wait tools). A
// model magpie translates for is offered it as a function taking the text
// as its one argument, and its call goes back to Codex as the
// custom_tool_call Codex runs, the text as its input.

// customSchema is the arguments a custom tool is offered as taking.
var customSchema = json.RawMessage(`{"type":"object","properties":{"input":{"type":"string","description":"The tool's free-form input, the whole of it, exactly as it is to be run."}},"required":["input"],"additionalProperties":false}`)

// customDescription is a custom tool's description as a function's: its
// own, what its input is, and the grammar the input follows.
func customDescription(t rTool) string {
	d := strings.TrimSpace(t.Description)
	if d != "" {
		d += "\n\n"
	}
	d += "Put the tool's whole free-form input, as it is to be run, in the `input` string; it is passed on as written, so it is not itself JSON."
	if f := t.Format; f != nil && f.Type == "grammar" && strings.TrimSpace(f.Definition) != "" {
		syntax := f.Syntax
		if syntax == "" {
			syntax = "the"
		}
		d += "\n\nThe input follows this " + syntax + " grammar:\n" + strings.TrimSpace(f.Definition)
	}
	return d
}

// customInput is the free-form input of a call the model made to a custom
// tool offered as a function: its input argument, else its only argument
// when that is a string (a relay that named the function's parameter
// otherwise), else what it gave.
func customInput(args string) string {
	var a struct {
		Input *string `json:"input"`
	}
	if decodeJSON([]byte(args), &a) == nil && a.Input != nil {
		return *a.Input
	}
	var str string
	if decodeJSON([]byte(args), &str) == nil {
		return str
	}
	var one map[string]json.RawMessage
	if decodeJSON([]byte(args), &one) == nil && len(one) == 1 {
		for _, v := range one {
			if decodeJSON(v, &str) == nil {
				return str
			}
		}
	}
	return args
}

// toolSearch is Codex's tool search. With it Codex names its MCP tools (the
// ChatGPT apps' among them) and its sub-agent tools only in the search's
// description, and hands the model the ones it searched for in a
// tool_search_output, instead of every schema on every request (#258).
// Codex runs the search itself ("execution": "client"): a model magpie
// translates for is offered it as the function it is, and its call goes
// back to Codex as the tool_search_call Codex runs.
const toolSearch = "tool_search"

// searchFound is what a model reads of a tool search's result: the tools it
// may call now, by the names it is offered them under.
func searchFound(tools []rTool) string {
	names := foundNames(tools)
	if len(names) == 0 {
		return "No tools matched the search."
	}
	return "These tools are now available to call: " + strings.Join(names, ", ")
}

// foundNames are the names the tools a search found are offered under, a
// namespace's flat (flatName), to say where they load (Part.Loads).
func foundNames(tools []rTool) []string {
	var names []string
	for _, t := range tools {
		switch t.Type {
		case "function", "custom":
			names = append(names, t.Name)
		case "namespace":
			for _, nt := range t.Tools {
				if nt.Type == "function" || nt.Type == "custom" {
					names = append(names, flatName(t.Name, nt.Name))
				}
			}
		}
	}
	return names
}

// flatName is the name a namespaced tool is offered to a model under,
// namespace__name, the same a Grok subscription is offered it under.
// unsealed is a tool's parameters without the "encrypted" marks Codex puts
// on some (spawn_agent's message): a translated request's calls go back to
// Codex as unsealed (callTo's encrypted_function_args), so an upstream that
// honours the mark must not seal them (#613).
func unsealed(schema json.RawMessage) json.RawMessage {
	if !bodyHas(schema, `"encrypted"`) {
		return schema
	}
	var v any
	if decodeJSON(schema, &v) != nil {
		return schema
	}
	var strip func(any)
	strip = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if _, ok := x["encrypted"].(bool); ok {
				delete(x, "encrypted")
			}
			for _, c := range x {
				strip(c)
			}
		case []any:
			for _, c := range x {
				strip(c)
			}
		}
	}
	strip(v)
	out, err := marshalPlain(v)
	if err != nil {
		return schema
	}
	return out
}

// asksSealing is a Responses request whose tools mark a parameter
// "encrypted" (MultiAgentV2's spawn_agent message): an upstream that
// honours the mark answers the call with that argument sealed.
func asksSealing(body []byte) bool {
	if !bodyHas(body, `"encrypted"`) {
		return false
	}
	var q struct {
		Tools []struct {
			Parameters json.RawMessage `json:"parameters"`
			Tools      []struct {
				Parameters json.RawMessage `json:"parameters"`
			} `json:"tools"`
		} `json:"tools"`
	}
	if decodeJSON(body, &q) != nil {
		return false
	}
	var mark func(any) bool
	mark = func(v any) bool {
		switch x := v.(type) {
		case map[string]any:
			if b, ok := x["encrypted"].(bool); ok && b {
				return true
			}
			for _, c := range x {
				if mark(c) {
					return true
				}
			}
		case []any:
			for _, c := range x {
				if mark(c) {
					return true
				}
			}
		}
		return false
	}
	marked := func(schema json.RawMessage) bool {
		var v any
		return bodyHas(schema, `"encrypted"`) && decodeJSON(schema, &v) == nil && mark(v)
	}
	for _, t := range q.Tools {
		if marked(t.Parameters) {
			return true
		}
		for _, nt := range t.Tools {
			if marked(nt.Parameters) {
				return true
			}
		}
	}
	return false
}

func flatName(namespace, name string) string {
	return provider.FlatName(namespace, name)
}

type rRequest struct {
	Model             string          `json:"model"`
	Instructions      string          `json:"instructions,omitempty"`
	Input             json.RawMessage `json:"input"`
	Tools             []rTool         `json:"tools,omitempty"`
	ToolChoice        json.RawMessage `json:"tool_choice,omitempty"`
	MaxOutputTokens   int             `json:"max_output_tokens,omitempty"`
	Temperature       *float64        `json:"temperature,omitempty"`
	TopP              *float64        `json:"top_p,omitempty"`
	Stream            bool            `json:"stream,omitempty"`
	ParallelToolCalls *bool           `json:"parallel_tool_calls,omitempty"`
	ServiceTier       string          `json:"service_tier,omitempty"`
	PromptCacheKey    string          `json:"prompt_cache_key,omitempty"`
	// PromptCacheRetention is OpenAI's "in_memory" or "24h": the client's
	// own say over how long its prompt stays cached (hourMarks)
	PromptCacheRetention string          `json:"prompt_cache_retention,omitempty"`
	Include              []string        `json:"include,omitempty"`
	ClientMetadata       json.RawMessage `json:"client_metadata,omitempty"`
	AccessPrograms       json.RawMessage `json:"access_programs,omitempty"`
	Text                 json.RawMessage `json:"text,omitempty"`
	Reasoning            *struct {
		Effort  string `json:"effort,omitempty"`
		Summary string `json:"summary,omitempty"`
	} `json:"reasoning,omitempty"`
}

// textFormat splits a Responses client's text into the rest of it and
// the format it asks the answer in (text.format), which is asked for again
// in each upstream's own words. A format of plain text stays where it was.
func textFormat(text json.RawMessage) (json.RawMessage, *Format) {
	var fields map[string]json.RawMessage
	if decodeJSON(text, &fields) != nil {
		return text, nil
	}
	f := openAIFormat(fields["format"])
	if f == nil {
		return text, nil
	}
	delete(fields, "format")
	if len(fields) == 0 {
		return nil, f
	}
	rest, _ := json.Marshal(fields)
	return rest, f
}

// sentRaw is a raw field the client sent, unless it sent null.
func sentRaw(v json.RawMessage) json.RawMessage {
	if t := strings.TrimSpace(string(v)); t == "" || t == "null" {
		return nil
	}
	return v
}

func parseResponses(body []byte) (*Request, error) { return readResponses(body, false) }

// readResponses is parseResponses; for facts (readFacts) it leaves out what
// they never read: the assistant's words, its calls' arguments and the
// tools' outputs, each decoded into strings of their own, and the copies
// of raw values a parse kept would need. Run on every request, a long
// Codex conversation's tool outputs were most of the parse (#3394).
func readResponses(body []byte, facts bool) (*Request, error) {
	return readResponsesFor(body, facts, false)
}

// readResponsesFor keeps instruction roles and positions on Responses-to-
// Responses turns. Other APIs keep their existing system/cache mapping.
func readResponsesFor(body []byte, facts, keepInstructions bool) (*Request, error) {
	decode := decodeJSON
	if facts {
		decode = decodeJSONFacts
	}
	// Responses Lite's tools, sent as the first input item (#350)
	body = liftAdditionalTools(body)
	var q rRequest
	if err := decode(body, &q); err != nil {
		return nil, fmt.Errorf("invalid request: %v", err)
	}
	r := &Request{Model: q.Model, System: q.Instructions, MaxTokens: q.MaxOutputTokens, Temp: q.Temperature,
		TopP: q.TopP, Stream: q.Stream, Parallel: q.ParallelToolCalls, Fast: q.ServiceTier == "priority" || q.ServiceTier == "ultrafast", Ultrafast: q.ServiceTier == "ultrafast", Tier: q.ServiceTier, CacheKey: q.PromptCacheKey, Include: q.Include,
		ClientMetadata: sentRaw(q.ClientMetadata), AccessPrograms: q.AccessPrograms}
	r.Text, r.Format = textFormat(sentRaw(q.Text))
	if q.Instructions != "" {
		r.systemParts = []string{q.Instructions}
	}
	// a Responses client's turns go to Claude with hour-long cache marks,
	// unless it asked for its prompt to be kept in memory only
	r.hourMarks = q.PromptCacheRetention != "in_memory"
	// the instruction roles the client sent stand where they stood, and go
	// back as they came (#2532)
	r.instructionsKept = keepInstructions
	if q.Reasoning != nil {
		r.Effort = responsesEffort(q.Reasoning.Effort)
		r.Thinking = true
		r.ThinkOff = strings.EqualFold(strings.TrimSpace(q.Reasoning.Effort), "none")
	}
	var found []rTool // what Codex's tool searches found
	var s string
	trimmedIn := trimJSON(q.Input)
	if (len(trimmedIn) == 0 || trimmedIn[0] != '[') && decodeJSON(q.Input, &s) == nil {
		r.Messages = append(r.Messages, Message{Role: "user", Parts: []Part{{Kind: Text, Text: s}}})
	} else {
		var items []rItem
		if err := decode(q.Input, &items); err != nil {
			return nil, fmt.Errorf("invalid input: %v", err)
		}
		// replied: the conversation has had a turn answered. Codex adds a
		// developer message where its context changed (world state, settings,
		// a model switch) and keeps it there; lifted into the system prompt it
		// changed the prompt's very start, so the whole conversation was
		// written to the vendor's cache again (Anthropic's system comes
		// first; a Claude subscription's waiting run is found by it) (#502)
		replied := false
		// mode: the conversation's latest Codex collaboration mode block;
		// sysModes: where in the system prompt those lifted into it are
		// (latestModeInSystem)
		var mode string
		var sysModes [][2]int
		var system growing
		var rawItems []json.RawMessage // decoded only for native standalone outputs and sealed reasoning
		for i, it := range items {
			if it.Role == "assistant" || strings.HasPrefix(it.Type, "function_call") || strings.HasPrefix(it.Type, "custom_tool_call") || strings.HasPrefix(it.Type, "tool_search") || it.Type == "reasoning" {
				replied = true
			}
			switch {
			case it.Type == "input_file":
				// a file part as its own item: dropped whole before, it
				// reached the model only when the request was relayed as
				// sent (#5452). A video rides the video machinery (#6135)
				if mt := videoFileType(it.FileData, it.Filename); mt != "" {
					if v, ok := videoPart(it.FileData, mt, it.Filename); ok {
						r.Messages = append(r.Messages, Message{Role: "user", Parts: []Part{v}})
					}
				} else if p, ok := chatFile(it.FileData, it.FileID, it.Filename); ok {
					r.Messages = append(r.Messages, Message{Role: "user", Parts: []Part{p}})
				}
			case it.Type == "message" || (it.Type == "" && it.Role != ""):
				role := "user"
				if it.Role == "assistant" {
					role = "assistant"
				}
				var parts []Part
				if facts {
					if role != "assistant" {
						parts = responsesFactParts(it.Content)
					}
				} else {
					parts = responsesParts(it.Content)
				}
				if it.Role == "system" || it.Role == "developer" {
					for _, p := range parts {
						if p.Kind == Text && p.Text != "" {
							r.systemParts = append(r.systemParts, p.Text)
						}
						if isCollaborationMode(p) {
							mode = p.Text
						}
					}
				}
				if keepInstructions && (it.Role == "system" || it.Role == "developer") {
					r.Messages = append(r.Messages, Message{Role: it.Role, Parts: parts})
					continue
				}
				if (it.Role == "system" || it.Role == "developer") && replied {
					// in place, told as the system's, not the user's words
					if t := text(parts); t != "" {
						r.Messages = append(r.Messages, Message{Role: "user", Parts: []Part{{Kind: Text, Text: "<system-reminder>\n" + t + "\n</system-reminder>"}}})
					}
					continue
				}
				if it.Role == "system" || it.Role == "developer" {
					if t := text(parts); t != "" {
						r.System = system.add(r.System, "\n\n", t)
						at := len(r.System) - len(t)
						for _, p := range parts {
							if p.Kind != Text {
								continue
							}
							if isCollaborationMode(p) {
								sysModes = append(sysModes, [2]int{at, at + len(p.Text)})
							}
							at += len(p.Text)
						}
					}
					continue
				}
				r.Messages = append(r.Messages, Message{Role: role, Parts: parts})
			case it.Type == "configuration_update":
				// the agent changed its effort mid-thread: the last
				// change is the one the turn is asked at (effortUpdated)
				if q.Reasoning != nil && it.Reasoning != nil && it.Reasoning.Effort != "" {
					r.Effort = responsesEffort(it.Reasoning.Effort)
					r.ThinkOff = strings.EqualFold(strings.TrimSpace(it.Reasoning.Effort), "none")
				}
			case it.Type == "agent_message":
				// MultiAgentV2 hands a subagent its task, and agents their
				// messages to each other, as this item: what it says is the
				// user's turn for the agent that receives it.
				if parts := responsesParts(it.Content); len(parts) > 0 {
					r.Messages = append(r.Messages, Message{Role: "user", Parts: parts})
				}
			case it.Type == "function_call":
				name := it.Name
				if it.Namespace != "" {
					name = flatName(it.Namespace, it.Name)
				}
				r.Messages = append(r.Messages, Message{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: it.CallID, Name: name, Args: parseArgs(string(it.Arguments))}}})
			case it.Type == "custom_tool_call":
				name := it.Name
				if it.Namespace != "" {
					name = flatName(it.Namespace, it.Name)
				}
				args, _ := json.Marshal(map[string]string{"input": it.Input})
				r.Messages = append(r.Messages, Message{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: it.CallID, Name: name, Args: args}}})
			case it.Type == "tool_search_call":
				r.Messages = append(r.Messages, Message{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: it.CallID, Name: toolSearch, Args: parseArgs(string(it.Arguments))}}})
			case it.Type == "tool_search_output":
				found = append(found, it.Tools...)
				// the tools it found, loaded here: where the upstream takes
				// them in place (Request.LoadedInPlace) they go after this
				// result, and the tools and earlier items keep the prefix
				r.Messages = append(r.Messages, Message{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: it.CallID, Text: searchFound(it.Tools), Loads: foundNames(it.Tools)}}})
			case (it.Type == "function_call_output" || it.Type == "custom_tool_call_output") && facts:
				r.Messages = append(r.Messages, Message{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: it.CallID}}})
			case it.Type == "function_call_output" || it.Type == "custom_tool_call_output":
				out, images, audio := toolOutput(it.Output)
				part := Part{Kind: ToolResult, CallID: it.CallID, Text: out, Images: images, Audio: audio}
				if it.CallID == "" {
					// Native account requests may still need translation to
					// collect a streamed response for a non-streaming client.
					// Retain the original notification, including absent IDs.
					if rawItems == nil {
						_ = decodeJSON(q.Input, &rawItems)
					}
					_ = decodeJSON(rawItems[i], &part.Standalone)
				}
				r.Messages = append(r.Messages, Message{Role: "user", Parts: []Part{part}})
			case it.Type == "reasoning":
				// the reasoning itself when the item carries it, else its
				// summary (all magpie gives a client of a translated reply)
				var b strings.Builder
				var content []rText
				_ = decodeJSON(it.Content, &content)
				for _, c := range content {
					if c.Type == "reasoning_text" {
						b.WriteString(c.Text)
					}
				}
				if b.Len() == 0 {
					for _, s := range it.Summary {
						b.WriteString(s.Text)
					}
				}
				part := Part{Kind: Thinking, Text: b.String()}
				if block, ours := claudeseal.Open(it.EncryptedContent); ours {
					// Claude's block, which magpie gave the client to carry
					// back: as Claude wrote it, and never to a Responses API
					// (withoutClaudeSeals). One that can't be read is its
					// summary, as before.
					part = claudePart(block, part)
				} else if it.EncryptedContent != "" {
					// sealed: the item goes back to a Responses API as it
					// came, id, summary and all (#1445)
					if rawItems == nil {
						_ = decodeJSON(q.Input, &rawItems)
					}
					if i < len(rawItems) {
						part.Sealed, part.SealedBy = rawItems[i], sealResponses
					}
				}
				if part.Text != "" || part.Sealed != nil || part.Signature != "" {
					r.Messages = append(r.Messages, Message{Role: "assistant", Parts: []Part{part}})
				}
			case it.Type == "web_search_call" && it.Action != nil && strings.TrimSpace(it.Action.Query) != "":
				// where a search ran in the turn: magpie's own search round
				// for a Claude reply is put back (searchRoundsBack), and
				// otherwise it goes, as before
				var hits []Hit
				for _, s := range it.Action.Sources {
					if s.URL != "" {
						hits = append(hits, Hit{URL: s.URL})
					}
				}
				r.Messages = append(r.Messages, Message{Role: "assistant", Parts: []Part{{Kind: Search, ID: it.ID, Text: it.Action.Query, Hits: hits}}})
			}
		}
		r.System = latestModeInSystem(r.System, sysModes, mode)
	}
	r.Messages = mergeTurns(r.Messages)
	sent := len(q.Tools)
	var offered map[string]bool // the names in r.Tools, from the first tool found on
	offer := func(i int, t Tool, ns nsTool) {
		// a tool searched for twice, or sent as well, is offered once
		if i >= sent {
			if offered == nil {
				offered = make(map[string]bool, len(r.Tools)+len(found))
				for _, o := range r.Tools {
					offered[o.Name] = true
				}
			}
			if offered[t.Name] {
				return
			}
			offered[t.Name] = true
		}
		// a call by a name too long to be given back stays as it was offered
		if ns != (nsTool{}) && (ns.Namespace == "" || provider.NameBack(ns.Namespace, ns.Name)) {
			if r.Namespaced == nil {
				r.Namespaced = map[string]nsTool{}
			}
			r.Namespaced[t.Name] = ns
		}
		r.Tools = append(r.Tools, t)
	}
	// the tools Codex's searches found are offered after those it sent, as
	// Codex does not send them again
	for i, t := range append(q.Tools, found...) {
		if strings.HasPrefix(t.Type, "web_search") {
			r.WebSearch = true
			if len(t.ExternalWebAccess) > 0 {
				r.WebAccess = t.ExternalWebAccess
			}
			if len(t.AllowedDomains) > 0 || len(t.BlockedDomains) > 0 ||
				(t.Filters != nil && (len(t.Filters.AllowedDomains) > 0 || len(t.Filters.BlockedDomains) > 0)) {
				r.WebSearchScoped = true
			}
		}
		// a tool a search found is loaded where its result is
		// (Part.Loads), not from the start
		searched := i >= sent
		switch t.Type {
		case "function":
			// Some Responses clients reuse Chat's nested declaration (#12015).
			// A named Responses declaration still wins when both are present.
			if f := t.Function; !searched && t.Name == "" && f != nil && f.Name != "" {
				t.Name, t.Description, t.Parameters, t.Strict = f.Name, f.Description, f.Parameters, f.Strict
			}
			offer(i, Tool{Name: t.Name, Description: t.Description, Schema: unsealed(t.Parameters), Strict: t.Strict != nil && *t.Strict, Deferred: searched}, nsTool{})
		case "custom":
			offer(i, Tool{Name: t.Name, Description: customDescription(t), Schema: customSchema, Deferred: searched}, nsTool{Name: t.Name, Custom: true})
		case "namespace":
			// offered flat, as few models know namespaces; a call is given
			// its namespace back on the way out
			for _, nt := range t.Tools {
				flat := flatName(t.Name, nt.Name)
				switch nt.Type {
				case "function":
					offer(i, Tool{Name: flat, Description: nt.Description, Schema: unsealed(nt.Parameters), Strict: nt.Strict != nil && *nt.Strict, Deferred: searched}, nsTool{Namespace: t.Name, Name: nt.Name})
				case "custom":
					offer(i, Tool{Name: flat, Description: customDescription(nt), Schema: customSchema, Deferred: searched}, nsTool{Namespace: t.Name, Name: nt.Name, Custom: true})
				}
			}
		case toolSearch:
			if t.Execution == "client" {
				offer(i, Tool{Name: toolSearch, Description: t.Description, Schema: t.Parameters}, nsTool{Search: true})
			}
		}
	}
	var tc string
	if decodeJSON(q.ToolChoice, &tc) == nil {
		r.ToolChoice = tc
	} else {
		var o struct {
			Type     string     `json:"type"`
			Name     string     `json:"name"`
			Function nestedName `json:"function"`
			Mode     string     `json:"mode"`
			Tools    []struct {
				Type      string     `json:"type"`
				Name      string     `json:"name"`
				Function  nestedName `json:"function"`
				Namespace string     `json:"namespace"`
			} `json:"tools"`
		}
		if decodeJSON(q.ToolChoice, &o) == nil {
			switch o.Type {
			case "allowed_tools":
				if o.Mode != "auto" && o.Mode != "required" {
					return nil, fmt.Errorf("invalid allowed_tools mode %q", o.Mode)
				}
				r.ToolChoice = o.Mode
				allowed := make(map[string]bool, len(o.Tools))
				webSearch := false
				for _, tool := range o.Tools {
					if tool.Type == "function" && tool.Name == "" {
						tool.Name = tool.Function.Name
					}
					switch {
					case (tool.Type == "function" || tool.Type == "custom") && tool.Name != "":
						if tool.Namespace != "" {
							allowed[flatName(tool.Namespace, tool.Name)] = true
						} else {
							allowed[tool.Name] = true
						}
					case strings.HasPrefix(tool.Type, "web_search"):
						webSearch = true
					}
				}
				r.WebSearch = r.WebSearch && webSearch
				var tools []Tool
				for _, tool := range r.Tools {
					if allowed[tool.Name] {
						tools = append(tools, tool)
					}
				}
				r.Tools = tools
				for name := range r.Namespaced {
					if !allowed[name] {
						delete(r.Namespaced, name)
					}
				}
			case "function":
				if o.Name == "" {
					o.Name = o.Function.Name
				}
				if o.Name != "" {
					r.ToolChoice = "name:" + o.Name
				}
			}
		}
	}
	r.Messages = searchRoundsBack(r.Messages, searchTool(r.Tools).Name)
	return r, nil
}

// searchRoundsBack puts back the search rounds magpie ran for a Claude
// reply (searchRounds), which its client keeps only as web_search_call
// items. Claude wrote the thinking before a search in a message that
// ended with magpie's web_search call, and what it wrote after the
// result in a message of its own; told as one message, the thinking
// blocks of the latest assistant message aren't where Claude wrote them,
// and an upstream that checks them refuses the turn: Claude on Bedrock
// answered 400 "thinking or redacted_thinking blocks in the latest
// assistant message cannot be modified", and Codex retried it until the
// stream gave up (oreoft on Discord). An assistant message with Claude's
// signed thinking is split at each search into the call and its result,
// the query and the pages found, as what the search said was never kept.
// A search with no Claude thinking beside it is left out, as before.
func searchRoundsBack(msgs []Message, name string) []Message {
	if !slices.ContainsFunc(msgs, func(m Message) bool { return slices.ContainsFunc(m.Parts, isSearch) }) {
		return msgs
	}
	out := make([]Message, 0, len(msgs))
	n := 0
	for _, m := range msgs {
		if !slices.ContainsFunc(m.Parts, isSearch) {
			out = append(out, m)
			continue
		}
		if m.Role != "assistant" || !slices.ContainsFunc(m.Parts, claudeSigned) {
			m.Parts = slices.DeleteFunc(slices.Clone(m.Parts), isSearch)
			if len(m.Parts) > 0 {
				out = append(out, m)
			}
			continue
		}
		var cur []Part
		for _, p := range m.Parts {
			if !isSearch(p) {
				cur = append(cur, p)
				continue
			}
			n++
			id := p.ID
			if id == "" {
				id = fmt.Sprintf("call_search_back_%d", n)
			}
			args, _ := json.Marshal(map[string]string{"query": p.Text})
			said := []string{"Searched the web for: " + p.Text}
			if len(p.Hits) > 0 {
				said = append(said, "Pages found:")
				for _, h := range p.Hits {
					said = append(said, "- "+h.URL)
				}
			}
			result := strings.Join(said, "\n")
			cur = append(cur, Part{Kind: ToolCall, ID: id, Name: name, Args: args})
			out = append(out, Message{Role: "assistant", Parts: cur},
				Message{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: id, Text: result}}})
			cur = nil
		}
		if len(cur) > 0 {
			out = append(out, Message{Role: "assistant", Parts: cur})
		}
	}
	return mergeTurns(out)
}

func isSearch(p Part) bool { return p.Kind == Search }

func isResult(p Part) bool { return p.Kind == ToolResult }

// claudeSigned is thinking Claude signed, or its redacted_thinking.
func claudeSigned(p Part) bool {
	return p.Kind == Thinking && (p.SignedBy == sealAnthropic && p.Signature != "" || p.sealedBy(sealAnthropic))
}

// toolCallItem is a Responses input item that makes a tool call, and
// toolResultItem one that answers a call.
func toolCallItem(t string) bool {
	switch t {
	case "function_call", "custom_tool_call", "tool_search_call":
		return true
	}
	return false
}

func toolResultItem(t string) bool {
	switch t {
	case "function_call_output", "custom_tool_call_output", "tool_search_output":
		return true
	}
	return false
}

// joinToolRuns moves an item that sits inside a run of tool calls and
// results — after a result of the run and before the last result that
// answers one of its calls — to the end of that run. An upstream that
// checks the exchange, on the chat form it turns a relayed request into or
// on the Responses input itself, reads the run as ended there and refuses
// it: Volcengine's coding plan answers 400 "An assistant message with
// 'tool_calls' must be followed by tool messages responding to each
// 'tool_call_id'", the same refusal pairToolItems mends a missing result
// for (#1341), and OpenCode Zen/Go answers "No tool output found for tool
// call <id>". An agent writes an item between one batch's results itself:
// Codex writes its <image_resize_notice> right after each result that held
// an image it resized (image_preparation.rs, prepare_response_items), so a
// batch of two calls has it between their results (#1752, #1822).
//
// An item that carries a call_id is part of an exchange and never moves,
// whatever its type. Before the run's first result, what the model wrote
// between its own calls is its step: reasoning and a hosted tool's call
// stay, and its text (an assistant message) goes ahead of the run's first
// call, with the reasoning right before it, so the step's calls stand
// together. OpenCode Go turns a relayed request into chat with each
// assistant message after a call opening a new assistant message, so
// [text, call_a, text, call_b, out_a, out_b], what Codex keeps when the
// model wrote a line before each call of a batch, reached it as two
// messages with tool_calls and the first answered by nothing: "No tool
// output found for tool call call_a" (#2100). Anything else there (a
// subagent's agent_message, a note) moves as it would between the results. A call opens the run only when a
// result after it answers it: a call nothing answers is pairToolItems'
// (#1341), and one answered before it is not waited on. An item between two
// whole exchanges stays where it is, and a request with nothing inside a
// run comes back byte for byte.
func joinToolRuns(body []byte) []byte {
	var t *toolItems
	b, _ := joinToolRunsIn(body, &t)
	return b
}

// joinToolRunsIn is joinToolRuns of body, read as *t (toolItemsOf);
// changed says the body it gives is a new one.
func joinToolRunsIn(body []byte, t **toolItems) ([]byte, bool) {
	if !bodyHas(body, `_call"`) {
		return body, false
	}
	read := toolItemsOf(body, t)
	if read == nil {
		return body, false
	}
	q, input := read.q, read.input
	type item struct {
		Type   string
		Role   string
		CallID string
	}
	items := make([]item, len(input))
	for i, it := range read.items {
		if !it.joinBad {
			items[i] = item{Type: it.Type, Role: it.Role, CallID: it.CallID}
		}
	}
	result := func(it item) bool { return it.CallID != "" && strings.HasSuffix(it.Type, "_output") }
	// answeredLater[i]: the call at i has a result after it
	answeredLater := make([]bool, len(input))
	ahead := map[string]bool{}
	for i := len(items) - 1; i >= 0; i-- {
		switch it := items[i]; {
		case result(it):
			ahead[it.CallID] = true
		case it.CallID != "":
			answeredLater[i] = ahead[it.CallID]
		}
	}
	modelsOwn := func(it item) bool {
		return it.Type == "reasoning" || it.Type == "message" && it.Role == "assistant" ||
			strings.HasSuffix(it.Type, "_call")
	}
	out := make([]json.RawMessage, 0, len(input))
	// run: the run in progress, from its first call on, which goes after
	// out when it ends; kinds: what each item of it is
	var run, held []json.RawMessage
	var kinds []item
	moved := false
	// open: calls of the run in progress whose result is still ahead;
	// answering: a result of the run has come
	open := map[string]bool{}
	answering := false
	for i, raw := range input {
		it := items[i]
		switch {
		case result(it):
			if open[it.CallID] {
				delete(open, it.CallID)
				answering = true
			}
		case it.CallID != "":
			if answeredLater[i] {
				open[it.CallID] = true
			}
		case len(open) > 0 && (answering || !modelsOwn(it)):
			held, moved = append(held, raw), true
			continue
		case len(open) > 0 && it.Type == "message":
			// the model's text between its calls goes ahead of the
			// first, the reasoning it follows with it
			from := len(run)
			for from > 0 && kinds[from-1].Type == "reasoning" {
				from--
			}
			out = append(append(out, run[from:]...), raw)
			run, kinds = run[:from], kinds[:from]
			moved = true
			continue
		}
		run, kinds = append(run, raw), append(kinds, it)
		if len(open) == 0 {
			out = append(append(out, run...), held...)
			run, kinds = run[:0], kinds[:0]
			held, answering = nil, false
		}
	}
	out = append(append(out, run...), held...)
	if !moved {
		return body, false
	}
	return inputWith(body, q, out)
}

// inputWith is body, decoded as q, with out as its input; changed is
// false when it can't be written.
func inputWith(body []byte, q map[string]json.RawMessage, out []json.RawMessage) ([]byte, bool) {
	was := q["input"]
	q["input"], _ = marshalPlain(out)
	encoded, err := marshalPlain(q)
	if err != nil {
		q["input"] = was
		return body, false
	}
	return encoded, true
}

// orphanedToolOutputs turns a tool result with no call ID into a user message.
// Codex uses standalone outputs for cross-thread notifications. Backends
// requiring paired outputs still need the delivered text, without a fake call ID.
func orphanedToolOutputs(body []byte) []byte {
	var t *toolItems
	b, _ := orphanedToolOutputsIn(body, &t)
	return b
}

// orphanedToolOutputsIn is orphanedToolOutputs of body, read as *t
// (toolItemsOf); changed says the body it gives is a new one.
func orphanedToolOutputsIn(body []byte, t **toolItems) ([]byte, bool) {
	read := toolItemsOf(body, t)
	if read == nil {
		return body, false
	}
	q, input := read.q, read.input
	changed := false
	out := make([]json.RawMessage, 0, len(input))
	var pending []json.RawMessage
	inCalls, hadResults := false, false
	flush := func() {
		out = append(out, pending...)
		pending = nil
	}
	for i, raw := range input {
		item := read.items[i]
		if item.bad {
			flush()
			inCalls = false
			out = append(out, raw)
			continue
		}
		isOutput := item.Type == "function_call_output" || item.Type == "custom_tool_call_output"
		if !isOutput || item.CallID != "" {
			switch item.Type {
			case "function_call", "custom_tool_call", "tool_search_call":
				if hadResults {
					flush()
				}
				inCalls, hadResults = true, false
			case "function_call_output", "custom_tool_call_output", "tool_search_output":
				// Keep a run of tool results directly after its calls.
				hadResults = true
			default:
				flush()
				inCalls = false
			}
			out = append(out, raw)
			continue
		}
		// a recording is told of in the text: a Chat upstream's user
		// message takes no audio from magpie (chat.go's File)
		text, images, _ := toolOutput(item.Output)
		content := []map[string]any{}
		if text != "" {
			content = append(content, map[string]any{"type": "input_text", "text": text})
		}
		for _, image := range images {
			content = append(content, map[string]any{"type": "input_image", "detail": responsesDetail(image.Detail), "image_url": dataURL(image)})
		}
		if len(content) == 0 {
			content = append(content, map[string]any{"type": "input_text", "text": "Tool result received."})
		}
		message, _ := marshalPlain(map[string]any{"type": "message", "role": "user", "content": content})
		if inCalls {
			// Chat rejects a user message between tool_calls and results,
			// including between the results of parallel calls.
			pending = append(pending, message)
		} else {
			out = append(out, message)
		}
		changed = true
	}
	flush()
	if !changed {
		return body, false
	}
	return inputWith(body, q, out)
}

// pairToolItems gives a Responses request's tool call that no result after
// it answers its result, as pairToolMessages does for a Chat request: an
// upstream that checks the exchange on the chat form it turns the request
// into refuses a lone call — Volcengine's coding plan answers 400 "An
// assistant message with 'tool_calls' must be followed by tool messages
// responding to each 'tool_call_id'" (#1341), and OpenAI's own Responses
// API and the ChatGPT backend "No tool output found for function call
// <id>" — on every turn of the conversation after it.
//
// A call is answered by a result after it with its id; a result before
// every call of its id answers none. A context-compression proxy in front
// of Pi (JiYiice on X) sent its own call's result before the call, and a
// call id used again after its first exchange is the same shape: a result
// anywhere in the input counted as the call's answer, so the call went to
// the ChatGPT backend unanswered and every retry was refused. Such a call
// takes the latest result of its kind and id before it that answers
// nothing, moved, so what the tool said is kept and no id is answered
// twice; with none, a synthetic one ("the turn was interrupted"). The
// result goes at the end of the run of calls and results the call is in,
// where a chat form has its tool messages. A result with no call is left
// to orphanedToolOutputs, and one naming a call another request carried
// (previous_response_id) stays as it is. A request whose every call is
// answered after it comes back byte for byte.
func pairToolItems(body []byte) []byte {
	var t *toolItems
	b, _ := pairToolItemsIn(body, &t)
	return b
}

// pairToolItemsIn is pairToolItems of body, read as *t (toolItemsOf);
// changed says the body it gives is a new one.
func pairToolItemsIn(body []byte, t **toolItems) ([]byte, bool) {
	if !bodyHas(body, `_call"`) {
		return body, false
	}
	read := toolItemsOf(body, t)
	if read == nil {
		return body, false
	}
	q, input := read.q, read.input
	type item struct {
		Type   string
		CallID string
	}
	items := make([]item, len(input))
	for i, it := range read.items {
		if !it.bad {
			items[i] = item{Type: it.Type, CallID: it.CallID}
		}
	}
	// resultOf is the kind of result a call of type t is answered by, ""
	// for an item that isn't such a call
	resultOf := func(t string) string {
		switch t {
		case "function_call":
			return "function_call_output"
		case "custom_tool_call":
			return "custom_tool_call_output"
		}
		return ""
	}
	isResult := func(t string) bool { return t == "function_call_output" || t == "custom_tool_call_output" }
	// later[i]: a result after the call at i names its id; spare: the
	// results, by kind and id, that no call before them names and none
	// after them took
	later := make([]bool, len(items))
	after := map[string]bool{}
	for i := len(items) - 1; i >= 0; i-- {
		switch it := items[i]; {
		case it.CallID == "":
		case isResult(it.Type):
			after[it.CallID] = true
		case resultOf(it.Type) != "":
			later[i] = after[it.CallID]
		}
	}
	called := map[string]bool{}
	spare := map[item][]int{}
	owed := map[int]json.RawMessage{} // a call's index → the result it takes
	moved := map[int]bool{}           // results that go after their call
	for i, it := range items {
		switch {
		case it.CallID == "":
		case isResult(it.Type):
			if !called[it.CallID] {
				spare[it] = append(spare[it], i)
			}
		case resultOf(it.Type) != "":
			called[it.CallID] = true
			if later[i] {
				continue
			}
			kind := resultOf(it.Type)
			own := item{Type: kind, CallID: it.CallID}
			if left := spare[own]; len(left) > 0 {
				taken := left[len(left)-1]
				spare[own] = left[:len(left)-1]
				moved[taken] = true
				owed[i] = input[taken]
				continue
			}
			owed[i], _ = marshalPlain(map[string]any{"type": kind, "call_id": it.CallID, "output": interruptedTool})
		}
	}
	if len(owed) == 0 {
		return body, false
	}
	exchange := func(t string) bool {
		return toolCallItem(t) || toolResultItem(t)
	}
	// runEnds: no item of the exchange comes next, a moved result left out
	runEnds := func(i int) bool {
		for j := i + 1; j < len(items); j++ {
			if !moved[j] {
				return !exchange(items[j].Type)
			}
		}
		return true
	}
	out := make([]json.RawMessage, 0, len(input)+len(owed))
	var due []json.RawMessage // results owed by the run in progress
	for i, raw := range input {
		if moved[i] {
			continue
		}
		out = append(out, raw)
		if r, ok := owed[i]; ok {
			due = append(due, r)
		}
		if len(due) > 0 && exchange(items[i].Type) && runEnds(i) {
			out = append(out, due...)
			due = nil
		}
	}
	return inputWith(body, q, out)
}

// withoutSearchCalls is a Responses request with its input's
// web_search_call items left out, for a relay to a provider that doesn't
// run web search itself (relaySearchCalls). Such a provider turns the
// request into chat for its model, and a web_search_call becomes an
// assistant tool call that no tool message answers: Command Code's
// Provider API answered Codex's summary request for a thread that had
// searched (52 function calls and their outputs, 8 web searches magpie
// ran for the model) 400 "An assistant message with 'tool_calls' must be
// followed by tool messages responding to each 'tool_call_id'"
// (mxmllln on Discord, deepseek-v4-flash-vision-exp). A turn offering
// web_search is translated for magpie's search and leaves them out there
// already (searchedForIt, searchRoundsBack); a request with no web_search
// offered — Codex's compaction, magpie's summary request, a turn with
// search off — was relayed with them. The item holds the query and the
// pages, never what they said, and the reply after it says what was
// found, so nothing the model read is lost.
func withoutSearchCalls(body []byte) []byte {
	if !bodyHas(body, `"web_search_call"`) {
		return body
	}
	var q map[string]json.RawMessage
	if decodeJSONView(body, &q) != nil {
		return body
	}
	input, isList := inputList(q["input"])
	if !isList {
		return body
	}
	out := make([]json.RawMessage, 0, len(input))
	for _, raw := range input {
		var it struct {
			Type string `json:"type"`
		}
		if decodeJSONView(raw, &it) == nil && it.Type == "web_search_call" {
			continue
		}
		out = append(out, raw)
	}
	if len(out) == len(input) {
		return body
	}
	q["input"], _ = marshalPlain(out)
	encoded, err := marshalPlain(q)
	if err != nil {
		return body
	}
	return encoded
}

// mergeTurns joins consecutive messages of the same role, since the
// Responses API splits an assistant turn into one item per part. A user
// message joined after tool results is marked where it begins (opens): the
// message Codex sends next after a turn that ended on its tool results —
// interrupted, or failed with no answer — is the user's next turn, as a
// message after a Chat tool message or an Anthropic tool_result message
// is, and turnIn tells it so. Each user message joined onto the one
// before it is marked where it begins (starts), for buildChat.
//
// Each run of messages it joins gets one slice of its parts' sum, and out
// is made for the runs: grown an append at a time they were copied again
// and again, ~670 KB of a long Codex turn's reading. A joined message's
// parts are always a slice of their own, so nothing is written into one
// of msgs'.
func mergeTurns(msgs []Message) []Message {
	joins := func(i int) bool {
		r := msgs[i].Role
		return i > 0 && msgs[i-1].Role == r && (r == "user" || r == "assistant")
	}
	runs := 0
	for i := range msgs {
		if !joins(i) {
			runs++
		}
	}
	if runs == 0 {
		return nil
	}
	out := make([]Message, 0, runs)
	for i := 0; i < len(msgs); {
		j := i + 1
		for j < len(msgs) && joins(j) {
			j++
		}
		if j == i+1 {
			out = append(out, msgs[i])
			i = j
			continue
		}
		n := 0
		for _, m := range msgs[i:j] {
			n += len(m.Parts)
		}
		if n == 0 {
			// nothing to join: the first one's parts as they were, nil or not
			out = append(out, msgs[i])
			i = j
			continue
		}
		parts := make([]Part, 0, n)
		// answered: a message of the run so far holds a result. Kept, not
		// looked for in the parts before each message: 48,000 messages in a
		// row, 3.9 MB, held a core for 12 to 27 seconds
		answered := false
		for k, m := range msgs[i:j] {
			at := len(parts)
			parts = append(parts, m.Parts...)
			results := slices.ContainsFunc(m.Parts, isResult)
			if k > 0 && m.Role == "user" && len(m.Parts) > 0 {
				parts[at].starts = true
				parts[at].opens = parts[at].opens || answered && !results
			}
			answered = answered || results
		}
		out = append(out, Message{Role: msgs[i].Role, Parts: parts})
		i = j
	}
	return out
}

// responseInstructions applies the existing cache-preserving mapping only
// at an API that cannot keep native Responses instruction items. A system
// turn before the first reply goes in the system prompt, one after it in
// its turn as a reminder; once the conversation has left Claude Code's
// plan mode, the exit notice's words stand in the system prompt where the
// entry notice's were (planMode, #10332).
func responseInstructions(r *Request) *Request {
	if !slices.ContainsFunc(r.Messages, func(m Message) bool { return m.Role == "system" || m.Role == "developer" }) {
		return r
	}
	plan := planMode{entry: -1}
	replied := false
	for _, m := range r.Messages {
		replied = replied || turnReplies(m)
		if m.Role == "system" || m.Role == "developer" {
			for _, p := range m.Parts {
				if p.Kind == Text && p.Text != "" {
					plan.see(p.Text, replied)
				}
			}
		}
	}
	out := *r
	out.Messages = nil
	replied = false
	block := 0 // the system text blocks before the first reply told so far
	var system growing
	for _, m := range r.Messages {
		replied = replied || turnReplies(m)
		if m.Role == "system" || m.Role == "developer" {
			if t := text(m.Parts); t != "" {
				if replied {
					out.Messages = append(out.Messages, Message{Role: "user", Parts: []Part{{Kind: Text, Text: "<system-reminder>\n" + t + "\n</system-reminder>"}}})
				} else {
					if plan.left() {
						t = plan.text(m.Parts, &block)
					}
					out.System = system.add(out.System, "\n\n", t)
				}
			}
			continue
		}
		out.Messages = append(out.Messages, m)
	}
	out.Messages = mergeTurns(out.Messages)
	return &out
}

// turnReplies is whether m is a reply or carries one's mark: from it on,
// a system turn is told in its turn, not in the system prompt.
func turnReplies(m Message) bool {
	return m.Role == "assistant" || slices.ContainsFunc(m.Parts, func(p Part) bool {
		return p.Kind == ToolCall || p.Kind == ToolResult || p.Kind == Thinking
	})
}

// Claude Code's plan-mode notices, each at the start of a line of a system
// turn's text (Claude Code 2.1.316's own words): the entry notice, the
// exit notice after ExitPlanMode's approval, and the words that say plan
// mode is back (its full notice again, the re-entry notice, or the short
// notice it repeats while planning).
const (
	planModeEntry = "Plan mode is active"
	planModeExit  = "## Exited Plan Mode"
)

var planModeBack = []string{planModeEntry, "## Re-entering Plan Mode", "Plan mode still active"}

// planMode is the plan-mode switch a conversation's system turns make, read
// a text block at a time, in order (see). A session that starts in Claude
// Code's plan mode has the entry notice ("Plan mode is active ... you MUST
// NOT make any edits ...") in a system turn before the first reply, which
// the system prompt carries, and after the plan's approval the exit notice
// in a system turn after the replies, which is told in its turn. The
// prompt went on saying not to edit, and a model called ExitPlanMode again
// and again without starting (#10332, jieyuhuayang). Once the latest
// switch left plan mode, the exit notice's words take the entry notice's
// place in the prompt, from its first words to the end of its block, as
// latestModeInSystem keeps Codex's latest collaboration mode there; the
// prompt changes once, at the exit, not on every turn. Only a system or
// developer turn's own words switch the mode: the same words in a user's
// message or a tool's output say nothing of it. A conversation with no
// exit after an entry the prompt carries is told as before.
type planMode struct {
	blocks int    // the text blocks seen
	entry  int    // the block before the first reply with the entry notice, or -1
	at     int    // where in it the entry notice starts
	exit   string // the latest exit notice, to its block's end; "" when plan mode came back
}

// see reads a system turn's next text block, and whether a reply came
// before it.
func (p *planMode) see(t string, replied bool) {
	k := p.blocks
	p.blocks++
	if !replied {
		if i := lineStart(t, planModeEntry); i >= 0 {
			p.entry, p.at = k, i
		}
		return
	}
	if p.entry < 0 {
		return
	}
	out, back := lineStart(t, planModeExit), -1
	for _, s := range planModeBack {
		back = max(back, lineStart(t, s))
	}
	switch {
	case out > back:
		p.exit = t[out:]
	case back >= 0:
		p.exit = ""
	}
}

// left is whether the conversation's latest plan-mode switch left plan
// mode, the entry notice in a block before the first reply.
func (p *planMode) left() bool { return p.entry >= 0 && p.exit != "" }

// said is block k's words as the system prompt carries them.
func (p *planMode) said(k int, t string) string {
	if k != p.entry || !p.left() {
		return t
	}
	return t[:p.at] + p.exit
}

// text is text(parts) as the system prompt carries it, *block counting
// the text blocks before the first reply told so far.
func (p *planMode) text(parts []Part, block *int) string {
	var b strings.Builder
	for _, q := range parts {
		if q.Kind != Text {
			continue
		}
		if q.Text != "" {
			b.WriteString(p.said(*block, q.Text))
			*block++
		}
	}
	return b.String()
}

// lineStart is where s first starts a line of t, or -1.
func lineStart(t, s string) int {
	for from := 0; ; {
		i := strings.Index(t[from:], s)
		if i < 0 {
			return -1
		}
		if i += from; i == 0 || t[i-1] == '\n' {
			return i
		}
		from = i + 1
	}
}

// imageURL is an image part's image_url, a string or an object with a url
// (Chat's spelling, which some clients send a Responses input_image in), and
// the detail an object names: "", when the part has neither kind's URL.
func imageURL(raw json.RawMessage) (string, string) {
	var u string
	if decodeJSON(raw, &u) == nil {
		return u, ""
	}
	var o struct {
		URL    string `json:"url"`
		Detail string `json:"detail"`
	}
	decodeJSON(raw, &o)
	return o.URL, o.Detail
}

// objectURLIn is whether raw, an image_url that is not a string, is an
// object with a non-empty string url.
func objectURLIn(raw []byte) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return false
	}
	found := false
	eachMember(raw, func(k, v []byte) bool {
		if keyIs(k, "url") {
			found = jsonStringNonEmpty(v)
			return false
		}
		return true
	})
	return found
}

// responsesFactParts reads the part kinds and text of a Responses message for
// readFacts without unquoting or copying inline image/file payloads.
func responsesFactParts(raw json.RawMessage) []Part {
	trimmed := trimJSON(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if trimmed[0] == '"' {
		if s, ok := factStringView(trimmed); ok && s != "" {
			return []Part{{Kind: Text, Text: s}}
		}
		return nil
	}
	if trimmed[0] != '[' {
		return nil
	}
	var out []Part
	fallback := false
	eachElement(trimmed, func(el []byte) bool {
		if len(el) == 0 || bytes.Equal(el, []byte("null")) {
			return true
		}
		if el[0] != '{' {
			fallback = true
			return false
		}
		var typ, textRaw, imgRaw, fileData, fileURL, fileID, fileName, fileObj []byte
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
			case keyIs(k, "image_url"):
				imgRaw = v
			case keyIs(k, "file_data"):
				fileData = v
			case keyIs(k, "file_url"):
				fileURL = v
			case keyIs(k, "file_id"):
				fileID = v
			case keyIs(k, "filename"):
				fileName = v
			case keyIs(k, "file"):
				fileObj = v
			case isFoldOnlyKey(k, "type"), isFoldOnlyKey(k, "text"),
				isFoldOnlyKey(k, "image_url"), isFoldOnlyKey(k, "file_data"),
				isFoldOnlyKey(k, "file_url"), isFoldOnlyKey(k, "file_id"),
				isFoldOnlyKey(k, "filename"), isFoldOnlyKey(k, "file"):
				fallback = true
				return false
			}
			return true
		})
		if fallback {
			return false
		}
		switch string(typ) {
		case "input_audio":
			// read whole (audioPart), as few parts are
			fallback = true
			return false
		case "input_text", "output_text", "text":
			var t string
			if len(textRaw) > 0 && textRaw[0] == '"' {
				var ok bool
				if t, ok = factStringView(textRaw); !ok {
					fallback = true
					return false
				}
			}
			out = append(out, Part{Kind: Text, Text: t})
		case "input_image":
			if jsonStringNonEmpty(imgRaw) || objectURLIn(imgRaw) {
				out = append(out, Part{Kind: Image})
			}
		case "input_file":
			var nestedFD, nestedFID []byte
			if len(fileObj) > 0 && fileObj[0] == '{' {
				eachMember(fileObj, func(k, v []byte) bool {
					switch {
					case keyIs(k, "file_data"):
						nestedFD = v
					case keyIs(k, "file_id"):
						nestedFID = v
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
			var srcRaw []byte
			switch {
			case jsonStringNonEmpty(fileData):
				srcRaw = fileData
			case jsonStringNonEmpty(fileURL):
				srcRaw = fileURL
			case jsonStringNonEmpty(nestedFD):
				srcRaw = nestedFD
			}
			if len(srcRaw) > 0 {
				if jsonDataNonEmpty(srcRaw) {
					out = append(out, Part{Kind: File})
				} else {
					fallback = true
					return false
				}
			} else if jsonStringNonEmpty(fileID) || jsonStringNonEmpty(nestedFID) {
				var fn string
				if jsonStringNonEmpty(fileName) {
					var ok bool
					if fn, ok = factStringView(fileName); !ok {
						fallback = true
						return false
					}
				}
				if videoFileType("", fn) == "" {
					out = append(out, Part{Kind: File})
				}
			}
		}
		return true
	})
	if fallback {
		return responsesParts(raw)
	}
	return out
}

func responsesParts(raw json.RawMessage) []Part {
	trimmed := trimJSON(raw)
	var s string
	if (len(trimmed) == 0 || trimmed[0] != '[') && decodeJSON(raw, &s) == nil {
		if s == "" {
			return nil
		}
		return []Part{{Kind: Text, Text: s}}
	}
	var items []struct {
		Type     string          `json:"type"`
		Text     string          `json:"text"`
		ImageURL json.RawMessage `json:"image_url"`
		Detail   string          `json:"detail"`
		FileData string          `json:"file_data"`
		FileURL  string          `json:"file_url"`
		FileID   string          `json:"file_id"`
		Filename string          `json:"filename"`
		File     struct {
			FileData string `json:"file_data"`
			FileID   string `json:"file_id"`
			Filename string `json:"filename"`
		} `json:"file"`
		AudioURL   string `json:"audio_url"`
		InputAudio struct {
			Data   string `json:"data"`
			Format string `json:"format"`
		} `json:"input_audio"`
	}
	decodeJSON(raw, &items)
	var out []Part
	for _, it := range items {
		switch it.Type {
		case "input_text", "output_text", "text":
			out = append(out, Part{Kind: Text, Text: it.Text})
		case "input_image":
			if u, detail := imageURL(it.ImageURL); u != "" {
				im := imagePart(u)
				im.Detail = cmp.Or(it.Detail, detail)
				out = append(out, im)
			}
		case "input_audio":
			if a, ok := audioPart(it.AudioURL, it.InputAudio.Data, it.InputAudio.Format); ok {
				out = append(out, a)
			}
		case "input_file":
			// a video rides the video machinery (#6135); every other file,
			// a PDF say, is a file part, which the encoders write in their
			// own tongue (#5452) — dropped whole before, it reached the
			// model only when the request was relayed as sent
			src := cmp.Or(it.FileData, it.FileURL, it.File.FileData)
			if mt := videoFileType(src, it.Filename); mt != "" {
				if v, ok := videoPart(src, mt, it.Filename); ok {
					out = append(out, v)
				}
			} else if p, ok := chatFile(src, cmp.Or(it.FileID, it.File.FileID), cmp.Or(it.Filename, it.File.Filename)); ok {
				out = append(out, p)
			}
		}
	}
	return out
}

// sealReaders are the hosts whose Responses models read only the reasoning
// they sealed themselves: a summary is all they are shown of a turn, and
// an item's text, theirs or another vendor's, they take only empty
// (#1411, #2855).
var sealReaders = []string{"chatgpt.com", "api.openai.com", "api.x.ai", "api.githubcopilot.com"}

// sealReader is whether host is one of sealReaders', OpenAI's or Azure
// OpenAI's among them.
func sealReader(host string) bool {
	return slices.Contains(sealReaders, host) || provider.OpenAIHost(host) || provider.AzureHost(host)
}

// replaysReasoning is whether model, served by host's Responses API, wants
// a turn's reasoning text back between tool calls (DeepSeek: "The
// reasoning_text in the thinking mode must be passed back", #388). OpenAI's,
// xAI's, Copilot's and Azure's read only their own sealed reasoning.
func replaysReasoning(model, host string) bool {
	return strings.Contains(strings.ToLower(model), "deepseek") && !sealReader(host)
}

// replaysReasoningOffered is whether host, a Responses upstream outside
// the seal-readers, may be given the text of a turn of its own back
// (#10761). Magpie hands a client an item a Responses upstream wrote with
// its text in it as one it makes, the text a summary and nothing sealed
// (#2855), and an upstream that reads raw reasoning — Shale's and Qwen4's
// do, DeepSeek's refuses their absence — reads nothing of such an item
// back. The text such an item rides with as a summary is one the
// upstream itself wrote, so it goes back as reasoning_text; a summary a
// seal-reader's model wrote is none such, nor is one an item carries
// beside a seal, which replays to the upstream that sealed it as it came
// (#1445).
func replaysReasoningOffered(host string) bool {
	return !sealReader(host)
}

// withReasoningText gives each reasoning item in a Responses request that
// carries no reasoning_text its summary as one, else noReasoning, and has
// each step that needs one lead with a reasoning item (reasonFirst), for an
// upstream that wants the reasoning back (replaysReasoning). Codex sends an
// item back as it got it: one from a turn magpie translated has only a
// summary, one the ChatGPT backend sealed has only encrypted_content, and a
// turn another model in a mixed group served may have no reasoning item at
// all. DeepSeek refuses the whole request over any of them, and over an
// empty reasoning_text, with "The `reasoning_text` in the thinking mode must
// be passed back to the API" (#1104, #1592, #1822). A body with nothing to
// give comes back byte for byte. placed says a step was given
// noReasoningItem, which neither the client nor the upstream wrote: a turn
// that carries on from the last is matched against that reply without
// them (placedNoReasoning, #10684).
//
// An upstream outside the seal-readers that does not refuse the text's
// absence is only offered it (required false): the summary an item of the
// conversation's own rides with is text the upstream itself wrote, the
// reply tidies having made it a summary (#2855), and it goes back as
// reasoning_text (#10761). An item that rides a seal, carries its text
// already, or has no text to give, goes as it came, and no step is given
// a placeholder.
func withReasoningText(body []byte, required bool) (_ []byte, placed bool) {
	if !bodyHas(body, `"reasoning"`) && !bodyHas(body, `_call"`) &&
		!bodyHas(body, `_output"`) {
		return body, false
	}
	talk, held := knownTalkIn(body, "input")
	if held && !required && talk.textGiven() {
		return body, false
	}
	var q map[string]json.RawMessage
	if decodeJSONView(body, &q) != nil {
		return body, false
	}
	items, isList := inputList(q["input"])
	if !isList {
		return body, false
	}
	changed := false
	kinds := make([]stepKind, len(items))
	for i, raw := range items {
		if nb, kind, given := withItemText(raw, required); given {
			items[i], kinds[i], changed = nb, kind, true
		} else {
			kinds[i] = kind
		}
	}
	if required {
		// a step that needs one leads with a reasoning item: DeepSeek
		// refuses the request over a step without (#1592, #1822)
		none, _ := json.Marshal(noReasoningItem())
		if led, ok := reasonFirst(items, kinds, json.RawMessage(none)); ok {
			placed = len(led) > len(items)
			items, changed = led, true
		}
	}
	if !changed {
		if held && !required {
			talk.goneOver(&talk.known.texted, talk.first)
		}
		return body, false
	}
	q["input"], _ = marshalJSON(items)
	nb, err := marshalJSON(q)
	if err != nil {
		return body, false
	}
	return nb, placed
}

// withItemText is an item of an input with the text withReasoningText gives
// it, when it gives it one, and, for a required step, what kind it is.
func withItemText(raw json.RawMessage, required bool) (_ json.RawMessage, kind stepKind, given bool) {
	if !required {
		// only a reasoning item can change, and kinds are read for a
		// required step alone: its type is read first, so no message's
		// texts are decoded (copied) only to be passed over. A type
		// that isn't a string fails both decodes
		var t struct {
			Type string `json:"type"`
		}
		if decodePart(raw, &t, shareRaw) != nil || t.Type != "reasoning" {
			return nil, kind, false
		}
	}
	var it struct {
		Type    string  `json:"type"`
		Role    string  `json:"role"`
		Summary []rText `json:"summary"`
		Content []rText `json:"content"`
		Enc     string  `json:"encrypted_content"`
	}
	if decodePart(raw, &it, shareRaw) != nil {
		return nil, kind, false
	}
	kind = stepKindOf(it.Type, it.Role)
	if it.Type != "reasoning" ||
		slices.ContainsFunc(it.Content, func(c rText) bool { return c.Type == "reasoning_text" && c.Text != "" }) {
		return nil, kind, false
	}
	// the offer stops at an item that rides a seal: it replays to the
	// upstream that sealed it as it came (#1445), and a summary beside
	// a seal is no text of the conversation's own
	if !required && it.Enc != "" {
		return nil, kind, false
	}
	var b strings.Builder
	for _, s := range it.Summary {
		b.WriteString(s.Text)
	}
	if b.Len() == 0 {
		if !required {
			// an item with no text to give goes as it came: no
			// placeholder is put in for an upstream that reads what
			// it is given without refusing its absence
			return nil, kind, false
		}
		b.WriteString(noReasoning)
	}
	var m map[string]json.RawMessage
	if decodeJSONView(raw, &m) != nil {
		return nil, kind, false
	}
	m["content"], _ = json.Marshal([]map[string]string{{"type": "reasoning_text", "text": b.String()}})
	nb, err := marshalJSON(m)
	return nb, kind, err == nil
}

// stepKind is what a Responses input item is to a step of the model's: its
// reasoning, something it said or a call it made, what answered a call, or
// a message of the user's (or the system's) that starts a turn.
type stepKind int

const (
	stepOther stepKind = iota
	stepReasoning
	stepSaid
	stepCall
	stepOutput
	stepTurn
)

func stepKindOf(typ, role string) stepKind {
	switch {
	case typ == "reasoning":
		return stepReasoning
	case strings.HasSuffix(typ, "_output"):
		return stepOutput
	case strings.HasSuffix(typ, "_call"):
		return stepCall
	case (typ == "message" || typ == "") && role == "assistant":
		return stepSaid
	case typ == "message" || typ == "" && role != "":
		return stepTurn
	}
	return stepOther
}

// noReasoningItem is the reasoning item a step leads with when it has none
// of its own (reasonFirst).
func noReasoningItem() map[string]any {
	return map[string]any{"type": "reasoning", "summary": []any{},
		"content": []map[string]any{{"type": "reasoning_text", "text": noReasoning}}}
}

// placedReasoningKey marks a Responses turn whose input withReasoningText
// gave a step noReasoningItem to lead with. A turn magpie built itself
// (rebuiltSocketInputKey) may hold them too, from buildResponses'
// reasonFirst.
type placedReasoningKey struct{}

func withPlacedReasoning(ctx context.Context) context.Context {
	return context.WithValue(ctx, placedReasoningKey{}, true)
}

func placedReasoning(ctx context.Context) bool {
	placed, _ := ctx.Value(placedReasoningKey{}).(bool)
	return placed
}

// noReasoningSum is noReasoningItem's digest as codexSocketItem has it.
var noReasoningSum = sync.OnceValue(func() itemSum {
	b, _ := json.Marshal(noReasoningItem())
	sum, _ := codexSocketItem(b)
	return sum
})

// placedNoReasoning says raw is noReasoningItem as magpie puts it ahead of
// a step that has no reasoning of its own: no id, no seal, no summary, its
// one text noReasoning. Neither the client nor the upstream wrote it, so a
// turn that carries on from a reply of a call alone is matched against
// that reply without it (#10684, ati121: an opencode-go reply of one
// function_call, replayed as it came, sent 350 KB whole because "reasoning
// is" next in the input where the reply had the call).
func placedNoReasoning(raw []byte) bool {
	if !bytes.Contains(raw, []byte(`"reasoning"`)) || topGet(raw, "id").Exists() {
		return false
	}
	sum, ok := codexSocketItem(raw)
	return ok && sum == noReasoningSum()
}

// reasonFirst has each step of the model's (a run of its reasoning, what it
// said and the calls it made, between a user message or a tool output and
// the next) that makes a call, or that follows a tool output, lead with a
// reasoning item: the step's first one moved ahead of the rest, else none.
// DeepSeek's /v1/responses reads a step as one assistant message whose
// thinking is the reasoning item it starts with, and turns the whole
// request away ("The `reasoning_text` in the thinking mode must be passed
// back to the API") when a step of the turn being continued starts with
// anything else: a call (#1592), or what the model said, as Codex sends a
// step that said something before its call with its reasoning between them,
// or with none, which magpie put between them (#1822). Checked against
// api.deepseek.com on 2026-10-12: [text, reasoning, call] and [output,
// text] are refused, [reasoning, text, call] and [output, reasoning, text]
// are taken. ok is false, and items comes back as it is, when every such
// step leads with one already.
func reasonFirst[T any](items []T, kinds []stepKind, none T) (led []T, ok bool) {
	step := func(k stepKind) bool { return k == stepReasoning || k == stepSaid || k == stepCall }
	afterOutput := false
	for i := 0; i < len(items); {
		if !step(kinds[i]) {
			switch kinds[i] {
			case stepOutput:
				afterOutput = true
			case stepTurn:
				afterOutput = false
			}
			if ok {
				led = append(led, items[i])
			}
			i++
			continue
		}
		j, calls, first := i, false, -1
		for ; j < len(items) && step(kinds[j]); j++ {
			calls = calls || kinds[j] == stepCall
			if kinds[j] == stepReasoning && first < 0 {
				first = j
			}
		}
		if (calls || afterOutput) && first != i {
			if !ok {
				led, ok = append(make([]T, 0, len(items)+1), items[:i]...), true
			}
			if first < 0 {
				led = append(led, none)
			} else {
				led = append(led, items[first])
			}
			for x := i; x < j; x++ {
				if x != first {
					led = append(led, items[x])
				}
			}
		} else if ok {
			led = append(led, items[i:j]...)
		}
		i = j
	}
	if !ok {
		return items, false
	}
	return led, true
}

// sealedReasoning is a reasoning item a Responses API sealed, fit to go
// back to one as it came: encrypted_content in it, and no reasoning text
// (which OpenAI and the ChatGPT backend refuse in input, #1411; one with
// text goes as before).
func sealedReasoning(p Part) bool {
	if !p.sealedBy(sealResponses) {
		return false
	}
	var it struct {
		Enc     string            `json:"encrypted_content"`
		Content []json.RawMessage `json:"content"`
	}
	return decodeJSON(p.Sealed, &it) == nil && it.Enc != "" && len(it.Content) == 0
}

// buildResponses renders a request for a Responses upstream.
func buildResponses(r *Request, model, host string, rejectTemp bool) []byte {
	// A translated request's system or developer message (Claude Code's
	// environment as a {role: "system"} message) is the harness's, not an
	// instruction item of a Responses client's own: it is folded into the
	// instructions as the Chat and Anthropic builds fold it
	// (responseInstructions) — a backend that takes user, assistant and
	// developer alone refuses the role with a 400 the agent sees (#4632).
	// A Responses client's own instruction items were kept by the read
	// (#2532) and go where they stood; so do a codex account's, which its
	// send says as developer ones in place (codexBody, buildFor).
	if !r.instructionsKept {
		r = responseInstructions(r)
	}
	// A turn's reasoning goes back as a reasoning item, as a model that
	// thinks between tool calls wants it (DeepSeek: "The reasoning_text in
	// the thinking mode must be passed back", #388). Only a DeepSeek model
	// gets it: OpenAI's and those in front of it read only their own
	// sealed reasoning, and may refuse an item without it.
	replay := replaysReasoning(model, host)
	// a second answer to one call is left out, as the Chat and Messages
	// builds leave it (dropSecondAnswers)
	ms := dropSecondAnswers(r.Messages)
	slab, input := newRespSlab(ms)
	// a deferred tool a result loaded goes in an additional_tools item
	// after that result and the results beside it, once, where the
	// upstream takes one (Request.LoadedInPlace, #2660)
	deferred := map[string]Tool{}
	placed := map[string]bool{}
	if r.LoadedInPlace {
		for _, t := range r.Tools {
			if t.Deferred {
				deferred[t.Name] = t
			}
		}
	}
	var loaded []any
	flushLoaded := func() {
		if len(loaded) > 0 {
			input = append(input, map[string]any{"type": "additional_tools", "role": "developer", "tools": loaded})
			loaded = nil
		}
	}
	for i := range ms {
		m := &ms[i]
		flushMsg := func() {
			content := slab.parts.made()
			if content == nil {
				return
			}
			flushLoaded()
			input = append(input, slab.items.one(respItem{kind: respMessage, name: m.Role, parts: content}))
		}
		for _, p := range m.Parts {
			switch p.Kind {
			case Text:
				if p.Text == "" && p.Signature != "" {
					continue // only Gemini's signature, which is Gemini's
				}
				t := "input_text"
				if m.Role == "assistant" {
					t = "output_text"
				}
				slab.parts.add(respPart{typ: t, text: p.Text})
			case File:
				if r.audioOn && isAudio(p) && p.Data != "" && m.Role == "user" {
					// a sound, to a Codex account's model that hears
					// one, in the shape Codex sends it (codex_audio.go)
					slab.parts.add(respPart{media: map[string]any{"type": "input_audio", "audio_url": dataText(p)}})
				} else if m.Role != "assistant" && p.MediaType == "application/pdf" && p.Data != "" {
					// the file itself, in Responses' own tongue (#5452):
					// file_data goes with a filename, and a PDF is the
					// file every Responses model reads
					slab.parts.add(respPart{media: map[string]any{"type": "input_file", "filename": "document.pdf", "file_data": dataText(p)}})
				} else {
					// a file only referenced (a Gemini fileUri, another
					// host's file id) is told of: Responses' file_id is
					// OpenAI's own, not that reference (#5452)
					t := "input_text"
					if m.Role == "assistant" {
						t = "output_text"
					}
					slab.parts.add(respPart{typ: t, text: attachmentText(p)})
				}
			case Image:
				if m.Role != "assistant" {
					slab.parts.add(respPart{media: map[string]any{"type": "input_image", "detail": responsesDetail(p.Detail), "image_url": dataText(p)}})
				}
			case Thinking:
				if !replay && sealedReasoning(p) {
					// a Responses API's own sealed reasoning goes back as
					// it came: id, summary and encrypted_content (#1445)
					flushMsg()
					flushLoaded()
					input = append(input, p.Sealed)
				} else if replay && p.Text != "" {
					flushMsg()
					flushLoaded()
					input = append(input, map[string]any{"type": "reasoning", "summary": []any{},
						"content": []map[string]any{{"type": "reasoning_text", "text": p.Text}}})
				}
			case ToolCall:
				flushMsg()
				flushLoaded()
				id := p.ID
				if id == "" {
					id = "call_" + newID()
				}
				// the arguments are read where the request holds them
				input = append(input, slab.items.one(respItem{kind: respCall, name: p.Name, callID: id, text: bytesStr(argsOf(p))}))
			case ToolResult:
				flushMsg()
				if p.Standalone != nil {
					input = append(input, p.Standalone)
					continue
				}
				out := respItem{kind: respOutput, callID: p.CallID, text: p.Text}
				if len(p.Images) > 0 {
					// an output can be a list of text and images
					if strings.TrimSpace(p.Text) != "" {
						slab.parts.add(respPart{typ: "input_text", text: p.Text})
					}
					for _, im := range p.Images {
						slab.parts.add(respPart{media: map[string]any{"type": "input_image", "detail": responsesDetail(im.Detail), "image_url": dataText(im)}})
					}
					out.parts = slab.parts.made()
				}
				input = append(input, slab.items.one(out))
				for _, name := range p.Loads {
					if t, ok := deferred[name]; ok && !placed[name] {
						placed[name] = true
						loaded = append(loaded, responsesTool(t))
					}
				}
			}
		}
		flushMsg()
	}
	flushLoaded()
	if replay {
		// each step that makes a call, or follows a tool output, leads with
		// its reasoning, or with a space's (#1592, #1822)
		kinds := make([]stepKind, len(input))
		for i, it := range input {
			var k struct {
				Type string `json:"type"`
				Role string `json:"role"`
			}
			switch v := it.(type) {
			case *respItem:
				k.Type, k.Role = v.typ(), v.role()
			case map[string]any:
				k.Type, _ = v["type"].(string)
				k.Role, _ = v["role"].(string)
			case json.RawMessage:
				decodeJSON(v, &k)
			}
			kinds[i] = stepKindOf(k.Type, k.Role)
		}
		input, _ = reasonFirst(input, kinds, any(noReasoningItem()))
	}
	out := map[string]any{"model": model, "input": input, "stream": r.Stream, "store": false}
	if len(r.ClientMetadata) > 0 {
		out["client_metadata"] = r.ClientMetadata
	}
	if len(r.AccessPrograms) > 0 {
		out["access_programs"] = r.AccessPrograms
	}
	if len(r.Text) > 0 || r.Format != nil {
		text := map[string]any{}
		decodeJSON(r.Text, &text)
		if r.Format != nil {
			text["format"] = r.Format.responses()
		}
		out["text"] = text
	}
	if r.CacheKey != "" {
		out["prompt_cache_key"] = r.CacheKey
	}
	if r.System != "" && provider.InstructionsAfterInput(model) {
		// GPT-6.2 reads top-level instructions after the input, uncached
		// every turn: the system prompt goes first in it instead
		out["input"] = append([]any{provider.DeveloperMessage(r.System)}, input...)
	} else if r.System != "" {
		out["instructions"] = r.System
	}
	if r.MaxTokens > 0 {
		out["max_output_tokens"] = r.MaxTokens
	}
	if !rejectTemp {
		if r.Temp != nil {
			out["temperature"] = *r.Temp
		}
		if r.TopP != nil {
			out["top_p"] = *r.TopP
		}
	}
	// Fast goes to OpenAI's own backends; another's may not know the tier
	if r.Fast && (host == "chatgpt.com" || host == "api.openai.com") {
		out["service_tier"] = "priority"
	}
	// Ultrafast the ChatGPT backend offers, and OpenAI's API on the models
	// its Ultrafast mode names (OoopsHh on X); elsewhere it goes as Fast
	if r.Ultrafast && (host == "chatgpt.com" || host == "api.openai.com" && provider.OpenAIUltra(model)) {
		out["service_tier"] = "ultrafast"
	}
	if r.OwnTier && r.Tier != "" {
		out["service_tier"] = r.Tier
	}
	if r.Effort != "" {
		effort := r.Effort
		if effort == "persistent" {
			effort = "disabled" // the API's word for it (responsesEffort)
		}
		out["reasoning"] = map[string]any{"effort": effort, "summary": "auto"}
	} else if r.Thinking {
		out["reasoning"] = map[string]any{"summary": "auto"}
	}
	// the client's include goes on as the request would have without
	// magpie. Sealed reasoning is asked for only with reasoning, as Codex
	// asks for it: OpenAI refuses it of a model that doesn't reason. What
	// comes back sealed goes to a Responses client as it came, and the
	// input's goes back to a Responses upstream, as it would without magpie
	// (#1445); an account or vendor that can't read another's turns it away,
	// and is asked again without it (foreignReasoning, withoutRefused).
	// Output token replay's include is OpenAI's alone, as Codex sends it
	// (forVendor): Copilot refuses it (echo_ts).
	var include []string
	asked := map[string]bool{}
	for _, v := range r.Include {
		if v == "" || asked[v] || (v == "reasoning.encrypted_content" && out["reasoning"] == nil) ||
			v == outputReplay && host != "chatgpt.com" && host != "api.openai.com" || !includeTaken(host, v) {
			continue
		}
		asked[v] = true
		include = append(include, v)
	}
	if len(r.Tools) > 0 || r.WebSearch {
		var tools []map[string]any
		for _, t := range r.Tools {
			if placed[t.Name] {
				continue // offered where it was loaded
			}
			tools = append(tools, responsesTool(t))
		}
		if r.WebSearch {
			tools = append(tools, map[string]any{"type": "web_search"})
			// the pages it found, which a client of another protocol is
			// told of (OpenAI's option; xAI's API isn't known to take it,
			// and Ark's refuses it, arkIncludes)
			if host != "api.x.ai" && includeTaken(host, "web_search_call.action.sources") && !slices.Contains(include, "web_search_call.action.sources") {
				include = append(include, "web_search_call.action.sources")
			}
		}
		if len(tools) > 0 {
			out["tools"] = tools
		}
		switch {
		case r.ToolChoice == "auto" || r.ToolChoice == "none" || r.ToolChoice == "required":
			out["tool_choice"] = r.ToolChoice
		case strings.HasPrefix(r.ToolChoice, "name:"):
			out["tool_choice"] = map[string]any{"type": "function", "name": strings.TrimPrefix(r.ToolChoice, "name:")}
		}
		if r.Parallel != nil {
			out["parallel_tool_calls"] = *r.Parallel
		}
	} else if r.ToolChoice == "none" {
		// tools turned off with none declared (Chat's "none", Anthropic's
		// {"type":"none"}, Gemini's NONE) still says so here, as a
		// Responses client's own request would, for a provider plugin that
		// adds a server-side tool (Grok's x_search) to tell it from no
		// choice (#3110). Only a plugin is sent it (the gateway leaves it
		// out for a vendor, which has no use for it: xAI turns it away).
		out["tool_choice"] = "none"
	}
	if len(include) > 0 {
		out["include"] = include
	}
	settled := toolsSettled(input) // before marshalBody lets the items go
	b, _ := marshalBody(out, "input")
	if settled {
		return b
	}
	// an item a steer or a notice put inside a run of calls and results
	// goes after the run, as a relayed request's does (joinToolRuns):
	// a strict upstream reads the run as ended there and refuses the
	// call's own answer "No tool output found for tool call <id>", every
	// turn of the conversation after (#7975)
	//
	// and a call the client left unanswered (a turn it interrupted) gets
	// its synthetic result, as buildChat's pairToolMessages and
	// buildAnthropic's pairToolBlocks give one: the Responses API refuses
	// the lone call, "No tool output found for function call <id>", on
	// every turn after it too (#2222)
	return mendToolItems(b, true, false)
}

// responsesTool is t as a Responses function tool. strict is said, as
// Codex says it: left out, the ChatGPT backend holds the schema to strict
// mode's rules and refuses a pattern with a lookaround (MiniMax Code's
// path, #383).
func responsesTool(t Tool) map[string]any {
	tool := map[string]any{"type": "function", "name": t.Name, "description": t.Description, "strict": t.Strict}
	if len(t.Schema) > 0 {
		tool["parameters"] = t.Schema
	}
	return tool
}

type rUsage struct {
	InputTokens        int `json:"input_tokens"`
	OutputTokens       int `json:"output_tokens"`
	TotalTokens        int `json:"total_tokens"`
	InputTokensDetails struct {
		CachedTokens int `json:"cached_tokens"`
		// what was written to the cache, which Codex reads too (#589)
		CacheWriteTokens int `json:"cache_write_tokens"`
	} `json:"input_tokens_details"`
	OutputTokensDetails struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
	// Quota: as cUsage's, read and never told
	Quota json.RawMessage `json:"quota,omitempty"`
	// MagpieDeferred: earlier calls of the turn, booked with this reply
	// and told apart from input_tokens as billable usage that never counts
	// toward context size (#9584)
	MagpieDeferred *rCounts `json:"magpie_deferred,omitempty"`
	// MagpieEstimated and MagpieCacheUnknown: as cUsage's. No plugin
	// answers in Responses: another magpie says them (usage_marks.go)
	MagpieEstimated    *rCounts `json:"magpie_estimated,omitempty"`
	MagpieCacheUnknown bool     `json:"magpie_cache_unknown"`
}

// rCounts is cCounts in Responses' names.
type rCounts struct {
	InputTokens      int `json:"input_tokens"`
	OutputTokens     int `json:"output_tokens"`
	CachedTokens     int `json:"cached_tokens"`
	CacheWriteTokens int `json:"cache_write_tokens"`
}

// usage is c as magpie counts, nil when it counts nothing.
func (c *rCounts) usage() *Usage {
	if c == nil {
		return nil
	}
	return (&cCounts{PromptTokens: c.InputTokens, CompletionTokens: c.OutputTokens,
		CachedTokens: c.CachedTokens, CacheWriteTokens: c.CacheWriteTokens}).usage()
}

// usage: input_tokens is the whole prompt, what was read from the cache and
// what was written to it among it.
func (u rUsage) usage() Usage {
	d := u.InputTokensDetails
	return Usage{Input: max(u.InputTokens-d.CachedTokens-d.CacheWriteTokens, 0), Output: u.OutputTokens,
		CacheRead: d.CachedTokens, CacheWrite: d.CacheWriteTokens, Reasoning: u.OutputTokensDetails.ReasoningTokens, Counted: quotaModel(u.Quota),
		Deferred: u.MagpieDeferred.usage(), Estimated: u.MagpieEstimated.usage(), cacheUnknown: u.MagpieCacheUnknown}
}

func (u Usage) responses() map[string]any {
	in := u.prompt()
	out := map[string]any{"input_tokens": in, "output_tokens": u.Output, "total_tokens": in + u.Output,
		"input_tokens_details":  map[string]any{"cached_tokens": u.CacheRead, "cache_write_tokens": u.CacheWrite},
		"output_tokens_details": map[string]any{"reasoning_tokens": u.Reasoning}}
	if d := u.Deferred; d != nil && d.prompt()+d.Output > 0 {
		out["magpie_deferred"] = map[string]any{"input_tokens": d.prompt(), "output_tokens": d.Output,
			"cached_tokens": d.CacheRead, "cache_write_tokens": d.CacheWrite}
	}
	if u.marked {
		if e := u.Estimated.chatCounts(); e != nil {
			out["magpie_estimated"] = &rCounts{InputTokens: e.PromptTokens, OutputTokens: e.CompletionTokens,
				CachedTokens: e.CachedTokens, CacheWriteTokens: e.CacheWriteTokens}
		}
		if u.cacheUnknown {
			out["magpie_cache_unknown"] = true
		}
	}
	return out
}

// responsesDecoder turns a Responses stream into events.
//
// A function call's arguments are given as their deltas come: a model
// writing a patch or a command for minutes is seen writing it (echo_ts on
// Discord: Codex on Copilot, translated for its web_search, saw nothing
// until the call was done). The deltas can leave out what the finished
// call holds (#613: Codex's spawn_agent came back with arguments {} where
// the request was translated, though the upstream's finished call had
// them), and what was sent of a call's arguments can't be taken back. So
// the deltas that would make the arguments whole JSON wait for the call's
// done events (jsonWhole), and the call is given what they add to it.
type responsesDecoder struct {
	started bool
	called  bool            // a function call was streamed
	calling bool            // a function call is open
	sent    strings.Builder // the open call's argument deltas given so far
	held    string          // its deltas since they made whole JSON, not given yet
	holds   growing         // where held is joined
	whole   jsonWhole       // where its deltas stand in their JSON
	full    string          // the open call's arguments as its done events give them
	// waiting are the calls added but not given yet, in the order added;
	// giving, while it lasts, is the call whose lines are being given
	waiting openList[*rCall]
	giving  *rCall
	// ready are those of them whose items ended while another was open,
	// and waited is how many calls have waited
	ready  []*rCall
	waited int
	// addedID is the id each reasoning item went out added by, by its
	// output_index: an upstream whose ids change per event (Copilot's)
	// does the same item done by another (#2974)
	addedID map[int]string
	// thought: a summary part of the open reasoning item has given text,
	// so the next part is set apart from it
	thought bool
	// customs are the custom_tool_calls streaming, read as function calls
	// (asFunctionCall)
	customs openList[*customCall]
	// given are the calls given the client, by "id:"+item id and
	// "call:"+call_id: a call whose item is done with none of its events
	// before is given then, once
	given map[string]bool
	// afterCall holds non-call completion events (sealed reasoning, search)
	// that arrived while a function call was still open, so emitting them
	// never closes the call before its remaining or held argument deltas
	// arrive (#10996).
	afterCall []Event
	// gave: the client was given something (text, a call, a search);
	// dropped and unknown are the output items it wasn't, a call it had
	// to run and a kind magpie doesn't know (noteItem)
	gave             bool
	dropped, unknown []string
	// what the deltas gave, for what a done item or the reply's last event
	// says alone (responses_end.go): an event of any output item came; the
	// messages and the reasoning given; a reasoning item is open
	items           bool
	texts, thoughts deltasGiven
	thinkBegan      bool
}

// rCall is a function_call item added before its arguments came (#3985):
// an upstream may add every call of a turn before any is argued, and a
// start given then would close the call before it with none of its own.
// Its lines are kept as they came and read when its own first arguments
// or its item done arrives. One added without a name waits until its done
// events name it (#11235), since the client is told a call's name as it
// starts.
type rCall struct {
	itemID string
	callID string
	index  int      // the output_index its events name
	lines  []string // its added, argument and item done lines
	ended  bool     // its output_item.done came
	listed bool     // the reply's last event lists it (giveListed)
	name   string   // the first name an event gave it; it waits for one
	nth    int      // which of the reply's waiting calls it is
	inOpen
}

func (c *rCall) keys() [3]foundBy {
	k := [3]foundBy{keyOfPlace(int64(c.index))}
	if c.itemID != "" {
		k[1] = keyOfID(c.itemID)
	}
	return k
}

// waitingCall is the call waiting whose item an event names, by item_id
// or, when it names none waiting, by output_index. An event that names
// nothing at all goes, while no call is open, to the first waiting one: a
// stream whose events name nothing streams its calls in order. nil when
// none is, and a delta naming no call waiting then goes on to the open
// one as before, so a stream whose events name nothing still reads.
func (d *responsesDecoder) waitingCall(itemID string, index *int) *rCall {
	if itemID != "" {
		if c := d.waiting.find(keyOfID(itemID)); c != nil {
			return c
		}
	}
	if index != nil {
		return d.waiting.find(keyOfPlace(int64(*index)))
	}
	if itemID == "" && !d.calling {
		return d.waiting.first()
	}
	return nil
}

// give hands the client a waiting call: its lines as they came, read one
// call at a time through the decoder as before. A call whose item hasn't
// done is then the open one, the rest of its arguments going on as they
// come.
func (d *responsesDecoder) give(c *rCall, emit func(Event)) error {
	d.waiting.drop(c)
	d.giving = c
	defer func() { d.giving = nil }()
	for _, line := range c.lines {
		if err := d.decode(line, emit); err != nil {
			return err
		}
	}
	return nil
}

// giveWaiting gives the calls still waiting, in their items' order: every
// one when the reply ends, else those whose items did while another call
// was open.
func (d *responsesDecoder) giveWaiting(all bool, emit func(Event)) error {
	calls := d.ready
	if all {
		calls = d.waiting.all()
	}
	slices.SortFunc(calls, func(a, b *rCall) int {
		return cmp.Or(cmp.Compare(a.index, b.index), cmp.Compare(a.nth, b.nth))
	})
	for _, c := range calls {
		if c.gone {
			continue // given as the rest of its arguments came
		}
		if err := d.give(c, emit); err != nil {
			return err
		}
	}
	d.ready = nil
	if all {
		d.endCall(emit) // the last one given may still be open
	}
	return nil
}

// argsDelta gives an open call's argument delta, or holds it when with
// it the deltas are whole JSON, which the done events may yet replace.
func (d *responsesDecoder) argsDelta(delta string, emit func(Event)) {
	if d.whole.feed(delta) {
		d.held = d.holds.add(d.held, "", delta)
		return
	}
	text := d.held + delta
	d.held = ""
	d.sent.WriteString(text)
	if text != "" {
		emit(Event{Kind: KToolArgs, Text: text})
	}
}

// endCall gives the rest of the open call's arguments: what was held, or
// what its done events give past what was sent where they hold more.
func (d *responsesDecoder) endCall(emit func(Event)) {
	if !d.calling {
		return
	}
	d.calling = false
	sent := d.sent.String()
	rest := d.held
	if args := pickArgs(sent+d.held, d.full); strings.HasPrefix(args, sent) {
		rest = args[len(sent):]
	}
	d.sent.Reset()
	d.held, d.full, d.whole = "", "", jsonWhole{}
	if rest != "" {
		emit(Event{Kind: KToolArgs, Text: rest})
	}
	if len(d.afterCall) > 0 {
		pending := d.afterCall
		d.afterCall = nil
		for _, ev := range pending {
			emit(ev)
		}
	}
}

func (d *responsesDecoder) emitAfterCall(ev Event, emit func(Event)) {
	if d.calling {
		d.afterCall = append(d.afterCall, ev)
		return
	}
	emit(ev)
}

// jsonWhole follows a stream of JSON text, a piece at a time, for whether
// what came so far is a whole object or array.
type jsonWhole struct {
	depth    int
	str, esc bool
	began    bool
}

// feed reads the next piece and says whether the text is whole after it.
func (j *jsonWhole) feed(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case j.esc:
			j.esc = false
		case j.str:
			if c == '\\' {
				j.esc = true
			} else if c == '"' {
				j.str = false
			}
		case c == '"':
			j.str = true
			if j.depth == 0 {
				j.began = false
			}
		case c == '{' || c == '[':
			j.depth++
			j.began = true
		case c == '}' || c == ']':
			j.depth--
		case c != ' ' && c != '\t' && c != '\n' && c != '\r' && j.depth == 0:
			j.began = false // a value that isn't one, or after one
		}
	}
	return j.began && j.depth == 0 && !j.str
}

// pickArgs is the fuller of a call's arguments as streamed and as its done
// events give them, JSON first.
func pickArgs(streamed, done string) string {
	s, f := strings.TrimSpace(streamed), strings.TrimSpace(done)
	switch sv, fv := json.Valid([]byte(s)), json.Valid([]byte(f)); {
	case fv && (!sv || len(f) > len(s)):
		return done
	case sv || f == "":
		return streamed
	default:
		return done
	}
}

func (d *responsesDecoder) decode(data string, emit func(Event)) error {
	// what is held is no event yet, so replyKept hasn't counted it
	if max(d.waiting.n, d.customs.n, len(d.afterCall), len(d.addedID)) > placesMost {
		return errPlacesTooMany()
	}
	if p, ok := pieceOf(data); ok {
		return d.decodePiece(p, data, emit)
	}
	lines, ok := d.asFunctionCall(data)
	if !ok {
		return d.decodeWhole(data, emit)
	}
	for _, line := range lines {
		if err := d.decodeEvent(line, emit); err != nil {
			return err
		}
	}
	return nil
}

// noteGiven notes the call an item is as given the client.
func (d *responsesDecoder) noteGiven(it rItem) {
	if d.given == nil {
		d.given = map[string]bool{}
	}
	if it.ID != "" {
		d.given["id:"+it.ID] = true
	}
	if it.CallID != "" {
		d.given["call:"+it.CallID] = true
	}
}

// wasGiven: the call an item is went to the client already.
func (d *responsesDecoder) wasGiven(it rItem) bool {
	return it.ID != "" && d.given["id:"+it.ID] || it.CallID != "" && d.given["call:"+it.CallID]
}

func (d *responsesDecoder) decodeEvent(data string, emit func(Event)) error {
	if p, ok := pieceOf(data); ok {
		return d.decodePiece(p, data, emit)
	}
	return d.decodeWhole(data, emit)
}

// decodeWhole is decodeEvent of an event that isn't a piece pieceOf reads.
func (d *responsesDecoder) decodeWhole(data string, emit func(Event)) error {
	var ev struct {
		Type  string `json:"type"`
		Delta string `json:"delta"`
		Item  rItem  `json:"item"`
		// the item an argument delta or done names, and where it sits
		ItemID      string `json:"item_id"`
		OutputIndex *int   `json:"output_index"`
		// function_call_arguments.done's
		Arguments string `json:"arguments"`
		Name      string `json:"name"`
		Response  struct {
			ID                string `json:"id"`
			Model             string `json:"model"`
			Status            string `json:"status"`
			Usage             rUsage `json:"usage"`
			IncompleteDetails *struct {
				Reason string `json:"reason"`
			} `json:"incomplete_details"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
			Output []rItem `json:"output"`
			// whose usage counts the reasoning of every turn, or of
			// this one alone (reasoning_included.go)
			Reasoning *replyReasoning `json:"reasoning"`
		} `json:"response"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := decodeJSON([]byte(data), &ev); err != nil {
		// an error in a shape of its own is still the reply's end (#1933)
		if e, ok := carriedError(data); ok {
			d.endCall(emit)
			emit(e)
		}
		return nil
	}
	switch ev.Type {
	case "response.created":
		if !d.started {
			d.started = true
			emit(Event{Kind: KStart, MsgID: ev.Response.ID, Model: ev.Response.Model})
		}
	case "response.output_item.added":
		d.items = true
		d.endCall(emit)
		if ev.Item.Type == "function_call" {
			if d.giving == nil {
				// the call waits for its own arguments (#3985)
				c := &rCall{itemID: ev.Item.ID, callID: ev.Item.CallID, name: ev.Item.Name, lines: []string{data}}
				if ev.OutputIndex != nil {
					c.index = *ev.OutputIndex
				}
				d.waited++
				c.nth = d.waited
				d.waiting.add(c)
				return nil
			}
			d.called, d.calling, d.gave = true, true, true
			d.noteGiven(ev.Item)
			emit(Event{Kind: KToolStart, ID: ev.Item.CallID, Name: cmp.Or(ev.Item.Name, d.giving.name)})
		}
		if ev.Item.Type == "message" {
			d.texts.since = false
		}
		if ev.Item.Type == "reasoning" {
			// an item of its own, by the id the upstream gave it (#1445)
			d.thought, d.thinkBegan, d.thoughts.since = false, true, false
			emit(Event{Kind: KThinkStart, ID: ev.Item.ID})
			if d.addedID == nil {
				d.addedID = map[int]string{}
			}
			if ev.OutputIndex != nil {
				d.addedID[*ev.OutputIndex] = ev.Item.ID
			}
		}
	case "response.reasoning_summary_part.added":
		// a summary comes in parts, each a heading and its paragraph; a
		// client given them as one text is given them apart, as the
		// Responses readers set them (pi-ai's adds "\n\n" a part), not
		// one part's heading run on into the last one's sentence
		if d.thought {
			d.thought = false
			emit(Event{Kind: KThink, Text: "\n\n"})
		}
	case "response.output_text.delta", "response.function_call_arguments.delta",
		"response.reasoning_summary_text.delta", "response.reasoning_text.delta",
		"response.reasoning.delta", "response.reasoning_summary.delta":
		p := replyPiece{typ: ev.Type, delta: ev.Delta, itemID: ev.ItemID}
		if ev.OutputIndex != nil {
			p.index, p.placed = *ev.OutputIndex, true
		}
		return d.decodePiece(p, data, emit)
	case "response.function_call_arguments.done":
		if d.giving == nil {
			if c := d.waitingCall(ev.ItemID, ev.OutputIndex); c != nil {
				c.lines = append(c.lines, data)
				c.name = cmp.Or(c.name, ev.Name)
				return nil
			}
		}
		if d.calling && ev.Arguments != "" {
			d.full = ev.Arguments
		}
	case "response.output_item.done":
		d.items = true
		d.noteItem(ev.Item.Type)
		if ev.Item.Type == "function_call" {
			if d.giving == nil {
				if c := d.waitingCall(ev.Item.ID, ev.OutputIndex); c != nil {
					c.lines = append(c.lines, data)
					c.name = cmp.Or(c.name, ev.Item.Name)
					if !c.ended && d.calling {
						d.ready = append(d.ready, c)
					}
					c.ended = true
					if d.calling {
						return nil // it goes when the open call is done with its own
					}
					return d.give(c, emit)
				}
			}
			if !d.calling && d.giving == nil && !d.wasGiven(ev.Item) {
				// done with none of its events before it (an upstream
				// that streams a call only whole): given now, whole
				d.called, d.gave = true, true
				d.noteGiven(ev.Item)
				emit(Event{Kind: KToolStart, ID: ev.Item.CallID, Name: ev.Item.Name})
				if args := cmp.Or(string(ev.Item.Arguments), "{}"); args != "" {
					emit(Event{Kind: KToolArgs, Text: args})
				}
				return d.giveWaiting(false, emit)
			}
			if ev.Item.Arguments != "" {
				d.full = string(ev.Item.Arguments)
			}
			d.endCall(emit)
			// the calls whose items ended while the open one streamed go
			// now — not while a call is being given, whose lines are still
			// reading; those go when the reply ends
			if d.giving == nil {
				if err := d.giveWaiting(false, emit); err != nil {
					return err
				}
			}
			return nil
		}
		d.giveDone(ev.Item, ev.OutputIndex, emit)
		if ev.Item.Type == "reasoning" && ev.Item.EncryptedContent != "" {
			// sealed: the item as the upstream wrote it, for a Responses
			// client and for its next request (#1445). An encoder knows
			// the item by the id it went out added by, so when the ids
			// change per event the done one is told by its own (#2974)
			if ev.OutputIndex != nil {
				if a := d.addedID[*ev.OutputIndex]; a != "" {
					ev.Item.ID = a
				}
			}
			var whole struct {
				Item json.RawMessage `json:"item"`
			}
			if decodeJSON([]byte(data), &whole) == nil && len(whole.Item) > 0 {
				d.emitAfterCall(Event{Kind: KSealed, Name: sealResponses, ID: ev.Item.ID, Text: string(whole.Item)}, emit)
			}
		}
		if a := ev.Item.Action; ev.Item.Type == "web_search_call" && a != nil && a.Query != "" {
			var hits []Hit
			for _, src := range a.Sources {
				if src.URL != "" {
					hits = append(hits, Hit{Title: src.URL, URL: src.URL})
				}
			}
			d.gave = true
			d.emitAfterCall(Event{Kind: KSearch, Text: a.Query, Hits: hits}, emit)
		}
	case "response.completed", "response.incomplete", "response.failed":
		d.endCall(emit)
		if ev.Response.Error != nil || ev.Type == "response.failed" || ev.Response.Status == "failed" {
			// a failed response is an error with or without the words
			// for it, never a whole reply (#1933)
			msg := ""
			if ev.Response.Error != nil {
				msg = ev.Response.Error.Message
			}
			status, said := requestRefused(data)
			code, fs, fsaid := filterRefused(data)
			if status == 0 {
				status, said = fs, fsaid
			}
			if status == 0 {
				// its code and words, not its message alone (#9421)
				status = eventStatus(data)
			}
			emit(Event{Kind: KError, Text: provider.SaidTyped(cmp.Or(msg, streamErrorText(data)), []byte(data)), Code: code, Status: status, Said: said,
				Resets: saidResets(data, time.Now()), VendorCode: streamErrorCode(data, code), ErrType: streamErrType(data)})
			return nil
		}
		// what only this event lists, then, as the reply ends, every call
		// still waiting before its stop
		if err := d.giveListed(data, ev.Response.Output, ev.Type == "response.completed" && ev.Response.Status != "incomplete", emit); err != nil {
			return err
		}
		if err := d.giveWaiting(true, emit); err != nil {
			return err
		}
		// a reply that left out a call its client had to run is not a
		// reply with nothing more to do (responsesItemFate)
		if why := d.unrun(); why != "" {
			emit(Event{Kind: KError, Text: why, Status: http.StatusBadGateway})
			return nil
		}
		stop := "stop"
		if ev.Response.Status == "incomplete" {
			stop = "length"
			if ev.Response.IncompleteDetails != nil && ev.Response.IncompleteDetails.Reason == "content_filter" {
				stop = "filter"
			}
		} else if d.called {
			stop = "tool" // every call the reply made was given, one listed here alone included
		}
		emit(Event{Kind: KStop, Stop: stop})
		u := ev.Response.Usage.usage()
		if ev.Response.Reasoning != nil {
			u.reasoningContext = ev.Response.Reasoning.context()
		}
		emit(Event{Kind: KUsage, Usage: u})
	case "error":
		d.endCall(emit)
		msg := ev.Message
		if ev.Error != nil {
			msg = cmp.Or(ev.Error.Message, msg)
		}
		status, said := requestRefused(data)
		code, fs, fsaid := filterRefused(data)
		if status == 0 {
			status, said = fs, fsaid
		}
		if status == 0 {
			status = eventStatus(data)
		}
		emit(Event{Kind: KError, Text: provider.SaidTyped(cmp.Or(msg, streamErrorText(data)), []byte(data)), Code: code, Status: status, Said: said,
			Resets: saidResets(data, time.Now()), VendorCode: streamErrorCode(data, code), ErrType: streamErrType(data)})
	}
	return nil
}

// decodePiece reads one piece of a reply's text, reasoning or arguments.
// p.delta is kept with what it is said in; data and p's item id are the
// caller's, copied where they are kept.
func (d *responsesDecoder) decodePiece(p replyPiece, data string, emit func(Event)) error {
	switch p.typ {
	case "response.output_text.delta":
		d.endCall(emit)
		d.items = true
		if p.delta != "" {
			d.gave = true
			d.texts.delta(p.itemID, p.at())
		}
		emit(Event{Kind: KText, Text: p.delta})
	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta",
		"response.reasoning.delta", "response.reasoning_summary.delta":
		d.endCall(emit)
		if p.delta != "" && (p.typ == "response.reasoning_summary_text.delta" || p.typ == "response.reasoning_summary.delta") {
			d.thought = true
		}
		d.items = true
		if p.delta != "" {
			d.thoughts.delta(p.itemID, p.at())
		}
		emit(Event{Kind: KThink, Text: p.delta})
	case "response.function_call_arguments.delta":
		d.items = true
		if d.giving == nil {
			if c := d.waitingCall(p.itemID, p.at()); c != nil {
				c.lines = append(c.lines, strings.Clone(data))
				if d.calling || c.name == "" {
					return nil // the open call keeps its own; this one waits its turn, or its name
				}
				return d.give(c, emit)
			}
		}
		if d.calling {
			d.argsDelta(p.delta, emit)
		} else {
			emit(Event{Kind: KToolArgs, Text: p.delta})
		}
	}
	return nil
}

// requestRefused is 400 and the vendor's error, as {"error":{…}}, when a
// Responses stream's error event or failed response says the request
// itself is at fault (type invalid_request_error): the ChatGPT backend
// answers an access program the workspace doesn't have with a 200 stream
// whose error event is access_program_not_enabled (magpie-releases#18).
// Asked again, on this account or another, it is refused the same way, so
// it is neither retried nor resumed, and a client answered whole gets its
// code and param. Read by the error object's type, never by its words.
func requestRefused(data string) (int, json.RawMessage) {
	for _, path := range []string{"error", "response.error"} {
		e := gjson.Get(data, path)
		if e.IsObject() && e.Get("type").String() == "invalid_request_error" {
			return http.StatusBadRequest, json.RawMessage(`{"error":` + e.Raw + `}`)
		}
	}
	return 0, nil
}

// saidError puts the type, code and param of the vendor's own error (an
// Event's Said) on the error a stream encoder writes, so a request the
// vendor refused reads as refused (invalid_request_error) to the agent and
// to the hold that decides whether to ask again, not as magpie's api_error
// (magpie-releases#18). Without Said it is left as it was.
func saidError(failed map[string]any, said json.RawMessage) {
	e := topGet(said, "error")
	for _, k := range []string{"type", "code", "param"} {
		if v := e.Get(k); v.Type == gjson.String && v.String() != "" {
			// filterRefused maps invalid_prompt to content_filter when called
			// without the message; keep invalid_prompt when the streamed message
			// already carries the flagged-policy wording (#10412).
			if k == "code" && v.String() == "content_filter" && failed[k] == "invalid_prompt" {
				if msg, _ := failed["message"].(string); flaggedWords.MatchString(msg) {
					continue
				}
			}
			failed[k] = v.String()
		}
	}
}

// codexKnows puts a refusal of a safety filter under the code Codex ends a
// turn on. Of a stream's response.failed it asks the whole turn again for
// every code it doesn't know, content_filter among them, so a picture
// Google had refused on every account was sent round again (#12080).
// invalid_prompt is what a refusal told before the stream began says too
// (responsesCodeFor), and Codex shows its message. The filter's own name
// stays as the type, for the hold and for a magpie asking this one to read
// the refusal in (policyRefusal). content_policy_violation Codex knows.
func codexKnows(failed map[string]any) {
	code, _ := failed["code"].(string)
	if filterReasons[code] == "" || code == "content_policy_violation" {
		return
	}
	failed["type"], failed["code"] = code, "invalid_prompt"
}

// resetsSaid puts on failed, an error event magpie writes, when the limit
// that refused the request renews, as the upstream said it (Event.Resets,
// in unix seconds, ChatGPT's resets_at): held before the reply began, the
// event is what the rest is read from (resetsIn), and without it a Claude
// Code turn on doubao-work's spent month rested a quarter of an hour
// (aaron0x10 on X).
func resetsSaid(failed map[string]any, t time.Time) {
	if !t.IsZero() {
		failed["resets_at"] = t.Unix()
	}
}

// responsesEncoder writes events as a Responses stream. Codex reads the
// full item from output_item.done and usage from response.completed.
type responsesEncoder struct {
	w       *sseWriter
	model   string
	id      string
	created int64
	seq     int
	started bool
	item    int             // index of the open output item
	open    Kind            // kind of the open item
	itemID  string          // id of the open item
	text    strings.Builder // text of the open message / reasoning
	// a reasoning item began upstream (KThinkStart): the next thinking
	// opens an item of its own, by thinkID when the upstream named it
	// rs_ … . thinkUp is the id it came with whatever its shape: the
	// sealed item done by it is the one that streamed, not another (#2974)
	thinkNew bool
	thinkID  string
	thinkUp  string
	// sig is Claude's signature of the open reasoning item's block, which
	// its encrypted_content carries back (claudeseal); bare is an item of
	// a block signed with no text, opened with no summary part
	sig    strings.Builder
	bare   bool
	output []any
	col    collector
	named  map[string]nsTool // the request's namespaced tools
	marked bool              // Request.marked
	// call is the open function_call item's id and name, kept here: the
	// collector's last part isn't it once a hidden thinking block (signed
	// with no text, or redacted) has come after the call (#1786)
	call Part
	// input reads a custom tool's input out of its call's arguments as
	// they come
	input customStream
	// a message's output_item.done, and the events after it, wait here
	// until its phase is known (phase.go, #2437)
	heldMsg  map[string]any
	held     []heldEvent
	searches int // web_search_call items emitted so far
	// out is the buffer deltaOf writes each delta into, kept for the next
	out []byte
}

type heldEvent struct {
	typ    string
	fields map[string]any
}

// callTo names the tool a function_call item is to as the client knows it:
// a namespaced tool by its name and namespace, not the flat name the model
// used.
func callTo(item map[string]any, name string, named map[string]nsTool) map[string]any {
	if q := named[name]; q.Search {
		// Codex runs its tool search itself, from the item it knows it by
		args, _ := item["arguments"].(string)
		delete(item, "name")
		item["type"], item["execution"], item["arguments"] = "tool_search_call", "client", searchCallArgs(args)
	} else if q.Custom {
		// a custom tool's call carries its free-form input, not arguments
		args, _ := item["arguments"].(string)
		delete(item, "arguments")
		item["type"], item["name"], item["input"] = "custom_tool_call", q.Name, ""
		if args != "" {
			item["input"] = customInput(args)
		}
		if q.Namespace != "" {
			item["namespace"] = q.Namespace
		}
	} else if q, ok := named[name]; ok {
		item["name"], item["namespace"] = q.Name, q.Namespace
		// Nothing magpie serves seals arguments. Codex reads a namespaced call
		// without this list as sealed: spawn_agent's message in MultiAgentV2
		// would reach the subagent as ciphertext, which is really plain text.
		item["encrypted_function_args"] = []any{}
	} else {
		item["name"] = name
	}
	return item
}

// itemPrefix is the prefix of a call item's id, by its type: OpenAI turns
// away a tool_search_call or custom_tool_call whose id isn't its own kind
// ("Invalid 'input[98].id': 'fc_…'. Expected an ID that begins with
// 'tsc'", openaiItemPrefix), and Codex hands the item back to it when the
// conversation goes there.
func itemPrefix(item map[string]any) string {
	if t, _ := item["type"].(string); openaiItemPrefix[t] != "" {
		return openaiItemPrefix[t]
	}
	return "fc_"
}

func (e *responsesEncoder) send(typ string, fields map[string]any) {
	if e.heldMsg != nil {
		e.held = append(e.held, heldEvent{typ, fields})
		if len(e.held) > heldMost {
			e.release("")
		}
		return
	}
	e.write(typ, fields)
}

// deltaOf sends a text, reasoning summary or arguments delta of the open
// item as write would marshal its map (keys in order: index is
// "content_index", "summary_index" or none, logprobs an empty list for
// text), written by hand into e.out: a reply is thousands of them. While
// a message waits for its phase the delta waits with it, as a map.
func (e *responsesEncoder) deltaOf(typ, index, delta string, logprobs bool) {
	if e.heldMsg != nil {
		f := map[string]any{"item_id": e.itemID, "output_index": e.item, "delta": delta}
		if index != "" {
			f[index] = 0
		}
		if logprobs {
			f["logprobs"] = []any{}
		}
		e.send(typ, f)
		return
	}
	b := slices.Grow(e.out[:0], len("event: \ndata: {")+2*len(typ)+len(`"content_index":0,"delta":,"item_id":,"logprobs":[],"output_index":,"sequence_number":,"summary_index":0,"type":""}`)+
		jsonStringSize(delta)+jsonStringSize(e.itemID)+40+2)
	b = append(b, "event: "...)
	b = append(b, typ...)
	b = append(b, "\ndata: {"...)
	if index == "content_index" {
		b = append(b, `"content_index":0,`...)
	}
	b = append(b, `"delta":`...)
	b = appendJSONString(b, delta)
	b = append(b, `,"item_id":`...)
	b = appendJSONString(b, e.itemID)
	if logprobs {
		b = append(b, `,"logprobs":[]`...)
	}
	b = append(b, `,"output_index":`...)
	b = strconv.AppendInt(b, int64(e.item), 10)
	b = append(b, `,"sequence_number":`...)
	b = strconv.AppendInt(b, int64(e.seq), 10)
	e.seq++
	if index == "summary_index" {
		b = append(b, `,"summary_index":0`...)
	}
	b = append(b, `,"type":"`...)
	b = append(b, typ...)
	b = append(b, "\"}\n\n"...)
	e.out = b
	e.w.raw(b)
}

func (e *responsesEncoder) write(typ string, fields map[string]any) {
	fields["type"] = typ
	fields["sequence_number"] = e.seq
	e.seq++
	e.w.event(typ, fields)
}

// release sends the waiting message's events, the message given phase
// (or none, for "").
func (e *responsesEncoder) release(phase string) {
	if e.heldMsg == nil {
		return
	}
	if phase != "" {
		e.heldMsg["phase"] = phase
	}
	held := e.held
	e.heldMsg, e.held = nil, nil
	for _, h := range held {
		e.write(h.typ, h.fields)
	}
}

func (e *responsesEncoder) response(status string, extra map[string]any) map[string]any {
	// a list, never null, before any item: Muse Code refuses a stream whose
	// response.created has output null (its nil slice in an any isn't nil)
	output := e.output
	if output == nil {
		output = []any{}
	}
	out := map[string]any{"id": e.id, "object": "response", "created_at": e.created, "status": status,
		"model": e.model, "output": output, "parallel_tool_calls": true, "tool_choice": "auto", "tools": []any{}}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// A Chat relay may send just "chatcmpl" until the last frame. By
// then response.created has named the turn, and another turn under
// the same id would replace it in prevResponses (#10199).
func translatedResponseID(id string) string {
	id = strings.TrimPrefix(id, "resp_")
	if id == "" || id == "chatcmpl" {
		id = newID()
	}
	return "resp_" + id
}

func (e *responsesEncoder) start(ev Event) {
	if e.started {
		return
	}
	e.started, e.item = true, -1
	e.id, e.created = translatedResponseID(ev.MsgID), time.Now().Unix()
	if ev.Model != "" {
		e.model = ev.Model
	}
	e.send("response.created", map[string]any{"response": e.response("in_progress", nil)})
	e.send("response.in_progress", map[string]any{"response": e.response("in_progress", nil)})
}

func (e *responsesEncoder) closeItem() {
	e.closeAs(nil)
}

// closeAs closes the open item, as sealed when the upstream wrote it
// whole (a reasoning item it sealed).
func (e *responsesEncoder) closeAs(sealed json.RawMessage) {
	if e.open == "" {
		return
	}
	var item any
	switch e.open {
	case Text:
		t := e.text.String()
		e.send("response.output_text.done", map[string]any{"item_id": e.itemID, "output_index": e.item, "content_index": 0, "text": t, "logprobs": []any{}})
		part := map[string]any{"type": "output_text", "text": t, "annotations": []any{}, "logprobs": []any{}}
		e.send("response.content_part.done", map[string]any{"item_id": e.itemID, "output_index": e.item, "content_index": 0, "part": part})
		m := map[string]any{"id": e.itemID, "type": "message", "role": "assistant", "status": "completed", "content": []map[string]any{part}}
		// its done waits for what comes next to say its phase
		e.release(phaseCommentary)
		item, e.heldMsg = m, m
	case Thinking:
		t := e.text.String()
		summary := []map[string]any{}
		if !e.bare {
			e.send("response.reasoning_summary_text.done", map[string]any{"item_id": e.itemID, "output_index": e.item, "summary_index": 0, "text": t})
			part := map[string]any{"type": "summary_text", "text": t}
			e.send("response.reasoning_summary_part.done", map[string]any{"item_id": e.itemID, "output_index": e.item, "summary_index": 0, "part": part})
			summary = append(summary, part)
		}
		m := map[string]any{"id": e.itemID, "type": "reasoning", "status": "completed", "summary": summary}
		if e.sig.Len() > 0 {
			// Claude's block, signed, for the next request to give back
			m["encrypted_content"] = claudeThinking(t, e.sig.String())
		}
		item = m
		if sealed != nil {
			item = sealed
		}
	case ToolCall:
		args := strings.TrimSpace(e.text.String())
		if args == "" {
			args = "{}"
		}
		p := e.call
		item = callTo(map[string]any{"id": e.itemID, "type": "function_call", "status": "completed", "call_id": p.ID, "arguments": args}, p.Name, e.named)
		switch q := e.named[p.Name]; {
		case q.Custom:
			// as OpenAI ends a custom tool's input deltas
			input, _ := item.(map[string]any)["input"].(string)
			e.send("response.custom_tool_call_input.done", map[string]any{"item_id": e.itemID, "output_index": e.item, "input": input})
		case !q.Search:
			e.send("response.function_call_arguments.done", callTo(map[string]any{"item_id": e.itemID, "output_index": e.item, "call_id": p.ID, "arguments": args}, p.Name, e.named))
		}
	}
	e.send("response.output_item.done", map[string]any{"output_index": e.item, "item": item})
	e.output = append(e.output, item)
	// the open item's upstream id went with it
	e.open, e.text, e.thinkUp = "", strings.Builder{}, ""
	e.sig, e.bare = strings.Builder{}, false
}

func (e *responsesEncoder) openItem(k Kind, prefix string, item map[string]any) {
	e.closeItem()
	if k != Thinking {
		e.release(phaseCommentary)
	}
	e.item++
	e.open, e.itemID = k, prefix+newID()
	if k == Thinking && e.thinkID != "" {
		e.itemID = e.thinkID
	}
	e.thinkNew, e.thinkID = false, ""
	item["id"] = e.itemID
	item["status"] = "in_progress"
	e.send("response.output_item.added", map[string]any{"output_index": e.item, "item": item})
}

func (e *responsesEncoder) event(ev Event) {
	if ev.Kind != KStart && !e.started {
		e.start(Event{})
	}
	switch ev.Kind {
	case KStart:
		e.start(ev)
	case KText:
		if ev.Text == "" {
			return
		}
		if e.open != Text {
			e.openItem(Text, "msg_", map[string]any{"type": "message", "role": "assistant", "content": []any{}})
			e.send("response.content_part.added", map[string]any{"item_id": e.itemID, "output_index": e.item, "content_index": 0,
				"part": map[string]any{"type": "output_text", "text": "", "annotations": []any{}, "logprobs": []any{}}})
		}
		e.text.WriteString(ev.Text)
		e.deltaOf("response.output_text.delta", "content_index", ev.Text, true)
	case KThink:
		if ev.Text == "" {
			return
		}
		if e.open != Thinking || e.thinkNew || e.bare {
			if e.open != Thinking || e.thinkNew {
				e.openItem(Thinking, "rs_", map[string]any{"type": "reasoning", "summary": []any{}})
			}
			e.bare = false
			e.send("response.reasoning_summary_part.added", map[string]any{"item_id": e.itemID, "output_index": e.item, "summary_index": 0,
				"part": map[string]any{"type": "summary_text", "text": ""}})
		}
		e.text.WriteString(ev.Text)
		e.deltaOf("response.reasoning_summary_text.delta", "summary_index", ev.Text, false)
	case KThinkStart:
		e.thinkNew, e.thinkID, e.thinkUp = true, "", ev.ID
		if strings.HasPrefix(ev.ID, "rs_") {
			e.thinkID = ev.ID
		}
	case KSig:
		if ev.Name != sealAnthropic || ev.Text == "" {
			break // Gemini's, which goes back on its own path
		}
		if e.open != Thinking || e.thinkNew {
			// a block signed with no text in it: an item all the same,
			// with no summary, for its signature to come back
			e.openItem(Thinking, "rs_", map[string]any{"type": "reasoning", "summary": []any{}})
			e.bare = true
		}
		e.sig.WriteString(ev.Text)
	case KSealed:
		if ev.Name == sealAnthropic {
			// Claude's redacted_thinking: an item with no summary, the
			// block whole in its encrypted_content
			e.closeItem()
			e.item++
			e.thinkNew, e.thinkID = false, ""
			id := "rs_" + newID()
			e.send("response.output_item.added", map[string]any{"output_index": e.item,
				"item": map[string]any{"id": id, "type": "reasoning", "status": "in_progress", "summary": []any{}}})
			item := map[string]any{"id": id, "type": "reasoning", "status": "completed", "summary": []any{}, "encrypted_content": claudeseal.Seal([]byte(ev.Text))}
			e.send("response.output_item.done", map[string]any{"output_index": e.item, "item": item})
			e.output = append(e.output, item)
			break
		}
		if ev.Name != sealResponses {
			break // another API's, which a Responses client can't read
		}
		raw := json.RawMessage(ev.Text)
		if e.open == Thinking && !e.thinkNew && (ev.ID == "" || ev.ID == e.itemID || ev.ID == e.thinkUp) {
			// the item streamed so far, done as the upstream wrote it,
			// made over when it carries its text (another vendor's,
			// #2855); its events name it by the id they already carried
			e.closeAs(magpieMadeReasoningRaw(raw, e.itemID))
			break
		}
		// none of it streamed (no summary): added and done whole, made
		// over when the item carries its text (#2855)
		raw = magpieMadeReasoningRaw(raw, "")
		e.closeItem()
		e.item++
		e.thinkNew, e.thinkID = false, ""
		e.send("response.output_item.added", map[string]any{"output_index": e.item, "item": raw})
		e.send("response.output_item.done", map[string]any{"output_index": e.item, "item": raw})
		e.output = append(e.output, raw)
	case KSearch:
		// A search arrives whole, after it ran. Tell the client its query
		// and sources, as Anthropic's encoder does, without inventing
		// earlier in-progress events or citation offsets in the answer.
		e.closeItem()
		e.release(phaseCommentary)
		e.item++
		e.searches++
		item := responsesSearchItem(ev.Text, ev.Hits)
		e.send("response.output_item.added", map[string]any{"output_index": e.item, "item": item})
		e.send("response.web_search_call.completed", map[string]any{"output_index": e.item, "item_id": item["id"]})
		e.send("response.output_item.done", map[string]any{"output_index": e.item, "item": item})
		e.output = append(e.output, item)
	case KToolStart:
		if ev.ID == "" {
			ev.ID = "call_" + newID()
		}
		// Open (and so close the previous item) before recording this call:
		// closeItem reads the previous call's id and name from e.call.
		item := callTo(map[string]any{"type": "function_call", "call_id": ev.ID, "arguments": ""}, ev.Name, e.named)
		e.openItem(ToolCall, itemPrefix(item), item)
		e.call = Part{Kind: ToolCall, ID: ev.ID, Name: ev.Name}
		e.input = customStream{}
		e.col.add(ev)
		return
	case KToolArgs:
		if e.open == ToolCall && ev.Text != "" {
			e.text.WriteString(ev.Text)
			switch q := e.named[e.call.Name]; {
			case q.Custom:
				// a custom tool's input, as it is read out of the
				// arguments: what the model writes of a patch is seen as
				// it writes it, as from OpenAI
				if in := e.input.feed(ev.Text); in != "" {
					e.deltaOf("response.custom_tool_call_input.delta", "", in, false)
				}
			default:
				e.deltaOf("response.function_call_arguments.delta", "", ev.Text, false)
			}
		}
	case KError:
		e.dropIncompleteCustom()
		e.closeItem()
		e.release("")
		failed := map[string]any{"code": cmp.Or(ev.Code, ev.VendorCode, responsesCodeFor(ev.Status, ev.Text)), "message": ev.Text}
		saidError(failed, ev.Said)
		codexKnows(failed)
		resetsSaid(failed, ev.Resets)
		e.send("response.failed", map[string]any{"response": e.response("failed", map[string]any{"error": failed})})
	}
	e.col.add(ev)
}

// dropIncompleteCustom discards an open translated custom tool call whose
// JSON argument wrapper is empty or incomplete, so a failed or truncated
// stream emits response.failed / response.incomplete without marking a
// broken wrapper as a completed custom tool call (#10476).
func (e *responsesEncoder) dropIncompleteCustom() {
	if e.open != ToolCall || !e.named[e.call.Name].Custom {
		return
	}
	if args := strings.TrimSpace(e.text.String()); args != "" && json.Valid([]byte(args)) {
		return
	}
	e.open, e.text, e.thinkUp = "", strings.Builder{}, ""
	e.sig, e.bare = strings.Builder{}, false
	e.input = customStream{}
}

// keepalive is response.in_progress again: Codex's idle timeout counts
// events only, an SSE comment never reaching it, and skips this one.
func (e *responsesEncoder) keepalive() {
	if !e.started {
		e.start(Event{}) // response.created and response.in_progress
		return
	}
	// past what's waiting: a keepalive held back keeps nothing alive
	e.write("response.in_progress", map[string]any{"response": e.response("in_progress", nil)})
}

func (e *responsesEncoder) finish() {
	if !e.started {
		e.start(Event{})
	}
	res := e.col.finish()
	if res.Stop == "length" || res.Stop == "filter" {
		e.dropIncompleteCustom()
	}
	e.closeItem()
	status, typ := "completed", "response.completed"
	res.Usage.marked = e.marked
	extra := map[string]any{"usage": res.Usage.responses(), "incomplete_details": nil}
	if res.Stop == "length" || res.Stop == "filter" {
		status, typ = "incomplete", "response.incomplete"
		reason := "max_output_tokens"
		if res.Stop == "filter" {
			reason = "content_filter"
		}
		extra["incomplete_details"] = map[string]any{"reason": reason}
	}
	if status == "completed" {
		e.release(phaseFinal)
	}
	e.release("")
	for range res.Usage.untold(e.searches) {
		e.item++
		item := map[string]any{"id": "ws_" + newID(), "type": "web_search_call", "status": "completed"}
		e.send("response.output_item.added", map[string]any{"output_index": e.item, "item": item})
		e.send("response.web_search_call.completed", map[string]any{"output_index": e.item, "item_id": item["id"]})
		e.send("response.output_item.done", map[string]any{"output_index": e.item, "item": item})
		e.output = append(e.output, item)
	}
	e.send(typ, map[string]any{"response": e.response(status, extra)})
}

// searchItemsMost is the most web_search_call items a reply is given for
// searches that only its usage told of. The number is the vendor's word: a
// reply of a few bytes that counted two billion searches had an item, and
// three events of a stream, made and kept for each, until magpie had no
// memory left.
const searchItemsMost = 200

// untold is how many web_search_call items a Responses reply is still given
// for the searches u counts, told of them already.
func (u Usage) untold(told int) int {
	return min(u.searches-told, searchItemsMost)
}

// responsesSearchItem keeps a completed search in both Responses reply forms.
// Keep query for older clients and queries for clients using the current API.
func responsesSearchItem(query string, hits []Hit) map[string]any {
	sources := make([]map[string]any, 0, len(hits))
	for _, h := range hits {
		if h.URL != "" {
			sources = append(sources, map[string]any{"type": "url", "url": h.URL})
		}
	}
	return map[string]any{
		"id": "ws_" + newID(), "type": "web_search_call", "status": "completed",
		"action": map[string]any{"type": "search", "query": query, "queries": []string{query}, "sources": sources},
	}
}

// renderResponses is the non-streaming reply.
func renderResponses(res Result, model string, named map[string]nsTool) []byte {
	output := []any{}
	already := 0
	for _, p := range res.Parts {
		if p.Kind == Search {
			already++
		}
	}
	for range res.Usage.untold(already) {
		output = append(output, map[string]any{"id": "ws_" + newID(), "type": "web_search_call", "status": "completed"})
	}
	for _, p := range res.Parts {
		switch p.Kind {
		case Text:
			if p.Text == "" && p.Signature != "" {
				continue // only Gemini's signature, which is Gemini's
			}
			output = append(output, map[string]any{"id": "msg_" + newID(), "type": "message", "role": "assistant", "status": "completed",
				"content": []map[string]any{{"type": "output_text", "text": p.Text, "annotations": []any{}}}})
		case Thinking:
			if p.sealedBy(sealResponses) {
				// as the upstream wrote it: id, summary, encrypted_content;
				// made over when it carries its text (another vendor's,
				// #2855)
				output = append(output, magpieMadeReasoningRaw(p.Sealed, ""))
				continue
			}
			if p.sealedBy(sealAnthropic) {
				// Claude's redacted_thinking, whole, to come back (claudeseal)
				output = append(output, map[string]any{"id": "rs_" + newID(), "type": "reasoning", "status": "completed",
					"summary": []any{}, "encrypted_content": claudeseal.Seal(p.Sealed)})
				continue
			}
			claude := p.SignedBy == sealAnthropic && p.Signature != ""
			if p.Text == "" && !claude {
				continue // another API's sealed thinking, or only its signature
			}
			summary := []map[string]any{}
			if p.Text != "" {
				summary = append(summary, map[string]any{"type": "summary_text", "text": p.Text})
			}
			item := map[string]any{"id": "rs_" + newID(), "type": "reasoning", "status": "completed", "summary": summary}
			if claude {
				item["encrypted_content"] = claudeThinking(p.Text, p.Signature)
			}
			output = append(output, item)
		case ToolCall:
			id := p.ID
			if id == "" {
				id = "call_" + newID()
			}
			item := callTo(map[string]any{"type": "function_call", "status": "completed",
				"call_id": id, "arguments": argsString(p)}, p.Name, named)
			item["id"] = itemPrefix(item) + newID()
			output = append(output, item)
		case Search:
			output = append(output, responsesSearchItem(p.Text, p.Hits))
		}
	}
	id := translatedResponseID(res.ID)
	if res.Model != "" {
		model = res.Model
	}
	status := "completed"
	var incomplete any
	switch res.Stop {
	case "length":
		status, incomplete = "incomplete", map[string]any{"reason": "max_output_tokens"}
	case "filter":
		// as the stream says it (#248)
		status, incomplete = "incomplete", map[string]any{"reason": "content_filter"}
	}
	phaseOutput(output, status == "completed")
	b, _ := json.Marshal(map[string]any{"id": id, "object": "response", "created_at": time.Now().Unix(), "status": status,
		"model": model, "output": output, "usage": res.Usage.responses(), "incomplete_details": incomplete,
		"parallel_tool_calls": true, "tool_choice": "auto", "tools": []any{}, "error": nil})
	return b
}

// isCollaborationMode: p is a Codex collaboration mode block (Default,
// Plan), a part of a developer message, which says the thread's mode from
// there on.
func isCollaborationMode(p Part) bool {
	return p.Kind == Text && strings.HasPrefix(strings.TrimSpace(p.Text), "<collaboration_mode>")
}

// latestModeInSystem is system with each collaboration mode block lifted
// into it (sysModes, where each is) saying the conversation's latest mode
// instead. The system prompt is the history's first developer messages, so
// it holds the mode the thread started in or was compacted in, and a switch
// made after a reply goes in its turn as a reminder: the system prompt said
// Plan mode "until a developer message explicitly ends it", and the
// Default switch a user turn carried did not end it, so the model kept
// planning on every turn (#6835 after a compaction in Plan mode, through
// the Claude subscription's append.md; #6100 on Chat). The system prompt
// changes when the mode does (a new run for the Claude subscription, a
// cache write anew), not on every turn. Codex's words are kept; only which
// of its blocks the prompt carries is the latest.
//
// The mode is said again for as long as that adds up to modesMost, and a
// block past it is left out: a request of 202 KB, 1,500 blocks before a mode
// of 60 KB, went on as 90 MB.
func latestModeInSystem(system string, sysModes [][2]int, mode string) string {
	if !slices.ContainsFunc(sysModes, func(m [2]int) bool { return system[m[0]:m[1]] != mode }) {
		return system
	}
	var b strings.Builder
	from, said := 0, 0
	for _, m := range sysModes {
		b.WriteString(system[from:m[0]])
		from = m[1]
		if said == 0 || said+len(mode) <= modesMost {
			b.WriteString(mode)
			said += len(mode)
		}
	}
	b.WriteString(system[from:])
	return b.String()
}

// modesMost is how many bytes of a system prompt say the collaboration mode
// (a Codex mode is a few KB; one thread's prompt said it 4 times).
const modesMost = 1 << 20
