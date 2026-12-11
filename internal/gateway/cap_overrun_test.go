package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// accountsBackend is a ChatGPT backend with several accounts, by
// chatgpt-account-id, each turn spending what cost says of its five hours
// for the request's body, counted as the turn ends. It tells the usage as
// ChatGPT does: in whole percents, in the x-codex-* headers of a reply as
// it begins (without its own turn), and at /wham/usage.
type accountsBackend struct {
	mu         sync.Mutex
	used       map[string]float64
	turns      map[string]int
	cost       func(body []byte) float64
	five, week int64
	// failRead, when set, is the one read of /wham/usage, counted from 1,
	// that answers 500
	failRead, reads int
	// turnGate and readGate, when set, hold a turn before what it spends
	// is counted, and a read of /wham/usage once it took what it tells,
	// till they are closed
	turnGate, readGate chan struct{}
	// compacts counts the native compactions asked of it
	compacts int
}

func newAccountsBackend(t *testing.T, used map[string]float64, cost func([]byte) float64, hold time.Duration) *accountsBackend {
	t.Helper()
	now := time.Now()
	b := &accountsBackend{used: used, turns: map[string]int{}, cost: cost,
		five: now.Add(2 * time.Hour).Unix(), week: now.Add(4 * 24 * time.Hour).Unix()}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		acct := r.Header.Get("chatgpt-account-id")
		switch r.URL.Path {
		case "/backend-api/codex/responses":
			body, _ := io.ReadAll(r.Body)
			b.mu.Lock()
			told := math.Floor(b.used[acct])
			if told >= 100 {
				b.mu.Unlock()
				w.WriteHeader(429)
				io.WriteString(w, `{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached","resets_in_seconds":7200}}`)
				return
			}
			b.turns[acct]++
			b.mu.Unlock()
			w.Header().Set("x-codex-primary-used-percent", strconv.FormatFloat(told, 'f', -1, 64))
			w.Header().Set("x-codex-primary-window-minutes", "300")
			w.Header().Set("x-codex-primary-reset-at", jsonInt(b.five))
			w.Header().Set("x-codex-secondary-used-percent", "10")
			w.Header().Set("x-codex-secondary-window-minutes", "10080")
			w.Header().Set("x-codex-secondary-reset-at", jsonInt(b.week))
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`))
			w.(http.Flusher).Flush()
			select {
			case <-time.After(hold):
			case <-r.Context().Done():
			}
			b.mu.Lock()
			gate := b.turnGate
			b.mu.Unlock()
			if gate != nil {
				<-gate
			}
			b.mu.Lock()
			b.used[acct] += b.cost(body)
			b.mu.Unlock()
			io.WriteString(w, sse(`data: {"type":"response.output_text.delta","delta":"pong"}`,
				`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":1}}}`))
		case "/backend-api/codex/responses/compact":
			io.ReadAll(r.Body)
			b.mu.Lock()
			b.compacts++
			b.mu.Unlock()
			io.WriteString(w, `{"output":[{"type":"compaction","encrypted_content":"gAAAAAx"}]}`)
		case "/backend-api/wham/usage":
			b.mu.Lock()
			told := math.Floor(b.used[acct])
			b.reads++
			fail := b.reads == b.failRead
			gate := b.readGate
			b.mu.Unlock()
			if gate != nil {
				<-gate
			}
			if fail {
				w.WriteHeader(500)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"plan_type": "plus",
				"rate_limit": map[string]any{"allowed": true,
					"primary_window":   map[string]any{"used_percent": told, "limit_window_seconds": 18000, "reset_at": b.five},
					"secondary_window": map[string]any{"used_percent": 10, "limit_window_seconds": 604800, "reset_at": b.week}}})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	return b
}

// capOverrun has sessions send turns at once, size(session, turn) bytes
// of input each, through the signed-in account capped at 90% from start
// (and the spares, uncapped), each till one is refused, and fails
// when the capped one spent past its cap: by more than the point its
// reading in whole percents may be under what it has spent.
func capOverrun(t *testing.T, sessions int, start float64, cost func([]byte) float64, size func(session, turn int) int, spares ...string) {
	t.Helper()
	capOverrunFailing(t, 0, sessions, start, cost, size, spares...)
}

