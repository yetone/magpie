package sessions

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/lazyre"
)

// Claude Code writes one line per event: the prompts as "user" lines, each
// block of a reply as an "assistant" line carrying the whole message's
// usage (so a message's later blocks repeat it), and titles of its own.

type ccLine struct {
	Type        string `json:"type"`
	IsMeta      bool   `json:"isMeta"`
	IsSidechain bool   `json:"isSidechain"`
	Cwd         string `json:"cwd"`
	SessionID   string `json:"sessionId"`
	UUID        string `json:"uuid"`
	RequestID   ccStr  `json:"requestId"`
	AITitle     string `json:"aiTitle"`
	CustomTitle string `json:"customTitle"`
	Summary     string `json:"summary"`
	Entrypoint  string `json:"entrypoint"`
	Message     struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
		Usage   *struct {
			Input      int              `json:"input_tokens"`
			Output     int              `json:"output_tokens"`
			CacheRead  int              `json:"cache_read_input_tokens"`
			CacheWrite int              `json:"cache_creation_input_tokens"`
			Creation   *ccCacheCreation `json:"cache_creation"`
		} `json:"usage"`
	} `json:"message"`
	// a compaction's summary, the first message of what follows it
	IsCompactSummary bool `json:"isCompactSummary"`
}

var (
	ccAssistant = []byte(`"type":"assistant"`)
	ccUser      = []byte(`"type":"user"`)
	ccTitle     = []byte(`"type":"ai-title"`)
	ccCustom    = []byte(`"type":"custom-title"`)
	ccSummary   = []byte(`"type":"summary"`)
	ccCwd       = []byte(`"cwd":"`)
	ccEntry     = []byte(`"entrypoint":"`)
	ccFork      = []byte(`"fork-context-ref"`)
)

var (
	ccMessage = []byte(`"message":{`)
	ccAttach  = []byte(`"attachment":{`)
	ccRole    = []byte(`"role":"`)
	ccModel   = []byte(`"model":"`)
	ccID      = []byte(`"id":"`)
	ccUsage   = []byte(`"usage":{`)
	ccSession = []byte(`"sessionId":"`)
	ccTop     = []byte(`{"type":"`)
)

// claudeLine reads a line, telling from its first bytes what it is: most of
// a long session is tool results and attachments, read for their time
// alone, and a reply's usage is decoded without its content.
func claudeLine(s *state, b []byte, main bool) {
	h := b[:min(len(b), 1024)]
	if bytes.HasPrefix(h, ccTop) {
		// a line of Claude Code's own: a title, a summary, a mode…
		switch string(typeAfterBytes(h, ccTop)) {
		case "user", "assistant":
			// a message laid out type first
		case "ai-title", "custom-title", "summary":
			claudeFull(s, b, main)
			return
		case "relocated":
			ccRelocated(s, b, main)
			return
		case "fork-context-ref":
			// a fork subagent's file: the reply before its first prompt
			// is its parent's, copied
			s.own().ForkHead = true
			s.saw(tsAt(b, true), main)
			return
		default:
			s.saw(tsAt(b, true), main)
			return
		}
	}
	m, a := bytes.Index(h, ccMessage), bytes.Index(h, ccAttach)
	if a >= 0 && (m < 0 || a < m) {
		s.saw(tsAt(b, true), main)
		ccWhere(s, b)
		return
	}
	if m < 0 {
		claudeFull(s, b, main)
		return
	}
	// Claude Code's own order: a reply opens with its model and id, a
	// prompt with its role; a message written another way is read whole
	msg := h[m+len(ccMessage):]
	switch {
	case bytes.HasPrefix(msg, ccModel) && string(typeAfterBytes(msg, ccRole)) == "assistant":
		wantLink := main && !bytes.Contains(h, ccSidechain)
		if o, ok := scanClaudeOuter(b, s.Cwd == "", s.ID == "", wantLink, !s.more().ForkHead); ok {
			at := o.ts
			if !o.hasTS {
				at = tsAt(b, true)
			}
			s.saw(at, main)
			if s.Cwd == "" && o.cwd != "" {
				s.Cwd = o.cwd
				s.Entry = o.entry
			}
			if s.ID == "" && o.sessionID != "" {
				s.ID = o.sessionID
			}
			if wantLink && o.uuid != "" {
				s.link(o.uuid)
			}
			if !s.more().ForkHead {
				ccReplyReq(s, at, msg, b, o.reqID, main)
			}
		} else {
			at := tsAt(b, true)
			s.saw(at, main)
			ccWhere(s, b)
			ccLink(s, h, b, main)
			if !s.more().ForkHead {
				ccReply(s, at, msg, b, main)
			}
		}
	case bytes.HasPrefix(msg, ccRole) && string(typeAfterBytes(msg, ccRole)) == "user":
		if s.more().ForkHead {
			s.own().ForkHead = false
		}
		if (main || !s.only().TaskRead) && !ccToolResult(msg) {
			// a prompt, or something Claude Code put in: read whole
			claudeFull(s, b, main)
			return
		}
		wantLink := main && !bytes.Contains(h, ccSidechain)
		if o, ok := scanClaudeOuter(b, s.Cwd == "", s.ID == "", wantLink, false); ok {
			at := o.ts
			if !o.hasTS {
				at = tsAt(b, true)
			}
			s.saw(at, main)
			if s.Cwd == "" && o.cwd != "" {
				s.Cwd = o.cwd
				s.Entry = o.entry
			}
			if s.ID == "" && o.sessionID != "" {
				s.ID = o.sessionID
			}
			if wantLink && o.uuid != "" {
				s.link(o.uuid)
			}
		} else {
			s.saw(tsAt(b, true), main)
			ccWhere(s, b)
			ccLink(s, h, b, main)
		}
	default:
		claudeFull(s, b, main)
	}
}

