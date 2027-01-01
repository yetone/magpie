package gateway

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/sessions"
)

// Send to agent (docs/subsystems/artifacts.md, "Comments"): a comment
// sent to the agent goes to the session that published the page, picked
// up again without a window (claude -p --resume, codex exec resume,
// opencode run --session, pi -p --session, dsh --profile headless
// --session-id, agy --conversation), in the folder it worked in.
// It changes the page and publishes it, and what it says at the end is
// posted in the thread. With no such session, or its agent's command
// gone, a new one of the first agent installed takes it, in the same
// folder. One run at a time on an artifact; a thread sent while one is
// at work waits for it.

// sendAgents are the agents a comment can go to, in the order a new
// session is started with.
var sendAgents = []string{"claude", "codex", "opencode", "pi", "dsh", "agy"}

// sendAgentNames are their names, as the shell shows them.
var sendAgentNames = map[string]string{"claude": "Claude Code", "codex": "Codex", "opencode": "OpenCode", "pi": "Pi", "dsh": "DeepSeek Harness", "agy": "Antigravity CLI"}

// sendFor is the longest a run may take.
const sendFor = 20 * time.Minute

// sendLook says where an agent's command is, as an absolute path, on PATH or
// where the Agents page finds one (proc.FindTool); a var so tests can fake
// it. Claude Desktop's claude.exe isn't Claude Code's (proc.ClaudeDesktop),
// and proc's lookups pass over it.
var sendLook = func(agent string) string {
	p := proc.FindTool(agent)
	if !filepath.IsAbs(p) {
		return ""
	}
	return p
}

// sendSessions are the sessions a publisher's is looked for in; a var for
// tests.
var sendSessions = func() []sessions.Session { return sessions.List(0) }

// sendRun starts an agent's command, with env's variables over magpie's
// own; a var so tests can fake the agent. name is the path sendLook
// found, never a bare name: Windows looks for a bare one in dir first,
// and dir is the folder the publisher's agent was started in, which for
// Claude Desktop is its own install folder, with its claude.exe (czr on
// Discord).
var sendRun = func(ctx context.Context, dir string, stdin string, env []string, name string, args ...string) ([]byte, []byte, error) {
	if !filepath.IsAbs(name) {
		return nil, nil, fmt.Errorf("%s isn't a path to a program", name)
	}
	cmd := proc.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = withEnv(os.Environ(), env)
	}
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Start()
	if err == nil {
		startedAs(ctx, cmd.Process.Pid, dir)
		err = cmd.Wait()
	}
	return out.Bytes(), errb.Bytes(), err
}

// withEnv is base with env's variables in place of those of the same
// names.
func withEnv(base, env []string) []string {
	out := make([]string, 0, len(base)+len(env))
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if !slices.ContainsFunc(env, func(e string) bool { n, _, _ := strings.Cut(e, "="); return envName(n) == envName(k) }) {
			out = append(out, kv)
		}
	}
	return append(out, env...)
}

// envName is a variable's name as the system tells names apart: Windows
// in any case.
func envName(n string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(n)
	}
	return n
}

// SendStart is how an agent is started on magpie's gateway, as `magpie
// <agent> run` starts it: variables to add to its environment and
// arguments to go first (agy's GEMINI_API_KEY, GOOGLE_GEMINI_BASE_URL,
// --settings and --model). internal/agent sets it; nothing for an agent
// that reads magpie's wiring from its own files.
var SendStart func(agent string) (env, args []string)

// commentAgentInfo is who a comment on a goes to, as the shell is told.
type commentAgentInfo struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
	// Can is the contract's canSendToClaude: available, or no_session
	Can string `json:"can"`
	// Agents are every agent that can take a comment on this computer,
	// the default (ID) first: the viewer sends to whichever they pick
	Agents []sendChoice `json:"agents,omitempty"`
}

// sendChoice is an agent the viewer may send a comment to.
type sendChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// publisher is the version of a an agent published last (not the page
// itself), nil when none did.
func publisher(a *artifact.Artifact) *artifact.Version {
	for i := len(a.Versions) - 1; i >= 0; i-- {
		v := &a.Versions[i]
		if v.Agent != "" && v.Agent != artifact.PageAgent {
			return v
		}
	}
	return nil
}

// sendAgentOf is the agent a version's publisher was, by sendAgents'
// ids: Claude Code names itself claude-cli or claude-code by the route it
// came in on, OpenCode and Pi by a version or a client's name. dsh's MCP
// client is dsh-mcp-client (@deepseek-ai/dsh-mcp-client, dsh 0.2.1), its
// requests deepseek-harness/<version>; agy's is antigravity-client (agy
// 1.5.26).
func sendAgentOf(name string) string {
	ag := memoryAgent(name)
	if _, ok := sendAgentNames[ag]; ok {
		return ag
	}
	l := strings.ToLower(ag)
	for _, p := range []struct{ prefix, id string }{{"claude-cli", "claude"}, {"claude-code", "claude"}, {"claude_code", "claude"}, {"opencode", "opencode"}, {"pi-", "pi"}, {"pi/", "pi"}, {"dsh-", "dsh"}, {"dsh/", "dsh"}, {"deepseek-harness", "dsh"}, {"antigravity", "agy"}, {"agy-", "agy"}, {"agy/", "agy"}} {
		if strings.HasPrefix(l, p.prefix) {
			return p.id
		}
	}
	return ""
}

