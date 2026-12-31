package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Semantic turn classifier for Dynamic routing groups: asks Jev / System One
// (in one single call with difficulty + task + escalate) or a fast chat model
// (one compact JSON response) at each new main turn, with 10m singleflight
// caching, 30s failure rest, maskedState privacy protection, and fail-open
// structural heuristics when the classifier cannot answer.

const (
	dynTaskQA           = "qa"
	dynTaskSimpleEdit   = "simple_edit"
	dynTaskCoding       = "coding"
	dynTaskDebug        = "debug"
	dynTaskArchitecture = "architecture"
	dynTaskRefactor     = "refactor"
	dynTaskGeneral      = "general"
)

var dynamicTaskCriteria = map[string]any{
	dynTaskQA:           "A quick question, explanation, lookup, or command to run",
	dynTaskSimpleEdit:   "A small, localized edit, typo/format fix, or simple tweak",
	dynTaskCoding:       "Writing a new function, feature, test, or ordinary code implementation",
	dynTaskDebug:        "Investigating a bug, error, crash, failing test, or unexpected behavior",
	dynTaskArchitecture: "Designing architecture, algorithms, multi-step plans, or hard trade-offs",
	dynTaskRefactor:     "Refactoring or modifying code cleanly across several files or modules",
	dynTaskGeneral:      "General writing, brainstorming, translation, or non-coding request",
}

var dynamicTaskOrder = []string{
	dynTaskQA, dynTaskSimpleEdit, dynTaskCoding, dynTaskDebug, dynTaskArchitecture, dynTaskRefactor, dynTaskGeneral,
}

type dynamicVerdict struct {
	Difficulty float64 // 0 (low) .. 3 (xhigh)
	Task       string  // one of dynamicTaskOrder
	Escalate   float64 // 0 .. 1: user expressing failure/dissatisfaction/rethink
	Via        string  // classifySystemOne / classifyChat / "heuristic"
	Model      string
	Ms         int
	Cached     bool
	Fallback   bool
	Error      string
}

type dynClassifyCall struct {
	done chan struct{}
	v    dynamicVerdict
	err  error
}

type dynClassifiedAs struct {
	v  dynamicVerdict
	at time.Time
}

var dynClassified = struct {
	sync.Mutex
	m        map[string]dynClassifiedAs
	inflight map[string]*dynClassifyCall
}{
	m:        map[string]dynClassifiedAs{},
	inflight: map[string]*dynClassifyCall{},
}

type dynamicPrevContext struct {
	Task        string
	Difficulty  float64
	LastOutcome string // "", "ok", "loop", "aborted", "error"
	Before      before
}

// dynamicAsker is the injectable classifier seam (tests override Server.askDynamic).
type dynamicAsker func(wait time.Duration, spare bool, who access.Identity, model string, prev dynamicPrevContext, text string) (dynamicVerdict, error)

// classifyDynamic asks g's configured classifiers in order for a turn's
// semantic difficulty, task class and escalation signal. It fails open to
// heuristicDynamicVerdict on any classifier outage so a user turn is never blocked.
func (s *Server) classifyDynamic(ctx context.Context, g provider.Group, ms []provider.Member, req *Request, prev dynamicPrevContext, text string, noAsk bool) dynamicVerdict {
	list := g.Classifiers()
	if noAsk || len(list) == 0 || strings.TrimSpace(text) == "" {
		v := heuristicDynamicVerdict(req, prev, text)
		if noAsk {
			v.Error = "classifier skipped on router internal call"
		} else if len(list) == 0 {
			v.Error = "the group has no classifier"
		} else {
			v.Error = "the message has no words to classify"
		}
		return v
	}

	caller, agent, own, _ := ownHold(ctx)
	deadline := time.Now().Add(classifyAllTimeout())
	asker := s.askDynamic
	if asker == nil {
		asker = s.askDynamicModel
	}

	var lastErr error
	for i, model := range list {
		left := time.Until(deadline)
		if left <= 0 {
			lastErr = waitSpent{fmt.Errorf("%s not asked: classifier wait spent", model)}
			break
		}
		held := classifierHeld(g, ms, model)
		who := access.Identity{
			Accounts: caller.Accounts,
			Group:    caller.Group,
			Redact:   access.Caller(ctx).Redact,
			Efforts:  catalog.EffortRange{Max: access.Caller(ctx).Efforts.Max},
		}
		who = who.HeldToAgent(agent, own).HeldToGroup(held.Group, held.Accounts).AsJudged()
		if askerElsewhere(ctx) {
			who = who.FromElsewhere()
		}
		spare := i < len(list)-1
		wait := min(classifyTimeout(), left)
		t0 := time.Now()
		v, cached, err := runDynamicClassify(asker, wait, spare, who, model, prev, text)
		if err == nil {
			v.Model = model
			v.Cached = cached
			v.Ms = int(time.Since(t0).Milliseconds())
			classifiedFor(g.ID, list, nil)
			return v
		}
		lastErr = err
	}
	classifiedFor(g.ID, list, lastErr)
	v := heuristicDynamicVerdict(req, prev, text)
	v.Model = list[len(list)-1]
	if lastErr != nil {
		v.Error = lastErr.Error()
	}
	return v
}

