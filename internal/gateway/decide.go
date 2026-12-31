package gateway

// A group whose classifier is a decision provider's model (Jev, from
// TypeSafe) asks it in one call, as a user's turn begins, what the
// classifier model would be asked — which of the rules' intents the
// message is — and, for a group with Effort "auto", how hard the turn is
// to think about. Jev answers each with how likely every option was
// rather than with words: an intent it isn't sure of counts as none, and
// the effort is the level the likelihoods weigh out to. The turn's
// requests then ask their model for that effort, where the agent asked
// for reasoning at all.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// jevSure is how confident Jev must be of an intent for it to count, a
// group setting its own (provider.Group.IntentSure). Confidence runs from
// 0, every option as likely, to 1, one certain, as System One gives it
// (provider.Confidence), read from the answer's probabilities wherever it
// has them (sureOf).
const jevSure = 0.4

// sureOf is how sure an answer is of its choice on jevSure's scale: from
// the probability it gave each option where it gave two or more, else the
// confidence it said. A decision model's own confidence field is
// calibrated its own way: Cloudflare's clef-flash says 0.2866 of a
// 提醒我明天下午三点给 Dora 打电话 it put at about 0.68 (@VersunPan on X),
// where the same model run in MLX-Serve says its top probability, and Jev
// says the top over an even spread. Its probabilities say the same thing on
// every one, and an even spread of them is still 0.
func sureOf(confidence float64, ps map[string]any) float64 {
	n := 0
	for _, v := range ps {
		if _, ok := v.(float64); ok {
			n++
		}
	}
	if n < 2 {
		return confidence
	}
	return provider.Confidence(ps)
}

// noIntent is the option Jev picks for a message that is none of the
// intents.
const noIntent = "none of these"

// jevLevels are the efforts Jev chooses among, with what each is for,
// lowest first.
var jevLevels = []struct{ effort, what string }{
	{"low", "Little to think about: a greeting, a question answered from what is already known, a mechanical or one-line change, running a command"},
	{"medium", "Some thought: an ordinary bug fix or a small feature in code already understood"},
	{"high", "Careful thought: a change across several files, a bug whose cause is not known yet, a design choice with trade-offs"},
	{"xhigh", "Deep thought: a subtle bug (concurrency, performance, security), an architecture or algorithm to design, a long multi-step plan"},
}

// levelWork is how much work a request is, least first: what a level of
// intents is told to be for (levelsOf), as Jev rated each level.
var levelWork = []string{
	"little work: a question, an explanation, a one-line or mechanical change, a command to run",
	"some work: an ordinary bug fix or a small feature in code already understood",
	"much work: a change across several files, a bug whose cause is not known yet, a design choice",
	"the most work: a new program, app or game, an architecture, a long multi-step plan",
}

// levelsOf is what each of intents, levels of one scale, is for: each of
// levelWork goes to the level Jev rated nearest it (scores, 0 to 3), so
// that two levels share them all. Told only their names, Jev was torn
// over short messages: 写个纸牌游戏 came out 复杂任务 at 0.62, too unsure
// to hold, and after a 简单任务 turn 简单任务 at 0.57, so it stayed there;
// told this, 复杂任务 at 0.99 either way.
func levelsOf(intents []string, scores []float64) map[string]string {
	if len(intents) < 2 || len(scores) != len(intents) {
		return nil
	}
	order := make([]int, len(intents))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return scores[order[a]] < scores[order[b]] })
	owns := make([][]string, len(intents))
	for w, what := range levelWork {
		near := 0
		for i := range intents {
			if math.Abs(scores[i]-float64(w)) < math.Abs(scores[near]-float64(w)) {
				near = i
			}
		}
		owns[near] = append(owns[near], what)
	}
	out := map[string]string{}
	for pos, i := range order {
		at := fmt.Sprintf("Level %d of %d, lowest first", pos+1, len(intents))
		switch pos {
		case 0:
			at = "The lowest level"
		case len(intents) - 1:
			at = "The highest level"
		}
		if len(owns[i]) > 0 {
			at += ": " + strings.Join(owns[i], "; ")
		}
		out[intents[i]] = at
	}
	return out
}

// jevBody is the System One request asking which of intents text is
// (when there are any) and, when effort, how hard it is. What was said of
// the turn before (prev) is in the state: a message that only carries on
// from it is of its kind and wants its reasoning. What was said in it
// (prev.User, prev.Reply) is there too, for a short follow-up. work is what each
// intent is for when they are levels (levelsOf), nil when not known.
func jevBody(model string, intents []string, work map[string]string, prev before, effort bool, text string) []byte {
	qs := map[string]any{}
	if len(intents) > 0 {
		// Kinds may be topics, which a message can be none of, or levels
		// (how hard or big a request is), which every message has one
		// of. Jev takes "none of these" over any level for a greeting,
		// and without it puts a poem in some topic, sure of it; so it is
		// asked both ways, and whether the kinds are levels (jevLevelled)
		// says which answer counts (readJev).
		criteria := map[string]any{noIntent: "The message is none of the other kinds"}
		levels := map[string]any{}
		for _, in := range intents {
			criteria[in], levels[in] = nil, nil
			if w, ok := work[in]; ok {
				levels[in] = w
			}
		}
		redo := ""
		if k := redoKind(intents, prev); k != "" {
			redo = " A `message` that says `previous_assistant_reply` was wrong, didn't work or missed what was asked, or asks again for something already asked, is \"" + k + "\", even when it is short."
		}
		qs["intent"] = map[string]any{"type": "choice", "instructions": intentAsk(prev) + redo, "criteria": criteria}
		// One kind is no scale, and a choice of one option is no question:
		// Clef turns it away, failing the whole call
		if len(intents) > 1 {
			qs["level"] = map[string]any{"type": "choice", "instructions": levelAsk(prev, work != nil) + redo, "criteria": levels}
		}

	}
	if effort {
		levels := make([]string, len(jevLevels))
		for i, l := range jevLevels {
			levels[i] = l.what
		}
		qs["effort"] = map[string]any{
			"type":         "score",
			"instructions": effortAsk(prev),
			"criteria":     levels,
		}
	}
	b, _ := json.Marshal(map[string]any{
		"model":     model,
		"state":     jevState(prev, effort, text),
		"questions": qs,
	})
	return b
}

// jevState is what Jev is told of the turn: the message, what it said of
// the turn before, and what was said in it (turnBefore), each only when
// there is one. A short follow-up (继续, fix that) said alone came out
// the hardest kind (@HirotaNagai on X).
func jevState(prev before, effort bool, text string) map[string]string {
	st := map[string]string{"message": text}
	if prev.Intent != "" {
		st["previous_message_kind"] = prev.Intent
	}
	if effort && prev.Effort != "" {
		st["previous_message_reasoning"] = prev.Effort
	}
	if prev.Task != "" {
		st["opening_task"] = prev.Task
	}
	if prev.User != "" {
		st["previous_user_message"] = prev.User
	}
	if prev.Reply != "" {
		st["previous_assistant_reply"] = prev.Reply
	}
	if prev.Tools != "" {
		st["recent_tool_results"] = prev.Tools
	}
	if prev.Images > 0 {
		st["message_images"] = strconv.Itoa(prev.Images) // how many, never the images
	}
	return st
}