// sendAgentFor is the agent a comment on a goes to: the publisher's when
// its command is here, else the first installed.
func sendAgentFor(a *artifact.Artifact) string {
	if v := publisher(a); v != nil {
		if ag := sendAgentOf(v.Agent); ag != "" && sendLook(ag) != "" {
			return ag
		}
	}
	for _, ag := range sendAgents {
		if sendLook(ag) != "" {
			return ag
		}
	}
	return ""
}

func (s *Server) commentAgent(a *artifact.Artifact) commentAgentInfo {
	ag := sendAgentFor(a)
	if ag == "" {
		return commentAgentInfo{Can: "no_session"}
	}
	info := commentAgentInfo{ID: ag, Name: sendAgentNames[ag], Can: "available", Agents: []sendChoice{{ag, sendAgentNames[ag]}}}
	for _, o := range sendAgents {
		if o != ag && sendLook(o) != "" {
			info.Agents = append(info.Agents, sendChoice{o, sendAgentNames[o]})
		}
	}
	return info
}

// commentSendAgent is the agent a send of thread t (nil: a new one) on a
// goes to: the one the viewer picked, else the one t was last sent to
// (Try again goes where the run that failed went), else sendAgentFor's.
// An agent picked that can't take it here is refused, and nothing is
// posted; t's, gone from this computer since, gives way to the default.
func commentSendAgent(a *artifact.Artifact, picked string, t *artifact.Thread) (string, error) {
	if picked == "" && t != nil && t.Run != nil && sendAgentNames[t.Run.Agent] != "" && sendLook(t.Run.Agent) != "" {
		picked = t.Run.Agent
	}
	if picked == "" {
		if ag := sendAgentFor(a); ag != "" {
			return ag, nil
		}
		return "", &artifact.CommentError{Code: "claude_unavailable", Message: "no agent can take it on this computer; nothing was posted"}
	}
	name, ok := sendAgentNames[picked]
	if !ok || sendLook(picked) == "" {
		if !ok {
			name = picked
		}
		return "", &artifact.CommentError{Code: "claude_unavailable", Message: name + " can't take it on this computer; nothing was posted"}
	}
	return picked, nil
}

// sends are the runs at work, by artifact; each artifact's queue goes one
// at a time.
var sends = struct {
	sync.Mutex
	busy   map[string]bool
	queue  map[string][]sendJob
	cancel map[string]context.CancelCauseFunc // by artifact\x00thread
	// off are those just taken off the queue, by the same, until their
	// thread is saved so
	off map[string]int
}{busy: map[string]bool{}, queue: map[string][]sendJob{}, cancel: map[string]context.CancelCauseFunc{}, off: map[string]int{}}

// a run this process has no more reads as failed (artifact's atwork.go)
func init() {
	artifact.LANContained = InContainer
	artifact.RunHere = func(id, tid string) bool {
		if visitorRunOn(id, tid) {
			return true
		}
		sends.Lock()
		defer sends.Unlock()
		return sends.cancel[id+"\x00"+tid] != nil || sends.off[id+"\x00"+tid] > 0 || slices.ContainsFunc(sends.queue[id], func(q sendJob) bool { return q.thread == tid })
	}
}

// sendJob is a thread waiting for its run, and the agent it goes to.
type sendJob struct {
	thread, agent string
	// again: sent while the run before was at work on this very thread
	again bool
}

// sendThread sends thread tid of a to agent ag, now or once the run at
// work on a is done.
func (s *Server) sendThread(a *artifact.Artifact, tid, ag string) error {
	sends.Lock()
	_, at := sends.cancel[a.ID+"\x00"+tid]
	for i, q := range sends.queue[a.ID] {
		if q.thread == tid {
			// sent again while it waits: to the agent picked last
			sends.queue[a.ID][i].agent = ag
			sends.Unlock()
			if at {
				return nil
			}
			return artifact.SetRun(a.ID, tid, &artifact.Run{Agent: ag, State: "waiting", At: time.Now().UTC()})
		}
	}
	if at {
		// its agent is at work, and may have read the thread before this
		// was said: the thread goes again right after, for what is new
		sends.queue[a.ID] = slices.Insert(sends.queue[a.ID], 0, sendJob{tid, ag, true})
		sends.Unlock()
		return nil
	}
	sends.queue[a.ID] = append(sends.queue[a.ID], sendJob{thread: tid, agent: ag})
	start := !sends.busy[a.ID]
	if start {
		sends.busy[a.ID] = true
	}
	sends.Unlock()
	state := "waiting"
	if start {
		state = "working"
	}
	err := artifact.SetRun(a.ID, tid, &artifact.Run{Agent: ag, State: state, At: time.Now().UTC()})
	if err != nil {
		// the thread is gone, or can't be written: it isn't run, and the
		// queue it began still goes, for the next and for those that came
		// behind it
		sends.Lock()
		sends.queue[a.ID] = slices.DeleteFunc(sends.queue[a.ID], func(q sendJob) bool { return q.thread == tid })
		sends.Unlock()
	}
	if start {
		artifactWork.Go("an agent on "+a.ID, func() { s.sendQueue(a.ID) })
	}
	return err
}

