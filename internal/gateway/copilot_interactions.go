package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/jsonread"
	"github.com/yetone/magpie/internal/provider"
)

// Copilot's own Interactions API. Copilot lists the Gemini models it
// serves on Google's Interactions API with "/interactions" in their
// supported_endpoints, and the Copilot CLI asks them there (1.0.129's
// runtime: interactions_transport.rs, gemini_interactions.rs, behind its
// GEMINI_INTERACTIONS_API experiment), with the headers it sends
// /chat/completions. A request that came in on magpie's Interactions route
// (interactions.go) for such a model goes there too, rather than translated
// to Chat (wv4kvKSQAWfm4Nq on X). Any other API's request stays on Chat, as
// it does in the CLI with the experiment off and in VS Code's Copilot Chat,
// which has no such endpoint.
//
// The request reaches attempt as the Gemini body the Interactions route
// made of it, so the masking, hooks and middleware a Gemini request goes
// through still run; it goes to Copilot as an Interactions body again
// (geminiIxBody), and the reply comes back as a Gemini stream or reply
// (ixGeminiReply), which the route's ixWriter writes as Interactions.
// What the body has that an Interactions body can't say, a user's own
// fields or API for the model, or a refusal that isn't a limit, leaves the
// request on Chat as before.

// ixProto is Copilot's Interactions API, as a try's To and in the routing
// marks (fits): magpie's own word for it, not a protocol it is asked in.
const ixProto provider.Protocol = "interactions"

type ixAskedKey struct{}

// withIxAsked marks a request as asked on magpie's Interactions route.
func withIxAsked(ctx context.Context) context.Context {
	return context.WithValue(ctx, ixAskedKey{}, true)
}

// ixAsked says the request came in on magpie's Interactions route.
func ixAsked(ctx context.Context) bool {
	v, _ := ctx.Value(ixAskedKey{}).(bool)
	return v
}

// copilotIxServes says model at p is asked on Copilot's /interactions: a
// Copilot account's model whose list names it, not refused there, with no
// API or fields of the user's own for it.
func (s *Server) copilotIxServes(ctx context.Context, p provider.Provider, model, upstream string) bool {
	if p.Account == nil || p.Account.Agent != "copilot" || p.IsPlugin() || len(p.ExtraBody) > 0 {
		return false
	}
	if _, set := p.ModelAPI(model); set {
		return false
	}
	if !s.fits(p.ID, model, ixProto) || !s.fits(p.ID, apiRefused, ixProto) {
		return false
	}
	return p.Account.CopilotInteractions(ctx, upstream)
}

// copilotInteractions asks Copilot's /interactions for a request that came
// in on the Interactions route, when copilotIxServes. done is false when
// nothing was written and the request goes on as before (to Chat).
func (s *Server) copilotInteractions(w http.ResponseWriter, r *http.Request, p provider.Provider, model string, body []byte, call *Call) (status int, msg string, done bool) {
	upstream := provider.UpstreamNameIn(wiresOf(r.Context()), p.ID, model)
	if !s.copilotIxServes(r.Context(), p, model, upstream) {
		return 0, "", false
	}
	// the image size the user set, as every other route to the account
	body = imagesShrunk(r.Context(), p, provider.Gemini, body)
	ix, err := geminiIxBody(body, upstream)
	if err != nil {
		// what an Interactions body can't say goes on Chat
		return 0, "", false
	}
	ctx := provider.WithSentName(r.Context(), p.ID, upstream)
	noteWireLevel(ctx, p, provider.Gemini, body)
	res, err := s.sendCopilotIx(ctx, p, ix)
	if err != nil {
		if ctx.Err() == nil {
			err = provider.WithRemoteReachHint(p, err)
		}
		call.To = ixProto
		msg := nameOnce(p, err.Error())
		return writeError(w, provider.Gemini, http.StatusBadGateway, msg), msg, true
	}
	defer res.Body.Close()
	u := &call.Usage
	u.RequestID = requestID(res.Header)
	if res.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		if !ixLimit(res.StatusCode) {
			// a refusal of the endpoint, or of something in this body:
			// asked on Chat, as before. Not served there is for good;
			// any other refusal is asked again after a while.
			switch {
			case res.StatusCode == http.StatusUnauthorized:
			case ixGone(res.StatusCode, b):
				s.markUnfit(p.ID, model, ixProto)
			default:
				s.markNoChannel(p.ID, model, ixProto)
			}
			u.RequestID = ""
			return 0, "", false
		}
		call.To = ixProto
		msg := explained(p, model, res, b)
		keepRetry(w.Header(), res.Header, b)
		u.ErrType = provider.ErrorType(b)
		return writeVendorErrorFrom(w, provider.Gemini, provider.Gemini, p, res, msg, b), msg, true
	}
	call.To = ixProto
	status, msg = ixGeminiReply(w, r, p, model, streamOf(body), res, u)
	return status, msg, true
}

