package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/mcprelay"
	"github.com/yetone/magpie/internal/sessions"
)

// magpie's sessions (cryingLiu on X) are an MCP server an agent the user
// picks in Library → MCP can mount, so it can find what was said in any
// agent's session on this computer and read it: search_sessions and
// read_session, Streamable HTTP at SessionsMCPPath, served as
// SearchMCPPath is (serveMCP), to the agents on this computer alone, and
// given as `magpie mcp sessions`. It reads only the agents Settings ›
// Sessions lets magpie read (sessions.Reads), as the Sessions page does.

// SessionsMCPPath is where the sessions MCP server is served.
const SessionsMCPPath = mcprelay.SessionsPath

const (
	sessionsServerName = "magpie-sessions"
	sessionsSearchTool = "search_sessions"
	sessionsReadTool   = "read_session"
)

func (s *Server) sessionsMCP(w http.ResponseWriter, r *http.Request) {
	// what was said in this computer's agents' sessions: only an agent on
	// this computer reads it. Another computer's gateway key and a web
	// page, even one Settings lists, are turned away.
	if !local(r) || fromBrowser(r) {
		http.Error(w, "magpie's sessions MCP server answers the agents on this computer alone", http.StatusForbidden)
		return
	}
	serveMCP(w, r, "magpie's sessions", sessionsServerName, 1<<20, s.sessionsMCPCall)
}

func sessionsMCPTools() []any {
	return []any{
		map[string]any{
			"name":  sessionsSearchTool,
			"title": "Search sessions",
			"description": "Searches the sessions of every agent on this computer (Claude Code, Codex and the others magpie reads): the user's prompts, the agents' replies, and the tools they called and what the tools answered. " +
				"Use it to find an earlier conversation, a decision or a fix from another session or another agent. A session is found when one message or tool call holds every word; words in quotes must be side by side. The newest sessions come first. Read one with " + sessionsReadTool + ".",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "The words to find, each anywhere in one message or tool call; \"words in quotes\" side by side"},
					"agent": map[string]any{"type": "string", "description": "Only this agent's sessions, by its id or name (claude, codex, gemini, opencode, …)"},
					"days":  map[string]any{"type": "integer", "minimum": 1, "description": "Only sessions used in the last this many days"},
					"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": sessionsSearchMost, "default": 10},
				},
				"required": []string{"query"},
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":  sessionsReadTool,
			"title": "Read session",
			"description": "Reads a session's conversation as text: the prompts, the replies, and the tools called, shortened. " +
				"With from, it starts at that message (0 is the first); otherwise find starts a few messages before the words. " +
				"full gives each message and tool call whole, where a read otherwise cuts a message at 8000 characters.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"session":   map[string]any{"type": "string", "description": "The session, as " + sessionsSearchTool + " names it (agent:id)"},
					"find":      map[string]any{"type": "string", "description": "Show the first message or tool call that holds these words, and a few messages before it"},
					"from":      map[string]any{"type": "integer", "minimum": 0, "description": "Start at this message, as a read before says"},
					"max_chars": map[string]any{"type": "integer", "minimum": 1000, "maximum": sessions.TextReadMost, "default": sessions.TextReadChars},
					"full":      map[string]any{"type": "boolean", "default": false, "description": "Each message whole, never cut at 8000 characters"},
				},
				"required": []string{"session"},
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
	}
}

type sessionsArgs struct {
	Query    string          `json:"query"`
	Agent    string          `json:"agent"`
	Limit    flexCount       `json:"limit"`
	Days     flexCount       `json:"days"`
	Session  string          `json:"session"`
	Find     string          `json:"find"`
	From     json.RawMessage `json:"from"`
	MaxChars flexCount       `json:"max_chars"`
	Full     flexFlag        `json:"full"`
}

// flexFlag is a yes or no as a model may write it: true, or "true" or 1;
// no for anything else.
type flexFlag bool

func (f *flexFlag) UnmarshalJSON(b []byte) error {
	switch strings.Trim(strings.ToLower(string(b)), `"`) {
	case "true", "1", "yes":
		*f = true
	default:
		*f = false
	}
	return nil
}

