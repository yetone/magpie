package sessions

// A Claude Code session is carried on between plain claude, on the user's
// own account, and claude-magpie (`magpie claude run`: the same Claude
// Code given magpie's --settings), both ways (baranwang on X). Both keep
// their sessions in the same ~/.claude/projects folder and resume them
// by id, so nothing is converted: the other one's `--resume <id>` picks
// the same file up.
//
// A conversation made through magpie may hold thinking another model
// wrote, unsigned or signed by another vendor. Claude Code itself takes
// that out on resume: it strips signed thinking an assistant message of
// another model made, and when Anthropic still refuses a thinking block's
// signature it strips every thinking block and retries the request once
// (2.1.312 and 2.1.316 both: tengu_thinking_signature_strip_retry). The
// other way, magpie's gateway drops thinking a Claude upstream didn't sign
// (withoutForeignThinking). The tool call ids magpie hands Claude Code are
// Anthropic's alphabet (safeCallID).
//
// Which side a session is on: its calls went through magpie's gateway
// (the usage log's Via) up to its last turn. Plain claude sends nothing
// through the gateway unless it is wired to magpie itself, and then both
// go through magpie and neither is offered.

import (
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/update"
)

// ClaudeMagpie is the launcher magpie writes for Claude Code on its
// gateway (update.Launchers), and the agent id of a carry to it.
const ClaudeMagpie = "claude-magpie"

// claudeMagpieThere says a session of plain claude's can be carried on in
// claude-magpie: magpie wrote its launcher beside the magpie command a
// terminal runs, and plain claude doesn't go through magpie already. A
// var so tests can say, and no in a test that doesn't (the launcher is
// looked for in the shells' PATHs); looked at again after thereFor.
var claudeMagpieThere = func() bool {
	if testing.Testing() {
		return false
	}
	home, _ := os.UserHomeDir()
	where := thereWhere{home: home, path: os.Getenv("PATH")}
	claudeThere.Lock()
	defer claudeThere.Unlock()
	if t := claudeThere.t; t.where == where && !t.at.IsZero() && time.Since(t.at) < thereFor {
		return t.ok
	}
	ok := update.Launcher(ClaudeMagpie) != "" && !provider.ClaudeThroughMagpie()
	claudeThere.t = there{ok, time.Now(), where}
	return ok
}

var claudeThere struct {
	sync.Mutex
	t there
}

// claudeCarry is the carry of a Claude Code session to claude-magpie, at
// first: ClaudeSide turns it to plain claude's for one on magpie.
func claudeCarry(s Session) []Carry {
	if s.Agent != "claude" || !claudeMagpieThere() {
		return nil
	}
	if run := resumeCommand("", ClaudeMagpie, s.ID, s.Cwd, s.Path); run != "" {
		return []Carry{{Agent: ClaudeMagpie, Command: run}}
	}
	return nil
}

// claudeSideSlack is how long a session's last turn may follow the last
// call the gateway sent of it and still be that call's: the transcript's
// last line is written as the reply ends, and a tool's result or the
// agent's own closing lines after it.
const claudeSideSlack = 5 * time.Minute

// ClaudeSide puts a Claude Code session whose last turn went through
// magpie's gateway, its last call there at gateway, on claude-magpie's
// side: Resume is claude-magpie's line, and the carry is plain claude's.
// A session last run in plain claude, or none of whose calls the gateway
// sent, is left as listed: Resume plain claude's, the carry
// claude-magpie's. s's Carry is never written in place: a listing's rows
// share it.
func ClaudeSide(s *Session, gateway time.Time) {
	if s.Agent != "claude" || s.Resume == "" || gateway.IsZero() || gateway.Before(s.Last.Add(-claudeSideSlack)) {
		return
	}
	i := slices.IndexFunc(s.Carry, func(c Carry) bool { return c.Agent == ClaudeMagpie && !c.Convert })
	if i < 0 {
		return
	}
	carry := slices.Clone(s.Carry)
	carry[i] = Carry{Agent: "claude", Command: s.Resume}
	s.Resume, s.Carry = s.Carry[i].Command, carry
}
