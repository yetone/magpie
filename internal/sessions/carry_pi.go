package sessions

// Carrying a conversation over from and to Pi and oh-my-pi (@Crayon_CN on
// X: every agent, both ways).
//
// Read: the branch the session is on, as Pi builds what it sends its model
// (buildContextEntries in Pi 1.7's session-manager.js, which omp 19's
// session-context.ts follows): from the last entry written back through
// each entry's parent; after a compaction, its summary in Pi's own words
// (COMPACTION_SUMMARY_PREFIX), then the entries it kept and what came after;
// a branch_summary in Pi's words too; a context_edit's replacement for the
// entry it edits. A user's words and images, the assistant's text and each
// toolCall with its toolResult; Pi's and omp's "bash" carried as a shell
// command. A `!command` the user ran (bashExecution) is what Pi tells the
// model of it. Reasoning, system and extension (custom_message) messages
// aren't carried.
//
// Written: a new session file where the agent keeps the folder's:
//   - Pi: <Pi dir>/sessions/--<cwd, / \ : as ->--/ (or the one folder the
//     user keeps them in), <time>_<uuid v7>.jsonl: the version-3 header,
//     then a message entry per line, each naming the one before it. The
//     assistant's lines say "<synthetic>" with no usage, so nothing counts
//     as spent; a model_change last names the model Pi's settings have
//     (the folder's .pi/settings.json, else its own), which Pi goes on
//     with, so it has no model of the carried lines to restore.
//   - omp: <omp sessions>/<the folder as omp names it>/, the same file
//     behind omp's 256-byte title line, and a header with the title. omp
//     passes over "<synthetic>" when it looks for a session's model, so it
//     goes on with its own default.
// A shell command is the agent's bash call and result; any other call is
// the words the agent said.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/tidwall/jsonc"

	"github.com/yetone/magpie/internal/appdir"
)

// Pi's words for a summary it gives its model (Pi 1.7 core/messages.js).
const (
	piCompactionPrefix = "The conversation history before this point was compacted into the following summary:\n\n<summary>\n"
	piCompactionSuffix = "\n</summary>"
	piBranchPrefix     = "The following is a summary of a branch that this conversation came back from:\n\n<summary>\n"
	piBranchSuffix     = "</summary>"
)

// ---- reading Pi and omp

type piCarryEntry struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	ParentID  string          `json:"parentId"`
	Timestamp string          `json:"timestamp"`
	Summary   string          `json:"summary"`          // compaction, branch_summary
	FirstKept string          `json:"firstKeptEntryId"` // compaction
	TargetID  string          `json:"targetId"`         // context_edit
	Replace   json.RawMessage `json:"replacement"`      // context_edit
	Message   *piCarryMessage `json:"message"`
}

type piCarryMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	ToolCallID string          `json:"toolCallId"`
	IsError    bool            `json:"isError"`
	// a bashExecution's: the user's `!command`
	Command            string `json:"command"`
	Output             string `json:"output"`
	ExitCode           *int   `json:"exitCode"`
	Cancelled          bool   `json:"cancelled"`
	Truncated          bool   `json:"truncated"`
	ExcludeFromContext bool   `json:"excludeFromContext"`
}

type piCarryBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Data      string          `json:"data"`
	MimeType  string          `json:"mimeType"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// piCarryItems reads the branch a Pi or omp session is on.
func piCarryItems(path string) ([]carryItem, error) {
	byID := map[string]*piCarryEntry{}
	leaf := ""
	err := eachLine(path, func(b []byte) {
		var e piCarryEntry
		if json.Unmarshal(b, &e) != nil || e.ID == "" || e.Type == "session" || e.Type == "title" {
			return
		}
		byID[e.ID], leaf = &e, e.ID
	})
	if err != nil {
		return nil, err
	}
	var branch []*piCarryEntry
	for id, n := leaf, 0; id != "" && n <= len(byID); n++ {
		e, ok := byID[id]
		if !ok {
			break
		}
		branch = append(branch, e)
		id = e.ParentID
	}
	for i, j := 0, len(branch)-1; i < j; i, j = i+1, j-1 {
		branch[i], branch[j] = branch[j], branch[i]
	}
	context := branch
	last := -1
	for i, e := range branch {
		if e.Type == "compaction" {
			last = i
		}
	}
	if last >= 0 {
		c := branch[last]
		context = []*piCarryEntry{c}
		kept := false
		for _, e := range branch[:last] {
			if e.ID == c.FirstKept {
				kept = true
			}
			if kept && !(e.Message != nil && e.Type == "message" && e.Message.Role == "system") {
				context = append(context, e)
			}
		}
		context = append(context, branch[last+1:]...)
	}
	edits := map[string]json.RawMessage{}
	for _, e := range context {
		if e.Type == "context_edit" && e.TargetID != "" {
			edits[e.TargetID] = e.Replace
		}
	}
	var items []carryItem
	for i, e := range context {
		at, _ := time.Parse(time.RFC3339Nano, e.Timestamp)
		switch e.Type {
		case "compaction":
			// an older one kept among the entries is not said again
			if i == 0 && e.Summary != "" {
				items = append(items, carryItem{Kind: "user", Text: piCompactionPrefix + e.Summary + piCompactionSuffix, Time: at})
			}
		case "branch_summary":
			if e.Summary != "" {
				items = append(items, carryItem{Kind: "user", Text: piBranchPrefix + e.Summary + piBranchSuffix, Time: at})
			}
		case "message":
			if e.Message == nil {
				continue
			}
			m := *e.Message
			if r, ok := edits[e.ID]; ok {
				if len(r) == 0 || string(r) == "null" {
					continue
				}
				var rep struct {
					Content json.RawMessage `json:"content"`
				}
				if json.Unmarshal(r, &rep) == nil && len(rep.Content) > 0 {
					m.Content = rep.Content
				}
			}
			items = append(items, piMessageItems(m, at)...)
		}
	}
	return items, nil
}

// piMessageItems are what a message said.
func piMessageItems(m piCarryMessage, at time.Time) []carryItem {
	switch m.Role {
	case "user":
		var s string
		if json.Unmarshal(m.Content, &s) == nil {
			if strings.TrimSpace(s) == "" {
				return nil
			}
			return []carryItem{{Kind: "user", Text: s, Time: at}}
		}
		var blocks []piCarryBlock
		json.Unmarshal(m.Content, &blocks)
		it := carryItem{Kind: "user", Time: at}
		var texts []string
		for _, b := range blocks {
			switch b.Type {
			case "text":
				texts = append(texts, b.Text)
			case "image":
				if b.Data != "" && b.MimeType != "" {
					it.Images = append(it.Images, "data:"+b.MimeType+";base64,"+b.Data)
				}
			}
		}
		it.Text = strings.Join(texts, "\n")
		if strings.TrimSpace(it.Text) == "" && len(it.Images) == 0 {
			return nil
		}
		return []carryItem{it}
	case "assistant":
		var s string
		if json.Unmarshal(m.Content, &s) == nil {
			if strings.TrimSpace(s) == "" {
				return nil
			}
			return []carryItem{{Kind: "assistant", Text: s, Time: at}}
		}
		var blocks []piCarryBlock
		json.Unmarshal(m.Content, &blocks)
		var out []carryItem
		for _, b := range blocks {
			switch b.Type {
			case "text":
				if strings.TrimSpace(b.Text) != "" {
					out = append(out, carryItem{Kind: "assistant", Text: b.Text, Time: at})
				}
			case "toolCall":
				it := carryItem{Kind: "call", Name: b.Name, ID: b.ID, Input: pretty(b.Arguments), Time: at}
				if b.Name == "bash" {
					var a struct {
						Command string `json:"command"`
					}
					if json.Unmarshal(b.Arguments, &a) == nil {
						it.Shell = a.Command
					}
				}
				out = append(out, it)
			}
		}
		return out
	case "toolResult":
		return []carryItem{{Kind: "result", ID: m.ToolCallID, Text: resultText(m.Content), IsError: m.IsError, Time: at}}
	case "bashExecution":
		if m.ExcludeFromContext {
			return nil
		}
		// as Pi's bashExecutionToText tells the model
		text := "Ran `" + m.Command + "`\n"
		if m.Output != "" {
			text += "```\n" + m.Output + "\n```"
		} else {
			text += "(no output)"
		}
		if m.Cancelled {
			text += "\n\n(command cancelled)"
		} else if m.ExitCode != nil && *m.ExitCode != 0 {
			text += "\n\nCommand exited with code " + strconv.Itoa(*m.ExitCode)
		}
		if m.Truncated {
			text += "\n\n[Output truncated]"
		}
		return []carryItem{{Kind: "user", Text: text, Time: at}}
	}
	return nil
}

// ---- writing Pi and omp

// piLines are items as Pi's (and omp's) message entries, each naming the
// one before it, after the entry parent; and the id of the last.
func piLines(cwd, parent string, items []carryItem, now time.Time, id func() string) ([][]byte, string) {
	var lines [][]byte
	entry := func(at time.Time, message ord) {
		e := id()
		lines = append(lines, jsonLine(o("type", "message", "id", e, "parentId", nilIfEmpty(parent),
			"timestamp", carryStamp(at, now), "message", message)))
		parent = e
	}
	ms := func(at time.Time) int64 {
		if at.IsZero() {
			at = now
		}
		return at.UnixMilli()
	}
	var said []any // the assistant's message while it goes on
	var saidAt time.Time
	flush := func(stop string) {
		if len(said) == 0 {
			return
		}
		entry(saidAt, o("role", "assistant", "content", said, "api", "carried", "provider", "carried", "model", "<synthetic>",
			"usage", o("input", 0, "output", 0, "cacheRead", 0, "cacheWrite", 0, "totalTokens", 0,
				"cost", o("input", 0, "output", 0, "cacheRead", 0, "cacheWrite", 0, "total", 0)),
			"stopReason", stop, "timestamp", ms(saidAt)))
		said = nil
	}
	say := func(at time.Time, block ord) {
		if len(said) == 0 {
			saidAt = at
		}
		said = append(said, block)
	}
	for _, it := range items {
		switch it.Kind {
		case "user":
			flush("stop")
			content := []any{}
			if it.Text != "" {
				content = append(content, o("type", "text", "text", it.Text))
			}
			for _, img := range it.Images {
				if mt, data, ok := splitDataURL(img); ok {
					content = append(content, o("type", "image", "data", data, "mimeType", mt))
				}
			}
			entry(it.Time, o("role", "user", "content", content, "timestamp", ms(it.Time)))
		case "assistant":
			say(it.Time, o("type", "text", "text", it.Text))
		case "call":
			if it.Shell == "" {
				say(it.Time, o("type", "text", "text", it.note()))
				continue
			}
			command := it.Shell
			if it.Workdir != "" && it.Workdir != cwd {
				command = "cd " + shellQuote(it.Workdir) + " && " + command
			}
			callID := "call_" + randHex(12)
			say(it.Time, o("type", "toolCall", "id", callID, "name", "bash", "arguments", o("command", command)))
			flush("toolUse")
			out := it.Result
			if !it.Done {
				out = "[no output was recorded]"
			}
			entry(it.Time, o("role", "toolResult", "toolCallId", callID, "toolName", "bash",
				"content", []any{o("type", "text", "text", out)}, "isError", it.IsError, "timestamp", ms(it.Time)))
		}
	}
	flush("stop")
	return lines, parent
}

// piEntryIDs mints entry ids as Pi and omp do: 8 hex digits, none twice.
func piEntryIDs() func() string {
	seen := map[string]bool{}
	return func() string {
		for {
			e := randHex(4)
			if !seen[e] {
				seen[e] = true
				return e
			}
		}
	}
}

// piFileName is a session file's name, <time>_<id>.jsonl, the time as Pi
// writes it (an ISO time, : and . as -).
func piFileName(now time.Time, id string) string {
	return strings.NewReplacer(":", "-", ".", "-").Replace(carryStamp(now, now)) + "_" + id + ".jsonl"
}

// piFolderName is Pi's folder of a working directory's sessions
// (getDefaultSessionDirPath): --<the path, its leading / gone, / \ and :
// as ->--.
func piFolderName(cwd string) string {
	p := cwd
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) {
		p = p[1:]
	}
	return "--" + strings.NewReplacer("/", "-", `\`, "-", ":", "-").Replace(p) + "--"
}

// piModelChoice is the model Pi's settings go on with: the folder's
// .pi/settings.json's, else Pi's own; "" for none.
func piModelChoice(cwd string) (provider, model string) {
	for _, p := range []string{filepath.Join(cwd, ".pi", "settings.json"), filepath.Join(PiDir(), "settings.json")} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var s struct {
			Provider string `json:"defaultProvider"`
			Model    string `json:"defaultModel"`
		}
		if json.Unmarshal(jsonc.ToJSON(b), &s) != nil {
			continue
		}
		if provider == "" {
			provider = s.Provider
		}
		if model == "" {
			model = s.Model
		}
		if provider != "" && model != "" {
			return provider, model
		}
	}
	return "", ""
}

// writePiCarry writes items as a new Pi session of the folder cwd.
func writePiCarry(cwd string, items []carryItem, now time.Time) (CarryResult, error) {
	u, err := uuid.NewV7()
	if err != nil {
		return CarryResult{}, err
	}
	sid := u.String()
	dir := piSessionDir()
	if dir == "" {
		dir = filepath.Join(PiDir(), "sessions", piFolderName(cwd))
	}
	path := filepath.Join(dir, piFileName(now, sid))
	id := piEntryIDs()
	lines := [][]byte{jsonLine(o("type", "session", "version", 3, "id", sid, "timestamp", carryStamp(now, now), "cwd", cwd))}
	more, last := piLines(cwd, "", items, now, id)
	lines = append(lines, more...)
	if provider, model := piModelChoice(cwd); provider != "" && model != "" {
		lines = append(lines, jsonLine(o("type", "model_change", "id", id(), "parentId", nilIfEmpty(last),
			"timestamp", carryStamp(now, now), "provider", provider, "modelId", model)))
	}
	if err := writeNew(path, lines); err != nil {
		return CarryResult{}, err
	}
	return CarryResult{Agent: "pi", ID: sid, Path: path}, nil
}

// ompTitleSlot is omp's first line: the title in a line of 256 bytes
// (newline included), padded with spaces, so omp can rewrite it in place
// (session-title-slot.ts).
func ompTitleSlot(title, updatedAt string) ([]byte, error) {
	const slot = 256
	line := func(t, pad string) []byte {
		return jsonLine(o("type", "title", "v", 1, "title", t, "source", "auto", "updatedAt", updatedAt, "pad", pad))
	}
	for len(line(title, ""))+1 > slot && title != "" {
		_, n := utf8.DecodeLastRuneInString(title)
		title = title[:len(title)-n]
	}
	b := line(title, "")
	if len(b)+1 > slot {
		return nil, errors.New("omp's title line doesn't fit")
	}
	return line(title, strings.Repeat(" ", slot-1-len(b))), nil
}

// ompSessionsRoot is the folder omp keeps a new session of the default
// profile in: $XDG_DATA_HOME/omp/sessions once omp has moved its data there
// (Linux and macOS), else its agent folder's sessions/.
func ompSessionsRoot() string {
	if d := appdir.Getenv("XDG_DATA_HOME"); d != "" && runtime.GOOS != "windows" && dirOK(filepath.Join(d, "omp")) {
		return filepath.Join(d, "omp", "sessions")
	}
	return filepath.Join(OmpDir(), "sessions")
}

// ompFolderName is omp's folder of a working directory's sessions
// (getDefaultSessionDirName in omp's session-paths.ts): in the temp folder
// -tmp-<the rest>, in the home folder -<the rest>, else Pi's name; / \ and
// : as -, symbolic links followed.
func ompFolderName(cwd string) string {
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return p
	}
	c := real(cwd)
	under := func(root string) (string, bool) {
		rel, err := filepath.Rel(real(root), c)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return "", false
		}
		if rel == "." {
			rel = ""
		}
		return strings.NewReplacer("/", "-", `\`, "-", ":", "-").Replace(rel), true
	}
	if rel, ok := under(os.TempDir()); ok {
		if rel == "" {
			return "-tmp"
		}
		return "-tmp-" + rel
	}
	if home, err := os.UserHomeDir(); err == nil {
		if rel, ok := under(home); ok {
			return "-" + rel
		}
	}
	return piFolderName(cwd)
}

// writeOmpCarry writes items as a new omp session of the folder cwd.
func writeOmpCarry(cwd, title string, items []carryItem, now time.Time) (CarryResult, error) {
	u, err := uuid.NewV7()
	if err != nil {
		return CarryResult{}, err
	}
	sid := u.String()
	path := filepath.Join(ompSessionsRoot(), ompFolderName(cwd), piFileName(now, sid))
	stamp := carryStamp(now, now)
	slot, err := ompTitleSlot(title, stamp)
	if err != nil {
		return CarryResult{}, err
	}
	header := o("type", "session", "version", 3, "id", sid, "timestamp", stamp, "cwd", cwd)
	if title != "" {
		header = append(header, o("title", title, "titleSource", "auto")...)
	}
	lines := [][]byte{slot, jsonLine(header)}
	more, _ := piLines(cwd, "", items, now, piEntryIDs())
	lines = append(lines, more...)
	if err := writeNew(path, lines); err != nil {
		return CarryResult{}, err
	}
	return CarryResult{Agent: "omp", ID: sid, Path: path}, nil
}
