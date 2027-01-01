package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/memdistill"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// distillView is the Memory tab's "learn from conversations" row: the
// switch, the model picked and the automatic one, the models to pick
// from, the last run, and whether one is going.
type distillView struct {
	memdistill.State
	Auto       string     `json:"auto"`
	Models     []modelRef `json:"models"`
	Running    bool       `json:"running"`
	CanRunHere bool       `json:"canRunHere"`
	// Dreaming is a tidy going (Running is conversations being read)
	Dreaming bool `json:"dreaming"`
	// Efforts are the reasoning levels of the model in use (picked or
	// automatic), weakest first, none when they aren't known; EffortNow
	// the picked Effort fitted to them
	Efforts   []string `json:"efforts,omitempty"`
	EffortNow string   `json:"effortNow,omitempty"`
	// Ranges are the ranges, in days, reading can look back (All -1)
	Ranges []int `json:"ranges"`
	// Doing of Of are the run going's progress, 0 of 0 with none
	Doing int `json:"doing,omitempty"`
	Of    int `json:"of,omitempty"`
}

func readDistill() (*distillView, error) {
	st, err := memdistill.Load()
	if err != nil {
		return nil, err
	}
	st.Done, st.Cursors, st.DreamCut = nil, nil, nil // the marks and cursors are the run's, not the page's
	release := provider.Unwaited()                   // shown, not asked: no wait for an account never read (#12168)
	auto := distillAuto()
	release()
	v := &distillView{State: st, Auto: auto, Models: []modelRef{}, Running: memdistill.Running() && !memdistill.Dreaming(), Dreaming: memdistill.Dreaming(), Ranges: memdistill.Ranges}
	// a magpie that doesn't serve the gateway can't read or tidy: its
	// page says which one does instead of offering buttons that fail (#8204)
	v.CanRunHere = served.Load() != nil
	if v.Running {
		v.Doing, v.Of = memdistill.Progress()
	}
	inUse := st.Model
	if inUse == "" {
		inUse = v.Auto
	}
	if inUse != "" {
		v.Efforts, v.EffortNow = gateway.ModelEfforts(inUse), gateway.SideEffort(inUse, st.Effort)
	}
	v.Models = servedModels()
	return v, nil
}

// servedModels are the models a side job can be sent to through the
// gateway: a ready subscription's (not one that only decides) and each
// routing group's, the group named in place of a provider; each
// provider's the newest first (elis_pina on X)
func servedModels() []modelRef {
	ms := []modelRef{}
	for _, e := range provider.NewestFirst(provider.Served()) {
		if e.Group != "" || e.Provider.Ready() && !e.Provider.DecideOnly() {
			m := modelRef{ID: e.ID, Name: e.Name, Provider: e.Provider.ID, PName: e.Provider.Shown(), Icon: e.Provider.Icon, Context: e.Context}
			if e.Group != "" {
				m.Provider, m.PName, m.Icons = "", e.Group, e.Icons
			}
			ms = append(ms, m)
		}
	}
	shownRefs(settings.Shared(), ms)
	return ms
}

// distillAuto is the model conversations are read with when none is
// picked: the small model magpie picks to describe images, one of the
// user's own subscriptions first (gateway.AutoVision).
func distillAuto() string { return gateway.AutoVision() }

// distillComplete sends one request through the gateway this process
// serves, as any agent's goes: routed, masked and counted, under the
// memory agent's name, asked to reason at effort when one is picked,
// otherwise with thinking off where the model goes without (completeAs;
// RealZeroP27 on X, #6731; #8874).
func distillComplete(ctx context.Context, model, effort, system, user string) (string, error) {
	return completeVia(served.Load(), ctx, model, effort, system, user)
}

// completeThrough is distillComplete through the gateway gw gives at
// each request: `magpie serve`'s own, which isn't served.
func completeThrough(gw func() *gateway.Server) memdistill.Complete {
	return func(ctx context.Context, model, effort, system, user string) (string, error) {
		return completeVia(gw(), ctx, model, effort, system, user)
	}
}

