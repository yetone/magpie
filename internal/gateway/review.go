package gateway

// A group's review of its final answers (provider.Group.Review), an
// Advisor Gate as Switchyard calls it: a group of weak models names one
// stronger member to read each answer another member ends its turn with
// before the agent has it. A reply that calls no tool is held whole
// (holdWriter.review), shown to the reviewer with the conversation, and
// one the reviewer judges wrong or unfinished fails as reviewRedo: the
// reviewer's candidates are asked next, nobody rests, and the rest of the
// turn goes to the reviewer first (reviewedTurns). A reply that calls a tool
// goes on as it comes from its first call, so only the turn's last
// request, the answer, waits on the review. A turn of reviewStall steps
// is checked once for a stall: its next reply is held whole whatever it
// is, and one the reviewer finds stuck is taken by the reviewer.
//
// The review fails open: a reviewer that can't be asked, or answers
// neither APPROVE nor REDO, lets the answer through as it would have gone.
//
// What a review costs is bounded as Switchyard bounds its gate's: only a
// turn of work is reviewed, one whose answer comes after reviewLeast tool
// results, and a turn once (reviewedIn); the conversation the reviewer
// reads is cut in the middle to reviewMost tokens, or to what its window
// takes (reviewRoom, reviewCut).

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// ReviewAgent is the User-Agent of the reviews magpie asks a group's
// reviewer for.
const ReviewAgent = "magpie-review/1"

// reviewRedo opens what an answer the reviewer sent back failed with, and
// reviewStuck a step of work it found stuck (stallFor).
const (
	reviewRedo  = "the group's reviewer asked for another answer"
	reviewStuck = "the group's reviewer found the work stuck"
)

// reviewerAsk is what the reviewer is asked after the conversation and the
// answer. It goes to a vendor, so it names nobody.
const reviewerAsk = "Before the assistant's last answer above goes to the user, review it. Judge only whether it answers the user's latest request correctly and completely: wrong facts or code, work it says is done that isn't, or parts of the request left out. Reply with a single line: APPROVE if it does, or REDO: followed by what is wrong, in one or two sentences. Do not call tools and do not rewrite the answer."

// reviewMaxTokens is the longest verdict the reviewer is asked for.
const reviewMaxTokens = 1024

// reviewWait is how long an answer waits on its review before it goes as
// it is.
var reviewWait = 2 * time.Minute

// reviews says whether a group's answers in proto can be reviewed: the
// held reply is read back (conversationOutput) in the protocols it reads.
func reviews(from provider.Protocol) bool {
	return from == provider.Anthropic || from == provider.Chat || from == provider.Responses
}

// ownReview tells magpie's own asks, which no group reviews: a review, an
// advisor's, a classifier's.
func ownReview(r *http.Request) bool {
	switch r.UserAgent() {
	case ReviewAgent, AdvisorAgent, ActionCheckAgent:
		return true
	}
	return ownAsked(r)
}

// reviewLeast is the fewest tool results a turn's answer comes after for
// it to be reviewed: an answer to a question, or one after a look or two,
// goes as it comes, streamed. Switchyard's gate_min_tool_results, at the 3
// it benchmarked best with.
const reviewLeast = 3

// reviewStall is how many steps (turnRounds) a turn's work takes before the
// reviewer checks it once for a stall: its next reply is held whole, tool
// calls and all, and the reviewer reads it as the next step (stallFor). A
// weak member going round in circles never reaches an answer to review.
// Switchyard's gate_stall_turns, at the 30 it benchmarked best with.
const reviewStall = 30

// reviewMost is the most tokens of the conversation a reviewer is shown:
// its task and its latest work, the middle left out (reviewCut), as
// Switchyard's transcript_max_chars keeps it. Past that a review costs
// more than a weak member's answer is worth reading for.
const reviewMost = 100_000

// reviewedTurns keeps, for each conversation of a group (ruleKey), the
// turn the reviewer read: a turn's answer is reviewed once, its work is
// checked for a stall once (reviewStall), and the rest of one the
// reviewer sent back goes to the reviewer first, as a turn moved up stays
// on the strong member.
var reviewedTurns = struct {
	sync.Mutex
	m map[string]reviewedTurn
}{m: map[string]reviewedTurn{}}