// ixLimit is a refusal that says the account waits or the vendor failed,
// which Chat would say too: told as any try's, for the routing to rest or
// pass the account over.
func ixLimit(status int) bool {
	return status == http.StatusTooManyRequests || status >= 500 && status != http.StatusNotImplemented
}

// ixGone is a refusal that says the endpoint isn't served at all, for the
// model or the account.
func ixGone(status int, b []byte) bool {
	switch status {
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return true
	}
	return wrongEndpoint(status, b)
}

// sendCopilotIx posts the Interactions body to the account's /interactions,
// signed as its /chat/completions is: the Copilot CLI sends both the same
// headers.
func (s *Server) sendCopilotIx(ctx context.Context, p provider.Provider, body []byte) (*http.Response, error) {
	ctx = s.metered(p.Via(ctx), p, "")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Base(provider.Chat)+pathOf(ixProto), nil)
	if err != nil {
		return nil, err
	}
	provider.SetBody(req, body)
	defer provider.LetGo(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("User-Agent", userAgentFor(p, ""))
	if err := p.Sign(ctx, req, provider.Chat, body); err != nil {
		return nil, err
	}
	if why, ok := provider.RevokedSignIn(p.Account, req); ok {
		return revokedReply(req, why), nil
	}
	sentUp(ctx, len(body), len(body))
	res, err := p.Do(s.client, req)
	return gotDown(ctx, res), err
}

// ---- Gemini request → Interactions request -------------------------------

// gxPart is one part of a Gemini content, as the Interactions route makes
// them.
type gxPart struct {
	Text             *string         `json:"text"`
	Thought          bool            `json:"thought"`
	ThoughtSignature string          `json:"thoughtSignature"`
	InlineData       *gxBlob         `json:"inlineData"`
	FileData         *gxBlob         `json:"fileData"`
	FunctionCall     *gxCall         `json:"functionCall"`
	FunctionResponse *gxResult       `json:"functionResponse"`
	Other            json.RawMessage `json:"-"`
}

type gxBlob struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
	FileURI  string `json:"fileUri"`
}

type gxCall struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type gxResult struct {
	ID       string                     `json:"id"`
	Name     string                     `json:"name"`
	Response map[string]json.RawMessage `json:"response"`
	Parts    []gxPart                   `json:"parts"`
}

// gxPartKeys are the keys of a part geminiIxBody says.
var gxPartKeys = map[string]bool{"text": true, "thought": true, "thoughtSignature": true, "inlineData": true,
	"fileData": true, "functionCall": true, "functionResponse": true}

