package gateway

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// ---- Google Gemini API (client side) ----------------------------------------
//
// Gemini CLI speaks only Google's own API, so the gateway serves it:
//   POST /v1beta/models/{model}:generateContent
//   POST /v1beta/models/{model}:streamGenerateContent?alt=sse
//   POST /v1beta/models/{model}:countTokens
//   GET  /v1beta/models
// The model is in the path, so the route handler folds it (and whether the
// call streams) into the body before the shared request path sees it.

type gPart struct {
	Text       string `json:"text,omitempty"`
	Thought    bool   `json:"thought,omitempty"`
	Signature  string `json:"thoughtSignature,omitempty"`
	InlineData *struct {
		MimeType string `json:"mimeType"`
		Data     string `json:"data"`
	} `json:"inlineData,omitempty"`
	FileData *struct {
		MimeType string `json:"mimeType"`
		FileURI  string `json:"fileUri"`
	} `json:"fileData,omitempty"`
	// ExecutableCode and CodeExecutionResult are the code the model ran
	// with Google's codeExecution, and what it gave back
	ExecutableCode *struct {
		Language string `json:"language,omitempty"`
		Code     string `json:"code"`
	} `json:"executableCode,omitempty"`
	CodeExecutionResult *struct {
		Outcome string `json:"outcome,omitempty"`
		Output  string `json:"output,omitempty"`
	} `json:"codeExecutionResult,omitempty"`
	FunctionCall *struct {
		ID           string          `json:"id,omitempty"`
		Name         string          `json:"name"`
		Args         json.RawMessage `json:"args,omitempty"`
		PartialArgs  json.RawMessage `json:"partialArgs,omitempty"`
		WillContinue bool            `json:"willContinue,omitempty"`
	} `json:"functionCall,omitempty"`
	FunctionResponse *struct {
		ID       string          `json:"id,omitempty"`
		Name     string          `json:"name"`
		Response json.RawMessage `json:"response,omitempty"`
		// Parts is what the function gave back beside its response: the
		// image agy's view_file read, as inlineData (#1038)
		Parts []gPart `json:"parts,omitempty"`
	} `json:"functionResponse,omitempty"`
}

type gContent struct {
	Role  string  `json:"role,omitempty"`
	Parts []gPart `json:"parts"`
}

type gRequest struct {
	Model             string          `json:"model"`
	Stream            bool            `json:"stream"`
	ServiceTier       string          `json:"serviceTier,omitempty"`
	SafetySettings    json.RawMessage `json:"safetySettings,omitempty"`
	Contents          []gContent      `json:"contents"`
	SystemInstruction json.RawMessage `json:"systemInstruction,omitempty"`
	Tools             []struct {
		FunctionDeclarations []struct {
			Name                 string          `json:"name"`
			Description          string          `json:"description,omitempty"`
			Parameters           json.RawMessage `json:"parameters,omitempty"`
			ParametersJSONSchema json.RawMessage `json:"parametersJsonSchema,omitempty"`
		} `json:"functionDeclarations,omitempty"`
	} `json:"tools,omitempty"`
	ToolConfig *struct {
		FunctionCallingConfig *struct {
			Mode                 string   `json:"mode"`
			AllowedFunctionNames []string `json:"allowedFunctionNames,omitempty"`
		} `json:"functionCallingConfig,omitempty"`
	} `json:"toolConfig,omitempty"`
	GenerationConfig *struct {
		MaxOutputTokens    int             `json:"maxOutputTokens,omitempty"`
		Temperature        *float64        `json:"temperature,omitempty"`
		TopP               *float64        `json:"topP,omitempty"`
		StopSequences      []string        `json:"stopSequences,omitempty"`
		ResponseMimeType   string          `json:"responseMimeType,omitempty"`
		ResponseSchema     json.RawMessage `json:"responseSchema,omitempty"`
		ResponseJSONSchema json.RawMessage `json:"responseJsonSchema,omitempty"`
		ThinkingConfig     *gThinking      `json:"thinkingConfig,omitempty"`
		ImageConfig        json.RawMessage `json:"imageConfig,omitempty"`
	} `json:"generationConfig,omitempty"`
}

// gThinking is a Gemini request's generationConfig.thinkingConfig.
type gThinking struct {
	ThinkingBudget  *int   `json:"thinkingBudget,omitempty"`
	ThinkingLevel   string `json:"thinkingLevel,omitempty"`
	IncludeThoughts bool   `json:"includeThoughts,omitempty"`
}