func runDynamicClassify(ask dynamicAsker, wait time.Duration, spare bool, who access.Identity, model string, prev dynamicPrevContext, text string) (dynamicVerdict, bool, error) {
	rest := model
	if len(who.Accounts) > 0 {
		rest += "\x00" + strings.Join(who.Accounts, "\x00")
	}
	h := sha256.New()
	h.Write([]byte("dyn\x00" + model + "\x00" + prev.Task + "\x00" + strconv.FormatFloat(prev.Difficulty, 'f', 1, 64) + "\x00" + prev.LastOutcome + "\x00" + prev.Before.Task + "\x00" + prev.Before.User + "\x00" + prev.Before.Reply + "\x00" + prev.Before.Tools + "\x00" + strconv.Itoa(prev.Before.Images) + "\x00" + prev.Before.Thumb + "\x00" + text))
	key := hex.EncodeToString(h.Sum(nil))
	now := time.Now()

	dynClassified.Lock()
	if c, ok := dynClassified.m[key]; ok && now.Sub(c.at) < classifyKeep {
		dynClassified.Unlock()
		return c.v, true, nil
	}
	if c, ok := dynClassified.inflight[key]; ok {
		dynClassified.Unlock()
		<-c.done
		return c.v, c.err == nil, c.err
	}
	classified.Lock()
	f, failed := classified.failed[rest]
	classified.Unlock()
	if failed && now.Sub(f.at) < classifyRest {
		dynClassified.Unlock()
		return dynamicVerdict{}, false, fmt.Errorf("%s failed %s ago (%s); not asked again for now", model, now.Sub(f.at).Round(time.Second), f.err)
	}
	c := &dynClassifyCall{done: make(chan struct{}), err: errors.New("classifier did not finish")}
	dynClassified.inflight[key] = c
	dynClassified.Unlock()

	defer func() {
		dynClassified.Lock()
		delete(dynClassified.inflight, key)
		close(c.done)
		dynClassified.Unlock()
	}()

	v, err := ask(wait, spare, who, model, prev, text)
	c.v, c.err = v, err
	if err != nil {
		classified.Lock()
		cf := classifyFailure{err: err.Error(), at: time.Now()}
		if !errors.As(err, new(answerError)) && !errors.As(err, new(waitSpent)) && !errors.As(err, new(notForAsker)) {
			classified.failed[rest] = cf
		}
		if was, ok := classified.last[model]; !ok || was.err != cf.err {
			log.Printf("routing: dynamic classifier %s couldn't say: %s", model, logWords(cf.err))
		}
		classified.last[model] = cf
		classified.Unlock()
		return dynamicVerdict{}, false, err
	}

	classified.Lock()
	delete(classified.failed, rest)
	delete(classified.last, model)
	classified.Unlock()

	dynClassified.Lock()
	dynClassified.m[key] = dynClassifiedAs{v: v, at: time.Now()}
	if len(dynClassified.m) > 4096 {
		for k, e := range dynClassified.m {
			if time.Since(e.at) > classifyKeep {
				delete(dynClassified.m, k)
			}
		}
	}
	dynClassified.Unlock()
	return v, false, nil
}

