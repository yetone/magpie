package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// gatherMessages reads one Messages stream from a remote magpie, or from
// the relay magpie's searcher asked (#8772). An HTTP 200 can still carry
// an API error, or end before the reply is complete.
func gatherMessages(rd io.Reader) ([]byte, int, error) {
	var message, usage obj
	content := []obj{}
	open := map[int]*messageBlock{}
	var failure []byte
	done := errors.New("message stopped")
	err := readSSE(rd, func(event, data string) error {
		var e struct {
			Type                  string
			Message, Usage, Delta obj
			Block                 obj `json:"content_block"`
			Index                 *int
		}
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			return err
		}
		if e.Type == "" {
			e.Type = event
		}
		i := -1
		if e.Index != nil {
			i = *e.Index
		}
		switch e.Type {
		case "error":
			failure = []byte(data)
			return done
		case "ping":
		case "message_start":
			if message != nil || e.Message == nil {
				return errors.New("invalid message_start")
			}
			message = e.Message
			if b := message["usage"]; b != nil {
				return json.Unmarshal(b, &usage)
			}
		case "content_block_start":
			if message == nil || i != len(content) || e.Block == nil {
				return fmt.Errorf("unexpected content block %d", i)
			}
			if i >= placesMost {
				return errPlacesTooMany()
			}
			content = append(content, e.Block)
			open[i] = &messageBlock{fields: e.Block}
		case "content_block_delta":
			if open[i] == nil {
				return fmt.Errorf("delta for unopened content block %d", i)
			}
			return open[i].add(e.Delta)
		case "content_block_stop":
			if open[i] == nil {
				return fmt.Errorf("stop for unopened content block %d", i)
			}
			if err := open[i].finish(); err != nil {
				return err
			}
			delete(open, i)
		case "message_delta":
			if message == nil {
				return errors.New("message_delta before message_start")
			}
			maps.Copy(message, e.Delta)
			if e.Usage != nil {
				if usage == nil {
					usage = obj{}
				}
				// counts in a delta are cumulative, and a null one says
				// nothing over the count there is (null_usage.go)
				for k, v := range e.Usage {
					if _, ok := usage[k]; !ok || !isJSONNull(v) {
						usage[k] = v
					}
				}
			}
		case "message_stop":
			if message == nil || len(open) != 0 || str(message, "stop_reason") == "" {
				return errors.New("message stopped before it was complete")
			}
			return done
		}
		return nil
	})
	if err != done {
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return nil, 502, fmt.Errorf("incomplete Messages stream: %w", err)
	}
	if failure != nil {
		status := eventStatus(string(failure))
		if status == 0 {
			status = streamStatus(provider.APIError(failure, string(failure)))
		}
		return failure, status, nil
	}
	message["content"] = raw(content)
	if usage != nil {
		message["usage"] = raw(usage)
	}
	return raw(message), 200, nil
}

// messageBlock keeps fragmented strings and tool arguments until their block
// ends. Blocks sent whole retain all their fields, including server tools.
type messageBlock struct {
	fields    obj
	strings   map[string]*strings.Builder
	input     strings.Builder
	citations []json.RawMessage
}

func (b *messageBlock) add(delta obj) error {
	var field string
	switch typ := str(delta, "type"); typ {
	case "text_delta", "thinking_delta", "signature_delta":
		field = strings.TrimSuffix(typ, "_delta")
	case "compaction_delta":
		field = "content"
	case "input_json_delta":
		var part string
		if err := json.Unmarshal(delta["partial_json"], &part); err != nil {
			return err
		}
		b.input.WriteString(part)
		return nil
	case "citations_delta":
		cite := delta["citation"]
		if len(cite) == 0 {
			return errors.New("citation delta without a citation")
		}
		if b.citations == nil && b.fields["citations"] != nil {
			if err := json.Unmarshal(b.fields["citations"], &b.citations); err != nil {
				return err
			}
		}
		b.citations = append(b.citations, cite)
		return nil
	default:
		return fmt.Errorf("unsupported content block delta %q", typ)
	}
	var part string
	if err := json.Unmarshal(delta[field], &part); err != nil {
		return err
	}
	if b.strings == nil {
		b.strings = map[string]*strings.Builder{}
	}
	dst := b.strings[field]
	if dst == nil {
		dst = &strings.Builder{}
		dst.WriteString(str(b.fields, field))
		b.strings[field] = dst
	}
	dst.WriteString(part)
	return nil
}

func (b *messageBlock) finish() error {
	for k, v := range b.strings {
		b.fields[k] = raw(v.String())
	}
	if b.input.Len() > 0 {
		input := json.RawMessage(b.input.String())
		if !json.Valid(input) {
			return errors.New("incomplete tool input in the reply")
		}
		b.fields["input"] = input
	}
	if b.citations != nil {
		b.fields["citations"] = raw(b.citations)
	}
	return nil
}