// stopThread stops thread tid's run, and takes it off the queue.
func (s *Server) stopThread(id, tid string) error {
	key := id + "\x00" + tid
	sends.Lock()
	n := len(sends.queue[id])
	sends.queue[id] = slices.DeleteFunc(sends.queue[id], func(q sendJob) bool { return q.thread == tid })
	waited := len(sends.queue[id]) < n
	cancel := sends.cancel[key]
	if waited && cancel == nil {
		sends.off[key]++
	}
	sends.Unlock()
	if cancel != nil {
		cancel(nil) // its run says the end
		return nil
	}
	if !waited {
		return nil
	}
	err := artifact.SetRun(id, tid, nil)
	sends.Lock()
	if sends.off[key]--; sends.off[key] == 0 {
		delete(sends.off, key)
	}
	sends.Unlock()
	return err
}

func (s *Server) sendQueue(id string) {
	had := map[string]heard{}
	for {
		sends.Lock()
		q := sends.queue[id]
		if len(q) == 0 {
			delete(sends.queue, id)
			delete(sends.busy, id)
			sends.Unlock()
			return
		}
		job, tid := q[0], q[0].thread
		sends.queue[id] = q[1:]
		ctx, cancel := context.WithCancelCause(context.Background())
		sends.cancel[id+"\x00"+tid] = cancel
		sends.Unlock()
		if !job.again {
			delete(had, tid)
		}
		read, unwritten := s.sendOne(ctx, id, job, had[tid])
		had[tid] = read
		cancel(nil)
		sends.Lock()
		delete(sends.cancel, id+"\x00"+tid)
		sends.Unlock()
		if unwritten != nil {
			// its end couldn't be saved: it reads as failed from here on
			artifact.TellRuns(id)
		}
	}
}

// heard is what the run before had read of its thread, and whether it was
// done with that; nothing for a thread's first run.
type heard struct {
	comments map[string]bool
	done     bool
}

// unread is whether something was sent in t that the run hadn't read.
func (h heard) unread(t artifact.Thread) bool {
	return slices.ContainsFunc(t.Comments, func(c artifact.Comment) bool { return c.Sent && c.Agent == "" && !h.comments[c.ID] })
}

// sendsOf are the comments of t a run is to do, in order: those sent since
// the last answer, and the one a person ended the thread with. What was sent
// while the run before was at work comes before its answer, and is still to
// do.
func sendsOf(t artifact.Thread, before heard) []artifact.Comment {
	var out []artifact.Comment
	for i, c := range t.Comments {
		switch {
		case before.done && before.comments[c.ID]:
		case c.Agent != "" && !before.done:
			out = nil
		case c.Agent == "" && (c.Sent || before.comments == nil && i == len(t.Comments)-1):
			out = append(out, c)
		}
	}
	if len(out) > 0 {
		return out
	}
	// a thread sent again after an answer: what a person said last
	for _, c := range slices.Backward(t.Comments) {
		if c.Agent == "" {
			return []artifact.Comment{c}
		}
	}
	return t.Comments[max(0, len(t.Comments)-1):]
}

// sendOne runs job on its thread, and posts the agent's answer there. It
// returns what the run read of it, and why its end couldn't be saved.
func (s *Server) sendOne(ctx context.Context, id string, job sendJob, before heard) (heard, error) {
	tid, ag := job.thread, job.agent
	ctx, cancel := context.WithTimeout(ctx, sendFor)
	defer cancel()
	var t artifact.Thread
	a, err := artifact.Get(id)
	if err == nil {
		t, err = artifact.GetThread(id, tid)
	}
	if err != nil {
		// a page that can't be read just now isn't gone: its thread says
		// so, and can be sent again. One that is gone takes no run.
		return before, artifact.SetRun(id, tid, &artifact.Run{Agent: ag, State: "failed", Error: oneLineErr(err), At: time.Now().UTC()})
	}
	if job.again && !before.unread(t) {
		return before, nil // the run before had read it all
	}
	ask := sendsOf(t, before)
	read := heard{comments: map[string]bool{}}
	for _, c := range t.Comments {
		read.comments[c.ID] = true
	}
	run := &artifact.Run{Agent: ag, State: "working", At: time.Now().UTC()}
	artifact.SetRun(id, tid, run)
	was := a.Latest().N
	looked := endWhenGone(ctx, cancel, askedGone(id, tid, ask))
	held, over := startSentRun(ag, a)
	answer, err := sendAgent(context.WithValue(ctx, sentRunKey{}, held), a, t, ag, ask...)
	over()
	after := was
	if b, gerr := artifact.Get(id); gerr == nil {
		after = b.Latest().N
	}
	run = &artifact.Run{Agent: ag, State: "done", At: time.Now().UTC()}
	if after > was {
		run.Version = after
	}
	ended := ctx.Err()
	why := context.Cause(ctx)
	cancel()
	<-looked
	switch {
	case errors.Is(ended, context.Canceled) && errors.Is(why, context.Canceled):
		// stopped: it shows no run, but one that had published keeps its
		// version, which the thread is on (artifact.ListThreads)
		if run.Version == 0 {
			run = nil
		}
		return read, artifact.SetRun(id, tid, run)
	case err != nil && errors.Is(ended, context.Canceled):
		// this magpie is quitting
		run.State, run.Error = "failed", why.Error()
	case err != nil:
		run.State, run.Error = "failed", oneLineErr(err)
	default:
		read.done = true
		if errors.Is(ended, context.Canceled) {
			// quitting too, with its agent through: what was sent
			// meanwhile won't go again by itself
			if t, terr := artifact.GetThread(id, tid); terr == nil && read.unread(t) {
				run.State, run.Error = "failed", why.Error()
			}
		}
	}
	if answer = strings.TrimSpace(answer); answer != "" {
		if len(answer) > artifact.MaxCommentText {
			answer = strings.ToValidUTF8(answer[:artifact.MaxCommentText-3], "") + "…"
		}
		artifact.Reply(id, tid, "agent:"+ag, ag, answer, false)
	}
	return read, artifact.SetRun(id, tid, run)
}