// distillReplyLimit is a side call's reply limit before room for thinking:
// the tidy's plan is ~1.2–1.5k tokens. A tidy that shows many memories
// has more (memdistill.ReplyRoom).
const distillReplyLimit = 4096

// sideWait is how long a side call's vendor has to answer each time the
// request goes out to it: a model thinking without end used to be waited
// on for the whole request, 6 minutes at max (#8874). Past it the call
// counts as cut.
var sideWait = 120 * time.Second

// sideWaitTokens is the reply limit sideWait is for, the largest asked of
// a model by default: a call with more room has as much longer, or a model
// too slow to write it all in sideWait never could (the tidy that took
// 15447 tokens took 105 seconds, #10705).
const sideWaitTokens = 8192

// sideWaitFor is how long a side call with room for a reply of n tokens waits
// for its vendor, inside the ten minutes the gateway gives any vendor to
// begin (a whole tidy's request has under five).
func sideWaitFor(n int) time.Duration {
	return max(sideWait, (sideWait * time.Duration(n) / sideWaitTokens).Round(time.Second))
}

// askMode is how a side call asks the model to reason.
type askMode int

const (
	// askLevel: at the level picked for it (WithSideEffortIn)
	askLevel askMode = iota
	// askOff: with thinking turned off (WithSideOff)
	askOff
	// askLeast: at its least level with thinking on, with room for it
	// (WithSideLeast), for a model that can't be asked with it off
	askLeast
)

func completeVia(gw *gateway.Server, ctx context.Context, model, effort, system, user string) (string, error) {
	return completeAs(gw, memdistill.Agent, "", ctx, model, effort, system, user)
}

