package gateway

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// ToldPath carries a reading's word on an account (provider.OnEased,
// OnRenewed, OnStarted, OnCredits, OnPlan) from a magpie on this computer that
// read it but doesn't serve the gateway to the magpie that does: the rests
// those words lift or ask again live in the serving process alone
// (restingUntil). mayne_wong on X (0.1.5998): an agy plan upgraded, the
// window's Usage page refreshed and showed the room, while `magpie serve`
// beside it answered the refusal from before the upgrade till it was
// restarted, every upgrade. GET names the models of the account's rests
// an eased reading would ask again; POST tells the word.
const ToldPath = "/v1/magpie/told"

// servingHere counts the gateways this process serves (ListenAndServe
// listening), so a reading here is told here and relayed nowhere.
var servingHere atomic.Int32

// tellOwner is whether this process relays a reading's word to the magpie
// serving the gateway while it serves none itself: the window, the
// terminal UI and `magpie quota` turn it on (TellOwner). Off, as in a
// test, nothing is sent to whatever listens at the gateway's address.
var tellOwner atomic.Bool

// toldOut counts the relays on their way, for ToldOwner to wait on. Not
// a sync.WaitGroup: a reading's relay can start while ToldOwner waits,
// which a WaitGroup's Add from zero may not do (#9848, a race on CI), and
// a ToldOwner that gave up would leave its Wait behind. idle is closed
// whenever n comes back to zero.
var toldOut struct {
	sync.Mutex
	n    int
	idle chan struct{}
}

// toldStart counts a relay on its way; toldDone, one that ended.
func toldStart() {
	toldOut.Lock()
	if toldOut.n == 0 {
		toldOut.idle = make(chan struct{})
	}
	toldOut.n++
	toldOut.Unlock()
}

func toldDone() {
	toldOut.Lock()
	toldOut.n--
	if toldOut.n == 0 {
		close(toldOut.idle)
	}
	toldOut.Unlock()
}

// TellOwner has the readings this process makes from now on told to the
// magpie serving the gateway on this computer, whenever this process
// doesn't serve it itself. Never in a test binary testenv isolated: the
// gateway's address there is the default one, the user's own magpie's;
// told_owner_test.go turns the relay on itself, at a gateway of its own.
func TellOwner() {
	if os.Getenv(testSandbox) == "" {
		tellOwner.Store(true)
	}
}

// ToldOwner waits up to d for the relays on their way (a command about to
// end has its readings told first), and says whether they all ended.
func ToldOwner(d time.Duration) bool {
	toldOut.Lock()
	if toldOut.n == 0 {
		toldOut.Unlock()
		return true
	}
	idle := toldOut.idle
	toldOut.Unlock()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-idle:
		return true
	case <-t.C:
		return false
	}
}

// relaying is whether a reading's word goes to the owner: asked to, and
// no gateway served here to be told it.
func relaying() bool {
	return tellOwner.Load() && servingHere.Load() == 0
}

func init() {
	provider.OnRenewed(func(agent, user string) { relayTold("renewed", agent, user) })
	provider.OnStarted(func(agent, user string) { relayTold("started", agent, user) })
	provider.OnCredits(func(agent, user string) { relayTold("credits", agent, user) })
	provider.OnPlan(func(agent, user string) { relayTold("plan", agent, user) })
	provider.OnEased(relayEased)
	provider.OnMoved(func(agent, user string, was []time.Time) {
		relayWord(map[string]any{"told": "moved", "agent": agent, "user": user, "was": was})
	})
}

// relayEased tells the owner what a reading found room for: room is this
// process's, a closure over the reading, so the owner names the models it
// rests that an eased reading would ask again, room picks among them here,
// and the owner asks those (eased).
func relayEased(agent, user string, room func(model string) bool) {
	if !relaying() {
		return
	}
	toldStart()
	go func() {
		defer toldDone()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		defer contained("what this computer's owner is told")
		models, ok := ownerEasedModels(ctx, agent, user)
		if !ok {
			return
		}
		var roomy []string
		for _, m := range models {
			if room(m) {
				roomy = append(roomy, m)
			}
		}
		if len(roomy) == 0 {
			return
		}
		postTold(ctx, map[string]any{"told": "eased", "agent": agent, "user": user, "room": roomy})
	}()
}