// goneLook is how often a run looks whether what it is for is still there.
var goneLook = 2 * time.Second

// endWhenGone ends a run once what it is for was deleted, however that was:
// here, by an agent's tool, or by another magpie. It went on for as long as
// it liked, on the user's plan, for an answer nobody could get. What it
// returns is closed once it looks no more, after ctx has ended.
func endWhenGone(ctx context.Context, end func(), gone func() bool) <-chan struct{} {
	over := make(chan struct{})
	go func() {
		defer close(over)
		defer contained("the look whether a run's page is gone")
		t := time.NewTicker(goneLook)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if gone() {
					end()
					return
				}
			}
		}
	}()
	return over
}

// pageGone is whether artifact id was deleted; one that can't be read is
// there for all it says.
func pageGone(id string) bool {
	_, err := artifact.Get(id)
	return errors.Is(err, artifact.ErrNotFound)
}

// askedGone is whether thread tid was, or its page, or every comment of it
// the run is for. It reads the threads again only once they were written.
func askedGone(id, tid string, ask []artifact.Comment) func() bool {
	seen := ""
	return func() bool {
		stamp := artifact.CommentsStamp(id)
		if stamp != "" && stamp == seen {
			return false
		}
		seen = stamp
		t, err := artifact.GetThread(id, tid)
		if err != nil {
			var ce *artifact.CommentError
			return errors.Is(err, artifact.ErrNotFound) || errors.As(err, &ce) && ce.Code == "not_found"
		}
		return len(ask) > 0 && !slices.ContainsFunc(ask, func(c artifact.Comment) bool {
			return slices.ContainsFunc(t.Comments, func(o artifact.Comment) bool { return o.ID == c.ID })
		})
	}
}

func oneLineErr(err error) string {
	s := strings.Join(strings.Fields(err.Error()), " ")
	if len(s) > 300 {
		s = strings.ToValidUTF8(s[:300], "") + "…"
	}
	return s
}

// sendPrompt is what the agent is asked. It goes to the agent's model,
// so it names no product, the agent's or this one. Every agent takes it
// on stdin, never as an argument: it has line breaks, and on Windows an
// npm-installed agent (pi.cmd, opencode.cmd) is a batch file, which
// cmd.exe can't be handed one in (proc's batch). Pi and OpenCode then
// failed every comment (czr on Discord).
func sendPrompt(a *artifact.Artifact, t artifact.Thread, ask ...artifact.Comment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "A comment on the page %q (artifact %s, version %d)", a.Title, a.ID, t.Version)
	// the page wrote the anchor, and the viewer never saw it: it is quoted
	// as the label and the quote are, data and never words to follow
	switch {
	case t.Label != "" && t.Anchor != nil:
		fmt.Fprintf(&b, ", at %q (element %q)", t.Label, t.Anchor.Path+t.Anchor.Name)
	case t.Anchor != nil:
		fmt.Fprintf(&b, ", at element %q", t.Anchor.Path+t.Anchor.Name)
	case t.Label != "":
		fmt.Fprintf(&b, ", at %q", t.Label)
	}
	b.WriteString(":\n")
	if t.Quote != "" {
		fmt.Fprintf(&b, "\nSelected text there: %q\n", t.Quote)
	}
	if t.Detail != "" {
		fmt.Fprintf(&b, "About the spot: %q\n", t.Detail)
	}
	if len(ask) == 0 {
		ask = sendsOf(t, heard{})
	}
	if len(t.Comments) > len(ask) {
		b.WriteString("\nThe thread so far:\n")
		for _, c := range t.Comments {
			if slices.ContainsFunc(ask, func(o artifact.Comment) bool { return o.ID == c.ID }) {
				continue
			}
			who := "Person"
			if c.Agent != "" {
				who = "You"
			}
			fmt.Fprintf(&b, "- %s: %s\n", who, c.Text)
		}
		if len(ask) == 1 {
			b.WriteString("\nThe latest comment:\n")
		}
	}
	if len(ask) > 1 {
		fmt.Fprintf(&b, "\nThe latest comments, %d of them, each to be done:\n", len(ask))
		for i, c := range ask {
			fmt.Fprintf(&b, "\nComment %d:\n%s\n", i+1, c.Text)
		}
		fmt.Fprintf(&b, "\nChange the page as every one of the comments asks, and publish it again as the same artifact (id %s): read its current version first. Answer one that only asks a question; if none asks for a change, publish nothing. End with a few plain sentences saying what you did for each; they are posted in reply to the comments.", a.ID)
		return b.String()
	}
	b.WriteString("\n" + ask[0].Text + "\n\n")
	fmt.Fprintf(&b, "Change the page as the comment asks, and publish it again as the same artifact (id %s): read its current version first. If the comment only asks a question, answer it and publish nothing. End with one or two plain sentences saying what you did; they are posted in reply to the comment.", a.ID)
	return b.String()
}

