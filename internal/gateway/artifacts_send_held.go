package gateway

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/proc"
)

// A run a comment started reads the page's own words, which may be someone
// else's (an imported page's), with nobody there to ask, and a page can
// send what it has to any address. So the run is held to the page the
// comment is on and the pages it made itself, with the artifact tools of
// sendArtifactTools: no other page is read, copied from, listed or written
// over, the page declares nothing it didn't before (reads is another page's
// data, files the user's files), and the code magpie runs for it, which is
// given its secrets, stays as it is (#12166). It is held here, where every
// agent's call arrives, whatever the agent itself asks about.
type heldRun struct {
	key   string
	agent string

	mu    sync.Mutex
	pid   int
	dir   string                           // the folder it works in
	pages map[string]artifact.Capabilities // what each declared as the run first had it
}

var sentRuns struct {
	sync.Mutex
	m map[string]*heldRun
}

// sentUnknown is a run that can't be told from another, or one that has
// ended: it has no page.
var sentUnknown = &heldRun{key: "unknown"}

// startSentRun notes that agent runs for a comment on a, until end.
func startSentRun(agent string, a *artifact.Artifact) (run *heldRun, end func()) {
	b := make([]byte, 16)
	rand.Read(b)
	run = &heldRun{key: hex.EncodeToString(b), agent: agent, pages: map[string]artifact.Capabilities{}}
	run.has(a)
	sentRuns.Lock()
	defer sentRuns.Unlock()
	if sentRuns.m == nil {
		sentRuns.m = map[string]*heldRun{}
	}
	sentRuns.m[run.key] = run
	return run, func() {
		sentRuns.Lock()
		defer sentRuns.Unlock()
		delete(sentRuns.m, run.key)
	}
}

func sentRunsNow() []*heldRun {
	sentRuns.Lock()
	defer sentRuns.Unlock()
	return slices.Collect(maps.Values(sentRuns.m))
}

type sentRunKey struct{}

// startedAs notes the process, and its folder, of the run ctx is, if it is
// one's.
func startedAs(ctx context.Context, pid int, dir string) {
	if run, ok := ctx.Value(sentRunKey{}).(*heldRun); ok {
		run.mu.Lock()
		run.pid, run.dir = pid, dir
		run.mu.Unlock()
	}
}

func (s *heldRun) process() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pid
}

// dirs is the folder the run works in, whatever a call says of it.
func (s *heldRun) dirs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		return nil
	}
	return []string{s.dir}
}

// mayPut is why the run may not put the file at p in a page, or nil: it is
// in the folder it works in. The agent reads no other unasked, and magpie
// would with the user's own rights.
func (s *heldRun) mayPut(p string) error {
	real, err := realPath(p)
	if err != nil {
		return err
	}
	if inFolder(real, s.dirs()...) {
		return nil
	}
	return fmt.Errorf("%s isn't in the folder this run works in, and a run a comment started puts no other file in a page. %s", p, sentAsk)
}

// has gives the run page a, unless it has it.
func (s *heldRun) has(a *artifact.Artifact) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.pages[a.ID]; !ok && s.pages != nil {
		s.pages[a.ID] = a.Latest().Capabilities
	}
}

func (s *heldRun) page(id string) (artifact.Capabilities, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	caps, ok := s.pages[id]
	return caps, ok
}

// connOwnerOf and parentOf are the system's; vars for tests.
var (
	connOwnerOf = proc.ConnOwner
	parentOf    = proc.Parent
)

// sentRunOf is the run a comment started that r comes from, nil for a call
// of a window of the user's own. named is the run the router named, which
// passes a call on from a process of magpie's.
//
// The call's process is the run's, or one it started (`magpie mcp
// artifacts`). When the system can't say whose it is, a call by the name
// of an agent that runs for a comment just now is taken for the run's.
func sentRunOf(r *http.Request, agent, named string) *heldRun {
	runs := sentRunsNow()
	if named != "" {
		if i := slices.IndexFunc(runs, func(s *heldRun) bool { return s.key == named }); i >= 0 {
			return runs[i]
		}
		return sentUnknown
	}
	if len(runs) == 0 {
		return nil
	}
	c, ok := r.Context().Value(connCallerKey{}).(*connCaller)
	if !ok && !ownAddress(r) {
		return nil // another computer's
	}
	if ok {
		if pid, err := connOwnerOf(c.client, c.server); err == nil {
			for range 64 { // a loop of reused ids ends
				if pid <= 1 || pid == os.Getpid() {
					break
				}
				if i := slices.IndexFunc(runs, func(s *heldRun) bool { return s.process() == pid }); i >= 0 {
					return runs[i]
				}
				pid = parentOf(pid)
			}
			return nil
		}
	}
	agent = strings.TrimSpace(agent)
	runs = slices.DeleteFunc(runs, func(s *heldRun) bool { return agent != "" && sendAgentOf(agent) != s.agent })
	switch len(runs) {
	case 0:
		return nil
	case 1:
		return runs[0]
	}
	return sentUnknown
}

// sentAsk is what a refused run is told to do about it.
const sentAsk = "Say in your answer what you would have done, so the user can ask for it in a window of their own."

