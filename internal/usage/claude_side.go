package usage

import (
	"cmp"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// OfSession is what the gateway sent a listed session's calls to, under
// the first of the keys it goes by (sessions.GatewayKeys) that has any.
func (x ViaIndex) OfSession(s sessions.Session) []Via {
	for _, k := range sessions.GatewayKeys(s) {
		if v := x.Of(k); v != nil {
			return v
		}
	}
	return nil
}

// LastVia is when the last call of vs was sent, zero for none.
func LastVia(vs []Via) time.Time {
	var last time.Time
	for _, v := range vs {
		if v.Last.After(last) {
			last = v.Last
		}
	}
	return last
}

// ClaudeSides puts each Claude Code session of list whose last turn went
// through magpie's gateway on claude-magpie's side (sessions.ClaudeSide),
// for a list read without the gateway's Via: the TUI's, and a session the
// Sessions page opens in the terminal.
func ClaudeSides(list []sessions.Session) {
	var since time.Time
	for _, s := range list {
		start := cmp.Or(s.Start, s.Last)
		if claudeCarried(s) && !start.IsZero() && (since.IsZero() || start.Before(since)) {
			since = start
		}
	}
	if since.IsZero() {
		return
	}
	x := Vias(since.Add(-time.Minute))
	for i := range list {
		if claudeCarried(list[i]) {
			sessions.ClaudeSide(&list[i], LastVia(x.OfSession(list[i])))
		}
	}
}

// claudeCarried says s is a Claude Code session claude-magpie can carry
// on, the one kind ClaudeSide turns.
func claudeCarried(s sessions.Session) bool {
	if s.Agent != "claude" {
		return false
	}
	for _, c := range s.Carry {
		if c.Agent == sessions.ClaudeMagpie {
			return true
		}
	}
	return false
}
