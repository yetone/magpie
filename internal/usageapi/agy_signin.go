package usageapi

import (
	"log"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
)

// A call agy or the Antigravity app made on its own (with "Only switch
// agy's sign-in" on, none goes through magpie) is read from its session
// files, which name no account, so the row said only "Local session"
// (Q_in_Atl on X). magpie's own record of the switches it made of agy's
// sign-in (provider.AgySwitches) says which account agy was on when:
// a call on that sign-in is named by it here, when the row is shown, so
// a switch noted later names the calls it covers with no cache read
// again. A call the record doesn't cover, or one made on another sign-in
// (sessions.OnAgyOwnSignIn), stays unnamed; so does every call when the
// record can't be read.

// agyCLI is the provider of agy's own sign-in.
const agyCLI = "agy-cli"

// agySignIns is the record as one page of rows reads it, with each
// conversation's look at its folder kept for the page.
type agySignIns struct {
	switches []provider.AgySwitch
	own      map[string]bool
}

func readAgySignIns() agySignIns {
	s, err := provider.AgySwitches()
	if err != nil {
		log.Printf("usage: magpie's record of agy's switches: %v", err)
		return agySignIns{}
	}
	return agySignIns{switches: s, own: map[string]bool{}}
}

// agySignedIn names lr by the account agy's own sign-in held when it was
// made, when the record says.
func (n namer) agySignedIn(lr *Row) {
	r := lr.Row
	if len(n.agy.switches) == 0 || r.Source != "log" || r.Computer != "" || r.SessionAccount != "" ||
		(r.Agent != "agy" && r.Agent != "antigravity") {
		return
	}
	who := provider.AgySignedInAt(n.agy.switches, r.Time)
	if who == "" || !n.agy.onOwn(r.Agent, r.Session) {
		return
	}
	face := n.which(agyCLI)
	lr.SessionAccount, lr.SignedIn = who, &Named{ID: face.ID, Name: face.Name, Icon: face.Icon}
}

func (a agySignIns) onOwn(agent, session string) bool {
	k := agent + "\x00" + session
	on, ok := a.own[k]
	if !ok {
		on = sessions.OnAgyOwnSignIn(agent, session)
		a.own[k] = on
	}
	return on
}
