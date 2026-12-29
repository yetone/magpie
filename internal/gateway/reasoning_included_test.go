package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/tidwall/gjson"
)

// reasonedUp answers each turn as respUp does, its response naming the
// reasoning context held in ctx ("" names no reasoning object, "none" one
// with no context), streamed
// or whole as asked.
func reasonedUp(ctx *atomic.Value) *respUp { return reasonedUpThinking(ctx, "") }

// reasonedUpThinking is reasonedUp whose replies carry a reasoning item
// holding enc as its encrypted content, before the message, when enc is
// not "".
func reasonedUpThinking(ctx *atomic.Value, enc string) *respUp {
	u := &respUp{}
	u.reply = func(w http.ResponseWriter, r *http.Request, n int) {
		reasoning := ""
		switch c, _ := ctx.Load().(string); c {
		case "":
		case "none":
			reasoning = `,"reasoning":{"effort":"high","summary":null}`
		default:
			reasoning = `,"reasoning":{"effort":"high","context":"` + c + `"}`
		}
		id := fmt.Sprintf("resp_up%d", n)
		item := fmt.Sprintf(`{"type":"message","id":"msg_%d","role":"assistant","status":"completed","content":[{"type":"output_text","text":"answer %d"}]}`, n, n)
		items, thought := item, ""
		if enc != "" {
			thought = fmt.Sprintf(`{"type":"reasoning","id":"rs_%d","summary":[],"encrypted_content":"%s"}`, n, enc)
			items = thought + "," + item
		}
		done := `{"id":"` + id + `","object":"response","status":"completed","output":[` + items + `]` + reasoning + `,"usage":{"input_tokens":210262,"output_tokens":454,"total_tokens":210716,"output_tokens_details":{"reasoning_tokens":300}}}`
		if !gjson.GetBytes(u.body(n-1), "stream").Bool() {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, done)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		events := []string{`data: {"type":"response.created","response":{"id":"` + id + `","object":"response","status":"in_progress","output":[]` + reasoning + `}}`}
		if thought != "" {
			events = append(events, `data: {"type":"response.output_item.done","output_index":0,"item":`+thought+`}`)
		}
		at := 0
		if thought != "" {
			at = 1
		}
		events = append(events,
			fmt.Sprintf(`data: {"type":"response.output_text.delta","item_id":"msg_%d","output_index":%d,"content_index":0,"delta":"answer %d"}`, n, at, n),
			fmt.Sprintf(`data: {"type":"response.output_item.done","output_index":%d,"item":%s}`, at, item),
			`data: {"type":"response.completed","response":`+done+`}`)
		io.WriteString(w, sse(events...))
	}
	return u
}

// codexTurnOn posts a Codex turn on thread, its reply's header back.
func codexTurnOn(t *testing.T, thread string, stream bool) (int, http.Header, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	// as Codex asks: its tools, web_search among them, which a provider
	// that runs no search has translated on Responses, not relayed
	body := `{"model":"fake/m1","stream":` + fmt.Sprint(stream) + `,"store":false,"instructions":"You are Codex.",` +
		`"tools":[{"type":"function","name":"shell","description":"Runs a command","strict":false,"parameters":{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}},{"type":"web_search","external_web_access":false}],` +
		`"tool_choice":"auto","parallel_tool_calls":false,"reasoning":{"effort":"high","summary":"auto"},"include":["reasoning.encrypted_content"],"input":[` + userHi + `]}`
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
	req.Header.Set("User-Agent", "codex_cli_rs/0.177.1 (Mac OS 26.2.0; arm64) iTerm.app")
	req.Header.Set("originator", "codex_cli_rs")
	if thread != "" {
		req.Header.Set("thread-id", thread)
		req.Header.Set("x-client-request-id", thread)
		req.Header.Set("session-id", thread)
	}
	New().Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Result().Header, rec.Body.String()
}

// A turn's reply carries its reasoning's encrypted content, megabytes of
// it on a long turn: what its response says of the context is heard all
// the same, and the next turn says so.
func TestReasoningIncludedLearnedFromLargeReply(t *testing.T) {
	fresh(t)
	var ctx atomic.Value
	ctx.Store("all_turns")
	sockUp(t, reasonedUpThinking(&ctx, strings.Repeat("A", 2_300_000)))
	for i, stream := range []bool{true, true, false, true} {
		known := reasonedAll("fake/m1")
		code, h, body := codexTurnOn(t, "thread-big", stream)
		if code != 200 || !strings.Contains(body, "answer") {
			t.Fatalf("stream %v: %d %s", stream, code, regexp.MustCompile(`A{100,}`).ReplaceAllString(body, "A…"))
		}
		if got := h.Get(reasoningIncludedHeader); known != (got == "true") {
			t.Fatalf("turn %d (stream %v): known %v, said %q", i, stream, known, got)
		}
	}
	if !reasonedAll("fake/m1") {
		t.Fatal("a reply carrying megabytes of encrypted reasoning and naming all_turns wasn't heard")
	}
	if _, h, _ := codexTurnOn(t, "thread-big", true); h.Get(reasoningIncludedHeader) != "true" {
		t.Fatal("a reply carrying megabytes of encrypted reasoning, naming all_turns, didn't make the next Codex turn say x-reasoning-included")
	}
}

