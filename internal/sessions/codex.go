package sessions

import (
	"bytes"
	"encoding/json"
	pathpkg "path"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"github.com/tidwall/gjson"
)

// Codex writes a rollout file per session (a session picked up again later
// may go on in another, named with the same thread id): a session_meta line,
// a turn_context per turn naming the model, and token_count events with the
// running total and the last call's usage. Its input counts include the
// cached tokens.

type cxLine struct {
	Type    string `json:"type"`
	Payload struct {
		cxCompaction
		cxHistorySnapshot
		Type           string          `json:"type"`
		SessionID      string          `json:"session_id"`
		ThreadID       string          `json:"thread_id"`
		ParentThreadID string          `json:"parent_thread_id"`
		ForkedFrom     string          `json:"forked_from_id"`
		Source         json.RawMessage `json:"source"`
		TurnID         string          `json:"turn_id"`
		ResponseID     string          `json:"response_id"`
		Usage          *cxUsage        `json:"usage"`
		ThreadUsage    *cxUsage        `json:"thread_token_usage"`
		ID             string          `json:"id"`
		Cwd            string          `json:"cwd"`
		Model          string          `json:"model"`
		// session_meta's
		ModelProvider string `json:"model_provider"`
		Role          string `json:"role"`
		Message       string `json:"message"`
		AgentNickname string `json:"agent_nickname"`
		CallID        string `json:"call_id"`
		Name          string `json:"name"`
		Arguments     string `json:"arguments"`
		// a legacy rollout's sub_agent_activity event
		EventID       string `json:"event_id"`
		AgentThreadID string `json:"agent_thread_id"`
		Kind          string `json:"kind"`
		Item          struct {
			ID            string `json:"id"`
			Type          string `json:"type"`
			Kind          string `json:"kind"`
			AgentThreadID string `json:"agent_thread_id"`
		} `json:"item"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Settings struct {
			Model string `json:"model"`
			Cwd   string `json:"cwd"`
		} `json:"thread_settings"`
		Info *struct {
			Total *cxUsage `json:"total_token_usage"`
			Last  *cxUsage `json:"last_token_usage"`
		} `json:"info"`
	} `json:"payload"`
}

type cxUsage struct {
	Input      int   `json:"input_tokens"`
	Cached     int   `json:"cached_input_tokens"`
	CacheWrite int   `json:"cache_write_input_tokens"`
	Output     int   `json:"output_tokens"`
	Reasoning  int   `json:"reasoning_output_tokens"`
	Known      uint8 `json:"known,omitempty"`
}

// raw is the usage in Codex's own terms, input with the cache in it.
func (u cxUsage) raw() Tokens {
	return Tokens{Input: u.Input, Output: u.Output, CacheRead: u.Cached, CacheWrite: u.CacheWrite}
}

// spent is raw usage with the cache taken out of the input: Codex's
// input_tokens is the whole prompt, what was read from the cache and what
// was written to it (cache_write_input_tokens, which a newer Codex keeps)
// among it, so neither is counted twice (#589).
func spent(t Tokens) Tokens {
	t.Input -= t.CacheRead + t.CacheWrite
	if t.Input < 0 {
		t.Input = 0
	}
	return t
}

var (
	cxMeta             = []byte(`"type":"session_meta"`)
	cxTurn             = []byte(`"type":"turn_context"`)
	cxRecord           = []byte(`"type":"token_usage_record"`)
	cxCompacted        = []byte(`"type":"compacted"`)
	cxCount            = []byte(`"type":"token_count"`)
	cxSettings         = []byte(`"type":"thread_settings_applied"`)
	cxUserMsg          = []byte(`"type":"user_message"`)
	cxUserRole         = []byte(`"role":"user"`)
	cxRole             = []byte(`"role":"`)
	cxType             = []byte(`"type":"`)
	cxPayload          = []byte(`"payload":{"type":"`)
	cxText             = []byte(`,"text":"`)
	cxSpawnAgent       = []byte(`"name":"spawn_agent"`)
	cxSubAgentActivity = []byte(`"type":"SubAgentActivity"`)
	cxSubAgentEvent    = []byte(`"type":"sub_agent_activity"`)
	cxStartedKind      = []byte(`"kind":"started"`)
)

func codexLine(s *state, b []byte, main bool) {
	if codexHead(s, b, main) {
		codexBody(s, b, main)
	}
}

// codexHead notes the time of a line, from its start, and says whether the
// rest of it is worth reading: from its type and its payload's, which a
// rollout writes first, so irrelevant tool output is never searched.
// Compactions carry usage metadata. A line laid out otherwise is read.
func codexHead(s *state, b []byte, main bool) bool {
	at := tsAt(b[:min(len(b), 256)], false)
	if at.IsZero() {
		at = tsAt(b, false)
	}
	s.saw(at, main)
	h := b[:min(len(b), 1024)]
	top := typeAfterBytes(h, cxType)
	var payload []byte
	payloadRead := false
	getPayload := func() []byte {
		if !payloadRead {
			payload = typeAfterBytes(h, cxPayload)
			payloadRead = true
		}
		return payload
	}
	if s.Codex != nil && string(top) == "response_item" {
		if string(getPayload()) == "message" && bytes.Contains(h, cxUserRole) {
			s.Codex.Pending = 0
		}
	}
	if s.Codex != nil && string(top) == "event_msg" && string(getPayload()) == "user_message" {
		s.Codex.Pending = 0
	}
	switch string(top) {
	case "":
		return true
	case "session_meta":
		return s.ID == ""
	case "turn_context", "token_usage_record", "compacted":
		return true
	case "event_msg", "response_item":
	default:
		return false
	}
	p := getPayload()
	switch {
	case len(p) == 0:
		return true
	case string(top) == "event_msg":
		switch string(p) {
		case "token_count", "task_started", "thread_settings_applied":
			return true
		case "user_message":
			return s.Title == ""
		case "sub_agent_activity":
			return bytes.Contains(h, cxStartedKind)
		}
		return bytes.Contains(h, cxSubAgentActivity) && bytes.Contains(h, cxStartedKind)
	case cxCalls[string(p)]:
		// a tool call, named in its head
		nameB := typeAfterBytes(h, cxName)
		var name string
		if (string(p) != "function_call" && string(p) != "custom_tool_call") || len(nameB) == 0 {
			name = string(p)
		} else {
			name = string(nameB)
		}
		skills := cxSkillReads(b, name)
		s.tool(at, name, "")
		for _, k := range skills {
			s.tool(at, "", k)
		}
		return string(top) == "response_item" && string(p) == "function_call" && name == "spawn_agent"
	case string(p) == "message" && string(typeAfterBytes(h, cxRole)) == "assistant":
		if main {
			s.day(dateOf(at)).Replies++
		}
		return false
	default:
		return string(p) == "message" && (main || s.Title == "") && (!bytes.Contains(h, cxRole) || bytes.Contains(h, cxUserRole))
	}
}

// cxSkillReads are the skills a tool call calls up. Codex has no tool for
// skills: its instructions list each skill's SKILL.md, and the model calls
// one up by reading that file, through a shell command (exec_command,
// shell, a local_shell_call) or a code-mode exec script's
// tools.exec_command. A skill is named by its SKILL.md's folder, once a
// call; a patch that writes a SKILL.md, a redirect into one and a bare
// SKILL.md with no folder (a find -name, a grep) call none up.
func cxSkillReads(b []byte, name string) []string {
	if !bytes.Contains(b, cxSkillFile) || name == "apply_patch" {
		return nil
	}
	call := gjson.GetBytes(b, "payload")
	text := call.Get("input").String() + "\n" + call.Get("arguments").String()
	for _, c := range call.Get("action.command").Array() {
		text += " " + c.String()
	}
	if strings.Contains(text, "*** Begin Patch") {
		return nil
	}
	return skillReadsIn(text)
}

// skillReadsIn are the skills a command or a path that reads files calls
// up: each SKILL.md read by its folder's name, once. A redirect into one
// and a bare SKILL.md with no folder (a find -name, a grep) call none up.
func skillReadsIn(text string) []string {
	var out []string
	for rest := text; ; {
		i := strings.Index(rest, "SKILL.md")
		if i < 0 {
			return out
		}
		before, after := rest[:i], rest[i+len("SKILL.md"):]
		rest = after
		if after != "" && !cxPathEnd(after[0]) {
			continue // SKILL.md.bak, SKILL.mdx
		}
		start := strings.LastIndexFunc(before, func(r rune) bool { return r < 128 && cxPathEnd(byte(r)) }) + 1
		path := strings.ReplaceAll(before[start:], `\`, "/")
		if !strings.HasSuffix(path, "/") || cxWrites(before[:start]) {
			continue
		}
		skill := pathpkg.Base(strings.TrimSuffix(path, "/"))
		if skill == "" || skill == "." || skill == ".." || skill == "/" || strings.ContainsAny(skill, "*?$") || slices.Contains(out, skill) {
			continue
		}
		out = append(out, skill)
	}
}

var cxSkillFile = []byte("SKILL.md")

// cxPathEnd is a byte that ends a path in a command: a space, a quote, or
// what a shell or a script puts around one.
func cxPathEnd(c byte) bool {
	return strings.IndexByte(" \t\n\r'\"`()[]{}<>|;,=&:", c) >= 0
}

// cxWrites says whether the text before a path ends in a redirect into it
// (> or >>, a tee): a write, not a read.
func cxWrites(before string) bool {
	t := strings.TrimRight(before, " \t'\"")
	return strings.HasSuffix(t, ">") || strings.HasSuffix(t, "tee") || strings.HasSuffix(t, "tee -a")
}

// cxCalls are the kinds of response item that call a tool.
var cxCalls = map[string]bool{"function_call": true, "custom_tool_call": true, "local_shell_call": true, "web_search_call": true, "tool_search_call": true, "image_generation_call": true}

var cxName = []byte(`"name":"`)

const (
	codexRoleMain     = "main"
	codexRoleSubagent = "subagent"
	codexRoleUnknown  = "unknown"
)

func codexIdentityFromMeta(id string, source json.RawMessage, topParent string) (CodexIdentity, bool) {
	identity := CodexIdentity{ID: id, Role: codexRoleUnknown}
	role, sourceParent := codexSource(source)
	if sourceParent != "" && topParent != "" && sourceParent != topParent || role == codexRoleMain && topParent != "" {
		return identity, true
	}
	if sourceParent == "" {
		sourceParent = topParent
	}
	if role == codexRoleUnknown && sourceParent != "" {
		role = codexRoleSubagent
	}
	identity.Role, identity.ParentSession = role, sourceParent
	return identity, false
}

func codexSource(source json.RawMessage) (string, string) {
	var name string
	if json.Unmarshal(source, &name) == nil {
		switch name {
		case "cli", "vscode", "exec", "mcp":
			return codexRoleMain, ""
		default:
			return codexRoleUnknown, ""
		}
	}
	var variants map[string]json.RawMessage
	if json.Unmarshal(source, &variants) != nil || len(variants) != 1 {
		return codexRoleUnknown, ""
	}
	if raw, ok := variants["custom"]; ok {
		var custom string
		if json.Unmarshal(raw, &custom) == nil && custom != "" {
			return codexRoleMain, ""
		}
		return codexRoleUnknown, ""
	}
	raw, ok := variants["subagent"]
	if !ok {
		return codexRoleUnknown, ""
	}
	var kind map[string]json.RawMessage
	if json.Unmarshal(raw, &kind) != nil || len(kind) != 1 {
		return codexRoleSubagent, ""
	}
	raw, ok = kind["thread_spawn"]
	if !ok {
		return codexRoleSubagent, ""
	}
	var thread struct {
		Parent string `json:"parent_thread_id"`
	}
	if json.Unmarshal(raw, &thread) != nil {
		return codexRoleSubagent, ""
	}
	return codexRoleSubagent, thread.Parent
}

func mergeCodexIdentity(old, next CodexIdentity) (CodexIdentity, bool) {
	if old.ID != next.ID || old.Role != codexRoleUnknown && next.Role != codexRoleUnknown && old.Role != next.Role ||
		old.ParentSession != "" && next.ParentSession != "" && old.ParentSession != next.ParentSession {
		return CodexIdentity{ID: old.ID, Role: codexRoleUnknown}, true
	}
	if old.Role == codexRoleUnknown {
		old.Role = next.Role
	}
	if old.ParentSession == "" {
		old.ParentSession = next.ParentSession
	}
	return old, false
}

func noteCodexIdentity(s *state, identity CodexIdentity, conflict bool) {
	if s.CodexIdentity == nil {
		copy := identity
		s.CodexIdentity, s.own().CodexIdentityConflict = &copy, conflict
		return
	}
	if s.more().CodexIdentityConflict {
		return
	}
	old := *s.CodexIdentity
	merged, conflictFound := mergeCodexIdentity(old, identity)
	if conflict || conflictFound {
		s.CodexIdentity = &CodexIdentity{ID: old.ID, Role: codexRoleUnknown}
		s.own().CodexIdentityConflict = true
		return
	}
	s.CodexIdentity = &merged
}

// CodexIdentities returns a snapshot of the native thread identities. It is
// shared with every caller asking while no rollout changed: only read it.
func CodexIdentities() map[string]CodexIdentity { return codexIdentitiesOf(codexFiles()) }

func setSessionCodexIdentity(s *Session, identities map[string]CodexIdentity) {
	if s.Agent != "codex" {
		return
	}
	if identity, ok := identities[s.ID]; ok {
		s.Role, s.ParentSession, s.RootSession = identity.Role, identity.ParentSession, identity.RootSession
	}
}

// codexTaskTitle names a child thread by the parent whose spawn_agent call
// started it: a forked child's file repeats its parent's history, spawns of
// its siblings included, and those claims never stand for the real parent's.
type codexTaskTitle struct {
	child  string
	parent string
}

func codexSubagentTaskTitles(files []file) map[codexTaskTitle]string {
	type parentCalls struct {
		names       map[string]string
		children    map[string]string
		badNames    map[string]bool
		badChildren map[string]bool
	}
	parents := map[string]*parentCalls{}
	for _, f := range files {
		if f.agent != "codex" || cache[f.path] == nil {
			continue
		}
		st := cache[f.path]
		// most threads spawn no agent: four maps for each of them on every
		// poll were ~140 MB in 80s of polls over ~34k sessions (#2278)
		if len(st.more().CodexSpawnConflicts) == 0 && len(st.more().CodexAgentConflicts) == 0 && len(st.more().CodexSpawnNames) == 0 && len(st.more().CodexAgentIDs) == 0 {
			continue
		}
		calls := parents[f.key]
		if calls == nil {
			calls = &parentCalls{names: map[string]string{}, children: map[string]string{}, badNames: map[string]bool{}, badChildren: map[string]bool{}}
			parents[f.key] = calls
		}
		for id := range st.more().CodexSpawnConflicts {
			calls.badNames[id] = true
		}
		for id := range st.more().CodexAgentConflicts {
			calls.badChildren[id] = true
		}
		for id, name := range st.more().CodexSpawnNames {
			if old := calls.names[id]; old != "" && old != name {
				calls.badNames[id] = true
			}
			calls.names[id] = name
		}
		for id, child := range st.more().CodexAgentIDs {
			if old := calls.children[id]; old != "" && old != child {
				calls.badChildren[id] = true
			}
			calls.children[id] = child
		}
	}
	out, conflicts := map[codexTaskTitle]string{}, map[codexTaskTitle]bool{}
	for parentKey, calls := range parents {
		parent := strings.TrimPrefix(parentKey, "codex:")
		for id, name := range calls.names {
			child := calls.children[id]
			if calls.badNames[id] || calls.badChildren[id] || name == "" || child == "" {
				continue
			}
			link := codexTaskTitle{child: child, parent: parent}
			if old, ok := out[link]; ok && old != name {
				conflicts[link] = true
			} else {
				out[link] = name
			}
		}
	}
	for link := range conflicts {
		delete(out, link)
	}
	return out
}

func codexTaskParentFiles(children, all []file) []file {
	parents := map[string]bool{}
	for _, f := range children {
		if f.agent != "codex" {
			continue
		}
		st := cache[f.path]
		if st != nil && !st.more().CodexIdentityConflict && st.CodexIdentity != nil && st.CodexIdentity.Role == codexRoleSubagent && st.CodexIdentity.ParentSession != "" {
			parents[st.CodexIdentity.ParentSession] = true
		}
	}
	var out []file
	for _, f := range all {
		if f.agent == "codex" && parents[strings.TrimPrefix(f.key, "codex:")] {
			out = append(out, f)
		}
	}
	return out
}

// codexAgentStarted notes that the spawn call id started the child thread.
func (s *state) codexAgentStarted(id, thread string) {
	if id == "" || thread == "" {
		return
	}
	if s.more().CodexAgentIDs == nil {
		s.own().CodexAgentIDs = map[string]string{}
	}
	if old, ok := s.more().CodexAgentIDs[id]; ok && old != thread {
		if s.more().CodexAgentConflicts == nil {
			s.own().CodexAgentConflicts = map[string]bool{}
		}
		s.own().CodexAgentConflicts[id] = true
	} else {
		s.own().CodexAgentIDs[id] = thread
	}
}

// untitledSubagent reports whether s is a Codex subagent thread with no
// title of its own, which its parent's task names (codexTaskTitle).
func untitledSubagent(s *Session) bool {
	return s.Agent == "codex" && s.Title == "" && s.Role == codexRoleSubagent && s.ParentSession != ""
}

func setSessionCodexTaskTitle(s *Session, titles map[codexTaskTitle]string) {
	if !untitledSubagent(s) {
		return
	}
	if name, ok := titles[codexTaskTitle{child: s.ID, parent: s.ParentSession}]; ok {
		s.Title = name
	}
}

// codexIdentityMemo is the identities codexIdentitySnapshot built last, with
// what each Codex rollout gave them from. Every Sessions and Requests poll
// asks for them over every rollout, and building them again while no
// rollout's identity had changed was ~277 MB of what 80 s of polls allocated
// while an agent worked (#2278). The maps it hands out are shared: they are
// only read.
var codexIdentityMemo codexIdentitiesKept

type codexIdentitiesKept struct {
	sync.Mutex
	kept []keptIdentities // the last used first
}

// codexIdentityMemoSize is how many file lists' identities are kept: the
// whole history's, and a session's or an agent's own.
const codexIdentityMemoSize = 4

type keptIdentities struct {
	from       []codexIdentityFrom
	identities map[string]CodexIdentity
}

// codexIdentityFrom is what one Codex rollout gives the identities from.
type codexIdentityFrom struct {
	key      string
	identity CodexIdentity
	known    bool
	conflict bool
}

func codexIdentityFromOf(f file) codexIdentityFrom {
	from := codexIdentityFrom{key: f.key}
	if s := cache[f.path]; s != nil && s.CodexIdentity != nil {
		from.identity, from.known, from.conflict = *s.CodexIdentity, true, s.more().CodexIdentityConflict
	}
	return from
}

// madeFrom reports whether files' Codex rollouts give what k was built from.
func (k *keptIdentities) madeFrom(files []file) bool {
	n := 0
	for _, f := range files {
		if f.agent != "codex" {
			continue
		}
		if n == len(k.from) || codexIdentityFromOf(f) != k.from[n] {
			return false
		}
		n++
	}
	return n == len(k.from)
}

// codexIdentitySnapshot is the native thread identities of files' Codex
// rollouts, kept while none of them changes.
func codexIdentitySnapshot(files []file) map[string]CodexIdentity {
	m := &codexIdentityMemo
	m.Lock()
	defer m.Unlock()
	if k, ok := m.find(func(k *keptIdentities) bool { return k.madeFrom(files) }); ok {
		return k.identities
	}
	return m.keep(codexIdentitiesFrom(files)).identities
}

// codexIdentitiesOfRows is codexIdentitySnapshot for identities read without
// the parses (codexRows): the same maps are shared by both. last is what the
// caller had until now, given back when nothing changed. from is kept.
func codexIdentitiesOfRows(from []codexIdentityFrom, last keptIdentities) keptIdentities {
	if last.identities != nil && slices.Equal(last.from, from) {
		return last
	}
	m := &codexIdentityMemo
	m.Lock()
	defer m.Unlock()
	if k, ok := m.find(func(k *keptIdentities) bool { return slices.Equal(k.from, from) }); ok {
		return k
	}
	return m.keep(from)
}

// find is the kept identities is says yes to, put first.
func (m *codexIdentitiesKept) find(is func(*keptIdentities) bool) (keptIdentities, bool) {
	for i := range m.kept {
		if is(&m.kept[i]) {
			k := m.kept[i]
			copy(m.kept[1:i+1], m.kept[:i])
			m.kept[0] = k
			return k, true
		}
	}
	return keptIdentities{}, false
}

// keep builds the identities from and keeps them, in place of the ones used
// longest ago.
func (m *codexIdentitiesKept) keep(from []codexIdentityFrom) keptIdentities {
	k := keptIdentities{from: from, identities: codexIdentitiesBuilt(from)}
	if len(m.kept) < codexIdentityMemoSize {
		m.kept = append(m.kept, keptIdentities{})
	}
	copy(m.kept[1:], m.kept[:len(m.kept)-1])
	m.kept[0] = k
	return k
}

// codexIdentitiesFrom is what files' Codex rollouts give their identities
// from.
func codexIdentitiesFrom(files []file) []codexIdentityFrom {
	var from []codexIdentityFrom
	for _, f := range files {
		if f.agent == "codex" {
			from = append(from, codexIdentityFromOf(f))
		}
	}
	return from
}

func codexIdentitiesBuilt(rollouts []codexIdentityFrom) map[string]CodexIdentity {
	identities := map[string]CodexIdentity{}
	conflicts := map[string]bool{}
	for i := range rollouts {
		from := &rollouts[i]
		id := strings.TrimPrefix(from.key, "codex:")
		identity := CodexIdentity{ID: id, Role: codexRoleUnknown}
		conflict := false
		if from.known {
			identity, conflict = from.identity, from.conflict
			if identity.ID == "" {
				identity.ID = id
			}
			if identity.Role == "" {
				identity.Role = codexRoleUnknown
			}
		}
		if identity.ID == "" {
			continue
		}
		if conflict {
			conflicts[identity.ID] = true
		}
		old, ok := identities[identity.ID]
		if !ok {
			identities[identity.ID] = identity
			continue
		}
		merged, conflict := mergeCodexIdentity(old, identity)
		if conflict {
			conflicts[identity.ID] = true
		} else {
			identities[identity.ID] = merged
		}
	}
	for id := range conflicts {
		identities[id] = CodexIdentity{ID: id, Role: codexRoleUnknown}
	}
	for id, identity := range identities {
		if identity.Role == codexRoleMain {
			identity.RootSession = id
			identities[id] = identity
		}
	}
	for id, identity := range identities {
		if identity.Role != codexRoleSubagent {
			continue
		}
		identity.RootSession = codexRoot(identity, identities)
		identities[id] = identity
	}
	return identities
}

func codexRoot(identity CodexIdentity, identities map[string]CodexIdentity) string {
	seen := map[string]bool{identity.ID: true}
	parent := identity.ParentSession
	for parent != "" {
		if seen[parent] {
			return ""
		}
		seen[parent] = true
		ancestor, ok := identities[parent]
		if !ok {
			return ""
		}
		switch ancestor.Role {
		case codexRoleMain:
			return ancestor.ID
		case codexRoleSubagent:
			parent = ancestor.ParentSession
		default:
			return ""
		}
	}
	return ""
}

// typeAfter is the word in quotes after the first key in b, or "".
func typeAfterBytes(b, key []byte) []byte {
	i := bytes.Index(b, key)
	if i < 0 {
		return nil
	}
	rest := b[i+len(key):]
	j := bytes.IndexByte(rest, '"')
	if j < 0 {
		return nil
	}
	return rest[:j]
}

func typeAfter(b, key []byte) string {
	return string(typeAfterBytes(b, key))
}

// Read compaction identity/usage without decoding its potentially multi-MB
// replacement history. The parser needs none of that conversation content.
func cxCompactionIn(b []byte) cxCompaction {
	fields := gjson.GetManyBytes(b, "payload.compaction_response_id", "payload.latest_token_usage_record")
	p := cxCompaction{ResponseID: fields[0].String()}
	if fields[1].Exists() {
		_ = json.Unmarshal([]byte(fields[1].Raw), &p.Record)
	}
	return p
}

// codexBody reads a line codexHead let through.
func codexBody(s *state, b []byte, main bool) {
	at := tsAt(b[:min(len(b), 256)], false)
	if at.IsZero() {
		at = tsAt(b, false)
	}
	if string(typeAfterBytes(b[:min(len(b), 1024)], cxType)) == "compacted" {
		codexApply(s, codexState(s).compacted(at, s.Model, cxCompactionIn(b)))
		return
	}
	// the two kinds of line most read, each told from its head
	if cxFastCount(s, at, b) || cxFastPrompt(s, at, b, main) {
		return
	}
	want := s.ID == "" && bytes.Contains(b, cxMeta) ||
		bytes.Contains(b, cxTurn) || bytes.Contains(b, cxCount) || bytes.Contains(b, cxRecord) || bytes.Contains(b, cxCompacted) || bytes.Contains(b, cxStarted) || bytes.Contains(b, cxSettings) ||
		s.Title == "" && bytes.Contains(b, cxUserMsg) || (main || s.Title == "") && bytes.Contains(b, cxUserRole) ||
		bytes.Contains(b, cxSpawnAgent) || (bytes.Contains(b, cxSubAgentActivity) || bytes.Contains(b, cxSubAgentEvent)) && bytes.Contains(b, cxStartedKind)
	if !want {
		return
	}
	var l cxLine
	if json.Unmarshal(b, &l) != nil {
		return
	}
	p := &l.Payload
	switch {
	case l.Type == "compacted":
		codexApply(s, codexState(s).compacted(at, s.Model, p.cxCompaction))
	case l.Type == "token_usage_record":
		if p.Usage != nil {
			codexApply(s, codexState(s).record(codexContribution{ResponseID: p.ResponseID, Session: p.SessionID, ThreadID: p.ThreadID, Turn: p.TurnID, Model: s.Model, At: at, Usage: *p.Usage, Total: p.ThreadUsage}))
		}
	case l.Type == "session_meta":
		identity, conflict := codexIdentityFromMeta(p.ID, p.Source, p.ParentThreadID)
		if identity.ID != "" {
			noteCodexIdentity(s, identity, conflict)
		}
		session := p.SessionID
		if session == "" {
			session = p.ID
		}
		codexState(s).context(session, "", "")
		codexState(s).beginSnapshot(at, p.ID, p.cxHistorySnapshot)
		if s.ID == "" {
			codexState(s).forkedFrom(s.pathRead(), p.ForkedFrom)
			s.ID = p.ID
			if s.Provider = p.ModelProvider; s.Provider == "" {
				s.Provider = "openai"
			}
		}
		if s.Cwd == "" {
			s.Cwd = p.Cwd
		}
		if p.AgentNickname != "" {
			s.own().CodexNickname = p.AgentNickname
		}
	case l.Type == "response_item" && p.Type == "function_call" && p.Name == "spawn_agent":
		if p.CallID != "" {
			if name := title(gjson.Get(p.Arguments, "task_name").String()); name != "" {
				if s.more().CodexSpawnNames == nil {
					s.own().CodexSpawnNames = map[string]string{}
				}
				if old, ok := s.more().CodexSpawnNames[p.CallID]; ok && old != name {
					if s.more().CodexSpawnConflicts == nil {
						s.own().CodexSpawnConflicts = map[string]bool{}
					}
					s.own().CodexSpawnConflicts[p.CallID] = true
				} else {
					s.own().CodexSpawnNames[p.CallID] = name
				}
			}
		}
	case l.Type == "event_msg" && p.Type == "item_completed" && p.Item.Type == "SubAgentActivity" && p.Item.Kind == "started":
		s.codexAgentStarted(p.Item.ID, p.Item.AgentThreadID)
	case l.Type == "event_msg" && p.Type == "sub_agent_activity" && p.Kind == "started":
		// a legacy rollout (Codex's default history before paginated) keeps
		// the started activity as this event, its id the spawn call's
		s.codexAgentStarted(p.EventID, p.AgentThreadID)
	case l.Type == "turn_context":
		codexState(s).context("", p.TurnID, p.Model)
		if p.Model != "" {
			s.Model = p.Model
		}
		if s.Cwd == "" {
			s.Cwd = p.Cwd
		}
	case l.Type == "event_msg" && p.Type == "task_started":
		codexState(s).context("", p.TurnID, "")
		codexState(s).Pending = 0
	case l.Type == "event_msg" && p.Type == "thread_settings_applied":
		if p.Settings.Model != "" {
			s.Model = p.Settings.Model
			codexState(s).context("", "", p.Settings.Model)
		}
	case l.Type == "event_msg" && p.Type == "user_message":
		if s.Title == "" {
			s.Title = cxPrompt(p.Message)
		}
		if s.Title == "" && s.more().First == "" {
			s.own().First = untagged(p.Message)
		}
	case l.Type == "response_item" && p.Type == "message" && p.Role == "user":
		typed := false
		for _, c := range p.Content {
			if c.Type == "input_text" || c.Type == "text" {
				t := cxPrompt(c.Text)
				typed = typed || t != ""
				if s.Title == "" {
					s.Title = t
				}
			}
		}
		if typed && main {
			s.day(dateOf(at)).Prompts++
		}
	case l.Type == "response_item" && p.Type == "message" && p.Role == "assistant":
		if main {
			s.day(dateOf(at)).Replies++
		}
	case l.Type == "event_msg" && p.Type == "token_count":
		if p.Info != nil {
			cxCounted(s, at, p.Info.Total, p.Info.Last)
		}
	}
}

// cxFastPrompt reads a prompt's texts out of a user message without decoding
// the images it may carry: a content part's type and text are written in
// that order, and the key can't be in a string, where its quotes would be
// escaped. A message laid out otherwise is left to be read whole.
func cxFastPrompt(s *state, at time.Time, b []byte, main bool) bool {
	h := b[:min(len(b), 1024)]
	if string(typeAfterBytes(h, cxType)) != "response_item" || string(typeAfterBytes(h, cxPayload)) != "message" || string(typeAfterBytes(h, cxRole)) != "user" {
		return false
	}
	found, typed := false, false
	for rest := b; ; {
		i := bytes.Index(rest, cxType)
		if i < 0 {
			if typed && main {
				s.day(dateOf(at)).Prompts++
			}
			// no text at all (an image alone) is read as such too
			return found || !bytes.Contains(b, cxText[1:])
		}
		rest = rest[i+len(cxType):]
		t := ""
		if j := bytes.IndexByte(rest, '"'); j >= 0 {
			t, rest = string(rest[:j]), rest[j+1:]
		}
		if t != "input_text" && t != "text" {
			continue
		}
		if !bytes.HasPrefix(rest, cxText) {
			return false
		}
		found = true
		p := cxTextPrompt(rest[len(cxText)-1 : len(cxText)+strEnd(rest[len(cxText):])])
		typed = typed || p != ""
		if s.Title == "" {
			s.Title = p
		}
	}
}

// strEnd is the length of a JSON string's body and its closing quote.
func strEnd(b []byte) int {
	for j := 0; j < len(b); j++ {
		switch b[j] {
		case '\\':
			j++
		case '"':
			return j + 1
		}
	}
	return len(b)
}

// cxCounted uses the same interval reconciliation as the per-call reader.
func cxCounted(s *state, at time.Time, tot, last *cxUsage) {
	codexApply(s, codexState(s).count(at, s.Model, tot, last))
}

var (
	cxTotal = []byte(`"total_token_usage":{`)
	cxLast  = []byte(`"last_token_usage":{`)
	cxInfo  = []byte(`"info":null`)
)

// cxUsageIn reads the usage object after key in b, which holds no other
// object, without decoding the rest of the line.
func cxUsageIn(b, key []byte) (*cxUsage, bool) {
	i := bytes.Index(b, key)
	if i < 0 {
		return nil, false
	}
	obj := b[i+len(key)-1:]
	j := bytes.IndexByte(obj, '}')
	if j < 0 {
		return nil, false
	}
	var u cxUsage
	if json.Unmarshal(obj[:j+1], &u) != nil {
		return nil, false
	}
	return &u, true
}

// cxFastCount counts a token_count line from its usage objects alone; false
// when the line is laid out otherwise and wants decoding.
func cxFastCount(s *state, at time.Time, b []byte) bool {
	if h := b[:min(len(b), 1024)]; string(typeAfterBytes(h, cxType)) != "event_msg" || string(typeAfterBytes(h, cxPayload)) != "token_count" {
		return false
	}
	if bytes.Contains(b[:min(len(b), 1024)], cxInfo) {
		return true
	}
	tot, ok := cxUsageIn(b, cxTotal)
	if !ok {
		return false
	}
	last, _ := cxUsageIn(b, cxLast)
	cxCounted(s, at, tot, last)
	return true
}

// cxTextPrompt is cxPrompt of the JSON string q, its quotes included,
// without the whole of a long one decoded: a prompt's title is its first
// 160 runes, and decoding all of every pasted log or file made ~half a
// GB on a cold read of a year of Codex history. Only a head is decoded
// when that settles the title, the rest only checked to be what
// json.Unmarshal takes; whatever it doesn't settle is decoded whole.
func cxTextPrompt(q []byte) string {
	const head = 1024
	whole := func() string {
		if len(q) >= 2 && q[len(q)-1] == '"' && plainJSON(q[1:len(q)-1]) {
			// as json.Unmarshal reads it, and only read here: cxPrompt's
			// title is a string of its own
			return cxPrompt(unsafe.String(&q[1], len(q)-2))
		}
		var v string
		if json.Unmarshal(q, &v) != nil {
			return ""
		}
		return cxPrompt(v)
	}
	if len(q) <= 2*head || q[len(q)-1] != '"' {
		return whole()
	}
	k := jsonCut(q, head)
	if k < 0 || !jsonBodyValid(q[k:len(q)-1]) {
		return whole()
	}
	var v string
	if plainJSON(q[1:k]) {
		v = unsafe.String(&q[1], k-1)
	} else if json.Unmarshal(append(append(make([]byte, 0, k+1), q[:k]...), '"'), &v) != nil {
		return whole()
	}
	t := strings.TrimLeftFunc(v, unicode.IsSpace)
	p, cut := titleCut(t)
	if !cut {
		return whole() // the head doesn't hold the whole title
	}
	if strings.HasPrefix(t, "<") || strings.HasPrefix(t, "# AGENTS.md") {
		return ""
	}
	return p
}

// plainJSON: b, a JSON string's body, is its own decoding: UTF-8 with no
// escape or control byte.
func plainJSON(b []byte) bool {
	for _, c := range b {
		if c < 0x20 || c == '\\' {
			return false
		}
	}
	return utf8.Valid(b)
}

// jsonCut is where the JSON string q can be cut at or after at with its
// head decoded as the whole decodes it: before an ASCII byte, which ends
// any UTF-8 sequence, outside an escape and not between a surrogate
// pair's halves; -1 for none.
func jsonCut(q []byte, at int) int {
	high := false
	for j := 1; j < len(q)-1; {
		if j >= at && q[j] < 0x80 && !high {
			return j
		}
		high = false
		if q[j] != '\\' {
			j++
			continue
		}
		if j+6 <= len(q) && q[j+1] == 'u' {
			r := 0
			for _, h := range q[j+2 : j+6] {
				r = r<<4 | hexVal(h)
			}
			high = r >= 0xD800 && r < 0xDC00
			j += 6
		} else {
			j += 2
		}
	}
	return -1
}

// jsonBodyValid: b, a JSON string's body without its quotes, is one
// json.Unmarshal takes: no control byte, and each escape one it knows.
func jsonBodyValid(b []byte) bool {
	for j := 0; j < len(b); j++ {
		c := b[j]
		if c < 0x20 {
			return false
		}
		if c != '\\' {
			continue
		}
		if j++; j >= len(b) {
			return false
		}
		switch b[j] {
		case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
		case 'u':
			if j+5 > len(b) {
				return false
			}
			for _, h := range b[j+1 : j+5] {
				if hexVal(h) < 0 {
					return false
				}
			}
			j += 4
		default:
			return false
		}
	}
	return true
}

// hexVal is a hex digit's value, or a large negative for another byte.
func hexVal(h byte) int {
	switch {
	case '0' <= h && h <= '9':
		return int(h - '0')
	case 'a' <= h && h <= 'f':
		return int(h-'a') + 10
	case 'A' <= h && h <= 'F':
		return int(h-'A') + 10
	}
	return -1 << 20
}

// cxPrompt is the words of a prompt, or "" for what Codex put in itself
// (the environment, AGENTS.md, instructions).
func cxPrompt(text string) string {
	t := strings.TrimSpace(text)
	if t == "" || strings.HasPrefix(t, "<") || strings.HasPrefix(t, "# AGENTS.md") {
		return ""
	}
	return title(t)
}
