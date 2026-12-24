package gateway

import (
	"context"
	"errors"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/lazyre"
)

// Anthropic serves some models to newer Claude Codes only, and refuses an
// older one's request with claude_code_version_too_old. magpie's runs are
// held at a Claude Code that loads the helper's tap (claudecode.ForRuns),
// so such a refusal can come any day for a new model. The turn is then
// asked again, once, on a newer Claude Code: the user's own when that is
// new enough, else a second download beside the first (FetchNewer). The
// model's next turns run there from the start, till magpie restarts; every
// other model's stay where they were. The interactive mode's replies come
// whole there, as they do on a user's own newer Claude Code.
//
// Auto mode's check has a minimum version of its own: a request that asks
// for the check (Request.Safeguards) can be refused with "Auto mode needs a
// newer version of Claude Code" whatever its model. It is asked again the
// same way, and so are the next requests that ask for the check, as
// claude -p where the newer Claude Code gives the check back only so
// (onNewerClaude). A request that doesn't ask for it runs as it did.
//
// The refusals' wording is Claude Code's errors page's; no real one was
// seen as this was written.

// claudeTooOldCode is Anthropic's code for the refusal.
const claudeTooOldCode = "claude_code_version_too_old"

// The refusal's two wordings, a model's and an organization's (the last
// alternative an earlier one's), for a Claude Code that passes no code on.
var (
	claudeTooOldModel = lazyre.New(`^(?:API Error: 400 )?Claude Code (\d+\.\d+\.\d+)\S* does not support this model; version (\d+\.\d+\.\d+)\S* or newer is required`)
	claudeTooOldOrg   = lazyre.New(`^(?:API Error: 400 )?Claude Code (?:(\d+\.\d+\.\d+)\S* or later is required for your organization|\S+ is older than the minimum version required by your organization's policy)`)
	claudeTooOldOn    = lazyre.New(`You're on (\d+\.\d+\.\d+)`)
	claudeTooOldGuard = lazyre.New(`^(?:API Error: 400 )?Auto mode needs a newer version of Claude Code`)
)

// guardMin is the version the errors page points to for the auto mode
// refusal, which names none: the first whose auto mode is all the server's
// check (the billing page's "When Claude Code's own classifier requests
// end").
const guardMin = "2.1.345"

// claudeTooOld is such a refusal.
type claudeTooOld struct {
	// need is the version it asks for, as far as it says
	need claudecode.Need
	// model: it is the model that asks for it, of every account; guard:
	// auto mode's check, of every model; else the account's organization,
	// or what the refusal doesn't say
	model bool
	org   bool
	guard bool
}

// claudeTooOldIn is the refusal a run's failure is, nil for any other: by
// its code, else by the docs' wording of a 400.
func claudeTooOldIn(status int, code, text string) *claudeTooOld {
	coded := code == claudeTooOldCode
	if !coded && status != http.StatusBadRequest {
		return nil
	}
	if m := claudeTooOldModel.FindStringSubmatch(text); m != nil {
		return &claudeTooOld{need: claudecode.Need{Min: m[2], Not: m[1]}, model: true}
	}
	if m := claudeTooOldOrg.FindStringSubmatch(text); m != nil {
		t := &claudeTooOld{need: claudecode.Need{Min: m[1]}, org: true}
		if on := claudeTooOldOn.FindStringSubmatch(text); on != nil {
			t.need.Not = on[1]
		}
		return t
	}
	if claudeTooOldGuard.MatchString(text) {
		return &claudeTooOld{need: claudecode.Need{Min: guardMin}, guard: true}
	}
	if coded {
		return &claudeTooOld{}
	}
	return nil
}

// asks is who needs the newer Claude Code, in an error's words.
func (t *claudeTooOld) asks() string {
	switch {
	case t.org:
		return "this account's organization needs"
	case t.guard:
		return "auto mode's check needs"
	}
	return "this model needs"
}

// newerAsk is what a request asks of Claude, as far as the Claude Code it
// needs goes: the model's own id on account, and whether it asks for auto
// mode's check.
type newerAsk struct {
	account, model string
	guard          bool
}

// Claude Code's lookups for a newer version, vars so that tests neither
// look at the machine's own nor download one.
var (
	claudeForNeed    = claudecode.ForNeed
	claudeFetchNewer = claudecode.FetchNewer
	claudeLoadsTap   = claudecode.LoadsTap
)

// claudeNeeds is what was asked for since magpie started: by the model
// alone when it is the model's (claudeTooOld.model), for every request that
// asks for auto mode's check when it is that (guardNeedKey), else by the
// account and the model.
var claudeNeeds = struct {
	sync.Mutex
	m map[string]claudecode.Need
}{m: map[string]claudecode.Need{}}

func claudeNeedModel(model string) string {
	return strings.TrimSuffix(strings.ToLower(model), "[1m]")
}