// geminiIxBody is a generateContent body as the Interactions body the
// Copilot CLI sends: the model, the system instruction as a string, the
// conversation as steps, function tools, the generation config, always
// streamed and never stored. It is ixGeminiBody's inverse; what it can't
// say (a thinking budget, a tool or a part of another kind, a field the
// Interactions route doesn't make) is an error.
func geminiIxBody(body []byte, model string) ([]byte, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		return nil, err
	}
	out := map[string]any{"model": model}
	for k, raw := range top {
		var err error
		switch k {
		case "model", "stream":
			// the gateway's own, the model and stream asked
		case "contents":
			out["input"], err = gxSteps(raw)
		case "systemInstruction":
			var v struct {
				Parts []map[string]json.RawMessage `json:"parts"`
			}
			if err = json.Unmarshal(raw, &v); err != nil {
				break
			}
			var texts []string
			for _, part := range v.Parts {
				for pk, pv := range part {
					if pk != "text" {
						return nil, fmt.Errorf("systemInstruction: a %s part", pk)
					}
					var t string
					if err := json.Unmarshal(pv, &t); err != nil {
						return nil, err
					}
					if t != "" {
						texts = append(texts, t)
					}
				}
			}
			if len(texts) > 0 {
				out["system_instruction"] = strings.Join(texts, "\n\n")
			}
		case "tools":
			out["tools"], err = gxTools(raw)
		case "generationConfig":
			err = gxGenConfig(raw, out)
		case "toolConfig":
			var v map[string]json.RawMessage
			if err = json.Unmarshal(raw, &v); err != nil {
				break
			}
			for tk, tv := range v {
				if tk != "functionCallingConfig" {
					return nil, fmt.Errorf("toolConfig.%s", tk)
				}
				var fc struct {
					Mode    string   `json:"mode"`
					Allowed []string `json:"allowedFunctionNames"`
				}
				if err := json.Unmarshal(tv, &fc); err != nil {
					return nil, err
				}
				mode := strings.ToLower(fc.Mode)
				var choice any = mode
				if len(fc.Allowed) > 0 {
					choice = map[string]any{"allowed_tools": map[string]any{"mode": mode, "tools": fc.Allowed}}
				} else if mode == "" {
					continue
				}
				gcOf(out)["tool_choice"] = choice
			}
		case "safetySettings":
			var ss []struct {
				Category  string `json:"category"`
				Threshold string `json:"threshold"`
			}
			if err = json.Unmarshal(raw, &ss); err != nil {
				break
			}
			var list []map[string]any
			for _, x := range ss {
				list = append(list, map[string]any{
					"type":      strings.ToLower(strings.TrimPrefix(strings.ToUpper(x.Category), "HARM_CATEGORY_")),
					"threshold": strings.ToLower(x.Threshold)})
			}
			if len(list) > 0 {
				out["safety_settings"] = list
			}
		default:
			return nil, fmt.Errorf("%s isn't said in an Interactions body", k)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", k, err)
		}
	}
	if out["input"] == nil {
		return nil, errors.New("no contents")
	}
	out["stream"] = true
	return json.Marshal(out)
}

// gcOf is out's generation_config, made when it has none.
func gcOf(out map[string]any) map[string]any {
	gc, _ := out["generation_config"].(map[string]any)
	if gc == nil {
		gc = map[string]any{}
		out["generation_config"] = gc
	}
	return gc
}

// gxGenConfig puts a generationConfig's fields into out as an Interactions
// body has them: in generation_config, or the reply's format at the top.
func gxGenConfig(raw json.RawMessage, out map[string]any) error {
	var g map[string]json.RawMessage
	if err := json.Unmarshal(raw, &g); err != nil {
		return err
	}
	snake := map[string]string{"maxOutputTokens": "max_output_tokens", "temperature": "temperature", "topP": "top_p",
		"topK": "top_k", "seed": "seed", "stopSequences": "stop_sequences", "presencePenalty": "presence_penalty",
		"frequencyPenalty": "frequency_penalty"}
	var mime string
	var schema json.RawMessage
	for k, v := range g {
		if to, ok := snake[k]; ok {
			gcOf(out)[to] = v
			continue
		}
		switch k {
		case "thinkingConfig":
			var tc map[string]json.RawMessage
			if err := json.Unmarshal(v, &tc); err != nil {
				return err
			}
			for tk, tv := range tc {
				switch tk {
				case "thinkingLevel":
					var level string
					if err := json.Unmarshal(tv, &level); err != nil {
						return err
					}
					if level != "" {
						gcOf(out)["thinking_level"] = strings.ToLower(level)
					}
				case "includeThoughts":
					var on bool
					if err := json.Unmarshal(tv, &on); err != nil {
						return err
					}
					if on {
						gcOf(out)["thinking_summaries"] = "auto"
					}
				default:
					return fmt.Errorf("thinkingConfig.%s", tk)
				}
			}
		case "imageConfig":
			var ic struct {
				AspectRatio string `json:"aspectRatio"`
				ImageSize   string `json:"imageSize"`
			}
			if err := json.Unmarshal(v, &ic); err != nil {
				return err
			}
			m := map[string]any{}
			if ic.AspectRatio != "" {
				m["aspect_ratio"] = ic.AspectRatio
			}
			if ic.ImageSize != "" {
				m["image_size"] = ic.ImageSize
			}
			if len(m) > 0 {
				gcOf(out)["image_config"] = m
			}
		case "responseMimeType":
			if err := json.Unmarshal(v, &mime); err != nil {
				return err
			}
		case "responseJsonSchema":
			schema = v
		case "responseModalities":
			var mods []string
			if err := json.Unmarshal(v, &mods); err != nil {
				return err
			}
			for i := range mods {
				mods[i] = strings.ToLower(mods[i])
			}
			if len(mods) > 0 {
				out["response_modalities"] = mods
			}
		default:
			return fmt.Errorf("generationConfig.%s", k)
		}
	}
	switch {
	case len(schema) > 0 && string(schema) != "null":
		f := map[string]any{"type": "text", "schema": schema}
		if mime != "" {
			f["mime_type"] = mime
		}
		out["response_format"] = []map[string]any{f}
	case mime != "":
		out["response_mime_type"] = mime
	}
	return nil
}

