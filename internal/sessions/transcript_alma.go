package sessions

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// almaTranscript reads an Alma chat from its rows in chat_threads.db (the
// session's Path is the database and "#" its id), as Alma itself shows it:
// the messages its thread's metadata.activePath names, in that order (a
// retried or edited one keeps its other versions beside it), or all of them
// by time in a thread that has none yet. A subagent's own messages, which
// name the call they are under, are left out. Alma writes in the user's
// name too, and says so in the message's metadata (almaBy).
func almaTranscript(s Session, add func(bool, Part) bool) error {
	i := strings.LastIndex(s.Path, "#")
	if i < 0 {
		return ErrNoTranscript
	}
	sid, err := url.QueryUnescape(s.Path[i+1:])
	if err != nil || sid == "" {
		return ErrNoTranscript
	}
	db, err := provider.OpenReadOnly(s.Path[:i])
	if err != nil {
		return err
	}
	defer db.Close()
	cols := hermesColumns(db, "chat_messages")
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := almaShown(tx, cols, sid)
	if err != nil {
		return err
	}
	for _, row := range rows {
		var raw, meta string
		if err := tx.QueryRow("SELECT message, "+hermesExpr(cols, "metadata", "'{}'")+" FROM chat_messages WHERE rowid = ?", row).Scan(&raw, &meta); err != nil {
			return err
		}
		for _, p := range almaParts(raw, meta) {
			if !add(p.Role != "assistant", p) {
				return nil
			}
		}
	}
	return nil
}