// effort is the reasoning the thinkingConfig asks for: its level, else its
// budget as the level it is nearest, -1 (the model decides) as medium. ""
// when it asks for none: a budget of 0, or includeThoughts alone.
func (tc *gThinking) effort() string {
	switch {
	case tc.ThinkingLevel != "":
		return effortOf(tc.ThinkingLevel)
	case tc.ThinkingBudget != nil && *tc.ThinkingBudget < 0:
		return "medium" // -1: let the model decide
	case tc.ThinkingBudget != nil:
		return effortOfBudget(*tc.ThinkingBudget)
	}
	return ""
}

// geminiBodyEffort is the reasoning a Gemini request's generationConfig
// asks for through its thinkingConfig, as parseGemini reads it (#4529):
// the level it names, else its budget as the level it is nearest. ""
// when it asks for none, or there is no thinkingConfig.
func geminiBodyEffort(body []byte) string {
	var g struct {
		GenerationConfig *struct {
			ThinkingConfig *gThinking `json:"thinkingConfig"`
		} `json:"generationConfig"`
	}
	if decodeJSON(geminiCamel(body), &g) != nil || g.GenerationConfig == nil || g.GenerationConfig.ThinkingConfig == nil {
		return ""
	}
	return g.GenerationConfig.ThinkingConfig.effort()
}

// buildGemini is a generateContent body for an upstream that speaks Gemini
// itself (Factory's /api/llm/g). The contents are the ones Code Assist
// sends inside its envelope. systemInstruction has no role: droid sends
// {parts:[{text}]}. droid sends no stream field; Factory answers SSE either
// way, and a client that asked for JSON is given it after the fact.
func buildGemini(r *Request, model string) ([]byte, error) {
	req := geminiRequest(r, model, "gemini")
	req["model"] = model
	return marshalBody(req, "")
}

// geminiRequest is the request inside the Code Assist envelope that
// buildCodeAssistSent builds for agent, with a systemInstruction with no
// role.
func geminiRequest(r *Request, model, agent string) map[string]any {
	req := codeAssistInner(r, model, agent, false)
	if si, ok := req["systemInstruction"].(map[string]any); ok {
		delete(si, "role")
	}
	if streamsGeminiArgs(r, model) {
		if tc, ok := req["toolConfig"].(map[string]any); ok {
			if fc, ok := tc["functionCallingConfig"].(map[string]any); ok {
				fc["streamFunctionCallArguments"] = true
			}
		}
	}
	// the rest of what a Gemini client asked, as it sent it (#3937): the
	// Gemini API and Vertex AI speak the request's own shape, so their
	// generationConfig carries what magpie doesn't read beside what it
	// rebuilt — magpie's word for a field it sets stands (a draw model's
	// responseModalities).
	if len(r.GenConfig) > 0 {
		gen, ok := req["generationConfig"].(map[string]any)
		if !ok {
			gen = map[string]any{}
			req["generationConfig"] = gen
		}
		for k, v := range r.GenConfig {
			if _, set := gen[k]; !set {
				gen[k] = json.RawMessage(v)
			}
		}
	}
	if r.GeminiServiceTier != "" {
		req["serviceTier"] = r.GeminiServiceTier
	}
	if len(r.GeminiSafety) > 0 {
		req["safetySettings"] = r.GeminiSafety
	}
	return req
}

// geminiCamel spells a Gemini request's fields in camelCase. Google's API
// reads proto JSON, which takes a field by either name — inline_data,
// mime_type, function_call as well as inlineData — and clients (agy, the
// Python SDK's raw calls) send the snake_case ones; read only as camelCase
// an image or a PDF was left out, and the model made up what it held
// (#934). The values that are the caller's own — a call's args, a
// result's response, the schemas — keep their keys as they are.
func geminiCamel(body []byte) []byte {
	if !bodyHas(body, "_") {
		return body
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return body
	}
	changed := false
	v = camelKeys(v, &changed)
	if !changed {
		return body
	}
	out, err := json.Marshal(v)
	if err != nil {
		return body
	}
	return out
}

// geminiOwn are the fields whose values are the caller's, not Google's:
// their keys are kept as they are.
var geminiOwn = map[string]bool{"args": true, "response": true, "parameters": true, "parametersJsonSchema": true,
	"responseSchema": true, "responseJsonSchema": true, "labels": true}

func camelKeys(v any, changed *bool) any {
	switch t := v.(type) {
	case []any:
		for i := range t {
			t[i] = camelKeys(t[i], changed)
		}
	case map[string]any:
		for k, val := range t {
			nk := k
			if strings.Contains(k, "_") {
				nk = snakeToCamel(k)
			}
			if !geminiOwn[nk] {
				val = camelKeys(val, changed)
			}
			if nk == k {
				t[k] = val
				continue
			}
			*changed = true
			delete(t, k)
			if _, both := t[nk]; !both { // sent both ways, the camelCase one is kept
				t[nk] = val
			}
		}
	}
	return v
}