// gxTools is a generateContent body's tools as Interactions tools: its
// functions alone.
func gxTools(raw json.RawMessage) ([]map[string]any, error) {
	var tools []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &tools); err != nil {
		return nil, err
	}
	var out []map[string]any
	for _, t := range tools {
		for k, v := range t {
			if k != "functionDeclarations" {
				// Google's own tools (search, URL context, code) go on
				// Chat, where magpie serves the search
				return nil, fmt.Errorf("a %s tool", k)
			}
			var decls []map[string]json.RawMessage
			if err := json.Unmarshal(v, &decls); err != nil {
				return nil, err
			}
			for _, d := range decls {
				f := map[string]any{"type": "function"}
				for dk, dv := range d {
					switch dk {
					case "name", "description":
						var sv string
						if err := json.Unmarshal(dv, &sv); err != nil {
							return nil, err
						}
						if sv != "" {
							f[dk] = sv
						}
					case "parametersJsonSchema", "parameters":
						if string(dv) != "null" {
							f["parameters"] = dv
						}
					default:
						return nil, fmt.Errorf("functionDeclarations.%s", dk)
					}
				}
				if f["name"] == nil {
					return nil, errors.New("a function with no name")
				}
				out = append(out, f)
			}
		}
	}
	return out, nil
}

// gxSteps is a generateContent body's contents as Interactions steps: a
// user's turn as user_input, its function results as function_result; the
// model's text as model_output, its thoughts and signatures as thought,
// its calls as function_call.
func gxSteps(raw json.RawMessage) ([]map[string]any, error) {
	var contents []struct {
		Role  string            `json:"role"`
		Parts []json.RawMessage `json:"parts"`
	}
	if err := json.Unmarshal(raw, &contents); err != nil {
		return nil, err
	}
	var steps []map[string]any
	// open is the user_input or model_output step taking blocks, -1 for none
	open := -1
	var said growing
	block := func(typ string, b map[string]any) {
		if open < 0 || steps[open]["type"] != typ {
			steps = append(steps, map[string]any{"type": typ, "content": []map[string]any{}})
			open = len(steps) - 1
		}
		content := steps[open]["content"].([]map[string]any)
		if n := len(content); n > 0 && b["type"] == "text" && content[n-1]["type"] == "text" {
			content[n-1]["text"] = said.add(content[n-1]["text"].(string), "", b["text"].(string))
			return
		}
		steps[open]["content"] = append(content, b)
	}
	step := func(s map[string]any) {
		steps = append(steps, s)
		open = -1
	}
	for i, c := range contents {
		model := c.Role == "model"
		if !model && c.Role != "user" && c.Role != "" {
			return nil, fmt.Errorf("contents[%d]: role %q", i, c.Role)
		}
		for j, raw := range c.Parts {
			where := fmt.Sprintf("contents[%d].parts[%d]", i, j)
			var keys map[string]json.RawMessage
			if err := json.Unmarshal(raw, &keys); err != nil {
				return nil, fmt.Errorf("%s: %v", where, err)
			}
			for k := range keys {
				if !gxPartKeys[k] {
					return nil, fmt.Errorf("%s: a %s part", where, k)
				}
			}
			var p gxPart
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("%s: %v", where, err)
			}
			switch {
			case p.FunctionResponse != nil:
				s, err := gxResultStep(where, p.FunctionResponse)
				if err != nil {
					return nil, err
				}
				step(s)
			case p.FunctionCall != nil:
				if !model {
					return nil, fmt.Errorf("%s: a user's functionCall", where)
				}
				args := p.FunctionCall.Args
				if len(args) == 0 || string(args) == "null" {
					args = json.RawMessage("{}")
				}
				s := map[string]any{"type": "function_call", "name": p.FunctionCall.Name, "arguments": args}
				if p.FunctionCall.ID != "" {
					s["id"] = p.FunctionCall.ID
				}
				if p.ThoughtSignature != "" {
					s["signature"] = p.ThoughtSignature
				}
				step(s)
			case p.InlineData != nil || p.FileData != nil:
				b, err := gxMedia(where, p)
				if err != nil {
					return nil, err
				}
				if model {
					block("model_output", b)
				} else {
					block("user_input", b)
				}
				if p.ThoughtSignature != "" {
					step(map[string]any{"type": "thought", "signature": p.ThoughtSignature})
				}
			case p.Thought:
				if !model {
					return nil, fmt.Errorf("%s: a user's thought", where)
				}
				s := map[string]any{"type": "thought"}
				if p.Text != nil && *p.Text != "" {
					s["summary"] = []map[string]any{{"type": "text", "text": *p.Text}}
				}
				if p.ThoughtSignature != "" {
					s["signature"] = p.ThoughtSignature
				}
				if len(s) > 1 {
					step(s)
				}
			default:
				text := ""
				if p.Text != nil {
					text = *p.Text
				}
				if text != "" {
					if model {
						block("model_output", map[string]any{"type": "text", "text": text})
					} else {
						block("user_input", map[string]any{"type": "text", "text": text})
					}
				}
				if p.ThoughtSignature != "" {
					if !model {
						return nil, fmt.Errorf("%s: a user's thoughtSignature", where)
					}
					step(map[string]any{"type": "thought", "signature": p.ThoughtSignature})
				}
			}
		}
	}
	if len(steps) == 0 {
		return nil, errors.New("nothing to send")
	}
	return steps, nil
}

