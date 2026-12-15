package kirocrew

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// SessionID is the name Crew gave a transcript. A member's name may
// contain dots. Locks and attachment folders are not conversations.
func SessionID(name string) (string, bool) {
	id, ok := strings.CutSuffix(name, ".jsonl")
	if !ok || id == "" || id[0] == '.' {
		return "", false
	}
	// history_files.py's _safe_key retains Unicode letters and numbers.
	for _, r := range id {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' && r != '-' && r != '.' {
			return "", false
		}
	}
	return id, true
}

// stamp accepts current offset-aware ISO dates and older local wall
// times (history_schema.py). An unreadable clock doesn't hide the text.
type stamp string

func (s stamp) Time() time.Time {
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, string(s)); err == nil {
		return t
	}
	t, _ := time.ParseInLocation("2006-01-02T15:04:05", string(s), time.Local)
	return t
}

// Header is the first line of a Crew session. The title can change in
// place and the project is the working folder, not the agent's home.
type Header struct {
	Type       string  `json:"_type"`
	MemoryMode *string `json:"memory_mode"`
	Executor   string  `json:"executor"`
	Title      string  `json:"title"`
	Project    string  `json:"project"`
	Model      string  `json:"model"`
	Created    stamp   `json:"created_at"`
	Updated    stamp   `json:"updated_at"`
}

// HeaderMax is the most of a first line Crew reads for its memory mode
// (history_derivation.py's TRANSCRIPT_HEADER_MAX_BYTES). A longer one is
// unknown to Crew, so it is unknown here too.
const HeaderMax = 64 * 1024

// ParseHeader distinguishes Crew's own transcripts from other JSONL.
func ParseHeader(b []byte) (Header, bool) {
	var h Header
	if len(b) > HeaderMax || json.Unmarshal(b, &h) != nil || h.Type != "metadata" {
		return Header{}, false
	}
	// history_derivation.py treats absent and null as legacy persistent.
	// Unknown modes, like private modes, must stay out of other sessions.
	if h.MemoryMode != nil && !persistent(*h.MemoryMode) {
		return Header{}, false
	}
	return h, true
}

// persistent is Crew's strip().lower() == "persistent". Go's Unicode case
// rules take more than Python's lower() does ("perſistent" is EqualFold
// to it, "PERSİSTENT" lowers to it; neither does in Python), so only ASCII
// is folded.
func persistent(mode string) bool {
	mode = strings.TrimSpace(mode)
	for i := 0; i < len(mode); i++ {
		if mode[i] >= utf8.RuneSelf {
			return false
		}
	}
	return strings.ToLower(mode) == "persistent"
}

// LocalProject is empty for a remote executor even if its project
// happens to name a directory on this machine.
func (h Header) LocalProject() string {
	if h.Executor != "" && !strings.EqualFold(strings.TrimSpace(h.Executor), "local") {
		return ""
	}
	return h.Project
}

// Message holds only a prompt or reply. A reply can name its own
// model even when the header names none.
type Message struct {
	Role  string
	Text  string
	At    time.Time
	Model string
	Carry bool // a confirmed human prompt or a reply in that turn
}

// Dialogue follows user turns in file order. An unmarked user row
// can be a legacy question or a scheduled job (history_schema.py).
// It remains readable, but only an explicit human marker starts a copy.
type Dialogue struct {
	humanTurn bool
}

// ParseMessage skips Crew's injected instructions, tools and status
// lines, including notices stored under the assistant role.
func (d *Dialogue) ParseMessage(b []byte) (Message, bool) {
	// Tool results make up most of the bytes. Skip the common spelling
	// before decoding content, which can include entire files.
	if bytes.HasPrefix(b, []byte(`{"role": "tool",`)) {
		return Message{}, false
	}
	var row struct {
		Role    string `json:"role"`
		Content string `json:"content"`
		At      stamp  `json:"ts"`
		Meta    struct {
			Kind       string          `json:"kind"`
			Notice     json.RawMessage `json:"notice"`
			Human      *bool           `json:"human"`
			Relay      json.RawMessage `json:"relay"`
			SteerState string          `json:"steerState"`
			Stats      struct {
				Model string `json:"model"`
			} `json:"turn_stats"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(b, &row); err != nil {
		d.humanTurn = false
		return Message{}, false
	}
	if row.Role == "user" {
		d.humanTurn = false
	}
	if strings.TrimSpace(row.Content) == "" {
		return Message{}, false
	}
	m := Message{Role: row.Role, Text: row.Content, At: row.At.Time()}
	switch row.Role {
	case "user":
		relay := bytes.TrimSpace(row.Meta.Relay)
		if row.Meta.SteerState == "retracted" || (row.Meta.Human != nil && !*row.Meta.Human) ||
			(len(relay) != 0 && string(relay) != "false" && string(relay) != "null") ||
			(row.Meta.Human == nil && strings.HasPrefix(strings.TrimSpace(m.Text), "[sent by session ")) {
			return Message{}, false
		}
		d.humanTurn = row.Meta.Human != nil && *row.Meta.Human
		m.Carry = d.humanTurn
		return m, true
	case "assistant":
		m.Carry = d.humanTurn
		m.Model = strings.TrimSpace(row.Meta.Stats.Model)
		return m, row.Meta.Kind == "" && len(row.Meta.Notice) == 0
	}
	return Message{}, false
}
