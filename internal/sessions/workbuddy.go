package sessions

import (
	"bytes"
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// WorkBuddy (Tencent's desktop agent) keeps its sessions much as Claude
// Code does, under its folder's projects/: a session's <id>.jsonl in its
// project's folder, with <id>.meta.json beside it (the cwd, for the ones it
// brought over from its older history). Its lines are the OpenAI Agents
// SDK's items — "message", "reasoning", "function_call",
// "function_call_result" — and "ai-title" and "custom-title", each with its
// time (timestamp, in milliseconds), the session id and mostly the cwd. What
// a reply spent is in providerData.usage of one of its lines (the assistant
// message's, or its last function call's), named by the reply's
// providerData.messageId: input with what was read from the cache in it
// (inputTokensDetails[].cached_tokens), output with the reasoning. The
// sessions brought over from its older history have it as input_tokens and
// output_tokens instead, at times one line for the whole conversation.
// WorkBuddy is a desktop app: nothing resumes a session from a terminal.

// WorkBuddyDir is WorkBuddy's folder: $WORKBUDDY_CONFIG_DIR, else ~/.workbuddy.
func WorkBuddyDir() string {
	if d := strings.TrimSpace(appdir.Getenv("WORKBUDDY_CONFIG_DIR")); d != "" {
		return expandHome(d)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".workbuddy")
}

// workbuddyFiles are the sessions under WorkBuddy's projects/, however deep:
// a session's own <id>.jsonl, and a subagent's under <id>/subagents/.
func workbuddyFiles() []file { return buddyFiles("workbuddy", WorkBuddyDir()) }

// WorkBuddyAIDir is WorkBuddy AI's folder, the international build's
// (www.workbuddy.ai): ~/.workbuddy-ai, its cli/product.json's
// dataFolderName, as internal/agent's workbuddy.go wires it.
func WorkBuddyAIDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".workbuddy-ai")
}

// workbuddyAIFiles are WorkBuddy AI's sessions, kept as the China build
// keeps its own, in its own folder: listed under its own agent, not
// WorkBuddy's, so someone signed in to both apps finds each one's
// (maxleebeta on Discord: the international build was missing from the
// Sessions page's agents). None when its folder is WorkBuddy's (a link),
// which workbuddyFiles reads already.
func workbuddyAIFiles() []file {
	if sameFolder(WorkBuddyAIDir(), WorkBuddyDir()) {
		return nil
	}
	return buddyFiles("workbuddy-ai", WorkBuddyAIDir())
}

// codebuddyFiles are the same under CodeBuddy Code's projects/: the CLI keeps
// them as its desktop sibling does, one agent's folder apart (#1779). None
// when its folder is WorkBuddy's, which workbuddyFiles reads already.
func codebuddyFiles() []file {
	if codebuddyInWorkBuddy() {
		return nil
	}
	return buddyFiles("codebuddy", CodeBuddyDir())
}

// codebuddyInWorkBuddy is whether CodeBuddy Code's folder is WorkBuddy's
// ($CODEBUDDY_CONFIG_DIR set to ~/.workbuddy, or a link to it). Its sessions
// are then read once, as WorkBuddy's: read as both, each was listed and
// counted twice, and one refresh took each path twice (#2932).
func codebuddyInWorkBuddy() bool { return sameFolder(CodeBuddyDir(), WorkBuddyDir()) }