// capOverrunFailing is capOverrun with the failRead-th read of the
// account's usage answering 500.
func capOverrunFailing(t *testing.T, failRead, sessions int, start float64, cost func([]byte) float64, size func(session, turn int) int, spares ...string) {
	t.Helper()
	codexSignedIn(t, spares...)
	const capAt = 90
	used := map[string]float64{"acct-1": start}
	for i := range spares {
		used[fmt.Sprintf("acct-%d", i+2)] = start
	}
	b := newAccountsBackend(t, used, cost, 40*time.Millisecond)
	b.mu.Lock()
	b.failRead = failRead
	b.mu.Unlock()
	t.Cleanup(func() {
		// a refused turn has the account read again, which outlives it:
		// done before CodexBase is put back
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		provider.LoginReadsDone(ctx)
	})
	nearCapAccounts(t, capAt, start, spares...)
	srv := New()
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for s := range sessions {
		wg.Go(func() {
			for n := range 60 {
				rec := httptest.NewRecorder()
				body := fmt.Sprintf(`{"model":"gpt-5.5","stream":true,"input":%q}`, strings.Repeat("x", size(s, n)))
				req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer chatgpt-token")
				req.Header.Set("chatgpt-account-id", "acct-1")
				srv.Handler().ServeHTTP(rec, req)
				mu.Lock()
				codes[rec.Code]++
				mu.Unlock()
				if rec.Code != 200 {
					return
				}
			}
		})
	}
	wg.Wait()
	b.mu.Lock()
	got, turns := b.used["acct-1"], maps.Clone(b.turns)
	b.mu.Unlock()
	t.Logf("turns %v, codes %v, used %.2f%%", turns, codes, got)
	if got > capAt+1 {
		t.Fatalf("used %.2f%% of a %d%% cap (codes %v, turns %v); want at most %d%%", got, capAt, codes, turns, capAt+1)
	}
	if turns["acct-1"] == 0 {
		t.Fatal("the capped account took no turn")
	}
}

// Every turn spends four points, as a long conversation's turn does on
// ChatGPT Plus, with nothing learned yet of what a turn there spends (a
// magpie just started): the five sessions' turns, and the next five, all
// went before any reading had what one spent, and took the account from
// 60% to 92-96% of its 90% cap.
func TestCapOverrunHeavyTurns(t *testing.T) {
	capOverrun(t, 5, 60, func([]byte) float64 { return 4 }, func(int, int) int { return 10 })
}

// A read of the usage that fails keeps the reading before it (keepLast),
// and ReadUsageNow still says one came back. Near its cap, a turn waits
// for the turns out on the account and reads the usage again; counted as
// a reading with those turns in it, the kept one said they spent nothing,
// and an eighth four-point turn took the account to 92% of its 90% cap
// (#9137, ubuntu CI's race job). A turn taking its lane also counted the
// turns finished before it as in the reading at once, before its reply
// had told the usage, so after a failed read the turns behind it went on
// a reading that held none of them: a Codex turn's claim now waits for
// its reply's headers (toldReading). Each read after the first (the one
// capOverrun waits for) fails in turn here.
func TestCapOverrunAfterAFailedRead(t *testing.T) {
	for n := 2; n <= 6; n++ {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			capOverrunFailing(t, n, 5, 60, func([]byte) float64 { return 4 }, func(int, int) int { return 10 })
		})
	}
}

// yalifesign on X, again: turns that don't spend alike, told in whole
// percents (one in four a long one at four points, the rest half a
// point). From 81%, the fourth turn took it to 86.5%, and the eighth was
// let in at 88% by the reading alone and spent four points on its own, to
// 92%. A long turn once seen, the account stops short of the cap by it;
// one longer than any before it in the window is the overrun left
// (docs/subsystems/gateway-routing.md).
func TestCapOverrunUnevenTurns(t *testing.T) {
	capOverrun(t, 1, 81, func(b []byte) float64 { return float64(bytes.Count(b, []byte("x"))) / 1000 }, func(_, n int) int {
		if n%4 == 3 {
			return 4000
		}
		return 500
	})
}

// sendCodexTurn sends one Codex turn through srv as acct-1, and answers
// its status and body.
func sendCodexTurn(srv *Server) (int, string) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-5.5","stream":true,"input":"x"}`))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("chatgpt-account-id", "acct-1")
	srv.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// jumpedAccount is the signed-in account, capped at capAt, at start, each
// turn spending a hundredth of a point told in whole percents. Its first
// turn comes back, then its usage rises by jump with no turn of this
// magpie's out, as another computer signed in to the same account spends
// it, and the second turn's reply tells the rise: what a turn there
// spends is learned from it, taken as that one turn's (maxTurnSpend).
func jumpedAccount(t *testing.T, capAt, start, jump float64) (*Server, *accountsBackend) {
	t.Helper()
	codexSignedIn(t)
	b := newAccountsBackend(t, map[string]float64{"acct-1": start}, func([]byte) float64 { return 0.01 }, 0)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		provider.LoginReadsDone(ctx)
	})
	nearCapAccounts(t, capAt, start)
	srv := New()
	if code, body := sendCodexTurn(srv); code != 200 {
		t.Fatalf("first turn: %d %s", code, body)
	}
	b.mu.Lock()
	b.used["acct-1"] += jump
	b.mu.Unlock()
	if code, body := sendCodexTurn(srv); code != 200 {
		t.Fatalf("second turn: %d %s", code, body)
	}
	return srv, b
}

