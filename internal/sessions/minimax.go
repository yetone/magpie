package sessions

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/yetone/magpie/internal/lazyre"
)

// MiniMax Code's sessions, its desktop app's and its CLI's (zyh6036 on X:
// with MiniMax Code Desktop connected, neither the agent nor its sessions
// showed in magpie's statistics). Both run the same runtime
// (@mavis/local-runtime-v2) on the same data folder (MiniMaxDir), and
// @minimax-ai/code 0.8.8, run in a sandbox against a fake Anthropic
// upstream, wrote what testdata/minimax-compacted holds. A session is a
// folder v2/sessions/<yyyy>/<mm>/<dd>/<hh-mm-ss-ms>-session_<base64 of its
// id>/ (the time its UTC creation), the one Usage reads its calls from
// (calls_minimax.go):
//
//   - messages.jsonl, the history: a line a message, {"message_id",
//     "turn_id","message"}, the message pi's ai package's: a user's with
//     the prompt typed at message.canonicalTextRange of its text (UTF-16
//     offsets, the rest a system reminder), an assistant's with its
//     provider, model, usage, stopReason and content (a toolCall block
//     names its tool), each with its time in ms;
//   - snapshots/g<generation>--<compaction id>.jsonl, the whole history as
//     it was before each compaction ("Compaction writes a new history
//     generation and saves the previous one verbatim"). The new
//     messages.jsonl starts at the summary, and a turn's prompt can be in
//     the snapshot only, so a session is its snapshots and its
//     messages.jsonl, a message counted once by its message_id.
//
// What the session is called and the folder it ran in are in the runtime's
// database, v2/sqlite/runtime-state.sqlite: local_runtime_sessions' title
// and workspace_dir, by session_id. A session without a row there (the
// database gone or locked) is titled by its first prompt and has no folder.
//
// Calls through magpie's own entry (custom_provider:magpie) count here, as
// the session's own spend; the gateway's record of the same session (its
// requests carry X-Mavis-Session-Id) is then left out (GatewayKeys).
//
// Not read: a subagent's or a fork's session is a session of its own here,
// and the compaction summary's own call is written to no file.

// minimaxFiles are MiniMax Code's sessions on this computer: each
// session's messages.jsonl, its size and time those of its snapshots too,
// so a compaction reads it again.
func minimaxFiles() []file { return minimaxFilesIn(minimaxSessions()) }

func minimaxFilesIn(sessions string) []file {
	if !Reads("minimax-code") {
		return nil
	}
	paths, _ := SessionGlob(filepath.Join(sessions, "*", "*", "*", "*", "messages.jsonl"))
	if len(paths) == 0 {
		return nil
	}
	snaps := map[string][]string{}
	shots, _ := SessionGlob(filepath.Join(sessions, "*", "*", "*", "*", "snapshots", "g*.jsonl"))
	for _, p := range shots {
		dir := filepath.Dir(filepath.Dir(p))
		snaps[dir] = append(snaps[dir], p)
	}
	var out []file
	for _, p := range paths {
		dir := filepath.Dir(p)
		f := file{agent: "minimax-code", key: "minimax-code:" + minimaxSessionID(filepath.Base(dir)), path: p, main: true}
		if !stat(&f) {
			continue
		}
		for _, s := range snaps[dir] {
			m := file{path: s}
			if stat(&m) {
				f.size += m.size
				f.mod = max(f.mod, m.mod)
			}
		}
		out = append(out, f)
	}
	return out
}

// minimaxSnapshots are a session's snapshot files, oldest generation
// first (their names sort so: g and twelve digits).
func minimaxSnapshots(messages string) []string {
	paths, _ := filepath.Glob(filepath.Join(filepath.Dir(messages), "snapshots", "g*.jsonl"))
	sort.Strings(paths)
	return paths
}

