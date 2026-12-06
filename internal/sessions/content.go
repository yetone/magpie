package sessions

// What was said in a call — what the agent was given and what came back —
// read from the session file the call is in when it is asked for, from the place
// the call has in it (Call.File, From, To); magpie keeps no copy.

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// Part is one thing said in a call.
type Part struct {
	Role string `json:"role"`           // user, assistant or tool
	Kind string `json:"kind"`           // text, thinking, tool_use, tool_result, context or image
	Name string `json:"name,omitempty"` // the tool's, of its call
	Text string `json:"text"`
	Cut  int    `json:"cut,omitempty"` // the characters left off its end
	// Model is the model an assistant part's own line names (#2253):
	// Claude Code's message.model, the model the reply came back from,
	// and Codex's turn_context.model, the one its turn was sent to. ""
	// where the file names none; never one guessed from elsewhere.
	Model string `json:"model,omitempty"`
	// By is what wrote a user part when the agent's file says a program
	// did, not a person, in the file's own word (speaker.go): "sdk-cli",
	// "scheduled", "peer", "exec"... "" is a person, or a file that
	// doesn't say (#9006)
	By string `json:"by,omitempty"`
}

// Content is what a call was given and what it said, in the order of the file.
type Content struct {
	Input  []Part `json:"input"`
	Output []Part `json:"output"`
	Cut    bool   `json:"cut,omitempty"` // there was more than is kept here
}

const (
	partMax    = 8000    // characters of one part
	contentMax = 160_000 // of all of them
)

var errNoPlace = errors.New("the call has no place in a file")

// add keeps a part, cut to what one may be, unless the content is full; it
// says whether there is room for more.
func (c *Content) add(input bool, p Part) bool {
	size := 0
	for _, x := range c.Input {
		size += len(x.Text)
	}
	for _, x := range c.Output {
		size += len(x.Text)
	}
	if size >= contentMax {
		c.Cut = true
		return false
	}
	p, ok := keep(p)
	if !ok {
		return true
	}
	if input {
		c.Input = append(c.Input, p)
	} else {
		c.Output = append(c.Output, p)
	}
	return true
}

// keepAs is keep, or with whole the part trimmed and never cut: a read
// that asks for each message as it was said (magpie sessions show
// --full).
func keepAs(p Part, whole bool) (Part, bool) {
	if !whole {
		return keep(p)
	}
	p.Text = strings.TrimSpace(p.Text)
	return p, p.Text != ""
}

// keep is a part trimmed and cut to what one may be, unless it says nothing.
func keep(p Part) (Part, bool) {
	p.Text = strings.TrimSpace(p.Text)
	if p.Text == "" {
		return p, false
	}
	if n := utf8.RuneCountInString(p.Text); n > partMax {
		r := []rune(p.Text)
		p.Text, p.Cut = string(r[:partMax]), p.Cut+n-partMax
	}
	return p, true
}

// ContentOf reads what was said in a call from its file.
func ContentOf(c Call) (Content, error) {
	if !Reads(c.Agent) {
		return Content{Input: []Part{}, Output: []Part{}}, ErrNotRead
	}
	out := Content{Input: []Part{}, Output: []Part{}}
	if !CallHasContent(c) {
		return out, errNoPlace
	}
	format := contentFormat(c)
	var err error
	switch {
	case format == "agy": // a step of its transcript, found by the call's Msg
		err = agyContent(c, out.add)
	case c.File == "":
		err = errNoPlace
	case format == "codex":
		err = codexContent(c, out.add)
	default:
		err = claudeContent(c, out.add)
	}
	return out, err
}

// FindCall is the call of a session made between two times that ended
// nearest at (a call's Time is its last line's), if the session files have
// one. A gateway request's window can hold the next calls of a quick tool
// loop too; the newest of them would be another request's.
func FindCall(session string, from, to, at time.Time) (Call, bool) {
	if session == "" {
		return Call{}, false
	}
	var best Call
	found := false
	dist := func(t time.Time) time.Duration { return max(t.Sub(at), at.Sub(t)) }
	for _, c := range callsFor(from.Add(-time.Minute), session, "") {
		if c.Session == session && !c.Time.Before(from) && !c.Time.After(to) && (!found || dist(c.Time) < dist(best.Time)) {
			best, found = c, true
		}
	}
	return best, found
}

// ---- Claude Code