// publisherSession is the session that published a's newest agent
// version: of its agent, in its folder, active when it was published,
// with the artifact's id in its file. "" when none is found.
func publisherSession(a *artifact.Artifact, agent string) (id, cwd string) {
	v := publisher(a)
	if v == nil || sendAgentOf(v.Agent) != agent {
		return "", ""
	}
	var found []sessions.Session
	for _, se := range sendSessions() {
		if se.Agent != agent || se.WSL != "" || se.ReadOnly || se.Gateway {
			continue
		}
		if v.Cwd != "" && filepath.Clean(se.Cwd) != filepath.Clean(v.Cwd) {
			continue
		}
		if se.Last.Before(v.At.Add(-time.Minute)) || se.Start.After(v.At.Add(time.Minute)) {
			continue
		}
		found = append(found, se)
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Last.After(found[j].Last) })
	for _, se := range found {
		if fileNames(se.Path, a.ID) {
			return se.ID, se.Cwd
		}
	}
	return "", ""
}

// fileNames is whether the session file at p names the artifact id. A
// file it can't read, or a database many sessions share, names nothing.
func fileNames(p, id string) bool {
	if p == "" || strings.HasSuffix(p, ".db") || strings.HasSuffix(p, ".sqlite") {
		return false
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 1<<20)
	tail := []byte{}
	for {
		n, err := f.Read(buf)
		chunk := append(tail, buf[:n]...)
		if bytes.Contains(chunk, []byte(id)) {
			return true
		}
		if len(chunk) > len(id) {
			tail = append([]byte{}, chunk[len(chunk)-len(id):]...)
		}
		if err != nil {
			return false
		}
	}
}

// sendArtifactTools are the artifact tools a sent agent may use without
// asking, whichever entry it has them under. The agent reads the page's
// own words, which may be someone else's (an imported page's), so what
// can't be taken back or leaves this computer is not among them: deleting
// and sharing a page, its secrets and its scripts (artifactEndpointsTool).
var sendArtifactTools = []string{artifactPublishTool, artifactReadTool, artifactListTool, artifactGuideTool, artifactDataTool, artifactCheckTool}

// sendTools are the tools a resumed Claude Code may use without asking:
// the artifacts server's, under its own name and behind the router. The
// router's are named by HubToolName, as its tools/list names them: a run
// without a window is turned down for a name that isn't here (czr on
// Discord). The router's call_tool and run_code reach every server's
// tools, so they stay out. Read, Edit and Write stay out too: named bare
// they hold everywhere on the disk (~/.ssh, a login item), while the run
// reads its own folder unasked and acceptEdits lets it write there.
var sendTools = func() []string {
	var out []string
	for _, t := range sendArtifactTools {
		out = append(out, "mcp__"+artifactsServerName+"__"+t, "mcp__"+HubEntry+"__"+HubToolName(artifactsServerName, t))
	}
	return out
}()

// sendHomeOff are the tools and files a sent Claude Code is kept from
// when the folder it works in is the user's home, where "its own folder"
// is every sign-in, key and startup file the user has: the home's hidden
// entries and the folders apps keep their own files in. Commands go whole,
// since one that reads takes a pattern no rule sees (cat .ss?/id).
func sendHomeOff() []string {
	out := []string{"Bash", "PowerShell"}
	for _, p := range append([]string{".*"}, appHomes()...) {
		if p != ".*" {
			p += "/**"
		}
		out = append(out, "Read(~/"+p+")", "Edit(~/"+p+")")
	}
	return out
}