type mcodeMessage struct {
	MessageID string `json:"message_id"`
	Message   *struct {
		Role       string          `json:"role"`
		Content    json.RawMessage `json:"content"`
		Model      string          `json:"model"`
		Usage      *piUsage        `json:"usage"`
		StopReason string          `json:"stopReason"`
		Timestamp  int64           `json:"timestamp"`
		Range      *struct {
			Start int `json:"startOffset"`
			End   int `json:"endOffset"`
		} `json:"canonicalTextRange"`
	} `json:"message"`
}

type mcodeBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
	Name string `json:"name"`
}

// parseMiniMax reads a MiniMax Code session whole: its snapshots, oldest
// first, then messages.jsonl, each message once.
func parseMiniMax(f file) *state {
	s := &state{Agent: f.agent, Size: f.size, Mod: f.mod.UnixNano()}
	seen := map[string]bool{}
	for _, p := range append(minimaxSnapshots(f.path), f.path) {
		scan(p, 0, func(b []byte) { minimaxCount(s, b, seen) })
	}
	if row, ok := minimaxRow(f.path); ok {
		s.Cwd = row.cwd
		s.own().Named = title(row.title)
	}
	return s
}

// minimaxCount counts one line of a session's history, a message seen
// before (in an older generation) not again.
func minimaxCount(s *state, b []byte, seen map[string]bool) {
	var l mcodeMessage
	if json.Unmarshal(b, &l) != nil || l.Message == nil {
		return
	}
	if l.MessageID != "" {
		if seen[l.MessageID] {
			return
		}
		seen[l.MessageID] = true
	}
	m := l.Message
	at := ms(m.Timestamp)
	if at.IsZero() {
		return
	}
	s.saw(at, true)
	switch m.Role {
	case "user":
		s.day(dateOf(at)).Prompts++
		if s.Title == "" {
			s.Title = title(minimaxPrompt(m.Content, m.Range))
		}
	case "assistant":
		if u := m.Usage; u != nil && u.Input >= 0 && u.Output >= 0 && u.CacheRead >= 0 && u.CacheWrite >= 0 && m.Model != "" {
			s.useAt(at, m.Model, u.tokens())
		}
		var blocks []mcodeBlock
		if json.Unmarshal(m.Content, &blocks) == nil {
			for _, c := range blocks {
				if c.Type == "toolCall" {
					s.tool(at, c.Name, "")
				}
			}
		}
		if m.StopReason == "stop" {
			s.day(dateOf(at)).Replies++
		}
	}
}

// minimaxPrompt is what the user typed in a user message: its text at
// canonicalTextRange, in UTF-16 units as JavaScript counts them, or the
// text with its system reminders taken out when the range doesn't fit.
func minimaxPrompt(content json.RawMessage, r *struct {
	Start int `json:"startOffset"`
	End   int `json:"endOffset"`
}) string {
	var text string
	var blocks []mcodeBlock
	if json.Unmarshal(content, &blocks) == nil {
		var parts []string
		for _, c := range blocks {
			if c.Type == "text" {
				parts = append(parts, c.Text)
			}
		}
		text = strings.Join(parts, "\n")
	} else if json.Unmarshal(content, &text) != nil {
		return ""
	}
	if r != nil {
		u := utf16.Encode([]rune(text))
		if 0 <= r.Start && r.Start < r.End && r.End <= len(u) {
			return string(utf16.Decode(u[r.Start:r.End]))
		}
	}
	return minimaxReminder.ReplaceAllString(text, " ")
}

var minimaxReminder = lazyre.New(`(?s)<system-reminder>.*?</system-reminder>`)

// minimaxDB is what the runtime's database says of each session, read
// again only when the database or its WAL changes.
var minimaxDB struct {
	sync.Mutex
	path string
	sig  [4]int64
	rows map[string]minimaxSession
}

type minimaxSession struct{ title, cwd string }