var ccSidechain = []byte(`"isSidechain":true`)

// ccLink notes a message of the file's own conversation by its uuid, the
// first as Root and the last as Leaf. Claude Code copies a conversation
// into a new file under the same uuids when it forks one (--fork-session,
// /branch) or moves it to a background session, so a file whose Leaf
// another file holds is a copy of that one's conversation (ccCopies). The
// uuid is the line's own: a tool's input or result can hold one too.
func ccLink(s *state, h, b []byte, main bool) {
	if !main || bytes.Contains(h, ccSidechain) {
		return
	}
	if u := gjson.GetBytes(b, "uuid"); u.Type == gjson.String {
		s.link(u.String())
	}
}

// link notes uuid as the file's latest message. Only a uuid as Claude
// Code makes them, random, tells a copy: a file whose writer numbers its
// messages, or names them "u" as tests do, shares them with every other.
func (s *state) link(uuid string) {
	if !ccRandomUUID(uuid) {
		return
	}
	if s.more().Root == "" {
		s.own().Root = uuid
	}
	s.own().Leaf = uuid
}

// ccRandomUUID reports whether u is a version 4 uuid, as Claude Code's
// message uuids are.
func ccRandomUUID(u string) bool {
	if len(u) != 36 || u[14] != '4' {
		return false
	}
	for i := 0; i < 36; i++ {
		c := u[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
				return false
			}
		}
	}
	return true
}

// ccWhere takes the session's folder and id from the end of a line, while
// they are not known, and the entrypoint from the line the folder was
// found in: each line names both, and a file of an older Claude Code that
// names no entrypoint isn't searched for one on every line.
func ccWhere(s *state, b []byte) {
	if s.Cwd == "" {
		s.Cwd = strAt(b, ccCwd)
		if s.Cwd != "" {
			s.Entry = strAt(b, ccEntry)
		}
	}
	if s.ID == "" {
		s.ID = strAt(b, ccSession)
	}
}

var ccRelocatedCwd = []byte(`"relocatedCwd":"`)

