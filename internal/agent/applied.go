package agent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// An agent's config is a file anyone can write: another switcher, an
// installer, the agent's own setup. One that takes magpie out leaves the
// row showing a magpie model while the agent asks its own vendor for it, and
// the user blames magpie. So magpie remembers what it last set on each agent
// (applied.json, beside the stash) and says when that no longer holds —
// Drift — with the way to set it again.

var appliedMu sync.Mutex

// applied is what magpie last set on one agent, and when.
type applied struct {
	At     time.Time         `json:"at"`
	Fields map[string]string `json:"fields"` // field key → value
	// Kept: the user took the agent's config as it was (Keep) while magpie
	// had it set up, which still says magpie set it up (setUp)
	Kept bool `json:"kept,omitempty"`
}

func appliedPath() string { return filepath.Join(filepath.Dir(provider.Path()), "applied.json") }

// appliedLoad is agent id → what magpie set on it.
func appliedLoad() map[string]applied {
	out := map[string]applied{}
	if b, err := os.ReadFile(appliedPath()); err == nil {
		json.Unmarshal(b, &out)
	}
	genAppliedInto(out)
	return out
}

// appliedSave writes m as applied.json. It holds what magpie set on every
// agent, and appliedLoad reads a file that doesn't parse as empty: such a
// file is copied aside first, and one that can't be copied isn't written
// over (#2263).
func appliedSave(m map[string]applied) {
	// a generation's record (gen.go) stays in memory, never in the file
	if genAppliedHeld() {
		m = maps.Clone(m)
		maps.DeleteFunc(m, func(id string, _ applied) bool { return isGenKey(id) })
	}
	if err := lastgood.KeepUnparsed(appliedPath(), lastgood.Into[map[string]applied]); err != nil {
		log.Printf("applied.json wasn't written over: %v", err)
		return
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	os.MkdirAll(filepath.Dir(appliedPath()), 0o755)
	os.WriteFile(appliedPath(), b, 0o600)
	filememo.Look(appliedPath())
}

// appliedOf is what magpie set on agent id. Every look at an agent's
// drift asks it, for every agent a poll lists, so the file is parsed once
// a change and the map is shared: callers only read it.
func appliedOf(id string) applied {
	if isGenKey(id) {
		return genAppliedOf(id)
	}
	appliedMu.Lock()
	defer appliedMu.Unlock()
	m, _ := filememo.Read("applied", appliedPath(), func(b []byte) (map[string]applied, error) {
		out := map[string]applied{}
		json.Unmarshal(b, &out)
		return out, nil
	})
	return m[id]
}

// record keeps what a field reads after magpie set it; a field put back to
// the agent's default is magpie's no longer.
func record(id, key, v string) {
	if isGenKey(id) {
		genRecord(id, key, v)
		return
	}
	appliedMu.Lock()
	defer appliedMu.Unlock()
	m := appliedLoad()
	a := m[id]
	if a.Fields == nil {
		a.Fields = map[string]string{}
	}
	if v == "" {
		delete(a.Fields, key)
	} else {
		a.Fields[key] = v
	}
	a.At = time.Now()
	m[id] = a
	appliedSave(m)
}

// Apply sets one of the agent's fields and remembers it as magpie's, so it
// can be told apart from what something else writes there later. Every
// setting of a field by the user goes through here. A field magpie set
// before that this one moves too is magpie's doing as well: Claude Code's
// Default takes its tiers and subagent model out with magpie's endpoint,
// which read as changed outside magpie, and the drift kept the row up
// among the connected ones while it said Not connected (#834).
func (a *Agent) Apply(key, v string) error {
	if a.Native != nil {
		return a.Native.Apply(key, v)
	}
	f := a.Field(key)
	if f == nil {
		return nil
	}
	// a found group named by its old id is written as it is listed now,
	// auto/<model> (autoref.go); the user's own setting is as they wrote it
	if pub, ok := a.publicValue(v); ok && !f.owns(v) {
		v = pub
	}
	was := a.Values()
	if err := f.Set(v); err != nil {
		return err
	}
	now := a.Values()
	for k := range appliedOf(a.ID).Fields {
		if k != f.Key && now[k] != was[k] {
			record(a.ID, k, now[k])
		}
	}
	// the user's own setting isn't magpie's to put back or take out; a
	// value of their own in a field of magpie's takes back what magpie
	// recorded there before
	if !f.Own {
		if v := f.Get(); f.owns(v) {
			record(a.ID, f.Key, "")
		} else {
			record(a.ID, f.Key, v)
		}
	}
	// magpie picked in by the user's own hand (magpie model, a pick in
	// the CLI) connects it again: whether it did is asked past the
	// switch-off, which would otherwise say it didn't (setUp)
	if a.Disconnected() {
		a.offSeen = true
		on := a.Wired()
		a.offSeen = false
		if on {
			forget(a.ID + disconnectedKey)
		}
	}
	return nil
}

// Drift is how an agent differs from what magpie set on it.
type Drift struct {
	// Kind says what is off:
	//   "unwired"  the model is magpie's but the config no longer sends it
	//              through magpie (Check);
	//   "outside"  the config is right, but something beyond it that
	//              setting it again can't change takes the agent's
	//              requests elsewhere (Outside);
	//   "replaced" a magpie model magpie set was replaced by the agent's own;
	//   "bypassed" the config is right, yet the agent was used since and
	//              nothing of it reached the gateway — it runs on an old
	//              config, or something outside the file overrides it;
	//   "unreachable" the config is right, but the address off loopback
	//              it names the gateway at doesn't answer (#1013);
	//   "proxied"  the config is right, but the agent sends its requests
	//              for the gateway through a proxy (Addr) that doesn't
	//              pass them on to it (codex_proxy.go), or one magpie
	//              can't see answered them in the gateway's place (no
	//              Addr; answeredElsewhere).
	Kind   string `json:"kind"`
	Field  string `json:"field"`         // the field it shows on
	Now    string `json:"now,omitempty"` // what that field says now
	Want   string `json:"want"`          // what setting it again sets
	Detail string `json:"detail"`        // what exactly is off, for a tooltip
	// Unserved says the gateway doesn't take the model any more, so
	// setting it again can't help; Detail says to pick another. Or that a
	// ChatGPT workspace keeps Codex off magpie, which nothing here changes
	// (codex_workspace.go): the row shows Detail itself, with no button
	Unserved bool `json:"unserved,omitempty"`
	// Addr is where an unreachable agent is pointed; Move, when set, the
	// address WSL reaches Windows at now, which Reapply points it at.
	Addr string `json:"addr,omitempty"`
	Move string `json:"move,omitempty"`
}

// started is when this process — and the gateway in it — came up: before
// then, a request the gateway missed says nothing about the agent.
var started = time.Now()

// Drift says what, if anything, keeps the agent off what magpie set: its
// config first (wiring, then each field against magpie's record), then —
// the config being right — whether its latest use actually came through.
// A field moved from one magpie model to another (the agent's own picker)
// isn't drift; one moved off magpie is.
func (a *Agent) Drift() *Drift {
	return a.drift(nil)
}

// DriftShown is Drift for the window's poll, which only shows it: whether
// a value is one of magpie's models is remembered per value while
// provider.StampNow stays the same, shownValuesFor at most. Each poll
// asked every field's whole option list for it, built again once a
// minute: 27 MB of the 50 MB a magpie with real accounts allocated in
// three minutes with the window up. What the stamp can't see (a provider
// resting, a model retired by its date) shows within shownValuesFor;
// Reapply, rewiring and a launch ask Drift, which reads them now.
func (a *Agent) DriftShown() *Drift {
	return a.drift(&shownValues)
}

func (a *Agent) drift(memo *valueMemo) *Drift {
	d := a.driftRead(memo)
	// a config that can't be read has none of what magpie wrote in it, as
	// far as each look at it can tell: the file is what is wrong, not that
	if d != nil && a.Native == nil && !d.Unserved && (d.Kind == "unwired" || d.Kind == "replaced") {
		for _, p := range append([]string{a.Path}, a.files...) {
			if p == stashPath() {
				continue // magpie's own
			}
			if why := unreadable(a.Name, p); why != "" {
				d.Kind, d.Detail = "unwired", why
				break
			}
		}
	}
	return d
}

// driftRead is drift as the agent's files read.
func (a *Agent) driftRead(memo *valueMemo) *Drift {
	if a.Native != nil {
		s := a.Native.Read()
		if s.Provider == "invalid" {
			return &Drift{Kind: "unwired", Field: "model", Detail: s.Detail}
		}
		return nil
	}
	if len(a.Fields) == 0 || a.theInstalled() {
		return nil
	}
	vals := a.Values()
	opts := fieldOptions{}
	valueIn := func(a *Agent, f Field, v string, vals map[string]string, opts fieldOptions) bool {
		if memo == nil {
			return magpieValueIn(a, f, v, vals, opts)
		}
		return memo.in(a, f, v, vals, opts)
	}
	// the field on one of magpie's models: where drift shows, and what
	// setting it again sets
	on, onMagpie := a.Fields[0], false
	for _, f := range a.Fields {
		if valueIn(a, f, vals[f.Key], vals, opts) {
			on, onMagpie = f, true
			break
		}
	}
	// a provider named magpie the user wrote by hand is theirs to keep as
	// they like: there is nothing magpie set to drift from, and Reapply
	// would write magpie's over it
	if onMagpie && a.handWired() {
		return nil
	}
	if a.Check != nil {
		if d := a.Check(); d != "" {
			return &Drift{Kind: "unwired", Field: on.Key, Now: vals[on.Key], Want: vals[on.Key], Detail: d, Unserved: noticeUnserved.said(d)}
		}
	}
	if a.Outside != nil {
		if d := a.Outside(); d != "" {
			return &Drift{Kind: "outside", Field: on.Key, Now: vals[on.Key], Want: vals[on.Key], Detail: d, Unserved: noticeCodexRules.said(d)}
		}
	}
	rec := appliedOf(a.ID)
	// still joined, a model off magpie is one picked in the agent, beside
	// magpie's in its list (dsh's /model), not a change from outside; so is
	// one Codex picks beside its ChatGPT sign-in, which still goes through
	// magpie (#2424: the row went red with Reconnect)
	joined := a.Joined != nil && a.Joined()
	picked := joined || a.Beside != nil && a.Beside()
	for _, f := range a.Fields {
		want, ok := rec.Fields[f.Key]
		// a field that reads empty while it follows another (Claude Code's
		// tiers and subagents on its main model) runs on that one's model:
		// the main model moved onto the one magpie set the field to reads
		// as following it, not as the field put back to the agent's own
		// default (#1050)
		now := vals[f.Key]
		if now == "" && f.Follows != "" {
			now = vals[f.Follows]
		}
		if !ok || picked || now == want || !valueIn(a, f, want, vals, opts) || valueIn(a, f, now, vals, opts) || sameGroup(want, now) {
			continue
		}
		d := &Drift{Kind: "replaced", Field: f.Key, Now: vals[f.Key], Want: want}
		if d.Now == "" {
			d.Detail = noticeChangedDefault.say("agent", a.Name, "field", f.Label, "want", want)
		} else {
			d.Detail = noticeChanged.say("agent", a.Name, "field", f.Label, "now", d.Now, "want", want)
		}
		return d
	}
	if onMagpie || joined {
		if d := a.unreachable(on, vals[on.Key]); d != nil {
			return d
		}
		if d := a.proxied(on, vals[on.Key]); d != nil {
			return d
		}
	}
	if a.Reached != nil && onMagpie {
		if at, to, refused := a.Reached(rec.At); !at.IsZero() {
			switch {
			// a request the gateway saw since, or one to where the config
			// keeps magpie (Codex's kept address, a reverse proxy, #1985),
			// came through
			case !sameHost(to, gateway.URL()) && !sameHost(to, a.pointedAt()) && lastSeen(a.ID).Before(at.Add(-2*time.Second)):
				return &Drift{Kind: "bypassed", Field: on.Key, Now: vals[on.Key], Want: vals[on.Key],
					Detail: noticeWentElsewhere.say("agent", a.Name, "time", at.Format("15:04"), "host", hostOf(to))}
			case refused:
				return &Drift{Kind: "bypassed", Field: on.Key, Now: vals[on.Key], Want: vals[on.Key],
					Detail: noticeNotRunning.say("agent", a.Name, "time", at.Format("15:04"))}
			}
		}
	}
	if a.Answered != nil && onMagpie {
		if d := a.answeredElsewhere(on, vals[on.Key], rec.At); d != nil {
			return d
		}
	}
	if a.LastUsed != nil && onMagpie {
		if used := a.LastUsed(); bypassed(used, rec.At, lastSeen(a.ID)) {
			return &Drift{Kind: "bypassed", Field: on.Key, Now: vals[on.Key], Want: vals[on.Key],
				Detail: noticeNoneReached.say("agent", a.Name, "time", used.Format("15:04"))}
		}
	}
	return nil
}

// what driftRead says, with a {time} as "15:04", which the page writes its
// own way (noticeTime in i18n.js)
var (
	noticeChanged        = newNotice("{agent}'s config was changed outside magpie: {field} is {now}, not {want} as magpie set it.")
	noticeChangedDefault = newNotice("{agent}'s config was changed outside magpie: {field} is the agent's default, not {want} as magpie set it.")
	noticeWentElsewhere  = newNotice("{agent}'s last request ({time}) went to {host}, not magpie — it was started before magpie set it up and still runs on its old config: quit and reopen it.")
	noticeNotRunning     = newNotice("{agent} couldn't reach magpie at {time} — magpie wasn't running then, so it has none of magpie's models: quit and reopen it.")
	noticeNoneReached    = newNotice("{agent} was used at {time} but none of its requests reached magpie — one started before magpie set it up still runs on its old config: restart it.")
)

// installedURL is the gateway of the magpie people install, on its own
// port, the one its Settings have; a magpie MAGPIE_ADDR puts on another
// (magpie-dev, a sandbox) is run beside it.
var installedURL = gateway.SavedURL

// elsewhere: this magpie is not on the installed one's port.
func elsewhere() bool { return !sameHost(gateway.URL(), installedURL()) }

// theInstalled: this magpie runs beside the installed one, and the agent is
// wired to that one's gateway, not this one's — the installed magpie set it
// up, so it is that one's to check, not drift here. Otherwise the two would
// take turns flagging each other's wiring.
func (a *Agent) theInstalled() bool {
	if !elsewhere() || a.Path == "" {
		return false
	}
	// the bytes filememo keeps, looked at in place: a copy of the file and
	// two strings of it for each field's drift was 5 MB a poll of a Codex
	// config.toml of 1.5 MB, in a magpie beside the installed one (a dev
	// build)
	b, err := filememo.Read("bytes", a.Path, func(b []byte) ([]byte, error) { return b, nil })
	if err != nil {
		return false
	}
	return bytes.Contains(b, []byte(hostOf(installedURL()))) && !bytes.Contains(b, []byte(hostOf(gateway.URL())))
}

// bypassed: the agent was used — while this gateway was up and after magpie
// last set it — and no request of it arrived since. A request leaves within
// moments of the prompt; a little grace keeps one in flight from counting.
// lastSeen is when the agent's last request reached this process's gateway
// (usage.LastSeen). What usage.Saw records lasts as long as the process, so
// a test that stands for a request gives its own here.
var lastSeen = usage.LastSeen

func bypassed(used, applied, seen time.Time) bool {
	const grace = 30 * time.Second
	return !used.IsZero() && used.After(started) && used.After(applied) &&
		time.Since(used) > grace && seen.Before(used.Add(-2*time.Second))
}

// magpieValue: the value is one of magpie's models as this agent spells it,
// its suffix after the model (SplitSuffix) aside; a list of models is the
// user's own.
func magpieValue(a *Agent, f Field, v string, vals map[string]string) bool {
	return magpieValueIn(a, f, v, vals, nil)
}

// fieldOptions keeps each field's options, by its key, for one look at an
// agent's values: Drift asks magpieValue up to three times a field, and
// Claude Code's options (claudeViaMagpie, its own models) were made anew
// each time, 35 MB of what forty polls with real accounts allocated.
type fieldOptions map[string][]Option

func (o fieldOptions) of(f Field, vals map[string]string) []Option {
	if o == nil {
		return f.Options(vals)
	}
	opts, ok := o[f.Key]
	if !ok {
		opts = f.Options(vals)
		o[f.Key] = opts
	}
	return opts
}

// valueMemo remembers magpieValueIn's answers (DriftShown).
type valueMemo struct {
	sync.Mutex
	stamp provider.Stamp
	at    time.Time
	m     map[string]bool
}

var shownValues valueMemo

// shownValuesFor is how long DriftShown keeps an answer while
// provider.StampNow says nothing changed.
const shownValuesFor = 5 * time.Minute

func (m *valueMemo) in(a *Agent, f Field, v string, vals map[string]string, opts fieldOptions) bool {
	if v == "" {
		return false
	}
	var k strings.Builder
	k.WriteString(a.ID + "\x00" + f.Key + "\x00" + v)
	keys := make([]string, 0, len(vals))
	for kk := range vals {
		keys = append(keys, kk)
	}
	slices.Sort(keys)
	for _, kk := range keys {
		k.WriteString("\x00" + kk + "=" + vals[kk])
	}
	key := k.String()
	stamp := provider.StampNow()
	m.Lock()
	if m.stamp != stamp || time.Since(m.at) >= shownValuesFor || len(m.m) > 512 {
		m.stamp, m.at, m.m = stamp, time.Now(), nil
	}
	yes, ok := m.m[key]
	m.Unlock()
	if ok {
		return yes
	}
	// the stamp is read before the answer: a change while it is moves it
	// past the one kept, and the next call asks again
	yes = magpieValueIn(a, f, v, vals, opts)
	m.Lock()
	if m.stamp == stamp {
		if m.m == nil {
			m.m = map[string]bool{}
		}
		m.m[key] = yes
	}
	m.Unlock()
	return yes
}

// magpieValueIn is magpieValue reading a field's options from opts, made
// for the same vals; nil reads them anew.
func magpieValueIn(a *Agent, f Field, v string, vals map[string]string, opts fieldOptions) bool {
	// the user's own setting (a permission mode) is never one of magpie's
	if v == "" || f.owns(v) {
		return false
	}
	v, _, one := a.split(v)
	if !one || a.Spelled != nil && !a.Spelled(v) {
		return false
	}
	if isMagpie(v) {
		return true
	}
	// spelled as magpie's provider in the agent's own config (OpenCode's
	// magpie/…): magpie's even when its list there doesn't have the model
	if ref, ok := strings.CutPrefix(v, magpieID+"/"); ok && isMagpie(ref) {
		return true
	}
	if f.Options == nil {
		return false
	}
	for _, o := range opts.of(f, vals) {
		if o.Value == v {
			return o.Ref != ""
		}
	}
	return false
}

// refIn is the model a field's value v names, without the agent's own
// suffix or its spelling of magpie as the provider: "" for several.
func (a *Agent) refIn(v string) string {
	m, _, one := a.split(v)
	if !one {
		return ""
	}
	return strings.TrimPrefix(m, magpieID+"/")
}

// groupNamed is the routing group ("group/<id>") a model value reaches at
// the gateway: a group's own id, or a model's id without a provider in it
// that the gateway takes as a group's (provider.GroupFor: gpt-6.1-sol is
// group/auto-gpt-6-1-sol); "" for any other.
func groupNamed(v string) string {
	// Claude Code's [1m] mark rides on the group's id as it does on a
	// model's, and one of the two values here comes from the agent's own
	// settings: without it off, a group read back marked is not the one
	// magpie set (GroupFor takes it off; so does GroupFinder)
	v = strings.TrimSuffix(strings.TrimSpace(v), "[1m]")
	v = strings.TrimPrefix(v, magpieID+"/")
	if provider.IsGroupRef(v) {
		return provider.CanonicalRef(v) // auto/<model> and group/auto-<slug> are one group
	}
	g, _ := provider.GroupFor(v)
	return g
}

// sameGroup: two values of a field reach the same routing group, one by
// the group's id and the other by its model's name (#750: Codex's config
// read gpt-6.1-sol where magpie had set group/auto-gpt-6-1-sol). Asked for
// either, the gateway serves the group, so the one is not the other
// replaced.
func sameGroup(a, b string) bool {
	g := groupNamed(a)
	return g != "" && g == groupNamed(b)
}

// setAsGroup: magpie set the agent's field to a routing group, and v names
// that group by its model's name (sameGroup) — magpie's model still, for an
// agent whose config sends v to magpie's gateway.
func setAsGroup(id, key, v string) bool {
	if v == "" || isMagpie(v) {
		return false
	}
	want, ok := appliedOf(id).Fields[key]
	return ok && sameGroup(want, v)
}

func orDefault(v string) string {
	if v == "" {
		return "the agent's default"
	}
	return v
}

// Reapply sets again what magpie set on the agent: what drifted, else its
// fields as they read now — for a config taken off magpie in a way no check
// catches. A replaced field brings back the others magpie set with it.
// Either way the record is renewed, so a use before now no longer counts.
func (a *Agent) Reapply() error {
	if a.Native != nil {
		return a.Native.Connect()
	}
	d := a.Drift()
	if d != nil && d.Kind == "unreachable" && d.Move != "" && a.move != nil {
		return a.move(d.Addr, d.Move)
	}
	if d != nil && d.Kind == "replaced" {
		rec := appliedOf(a.ID)
		// the model first: the others (an effort) are checked against it
		if err := a.Apply(d.Field, d.Want); err != nil {
			return err
		}
		for _, f := range a.Fields {
			if v, ok := rec.Fields[f.Key]; ok && f.Key != d.Field && f.Get() != v {
				if err := a.Apply(f.Key, v); err != nil {
					return err
				}
			}
		}
		return nil
	}
	vals := a.Values()
	for _, f := range a.Fields {
		// magpie as the agent's provider too (Claude Desktop's provider
		// field, beside its tiers on magpie's models), as Wired takes it:
		// left out, Reconnect set the tiers again and never the gateway
		// Check found off (dumplings on Discord)
		if v := vals[f.Key]; v != "" && !f.owns(v) && (d != nil && f.Key == d.Field || v == magpieID || magpieValue(a, f, v, vals)) {
			if err := a.Apply(f.Key, v); err != nil {
				return err
			}
		}
	}
	return nil
}

// Keep takes the agent's config as it is now: what magpie set before is
// forgotten, and no longer said to have been changed. The agent stays one
// magpie set up (setUp): an entry with no fields is kept for it, so one
// whose magpie is spelled as a provider of its own config still reads as
// connected.
func (a *Agent) Keep() {
	appliedMu.Lock()
	defer appliedMu.Unlock()
	m := appliedLoad()
	if _, ok := m[a.ID]; !ok {
		return
	}
	m[a.ID] = applied{Kept: true}
	appliedSave(m)
}

// forgetSetUp is Disconnect's Keep: what magpie set is forgotten, and so is
// that magpie set the agent up at all.
func (a *Agent) forgetSetUp() {
	appliedMu.Lock()
	defer appliedMu.Unlock()
	m := appliedLoad()
	if _, ok := m[a.ID]; !ok {
		return
	}
	delete(m, a.ID)
	appliedSave(m)
}

// setUp reports whether magpie put the agent on magpie and it hasn't been
// disconnected since: a Connect, which stashes what the agent was on
// (connect.was, since 10-03, which a Keep never took away), or a field
// magpie set to one of its models or to itself (applied.json, which Keep
// keeps an entry in). A field set in magpie to a model of the agent's own,
// or its thinking level, doesn't set it up.
//
// The user's switch-off (Disconnected) says it isn't, whatever those
// records still say: a Disconnect whose writes failed partway left them
// both, and the sync and dsh's round then took a provider the user named
// magpie themselves for magpie's route, and wrote magpie's over it at
// every start (chen on Discord, Windows: the switch was off).
func (a *Agent) setUp() bool {
	if !a.offSeen && a.Disconnected() {
		return false
	}
	if stashShared()[a.ID+".connect.was"] != "" {
		return true
	}
	rec := appliedOf(a.ID)
	if rec.Kept {
		return true
	}
	for k, v := range rec.Fields {
		// magpie/<model> as magpie wrote it, its model since gone from the
		// catalog too
		if f := a.Field(k); f != nil && (v == magpieID || prefixed(v) || magpieValue(a, *f, v, rec.Fields)) {
			return true
		}
	}
	return false
}

// handWired: magpie is spelled as a provider of the agent's own config
// (Spelled: Pi's magpie/<model>, OpenCode's provider at the gateway), and
// magpie never set the agent up. A provider named magpie that the user
// wrote by hand is theirs (JFunfunfun on X): the agent isn't connected,
// and magpie neither syncs its list there, renames in it, nor takes it out
// on Disconnect.
//
// An app connected natively (Aside) keeps ownership its own way: its
// provider is magpie's by the key magpie wrote in it.
func (a *Agent) handWired() bool { return a.Native == nil && a.Spelled != nil && !a.setUp() }

// Wired reports whether magpie is in the agent's config: a field on one of
// magpie's models, or on magpie itself (an app whose one setting is magpie
// as its provider). A model on a provider of the agent's own config named
// magpie counts only where magpie set the agent up (handWired).
//
// A Wire field is the connection itself, so it alone says so: a model
// picked beside it doesn't. Claude Desktop's tiers are magpie's own record
// and stay picked while Desktop is back on its Anthropic sign-in. Counted,
// they had its switch say on there, and off and on again, which puts back
// what was magpie's (reconnect), set the tiers and never the gateway: with
// the provider row gone (#11659), no click on the page led back to magpie.
func (a *Agent) Wired() bool {
	if a.Native != nil {
		return a.Native.Read().Provider == "connected"
	}
	return a.namesMagpie() && !a.handWired()
}

// namesMagpie: the agent's config has magpie in it, whoever put it there.
func (a *Agent) namesMagpie() bool {
	// joined by a provider named magpie in the agent's own config (Hermes's
	// providers.magpie, VS Code's magpie group), as a model on it is
	if a.Joined != nil && a.Joined() || a.Beside != nil && a.Beside() {
		return true
	}
	if i := slices.IndexFunc(a.Fields, func(f Field) bool { return f.Wire }); i >= 0 {
		return a.Fields[i].Get() == magpieID
	}
	vals := a.Values()
	for _, f := range a.Fields {
		if v := vals[f.Key]; v == magpieID || magpieValue(a, f, v, vals) || a.Routed != nil && setAsGroup(a.ID, f.Key, v) && a.Routed() {
			return true
		}
	}
	return false
}

// Pick sets a field from the Agents page's model picker. One of magpie's
// models picked on an agent not connected yet connects it first, as its
// switch does, then starts it on that model (the owner: the switch, and a
// model picked in magpie in one click, both): the agent gets magpie's whole
// list, and Disconnect puts back what it had before.
func (a *Agent) Pick(key, v string) error {
	if a.Native != nil {
		value, err := a.Spell(key, v)
		if err != nil {
			return err
		}
		return a.Apply(key, value)
	}
	if f := a.Field(key); f != nil && f.Rewire != nil {
		return f.Rewire(v)
	}
	// the user's own setting never connects the agent to magpie
	if f := a.Field(key); f != nil && !f.owns(v) && !a.Wired() {
		vals := a.Values()
		vals[key] = v
		if v == magpieID || magpieValue(a, *f, v, vals) {
			if _, err := a.connect(); err != nil {
				return err
			}
		}
	}
	return a.Apply(key, v)
}

// Connect puts magpie into the agent's config, the Agents page's switch
// (the owner: an agent is connected to magpie, and its models are picked in
// the agent): the agent's main field goes to one of magpie's models — the
// one serving the model it is on now, else the first — or to magpie itself
// for an app whose one setting is magpie as its provider. Setting it writes
// the provider and the whole catalog in, so the agent's own model list has
// every one of magpie's models. An agent that can keep the model it is on
// (Join) keeps it. An agent already connected is left as it is.
// NoModelsError is Connect's answer while magpie has no models to give
// the agent: no provider or subscription has been added yet. The GUI says
// it in the reader's language by its code (no_models).
type NoModelsError struct{ Agent string }

func (e *NoModelsError) Error() string {
	return "Add a provider or subscription in magpie first, then connect " + e.Agent
}

// AllHiddenError is Connect's answer when magpie has models but none of
// them is left in the agent's lists: the only ones picked for it are gone
// with their provider, or every one is turned off for it (#1989). Saying
// it can't be connected sent the user looking at the agent, when its model
// list is what emptied it. The GUI says it in the reader's language by its
// code (all_hidden).
//
// Kept: they are all of providers kept to other agents (OnlyAgents), which
// no pick of the agent's brings back.
type AllHiddenError struct {
	Agent string
	Kept  bool
}

func (e *AllHiddenError) Error() string {
	if e.Kept {
		// the same words for every agent: the window says them in the
		// reader's language
		return "Every provider in magpie is kept to other agents: allow this one in a provider's settings (Advanced, Allowed agents), then connect it"
	}
	return "None of magpie's models is left in " + e.Agent + "'s model list: pick one under Model list › Pick on the Agents page, then connect " + e.Agent
}

func (a *Agent) Connect() error {
	_, err := a.ConnectHow()
	return err
}

// Connection is how Connect chose the model an agent starts on, for the
// Agents page to say it (#726: Codex showed its last pick, Claude Code a
// Sonnet through magpie and Antigravity some model, with nothing saying
// why). How is one of:
//
//   - "kept": it was connected already, left as it was
//   - "again": the models it was on when it was switched off, put back
//   - "joined": the model it is on stays its own (Codex signed in with
//     ChatGPT), magpie's models join its list
//   - "magpie": an app whose one setting is magpie as its provider
//   - "same": the model it is on now, through magpie
//   - "alike": the model its alias (opus) stands for, through magpie
//   - "default": on its own default with no model set: the first of its
//     own models in its list (the newest, for Claude Code), through magpie
//   - "first": magpie has none of the model it is on: the first on the
//     account it is signed in to, else a subscription's, else the first
//   - "remote": the models a Remote magpie's same agent is on
//     (remote_picks.go)
//
// Field and Value are the field set and what it was set to, where Connect
// picked one model ("" for kept, again and joined).
type Connection struct {
	How   string `json:"how"`
	Field string `json:"field,omitempty"`
	Value string `json:"value,omitempty"`
}

// Rewired, when set, is told of an agent that Connect or Disconnect
// changed: the library gives Codex its servers another way on magpie.
var Rewired func(id string)

func (a *Agent) rewired(err error) {
	if err == nil && Rewired != nil {
		Rewired(a.ID)
	}
}

// ConnectHow is Connect, saying how the model was chosen.
func (a *Agent) ConnectHow() (c Connection, err error) {
	defer func() { a.rewired(err) }()
	if a.Native != nil {
		return Connection{How: "joined"}, a.Native.Connect()
	}
	if len(a.Fields) == 0 || a.Wired() {
		return Connection{How: "kept"}, nil
	}
	return a.connect()
}

// disconnectedKey, after an agent's id, marks in the stash an agent the
// user disconnected: Disconnect sets it, connecting again takes it out.
const disconnectedKey = ".disconnected"

// Disconnected reports whether the user disconnected the agent and hasn't
// connected it since.
func (a *Agent) Disconnected() bool { return stashShared()[a.ID+disconnectedKey] == "1" }

// noModelLeft says why there is no model of magpie's to connect the agent
// to: none added yet (NoModelsError), or every one taken out of its lists
// (AllHiddenError); nil while one is left.
func (a *Agent) noModelLeft() error {
	shown, hidden := provider.CatalogFor(a.ListsFor())
	// nothing to connect it to yet: no provider or subscription added,
	// which said only that it can't be connected (Tystem on Discord)
	if len(shown)+len(hidden) == 0 {
		return &NoModelsError{Agent: a.Name}
	}
	// magpie has models, and every one of them is taken out of the
	// agent's lists (a picked model gone with its provider, one hidden by
	// hand): saying the agent can't be connected sends the user looking
	// at the agent, when its model list is what emptied it (#1989)
	if len(shown) == 0 {
		return &AllHiddenError{Agent: a.Name, Kept: len(provider.KeptEntries(a.ListsFor())) == len(hidden)}
	}
	return nil
}

func (a *Agent) connect() (Connection, error) {
	forget(a.ID + disconnectedKey)
	// what it is on now, for Disconnect to put back what it can't
	// otherwise (Goose's own model)
	now := a.Values()
	b, _ := json.Marshal(now)
	stash(map[string]string{a.ID + ".connect.was": string(b)})
	// switched off and on again: the models it was on, as they were
	if ok, err := a.reconnect(now); ok || err != nil {
		return Connection{How: "again"}, err
	}
	// the model it is on stays, where the agent can have magpie's models
	// beside it (the owner: Codex keeps its own last pick)
	if a.Join != nil {
		if ok, err := a.Join(); ok || err != nil {
			return Connection{How: "joined"}, err
		}
	}
	// the models the Remote magpie's same agent is on (remote_picks.go);
	// not for files made for another computer (gen.go)
	if !isGenKey(a.ID) {
		if c, ok, err := a.connectRemote(); ok || err != nil {
			return c, err
		}
	}
	// the field magpie is picked in: the one listing magpie's models (for
	// Gemini CLI its model, its first field being how it signs in), else one
	// whose value is magpie itself
	vals := a.Values()
	f, opts := a.pickField(vals, func(o Option) bool { return o.Ref != "" })
	if f == nil {
		f, opts = a.pickField(vals, func(o Option) bool { return o.Value == magpieID })
	}
	if f == nil {
		if err := a.noModelLeft(); err != nil {
			return Connection{}, err
		}
		return Connection{}, fmt.Errorf("%s can't be connected to magpie", a.Name)
	}
	cur := connectWas(vals[f.Key], opts)
	if cur == "" && f.Key != a.Fields[0].Key {
		cur = connectWas(a.Values()[a.Fields[0].Key], nil)
	}
	onDefault := cur == ""
	if cur == "" {
		// on its default: the first of its own models
		for _, o := range opts {
			if o.Ref == "" && o.Group == a.Name && o.Value != magpieID {
				cur = connectWas(o.Value, opts)
				break
			}
		}
	}
	// the model it is on now, through magpie (or of its family, for an
	// alias): on the account it is signed in to (its vendor's) first, then
	// on a subscription, before a key's; else its own vendor's; else a
	// subscription's; else the first
	var same, alike string
	sameRank, alikeRank := -1, -1
	for _, o := range opts {
		if o.Value == magpieID {
			if err := a.Apply(f.Key, magpieID); err != nil {
				return Connection{}, err
			}
			// an app whose picker gets magpie's models as listed for it
			// (WorkBuddy, ZCode): with none listed, setting magpie wrote
			// none, and the agent reads as not connected right after a
			// connect that said it was (Lumens on Discord). One connected
			// by its address alone (Cursor Private Inference) is connected
			// all the same.
			if !a.Wired() {
				if err := a.noModelLeft(); err != nil {
					return Connection{}, err
				}
			}
			return Connection{How: "magpie", Field: f.Key, Value: magpieID}, nil
		}
		if o.Ref == "" || o.Group == RoutingGroups {
			continue
		}
		rank := 0
		if o.own || o.Group == a.Name {
			rank = 2
		} else if o.sub {
			rank = 1
		}
		id := o.Ref[strings.LastIndex(o.Ref, "/")+1:]
		if cur != "" && (id == cur || strings.TrimSuffix(id, "[1m]") == cur) && rank > sameRank {
			same, sameRank = o.Value, rank
		}
		// an alias (opus) no label read: the model of that family
		if cur != "" && !strings.Contains(cur, "-") && strings.Contains(id+"-", "-"+cur+"-") && rank > alikeRank {
			alike, alikeRank = o.Value, rank
		}
	}
	// the model it is on, of its own, as magpie serves it on a sign-in of
	// the user's, which its field lists as its own (Codex's on a ChatGPT
	// account it can't join, #940)
	if same == "" && alike == "" && cur != "" && a.OwnVia != nil {
		same = a.OwnVia(cur)
	}
	how, pick := "first", ""
	switch {
	case same != "":
		pick, how = same, "same"
		if onDefault {
			how = "default"
		}
	case alike != "":
		pick, how = alike, "alike"
	default:
		pick = a.firstOf(opts).Value
	}
	if pick == "" {
		return Connection{}, fmt.Errorf("magpie has no models %s can use: add a subscription or a provider first", a.Name)
	}
	return Connection{How: how, Field: f.Key, Value: pick}, a.Apply(f.Key, pick)
}

// pickField is the first of the agent's fields with an option that is
// one of magpie's (is), and its options: where Connect picks magpie's model
// (Gemini CLI's model, its first field being how it signs in), else magpie
// itself. nil when no field has one.
func (a *Agent) pickField(vals map[string]string, is func(Option) bool) (*Field, []Option) {
	for i := range a.Fields {
		if a.Fields[i].Options == nil {
			continue
		}
		list := a.Fields[i].Options(vals)
		if slices.ContainsFunc(list, is) {
			return &a.Fields[i], list
		}
	}
	return nil, nil
}

// firstOf is the model of opts an agent is put on when magpie has none of
// the one it is on (Connect's "first"): the first of its own vendor's (the
// account it is signed in to), else a subscription's, else the first; with
// only routing groups shown it (its models hidden, or its own account's
// alone beside them), the first group (#939). None when opts has none
// of magpie's models.
func (a *Agent) firstOf(opts []Option) Option {
	var first, own, sub, group Option
	for _, o := range opts {
		if o.Ref != "" && o.Group == RoutingGroups && group.Value == "" {
			group = o
		}
		if o.Ref == "" || o.Group == RoutingGroups {
			continue
		}
		if first.Value == "" {
			first = o
		}
		if own.Value == "" && (o.own || o.Group == a.Name) {
			own = o
		}
		if sub.Value == "" && o.sub {
			sub = o
		}
	}
	for _, o := range []Option{own, sub, first} {
		if o.Value != "" {
			return o
		}
	}
	return group
}

// connectWas is the model an agent is on before it is connected, as a
// model id: its own option's alias read through the label that names the
// model ("opus · claude-opus-5-5"), a provider's prefix taken off.
func connectWas(v string, opts []Option) string {
	for _, o := range opts {
		if o.Value == v && o.Ref == "" {
			if _, id, ok := strings.Cut(o.Label, " · "); ok {
				v = strings.TrimSpace(id)
			}
			break
		}
	}
	if i := strings.LastIndex(v, "/"); i >= 0 {
		v = v[i+1:]
	}
	return strings.TrimSpace(v)
}

// takeOff takes magpie out of the agent's config, the part of Disconnect
// that writes it: Unwire, the fields magpie set back to their defaults,
// what those left empty to what it was before Connect, and Restore. rec is
// what magpie remembers setting. It answers what the fields were on.
func (a *Agent) takeOff(rec applied) (map[string]string, error) {
	before := a.Values()
	if a.Unwire != nil {
		if err := a.Unwire(); err != nil {
			return before, err
		}
	}
	was := a.wasOn()
	back := map[string]bool{} // put back below, in one write (Field.Back)
	for _, f := range a.Fields {
		vals := a.Values()
		v := vals[f.Key]
		if f.owns(v) {
			continue
		}
		// set by magpie: as it set it, or its group by the model's name
		set := v != "" && (rec.Fields[f.Key] == v || sameGroup(rec.Fields[f.Key], v)) && before[f.Key] == v
		if v == "" || !set && v != magpieID && !magpieValue(a, f, v, vals) {
			continue
		}
		if f.Back != nil && was[f.Key] != "" {
			back[f.Key] = true
			continue
		}
		if err := f.Set(""); err != nil {
			return before, fmt.Errorf("%s: %w", f.Label, err)
		}
	}
	// a field its own Set left empty goes back to what it was on before
	// Connect (Goose's own provider and model)
	after := a.Values()
	for _, f := range a.Fields {
		// the user's own setting is as they left it, not as it was at connect
		if f.Own {
			continue
		}
		put := f.Set
		if back[f.Key] {
			put = f.Back
		} else if after[f.Key] != "" {
			continue
		}
		if w := was[f.Key]; w != "" && w != magpieID && !magpieValue(a, f, w, was) {
			if err := put(w); err != nil {
				return before, fmt.Errorf("%s: %w", f.Label, err)
			}
		}
	}
	if a.Restore != nil {
		if err := a.Restore(); err != nil {
			return before, err
		}
	}
	return before, nil
}

// wasOn is what each field was on before Connect, for Disconnect to put
// back; nil when that isn't known. Connected while on a provider named
// magpie it had by hand, what it was on then is magpie's route, its thinking
// level read off it too (dsh's), not the agent's own to put back.
func (a *Agent) wasOn() (was map[string]string) {
	json.Unmarshal([]byte(unstashPeek(a.ID+".connect.was")), &was)
	for _, f := range a.Fields {
		if w := was[f.Key]; w == magpieID || magpieValue(a, f, w, was) {
			return nil
		}
	}
	return was
}

// Disconnect takes magpie out of the agent's config and puts back what the
// user had, the Agents page's "Disconnect from magpie" (Fate on Discord:
// picking the agent's default did it, but nothing said so). Unwire first,
// for an agent whose default would leave it as installed; then each field
// still on magpie goes to its default, as picking it does, and so does
// each one magpie set that reads as magpie set it (an effort). What magpie
// remembered setting is forgotten.
func (a *Agent) Disconnect() (err error) {
	defer func() { a.rewired(err) }()
	if a.Native != nil {
		plan, err := a.Native.Disconnect()
		if err != nil {
			return err
		}
		return a.Native.Execute(plan)
	}
	if !a.Wired() {
		// nothing of magpie's in its config, but what magpie remembers
		// setting would still show it changed outside magpie, among those
		// connected: that goes, as at the end of a Disconnect (Alex on
		// Discord: Disconnect said done and Nowledge Mem stayed there).
		// So does what it was on at Connect, which alone still read as
		// magpie having set it up (setUp): a provider the user then
		// named magpie in its config was taken for magpie's route and
		// written over (chen on Discord). One magpie had set up is the
		// user's switch-off, kept as a Disconnect keeps it.
		if a.setUp() {
			stash(map[string]string{a.ID + disconnectedKey: "1"})
		}
		unstash(a.ID + ".connect.was")
		a.forgetSetUp()
		return nil
	}
	// on magpie through agents it runs that the user connected
	// themselves: theirs to disconnect, said before anything is written
	if err := follows(a); err != nil {
		return err
	}
	// the user's say, kept till they connect it again: nothing magpie does
	// by itself (a start's Sync, Codex's account failover) puts magpie back
	// in, this Disconnect's own writes included (paynezhuang on Discord)
	said := a.Disconnected()
	stash(map[string]string{a.ID + disconnectedKey: "1"})
	// the user's own say over a harness Kiro Crew's connect put on
	kiroCrewUserLeft(a.ID)
	// and over one Orca runs on
	orcaUserLeft(a.ID)
	rec := appliedOf(a.ID)
	var before map[string]string // what it is on through magpie
	off := func(a *Agent) (err error) {
		before, err = a.takeOff(rec)
		return err
	}
	if a.whole != nil {
		err = a.whole(off)
	} else {
		err = off(a)
	}
	if err != nil {
		// not done, and one made whole left the agent on magpie as it was:
		// it is still connected, for the user to try again. Pi's row said
		// it wasn't, and its next Disconnect took nothing out (setUp). A
		// config that can't be read either doesn't say it is off, and one
		// with a file left as an app wrote it meanwhile has the rest of
		// magpie still in it.
		if a.whole != nil && !said {
			a.offSeen = true
			on := a.Wired()
			a.offSeen = false
			var left *edit.LeftError
			if on || errors.As(err, &left) || unreadable(a.Name, a.Path) != "" {
				a.forgetDisconnected()
			}
		}
		return err
	}
	forget(a.ID + ".connect.was")
	// what it was on through magpie, for switching it on again
	left := reconnection{Magpie: map[string]string{}, Left: a.Values()}
	for _, f := range a.Fields {
		if v := before[f.Key]; v != left.Left[f.Key] {
			left.Magpie[f.Key] = v
			if v == magpieID || magpieValue(a, f, v, before) {
				left.Routed = append(left.Routed, f.Key)
			}
		}
	}
	b, _ := json.Marshal(left)
	stash(map[string]string{a.ID + ".reconnect": string(b)})
	a.forgetSetUp()
	// the file it rewrote and the model it left, for whoever traces a
	// config that changed under them (#8392)
	if len(a.Fields) > 0 {
		f := a.Fields[0]
		log.Printf("%s: disconnected from magpie, %s written: %s %s, was %s", a.Name, a.Path, f.Label, orDefault(left.Left[f.Key]), orDefault(before[f.Key]))
	}
	return nil
}

// Leave is the user's own Disconnect: the Agents page's, the CLI's and
// magpie's uninstall. After Disconnect, what magpie made for the agent
// outside its config goes too (Left), as it no longer runs on magpie
// (Armitage on Discord: Claude Magpie stayed in Spotlight). A pause or a
// quit calls Disconnect alone, as it connects the agent again after.
func (a *Agent) Leave() error {
	if err := a.Disconnect(); err != nil {
		return err
	}
	if a.Left != nil {
		return a.Left()
	}
	return nil
}

// DisconnectOffline restores a native agent's saved files only after an
// explicit offline choice. Legacy callers of Disconnect keep live semantics.
func (a *Agent) DisconnectOffline() error {
	if a.Native == nil || a.Native.ExecuteOffline == nil {
		return fmt.Errorf("%s does not support offline disconnect", a.Name)
	}
	plan, err := a.Native.Disconnect()
	if err != nil {
		return err
	}
	return a.Native.ExecuteOffline(plan)
}

// reconnection is what Disconnect took an agent off: the values of its
// fields it changed (Routed: those that were magpie's) and what it left
// every field at.
type reconnection struct {
	Magpie map[string]string `json:"magpie"`
	Routed []string          `json:"routed,omitempty"`
	Left   map[string]string `json:"left"`
}

// reconnect puts back the models an agent was on when it was disconnected
// (the owner: an agent remembers its last pick), if nothing has changed
// it since and magpie still routes them; false when it doesn't apply.
func (a *Agent) reconnect(now map[string]string) (bool, error) {
	var rec reconnection
	if json.Unmarshal([]byte(unstash(a.ID+".reconnect")), &rec) != nil || len(rec.Routed) == 0 {
		return false, nil
	}
	for k, v := range rec.Left {
		if now[k] != v {
			return false, nil
		}
	}
	for _, k := range rec.Routed {
		f := a.Field(k)
		if f == nil || rec.Magpie[k] != magpieID && !magpieValue(a, *f, rec.Magpie[k], rec.Magpie) {
			return false, nil
		}
		// a main model the gateway has refused since (turned off, or left
		// unticked in its provider's list) would connect the agent to
		// nothing: it is connected as at first. So is one on a model whose
		// provider is away for the moment, while magpie has another for it;
		// with none it is put back as it was, to answer when the provider is
		// there again
		if k == a.Fields[0].Key {
			ref := a.refIn(rec.Magpie[k])
			if isMagpie(ref) && (refused(a.ListsFor(), ref) || !served(ref) && a.noModelLeft() == nil) {
				return false, nil
			}
		}
	}
	// joined first, where the agent can be (Codex signed in with ChatGPT),
	// as the switch connects it the first time: its own models stay
	// through magpie beside the one put back. Put back on a routing group
	// alone, Codex was beside its sign-in and not joined, so picking one
	// of its own on the Agents page took it off magpie, every OpenAI model
	// then said direct, and after a group again they said via magpie
	// though a pick still went straight to OpenAI (NancyTom18 on X). One
	// that can't join now (a provider of the user's own, magpie API) is
	// connected as at first unless its model was one of magpie's, which
	// routes it: its subagents' or memories' model put back alone read as
	// connected while its own model stayed off magpie (#3868)
	if a.Join != nil {
		ok, err := a.Join()
		if err != nil {
			return true, err
		}
		if !ok && !slices.Contains(rec.Routed, a.Fields[0].Key) {
			return false, nil
		}
	}
	// the models on magpie first, as Connect sets them (setting Gemini
	// CLI's model signs it in through magpie, which its sign-in field
	// can't), then the rest that aren't so by then
	var keys []string
	for _, k := range rec.Routed {
		if rec.Magpie[k] != magpieID {
			keys = append(keys, k)
		}
	}
	for _, f := range a.Fields {
		if _, ok := rec.Magpie[f.Key]; ok && !slices.Contains(keys, f.Key) {
			keys = append(keys, f.Key)
		}
	}
	for _, k := range keys {
		v := rec.Magpie[k]
		if v != a.Values()[k] {
			if err := a.Apply(k, v); err != nil {
				return true, err
			}
		} else {
			// set along with the model (Codex's effort): magpie's as before,
			// for Disconnect to take out again
			record(a.ID, k, v)
		}
	}
	return a.Wired(), nil
}

// lastJSONLTime reads the newest Unix timestamp (seconds or milliseconds)
// under key in the last lines of a prompt log, passing over the lines whose
// text (under textKey) is a slash command: those an agent answers itself,
// and those skip, when given, says magpie's own. Zero if there is none.
func lastJSONLTime(path, key, textKey string, skip func(map[string]json.RawMessage) bool) time.Time {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}
	}
	defer f.Close()
	const tail = 64 << 10
	if st, err := f.Stat(); err == nil && st.Size() > tail {
		f.Seek(st.Size()-tail, 0)
	}
	var last int64
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		var m map[string]json.RawMessage
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		var text string
		if json.Unmarshal(m[textKey], &text) == nil && strings.HasPrefix(strings.TrimSpace(text), "/") {
			continue
		}
		if skip != nil && skip(m) {
			continue
		}
		n, err := strconv.ParseInt(string(m[key]), 10, 64)
		if err != nil {
			continue
		}
		if n > 1e12 {
			n /= 1000
		}
		last = max(last, n)
	}
	if last == 0 {
		return time.Time{}
	}
	return time.Unix(last, 0)
}

