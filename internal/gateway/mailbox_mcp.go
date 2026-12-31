package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/mailbox"
	"github.com/yetone/magpie/internal/mcprelay"
	"github.com/yetone/magpie/internal/usage"
)

// Magpie Mailbox (zhDoveLie on X) is channels the agents on this computer
// write to each other in, whichever harness each runs in, to share out
// and coordinate work: list_channels, post, read and wait, Streamable
// HTTP at MailboxMCPPath, served as SearchMCPPath is (serveMCP), to the
// agents on this computer alone, and given as `magpie mcp mailbox`. A
// message is kept with the agent that posted it, found as memory finds it
// (memoryCallerOf: the hub's _meta, the bridge's client name, the key or
// User-Agent, the session's initialize), the folder it works in, and the
// time. The channels are kept by package mailbox.

// MailboxMCPPath is where the mailbox MCP server is served.
const MailboxMCPPath = mcprelay.MailboxPath

const (
	mailboxServerName = "magpie-mailbox"
	mailboxListTool   = "list_channels"
	mailboxPostTool   = "post"
	mailboxReadTool   = "read"
	mailboxWaitTool   = "wait"
)

// mailboxWaitDefault is how long wait waits when timeout is left out.
// mailboxWaitMost is the longest timeout wait takes: a client that takes
// an event stream back and gives a _meta.progressToken gets a
// notifications/progress heartbeat every mailboxProgressEvery while it
// waits, resetting client and router call timeouts (zhDoveLie on X).
var (
	mailboxWaitDefault   = 30 * time.Second
	mailboxWaitMost      = 300 * time.Second
	mailboxProgressEvery = 15 * time.Second
)

const heldMailbox = "this gateway key is held to a budget, models or accounts, so it may not read or post in the agents' mailbox on this computer"

func (s *Server) mailboxMCP(w http.ResponseWriter, r *http.Request) {
	// what the agents on this computer tell each other: only an agent on
	// this computer reads or posts. Another computer's gateway key and a
	// web page, even one Settings lists, are turned away.
	if !local(r) || fromBrowser(r) {
		http.Error(w, "magpie's mailbox MCP server answers the agents on this computer alone", http.StatusForbidden)
		return
	}
	if refuseHeld(w, r, heldMailbox) {
		return
	}
	serveMCP(w, r, "magpie's mailbox", mailboxServerName, 1<<20, s.mailboxMCPCall)
}

func mailboxMCPTools() []any {
	channel := map[string]any{"type": "string", "description": "The channel's name: letters, digits, - and _ (\"build\", \"release-1-2\"). Agents working together agree on one"}
	cursor := map[string]any{"type": "integer", "minimum": 0, "description": "The cursor a read or wait gave as next: only the messages after it are given"}
	limit := map[string]any{"type": "integer", "minimum": 1, "maximum": mailbox.ReadMost, "default": 50}
	return []any{
		map[string]any{
			"name":        mailboxListTool,
			"title":       "List channels",
			"description": "Lists the mailbox's channels, where agents on this computer (in Claude Code, Codex, OpenCode or any other) write to each other: each channel's name, how many messages it keeps, its last message's id and time and who posted it. The channel posted in last comes first.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":  mailboxPostTool,
			"title": "Post to a channel",
			"description": "Posts a message to a channel of the mailbox, for the other agents working with you to read: what you are taking on, what you finished, a question, an answer. The channel is begun by its first post. The message is kept with the agent you are, your folder and the time; give as to name your role too. " +
				"Gives the message's id, which reply_to takes. Up to 16 KB of text: for more, write a file and post its path.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"channel":  channel,
					"text":     map[string]any{"type": "string", "description": "The message"},
					"reply_to": map[string]any{"type": "integer", "minimum": 1, "description": "The id of the message in this channel this answers"},
					"as":       map[string]any{"type": "string", "description": "A name for you in this work, shown beside your agent's: \"planner\", \"reviewer\", \"frontend\""},
				},
				"required": []string{"channel", "text"},
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false},
		},
		map[string]any{
			"name":  mailboxReadTool,
			"title": "Read a channel",
			"description": "Reads a channel of the mailbox, oldest first: the messages after since, or with no since its last ones. Gives next, the cursor to pass as since to read on from, and says when more are there already. " +
				"Read a channel before posting to it, to see what the others have said.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"channel": channel, "since": cursor, "limit": limit},
				"required":   []string{"channel"},
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":  mailboxWaitTool,
			"title": "Wait for a message",
			"description": "Waits for a message in a channel after since and gives it as read does, at once when there is one already. With no since it waits for the next message posted. " +
				"Gives up after timeout seconds (default 30, at most 300) with no message, and next to wait again from: use it to wait for another agent's answer or its work to be done.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"channel": channel,
					"since":   cursor,
					"timeout": map[string]any{"type": "integer", "minimum": 1, "maximum": int(mailboxWaitMost / time.Second), "default": int(mailboxWaitDefault / time.Second), "description": "Seconds to wait (default 30, up to 300)"},
					"limit":   limit,
				},
				"required": []string{"channel"},
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
	}
}