// ccRelocated reads the line Claude Code's /cd adds when it moves a session
// to another folder: it moves the file into that folder's project and
// writes {"type":"relocated","relocatedCwd":…}, while the lines before keep
// the old cwd. The session is then the new folder's, the last move's.
func ccRelocated(s *state, b []byte, main bool) {
	s.saw(tsAt(b, true), main)
	if !main {
		return
	}
	if c := strAt(b, ccRelocatedCwd); c != "" {
		s.Cwd = c
	}
}

// ccStale reports whether a Claude Code session's kept parse was made by a
// magpie that didn't read /cd's relocated lines, and the folder it names is
// not the project the file is in: the session was moved with /cd, and its
// parse names the folder it left. Read again once, the parse is current.
// The same for a subagent's parse made before its task was kept.
func ccStale(f file, s *state) bool {
	if f.agent == "claude" && !f.main && s != nil && !s.only().TaskRead && SubagentOf(f.path) != "" {
		// a subagent's parse from before its task and meta were kept with
		// it: read again once, so a start no longer opens each of them
		return true
	}
	if f.agent != "claude" || !f.main || s == nil || s.CdRead || s.Cwd == "" {
		return false
	}
	return !ccInProject(filepath.Base(filepath.Dir(f.path)), s.Cwd)
}

// ccInProject reports whether dir is the name Claude Code gives cwd's
// project folder: cwd with each UTF-16 unit not a letter or digit as "-",
// past 200 of them cut and a hash added.
func ccInProject(dir, cwd string) bool {
	n := claudeSlug(cwd)
	if len(n) <= 200 {
		return dir == n
	}
	return strings.HasPrefix(dir, n[:200]+"-")
}

// strAt is the string after the last key in b.
func strAt(b, key []byte) string {
	i := lastIndex(b, key)
	if i < 0 {
		return ""
	}
	rest := b[i+len(key)-1:]
	for j := 1; j < len(rest); j++ {
		switch rest[j] {
		case '\\':
			j++
		case '"':
			var v string
			if json.Unmarshal(rest[:j+1], &v) != nil {
				return ""
			}
			return v
		}
	}
	return ""
}

var (
	ccContent = []byte(`"content":`)
	ccResult1 = []byte(`[{"tool_use_id"`)
	ccResult2 = []byte(`[{"type":"tool_result"`)
	ccToolUse = []byte(`{"type":"tool_use"`)
)

// ccToolResult tells a user message that is a tool's result from its head.
func ccToolResult(msg []byte) bool {
	i := bytes.Index(msg, ccContent)
	if i < 0 {
		return false
	}
	c := msg[i+len(ccContent):]
	return bytes.HasPrefix(c, ccResult1) || bytes.HasPrefix(c, ccResult2)
}

// ccTools finds Claude Code's tool blocks (type first) and decodes their
// identity without retaining their arguments. Advancing over the whole block
// also prevents a nested tool-shaped object in its input from being counted.
func ccTools(s *state, m *claudeContribution, at time.Time, b []byte) {
	for rest := b; ; {
		i := bytes.Index(rest, ccToolUse)
		if i < 0 {
			return
		}
		var tool struct {
			ID, Name string
			Input    struct {
				Skill    any
				FilePath string `json:"file_path"`
			}
		}
		end := objectEnd(rest[i:])
		if end < 0 || json.Unmarshal(rest[i:i+end], &tool) != nil {
			return
		}
		rest = rest[i+end:]
		skill, _ := tool.Input.Skill.(string)
		if tool.Name != "Skill" {
			skill = ""
		}
		if tool.Name == "Read" {
			skill = routedSkill(tool.Input.FilePath)
		}
		ccTool(s, m, at, tool.ID, tool.Name, skill)
	}
}