type reviewedTurn struct {
	turn int
	// open is what the turn began with (turnOpening): a conversation the
	// agent compacted counts its turns afresh, and its turn of the same
	// number is another one
	open   string
	answer bool // an answer of it was reviewed
	stall  bool // its work was checked for a stall
	redo   bool // the reviewer sent an answer or a step of it back
	at     time.Time
}

// What the reviewer read of a turn (noteReviewed).
const (
	reviewedAnswer = "answer"
	reviewedStall  = "stall"
)

// reviewedLife is how long a reviewed turn is kept after its last
// request: a conversation left that long begins its next turn afresh.
const reviewedLife = 2 * time.Hour

// reviewedOf is key's turn as kept, and keeps it for another reviewedLife;
// the zero reviewedTurn for one the reviewer read nothing of.
func reviewedOf(key string, turn int, open string, now time.Time) reviewedTurn {
	reviewedTurns.Lock()
	defer reviewedTurns.Unlock()
	t, ok := reviewedTurns.m[key]
	if !ok || t.turn != turn || t.open != open || now.Sub(t.at) > reviewedLife {
		return reviewedTurn{}
	}
	t.at = now
	reviewedTurns.m[key] = t
	return t
}

// noteReviewed keeps that the reviewer read key's turn's answer, or
// checked its work for a stall (what), and whether it sent it back (redo).
func noteReviewed(key string, turn int, open, what string, redo bool, now time.Time) {
	reviewedTurns.Lock()
	defer reviewedTurns.Unlock()
	for k, t := range reviewedTurns.m {
		if now.Sub(t.at) > reviewedLife {
			delete(reviewedTurns.m, k)
		}
	}
	t, ok := reviewedTurns.m[key]
	if !ok || t.turn != turn || t.open != open {
		t = reviewedTurn{turn: turn, open: open}
	}
	switch what {
	case reviewedAnswer:
		t.answer = true
	case reviewedStall:
		t.stall = true
	}
	t.redo = t.redo || redo // a sent-back turn stays sent back
	t.at = now
	reviewedTurns.m[key] = t
}