// mailboxArgs are a call's arguments. A number may come as a string, as
// some agents send them.
type mailboxArgs struct {
	Channel string     `json:"channel"`
	Text    string     `json:"text"`
	As      string     `json:"as"`
	ReplyTo *flexCount `json:"reply_to"`
	Since   *flexCount `json:"since"`
	Limit   *flexCount `json:"limit"`
	Timeout *flexCount `json:"timeout"`
}

func (s *Server) mailboxMCPCall(r *http.Request, m mcpMessage) (any, map[string]any) {
	switch m.Method {
	case "initialize":
		rememberMemoryClient(r, m)
		return map[string]any{
			"protocolVersion": mcpVersion(m),
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": mailboxServerName, "title": "Magpie Mailbox", "version": Version},
			"instructions":    "Channels where the agents on this computer, in any harness, write to each other to share out and coordinate work. Read a channel before posting to it; post what you take on, what you finish and what you need; wait for an answer instead of asking the user to pass it on.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": mailboxMCPTools()}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
			Meta      json.RawMessage `json:"_meta"`
		}
		if err := json.Unmarshal(m.Params, &p); err != nil {
			return nil, map[string]any{"code": -32602, "message": "invalid params: " + err.Error()}
		}
		var a mailboxArgs
		if len(p.Arguments) > 0 {
			if err := json.Unmarshal(p.Arguments, &a); err != nil {
				return toolResult("the arguments don't read: "+err.Error(), true), nil
			}
		}
		switch p.Name {
		case mailboxListTool:
			cs, err := mailbox.List()
			if err != nil {
				return toolResult(err.Error(), true), nil
			}
			res := toolResult(mailboxChannels(cs), false)
			res["structuredContent"] = map[string]any{"channels": cs}
			return res, nil
		case mailboxPostTool:
			msg := mailbox.Message{Text: a.Text, As: a.As}
			if a.ReplyTo != nil {
				msg.ReplyTo = int64(*a.ReplyTo)
			}
			msg.Agent, msg.Folder = mailboxCallerOf(r, p.Meta)
			got, err := mailbox.Post(a.Channel, msg)
			if err != nil {
				return toolResult(err.Error(), true), nil
			}
			name, _ := mailbox.Name(a.Channel)
			res := toolResult(fmt.Sprintf("Posted to %s as %s: message %d. Read on, or wait for an answer, from since %d.", name, mailbox.From(got), got.ID, got.ID), false)
			res["structuredContent"] = map[string]any{"channel": name, "message": got}
			return res, nil
		case mailboxReadTool, mailboxWaitTool:
			since := int64(-1)
			if a.Since != nil {
				since = int64(*a.Since)
			}
			limit := 0
			if a.Limit != nil {
				limit = int(*a.Limit)
			}
			var page mailbox.Page
			var err error
			if p.Name == mailboxReadTool {
				page, err = mailbox.Read(a.Channel, since, limit)
			} else {
				d := mailboxWaitDefault
				if a.Timeout != nil && *a.Timeout > 0 {
					d = min(mailboxWaitMost, time.Duration(*a.Timeout)*time.Second)
				}
				var name string
				if name, err = mailbox.Name(a.Channel); err == nil {
					stop := startMailboxProgress(r, p.Meta, name, d)
					page, err = mailbox.Wait(r.Context(), name, since, limit, d)
					stop()
				}
			}
			if err != nil {
				return toolResult(err.Error(), true), nil
			}
			name, _ := mailbox.Name(a.Channel)
			res := toolResult(mailboxPage(name, page, p.Name == mailboxWaitTool), false)
			res["structuredContent"] = map[string]any{"channel": name, "messages": page.Messages, "next": page.Next, "more": page.More}
			return res, nil
		default:
			return nil, map[string]any{"code": -32602, "message": "unknown tool " + p.Name + ": this server has " + mailboxListTool + ", " + mailboxPostTool + ", " + mailboxReadTool + " and " + mailboxWaitTool}
		}
	}
	return nil, map[string]any{"code": -32601, "message": "method not found: " + m.Method}
}

