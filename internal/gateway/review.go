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
// request, the answer, waits on the review.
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

// reviewRedo opens what an answer the reviewer sent back failed with.
const reviewRedo = "the group's reviewer asked for another answer"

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
	case ReviewAgent, AdvisorAgent:
		return true
	}
	return ownAsked(r)
}

// reviewLeast is the fewest tool results a turn's answer comes after for
// it to be reviewed: an answer to a question, or one after a look or two,
// goes as it comes, streamed. Switchyard's gate_min_tool_results, at the 3
// it benchmarked best with.
const reviewLeast = 3

// reviewMost is the most tokens of the conversation a reviewer is shown:
// its task and its latest work, the middle left out (reviewCut), as
// Switchyard's transcript_max_chars keeps it. Past that a review costs
// more than a weak member's answer is worth reading for.
const reviewMost = 100_000

// reviewedTurns keeps, for each conversation of a group (ruleKey), the
// turn whose answer was reviewed: a turn is reviewed once, and the rest of
// one whose answer the reviewer sent back goes to the reviewer first, as a
// turn moved up stays on the strong member.
var reviewedTurns = struct {
	sync.Mutex
	m map[string]reviewedTurn
}{m: map[string]reviewedTurn{}}

type reviewedTurn struct {
	turn int
	redo bool
	at   time.Time
}

// reviewedLife is how long a reviewed turn is kept after its last
// request: a conversation left that long begins its next turn afresh.
const reviewedLife = 2 * time.Hour

// reviewedOf is key's turn as kept, and keeps it for another reviewedLife.
func reviewedOf(key string, turn int, now time.Time) (reviewedTurn, bool) {
	reviewedTurns.Lock()
	defer reviewedTurns.Unlock()
	t, ok := reviewedTurns.m[key]
	if !ok || t.turn != turn || now.Sub(t.at) > reviewedLife {
		return reviewedTurn{}, false
	}
	t.at = now
	reviewedTurns.m[key] = t
	return t, true
}

// redone says whether key's turn had its answer sent back.
func redone(key string, turn int, now time.Time) bool {
	t, ok := reviewedOf(key, turn, now)
	return ok && t.redo
}

// reviewedIn says whether key's turn had an answer reviewed already.
func reviewedIn(key string, turn int, now time.Time) bool {
	_, ok := reviewedOf(key, turn, now)
	return ok
}

// noteReviewed keeps that key's turn had its answer reviewed, and sent
// back (redo).
func noteReviewed(key string, turn int, redo bool, now time.Time) {
	reviewedTurns.Lock()
	defer reviewedTurns.Unlock()
	for k, t := range reviewedTurns.m {
		if now.Sub(t.at) > reviewedLife {
			delete(reviewedTurns.m, k)
		}
	}
	if t, ok := reviewedTurns.m[key]; ok && t.turn == turn && t.redo {
		redo = true // a sent-back turn stays sent back
	}
	reviewedTurns.m[key] = reviewedTurn{turn: turn, redo: redo, at: now}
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

// reviewFor is the request the reviewer is asked: the conversation as the
// agent sent it, cut to about most tokens (reviewCut), the answer after
// it, and the ask (consultFor).
func reviewFor(q *Request, answer string, most int) *Request {
	return reviewCut(consultFor(q, []Part{{Kind: Text, Text: answer}}, reviewerAsk, reviewMaxTokens), most)
}

// reviewCutNote stands where reviewCut left the middle of a conversation
// out. It goes to a vendor, so it names nobody.
const reviewCutNote = "[The middle of this conversation is left out here.]"

// reviewCut is c, a review to ask, with its conversation cut to about
// most tokens (estimate) in the middle: its head, the messages before the
// first answer, where agents put the task, and as many of its latest
// messages as fit, from an answer on, so every tool result kept has its
// call. The last answer and the ask are kept whatever they take; a note
// says where the middle was. c as it is when it fits, or nothing can go.
func reviewCut(c *Request, most int) *Request {
	total := estimate(c)
	if most <= 0 || total <= most {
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

// review asks the group's reviewer, model, whether answer answers q, shown
// about most tokens of its conversation (reviewRoom). It fails open: an
// error lets the answer go.
func (s *Server) review(ctx context.Context, q *Request, answer, model string, most int) (redo bool, why string, err error) {
	ctx, cancel := context.WithTimeout(ctx, reviewWait)
	defer cancel()
	began := time.Now()
	body := buildAnthropic(reviewFor(q, answer, most), model)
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
		log.Printf("review: asking %s failed in %s, the answer goes as it is: %s", model, time.Since(began).Round(time.Millisecond), logSafe(err.Error()))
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
