package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// everyFallsBackTo sets the fallbacks every provider goes on to
// (settings' Fallback, GoldenLoaf12h on X).
func everyFallsBackTo(t *testing.T, ids ...string) {
	t.Helper()
	s := settings.Load()
	s.Fallback = ids
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

// everyFallback saves "plan" (key kp, model m), a (ka, x) and b (kb, x),
// none with a fallback of its own.
func everyFallback(t *testing.T) (plan, a, b *keyed) {
	t.Helper()
	fresh(t)
	plan, a, b = &keyed{}, &keyed{}, &keyed{}
	serveOn(t, "plan", "kp", []string{"m"}, plan)
	serveOn(t, "a", "ka", []string{"x"}, a)
	serveOn(t, "b", "kb", []string{"x"}, b)
	return plan, a, b
}

func setOwnFallback(t *testing.T, id string, fallback ...string) {
	t.Helper()
	p, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	p.Fallback = fallback
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
}

// A provider with no fallback of its own goes on to the one set for every
// provider when it can't take the request.
func TestEveryProviderGoesOnToTheSharedFallback(t *testing.T) {
	plan, a, b := everyFallback(t)
	plan.fail = map[string]int{"kp": 429}
	everyFallsBackTo(t, "a/x")
	code, body := postAs(t, New(), "", `{"model":"plan/m","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "from ka") || len(plan.tried) != 1 || len(a.tried) != 1 || len(b.tried) != 0 {
		t.Fatalf("plan/m out of quota, a/x for every provider: %d %s (plan %v, a %v, b %v)", code, body, plan.tried, a.tried, b.tried)
	}
	// and with nothing set, the request ends where it did
	plan.tried, a.tried = nil, nil
	noRests()
	everyFallsBackTo(t)
	if code, _ := postAs(t, New(), "", `{"model":"plan/m","messages":[{"role":"user","content":"hi"}]}`); code == 200 || len(a.tried) != 0 {
		t.Fatalf("no fallback set: %d, a %v", code, a.tried)
	}
}

// The provider's own fallbacks go first: the shared one is asked only
// after them, and one named in both is asked once, where the provider's
// own list has it.
func TestOwnFallbacksBeforeTheSharedOnes(t *testing.T) {
	plan, a, b := everyFallback(t)
	plan.fail = map[string]int{"kp": 429}
	setOwnFallback(t, "plan", "b/x")
	everyFallsBackTo(t, "a/x")
	code, body := postAs(t, New(), "", `{"model":"plan/m","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "from kb") || len(a.tried) != 0 {
		t.Fatalf("own b/x, then a/x for every provider: %d %s (a %v, b %v)", code, body, a.tried, b.tried)
	}
	b.fail = map[string]int{"kb": 429}
	code, body = postAs(t, New(), "", `{"model":"plan/m","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "from ka") || len(a.tried) != 1 {
		t.Fatalf("own b/x out too: %d %s (a %v, b %v)", code, body, a.tried, b.tried)
	}
	// named in both: asked once, in the provider's own place
	noRests()
	plan.tried, a.tried, b.tried = nil, nil, nil
	b.fail = nil
	everyFallsBackTo(t, "b/x", "a/x")
	setOwnFallback(t, "plan", "a/x", "b/x")
	a.fail = map[string]int{"ka": 500}
	code, body = postAs(t, New(), "", `{"model":"plan/m","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "from kb") || len(a.tried) != 1 || len(b.tried) != 1 {
		t.Fatalf("own a/x, b/x and every provider's b/x, a/x: %d %s (a %v, b %v)", code, body, a.tried, b.tried)
	}
}

// The shared fallback is no loop: a request to the model it names, or to
// its provider, tries that model once, and a fallback's own fallbacks are
// never followed.
func TestSharedFallbackIsNoLoop(t *testing.T) {
	plan, a, b := everyFallback(t)
	a.fail = map[string]int{"ka": 500}
	b.fail = map[string]int{"kb": 500}
	plan.fail = map[string]int{"kp": 500}
	setOwnFallback(t, "a", "plan/m")
	everyFallsBackTo(t, "a/x", "b/x")
	if code, _ := postAs(t, New(), "", `{"model":"a/x","messages":[{"role":"user","content":"hi"}]}`); code == 200 {
		t.Fatal("every one failing answered 200")
	}
	// each round asks each once: a/x as asked, its own plan/m, then b/x;
	// the shared a/x is the one asked already
	if len(a.tried) == 0 || len(plan.tried) != len(a.tried) || len(b.tried) != len(a.tried) {
		t.Fatalf("each once a round: a %v, plan %v, b %v", a.tried, plan.tried, b.tried)
	}
}

// A model the user disabled is not asked as the shared fallback, nor one
// the calling key may not use; the next one is.
func TestSharedFallbackKeepsDisabledModelsOut(t *testing.T) {
	plan, a, b := everyFallback(t)
	plan.fail = map[string]int{"kp": 429}
	everyFallsBackTo(t, "a/x", "b/x")
	if err := provider.SetDisabledModels([]string{"a/x"}); err != nil {
		t.Fatal(err)
	}
	code, body := postAs(t, New(), "", `{"model":"plan/m","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "from kb") || len(a.tried) != 0 {
		t.Fatalf("a/x disabled: %d %s (a %v, b %v)", code, body, a.tried, b.tried)
	}
}

// A routing group can be the shared fallback, its members in its order.
func TestSharedFallbackGroup(t *testing.T) {
	plan, a, b := everyFallback(t)
	plan.fail = map[string]int{"kp": 429}
	if err := provider.SaveGroup(provider.Group{ID: "backup", Name: "Backup", Members: []string{"b/x", "a/x"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	everyFallsBackTo(t, "group/backup")
	code, body := postAs(t, New(), "", `{"model":"plan/m","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "from kb") || len(a.tried) != 0 {
		t.Fatalf("group/backup for every provider: %d %s (a %v, b %v)", code, body, a.tried, b.tried)
	}
}

// A request that stays on its provider's own keys (Provider.Alone) has
// no fallback, the shared ones neither: a token count, a decision, a
// drawing, the keys a model is checked on.
func TestAloneHasNoSharedFallback(t *testing.T) {
	_, _, _ = everyFallback(t)
	everyFallsBackTo(t, "a/x")
	p, err := provider.Find("plan")
	if err != nil {
		t.Fatal(err)
	}
	s := New()
	with := s.candidates(*p, "m", provider.Chat)
	if len(with) != 2 || with[1].p.ID != "a" || !with[1].everyOne || with[0].everyOne {
		t.Fatalf("plan/m's candidates with a/x for every provider: %v", candidateIDs(with))
	}
	if alone := s.candidates(p.Alone(), "m", provider.Chat); len(alone) != 1 || alone[0].p.ID != "plan" {
		t.Fatalf("alone: %v", candidateIDs(alone))
	}
	if got := provider.Fallbacks(p.Alone()); got != nil {
		t.Fatalf("Fallbacks of one alone: %v", got)
	}
}

func candidateIDs(cs []candidate) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.p.ID+"/"+c.model)
	}
	return out
}

// A token count is never asked of the shared fallback: it may count with
// another tokenizer. The count is estimated instead.
func TestCountTokensSkipsTheSharedFallback(t *testing.T) {
	fresh(t)
	var asked []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		key := r.Header.Get("x-api-key")
		asked = append(asked, key)
		w.Header().Set("Content-Type", "application/json")
		if key == "kp" {
			w.WriteHeader(429)
			io.WriteString(w, `{"error":{"message":"limited"}}`)
			return
		}
		io.WriteString(w, `{"input_tokens":7}`)
	}))
	t.Cleanup(up.Close)
	for _, p := range []provider.Provider{
		{ID: "plan", Name: "Plan", Key: "kp", Anthropic: up.URL, Models: []string{"m"}},
		{ID: "other", Name: "Other", Key: "ko", Anthropic: up.URL, Models: []string{"x"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	everyFallsBackTo(t, "other/x")
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages/count_tokens", strings.NewReader(
		`{"model":"plan/m","messages":[{"role":"user","content":"hi"}]}`)))
	if !strings.Contains(strings.Join(asked, ","), "kp") || strings.Contains(strings.Join(asked, ","), "ko") {
		t.Fatalf("count asked %v (%d %s): the shared fallback counted", asked, rec.Code, rec.Body.String())
	}
}

