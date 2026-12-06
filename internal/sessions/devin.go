package sessions

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// Devin CLI's sessions on the Sessions page, in its search and in the
// sessions MCP's (cryingLiu on X: Devin's calls were counted, but a
// search found nothing it said). They are the sessions its calls are read
// from (devinCallFiles, calls_devin.go): a folder store's log.jsonl, or a
// session's rows of sessions.db as db#id.
//
// A session is its messages in the order Devin wrote them (the log's
// lines, the database's row_id), each a chat_message: message_id, role
// ("user" or "assistant"), content (words), tool_calls (name and
// arguments), and metadata with is_user_input on what the user typed. Devin
// writes one message as more than one node: a prompt again each time it
// builds its context anew (compact/prior_node_ids), and each reply twice,
// so a message is read once, by its message_id. Only the user's and the
// assistant's messages are read: in the sessions of Devin CLI 3000.11.234
// that were kept, as testdata/devin holds them, no other kind was seen
// (what a tool answered, a compaction's summary), so none is guessed at.

// devinFiles are Devin's sessions as the Sessions page lists them.
func devinFiles() []file { return devinCallFiles() }

// devinChat is a chat_message, what a session's read needs.
type devinChat struct {
	ID      string          `json:"message_id"`
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
	Tools   []struct {
		Name string          `json:"name"`
		Args json.RawMessage `json:"arguments"`
	} `json:"tool_calls"`
	Metadata struct {
		UserInput bool   `json:"is_user_input"`
		CreatedAt string `json:"created_at"`
		Model     string `json:"generation_model"`
	} `json:"metadata"`
}

// text is what the message says: content when it is words.
func (m devinChat) text() string {
	var s string
	if json.Unmarshal(m.Content, &s) != nil {
		return ""
	}
	return s
}

func (m devinChat) at() time.Time {
	t, _ := time.Parse(time.RFC3339Nano, m.Metadata.CreatedAt)
	return t
}

// devinSession is a session's folder, its title and its messages, each
// once, in the order written; ok is false when they couldn't be read.
func devinSession(path string) (cwd, named string, msgs [][]byte, ok bool) {
	if i := strings.LastIndex(path, "#"); i >= 0 && !strings.HasSuffix(path, ".jsonl") {
		db, sid := path[:i], path[i+1:]
		read := true
		ok = withOCCallDB(db, func(db *sql.DB) {
			_ = db.QueryRow(`SELECT COALESCE(working_directory, ''), COALESCE(title, '') FROM sessions WHERE id = ?`, sid).Scan(&cwd, &named)
			rows, err := db.Query(`SELECT chat_message FROM message_nodes WHERE session_id = ? ORDER BY row_id`, sid)
			if err != nil {
				read = false
				return
			}
			defer rows.Close()
			for rows.Next() {
				var b []byte
				if rows.Scan(&b) == nil {
					msgs = append(msgs, b)
				}
			}
			if rows.Err() != nil {
				read = false
			}
		}) && read
		if !ok {
			return "", "", nil, false
		}
	} else {
		if msgs, ok = devinLogMessages(path, nil); !ok {
			return "", "", nil, false
		}
		var meta struct {
			Cwd   string `json:"working_directory"`
			Title string `json:"title"`
		}
		if b, err := os.ReadFile(filepath.Join(filepath.Dir(path), "meta.json")); err == nil && json.Unmarshal(b, &meta) == nil {
			cwd, named = meta.Cwd, meta.Title
		}
	}
	return cwd, named, msgs, true
}

// devinEach calls fn with each message of msgs once, by its message_id,
// in their order.
func devinEach(msgs [][]byte, fn func(m devinChat, raw []byte) bool) {
	seen := map[string]bool{}
	for _, b := range msgs {
		var m devinChat
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		if m.ID != "" {
			if seen[m.ID] {
				continue
			}
			seen[m.ID] = true
		}
		if !fn(m, b) {
			return
		}
	}
}

// parseDevin reads a session whole: a database's rows are no file to read
// on from, and Devin's log is read whole for its calls too.
func parseDevin(f file) *state {
	s := &state{Size: f.size, Mod: f.mod.UnixNano(), ID: strings.TrimPrefix(f.key, "devin:")}
	cwd, named, msgs, ok := devinSession(f.path)
	if !ok {
		return s
	}
	s.Cwd, s.own().Named = cwd, title(named)
	st := &callFile{Agent: "devin", Session: s.ID}
	counted := map[string]bool{} // the request_ids whose tokens are in
	devinEach(msgs, func(m devinChat, raw []byte) bool {
		at := m.at()
		s.saw(at, f.main)
		switch m.Role {
		case "user":
			text := m.text()
			if !m.Metadata.UserInput || strings.TrimSpace(text) == "" {
				return true
			}
			s.day(dateOf(at)).Prompts++
			if s.Title == "" {
				s.Title = title(text)
			}
		case "assistant":
			s.day(dateOf(at)).Replies++
			for _, c := range m.Tools {
				s.tool(at, c.Name, "")
			}
			var dm devinMessage
			if json.Unmarshal(raw, &dm) != nil {
				return true
			}
			// a request's tokens once, whichever of its messages says them
			if c, ok := devinCall(st, dm); ok && !counted[c.Msg] {
				counted[c.Msg] = true
				s.useAt(c.Time, c.Model, c.Tokens)
			}
		}
		return true
	})
	return s
}

// devinTranscript is a session's conversation: what the user typed, and
// the agent's words and tool calls. A user message Devin wrote itself is
// context.
func devinTranscript(path string, add func(bool, Part) bool) error {
	_, _, msgs, ok := devinSession(path)
	if !ok {
		return errors.New("devin: the session couldn't be read")
	}
	devinEach(msgs, func(m devinChat, _ []byte) bool {
		text := m.text()
		switch m.Role {
		case "user":
			if strings.TrimSpace(text) == "" {
				return true
			}
			p := textPart("user", text)
			if !m.Metadata.UserInput {
				p.Kind = "context"
			}
			return add(true, p)
		case "assistant":
			model, _ := provider.DevinModelEffort(m.Metadata.Model)
			if strings.TrimSpace(text) != "" {
				p := textPart("assistant", text)
				p.Model = model
				if !add(false, p) {
					return false
				}
			}
			for _, c := range m.Tools {
				if !add(false, Part{Role: "assistant", Kind: "tool_use", Name: c.Name, Text: pretty(c.Args), Model: model}) {
					return false
				}
			}
		}
		return true
	})
	return nil
}
