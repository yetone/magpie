package gateway

// A group's review of its final answers (provider.Group.Review), an
// Advisor Gate as Switchyard calls it: a group of weak models names one
// stronger member to read each answer another member ends its turn with
// before the agent has it. A reply that calls no tool is held whole
// (holdWriter.review), shown to the reviewer with the conversation, and
// one the reviewer judges wrong or unfinished fails as reviewRedo: the
// reviewer's candidates are asked next, nobody rests, and the rest of the
// turn goes to the reviewer first (redoneTurns). A reply that calls a tool
// goes on as it comes from its first call, so only the turn's last
// request, the answer, waits on the review.
//
// The review fails open: a reviewer that can't be asked, or answers
// neither APPROVE nor REDO, lets the answer through as it would have gone.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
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

// redoneTurns keeps, for each conversation of a group (ruleKey), the turn
// whose answer the reviewer sent back: the rest of that turn goes to the
// reviewer first, as a turn moved up stays on the strong member.
var redoneTurns = struct {
	sync.Mutex
	m map[string]redoneTurn
}{m: map[string]redoneTurn{}}

type redoneTurn struct {
	turn int
	at   time.Time
}

// redoneLife is how long a sent-back turn is kept after its last
// request: a conversation left that long begins its next turn afresh.
const redoneLife = 2 * time.Hour

// redone says whether key's turn had its answer sent back, and keeps it
// for another redoneLife.
func redone(key string, turn int, now time.Time) bool {
	redoneTurns.Lock()
	defer redoneTurns.Unlock()
	t, ok := redoneTurns.m[key]
	if !ok || t.turn != turn || now.Sub(t.at) > redoneLife {
		return false
	}
	t.at = now
	redoneTurns.m[key] = t
	return true
}

// noteRedone keeps that key's turn had its answer sent back.
func noteRedone(key string, turn int, now time.Time) {
	redoneTurns.Lock()
	defer redoneTurns.Unlock()
	for k, t := range redoneTurns.m {
		if now.Sub(t.at) > redoneLife {
			delete(redoneTurns.m, k)
		}
	}
	redoneTurns.m[key] = redoneTurn{turn: turn, at: now}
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
// agent sent it, the answer after it, and the ask (consultFor).
func reviewFor(q *Request, answer string) *Request {
	return consultFor(q, []Part{{Kind: Text, Text: answer}}, reviewerAsk, reviewMaxTokens)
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

// review asks the group's reviewer, model, whether answer answers q. It
// fails open: an error lets the answer go.
func (s *Server) review(ctx context.Context, q *Request, answer, model string) (redo bool, why string, err error) {
	ctx, cancel := context.WithTimeout(ctx, reviewWait)
	defer cancel()
	began := time.Now()
	body := buildAnthropic(reviewFor(q, answer), model)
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