// gxMedia is an inlineData or fileData part as an Interactions block, its
// type by its MIME type.
func gxMedia(where string, p gxPart) (map[string]any, error) {
	d := p.InlineData
	if d == nil {
		d = p.FileData
	}
	typ := "document"
	for _, t := range []string{"image", "audio", "video"} {
		if strings.HasPrefix(d.MimeType, t+"/") {
			typ = t
		}
	}
	b := map[string]any{"type": typ}
	if d.MimeType != "" {
		b["mime_type"] = d.MimeType
	}
	switch {
	case p.InlineData != nil && d.Data != "":
		b["data"] = d.Data
	case p.FileData != nil && d.FileURI != "":
		b["uri"] = d.FileURI
	default:
		return nil, fmt.Errorf("%s: media with no data", where)
	}
	return b, nil
}

// gxResultStep is a functionResponse as a function_result step: its
// output, or its error, as the result.
func gxResultStep(where string, fr *gxResult) (map[string]any, error) {
	s := map[string]any{"type": "function_result", "name": fr.Name}
	if fr.ID != "" {
		s["call_id"] = fr.ID
	}
	var result any = fr.Response
	if fr.Response == nil {
		result = ""
	}
	if len(fr.Response) == 1 {
		if v, ok := fr.Response["output"]; ok {
			result = v
		} else if v, ok := fr.Response["error"]; ok {
			result = v
			s["is_error"] = true
		}
	}
	if len(fr.Parts) > 0 {
		// the output's text, its pictures beside it
		var text string
		if raw, ok := result.(json.RawMessage); !ok || json.Unmarshal(raw, &text) != nil {
			return nil, fmt.Errorf("%s: parts beside a result that isn't text", where)
		}
		var content []map[string]any
		if text != "" {
			content = append(content, map[string]any{"type": "text", "text": text})
		}
		for _, p := range fr.Parts {
			if p.InlineData == nil && p.FileData == nil {
				return nil, fmt.Errorf("%s: a result's part that isn't media", where)
			}
			b, err := gxMedia(where, p)
			if err != nil {
				return nil, err
			}
			content = append(content, b)
		}
		result = content
	}
	s["result"] = result
	return s, nil
}

// ---- Interactions reply → Gemini reply -----------------------------------

