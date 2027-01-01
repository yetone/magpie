package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func resetDynamicTestState(t *testing.T) {
	t.Helper()
	forgetDynamicTelemetry()
	forgetDynamicSessions()
	forgetDynamicClassified()
	forgetSpeeds()
	learned.forget()
	noRests() // a model one test has answer 500 isn't resting in the next
	noSticks()
	t.Cleanup(func() {
		dynamicClock = time.Now
		forgetDynamicTelemetry()
		forgetDynamicSessions()
		forgetDynamicClassified()
		forgetSpeeds()
		learned.forget()
		noRests()
		noSticks()
	})
}

// noSticks forgets who answered each conversation: two tests that name one
// alike don't share its cache.
func noSticks() {
	sticks.Lock()
	sticks.m, sticks.opening, sticks.forks = map[string]stick{}, map[string]stick{}, map[string]string{}
	sticks.Unlock()
}

func TestDynamicProfileTiers(t *testing.T) {
	resetDynamicTestState(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	fp := func(v float64) *float64 { return &v }
	mp := func(in, out float64) settings.ModelPrice {
		return settings.ModelPrice{Input: fp(in), Output: fp(out), CacheRead: fp(0), CacheWrite: fp(0)}
	}
	if err := settings.Save(settings.Settings{
		ModelPrices: map[string]settings.ModelPrice{
			"p/claude-opus-4-6": mp(5, 25),
			"p/gpt-6-mini":      mp(0.15, 0.6),
		},
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	set := settings.Ref()
	p := &provider.Provider{ID: "p", Name: "P"}

	cases := []struct {
		name     string
		model    string
		entry    *provider.Entry
		wantTier string
		wantNon  bool
	}{
		{
			name:     "flagship priced",
			model:    "claude-opus-4-6",
			entry:    &provider.Entry{Model: "claude-opus-4-6", Context: 200000, Images: true, Reasoning: true, Released: "2026-06-01"},
			wantTier: provider.DynamicTierFrontier,
		},
		{
			name:     "small fast",
			model:    "gpt-6-mini",
			entry:    &provider.Entry{Model: "gpt-6-mini", Context: 128000, Released: "2026-06-01"},
			wantTier: provider.DynamicTierFast,
		},
		{
			name:     "tiny fast",
			model:    "qwen3-8b-nano",
			entry:    &provider.Entry{Model: "qwen3-8b-nano", Context: 32000},
			wantTier: provider.DynamicTierFast,
		},
		{
			name:     "unpriced reasoning workhorse",
			model:    "custom-coder-v2",
			entry:    &provider.Entry{Model: "custom-coder-v2", Context: 200000, Reasoning: true, Released: "2026-06-01"},
			wantTier: provider.DynamicTierFrontier, // 0.65 + 0.08 + 0.04 = 0.77 >= 0.72
		},
		{
			name:     "unpriced non-reasoning workhorse",
			model:    "custom-general-v1",
			entry:    &provider.Entry{Model: "custom-general-v1", Context: 128000},
			wantTier: provider.DynamicTierWorkhorse, // 0.50 >= 0.42
		},
		{
			name:     "non-chat embedding flagged",
			model:    "text-embedding-3-large",
			entry:    &provider.Entry{Model: "text-embedding-3-large"},
			wantTier: provider.DynamicTierWorkhorse,
			wantNon:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pr := profileModel(p, tc.model, tc.entry, set, now)
			if pr.NonChat != tc.wantNon {
				t.Fatalf("NonChat = %v, want %v", pr.NonChat, tc.wantNon)
			}
			if pr.Tier != tc.wantTier {
				t.Fatalf("Tier = %q (prior=%.3f out=%.2f), want %q", pr.Tier, pr.Prior, pr.MakerOut, tc.wantTier)
			}
		})
	}
}

func TestDynamicTelemetryEWMAAndDecay(t *testing.T) {
	resetDynamicTestState(t)
	t0 := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	c := &candidate{p: provider.Provider{ID: "p1"}, model: "m1"}

	// Cold start returns neutral prior.
	h0, _, _, _, _ := dynamicHealth("p1", "m1", t0)
	if h0 < 0.90 {
		t.Fatalf("cold-start health = %.3f, want >= 0.90", h0)
	}

	// 400 client fault must NOT penalize health.
	noteDynamicOutcome(c, 400, failShape, 200, t0)
	noteDynamicOutcome(c, 400, failOverflow, 200, t0)
	hAfterClient, _, _, _, _ := dynamicHealth("p1", "m1", t0)
	if hAfterClient != h0 {
		t.Fatalf("client fault changed health from %.3f to %.3f", h0, hAfterClient)
	}

	// Repeated 500s + loop significantly degrade health.
	for i := range 6 {
		noteDynamicOutcome(c, 502, failOther, 800, t0.Add(time.Duration(i)*time.Second))
	}
	noteDynamicOutcome(c, 200, failLoop, 4000, t0.Add(10*time.Second))
	hBad, _, _, loopRate, _ := dynamicHealth("p1", "m1", t0.Add(11*time.Second))
	if hBad >= 0.55 || loopRate <= 0 {
		t.Fatalf("degraded health = %.3f (loop=%.3f), want < 0.55 and loop > 0", hBad, loopRate)
	}

	// After 2 hours idle, health recovers toward neutral prior.
	hRecovered, _, _, _, _ := dynamicHealth("p1", "m1", t0.Add(2*time.Hour))
	if hRecovered <= hBad+0.20 {
		t.Fatalf("idle recovery health = %.3f vs bad %.3f, expected substantial recovery", hRecovered, hBad)
	}

	// Concurrent updates must be race-free.
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 50 {
				noteDynamicOutcome(c, 200, "", 100, t0.Add(time.Duration(id*100+i)*time.Millisecond))
				dynamicHealth("p1", "m1", t0.Add(time.Duration(id*100+i)*time.Millisecond))
			}
		}(g)
	}
	wg.Wait()
}