// completeAs is completeVia sent as agent: memdistill.Agent for memory's
// work, gateway.OwnAgent for magpie's other own asks. ua, when given, is
// the User-Agent the ask goes with, which names what it is for on its
// row (gateway.TranslateAgent, gateway.GroupDraftAgent): an own ask with
// none was a bare "magpie" row (Mikael on Discord). It is asked in the
// API the model's provider is asked it on (gateway.AskProtocol), as an
// agent speaking that API asks it: before, every ask was Anthropic's
// Messages, which the gateway translated for a Chat or Responses
// provider, and a vendor that refused what the translation adds turned
// every one away (Timzevk on X).
//
// With no level picked, or none, thinking is turned off (WithSideOff).
// A model that refuses that, or thinks anyway until its reply is cut with
// nothing said, is remembered (SideOffFailed) and asked at its least
// level with room (WithSideLeast), now and from then on. Before, the
// default asked a model without none its lowest level, and glm-5.4,
// whose thinking that level doesn't bound, filled every reply (#8874).
// A reply cut with nothing said at a picked level, or one that took
// longer than sideWait, is asked once more with thinking off, at
// distillReplyLimit and temperature 0, where the model can go without.
// Until then the gateway asks nobody else at that level (CutAskedLower),
// and the later requests of the same reading or tidy begin with thinking
// off (memdistill.Lower, #11807).
//
// The nightly tidy's requests say how much room the memories they show
// need (memdistill.ReplyRoom), and every limit above but that last one is
// at least that, from the first ask on: at 4096, and at the 8192 of the
// least level, a model that thinks 15k tokens over 120 memories was cut
// every night (gzoldou, #10705). It is what the memories need, not what
// the model can write: glm-5.4 fills any limit. A vendor that turns the
// larger limit away is asked at the usual one, and a model that spent it
// at a picked level and then answered with thinking off is not given it
// at a picked level again (gateway.SideRoomSpent). A call that ends cut
// or out of time fails with memdistill.Cut.
func completeAs(gw *gateway.Server, agent, ua string, ctx context.Context, model, effort, system, user string) (string, error) {
	if gw == nil {
		return "", errors.New("the gateway isn't served by this magpie")
	}
	proto := gw.AskProtocol(model)
	mode := askLevel
	if effort == "" || effort == "none" {
		mode = askOff
		if !gw.SideOffTaken(proto, model) {
			mode = askLeast
		}
	}
	// cool: asked again with thinking off after a picked level; spent: that
	// level had the tidy's room
	cool, retried, spent := false, false, false
	if mode == askLevel && memdistill.Lowered(ctx) && gw.SideOffTaken(proto, model) {
		// an earlier request of this reading or tidy was cut at that
		// level: this one begins where that one was answered (#11807)
		mode, cool, retried = askOff, true, true
	}
	tidy := memdistill.ReplyRoom(ctx) > 0
	room := gateway.SideRoom(model, memdistill.ReplyRoom(ctx))
	var last []byte // the ask that was cut, and what it failed with
	var lastErr error
	for {
		body, path, err := askBody(proto, model, distillReplyLimit, system, user)
		if err != nil {
			return "", err
		}
		switch mode {
		case askLevel:
			body = gateway.WithSideEffortIn(proto, body, model, effort)
		case askOff:
			body = gateway.WithSideOff(proto, body, model)
		case askLeast:
			body = gateway.WithSideLeast(proto, body, model)
		}
		// the room the tidy asks for, where this try has it: not with
		// thinking off after a picked level, nor at a level that spent it
		// before while thinking off can still be asked
		actx, wait, raised := ctx, sideWait, false
		if !(mode == askOff && cool || mode == askLevel && !gw.SideRoomTaken(proto, model) && gw.SideOffTaken(proto, model)) {
			body, raised = gateway.WithSideRoom(proto, body, room)
			wait = sideWaitFor(room)
		}
		if retried && bytes.Equal(body, last) {
			// a model whose levels aren't known, with the room already:
			// the same words would be cut the same
			return "", lastErr
		}
		if cool {
			body, err = withTemperature(body, 0)
			if err != nil {
				return "", err
			}
			// magpie's own temperature, left out where the model
			// refuses it (gateway.OwnSampling)
			actx = gateway.OwnSampling(ctx)
		}
		if mode == askLevel && !retried && gw.SideOffTaken(proto, model) {
			// cut, it is asked again below with thinking off
			actx = gateway.CutAskedLower(actx)
		}
		rec, timedOut, err := sendAsk(gw, agent, ua, actx, proto, path, body, wait)
		if err != nil {
			return "", err
		}
		if !timedOut && raised && gateway.SideRoomRefused(rec.Code, rec.Body.Bytes()) {
			room = 0
			continue
		}
		if !timedOut && rec.Code != http.StatusOK && mode == askOff && gateway.SideOffRefused(rec.Code, rec.Body.Bytes()) {
			// the model must think: from now on at its least
			gw.SideOffFailed(proto, model)
			mode = askLeast
			continue
		}
		// what the call gives when it isn't asked again
		var text string
		var failed error
		cut := false
		switch {
		case timedOut:
			cut, failed = true, fmt.Errorf("%s gave no answer in %s", model, wait)
		case rec.Code != http.StatusOK:
			// the gateway fails a reply cut at its length with no text
			// (cutVoidFailed) rather than passing it on as max_tokens
			cut, failed = voidCut(rec) != "", askFailed(rec)
		default:
			var stop string
			if text, stop, err = askReply(proto, rec.Body.Bytes()); err != nil {
				return "", err
			}
			cut = stop == "max_tokens" && strings.TrimSpace(text) == ""
			if cut && tidy {
				failed = fmt.Errorf("%s spent its whole reply limit and said nothing", model)
			}
		}
		if cut && failed != nil {
			failed = memdistill.Cut{Err: failed}
		}
		if mode == askOff && spent && failed == nil {
			gw.SideRoomSpent(proto, model)
		}
		if mode == askOff && cool && failed == nil && !cut {
			memdistill.Lower(ctx)
		}
		if !cut || retried {
			return text, failed
		}
		retried, last, lastErr = true, body, failed
		switch {
		case mode == askOff && !timedOut:
			// it thought with thinking off: at its least, with room for
			// it, now and from now on
			gw.SideOffFailed(proto, model)
			mode = askLeast
		case mode == askLevel && gw.SideOffTaken(proto, model):
			mode, cool, spent = askOff, true, raised
		default:
			// slow with thinking off, which says nothing of its thinking,
			// or a model that can't go without: left for another time
			return text, failed
		}
	}
}

