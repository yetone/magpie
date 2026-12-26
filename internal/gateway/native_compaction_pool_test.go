package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// What the ChatGPT backend answers an account asked another's sealed
// content it can't read. hheei's (#3887), of a web search another
// account ran, names no item; hey_boyce's (on X), of a compaction item,
// names it. Both carry code invalid_encrypted_content.
const (
	poolRefusedSearch     = `{"error":{"message":"Encrypted content could not be decrypted or parsed.","type":"invalid_request_error","param":null,"code":"invalid_encrypted_content"}}`
	poolRefusedCompaction = `{"error":{"code":"invalid_encrypted_content","message":"The encrypted content for item cmp_0217abc could not be verified. Reason: Encrypted content could not be decrypted or parsed.","param":null,"type":"invalid_request_error"}}`
)

// poolBackend stands in for the ChatGPT backend behind Codex's accounts
// (acct-1 for me@example.com, acct-2 for spare@example.com, …). An
// account in out is out of its allowance; one in refuses refuses a
// request carrying a compaction with that answer; any other answers
// "pong from <account>". It notes each account asked and whether the
// compaction went with it.
type poolBackend struct {
	mu      sync.Mutex
	out     map[string]bool
	refuses map[string]string
	asked   []string
	carried []bool
}

func newPoolBackend(t *testing.T) *poolBackend {
	t.Helper()
	b := &poolBackend{out: map[string]bool{}, refuses: map[string]string{}}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/responses" {
			w.WriteHeader(404)
			return
		}
		body, _ := io.ReadAll(r.Body)
		acct := r.Header.Get("chatgpt-account-id")
		var q struct {
			Input []sealedItem `json:"input"`
		}
		json.Unmarshal(body, &q)
		sealed := false
		for _, it := range q.Input {
			sealed = sealed || it.Type == "compaction" && strings.HasPrefix(it.Enc, "gAAAAB-pool")
		}
		if !sealed {
			t.Logf("%s asked with no compaction: %.600s", acct, body)
		}
		b.mu.Lock()
		b.asked = append(b.asked, acct)
		b.carried = append(b.carried, sealed)
		out, refuses := b.out[acct], b.refuses[acct]
		b.mu.Unlock()
		if out {
			w.WriteHeader(429)
			io.WriteString(w, `{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached","plan_type":"plus","resets_in_seconds":7200}}`)
			return
		}
		if refuses != "" && sealed {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			io.WriteString(w, refuses)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`,
			`data: {"type":"response.output_text.delta","delta":"pong from `+acct+`"}`,
			`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":1}}}`))
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	return b
}

// took is the accounts asked since the last call, and whether every one
// was sent the compaction.
func (b *poolBackend) took() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	all := true
	for _, c := range b.carried {
		all = all && c
	}
	out := strings.Join(b.asked, ",")
	b.asked, b.carried = nil, nil
	return out, all
}