// askDynamicModel asks either a System One / decision provider (Jev, Clef,
// OpenAI Decisions, or a decision group) or a chat model through magpie.
func (s *Server) askDynamicModel(wait time.Duration, spare bool, who access.Identity, model string, prev dynamicPrevContext, text string) (dynamicVerdict, error) {
	if p, m, ok := provider.Resolve(model); ok && p.DecidesModel(m) {
		return s.askDeciderDynamic(wait, who, p, m, prev, text)
	}
	if p, m, ok := provider.Resolve(model); ok {
		if d, ok := p.OpenAIDecider(m); ok && !decisionsRefusedNow(d) {
			t0 := time.Now()
			v, err := s.askDeciderDynamic(wait, who, p, m, prev, text)
			var refused decideRefused
			if !errors.As(err, &refused) || !decisionsUnserved(d, refused.status, refused.body) {
				return v, err
			}
			noteDecisionsRefused(d)
			if wait -= time.Since(t0); wait <= 0 {
				return dynamicVerdict{}, err
			}
		}
	}
	if v, ok, err := s.askDecisionGroupDynamic(wait, who, model, prev, text); ok {
		return v, err
	}
	return s.askChatDynamic(wait, spare, who, model, prev, text)
}

func (s *Server) askDeciderDynamic(wait time.Duration, who access.Identity, p provider.Provider, model string, prev dynamicPrevContext, text string) (dynamicVerdict, error) {
	cs, _ := s.decideKeys(p, model)
	if len(who.Accounts) > 0 {
		cs, _, _ = allowedCandidates(who, cs, planned{}, nil)
	}
	cs = probeOne(cs)
	if len(cs) == 0 {
		return dynamicVerdict{}, fmt.Errorf("no key or account of %s may be asked %s now", p.Name, model)
	}
	return s.askDecideTriesDynamic(wait, who, cs, prev, text)
}

func (s *Server) askDecisionGroupDynamic(wait time.Duration, who access.Identity, model string, prev dynamicPrevContext, text string) (dynamicVerdict, bool, error) {
	if !provider.IsGroupRef(model) {
		return dynamicVerdict{}, false, nil
	}
	g, ms, found := provider.FindGroup(model)
	if !found || !g.Decides() {
		return dynamicVerdict{}, false, nil
	}
	g = g.Live()
	ms, _ = provider.PausedOut(g, ms, RouterAgent, "", ruleClock(), amountUsed)
	cs, _, _ := s.decideTries(g, ms)
	if len(who.Accounts) > 0 {
		cs, _, _ = allowedCandidates(who, cs, planned{}, nil)
	}
	cs = probeOne(cs)
	if len(cs) == 0 {
		return dynamicVerdict{}, true, fmt.Errorf("no decision model of the group %s can be asked now", g.Name)
	}
	v, err := s.askDecideTriesDynamic(wait, who, cs, prev, text)
	return v, true, err
}

func (s *Server) askDecideTriesDynamic(wait time.Duration, who access.Identity, cs []candidate, prev dynamicPrevContext, text string) (v dynamicVerdict, err error) {
	full := classifyTimeout()
	base := context.Background()
	if who.Redact != "" {
		base = access.WithIdentity(base, access.Identity{Redact: who.Redact})
	}
	base = forElsewhere(base, who)
	ctx, cancel := context.WithTimeout(base, wait)
	defer cancel()
	asker := &backAsker{}
	defer asker.let()
	for i, c := range cs {
		if ctx.Err() != nil {
			break
		}
		if asker.take(&c) != nil && i < len(cs)-1 {
			continue
		}
		if v, err = s.askJevDynamic(context.WithValue(ctx, decideSeat{}, c), c.p, c.model, prev, text); err == nil {
			servedCandidate(&c, 0)
			return v, nil
		}
		var refused decideRefused
		var answer answerError
		switch {
		case wait < full && ctx.Err() != nil && !errors.As(err, &refused) && !errors.As(err, &answer):
			return dynamicVerdict{}, cutShort(c.p.Name+"/"+c.model, wait)
		case errors.As(err, &refused):
			s.decideFailed(&c, refused.status, refused.header, refused.body)
		case errors.As(err, &answer), errors.Is(err, context.Canceled):
		default:
			s.decideFailed(&c, http.StatusBadGateway, nil, []byte(err.Error()))
		}
	}
	return dynamicVerdict{}, err
}