// intentAsk is what Jev is asked of the kinds: magpie's question, or the
// group's own instructions (before.Prompt) and which kind the message is
// by them.
func intentAsk(prev before) string {
	q := "The `message` is what a user asked an AI assistant. Which kind of request fits it best?"
	if p := strings.TrimSpace(prev.Prompt); p != "" {
		q = p + "\n\nBy these instructions, which kind is the `message`?"
	}
	if prev.Intent != "" {
		q += " A message that only carries on from the user's message before it (go on, yes, do it, fix that) is of `previous_message_kind`; one that asks for something of its own is of the kind that fits it."
	}
	return q + priorAsk(prev)
}

// priorAsk is what Jev is asked to make of what came before the message,
// naming only the state's keys that are there.
func priorAsk(prev before) string {
	var keys []string
	if prev.Task != "" {
		keys = append(keys, "`opening_task` (the user's first message in the conversation, the task it began with)")
	}
	if prev.User != "" {
		keys = append(keys, "`previous_user_message` (the user's message before it)")
	}
	if prev.Reply != "" {
		keys = append(keys, "`previous_assistant_reply` (the assistant's last reply before it)")
	}
	if prev.Tools != "" {
		keys = append(keys, "`recent_tool_results` (the assistant's latest tool calls, each with what it gave back)")
	}
	// the images themselves are never sent, only how many
	img := ""
	if prev.Images > 0 {
		img = " `message_images` is how many images the `message` comes with, which are not shown."
	}
	if len(keys) == 0 {
		return img
	}
	list := keys[0]
	if n := len(keys); n > 1 {
		list = strings.Join(keys[:n-1], ", ") + " and " + keys[n-1]
	}
	return " " + list + " are context only: judge the `message`, and when it is short or vague (go on, yes, fix that, 继续) judge the work it asks for in that context." + img
}

// levelAsk is intentAsk for levels, which, told what each is for, are
// judged by the work asked for.
func levelAsk(prev before, work bool) string {
	q := intentAsk(prev)
	if work && strings.TrimSpace(prev.Prompt) == "" { // the group's own words judge in place of magpie's
		q += " The kinds are levels of how much work a request is: judge the work the message asks for, not how short it is — a few words can ask for a whole program."
	}
	return q
}

func effortAsk(prev before) string {
	q := "How much reasoning does an AI assistant need to handle the `message` well?"
	if prev.Effort != "" {
		q += " A message that only carries on from the user's message before it (go on, yes, do it) needs what that one did, `previous_message_reasoning` (low, medium, high or xhigh)."
	}
	return q + priorAsk(prev)
}