// minimaxRow is the database's row for the session a messages.jsonl is
// in: v2/sqlite/runtime-state.sqlite beside v2/sessions.
func minimaxRow(messages string) (minimaxSession, bool) {
	dir := filepath.Dir(messages)
	v2 := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(dir)))))
	db := filepath.Join(v2, "sqlite", "runtime-state.sqlite")
	var sig [4]int64
	for i, p := range []string{db, db + "-wal"} {
		if fi, err := os.Stat(p); err == nil {
			sig[2*i], sig[2*i+1] = fi.Size(), fi.ModTime().UnixNano()
		} else if i == 0 {
			return minimaxSession{}, false
		}
	}
	minimaxDB.Lock()
	defer minimaxDB.Unlock()
	if minimaxDB.path != db || minimaxDB.sig != sig || minimaxDB.rows == nil {
		rows, ok := minimaxRows(db)
		if !ok {
			// unknown: the last good read stays, a new one is tried next time
			if minimaxDB.path != db {
				return minimaxSession{}, false
			}
		} else {
			minimaxDB.path, minimaxDB.sig, minimaxDB.rows = db, sig, rows
		}
	}
	r, ok := minimaxDB.rows[minimaxSessionID(filepath.Base(dir))]
	return r, ok
}

// minimaxRows reads every session's title and folder, read-only.
func minimaxRows(db string) (map[string]minimaxSession, bool) {
	d, err := sql.Open("sqlite", sqliteURL(db, "mode=ro&_pragma=busy_timeout(2000)"))
	if err != nil {
		return nil, false
	}
	defer d.Close()
	rs, err := d.Query(`SELECT session_id, COALESCE(title, ''), COALESCE(workspace_dir, '') FROM local_runtime_sessions`)
	if err != nil {
		return nil, false
	}
	defer rs.Close()
	out := map[string]minimaxSession{}
	for rs.Next() {
		var id string
		var r minimaxSession
		if rs.Scan(&id, &r.title, &r.cwd) == nil && id != "" {
			out[id] = r
		}
	}
	return out, rs.Err() == nil
}

// minimaxTranscript reads a session's conversation as parseMiniMax counts
// it: its snapshots, oldest first, then messages.jsonl, each message once.
// A prompt is what was typed (minimaxPrompt), a compaction's summary is
// context, and the runtime's own hidden messages (role "custom", display
// false: its session-identity reminder) aren't shown.
func minimaxTranscript(path string, add func(bool, Part) bool) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	seen := map[string]bool{}
	more := true
	for _, p := range append(minimaxSnapshots(path), path) {
		if !more {
			break
		}
		scan(p, 0, func(b []byte) {
			if more {
				more = minimaxParts(b, seen, add)
			}
		})
	}
	return nil
}

// minimaxParts adds what one line of a session's history said, false once
// add wants no more.
func minimaxParts(b []byte, seen map[string]bool, add func(bool, Part) bool) bool {
	var l struct {
		MessageID string `json:"message_id"`
		Message   *struct {
			Role    string          `json:"role"`
			Summary string          `json:"summary"`
			Content json.RawMessage `json:"content"`
			Range   *struct {
				Start int `json:"startOffset"`
				End   int `json:"endOffset"`
			} `json:"canonicalTextRange"`
		} `json:"message"`
	}
	if json.Unmarshal(b, &l) != nil || l.Message == nil {
		return true
	}
	if l.MessageID != "" {
		if seen[l.MessageID] {
			return true
		}
		seen[l.MessageID] = true
	}
	switch m := l.Message; m.Role {
	case "user":
		if t := strings.TrimSpace(minimaxPrompt(m.Content, m.Range)); t != "" {
			return add(true, textPart("user", t))
		}
		return true
	case "compactionSummary":
		return add(true, Part{Role: "user", Kind: "context", Text: m.Summary})
	case "assistant", "toolResult":
		// the message is pi's ai package's, as a Pi session's entry holds it
		var e piEntry
		if json.Unmarshal(b, &e) != nil || e.Message == nil {
			return true
		}
		e.Type = "message"
		for _, p := range piParts(e) {
			if p.Role == "assistant" {
				p.Model = e.Message.Model
			}
			if !add(p.Role != "assistant", p) {
				return false
			}
		}
	}
	return true
}