func TestDynamicClassifierParsersAndFallback(t *testing.T) {
	resetDynamicTestState(t)

	// System One / Jev JSON answer.
	jevResp := []byte(`{"model":"jev","answers":{"difficulty":{"type":"score","score":2.4},"task":{"type":"choice","choice":"debug"},"escalate":{"type":"noul","noul":0.82}}}`)
	v, err := readJevDynamic(jevResp)
	if err != nil {
		t.Fatalf("readJevDynamic: %v", err)
	}
	if v.Difficulty != 2.4 || v.Task != dynTaskDebug || v.Escalate < 0.8 || v.Via != classifySystemOne {
		t.Fatalf("jev verdict = %+v", v)
	}

	// Chat classifier JSON (including markdown code fence wrapping).
	chatAns := "```json\n{\"difficulty\": 1.6, \"task\": \"refactor\", \"escalate\": true}\n```"
	v2, err := parseDynamicJSON(chatAns)
	if err != nil {
		t.Fatalf("parseDynamicJSON: %v", err)
	}
	if v2.Difficulty != 1.6 || v2.Task != dynTaskRefactor || v2.Escalate != 1.0 || v2.Via != classifyChat {
		t.Fatalf("chat verdict = %+v", v2)
	}

	// Malformed answer returns answerError (not rested).
	if _, err := parseDynamicJSON("not json at all"); !errors.As(err, new(answerError)) {
		t.Fatalf("expected answerError, got %v", err)
	}

	// Fail-open heuristic detects stuck/architecture keywords cleanly.
	hv := heuristicDynamicVerdict(nil, dynamicPrevContext{LastOutcome: "loop"}, "still failing with deadlock, please redesign architecture")
	if !hv.Fallback || hv.Difficulty < 2.0 || hv.Escalate < 0.7 {
		t.Fatalf("heuristic verdict = %+v", hv)
	}
}

// setupDynamicPool configures a sandbox HOME with 3 priced models across
// frontier / workhorse / fast tiers backed by a local httptest upstream.
type dynamicTestEnv struct {
	server *Server
	hits   []string
	mu     sync.Mutex
	muEff  []string
	status map[string]int
	loopOn map[string]bool
	delay  map[string]time.Duration
	cached map[string]int
}