func snakeToCamel(s string) string {
	parts := strings.Split(s, "_")
	for i := 1; i < len(parts); i++ {
		if p := parts[i]; p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, "")
}

// genReadOrBuilt are generationConfig's keys magpie reads itself or writes
// its own of: they are rebuilt from the request when it is sent on
// (buildCodeAssistSent), not carried as they came (#3937). candidateCount
// is one too: magpie reads a reply as one answer (codeAssistDecoder runs every
// candidate's parts into it), so a second candidate would be mixed into
// the first.
var genReadOrBuilt = map[string]bool{
	"maxOutputTokens": true, "temperature": true, "topP": true, "stopSequences": true,
	"responseMimeType": true, "responseSchema": true, "responseJsonSchema": true,
	"thinkingConfig": true, "imageConfig": true, "candidateCount": true,
}

func parseGemini(body []byte) (*Request, error) {
	body = geminiCamel(body)
	var g gRequest
	if err := decodeJSON(body, &g); err != nil {
		return nil, fmt.Errorf("invalid request: %v", err)
	}
	r := &Request{Model: g.Model, Stream: g.Stream, hideThoughts: true, GeminiServiceTier: tierWord(g.ServiceTier)}
	if gjson.GetBytes(g.SafetySettings, "0").Exists() {
		r.GeminiSafety = g.SafetySettings
	}
	r.System = geminiText(g.SystemInstruction)
	if r.System != "" {
		r.systemParts = []string{r.System}
	}
	if gc := g.GenerationConfig; gc != nil {
		r.MaxTokens, r.Temp, r.TopP, r.Stop = gc.MaxOutputTokens, gc.Temperature, gc.TopP, gc.StopSequences
		if tc := gc.ThinkingConfig; tc != nil {
			r.Effort = tc.effort()
			r.Thinking = r.Effort != ""
			r.hideThoughts = !tc.IncludeThoughts
		}
		// the size and shape of the image asked for, which only an
		// upstream that speaks Gemini takes (#3820)
		if ic := gc.ImageConfig; len(ic) > 0 && string(ic) != "null" {
			r.ImageConfig = ic
		}
		// structured output, asked for in the upstream's own field
		// (Format) and in words as well: a Gemini client doesn't know
		// OpenAI's rule that a json_object's prompt say "JSON"
		if strings.HasPrefix(gc.ResponseMimeType, "application/json") {
			ask := "Respond with a single JSON value and nothing else"
			// told: the ask is the format in words already, so inSystem,
			// for an upstream that can't take it in a field, doesn't add
			// "a single JSON object", and an array stays one
			r.Format = &Format{Type: "json_object", told: true}
			if s := firstJSON(gc.ResponseJSONSchema, gc.ResponseSchema); s != "" {
				ask += ", matching this JSON schema:\n" + s
				r.Format = &Format{Type: "json_schema", Name: formatName, Schema: json.RawMessage(s)}
			}
			if r.System != "" {
				r.System += "\n\n"
			}
			r.System += ask + "."
		}
		// the rest of what the client asked, carried for a Gemini upstream
		// as it was sent (#3937). The body was spelled in camelCase on its
		// way in (geminiCamel).
		var raw struct {
			GenerationConfig map[string]json.RawMessage `json:"generationConfig"`
		}
		if decodeJSON(body, &raw) == nil {
			for k, v := range raw.GenerationConfig {
				if !genReadOrBuilt[k] && len(v) > 0 && string(v) != "null" {
					if r.GenConfig == nil {
						r.GenConfig = make(map[string]json.RawMessage, len(raw.GenerationConfig))
					}
					r.GenConfig[k] = v
				}
			}
		}
	}
	// function results carry the call's id when the client kept it; older
	// clients send only the name, matched to the first call of that name
	// still unanswered, as Gemini lists a turn's responses in its calls'
	// order (two calls of one function each get their own answer), else to
	// the latest call of that name.
	//
	// Id-less calls get deterministic per-request ordinal IDs (call_g_1,
	// call_g_2, …) skipping any explicit IDs in g.Contents, so replaying the
	// same history on later turns produces byte-identical translated prefixes
	// for upstream prompt caching and agy-tui continuation (#10257).
	var usedIDs map[string]bool
	synthSeq := 0
	nextSynthID := func() string {
		if usedIDs == nil {
			usedIDs = map[string]bool{}
			for _, c := range g.Contents {
				for _, p := range c.Parts {
					if p.FunctionCall != nil && p.FunctionCall.ID != "" {
						usedIDs[p.FunctionCall.ID] = true
					}
					if p.FunctionResponse != nil && p.FunctionResponse.ID != "" {
						usedIDs[p.FunctionResponse.ID] = true
					}
				}
			}
		}
		for {
			synthSeq++
			cand := "call_g_" + strconv.Itoa(synthSeq)
			if !usedIDs[cand] {
				usedIDs[cand] = true
				return cand
			}
		}
	}
	names := map[string]string{}
	open := map[string]*openCalls{} // calls of each name not yet answered
	for _, c := range g.Contents {
		role := "user"
		if c.Role == "model" || c.Role == "assistant" {
			role = "assistant"
		}
		msg := Message{Role: role}
		responseTurn := false
		// a function's result is the user's side of the turn whatever role
		// it came under: Antigravity CLI sends its tools' results as
		// "model" (#650), and kept there the request ends with the model's
		// turn, which Antigravity turns away
		turn := func(role string) {
			if msg.Role != role {
				if len(msg.Parts) > 0 {
					r.Messages = append(r.Messages, msg)
				}
				msg = Message{Role: role}
			}
		}
		for _, p := range c.Parts {
			if p.FunctionResponse != nil {
				responseTurn = true
				turn("user")
			} else if responseTurn && p.FunctionCall == nil {
				// Antigravity may append the background task's status text
				// after its functionResponse while retaining role=model. The
				// whole content is the user's tool-result turn; keeping the
				// trailing text as a model turn makes Vertex reject the next
				// request (#8872). A call is still the model's.
				turn("user")
			} else {
				turn(role)
			}
			switch {
			case p.FunctionCall != nil:
				fc := p.FunctionCall
				id := fc.ID
				if id == "" {
					id = nextSynthID()
				}
				names[fc.Name] = id
				if open[fc.Name] == nil {
					open[fc.Name] = &openCalls{}
				}
				open[fc.Name].call(id)
				// its thought signature goes back to Gemini as it came (#1445)
				msg.Parts = append(msg.Parts, Part{Kind: ToolCall, ID: id, Name: fc.Name, Args: parseArgs(string(fc.Args)), Signature: p.Signature})
			case p.FunctionResponse != nil:
				fr := p.FunctionResponse
				id := fr.ID
				if id == "" {
					id = names[fr.Name]
					if q := open[fr.Name]; q != nil && q.first() != "" {
						id = q.first()
					}
				}
				if q := open[fr.Name]; q != nil {
					q.answer(id)
				}
				text, isErr := functionResponseText(fr.Response)
				images, files := functionResponseParts(fr.Parts, &text)
				msg.Parts = append(msg.Parts, Part{Kind: ToolResult, CallID: id, Name: fr.Name, Text: text, Images: images, IsError: isErr})
				// a file no tool result can hold follows it in the same turn
				msg.Parts = append(msg.Parts, files...)
			case p.InlineData != nil:
				if strings.HasPrefix(p.InlineData.MimeType, "image/") {
					msg.Parts = append(msg.Parts, Part{Kind: Image, MediaType: p.InlineData.MimeType, Data: p.InlineData.Data})
				} else {
					msg.Parts = append(msg.Parts, Part{Kind: File, MediaType: p.InlineData.MimeType, Data: p.InlineData.Data})
				}
			case p.FileData != nil:
				if strings.HasPrefix(p.FileData.MimeType, "image/") {
					msg.Parts = append(msg.Parts, Part{Kind: Image, MediaType: p.FileData.MimeType, URL: p.FileData.FileURI})
				} else {
					// Other protocols cannot carry Gemini file references as image URLs.
					msg.Parts = append(msg.Parts, Part{Kind: File, MediaType: p.FileData.MimeType, URL: p.FileData.FileURI})
				}
			case p.ExecutableCode != nil || p.CodeExecutionResult != nil:
				// code Google's codeExecution ran, an earlier turn's,
				// as the text a translated reply gave it (ranCode)
				if t := ranCode(p); t != "" {
					msg.Parts = append(msg.Parts, Part{Kind: Text, Text: t})
				}
			case p.Thought:
				msg.Parts = append(msg.Parts, Part{Kind: Thinking, Text: p.Text, Signature: p.Signature})
			case p.Text != "" || p.Signature != "":
				msg.Parts = append(msg.Parts, Part{Kind: Text, Text: p.Text, Signature: p.Signature})
			}
		}
		if len(msg.Parts) > 0 {
			r.Messages = append(r.Messages, msg)
		}
	}
	// ANY and VALIDATED can limit declarations to named functions. Keep
	// VALIDATED's auto choice, while ANY still requires a call.
	var allowed map[string]bool
	if g.ToolConfig != nil && g.ToolConfig.FunctionCallingConfig != nil {
		fc := g.ToolConfig.FunctionCallingConfig
		if (strings.EqualFold(fc.Mode, "ANY") || strings.EqualFold(fc.Mode, "VALIDATED")) && len(fc.AllowedFunctionNames) > 0 {
			r.Listed = true
			allowed = make(map[string]bool, len(fc.AllowedFunctionNames))
			for _, name := range fc.AllowedFunctionNames {
				allowed[name] = true
			}
		}
	}
	// Google's own tools, beside the functions: googleSearch is
	// WebSearch, the rest go on as sent (GoogleTools). The body was
	// spelled in camelCase on its way in (geminiCamel).
	var rawTools struct {
		Tools []map[string]json.RawMessage `json:"tools"`
	}
	if decodeJSON(body, &rawTools) == nil {
		for _, t := range rawTools.Tools {
			search, kept := googleTools(t, false)
			r.WebSearch = r.WebSearch || search
			r.holdGoogleSearch(t)
			r.GoogleTools = append(r.GoogleTools, kept...)
		}
	}
	for _, t := range g.Tools {
		for _, f := range t.FunctionDeclarations {
			if allowed != nil && !allowed[f.Name] {
				continue
			}
			schema := f.ParametersJSONSchema
			if len(schema) == 0 {
				schema = jsonSchema(f.Parameters)
			}
			r.Tools = append(r.Tools, Tool{Name: f.Name, Description: f.Description, Schema: schema})
		}
	}
	if g.ToolConfig != nil && g.ToolConfig.FunctionCallingConfig != nil {
		fc := g.ToolConfig.FunctionCallingConfig
		switch strings.ToUpper(fc.Mode) {
		case "NONE":
			r.ToolChoice = "none"
		case "ANY":
			// A name is only forcible when its declaration survived filtering.
			// Otherwise retain required so translated routes reject an empty
			// callable set instead of silently returning plain text.
			if len(fc.AllowedFunctionNames) == 1 && len(r.Tools) == 1 && r.Tools[0].Name == fc.AllowedFunctionNames[0] {
				r.ToolChoice = "name:" + fc.AllowedFunctionNames[0]
			} else {
				r.ToolChoice = "required"
			}
		default:
			r.ToolChoice = "auto"
		}
	}
	return r, nil
}