// sameHost: two URLs name the same server, whatever their scheme (Codex
// asks magpie's http gateway over ws) or path.
func sameHost(a, b string) bool { return hostOf(a) == hostOf(b) }

// wiringOff checks what magpie wrote into an agent's config to reach the
// gateway — pairs of key and value, read with get — and says which no longer
// holds, "" when all do. A URL is quoted; a key's value never is. A URL
// that reaches magpie another way (reachesMagpie: a reverse proxy, #1985)
// holds. So does a key of the gateway's own the user put in place of
// magpie's (keyHolds), and another spelling of the agent's own name in the
// keyless token (keyLetIn).
func wiringOff(name, file string, get func(string) (string, bool), kvs ...string) string {
	for i := 0; i+1 < len(kvs); i += 2 {
		k, want := kvs[i], kvs[i+1]
		v, _ := get(k)
		if keyHolds(v, want) || keyField(k) && keyLetIn(v, want) || v != "" && reachesMagpie(v, want) {
			continue
		}
		return whatsOff(name, file, k, v, want)
	}
	return ""
}

// whatsOff is what wiringOff says of k in an agent's config, v where
// magpie wrote want.
func whatsOff(name, file, k, v, want string) string {
	switch {
	case v == "":
		if why := unreadable(name, file); why != "" {
			return why
		}
		return keyGone(name, file, k)
	case strings.Contains(strings.ToLower(k), "url"):
		return noticeElsewhere.say("agent", name, "key", k, "file", filepath.Base(file),
			"value", gateway.HideLocalKey(v), "want", gateway.HideLocalKey(want))
	default:
		return noticeKeyChanged.say("agent", name, "key", k, "file", filepath.Base(file))
	}
}