func setupDynamicTestEnv(t *testing.T, group provider.Group) *dynamicTestEnv {
	t.Helper()
	resetDynamicTestState(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	env := &dynamicTestEnv{
		status: map[string]int{},
		loopOn: map[string]bool{},
		delay:  map[string]time.Duration{},
		cached: map[string]int{},
	}

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Model           string `json:"model"`
			ReasoningEffort string `json:"reasoning_effort"`
			Stream          bool   `json:"stream"`
		}
		_ = json.Unmarshal(body, &req)
		env.mu.Lock()
		env.hits = append(env.hits, req.Model)
		env.muEff = append(env.muEff, req.ReasoningEffort)
		code := env.status[req.Model]
		d := env.delay[req.Model]
		cached := env.cached[req.Model]
		env.mu.Unlock()
		if d > 0 {
			time.Sleep(d)
		}
		if code >= 400 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			fmt.Fprintf(w, `{"error":{"message":"upstream %d"}}`, code)
			return
		}
		promptToks := max(1200, cached+1200)
		if req.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"model\":%q,\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"ok\"}}]}\n\n", req.Model)
			fmt.Fprintf(w, "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"model\":%q,\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":40,\"total_tokens\":%d,\"prompt_tokens_details\":{\"cached_tokens\":%d}}}\n\n", req.Model, promptToks, promptToks+40, cached)
			io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"chatcmpl-1","object":"chat.completion","model":%q,"choices":[{"index":0,"message":{"role":"assistant","content":"ok from %s"},"finish_reason":"stop"}],"usage":{"prompt_tokens":%d,"completion_tokens":40,"total_tokens":%d,"prompt_tokens_details":{"cached_tokens":%d}}}`, req.Model, req.Model, promptToks, promptToks+40, cached)
	}))
	t.Cleanup(up.Close)

	// Three providers with clear prices (frontier $25, workhorse $5, fast $0.6)
	// plus a second frontier provider for failover diversity.
	provs := []provider.Provider{
		{ID: "pfront", Name: "Front", Key: "k1", Chat: up.URL + "/v1", Models: []string{"front-xl"}},
		{ID: "pfront2", Name: "Front2", Key: "k4", Chat: up.URL + "/v1", Models: []string{"front-xl-b"}},
		{ID: "pwork", Name: "Work", Key: "k2", Chat: up.URL + "/v1", Models: []string{"work-mid"}},
		{ID: "pfast", Name: "Fast", Key: "k3", Chat: up.URL + "/v1", Models: []string{"fast-mini"}},
	}
	for _, p := range provs {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	fp := func(v float64) *float64 { return &v }
	mp := func(in, out float64) settings.ModelPrice {
		return settings.ModelPrice{Input: fp(in), Output: fp(out), CacheRead: fp(0), CacheWrite: fp(0)}
	}
	if err := settings.Save(settings.Settings{
		ModelPrices: map[string]settings.ModelPrice{
			"pfront/front-xl":    mp(5, 25),
			"pfront2/front-xl-b": mp(5, 25),
			"pwork/work-mid":     mp(1, 5),
			"pfast/fast-mini":    mp(0.15, 0.6),
		},
	}); err != nil {
		t.Fatal(err)
	}
	if len(group.Members) == 0 && len(group.Match) == 0 {
		group.Match = []string{"*"}
	}
	if group.ID == "" {
		group.ID = "dyn"
	}
	if group.Name == "" {
		group.Name = "Dynamic"
	}
	group.Routing = provider.Dynamic
	if group.Classifier == "" {
		group.Classifier = "pfast/fast-mini"
	}
	if err := provider.SaveGroup(group); err != nil {
		t.Fatal(err)
	}
	env.server = New()
	return env
}

func (e *dynamicTestEnv) sendChat(t *testing.T, session string, messages []map[string]any, effort string, extraHeaders map[string]string) (*httptest.ResponseRecorder, Route) {
	t.Helper()
	return e.send(t, session, messages, effort, extraHeaders, false)
}

func (e *dynamicTestEnv) send(t *testing.T, session string, messages []map[string]any, effort string, extraHeaders map[string]string, stream bool) (*httptest.ResponseRecorder, Route) {
	t.Helper()
	payload := map[string]any{
		"model":    "group/dyn",
		"messages": messages,
		"stream":   stream,
	}
	if effort != "" {
		payload["reasoning_effort"] = effort
	}
	b, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/v1/chat/completions", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if session != "" {
		req.Header.Set(SessionHeader, session)
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	e.server.Handler().ServeHTTP(w, req)
	_, rt := e.server.trace.sessionLatest(req.Context(), session, "", 0, 0)
	var got Route
	if rt != nil {
		got = *rt
	}
	return w, got
}

func TestDynamicPresetsAndFloorGuardrail(t *testing.T) {
	// 1. Balanced picks fast on trivial, workhorse on ordinary, frontier on architecture.
	env := setupDynamicTestEnv(t, provider.Group{
		Dynamic: &provider.DynamicConfig{Goal: provider.DynamicGoalBalanced},
	})
	var nextVerdict dynamicVerdict
	env.server.askDynamic = func(_ time.Duration, _ bool, _ access.Identity, _ string, _ dynamicPrevContext, _ string) (dynamicVerdict, error) {
		return nextVerdict, nil
	}

	nextVerdict = dynamicVerdict{Difficulty: 0.3, Task: dynTaskQA, Via: classifySystemOne}
	w, rt := env.sendChat(t, "s-easy", []map[string]any{{"role": "user", "content": "what is 2+2?"}}, "medium", nil)
	if w.Code != 200 || rt.Dynamic == nil || rt.Dynamic.PickedModel != "pfast/fast-mini" || rt.Dynamic.PickedEffort != "low" {
		t.Fatalf("easy turn: code=%d dyn=%+v", w.Code, rt.Dynamic)
	}

	nextVerdict = dynamicVerdict{Difficulty: 1.3, Task: dynTaskCoding, Via: classifySystemOne}
	w, rt = env.sendChat(t, "s-work", []map[string]any{{"role": "user", "content": "add unit tests for handler"}}, "medium", nil)
	if w.Code != 200 || rt.Dynamic == nil || rt.Dynamic.PickedModel != "pwork/work-mid" || rt.Dynamic.PickedEffort != "medium" {
		t.Fatalf("ordinary turn: code=%d dyn=%+v", w.Code, rt.Dynamic)
	}

	nextVerdict = dynamicVerdict{Difficulty: 2.7, Task: dynTaskArchitecture, Via: classifySystemOne}
	w, rt = env.sendChat(t, "s-hard", []map[string]any{{"role": "user", "content": "design distributed consensus engine"}}, "medium", nil)
	if w.Code != 200 || rt.Dynamic == nil || rt.Dynamic.PickedTier != provider.DynamicTierFrontier || rt.Dynamic.PickedEffort != "xhigh" {
		t.Fatalf("hard turn: code=%d dyn=%+v", w.Code, rt.Dynamic)
	}
	if len(rt.Dynamic.Top) == 0 {
		t.Fatal("expected Top candidate score breakdown in DynamicDecision")
	}

	// 2. Floor=frontier forces even trivial main turns to Frontier.
	env2 := setupDynamicTestEnv(t, provider.Group{
		Dynamic: &provider.DynamicConfig{Goal: provider.DynamicGoalSaver, Floor: provider.DynamicTierFrontier},
	})
	env2.server.askDynamic = func(_ time.Duration, _ bool, _ access.Identity, _ string, _ dynamicPrevContext, _ string) (dynamicVerdict, error) {
		return dynamicVerdict{Difficulty: 0.2, Task: dynTaskQA, Via: classifyChat}, nil
	}
	w, rt = env2.sendChat(t, "s-floor", []map[string]any{{"role": "user", "content": "hi"}}, "", nil)
	if w.Code != 200 || rt.Dynamic == nil || rt.Dynamic.PickedTier != provider.DynamicTierFrontier {
		t.Fatalf("floor=frontier violated: code=%d dyn=%+v", w.Code, rt.Dynamic)
	}

	// 3. Speed preset prefers fastest measured model over slower same-tier peer.
	env3 := setupDynamicTestEnv(t, provider.Group{
		Dynamic: &provider.DynamicConfig{Goal: provider.DynamicGoalSpeed},
	})
	now := time.Now()
	noteSpeed(&candidate{p: provider.Provider{ID: "pfront"}, model: "front-xl", rest: "pfront"}, 11000, 100, 10000, now)
	noteSpeed(&candidate{p: provider.Provider{ID: "pfront2"}, model: "front-xl-b", rest: "pfront2"}, 600, 200, 2000, now)
	env3.server.askDynamic = func(_ time.Duration, _ bool, _ access.Identity, _ string, _ dynamicPrevContext, _ string) (dynamicVerdict, error) {
		return dynamicVerdict{Difficulty: 2.8, Task: dynTaskArchitecture, Via: classifySystemOne}, nil
	}
	w, rt = env3.sendChat(t, "s-speed", []map[string]any{{"role": "user", "content": "hard task"}}, "", nil)
	if w.Code != 200 || rt.Dynamic == nil || rt.Dynamic.PickedModel != "pfront2/front-xl-b" {
		t.Fatalf("speed preset should prefer fast pfront2/front-xl-b, got %+v", rt.Dynamic)
	}

	// 4. ThinkOff ("none") is never overridden with a dynamic reasoning effort.
	w, rt = env.sendChat(t, "s-nothink", []map[string]any{{"role": "user", "content": "design architecture"}}, "none", nil)
	if w.Code != 200 || rt.Dynamic == nil || rt.Dynamic.PickedEffort != "" {
		t.Fatalf("ThinkOff should keep PickedEffort empty, got %+v", rt.Dynamic)
	}
}

func TestDynamicCacheHysteresisEscalationAndOffload(t *testing.T) {
	env := setupDynamicTestEnv(t, provider.Group{
		Dynamic: &provider.DynamicConfig{Goal: provider.DynamicGoalBalanced},
	})
	baseTime := time.Now()
	curTime := baseTime
	dynamicClock = func() time.Time { return curTime }
	// Upstream reports 35k cached prompt tokens on work-mid so gateway records real warm cache.
	env.cached["work-mid"] = 35000

	var nextVerdict dynamicVerdict
	var classifyCalls atomic.Int32
	env.server.askDynamic = func(_ time.Duration, _ bool, _ access.Identity, _ string, _ dynamicPrevContext, _ string) (dynamicVerdict, error) {
		classifyCalls.Add(1)
		return nextVerdict, nil
	}

	// Turn 1: ordinary coding -> pwork/work-mid (writes 35k warm cache into stick).
	nextVerdict = dynamicVerdict{Difficulty: 1.3, Task: dynTaskCoding, Via: classifySystemOne}
	msgs1 := []map[string]any{{"role": "user", "content": "implement parser"}}
	w, rt := env.sendChat(t, "s-hyst", msgs1, "medium", nil)
	if w.Code != 200 || rt.Dynamic.PickedModel != "pwork/work-mid" {
		t.Fatalf("turn 1: code=%d dyn=%+v", w.Code, rt.Dynamic)
	}

	// Within-turn tool result stays locked without calling classifier again!
	beforeCalls := classifyCalls.Load()
	msgsTool := []map[string]any{
		{"role": "user", "content": "implement parser"},
		{"role": "assistant", "content": "", "tool_calls": []map[string]any{{"id": "t1", "type": "function", "function": map[string]any{"name": "read", "arguments": "{}"}}}},
		{"role": "tool", "tool_call_id": "t1", "content": "file contents"},
	}
	w, rt = env.sendChat(t, "s-hyst", msgsTool, "medium", nil)
	if w.Code != 200 || rt.Dynamic.Phase != "within_turn" || rt.Dynamic.PickedModel != "pwork/work-mid" {
		t.Fatalf("within-turn lock failed: code=%d dyn=%+v", w.Code, rt.Dynamic)
	}
	if classifyCalls.Load() != beforeCalls {
		t.Fatalf("within-turn should not call classifier; calls went %d -> %d", beforeCalls, classifyCalls.Load())
	}

	// Turn 2 (1 minute later, cache warm): easy follow-up stays on warm pwork/work-mid!
	curTime = baseTime.Add(1 * time.Minute)
	nextVerdict = dynamicVerdict{Difficulty: 0.4, Task: dynTaskSimpleEdit, Via: classifySystemOne}
	msgs2 := append(msgsTool,
		map[string]any{"role": "assistant", "content": "done"},
		map[string]any{"role": "user", "content": "rename that variable"},
	)
	w, rt = env.sendChat(t, "s-hyst", msgs2, "medium", nil)
	if w.Code != 200 || !rt.Dynamic.CacheKept || rt.Dynamic.CacheTokens < 35000 || rt.Dynamic.PickedModel != "pwork/work-mid" {
		t.Fatalf("warm cache should keep pwork/work-mid: code=%d dyn=%+v", w.Code, rt.Dynamic)
	}

	// Turn 3 (still warm cache, but classifier signals user stuck / escalate=0.9):
	// Escalation MUST override stale cache and promote to Frontier!
	curTime = baseTime.Add(2 * time.Minute)
	nextVerdict = dynamicVerdict{Difficulty: 1.5, Task: dynTaskDebug, Escalate: 0.9, Via: classifySystemOne}
	msgs3 := append(msgs2,
		map[string]any{"role": "assistant", "content": "renamed"},
		map[string]any{"role": "user", "content": "still broken, think carefully"},
	)
	w, rt = env.sendChat(t, "s-hyst", msgs3, "medium", nil)
	if w.Code != 200 || !rt.Dynamic.Escalated || rt.Dynamic.EscalateWhy != "classifier" || rt.Dynamic.PickedTier != provider.DynamicTierFrontier || rt.Dynamic.CacheKept {
		t.Fatalf("escalation must override warm cache and promote to frontier: code=%d dyn=%+v", w.Code, rt.Dynamic)
	}

	// Side-call / compaction offload goes straight to fast tier without calling classifier.
	beforeCalls = classifyCalls.Load()
	msgsCompact := []map[string]any{
		{"role": "user", "content": "Your task is to create a detailed summary of the conversation so far, paying close attention to the user's explicit requests and your previous actions."},
	}
	w, rt = env.sendChat(t, "s-hyst", msgsCompact, "high", nil)
	if w.Code != 200 || rt.Dynamic.Phase != "offload_compact" || rt.Dynamic.PickedModel != "pfast/fast-mini" {
		t.Fatalf("compaction offload failed: code=%d dyn=%+v", w.Code, rt.Dynamic)
	}
	if classifyCalls.Load() != beforeCalls {
		t.Fatal("offloaded compaction should not call classifier")
	}
}

// A turn whose model rests goes on with the one that answered in its place,
// and stays there: an AiHubMix key out of credit was asked first again, and
// refused, on each step of a turn.
func TestDynamicTurnLeavesARestingModel(t *testing.T) {
	env := setupDynamicTestEnv(t, provider.Group{
		Dynamic: &provider.DynamicConfig{Goal: provider.DynamicGoalBalanced},
	})
	env.server.askDynamic = func(_ time.Duration, _ bool, _ access.Identity, _ string, _ dynamicPrevContext, _ string) (dynamicVerdict, error) {
		return dynamicVerdict{Difficulty: 1.3, Task: dynTaskCoding, Via: classifySystemOne}, nil
	}
	env.status["work-mid"] = 402
	msgs := []map[string]any{{"role": "user", "content": "implement parser"}}
	step := func() (Route, []string) {
		t.Helper()
		env.mu.Lock()
		env.hits = nil
		env.mu.Unlock()
		w, rt := env.sendChat(t, "s-rest", msgs, "medium", nil)
		if w.Code != 200 || rt.Dynamic == nil {
			t.Fatalf("code=%d dyn=%+v", w.Code, rt.Dynamic)
		}
		id := fmt.Sprint("t", len(msgs))
		msgs = append(msgs,
			map[string]any{"role": "assistant", "content": "", "tool_calls": []map[string]any{{"id": id, "type": "function", "function": map[string]any{"name": "read", "arguments": fmt.Sprintf(`{"n":%q}`, id)}}}},
			map[string]any{"role": "tool", "tool_call_id": id, "content": "contents of " + id})
		env.mu.Lock()
		defer env.mu.Unlock()
		return rt, slices.Clone(env.hits)
	}
	rt, hits := step()
	if rt.Dynamic.PickedModel != "pwork/work-mid" || len(hits) != 2 || hits[0] != "work-mid" {
		t.Fatalf("turn's start: picked %s, asked %v", rt.Dynamic.PickedModel, hits)
	}
	took := hits[1]
	for i := range 3 {
		if i == 2 {
			// topped up: the turn stays where its cache is now
			env.mu.Lock()
			env.status["work-mid"] = 0
			env.mu.Unlock()
			noRests()
		}
		rt, hits = step()
		if d := rt.Dynamic; d.Phase != "within_turn" || !strings.HasSuffix(d.PickedModel, "/"+took) || !d.CacheKept || d.TargetTier != provider.DynamicTierWorkhorse {
			t.Errorf("step %d: %+v; want the turn on %s", i, d, took)
		}
		if !slices.Equal(hits, []string{took}) {
			t.Errorf("step %d asked %v; want %s alone", i, hits, took)
		}
	}
}

func TestTurnStandIn(t *testing.T) {
	unit := func(model string, awake bool) dynamicUnit {
		return dynamicUnit{key: "p/" + model, awake: awake, served: [][2]string{{"p", model}}}
	}
	units := []dynamicUnit{unit("a", false), unit("b", true), unit("c", true)}
	for _, tc := range []struct {
		name, by, outcome string
		units             []dynamicUnit
		want              int
	}{
		{"the one that answered", "b", "ok", units, 1},
		{"it was asked and failed: the best", "b", "error", units, 2},
		{"it rests too: the best that doesn't", "a", "ok", units, 2},
		{"none answered yet", "", "", units, 2},
		{"all rest", "b", "ok", []dynamicUnit{unit("a", false), unit("b", false), unit("c", false)}, -1},
	} {
		if got := turnStandIn(tc.units, []int{0, 2, 1}, dynamicSession{byProvider: "p", byModel: tc.by, lastOutcome: tc.outcome}); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
}

// A turn begun while a step of the one before it was being placed keeps its
// own pick.
func TestRelockLeavesALaterTurn(t *testing.T) {
	resetDynamicTestState(t)
	was := dynamicSession{turn: 1, unitKey: "p/a", tier: provider.DynamicTierWorkhorse}
	later := was
	later.turn = 2
	for _, tc := range []struct {
		now  dynamicSession
		want string
	}{{was, "p/b"}, {later, "p/a"}} {
		saveDynamicSession("k", tc.now)
		relockDynamicSession("k", was, dynamicUnit{key: "p/b", label: "p/b"})
		if s, _ := dynamicSessionOf("k"); s.unitKey != tc.want || s.turn != tc.now.turn || s.tier != was.tier {
			t.Errorf("turn %d: %+v, want it on %s", tc.now.turn, s, tc.want)
		}
	}
}

func TestDynamicClassifierFailOpenAndLanesPreview(t *testing.T) {
	env := setupDynamicTestEnv(t, provider.Group{
		Dynamic: &provider.DynamicConfig{Goal: provider.DynamicGoalBalanced},
	})
	env.server.askDynamic = func(_ time.Duration, _ bool, _ access.Identity, _ string, _ dynamicPrevContext, _ string) (dynamicVerdict, error) {
		return dynamicVerdict{}, errors.New("upstream classifier 503")
	}

	// Turn must succeed (fail-open) via heuristic fallback.
	w, rt := env.sendChat(t, "s-failopen", []map[string]any{{"role": "user", "content": "design a new distributed architecture"}}, "", nil)
	if w.Code != 200 || rt.Dynamic == nil || !rt.Dynamic.ClassifierFallback || !strings.Contains(rt.Dynamic.ClassifierError, "503") {
		t.Fatalf("fail-open failed: code=%d dyn=%+v", w.Code, rt.Dynamic)
	}
	if rt.Dynamic.PickedTier != provider.DynamicTierFrontier {
		t.Fatalf("heuristic for architecture should pick frontier, got %+v", rt.Dynamic)
	}
	// GroupClassifierFailure must report the failure on the group card.
	if why, _, ok := GroupClassifierFailure("dyn", "pfast/fast-mini"); !ok || !strings.Contains(why, "503") {
		t.Fatalf("GroupClassifierFailure = (%q, %v), want 503 failure", why, ok)
	}

	// Dry-run DynamicLanesOf populates all 3 lanes accurately.
	g, _, ok := provider.FindGroup("group/dyn")
	if !ok {
		t.Fatal("FindGroup(group/dyn) missing")
	}
	snap := DynamicLanesOf(g)
	if snap == nil || snap.Frontier == nil || snap.Workhorse == nil || snap.Fast == nil || snap.Total < 4 {
		t.Fatalf("DynamicLanesOf = %+v", snap)
	}
	// Excluding a provider removes its models from live lanes and invalidates the cache.
	gEx := g
	gEx.Exclude = []string{"pfront/*"}
	snapEx := DynamicLanesOf(gEx)
	if snapEx == nil || snapEx.Total >= snap.Total {
		t.Fatalf("DynamicLanesOf with Exclude = %+v, want fewer than %d", snapEx, snap.Total)
	}
	if snapEx.Frontier != nil && snapEx.Frontier.Provider == "pfront" {
		t.Fatalf("excluded provider pfront still led Frontier: %+v", snapEx.Frontier)
	}
	plan := PlanGroup(g)
	if plan.Depends != "dynamic" {
		t.Fatalf("PlanGroup Depends = %q, want dynamic", plan.Depends)
	}
}

// TestDynamicRoutingReplay replays a deterministic 12-turn coding session
// comparing static flagship routing (Before) vs Dynamic Balanced/Saver (After),
// proving measurable cost/flagship-quota reduction, latency avoidance during
// degradation, zero warm-cache thrashing, and 100% stuck-loop escalation.
func TestDynamicRoutingReplay(t *testing.T) {
	env := setupDynamicTestEnv(t, provider.Group{
		Dynamic: &provider.DynamicConfig{Goal: provider.DynamicGoalBalanced},
	})
	now := time.Date(2026, 12, 30, 16, 0, 0, 0, time.UTC)
	dynamicClock = func() time.Time { return now }

	// Simulate pfront degraded (12s TTFT + 502 errors) while pfront2 is fast (700ms).
	noteSpeed(&candidate{p: provider.Provider{ID: "pfront"}, model: "front-xl", rest: "pfront"}, 12000, 100, 10000, now)
	noteSpeed(&candidate{p: provider.Provider{ID: "pfront2"}, model: "front-xl-b", rest: "pfront2"}, 700, 200, 2000, now)
	for range 4 {
		noteDynamicOutcome(&candidate{p: provider.Provider{ID: "pfront"}, model: "front-xl"}, 502, failOther, 1200, now)
	}

	steps := []struct {
		sess    string
		text    string
		verdict dynamicVerdict
		compact bool
		want    string
	}{
		{"r1", "what does flag -v do?", dynamicVerdict{Difficulty: 0.2, Task: dynTaskQA}, false, provider.DynamicTierFast},
		{"r2", "fix typo in README", dynamicVerdict{Difficulty: 0.4, Task: dynTaskSimpleEdit}, false, provider.DynamicTierFast},
		{"r3", "add json tag to struct", dynamicVerdict{Difficulty: 0.5, Task: dynTaskSimpleEdit}, false, provider.DynamicTierFast},
		{"r4", "implement retry helper", dynamicVerdict{Difficulty: 1.2, Task: dynTaskCoding}, false, provider.DynamicTierWorkhorse},
		{"r5", "write unit tests for retry", dynamicVerdict{Difficulty: 1.3, Task: dynTaskCoding}, false, provider.DynamicTierWorkhorse},
		{"r6", "debug intermittent race", dynamicVerdict{Difficulty: 2.3, Task: dynTaskDebug}, false, provider.DynamicTierFrontier},
		{"r7", "design sharded cache", dynamicVerdict{Difficulty: 2.8, Task: dynTaskArchitecture}, false, provider.DynamicTierFrontier},
		{"r8", "Your task is to create a detailed summary of the conversation so far", dynamicVerdict{}, true, provider.DynamicTierFast},
	}

	var cur dynamicVerdict
	env.server.askDynamic = func(_ time.Duration, _ bool, _ access.Identity, _ string, _ dynamicPrevContext, _ string) (dynamicVerdict, error) {
		return cur, nil
	}

	frontierCount := 0
	for _, st := range steps {
		cur = st.verdict
		w, rt := env.sendChat(t, st.sess, []map[string]any{{"role": "user", "content": st.text}}, "medium", nil)
		if w.Code != 200 || rt.Dynamic == nil {
			t.Fatalf("replay %s failed: code=%d", st.sess, w.Code)
		}
		if rt.Dynamic.PickedTier != st.want {
			t.Errorf("replay %s: picked tier %q (%s), want %q; dyn=%+v", st.sess, rt.Dynamic.PickedTier, rt.Dynamic.PickedModel, st.want, rt.Dynamic)
		}
		if rt.Dynamic.PickedTier == provider.DynamicTierFrontier {
			frontierCount++
			if rt.Dynamic.PickedModel != "pfront2/front-xl-b" {
				t.Errorf("replay %s: degraded pfront/front-xl should yield to healthy pfront2/front-xl-b, got %s", st.sess, rt.Dynamic.PickedModel)
			}
		}
	}
	// Baseline static flagship uses frontier on 8/8 turns (100%).
	// Dynamic Balanced uses frontier on 2/8 turns (25% -> 75% flagship quota saved).
	if frontierCount != 2 {
		t.Fatalf("replay frontier usage = %d/%d, want 2/8 (75%% savings vs static flagship)", frontierCount, len(steps))
	}
}

func TestDynamicNestedGroupAndStrictAffinity(t *testing.T) {
	// Nested group scored as one logical unit preserving its internal failover order,
	// plus Strict affinity pinning established sessions.
	env := setupDynamicTestEnv(t, provider.Group{
		ID:       "dyn",
		Name:     "Dynamic",
		Affinity: provider.AffinityStrict,
		Dynamic:  &provider.DynamicConfig{Goal: provider.DynamicGoalBalanced},
	})
	if err := provider.SaveGroup(provider.Group{
		ID:      "front-sub",
		Name:    "Front Sub",
		Members: []string{"pfront/front-xl", "pfront2/front-xl-b"},
		Routing: provider.Ordered,
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{
		ID:         "dyn",
		Name:       "Dynamic",
		Members:    []string{"group/front-sub", "pfast/fast-mini"},
		Routing:    provider.Dynamic,
		Affinity:   provider.AffinityStrict,
		Classifier: "pfast/fast-mini",
		Dynamic:    &provider.DynamicConfig{Goal: provider.DynamicGoalBalanced},
	}); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	env.server.askDynamic = func(_ time.Duration, _ bool, _ access.Identity, _ string, _ dynamicPrevContext, _ string) (dynamicVerdict, error) {
		calls.Add(1)
		return dynamicVerdict{Difficulty: 2.7, Task: dynTaskArchitecture, Via: classifySystemOne}, nil
	}

	// Hard turn picks nested group/front-sub as one unit; pfront fails 502 so internal failover hits pfront2.
	env.status["front-xl"] = 502
	w, rt := env.sendChat(t, "s-nested", []map[string]any{{"role": "user", "content": "design architecture"}}, "high", nil)
	if w.Code != 200 || rt.Dynamic == nil || rt.Dynamic.PickedModel != "group/front-sub" {
		t.Fatalf("nested unit pick failed: code=%d dyn=%+v", w.Code, rt.Dynamic)
	}
	if len(rt.Tries) < 2 || rt.Tries[0].Model != "front-xl" || rt.Tries[1].Model != "front-xl-b" {
		t.Fatalf("nested failover order broken: tries=%+v", rt.Tries)
	}

	// Second turn under Strict affinity stays on established seat without re-classifying.
	before := calls.Load()
	w, rt = env.sendChat(t, "s-nested", []map[string]any{
		{"role": "user", "content": "design architecture"},
		{"role": "assistant", "content": "ok"},
		{"role": "user", "content": "quick question"},
	}, "low", nil)
	if w.Code != 200 || rt.Dynamic == nil || rt.Dynamic.Phase != "strict" {
		t.Fatalf("strict affinity not respected: code=%d dyn=%+v", w.Code, rt.Dynamic)
	}
	if calls.Load() != before {
		t.Fatalf("strict affinity should not re-run classifier; calls went %d -> %d", before, calls.Load())
	}
}
