package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// ---- Google Code Assist (provider side) --------------------------------------
//
// Gemini CLI and Antigravity sign in with Google and talk to Code Assist
// (cloudcode-pa.googleapis.com), which takes a Gemini request wrapped in an
// envelope — {model, project, request} — and streams replies wrapped the
// same way, {response}. The gateway builds {model, request}; the account
// adds the project and the ids its app sends when it signs the request.

// skipSignature stands in for a thought signature on a function call the
// model didn't make here: Google checks the ones Gemini 3 hands out, and
// this one tells it not to.
const skipSignature = "skip_thought_signature_validator"

var unsafeToolID = lazyre.New(`[^a-zA-Z0-9_-]`)

// antigravityBaseOf is the model an id of Antigravity's own is one level
// of; a var so tests can stand in for it.
var antigravityBaseOf = provider.AntigravityBase

// accountAgent is the agent behind p's account, and "" where p is one of the
// user's own and has none: the question a rule keyed by the account has to be
// able to answer for, and one a provider's id cannot answer — a relay added
// under a built-in's id is that relay and not that account.
func accountAgent(p provider.Provider) string {
	if p.Account == nil {
		return ""
	}
	return p.Account.Agent
}

// antigravityTurnsAway: a system prompt Antigravity answers with a 429
// "Resource has been exhausted (e.g. check quota)" whatever the quota left:
// one that carries a line of agTurnedAway anywhere in the system
// instruction, in any case, is turned away on every model (#666), and since
// 11-14 Codex's GPT-5 line in a user's turn too. magpie rewords those lines
// before they go (antigravityCloak, antigravityCloakMessages); this still tells the refusal for what it is
// when the user has the prompt sent as written, or Google turns away a copy
// someone broke up with invisible characters, so no one chases a quota that
// isn't spent.
func antigravityTurnsAway(system string) bool {
	for _, re := range agTurnedAwayRes() {
		if re.MatchString(system) {
			return true
		}
	}
	return false
}

// agTurnedAway are the lines, lower-cased, that Antigravity turns a system
// instruction away for, each tried on a real account:
//   - Claude Code's billing line and the Claude Agent SDK's identity line
//     (Claude Desktop's chats) (#666);
//   - the identity lines of Codex's own prompts for its GPT-5 models
//     (gpt-5.6-sol's "You are Codex, an agent based on GPT-5. You and the
//     user share one workspace…"). Codex sends its model's prompt as the
//     conversation's first developer message, and a thread begun on a GPT
//     model keeps it when it is switched to another (/model, resume -m) or
//     forked as an agent's thread, so such a thread on an Antigravity model
//     never got an answer (Jodiezzzzzz on X, 10-27). The prompt magpie
//     handed other models until 11-01 ("You are Codex, based on GPT-5."),
//     "an AI agent based on GPT-5" and GPT-6's prompt go through. Codex's
//     prompt for a model it doesn't know, which other models carry since
//     ("You are a coding agent running in the Codex CLI"), has not been
//     tried on a real account;
//   - Hermes Agent's earlier default persona (its SOUL.md until Hermes
//     replaced it: "You are Hermes Agent, an intelligent AI assistant
//     created by Nous Research. …"), which a SOUL.md the user edited keeps
//     (zgoodz on X, 10-27). Since 11-14 it is turned away with "built by"
//     too, and as "You're Hermes Agent, …" with "created by", 3 of 3 each;
//   - since the evening of 11-14 (Lmohn39 and ZhouYimingsjtu on X), 3 of 3
//     or 5 of 5 each on a real account, on gemini-3-flash and
//     claude-sonnet-4-6 alike: "You are Hermes Agent" (today's persona,
//     "You are Hermes Agent, built by Nous Research.", and the earlier
//     one), "You are OpenCode" (each of OpenCode 2.0.25's prompts), "You
//     are a coding agent running in the Codex CLI" (Codex 0.165's prompt for
//     a model it has none of its own for) and "a coding assistant running
//     inside pi" (pi 1.5.0's default prompt). Codex's prompt for GPT-6,
//     Claude Code's, Gemini CLI's, Qwen Code's, Cline's, Kilo's, goose's,
//     Amp's, Droid's, Kimi CLI's, Aider's and Cursor's went through as
//     written.
//
// Each goes reworded with the same meaning (agSaidAs). Until 11-14 they
// went broken up by zero-width spaces, which Google let through; since then
// its check reads past invisible characters: two U+200B in each word, one
// after every character, or U+2060 instead, every line here was turned away
// 5 of 5 on a real account, and Claude Desktop's Code tab, which sends the
// billing line and whose subagents send the Agent SDK's line, got nothing
// but the refusal (hc295971796 on X, 11-14). Each rewording went through 5
// of 5. A mention of the Claude Agent SDK elsewhere ("running within the
// Claude Agent SDK") goes through as written, and is sent so.
var agTurnedAway = []string{
	agBillingLine,
	"built on anthropic's claude agent sdk",
	"you are codex, an agent based on gpt-5",
	"you are codex, a coding agent based on gpt-5",
	"an intelligent ai assistant created by nous research",
	agRFCLine,
	"you are hermes agent",
	"you are opencode",
	"you are a coding agent running in the codex cli",
	"a coding assistant running inside pi",
}

// agRFCLine is the line oh-my-pi (omp) starts its system prompt with, and
// its advisor's and live mode's (omp 18.20.0), which Antigravity turns away
// as it does the others (eric_li8983 on X, 11-14).
const agRFCLine = "rfc 2119 keywords: must, required, should, recommended, may, optional."

// agSaidAs is how each line of agTurnedAway goes, in the same order, given
// the line as it was matched with its invisible characters taken out and
// its white space as it was:
//   - Claude Code's billing line not at all, to the end of its line: it is
//     Anthropic's, and no Antigravity model reads anything in it;
//   - the Agent SDK's "built on Anthropic's Claude Agent SDK" as "built on
//     the Claude Agent SDK by Anthropic";
//   - Codex's "based on GPT-5" as "built on GPT-5";
//   - Hermes' "created by Nous Research" as "built by Nous Research", as
//     Hermes' current persona says it;
//   - omp's "keywords" as "key words", RFC 2119's own term (10 of 10 on
//     11-14, eric_li8983 on X, while a broken-up copy was turned away 1 to
//     3 times in 10);
//   - "You are Hermes Agent", "You are OpenCode" and Codex CLI's line as
//     "You're …" (5 of 5 each; Hermes' earlier persona with "built by" as
//     well, 5 of 5);
//   - pi's "running inside pi" as "running within pi" (5 of 5 on both
//     models).
var agSaidAs = []func(string) string{
	func(string) string { return "" },
	func(m string) string { return agSDKSaidAs.ReplaceAllString(m, "${1}the${2}${3} by Anthropic") },
	func(m string) string { return agBasedOn.ReplaceAllString(m, "built${1}on") },
	func(m string) string { return agBasedOn.ReplaceAllString(m, "built${1}on") },
	func(m string) string { return agCreatedBy.ReplaceAllString(m, "built${1}by") },
	func(m string) string { return agRFCSaidAs.ReplaceAllString(m, "$1 $2") },
	agYoure,
	agYoure,
	agYoure,
	func(m string) string { return agInside.ReplaceAllString(m, "within") },
}

// agYoure is m, which starts "You are", starting "You're" instead.
func agYoure(m string) string { return agYouAre.ReplaceAllString(m, "${1}'re") }

// each white space as agSpace has it, which Go's \s is not
var (
	agSDKSaidAs = lazyre.New(`(?i)^(built` + agSpace + `on` + agSpace + `)anthropic's(` + agSpace + `)(claude` + agSpace + `agent` + agSpace + `sdk)$`)
	agBasedOn   = lazyre.New(`(?i)based(` + agSpace + `)on`)
	agCreatedBy = lazyre.New(`(?i)created(` + agSpace + `)by`)
	agRFCSaidAs = lazyre.New(`(?i)(key)(words)`)
	agYouAre    = lazyre.New(`(?i)^(you)` + agSpace + `are`)
	agInside    = lazyre.New(`(?i)inside`)
)

// agSpace is a run of white space as Google's check reads it: on a real
// account on 11-14 omp's line was turned away just as well wrapped after
// any comma, with CRLF, a tab, two spaces or a no-break space between two
// of its words, so only a match that allows these finds every copy. Go's
// \s is ASCII only; this is JavaScript's \s, which the antigravity plugin
// matches with.
const agSpace = `[\s\v\p{Zs}\x{2028}\x{2029}\x{feff}]+`

// agInvisible are the characters Google's check reads past since 11-14:
// a line broken up by them is turned away as the line itself.
const agInvisible = `[\x{00ad}\x{180e}\x{200b}-\x{200f}\x{2060}-\x{2064}\x{feff}]`

var agInvisibleRe = lazyre.New(agInvisible)

// agLineRe matches line in any case, with any run of white space between
// its words and any invisible characters inside them, so a copy someone
// broke up (an older magpie, the antigravity-cloak middleware before 0.1.7)
// is found as the line. Claude Code's billing line is matched to the end of
// its line, since it goes whole.
func agLineRe(line string) *lazyre.RE {
	words := strings.Split(line, " ")
	for i, w := range words {
		var cs []string
		for _, c := range w {
			cs = append(cs, regexp.QuoteMeta(string(c)))
		}
		words[i] = strings.Join(cs, agInvisible+"*")
	}
	src := "(?i)" + strings.Join(words, agInvisible+"*"+agSpace+agInvisible+"*")
	if line == agBillingLine {
		src += `[^\n]*\n?`
	}
	return lazyre.New(src)
}

// agBillingLine is Claude Code's billing line, as agTurnedAway has it.
const agBillingLine = "x-anthropic-billing-header:"

// agTurnedAwayRes are agTurnedAway's lines as agLineRe matches them, in
// the same order, made on the first Antigravity request: every magpie
// process (each MCP server, each status line) built their ~80 KB of
// patterns at start.
var agTurnedAwayRes = sync.OnceValue(func() []*lazyre.RE {
	res := make([]*lazyre.RE, len(agTurnedAway))
	for i, line := range agTurnedAway {
		res[i] = agLineRe(line)
	}
	return res
})

// agSays says whether system carries line, one of agTurnedAway's.
func agSays(system, line string) bool {
	return agSaysRe(line).MatchString(system)
}

// agSaysRe is line's agTurnedAwayRes; line is one of agTurnedAway's.
func agSaysRe(line string) *lazyre.RE {
	return agTurnedAwayRes()[slices.Index(agTurnedAway, line)]
}