// The routing groups the user built around Codex's own model come before
// the shared fallback when its account is past the cap: the group is the
// user's choice for that model, the shared one is for when nothing else is
// left.
func TestCappedCodexGroupBeforeTheSharedFallback(t *testing.T) {
	for _, stream := range []bool{true, false} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			codexSignedIn(t)
			b := newResetBackend(t)
			capUsage(t, map[string]float64{"me@example.com": 75})
			if err := provider.SetAccountCap("codex", "me@example.com", 70); err != nil {
				t.Fatal(err)
			}
			a := &scripted{replies: []reply{{200, "", chatSSEReply("OK")}}}
			c := &scripted{replies: []reply{{200, "", chatSSEReply("OK")}}}
			scriptedOn(t, "a", provider.Chat, a)
			scriptedOn(t, "c", provider.Chat, c)
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"codex/gpt-5.5", "a/m"}}); err != nil {
				t.Fatal(err)
			}
			everyFallsBackTo(t, "c/m")
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(fmt.Sprintf(`{"model":"gpt-5.5","stream":%v,"input":"hi"}`, stream)))
			req.Header.Set("Authorization", "Bearer chatgpt-token")
			req.Header.Set("chatgpt-account-id", "acct-1")
			New().Handler().ServeHTTP(rec, req)
			tried, _ := b.seen()
			if rec.Code != 200 || tried != "" || a.n != 1 || c.n != 0 {
				t.Fatalf("%d %s (codex %q, group's a %d, shared c %d)", rec.Code, rec.Body.String(), tried, a.n, c.n)
			}
		})
	}
}
