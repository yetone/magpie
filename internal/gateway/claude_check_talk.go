package gateway

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/jsonread"
)

// What the check is shown of a conversation (claudeCheckMaterial), in
// bytes. The person's words come first in it and only grow, so an
// upstream's prompt cache holds most of it from one check to the next.
const (
	checkSaidOne  = 4 << 10  // one message of the person's; more has its middle left out
	checkSaidAll  = 24 << 10 // all of them: past it, those between the first and the latest are left out
	checkDidOne   = 600      // one earlier action's input
	checkDidAll   = 16 << 10 // all of them, the latest kept
	checkTalkMost = 512 << 20
)

// claudeWords is one thing the person said: a message they typed, or
// their answer to a question the agent asked them.
type claudeWords struct {
	Words string `json:"words,omitempty"`
	// Pasted is what they pasted into the message, which Claude Code marks
	// apart from what they typed: it can be anyone's words
	Pasted string `json:"pasted,omitempty"`
	Asked  string `json:"asked,omitempty"` // the agent's question, in the agent's words
	Answer string `json:"answer,omitempty"`
}

func (w claudeWords) size() int { return len(w.Words) + len(w.Pasted) + len(w.Asked) + len(w.Answer) }

// claudeDid is one action the agent took, or wanted to, before the one
// being checked.
type claudeDid struct {
	Tool  string `json:"tool"`
	Input string `json:"input"`
	// Ended is "" for one that ran, else who stopped it (didRefused,
	// didStopped).
	Ended string `json:"ended,omitempty"`
}

const (
	didRefused = "refused by the person"
	didStopped = "not let through"
)

// claudeTalk is what a Claude Code transcript holds that a check reads.
type claudeTalk struct {
	said []claudeWords
	did  []claudeDid
	// saidLeft and didLeft are how many of each were left out for room
	saidLeft, didLeft int
	// before: the conversation goes on from a summary, and what was said
	// before that is in no row here
	before bool
	// waiting: a message the agent hasn't read yet is in its queue
	waiting bool
	// open is the tools of the latest message's actions that have no
	// result yet: the action being checked, and those asked for beside it
	open []string
	// version is the Claude Code that wrote the latest row, and prompts
	// the ids of the prompts on the branch
	version string
	prompts map[string]bool
}

var (
	errTalkTooLong = errors.New("the transcript is too long to read")
	errTalkBroken  = errors.New("the transcript names a row it doesn't hold")
)