// antigravityTurnsCodexAway says whether system carries Codex's GPT-5
// identity line that Antigravity turns away.
func antigravityTurnsCodexAway(system string) bool {
	return agSays(system, "you are codex, an agent based on gpt-5") ||
		agSays(system, "you are codex, a coding agent based on gpt-5")
}

// antigravityTurnsHermesAway says whether system carries Hermes Agent's
// persona, today's or the earlier one, that Antigravity turns away.
func antigravityTurnsHermesAway(system string) bool {
	return agSays(system, "you are hermes agent") || agSays(system, "an intelligent ai assistant created by nous research")
}

// antigravityTurnsRFCAway says whether system carries omp's RFC 2119 line.
func antigravityTurnsRFCAway(system string) bool {
	return agSays(system, agRFCLine)
}

// agReworded are paragraphs Antigravity takes but answers badly, each with
// a rewording that says the same. DeepSeek Harness's desktop app puts the
// first in every system prompt: with it word for word, gemini-4-argon
// answered most requests in about 3s at about 300 tok/s with no thinking,
// and ended after one shallow step. With only it removed, or reworded, a
// recorded DSH request was answered normally 20 of 20 times
// (magpie-community/plugins#1028, whose antigravity plugin does the same).
var agReworded = [][2]string{{
	`Tokens prefixed with @ are paths the user explicitly referenced. Relative paths resolve from the workspace root; absolute paths identify files or directories on the host. A trailing slash marks a directory: list it when its contents matter. Anything else is a file: use the read tool when its contents are needed, and do not claim to have inspected it before reading. @"..." quotes a path containing spaces.`,
	`When the user writes @ followed by a path, they are pointing at that file or folder. Relative paths start at the workspace root; absolute paths are host paths. A path ending in a slash is a folder, so list it if its contents matter; otherwise it is a file, so open it with the read tool before relying on it. Paths with spaces appear as @"...".`,
}}

// antigravityReword is system with each paragraph of agReworded in it, word
// for word, said as its rewording, and everything else as written.
func antigravityReword(system string) string {
	for _, w := range agReworded {
		system = strings.ReplaceAll(system, w[0], w[1])
	}
	return system
}

// antigravityCloak is system with each line of agTurnedAway in it said as
// agSaidAs says, wherever and in whatever case it is, broken up by
// invisible characters or not, and every other word as the agent wrote it:
// what an Antigravity account's system instruction is sent as, unless the
// user has it sent as written (Provider.PromptAsWritten).
func antigravityCloak(system string) string {
	if !antigravityTurnsAway(system) {
		return system
	}
	return agCloakLines(system, nil)
}

// agUserTurnedAway are the lines of agTurnedAway Antigravity also turns
// away in a user's turn: since 11-14 Codex's GPT-5 lines there got a bare
// 429 "Resource has been exhausted" 3 of 3 on a real account, where a
// pasted AGENTS.md or a developer message told after a reply
// (<system-reminder>) puts them, and went through reworded. The others went
// through as written there, 3 of 3 each, and so did all of them in the
// model's turns and in tool results.
var agUserTurnedAway = func() []bool {
	only := make([]bool, len(agTurnedAway))
	for i, line := range agTurnedAway {
		only[i] = strings.HasPrefix(line, "you are codex, ")
	}
	return only
}()

// agCloakLines is antigravityCloak over the lines of agTurnedAway only says
// to reword, or over all of them when only is nil.
func agCloakLines(system string, only []bool) string {
	type match struct {
		from, to int
		as       func(string) string
	}
	var at []match
	for i, re := range agTurnedAwayRes() {
		if only != nil && !only[i] {
			continue
		}
		for _, m := range re.Regexp().FindAllStringIndex(system, -1) {
			at = append(at, match{m[0], m[1], agSaidAs[i]})
		}
	}
	slices.SortFunc(at, func(a, b match) int { return a.from - b.from })
	var b strings.Builder
	b.Grow(len(system))
	prev := 0
	for _, m := range at {
		if m.from < prev {
			continue
		}
		b.WriteString(system[prev:m.from])
		b.WriteString(m.as(agInvisibleRe.Regexp().ReplaceAllString(system[m.from:m.to], "")))
		prev = m.to
	}
	b.WriteString(system[prev:])
	return b.String()
}

// antigravityCloakMessages is msgs with each line of agUserTurnedAway in
// the text of a user's turn said as agSaidAs says, and whether any was. The
// model's own turns, tool results and every other line are left as they
// are, and msgs itself is never changed.
func antigravityCloakMessages(msgs []Message) ([]Message, bool) {
	var out []Message
	for i, m := range msgs {
		if m.Role == "assistant" {
			continue
		}
		var parts []Part
		for j, pt := range m.Parts {
			if pt.Kind != Text {
				continue
			}
			t := agCloakLines(pt.Text, agUserTurnedAway)
			if t == pt.Text {
				continue
			}
			if parts == nil {
				parts = slices.Clone(m.Parts)
			}
			parts[j].Text = t
		}
		if parts == nil {
			continue
		}
		if out == nil {
			out = slices.Clone(msgs)
		}
		out[i].Parts = parts
	}
	return out, out != nil
}

// antigravityRefuses is what Antigravity says when it turns such a request
// away, on either shape the refusal arrives in: a 429's body, or the reply's
// own error event, where the Code Assist decoder keeps the message and leaves
// the status and its code out of the event.
func antigravityRefuses(said string) bool {
	return strings.Contains(strings.ToLower(said), "resource has been exhausted")
}

// antigravityTurnedAway says whether what p answered a request with system
// as its system instruction is that refusal (#666): an Antigravity account,
// the system prompt it turns away, and its "Resource has been exhausted"
// words. A 429 that says something else — the plan's own allowance used up
// ("You have exhausted your capacity on this model. Your quota will reset
// after …") — is the quota it says, whatever the system prompt (#1425).
func antigravityTurnedAway(p provider.Provider, system, said string) bool {
	return accountAgent(p) == "antigravity" && antigravityTurnsAway(system) && antigravityRefuses(said)
}

// agForeseeing is how long after Antigravity last turned that system prompt
// away a group still skips it for one, without asking: long enough that a
// conversation doesn't wait on the same refusal turn after turn, short
// enough that a block Google lifts is noticed on the next request after it.
const agForeseeing = 6 * time.Hour

// antigravityForeseen says whether p is an Antigravity account that would
// turn body away: it carries the system prompt Antigravity refuses, and
// Antigravity has refused it within agForeseeing. It holds for exactly the
// requests antigravityTurnedAway would tell as the refusal, and it changes
// nothing about the account.
// What it gives is the hint for that system prompt, or "" when p would be
// asked.
func (s *Server) antigravityForeseen(p provider.Provider, from provider.Protocol, body []byte) string {
	if accountAgent(p) != "antigravity" {
		return ""
	}
	at := s.agTurnedAway.Load()
	if at == 0 || time.Since(time.Unix(0, at)) > agForeseeing {
		return ""
	}
	req, err := parse(from, body)
	if err != nil || !antigravityTurnsAway(req.System) {
		return ""
	}
	return antigravityHint(req.System)
}

// antigravityTurnedAwayHint is what magpie adds to Antigravity's words, after
// " — ", for the agent and the Routing page, which says it apart from them in
// its own language (routing/client.js AG_TURNED_AWAY).
const antigravityTurnedAwayHint = "Antigravity answers this 429 to the system prompt of Claude Code and the Claude Agent SDK (Claude Desktop's chats) whatever quota is left, so it is not a quota and waiting won't help; use another provider for these chats, or put one after Antigravity in a routing group"

// antigravityCodexHint is the hint for Codex's GPT-5 system prompt
// (routing/client.js AG_CODEX): the thread keeps the prompt it began with,
// and a new one on the Antigravity model is sent magpie's own.
const antigravityCodexHint = "Antigravity answers this 429 to Codex's own system prompt for GPT-5 models whatever quota is left, so it is not a quota and waiting won't help; a Codex chat begun on a GPT model keeps that prompt after a model switch or a fork, so start a new chat on this model"

// antigravityHermesHint is the hint for Hermes Agent's persona, today's or
// the earlier one, word for word what the antigravity plugin says
// (HERMES_HINT; routing/client.js AG_HERMES).
const antigravityHermesHint = "Antigravity answers this 429 to Hermes Agent's default persona (\"You are Hermes Agent, …\" in its SOUL.md), the current one and the earlier one alike, whatever quota is left, so it is not a quota and waiting won't help; magpie sends it as \"You're Hermes Agent, …\", which goes through, so start SOUL.md another way, or use another provider for these chats"

// antigravityOpenCodeHint is the hint for OpenCode's prompts (OPENCODE_HINT;
// routing/client.js AG_OPENCODE).
const antigravityOpenCodeHint = "Antigravity answers this 429 to OpenCode's system prompt (\"You are OpenCode, …\") whatever quota is left, so it is not a quota and waiting won't help; magpie sends that line as \"You're OpenCode, …\", which goes through, so use another provider for these chats, or put one after Antigravity in a routing group"

// antigravityCodexCLIHint is the hint for Codex's prompt for a model it has
// none of its own for (CODEX_CLI_HINT; routing/client.js AG_CODEX_CLI).
const antigravityCodexCLIHint = "Antigravity answers this 429 to Codex's prompt for a model it has none of its own for (\"You are a coding agent running in the Codex CLI\") whatever quota is left, so it is not a quota and waiting won't help; magpie sends that line as \"You're …\", which goes through, so use another provider for these chats, or put one after Antigravity in a routing group"

// antigravityPiHint is the hint for pi's default prompt (PI_HINT;
// routing/client.js AG_PI).
const antigravityPiHint = "Antigravity answers this 429 to pi's default system prompt (\"You are a coding assistant running inside pi\") whatever quota is left, so it is not a quota and waiting won't help; magpie sends that line as \"running within pi\", which goes through, so give pi a system prompt of your own (--system-prompt) or use another provider for these chats"

// antigravityRFCHint is the hint for omp's RFC 2119 line, word for word
// what the antigravity plugin says (RFC_HINT; routing/client.js AG_RFC).
const antigravityRFCHint = "Antigravity answers this 429 to the line \"RFC 2119 keywords: MUST, REQUIRED, SHOULD, RECOMMENDED, MAY, OPTIONAL.\" that starts oh-my-pi (omp)'s system prompt, and to any prompt that has it, whatever quota is left, so it is not a quota and waiting won't help; magpie sends that line as \"RFC 2119 key words: …\", which goes through, so this one came from a copy of it that was worded another way"