// googleSearchTools are the names of Google's web search tool: today's
// googleSearch, and Gemini 1.5's googleSearchRetrieval, which Gemini 2 and
// later answer with googleSearch's 400 "use google_search instead".
var googleSearchTools = map[string]bool{"googleSearch": true, "googleSearchRetrieval": true}

// googleToolNames are Google's own tools beside googleSearch that a Gemini
// upstream runs itself, as the Gemini API spells them.
var googleToolNames = map[string]bool{"urlContext": true, "codeExecution": true, "googleMaps": true,
	"fileSearch": true, "enterpriseWebSearch": true, "computerUse": true, "retrieval": true}

// googleTools reads one tool object of a request: whether it offers
// googleSearch, and the other Google tools in it, each as a tool object of
// its own. A Gemini request's (known false) holds only Google's tools beside
// its functionDeclarations, so every other key is one, known or not; in a
// Chat request's tools only the names Google gives them count, spelled
// either way.
func googleTools(t map[string]json.RawMessage, known bool) (search bool, kept []json.RawMessage) {
	// in the order of their names: a map's own order changes from one
	// read to the next, and the request's bytes would with it
	for _, name := range slices.Sorted(maps.Keys(t)) {
		k, v := snakeToCamel(name), t[name]
		switch {
		case k == "functionDeclarations":
		case googleSearchTools[k]:
			search = true
		case known && !googleToolNames[k]:
		default:
			if len(v) == 0 || string(v) == "null" {
				v = json.RawMessage("{}")
			}
			b, err := json.Marshal(map[string]json.RawMessage{k: v})
			if err == nil {
				kept = append(kept, b)
			}
		}
	}
	return search, kept
}