type ccBlock struct {
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	Thinking string          `json:"thinking"`
	Name     string          `json:"name"`
	Input    json.RawMessage `json:"input"`
	Content  json.RawMessage `json:"content"`
}

// claudeContent reads the lines from where the call was asked to where it ended:
// the user lines — a prompt, a tool's result — are what it was given, and the
// lines of its own message what it said. add is told each part, and says
// whether to read on.
func claudeContent(c Call, add func(input bool, p Part) bool) error {
	return claudeContentOf(c, nil, add)
}

// claudeContentOf is claudeContent reading only the lines keep (when given)
// says yes to: a search's cheap test of a line's bytes before it is decoded.
func claudeContentOf(c Call, keep func([]byte) bool, add func(input bool, p Part) bool) error {
	_, err := scanAt(c.File, c.From, nil, func(b []byte, start, end int64) bool {
		if start >= c.To {
			return false
		}
		if keep != nil && !keep(b) {
			return true
		}
		user := bytes.Contains(b, ccUserLine)
		asst := bytes.Contains(b, ccAssistant)
		if !user && !asst {
			return true
		}
		var l struct {
			Type         string          `json:"type"`
			IsMeta       bool            `json:"isMeta"`
			Entrypoint   string          `json:"entrypoint"`
			TurnOrigin   string          `json:"turnOrigin"`
			PromptSource string          `json:"promptSource"`
			Origin       json.RawMessage `json:"origin"`
			Message      struct {
				ID      string          `json:"id"`
				Model   string          `json:"model"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(b, &l) != nil {
			return true
		}
		more := true
		switch {
		case l.Type == "user" && !l.IsMeta:
			by := ccBy(l.Entrypoint, l.TurnOrigin, l.PromptSource, ccOriginKind(l.Origin))
			for _, p := range claudeParts(l.Message.Content, "user") {
				if p.Role == "user" {
					p.By = by
				}
				more = add(true, p) && more
			}
		case l.Type == "assistant" && (c.Msg == "" || l.Message.ID == c.Msg):
			// "<synthetic>" is Claude Code's own line (an error, a refusal
			// it says), which no model wrote
			model := l.Message.Model
			if model == "<synthetic>" {
				model = ""
			}
			for _, p := range claudeParts(l.Message.Content, "assistant") {
				if p.Role == "assistant" {
					p.Model = model
				}
				more = add(false, p) && more
			}
		}
		return more
	})
	return err
}

// claudeParts are the parts of a message's content, which is words, or blocks.
func claudeParts(raw json.RawMessage, role string) []Part {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []Part{textPart(role, text)}
	}
	var blocks []ccBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return nil
	}
	var parts []Part
	for _, b := range blocks {
		switch b.Type {
		case "text":
			parts = append(parts, textPart(role, b.Text))
		case "thinking":
			parts = append(parts, Part{Role: role, Kind: "thinking", Text: b.Thinking})
		case "tool_use":
			parts = append(parts, Part{Role: role, Kind: "tool_use", Name: b.Name, Text: pretty(b.Input)})
		case "tool_result":
			parts = append(parts, Part{Role: "tool", Kind: "tool_result", Text: resultText(b.Content)})
		case "image":
			parts = append(parts, Part{Role: role, Kind: "image", Text: "[image]"})
		}
	}
	return parts
}

// textPart is words said, or, of what the agent put in itself (a reminder, a
// command's note), its context.
func textPart(role, text string) Part {
	t := strings.TrimSpace(text)
	if strings.HasPrefix(t, "<") || strings.HasPrefix(t, "# AGENTS.md") {
		return Part{Role: role, Kind: "context", Text: text}
	}
	return Part{Role: role, Kind: "text", Text: text}
}

// resultText is what a tool answered: words, or blocks of them.
func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return string(raw)
	}
	var out []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			out = append(out, b.Text)
		case "image":
			out = append(out, "[image]")
		}
	}
	return strings.Join(out, "\n")
}

// pretty is JSON laid out for reading, when it is short.
func pretty(raw json.RawMessage) string {
	if len(raw) == 0 || len(raw) > 4000 {
		return string(raw)
	}
	var b bytes.Buffer
	if json.Indent(&b, raw, "", "  ") != nil {
		return string(raw)
	}
	return b.String()
}

// ---- Codex

var cxItem = []byte(`"type":"response_item"`)

// codexContent reads the items between the call before and this one: what the
// model was given (the prompt, a tool's output) and what it said (words,
// reasoning, a call of a tool). A rollout the Codex app has compressed (or
// unpacked) since the call was read is read in its new form: its lines and
// their places are the same. add is as claudeContent's.
func codexContent(c Call, add func(input bool, p Part) bool) error {
	return codexContentOf(c, nil, add)
}

// codexContentOf is codexContent reading only the lines keep (when given)
// says yes to, as claudeContentOf.
func codexContentOf(c Call, keep func([]byte) bool, add func(input bool, p Part) bool) error {
	path := c.File
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if _, err := os.Stat(rolloutTwin(path)); err == nil {
			path = rolloutTwin(path)
		}
	}
	// the model the turn was sent to, as its turn_context line names it
	// (#2253): each of the turn's assistant parts is said with it
	// and what wrote the user's turns, as its session_meta line says
	// (cxBy)
	model, by, say := "", "", add
	add = func(input bool, p Part) bool {
		switch p.Role {
		case "assistant":
			p.Model = model
		case "user":
			p.By = by
		}
		return say(input, p)
	}
	_, err := scanAt(path, c.From, nil, func(b []byte, start, end int64) bool {
		if start >= c.To {
			return false
		}
		if !bytes.Contains(b, cxItem) {
			if bytes.Contains(b, cxMeta) {
				var l struct {
					Type    string `json:"type"`
					Payload struct {
						Source     json.RawMessage `json:"source"`
						Originator string          `json:"originator"`
					} `json:"payload"`
				}
				if json.Unmarshal(b, &l) == nil && l.Type == "session_meta" {
					by = cxBy(l.Payload.Source, l.Payload.Originator)
				}
			} else if bytes.Contains(b, cxTurn) {
				var l struct {
					Type    string `json:"type"`
					Payload struct {
						Model string `json:"model"`
					} `json:"payload"`
				}
				if json.Unmarshal(b, &l) == nil && l.Type == "turn_context" {
					model = l.Payload.Model
				}
			}
			return true
		}
		if keep != nil && !keep(b) {
			return true
		}
		var l struct {
			Payload struct {
				Type      string          `json:"type"`
				Role      string          `json:"role"`
				Name      string          `json:"name"`
				Arguments string          `json:"arguments"`
				Input     string          `json:"input"`
				Output    json.RawMessage `json:"output"`
				Content   []struct {
					Text string `json:"text"`
				} `json:"content"`
				Summary []struct {
					Text string `json:"text"`
				} `json:"summary"`
				Action struct {
					Command []string `json:"command"`
				} `json:"action"`
			} `json:"payload"`
		}
		if json.Unmarshal(b, &l) != nil {
			return true
		}
		p := &l.Payload
		words := func() string {
			var s []string
			for _, x := range p.Content {
				s = append(s, x.Text)
			}
			return strings.Join(s, "\n")
		}
		switch p.Type {
		case "message":
			switch p.Role {
			case "user":
				return add(true, textPart("user", words()))
			case "assistant":
				return add(false, textPart("assistant", words()))
			}
		case "reasoning", "magpie_reasoning": // magpie_reasoning: PortCodexRolloutsLeft
			var s []string
			for _, x := range p.Summary {
				s = append(s, x.Text)
			}
			return add(false, Part{Role: "assistant", Kind: "thinking", Text: strings.Join(s, "\n\n")})
		case "function_call":
			return add(false, Part{Role: "assistant", Kind: "tool_use", Name: p.Name, Text: pretty(json.RawMessage(p.Arguments))})
		case "custom_tool_call":
			return add(false, Part{Role: "assistant", Kind: "tool_use", Name: p.Name, Text: p.Input})
		case "local_shell_call":
			return add(false, Part{Role: "assistant", Kind: "tool_use", Name: "shell", Text: strings.Join(p.Action.Command, " ")})
		case "function_call_output", "custom_tool_call_output":
			return add(true, Part{Role: "tool", Kind: "tool_result", Text: codexOutput(p.Output)})
		}
		return true
	})
	return err
}

// codexOutput is what a tool answered: words, or an object with them in.
func codexOutput(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var o struct {
		Content string `json:"content"`
		Output  string `json:"output"`
	}
	if json.Unmarshal(raw, &o) == nil && (o.Content != "" || o.Output != "") {
		if o.Content != "" {
			return o.Content
		}
		return o.Output
	}
	return string(raw)
}