// A relay whose Responses reply names reasoning.context "all_turns"
// keeps every turn's reasoning and counts it in its input tokens; Codex
// read its usage as not counting it (no x-reasoning-included) and added
// its own estimate of that reasoning on top, so a 700k window compacted
// at 210k (#9984, #8822). Once the provider's model has said so, Codex's
// turns there carry the header, over HTTP streamed or whole, and after a
// restart (the file); a reply naming current_turn takes it back, and a
// reply naming no context leaves what was known.
func TestReasoningIncludedLearnedFromReply(t *testing.T) {
	fresh(t)
	var ctx atomic.Value
	ctx.Store("all_turns")
	sockUp(t, reasonedUp(&ctx))
	said := func(stream bool) bool {
		t.Helper()
		code, h, body := codexTurnOn(t, "thread-1", stream)
		if code != 200 {
			t.Fatalf("%d %s", code, body)
		}
		return h.Get("X-Reasoning-Included") != ""
	}
	if said(true) {
		t.Fatal("the header was said before the upstream said anything of its context")
	}
	if !said(true) {
		t.Fatal("a streamed reply naming all_turns didn't make the next Codex turn's reply say x-reasoning-included")
	}
	if !said(false) {
		t.Fatal("a whole reply of the same model lost the header")
	}
	b, err := os.ReadFile(reasonedPath())
	if err != nil {
		t.Fatal(err)
	}
	var f reasonedFile
	if err := json.Unmarshal(b, &f); err != nil || !f.Models["fake/m1"].All || f.Threads["thread-1"].Model != "fake/m1" {
		t.Fatalf("reasoning-included.json = %s (%v)", b, err)
	}
	// a restart reads what was said from the file
	reasoned.Lock()
	reasoned.from, reasoned.f = "", reasonedFile{}
	reasoned.Unlock()
	ctx.Store("")
	if !said(true) {
		t.Fatal("after a restart the first turn lost the header its model had said")
	}
	if !said(true) {
		t.Fatal("a reply naming no context took the header back")
	}
	ctx.Store("current_turn")
	said(true) // said before this reply's context was heard
	if said(true) {
		t.Fatal("a reply naming current_turn left the header on: its usage doesn't count earlier turns' reasoning")
	}
	if said(false) {
		t.Fatal("a whole reply had the header after current_turn")
	}
	// another client's request is not Codex's: nothing is said for it
	ctx.Store("all_turns")
	said(true)
	if !said(true) {
		t.Fatal("all_turns again didn't bring the header back")
	}
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"fake/m1","stream":true,"input":"hi"}`)))
	if rec.Code != 200 || rec.Result().Header.Get("X-Reasoning-Included") != "" {
		t.Fatalf("a request that isn't Codex's was told x-reasoning-included (%d)", rec.Code)
	}
	// a reasoning object naming no context is the API's default,
	// current_turn: the claim goes
	ctx.Store("none")
	said(true)
	if said(true) {
		t.Fatal("a reasoning object naming no context left the header on")
	}
}

// Another client's conversations are none of Codex's: each new one was
// noted, and reasoning-included.json written whole for it. Under 20
// requests a second of OpenAI's Python client, each with a session_id,
// that was ~1200 writes a minute (abcd___1 on Discord measured a gateway
// writing 303 GB in 17 days). Nothing is noted, nothing written.
func TestReasoningIncludedNotWrittenForOtherClients(t *testing.T) {
	fresh(t)
	var ctx atomic.Value
	ctx.Store("all_turns")
	sockUp(t, reasonedUp(&ctx))
	for i := range 5 {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"fake/m1","stream":true,"input":"hi"}`))
		req.Header.Set("User-Agent", "OpenAI/Python 1.40.0")
		req.Header.Set("session_id", fmt.Sprintf("conv-%d", i))
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
	}
	if b, err := os.ReadFile(reasonedPath()); err == nil {
		t.Fatalf("requests that aren't Codex's wrote reasoning-included.json: %s", b)
	}
	reasoned.Lock()
	reasonedLoad() // this HOME's, not a test's before
	n := len(reasoned.f.Threads)
	reasoned.Unlock()
	if n != 0 {
		t.Fatalf("%d conversations of another client noted", n)
	}
}

