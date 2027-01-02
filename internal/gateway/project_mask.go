package gateway

// The projects the user sends unmasked while masking is on
// (settings.UnmaskedProjects, #10565): which request is of one, and so goes
// as written whatever its provider. internal/projectmask judges the folders;
// here is whose word names one.
//
// A request is masked as every other is unless all of it holds:
//
//   - an agent on this computer sent it, as this computer's user: no gateway
//     key of the user's, no other computer, tunnel or magpie, and none of
//     magpie's own asks (askedByOwnAgent);
//   - the agent itself says the folder it works in, in its instructions or in
//     the whole block it states it in (foldersSaid), or said so earlier in
//     the same conversation (projectMemory). What a user pastes or a tool
//     answers never does;
//   - every folder the conversation named, a pasted statement of one, one it
//     moved from and one it was given beside its own among them, is in one
//     and the same project of the list;
//   - no group it may go to masks whatever else is set (alwaysMasked), and no
//     key or agent it comes with does.

import (
	"context"
	"html"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/projectmask"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// agentSentKey marks an agent's request magpie serves itself rather than
// through serveAgent: Codex's titles, summaries, predictions and
// compactions, and its turn handed on to the fallbacks. It says only whose
// request it is; what the agent's turn is besides (agentTurnKey) is not.
type agentSentKey struct{}

func agentSent(ctx context.Context) context.Context {
	return context.WithValue(ctx, agentSentKey{}, true)
}

// isAgentSent says r is a request an agent sent, not one magpie made while it
// served one: ownAsk's word stands over the request's it was made for.
func isAgentSent(r *http.Request) bool {
	if on, set := r.Context().Value(agentTurnKey{}).(bool); set {
		return on
	}
	on, _ := r.Context().Value(agentSentKey{}).(bool)
	return on
}

// askedByOwnAgent says r came from an agent on this computer as this
// computer's user: with no gateway key, or the one magpie itself writes into
// this computer's agents while sharing (Identity.Default), over this
// computer's own address, passed on by no other magpie, and no request of
// magpie's own.
func askedByOwnAgent(r *http.Request) bool {
	who, c := access.Caller(r.Context()), callerOf(r)
	return (who.KeyID == "" || who.Default) && c.via == "" && c.maskedAs == "" && !c.elsewhere && ownComputer(r) && !ownCall(r)
}

// unmaskedProject is the listed folder whose project a request resolved to
// model of p, or to the group whose models are ms, is of, so that it goes as
// written; "" for one masked as usual. asked is whether an agent sent it
// (isAgentSent, or the route it came on says so). With nothing listed
// nothing is read. It keeps what the conversation says of its folders, so it
// is asked for one that goes unmasked anyway too.
func (s *Server) unmaskedProject(r *http.Request, asked bool, proto provider.Protocol, body []byte, p provider.Provider, model string, isGroup bool, ms []provider.Member) string {
	// a settings file that can't be read whole says nothing of what may go
	// unmasked: masked
	set := settings.RefWhole()
	if set == nil || len(set.UnmaskedProjects) == 0 || !asked || !redactionWantedFor(r.Context()) || !askedByOwnAgent(r) {
		return ""
	}
	project := s.projects.of(set.UnmaskedProjects, r, proto, body)
	if project == "" || access.Caller(r.Context()).Redact == access.RedactOn || s.alwaysMasked(r, body, p, model, isGroup, ms) {
		return ""
	}
	return project
}

// codexProject is unmaskedProject for a turn relayed to Codex's own backend
// on the account on, or on Codex's own sign-in or key when on is nil. What a
// turn it turns away goes on to is serve's to judge (codexFallBack).
func (s *Server) codexProject(r *http.Request, on *provider.Provider, body []byte) string {
	p := provider.Provider{ID: "codex"}
	if on != nil {
		p = *on
	} else if own, err := provider.Find("codex"); err == nil {
		p = *own
	}
	return s.unmaskedProject(r, true, provider.Responses, body, p, "", false, nil)
}

// alwaysMasked says a request resolved so may go to a model that a group of
// the user's masks whatever else is set (provider.RedactOn): the group asked
// for, one p's fallbacks reach, or one built around the model, as
// unredactedRoute walks them, and where a Codex auto-review goes on to
// (codexReviewAfter).
func (s *Server) alwaysMasked(r *http.Request, body []byte, p provider.Provider, model string, isGroup bool, ms []provider.Member) bool {
	on := func(ms []provider.Member) bool {
		return slices.ContainsFunc(ms, func(m provider.Member) bool { return m.Masking() == provider.RedactOn })
	}
	if isGroup {
		return on(ms)
	}
	if on(afterMembers(p, model)) {
		return true
	}
	return slices.ContainsFunc(s.codexReviewAfter(r, p, model, body), func(id string) bool {
		_, gms, ok := provider.FallbackGroup(id)
		return ok && on(gms)
	})
}

// projectFolders are the folders a conversation, or one request of it, named.
type projectFolders struct {
	dirs  []string // each once, as it was written
	agent bool     // the agent's own words name one of them
	many  bool     // more, or longer, than are kept: in no project
}

// foldersMax is how many folders a conversation may name and still be told to
// be in one project.
const foldersMax = 32

func (f *projectFolders) add(dir string) {
	switch {
	case dir == "" || f.many || slices.Contains(f.dirs, dir):
	case len(f.dirs) >= foldersMax || len(dir) > 4096:
		f.many = true
	default:
		f.dirs = append(f.dirs, dir)
	}
}

func (f *projectFolders) join(g projectFolders) {
	for _, dir := range g.dirs {
		f.add(dir)
	}
	f.agent, f.many = f.agent || g.agent, f.many || g.many
}

// projectMemory is what the conversations of this computer's own agents named
// of their folders, for the requests that name none: a title's, a
// compaction's, a turn after the statement was compacted away. The folders
// are kept as written and judged by the list as it is when asked, so one that
// left a project stays masked, and one that came into it from elsewhere too.
// Only askedByOwnAgent's requests are kept or looked up. It goes with the
// process: a conversation is masked until it says its folder again.
type projectMemory struct {
	mu   sync.Mutex
	said map[string]*projectSaid
	uses uint64 // counted up with each look at a conversation
}

type projectSaid struct {
	projectFolders
	// used is uses at the last look: a count, as two looks within one step
	// of the clock, Windows' being coarse, have no order by time (#12178)
	used uint64
}

// touch says f was asked about now. m.mu is held.
func (m *projectMemory) touch(f *projectSaid) {
	m.uses++
	f.used = m.uses
}

// projectsKeep is how many conversations' folders are kept, the one asked
// about longest ago going first when there are more.
const projectsKeep = 512

// of is the folder of list r's conversation is in, body its request in proto.
func (m *projectMemory) of(list []string, r *http.Request, proto provider.Protocol, body []byte) string {
	kin := projectKinOf(r, body)
	all := m.recall(kin)
	// where the folder it says last is in no project, or what was said
	// before isn't in the same one, the rest of it is not read
	if last := factsOf(proto, body).dir; last != "" {
		all.add(last)
		if all.many || projectmask.Of(list, all.dirs...) == "" {
			m.keep(kin.own, projectFolders{dirs: []string{last}})
			return ""
		}
	} else if !all.agent {
		return ""
	}
	said, ok := foldersSaid(proto, body)
	if !ok {
		return ""
	}
	m.keep(kin.own, said)
	if all.join(said); !all.agent || all.many {
		return ""
	}
	return projectmask.Of(list, all.dirs...)
}

// projectKin is the conversation a request is of, and those it comes from:
// each a key of projectMemory.
type projectKin struct {
	own string // "" when the request names none: nothing is kept or found
	// from are the conversations whose word for the folder is this one's
	// too: a subagent's of Claude Code, whose session it is, and the
	// conversation a title is for
	from []string
	// after are the others it says it comes from, a Codex subagent's or a
	// fork's: a folder of theirs outside the project counts, their being in
	// it doesn't
	after []string
}

func projectKinOf(r *http.Request, body []byte) projectKin {
	by := access.Caller(r.Context()).KeyID + "\x00" + callerOf(r).agent + "\x00"
	key := func(session, sub string) string {
		if session == "" {
			return ""
		}
		return by + session + "\x00" + sub
	}
	session := sessionOf(r.Header)
	sub, over := subagentOf(r.Header)
	k := projectKin{own: key(session, sub)}
	if sub != "" {
		k.from = append(k.from, key(session, ""))
		if over != "" && over != sub {
			k.from = append(k.from, key(session, over))
		}
	}
	m := requestSessionMetadata(r.Header, body)
	if title := titleParentSession(r.Header, m, requestCallKind(r.Header, m)); title != "" {
		k.from = append(k.from, key(title, ""))
	}
	for _, id := range []string{m.Parent, m.Forked, r.Header.Get("X-Codex-Parent-Thread-Id")} {
		if id = strings.TrimSpace(id); id != "" && len(id) <= 128 {
			k.after = append(k.after, key(id, ""))
		}
	}
	return k
}

// recall is what k's conversation and those it comes from named before.
func (m *projectMemory) recall(k projectKin) projectFolders {
	m.mu.Lock()
	defer m.mu.Unlock()
	var all projectFolders
	find := func(key string, agent bool) {
		if was := m.said[key]; was != nil && key != "" {
			m.touch(was)
			f := was.projectFolders
			f.agent = f.agent && agent
			all.join(f)
		}
	}
	find(k.own, true)
	for _, key := range k.from {
		find(key, true)
	}
	for _, key := range k.after {
		find(key, false)
	}
	return all
}

// keep adds said to what key's conversation named.
func (m *projectMemory) keep(key string, said projectFolders) {
	if key == "" || len(said.dirs) == 0 && !said.many {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	was := m.said[key]
	if was == nil {
		if m.said == nil {
			m.said = map[string]*projectSaid{}
		}
		was = &projectSaid{}
		m.said[key] = was
	}
	m.touch(was)
	for _, dir := range said.dirs {
		if !slices.Contains(was.dirs, dir) {
			// a copy: dir may be a piece of the whole request
			was.add(strings.Clone(dir))
		}
	}
	was.agent, was.many = was.agent || said.agent, was.many || said.many
	for len(m.said) > projectsKeep {
		oldest := ""
		for k, f := range m.said {
			if k != key && (oldest == "" || f.used < m.said[oldest].used) {
				oldest = k
			}
		}
		delete(m.said, oldest)
	}
}

// foldersSaid are the folders body names as the ones its agent works in, all
// of them, where workDir has the last alone. Those of the caller's own layer,
// its instructions and its system messages, are the agent's words, and those
// of a turn only where the whole text is the block the agent states them in:
// one a user quotes counts as a folder named, never as the agent's word for
// it. The model's words and a tool's answers are neither. ok is false for a
// body that can't be read.
func foldersSaid(proto provider.Protocol, body []byte) (f projectFolders, ok bool) {
	req, err := parseIn(proto, body, true)
	if err != nil {
		return f, false
	}
	f.own(req.System)
	// a Responses client's instructions after a reply are read here alone:
	// in the turns they stand among the user's words
	for _, t := range req.systemTexts() {
		f.own(t)
	}
	for _, m := range req.Messages {
		if m.Role == "assistant" {
			continue
		}
		for _, p := range m.Parts {
			switch {
			case p.Kind != Text:
			case m.Role == "system" || m.Role == "developer":
				f.own(p.Text)
			default:
				f.turn(proto, p.Text)
			}
		}
	}
	return f, true
}

var (
	// a folder a prompt says outside the block its agent states it in
	anyWorkDir = lazyre.New(`(?m)^\s*(?:- )?(?:[Cc]urrent )?[Ww]orking directory: ([/~\\].*|[A-Za-z]:.*)$`)
	// the folders Claude Code was given beside its own (--add-dir): on the
	// line, or each on one of its own below it, set in further than the
	// next fact is
	moreDirs = lazyre.New(`(?m)^\s*(?:- )?Additional working directories:[ \t]*(.*)((?:\n(?:[ \t]{2,}- .+|[ \t]*- (?:[/~\\]|[A-Za-z]:[/\\]).*))*)`)
	// the folders Codex says its workspace is, its own among them
	workRoot = lazyre.New(`<root>\s*([^<\n]+?)\s*</root>`)
)

// own takes the folders text, the caller's own words, names.
func (f *projectFolders) own(text string) {
	if !strings.Contains(text, "irector") && !strings.Contains(text, "<cwd>") && !strings.Contains(text, "CWD:") {
		return
	}
	if f.forms(text, callerForms) {
		f.agent = true
	}
	for _, m := range anyWorkDir.FindAllStringSubmatchIndex(text, -1) {
		f.name(text[m[2]:m[3]])
	}
	for _, m := range moreDirs.FindAllStringSubmatchIndex(text, -1) {
		if on := strings.TrimSpace(text[m[2]:m[3]]); on != "" {
			for _, dir := range strings.Split(on, ", ") {
				f.name(dir)
			}
		}
		for _, line := range strings.Split(text[m[4]:m[5]], "\n") {
			_, dir, _ := strings.Cut(line, "- ")
			f.name(dir)
		}
	}
}

// turn takes the folders text, of a turn, names: as the agent's own words
// where all of it is Claude Code's reminder of its environment, or Codex's
// context.
func (f *projectFolders) turn(proto provider.Protocol, text string) {
	switch proto {
	case provider.Anthropic:
		if env, ok := claudeEnvReminder(text); ok {
			f.own(env)
			return
		}
	case provider.Responses:
		if codexContext(text) {
			if f.forms(text, turnForms[:1]) {
				f.agent = true
			}
			for _, m := range workRoot.FindAllStringSubmatchIndex(text, -1) {
				f.name(text[m[2]:m[3]])
			}
			return
		}
	}
	f.forms(text, turnForms)
}

// codexContext says text is Codex's <environment_context> and nothing else.
func codexContext(text string) bool {
	t := strings.TrimSpace(text)
	return strings.HasPrefix(t, "<environment_context>") && strings.Index(t, "</environment_context>") == len(t)-len("</environment_context>")
}

// forms takes every folder text states in one of these forms, and is whether
// it states any. Of a folder moved to ("/y (was /x)") the one moved from
// counts too.
func (f *projectFolders) forms(text string, forms []dirForm) (any bool) {
	for _, form := range forms {
		read := func(in string) {
			for _, m := range form.re.FindAllStringSubmatchIndex(in, -1) {
				dir := in[m[2]:m[3]]
				if at := wasDir.FindStringIndex(dir); form.was && at != nil {
					f.name(strings.TrimSuffix(strings.TrimPrefix(dir[at[0]:], " (was "), ")"))
					dir = dir[:at[0]]
				}
				any = f.name(dir) || any
			}
		}
		if form.wrap == "" {
			read(text)
			continue
		}
		end := "</" + form.wrap[1:]
		for rest := text; ; {
			_, in, ok := strings.Cut(rest, form.wrap)
			if !ok {
				break
			}
			block, after, ok := strings.Cut(in, end)
			if !ok {
				break
			}
			read(block)
			rest = after
		}
	}
	return any
}

// name takes a folder as a prompt writes it, false for nothing.
func (f *projectFolders) name(dir string) bool {
	dir = strings.TrimSpace(html.UnescapeString(dir))
	f.add(dir)
	return dir != ""
}
