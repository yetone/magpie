package library

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
)

// Zed has no plugin of bili's. Its README lists it with two routes: the
// launcher (bili zed), Linux only and leaving a provider on loopback
// direct, so magpie's gateway never passes through it; and, on every
// system, the /bili/ prefix its docs give for any client whose model
// address can be edited ("Adopting unlisted clients", docs/clients.md):
// language_models.openai_compatible.<provider>.api_url as
// http://127.0.0.1:8787/bili/<the address>, with bili's daemon (bili start)
// answering there. That is what magpie writes into Zed's magpie provider
// (agent.ZedThrough, which keeps it across picks and syncs and saves the
// key for it, Zed looking that up by the address). magpie keeps a bili
// start of its own running while such an agent is on (keepBiliServe, from
// KeepLinked), ended with magpie; one the user started is used as it is.

// biliOrigin is where bili start listens: 8787, the port bili keeps for
// it (its lanes take 18787 and up).
const biliOrigin = "http://127.0.0.1:8787"

// biliPrefix is what goes before the gateway's address.
const biliPrefix = biliOrigin + "/bili/"

// biliURLLane is an agent bili folds through its /bili/ prefix: whether
// its magpie provider goes through it, and putting it there (prefix
// biliPrefix) or back on the gateway ("").
type biliURLLane struct {
	on  func(a *agent.Agent) bool
	set func(a *agent.Agent, prefix string) error
	// live is an agent that takes the change while it runs: nothing to
	// restart
	live bool
}

// zedThrough is agent.ZedThrough; a var for tests, which save no key.
var zedThrough = agent.ZedThrough

// almaURL and almaThrough are agent.AlmaURL and agent.AlmaThrough; vars for
// tests, which reach no Alma.
var almaURL, almaThrough = agent.AlmaURL, agent.AlmaThrough

// Hermes has a plugin of bili's (bili plugin install hermes), but it
// routes Hermes's traffic by setting HTTPS_PROXY in Hermes's process
// alone (hermes-plugin/__init__.py apply_env), and magpie's provider is at
// http://127.0.0.1, which that never takes: the plugin would add its
// tools while nothing folds. So Hermes goes through the /bili/ prefix as
// Zed does: agent.HermesThrough puts the base_url of magpie's entries, in
// every profile that has them, behind it, which a sync and a pick keep
// (Duckb7si on X).

var biliURLLanes = map[string]biliURLLane{
	"zed": {
		on:  func(a *agent.Agent) bool { return strings.HasPrefix(agent.ZedURL(a), biliPrefix) },
		set: func(a *agent.Agent, prefix string) error { return zedThrough(a, prefix) },
	},
	"hermes": {
		on:  func(a *agent.Agent) bool { return strings.HasPrefix(agent.HermesURL(a), biliPrefix) },
		set: agent.HermesThrough,
	},
	// dsh's own plugin for bili (dsh plugin add billion-context) rides proxy
	// settings of dsh's process, which magpie's http://127.0.0.1 route never
	// takes; its route's baseURL is editable, so it goes through the prefix
	// as Hermes does, in every profile (VantH_off on X).
	"dsh": {
		on:  func(a *agent.Agent) bool { return strings.HasPrefix(agent.DshURL(a), biliPrefix) },
		set: agent.DshThrough,
	},
	// PI-Desktop has no plugin of bili's, and its host loads no Pi package
	// (only extensions in ~/.pi/agent/extensions it was told to trust), so
	// bili's Pi plugin never reaches it; the base_url of magpie's row in
	// its providers is an address its Settings edits, and goes through the
	// prefix (connor_yang on Discord).
	"pi-desktop": {
		on:  func(a *agent.Agent) bool { return strings.HasPrefix(agent.PIDesktopURL(a), biliPrefix) },
		set: agent.PIDesktopThrough,
	},
	// Qoder and Qoder CN: only magpie's provider, a BYOK one, takes the
	// prefix; Qoder's own subscription traffic is encrypted, which bili
	// can't fold (bili's README, #7884).
	"qoder": {
		on:  func(a *agent.Agent) bool { return strings.HasPrefix(agent.QoderURL(a), biliPrefix) },
		set: agent.QoderThrough,
	},
	"qoder-cn": {
		on:  func(a *agent.Agent) bool { return strings.HasPrefix(agent.QoderURL(a), biliPrefix) },
		set: agent.QoderThrough,
	},
	// Grok Build writes one magpie model table per catalog model, each with
	// its own base_url. A local proxy's prefix in those addresses keeps
	// billion-context folding the session across model picks and syncs (#8369).
	"grok": {
		on:  func(a *agent.Agent) bool { return strings.HasPrefix(agent.GrokURL(a), biliPrefix) },
		set: agent.GrokThrough,
	},
	// Alma has no plugin of bili's; the baseURL of magpie's provider in it
	// is one its Providers page edits, and its API, which magpie writes it
	// through, applies at once (JohnWangggg on Discord).
	"alma": {
		on:   func(a *agent.Agent) bool { return strings.HasPrefix(almaURL(a), biliPrefix) },
		set:  func(a *agent.Agent, prefix string) error { return almaThrough(a, prefix) },
		live: true,
	},
}