// antigravityHint is the hint for what Antigravity turned away with system
// as its system instruction.
func antigravityHint(system string) string {
	if antigravityTurnsCodexAway(system) {
		return antigravityCodexHint
	}
	if agSays(system, "you are a coding agent running in the codex cli") {
		return antigravityCodexCLIHint
	}
	if antigravityTurnsHermesAway(system) {
		return antigravityHermesHint
	}
	if agSays(system, "you are opencode") {
		return antigravityOpenCodeHint
	}
	if agSays(system, "a coding assistant running inside pi") {
		return antigravityPiHint
	}
	if antigravityTurnsRFCAway(system) {
		return antigravityRFCHint
	}
	return antigravityTurnedAwayHint
}

// turnedAwayStatus is what the agent is told when nobody is left to answer
// what Antigravity turned away: a request it shouldn't send again as it is.
// Antigravity's own 429 had the Anthropic and OpenAI SDKs — Claude Desktop,
// Claude Code — retry it ten times over, each one turned away the same
// (#1425); they retry 408, 409, 429 and 5xx, and not a 400.
const turnedAwayStatus = http.StatusBadRequest

// turnedAwayErrType is the usage log's ErrType for that refusal, in place of
// the 429 Antigravity's body calls it.
const turnedAwayErrType = "prompt_turned_away"

// codeAssistID is the id a request on the account's app goes out under: on
// Antigravity the variant the effort picks for a model that is a family of
// levels, and elsewhere the model magpie knows. It is keyed by the account
// (accountAgent) rather than by the provider's id, since that is the account
// the variants belong to, and it is the id a ledger judges what the vendor
// answered against (provider.AntigravitySentID), so the gateway and the
// ledger read one rule rather than one each.
// The envelope is built under it and named with it, so it is worked out
// once where both of those are and handed down.
func codeAssistID(model, effort, agent string) string {
	if agent == "antigravity" {
		return provider.AntigravitySentID(model, effort)
	}
	return model
}

// codeAssistBody is the envelope for a request on p's account, with the
// vendor's own name for the model in its model field, over the names in
// force (wires). It is named with the id the envelope carries, which on
// Antigravity is the variant the effort picked (codeAssistID): a name given
// for the whole provider then asks for each level by its own id instead of
// one id for every level, so the effort keeps choosing and the relay is
// asked for the model it serves at that level.
//
// The id is worked out once here and handed to the builder, since the name
// in force is looked up against the very id the envelope is addressed to:
// asking twice reads the vendor's catalogue twice over for one answer.
func codeAssistBody(p provider.Provider, r *Request, model string, wires map[string]string) []byte {
	// a model the user lists by an id of theirs (SetModelID) is the
	// account's own model: its envelope, the variant the effort picks and
	// a name for the whole provider are of the vendor's id
	model = p.OwnModelID(model)
	sent := codeAssistID(model, r.Effort, p.Account.Agent)
	if p.Account.Agent == "antigravity" && !p.PromptAsWritten {
		// the lines Google turns away, and the paragraphs
		// it answers badly, reworded; the request the
		// caller holds keeps the system prompt as written, which the
		// refusal is told against (antigravityTurnedAway)
		if cloaked := antigravityReword(antigravityCloak(r.System)); cloaked != r.System {
			rc := *r
			rc.System = cloaked
			r = &rc
		}
		if msgs, ok := antigravityCloakMessages(r.Messages); ok {
			rc := *r
			rc.Messages = msgs
			r = &rc
		}
	}
	body := buildCodeAssistSent(r, sent, p.Account.Agent)
	if wire := provider.UpstreamNameAsIn(wires, p.ID, model, sent); wire != sent {
		body = rewriteModel(body, wire)
	}
	return body
}

// buildCodeAssist builds the Code Assist envelope for a request, for the
// app the account belongs to: "gemini" or "antigravity". On Antigravity a
// model that is a family of levels is asked for as the variant the effort
// picks (codeAssistID).
func buildCodeAssist(r *Request, model, agent string) []byte {
	return buildCodeAssistSent(r, codeAssistID(model, r.Effort, agent), agent)
}

// buildCodeAssistSent is buildCodeAssist with the id the envelope is
// addressed to already worked out, for the caller that names the envelope
// with that same id and would otherwise work it out a second time. There is
// no model but that id in here: on Antigravity the two differ, and the one
// the request goes out under is the one everything below is shaped from.
// agent "vertex" is Vertex AI's request (buildVertex).
func buildCodeAssistSent(r *Request, sent, agent string) []byte {
	req, err := marshalBody(codeAssistInner(r, sent, agent, true), "")
	if err != nil {
		return nil
	}
	b := make([]byte, 0, len(`{"model":,"request":}`)+jsonStringSize(sent)+len(req))
	b = appendJSONString(append(b, `{"model":`...), sent)
	return append(append(append(b, `,"request":`...), req...), '}')
}