// sendAsk sends a side call's body through gw as agent, waiting wait
// for the vendor (gateway.SideDeadline): timedOut when that ran out, not
// ctx.
func sendAsk(gw *gateway.Server, agent, ua string, ctx context.Context, proto provider.Protocol, path string, body []byte, wait time.Duration) (*httptest.ResponseRecorder, bool, error) {
	wctx, cancel := gateway.SideDeadline(ctx, agent+" request", wait)
	defer cancel()
	req, err := http.NewRequestWithContext(wctx, "POST", gateway.URL()+path, strings.NewReader(string(body)))
	if err != nil {
		return nil, false, err
	}
	req.RemoteAddr = "127.0.0.1:0"
	req.Header.Set("Content-Type", "application/json")
	if ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	if proto == provider.Anthropic {
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("x-api-key", gateway.TokenFor(agent))
	} else {
		req.Header.Set("Authorization", "Bearer "+gateway.TokenFor(agent))
	}
	rec := httptest.NewRecorder()
	gw.Handler().ServeHTTP(rec, req)
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	return rec, gateway.SideTimedOut(wctx), nil
}

// askFailed is the error of a side call the gateway failed: its status
// and the message it gave.
func askFailed(rec *httptest.ResponseRecorder) error {
	msg := strings.TrimSpace(rec.Body.String())
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &e) == nil && e.Error.Message != "" {
		msg = e.Error.Message
	}
	if len(msg) > 300 {
		msg = msg[:300] + "…"
	}
	return fmt.Errorf("%d: %s", rec.Code, msg)
}

// withTemperature is a side call's body asked at temperature t.
func withTemperature(body []byte, t float64) ([]byte, error) {
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, err
	}
	v["temperature"] = t
	return json.Marshal(v)
}

// askBody is completeAs's request in proto's API, and the gateway path
// it goes to: the system prompt and one user message, answered in at
// most limit tokens, in one reply (not streamed).
func askBody(proto provider.Protocol, model string, limit int, system, user string) ([]byte, string, error) {
	switch proto {
	case provider.Chat:
		var msgs []map[string]any
		if system != "" {
			msgs = append(msgs, map[string]any{"role": "system", "content": system})
		}
		msgs = append(msgs, map[string]any{"role": "user", "content": user})
		b, err := json.Marshal(map[string]any{"model": model, "max_tokens": limit, "messages": msgs})
		return b, "/v1/chat/completions", err
	case provider.Responses:
		v := map[string]any{"model": model, "max_output_tokens": limit, "store": false,
			"input": []map[string]any{{"role": "user", "content": user}}}
		if system != "" {
			v["instructions"] = system
		}
		b, err := json.Marshal(v)
		return b, "/v1/responses", err
	}
	b, err := json.Marshal(map[string]any{
		"model": model, "max_tokens": limit, "system": system,
		"messages": []map[string]any{{"role": "user", "content": user}},
	})
	return b, "/v1/messages", err
}