// geminiText joins the text parts of a Content, which may also arrive as a
// bare string.
func geminiText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var c gContent
	if json.Unmarshal(raw, &c) != nil {
		var parts []gPart
		if json.Unmarshal(raw, &parts) != nil {
			return ""
		}
		c.Parts = parts
	}
	var b strings.Builder
	for _, p := range c.Parts {
		if !p.Thought && p.Text != "" {
			if b.Len() > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

// functionResponseParts reads a functionResponse's own parts (Gemini 3's
// multimodal function responses): its images go with the result, as the
// other APIs' tool results carry them, and any other file (a PDF, audio)
// is given back as a part of the turn, since a tool result holds only
// text and images. Left unread, the model never saw what the tool read and
// made it up (#1038).
func functionResponseParts(parts []gPart, text *string) (images, files []Part) {
	var said growing
	blank := strings.TrimSpace(*text) == ""
	for _, p := range parts {
		var part Part
		switch {
		case p.InlineData != nil:
			part = Part{MediaType: p.InlineData.MimeType, Data: p.InlineData.Data}
		case p.FileData != nil:
			part = Part{MediaType: p.FileData.MimeType, URL: p.FileData.FileURI}
		case p.Text != "" && !p.Thought:
			between := ""
			if !blank {
				between = "\n\n"
			}
			*text = said.add(*text, between, p.Text)
			blank = blank && strings.TrimSpace(p.Text) == ""
			continue
		default:
			continue
		}
		if strings.HasPrefix(part.MediaType, "image/") {
			part.Kind = Image
			images = append(images, part)
		} else {
			part.Kind = File
			files = append(files, part)
		}
	}
	return images, files
}

// functionResponseText is what a tool said, as the other APIs carry it:
// Gemini CLI wraps output in {output} or {error}; anything else is the
// response object as JSON.
func functionResponseText(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) == nil {
		if e, ok := m["error"]; ok && len(m) == 1 {
			var s string
			if json.Unmarshal(e, &s) == nil {
				return s, true
			}
			return string(e), true
		}
		if o, ok := m["output"]; ok && len(m) == 1 {
			var s string
			if json.Unmarshal(o, &s) == nil {
				return s, false
			}
			return string(o), false
		}
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, false
	}
	return string(raw), false
}

func firstJSON(xs ...json.RawMessage) string {
	for _, x := range xs {
		if len(x) > 0 {
			return string(jsonSchema(x))
		}
	}
	return ""
}

// jsonSchema turns Gemini's OpenAPI-flavoured schema into JSON Schema:
// type names come lowercased, nullable is a "null" type beside the one
// there is (a null branch of an anyOf where there is none), and its own
// extras drop out. A schema's keywords are read only where a schema has
// them: under properties (and JSON Schema's other maps of schemas by
// name) the keys are names, so a property named type, example or
// nullable is a property like any other.
func jsonSchema(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return raw
	}
	var walk func(any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			out := make(map[string]any, len(x))
			for k, val := range x {
				switch k {
				case "type":
					switch t := val.(type) {
					case string:
						out[k] = strings.ToLower(t)
					case []any:
						ts := make([]any, len(t))
						for i, e := range t {
							if s, ok := e.(string); ok {
								ts[i] = strings.ToLower(s)
							} else {
								ts[i] = e
							}
						}
						out[k] = ts
					default:
						out[k] = val
					}
				case "nullable", "propertyOrdering", "example":
				case "default", "const", "enum", "examples":
					// These hold JSON data, whose keys are never keywords
					out[k] = val
				case "properties", "patternProperties", "$defs", "definitions":
					named, ok := val.(map[string]any)
					if !ok {
						out[k] = val
						break
					}
					schemas := make(map[string]any, len(named))
					for name, s := range named {
						schemas[name] = walk(s)
					}
					out[k] = schemas
				default:
					out[k] = walk(val)
				}
			}
			if x["nullable"] == true {
				if t, ok := out["type"].(string); ok && t != "null" {
					out["type"] = []any{t, "null"}
				} else if alts, ok := out["anyOf"].([]any); ok && out["type"] == nil {
					out["anyOf"] = append(alts, map[string]any{"type": "null"})
				}
			}
			return out
		case []any:
			out := make([]any, len(x))
			for i, e := range x {
				out[i] = walk(e)
			}
			return out
		}
		return v
	}
	b, err := json.Marshal(walk(v))
	if err != nil {
		return raw
	}
	return b
}