// ixGeminiReply writes Copilot's Interactions reply to w as the Gemini
// route answers: a streamGenerateContent stream when the client streams,
// one GenerateContentResponse when it doesn't. The usage is read from what
// is written, as a relayed Gemini reply's. A stream that ends with no
// interaction.completed, or says an error, is cut, and said so after what
// came.
func ixGeminiReply(w http.ResponseWriter, r *http.Request, p provider.Provider, model string, stream bool, res *http.Response, u *Usage) (int, string) {
	sniff := newSniffer(provider.Gemini, "text/event-stream")
	defer func() { u.add(sniff.usage()) }()
	f, _ := w.(http.Flusher)
	started := false
	var whole []map[string]any // a reply not streamed: every part
	var last map[string]any    // its finishReason and usage
	emit := func(c map[string]any) bool {
		b, _ := json.Marshal(c)
		sniff.write([]byte("data: "))
		sniff.write(b)
		sniff.write([]byte("\n\n"))
		if !stream {
			cand := c["candidates"].([]map[string]any)[0]
			whole = append(whole, cand["content"].(map[string]any)["parts"].([]map[string]any)...)
			if cand["finishReason"] != nil || c["usageMetadata"] != nil {
				last = c
			}
			return true
		}
		if !started {
			started = true
			h := w.Header()
			h.Set("Content-Type", "text/event-stream")
			h.Set("Cache-Control", "no-cache")
			h.Set("X-Accel-Buffering", "no")
			w.WriteHeader(http.StatusOK)
		}
		if _, err := w.Write(append(append([]byte("data: "), b...), "\n\n"...)); err != nil {
			return false
		}
		if f != nil {
			f.Flush()
		}
		return true
	}
	rd := ixReader{model: model, emit: emit, steps: map[int64]*ixStep{}}
	var failed string
	if ct := res.Header.Get("Content-Type"); strings.HasPrefix(ct, "application/json") {
		b, err := io.ReadAll(heldWhole(res.Body))
		if err != nil {
			failed = cutMidReply(p.Name, err)
		} else {
			failed = rd.whole(gjson.ParseBytes(b))
		}
	} else {
		var body io.Reader = res.Body
		if !stream {
			body = heldWhole(body)
		}
		var err error
		failed, err = rd.read(body)
		if err != nil {
			failed = cutMidReply(p.Name, err)
		} else if failed == "" && !rd.completed && r.Context().Err() == nil {
			failed = cutMidReply(p.Name, io.ErrUnexpectedEOF)
		}
	}
	if r.Context().Err() != nil {
		return res.StatusCode, ""
	}
	if failed != "" {
		if !started && !rd.said {
			// nothing reached the client: a failed try, the next member
			// may answer
			return writeError(w, provider.Gemini, http.StatusBadGateway, nameOnce(p, failed)), failed
		}
		if stream {
			w.Write(append([]byte("\n\n"), streamFailureAt(provider.Gemini, failed, respTail{model: model})...))
			if f != nil {
				f.Flush()
			}
			return res.StatusCode, failed
		}
		return writeError(w, provider.Gemini, http.StatusBadGateway, nameOnce(p, failed)), failed
	}
	if !stream {
		resp := map[string]any{"candidates": []map[string]any{{"content": map[string]any{"role": "model", "parts": mergedParts(whole)}, "index": 0}},
			"modelVersion": model}
		if last != nil {
			if fr := last["candidates"].([]map[string]any)[0]["finishReason"]; fr != nil {
				resp["candidates"].([]map[string]any)[0]["finishReason"] = fr
			}
			if um := last["usageMetadata"]; um != nil {
				resp["usageMetadata"] = um
			}
		}
		writeJSON(w, http.StatusOK, resp)
		return http.StatusOK, ""
	}
	return res.StatusCode, ""
}