// sameFolder is whether a and b are one folder on disk, however each is
// spelled (a link, a letter's case where the disk ignores it). A folder
// that can't be read is no other.
func sameFolder(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// isBuddy is whether agent keeps its sessions the way WorkBuddy does: its
// own, WorkBuddy AI's, or CodeBuddy Code's.
func isBuddy(agent string) bool {
	return agent == "workbuddy" || agent == "workbuddy-ai" || agent == "codebuddy"
}

// buddyFiles are the sessions under projects/ in dir, as agent's: WorkBuddy's,
// or CodeBuddy Code's, which keeps them the same way.
func buddyFiles(agent, dir string) []file {
	if !Reads(agent) {
		return nil
	}
	var out []file
	walkLinked(filepath.Join(dir, "projects"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		f := file{agent: agent, key: agent + ":" + strings.TrimSuffix(d.Name(), ".jsonl"), path: p, main: true}
		if dir := filepath.Dir(p); filepath.Base(dir) == "subagents" {
			f.key, f.main = agent+":"+filepath.Base(filepath.Dir(dir)), false
		}
		if stat(&f) {
			out = append(out, f)
		}
		return nil
	})
	return out
}

// wbDetails are the details of a count WorkBuddy wrote down: a list of them
// (inputTokensDetails: [{cached_tokens}]), or one.
type wbDetails []map[string]int

func (d *wbDetails) UnmarshalJSON(b []byte) error {
	var list []map[string]int
	if json.Unmarshal(b, &list) == nil {
		*d = list
		return nil
	}
	var one map[string]int
	if json.Unmarshal(b, &one) == nil {
		*d = wbDetails{one}
	}
	return nil
}

func (d wbDetails) sum(key string) int {
	n := 0
	for _, m := range d {
		n += m[key]
	}
	return n
}

type wbLine struct {
	Type         string          `json:"type"`
	Role         string          `json:"role"`
	ID           string          `json:"id"`
	Cwd          string          `json:"cwd"`
	SessionID    string          `json:"sessionId"`
	AITitle      string          `json:"aiTitle"`
	CustomTitle  string          `json:"customTitle"`
	Content      json.RawMessage `json:"content"`
	Name         string          `json:"name"`
	Arguments    json.RawMessage `json:"arguments"`
	ProviderData struct {
		MessageID    string `json:"messageId"`
		Model        string `json:"model"`
		RequestModel string `json:"requestModelId"`
		Usage        *struct {
			Input         int       `json:"inputTokens"`
			Output        int       `json:"outputTokens"`
			InputDetails  wbDetails `json:"inputTokensDetails"`
			OldInput      int       `json:"input_tokens"`
			OldOutput     int       `json:"output_tokens"`
			OldDetails    wbDetails `json:"input_tokens_details"`
			CacheWrite    int       `json:"cacheCreationTokens"`
			OldCacheWrite int       `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"providerData"`
}

var (
	wbUsage     = []byte(`"usage"`)
	wbTitle     = []byte(`-title"`)
	wbUser      = []byte(`"role":"user"`)
	wbAssistant = []byte(`"role":"assistant"`)
	wbToolCall  = []byte(`"type":"function_call"`)
	wbCwd       = []byte(`"cwd":"`)
	wbScene     = lazyre.New(`^@[\w-]+:\S*$`)
)

func workbuddyLine(s *state, b []byte, main bool) {
	at := numTS(b)
	s.saw(at, main)
	want := bytes.Contains(b, wbUsage) ||
		bytes.Contains(b, wbToolCall) ||
		main && (bytes.Contains(b, wbTitle) || bytes.Contains(b, wbUser) || bytes.Contains(b, wbAssistant)) ||
		s.Cwd == "" && bytes.Contains(b, wbCwd)
	if !want {
		return
	}
	var l wbLine
	if json.Unmarshal(b, &l) != nil {
		return
	}
	if s.Cwd == "" && l.Cwd != "" {
		s.Cwd = l.Cwd
	}
	if s.ID == "" && l.SessionID != "" {
		s.ID = l.SessionID
	}
	p := l.ProviderData
	if m := cmp.Or(p.Model, p.RequestModel); m != "" {
		s.Model = m // the model in use, for a usage that names none
	}
	countReply := func() {
		if !main {
			return
		}
		if id := p.MessageID; id != "" {
			if s.more().ReplyMsg == id {
				return
			}
			s.own().ReplyMsg = id
		}
		s.day(dateOf(at)).Replies++
	}
	switch l.Type {
	case "custom-title":
		// named by the user: before the one WorkBuddy made
		if main && l.CustomTitle != "" {
			s.own().Custom = title(l.CustomTitle)
		}
	case "ai-title":
		if main && l.AITitle != "" {
			s.own().Named = title(l.AITitle)
		}
	case "message":
		if main && l.Role == "user" {
			if prompt := wbPrompt(l.Content); prompt != "" {
				s.day(dateOf(at)).Prompts++
				if s.more().First == "" {
					s.own().First = prompt
				}
			}
		} else if main && l.Role == "assistant" {
			countReply()
		}
	case "function_call":
		s.tool(at, l.Name, wbSkill(l.Name, l.Arguments))
		countReply()
	}
	u := p.Usage
	if u == nil {
		return
	}
	in, out := cmp.Or(u.Input, u.OldInput), cmp.Or(u.Output, u.OldOutput)
	read := u.InputDetails.sum("cached_tokens") + u.OldDetails.sum("cached_tokens")
	write := cmp.Or(u.CacheWrite, u.OldCacheWrite)
	t := Tokens{Input: max(0, in-read-write), Output: out, CacheRead: read, CacheWrite: write}
	model := cmp.Or(p.Model, p.RequestModel, s.Model, "auto")
	id := p.MessageID
	if last := s.lastMsg(); id != "" && id == last.Msg {
		// another line of the reply counted: its usage stands for the whole
		if was := s.more().MsgAt; !was.IsZero() {
			s.unuseAt(was, last.MsgModel, last.MsgUse)
		} else {
			s.unuse(last.MsgDay, last.MsgModel, last.MsgUse)
		}
	}
	*s.ownMsg() = BuddyMsg{id, model, t, dateOf(at)}
	// kept for a model billed by the hour alone, whose share in peak hours
	// it takes back
	if provider.HourBilled(model) {
		s.own().MsgAt = at
	} else if s.StateMore != nil {
		s.StateMore.MsgAt = time.Time{}
	}
	s.useAt(at, model, t)
}

// wbPrompt is the words typed in a user message: its input_text blocks,
// less what WorkBuddy put in beside them (<system-reminder>…, @scene:…),
// or a block's <user_query> when WorkBuddy wrote both in one (wbTyped).
func wbPrompt(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		if typed, _, ok := wbTyped(text); ok {
			return title(typed)
		}
		if strings.HasPrefix(strings.TrimSpace(text), "<") {
			return ""
		}
		return title(text)
	}
	var blocks []struct{ Type, Text string }
	if json.Unmarshal(content, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		t := strings.TrimSpace(b.Text)
		if b.Type != "input_text" && b.Type != "text" {
			continue
		}
		if typed, _, ok := wbTyped(t); ok {
			t = typed
		} else if strings.HasPrefix(t, "<") || wbScene.MatchString(t) {
			continue
		}
		if t != "" {
			parts = append(parts, t)
		}
	}
	return title(strings.Join(parts, " "))
}

// wbSkill is the skill a WorkBuddy, WorkBuddy AI or CodeBuddy Code
// function_call calls up: the Skill tool's skill (or name) argument, or a
// Read of a SKILL.md through magpie's skill router (routedSkill).
func wbSkill(name string, raw json.RawMessage) string {
	isSkill := strings.EqualFold(name, "skill")
	isRead := strings.EqualFold(name, "read") || strings.EqualFold(name, "read_file")
	if !isSkill && !isRead || len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		raw = json.RawMessage(s)
	}
	if isSkill {
		var a struct {
			Skill string `json:"skill"`
			Name  string `json:"name"`
		}
		if json.Unmarshal(raw, &a) != nil {
			return ""
		}
		return strings.TrimSpace(cmp.Or(a.Skill, a.Name))
	}
	var a struct {
		FilePath string `json:"file_path"`
		Path     string `json:"path"`
	}
	if json.Unmarshal(raw, &a) != nil {
		return ""
	}
	return routedSkill(cmp.Or(a.FilePath, a.Path))
}

// workbuddyMeta fills in a session's cwd from its meta file, for the lines
// that name none.
func workbuddyMeta(s *state, path string) {
	b, err := os.ReadFile(strings.TrimSuffix(path, ".jsonl") + ".meta.json")
	if err != nil {
		return
	}
	var m struct {
		Cwd string `json:"cwd"`
	}
	if json.Unmarshal(b, &m) == nil {
		s.Cwd = m.Cwd
	}
}