func stopToGemini(s string) string {
	switch s {
	case "length":
		return "MAX_TOKENS"
	case "filter":
		return "SAFETY"
	}
	return "STOP"
}

// gemini is a Usage as usageMetadata: the prompt count includes cached
// tokens (see prompt), and thoughts are counted apart from the answer.
func (u Usage) gemini() map[string]any {
	out := map[string]any{"promptTokenCount": u.prompt(), "candidatesTokenCount": max(u.Output-u.Reasoning, 0),
		"totalTokenCount": u.prompt() + u.Output}
	if u.CacheRead > 0 {
		out["cachedContentTokenCount"] = u.CacheRead
	}
	if u.Reasoning > 0 {
		out["thoughtsTokenCount"] = u.Reasoning
	}
	switch strings.ToLower(u.Tier) {
	case "standard", "flex", "priority":
		out["serviceTier"] = u.Tier
	}
	return out
}

// geminiParts renders reply parts. Function calls go out whole, so a
// streaming encoder holds one back until its arguments have all arrived.
func geminiParts(parts []Part) []map[string]any {
	out := []map[string]any{}
	for _, p := range parts {
		switch p.Kind {
		case Text:
			if p.Text != "" || p.Signature != "" {
				part := map[string]any{"text": p.Text}
				if p.Signature != "" {
					part["thoughtSignature"] = p.Signature
				}
				out = append(out, part)
			}
		case Thinking:
			if p.Text != "" {
				out = append(out, map[string]any{"text": p.Text, "thought": true})
			}
		case Image:
			if p.Data != "" {
				out = append(out, map[string]any{"inlineData": map[string]any{"mimeType": p.MediaType, "data": p.Data}})
			}
		case ToolCall:
			// a signature that rode in the id goes where Gemini has it
			id, sig := unsignedID(p.ID)
			if id == "" {
				id = "call_" + newID()
			}
			part := map[string]any{"functionCall": map[string]any{"id": id, "name": p.Name, "args": argsOf(p)}}
			if sig != "" {
				part["thoughtSignature"] = sig
			}
			out = append(out, part)
		}
	}
	return out
}

