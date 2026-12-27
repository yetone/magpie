package usage

import (
	"slices"
	"strings"
	"sync"
	"time"
)

// GatewayLast is one gateway session and when it was last used, for a
// caller that only has to find the sessions.
type GatewayLast struct {
	Agent, ID string
	Last      time.Time
}

// gatewayLasts keeps the sessions of the log's full blocks, which never
// change: a new call is counted on from them, as from gatewayPrefix.
var gatewayLasts struct {
	sync.Mutex
	n       int
	last    *rowChunk // blocks[n-1], which proves blocks[:n] the same
	clients string    // clientAgentsKey they were counted under
	built   []GatewayLast
}

// lastsCounted counts the blocks read for GatewayLasts, for the tests.
var lastsCounted func(blocks int)

// GatewayLasts is GatewaySessions(time.Time{}, nil) for a caller that reads
// no more than which sessions there are and when each was last used, in the
// same order. A search and a delete list every session for that, and went
// through the projection: every session's days, models and costs, ~90 MB
// over 17k sessions, built for a list of names and then kept.
func GatewayLasts() []GatewayLast {
	snapshot := readLogSnapshot()
	clients := clientAgentsKey()
	gatewayCache.Lock()
	e := gatewayCache.entry
	gatewayCache.Unlock()
	if e != nil && e.version == snapshot.version && e.clients == clients { // built for a page: it has them
		out := make([]GatewayLast, len(e.sessions))
		for i, s := range e.sessions {
			out[i] = GatewayLast{s.Agent, s.ID, s.Last}
		}
		return out
	}
	blocks := snapshot.blocks
	cut := max(len(blocks)-1, 0)
	gatewayLasts.Lock()
	defer gatewayLasts.Unlock()
	k := &gatewayLasts
	n, base := k.n, k.built
	if k.clients != clients || n > cut || n > 0 && blocks[n-1] != k.last {
		n, base = 0, nil
	}
	if n < cut {
		base = lastsOn(base, blocks[n:cut])
		// a failed or partial read is read again, not kept as the log's
		if snapshot.complete() {
			k.n, k.last, k.clients, k.built = cut, blocks[cut-1], clients, base
		}
	}
	out := lastsOn(base, blocks[cut:])
	slices.SortFunc(out, func(a, b GatewayLast) int {
		if c := b.Last.Compare(a.Last); c != 0 {
			return c
		}
		return strings.Compare(a.Agent+"|"+a.ID, b.Agent+"|"+b.ID)
	})
	return out
}

// lastsOn is a copy of base counted on over blocks, in no order.
func lastsOn(base []GatewayLast, blocks []*rowChunk) []GatewayLast {
	if lastsCounted != nil {
		lastsCounted(len(blocks))
	}
	out := slices.Clone(base)
	at := make(map[gatewayKey]int, len(out))
	for i, s := range out {
		at[gatewayKey{s.Agent, s.ID}] = i
	}
	keep := keptStrings{}
	// a chunk's own, by its strings' ids: a session's calls come in runs,
	// and its name is looked up once for each chunk it is in
	type ids struct{ agent, session uint32 }
	ends := map[ids]time.Time{}
	rows := chunkRows{lent: true}
	defer rows.release()
	for _, packed := range blocks {
		c := rows.of(packed)
		clear(ends)
		for i := range c.Rows {
			p := &c.Rows[i]
			k := ids{c.text(p, 0), c.text(p, rowSession)}
			// the rows countGateway leaves out: refused, reported by an
			// agent's own hook, of no session, or handed on with nothing used
			if k.session == 0 || !c.servedCall(p) ||
				p.Flags&rowHandedOn != 0 && int64(p.Tokens[0])+int64(p.Tokens[1])+int64(p.Tokens[2])+int64(p.Tokens[3]) == 0 {
				continue
			}
			end := p.Time().Add(time.Duration(max(0, p.Millis)) * time.Millisecond)
			if had, ok := ends[k]; !ok || end.After(had) {
				ends[k] = end
			}
		}
		for k, end := range ends {
			agent, id := ReportedAs(c.Strings[k.agent]), c.Strings[k.session]
			i, ok := at[gatewayKey{agent, id}]
			if !ok {
				// the chunk's strings are lent: the next is read over them
				s := GatewayLast{Agent: keep.of(agent), ID: strings.Clone(id)}
				i = len(out)
				at[gatewayKey{s.Agent, s.ID}] = i
				out = append(out, s)
			}
			if end.After(out[i].Last) {
				out[i].Last = end
			}
		}
	}
	return out
}
