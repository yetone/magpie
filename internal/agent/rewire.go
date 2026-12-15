package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/browserext"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

// The gateway's port is set in Settings (Magic_zero on Discord): every
// agent magpie connected has the gateway's URL written into its config, so
// moving the gateway moves them too. Before the port changes, OnGateway
// notes which agents reach the gateway where it is; once it has moved,
// Rewire sets each of them again, which writes the URL it has now.

// OnGateway are the agents connected to magpie whose configs reach the
// gateway at its address now: none of their wiring is off.
func OnGateway() []*Agent {
	var out []*Agent
	for _, a := range All() {
		if len(a.Fields) == 0 || !a.Wired() {
			continue
		}
		if d := a.Drift(); d != nil && d.Kind == "unwired" {
			continue // taken off magpie before: the user's to set again
		}
		out = append(out, a)
	}
	return out
}

// Rewire puts the gateway's address now into the configs of agents, taken
// by OnGateway before it moved: each one whose wiring is off now is set
// again, an agent joined to magpie beside its own models (Codex signed in
// with ChatGPT) joined again. It says the names of those it moved, and
// what one it couldn't move failed with. Cursor Private Inference's
// variables and dsh's routes, which magpie keeps on its own, follow too;
// Claude Science's daemon, started for the old address, is drift
// (scienceCheck) and is started again with the rest.
func Rewire(as []*Agent) (moved []string, err error) {
	var off []*Agent
	for _, a := range as {
		if d := a.Drift(); d != nil && d.Kind == "unwired" {
			off = append(off, a)
		}
	}
	moved, errs := setAgain(off)
	KeepCursorLocalEnv(context.Background())
	if trouble := dshWiredOnce(); trouble != "" {
		errs = append(errs, fmt.Errorf("%s", trouble))
	}
	return moved, joinErrs(errs)
}

// Rekey sets again those of as, taken by OnGateway before LAN sharing was
// turned on or off or its key made anew, that reach the gateway from beyond
// loopback (an agent in a WSL distro under NAT): the key they send there is
// the sharing key while sharing is on (keyAt), so it changed with it. One
// connected while nothing was shared kept gateway.Token, which the gateway
// turns away from beyond loopback, after sharing was turned on for it.
func Rekey(as []*Agent) (moved []string, err error) {
	var away []*Agent
	for _, a := range as {
		if a.Gateway != nil && (onAnotherMachine(a.Gateway()) || a.ID == "claude-desktop" && settings.Shared().DesktopGateway != "") {
			away = append(away, a)
		}
	}
	moved, errs := setAgain(away)
	return moved, joinErrs(errs)
}

// SetKeyHere asks a key of this computer's own callers too, or no longer
// does (settings.LocalKey, Settings → Network and sharing → Advanced;
// mrchi110108 on X), and sets again every agent magpie connected
// (RekeyHere), so each sends the key it is asked now, and the extension's
// folder (Magpie Browser) with it. The local key is made before the
// setting is turned on, so the gateway never asks a key no agent could
// be given. err is the setting's; rekeyed what setting an agent again
// failed with, after the setting was saved.
func SetKeyHere(on bool) (rekeyed, err error) {
	as := OnGateway()
	if on && gateway.LocalKey() == "" {
		return nil, errors.New("magpie couldn't make the key for this computer's apps in its folder")
	}
	if err := settings.SetLocalKey(on); err != nil {
		return nil, err
	}
	_, rekeyed = RekeyHere(as)
	browserext.Refresh(gateway.URL(), gateway.ExtensionKeyHere())
	return rekeyed, nil
}

// RekeyHere sets again every one of as, taken by OnGateway before a key
// was asked of this computer's callers too, or no longer was
// (settings.LocalKey, mrchi110108 on X): one on this computer sends the
// local key while one is asked, the gateway's token while not (keyAt), so
// each agent magpie connected has the key it sends written anew, and keeps
// working. One beyond loopback is set again too, as Rekey sets it; its key
// didn't change, and setting it again writes the same.
func RekeyHere(as []*Agent) (moved []string, err error) {
	moved, errs := setAgain(as)
	KeepCursorLocalEnv(context.Background())
	if trouble := dshWiredOnce(); trouble != "" {
		errs = append(errs, fmt.Errorf("%s", trouble))
	}
	return moved, joinErrs(errs)
}

// setAgain sets each agent's wiring again, keeping what it had before
// magpie, and says the names of those it set and what one failed with.
func setAgain(as []*Agent) (moved []string, errs []error) {
	for _, a := range as {
		// set again on the old URL, an agent reads as not routed through
		// magpie yet, and its set notes the old URL, magpie's token and
		// model as what it had before magpie: what it really had is kept,
		// for switching it off to put back
		was := stashLoad()
		e := reset(a)
		// the address magpie wrote follows it (wiredAt), and the key it
		// sealed where it can't be read back (sealedKey)
		for k, v := range stashLoad() {
			if strings.HasSuffix(k, wiredAt) || strings.HasSuffix(k, sealedKey) {
				was[k] = v
			}
		}
		stashPut(was)
		if e != nil {
			errs = append(errs, fmt.Errorf("%s: %w", a.Name, e))
			continue
		}
		if a.Sync != nil {
			_ = a.Sync()
		}
		moved = append(moved, a.Name)
	}
	return moved, errs
}

// joinErrs is errs as one error, "; " between them; nil for none.
func joinErrs(errs []error) (err error) {
	if len(errs) > 0 {
		err = errs[0]
		for _, e := range errs[1:] {
			err = fmt.Errorf("%w; %w", err, e)
		}
	}
	return err
}

// reset sets an agent's wiring again: one joined beside its own models
// joined again, any other's fields set again.
func reset(a *Agent) error {
	if a.Native != nil {
		return a.Native.Connect()
	}
	if a.Join != nil && a.Joined != nil && a.Joined() {
		ok, err := a.Join()
		if err != nil || ok {
			return err
		}
	}
	return a.Reapply()
}

// wiredAt ends a stash key holding the gateway address magpie last wrote
// into an agent's config, which a move of the gateway updates.
const wiredAt = ".wired_at"

// stashPut writes the stash as m has it.
func stashPut(m map[string]string) {
	stashMu.Lock()
	defer stashMu.Unlock()
	stashWrite(m)
}