// codeAssistInner is the request inside the envelope of buildCodeAssistSent.
// asGiven keeps what a client gave as JSON (a call's arguments, a schema) in
// the order it gave its keys in, as Code Assist is sent it; otherwise it is
// as decoding and encoding it again writes it (sortedJSON), as the Gemini
// API and Vertex AI are sent it.
func codeAssistInner(r *Request, sent, agent string, asGiven bool) map[string]any {
	given := sortedJSON
	if asGiven {
		given = func(raw json.RawMessage) json.RawMessage { return raw }
	}
	r = responseInstructions(r)
	ag := agent == "antigravity"
	vx := agent == "vertex"
	at := "" // the level the id says it thinks at
	if ag {
		if _, l, ok := antigravityBaseOf(sent); ok {
			at = l
		}
	}
	claude := strings.Contains(strings.ToLower(sent), "claude")
	toolID := func(id string) string {
		if !ag || id == "" {
			return id
		}
		return unsafeToolID.ReplaceAllString(id, "_")
	}
	var names callNames
	msgs := dropSecondAnswers(r.Messages)
	if ag {
		// a model turn that carried its call written out in the text goes
		// as the answer it repeated (dropPseudoCalls)
		msgs = dropPseudoCalls(msgs, r.Tools)
	}
	turns := newGeminiTurns(msgs)
	// parts are what a message says, after the tools' images held back;
	// both are copied into its turn, and made once for all messages
	var parts, after []geminiPart
	room := geminiFitMost // what its images may hold decoded
	for i := range msgs {
		m := &msgs[i]
		role := "user"
		if m.Role == "assistant" {
			role = "model"
		}
		parts, after = parts[:0], after[:0]
		// signed: a step Gemini signed, whose later calls go without, as
		// Gemini signs the first (#1445, as chat's #687)
		signed := false
		for j := range m.Parts {
			if p := &m.Parts[j]; p.Kind == ToolCall && p.Signature != "" {
				signed = true
			}
		}
		for j := range m.Parts {
			p := &m.Parts[j]
			switch p.Kind {
			case Text:
				if p.Text != "" || (p.Signature != "" && !claude) {
					part := geminiPart{text: p.Text}
					if !claude {
						// Gemini's signature on its text, back as it gave it
						part.signature = p.Signature
					}
					parts = append(parts, part)
				}
			case Image, File:
				if p.Data != "" {
					parts = append(parts, geminiInline(p.MediaType, p.Data, &room))
				} else if p.URL != "" {
					parts = append(parts, geminiPart{kind: gemFile, name: p.MediaType, text: p.URL})
				}
			case ToolCall:
				names.add(p.ID, p.Name)
				part := geminiPart{kind: gemCall, name: geminiCallName(p.Name), id: toolID(p.ID), args: argsOf(*p), asGiven: asGiven}
				switch {
				case claude:
					part.signature = skipSignature
				case p.Signature != "":
					// Gemini's own signature, back as it gave it (#1445)
					part.signature = p.Signature
				case !signed:
					part.signature = skipSignature
				}
				parts = append(parts, part)
			case ToolResult:
				// the name of the call it answers, else the one the
				// result carries itself (a Gemini client's), never none
				name := geminiCallName(names.of(p.CallID), p.Name)
				key := "output"
				switch {
				case ag:
					key = "result"
				case p.IsError:
					key = "error"
				}
				parts = append(parts, geminiPart{kind: gemResponse, name: name, id: toolID(p.CallID), key: key, text: p.Text})
				// the images a tool returned follow its response, as Gemini
				// CLI sends a file it read. Antigravity hands a Claude model
				// the turn back as Anthropic blocks, where an image between
				// two responses splits them from their calls ("tool_use ids
				// were found without tool_result blocks immediately after"):
				// there the images wait until every response is in, each
				// after a line saying whose it is.
				var ims []geminiPart
				for _, im := range p.Images {
					if im.Data != "" {
						ims = append(ims, geminiInline(im.MediaType, im.Data, &room))
					} else if im.URL != "" {
						ims = append(ims, geminiPart{kind: gemFile, name: im.MediaType, text: im.URL})
					}
				}
				if ag && claude && len(ims) > 0 {
					label := fmt.Sprintf("Image returned by tool %s (call %s):", name, toolID(p.CallID))
					if len(ims) > 1 {
						label = fmt.Sprintf("%d images returned by tool %s (call %s):", len(ims), name, toolID(p.CallID))
					}
					after = append(after, geminiPart{text: label})
					after = append(after, ims...)
				} else {
					for _, im := range ims {
						im.ofTool = true
						parts = append(parts, im)
					}
				}
				// the recordings it returned follow as its images do; a
				// Claude model on Antigravity hears none, and has the
				// note toolOutput ended the text with
				if !(ag && claude) {
					for _, a := range p.Audio {
						if a.Data != "" {
							part := geminiInline(a.MediaType, a.Data, &room)
							part.ofTool = true
							parts = append(parts, part)
						}
					}
				}
			}
			// thinking isn't sent back: its signatures belong to whoever
			// made them, and Google turns away ones it didn't
		}
		if len(after) > 0 {
			// the responses lead the turn, as an Anthropic tool_result
			// turn has to; what the user said and the tools' images follow
			var lead, rest []geminiPart
			for _, part := range parts {
				if part.kind == gemResponse {
					lead = append(lead, part)
				} else {
					rest = append(rest, part)
				}
			}
			parts = append(append(lead, after...), rest...)
		}
		// what the user said goes in a turn of its own after the tools'
		// responses: Gemini answers a turn mixing a functionResponse with
		// text "Requests ending with a model turn are not supported" (#1533,
		// yycsyu: Codex's compaction prompt after a tool's output), and takes
		// the two as separate turns. A Claude model on Antigravity keeps them
		// in one, the tool_result turn Anthropic reads them as.
		if role == "user" && !(ag && claude) && hasResponse(parts) {
			said := func(p geminiPart) bool { return p.kind != gemResponse && (!p.ofTool || vx) }
			if slices.ContainsFunc(parts, said) {
				var tools, images, words []geminiPart
				for _, part := range parts {
					switch {
					case !said(part):
						tools = append(tools, part)
					case part.ofTool:
						// Vertex AI turns a response turn with an image in
						// it away the same way (Codex's view_image: "Viewed
						// an image", then the 400; Voo_Ler on X): the image
						// goes in the user turn after the response
						images = append(images, part)
					default:
						words = append(words, part)
					}
				}
				turns.add(role, tools)
				turns.add(role, append(images, words...))
				continue
			}
		}
		turns.add(role, parts)
	}
	contents := pairFunctionTurns(turns.done(), ag, ag && claude)
	if len(contents) > 0 && contents[0].role == "model" {
		// Gemini turns away a history that opens with the model's turn
		// (what an agent's compaction can leave): "function call turn comes
		// immediately after a user turn". Gemini CLI's hardenHistory puts
		// this user turn before it, and so does this.
		contents = slices.Insert(contents, 0, geminiTurn{role: "user", parts: []geminiPart{{text: "[Continuing from previous AI thoughts...]"}}})
	}
	if n := len(contents); n > 0 && contents[n-1].role == "model" {
		// nor one that ends with it: "Requests ending with a model turn
		// are not supported" on Vertex AI, Code Assist and Antigravity
		// alike (yycsyu: Codex compacting on gemini-3.8-flash). A user
		// turn goes after it, as Gemini CLI keeps its history ending
		contents = append(contents, geminiTurn{role: "user", parts: []geminiPart{{text: modelLastAsk(r)}}})
	}
	req := map[string]any{"contents": contents}
	if r.System != "" {
		req["systemInstruction"] = map[string]any{"role": "user", "parts": []map[string]any{{"text": r.System}}}
	}

	if len(r.Tools) > 0 && r.ToolChoice != "none" {
		tools := &geminiTools{decls: make([]geminiDecl, 0, len(r.Tools)), key: "parametersJsonSchema", asGiven: asGiven}
		if ag {
			tools.key = "parameters"
		}
		w := newRefWork() // one bound for the request's schemas together
		room := newPlainRoom()
		for _, t := range r.Tools {
			d := geminiDecl{name: geminiFuncName(t.Name), description: t.Description}
			schema := t.Schema
			if len(schema) == 0 {
				schema = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			if ag {
				d.schema = plainSchema(schema, room)
			} else {
				// with the $ref loops Vertex AI turns away broken
				// (ref_loops.go, #9463)
				d.schema = refLoopsRaw(schema, w)
			}
			tools.decls = append(tools.decls, d)
		}
		req["tools"] = tools
		mode := "AUTO"
		fc := map[string]any{}
		switch {
		case r.ToolChoice == "required":
			mode = "ANY"
		case strings.HasPrefix(r.ToolChoice, "name:"):
			mode = "ANY"
			fc["allowedFunctionNames"] = []string{geminiFuncName(strings.TrimPrefix(r.ToolChoice, "name:"))}
		case ag && claude:
			// Antigravity's Claude wants its calls checked against the schema
			mode = "VALIDATED"
		}
		fc["mode"] = mode
		req["toolConfig"] = map[string]any{"functionCallingConfig": fc}
	} else if google := googleToolsFor(r, sent); r.hostedSearch() || len(google) > 0 {
		// Google's own search, which Code Assist runs on Gemini as long as
		// no function is declared beside it (codeAssistSearches), and the
		// client's other Google tools (URL context, code execution)
		var tools []any
		if r.hostedSearch() {
			tools = append(tools, map[string]any{"googleSearch": map[string]any{}})
		}
		for _, t := range google {
			tools = append(tools, given(t))
		}
		req["tools"] = tools
	}

	gen := map[string]any{}
	if r.MaxTokens > 0 && (!ag || claude) {
		gen["maxOutputTokens"] = r.MaxTokens
	}
	if r.Temp != nil {
		gen["temperature"] = *r.Temp
	}
	if r.TopP != nil {
		gen["topP"] = *r.TopP
	}
	if len(r.Stop) > 0 {
		gen["stopSequences"] = r.Stop
	}
	tc := thinkingConfig(r, sent, claude, at)
	if vx {
		tc = vertexThinking(r, sent)
	}
	if tc != nil {
		gen["thinkingConfig"] = tc
		// Claude's answer has to have room past its thinking
		if b, ok := tc["thinkingBudget"].(int); ok && claude && gen["maxOutputTokens"] == nil {
			gen["maxOutputTokens"] = b + 32000
		}
	}
	if r.Format != nil {
		// the answer as JSON, of the client's schema when it gave one
		gen["responseMimeType"] = "application/json"
		if sc := r.Format.schema(); len(sc) > 0 {
			gen["responseJsonSchema"] = given(sc)
		}
	}
	if catalog.DrawsID(sent) || r.draws {
		// an image model draws only when asked for images too: one named
		// for them, or any asked to draw (a plugin's that says it does)
		gen["responseModalities"] = []string{"TEXT", "IMAGE"}
	}
	if len(r.ImageConfig) > 0 {
		// the size and shape a Gemini client asked its image drawn at, as
		// it asked them: left out, the model drew at its default size
		// (#3820)
		gen["imageConfig"] = given(r.ImageConfig)
	}
	if len(gen) > 0 {
		req["generationConfig"] = gen
	}
	return req
}

// googleToolsFor are the client's Google tools (GoogleTools) the model
// sent is given: Gemini's, not Claude's or GPT-OSS's on Antigravity nor an
// image model's, which turn Google's tools away (searchModel).
func googleToolsFor(r *Request, sent string) []json.RawMessage {
	if len(r.GoogleTools) == 0 || !searchModel(sent) {
		return nil
	}
	return r.GoogleTools
}

// dropSecondAnswers leaves out a tool result whose call an earlier result
// already answered, with the images it carried: the first answer stands, as
// pairToolMessages and pairToolBlocks keep it for a Chat or Messages
// upstream. Google turns a call turn away when its functionResponse count
// differs from its functionCall count, so a client that answers one call
// twice (#2262) had every later turn refused. A call made again under the
// same id takes an answer of its own, and a result with no id is left as
// it is. msgs is not changed: a fallback builds from the same request.
func dropSecondAnswers(msgs []Message) []Message {
	if answeredOnce(msgs) {
		return msgs
	}
	var out []Message
	answered := map[string]bool{}
	for i, m := range msgs {
		var parts []Part
		for j, p := range m.Parts {
			switch {
			case p.Kind == ToolCall && p.ID != "":
				delete(answered, p.ID)
			case p.Kind == ToolResult && p.CallID != "" && p.Standalone == nil:
				if answered[p.CallID] {
					if parts == nil {
						parts = append(make([]Part, 0, len(m.Parts)), m.Parts[:j]...)
					}
					if out == nil {
						out = append(make([]Message, 0, len(msgs)), msgs[:i]...)
					}
					continue
				}
				answered[p.CallID] = true
			}
			if parts != nil {
				parts = append(parts, p)
			}
		}
		if out == nil {
			continue
		}
		if parts != nil {
			if len(parts) == 0 {
				continue
			}
			m.Parts = parts
		}
		out = append(out, m)
	}
	if out == nil {
		return msgs
	}
	return out
}

// answeredOnce says that dropSecondAnswers has nothing to leave out: each
// result answers a call that waits for one. It is false too for a result
// that answers no call before it, or one more than slabMost calls back.
func answeredOnce(msgs []Message) bool {
	var few [slabMost]string
	waiting := few[:0]
	for i := range msgs {
		for j := range msgs[i].Parts {
			switch p := &msgs[i].Parts[j]; {
			case p.Kind == ToolCall && p.ID != "":
				if slices.Contains(waiting, p.ID) {
					continue
				}
				if len(waiting) == slabMost {
					waiting = slices.Delete(waiting, 0, 1)
				}
				waiting = append(waiting, p.ID)
			case p.Kind == ToolResult && p.CallID != "" && p.Standalone == nil:
				at := slices.Index(waiting, p.CallID)
				if at < 0 {
					return false
				}
				waiting = slices.Delete(waiting, at, at+1)
			}
		}
	}
	return true
}

// interruptedToolNote is the result a call left unanswered is answered
// with, the words the chat build gives such a call (pairToolMessages).
const interruptedToolNote = "[The result of this tool call is unavailable: the turn was interrupted.]"

// pairFunctionTurns answers a model turn's function calls in the turn
// right after it, as Google's API reads its histories ("Please ensure
// that the number of function response parts is equal to the number of
// function call parts of the function call turn"): a call the client
// answers nowhere — an interrupted turn leaves its call pending, and
// Google turns every later turn of the conversation away with 400 over
// the one — is answered with the synthetic result the chat build gives
// such a call (pairToolMessages, #1275). The answer goes in the turn that
// follows the calls when that turn already holds answers, and otherwise
// in a turn of its own before it: a user turn mixing a functionResponse
// with text is turned away too (#1533). A Claude model on Antigravity
// (agClaude) keeps the answer and what the user said in one turn, the
// tool_result turn Anthropic reads them as. A call with no id counts as
// answered by a response of its name with no id.
func pairFunctionTurns(contents []geminiTurn, ag, agClaude bool) []geminiTurn {
	settled := true
	for i := range contents {
		if contents[i].role == "model" && !(i+1 < len(contents) && answeredNext(contents[i].parts, contents[i+1].parts)) && holdsCall(contents[i].parts) {
			settled = false
			break
		}
	}
	if settled {
		return contents
	}
	answered := map[string]bool{}
	answeredName := map[string]bool{}
	for i := range contents {
		for j := range contents[i].parts {
			switch p := &contents[i].parts[j]; {
			case p.kind != gemResponse:
			case p.id != "":
				answered[p.id] = true
			default:
				answeredName[p.name] = true
			}
		}
	}
	key := "output"
	if ag {
		key = "result"
	}
	out := make([]geminiTurn, 0, len(contents)+2)
	for i, c := range contents {
		out = append(out, c)
		if c.role != "model" {
			continue
		}
		var synth []geminiPart
		for j := range c.parts {
			p := &c.parts[j]
			if p.kind != gemCall || p.id != "" && answered[p.id] || p.id == "" && answeredName[p.name] {
				continue
			}
			synth = append(synth, geminiPart{kind: gemResponse, name: geminiCallName(p.name), id: p.id, key: key, text: interruptedToolNote})
		}
		if len(synth) == 0 {
			continue
		}
		if i+1 < len(contents) && contents[i+1].role == "user" && (agClaude || hasResponse(contents[i+1].parts)) {
			contents[i+1].parts = append(synth, contents[i+1].parts...)
			continue
		}
		out = append(out, geminiTurn{role: "user", parts: synth, responds: true})
	}
	return out
}

func holdsCall(parts []geminiPart) bool {
	return slices.ContainsFunc(parts, func(p geminiPart) bool { return p.kind == gemCall })
}

// answeredNext says that every call in parts has its answer in next, the
// turn after. No more than slabMost of next are looked through for each.
func answeredNext(parts, next []geminiPart) bool {
	next = next[:min(len(next), slabMost)]
	for i := range parts {
		p := &parts[i]
		if p.kind != gemCall {
			continue
		}
		if !slices.ContainsFunc(next, func(r geminiPart) bool {
			return r.kind == gemResponse && r.id == p.id && (p.id != "" || r.name == p.name)
		}) {
			return false
		}
	}
	return true
}

// thinkingConfig says how hard the model should think: a level for
// Gemini 3 and later (geminiGeneration), a budget for the rest. A model
// that doesn't think gets none, and one whose id already says its level,
// at (Antigravity's gemini-3.7-flash-low), is told that level and no
// other — the effort asked for picked that id. Told no level, Antigravity's variants all but
// stop thinking once the request has tools, and give none of it back
// (#636); Antigravity's own tiered ids, sent a level, don't.
//
// Gemini 3's levels: medium goes as medium to Flash, and up to high to
// Pro, which took low and high only (3 Pro). A later Gemini is sent the
// medium it was asked, already fitted to its own levels (fitFor):
// gemini-4-argon has low, medium and high (#2083); so is one named with no
// generation whose levels have it (gemini-pro-latest). Minimal goes only to a
// Flash variant at minimal: 3.7 and 3.8 Flash have none (AI Studio
// answers 3.8's with a 400), and the id here doesn't say which Flash serves it (Gemini
// CLI's 3.5 Flash goes out as 3.8 Flash where that is rolled out).
// Reasoning off otherwise (the auto mode classifier's least level) goes at
// low, which every Gemini 3 text model takes; an image model may have no
// low (3.1 Flash Image: minimal and high), and goes at high.
func thinkingConfig(r *Request, model string, claude bool, at string) map[string]any {
	m := strings.ToLower(model)
	if strings.HasPrefix(m, "gpt-oss") || claude && !strings.Contains(m, "thinking") {
		return nil
	}
	if r.Effort == "" && !r.Thinking {
		// Claude asked to think still has to be told how much
		if !claude {
			return nil
		}
	}
	tc := map[string]any{"includeThoughts": true}
	if gen := geminiGeneration(m); gen >= 3 || strings.HasPrefix(m, "gemini-pro-agent") {
		effort := r.Effort
		if at != "" {
			effort = at
		}
		if effort != "" {
			level := "high"
			switch {
			case effort == "low", effort == "minimal" && at != "" && !strings.Contains(m, "flash"):
				level = "low"
			case effort == "minimal" && at != "":
				level = "minimal"
			case offEffort(effort) && !catalog.DrawsID(m):
				level = "low"
			case effort == "medium" && (strings.Contains(m, "flash") || gen > 3 ||
				!geminiVersion.MatchString(m) && slices.Contains(catalog.EffortsOf(m), "medium")):
				level = "medium"
			case effort == "xhigh" && gen >= 4:
				// xhigh is Gemini 4's own level (Google's generateContent
				// reference lists MINIMAL, LOW, MEDIUM, HIGH, XHIGH), so a
				// custom Gemini provider's xhigh goes up as xhigh, not held
				// at high. The effort is already fitted to the model's own
				// levels (fitFor), so xhigh arrives only for a model whose
				// catalog has it (gemini-4-neon), or one whose levels aren't
				// known; every Gemini 3 turns a thinking level xhigh away.
				level = "xhigh"
			}
			// a variant at xhigh (Gemini 4 Hydrogen) is asked at xhigh, which
			// Google lists for it; a model with no such variant stays at high
			if at == "xhigh" {
				level = "xhigh"
			}
			tc["thinkingLevel"] = level
		}
		return tc
	}
	if off, _, _, ok := vertexBudgets(strings.TrimPrefix(m, "models/")); ok && r.ThinkOff && !claude {
		// reasoning turned off (a Chat client's effort none, the routing
		// classifier's ask) goes as 2.5's off budget, as on Vertex AI:
		// 0 for Flash and Flash-Lite, Pro's least, 128. It went as low's
		// 4096 (tangtang969 on X: a classifier that doesn't think is
		// faster)
		return map[string]any{"thinkingBudget": off}
	}
	budget := budgetOf(effortOf(r.Effort))
	if claude && r.MaxTokens > 0 && budget >= r.MaxTokens {
		budget = r.MaxTokens - 1
		if budget < 1024 {
			return nil
		}
	}
	tc["thinkingBudget"] = budget
	return tc
}

// geminiVersion is the major version in a Gemini model's id, as the id
// names it: gemini-4-argon, models/gemini-3.8-flash, gemini-2.5-pro.
var geminiVersion = lazyre.New(`(?:^|/)gemini-(\d+)`)

// geminiUnnumbered is a Gemini id that names no generation: gemini-helium,
// gemini-flash-latest, a vendor's prefix before it or not.
var geminiUnnumbered = lazyre.New(`(?:^|/)gemini-[a-z]`)

// geminiGeneration is the generation of Gemini model names. From Gemini 3 a
// model is told a thinking level; Gemini 4 turns a budget away with
// "Thinking budget is not supported for this model. Use thinking level
// instead." (#2083), so a new generation isn't sent one either.
//
// Google names some models with no generation at all: Gemini 4 Helium is
// gemini-helium, and it was asked a budget it turns away (#10702). For such
// an id the thinking levels models.dev lists say it: it lists levels for a
// model told a level and a budget's range for one told a budget (2.5), so
// one with levels is a 3 at least, and one with xhigh, a level Gemini 4
// brought, is a 4. An id with no levels known is 0, and keeps its budget
// until it turns one away (geminiBudgetAsLevel).
func geminiGeneration(model string) int {
	if m := geminiVersion.FindStringSubmatch(model); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	if !geminiUnnumbered.MatchString(model) {
		return 0
	}
	switch levels := catalog.EffortsOf(model); {
	case slices.Contains(levels, "xhigh"):
		return 4
	case len(levels) > 0:
		return 3
	}
	return 0
}

// plainSchema is a JSON schema cut down to what Antigravity's function
// declarations take: an OpenAPI-style subset with no references, unions
// or keywords outside it. What a $ref names is written out in its place,
// as far as room lets it: a few of them, each naming the next from three
// places, made 14 MB of 1.4 KB.
func plainSchema(raw json.RawMessage, room *plainRoom) json.RawMessage {
	var root map[string]any
	if json.Unmarshal(raw, &root) != nil {
		return raw
	}
	b, err := json.Marshal(room.plain(root))
	if err != nil {
		return raw
	}
	return b
}

// plainWalk is root as plainSchema writes it, with $refs written out nest
// deep, one inside the next, and those further in said by their type alone;
// false when that takes more than most. took is what it took, as weighJSON
// counts.
func plainWalk(root map[string]any, nest, most int) (plain any, took int, ok bool) {
	spend := func(n int) bool {
		took += n
		return took <= most
	}
	defs := map[string]any{}
	for _, k := range []string{"$defs", "definitions"} {
		if d, ok := root[k].(map[string]any); ok {
			for n, v := range d {
				defs[n] = v
			}
		}
	}
	// localRef is the schema a local $ref names in root: a JSON pointer
	// ("#", "#/properties/func/properties/triggers/items", as dsh's tool
	// parameters carry one, #4561) or, when it is none, a $defs or
	// definitions name; ok false where it names nothing here
	localRef := func(ref string) (any, bool) {
		if rest, ok := strings.CutPrefix(ref, "#/"); ok {
			cur := any(root)
			for _, tok := range strings.Split(rest, "/") {
				tok = strings.ReplaceAll(strings.ReplaceAll(tok, "~1", "/"), "~0", "~")
				switch m := cur.(type) {
				case map[string]any:
					cur = m[tok]
				case []any:
					n, err := strconv.Atoi(tok)
					if err != nil || n < 0 || n >= len(m) {
						return nil, false
					}
					cur = m[n]
				default:
					return nil, false
				}
				if cur == nil {
					// named nowhere the pointer says: its last
					// segment as a $defs or definitions name, as
					// before pointers were walked
					d, ok := defs[ref[strings.LastIndex(ref, "/")+1:]]
					return d, ok
				}
			}
			return cur, true
		}
		if ref == "#" {
			return root, true
		}
		d, ok := defs[ref[strings.LastIndex(ref, "/")+1:]]
		return d, ok
	}
	// resolve is a member as its local $ref names it, nil when it is no
	// schema
	resolve := func(v any) map[string]any {
		m, _ := v.(map[string]any)
		ref, ok := m["$ref"].(string)
		if !ok {
			return m
		}
		if nest == 0 || !spend(len(ref)) {
			return nil
		}
		d, _ := localRef(ref)
		m, _ = d.(map[string]any)
		// what allOf and foldUnion read of it
		props, _ := m["properties"].(map[string]any)
		if !spend(64*(1+len(props)) + weighJSON(m["required"])) {
			return nil
		}
		return m
	}
	// selfRef is whether a local $ref names the site it sits at or one
	// of its containers: in a tree, a reference to an ancestor is a
	// self-reference
	selfRef := func(ref string, at *plainSite) bool {
		return strings.HasPrefix(ref, "#") && at.within(ref[1:])
	}
	// refSite is where a $ref's target is walked at: its own pointer
	// where the ref is a JSON pointer, the site's where it is none (a
	// $defs name, whose place the pointer doesn't say)
	refSite := func(ref string, at *plainSite) *plainSite {
		if strings.HasPrefix(ref, "#") {
			return &plainSite{text: ref[1:]}
		}
		return at
	}
	// expanding is the $ref chain being walked, a self-reference caught
	// before it recurses
	expanding := map[string]bool{}
	// schemaTypeOf is the type a schema's own shape says, what a
	// self-reference stops at: the target's type alone
	schemaTypeOf := func(m map[string]any) string {
		if t, ok := m["type"].(string); ok {
			return t
		}
		if m["properties"] != nil {
			return "object"
		}
		if m["items"] != nil {
			return "array"
		}
		return "object"
	}
	// oneSays is the schema every member of a tuple that says anything
	// says alike ({} and whatever isn't an object say nothing), or nil when
	// they differ or none says anything: one member's schema would tell the
	// model every item is that kind, and a [field, op, value] is not three
	// fields
	oneSays := func(members []any) any {
		var one map[string]any
		for _, m := range members {
			s, ok := m.(map[string]any)
			if !ok || len(s) == 0 {
				continue
			}
			if one != nil && !reflect.DeepEqual(one, s) {
				return nil
			}
			one = s
		}
		if one == nil {
			return nil
		}
		return one
	}
	var walk func(v any, depth int, at *plainSite) any
	walk = func(v any, depth int, at *plainSite) any {
		if took > most {
			return nil
		}
		switch x := v.(type) {
		case bool:
			// a boolean schema, which JSON Schema has wherever a schema
			// goes: true is any value, the schema {}; false is none, nil,
			// and whoever holds it leaves it out. Google's Schema is an
			// object only, and turns the whole request away over a
			// boolean ("…items.items (…aiplatform.master.Schema), true",
			// han_tiv on Discord: an MCP tool's array of arrays of
			// anything)
			if x {
				return map[string]any{}
			}
			return nil
		case []any:
			if !spend(16 * len(x)) {
				return nil
			}
			out := make([]any, len(x))
			for i, e := range x {
				out[i] = walk(e, depth, at)
			}
			return out
		case map[string]any:
			if depth > 32 {
				return map[string]any{"type": "object"}
			}
			if !spend(weighPlain(x)) {
				return nil
			}
			if ref, ok := x["$ref"].(string); ok {
				if d, found := localRef(ref); found {
					if len(expanding) >= nest || expanding[ref] || selfRef(ref, at) {
						// a self-reference stops at the target's
						// type alone
						if m, ok := d.(map[string]any); ok {
							return map[string]any{"type": schemaTypeOf(m)}
						}
						return map[string]any{"type": "object"}
					}
					expanding[ref] = true
					out := walk(d, depth+1, refSite(ref, at))
					delete(expanding, ref)
					return out
				}
				return map[string]any{"type": "object"}
			}
			// allOf: one schema with all the members' fields, and every
			// field one of them requires
			if all, ok := x["allOf"].([]any); ok {
				merged := map[string]any{}
				for k, v := range x {
					if k != "allOf" {
						merged[k] = v
					}
				}
				required, cloned := requiredNames(x["required"]), false
				for _, e := range all {
					// a member's required is read before it is walked: walked
					// alone, a member that only requires ({"required":["a"]})
					// has no properties to keep its names for
					required = append(required, requiredNames(resolve(e)["required"])...)
					if m, ok := walk(e, depth+1, at.sub("/allOf")).(map[string]any); ok {
						for k, v := range m {
							if k == "required" {
								continue
							}
							if k == "properties" {
								props, _ := merged["properties"].(map[string]any)
								if props == nil {
									props = map[string]any{}
								} else if !cloned {
									// x's own: another $ref may name x
									props = maps.Clone(props)
								}
								cloned = true
								for pk, pv := range v.(map[string]any) {
									props[pk] = pv
								}
								merged["properties"] = props
							} else if _, has := merged[k]; !has {
								merged[k] = v
							}
						}
					}
				}
				if len(required) > 0 {
					merged["required"] = distinctNames(required)
				}
				return walk(merged, depth+1, at)
			}
			if (x["anyOf"] != nil || x["oneOf"] != nil) && ownShape(x) {
				// a schema with its own type or properties beside an anyOf
				// or oneOf keeps them, and the union is folded into it:
				// Philo's rg tool is an object whose oneOf only says which
				// of its fields go together, and its first branch, standing
				// for the whole, sent it as {"type":"string"}; Claude on
				// Antigravity answered 400 "input_schema.type: Input should
				// be 'object'" (#4046, imuxin)
				return walk(foldUnion(x, resolve), depth+1, at)
			}
			// anyOf / oneOf with nothing of its own beside it: the first
			// member that isn't null, nullable
			for _, k := range []string{"anyOf", "oneOf"} {
				if alts, ok := x[k].([]any); ok {
					var pick map[string]any
					nullable := false
					for _, a := range alts {
						m, _ := a.(map[string]any)
						if m["type"] == "null" {
							nullable = true
						} else if pick == nil && m != nil {
							pick = m
						}
					}
					out := map[string]any{}
					if pick != nil {
						if m, ok := walk(pick, depth+1, at.sub("/"+k)).(map[string]any); ok {
							out = m
						}
					}
					if d, ok := x["description"].(string); ok && out["description"] == nil {
						out["description"] = d
					}
					if nullable {
						out["nullable"] = true
					}
					if out["type"] == nil {
						out["type"] = "string"
					}
					return out
				}
			}
			out := map[string]any{}
			for k, v := range x {
				switch k {
				case "description", "nullable", "required", "pattern", "minimum", "maximum", "minLength", "maxLength",
					"minItems", "maxItems", "minProperties", "maxProperties", "propertyOrdering":
					out[k] = v
				case "exclusiveMinimum", "exclusiveMaximum":
					// a bound it takes only as inclusive (draft 6 on: a number)
					if n, ok := v.(float64); ok {
						if b := "m" + strings.TrimPrefix(k, "exclusiveM"); x[b] == nil {
							out[b] = n
						}
					}
				case "type":
					if ts, ok := v.([]any); ok {
						for _, t := range ts {
							if t == "null" {
								out["nullable"] = true
							} else if out["type"] == nil {
								out["type"] = t
							}
						}
						// Google has one type a node: of a list, the one
						// its items or properties are for
						for _, t := range ts {
							if t == "array" && x["items"] != nil || t == "object" && x["properties"] != nil {
								out["type"] = t
								break
							}
						}
					} else {
						out["type"] = v
					}
				case "properties":
					props := map[string]any{}
					if m, ok := v.(map[string]any); ok {
						for pk, pv := range m {
							if pk == "" {
								// Google turns a request away over a property
								// with no name ("Request contains an invalid
								// argument", fwxkogaia on X)
								continue
							}
							// a property whose schema is false is one the
							// call may not have: it is left out, and so is
							// its name in required
							name := strings.ReplaceAll(strings.ReplaceAll(pk, "~", "~0"), "/", "~1")
							if w := walk(pv, depth+1, at.sub("/properties/"+name)); w != nil {
								props[pk] = w
							}
						}
					}
					out[k] = props
				case "items":
					if w := walk(v, depth+1, at.sub("/items")); w != nil {
						out[k] = w
					} else if x["maxItems"] == nil {
						// items false: an array with nothing in it
						out[k] = map[string]any{}
						out["maxItems"] = 0
					}
				case "enum":
					// Google takes string enums only, and none of them
					// blank: Portainer's "" (no operation running) turned
					// the whole turn away ("enum[3]: cannot be empty",
					// #5235). A blank value is left out; an enum with
					// nothing else in it is left out whole.
					if es, ok := v.([]any); ok {
						strs := make([]any, 0, len(es))
						all := true
						for _, e := range es {
							s, ok := e.(string)
							if !ok {
								all = false
								break
							}
							if strings.TrimSpace(s) != "" {
								strs = append(strs, s)
							}
						}
						if all && len(strs) > 0 {
							out[k] = strs
						}
					}
				default:
					// a keyword outside its subset (format, default, title,
					// additionalProperties, const…): Antigravity refuses the
					// request over any it doesn't know (#187)
				}
			}
			if c, ok := x["const"]; ok {
				if s, ok := c.(string); ok && strings.TrimSpace(s) != "" {
					out["enum"] = []any{s}
				}
			}
			if es, ok := out["enum"]; ok && out["type"] == "array" {
				// an enum on an array is its items' values; Google takes enum on a string
				delete(out, "enum")
				if it, ok := out["items"].(map[string]any); ok && it["enum"] == nil && (it["type"] == nil || it["type"] == "string") {
					it["type"] = "string"
					it["enum"] = es
				}
			}
			if out["type"] == nil {
				switch {
				case out["properties"] != nil:
					out["type"] = "object"
				case out["items"] != nil:
					out["type"] = "array"
				}
			}
			if out["type"] == "array" {
				if t, ok := out["items"].([]any); ok {
					// a tuple (draft 07's items as an array) stands as one
					// schema: Gemini takes an items object and nothing
					// else, so members alike are said once, and members
					// that differ as any item ({} below)
					out["items"] = oneSays(t)
				}
				if out["items"] == nil {
					// the members prefixItems said are gone from the subset;
					// when they are alike, their schema stands in for them
					if pfx, _ := x["prefixItems"].([]any); len(pfx) > 0 {
						if s := oneSays(pfx); s != nil {
							out["items"] = walk(s, depth+1, at.sub("/items"))
						}
					}
					if out["items"] == nil {
						// an array says what its members are, or Google turns
						// the whole request away over the missing field (#2826;
						// plugins#375): any item is what JSON Schema means by
						// none, and {} answers 200
						out["items"] = map[string]any{}
					}
				}
			}
			if t, ok := out["type"].(string); ok {
				// JSON Schema reads an array's keywords only on an array
				// and an object's only on an object; Google turns the
				// whole request away over one on another type ("properties
				// [display].items: field predicate failed: $type ==
				// Type.ARRAY", ferock on Discord: items beside a string
				// enum)
				if t != "array" {
					delete(out, "items")
					delete(out, "minItems")
					delete(out, "maxItems")
				}
				if t != "object" {
					delete(out, "properties")
					delete(out, "required")
					delete(out, "minProperties")
					delete(out, "maxProperties")
					delete(out, "propertyOrdering")
				}
			}
			if req, ok := out["required"].([]any); ok {
				// required names only the properties there are
				props, _ := out["properties"].(map[string]any)
				keep := []any{}
				for _, n := range req {
					if s, ok := n.(string); ok && props[s] != nil {
						keep = append(keep, s)
					}
				}
				if len(keep) == 0 {
					delete(out, "required")
				} else {
					out["required"] = keep
				}
			}
			return out
		}
		spend(weighJSON(v))
		return v
	}
	plain = walk(root, 0, nil)
	return plain, took, took <= most
}

// ownShape is whether a schema says what it is beside its anyOf or
// oneOf: a type that isn't only null, properties or items.
func ownShape(x map[string]any) bool {
	if x["properties"] != nil || x["items"] != nil {
		return true
	}
	switch t := x["type"].(type) {
	case string:
		return t != "null"
	case []any:
		for _, e := range t {
			if e != "null" {
				return true
			}
		}
	}
	return false
}

// foldUnion is x, which has a shape of its own (ownShape), with its anyOf
// and oneOf folded in, for a schema subset that has no unions. What x says
// itself stands. A null branch makes it nullable. On an object, a field
// only branches declare joins its properties, as the first branch to
// declare it gives it, and a field every branch that isn't null requires
// is required: the model sees every field it may send, and is held only
// to what any choice holds it to. The rest of a branch — which fields go together, a "not" —
// is a rule the subset can't say, and the client still checks the call
// against its own schema.
func foldUnion(x map[string]any, resolve func(any) map[string]any) map[string]any {
	out := make(map[string]any, len(x))
	for k, v := range x {
		if k != "anyOf" && k != "oneOf" {
			out[k] = v
		}
	}
	object := x["type"] == "object" || x["properties"] != nil
	if ts, ok := x["type"].([]any); ok {
		for _, t := range ts {
			object = object || t == "object"
		}
	}
	props := map[string]any{}
	own, _ := x["properties"].(map[string]any)
	for k, v := range own {
		props[k] = v
	}
	var common []any
	branches := 0
	for _, k := range []string{"anyOf", "oneOf"} {
		alts, _ := x[k].([]any)
		for _, a := range alts {
			m := resolve(a)
			if m == nil {
				continue
			}
			if m["type"] == "null" {
				out["nullable"] = true
				continue
			}
			if !object {
				continue
			}
			bp, _ := m["properties"].(map[string]any)
			for _, pk := range slices.Sorted(maps.Keys(bp)) {
				if _, has := props[pk]; !has {
					props[pk] = bp[pk]
				}
			}
			br := requiredNames(m["required"])
			if branches == 0 {
				common = append([]any(nil), br...)
			} else {
				has := nameSet(br)
				common = slices.DeleteFunc(common, func(n any) bool { return !has[n] })
			}
			branches++
		}
	}
	if object {
		if len(props) > 0 {
			out["properties"] = props
		}
		if req := requiredNames(x["required"]); len(req)+len(common) > 0 {
			out["required"] = distinctNames(append(req, common...))
		}
	}
	return out
}

// requiredNames is a required list's names: its strings, a fresh slice.
func requiredNames(v any) []any {
	l, _ := v.([]any)
	var out []any
	for _, e := range l {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// nameSet is requiredNames' names as a set.
func nameSet(names []any) map[any]bool {
	set := make(map[any]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return set
}

// distinctNames is requiredNames' names with each kept once, in order.
func distinctNames(names []any) []any {
	var out []any
	seen := make(map[any]bool, len(names))
	for _, n := range names {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// codeAssistDecoder reads Code Assist's stream: Gemini chunks, each wrapped
// in {response}.
type codeAssistDecoder struct {
	started bool
	tools   bool
	stopped bool
	partial *geminiPartialCall
	// searched is a googleSearch's grounding told already: it is given
	// again with each chunk after it
	searched bool
	usage    *Usage
	prompt   promptCount
	// held is text that may be the start of a call the model wrote out as
	// text (see textCall), kept back until it is one or isn't; joined is
	// where it is joined, look how far a call it begins with was read, and
	// again what was read of calls that turned out to be none (againMost)
	held   string
	joined growing
	look   callLook
	again  int
}

func (d *codeAssistDecoder) decode(data string, emit func(Event)) error {
	var ch struct {
		Response *geminiChunk `json:"response"`
		Error    *struct {
			Message string `json:"message"`
		} `json:"error"`
		geminiChunk
	}
	if err := json.Unmarshal([]byte(data), &ch); err != nil {
		// an error in a shape of its own is still the reply's end (#1933)
		if e, ok := carriedError(data); ok {
			emit(e)
		}
		return nil
	}
	if ch.Error != nil {
		// at the status it names, Google's code: a 400 INVALID_ARGUMENT
		// is the request's fault, never asked again nor the account's
		// (sse_bare.go)
		emit(Event{Kind: KError, Text: cmp.Or(ch.Error.Message, streamErrorText(data)), Status: cmp.Or(namedStatus([]byte(data)), eventStatus(data))})
		return nil
	}
	c := ch.geminiChunk
	if ch.Response != nil {
		c = *ch.Response
	}
	if c.UsageMetadata != nil {
		u := c.UsageMetadata
		tier := tierWord(u.ServiceTier)
		if tier == "" && d.usage != nil {
			tier = d.usage.Tier
		}
		fit := d.prompt.fit(Usage{CacheRead: u.Cached, Output: u.Candidates + u.Thoughts, Reasoning: u.Thoughts, Tier: tier}, u.Prompt)
		d.usage = &fit
	}
	if !d.started {
		d.started = true
		// the prompt's count rides on the first chunk: told at the start,
		// as Anthropic's message_start tells it, which Claude Code's
		// context meter reads before the turn ends (#1887)
		var prompt Usage
		if d.usage != nil {
			prompt = Usage{Input: d.usage.Input, CacheRead: d.usage.CacheRead}
		}
		emit(Event{Kind: KStart, MsgID: c.ResponseID, Model: c.ModelVersion, Usage: prompt})
	}
	for _, cand := range c.Candidates {
		for _, p := range cand.Content.Parts {
			switch {
			case p.FunctionCall != nil:
				d.flush(emit)
				if err := d.functionCall(p, emit); err != nil {
					return err
				}
			case p.Thought:
				d.flush(emit)
				if p.Text != "" {
					emit(Event{Kind: KThink, Text: p.Text})
				}
				if p.Signature != "" {
					emit(Event{Kind: KSig, Text: p.Signature})
				}
			case p.InlineData != nil && p.InlineData.Data != "":
				// a picture an image model drew (gemini-*-image): its
				// thought images, drafts on the way, stay with the
				// reasoning above (#620)
				d.flush(emit)
				emit(Event{Kind: KImage, Name: p.InlineData.MimeType, Text: p.InlineData.Data})
			case p.ExecutableCode != nil || p.CodeExecutionResult != nil:
				// what Google's codeExecution ran and gave back, as text
				// in the answer: no other API has a part for code Google
				// ran, and left out the answer read as if it had none
				d.text(ranCode(p), emit)
			case p.Text != "" || p.Signature != "":
				d.text(p.Text, emit)
				if p.Signature != "" {
					// Gemini's signature on its text, after it (#1445)
					d.flush(emit)
					emit(Event{Kind: KTextSig, Text: p.Signature})
				}
			}
		}
		if g := cand.GroundingMetadata; g != nil && !d.searched {
			// what googleSearch found: the pages, by their site's name and
			// an address of Google's that leads to them
			var hits []Hit
			for _, c := range g.GroundingChunks {
				if c.Web != nil && c.Web.URI != "" {
					hits = append(hits, Hit{Title: cmp.Or(c.Web.Title, c.Web.URI), URL: c.Web.URI})
				}
			}
			if len(hits) > 0 || len(g.WebSearchQueries) > 0 {
				d.flush(emit)
				d.searched = true
				emit(Event{Kind: KSearch, Text: strings.Join(g.WebSearchQueries, "; "), Hits: hits})
			}
		}
		if cand.FinishReason != "" && !d.stopped {
			d.flush(emit)
			if !d.tools && (cand.FinishReason == "MALFORMED_FUNCTION_CALL" || cand.FinishReason == "UNEXPECTED_TOOL_CALL") {
				// the model made a call and Google would not take it as one
				// ("Malformed function call: call:default_api:Name{…}"): the
				// call is in the message, whole, and the client can run it.
				// Left alone the reply read as empty, though it had cost
				// tokens, and was asked again for nothing (fwxkogaia on X)
				if i := strings.Index(cand.FinishMessage, callMarker); i >= 0 {
					if name, args, n := textCall(cand.FinishMessage[i:], new(callLook)); n > 0 {
						d.tools = true
						emit(Event{Kind: KToolStart, ID: "call_" + newID(), Name: toolOfCall(name)})
						emit(Event{Kind: KToolArgs, Text: string(args)})
					}
				}
			}
			stop := stopFromGemini(cand.FinishReason)
			if d.partial != nil && stop == "stop" {
				return errEndedShort
			}
			d.stopped = true
			if d.tools && stop == "stop" {
				stop = "tool"
			}
			emit(Event{Kind: KStop, Stop: stop})
		}
	}
	if d.stopped && d.usage != nil {
		emit(Event{Kind: KUsage, Usage: *d.usage})
		d.usage = nil
	}
	return nil
}

// ranCode is a part of Google's codeExecution as text: the code in a
// fence named for its language, what it printed in a plain one, and an
// outcome other than OUTCOME_OK said beside it.
func ranCode(p gPart) string {
	if c := p.ExecutableCode; c != nil {
		return "\n```" + strings.ToLower(c.Language) + "\n" + strings.TrimRight(c.Code, "\n") + "\n```\n"
	}
	r := p.CodeExecutionResult
	var b strings.Builder
	if r.Outcome != "" && r.Outcome != "OUTCOME_OK" {
		b.WriteString("\n" + r.Outcome + ":")
	}
	if out := strings.TrimRight(r.Output, "\n"); out != "" {
		b.WriteString("\n```\n" + out + "\n```\n")
	}
	return b.String()
}

// Gemini's own tools live in a namespace, default_api, and a model now and
// then names one of the client's with it: as a call's name
// (default_api:bash), or, on Antigravity, as a whole call written out in
// its reply's text — "Let's look.call:default_api:bash{command:ls}" — with
// no call made (#636). Either way the client is left with nothing it can
// run, so the decoder takes the namespace off a call's name and makes a
// call written out in text the call it meant. Text that only looks like
// the start of one is held back until it is one or isn't.
const callMarker = "call:" + geminiNamespace + ":"

const geminiNamespace = "default_api"

// nameLead stands before a tool name Google would turn away.
const nameLead = "_x_"

// geminiFuncName is a tool's name as Google takes it: a function name
// starts with a letter or an underscore, so one that starts with a digit or
// a dash (MCP tools named for their server's id) turned the whole request
// away as "Request contains an invalid argument" (fwxkogaia on X). The
// decoder takes nameLead off again. A name longer than any is cut
// (budget.Name): one said once, on a call, is written on each result that
// says none.
func geminiFuncName(n string) string {
	n = budget.Name(n)
	if n != "" && (n[0] >= '0' && n[0] <= '9' || n[0] == '-' || n[0] == '.' || n[0] == ':') {
		return nameLead + n
	}
	return n
}

// unnamedTool is the name a functionCall or functionResponse goes with
// when nothing names its function.
const unnamedTool = "tool"

// geminiCallName is the first of names that names something, as Google
// takes a function's name (geminiFuncName), and unnamedTool when none
// does: Google turns a functionCall or functionResponse with no name
// away, and the whole request with it ("contents[2].parts[0].
// function_response.name: Name cannot be empty", #9765). Every
// functionCall and functionResponse magpie writes takes its name here.
func geminiCallName(names ...string) string {
	for _, n := range names {
		if n != "" {
			return geminiFuncName(n)
		}
	}
	return unnamedTool
}

// toolOfCall is a call's tool name without Gemini's namespace.
func toolOfCall(name string) string {
	for _, sep := range []string{":", "."} {
		if t, ok := strings.CutPrefix(name, geminiNamespace+sep); ok && t != "" {
			name = t
			break
		}
	}
	return strings.TrimPrefix(name, nameLead)
}

// maxHeld bounds a call written out as text: one that goes on longer is
// taken for text after all.
const maxHeld = 256 << 10

// againMost bounds what a reply has read of calls written out as text that
// turned out to be none. What follows such a one's start is read again, as
// it may hold one that is; past the bound it goes as text whole. Without
// one, a text of many calls begun and not ended was read to its end for
// each.
const againMost = 16 << 20

// text passes a text part on, making any call written out in it a call.
func (d *codeAssistDecoder) text(s string, emit func(Event)) {
	s = d.joined.add(d.held, "", s)
	look := d.look
	d.held, d.look = "", callLook{}
	say := func(t string) {
		if t != "" {
			emit(Event{Kind: KText, Text: t})
		}
	}
	for s != "" {
		i := strings.Index(s, callMarker)
		if i < 0 {
			// a tail that may be the start of the marker waits for the
			// next part
			k := len(callMarker) - 1
			for ; k > 0 && !strings.HasSuffix(s, callMarker[:k]); k-- {
			}
			say(s[:len(s)-k])
			d.held = s[len(s)-k:]
			return
		}
		say(s[:i])
		s = s[i:]
		name, args, n := textCall(s, &look)
		if n == 0 && len(s) < maxHeld { // not all here yet
			d.held, d.look = s, look
			return
		}
		read := look.at
		look = callLook{}
		switch {
		case n <= 0: // not a call
			if d.again += read; d.again <= againMost {
				read = len(callMarker)
			}
			say(s[:read])
			s = s[read:]
		default:
			d.tools = true
			emit(Event{Kind: KToolStart, ID: "call_" + newID(), Name: name})
			emit(Event{Kind: KToolArgs, Text: string(args)})
			s = s[n:]
		}
	}
}

// flush passes held text on as text: what comes next isn't more of it.
func (d *codeAssistDecoder) flush(emit func(Event)) {
	if d.held != "" {
		emit(Event{Kind: KText, Text: d.held})
		d.held = ""
	}
}

// ctrl46 quotes a string in the calls Gemini writes out as text.
const ctrl46 = "<ctrl46>"

// callLook is how far a call written out as text was read, so that one that
// isn't all here yet is read on from there with the next piece, and not from
// its start.
type callLook struct {
	at     int  // read up to here
	open   int  // where its arguments open, 0 while its name goes on
	depth  int  // the braces open at at
	quoted bool // at is inside <ctrl46> quotes
}

// textCall reads a call written out as text at the start of s,
// call:default_api:<tool>{<args>}: its tool, its arguments as JSON and its
// length; a length of 0 where s may yet be one and isn't all here, -1
// where it isn't one. l is how far s was read before, a new one for a text
// not looked at yet.
func textCall(s string, l *callLook) (string, json.RawMessage, int) {
	if l.open == 0 {
		l.at = max(l.at, len(callMarker))
		for l.at < len(s) && isIdent(s[l.at]) {
			l.at++
		}
		if l.at == len(s) {
			return "", nil, 0
		}
		if l.at == len(callMarker) || s[l.at] != '{' {
			return "", nil, -1
		}
		l.open = l.at
	}
	if !l.close(s) {
		return "", nil, 0
	}
	args, ok := textArgs(s[l.open+1 : l.at-1])
	if !ok {
		return "", nil, -1
	}
	return s[len(callMarker):l.open], args, l.at
}

func isIdent(c byte) bool {
	return c == '_' || c == '-' || c == '.' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// close reads on to just past the brace that closes the one at l.open, with
// braces inside <ctrl46> quotes left out; false where it isn't in s yet.
func (l *callLook) close(s string) bool {
	for l.at < len(s) {
		if l.quoted {
			k := strings.Index(s[l.at:], ctrl46)
			if k < 0 {
				// the quote's end may have begun
				l.at = max(l.at, len(s)-len(ctrl46)+1)
				return false
			}
			l.at, l.quoted = l.at+k+len(ctrl46), false
			continue
		}
		switch s[l.at] {
		case '<':
			rest := s[l.at:]
			if strings.HasPrefix(rest, ctrl46) {
				l.at, l.quoted = l.at+len(ctrl46), true
				continue
			}
			if strings.HasPrefix(ctrl46, rest) {
				return false // a quote that may have begun
			}
		case '{':
			l.depth++
		case '}':
			if l.depth--; l.depth == 0 {
				l.at++
				return true
			}
		}
		l.at++
	}
	return false
}

// textArgs makes a written-out call's arguments a JSON object. They come
// as JSON's own members or as key:value pairs, the value quoted with
// <ctrl46>, JSON, or bare text running to the next ",key:" or the end.
func textArgs(body string) (json.RawMessage, bool) {
	body = strings.TrimSpace(body)
	if body == "" {
		return json.RawMessage("{}"), true
	}
	if obj := "{" + body + "}"; json.Valid([]byte(obj)) {
		return json.RawMessage(obj), true
	}
	var b strings.Builder
	b.WriteByte('{')
	for first := true; body != ""; first = false {
		k := 0
		for k < len(body) && isIdent(body[k]) {
			k++
		}
		if k == 0 || k == len(body) || body[k] != ':' {
			return nil, false
		}
		key, _ := json.Marshal(body[:k])
		body = body[k+1:]
		var val []byte
		if rest, ok := strings.CutPrefix(body, ctrl46); ok {
			e := strings.Index(rest, ctrl46)
			if e < 0 {
				return nil, false
			}
			val, _ = json.Marshal(rest[:e])
			body = strings.TrimLeft(rest[e+len(ctrl46):], " ")
			if body != "" {
				if body[0] != ',' {
					return nil, false
				}
				body = strings.TrimLeft(body[1:], " ")
			}
		} else {
			e := nextKey(body)
			v := strings.TrimSpace(body[:e])
			if json.Valid([]byte(v)) {
				val = []byte(v)
			} else {
				val, _ = json.Marshal(v)
			}
			body = body[e:]
			if body != "" {
				body = strings.TrimLeft(body[1:], " ")
			}
		}
		if !first {
			b.WriteByte(',')
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(val)
	}
	b.WriteByte('}')
	return json.RawMessage(b.String()), true
}

// nextKey is where a bare value ends: at the "," of the next ",key:" outside
// brackets, or the end.
func nextKey(s string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		case ',':
			if depth != 0 {
				continue
			}
			k := i + 1
			for k < len(s) && s[k] == ' ' {
				k++
			}
			start := k
			for k < len(s) && isIdent(s[k]) {
				k++
			}
			if k > start && k < len(s) && s[k] == ':' {
				return i
			}
		}
	}
	return len(s)
}

type geminiChunk struct {
	Candidates []struct {
		Content struct {
			Parts []gPart `json:"parts"`
		} `json:"content"`
		FinishReason      string `json:"finishReason"`
		FinishMessage     string `json:"finishMessage"`
		GroundingMetadata *struct {
			WebSearchQueries []string `json:"webSearchQueries"`
			GroundingChunks  []struct {
				Web *struct {
					Title string `json:"title"`
					URI   string `json:"uri"`
				} `json:"web"`
			} `json:"groundingChunks"`
		} `json:"groundingMetadata"`
	} `json:"candidates"`
	UsageMetadata *struct {
		Prompt      int    `json:"promptTokenCount"`
		Candidates  int    `json:"candidatesTokenCount"`
		Thoughts    int    `json:"thoughtsTokenCount"`
		Cached      int    `json:"cachedContentTokenCount"`
		ServiceTier string `json:"serviceTier"`
	} `json:"usageMetadata"`
	ModelVersion string `json:"modelVersion"`
	ResponseID   string `json:"responseId"`
}

func stopFromGemini(s string) string {
	switch s {
	case "MAX_TOKENS":
		return "length"
	case "STOP", "FINISH_REASON_UNSPECIFIED", "OTHER":
		return "stop"
	case "MALFORMED_FUNCTION_CALL", "UNEXPECTED_TOOL_CALL":
		return "stop"
	}
	// SAFETY, RECITATION, BLOCKLIST, PROHIBITED_CONTENT, SPII, ...
	return "filter"
}

// antigravityRound is ask, a round of magpie's own search for p, told as
// the refusal it is when Antigravity turns the system prompt away: its 429
// or the reply's own error event gets the hint, and the attempt is marked
// so the account doesn't rest. Codex asks every turn with its web_search
// tool, which an Antigravity model is given magpie's search for, so its
// turns went this way and came back as the plain 429 that Codex retried to
// its limit (Jodiezzzzzz on X, 10-27).
func antigravityRound(w http.ResponseWriter, p provider.Provider, ask round) round {
	if accountAgent(p) != "antigravity" {
		return ask
	}
	return func(ctx context.Context, req *Request) (<-chan Event, int, string) {
		in, status, msg := ask(ctx, req)
		if in == nil {
			if status == http.StatusTooManyRequests && antigravityTurnedAway(p, req.System, msg) {
				markAntigravityTurnsAway(w, req.System)
				msg += " — " + antigravityHint(req.System)
			}
			return in, status, msg
		}
		out := make(chan Event, cap(in))
		go func() {
			defer close(out)
			defer brokeOn(ctx.Done(), "a reply of Antigravity's", out)
			for ev := range in {
				if ev.Kind == KError && markAntigravityRefused(w, p, req.System, ev.Text) {
					ev.Text += " — " + antigravityHint(req.System)
				}
				select {
				case out <- ev:
				case <-ctx.Done():
					// in's own reader stops sending once ctx is done
					return
				}
			}
		}()
		return out, status, msg
	}
}