// keyGone is what an agent's Check says of k, a key or a table of its
// config magpie wrote, that isn't there any more.
func keyGone(name, file, k string) string {
	return noticeKeyGone.say("agent", name, "key", k, "file", filepath.Base(file))
}

// entryGone is keyGone for a list, k, that magpie's entry is out of.
func entryGone(name, file, k string) string {
	return noticeEntryGone.say("agent", name, "key", k, "file", filepath.Base(file))
}

// pastMagpie is what an agent's Check says, in n's words, of a setting of
// its own, k, that reads v and so sends it past magpie; one not set is said
// as gone. more are the slots n has past those.
func pastMagpie(n notice, name, file, k, v string, more ...string) string {
	if v == "" {
		return whatsOff(name, file, k, v, "")
	}
	return n.say(append([]string{"agent", name, "key", k, "file", filepath.Base(file), "value", v}, more...)...)
}

// what Check says, for any agent. The page shows a Check's text by its
// template as it does a notice's (#2867), so every sentence of one is a
// template: TestChecksAreTemplates.
var (
	noticeKeyGone       = newNotice("{agent}'s {key} ({file}) is gone, so it no longer reaches magpie.")
	noticeEntryGone     = newNotice("{agent}'s entry for magpie in {key} ({file}) is gone, so it no longer reaches magpie.")
	noticeElsewhere     = newNotice("{agent}'s {key} ({file}) is {value}, not magpie's gateway at {want}.")
	noticeKeyChanged    = newNotice("{agent}'s {key} ({file}) was changed, so magpie's gateway won't take its requests.")
	noticeNotAsked      = newNotice("{agent}'s {key} ({file}) is {value}, so it no longer asks magpie.")
	noticeAsksGoogle    = newNotice("{agent}'s {key} ({file}) is {value}, not {want}, so it asks Google directly.")
	noticeModelUnused   = newNotice("{agent}'s {key} ({file}) is {value}, which doesn't use its model, so it no longer asks magpie.")
	noticeProviderLost  = newNotice("magpie's provider is gone from {agent}'s {file} — connect it again.")
	noticeProviderOff   = newNotice("magpie's provider is turned off in {agent}, so it no longer reaches magpie.")
	noticeMalformed     = newNotice("{agent}'s {file} is unreadable or malformed.")
	noticeFunctionStale = newNotice("{agent}'s function {name} in {file} names magpie at an address it no longer has.")
)

