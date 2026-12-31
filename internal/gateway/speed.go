package gateway

import (
	"math"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/routes"
	"github.com/yetone/magpie/internal/usage"
)

// Speed lately, for Speed first (routes.Fastest): of each account or key
// and model (restID), a decayed average of its streamed answers' time to
// first token, of how fast they wrote, and of how fast the requests went
// up where one told (upPace). Kept in memory, a few numbers
// each, written once as an answer ends (noteSpeed) and read with a map
// lookup per candidate as a pool routed by speed is weighed: the usage
// history is never read for it. speeds.json carries them over a restart
// (stateFile), for Dynamic most of all: it weighs a speed long after
// Speed first has it measured again (speedGuess).

// speedHalfLife: a sample counts half after this, against those since.
// speedStale: this long after its last answer a seat counts as not
// measured lately, and Fastest gives it a turn now and then to be
// measured again, so one that was slow once isn't kept last for good.
const (
	speedHalfLife = 20 * time.Minute
	speedStale    = time.Hour
)

// uploadLeast: a request's longer upload counts, and is told, from this many
// ms on. A few bytes more than usual are no larger request.
const uploadLeast = 100

// speedMost bounds the records: past it, those measured longest ago go.
const speedMost = 4096

// speedKeep: a record not added to for this long is let go. It says next
// to nothing by then (speedFades).
const speedKeep = 7 * 24 * time.Hour

type speedRec struct {
	TTFT  float64   `json:"ttft"` // the average ms to the first token, and its samples' weight
	TTFTW float64   `json:"ttftW"`
	TPS   float64   `json:"tps,omitempty"` // the average output tokens a second, and its samples' weight
	TPSW  float64   `json:"tpsW,omitempty"`
	At    time.Time `json:"at"` // the last sample of each
	TPSAt time.Time `json:"tpsAt,omitzero"`
	// Size is the average bytes of the requests TTFT is of, by the same
	// weight: their upload is in it. Up is how many bytes of a request, as
	// the agent sent it, went up in a second.
	Size float64   `json:"size,omitempty"`
	Up   float64   `json:"up,omitempty"`
	UpW  float64   `json:"upW,omitempty"`
	UpAt time.Time `json:"upAt,omitzero"`
}

// speeds is candidate restID → its speed lately.
var speeds = &stateFile[speedRec]{
	name: "speeds.json",
	most: speedMost,
	age:  speedKeep,
	at:   func(r speedRec) time.Time { return r.At },
	lazy: true,
}

func decayed(w float64, since time.Duration) float64 {
	if since <= 0 {
		return w
	}
	return w * math.Exp2(-since.Seconds()/speedHalfLife.Seconds())
}

// fold is avg of weight w, decayed by since, with x added at weight 1.
func fold(avg, w float64, since time.Duration, x float64) (float64, float64) {
	w = decayed(w, since)
	return (avg*w + x) / (w + 1), w + 1
}

// noteSpeed records an answer of c's: ttft ms from its try's start to its
// first content, and, when its pace was told, tokens written in w ms
// after it (usage.DecodeOf). A reply that wasn't streamed has no ttft and
// tells nothing.
func noteSpeed(c *candidate, ttft int64, tokens int, w int64, now time.Time) {
	if ttft <= 0 {
		return
	}
	id := c.restID()
	speeds.edit(func(recs map[string]speedRec) bool {
		r := recs[id]
		if c.size > 0 {
			r.Size, _ = fold(r.Size, r.TTFTW, now.Sub(r.At), float64(c.size))
		}
		r.TTFT, r.TTFTW = fold(r.TTFT, r.TTFTW, now.Sub(r.At), float64(ttft))
		r.At = now
		if tokens > 0 && w > 0 {
			r.TPS, r.TPSW = fold(r.TPS, r.TPSW, now.Sub(r.TPSAt), float64(tokens)*1000/float64(w))
			r.TPSAt = now
		}
		recs[id] = r
		return true
	})
}

// noteTrySpeed is noteSpeed of a try that answered, its pace as
// usage.DecodeOf counts it for the Requests and Usage pages.
func noteTrySpeed(c *candidate, t Try, out, reasoning int, now time.Time) {
	tokens, w := 0, int64(0)
	if !t.ReasoningHidden || t.FirstText > 0 || t.FirstReasoning > 0 {
		tokens, w = usage.DecodeOf(out, reasoning, t.Millis, t.TTFT, t.FirstText, t.Flow, t.FirstReasoning)
	}
	noteSpeed(c, t.TTFT, tokens, w, now)
	noteUpload(c, t, now)
}