// sentOpen are the MCP servers of magpie's own a run a comment started may
// call: the artifact tools, which hold it to its page (held), web search,
// and the router, which judges each tool by its server. The others know
// the user (memory, past sessions, settings, mail, the browser they are
// signed in with) or open files anywhere on the disk for the caller, and
// what a run reads goes into a page, whose scripts may send it anywhere
// (#12171).
var sentOpen = []string{artifactsServerName, searchMCPServer, "magpie"}

// SentClosed is what a run a comment started is told at any other of them.
const SentClosed = "This isn't open to a run a comment started. " + sentAsk

// SentRun names the run a comment started that r comes from, "" for any
// other caller: for the calls the Library's own processes pass on.
func SentRun(r *http.Request) string {
	if s := sentRunOf(r, callerOf(r).agent, ""); s != nil {
		return s.key
	}
	return ""
}

// closedToSent is call, with the tools of server refused to a run a
// comment started unless they are open to it.
func closedToSent(server string, call func(*http.Request, mcpMessage) (any, map[string]any)) func(*http.Request, mcpMessage) (any, map[string]any) {
	if slices.Contains(sentOpen, server) {
		return call
	}
	return func(r *http.Request, m mcpMessage) (any, map[string]any) {
		if m.Method == "tools/call" && SentRun(r) != "" {
			return toolResult(SentClosed, true), nil
		}
		return call(r, m)
	}
}

// held is why a run a comment started may not make this call, nil for any
// other caller.
func (c *artifactCaller) held(tool string, a artifactArgs) error {
	if c.sent == nil {
		return nil
	}
	if !slices.Contains(sendArtifactTools, tool) {
		return fmt.Errorf("%s isn't open to a run a comment started. %s", tool, sentAsk)
	}
	refs := []string{a.ID, a.URL, a.FromID, a.FromURL}
	for _, src := range a.Files {
		if src != nil {
			refs = append(refs, src.copyArt)
		}
	}
	for _, ref := range refs {
		if strings.TrimSpace(ref) == "" {
			continue
		}
		id, _, ok := ArtifactRef(ref)
		if ok {
			_, ok = c.sent.page(id)
		}
		if !ok {
			return fmt.Errorf("%q is another page: a run a comment started works on the page the comment is on, and on pages it made itself. %s", ref, sentAsk)
		}
	}
	return nil
}

// sentOwnCaps are what a run a comment started may have a page declare
// anew, with nothing set: what is the page's own, and reaches nothing else
// of the user's.
var sentOwnCaps = []string{"assets", "db", "downloads"}

// heldPublish is why a run a comment started may not publish p.
func (c *artifactCaller) heldPublish(p *artifact.Publish) error {
	if c.sent == nil {
		return nil
	}
	var had []artifact.Capabilities
	if p.ID != "" {
		first, ok := c.sent.page(p.ID)
		if !ok {
			return fmt.Errorf("%s is another page than the comment's. %s", p.ID, sentAsk)
		}
		now, err := artifact.Get(p.ID)
		if err != nil && !errors.Is(err, artifact.ErrNotFound) {
			return err
		}
		had = append(had, first)
		if err == nil {
			had = append(had, now.Latest().Capabilities)
		}
	}
	var more []string
	for name, v := range p.Capabilities {
		if slices.ContainsFunc(had, func(h artifact.Capabilities) bool { return h.Has(name) && saysSame(h[name], v) }) {
			continue
		}
		if slices.Contains(sentOwnCaps, name) && saysSame(v, json.RawMessage(`{}`)) &&
			!slices.ContainsFunc(had, func(h artifact.Capabilities) bool { return h.Has(name) }) {
			continue
		}
		more = append(more, name)
	}
	if len(more) > 0 {
		slices.Sort(more)
		return fmt.Errorf("a run a comment started can't give a page capabilities it didn't have, or change one it has: %s. Leave capabilities out to keep the page's. %s",
			strings.Join(more, ", "), sentAsk)
	}
	runs := func(name string) bool {
		if clean, err := artifact.CleanPath(name); err == nil {
			name = clean // as the store keeps it
		}
		if slices.ContainsFunc(had, func(h artifact.Capabilities) bool { return artifact.MayRun(h, name) }) {
			return true
		}
		return artifact.MayRun(p.Capabilities, name)
	}
	var code []string
	for name := range p.From {
		if runs(name) {
			code = append(code, name)
		}
	}
	for name, b := range p.Files {
		if !runs(name) {
			continue
		}
		if b != nil && p.ID != "" {
			sum := sha256.Sum256(b)
			if was, ok, err := artifact.FileSHA(p.ID, 0, name); err == nil && ok && strings.EqualFold(was, hex.EncodeToString(sum[:])) {
				continue
			}
		}
		code = append(code, name)
	}
	if len(code) > 0 {
		slices.Sort(code)
		return fmt.Errorf("a run a comment started can't change the code magpie runs for a page: %s. Leave it out to keep it as it is. %s",
			strings.Join(code, ", "), sentAsk)
	}
	return nil
}

// saysSame is whether two values say the same.
func saysSame(a, b json.RawMessage) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}