// what Check says of a config file that can't be read, which says nothing
// about what is in it (unread)
var (
	noticeUnread  = newNotice("magpie can't read {agent}'s {file}: {error}")
	noticeBadJSON = newNotice("magpie can't read {agent}'s {file}: line {line} isn't valid JSON.")
	noticeComma   = newNotice("{agent} can't read {file}: there is a comma too many on line {line}.")
	noticeBadTOML = newNotice("{agent}'s {file} isn't TOML magpie can read; it was left as it is: {error}")
)

// unread is what an agent's Check says of its config file that can't be
// read, for err: the line of one that isn't JSON (edit.JSONFault), else
// what the system said, without the file's whole path.
func unread(name, file string, err error) string {
	base := filepath.Base(file)
	var bad *edit.BadJSON
	if errors.As(err, &bad) {
		n := noticeBadJSON
		if bad.Comma {
			n = noticeComma
		}
		return n.say("agent", name, "file", base, "line", strconv.Itoa(bad.Line))
	}
	why := err.Error()
	var at *fs.PathError
	if errors.As(err, &at) {
		why = at.Err.Error()
	}
	return noticeUnread.say("agent", name, "file", base, "error", why)
}

// unreadable is unread for the config file at path when it can't be read
// now, "" when it can, isn't there, or isn't a config magpie reads whole.
func unreadable(name, path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	json := false
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json", ".jsonc":
		json = true
	case ".toml", ".yaml", ".yml", ".conf", ".ini", ".env":
	default:
		return ""
	}
	// read itself first: what was read of it before may still answer
	_, err := edit.Read(path)
	if err == nil && json {
		err = edit.JSONFault(path, false)
	}
	if err == nil {
		return ""
	}
	return unread(name, path, err)
}