// objectEnd is the length of the JSON object b starts with, or -1 when
// it doesn't close. It only matches brackets outside strings; the object
// is checked when it is decoded. A json.Decoder over the rest of the line
// copied all of it, for each tool block and each usage: the most a cold
// start allocated (1.6 GB of 11.6 GB in its first 2 minutes).
func objectEnd(b []byte) int {
	if len(b) == 0 || b[0] != '{' {
		return -1
	}
	depth, in := 0, false
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case in:
			if c == '\\' {
				i++
			} else if c == '"' {
				in = false
			}
		case c == '"':
			in = true
		case c == '{' || c == '[':
			depth++
		case c == '}' || c == ']':
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

// ccReply counts a reply's usage: its model and id lead the message, its
// usage follows the content.
type ccOuter struct {
	ts        time.Time
	hasTS     bool
	cwd       string
	entry     string
	sessionID string
	uuid      string
	reqID     string
}

func skipCCSpace(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\r' || b[i] == '\n') {
		i++
	}
	return i
}

func skipCCString(b []byte, i int) (int, bool) {
	i++
	for i < len(b) {
		j := bytes.IndexByte(b[i:], '"')
		if j < 0 {
			return 0, false
		}
		i += j
		bs := 0
		for k := i - 1; k >= 0 && b[k] == '\\'; k-- {
			bs++
		}
		i++
		if bs%2 == 0 {
			return i, true
		}
	}
	return 0, false
}

func skipCCValue(b []byte, i int) (int, bool) {
	if i >= len(b) {
		return 0, false
	}
	switch b[i] {
	case '"':
		return skipCCString(b, i)
	case '{', '[':
		depth := 0
		for i < len(b) {
			switch b[i] {
			case '"':
				var ok bool
				i, ok = skipCCString(b, i)
				if !ok {
					return 0, false
				}
				continue
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return i + 1, true
				}
			}
			i++
		}
		return 0, false
	default:
		start := i
		for i < len(b) {
			c := b[i]
			if c == ',' || c == '}' || c == ']' || c == ' ' || c == '\t' || c == '\r' || c == '\n' {
				break
			}
			i++
		}
		return i, i > start
	}
}