// learnedJump fails t unless srv learned the jump as one turn's: the
// tests built on jumpedAccount prove nothing without it.
func learnedJump(t *testing.T, srv *Server) {
	t.Helper()
	srv.turnSpend.mu.Lock()
	defer srv.turnSpend.mu.Unlock()
	for _, s := range srv.turnSpend.m {
		if s.learned && s.per == maxTurnSpend {
			return
		}
	}
	t.Fatalf("what a turn spends: %+v; want the jump learned as one turn's, %v", srv.turnSpend.m, maxTurnSpend)
}

// readSince has acct-1's usage read again once both of its turns came
// back, as magpie reads it every minute it is asked, and waits for the
// reading to say want.
func readSince(t *testing.T, srv *Server, want float64) {
	t.Helper()
	waitFor(t, "both turns back", func() bool {
		srv.lanes.mu.Lock()
		defer srv.lanes.mu.Unlock()
		for _, n := range srv.lanes.turns {
			if n >= 2 {
				return true
			}
		}
		return false
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if !provider.ReadUsageNow(ctx, "codex", "me@example.com") {
		t.Fatal("never read")
	}
	waitFor(t, fmt.Sprintf("read at %v%%", want), func() bool {
		n, _ := provider.Allowances("codex")["me@example.com"].For("gpt-5.5", time.Now())
		return n == want
	})
}

// #7877: a reading begun after the last turn came back, as magpie reads
// one every minute it is asked, has that turn in it. Told nothing of it,
// the turn stayed ahead of the reading at maxTurnSpend, and the account
// at 81% of a 95% cap, a turn there taken to spend 5 points, was held
// (81 + 5 + 10 > 95) till its window renewed.
func TestNearCapReadingSinceTheLastTurnHasIt(t *testing.T) {
	srv, _ := jumpedAccount(t, 95, 70, 11)
	readSince(t, srv, 81)
	if code, body := sendCodexTurn(srv); code != 200 {
		t.Fatalf("at 81%% of a 95%% cap: %d %s", code, body)
	}
	learnedJump(t, srv)
}

// A reading is dated when it came back, and one asked before a turn was
// spent at the vendor can come back after the turn did, without it. Taken
// to have it, as read since the last turn came back, that turn was
// counted at nothing, and the account, at 91% of a 95% cap with a turn
// there taken to spend 5 points, let another in on the 81% the reading
// said (TestCapOverrunAfterAFailedRead at -cpu 1: 92% of its 90% cap).
// The turn reads it again first.
func TestNearCapReadAskedBeforeATurnEnded(t *testing.T) {
	srv, b := jumpedAccount(t, 95, 70, 11)
	readSince(t, srv, 81)
	turnGate, readGate := make(chan struct{}), make(chan struct{})
	var turnOpen, readOpen sync.Once
	openTurn := func() { turnOpen.Do(func() { close(turnGate) }) }
	openRead := func() { readOpen.Do(func() { close(readGate) }) }
	t.Cleanup(func() { openTurn(); openRead() })
	b.mu.Lock()
	b.turnGate = turnGate
	b.mu.Unlock()
	third := make(chan nearReply, 1)
	go func() {
		code, body := sendCodexTurn(srv)
		third <- nearReply{code, body}
	}()
	waitFor(t, "the third turn at the vendor", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.turns["acct-1"] == 3
	})
	// a reading asked now takes 81%, and comes back after the turn
	b.mu.Lock()
	b.readGate, b.turnGate = readGate, nil
	reads := b.reads
	b.mu.Unlock()
	asked := make(chan bool, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		asked <- provider.ReadUsageNow(ctx, "codex", "me@example.com")
	}()
	waitFor(t, "the reading at the vendor", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.reads > reads
	})
	b.mu.Lock()
	b.used["acct-1"] += 10 // what the third turn spent
	b.readGate = nil       // reads asked after it answer at once
	b.mu.Unlock()
	openTurn()
	if r := <-third; r.code != 200 {
		t.Fatalf("the third turn: %d %s", r.code, r.body)
	}
	openRead()
	if !<-asked {
		t.Fatal("never read")
	}
	if n, _ := provider.Allowances("codex")["me@example.com"].For("gpt-5.5", time.Now()); n != 81 {
		t.Fatalf("the reading asked before the third turn ended: %v%%, want 81%%", n)
	}
	if code, body := sendCodexTurn(srv); code != 429 {
		t.Fatalf("at 91%% of a 95%% cap, read at 81%% before its last turn ended: %d %s", code, body)
	}
	learnedJump(t, srv)
}