// A ChatGPT account's turns are as they were: magpie says nothing of
// their reasoning, whatever the backend's reply names.
func TestReasoningIncludedNotOnChatGPT(t *testing.T) {
	fresh(t)
	chatgpt(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		item := `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}`
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"resp_c1"}}`,
			`data: {"type":"response.output_item.done","output_index":0,"item":`+item+`}`,
			`data: {"type":"response.completed","response":{"id":"resp_c1","reasoning":{"context":"all_turns"},"usage":{"input_tokens":9,"output_tokens":2}}}`))
	})
	for i := range 3 {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-5.5","stream":true,"store":false,"input":[`+userHi+`]}`))
		req.Header.Set("Authorization", "Bearer chatgpt-token")
		req.Header.Set("chatgpt-account-id", "acct-1")
		req.Header.Set("User-Agent", "codex_cli_rs/0.177.1")
		req.Header.Set("thread-id", "thread-c")
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		if rec.Result().Header.Get("X-Reasoning-Included") != "" {
			t.Fatalf("turn %d on a ChatGPT account was told x-reasoning-included by magpie", i)
		}
	}
}

// Over Codex's socket the header is read on the upgrade's reply alone:
// the upgrade says it for a thread whose last turn went to a model that
// counts every turn's reasoning, and a turn that finds magpie now says
// otherwise than its upgrade ends the socket once it is answered, for
// Codex to open another that says it as it is.
func TestReasoningIncludedOnSocketUpgrade(t *testing.T) {
	fresh(t)
	var ctx atomic.Value
	ctx.Store("all_turns")
	sockUp(t, reasonedUp(&ctx))
	s, ts := sockServer(t)
	h := http.Header{"User-Agent": {"codex_cli_rs/0.177.1"}, "originator": {"codex_cli_rs"},
		"Openai-Beta": {"responses_websockets=2026-02-06"}, "thread-id": {"thread-s"}, "x-client-request-id": {"thread-s"}}
	c, resp, err := dialSock(t, ts, "/v1/responses", h)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Header.Get("X-Reasoning-Included") != "" {
		t.Fatal("a new thread's upgrade said x-reasoning-included")
	}
	if got := c.turn(create("", userHi)); last(got).Get("type").String() != "response.completed" {
		t.Fatalf("%v", got)
	}
	// the turn found its model counts every turn's reasoning: the socket
	// whose upgrade said otherwise ends
	closedAfterTurn(t, c, "the socket stayed open with its upgrade's word wrong")
	c, resp, err = dialSock(t, ts, "/v1/responses", h)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Header.Get("X-Reasoning-Included") == "" {
		t.Fatal("the thread's next upgrade didn't say x-reasoning-included")
	}
	got := c.turn(create("", userHi))
	got = c.turn(create(last(got).Get("response.id").String(), userMore))
	if last(got).Get("type").String() != "response.completed" {
		t.Fatalf("a socket whose upgrade said it as it is didn't go on: %v", got)
	}
	// what a turn heard is kept after its answer is out: this one's would
	// come after the next turn's, and the model be one that counts every
	// turn's again (#10659)
	c.c.CloseNow()
	soon(t, "the sockets' ends", func() bool {
		s.sockets.mu.Lock()
		defer s.sockets.mu.Unlock()
		return len(s.sockets.m) == 0
	})
	// another thread is new: its upgrade says nothing
	h.Set("thread-id", "thread-t")
	h.Set("x-client-request-id", "thread-t")
	if _, resp, err = dialSock(t, ts, "/v1/responses", h); err != nil {
		t.Fatal(err)
	} else if resp.Header.Get("X-Reasoning-Included") != "" {
		t.Fatal("another thread's upgrade said x-reasoning-included")
	}
	// the model now names current_turn: the socket that said it ends
	// after the turn that heard it
	ctx.Store("current_turn")
	h.Set("thread-id", "thread-s")
	h.Set("x-client-request-id", "thread-s")
	c, resp, err = dialSock(t, ts, "/v1/responses", h)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Header.Get("X-Reasoning-Included") == "" {
		t.Fatal("the thread's upgrade lost the header before anything changed")
	}
	c.turn(create("", userHi))
	closedAfterTurn(t, c, "the socket stayed open saying x-reasoning-included after current_turn")
	if _, resp, err = dialSock(t, ts, "/v1/responses", h); err != nil {
		t.Fatal(err)
	} else if resp.Header.Get("X-Reasoning-Included") != "" {
		t.Fatal("the upgrade after current_turn said x-reasoning-included")
	}
}

// closedAfterTurn is that magpie closed the socket, normally, once its
// turn was answered: not a read that ran out of time.
func closedAfterTurn(t *testing.T, c *sockClient, why string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, b, err := c.c.Read(ctx)
	if st := websocket.CloseStatus(err); st != websocket.StatusNormalClosure {
		t.Fatalf("%s: read %q, %v (close status %v)", why, b, err, st)
	}
}