func decodeCCString(raw []byte) string {
	if len(raw) <= 2 {
		return ""
	}
	inner := raw[1 : len(raw)-1]
	if bytes.IndexByte(inner, '\\') < 0 {
		return string(inner)
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// scanClaudeOuter reads a Claude Code JSONL entry's top-level timestamp,
// cwd/entrypoint/sessionId, uuid and requestId in a single SIMD string-skipping
// pass so large message payloads are not rescanned for each absent key.
func scanClaudeOuter(b []byte, wantCwd, wantID, wantUUID, wantReqID bool) (ccOuter, bool) {
	var o ccOuter
	i := skipCCSpace(b, 0)
	if i >= len(b) || b[i] != '{' {
		return o, false
	}
	i = skipCCSpace(b, i+1)
	if i < len(b) && b[i] == '}' {
		return o, true
	}
	var tsRaw, cwdRaw, entryRaw, idRaw, uuidRaw, reqRaw []byte
	sawUUID, sawReq := false, false
	for {
		if i >= len(b) || b[i] != '"' {
			return o, false
		}
		kEnd, ok := skipCCString(b, i)
		if !ok {
			return o, false
		}
		key := b[i+1 : kEnd-1]
		if bytes.IndexByte(key, '\\') >= 0 {
			return o, false
		}
		i = skipCCSpace(b, kEnd)
		if i >= len(b) || b[i] != ':' {
			return o, false
		}
		vStart := skipCCSpace(b, i+1)
		vEnd, ok := skipCCValue(b, vStart)
		if !ok {
			return o, false
		}
		isStr := b[vStart] == '"'
		switch string(key) {
		case "timestamp":
			if isStr {
				tsRaw = b[vStart:vEnd]
			}
		case "cwd":
			if wantCwd && isStr {
				cwdRaw = b[vStart:vEnd]
			}
		case "entrypoint":
			if wantCwd && isStr {
				entryRaw = b[vStart:vEnd]
			}
		case "sessionId":
			if wantID && isStr {
				idRaw = b[vStart:vEnd]
			}
		case "uuid":
			if wantUUID && !sawUUID {
				sawUUID = true
				if isStr {
					uuidRaw = b[vStart:vEnd]
				}
			}
		case "requestId":
			if wantReqID && !sawReq {
				sawReq = true
				if isStr {
					reqRaw = b[vStart:vEnd]
				}
			}
		}
		i = skipCCSpace(b, vEnd)
		if i < len(b) && b[i] == ',' {
			i = skipCCSpace(b, i+1)
			continue
		}
		if i < len(b) && b[i] == '}' {
			if skipCCSpace(b, i+1) != len(b) {
				return o, false
			}
			break
		}
		return o, false
	}
	if len(tsRaw) > 2 && len(tsRaw)-2 <= 40 && bytes.IndexByte(tsRaw[1:len(tsRaw)-1], '\\') < 0 {
		o.hasTS = true
		o.ts, _ = time.Parse(time.RFC3339Nano, string(tsRaw[1:len(tsRaw)-1]))
	}
	if len(cwdRaw) > 2 {
		o.cwd = decodeCCString(cwdRaw)
		if o.cwd != "" && len(entryRaw) > 2 {
			o.entry = decodeCCString(entryRaw)
		}
	}
	if len(idRaw) > 2 {
		o.sessionID = decodeCCString(idRaw)
	}
	if len(uuidRaw) == 38 && uuidRaw[15] == '4' && bytes.IndexByte(uuidRaw[1:37], '\\') < 0 {
		if ccRandomUUID(string(uuidRaw[1:37])) {
			o.uuid = string(uuidRaw[1:37])
		}
	} else if len(uuidRaw) > 2 && bytes.IndexByte(uuidRaw[1:len(uuidRaw)-1], '\\') >= 0 {
		o.uuid = decodeCCString(uuidRaw)
	}
	if len(reqRaw) > 2 {
		o.reqID = decodeCCString(reqRaw)
	}
	return o, true
}

func ccReply(s *state, at time.Time, msg, b []byte, main bool) {
	// Decode just the outer identity: a tool's input may itself contain a
	// requestId, which must never become the identity of this response.
	identity := gjson.GetBytes(b, "requestId")
	request := ""
	if identity.Type == gjson.String {
		request = identity.String()
	}
	ccReplyReq(s, at, msg, b, request, main)
}

func ccReplyReq(s *state, at time.Time, msg, b []byte, request string, main bool) {
	model, id := typeAfter(msg, ccModel), typeAfter(msg, ccID)
	m := ccUsageState(&s.Claude).message(id, request)
	defer s.Claude.finish(m)

	i := lastIndex(b, ccUsage)
	if i < 0 {
		i = len(b)
	}
	ccTools(s, m, at, b[:i])
	if i == len(b) || model == "<synthetic>" {
		return
	}
	var u ccUsageFields
	usage := b[i+len(ccUsage)-1:]
	if end := objectEnd(usage); end < 0 || ccDecodeUsage(usage[:end], &u) != nil {
		return
	}
	ccCount(s, m, at, model, ccAgentTokens(s.Agent, u.Input, u.Output, u.CacheRead, u.CacheWrite, u.Creation), main)
}

// claudeFull reads a line whole.
func claudeFull(s *state, b []byte, main bool) {
	at := tsAt(b, true)
	s.saw(at, main)
	want := s.more().ForkHead || bytes.Contains(b, ccAssistant) ||
		main && bytes.Contains(b, ccUser) ||
		!main && !s.only().TaskRead && bytes.Contains(b, ccUser) ||
		main && (bytes.Contains(b, ccTitle) || bytes.Contains(b, ccCustom) || bytes.Contains(b, ccSummary)) ||
		s.Cwd == "" && bytes.Contains(b, ccCwd) || bytes.Contains(b, ccFork)
	if !want {
		return
	}
	// its content, a prompt's pasted text and images, is read where the
	// line holds it, not copied for each line (#2278)
	var l ccLine
	content, err := ccDecodeLess(b, &l)
	if err != nil {
		return
	}
	if content != nil {
		l.Message.Content = content
	}
	if s.Cwd == "" && l.Cwd != "" {
		s.Cwd, s.Entry = l.Cwd, l.Entrypoint
	}
	if s.ID == "" && l.SessionID != "" {
		s.ID = l.SessionID
	}
	if main && !l.IsSidechain && (l.Type == "user" || l.Type == "assistant") {
		s.link(l.UUID)
		if l.IsCompactSummary && l.Type == "user" && ccRandomUUID(l.UUID) && !slices.Contains(s.more().Compacts, l.UUID) {
			s.own().Compacts = append(s.more().Compacts, l.UUID)
		}
	}
	switch l.Type {
	case "fork-context-ref":
		s.own().ForkHead = true
	case "ai-title":
		if l.AITitle != "" {
			s.own().Named = title(l.AITitle)
		}
	case "custom-title":
		// named by the user (/rename): before the one Claude Code made
		if main && l.CustomTitle != "" {
			s.own().Custom = title(l.CustomTitle)
		}
	case "summary":
		if l.Summary != "" && s.more().Named == "" {
			s.own().Named = title(l.Summary)
		}
	case "user":
		if s.more().ForkHead {
			s.own().ForkHead = false
		}
		if !main && !l.IsMeta && !s.only().TaskRead {
			// the subagent's task, as ccTask reads it
			s.ownOnly().Task, s.ownOnly().TaskRead = untagged(ccText(l.Message.Content)), true
		}
		if main && !l.IsMeta && !l.IsSidechain {
			p := ccPrompt(l.Message.Content)
			if p != "" {
				s.day(dateOf(at)).Prompts++
			}
			if s.Title == "" {
				s.Title = p
				if s.Title == "" && s.more().First == "" {
					s.own().First = untagged(ccText(l.Message.Content))
				}
			}
		}
	case "assistant":
		if s.more().ForkHead {
			return
		}
		m := ccUsageState(&s.Claude).message(l.Message.ID, string(l.RequestID))
		defer s.Claude.finish(m)
		var blocks []struct {
			Type, ID, Name string
			Input          struct {
				Skill    any
				FilePath string `json:"file_path"`
			}
		}
		if json.Unmarshal(l.Message.Content, &blocks) == nil {
			for _, c := range blocks {
				if c.Type == "tool_use" {
					skill, _ := c.Input.Skill.(string)
					if c.Name != "Skill" {
						skill = ""
					}
					if c.Name == "Read" {
						skill = routedSkill(c.Input.FilePath)
					}
					ccTool(s, m, at, c.ID, c.Name, skill)
				}
			}
		}
		u := l.Message.Usage
		if u == nil || l.Message.Model == "<synthetic>" {
			return
		}
		ccCount(s, m, at, l.Message.Model, ccAgentTokens(s.Agent, u.Input, u.Output, u.CacheRead, u.CacheWrite, u.Creation), main)
	}
}

// ccText is the text of a user message, "" for a tool's result.
func ccText(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) != nil {
		var blocks []struct{ Type, Text string }
		if json.Unmarshal(content, &blocks) != nil {
			return ""
		}
		var parts []string
		for _, b := range blocks {
			if b.Type == "tool_result" {
				return ""
			}
			if b.Type == "text" && b.Text != "" {
				parts = append(parts, b.Text)
			}
		}
		text = strings.Join(parts, " ")
	}
	return strings.TrimSpace(text)
}

var (
	ccCommand = lazyre.New(`<command-name>\s*([^<]*?)\s*</command-name>`)
	ccArgs    = lazyre.New(`<command-args>\s*([^<]*?)\s*</command-args>`)
)

// ccPrompt is the words of a prompt someone typed, or "" for what Claude
// Code put in the conversation itself (tool results, command output).
func ccPrompt(content json.RawMessage) string {
	text := ccText(content)
	if m := ccCommand.FindStringSubmatch(text); m != nil {
		// a slash command: its name and what was typed after it
		cmd := m[1]
		if a := ccArgs.FindStringSubmatch(text); a != nil && a[1] != "" {
			cmd += " " + a[1]
		}
		return title(cmd)
	}
	if text == "" || strings.HasPrefix(text, "<") || strings.HasPrefix(text, "[Request interrupted") || strings.HasPrefix(text, "Caveat:") {
		return ""
	}
	return title(text)
}
