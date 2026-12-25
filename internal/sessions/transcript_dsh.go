package sessions

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
)

// DeepSeek Harness's conversation (lcc580 on X), the CLI's and the
// Desktop app's, which keep their sessions in one place: read from a
// session's newest file (session.v4.jsonl.zstd as of 0.3.0-rc.4, or an
// older generation's, packed or not). After the header each line is an
// event {type, seq, time, data, surfaceOp?}, and four kinds hold what was
// said:
//
//   - user/message: data is the message, its source.kind who wrote it.
//     "user" is what was typed. A relayed one (form relay: agent-message, a
//     subagent's task from its parent, team-message, im), and one typed by
//     a reader of a shared session (source.principal, share-viewer), is
//     another writer's words, By that kind. Every other kind (agent-instructions,
//     runtime-context, compact-checkpoint, skill-invocation, schedule...)
//     is dsh's own, folded as context.
//   - assistant/message: data.message, of text, reasoning and tool-call
//     blocks. An interrupted one is written too.
//   - tool/call: the call as it was run. Its reply's tool-call block has
//     said it already, unless a reply cut short never held it.
//   - tool/result: data.message, a tool's message with its toolCallId
//     (v4), or the message of a user whose block is a tool-result (v0 to
//     v3).
//
// An event whose surfaceOp replaces earlier ones (a compaction, an old
// tool answer cut down) says again what the lines before it said, so only
// its context is kept.
//
// A fork's file starts with the events copied from its source; they are
// read too, as the conversation the fork goes on from, as Kimi's are.

// dshBlock is a block of a dsh message's content.
type dshBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"` // a string of JSON
	// a tool-result block's (v0 to v3)
	ToolCallID string          `json:"toolCallId"`
	Content    json.RawMessage `json:"content"`
}

// dshMessage is a message, as user/message has it and as
// assistant/message and tool/result hold it.
type dshMessage struct {
	Content json.RawMessage `json:"content"`
	Source  struct {
		Kind      string `json:"kind"`
		Form      string `json:"form"`
		Principal struct {
			Kind string `json:"kind"`
		} `json:"principal"`
		dshSource
	} `json:"source"`
	ToolCallID string `json:"toolCallId"`
}

type dshSaid struct {
	Type string `json:"type"`
	Data struct {
		dshMessage
		CallID    string          `json:"callId"`
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
		Message   dshMessage      `json:"message"`
	} `json:"data"`
	SurfaceOp json.RawMessage `json:"surfaceOp"`
}

// replaces is whether an event stands in for earlier ones: its surfaceOp
// is {"op": "replace", startSeq, endSeq}, where one added is "append" or
// not there.
func (l dshSaid) replaces() bool {
	var op struct {
		Op string `json:"op"`
	}
	return json.Unmarshal(l.SurfaceOp, &op) == nil && op.Op == "replace"
}

var dshSpoken = [][]byte{[]byte(`"user/message"`), []byte(`"assistant/message"`), []byte(`"tool/call"`), []byte(`"tool/result"`)}

// dshTranscript tells add what a dsh session said, in the order of its
// file, decoding only the lines keep says yes to. A packed file is read a
// stretch at a time, never unpacked whole, and a line over maxLine is
// passed over. dsh adds a frame a batch of events, so one still being
// written ends in half a frame: what came before it stands.
func dshTranscript(path string, keep func([]byte) bool, add func(bool, Part) bool) error {
	names := map[string]string{} // a tool call's name, by its id
	read := false
	_, err := scanAt(path, 0, nil, func(b []byte, _, _ int64) bool {
		read = true
		if len(b) > maxLine {
			return true
		}
		said := false
		for _, k := range dshSpoken {
			if bytes.Contains(b, k) {
				said = true
				break
			}
		}
		if !said || (keep != nil && !keep(b)) {
			return true
		}
		var l dshSaid
		// a field of another shape (a provider's replay state) leaves the
		// words beside it read
		var shape *json.UnmarshalTypeError
		if err := json.Unmarshal(b, &l); err != nil && !errors.As(err, &shape) {
			return true
		}
		again := l.replaces()
		for _, p := range dshParts(l, names) {
			if again && p.Kind != "context" {
				continue
			}
			if !add(p.Role != "assistant", p) {
				return false
			}
		}
		return true
	})
	var disk *fs.PathError
	if err != nil && read && packed(path) && !errors.As(err, &disk) {
		return nil
	}
	return err
}