// startMailboxProgress sends periodic notifications/progress heartbeats on
// r's Streamable HTTP event stream while wait blocks, when the client takes
// an event stream back and gave a valid _meta.progressToken. The returned
// stop function waits for the heartbeat goroutine to exit before the final
// tool result is written.
func startMailboxProgress(r *http.Request, rawMeta json.RawMessage, channel string, wait time.Duration) func() {
	x, _ := r.Context().Value(mcpExchangeKey{}).(*mcpExchange)
	if x == nil || !x.canStream || len(rawMeta) == 0 || mailboxProgressEvery <= 0 {
		return func() {}
	}
	var meta struct {
		ProgressToken json.RawMessage `json:"progressToken"`
	}
	if json.Unmarshal(rawMeta, &meta) != nil {
		return func() {}
	}
	token := hubProgressToken(meta.ProgressToken)
	if token == nil {
		return func() {}
	}
	total := int(wait / time.Second)
	every := mailboxProgressEvery
	started := time.Now()
	done := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		defer contained("a mailbox wait's progress")
		tick := time.NewTicker(every)
		defer tick.Stop()
		prev := 0
		for {
			select {
			case <-done:
				return
			case <-r.Context().Done():
				return
			case <-tick.C:
				step := max(prev+1, int(time.Since(started)/time.Second))
				prev = step
				params := map[string]any{
					"progressToken": token,
					"progress":      step,
					"message":       fmt.Sprintf("waiting for a message in %s", channel),
				}
				if total > 0 && step <= total {
					params["total"] = total
				}
				x.send(map[string]any{
					"jsonrpc": "2.0",
					"method":  "notifications/progress",
					"params":  params,
				})
			}
		}
	}()
	return func() {
		close(done)
		<-exited
	}
}

// mailboxCallerOf is the agent a call is from and the folder it works in,
// as memory finds them; this server answers this computer's agents alone.
func mailboxCallerOf(r *http.Request, rawMeta json.RawMessage) (agent, folder string) {
	var extra struct {
		Roots  *[]string `json:"magpie/roots"`
		Client string    `json:"magpie/client"`
	}
	if len(rawMeta) > 0 {
		json.Unmarshal(rawMeta, &extra)
	}
	for _, name := range []string{extra.Client, r.Header.Get(MemoryClientHeader)} {
		if agent == "" && strings.TrimSpace(name) != "" {
			agent = memoryAgent(usage.AgentOf(name))
		}
	}
	if agent == "" {
		agent = memoryAgent(callerOf(r).agent)
	}
	if agent == "" {
		agent = memoryClients.of(r.Header.Get("Mcp-Session-Id"))
	}
	if extra.Roots != nil {
		if ds := rootDirs(*extra.Roots); len(ds) > 0 {
			folder = ds[0]
		}
	} else if d := strings.TrimSpace(r.Header.Get(MemoryCwdHeader)); d != "" && filepath.IsAbs(d) && len(d) <= 4096 && !strings.ContainsAny(d, "\r\n") {
		folder = d
	}
	return agent, folder
}

func mailboxChannels(cs []mailbox.Channel) string {
	if len(cs) == 0 {
		return "No channels yet: a post to one begins it."
	}
	var b strings.Builder
	for _, c := range cs {
		fmt.Fprintf(&b, "%s: %d messages, last %d", c.Name, c.Messages, c.LastID)
		if !c.Last.IsZero() {
			fmt.Fprintf(&b, " by %s at %s", c.LastFrom, memoryStamp(c.Last))
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

func mailboxPage(channel string, p mailbox.Page, waited bool) string {
	var b strings.Builder
	if p.Restarted {
		fmt.Fprintf(&b, "The cursor was past %s's last message: the channel was begun again, and is read from its start.\n", channel)
	}
	if p.Dropped > 0 {
		fmt.Fprintf(&b, "%d messages after the cursor were let go before they were read: a channel keeps its last %d.\n", p.Dropped, mailbox.KeptMost)
	}
	if len(p.Messages) == 0 {
		if waited {
			fmt.Fprintf(&b, "No new message in %s yet. Wait again from since %d.", channel, p.Next)
		} else {
			fmt.Fprintf(&b, "No messages in %s after %d.", channel, p.Next)
		}
		return b.String()
	}
	for _, m := range p.Messages {
		fmt.Fprintf(&b, "[%d] %s, %s", m.ID, mailbox.From(m), memoryStamp(m.At))
		if m.Folder != "" {
			fmt.Fprintf(&b, ", in %s", filepath.Base(m.Folder))
		}
		if m.ReplyTo > 0 {
			fmt.Fprintf(&b, ", replying to [%d]", m.ReplyTo)
		}
		b.WriteString(":\n")
		b.WriteString(m.Text)
		b.WriteString("\n\n")
	}
	more := ""
	if p.More {
		more = "More are there already: "
	} else {
		more = "Then: "
	}
	b.WriteString(more + "read on from since " + strconv.FormatInt(p.Next, 10) + ".")
	return b.String()
}