func (s *Server) askJevDynamic(ctx context.Context, p provider.Provider, model string, prev dynamicPrevContext, text string) (dynamicVerdict, error) {
	if model == "" {
		model = p.Jev()
	}
	bPrev := prev.Before
	if !p.SkipsRedaction() {
		var err error
		if text, bPrev.Task, bPrev.User, bPrev.Reply, bPrev.Tools, err = maskedState(ctx, text, bPrev.Task, bPrev.User, bPrev.Reply, bPrev.Tools); err != nil {
			return dynamicVerdict{}, err // fail closed: never send unmasked text
		}
	}
	st := jevState(bPrev, false, text)
	if prev.Task != "" {
		st["previous_task"] = prev.Task
	}
	if prev.LastOutcome != "" && prev.LastOutcome != "ok" {
		st["previous_turn_outcome"] = prev.LastOutcome
	}
	levels := make([]string, len(jevLevels))
	for i, l := range jevLevels {
		levels[i] = l.what
	}
	qs := map[string]any{
		"difficulty": map[string]any{
			"type":         "score",
			"instructions": "How hard is the user's `message` for an AI assistant to handle well? Judge the work requested, not message length." + priorAsk(bPrev),
			"criteria":     levels,
		},
		"task": map[string]any{
			"type":         "choice",
			"instructions": "Which task category best matches what the user's `message` asks for?" + priorAsk(bPrev),
			"criteria":     dynamicTaskCriteria,
		},
	}
	askEsc := bPrev.User != "" || bPrev.Reply != "" || (prev.LastOutcome != "" && prev.LastOutcome != "ok")
	if askEsc {
		qs["escalate"] = map[string]any{
			"type":         "noul",
			"instructions": "Is the user saying the previous attempt failed, still has an error or bug, missed the goal, or asking the assistant to rethink more carefully?",
		}
	}
	body, _ := json.Marshal(map[string]any{
		"model":     model,
		"state":     st,
		"questions": qs,
	})
	resp, err := s.systemOne(ctx, p, model, body)
	if err != nil {
		return dynamicVerdict{}, err
	}
	return readJevDynamic(resp)
}

func readJevDynamic(b []byte) (dynamicVerdict, error) {
	var out struct {
		Answers map[string]struct {
			Type   string   `json:"type"`
			Choice string   `json:"choice"`
			Score  *float64 `json:"score"`
			Noul   *float64 `json:"noul"`
		} `json:"answers"`
	}
	if err := decodeJSON(b, &out); err != nil {
		return dynamicVerdict{}, answerError{fmt.Errorf("not a System One answer")}
	}
	diff, okDiff := out.Answers["difficulty"]
	task, okTask := out.Answers["task"]
	if !okDiff || diff.Score == nil || diff.Type == "refusal" {
		return dynamicVerdict{}, answerError{fmt.Errorf("decision model did not rate difficulty")}
	}
	v := dynamicVerdict{
		Difficulty: math.Max(0, math.Min(3, *diff.Score)),
		Task:       dynTaskGeneral,
		Via:        classifySystemOne,
	}
	if okTask && task.Type != "refusal" && slices.Contains(dynamicTaskOrder, task.Choice) {
		v.Task = task.Choice
	}
	if esc, ok := out.Answers["escalate"]; ok && esc.Noul != nil && esc.Type != "refusal" {
		v.Escalate = clamp01(*esc.Noul)
	}
	return v, nil
}

const dynamicChatPrompt = "You classify a user's message to route it to the right AI model tier. " +
	"Reply with ONLY a single JSON object (no markdown, no explanation): " +
	`{"difficulty": <number 0 to 3>, "task": "<category>", "escalate": <true|false>}. ` +
	"Difficulty: 0=trivial greeting/lookup/one-line edit, 1=ordinary coding/bugfix, 2=multi-file change/hard bug/design trade-off, 3=deep architecture/subtle concurrency/security/long multi-step plan. " +
	"Task must be one of: qa, simple_edit, coding, debug, architecture, refactor, general. " +
	"Set escalate=true only if the user is saying a previous attempt failed, still errors, or needs deeper thinking."

func (s *Server) askChatDynamic(wait time.Duration, spare bool, who access.Identity, model string, prev dynamicPrevContext, text string) (dynamicVerdict, error) {
	bPrev := prev.Before
	if bPrev.Thumb != "" && !s.classifierSees(model) {
		bPrev.Thumb = ""
	}
	var b strings.Builder
	writePrior(&b, bPrev)
	if prev.Task != "" {
		fmt.Fprintf(&b, "\nPrevious turn task: %s (difficulty %.1f).\n", prev.Task, prev.Difficulty)
	}
	if prev.LastOutcome != "" && prev.LastOutcome != "ok" {
		fmt.Fprintf(&b, "Previous turn outcome: %s.\n", prev.LastOutcome)
	}
	b.WriteString("\nThe user's message:\n<message>\n")
	b.WriteString(text)
	b.WriteString("\n</message>\n\n")
	b.WriteString(imagesNote(bPrev.Images, bPrev.Thumb != ""))
	b.WriteString("JSON:")
	promptText := b.String()

	ans, err := s.askLeast(wait, spare, who, model, func(effort string) []byte {
		req := map[string]any{
			"model": model,
			"messages": []map[string]any{
				{"role": "system", "content": dynamicChatPrompt},
				{"role": "user", "content": classifyContent(promptText, bPrev.Thumb)},
			},
			"stream":      false,
			"temperature": 0,
			"max_tokens":  512,
		}
		if effort != "" {
			req["reasoning_effort"] = effort
		}
		body, _ := json.Marshal(req)
		return body
	})
	if err != nil {
		return dynamicVerdict{}, err
	}
	return parseDynamicJSON(ans)
}