// baranwang on X: an account capped at 98%, clearly under it, was refused
// "429 · usage cap reached: every account that serves…"; with the cap
// taken off a turn went, and with it set again turns still went. The
// turns that came back before the every-minute reading were held ahead of
// it at what a turn there was taken to spend, and nothing read again
// while the account was held: at 84% of a 98% cap (84 + 5 + 10 > 98) it
// stayed held till its window renewed. A turn sent with the cap off
// drained them through its reply, which is why taking the cap off and
// setting it again looked like clearing it. Setting the same cap again,
// with no turn between, is judged on the reading as it is now.
func TestNearCapStaleAheadAt98(t *testing.T) {
	srv, _ := jumpedAccount(t, 98, 73, 11)
	readSince(t, srv, 84)
	if err := provider.SetAccountCap("codex", "me@example.com", 0); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAccountCap("codex", "me@example.com", 98); err != nil {
		t.Fatal(err)
	}
	if code, body := sendCodexTurn(srv); code != 200 {
		t.Fatalf("at 84%% of a 98%% cap, read since its last turn came back: %d %s", code, body)
	}
	learnedJump(t, srv)
}

// A native compaction relayed signed as another capped account, the one on
// while the sign-in is paused (compactOn), is held there as a turn is
// (compactCapped), so it reads again for the turns no reading is known to
// have as a turn does: it was refused at 84% of a 98% cap on the turns the
// every-minute reading had already counted.
func TestCompactStaleAheadAt98(t *testing.T) {
	codexSignedIn(t, "biz@example.com") // me@example.com is acct-1, paused; biz@example.com is acct-2
	b := newAccountsBackend(t, map[string]float64{"acct-1": 10, "acct-2": 73}, func([]byte) float64 { return 0.01 }, 0)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		provider.LoginReadsDone(ctx)
	})
	old := allowances
	allowances = provider.Allowances
	t.Cleanup(func() { allowances = old })
	if err := provider.SetLoginOn("codex", "me@example.com", false); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAccountCap("codex", "biz@example.com", 98); err != nil {
		t.Fatal(err)
	}
	nativeOn(t, "codex")
	t.Cleanup(func() { provider.StaleAllowance("codex", "biz@example.com") })
	read := func(want float64) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if !provider.ReadUsageNow(ctx, "codex", "biz@example.com") {
			t.Fatal("never read")
		}
		waitFor(t, fmt.Sprintf("read at %v%%", want), func() bool {
			n, _ := provider.Allowances("codex")["biz@example.com"].For("gpt-5.5", time.Now())
			return n == want
		})
	}
	read(73)
	srv := New()
	send := func(path, body string) (int, string) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", CodexPath+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer chatgpt-token")
		srv.Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	turn := `{"model":"gpt-5.5","stream":true,"input":"x"}`
	if code, body := send("/responses", turn); code != 200 {
		t.Fatalf("first turn: %d %s", code, body)
	}
	b.mu.Lock()
	b.used["acct-2"] += 11 // spent from another computer
	b.mu.Unlock()
	if code, body := send("/responses", turn); code != 200 {
		t.Fatalf("second turn: %d %s", code, body)
	}
	b.mu.Lock()
	turns := b.turns["acct-2"]
	b.mu.Unlock()
	if turns != 2 {
		t.Fatalf("the paused sign-in's turns went to biz@example.com %d times, want 2", turns)
	}
	waitFor(t, "both turns back", func() bool {
		srv.lanes.mu.Lock()
		defer srv.lanes.mu.Unlock()
		return srv.lanes.turns["codex@biz@example.com"] >= 2
	})
	read(84)
	code, out := send("/responses/compact", `{"model":"gpt-5.5","input":[{"type":"message","role":"user","content":"ping"}]}`)
	if code != 200 {
		t.Fatalf("compacted at 84%% of a 98%% cap, read since its last turn came back: %d %s", code, out)
	}
	b.mu.Lock()
	compacts := b.compacts
	b.mu.Unlock()
	if compacts != 1 {
		t.Fatalf("the backend was asked %d compactions, want 1", compacts)
	}
	learnedJump(t, srv)
}