// mergedParts joins each run of plain text parts, and of thoughts, as one
// part, as a reply not streamed has them.
func mergedParts(parts []map[string]any) []map[string]any {
	out := []map[string]any{}
	var said growing
	for _, p := range parts {
		if n := len(out); n > 0 && len(p) <= 2 && len(out[n-1]) <= 2 {
			t, ok := p["text"].(string)
			pt, pok := out[n-1]["text"].(string)
			if ok && pok && t != "" && pt != "" && p["thought"] == out[n-1]["thought"] {
				out[n-1]["text"] = said.add(pt, "", t)
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

// ixStep is a step of the reply, while it streams.
type ixStep struct {
	typ  string
	id   string
	name string
	sig  string
	args strings.Builder
	last string // the last arguments_delta, for a stream that sends them whole
	init string // the arguments its step.start named
	size int64  // what it keeps
}

// ixReader reads an Interactions reply as Gemini chunks.
type ixReader struct {
	model     string
	emit      func(map[string]any) bool
	steps     map[int64]*ixStep
	completed bool  // interaction.completed came
	said      bool  // a chunk with parts was emitted
	took      int64 // how much of the stream was read
	kept      int64 // how much the steps not ended yet keep
}

// part emits one part of the model's turn.
func (x *ixReader) part(p map[string]any) bool {
	x.said = true
	return x.emit(map[string]any{"candidates": []map[string]any{{"content": map[string]any{"role": "model", "parts": []map[string]any{p}}, "index": 0}},
		"modelVersion": x.model})
}

// read reads the stream, and says why it failed, "" when it didn't: what it
// said of itself, or err, the read's, or one longer than magpie holds.
func (x *ixReader) read(body io.Reader) (msg string, err error) {
	var data []string
	held := 0 // of data
	br := newLineReader(body)
	for {
		line, err := br.next()
		if x.took += int64(len(line)) + 1; x.took > streamMost && err == nil {
			return "", errStreamTooLong()
		}
		if line == "" && len(data) > 0 {
			ev := strings.Join(data, "\n")
			data, held = nil, 0
			if ev != "[DONE]" {
				if msg, stop := x.event(gjson.Parse(ev)); msg != "" || stop {
					return msg, nil
				}
				if x.kept > wordsMost {
					return "", errWordsTooLong()
				}
			}
		} else if d, ok := strings.CutPrefix(line, "data:"); ok {
			if held += len(d) + blockKept; held > eventMost {
				return "", errEventTooLong
			}
			data = append(data, strings.TrimPrefix(d, " "))
		}
		if err != nil {
			if len(data) > 0 && !pastHolding(err) {
				if msg, _ := x.event(gjson.Parse(strings.Join(data, "\n"))); msg != "" {
					return msg, nil
				}
			}
			if err != io.EOF {
				return "", err
			}
			return "", nil
		}
	}
}

// event takes one event of the stream: a message when it failed, stop
// when the client went away.
func (x *ixReader) event(ev gjson.Result) (string, bool) {
	if !ev.IsObject() {
		return "", false
	}
	idx := ev.Get("index").Int()
	switch ev.Get("event_type").String() {
	case "step.start":
		st := ev.Get("step")
		s := &ixStep{typ: st.Get("type").String(), id: st.Get("id").String(), name: st.Get("name").String(), sig: st.Get("signature").String()}
		if a := st.Get("arguments"); a.Exists() {
			s.init = a.Raw
			if a.Type == gjson.String {
				s.init = a.String()
			}
		}
		s.size = int64(len(st.Raw)) + blockKept
		if was := x.steps[idx]; was != nil {
			x.kept -= was.size
		}
		x.steps[idx] = s
		x.kept += s.size
		// a step that came whole in its start
		switch s.typ {
		case "model_output":
			for _, c := range st.Get("content").Array() {
				if !x.block(c) {
					return "", true
				}
			}
		case "thought":
			for _, c := range st.Get("summary").Array() {
				if t := c.Get("text").String(); t != "" && !x.part(map[string]any{"text": t, "thought": true}) {
					return "", true
				}
			}
			if s.sig != "" && !x.part(map[string]any{"text": "", "thoughtSignature": s.sig}) {
				return "", true
			}
		}
	case "step.delta":
		d := ev.Get("delta")
		s := x.steps[idx]
		switch d.Get("type").String() {
		case "text", "image":
			if !x.block(d) {
				return "", true
			}
		case "thought_summary":
			if t := d.Get("content.text").String(); t != "" && !x.part(map[string]any{"text": t, "thought": true}) {
				return "", true
			}
		case "thought_signature":
			if sig := d.Get("signature").String(); sig != "" && !x.part(map[string]any{"text": "", "thoughtSignature": sig}) {
				return "", true
			}
		case "arguments_delta":
			if s != nil {
				a := d.Get("arguments")
				v := a.String()
				if a.Type != gjson.String {
					v = a.Raw
				}
				s.args.WriteString(v)
				s.last = v
				s.size += int64(len(v))
				x.kept += int64(len(v))
			}
		}
	case "step.stop":
		s := x.steps[idx]
		delete(x.steps, idx)
		if s != nil {
			x.kept -= s.size
		}
		if s != nil && s.typ == "function_call" {
			fc := map[string]any{"name": s.name, "args": ixArgs(s)}
			if s.id != "" {
				fc["id"] = s.id
			}
			p := map[string]any{"functionCall": fc}
			if s.sig != "" {
				p["thoughtSignature"] = s.sig
			}
			if !x.part(p) {
				return "", true
			}
		}
	case "interaction.completed":
		return x.done(ev.Get("interaction")), false
	case "error":
		msg := ev.Get("error.message").String()
		if msg == "" {
			msg = ev.Get("error").String()
		}
		if msg == "" {
			msg = "the stream said an error"
		}
		return msg, false
	}
	return "", false
}

// ixArgs is a call's arguments as JSON: the deltas joined, the last one
// when they each said them whole, else what its start named.
func ixArgs(s *ixStep) json.RawMessage {
	for _, v := range []string{s.args.String(), s.last, s.init} {
		if v = strings.TrimSpace(v); v != "" && jsonread.Valid(v) && strings.HasPrefix(v, "{") {
			return json.RawMessage(v)
		}
	}
	return json.RawMessage("{}")
}

// block emits a content block of the model's output: text or an image.
func (x *ixReader) block(c gjson.Result) bool {
	switch c.Get("type").String() {
	case "text":
		if t := c.Get("text").String(); t != "" {
			return x.part(map[string]any{"text": t})
		}
	case "image", "audio", "video", "document":
		mt := c.Get("mime_type").String()
		if d := c.Get("data").String(); d != "" {
			return x.part(map[string]any{"inlineData": map[string]any{"mimeType": mt, "data": d}})
		}
		if u := c.Get("uri").String(); u != "" {
			return x.part(map[string]any{"fileData": map[string]any{"mimeType": mt, "fileUri": u}})
		}
	}
	return true
}

// done emits the reply's end, its finishReason and usage, or says why the
// interaction failed.
func (x *ixReader) done(in gjson.Result) string {
	x.completed = true
	var reason string
	switch st := in.Get("status").String(); st {
	case "completed", "requires_action", "":
		reason = "STOP"
	case "incomplete":
		reason = "MAX_TOKENS"
	default:
		msg := in.Get("errors.0.message").String()
		if msg == "" {
			msg = "the interaction ended " + st
		}
		return msg
	}
	u := in.Get("usage")
	um := map[string]any{
		"promptTokenCount":        u.Get("total_input_tokens").Int(),
		"candidatesTokenCount":    u.Get("total_output_tokens").Int(),
		"totalTokenCount":         u.Get("total_tokens").Int(),
		"cachedContentTokenCount": u.Get("total_cached_tokens").Int(),
		"thoughtsTokenCount":      u.Get("total_thought_tokens").Int(),
		"toolUsePromptTokenCount": u.Get("total_tool_use_tokens").Int(),
	}
	x.emit(map[string]any{"candidates": []map[string]any{{"content": map[string]any{"role": "model", "parts": []map[string]any{}}, "index": 0, "finishReason": reason}},
		"usageMetadata": um, "modelVersion": x.model})
	return ""
}

// whole takes an interaction answered whole: its steps, then its end.
func (x *ixReader) whole(in gjson.Result) string {
	if e := in.Get("error"); e.Exists() {
		return cmp0(e.Get("message").String(), e.String())
	}
	for _, s := range in.Get("steps").Array() {
		switch s.Get("type").String() {
		case "model_output":
			for _, c := range s.Get("content").Array() {
				x.block(c)
			}
		case "thought":
			for _, c := range s.Get("summary").Array() {
				if t := c.Get("text").String(); t != "" {
					x.part(map[string]any{"text": t, "thought": true})
				}
			}
			if sig := s.Get("signature").String(); sig != "" {
				x.part(map[string]any{"text": "", "thoughtSignature": sig})
			}
		case "function_call":
			st := &ixStep{init: s.Get("arguments").Raw}
			fc := map[string]any{"name": s.Get("name").String(), "args": ixArgs(st)}
			if id := s.Get("id").String(); id != "" {
				fc["id"] = id
			}
			p := map[string]any{"functionCall": fc}
			if sig := s.Get("signature").String(); sig != "" {
				p["thoughtSignature"] = sig
			}
			x.part(p)
		}
	}
	return x.done(in)
}

func cmp0(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// lineReader reads a stream's lines, of any length up to eventMost, without
// their ends.
type lineReader struct {
	r      io.Reader
	chunk  []byte // what a read goes into, made once
	buf    []byte
	looked int // how much of buf, from its front, holds no line's end
	err    error
}

func newLineReader(r io.Reader) *lineReader { return &lineReader{r: r} }

// next is the next line; at the stream's end, the last of it with the
// read's error.
func (l *lineReader) next() (string, error) {
	if l.chunk == nil {
		l.chunk = make([]byte, 32<<10)
	}
	for {
		if i := bytes.IndexByte(l.buf[l.looked:], '\n'); i >= 0 {
			i += l.looked
			line := strings.TrimRight(string(l.buf[:i]), "\r")
			l.buf, l.looked = l.buf[i+1:], 0
			return line, nil
		}
		l.looked = len(l.buf)
		if len(l.buf) > eventMost {
			l.buf, l.looked, l.err = nil, 0, errEventTooLong
		}
		if l.err != nil {
			line := strings.TrimRight(string(l.buf), "\r")
			l.buf, l.looked = nil, 0
			return line, l.err
		}
		n, err := l.r.Read(l.chunk)
		l.buf = append(l.buf, l.chunk[:n]...)
		if err != nil {
			l.err = err
		}
	}
}