// almaShown are the rows of a thread's messages, as Alma shows them.
func almaShown(tx *sql.Tx, cols map[string]bool, sid string) ([]int64, error) {
	rows, err := tx.Query("SELECT rowid, "+hermesSelect(cols, []string{"id", "parent_tool_call_id"}, "''")+
		" FROM chat_messages WHERE thread_id = ? ORDER BY "+almaColumn(cols, "timestamp", "created_at")+", rowid", sid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []int64
	byID := map[string]int64{}
	for rows.Next() {
		var row int64
		var id, parent string
		if err := rows.Scan(&row, &id, &parent); err != nil {
			return nil, err
		}
		if parent == "" {
			all = append(all, row)
			byID[id] = row
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var meta sql.NullString
	var thread struct {
		Path []string `json:"activePath"`
	}
	// a database older than the column, or metadata of another shape, names none
	if tx.QueryRow("SELECT metadata FROM chat_threads WHERE id = ?", sid).Scan(&meta) != nil || json.Unmarshal([]byte(meta.String), &thread) != nil {
		return all, nil
	}
	var path []int64
	for _, id := range thread.Path {
		if row, ok := byID[id]; ok {
			path = append(path, row)
			delete(byID, id)
		}
	}
	if len(path) == 0 {
		return all, nil
	}
	return path, nil
}

// almaSaid is a message as Alma keeps it, the AI SDK's UIMessage.
type almaSaid struct {
	Role  string `json:"role"`
	Parts []struct {
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		MediaType string          `json:"mediaType"`
		Filename  string          `json:"filename"`
		ToolName  string          `json:"toolName"`
		Input     json.RawMessage `json:"input"`
		Output    json.RawMessage `json:"output"`
		Error     string          `json:"errorText"`
	} `json:"parts"`
}

// almaOrigin is what a message's metadata says of where it came from.
type almaOrigin struct {
	Indicator bool            `json:"isCompactionIndicator"`
	Summary   string          `json:"compactionSummary"`
	Recovery  bool            `json:"isRecoveryInjected"`
	Automated bool            `json:"automated"`
	Source    string          `json:"source"`
	Teammate  json.RawMessage `json:"teamAuthor"`
}

func almaParts(raw, meta string) []Part {
	var m almaSaid
	if json.Unmarshal([]byte(raw), &m) != nil || m.Role != "user" && m.Role != "assistant" {
		return nil
	}
	var from almaOrigin
	json.Unmarshal([]byte(meta), &from)
	if from.Indicator { // where a compaction was; what it kept is beside it
		return []Part{{Role: "user", Kind: "context", Text: from.Summary}}
	}
	first := ""
	for _, p := range m.Parts {
		if p.Type == "text" && strings.TrimSpace(p.Text) != "" {
			first = strings.TrimSpace(p.Text)
			break
		}
	}
	by := ""
	if m.Role == "user" {
		by = almaBy(from, first)
	}
	var parts []Part
	for _, p := range m.Parts {
		name, called := strings.CutPrefix(p.Type, "tool-")
		if p.Type == "dynamic-tool" {
			name, called = p.ToolName, true
		}
		switch {
		case called:
			parts = append(parts, Part{Role: "assistant", Kind: "tool_use", Name: name, Text: pretty(p.Input)})
			out := p.Error
			if len(p.Output) > 0 && p.Output[0] == '{' {
				out = pretty(p.Output)
			} else if len(p.Output) > 0 {
				out = resultText(p.Output)
			}
			parts = append(parts, Part{Role: "tool", Kind: "tool_result", Name: name, Text: out})
		case p.Type == "text" && (from.Recovery || by == "recovery"): // Alma shows a chip for it
			parts = append(parts, Part{Role: m.Role, Kind: "context", Text: p.Text})
		case p.Type == "text" && m.Role == "user" && by == "":
			said := almaTyped(p.Text, from.Source)
			by = said[len(said)-1].By
			parts = append(parts, said...)
		case p.Type == "text":
			parts = append(parts, Part{Role: m.Role, Kind: "text", Text: p.Text, By: by})
		case p.Type == "reasoning":
			parts = append(parts, Part{Role: m.Role, Kind: "thinking", Text: p.Text})
		case p.Type == "file" && strings.HasPrefix(p.MediaType, "image/"):
			parts = append(parts, Part{Role: m.Role, Kind: "image", Text: "[image]", By: by})
		case p.Type == "file":
			parts = append(parts, Part{Role: m.Role, Kind: "context", Text: "[file] " + p.Filename})
		}
	}
	return parts
}

// almaBy is what wrote a user message, "" for a person. It is Alma's own
// rule for a turn no person took (shared/lib/conversationTime.ts):
// automated, one of these sources, or, in rows from before those were
// kept, the words a cron job or a recovery starts with. A teammate's names
// its author.
func almaBy(from almaOrigin, first string) string {
	switch from.Source {
	case "cron", "heartbeat", "system", "loop", "goal", "background-resume", "auto", "recovery":
		return from.Source
	}
	switch {
	case strings.HasPrefix(first, "[System: The app was restarted "):
		return "recovery"
	case strings.HasPrefix(first, `[System Event - CronJob "`):
		return "cron"
	case from.Automated && from.Source != "":
		return from.Source
	case from.Automated:
		return "system"
	case len(from.Teammate) > 0 && string(from.Teammate) != "null":
		return "teammate"
	}
	return ""
}

// almaBeside is what Alma once wrote beside a message from a chat, others'
// words among it, between marks of its own; it takes the same out before a
// model reads the message again.
var almaBeside = lazyre.New(`(?s)(?:⚠️ )?RECENT (?:GROUP )?CHAT HISTORY.*?---END HISTORY---|📋 GROUP-SPECIFIC RULES.*?---END RULES---|` +
	`⚠️ RECENT GROUP INTERACTIONS.*?---END CROSS-GROUP CONTEXT---|\[SENDER PROFILE —.*?\[/SENDER PROFILE\]|PEOPLE PROFILES —.*?to look up profiles on demand\.`)

// almaTyped is a user message's text as what was said, last, and before it
// what Alma put there: the blocks above, and a note ("[System: …") to a
// message that came through source, a chat (Telegram, Discord, Feishu and
// others). In a group each message starts with who sent it there, who
// need not be the user. A note alone is Alma's nudge to itself.
func almaTyped(text, source string) []Part {
	own := almaBeside.FindAllString(text, -1)
	text = strings.TrimSpace(almaBeside.ReplaceAllString(text, ""))
	if strings.HasPrefix(text, "[System:") {
		at := strings.Index(text, "\n\n[From: ")
		if at < 0 && !strings.HasSuffix(text, "]") {
			at = strings.LastIndex(text, "\n\n")
		}
		if at < 0 {
			return []Part{{Role: "user", Kind: "text", Text: text, By: "system"}}
		}
		own, text = append(own, text[:at]), strings.TrimSpace(text[at:])
	}
	by := ""
	if strings.HasPrefix(text, "[From: ") {
		if by = source; by == "" || by == "app" {
			by = "channel"
		}
	}
	return []Part{{Role: "user", Kind: "context", Text: strings.Join(own, "\n")}, {Role: "user", Kind: "text", Text: text, By: by}}
}