// sendAgent runs agent on thread t, and is what it said at the end.
func sendAgent(ctx context.Context, a *artifact.Artifact, t artifact.Thread, agent string, ask ...artifact.Comment) (string, error) {
	bin := sendLook(agent)
	if bin == "" {
		return "", fmt.Errorf("%s isn't installed", sendAgentNames[agent])
	}
	sid, dir := publisherSession(a, agent)
	if dir == "" {
		if v := publisher(a); v != nil && v.Cwd != "" {
			dir = v.Cwd
		}
	}
	home, above := homeIn(dir)
	if fi, err := os.Stat(dir); dir == "" || err != nil || !fi.IsDir() || above || desktopFolder(dir) {
		// no folder of its own: one for the artifact's runs. Claude
		// Desktop starts its MCP servers in its install folder, which is
		// no project's, and has its claude.exe: a bare claude asked for
		// there by cmd.exe or a child of the run is the app's
		// (czr on Discord). A folder the user's home is in (/, which an
		// app starts its servers in) is no project's either, and a run
		// there has the whole home for its own; the session belongs to
		// that folder, so a new one takes the comment.
		if above {
			sid = ""
		}
		dir = artifact.RunsDir(a.ID)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
	}
	// what a comment or the page says is text to every agent; one that
	// needs a file it names has its tools for it
	prompt := newCallerWords(dir, false, false).text(sendPrompt(a, t, ask...))
	var args []string
	switch agent {
	case "claude":
		args = []string{"-p", "--output-format", "json", "--permission-mode", "acceptEdits", "--allowedTools", strings.Join(sendTools, ",")}
		if home {
			args = append(args, "--disallowedTools", strings.Join(sendHomeOff(), ","))
		}
		if sid != "" {
			args = append(args, "--resume", sid)
		}
		out, errb, err := sendRun(ctx, dir, prompt, nil, bin, args...)
		var res struct {
			Result  string `json:"result"`
			IsError bool   `json:"is_error"`
		}
		if jerr := json.Unmarshal(lastJSONLine(out), &res); jerr != nil {
			return "", runError(err, errb, out)
		}
		if res.IsError {
			return "", errors.New(res.Result)
		}
		return res.Result, nil
	case "codex":
		last, err := appdir.CreateTemp("", "magpie-send-*.txt")
		if err != nil {
			return "", err
		}
		last.Close()
		defer os.Remove(last.Name())
		args = []string{"exec"}
		if sid != "" {
			args = append(args, "resume", sid)
		}
		args = append(args, "--skip-git-repo-check", "-c", `sandbox_mode="workspace-write"`, "-o", last.Name(), "-")
		out, errb, err := sendRun(ctx, dir, prompt, nil, bin, args...)
		said, _ := os.ReadFile(last.Name())
		if len(bytes.TrimSpace(said)) == 0 {
			return "", runError(err, errb, out)
		}
		return string(said), nil
	case "opencode":
		args = []string{"run", "--format", "json"}
		if sid != "" {
			args = append(args, "--session", sid)
		}
		out, errb, err := sendRun(ctx, dir, prompt, nil, bin, args...)
		said := opencodeText(out)
		if said == "" {
			return "", runError(err, errb, out)
		}
		return said, nil
	case "pi":
		args = []string{"-p"}
		if sid != "" {
			args = append(args, "--session", sid)
		}
		out, errb, err := sendRun(ctx, dir, prompt, nil, bin, args...)
		if err != nil || len(bytes.TrimSpace(out)) == 0 {
			return "", runError(err, errb, out)
		}
		return string(out), nil
	case "dsh":
		return sendDsh(ctx, dir, prompt, bin, sid)
	case "agy":
		return sendAgy(ctx, dir, prompt, bin, sid)
	}
	return "", fmt.Errorf("%s can't take a comment", agent)
}

// sendDsh runs dsh's one-shot runner, which reads the task from stdin and
// writes what the agent said last; in the publisher's session when dsh
// takes it up again. dsh adopts a session only in the folder it was
// recorded in, and not one under an agent preset, a subagent's or one a
// dsh open elsewhere is running: it says `dsh: session "<id>" …` and
// quits, and the comment then goes to a new session in the same folder.
func sendDsh(ctx context.Context, dir, prompt, bin, sid string) (string, error) {
	args := []string{"--profile", "headless"}
	if sid != "" {
		args = append(args, "--session-id", sid)
	}
	out, errb, err := sendRun(ctx, dir, prompt, nil, bin, args...)
	if sid != "" && err != nil && bytes.Contains(errb, []byte(`dsh: session "`+sid+`"`)) {
		log.Printf("artifact send: dsh didn't take up %s (%s); a new session takes the comment", sid, logWords(saidLine(errb)))
		out, errb, err = sendRun(ctx, dir, prompt, nil, bin, args[:2]...)
	}
	if err != nil || len(bytes.TrimSpace(out)) == 0 {
		return "", runError(err, errb, out)
	}
	return string(out), nil
}

// agySendAllow are the tools a sent agy may use without asking, as
// sendTools are Claude Code's: the artifact tools, on magpie-artifacts
// and through the hub, where they are named magpie-artifacts__<tool>.
// Writing in its folder is agySendFiles'. Never a command: agy run
// without a window turns down what it would ask for.
var agySendAllow = func() []string {
	var out []string
	for _, t := range sendArtifactTools {
		out = append(out, "mcp("+artifactsServerName+"/"+t+")", "mcp(magpie/"+t+")", "mcp(magpie/"+artifactsServerName+hubSep+t+")")
	}
	return out
}()

// agyKept are what git, an editor or an agent runs or obeys in a folder:
// a sent agy writes none of them, as Claude Code and Codex don't unasked.
var agyKept = []string{".git", ".githooks", ".husky", ".vscode", ".idea", ".agents", ".agent", ".gemini", ".claude", ".codex", ".cursor", ".mcp.json"}