// poolTurn asks srv a Codex turn that carries the compaction enc.
func poolTurn(t *testing.T, srv *Server, enc string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-5.5","stream":true,"input":[{"type":"compaction","encrypted_content":"`+enc+`"},{"type":"message","role":"user","content":[{"type":"input_text","text":"go on"}]}]}`))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("chatgpt-account-id", "acct-1")
	srv.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func poolWriter(user string) candidate {
	return candidate{p: provider.Provider{ID: "codex", Account: &provider.Account{Agent: "codex", User: user}}, model: "gpt-5.5"}
}

// #7384 (boop-wqqwrqw, enocxzlw on X): a conversation one ChatGPT
// account compacted natively goes on on another of the user's ChatGPT
// accounts when the one that sealed it can't serve, its compaction sent
// as it is: held at its usage cap, or out of its allowance as the
// backend says. Before, it went only to the writer (#1099), and was
// refused at its cap though the other had room (#2517).
func TestNativeCompactionGoesOnOnAnotherChatGPTAccount(t *testing.T) {
	t.Run("writer at its cap", func(t *testing.T) {
		codexSignedIn(t, "spare@example.com")
		b := newPoolBackend(t)
		capUsage(t, map[string]float64{"me@example.com": 75, "spare@example.com": 20})
		if err := provider.SetRouting("codex", provider.Ordered); err != nil {
			t.Fatal(err)
		}
		if err := provider.SetAccountCap("codex", "me@example.com", 70); err != nil {
			t.Fatal(err)
		}
		wroteCheckpoint("gAAAAB-pool-me", ptrTo(poolWriter("me@example.com")))
		code, body := poolTurn(t, New(), "gAAAAB-pool-me")
		asked, carried := b.took()
		if code != 200 || asked != "acct-2" || !carried || !strings.Contains(body, "pong from acct-2") {
			t.Fatalf("%d asked %q carried %v: %s", code, asked, carried, body)
		}
	})
	t.Run("writer out of its allowance", func(t *testing.T) {
		codexSignedIn(t, "spare@example.com")
		b := newPoolBackend(t)
		b.out["acct-1"] = true
		wroteCheckpoint("gAAAAB-pool-me", ptrTo(poolWriter("me@example.com")))
		code, body := poolTurn(t, New(), "gAAAAB-pool-me")
		asked, carried := b.took()
		if code != 200 || asked != "acct-1,acct-2" || !carried || !strings.Contains(body, "pong from acct-2") {
			t.Fatalf("%d asked %q carried %v: %s", code, asked, carried, body)
		}
	})
	t.Run("writer able goes first", func(t *testing.T) {
		// the spare sealed it, and me, first in the order, could read it
		// too: the spare, which can serve, is asked
		codexSignedIn(t, "spare@example.com")
		b := newPoolBackend(t)
		if err := provider.SetRouting("codex", provider.Ordered); err != nil {
			t.Fatal(err)
		}
		wroteCheckpoint("gAAAAB-pool-spare", ptrTo(poolWriter("spare@example.com")))
		code, body := poolTurn(t, New(), "gAAAAB-pool-spare")
		if asked, _ := b.took(); code != 200 || asked != "acct-2" {
			t.Fatalf("%d asked %q: %s", code, asked, body)
		}
	})
}

// #7384: an account that can't read another's compaction, refused as
// invalid_encrypted_content, doesn't rest for it and isn't sent that
// writer's compactions again; the next account that may read it is asked,
// the compaction never left out nor summarised in its place.
func TestNativeCompactionPoolRefusalMovesOn(t *testing.T) {
	for _, refusal := range []string{poolRefusedSearch, poolRefusedCompaction} {
		t.Run(refusal[:40], func(t *testing.T) {
			codexSignedIn(t, "spare@example.com", "third@example.com")
			b := newPoolBackend(t)
			if err := provider.SetRouting("codex", provider.Ordered); err != nil {
				t.Fatal(err)
			}
			b.out["acct-1"] = true
			b.refuses["acct-2"] = refusal
			wroteCheckpoint("gAAAAB-pool-me", ptrTo(poolWriter("me@example.com")))
			srv := New()
			code, body := poolTurn(t, srv, "gAAAAB-pool-me")
			asked, carried := b.took()
			if code != 200 || asked != "acct-1,acct-2,acct-3" || !carried || !strings.Contains(body, "pong from acct-3") {
				t.Fatalf("%d asked %q carried %v: %s", code, asked, carried, body)
			}
			if r, ok := restOf("codex@spare@example.com"); ok {
				t.Errorf("the spare rests for another's seal: %+v", r)
			}
			if !poolRefusedPair("codex@me@example.com", "codex@spare@example.com", time.Now()) {
				t.Error("the refusal isn't remembered")
			}
			// the next turn doesn't ask the spare
			code, body = poolTurn(t, srv, "gAAAAB-pool-me")
			if asked, _ := b.took(); code != 200 || asked != "acct-3" {
				t.Fatalf("next turn: %d asked %q: %s", code, asked, body)
			}
			// the refusal is the pair's: the spare is still sent what
			// the third sealed
			wroteCheckpoint("gAAAAB-pool-third", ptrTo(poolWriter("third@example.com")))
			b.mu.Lock()
			b.out["acct-3"], b.refuses["acct-2"] = true, ""
			b.mu.Unlock()
			code, body = poolTurn(t, srv, "gAAAAB-pool-third")
			if asked, _ := b.took(); code != 200 || !strings.Contains(asked, "acct-2") || !strings.Contains(body, "pong from acct-2") {
				t.Fatalf("another writer's: %d asked %q: %s", code, asked, body)
			}
		})
	}
}

// #7384: with every other account refusing it, the agent is told why,
// with the writer's own failure first: Codex's usage limit as before, the
// writer at its cap, or the writer that can't be asked. The compaction
// goes with every ask.
func TestNativeCompactionPoolRefusedSaysWhy(t *testing.T) {
	t.Run("writer out of its allowance", func(t *testing.T) {
		codexSignedIn(t, "spare@example.com")
		b := newPoolBackend(t)
		b.out["acct-1"] = true
		b.refuses["acct-2"] = poolRefusedSearch
		wroteCheckpoint("gAAAAB-pool-me", ptrTo(poolWriter("me@example.com")))
		code, body := poolTurn(t, New(), "gAAAAB-pool-me")
		asked, carried := b.took()
		if code != 429 || asked != "acct-1,acct-2" || !carried {
			t.Fatalf("%d asked %q carried %v: %s", code, asked, carried, body)
		}
		for _, want := range []string{"usage limit", "spare@example.com", "of the same subscription", "couldn't read the compaction", "Encrypted content could not be decrypted"} {
			if !strings.Contains(body, want) {
				t.Errorf("no %q in %s", want, body)
			}
		}
	})
	t.Run("writer at its cap", func(t *testing.T) {
		codexSignedIn(t, "spare@example.com")
		b := newPoolBackend(t)
		capUsage(t, map[string]float64{"me@example.com": 75, "spare@example.com": 20})
		if err := provider.SetAccountCap("codex", "me@example.com", 70); err != nil {
			t.Fatal(err)
		}
		b.refuses["acct-2"] = poolRefusedCompaction
		wroteCheckpoint("gAAAAB-pool-me", ptrTo(poolWriter("me@example.com")))
		srv := New()
		code, body := poolTurn(t, srv, "gAAAAB-pool-me")
		asked, carried := b.took()
		if code != 429 || asked != "acct-2" || !carried {
			t.Fatalf("%d asked %q carried %v: %s", code, asked, carried, body)
		}
		for _, want := range []string{"one account this conversation can go to", "me@example.com", "past its 70% cap", "compacted natively", "spare@example.com), of the same subscription", "could not be verified"} {
			if !strings.Contains(body, want) {
				t.Errorf("no %q in %s", want, body)
			}
		}
		// asked again, the spare isn't: the writer's cap is told at once
		code, body = poolTurn(t, srv, "gAAAAB-pool-me")
		if asked, _ := b.took(); code != 429 || asked != "" || !strings.Contains(body, "past its 70% cap") {
			t.Fatalf("again: %d asked %q: %s", code, asked, body)
		}
	})
	t.Run("writer switched off", func(t *testing.T) {
		codexSignedIn(t, "spare@example.com")
		b := newPoolBackend(t)
		if err := provider.SetLoginOn("codex", "spare@example.com", false); err != nil {
			t.Fatal(err)
		}
		b.refuses["acct-1"] = poolRefusedSearch
		wroteCheckpoint("gAAAAB-pool-spare", ptrTo(poolWriter("spare@example.com")))
		code, body := poolTurn(t, New(), "gAAAAB-pool-spare")
		asked, carried := b.took()
		if code != 400 || asked != "acct-1" || !carried {
			t.Fatalf("%d asked %q carried %v: %s", code, asked, carried, body)
		}
		for _, want := range []string{"compacted natively by", "switched off in magpie", "switch spare@example.com on again", "me@example.com), of the same subscription", "couldn't read the compaction"} {
			if !strings.Contains(body, want) {
				t.Errorf("no %q in %s", want, body)
			}
		}
		if strings.Contains(body, magpieCompaction) {
			t.Errorf("a summary in the compaction's place: %s", body)
		}
	})
	t.Run("every account at its cap", func(t *testing.T) {
		codexSignedIn(t, "spare@example.com")
		b := newPoolBackend(t)
		capUsage(t, map[string]float64{"me@example.com": 75, "spare@example.com": 95})
		if err := provider.SetAccountCap("codex", "me@example.com", 70); err != nil {
			t.Fatal(err)
		}
		if err := provider.SetAccountCap("codex", "spare@example.com", 90); err != nil {
			t.Fatal(err)
		}
		wroteCheckpoint("gAAAAB-pool-me", ptrTo(poolWriter("me@example.com")))
		srv := New()
		code, body := poolTurn(t, srv, "gAAAAB-pool-me")
		if asked, _ := b.took(); code != 429 || asked != "" {
			t.Fatalf("%d asked %q: %s", code, asked, body)
		}
		for _, want := range []string{"usage_limit_reached", "every account this conversation can go to", "me@example.com", "spare@example.com", "another account of the same subscription", "routing mode"} {
			if !strings.Contains(body, want) {
				t.Errorf("no %q in %s", want, body)
			}
		}
		if calls := srv.Recent(); len(calls) == 0 || calls[0].Status != 429 || calls[0].Error != "native compaction's account at its usage cap" {
			t.Fatalf("request log %+v", calls)
		}
	})
}

// #10669: with native compaction on for the ChatGPT subscription, the
// writer-gone message says a conversation is held to its ChatGPT
// accounts, not to the one that compacted it (#7384 lets the others read
// it); a key's is still held to that key.
func TestCheckpointErrorSaysTheSubscriptionsAccounts(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	nativeOn(t, "codex")
	msg := checkpointError("gpt-5.5", checkpointWriter{Who: "codex@gone@example.com", Provider: "codex"})
	if !strings.Contains(msg, "Native compaction is on for codex, so each conversation it compacts is held to the subscription's ChatGPT accounts, the one that compacted it first;") {
		t.Errorf("a ChatGPT account's: %s", msg)
	}
	if strings.Contains(msg, "held to the account that compacted it") {
		t.Errorf("says the account alone: %s", msg)
	}
	if got := checkpointError("gpt-5.5", checkpointWriter{Who: "codex#k1", Provider: "codex"}); !strings.Contains(got, "held to the key that compacted it;") {
		t.Errorf("a key's: %s", got)
	}
}