// askReply is the text of a reply in proto's API, and its stop reason in
// Anthropic's words: "max_tokens" for one cut at its length. A Chat
// reply's leading block of thinking (<think>…</think>), which a relay
// passes on as the vendor wrote it, is not its text.
func askReply(proto provider.Protocol, body []byte) (string, string, error) {
	switch proto {
	case provider.Chat:
		var out struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			return "", "", fmt.Errorf("a reply that isn't a chat completion: %w", err)
		}
		if len(out.Choices) == 0 {
			return "", "", nil
		}
		c := out.Choices[0]
		stop := c.FinishReason
		if stop == "length" {
			stop = "max_tokens"
		}
		return withoutLeadingThought(c.Message.Content), stop, nil
	case provider.Responses:
		var out struct {
			Status            string `json:"status"`
			IncompleteDetails *struct {
				Reason string `json:"reason"`
			} `json:"incomplete_details"`
			Output []struct {
				Type    string `json:"type"`
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"output"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			return "", "", fmt.Errorf("a reply that isn't a response: %w", err)
		}
		var b strings.Builder
		for _, o := range out.Output {
			if o.Type != "message" {
				continue
			}
			for _, c := range o.Content {
				if c.Type == "output_text" {
					b.WriteString(c.Text)
				}
			}
		}
		stop := out.Status
		if d := out.IncompleteDetails; d != nil && d.Reason == "max_output_tokens" {
			stop = "max_tokens"
		}
		return b.String(), stop, nil
	}
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", "", fmt.Errorf("a reply that isn't a message: %w", err)
	}
	var b strings.Builder
	for _, c := range out.Content {
		if c.Type == "text" {
			b.WriteString(c.Text)
		}
	}
	return b.String(), out.StopReason, nil
}

// withoutLeadingThought is text without a block of thinking at its head,
// between the tags the gateway's Chat decoder reads one between.
func withoutLeadingThought(text string) string {
	lead := strings.TrimLeft(text, " \t\r\n")
	for _, tag := range [][2]string{{"<think>", "</think>"}, {"<thinking>", "</thinking>"}, {"<thought>", "</thought>"}} {
		if strings.HasPrefix(lead, tag[0]) {
			if i := strings.Index(lead, tag[1]); i >= 0 {
				return strings.TrimLeft(lead[i+len(tag[1]):], " \t\r\n")
			}
		}
	}
	return text
}

// voidCut is the stop reason of a failed reply that the gateway says was
// cut at its length having said nothing, "" for any other failure.
func voidCut(rec *httptest.ResponseRecorder) string {
	if gateway.CutVoid(rec.Body.Bytes()) {
		return "max_tokens"
	}
	return ""
}

// keepDistilling reads conversations into memory while ctx lasts, a few
// minutes after start and then every hour, through the gateway gw gives,
// and only while it gives one (memdistill.Keep's serves); retention and
// the nightly tidy go with it.
func keepDistilling(ctx context.Context, gw func() *gateway.Server) {
	memdistill.Keep(ctx, MemoryFirst, time.Hour, distillAuto, completeThrough(gw), func() bool { return gw() != nil })
}

// MemoryFirst is how long after a backend starts memory is first kept; a
// variable for tests.
var MemoryFirst = 5 * time.Minute

// memoryKept is closed once the memory workers the backend started
// (startBackend) have returned; a variable for tests.
var memoryKept <-chan struct{}

// keepMemory keeps memory while ctx lasts, as every backend does, the
// app's, magpie web's and magpie serve's alike: conversations read, the
// nightly tidy and retention (keepDistilling), and the memories read for
// search by meaning (keepEmbedding). Before, only the app started them,
// so a headless magpie web or magpie serve never read a conversation,
// tidied, pruned or read a memory for search by meaning on its own
// (#7399, #6113). gw gives the gateway this process serves, nil while
// another magpie has it. The channel is closed once both have returned,
// after ctx ends.
func keepMemory(ctx context.Context, gw func() *gateway.Server) <-chan struct{} {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		// what an import left To review before imports were kept goes
		// in use at start, not an hour on (ApocalypseYun on X)
		if n, err := memory.KeepImports(); err != nil {
			log.Println("memory: keeping imports:", err)
		} else if n > 0 {
			log.Printf("memory: %d imported memories in use", n)
		}
		keepDistilling(ctx, gw)
	}()
	go func() {
		defer wg.Done()
		keepEmbedding(ctx)
	}()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	return done
}

