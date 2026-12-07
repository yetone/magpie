package sessions

// ZCode keeps its conversations in OpenCode's tables, but reads its own
// database, and writes a message's id in the row and not in its JSON. Its
// parts are ordered by sequence, not by the time they were written, and a
// user message says where it came from (semantics.origin): a reminder the
// agent put in its own turn is a user row too, but not something the user
// said. This reader is the transcript half of what calls_zcode.go does for
// calls: the part decoder is openCodeTranscriptPart's, the rows here are
// ZCode's.

import (
	"database/sql"
	"encoding/json"
	"strings"
)

// zcodeMaxPart is the largest part's row decoded: a tool output or an
// inline image can be tens of megabytes, and the transcript's 400,000
// character budget is spent after decoding, so a row past this is read as
// nothing rather than allocated whole. OpenCode's file reader skips a line
// past maxLine for the same reason; a row this size never holds words a
// conversation needs.
const zcodeMaxPart = 8 << 20

// zcodeTranscriptRows reads one session's messages and parts from ZCode's
// rows, in the order the conversation was had. A message's id is its
// column's, not its data's; sorting by time would put copied messages (a
// fork keeps the original's time) back in the wrong place, and a fork
// copies rows after its own, so rowid is not the order either: sequence
// is.
func zcodeTranscriptRows(zc zcDB, sid string, add func(bool, Part) bool) error {
	order := zcodeOrderBy(zc.db, "message")
	rows, err := zc.db.Query(`SELECT id, data FROM message WHERE session_id = ? ORDER BY `+order, sid)
	if err != nil {
		return err
	}
	type message struct {
		id, model string
		role      string
		said      bool
	}
	var messages []message
	for rows.Next() {
		var m message
		var data []byte
		if err := rows.Scan(&m.id, &data); err != nil {
			// a row that can't be read is skipped, as ocDB.rows skips it:
			// one bad row must not close the whole conversation
			continue
		}
		var doc ocMessage
		if json.Unmarshal(data, &doc) != nil {
			// no role to give its parts: the whole message goes, as a
			// part that doesn't parse does
			continue
		}
		m.role, m.model = doc.Role, doc.ModelID
		// only a prompt the user typed is a turn; the agent's own
		// reminders and context are user rows as well (see the said note below)
		m.said = m.role == "user" && doc.Semantics != nil && doc.Semantics.Origin == "real_user"
		messages = append(messages, m)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	parts := zcodeOrderBy(zc.db, "part")
	const chunkSz = 128
	for start := 0; start < len(messages); start += chunkSz {
		chunk := messages[start:min(start+chunkSz, len(messages))]
		args := make([]any, 1, 1+len(chunk))
		args[0] = zcodeMaxPart
		seen := make(map[string]struct{}, len(chunk))
		for _, m := range chunk {
			if _, dup := seen[m.id]; !dup {
				seen[m.id] = struct{}{}
				args = append(args, m.id)
			}
		}
		q := `SELECT message_id, CASE WHEN octet_length(data) > ? THEN NULL ELSE data END FROM part WHERE message_id IN (?` +
			strings.Repeat(",?", len(args)-2) + `) ORDER BY ` + parts
		rows, err := zc.db.Query(q, args...)
		if err != nil {
			return err
		}
		byMsg := make(map[string][][]byte, len(seen))
		for rows.Next() {
			var mid string
			var raw []byte
			if err := rows.Scan(&mid, &raw); err != nil {
				// skipped as a message row is: the rest still reads
				continue
			}
			if len(raw) == 0 || len(raw) > zcodeMaxPart {
				continue
			}
			byMsg[mid] = append(byMsg[mid], append([]byte(nil), raw...))
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, m := range chunk {
			for _, raw := range byMsg[m.id] {
				if !openCodeTranscriptPart(m.role, m.model, raw, func(input bool, part Part) bool {
					// a user row the agent filled itself, not the user: its
					// words are context, which search skips and memdistill
					// leaves out, and the sheet still shows them folded
					if part.Role == "user" && part.Kind == "text" && !m.said {
						part.Kind = "context"
					}
					return add(input, part)
				}) {
					return nil
				}
			}
		}
	}
	return nil
}

// zcodeOrderBy is the column ZCode orders a table by: sequence, the order
// the conversation was had, then rowid as a tie-break (a fork can copy two
// rows with one sequence). It is sequence where the table has the column:
// ZCode's own tables do, and transcript_zcode_test.go adds it to the
// OpenCode-shaped fixture to test that path. The fixture zcMakeDB builds
// has no such column, and reads by rowid: that fallback is what an older
// database without sequence gets, and TestZCodeTranscriptWithoutSequence
// covers it. The table name is one of the two literals above, never
// anything a caller passes, so it is not a place a query can be built from.
func zcodeOrderBy(db *sql.DB, table string) string {
	var n int
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return "rowid"
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt any
		if rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk) == nil && name == "sequence" {
			n++
		}
	}
	if n > 0 {
		return "sequence, rowid"
	}
	return "rowid"
}

// A message's said is whether it was typed by the user, as opposed to one
// the agent put in its own turn: a todo reminder, a skill's listing, the
// environment, or the model's name. Every user row ZCode writes says where
// it came from (in one library: 34,348 real_user, 171,162 agent_runtime,
// 27 system, none without one), and only real_user is a turn. Every
// agent_runtime text part is synthetic as well, which the shared decoder
// already drops; the origin check is the belt-and-braces for a row that
// isn't, so an agent's words are never learned as the user's. A row with
// no semantics at all counts as not said: hiding a real prompt costs a
// turn, learning an injected one corrupts memory.