func claudeNeedKey(account, model string) string {
	return account + "\x00" + claudeNeedModel(model)
}

const guardNeedKey = "\x00auto mode"

// noteClaudeNeed keeps that t was the answer to a.
func noteClaudeNeed(a newerAsk, t *claudeTooOld) {
	key := claudeNeedKey(a.account, a.model)
	switch {
	case t.model:
		key = claudeNeedModel(a.model)
	case t.guard:
		key = guardNeedKey
	}
	claudeNeeds.Lock()
	claudeNeeds.m[key] = claudeNeeds.m[key].With(t.need)
	claudeNeeds.Unlock()
}

// claudeNeedOf is what the likes of a were refused for, the zero Need when
// none was.
func claudeNeedOf(a newerAsk) claudecode.Need {
	claudeNeeds.Lock()
	defer claudeNeeds.Unlock()
	if len(claudeNeeds.m) == 0 {
		return claudecode.Need{}
	}
	n := claudeNeeds.m[claudeNeedModel(a.model)].With(claudeNeeds.m[claudeNeedKey(a.account, a.model)])
	if a.guard {
		n = n.With(claudeNeeds.m[guardNeedKey])
	}
	return n
}

// newerClaudeFor is the Claude Code a run for a is started with in place of
// the ordinary one, "" for that one: it does, or none that would is here
// yet, when the turn is refused and looks for one (answer).
func newerClaudeFor(a newerAsk) string {
	n := claudeNeedOf(a)
	if !n.Set() {
		return ""
	}
	b, err := claudeBinary()
	if err != nil || b.wsl != nil {
		return "" // the sign-in and the Claude Code are the distro's
	}
	if p := claudeForNeed(n); p != b.path {
		return p
	}
	return ""
}

// guardPrintCode is claudePrint's code for a run that is claude -p for auto
// mode's check, on a newer Claude Code it needs that loads no tap: in the
// interactive mode nothing there gives the check's result back.
const guardPrintCode = "auto-mode"

// onNewerClaude has req's run started with the newer Claude Code its model
// on account, or auto mode's check, needs, if it needs one: as the user's
// setting says, but -p when the request asks for that check and that one
// gives it back only so.
func onNewerClaude(req *Request, account, model string) {
	req.newerClaude = newerClaudeFor(newerAsk{account, model, len(req.Safeguards) > 0})
	if req.newerClaude == "" || len(req.Safeguards) == 0 || !claudeTUIOn() || req.tuiRefused || req.unpasted || claudeLoadsTap(req.newerClaude) {
		return
	}
	req.guardPrint = true
	if req.clientCache != nil {
		req.clientCache.print = true
	}
}

// claudeOwnModel is the context key of the model's id at Anthropic, which a
// refusal is about, whatever name the user lists it by.
type claudeOwnModel struct{}

func claudeModelOf(r *http.Request, listed string) string {
	if own, _ := r.Context().Value(claudeOwnModel{}).(string); own != "" {
		return own
	}
	return listed
}

// asksNewer is whether t, a refusal of req's or nil, is answered with a
// newer Claude Code (Request.tooOld): the auto mode one only of a request
// that asks for its check, and goes back as it came for any other.
func (req *Request) asksNewer(t *claudeTooOld) bool {
	return t != nil && req.tooOld != nil && (!t.guard || len(req.Safeguards) > 0)
}

// redoAsNewer is relayFailing's status for a turn refused as made by too
// old a Claude Code, with nothing of its reply said, that a newer one here
// can be asked: serveSubscriptionAs asks it again, once (newerCode).
const redoAsNewer = -4504

// newerCode is serveSubscriptionAs's redo for that second try.
const newerCode = "newer"

// newerWait is how long a refused turn waits for the newer Claude Code's
// download, which goes on past it for the next one.
var newerWait = 60 * time.Second

// answer keeps t, which ran, of version, was answered for a, and says what
// becomes of the turn: asked again on a newer Claude Code, which is here by
// then, or the status and the words it is answered with, msg and what
// magpie has to say of it. A turn asked again already (redo) or whose
// client has some of a reply (begun) is not asked again.
func (t *claudeTooOld) answer(ctx context.Context, a newerAsk, ran claudeCLI, version, msg, redo string, begun bool) (again bool, code int, said string) {
	if t.need.Not == "" {
		t.need.Not = version // it didn't say which it refused
	}
	noteClaudeNeed(a, t)
	once := redo == "" && !begun && ctx.Err() == nil
	if redo == newerCode {
		log.Printf("claude: Anthropic refused %s as made by too old a Claude Code again, on %s", a.what(t), version)
		return false, http.StatusBadRequest, msg + " (magpie: this turn was asked again on a newer Claude Code already, and refused there too.)"
	}
	wait := newerWait
	if !once {
		wait = 0
	}
	code, why := t.fetch(ctx, claudeNeedOf(a), ran, wait)
	switch {
	case why == "" && once:
		log.Printf("claude: Anthropic refused %s as made by too old a Claude Code, with nothing of the reply said: asked again on a newer one, as its next turns are", a.what(t))
		return true, code, msg
	case why == "":
		why = "a Claude Code new enough for it is here now, and the next turns run on it: ask again"
	}
	log.Printf("claude: Anthropic refused %s as made by too old a Claude Code: %s", a.what(t), why)
	if code == http.StatusServiceUnavailable && !begun {
		return false, code, why
	}
	// Anthropic's words, which name the status: a reply that breaks off
	// with them rests no account
	return false, http.StatusBadRequest, msg + " (magpie: " + why + ".)"
}