// dshParts are what one event said. names are the calls shown so far.
func dshParts(l dshSaid, names map[string]string) []Part {
	switch l.Type {
	case "user/message":
		return dshUserParts(l.Data.dshMessage)
	case "assistant/message":
		return dshReplyParts(l.Data.Message, names)
	case "tool/call":
		d := l.Data
		if _, shown := names[d.CallID]; shown {
			return nil
		}
		names[d.CallID] = d.Name
		return []Part{{Role: "assistant", Kind: "tool_use", Name: d.Name, Text: kimiArgs(d.Arguments)}}
	case "tool/result":
		return dshResultParts(l.Data.Message, names)
	}
	return nil
}

// dshBlocks are a message's content: blocks, or a string.
func dshBlocks(raw json.RawMessage) []dshBlock {
	var blocks []dshBlock
	if json.Unmarshal(raw, &blocks) == nil {
		return blocks
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return []dshBlock{{Type: "text", Text: s}}
	}
	return nil
}

func dshUserParts(m dshMessage) []Part {
	kind, by := "context", ""
	switch src := m.Source; {
	case src.Kind == "user":
		// dsh marks all it adds itself with another kind, so words that
		// begin like a tag are the user's too
		kind = "text"
		if src.Principal.Kind == "share-viewer" {
			by = src.Principal.Kind
		}
	case src.Form == "relay", src.Kind == "agent-message", src.Kind == "team-message":
		kind, by = "text", src.Kind
	}
	var parts []Part
	for _, b := range dshBlocks(m.Content) {
		switch b.Type {
		case "text":
			parts = append(parts, Part{Role: "user", Kind: kind, Text: b.Text, By: by})
		case "image":
			parts = append(parts, Part{Role: "user", Kind: "image", Text: "[image]", By: by})
		case "file":
			parts = append(parts, Part{Role: "user", Kind: "context", Text: "[file]"})
		}
	}
	return parts
}

func dshReplyParts(m dshMessage, names map[string]string) []Part {
	r := m.Source.ReplayState.Response
	model := cmp.Or(r.ResponseModel, r.Model, m.Source.Model)
	var parts []Part
	for _, b := range dshBlocks(m.Content) {
		switch b.Type {
		case "text":
			parts = append(parts, Part{Role: "assistant", Kind: "text", Text: b.Text, Model: model})
		case "reasoning":
			parts = append(parts, Part{Role: "assistant", Kind: "thinking", Text: b.Text, Model: model})
		case "tool-call":
			if _, shown := names[b.ID]; shown {
				continue
			}
			names[b.ID] = b.Name
			parts = append(parts, Part{Role: "assistant", Kind: "tool_use", Name: b.Name, Text: kimiArgs(b.Arguments), Model: model})
		case "image":
			parts = append(parts, Part{Role: "assistant", Kind: "image", Text: "[image]", Model: model})
		}
	}
	return parts
}

func dshResultParts(m dshMessage, names map[string]string) []Part {
	if m.ToolCallID != "" { // v4
		return []Part{{Role: "tool", Kind: "tool_result", Name: names[m.ToolCallID], Text: resultText(m.Content)}}
	}
	var parts []Part
	for _, b := range dshBlocks(m.Content) {
		if b.Type == "tool-result" {
			parts = append(parts, Part{Role: "tool", Kind: "tool_result", Name: names[b.ToolCallID], Text: resultText(b.Content)})
		}
	}
	return parts
}