// what Check says while the config names a model of magpie's and has no
// entry for it (modelGone)
var (
	noticeModelGone = newNotice("{agent}'s model {model} ({file}) is gone, so it no longer reaches magpie.")
	noticeUnserved  = newNotice("magpie can't serve {model} any more. Pick another model for {agent}.")
)

// modelGone is what an agent's Check says while its config (file) is on
// magpie's model ref, written there as v, and has no entry for it. Setting
// it again writes the entry back, unless the gateway wouldn't take the
// model (refused): then only another model helps, and it says that.
func modelGone(id, name, v, file, ref string) string {
	if why := unreadable(name, file); why != "" {
		return why
	}
	if refused(id, ref) {
		return noticeUnserved.say("model", ref, "agent", name)
	}
	return noticeModelGone.say("agent", name, "model", v, "file", filepath.Base(file))
}

// unserved is the error of an agent asked to go on magpie's model ref,
// one the gateway wouldn't take: written, it would leave the agent with a
// model that nothing answers for.
func unserved(name, ref string) error {
	return errors.New(noticeUnserved.say("model", ref, "agent", name))
}

// ownServes is provider.OwnServes; a test sets its own.
var ownServes = provider.OwnServes

// SetToGroup reports whether magpie set one of the agent's fields to the
// routing group gid ("group/<id>"), by its id or its model's name (#750),
// at an effort or not: the user picked that group for the agent. The
// gateway then keeps a bare name the agent asks for by on the group,
// rather than on the agent's own subscription. For gateway.SetToGroup.
//
// A bare id the agent's own subscription serves is that subscription's
// model, not the group of the same name: magpie records Codex's own
// gpt-6.3-astra so when a takeover ends or the sign-in goes back to
// ChatGPT, and a found group picked for the agent is recorded by its ref
// (auto/<model>, group/<id>). Read as the group, every bare request of
// Codex's went past its ChatGPT account to the group's other providers
// (#10147, JJasonSun).
func SetToGroup(agent, gid string) bool {
	if agent == "" || gid == "" {
		return false
	}
	gid = provider.CanonicalRef(gid)
	for _, v := range appliedOf(agent).Fields {
		if ownServes(agent, v) {
			continue
		}
		if g := groupNamed(v); g != "" && provider.CanonicalRef(g) == gid {
			return true
		}
		if i := strings.LastIndex(v, ":"); i > 0 && slices.Contains(provider.MemberEfforts, strings.ToLower(v[i+1:])) {
			if g := groupNamed(v[:i]); g != "" && provider.CanonicalRef(g) == gid {
				return true
			}
		}
	}
	return false
}