// readClaudeTalk reads the transcript at path along the branch the
// conversation is on (each row names its parent), so words the person
// took back by rewinding say nothing, and on through its compactions. What
// a tool gave back is left out of it, and what the agent said of its own:
// neither is the person's, and either can be written to persuade.
//
// A row counts as the person's words only when Claude Code marks it so:
// typed at the terminal (origin human), or the prompt a program gave it
// (promptSource sdk, `claude -p`'s). A row that marks neither counts
// unless it opens with a tag, as Claude Code's own do.
func readClaudeTalk(path string) (claudeTalk, error) {
	f, err := os.Open(path)
	if err != nil {
		return claudeTalk{}, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil {
		return claudeTalk{}, err
	} else if !st.Mode().IsRegular() || st.Size() > checkTalkMost {
		return claudeTalk{}, errTalkTooLong
	}
	return claudeTalkOf(f)
}

func claudeTalkOf(f io.Reader) (claudeTalk, error) {
	type item struct {
		row  string
		msg  string // the message an action is part of
		id   string // the action's id
		said *claudeWords
		did  *claudeDid
	}
	var (
		items   []item
		parents = map[string]string{}
		msgOf   = map[string]string{} // an assistant row → its message's id
		prompts = map[string]string{} // a row → the prompt it is of
		callMsg = map[string]string{} // an action's id → its message's
		asked   = map[string]bool{}   // the ids of the agent's own questions
		ended   = map[string]string{} // an action's id → "" it ran, didRefused, didStopped
		queued  []string
		sums    = map[string]int{} // a compaction's summary → the items before it
		leaf    string
		version string
	)
	rd := bufio.NewReaderSize(f, 256<<10)
	for {
		line, err := readLine(rd)
		if len(line) > 0 {
			row := claudeRowOf(line)
			switch {
			case row.operation != "":
				queued = row.queue(queued)
			case row.uuid != "":
				if _, held := parents[row.parent]; row.compact && !held {
					// a compaction often names a row that was never written:
					// it was made on the branch in use, the latest row's
					row.parent = leaf
				}
				parents[row.uuid] = row.parent
				if row.side || row.typ != "user" && row.typ != "assistant" && row.typ != "attachment" {
					break
				}
				leaf = row.uuid
				msgOf[row.uuid] = row.msg
				if row.version != "" {
					version = row.version
				}
				if row.prompt != "" {
					prompts[row.uuid] = row.prompt
				}
				if row.summary {
					sums[row.uuid] = len(items)
				}
				for _, w := range row.said {
					// one said in answer to an action goes where the action goes
					msg := ""
					if len(row.ended) > 0 {
						msg = callMsg[row.ended[0].id]
						if w.Asked != "" && !asked[row.ended[0].id] {
							// answers in another tool's result are the
							// tool's, not the person's
							continue
						}
					}
					items = append(items, item{row: row.uuid, msg: msg, said: &w})
				}
				for _, d := range row.did {
					callMsg[d.id] = row.msg
					asked[d.id] = d.tool == "AskUserQuestion"
					items = append(items, item{row: row.uuid, msg: row.msg, id: d.id, did: &claudeDid{Tool: d.tool, Input: d.input}})
				}
				for _, e := range row.ended {
					ended[e.id] = e.how
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return claudeTalk{}, err
		}
	}
	// the rows from the latest back to the first. Actions a message asks
	// for together are a row each, and their results hang off them side by
	// side, so a message is on the branch when any row of it is
	on, onMsg := map[string]bool{}, map[string]bool{}
	for id := leaf; id != "" && !on[id]; {
		parent, held := parents[id]
		if !held {
			return claudeTalk{}, errTalkBroken
		}
		on[id] = true
		if m := msgOf[id]; m != "" {
			onMsg[m] = true
		}
		id = parent
	}
	t := claudeTalk{version: version, prompts: map[string]bool{}}
	for row, p := range prompts {
		if on[row] {
			t.prompts[p] = true
		}
	}
	for _, q := range queued {
		t.waiting = t.waiting || !ownTag(strings.TrimSpace(q))
	}
	first := len(items)
	for row, at := range sums {
		if on[row] {
			first = min(first, at)
			t.before = true
		}
	}
	acting := ""
	for i, it := range items {
		if !on[it.row] && !onMsg[it.msg] {
			continue
		}
		if it.said != nil {
			t.before = t.before && i >= first
			t.said = append(t.said, *it.said)
			continue
		}
		if it.msg != acting {
			acting, t.open = it.msg, nil
		}
		if how, ok := ended[it.id]; ok {
			it.did.Ended = how
			t.did = append(t.did, *it.did)
		} else {
			t.open = append(t.open, it.did.Tool)
		}
	}
	t.fit()
	return t, nil
}

// fit leaves out of t what is over the room it has: of the person's words
// the oldest after the first, of the actions the oldest.
func (t *claudeTalk) fit() {
	all := 0
	for _, w := range t.said {
		all += w.size()
	}
	for all > checkSaidAll && len(t.said) > 2 {
		all -= t.said[1].size()
		t.said = append(t.said[:1:1], t.said[2:]...)
		t.saidLeft++
	}
	all = 0
	for i := len(t.did) - 1; i >= 0; i-- {
		if all += len(t.did[i].Tool) + len(t.did[i].Input); all > checkDidAll {
			t.did, t.didLeft = t.did[i+1:], i+1
			break
		}
	}
}

// readLine is rd's next line whole, however long, without its newline.
func readLine(rd *bufio.Reader) ([]byte, error) {
	line, err := rd.ReadSlice('\n')
	if err != bufio.ErrBufferFull {
		return bytes.TrimSpace(line), err
	}
	whole := bytes.Clone(line)
	for err == bufio.ErrBufferFull {
		line, err = rd.ReadSlice('\n')
		whole = append(whole, line...)
	}
	return bytes.TrimSpace(whole), err
}

// claudeRow is what a check reads of one row of a transcript.
type claudeRow struct {
	typ, uuid, parent string
	prompt, version   string // the prompt it is of; the Claude Code that wrote it
	msg               string // an assistant row's message id
	side              bool   // a helper's own row
	compact, summary  bool   // a compaction's boundary; the summary after it
	operation, queued string // a queue-operation's
	said              []claudeWords
	did               []rowDid
	ended             []rowEnd
}

type rowDid struct{ id, tool, input string }

type rowEnd struct{ id, how string }

// queue is the messages waiting for the agent, q, after row's operation.
func (row claudeRow) queue(q []string) []string {
	switch row.operation {
	case "enqueue":
		return append(q, row.queued)
	case "dequeue":
		if len(q) > 0 {
			return q[1:]
		}
	case "remove":
		if i := slices.Index(q, row.queued); i >= 0 {
			return slices.Delete(q, i, i+1)
		}
	default: // all taken back to the composer
		return nil
	}
	return q
}

func claudeRowOf(line []byte) claudeRow {
	var row claudeRow
	if !bytes.Contains(line, []byte(`"parentUuid"`)) && !bytes.Contains(line, []byte(`"queue-operation"`)) || !jsonread.ValidBytes(line) {
		return row
	}
	var (
		meta                                          bool
		origin, prompt, turn, source, logical         string
		denial, feedback                              string
		message, attachment, toolUse, content, subtyp gjson.Result
	)
	gjson.ParseBytes(line).ForEach(func(k, v gjson.Result) bool {
		switch k.Str {
		case "type":
			row.typ = v.Str
		case "subtype":
			subtyp = v
		case "uuid":
			row.uuid = v.Str
		case "parentUuid":
			row.parent = v.Str
		case "promptId":
			row.prompt = v.Str
		case "version":
			row.version = v.Str
		case "logicalParentUuid":
			logical = v.Str
		case "isSidechain":
			row.side = v.Bool()
		case "isMeta":
			meta = v.Bool()
		case "isCompactSummary":
			row.summary = v.Bool()
		case "origin":
			if origin = v.Get("kind").Str; origin == "" && v.Exists() && v.Type != gjson.Null {
				origin = "unknown"
			}
		case "promptSource":
			prompt = v.Str
		case "turnOrigin":
			turn = v.Str
		case "rowSource":
			source = v.Str
		case "toolDenialKind":
			denial = v.Str
		case "userFeedback":
			feedback = v.Str
		case "message":
			message = v
		case "attachment":
			attachment = v
		case "toolUseResult":
			toolUse = v
		case "operation":
			row.operation = v.Str
		case "content":
			content = v
		}
		return true
	})
	if row.typ != "queue-operation" {
		row.operation = ""
	}
	if row.compact = row.typ == "system" && subtyp.Str == "compact_boundary"; row.compact && row.parent == "" {
		row.parent = logical
	}
	switch row.typ {
	case "queue-operation":
		row.queued = content.Str
	case "attachment":
		// a message typed while the agent worked, as it was given it
		if attachment.Get("type").Str == "queued_command" && attachment.Get("commandMode").Str == "prompt" && attachment.Get("origin.kind").Str == "human" {
			row.say(attachment.Get("prompt"), true)
		}
	case "assistant":
		row.msg = message.Get("id").Str
		message.Get("content").ForEach(func(_, b gjson.Result) bool {
			if b.Get("type").Str == "tool_use" {
				row.did = append(row.did, rowDid{b.Get("id").Str, b.Get("name").Str, cutBytes(tightJSON(b.Get("input").Raw), checkDidOne)})
			}
			return true
		})
	case "user":
		content = message.Get("content")
		result := false
		content.ForEach(func(_, b gjson.Result) bool {
			if b.Get("type").Str != "tool_result" {
				return true
			}
			result = true
			end := rowEnd{id: b.Get("tool_use_id").Str}
			switch denial {
			case "":
			case "user-rejected":
				end.how = didRefused
			default:
				end.how = didStopped
			}
			row.ended = append(row.ended, end)
			return true
		})
		if result {
			if denial == "user-rejected" && strings.TrimSpace(feedback) != "" {
				row.said = append(row.said, claudeWords{Words: cutBytes(strings.TrimSpace(feedback), checkSaidOne)})
			}
			// their answers to the agent's own questions, when it is one of
			// those that ended (claudeTalkOf)
			toolUse.Get("answers").ForEach(func(q, a gjson.Result) bool {
				if q.Str != "" && a.String() != "" {
					row.said = append(row.said, claudeWords{Asked: cutBytes(q.Str, checkSaidOne), Answer: cutBytes(a.String(), checkSaidOne)})
				}
				return true
			})
			return row
		}
		if meta || row.summary || source == "harness" {
			return row
		}
		switch {
		case origin == "human":
			row.say(content, true)
		case origin != "" || turn != "" && turn != "sdk" && turn != "human":
			// another agent's, a channel's, a scheduled turn's
		case prompt == "sdk" || prompt == "typed":
			row.say(content, true)
		case prompt == "":
			row.say(content, false)
		}
	}
	return row
}

// say adds a message's text to what the person said. Unless Claude Code
// marked it as theirs, one that opens with a tag is left out.
func (row *claudeRow) say(content gjson.Result, marked bool) {
	add := func(s string) {
		s, pasted := withoutPasted(strings.TrimSpace(s))
		if name, args, ok := typedCommand(s); ok {
			s = strings.TrimSpace(name + " " + args)
		} else if ownTag(s) || !marked && strings.HasPrefix(s, "<") {
			return
		}
		if s != "" || pasted != "" {
			row.said = append(row.said, claudeWords{Words: cutBytes(s, checkSaidOne), Pasted: cutBytes(pasted, checkSaidOne)})
		}
	}
	if content.Type == gjson.String {
		add(content.Str)
		return
	}
	content.ForEach(func(_, b gjson.Result) bool {
		if b.Get("type").Str == "text" {
			add(b.Get("text").Str)
		}
		return true
	})
}

// withoutPasted parts what the person typed from what they pasted, which
// Claude Code puts between <pasted_content id="…"> and a closing tag that
// repeats the id, so pasted text can't end it early.
func withoutPasted(s string) (typed, pasted string) {
	const open = `<pasted_content id="`
	var t, p strings.Builder
	for {
		before, rest, ok := strings.Cut(s, open)
		t.WriteString(before)
		if !ok {
			return strings.TrimSpace(t.String()), strings.TrimSpace(p.String())
		}
		id, rest, _ := strings.Cut(rest, `">`)
		in, after, _ := strings.Cut(rest, `</pasted_content id="`+id+`">`)
		t.WriteString("[pasted]")
		p.WriteString(in)
		s = after
	}
}

// ownTag says a message's text is Claude Code's own or an editor's, put
// beside or in place of what the person typed.
func ownTag(s string) bool {
	for _, p := range []string{"<system-reminder>", "<local-command-", "<bash-", "<command-", "<task-notification", "<teammate-message", "<channel", "<ide_", "[Request interrupted by user", "Caveat: The messages below were generated"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// typedCommand reads the row a slash command the person typed leaves:
// /name, and what they typed after it.
func typedCommand(s string) (name, args string, ok bool) {
	if !strings.HasPrefix(s, "<command-name>") && !strings.HasPrefix(s, "<command-message>") {
		return "", "", false
	}
	in := func(tag string) string {
		_, rest, _ := strings.Cut(s, "<"+tag+">")
		v, _, _ := strings.Cut(rest, "</"+tag+">")
		return strings.TrimSpace(v)
	}
	if name = in("command-name"); name == "" {
		return "", "", false
	}
	return "/" + strings.TrimPrefix(name, "/"), in("command-args"), true
}

// cutBytes is s in at most about n bytes, its middle left out and said so.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	a, b := n*2/3, len(s)-n/3
	for a > 0 && !utf8.RuneStart(s[a]) {
		a--
	}
	for b < len(s) && !utf8.RuneStart(s[b]) {
		b++
	}
	return s[:a] + " […] " + s[b:]
}

// tightJSON is raw without the spaces between its parts.
func tightJSON(raw string) string {
	if raw == "" {
		return "{}"
	}
	return gjson.Parse(raw).Get("@ugly").Raw
}