// noteUpload records how fast the request of a try of c's that noteSpeed
// has went up, when its body told (TryNet.Up). One the connection's
// buffers took whole didn't, but it was up before the first token came:
// where that alone is faster than the record, the way up is no longer as
// slow as it was, and it counts. One that magpie didn't send itself
// (Try.SentBy: a plugin, a CLI) has no Net and tells nothing, ever.
func noteUpload(c *candidate, t Try, now time.Time) {
	if c.size <= 0 || t.TTFT <= 0 || t.Net == nil {
		return
	}
	id := c.restID()
	speeds.edit(func(recs map[string]speedRec) bool {
		r, ok := recs[id]
		if !ok {
			return false
		}
		var up float64
		if t.Net.Up > 0 {
			// by the agent's bytes, which the next request is weighed by: what
			// goes up of them is less, translated or compressed (Codex's zstd)
			up = float64(c.size) / (float64(t.Net.body) / t.Net.Up)
		} else if up = float64(c.size) * 1000 / float64(t.TTFT); r.Up == 0 || up <= r.Up {
			return false
		}
		r.Up, r.UpW = fold(r.Up, r.UpW, now.Sub(r.UpAt), up)
		r.UpAt = now
		recs[id] = r
		return true
	})
}

// uploadOf is how many ms longer c's request takes to go up than those its
// time to the first token is of, which has theirs in it, and the bytes a
// second it is counted at: none for a request no bigger, or so little that
// it takes under uploadLeast, and where the pace wasn't measured lately.
func uploadOf(c *candidate, now time.Time) (ms, up float64) {
	r, _ := speeds.get(c.restID())
	more := float64(c.size) - r.Size
	if more <= 0 || r.Up <= 0 || now.Sub(r.UpAt) > speedStale || now.Sub(r.At) > speedStale {
		return 0, 0
	}
	if ms = more / r.Up * 1000; ms < uploadLeast {
		return 0, 0
	}
	return ms, r.Up
}

// speedOf is c's speed lately: its average ms to the first token and
// tokens a second, 0 for what wasn't measured lately.
func speedOf(c *candidate, now time.Time) (ttft, tps float64) {
	r, ok := speeds.get(c.restID())
	if !ok {
		return 0, 0
	}
	if now.Sub(r.At) > speedStale {
		return 0, 0
	}
	if !r.TPSAt.IsZero() && now.Sub(r.TPSAt) <= speedStale {
		tps = r.TPS
	}
	return r.TTFT, tps
}

// forgetSpeeds drops every speed: a test starts anew.
func forgetSpeeds() {
	speeds.forget()
	forgetDynamicProbes()
}

// speedProbe is a pool routed Speed first that counted a request toward
// its next probe (routes.Probing), whether its order was the probe's, and
// whether the candidate carrying it is the one the probe put first (a
// group in the group put first: each of its keys or accounts).
type speedProbe struct {
	pool   string
	probed bool
	lead   bool
}

// probeLead says whether c is one a Speed first probe put first, to be
// measured: affinity gives it the conversation at a new turn whatever
// another cached (affine's "probe"), and the turn after goes where
// routing puts first ("measured").
func probeLead(c *candidate) bool {
	return slices.ContainsFunc(c.probes, func(pr speedProbe) bool { return pr.lead })
}

// probedOrder says whether cs's order was a Speed first probe's.
func probedOrder(cs []candidate) bool {
	return len(cs) > 0 && slices.ContainsFunc(cs[0].probes, func(pr speedProbe) bool { return pr.probed })
}

// speedKept takes back, of each pool routed Speed first that counted the
// request, what it counted toward its next probe, when affinity keeps the
// conversation where it was within a turn, or for the session (Stays:
// Session or Strict, the user's own): a turn given to such a request goes
// to the next one counted. A new turn kept for its cache is counted, and
// a probe given one moves it (affine's "probe"): taken back, one agent
// session, every request after its first kept for its cache or its turn,
// never had another member tried at all (lileo on Discord, twice).
func speedKept(cs []candidate) {
	seen := map[string]bool{}
	for _, c := range cs {
		for _, pr := range c.probes {
			if !seen[pr.pool] {
				seen[pr.pool] = true
				routes.ProbeKept(pr.pool, pr.probed)
			}
		}
	}
}