// readJev is the verdict in a System One reply to jevBody, the answer
// without "none of these" counting when the intents are levels. The sure
// an intent needs is the group's own (rulesOf applies it): Jev's likeliest
// intent is kept as it said it (Said), and the intents' own answer as Said
// with Topic marking it a topic — a message may be none of those — rather
// than a level every message is at, whose torn pick holds (the level half
// below). Whether an intent came of it is decided where the group's own
// sure is known, so the answer still tells why it went as it did.
func readJev(b []byte, intents []string, levels bool, prev before, effort bool) (verdict, error) {
	var out struct {
		Model   string `json:"model"`
		Answers map[string]struct {
			Type          string         `json:"type"`
			Choice        string         `json:"choice"`
			Score         float64        `json:"score"`
			Confidence    float64        `json:"confidence"`
			Probabilities map[string]any `json:"probabilities"`
		} `json:"answers"`
		Usage struct {
			Input  int `json:"input_tokens"`
			Output int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := decodeJSON(b, &out); err != nil {
		return verdict{}, answerError{fmt.Errorf("not a System One answer")}
	}
	// a question the model declined (OpenAI's Decisions API answers it
	// {"type":"refusal"}), or answered in no shape of the question's, is
	// no answer: never "none of these" or the lowest effort, which its
	// empty choice and zero score would read as
	declined := map[string]string{}
	for k, a := range out.Answers {
		switch {
		case a.Type == "refusal":
			declined[k] = "declined to say"
			delete(out.Answers, k)
		case k != "effort" && (a.Type != "" && a.Type != "choice" || a.Choice == ""),
			k == "effort" && a.Type != "" && a.Type != "score":
			declined[k] = fmt.Sprintf("answered a %q, not saying", a.Type)
			delete(out.Answers, k)
		}
	}
	// what was asked and not answered is said, never read as an answer
	// (zyh6036 on X: with gpt-6-luna on OpenAI's Decisions API, turns
	// went to the group's first member, the route saying only that the
	// classifier said none, while the effort it did answer came back)
	why := func(k string) string {
		if w, ok := declined[k]; ok {
			return w
		}
		return "didn't say"
	}
	q := "intent"
	if levels {
		q = "level"
	}
	_, said := out.Answers[q]
	_, rated := out.Answers["effort"]
	switch kinds := len(intents) > 0; {
	case kinds && !said && (!effort || !rated):
		e := fmt.Errorf("%s %s which kind the message is", modelOr(out.Model), why(q))
		if effort {
			e = fmt.Errorf("%s %s which kind the message is, or %s how hard the turn is", modelOr(out.Model), why(q), why("effort"))
		}
		return verdict{}, answerError{e}
	case !kinds && effort && !rated:
		return verdict{}, answerError{fmt.Errorf("%s %s how hard the turn is", modelOr(out.Model), why("effort"))}
	}
	var v verdict
	if a, ok := out.Answers["intent"]; ok && len(intents) > 0 && !levels {
		v.Sure = sureOf(a.Confidence, a.Probabilities)
		v.Said = a.Choice // as it said it, no intent come of it or not (#4598)
		v.Topic = true
		if a.Choice != noIntent {
			v.Intent = intentNamed(intents, a.Choice)
		}
	}
	if a, ok := out.Answers["level"]; ok && len(intents) > 0 && levels {
		// every message is at one of them, however unsure Jev is: when it
		// is torn, the conversation stays at the level of the turn before
		// (继续，再加一个基准测试 after a 复杂任务 came out 0.54 to 0.46),
		// and a turn with none before takes the likelier
		v.Sure = sureOf(a.Confidence, a.Probabilities)
		v.Said = a.Choice
		v.Intent = intentNamed(intents, a.Choice)
		if was := intentNamed(intents, prev.Intent); v.Sure < jevSure && was != "" {
			v.Intent = was
		}
	}
	if a, ok := out.Answers["effort"]; ok {
		i := int(math.Round(a.Score))
		i = max(0, min(i, len(jevLevels)-1))
		v.Effort, v.Score = jevLevels[i].effort, a.Score
	}
	switch {
	case len(intents) > 0 && !said:
		// the effort it rated holds; no intent came of the turn, and why
		return v, intentFailed{fmt.Errorf("%s %s which kind the message is", modelOr(out.Model), why(q))}
	case effort && !rated:
		// the intent holds; the turn reasons as the agent asked
		return v, effortFailed{fmt.Errorf("%s %s how hard the turn is", modelOr(out.Model), why("effort"))}
	}
	return v, nil
}

// modelOr is the model an answer names, or "the decision model" when it
// names none.
func modelOr(m string) string {
	if m == "" {
		return "the decision model"
	}
	return m
}

// sureNeeded is how sure a group asks its classifier to be of an intent:
// the group's own (IntentSure), or 0.4 as groups have always asked.
func sureNeeded(g provider.Group) float64 {
	if g.IntentSure != nil {
		return *g.IntentSure
	}
	return jevSure
}

// intentOf v is the intent of v's answer at the group's own sure
// (sureNeeded): a topic answer counts once Jev is sure enough of it —
// "none of these", said or picked, never being an intent — while a level
// is the level it said, every message being at one. A topic answer unsure
// at the group's sure is no intent.
func intentOf(v verdict, g provider.Group) string {
	if !v.Topic {
		return v.Intent
	}
	if v.Sure < sureNeeded(g) || v.Said == noIntent || v.Intent == "" {
		return ""
	}
	return v.Intent
}

// intentNamed is the one of intents named, or "".
func intentNamed(intents []string, name string) string {
	for _, in := range intents {
		if in == name {
			return in
		}
	}
	return ""
}

// levelled is what Jev said of each set of intents: whether they are
// levels every message is at, and what each is for (jevLevelled). It
// holds as long as the intents do.
var levelled = struct {
	sync.Mutex
	m map[string]levelling
}{m: map[string]levelling{}}

type levelling struct {
	levels bool
	work   map[string]string // levelsOf; nil when Jev didn't rate them
}

// jevLevelled asks Jev whether intents are levels of one scale — how hard
// or big a request is — rather than topics a message may be none of, and
// in the same call how much work a request at each is, once for each set
// of them.
func (s *Server) jevLevelled(ctx context.Context, p provider.Provider, model string, intents []string) (levelling, error) {
	key := model + "\x00" + strings.ToLower(strings.Join(intents, "\x00"))
	levelled.Lock()
	l, ok := levelled.m[key]
	levelled.Unlock()
	if ok {
		return l, nil
	}
	qs := map[string]any{"levels": map[string]any{"type": "noul",
		"instructions": "Are these `kinds` levels of one scale that every request to an AI assistant is at, such as how hard, how big or how urgent it is — rather than topics or tasks that a request may be none of?"}}
	for i := range intents {
		qs[fmt.Sprintf("work%d", i)] = map[string]any{"type": "score",
			"instructions": fmt.Sprintf("Taking `kinds` as levels of one scale for requests to an AI assistant, how much work is a request at the level `kinds[%d]`?", i),
			"criteria":     levelWork}
	}
	body, _ := json.Marshal(map[string]any{"model": model, "state": map[string]any{"kinds": intents}, "questions": qs})
	b, err := s.systemOne(ctx, p, model, body)
	if err != nil {
		return levelling{}, err
	}
	var out struct {
		Model   string `json:"model"`
		Answers map[string]struct {
			Type  string   `json:"type"`
			Noul  *float64 `json:"noul"`
			Score *float64 `json:"score"`
		} `json:"answers"`
	}
	if decodeJSON(b, &out) != nil {
		return levelling{}, answerError{fmt.Errorf("not a System One answer")}
	}
	if a := out.Answers["levels"]; a.Noul == nil {
		// said as the turn's own questions are (readJev): the turn wasn't
		// asked, as it is asked knowing whether its kinds are levels
		why := "didn't say"
		if a.Type == "refusal" {
			why = "declined to say"
		}
		return levelling{}, answerError{fmt.Errorf("%s %s whether the group's kinds are levels of one scale, asked before the turn's own questions", modelOr(out.Model), why)}
	}
	l.levels = *out.Answers["levels"].Noul >= 0.5
	if l.levels {
		scores := make([]float64, 0, len(intents))
		for i := range intents {
			if a := out.Answers[fmt.Sprintf("work%d", i)]; a.Score != nil {
				scores = append(scores, *a.Score)
			}
		}
		l.work = levelsOf(intents, scores)
	}
	levelled.Lock()
	levelled.m[key] = l
	levelled.Unlock()
	return l, nil
}

// errNoAnswer is a System One call the classifier's wait cut off; askJev
// says which provider and how long it was given.
var errNoAnswer = errors.New("no answer in the classifier's wait")

// askJev asks a decision provider's model through its System One API,
// within ctx: the classifier's wait, which is wait long, that every try
// of askDecideTries shares.
func (s *Server) askJev(ctx context.Context, wait time.Duration, p provider.Provider, model string, intents []string, prev before, effort bool, text string) (v verdict, err error) {
	defer func() {
		// only a call cut off by the wait is reworded: a refusal or an
		// answer read as the wait ran out keeps its own type, which
		// askDecideTries rests the account by
		if errors.Is(err, errNoAnswer) {
			err = fmt.Errorf("%s gave no answer in %s", p.Name, wait)
		}
	}()
	if model == "" {
		model = p.Jev()
	}
	// what Jev reads goes masked unless Jev is itself where the user set
	// requests to go unmasked: a group whose every member skips redaction
	// hands rules the body as the agent wrote it (unredactedRoute), and a
	// remote Jev is none of those members
	if !p.SkipsRedaction() {
		var err error
		if text, prev.Task, prev.User, prev.Reply, prev.Tools, err = maskedState(ctx, text, prev.Task, prev.User, prev.Reply, prev.Tools); err != nil {
			return verdict{}, err // fails closed: never sent unmasked
		}
	}
	var l levelling
	if len(intents) > 1 { // one kind is a topic: a message may be none of it
		var err error
		if l, err = s.jevLevelled(ctx, p, model, intents); err != nil {
			return verdict{}, err
		}
	}
	b, err := s.systemOne(ctx, p, model, jevBody(model, intents, l.work, prev, effort, text))
	if err != nil {
		return verdict{}, err
	}
	return readJev(b, intents, l.levels, prev, effort)
}

// maskedState masks what Jev is told of a turn, each as maskedText does:
// the message, the turn before, and the latest tool calls with what they
// gave back (a command's token, a printed .env).
func maskedState(ctx context.Context, text, task, user, reply, tools string) (string, string, string, string, string, error) {
	out := [5]string{text, task, user, reply, tools}
	var all maskHits
	for i, v := range out {
		if v == "" {
			continue
		}
		_, m, h, err := maskTextHits(ctx, v)
		if err != nil {
			return "", "", "", "", "", err
		}
		out[i] = m
		all.add(h)
	}
	noteMasked(nil, "decide", all, strings.Join(out[:], "\n"), 0, "", "")
	noteRulesAlone(nil, all)
	return out[0], out[1], out[2], out[3], out[4], nil
}

// systemOne posts body to p's System One API and returns the answer,
// counting it in the usage as magpie's own. A gateway serving Jev is asked
// and answers in its own way (decideAsk, decideAnswer). With the request
// archive on it keeps the call as it keeps one a client sent (wangb on
// Discord: 请求存档开启, 但是 systemone 的请求没有记录下来), its usage row
// naming it. Each call is on the Routing page and in Recent calls too
// (keepDecide), as a chat classifier's call is.
func (s *Server) systemOne(ctx context.Context, p provider.Provider, model string, body []byte) ([]byte, error) {
	start := time.Now()
	d, err := s.postDecideSent(ctx, p, model, body)
	status, b, header := d.status, d.answer, d.header
	rec := usage.Record{Time: start, Agent: usage.AgentOf(RouterAgent), Kind: "routing", Provider: p.ID, Host: p.Where(), Model: model, Requested: model,
		ProviderAccount: accountOf(p), Status: status}
	if p.Account == nil && p.Key != "" {
		rec.ProviderKeyID, rec.ProviderKeyName = provider.KeyID(p.Key), p.KeyName
	}
	// a call that failed is the classifier's record too, with why: the
	// turn's route says the classifier couldn't, and Recent calls shows
	// the call it made (zyh6036 on X: OpenAI's Decisions API turning
	// gpt-6-luna's calls away left no record of them anywhere)
	var out error
	switch {
	case err != nil && ctx.Err() != nil:
		rec.Status, rec.Error, out = http.StatusGatewayTimeout, errNoAnswer.Error(), errNoAnswer
	case err != nil:
		rec.Status, rec.Error, out = http.StatusBadGateway, err.Error(), err
	case status >= 300:
		rec.Error = p.MaskError(provider.APIError(b, fmt.Sprintf("%d %s", status, http.StatusText(status))))
		out = decideRefused{errors.New(nameOnce(p, rec.Error)), status, header, b}
	default:
		var use struct {
			Model string `json:"model"` // the one that answered, when the reply says
			Usage struct {
				Input  int `json:"input_tokens"`
				Output int `json:"output_tokens"`
			} `json:"usage"`
		}
		_ = decodeJSON(b, &use)
		rec.Served, rec.Input, rec.Output = use.Model, use.Usage.Input, use.Usage.Output
	}
	rec.Millis = time.Since(start).Milliseconds()
	s.keepDecide(ctx, p, &rec, d)
	budget.Append(keptRow(rec))
	if out != nil {
		return nil, out
	}
	return b, nil
}

// decideSeat carries the key or account askDecideTries asks a decision
// model on to systemOne, for the Routing page to name it (keepDecide).
type decideSeat struct{}

// keepDecide puts a classifier's call to a decision model, rec its usage
// row as systemOne made it, on the Routing page and in Recent calls, as
// a chat classifier's call is (it goes through serve, Kind "routing"),
// and with the request archive on keeps its exchange there; the row gets
// the route and the archive's name. zyh6036 on X: with gpt-6-luna on
// OpenAI's Decisions API, the tray's list and the Routing page never
// showed the classifier's calls, which a chat model's showed every turn.
func (s *Server) keepDecide(ctx context.Context, p provider.Provider, rec *usage.Record, d decided) {
	c, ok := ctx.Value(decideSeat{}).(candidate)
	if !ok {
		c = candidate{p: p, model: rec.Model, rest: p.ID}
	}
	seat := weighed(c, p, weighing{}, false, provider.Chat)
	model := p.ID + "/" + rec.Model
	rt := Route{Time: rec.Time, Agent: rec.Agent, Kind: "routing", Model: model, Provider: p.ID, Order: []Weighed{seat},
		Tries: []Try{{ID: seat.ID, Model: rec.Model, Start: rec.Time, Done: true, Status: rec.Status, Millis: rec.Millis, Error: rec.Error, Served: rec.Served}}}
	rt.CallerKey, rt.CallerKeyName = callerKeyOf(ctx)
	tr := s.trace.begin(rt)
	rec.RouteID = tr.ID
	call := Call{Route: tr.ID, Time: rec.Time, From: provider.Chat, To: provider.Chat, Model: model, Provider: p.ID,
		Agent: rec.Agent, Kind: "routing", Status: rec.Status, Millis: rec.Millis, Error: rec.Error,
		Usage: Usage{Input: rec.Input, Output: rec.Output}, refused: d.off}
	if d.sent != nil {
		rec.Archive = archiveOwn(call, d.sent, d.body, d.status, d.header, d.answer)
		call.Archive = rec.Archive
		call.RequestBody, call.RequestTruncated = captureRequestBody(d.body)
		call.ResponseBody, call.ResponseTruncated = captureRequestBody(d.answer)
	}
	s.record(call)
	s.trace.update(tr, func(r *Route) {
		r.Done, r.Status, r.Error, r.Millis, r.Archive = true, rec.Status, rec.Error, rec.Millis, rec.Archive
		r.Served, r.Tokens, r.Output = rec.Served, rec.Input+rec.Output, rec.Output
	})
}

// decided is a decision call as it went and came back: the request magpie
// sent and its body (in the provider's own shape), for the request archive,
// and the answer's status, body and headers.
type decided struct {
	// off: the model is one the user disabled, so nothing was sent
	// (Call.refused)
	off    bool
	sent   *http.Request
	body   []byte
	status int
	answer []byte
	header http.Header
}

// postDecideSent posts body to p's System One API as model (DecideAsk),
// and turns its answer back into Jev's shape when the provider answers in
// another one. DecideURL and Sign errors are as they are; a transport
// error is named with p. The request it sent is there once one was.
func (s *Server) postDecideSent(ctx context.Context, p provider.Provider, model string, body []byte) (decided, error) {
	// the headers the user gave the decision model
	ctx = provider.WithModel(ctx, p.ID, model)
	// every decision call goes through here — System One, a group rule's
	// classifier, a decision group's members: a model the user disabled
	// (#1867) is never asked
	if msg, off := modelOff(p, model, p.ID+"/"+model); off {
		return decided{off: true}, errors.New(msg)
	}
	// Bailian's decision model named by its preview id, as an account or
	// a routing group saved before 12-15 names it, is asked as the id
	// Bailian's doc gives (hoky on X: decision-model-preview had 404)
	if sent := p.DecideModelSent(model); sent != model {
		// the id it goes as is held to the user's disabled list too: a
		// pattern for decision-model holds back a request naming the
		// preview id
		if msg, off := modelOff(p, sent, p.ID+"/"+sent); off {
			return decided{off: true}, errors.New(msg)
		}
		model, body = sent, withModel(body, sent)
	}
	ctx = s.metered(p.Via(ctx), p, "") // counted against its MaxRPM (rpm.go)
	u, err := p.DecideModelURL(ctx, model)
	if err != nil {
		return decided{}, err
	}
	via := p.DecideVia()
	// a key the vendor turns away (Google's option ids of at most 128
	// characters) goes renamed, and its answer comes back under it
	body, names := provider.DecideAskNamed(via, model, body)
	// a Mistral Vibe key's ask billed to its Vibe month (mistral_vibe.go)
	body = p.VibeAttributed(ctx, u, body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return decided{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", RouterAgent)
	if p.IsRemoteMagpie() {
		req.Header.Set("User-Agent", "magpie/"+Version)
		passOnCaller(ctx, req)
		if err := passOnHold(ctx, req, p); err != nil {
			return decided{}, err
		}
	}
	p.DecideHeaders(req.Header)
	if via == provider.ViaVercelEval {
		// what the AI SDK's gateway provider sends with an evaluation
		req.Header.Set("ai-gateway-protocol-version", "0.0.1")
		req.Header.Set("ai-gateway-auth-method", "api-key")
		req.Header.Set("ai-model-id", model)
		req.Header.Set("ai-evaluation-model-specification-version", "4")
	}
	if err := p.Sign(ctx, req, p.DecideProtocol(), body); err != nil {
		return decided{}, err
	}
	res, err := p.Do(s.client, req)
	if err != nil {
		return decided{sent: req, body: body}, fmt.Errorf("%s: %v", p.Name, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	status, b := provider.DecideResult(via, model, res.StatusCode, b)
	if status < 300 {
		b = names.Answer(b)
	}
	return decided{sent: req, body: body, status: status, answer: b, header: res.Header}, nil
}

// maxSystemOneBody is the most a System One request may be; larger is 413
// rather than a truncated body parsed as not a System One request. A
// Clef's request may carry up to four embedded images, 13 MiB in all
// (ARNO on Discord: clef模型是支持图像输入的).
const maxSystemOneBody = 16 << 20

// serveSystemOne is magpie's own System One API. The model's prefix names
// the Jev provider (gptload-jev/jev-latest); the rest is what that provider
// is asked, at its /v1/systemone. The call is a route of its own, as a
// conversation is: the Routing view and the day's jsonl would otherwise
// never see Jev, which answers no /v1/chat/completions.
func (s *Server) serveSystemOne(w http.ResponseWriter, r *http.Request) {
	body, ok := s.readRequestBody(w, r, provider.Chat, maxSystemOneBody)
	if !ok {
		return
	}
	s.serveSystemOneBody(w, r, body)
}

// serveSystemOneBody answers a System One request read: from
// /v1/systemone, or one /v1/decisions was translated to
// (decisions_systemone.go).
func (s *Server) serveSystemOneBody(w http.ResponseWriter, r *http.Request, body []byte) {
	var q struct {
		Model string `json:"model"`
	}
	if decodeJSON(body, &q) != nil {
		writeError(w, provider.Chat, http.StatusBadRequest, "not a System One request")
		return
	}
	// a decision model the user disabled (#1867), or a group of them all
	// disabled, is refused as a chat model is
	if refuseOff(w, r, provider.Chat, q.Model) {
		return
	}
	// a routing group of decision models: each of them in turn
	// (decide_group.go)
	if g, ms, ok, status, err := decisionGroupOf(q.Model); err != nil {
		if !decideTold(r, q.Model) {
			writeError(w, provider.Chat, http.StatusNotFound, unknownModel(r, q.Model, ""))
			return
		}
		msg := err.Error()
		if name, off := disabledGroupOf(q.Model); off {
			msg = groupSwitchedOff(r, name, q.Model)
		}
		writeError(w, provider.Chat, status, msg)
		return
	} else if ok {
		s.serveDecisionGroup(w, r, body, q.Model, g, ms)
		return
	}
	p, model, err := provider.RouteDecider(q.Model)
	if err != nil {
		// no decision model by that name, but one OpenAI's Decisions
		// API serves: asked there, the request and its answer
		// translated (decisions_systemone.go)
		// a model its plugin marks without saying decide on its
		// provider (#10344): told so, not sent to the Decisions API
		if msg := pluginDecideUnsaid(q.Model); msg != "" && decideTold(r, q.Model) {
			writeError(w, provider.Chat, http.StatusBadRequest, msg)
			return
		}
		if st := provider.DecideRouteStatus(err); st == http.StatusNotFound && s.systemOneByDecisions(w, r, body, q.Model) {
			return
		}
		if !decideTold(r, q.Model) {
			writeError(w, provider.Chat, http.StatusNotFound, unknownModel(r, q.Model, ""))
			return
		}
		writeError(w, provider.Chat, provider.DecideRouteStatus(err), err.Error())
		return
	}
	body = withModel(body, model)
	start := time.Now()
	asked := q.Model
	if asked == "" {
		asked = p.ID + "/" + model
	}
	if msg, off := modelOff(p, model, asked); off {
		writeError(w, provider.Chat, http.StatusForbidden, toldOff(r, asked, msg))
		return
	}
	// a gateway key held to some models (#882) is refused another; a
	// decision model is a model, and System One asks one directly
	if keyWho, held := keyHolds(r); held && !modelAllowed(keyWho, p, model) {
		st, msg := keyModelRefusal(w, keyWho, p.ID+"/"+model)
		if st == http.StatusForbidden && asked != p.ID+"/"+model {
			msg = keyModelError(keyWho, asked) // as asked: where magpie found it is not the key's to learn
		}
		writeError(w, provider.Chat, st, msg)
		return
	}
	body = heldBody(r, p, provider.Chat, model, body)
	// audio goes only to a model that reads it (#7790): any other is
	// told so, never asked the question without what it was about
	if audio, msg := systemOneAudio(body); msg != "" {
		writeError(w, provider.Chat, http.StatusBadRequest, msg)
		return
	} else if audio && !(systemOneTarget{p, model}).takesAudio() {
		writeError(w, provider.Chat, http.StatusBadRequest, noAudioError(asked))
		return
	}
	// its keys or accounts in its routing's order, each asked until one
	// answers (decideKeys): one out of quota rests, and the next takes the
	// request (fflake33 on Discord). One the user set not to serve the
	// model is never asked; with every one so, the request is refused
	cs, pl := s.decideKeys(p, model)
	barred := len(cs) == 0 && slices.ContainsFunc(pl.left, func(w Weighed) bool { return w.Barred }) && !slices.ContainsFunc(pl.left, func(w Weighed) bool { return !w.Barred && !w.StandIn })
	// and held to some accounts (#905): the decision model's provider must
	// have one the key may use and that is let serve the model, the call
	// spend landing on it as any's, and only those are asked
	if accWho, accHeld := accountHolds(r); accHeld {
		if !accountServes(accWho, p, model) || barred {
			writeError(w, provider.Chat, http.StatusForbidden, keyAccountsError(accWho, asked))
			return
		}
		var held bool
		if cs, pl, held = allowedCandidates(accWho, cs, pl, nil); len(cs) == 0 && held {
			writeError(w, provider.Chat, http.StatusForbidden, keyAccountsError(accWho, asked))
			return
		}
	}
	if barred {
		writeError(w, provider.Chat, http.StatusForbidden, barredError(asked, pl.left))
		return
	}
	cs = probeOne(cs) // of those resting, only the one back soonest (#1799)
	if len(cs) == 0 {
		writeError(w, provider.Chat, http.StatusServiceUnavailable, fmt.Sprintf("no key or account of %s may be asked %s now", p.Name, model))
		return
	}
	s.serveDecideTries(w, r, body, asked, start, cs, pl, nil)
}

// withEffort asks a request, in the client's own API, for reasoning at
// effort, in place of what the agent asked. Only a request that asked for
// reasoning is changed: one that didn't (a session title) stays without.
func withEffort(proto provider.Protocol, body []byte, effort string) []byte {
	var v struct {
		ReasoningEffort string `json:"reasoning_effort"`
		Reasoning       *struct {
			Effort string `json:"effort"`
		} `json:"reasoning"`
		Thinking *struct {
			Type string `json:"type"`
		} `json:"thinking"`
		OutputConfig map[string]any `json:"output_config"`
		MaxTokens    int            `json:"max_tokens"`
	}
	if effort == "" || decodeJSON(body, &v) != nil {
		return body
	}
	switch proto {
	case provider.Chat:
		if e := bodyEffort(proto, body); e == "" || e == "none" {
			return body
		}
		return withChatEffort(body, effort)
	case provider.Responses:
		if v.Reasoning == nil || v.Reasoning.Effort == "" || v.Reasoning.Effort == "none" {
			return body
		}
		// the effort alone: the rest of reasoning goes as the agent sent
		// it — Codex's Responses Lite asks for context "all_turns", which
		// the ChatGPT backend wants with its X-OpenAI-Internal-Codex-
		// Responses-Lite header ("requires `reasoning.context` to be
		// `all_turns`", #534)
		return withBodyEffort(proto, body, effort)
	case provider.Anthropic:
		if v.Thinking == nil {
			return body
		}
		switch v.Thinking.Type {
		case "adaptive":
			oc := v.OutputConfig
			if oc == nil {
				oc = map[string]any{}
			}
			oc["effort"] = effort
			return withFields(withTurnEffortAs(body, effort), map[string]any{"output_config": oc})
		case "enabled":
			// the budget must leave room for the answer
			budget := budgetOf(effort)
			if v.MaxTokens > 0 {
				budget = min(budget, v.MaxTokens-1)
			}
			if budget < 1024 {
				return body
			}
			fields := map[string]any{"thinking": map[string]any{"type": "enabled", "budget_tokens": budget}}
			if oc := v.OutputConfig; oc != nil && oc["effort"] != nil {
				oc["effort"] = effort
				fields["output_config"] = oc
			} else if oc := levelBeside(body, v.OutputConfig, effort, budget); oc != nil {
				fields["output_config"] = oc
			}
			return withFields(withTurnEffortAs(body, effort), fields)
		}
	}
	return body
}

// requestEffort is the reasoning a request asks its model for, in its own
// API's words: reasoning_effort, reasoning.effort, or — for Anthropic, when
// it asks to think — output_config's effort or thinking's budget as the
// level it is nearest. "" when it asks for none.
func requestEffort(proto provider.Protocol, body []byte) string {
	if proto != provider.Anthropic {
		return bodyEffort(proto, body)
	}
	var v struct {
		Thinking *struct {
			Type   string `json:"type"`
			Budget int    `json:"budget_tokens"`
		} `json:"thinking"`
		OutputConfig struct {
			Effort string `json:"effort"`
		} `json:"output_config"`
	}
	if decodeJSON(body, &v) != nil || v.Thinking == nil || v.Thinking.Type != "enabled" && v.Thinking.Type != "adaptive" {
		return ""
	}
	if e := effortOf(v.OutputConfig.Effort); e != "" {
		return e
	}
	if e := turnEffort(body); e != "" {
		return e
	}
	return effortOfBudget(v.Thinking.Budget)
}

// outputConfigEffort is the effort an Anthropic request's output_config
// names, whatever it asks of thinking; "" when it names none. A request
// whose own output_config names none but carries the level of its turns
// (Claude Code's {role: "system"} message with an output_config, which a
// relay may keep when it drops the request's own) is asked at the last
// of them.
func outputConfigEffort(body []byte) string {
	// a body with no member of that name, in any case, names none: an
	// agent that asks no thinking and no effort (most of those on
	// Anthropic's protocol but Claude Code) had its whole conversation
	// decoded for it, for each of the two or three readers of the effort
	if !hasNameFold(body, "output_config") {
		return ""
	}
	var v struct {
		OutputConfig struct {
			Effort string `json:"effort"`
		} `json:"output_config"`
		Messages []struct {
			OutputConfig *struct {
				Effort string `json:"effort"`
			} `json:"output_config"`
		} `json:"messages"`
	}
	if decodeJSON(body, &v) != nil {
		return ""
	}
	if e := effortOf(v.OutputConfig.Effort); e != "" {
		return e
	}
	for i := len(v.Messages) - 1; i >= 0; i-- {
		if oc := v.Messages[i].OutputConfig; oc != nil {
			if e := effortOf(oc.Effort); e != "" {
				return e
			}
		}
	}
	return ""
}

// hasNameFold is whether body holds name, ASCII letters matched without
// case, as the decoder matches a member's name to a field. For a name
// with no k or s, whose Unicode folds (K, ſ) are other letters, that is
// every spelling the decoder takes but one escaped (\u0075 for u), which
// no client writes.
func hasNameFold(body []byte, name string) bool {
	// name's first byte that isn't a letter (output_config's _), found
	// fast, and the bytes around it compared: bytes.Contains of the name
	// alone took longer, stopping at each o of the conversation
	at := strings.IndexFunc(name, func(r rune) bool { return r|0x20 < 'a' || r|0x20 > 'z' })
	if at < 0 {
		for i := 0; i+len(name) <= len(body); i++ {
			if asciiFold(body[i:i+len(name)], name) {
				return true
			}
		}
		return false
	}
	c := name[at]
	for i := at; i < len(body); {
		j := bytes.IndexByte(body[i:], c)
		if j < 0 {
			return false
		}
		i += j
		if s := i - at; s >= 0 && s+len(name) <= len(body) && asciiFold(body[s:s+len(name)], name) {
			return true
		}
		i++
	}
	return false
}

// asciiFold is whether b is s with ASCII letters matched without case.
func asciiFold(b []byte, s string) bool {
	for i := range len(s) {
		x, y := b[i], s[i]
		if x == y {
			continue
		}
		if x|0x20 != y|0x20 || x|0x20 < 'a' || x|0x20 > 'z' {
			return false
		}
	}
	return true
}

// sentEffort is the reasoning a request goes to model at: what it asks
// for, fitted to the model's levels as it is fitted on the way out.
func sentEffort(proto provider.Protocol, body []byte, p provider.Provider, model string) string {
	e := requestEffort(proto, body)
	if e == "" {
		return ""
	}
	if proto == provider.Responses && responsesEffort(e) == "persistent" {
		// Codex's persistent by the API's word for it, as the account's
		// list names it (takesEffort) and the log shows it
		e = "persistent"
	}
	return fitFor(p, model, e)
}

// sentEffortIf is sentEffort for a model that goes out by the effort it
// is asked at, a relay's effort family (provider.SentIDAt): for any other
// the body is not read for it.
func sentEffortIf(p provider.Provider, model string, proto provider.Protocol, body []byte) string {
	if p.SentIDAt(model, "") == model {
		return ""
	}
	return sentEffort(proto, body, p, model)
}

// fitFor is the effort a request asking for want goes to model at, at p:
// the level of its own nearest (fitEffort), and for a model known to have
// none to pick from — a thinking switch alone, as Xiaomi's mimo-v2.6-flash
// has — no more than high, which it takes where it turns max away (#214).
// A model whose levels just aren't known is asked as the agent asked.
func fitFor(p provider.Provider, model, want string) string {
	levels := p.Efforts(model)
	if want == "persistent" && (p.HasPersistent(model) || len(levels) == 0 && provider.OffersPersistent(model)) {
		// GPT-6.3 Astra where it has it, or at a vendor whose levels
		// aren't known, asked as the agent asked, as any level is there
		// (persistentOn)
		return want
	}
	e := fitEffort(want, levels)
	if len(levels) == 0 && slices.Index(effortRank, e) > slices.Index(effortRank, "high") && p.Levelless(model) {
		return "high"
	}
	return e
}

// persistentOn is the effort a request fitted to persistent goes to model
// at, at p, on proto: the Responses API's "disabled", and on an API that
// has no way to say it (Chat Completions, Anthropic's Messages, Gemini's),
// the model's strongest level, max or the nearest below (fitFor).
func persistentOn(p provider.Provider, model string, proto provider.Protocol) string {
	if proto == provider.Responses {
		return "disabled"
	}
	return fitFor(p, model, "max")
}

// fitLevel is the level of the model's own nearest the one picked for it
// (fitEffort); one whose levels aren't known isn't asked for more than
// high, which every vendor with levels takes.
func fitLevel(want string, levels []string) string {
	level := fitEffort(want, levels)
	if len(levels) == 0 && level == "xhigh" {
		level = "high"
	}
	return level
}

// levelBeside is the output_config an Anthropic request asked to think at
// level with budget alone is sent with, naming level, when that budget
// reads back as another level: budgetOf gives xhigh and max the same
// 32000, so max went on as xhigh wherever the request was read back into a
// level (parseAnthropicRequest's effortOfBudget) — a Codex account's
// gpt-6-luna, which takes max, was sent xhigh for Memory's Max (xMopf7RF
// on X) — and a budget cut to fit max_tokens reads as less: a rule's
// xhigh under max_tokens 8192 went on as medium (#7389).
// output_config.effort is read before the budget. A Claude before
// adaptive thinking is sent the budget alone, as the searcher asks one
// (searchBody): that effort isn't its. nil when nothing is to be added;
// oc is the request's own output_config, kept beside it.
func levelBeside(body []byte, oc map[string]any, level string, budget int) map[string]any {
	if effortOfBudget(budget) == level {
		return nil
	}
	if model := topGet(body, "model").String(); !adaptiveOnly(model) {
		if _, _, claude := claudeVersionOf(model); claude {
			return nil
		}
	}
	if oc == nil {
		oc = map[string]any{}
	}
	oc["effort"] = level
	return oc
}

// withFixedEffort asks a request, in the client's own API, for reasoning
// at effort — that of a group's member fixed at it (#189) — whatever the
// agent asked: unlike withEffort, a request that asked for none is asked
// for it too, and "none" turns reasoning off.
func withFixedEffort(proto provider.Protocol, body []byte, effort string) []byte {
	if effort == "" {
		return body
	}
	switch proto {
	case provider.Chat:
		return withChatEffort(body, effort)
	case provider.Responses:
		var v struct {
			Reasoning map[string]any `json:"reasoning"`
		}
		if decodeJSON(body, &v) != nil {
			return body
		}
		if v.Reasoning == nil {
			v.Reasoning = map[string]any{}
		}
		v.Reasoning["effort"] = effort
		// and the agent's last change of effort mid-thread, which an
		// upstream reading the items would take over the top's
		return withEffortUpdated(withFields(body, map[string]any{"reasoning": v.Reasoning}), effort)
	case provider.Anthropic:
		var v struct {
			Thinking *struct {
				Type string `json:"type"`
			} `json:"thinking"`
			OutputConfig map[string]any `json:"output_config"`
			MaxTokens    int            `json:"max_tokens"`
		}
		if decodeJSON(body, &v) != nil {
			return body
		}
		if effort == "none" {
			return withFields(body, map[string]any{"thinking": map[string]any{"type": "disabled"}})
		}
		level := effortOf(effort) // in Anthropic's words: minimal is low
		if v.Thinking != nil && (v.Thinking.Type == "enabled" || v.Thinking.Type == "adaptive") {
			return withEffort(proto, body, level)
		}
		// the level asked in place of the agent's in every output_config
		// that names one: the request's own, read before the budget, and
		// its turns' (#7389: a side request's effort high went on at high
		// for a rule's low)
		body = withTurnEffortAs(body, level)
		oc := v.OutputConfig
		if oc != nil && oc["effort"] != nil {
			oc["effort"] = level
		} else {
			oc = nil
		}
		// asked to think, with room left for the answer
		budget := budgetOf(level)
		if v.MaxTokens > 0 {
			budget = min(budget, v.MaxTokens-1)
		}
		if budget < 1024 {
			// no room to think: the level still goes where the request
			// named one, and to a Claude that reads it without thinking
			// (claudeTakesEffort)
			if oc == nil && claudeTakesEffort(topGet(body, "model").String()) {
				oc = map[string]any{"effort": level}
			}
			if oc == nil {
				return body
			}
			return withFields(body, map[string]any{"output_config": oc})
		}
		fields := map[string]any{"thinking": map[string]any{"type": "enabled", "budget_tokens": budget}}
		if oc != nil {
			fields["output_config"] = oc
		} else if oc := levelBeside(body, v.OutputConfig, level, budget); oc != nil {
			fields["output_config"] = oc
		}
		return withFields(body, fields)
	case provider.Gemini:
		var v struct {
			Model string `json:"model"`
		}
		if decodeJSON(body, &v) != nil {
			return body
		}
		return withGeminiEffort(body, v.Model, effort)
	}
	return body
}

// agyLevelAsked is whether Antigravity CLI's own request names a thinking
// level: its /effort on a Google model it knows, or --effort at launch.
// That is the user's pick of the moment and beats the row's, which stands
// for the sessions that send only thinkingBudget -1.
func agyLevelAsked(agent string, proto provider.Protocol, body []byte) bool {
	if agent != "agy" || proto != provider.Gemini {
		return false
	}
	var v struct {
		GC *struct {
			TC *struct {
				Level string `json:"thinkingLevel"`
			} `json:"thinkingConfig"`
		} `json:"generationConfig"`
		GC2 *struct {
			TC *struct {
				Level string `json:"thinking_level"`
			} `json:"thinking_config"`
		} `json:"generation_config"`
	}
	if decodeJSON(body, &v) != nil {
		return false
	}
	if v.GC != nil && v.GC.TC != nil && strings.TrimSpace(v.GC.TC.Level) != "" {
		return true
	}
	return v.GC2 != nil && v.GC2.TC != nil && strings.TrimSpace(v.GC2.TC.Level) != ""
}

// withModelEffort is withFixedEffort for a request going to model: a
// Gemini request's thinkingConfig is the one model takes (withGeminiEffortFor),
// using efforts when the provider declares them before the static catalog.
func withModelEffort(proto provider.Protocol, body []byte, model, effort string, efforts []string) []byte {
	if proto == provider.Gemini && effort != "" {
		return withGeminiEffortFor(body, model, effort, efforts)
	}
	return withFixedEffort(proto, body, effort)
}

// withGeminiEffort asks a Gemini request's generationConfig.thinkingConfig
// for effort, as model takes it, keeping includeThoughts as asked: a
// Gemini 2.5 a budget in its range (vertexBudgets; it turns a level away),
// a Gemini 3 a level of low..high (none takes xhigh or max, and it can't
// stop thinking, so none is low; above high only where the model or catalog
// lists it, Gemini 4 Hydrogen's xhigh), a Gemini before 2.5 nothing, as it
// doesn't think. Another model (agy asking an OpenAI one on Gemini's API)
// is asked the level itself, which the translation reads, and none as a
// budget of 0. Antigravity CLI's own request sends thinkingBudget -1, or
// an upper-case level with --effort, which agy allows only per session.
func withGeminiEffort(body []byte, model, effort string) []byte {
	return withGeminiEffortFor(body, model, effort, nil)
}

func withGeminiEffortFor(body []byte, model, effort string, efforts []string) []byte {
	if effort == "" {
		return body
	}
	m := strings.ToLower(strings.TrimPrefix(model, "models/"))
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	if strings.HasPrefix(m, "gemini-1") || strings.HasPrefix(m, "gemini-2.0") {
		return body
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var top map[string]any
	if dec.Decode(&top) != nil {
		return body
	}
	gcKey, tcKey := "generationConfig", "thinkingConfig"
	if _, ok := top[gcKey]; !ok {
		if _, ok := top["generation_config"]; ok {
			gcKey = "generation_config"
		}
	}
	gc, _ := top[gcKey].(map[string]any)
	if gc == nil {
		gc = map[string]any{}
	}
	if _, ok := gc[tcKey]; !ok {
		if _, ok := gc["thinking_config"]; ok {
			tcKey = "thinking_config"
		}
	}
	old, _ := gc[tcKey].(map[string]any)
	include := old["includeThoughts"]
	if include == nil {
		include = old["include_thoughts"]
	}
	tc := map[string]any{}
	if include != nil {
		tc["includeThoughts"] = include
	}
	// the level as fitted to the model's own (a Gemini 3 Flash takes
	// minimal), in effortRank's words
	level := strings.ToLower(strings.TrimSpace(effort))
	if l := effortOf(level); l != "" && level != "none" && level != "minimal" {
		level = l
	}
	switch off, least, most, ok := vertexBudgets(m); {
	case ok && level == "none":
		// asked to think no more than it can help: thoughts aren't asked
		// for where thinking is off ("include_thoughts is only enabled
		// when thinking is enabled")
		tc = map[string]any{"thinkingBudget": off}
	case ok:
		tc["thinkingBudget"] = min(max(budgetOf(effortOf(level)), least), most)
	case strings.HasPrefix(m, "gemini-"):
		switch at := slices.Index(effortRank, level); {
		case level == "none" || at >= 0 && at < slices.Index(effortRank, "low"):
			if level != "minimal" {
				level = "low"
			}
		case at > slices.Index(effortRank, "high"):
			// above high only where the provider or catalog lists such a
			// level: Gemini 4 Hydrogen takes xhigh, every Gemini before it
			// high at most
			fit := "high"
			ls := efforts
			if len(ls) == 0 {
				ls = catalog.EffortsOf(m)
			}
			if len(ls) > 0 {
				if l := catalog.NearestEffort(level, ls); slices.Index(effortRank, l) > slices.Index(effortRank, "high") {
					fit = l
				}
			}
			level = fit
		}
		tc["thinkingLevel"] = level
	case level == "none":
		tc = map[string]any{"thinkingBudget": 0}
	default:
		tc["thinkingLevel"] = level
	}
	gc[tcKey] = tc
	return withFields(body, map[string]any{gcKey: gc})
}

// groupLevels are the reasoning levels the group offers for the member a
// candidate is of, where the user named them (Group.Levels, #295): the
// group's own, else those of the outermost group in it that names some.
// nil when none is named. A member given several levels of its own
// ("provider/model:low+high") is bounded by those instead. They bound what the candidate is asked for
// (withinLevels): the agent, a model's suffix or the turn's pick asking
// for a level the group doesn't offer is sent the nearest it does (#671).
func groupLevels(g provider.Group, ms []provider.Member, c *candidate) []string {
	if len(c.levels) > 0 {
		// the member's own (Member.Levels): the agent picked among the
		// group's, and this member is sent the nearest of those it was
		// given
		return c.levels
	}
	if len(g.Levels) > 0 {
		return g.Levels
	}
	for _, m := range ms {
		if m.Provider.ID != c.p.ID || m.Model != c.model || m.Effort != c.effort || !slices.Equal(m.Levels, c.levels) {
			continue
		}
		if i := slices.IndexFunc(m.Via, func(v provider.Group) bool { return len(v.Levels) > 0 }); i >= 0 {
			return m.Via[i].Levels
		}
	}
	return nil
}

// withinLevels is want, when levels offer it, else the level of levels
// nearest it (fitEffort). Codex's ultra is max with agents of its own, so
// a group that offers max offers it too.
func withinLevels(want string, levels []string) string {
	if want == "" || len(levels) == 0 || slices.Contains(levels, want) || want == "ultra" && slices.Contains(levels, "max") {
		return want
	}
	return fitEffort(want, levels)
}

// persistentFor is body with Codex's Persistent mode, which Codex sends as
// reasoning effort "disabled" (provider.PersistentEffort), asked of a
// member whose levels don't list it at its top level instead. A group
// offers the mode where a member has it (a ChatGPT account's
// gpt-6.3-astra), and a member of the same model elsewhere (Copilot's, a
// relay's) would be sent an effort no API of theirs takes. A member whose
// levels aren't known is asked high, as one is for any level
// (fitLevel). Any other effort goes as it is.
//
// bound are the levels the group offers the member where the user named
// them (groupLevels): Persistent is none of them, so every member, one
// that has it too, is sent the strongest of them at the level its model
// has nearest (zyh6036 on X: a group named low to high sent Codex's
// Persistent at max). The bound before it (withinLevels) doesn't see
// "disabled", the Responses word, as a level.
func persistentFor(proto provider.Protocol, body []byte, levels, bound []string) []byte {
	if proto != provider.Responses || len(bound) == 0 && slices.Contains(levels, provider.PersistentEffort) {
		return body
	}
	if e := agentEffort(proto, body); e != "disabled" && e != provider.PersistentEffort {
		return body
	}
	top := "high"
	own := slices.DeleteFunc(slices.Clone(levels), func(l string) bool { return l == "ultra" || l == provider.PersistentEffort })
	if len(own) > 0 {
		top = fitEffort("max", own)
	}
	if len(bound) > 0 {
		top = fitLevel(fitEffort(provider.PersistentEffort, bound), own)
	}
	return withEffort(proto, body, top)
}

// agentEffort is the reasoning level a request asks for in its own API's
// words: Chat's and Responses' as the agent named it (minimal and none
// kept), Anthropic's as requestEffort reads it. "" when it names none.
func agentEffort(proto provider.Protocol, body []byte) string {
	if proto == provider.Anthropic {
		return requestEffort(proto, body)
	}
	return strings.ToLower(strings.TrimSpace(bodyEffort(proto, body)))
}

// askedLevel is the reasoning level a request asks for (agentEffort),
// and "none" for an Anthropic one that turns thinking off: a member's
// EffortMaps may send it a level all the same.
func askedLevel(proto provider.Protocol, body []byte) string {
	if e := agentEffort(proto, body); e != "" || proto != provider.Anthropic {
		return e
	}
	var v struct {
		Thinking *struct {
			Type string `json:"type"`
		} `json:"thinking"`
	}
	if decodeJSON(body, &v) == nil && v.Thinking != nil && v.Thinking.Type == "disabled" {
		return "none"
	}
	return ""
}

// mappedLevel is the level a member's map sends in place of in, and
// whether it names one. Codex's ultra is max with agents of its own, so
// a map from max takes it too.
func mappedLevel(to map[string]string, in string) (string, bool) {
	if in == "" {
		return "", false
	}
	if l, ok := to[in]; ok {
		return l, true
	}
	if in == "ultra" {
		l, ok := to["max"]
		return l, ok
	}
	return "", false
}