func (s *Server) sessionsMCPCall(r *http.Request, m mcpMessage) (any, map[string]any) {
	switch m.Method {
	case "initialize":
		return map[string]any{
			"protocolVersion": mcpVersion(m),
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": sessionsServerName, "title": "Magpie Sessions", "version": Version},
			"instructions":    "What was said in every coding agent's sessions on this computer. Search it for an earlier conversation, decision or fix, in this agent or another, and read the session it is in.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": sessionsMCPTools()}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(m.Params, &p); err != nil {
			return nil, map[string]any{"code": -32602, "message": "invalid params: " + err.Error()}
		}
		var a sessionsArgs
		if len(p.Arguments) > 0 {
			if err := json.Unmarshal(p.Arguments, &a); err != nil {
				return toolResult("the arguments don't read: "+err.Error(), true), nil
			}
		}
		var said string
		var err error
		switch p.Name {
		case sessionsSearchTool:
			said, err = sessionsSearch(r, a)
		case sessionsReadTool:
			said, err = sessionsRead(a)
		default:
			return nil, map[string]any{"code": -32602, "message": "unknown tool " + p.Name + ": this server has " + sessionsSearchTool + " and " + sessionsReadTool}
		}
		if err != nil {
			return toolResult(err.Error(), true), nil
		}
		return toolResult(said, false), nil
	}
	return nil, map[string]any{"code": -32601, "message": "method not found: " + m.Method}
}

// searchSaid is sessions.SearchSaidSince; a variable for tests.
var searchSaid = func(ctx context.Context, needle, agent string, since time.Time, limit int) (sessions.SaidFound, error) {
	return sessions.SearchSaidSince(ctx, needle, agent, since, limit)
}

// sessionsSearchMost is the most hits search_sessions gives.
const sessionsSearchMost = 50

// sessionsHow is how the MCP server's texts say to ask for more.
var sessionsHow = sessions.TextHow{
	More:   fmt.Sprintf("ask for a higher limit (up to %d)", sessionsSearchMost),
	Most:   sessionsSearchMost,
	Narrow: "an agent, days, or more words",
	Read:   "Read one with " + sessionsReadTool + "(session, find).",
	From:   func(_ sessions.Session, n int) string { return fmt.Sprintf("%s with from=%d", sessionsReadTool, n) },
	Whole: func(_ sessions.Session, n int) string {
		return fmt.Sprintf("%s with from=%d, full=true", sessionsReadTool, n)
	},
}

func sessionsSearch(r *http.Request, a sessionsArgs) (string, error) {
	needle := sessions.NeedleOf(a.Query)
	if needle == "" {
		return "", errors.New("query is empty: say the words to find")
	}
	limit := min(max(int(a.Limit), 0), sessionsSearchMost)
	if limit == 0 {
		limit = 10
	}
	agent, err := sessions.AgentOf(a.Agent)
	if err != nil {
		return "", err
	}
	if agent != "" && !sessions.Reads(agent) {
		return "", fmt.Errorf("%w: %s", sessions.ErrNotRead, agent)
	}
	var since time.Time
	if a.Days > 0 {
		since = time.Now().AddDate(0, 0, -int(a.Days))
	}
	found, err := searchSaid(r.Context(), needle, agent, since, limit)
	if errors.Is(err, sessions.ErrNoWords) {
		return "", errors.New("the query has no words to find (letters or digits)")
	}
	if err != nil {
		return "", err
	}
	return sessions.SaidText(found, needle, sessionsHow), nil
}

// sessionAsked is the session named agent:id, or by the id T3 Code gives
// a thread of its own, alone or as t3code:id.
func sessionAsked(ref string) (sessions.Session, error) {
	agent, id, ok := strings.Cut(ref, ":")
	if !ok || agent == "" || id == "" {
		named := errors.New("session is agent:id, as " + sessionsSearchTool + " names it")
		if ok {
			return sessions.Session{}, named
		}
		s, found, err := sessions.FindT3Thread(ref)
		if errors.Is(err, sessions.ErrT3Unread) {
			err = fmt.Errorf("%w; %w", named, err)
		}
		if found || err != nil {
			return s, err
		}
		return sessions.Session{}, named
	}
	agent, err := sessions.AgentOf(agent)
	if err != nil {
		return sessions.Session{}, err
	}
	if agent == "t3code" {
		if s, found, err := sessions.FindT3Thread(id); found || err != nil {
			return s, err
		}
	}
	if !sessions.Reads(agent) {
		return sessions.Session{}, sessions.ErrNotRead
	}
	s, found := sessions.Find(agent, id)
	if !found {
		return sessions.Session{}, fmt.Errorf("no session %s", ref)
	}
	return s, nil
}

func sessionsRead(a sessionsArgs) (string, error) {
	s, err := sessionAsked(strings.TrimSpace(a.Session))
	if err != nil {
		return "", err
	}
	how := sessionsHow
	if a.Full {
		// the next read keeps each message whole too
		how.From = func(_ sessions.Session, n int) string {
			return fmt.Sprintf("%s with from=%d, full=true", sessionsReadTool, n)
		}
	}
	ask := sessions.ReadAsk{Find: a.Find, MaxChars: int(a.MaxChars), Whole: bool(a.Full)}
	if from := searchCountArg(a.From); from != nil && *from >= 0 {
		ask.From, ask.FromSet = *from, true
	}
	return sessions.SessionText(s, ask, how)
}