// turnOpening tells req's turn, begun at at (turnBegun), from another of
// the same number: a hash of what the user said as it began (userSaid),
// or of its images when they said only those. An agent that compacts the
// conversation numbers its turns from one again; the words that began
// the turn stay as they were while it goes on.
func turnOpening(req *Request, at turnAt) string {
	if at.msg >= len(req.Messages) {
		return ""
	}
	m := req.Messages[at.msg]
	if at.part < len(m.Parts) {
		m.Parts = m.Parts[at.part:]
	}
	h := sha256.New()
	if said := userSaid(m); said != "" {
		h.Write([]byte(said))
	} else {
		for _, p := range m.Parts {
			if p.Kind == Image || p.Kind == File {
				h.Write([]byte(p.URL))
				h.Write([]byte(p.Data))
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:12])
}

// turnResults is how many tool results req's turn, begun at at
// (turnBegun), has had so far.
func turnResults(req *Request, at turnAt) int {
	n := 0
	for i := at.msg; i < len(req.Messages); i++ {
		for j, p := range req.Messages[i].Parts {
			if p.Kind == ToolResult && (i > at.msg || j >= at.part) {
				n++
			}
		}
	}
	return n
}

// turnRounds is how many replies the assistant has given in req's turn,
// begun at at, so far: the steps of its work.
func turnRounds(req *Request, at turnAt) int {
	n := 0
	for i := at.msg + 1; i < len(req.Messages); i++ {
		if req.Messages[i].Role == "assistant" {
			n++
		}
	}
	return n
}

// reviewerFirst puts the candidates of the group's member reviewer ahead
// of cs[from:], in their order, the others after them in theirs.
func reviewerFirst(cs []candidate, from int, reviewer string) []candidate {
	out := append([]candidate(nil), cs[:from]...)
	for _, c := range cs[from:] {
		if c.member == reviewer {
			out = append(out, c)
		}
	}
	for _, c := range cs[from:] {
		if c.member != reviewer {
			out = append(out, c)
		}
	}
	return out
}

// reviewsAfter says whether the reply of cs[i] is held for review: the
// group has a reviewer, cs[i] isn't of it, and one of its candidates is
// left to answer instead.
func reviewsAfter(cs []candidate, i int, reviewer string) bool {
	if reviewer == "" || cs[i].member == reviewer {
		return false
	}
	for _, c := range cs[i+1:] {
		if c.member == reviewer {
			return true
		}
	}
	return false
}

// finalAnswer reads a held reply in proto: its words, when it is an
// answer that ends the turn, whole, with no tool called.
func finalAnswer(proto provider.Protocol, held []byte) (string, bool) {
	parts, cut := conversationOutput(proto, held)
	if cut {
		return "", false
	}
	var text strings.Builder
	for _, p := range parts {
		switch p.Kind {
		case "tool_use":
			return "", false
		case "text":
			text.WriteString(p.Text)
		}
	}
	said := strings.TrimSpace(text.String())
	return said, said != ""
}

// stepMost is how many runes of a held step the reviewer is shown, each
// of its texts and calls (stepOf), and stepCallMost each call's arguments.
const (
	stepMost     = 8000
	stepCallMost = 1500
)

// stepOf reads a held reply in proto as a step of the turn's work: its
// words, and each tool it calls with what it gives it, one line each, cut
// to stepMost. false when it is cut short or says nothing.
func stepOf(proto provider.Protocol, held []byte) (string, bool) {
	parts, cut := conversationOutput(proto, held)
	if cut {
		return "", false
	}
	var b strings.Builder
	for _, p := range parts {
		switch p.Kind {
		case "text":
			if t := strings.TrimSpace(p.Text); t != "" {
				b.WriteString(cutMiddle(t, stepMost/2, stepMost/2))
				b.WriteString("\n")
			}
		case "tool_use":
			fmt.Fprintf(&b, "[calls %s: %s]\n", cmp.Or(p.Name, "a tool"), cutMiddle(strings.TrimSpace(p.Text), stepCallMost/2, stepCallMost/2))
		}
	}
	step := strings.TrimSpace(b.String())
	return cutMiddle(step, stepMost/2, stepMost/2), step != ""
}

// stallAsk is what the reviewer is asked of a turn's next step after the
// conversation. It goes to a vendor, so it names nobody.
const stallAsk = "The assistant has taken many steps on the user's latest request above. Its next step is below. Judge only whether the work is still making progress toward what the user asked, or is stuck: repeating the same calls, going round in circles, or drifting away from the request. Reply with a single line: APPROVE if it is making progress, or REDO: followed by what is going wrong, in one or two sentences. Do not call tools and do not take the step yourself.\n\n<next_step>\n%s\n</next_step>"

// stallFor is the request the reviewer is asked to check a turn's work
// for a stall: the conversation as the agent sent it, cut to about most
// tokens (reviewCut), and the step it would take next in the ask.
func stallFor(q *Request, step string, most int) *Request {
	return reviewCut(consultFor(q, nil, fmt.Sprintf(stallAsk, step), reviewMaxTokens), most, false)
}

// reviewFor is the request the reviewer is asked: the conversation as the
// agent sent it, cut to about most tokens (reviewCut), the answer after
// it, and the ask (consultFor).
func reviewFor(q *Request, answer string, most int) *Request {
	return reviewCut(consultFor(q, []Part{{Kind: Text, Text: answer}}, reviewerAsk, reviewMaxTokens), most, true)
}

// reviewCutNote stands where reviewCut left the middle of a conversation
// out. It goes to a vendor, so it names nobody.
const reviewCutNote = "[The middle of this conversation is left out here.]"

// reviewCut is c, a review to ask, with its conversation cut to about
// most tokens (estimate) in the middle: its head, the messages before the
// first answer, where agents put the task, and as many of its latest
// messages as fit, from an answer on, so every tool result kept has its
// call. No part of it takes more than a quarter of most (reviewParts): a
// file read whole beside the answer leaves room for the rest. The ask,
// and the answer under review (answer: the last assistant message), are
// kept whatever they take; a note says where the middle was. c as it is
// when it fits, or nothing can go.
func reviewCut(c *Request, most int, answer bool) *Request {
	if most <= 0 || estimate(c) <= most {
		return c
	}
	c = reviewParts(c, max(most/4, 1), answer)
	total := estimate(c)
	if total <= most {
		return c
	}
	msgs := c.Messages
	head := 0
	for head < len(msgs) && msgs[head].Role != "assistant" {
		head++
	}
	last := -1 // the last answer: the one under review
	for i := len(msgs) - 1; i >= head; i-- {
		if msgs[i].Role == "assistant" {
			last = i
			break
		}
	}
	if head == 0 || last <= head {
		return c
	}
	size := func(ms []Message) int { return estimate(&Request{Messages: ms}) }
	room := most - (total - size(msgs)) - size(msgs[:head]) - tokensOf(reviewCutNote)
	from := last
	for i := last - 1; i > head; i-- {
		if msgs[i].Role != "assistant" {
			continue
		}
		if size(msgs[i:]) > room {
			break
		}
		from = i
	}
	out := *c
	out.Messages = make([]Message, 0, head+len(msgs)-from)
	out.Messages = append(out.Messages, msgs[:head]...)
	end := &out.Messages[head-1]
	end.Parts = append(slices.Clone(end.Parts), Part{Kind: Text, Text: reviewCutNote})
	out.Messages = append(out.Messages, msgs[from:]...)
	return &out
}

// reviewPartNote stands where reviewParts left the middle of a part out.
// It goes to a vendor, so it names nobody.
const reviewPartNote = "\n[…]\n"

// reviewParts is c with each of its texts, tool results and calls' inputs
// cut in the middle to about per tokens, but the ask (the last part) and,
// when answer, the answer under review (the last assistant message). c's
// own messages and parts are left as they were.
func reviewParts(c *Request, per int, answer bool) *Request {
	keep := -1
	if answer {
		for i := len(c.Messages) - 1; i >= 0; i-- {
			if c.Messages[i].Role == "assistant" {
				keep = i
				break
			}
		}
	}
	shorten := func(text string) (string, bool) {
		n := tokensOf(text)
		if n <= per {
			return text, false
		}
		r := []rune(text)
		k := max(len(r)*per/n-len(reviewPartNote), 2)
		return string(r[:k/2]) + reviewPartNote + string(r[len(r)-(k-k/2):]), true
	}
	var msgs []Message
	for i, m := range c.Messages {
		if i == keep {
			continue
		}
		for j, p := range m.Parts {
			if i == len(c.Messages)-1 && j == len(m.Parts)-1 {
				break // the ask
			}
			cut := p
			changed := false
			switch p.Kind {
			case Text, ToolResult, Thinking:
				cut.Text, changed = shorten(p.Text)
			case ToolCall:
				if t, ok := shorten(string(p.Args)); ok {
					// still an object: a call's input is one
					cut.Args, _ = json.Marshal(map[string]string{"input": t})
					changed = true
				}
			}
			if !changed {
				continue
			}
			if msgs == nil {
				msgs = slices.Clone(c.Messages)
			}
			if &msgs[i].Parts[0] == &c.Messages[i].Parts[0] {
				msgs[i].Parts = slices.Clone(m.Parts)
			}
			msgs[i].Parts[j] = cut
		}
	}
	if msgs == nil {
		return c
	}
	out := *c
	out.Messages = msgs
	return &out
}

// reviewRoom is the most tokens of a conversation the group's reviewer is
// shown: reviewMost, or less when the least window of its candidates is
// known, with room for its verdict and for an estimate (len/4) that
// counts a CJK character as less than the token it is.
func reviewRoom(cs []candidate, reviewer string) int {
	window := 0
	for _, c := range cs {
		if c.member != reviewer {
			continue
		}
		if n := contextOf(c.p, c.model); n > 0 && (window == 0 || n < window) {
			window = n
		}
	}
	if window == 0 {
		return reviewMost
	}
	return max(min(reviewMost, window*6/10-reviewMaxTokens), 1)
}

// reviewVerdict reads the reviewer's reply: redo, and why, when it sent the
// answer back. Anything but a REDO lets the answer go.
func reviewVerdict(said string) (redo bool, why string) {
	for _, ln := range strings.Split(said, "\n") {
		ln = strings.TrimSpace(strings.Trim(strings.TrimSpace(ln), "*`#>_"))
		if ln == "" {
			continue
		}
		up := strings.ToUpper(ln)
		if !strings.HasPrefix(up, "REDO") {
			return false, ""
		}
		why = strings.TrimSpace(strings.TrimLeft(ln[len("REDO"):], " :：-—*`_"))
		return true, cmp.Or(why, "no reason given")
	}
	return false, ""
}

// review asks the group's reviewer, model, the review c (reviewFor,
// stallFor). It fails open: an error lets the reply go.
func (s *Server) review(req *http.Request, c *Request, model string) (redo bool, why string, err error) {
	ctx, cancel := context.WithTimeout(withAdviseFor(req.Context(), req.Header), reviewWait)
	defer cancel()
	began := time.Now()
	body := buildAnthropic(c, model)
	r, err := http.NewRequestWithContext(ownAsk(ctx), http.MethodPost, "http://magpie/v1/messages", nil)
	if err != nil {
		return false, "", err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", ReviewAgent)
	w := httptest.NewRecorder()
	s.serve(w, r, provider.Anthropic, body)
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code >= 300 {
		err = fmt.Errorf("%s: %d %s", model, w.Code, provider.APIError(w.Body.Bytes(), http.StatusText(w.Code)))
		log.Printf("review: asking %s failed in %s, the reply goes as it is: %s", model, time.Since(began).Round(time.Millisecond), logWords(logSafe(err.Error())))
		return false, "", err
	}
	var said bytes.Buffer
	for _, b := range out.Content {
		if b.Type == "text" {
			said.WriteString(b.Text)
		}
	}
	redo, why = reviewVerdict(said.String())
	return redo, why, nil
}

// callBegins says one server-sent event of a reply begins a call of one
// of the agent's tools, in any protocol a group's answers are reviewed
// in: Anthropic's tool_use block, a Chat delta's tool_calls, a Responses
// item the agent runs. A tool the vendor runs itself (its web search,
// server_tool_use) is no call of the agent's.
func callBegins(ev []byte) bool {
	if !bodyHas(ev, "tool") && !bodyHas(ev, "_call") {
		return false
	}
	var data []byte
	for _, ln := range bytes.Split(ev, []byte("\n")) {
		if ln = bytes.TrimRight(ln, "\r"); bytes.HasPrefix(ln, []byte("data:")) {
			data = append(data, bytes.TrimSpace(ln[5:])...)
		}
	}
	var v struct {
		Type         string `json:"type"`
		ContentBlock struct {
			Type string `json:"type"`
		} `json:"content_block"`
		Item struct {
			Type string `json:"type"`
		} `json:"item"`
		Choices []struct {
			Delta struct {
				ToolCalls    []json.RawMessage `json:"tool_calls"`
				FunctionCall json.RawMessage   `json:"function_call"`
			} `json:"delta"`
		} `json:"choices"`
	}
	if json.Unmarshal(data, &v) != nil {
		return false
	}
	switch v.Type {
	case "content_block_start":
		return v.ContentBlock.Type == "tool_use"
	case "response.output_item.added":
		switch v.Item.Type {
		case "function_call", "custom_tool_call", "local_shell_call", "shell_call", "apply_patch_call", "computer_call":
			return true
		}
		return false
	}
	for _, c := range v.Choices {
		if len(c.Delta.ToolCalls) > 0 || len(c.Delta.FunctionCall) > 0 && string(c.Delta.FunctionCall) != "null" {
			return true
		}
	}
	return false
}