// what is what t refused of a, in a log line's words.
func (a newerAsk) what(t *claudeTooOld) string {
	if t.guard {
		return "auto mode's check on " + a.model
	}
	return a.model
}

// fetch has a Claude Code that is what n asks for here, downloaded when
// none is and wait allows, or says why not, with the status a request that
// needs it is answered with. ran is the one that was refused.
func (t *claudeTooOld) fetch(ctx context.Context, n claudecode.Need, ran claudeCLI, wait time.Duration) (code int, why string) {
	code = http.StatusBadRequest
	if !n.Set() {
		return code, "Claude Code here is older than Anthropic asks for: update it with `claude update`"
	}
	needs := t.asks() + " a newer Claude Code, " + n.String()
	if ran.wsl != nil {
		// the sign-in and the Claude Code are the distro's
		return code, needs + ": run `claude update` in WSL, then ask again"
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	_, err := claudeFetchNewer(ctx, n)
	var newest *claudecode.NewestTooOld
	switch {
	case err == nil:
		return code, ""
	case errors.Is(err, claudecode.ErrNewerDownloading):
		// as with no Claude Code here at all (claudeMissing): no account
		// rests for it, and another provider is asked
		return http.StatusServiceUnavailable, "A new enough " + claudeMissingSaid + ": " + t.asks() + " " + n.String() + ". magpie is downloading Anthropic's newest build, about 240 MB; try again in a minute or two"
	case errors.Is(err, claudecode.ErrDownloadOff):
		return code, needs + ", and yours is older: run `claude update`, or turn \"Download Claude Code automatically\" on in the Claude subscription's Advanced, then ask again"
	case errors.As(err, &newest):
		return code, needs + ", and Anthropic's newest build is " + newest.Newest + ": ask again once a newer one is out"
	}
	log.Printf("claude: a newer Claude Code couldn't be had: %v", err)
	return code, needs + ", and magpie's download of one failed (its log says why): it is tried again in a few minutes, or run `claude update`"
}

// ClaudeNewer is a model whose replies come whole: Model as the user's list
// has it, served now by a Claude Code Needs or newer, which magpie can't
// read as it writes.
type ClaudeNewer struct {
	Model string `json:"model"`
	Needs string `json:"needs"`
}

// claudeServedNewer are the models a newer Claude Code has answered in the
// interactive mode, by the id the user lists each by.
var claudeServedNewer = struct {
	sync.Mutex
	m map[string]struct{ account, model string }
}{m: map[string]struct{ account, model string }{}}

// claudeGuarded is ClaudeMode.Guard.
var claudeGuarded atomic.Bool

// noteNewerClaude keeps, for the provider page, how req was answered.
func noteNewerClaude(req *Request, run *subscriptionRun, account, model string) {
	if len(req.Safeguards) > 0 {
		claudeGuarded.Store(req.guardPrint && !req.interactive)
	}
	if !req.interactive || req.newerClaude == "" || run.claude.path != req.newerClaude {
		return
	}
	claudeServedNewer.Lock()
	claudeServedNewer.m[strings.TrimSuffix(req.Model, "[1m]")] = struct{ account, model string }{account, model}
	claudeServedNewer.Unlock()
}

// claudeNewerNow is ClaudeMode.Newer: the models served by a newer Claude
// Code than the others because Anthropic refused those an older one, while
// that holds: not once the ordinary one is new enough, nor on one that
// loads the tap. One an account's organization asks it for is left out, as
// that isn't said of the model.
func claudeNewerNow() []ClaudeNewer {
	claudeServedNewer.Lock()
	served := maps.Clone(claudeServedNewer.m)
	claudeServedNewer.Unlock()
	var out []ClaudeNewer
	for listed, by := range served {
		claudeNeeds.Lock()
		min := claudeNeeds.m[claudeNeedModel(by.model)].Min
		claudeNeeds.Unlock()
		if min == "" {
			continue
		}
		if p := newerClaudeFor(newerAsk{account: by.account, model: by.model}); p != "" && !claudeLoadsTap(p) {
			out = append(out, ClaudeNewer{Model: listed, Needs: min})
		}
	}
	slices.SortFunc(out, func(a, b ClaudeNewer) int { return strings.Compare(a.Model, b.Model) })
	return out
}