// KeepMemory is keepMemory for `magpie serve`, which serves gw itself
// without the app's backend.
func KeepMemory(ctx context.Context, gw *gateway.Server) <-chan struct{} {
	return keepMemory(ctx, func() *gateway.Server { return gw })
}

// distillNow reads every conversation due in the background, for the
// switch turned on, a model or a longer range picked, and the Read now
// button; the tab polls while it runs, and Stop ends it (RealZeroP27 on
// X: the hourly 10 read 400 in 40 hours).
var distillNow = func() {
	go memdistill.ReadAll(backendCtx, distillAuto(), distillComplete)
}

// distillStop ends the run going.
var distillStop = memdistill.Stop

func memoryDistillRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/memory/distill", func(rw http.ResponseWriter, r *http.Request) {
		v, err := readDistill()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// {on, model, effort?, days?, keep?}: switched or a model picked;
	// switched on, it reads at once. effort and days, when sent, pick the
	// reasoning level and how far back it reads; a longer range reads at
	// once too. keep, when sent, puts what is found in use at once
	// (memdistill.SetKeep, #8712)
	mux.HandleFunc("POST /api/memory/distill", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			On     bool    `json:"on"`
			Model  string  `json:"model"`
			Effort *string `json:"effort"`
			Days   *int    `json:"days"`
			Keep   *bool   `json:"keep"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if in.Model != "" && !strings.Contains(in.Model, "/") {
			fail(rw, fmt.Errorf("a model's id such as codex/gpt-5.5, not %q", in.Model))
			return
		}
		was, _ := memdistill.Load()
		if in.Effort != nil {
			if _, err := memdistill.SetEffort(*in.Effort); err != nil {
				fail(rw, err)
				return
			}
		}
		if in.Keep != nil {
			if _, err := memdistill.SetKeep(*in.Keep); err != nil {
				fail(rw, err)
				return
			}
		}
		longer := false
		if in.Days != nil {
			st, err := memdistill.SetRange(*in.Days)
			if err != nil {
				fail(rw, err)
				return
			}
			longer = st.Since.Before(was.Since)
		}
		if _, err := memdistill.Set(in.On, in.Model); err != nil {
			fail(rw, err)
			return
		}
		read := served.Load() != nil && in.On && (!was.On || was.Model != in.Model || longer)
		if read {
			distillNow()
		}
		v, err := readDistill()
		if err != nil {
			fail(rw, err)
			return
		}
		v.Running = v.Running || read
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/memory/distill/run", func(rw http.ResponseWriter, r *http.Request) {
		if served.Load() == nil {
			adminError(rw, http.StatusConflict, "the gateway isn't served by this magpie")
			return
		}
		distillNow()
		v, err := readDistill()
		if err != nil {
			fail(rw, err)
			return
		}
		v.Running = true
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/memory/distill/stop", func(rw http.ResponseWriter, r *http.Request) {
		distillStop()
		v, err := readDistill()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// {on}: the nightly tidy switched; the first is due at the next night
	mux.HandleFunc("POST /api/memory/dream", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if _, err := memdistill.SetDream(in.On); err != nil {
			fail(rw, err)
			return
		}
		v, err := readDistill()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/memory/dream/run", func(rw http.ResponseWriter, r *http.Request) {
		if served.Load() == nil {
			adminError(rw, http.StatusConflict, "the gateway isn't served by this magpie")
			return
		}
		dreamNow()
		v, err := readDistill()
		if err != nil {
			fail(rw, err)
			return
		}
		v.Dreaming, v.Running = true, false
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/memory/dream/undo", func(rw http.ResponseWriter, r *http.Request) {
		if _, err := memdistill.Undo(); err != nil {
			fail(rw, err)
			return
		}
		v, err := readDistill()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
}

// dreamNow tidies memory in the background, for the Tidy now button.
var dreamNow = func() {
	go memdistill.Dream(backendCtx, distillAuto(), distillComplete)
}