// geminiEncoder writes events as a Gemini streamGenerateContent stream.
type geminiEncoder struct {
	w       *sseWriter
	model   string
	id      string
	started bool
	// opened: when the encoder was made. A Gemini stream opens with no
	// event of its own, so its 200 waits for the first part, or for a
	// keepalive geminiHeadersAfter on: an error before either is
	// answered as its status (see KError)
	opened time.Time
	tool   *Part // function call whose arguments are still arriving
	args   strings.Builder
	col    collector
}

func (e *geminiEncoder) chunk(parts []map[string]any, finish string, usage map[string]any) {
	if len(parts) == 0 && finish == "" && usage == nil {
		return
	}
	if parts == nil {
		parts = []map[string]any{}
	}
	cand := map[string]any{"content": map[string]any{"role": "model", "parts": parts}, "index": 0}
	if finish != "" {
		cand["finishReason"] = finish
	}
	msg := map[string]any{"candidates": []map[string]any{cand}, "modelVersion": e.w.modelName(e.model), "responseId": e.id}
	if usage != nil {
		msg["usageMetadata"] = usage
	}
	e.w.event("", msg)
}

// keepalive sends nothing: Google's SDK takes a stream's "data: " lines
// one after another from the front and gets stuck on anything else, a
// comment too, and there is no event without content to send instead.
// keepalive sends the stream's headers, Gemini's stream having no
// comment of its own to keep a client alive with: once the reply has been
// waited for geminiHeadersAfter, the client is told it has begun, rather
// than wait on its headers until the first part.
func (e *geminiEncoder) keepalive() {
	if !e.w.begun && time.Since(e.opened) >= geminiHeadersAfter {
		e.w.begin()
	}
}

// geminiHeadersAfter is how long a Gemini stream's 200 waits for its
// first part before a keepalive sends it: an upstream's error in that
// time (a plugin's 429 for a spent quota, after the role chunk its
// stream opened with) is answered as its HTTP status, with its
// Retry-After, which a caller tells apart from an error said inside the
// stream (agy2api's upstream_rate_limited, not upstream_stream_error).
// Chat streams answered by agy-tui say ": working" every 15s, and
// keepThroughSilence keeps a quiet one every keepaliveEvery.
var geminiHeadersAfter = 10 * time.Second

func (e *geminiEncoder) start(ev Event) {
	if e.started {
		return
	}
	e.started = true
	e.id = ev.MsgID
	if e.id == "" {
		e.id = newID()
	}
	if ev.Model != "" {
		e.model = ev.Model
	}
	// no 200 yet: the stream's first part, or a keepalive, sends it
}

// flushTool sends the function call that was being assembled.
func (e *geminiEncoder) flushTool() {
	if e.tool == nil {
		return
	}
	e.tool.Args = parseArgs(e.args.String())
	e.chunk(geminiParts([]Part{*e.tool}), "", nil)
	e.tool = nil
	e.args.Reset()
}