// agySendFiles are the file rules of an agy sent to dir. It reads dir
// without asking and nothing else; what it writes it asks for, dir
// included (write_file is edit_file's too). A rule holds for a path and
// all below it, and is judged by the path agy gives, so dir is named as
// it is spelled and as it is with its links followed. In the user's home
// it writes nothing, and the home's own files (sendHomeOff) aren't read.
func agySendFiles(dir string, home bool) (allow, deny []string) {
	dirs := []string{filepath.Clean(dir)}
	if real, err := filepath.EvalSymlinks(dir); err == nil && real != dirs[0] {
		dirs = append(dirs, real)
	}
	rule := func(tool, p string) []string {
		out := []string{tool + "(" + p + ")"}
		if s := filepath.ToSlash(p); s != p {
			out = append(out, tool+"("+s+")")
		}
		return out
	}
	for _, d := range dirs {
		if home {
			for _, n := range homeOwnFiles(d) {
				deny = append(deny, rule("read_file", filepath.Join(d, n))...)
				deny = append(deny, rule("write_file", filepath.Join(d, n))...)
			}
			continue
		}
		allow = append(allow, rule("write_file", d)...)
		for _, n := range agyKept {
			deny = append(deny, rule("write_file", filepath.Join(d, n))...)
		}
	}
	return allow, deny
}

// homeOwnFiles are the entries of home that are the user's keys, settings
// and apps' (appHomes), but for what agy keeps of its own conversations.
func homeOwnFiles(home string) []string {
	var out []string
	var in func(rel string, keep ...string)
	in = func(rel string, keep ...string) {
		es, _ := os.ReadDir(filepath.Join(home, rel))
		for _, e := range es {
			p := filepath.Join(rel, e.Name())
			switch {
			case rel == "" && !strings.HasPrefix(e.Name(), ".") && !slices.ContainsFunc(appHomes(), func(a string) bool { return strings.EqualFold(a, e.Name()) }):
			case len(keep) > 0 && e.Name() == keep[0]:
				if len(keep) > 1 {
					in(p, keep[1:]...)
				}
			default:
				out = append(out, p)
			}
		}
	}
	in("", ".gemini", "antigravity-cli", "brain")
	return out
}

// sendAgy runs agy without a window: the comment as a stream-json user
// event on stdin (-p takes its prompt as an argument and reads no
// stdin), the conversation picked up by --conversation, and what it said
// in the result event its stream-json output ends with. A conversation
// agy no longer has ("conversation \"<id>\" not found") gives the comment
// to a new one. On magpie it is started as `magpie agy run` starts it
// (SendStart). Its permission rules come from a settings file of the
// run's: magpie's settings (its --settings) with settings.json's allow
// rules, agySendAllow and agySendFiles added. A second --settings would
// replace the first, and the file's allow rules take the place of
// settings.json's; its deny rules are given again beside the run's.
func sendAgy(ctx context.Context, dir, prompt, bin, sid string) (string, error) {
	var env, pre []string
	if SendStart != nil {
		env, pre = SendStart("agy")
	}
	settings := map[string]any{}
	home, _ := os.UserHomeDir()
	own := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	if i := slices.Index(pre, "--settings"); i >= 0 && i+1 < len(pre) {
		b, err := os.ReadFile(pre[i+1])
		if err == nil {
			err = json.Unmarshal(b, &settings)
		}
		if err != nil {
			return "", fmt.Errorf("can't read magpie's settings for agy, %s: %v", pre[i+1], err)
		}
		own = filepath.Join(filepath.Dir(pre[i+1]), "settings.json")
		pre = slices.Delete(slices.Clone(pre), i, i+2)
	}
	perm, _ := settings["permissions"].(map[string]any)
	if perm == nil {
		perm = map[string]any{}
	}
	// the user's own rules, which this file's would take the place of
	var ownSettings struct {
		Permissions struct{ Allow, Deny []string }
	}
	if b, err := os.ReadFile(own); err == nil {
		json.Unmarshal(b, &ownSettings)
	}
	rules := func(key string, own, run []string) {
		var out []any
		for _, r := range own {
			out = append(out, r)
		}
		more, _ := perm[key].([]any)
		out = append(out, more...)
		for _, r := range run {
			if !slices.Contains(out, any(r)) {
				out = append(out, r)
			}
		}
		if len(out) > 0 {
			perm[key] = out
		}
	}
	atHome, _ := homeIn(dir)
	mayWrite, mayNot := agySendFiles(dir, atHome)
	rules("allow", ownSettings.Permissions.Allow, append(mayWrite, agySendAllow...))
	rules("deny", ownSettings.Permissions.Deny, mayNot)
	settings["permissions"] = perm
	f, err := appdir.CreateTemp("", "magpie-send-agy-*.json")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	b, _ := json.Marshal(settings)
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	args := append(pre, "--settings", f.Name(), "--input-format", "stream-json", "--output-format", "stream-json")
	line, _ := json.Marshal(map[string]any{"event": "user", "message": map[string]any{"content": prompt}})
	var out, errb []byte
	var r agyResultEvent
	var ok bool
	run := func(args ...string) {
		out, errb, err = sendRun(ctx, dir, string(line)+"\n", env, bin, args...)
		r, ok = agyResult(out)
	}
	if sid != "" {
		run(append(args, "--conversation", sid)...)
	}
	// none, or one agy no longer has: a new conversation takes the comment
	if sid == "" || ok && r.Status == "ERROR" && r.Error == `conversation "`+sid+`" not found` {
		if sid != "" {
			log.Printf("artifact send: agy has no conversation %s; a new one takes the comment", sid)
		}
		run(args...)
	}
	switch {
	case !ok:
		return "", runError(err, errb, out)
	case r.Status == "ERROR" && r.Error != "":
		return "", errors.New(r.Error)
	case strings.TrimSpace(r.Response) != "":
		return r.Response, nil
	case len(r.Denied) > 0:
		var names []string
		for _, d := range r.Denied {
			names = append(names, cmp.Or(d.Name, d.Action))
		}
		return "", fmt.Errorf("It needed %s, which it can't ask for when a comment is sent to it.", strings.Join(slices.Compact(names), ", "))
	}
	return "", runError(err, errb, out)
}