func parseDynamicJSON(answer string) (dynamicVerdict, error) {
	s := strings.TrimSpace(answer)
	start, end := strings.IndexByte(s, '{'), strings.LastIndexByte(s, '}')
	if start < 0 || end <= start {
		a := []rune(s)
		if len(a) > 80 {
			a = append(a[:80], '…')
		}
		return dynamicVerdict{}, answerError{fmt.Errorf("classifier answered %q, not JSON", string(a))}
	}
	var raw struct {
		Difficulty *float64 `json:"difficulty"`
		Task       string   `json:"task"`
		Escalate   any      `json:"escalate"`
	}
	if err := json.Unmarshal([]byte(s[start:end+1]), &raw); err != nil || raw.Difficulty == nil {
		return dynamicVerdict{}, answerError{fmt.Errorf("classifier JSON missing difficulty")}
	}
	v := dynamicVerdict{
		Difficulty: math.Max(0, math.Min(3, *raw.Difficulty)),
		Task:       strings.ToLower(strings.TrimSpace(raw.Task)),
		Via:        classifyChat,
	}
	if !slices.Contains(dynamicTaskOrder, v.Task) {
		v.Task = dynTaskGeneral
	}
	switch x := raw.Escalate.(type) {
	case bool:
		if x {
			v.Escalate = 1.0
		}
	case float64:
		v.Escalate = clamp01(x)
	}
	return v, nil
}

// heuristicDynamicVerdict computes a deterministic fail-open verdict from
// structural message features and prior session state when the classifier
// cannot answer.
func heuristicDynamicVerdict(req *Request, prev dynamicPrevContext, text string) dynamicVerdict {
	lower := strings.ToLower(text)
	runes := len([]rune(text))
	diff := 1.0
	task := dynTaskGeneral

	switch {
	case strings.Contains(lower, "architect") || strings.Contains(lower, "design") || strings.Contains(lower, "架构") || strings.Contains(lower, "方案设计"):
		diff, task = 2.4, dynTaskArchitecture
	case strings.Contains(lower, "race") || strings.Contains(lower, "deadlock") || strings.Contains(lower, "panic") || strings.Contains(lower, "stack trace") || strings.Contains(lower, "traceback") || strings.Contains(lower, "报错") || strings.Contains(lower, "debug"):
		diff, task = 2.0, dynTaskDebug
	case strings.Contains(lower, "refactor") || strings.Contains(lower, "重构") || strings.Contains(lower, "migrate"):
		diff, task = 2.0, dynTaskRefactor
	case strings.Contains(text, "```") || runes > 400:
		diff, task = 1.5, dynTaskCoding
	case runes < 80 && !strings.Contains(text, "\n"):
		diff, task = 0.4, dynTaskQA
	default:
		diff, task = 1.1, dynTaskCoding
	}

	if req != nil && estimate(req) > 60_000 && diff < 1.6 {
		diff = 1.6
	}
	// Short follow-ups inherit prior turn context.
	if runes < 60 && prev.Task != "" {
		task = prev.Task
		diff = math.Max(diff, prev.Difficulty)
	}
	esc := 0.0
	if prev.LastOutcome == "loop" || prev.LastOutcome == "aborted" {
		esc = 0.75
	}
	for _, kw := range []string{"still failing", "still broken", "didn't work", "wrong", "还是报错", "不对", "还是不行", "仔细想想"} {
		if strings.Contains(lower, kw) {
			esc = 0.85
			break
		}
	}
	return dynamicVerdict{
		Difficulty: diff,
		Task:       task,
		Escalate:   esc,
		Via:        "heuristic",
		Fallback:   true,
	}
}

func forgetDynamicClassified() {
	dynClassified.Lock()
	clear(dynClassified.m)
	dynClassified.Unlock()
	classified.Lock()
	clear(classified.failed)
	clear(classified.last)
	clear(classified.group)
	classified.Unlock()
}
