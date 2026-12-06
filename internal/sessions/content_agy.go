package sessions

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// contentAgents are the agents whose session files say what was said in
// each of their calls, where ContentOf finds it: Claude Code's, Claude
// Desktop's, Qoder's and Qoder CN's lines (Claude Code's shape, ccCallAgent),
// Codex's rollouts, and Antigravity CLI's (agy's) transcripts, one step a
// call (wodtroz on X: Usage → Requests said magpie read the files of Claude
// Code, Claude Desktop and Codex only, where the Sessions page read agy's
// whole conversations). Other agents' files are read whole on the Sessions
// page (HasTranscript), but not yet told apart by the call.
var contentAgents = []string{"claude", "claude-desktop", "codex", "qoder", "qoder-cn", "agy"}

// ContentAgents are the agents ContentOf reads what was said in a call of,
// in the order they are named.
func ContentAgents() []string { return slices.Clone(contentAgents) }

// HasContent says whether ContentOf may read what was said in a call of
// agent: Cindy's are its Codex rollouts' and agy transcripts' too
// (contentFormat), which CallHasContent tells apart from its Pi's.
func HasContent(agent string) bool { return slices.Contains(contentAgents, agent) || agent == "cindy" }

// CallHasContent says whether ContentOf reads what was said in c.
func CallHasContent(c Call) bool { return slices.Contains(contentAgents, contentFormat(c)) }

// AgyStepLongest is how long after an agy step began its gateway call may
// have ended, as usage's matcher pairs them (agyStepLongest there): a
// transcript's created_at is when the step began, to the second.
const AgyStepLongest = 30 * time.Minute

// agyContent is what was said in an agy call, a model's step of its
// conversation's transcript: what came after the step of the call before
// it (the user's words, the tools' results), and the step's own thinking,
// words and tool calls. A step agy wrote again is read as it was written
// last, as the Sessions page reads it (agyTranscript).
func agyContent(c Call, add func(input bool, p Part) bool) error {
	step, err := strconv.Atoi(strings.TrimPrefix(c.Msg, "agy:"+c.Session+":"))
	if err != nil || c.Session == "" || !strings.HasPrefix(c.Msg, "agy:"+c.Session+":") {
		return errNoPlace
	}
	path := c.File
	if path == "" || agyRowOnly(path) {
		if path = agyTranscriptOf(c.Session); path == "" {
			return errNoPlace
		}
	}
	order, steps, err := agyStepsIn(path, nil)
	if err != nil {
		return err
	}
	at := slices.Index(order, step)
	if at < 0 {
		return errNoPlace
	}
	from := at
	for from > 0 && !agyCallStep(steps[order[from-1]]) {
		from--
	}
	for _, i := range order[from:at] {
		for _, p := range agyParts(steps[i]) {
			if !add(true, p) {
				return nil
			}
		}
	}
	for _, p := range agyParts(steps[step]) {
		if p.Role == "assistant" {
			p.Model = c.Model
		}
		if !add(false, p) {
			return nil
		}
	}
	return nil
}

// agyCallStep says a transcript's step is a call, as readAgyCalls reads
// one (agyCall): a model's, with its counts.
func agyCallStep(l agyLine) bool {
	if l.Source != "MODEL" || l.Input == nil || l.Output == nil {
		return false
	}
	return *l.Input != 0 || *l.Output != 0 || l.CacheRead != nil && *l.CacheRead != 0
}

// agyTranscriptOf is the transcript of agy's conversation id, in any
// folder agy keeps them in (agyCallFiles) or in a WSL distro's; "" when
// there is none.
func agyTranscriptOf(id string) string {
	for _, f := range allowed(distinctOf(agyCallFiles(), wslCallFiles("agy"))) {
		if f.key == "agy:"+id && !agyRowOnly(f.path) {
			return f.path
		}
	}
	return ""
}

// FindAgyStep is the agy call a gateway request that ended at end, with
// tokens, was, when its transcripts have one and only one: agy sends no
// session header, so its gateway records name no conversation, and usage's
// matcher pairs them with a step by the same counts and times
// (agyStepLongest). Its input counts the prompt less the cache read and the
// cache write, as the gateway's do; one that counts the read in its input is
// matched with that taken out (usage's localMatchTokens).
func FindAgyStep(end time.Time, tokens Tokens) (Call, bool) {
	if tokens.Input+tokens.Output+tokens.CacheRead+tokens.CacheWrite == 0 {
		return Call{}, false
	}
	var found Call
	n := 0
	for _, c := range callsFor(end.Add(-AgyStepLongest-time.Minute), "", "agy") {
		if c.Agent != "agy" || end.Before(c.Time.Add(-2*time.Second)) || end.After(c.Time.Add(AgyStepLongest)) || !agyTokensMatch(c.Tokens, tokens) {
			continue
		}
		if found, n = c, n+1; n > 1 {
			return Call{}, false
		}
	}
	return found, n == 1
}

// agyTokensMatch says a step's counts are a gateway record's, as usage's
// matchTokens and localMatchTokens pair them.
func agyTokensMatch(local, gateway Tokens) bool {
	if local.Output != gateway.Output || local.CacheRead != gateway.CacheRead {
		return false
	}
	in, want := local.Input+local.CacheWrite, gateway.Input+gateway.CacheWrite
	return in == want || local.CacheRead > 0 && local.Input >= local.CacheRead && in-local.CacheRead == want
}