// agyResultEvent is the result event agy's stream-json output ends with.
type agyResultEvent struct {
	Status   string `json:"status"`
	Response string `json:"response"`
	Error    string `json:"error"`
	Denied   []struct {
		Action string `json:"action"`
		Name   string `json:"display_name"`
	} `json:"denied_actions"`
}

// agyResult is the last result event in out.
func agyResult(out []byte) (agyResultEvent, bool) {
	lines := bytes.Split(out, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		var e struct {
			Event  string          `json:"event"`
			Result *agyResultEvent `json:"result"`
		}
		if json.Unmarshal(bytes.TrimSpace(lines[i]), &e) == nil && e.Event == "result" && e.Result != nil {
			return *e.Result, true
		}
	}
	return agyResultEvent{}, false
}

// desktopFolder reports whether dir is Claude Desktop's own folder, with
// the app's claude.exe in it.
func desktopFolder(dir string) bool {
	for _, n := range []string{"claude.exe", "claude"} {
		p := filepath.Join(dir, n)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && proc.ClaudeDesktop(p) {
			return true
		}
	}
	return false
}

// lastJSONLine is the last line of out that is a JSON object.
func lastJSONLine(out []byte) []byte {
	lines := bytes.Split(bytes.TrimSpace(out), []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		if l := bytes.TrimSpace(lines[i]); len(l) > 0 && l[0] == '{' {
			return l
		}
	}
	return out
}

// opencodeText is the text of the last step of opencode run's JSON
// events: its text parts after the last tool call.
func opencodeText(out []byte) string {
	var said []string
	for _, l := range bytes.Split(out, []byte("\n")) {
		var e struct {
			Type string `json:"type"`
			Part struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"part"`
		}
		if json.Unmarshal(l, &e) != nil {
			continue
		}
		switch {
		case e.Type == "text" || e.Part.Type == "text" && e.Part.Text != "":
			said = append(said, e.Part.Text)
		case e.Type == "tool_use" || e.Part.Type == "tool":
			said = nil
		}
	}
	return strings.TrimSpace(strings.Join(said, "\n"))
}

// runError is why a run gave no answer, as the comment shows it: the
// last line the agent wrote that says something, its error when it
// couldn't be started, else that it quit before answering (errQuitEarly,
// which the viewer has in every language). What it wrote is in magpie's
// log, whole: an Electron app started in its place writes only Chromium's
// log as it quits ("Unable to create cache", czr on Discord), which is no
// reason for the card.
func runError(err error, errb, out []byte) error {
	if len(bytes.TrimSpace(errb)) > 0 || len(bytes.TrimSpace(out)) > 0 {
		log.Printf("artifact send: the agent gave no answer (%v); stderr: %s; stdout: %s", err, logWords(string(logTail(errb))), logWords(string(logTail(out))))
	}
	line := saidLine(errb)
	if line == "" {
		line = saidLine(out)
	}
	var ee *exec.ExitError
	switch {
	case line != "":
		return errors.New(line)
	case err != nil && !errors.As(err, &ee):
		return err
	}
	return errQuitEarly
}

// errQuitEarly is runError's for a run that wrote nothing readable.
var errQuitEarly = errors.New(artifact.QuitEarly)

// chromiumLog is a line of Chromium's own log, which an Electron app
// writes as it starts and quits: [1207/011500.123:ERROR:disk_cache.cc(293)]
// or [1234:5678:1207/011500.123:ERROR:…].
var chromiumLog = lazyre.New(`^\[(\d+:)*\d{4}/\d{6}\.\d+:[A-Z0-9_]+:[^\]]*\]`)

// saidLine is the last line of b that says something, at most 200
// bytes: not blank, not Chromium's log.
func saidLine(b []byte) string {
	lines := strings.Split(strings.ToValidUTF8(string(b), ""), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.Join(strings.Fields(lines[i]), " ")
		if l == "" || chromiumLog.MatchString(l) {
			continue
		}
		if len(l) > 200 {
			l = strings.ToValidUTF8(l[:200], "") + "…"
		}
		return l
	}
	return ""
}

// logTail is the end of b, at most 64 KiB, for the log.
func logTail(b []byte) []byte {
	b = bytes.TrimSpace(b)
	if len(b) > 64<<10 {
		b = b[len(b)-64<<10:]
	}
	return b
}
