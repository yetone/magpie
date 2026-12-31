package gateway

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// refusedConvs remembers who turned a conversation away with a refusal
// about its content (a safety filter, a policy refusal: hw.refused), so
// the conversation's later requests don't go back to it (FremontDango on
// Discord: a group's member refused a conversation, the next turn went
// to it again and was refused again, and a rule couldn't tell the
// conversation had been refused). The words that were refused stay in
// the conversation, so the member most likely refuses every later turn
// of it too. Kept by the conversation (refusedKeyOf) for refusedKeep.
var refusedConvs = struct {
	sync.Mutex
	m map[string]convRefusals
}{m: map[string]convRefusals{}}

// refusedKeep is how long a refusal is remembered: a conversation picked
// up the next day may have moved on from what was refused.
const refusedKeep = 6 * time.Hour

type convRefusals struct {
	at time.Time
	by []refusedBy
}

// refusedBy is one member that refused: its provider and model, and
// whether it was Anthropic's safeguards (AUP) refusal, which every Claude
// channel gives the same (#10216): then every Anthropic candidate is
// passed over, as the request that was refused passed them over.
//
// fellBack is no refusal the client saw: Anthropic's safeguards stopped
// the model and Claude Code answered on its own fallback model. It counts
// for a group's rule on a conversation refused earlier and passes nobody
// over: without such a rule the conversation stays where it was (#9705).
type refusedBy struct {
	provider, model string
	anthropic       bool
	google          bool // what Google refused is in the request (googleInputRefused)
	fellBack        bool
}

// refusedKeyOf is the conversation a refusal is kept for: the agent's
// session, or the conversation's opening, as affinity tells
// conversations apart, and a subagent's apart from its agent's.
func refusedKeyOf(in http.Header, body []byte) string {
	return stickKeyOf("refused", in, affinityID(in, body))
}

// noteConvRefused remembers that c refused the conversation key is, note
// being the refusal's (policyRefusal).
func noteConvRefused(key string, c *candidate, note string) {
	keepRefusal(key, refusedBy{provider: c.p.ID, model: c.model, anthropic: safeguardsAUPRefusal(note), google: googleInputRefused(note)})
}

// noteConvFellBack remembers that Claude Code answered the conversation
// key is on its fallback model, as Anthropic's safeguards stopped c's.
func noteConvFellBack(key string, c *candidate) {
	keepRefusal(key, refusedBy{provider: c.p.ID, model: c.model, fellBack: true})
}

func keepRefusal(key string, by refusedBy) {
	if key == "" {
		return
	}
	now := time.Now()
	refusedConvs.Lock()
	defer refusedConvs.Unlock()
	if len(refusedConvs.m) > 4096 {
		for k, v := range refusedConvs.m {
			if now.Sub(v.at) > refusedKeep {
				delete(refusedConvs.m, k)
			}
		}
		if len(refusedConvs.m) > 4096 {
			clear(refusedConvs.m)
		}
	}
	was := refusedConvs.m[key]
	if now.Sub(was.at) > refusedKeep {
		was.by = nil
	}
	if !slices.Contains(was.by, by) {
		was.by = append(slices.Clip(was.by), by)
	}
	was.at = now
	refusedConvs.m[key] = was
}

// anyRefused reports whether any conversation has a refusal kept, for a
// request to skip hashing its conversation when none has.
func anyRefused() bool {
	refusedConvs.Lock()
	defer refusedConvs.Unlock()
	return len(refusedConvs.m) > 0
}

// refusedIn is who refused the conversation key is, within refusedKeep.
func refusedIn(key string) []refusedBy {
	refusedConvs.Lock()
	defer refusedConvs.Unlock()
	was, ok := refusedConvs.m[key]
	if !ok || time.Since(was.at) > refusedKeep {
		return nil
	}
	return was.by
}

// refusedOne reports whether c is one of those that refused, or, after
// a safeguards refusal, an Anthropic candidate, or, after Google refused
// what the conversation holds, one asking a Gemini model.
func refusedOne(c *candidate, by []refusedBy, wires map[string]string) bool {
	for _, b := range by {
		if b.fellBack {
			continue
		}
		if c.p.ID == b.provider && c.model == b.model {
			return true
		}
		if b.anthropic && isAnthropicCandidate(c, &candidate{p: provider.Provider{ID: b.provider}, model: b.model}, wires) {
			return true
		}
		if b.google && isGeminiCandidate(c, wires) {
			return true
		}
	}
	return false
}

// passRefused puts after the others the candidates that refused this
// conversation before: they are asked only once every other has failed,
// as one that refuses may still be the only one left to answer. pl's
// order moves with them, each marked Refused for the Routing page.
// moved reports whether the first changed.
func passRefused(cs []candidate, pl planned, by []refusedBy, wires map[string]string) (_ []candidate, _ planned, moved bool) {
	if len(by) == 0 || len(cs) < 2 {
		return cs, pl, false
	}
	parallel := len(pl.order) == len(cs)
	var keep, back []candidate
	var keepW, backW []Weighed
	for i, c := range cs {
		if refusedOne(&c, by, wires) {
			back = append(back, c)
			if parallel {
				w := pl.order[i]
				w.Refused = true
				backW = append(backW, w)
			}
			continue
		}
		keep = append(keep, c)
		if parallel {
			keepW = append(keepW, pl.order[i])
		}
	}
	if len(back) == 0 || len(keep) == 0 {
		// none refused, or every one did: the order stays
		return cs, pl, false
	}
	moved = refusedOne(&cs[0], by, wires)
	out := append(keep, back...)
	if parallel {
		pl.order = append(keepW, backW...)
	}
	return out, pl, moved
}

// fellBackKey carries a request's try what is done once Claude Code's
// fallback model goes on with its reply.
type fellBackKey struct{}

func withFellBack(ctx context.Context, note func()) context.Context {
	return context.WithValue(ctx, fellBackKey{}, note)
}

// noteFellBack is called as the reply is read, before the client hears its
// end and sends the conversation's next request.
func noteFellBack(ctx context.Context) {
	if note, ok := ctx.Value(fellBackKey{}).(func()); ok {
		note()
	}
}