// biliServing says bili start answers at biliOrigin: its health is
// {"ok":true}, which something else on the port doesn't say. A var for
// tests.
var biliServing = func() bool {
	c := &http.Client{Timeout: 2 * time.Second}
	res, err := c.Get(biliOrigin + "/__bili/health")
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var h struct {
		OK bool `json:"ok"`
	}
	return res.StatusCode == http.StatusOK && json.NewDecoder(res.Body).Decode(&h) == nil && h.OK
}

// biliServer is the bili start magpie runs: under ctx (KeepLinked's,
// which ends with magpie), stopped by cancel.
var biliServer struct {
	sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	// done is closed when it has exited; heard is when it last answered,
	// or was started
	done  chan struct{}
	heard time.Time
}

// biliDeadAfter is how long magpie's own bili start, still running, may
// go without answering before it is taken for stuck and started again. A
// bili busy for a few seconds (a fold, a large session read on its one
// thread) misses a health check while it still serves the replies in
// flight through it; ending it then cut every one of them short, which an
// agent reads as the proxy closing the connection (connor_yang on
// Discord: PI-Desktop's "other side closed" through bili's /bili/ prefix).
// A var for tests.
var biliDeadAfter = 3 * time.Minute

// biliAnswers waits up to d for bili start to answer at biliOrigin,
// giving up early when done, its process having exited, is closed.
func biliAnswers(done chan struct{}, d time.Duration) bool {
	for end := time.Now().Add(d); ; {
		if biliServing() {
			return true
		}
		if !time.Now().Before(end) {
			return false
		}
		select {
		case <-done:
			return biliServing()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// exited is whether done, a bili start's, is closed.
func exited(done chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

func biliServeLog() string { return filepath.Join(settings.Dir(), "bili-start.log") }

// biliWait is how long a bili start just run has to answer.
var biliWait = 20 * time.Second

// biliServe has bili start answer at biliOrigin: one there already is
// used as it is, else magpie runs its own. A var for tests.
var biliServe = func(bin string) error {
	biliServer.Lock()
	defer biliServer.Unlock()
	if biliServing() {
		biliServer.heard = time.Now()
		return nil
	}
	if biliServer.cancel != nil {
		// magpie's own, which didn't answer: still running, it is busy or
		// starting and is waited for, unless it has gone unanswered past
		// biliDeadAfter; ended only when it exited or is stuck
		if !exited(biliServer.done) {
			if biliAnswers(biliServer.done, biliWait) {
				biliServer.heard = time.Now()
				return nil
			}
			if !exited(biliServer.done) && time.Since(biliServer.heard) < biliDeadAfter {
				return fmt.Errorf("bili start is running but didn't answer at %s yet", biliOrigin)
			}
		}
		biliServer.cancel()
		biliServer.cancel, biliServer.done = nil, nil
	}
	parent := biliServer.ctx
	if parent == nil {
		parent = context.Background()
	}
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		return err
	}
	out, err := os.Create(biliServeLog())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	cmd := proc.CommandContext(ctx, bin, "start", "--port", "8787")
	cmd.Stdin = nil
	cmd.Stdout, cmd.Stderr = out, out
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := cmd.Start(); err != nil {
		cancel()
		out.Close()
		return fmt.Errorf("bili start: %w", err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		out.Close()
		close(done)
	}()
	biliServer.cancel, biliServer.done, biliServer.heard = cancel, done, time.Now()
	if biliAnswers(done, biliWait) {
		return nil
	}
	if !exited(done) {
		// still starting (bili reads its sessions first): kept, and
		// waited for again from the next check
		return fmt.Errorf("bili start is running but didn't answer at %s yet", biliOrigin)
	}
	cancel()
	biliServer.cancel, biliServer.done = nil, nil
	said, _ := os.ReadFile(biliServeLog())
	why := lastLines(strings.TrimSpace(string(said)), 3)
	if why == "" {
		why = "nothing answered"
	}
	return fmt.Errorf("bili start didn't answer at %s: %s", biliOrigin, why)
}

// biliStop ends the bili start magpie runs, if it runs one. A var for
// tests.
var biliStop = func() {
	biliServer.Lock()
	defer biliServer.Unlock()
	if biliServer.cancel != nil {
		biliServer.cancel()
		biliServer.cancel, biliServer.done = nil, nil
	}
}

// biliURLOn is whether any agent here goes through bili's prefix.
func biliURLOn(agents []*agent.Agent) bool {
	for _, a := range biliAgents(agents) {
		if l, ok := biliURLLanes[a.ID]; ok && l.on(a) {
			return true
		}
	}
	return false
}

// biliLanesSeen are the agents detected with a lane through bili's prefix,
// as last looked for: which agents are on this machine changes when one is
// installed or taken out, not each 30 s tick, and each look built and
// detected every agent magpie knows, ~0.9 MB a tick where bili is
// installed. Whether a lane goes through bili is read each tick still.
var biliLanesSeen struct {
	sync.Mutex
	home  string
	at    time.Time
	lanes []*agent.Agent
}

// biliLanesEvery is how long the agents biliLaneAgents found are kept.
const biliLanesEvery = 5 * time.Minute

// biliLaneAgents are the detected agents biliURLOn asks about, looked for
// again after biliLanesEvery, in another home, or after setBiliURL.
func biliLaneAgents() []*agent.Agent {
	home, _ := os.UserHomeDir()
	s := &biliLanesSeen
	s.Lock()
	defer s.Unlock()
	if s.home == home && !s.at.IsZero() && time.Since(s.at) < biliLanesEvery {
		return s.lanes
	}
	var lanes []*agent.Agent
	for _, a := range biliAgents(detected()) {
		if _, ok := biliURLLanes[a.ID]; ok {
			lanes = append(lanes, a)
		}
	}
	s.home, s.at, s.lanes = home, time.Now(), lanes
	return lanes
}

// forgetBiliLanes has biliLaneAgents look again on its next call.
func forgetBiliLanes() {
	biliLanesSeen.Lock()
	biliLanesSeen.at = time.Time{}
	biliLanesSeen.Unlock()
}

// setBiliURL puts an agent's magpie provider through bili's prefix, with
// bili start answering there first, or back on the gateway, and ends
// magpie's bili start when nothing goes through it any more.
func setBiliURL(a *agent.Agent, agents []*agent.Agent, bin string, on bool) (*BiliView, error) {
	defer forgetBiliLanes()
	b := newBackups()
	if err := b.keep(a.ID, a.Path); err != nil {
		return nil, err
	}
	l := biliURLLanes[a.ID]
	if on {
		if err := biliServe(bin); err != nil {
			return nil, err
		}
		if err := l.set(a, biliPrefix); err != nil {
			return nil, err
		}
	} else {
		if err := l.set(a, ""); err != nil {
			return nil, err
		}
		if !biliURLOn(agents) {
			biliStop()
		}
	}
	v := readBili(agents)
	if !l.live {
		v.Restart = []string{a.ID}
	}
	v.Backup = b.dir
	if b.dir != "" {
		pruneBackups()
	}
	return v, nil
}

// keepBiliServe, from KeepLinked, keeps bili start answering while an
// agent goes through its prefix: at magpie's start, and after it stopped.
// ctx is KeepLinked's, which ends magpie's bili start with magpie.
func keepBiliServe(ctx context.Context) {
	biliServer.Lock()
	if biliServer.ctx == nil {
		biliServer.ctx = ctx
	}
	biliServer.Unlock()
	// bili's path first: it is kept (proc.FindTools, biliOwn), while
	// which agents go through bili is every agent detected again and
	// Grok's whole config parsed, ~1.7 MB each 30 s tick, for the many
	// who never installed bili.
	bin := biliPath()
	if bin == "" {
		return
	}
	if !biliURLOn(biliLaneAgents()) {
		return
	}
	if biliServing() {
		// the answer biliDeadAfter counts from
		biliServer.Lock()
		biliServer.heard = time.Now()
		biliServer.Unlock()
		return
	}
	if err := biliServe(bin); err != nil {
		log.Println("library: billion-context:", err)
	}
}