// relayTold tells the owner a word that needs nothing of this process's
// reading but who it was of.
func relayTold(told, agent, user string) {
	relayWord(map[string]any{"told": told, "agent": agent, "user": user})
}

// relayWord posts word to the owner, when readings' words go there. A magpie
// too old to know the word refuses it and goes on as it did.
func relayWord(word map[string]any) {
	if !relaying() {
		return
	}
	toldStart()
	go func() {
		defer toldDone()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		defer contained("what this computer's owner is told")
		postTold(ctx, word)
	}()
}

// ownerEasedModels asks the owner the models it rests user of agent on
// that an eased reading would ask again; ok is false when nothing there
// answers, or a magpie too old to be told.
func ownerEasedModels(ctx context.Context, agent, user string) ([]string, bool) {
	base := ownerURL()
	if base == "" {
		return nil, false
	}
	q := url.Values{"agent": {agent}, "user": {user}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+ToldPath+"?"+q.Encode(), nil)
	if err != nil {
		return nil, false
	}
	res, err := selfAsks.Do(req)
	if err != nil {
		return nil, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, false
	}
	var out struct {
		Models []string `json:"models"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out) != nil {
		return nil, false
	}
	return out.Models, true
}

func postTold(ctx context.Context, v map[string]any) {
	base := ownerURL()
	if base == "" {
		return
	}
	body, _ := json.Marshal(v)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+ToldPath, strings.NewReader(string(body)))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := selfAsks.Do(req)
	if err != nil {
		return
	}
	io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		log.Printf("the magpie serving the gateway at %s answered %d to a reading's %v", base, res.StatusCode, v["told"])
	}
}

// easedModels are the models of user of agent's rests an eased reading
// would ask again (easedAsks), each once; "" is the whole account's.
func easedModels(agent, user string) []string {
	restingUntil.Lock()
	defer restingUntil.Unlock()
	now := time.Now()
	var out []string
	for k, r := range restingUntil.note {
		if !easedAsks(r, agent, user) {
			continue
		}
		until, ok := restingUntil.m[k]
		if !ok || !now.Before(until) || restingUntil.renewAsked[k].Equal(until) {
			continue
		}
		if !slices.Contains(out, r.Model) {
			out = append(out, r.Model)
		}
	}
	slices.Sort(out)
	return out
}

// toldAsked is told a reading's word by a magpie on this computer that
// read it and serves no gateway (ToldPath); guarded as a lifted rest is
// (unrestRefused): a word told lets the account's next request through.
func (s *Server) toldAsked(w http.ResponseWriter, r *http.Request) {
	if why := unrestRefused(r); why != "" {
		log.Printf("refused %s %s from %s: %s", r.Method, r.URL.Path, PeerText(r), why)
		writeError(w, provider.Chat, http.StatusForbidden, why)
		return
	}
	if refuseHeld(w, r, "this gateway key is held to a budget, models or accounts, so it tells no reading") {
		return
	}
	if r.Method == http.MethodGet {
		agent, user := r.URL.Query().Get("agent"), r.URL.Query().Get("user")
		if agent == "" && user == "" {
			writeError(w, provider.Chat, http.StatusBadRequest, "name the account: ?agent=…&user=…")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"models": easedModels(agent, user)})
		return
	}
	var in struct {
		Told  string      `json:"told"`
		Agent string      `json:"agent"`
		User  string      `json:"user"`
		Room  []string    `json:"room"`
		Was   []time.Time `json:"was"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil || in.Agent == "" && in.User == "" {
		writeError(w, provider.Chat, http.StatusBadRequest, "name the word and the account: {\"told\": …, \"agent\": …, \"user\": …}")
		return
	}
	switch in.Told {
	case "eased":
		eased(in.Agent, in.User, func(model string) bool { return slices.Contains(in.Room, model) })
	case "renewed":
		renewed(in.Agent, in.User)
	case "started":
		restarted(in.Agent, in.User)
	case "credits":
		creditsKnown(in.Agent, in.User)
	case "plan":
		planChanged(in.Agent, in.User)
	case "moved":
		windowMoved(in.Agent, in.User, in.Was)
	default:
		writeError(w, provider.Chat, http.StatusBadRequest, "told: eased, renewed, started, credits, plan or moved, not "+in.Told)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"told": in.Told})
}