func (e *geminiEncoder) event(ev Event) {
	if ev.Kind != KStart && !e.started {
		e.start(Event{})
	}
	switch ev.Kind {
	case KStart:
		e.start(ev)
	case KText:
		e.flushTool()
		e.chunk(geminiParts([]Part{{Kind: Text, Text: ev.Text}}), "", nil)
	case KThink:
		e.flushTool()
		e.chunk(geminiParts([]Part{{Kind: Thinking, Text: ev.Text}}), "", nil)
	case KTextSig:
		// Gemini's signature on its text, as Gemini streams it (#1445)
		e.flushTool()
		e.chunk([]map[string]any{{"text": "", "thoughtSignature": ev.Text}}, "", nil)
	case KImage:
		e.flushTool()
		e.chunk(geminiParts([]Part{{Kind: Image, MediaType: ev.Name, Data: ev.Text}}), "", nil)
	case KToolStart:
		e.flushTool()
		e.tool = &Part{Kind: ToolCall, ID: ev.ID, Name: ev.Name}
	case KToolArgs:
		if e.tool != nil {
			e.args.WriteString(ev.Text)
		}
	case KSearch:
		// what a search found, where Gemini's googleSearch tells it
		e.flushTool()
		if g := grounding([]Part{{Kind: Search, Text: ev.Text, Hits: ev.Hits}}); g != nil {
			e.w.event("", map[string]any{"candidates": []map[string]any{{"content": map[string]any{"role": "model", "parts": []map[string]any{}},
				"index": 0, "groundingMetadata": g}}, "modelVersion": e.w.modelName(e.model), "responseId": e.id})
		}
	case KError:
		code := cmp.Or(ev.Status, 502)
		failed := map[string]any{"code": code, "message": ev.Text, "status": geminiStatus(code)}
		var details []any
		if ev.VendorCode != "" {
			// the vendor's own code, as Google says its own reason
			// (google.rpc.ErrorInfo): insufficient_quota is an account out
			// of credit, where 429 alone said a rate limit (#9421)
			details = append(details, map[string]any{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": ev.VendorCode})
		}
		wait := ev.Wait
		if wait <= 0 && !ev.Resets.IsZero() {
			wait = time.Until(ev.Resets)
		}
		if !e.w.begun && code >= 400 && code < 600 {
			// nothing of the reply sent: the error is the answer's own
			// status, as Google answers one before its stream, with the
			// wait as Retry-After (a far one said as RetryInfo, the
			// turn ending, by retryCapped)
			if len(details) > 0 {
				failed["details"] = details
			}
			retryAfterOn(e.w.w, wait)
			e.w.answered = code
			if b, err := json.Marshal(failed); err == nil {
				e.w.answeredSaid = string(b)
			}
			writeJSON(e.w.w, code, map[string]any{"error": failed})
			break
		}
		if wait > 0 {
			// the wait, where Google says it (google.rpc.RetryInfo): a
			// stream's error has no Retry-After, and a caller in front of
			// magpie rests the account by it, as Gemini CLI waits by it
			details = append(details, map[string]any{"@type": geminiRetryInfo, "retryDelay": strconv.FormatInt(int64(math.Ceil(wait.Seconds())), 10) + "s"})
		}
		if len(details) > 0 {
			failed["details"] = details
		}
		e.w.event("", map[string]any{"error": failed})
	}
	e.col.add(ev)
}

func (e *geminiEncoder) finish() {
	if !e.started {
		e.start(Event{})
	}
	e.flushTool()
	res := e.col.finish()
	e.chunk(nil, stopToGemini(res.Stop), res.Usage.gemini())
}

// renderGemini is the non-streaming reply.
func renderGemini(res Result, model string) []byte {
	if res.Model != "" {
		model = res.Model
	}
	id := res.ID
	if id == "" {
		id = newID()
	}
	cand := map[string]any{"content": map[string]any{"role": "model", "parts": geminiParts(res.Parts)},
		"finishReason": stopToGemini(res.Stop), "index": 0}
	if g := grounding(res.Parts); g != nil {
		cand["groundingMetadata"] = g
	}
	b, _ := json.Marshal(map[string]any{
		"candidates":    []map[string]any{cand},
		"usageMetadata": res.Usage.gemini(), "modelVersion": model, "responseId": id,
	})
	return b
}

// grounding is the searches among parts as a Gemini candidate's
// groundingMetadata: the queries, and the pages found as its web chunks,
// which a Gemini client lists as the answer's sources. A translated
// reply's searches — Code Assist's googleSearch, magpie's own — reached a
// Gemini client as nothing at all. nil with no search.
func grounding(parts []Part) map[string]any {
	var queries []string
	chunks := []map[string]any{}
	seen, asked := map[string]bool{}, map[string]bool{}
	searched := false
	for _, p := range parts {
		if p.Kind != Search {
			continue
		}
		searched = true
		for _, q := range strings.Split(p.Text, "; ") {
			if q = strings.TrimSpace(q); q != "" && !asked[q] {
				asked[q] = true
				queries = append(queries, q)
			}
		}
		for _, h := range p.Hits {
			if h.URL == "" || seen[h.URL] {
				continue
			}
			seen[h.URL] = true
			chunks = append(chunks, map[string]any{"web": map[string]any{"uri": h.URL, "title": cmp.Or(h.Title, h.URL)}})
		}
	}
	if !searched {
		return nil
	}
	g := map[string]any{"groundingChunks": chunks}
	if len(queries) > 0 {
		g["webSearchQueries"] = queries
	}
	return g
}

// geminiModel is a model of GET /v1beta/models, in Google's shape.
func geminiModel(id, name, description string) map[string]any {
	return map[string]any{"name": "models/" + id, "displayName": name, "description": description,
		"supportedGenerationMethods": []string{"generateContent", "streamGenerateContent", "countTokens"}}
}
