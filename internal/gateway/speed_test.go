package gateway

import (
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/routes"
)

// Speed lately is a decayed average: a sample counts half after
// speedHalfLife against those since, and a seat not measured for
// speedStale counts as not measured at all, so Speed first gives it a
// probe's turn instead of holding an old number against it.
func TestSpeedLatelyDecaysAndGoesStale(t *testing.T) {
	forgetSpeeds()
	t.Cleanup(forgetSpeeds)
	c := candidate{p: provider.Provider{ID: "v"}, rest: "v", model: "m"}
	t0 := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	noteSpeed(&c, 1000, 0, 0, t0)
	if ttft, tps := speedOf(&c, t0); ttft != 1000 || tps != 0 {
		t.Fatalf("one sample without a pace: %v %v", ttft, tps)
	}
	// a sample a half-life later counts double the first: (1000*0.5 + 4000)/1.5
	noteSpeed(&c, 4000, 100, 1000, t0.Add(speedHalfLife))
	ttft, tps := speedOf(&c, t0.Add(speedHalfLife))
	if math.Abs(ttft-3000) > 0.01 || tps != 100 {
		t.Fatalf("after a half-life: ttft %v tps %v, want 3000 and 100", ttft, tps)
	}
	// a reply that wasn't streamed tells nothing
	noteSpeed(&c, 0, 50, 1000, t0.Add(speedHalfLife))
	if again, _ := speedOf(&c, t0.Add(speedHalfLife)); again != ttft {
		t.Fatalf("an unstreamed reply moved the average: %v", again)
	}
	// stale: not measured lately
	if ttft, tps := speedOf(&c, t0.Add(speedHalfLife+speedStale+time.Second)); ttft != 0 || tps != 0 {
		t.Fatalf("an hour and more on, still measured: %v %v", ttft, tps)
	}
	// another model of the same key is its own
	if ttft, _ := speedOf(&candidate{p: c.p, rest: "v", model: "n"}, t0); ttft != 0 {
		t.Fatalf("another model shares the speed: %v", ttft)
	}
}

// streamed is a vendor that streams one short chat answer, its first
// content a few ms after the request so its time to first token is
// measured (in whole ms).
func streamed(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	time.Sleep(3 * time.Millisecond)
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hi\"}}]}\n\n")
	io.WriteString(w, "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":1,\"total_tokens\":4}}\n\n")
	io.WriteString(w, "data: [DONE]\n\n")
}

// A group routed Speed first sends the same model to the provider that
// answered it fastest lately, though it is listed second, and says so in
// the trace; In order on the same speeds keeps the listed one. The speeds
// are those the gateway measured on the group's own answers.
func TestSpeedFirstGroupSendsTheFastestLately(t *testing.T) {
	fresh(t)
	forgetSpeeds()
	t.Cleanup(forgetSpeeds)
	serveOn(t, "slowv", "sk-slow", []string{"m"}, http.HandlerFunc(streamed))
	serveOn(t, "fastv", "sk-fast", []string{"m"}, http.HandlerFunc(streamed))
	if err := provider.SaveGroup(provider.Group{
		Name: "G", Members: []string{"slowv/m", "fastv/m"}, Routing: provider.Fastest,
	}); err != nil {
		t.Fatal(err)
	}
	s := New()
	ask := func() *Route {
		t.Helper()
		code, body := postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"x"}]}`)
		if code != 200 {
			t.Fatalf("code %d: %s", code, body)
		}
		return s.trace.routes[len(s.trace.routes)-1]
	}
	// none measured: listed order, and that answer is measured
	if first := ask(); first.Order[0].Provider != "slowv" {
		t.Fatalf("with nothing measured Speed first left the list: %+v", first.Order)
	}
	var slowID string
	speeds.edit(func(recs map[string]speedRec) bool {
		for id, r := range recs {
			if strings.HasPrefix(id, "slowv") && r.TTFT > 0 {
				slowID = id
			}
		}
		return false
	})
	if slowID == "" {
		t.Fatal("the streamed answer wasn't measured")
	}
	// what each has answered at lately, as many answers would leave it
	now := time.Now()
	speeds.edit(func(recs map[string]speedRec) bool {
		recs[slowID] = speedRec{TTFT: 3000, TTFTW: 5, At: now, TPS: 40, TPSW: 5, TPSAt: now}
		recs[strings.Replace(slowID, "slowv", "fastv", 1)] = speedRec{TTFT: 800, TTFTW: 5, At: now, TPS: 60, TPSW: 5, TPSAt: now}
		return true
	})

	last := ask()
	if last.Order[0].Provider != "fastv" {
		t.Fatalf("Speed first went to %q first, want fastv: %+v", last.Order[0].Provider, last.Order)
	}
	if last.Order[0].LateTTFT < 700 || last.Order[0].LateTTFT > 800 || last.Order[0].LateTPS == 0 {
		t.Fatalf("the trace row doesn't tell fastv's speed: %+v", last.Order[0])
	}
	flushSticks()
	forgetSpeeds() // a restart
	if again := ask(); again.Order[0].Provider != "fastv" || again.Order[0].LateTTFT == 0 {
		t.Fatalf("after a restart Speed first went to %q first: %+v", again.Order[0].Provider, again.Order)
	}

	// In order, on the same speeds: the list, and no row tells a speed
	if err := provider.SaveGroup(provider.Group{
		Name: "G", Members: []string{"slowv/m", "fastv/m"}, Routing: provider.Ordered,
	}); err != nil {
		t.Fatal(err)
	}
	inOrder := ask()
	if inOrder.Order[0].Provider != "slowv" {
		t.Fatalf("In order went to %q first: %+v", inOrder.Order[0].Provider, inOrder.Order)
	}
	for _, w := range inOrder.Order {
		if w.LateTTFT != 0 {
			t.Fatalf("an In order row tells a speed: %+v", w)
		}
	}
}

// unstreamed is a vendor that answers a chat request whole, not streamed:
// its answer tells no speed.
func unstreamed(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"id":"c","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`)
}

// cachedStreamed is streamed as streamed is, and says it read 4000 of the
// prompt's tokens from its cache: a conversation stays with it across
// turns (affinity's "cache").
func cachedStreamed(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	time.Sleep(3 * time.Millisecond)
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hi\"}}]}\n\n")
	io.WriteString(w, "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":5000,\"completion_tokens\":1,\"total_tokens\":5001,\"prompt_tokens_details\":{\"cached_tokens\":4000}}}\n\n")
	io.WriteString(w, "data: [DONE]\n\n")
}

// speedGroup is a group G routed Speed first over first/m, second/m and
// third/m, each answering with h; ask sends it a request and says who
// answered and why its conversation went there.
func speedGroup(t *testing.T, h http.HandlerFunc) (ask func(body string) (who, why string)) {
	t.Helper()
	return speedGroupOf(t, h, h, h)
}

// speedGroupOf is speedGroup with first, second and third each answering
// with its own of hs.
func speedGroupOf(t *testing.T, hs ...http.HandlerFunc) (ask func(body string) (who, why string)) {
	t.Helper()
	fresh(t)
	forgetSpeeds()
	t.Cleanup(forgetSpeeds)
	routes.Forget(provider.GroupPrefix + "g")
	t.Cleanup(func() { routes.Forget(provider.GroupPrefix + "g") })
	for i, v := range []string{"first", "second", "third"} {
		serveOn(t, v, "sk-"+v, []string{"m"}, hs[i])
	}
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"first/m", "second/m", "third/m"}, Routing: provider.Fastest}); err != nil {
		t.Fatal(err)
	}
	s := New()
	return func(body string) (string, string) {
		t.Helper()
		code, out := postAs(t, s, "", body)
		if code != 200 {
			t.Fatalf("code %d: %s", code, out)
		}
		r := s.trace.routes[len(s.trace.routes)-1]
		why := ""
		if r.Affinity != nil {
			why = r.Affinity.Why
		}
		return r.Tries[len(r.Tries)-1].ID, why
	}
}

// Speed first promises one request in routes.ProbeEvery to one not
// measured lately. With none measured, the first went first, and its
// answer was to measure it; an answer that isn't streamed measures
// nothing, so the second was never tried at all (lileo on Discord: Speed
// first stayed on the first model). Now the others still get their turn.
func TestSpeedFirstTriesTheOthersWhenNoneIsMeasured(t *testing.T) {
	ask := speedGroup(t, unstreamed)
	got := map[string]int{}
	for i := 0; i < 2*routes.ProbeEvery; i++ {
		who, _ := ask(fmt.Sprintf(`{"model":"group/g","messages":[{"role":"user","content":"question %d"}]}`, i))
		got[who]++
	}
	if got["second"] != 1 || got["third"] != 1 || got["first"] != 2*routes.ProbeEvery-2 {
		t.Fatalf("of %d unstreamed requests, none measured, the others got %d and %d, want one each (one in %d): %v",
			2*routes.ProbeEvery, got["second"], got["third"], routes.ProbeEvery, got)
	}
}

// A conversation the user's Stays: Session keeps where it is isn't a
// request Speed first decides: it doesn't count toward the next probe,
// and a probe's turn that fell on it goes to the next request routing
// decides. Counted, a long conversation spent the turns on its own
// requests, and new conversations went on to the first as well (lileo on
// Discord). A new turn kept only for its cache is counted, and a probe
// moves it (TestSpeedFirstProbesWithinOneSession).
func TestSpeedFirstProbeSkipsKeptConversations(t *testing.T) {
	ask := speedGroup(t, cachedStreamed)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"first/m", "second/m", "third/m"}, Routing: provider.Fastest, Affinity: provider.AffinitySession}); err != nil {
		t.Fatal(err)
	}
	sys := strings.Repeat("system ", 40)
	// a conversation of turns turns: its first goes where routing says,
	// and every later one stays there for the session
	conversation := func(name string, turns int) {
		t.Helper()
		var msgs []string
		var on string
		for turn := 0; turn < turns; turn++ {
			if turn > 0 {
				msgs = append(msgs, `{"role":"assistant","content":"hi"}`)
			}
			msgs = append(msgs, fmt.Sprintf(`{"role":"user","content":"%s turn %d"}`, name, turn))
			who, why := ask(fmt.Sprintf(`{"model":"group/g","stream":true,"messages":[{"role":"system","content":%q},%s]}`, sys, strings.Join(msgs, ",")))
			if turn == 0 {
				on = who
			} else if who != on || why != "session" {
				t.Fatalf("%s turn %d went to %s (%s), want %s kept for the session", name, turn, who, why, on)
			}
		}
	}
	// new conversations: what each first went to
	newOnes := func(name string, n int) map[string]int {
		t.Helper()
		got := map[string]int{}
		for i := 0; i < n; i++ {
			who, why := ask(fmt.Sprintf(`{"model":"group/g","stream":true,"messages":[{"role":"system","content":%q},{"role":"user","content":"%s %d"}]}`, sys, name, i))
			if why != "first" {
				t.Fatalf("new conversation %s %d: %s", name, i, why)
			}
			got[who]++
		}
		return got
	}
	// routing decides a long conversation's first turn and the four new
	// ones after it: the fifth of those is the second's probe. Their kept
	// turns are a multiple of ProbeEvery and one more, then a multiple,
	// so counting them, with nothing measured or with the first, spent
	// the turn on a kept request either way
	conversation("long", 3*routes.ProbeEvery+1)
	if got := newOnes("after long", routes.ProbeEvery-1); got["second"] != 1 {
		t.Fatalf("of the %d requests routing decided, none went to the second, measured by no answer: %v", routes.ProbeEvery, got)
	}
	conversation("longer", 3*routes.ProbeEvery)
	if got := newOnes("after longer", routes.ProbeEvery-1); got["third"] != 1 {
		t.Fatalf("of the %d requests routing decided since, none went to the third, measured by no answer: %v", routes.ProbeEvery, got)
	}
}

// postSession sends body to path as an agent naming its session sid in a
// header would (Claude Code's x-claude-code-session-id, Codex's
// session_id), and says who answered and why its conversation went there.
func postSession(t *testing.T, s *Server, path, sid, body string) (who, why string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-claude-code-session-id", sid)
	req.Header.Set("session_id", sid)
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("code %d: %s", rec.Code, rec.Body.String())
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if r.Affinity != nil {
		why = r.Affinity.Why
	}
	return r.Tries[len(r.Tries)-1].ID, why
}

// sessionTurns is an agent's conversation of turns turns, each the user's
// words and then tools tool rounds within the turn, in the protocol at
// path (Claude Code's Messages, Codex's Responses): one request a round.
func sessionTurns(path string, turns, tools int) [][]string {
	var out [][]string
	var items []string
	sys := strings.Repeat("system ", 40)
	wrap := func() string {
		if path == "/v1/responses" {
			return fmt.Sprintf(`{"model":"group/g","stream":true,"instructions":%q,"tools":[{"type":"function","name":"shell","parameters":{"type":"object"}}],"input":[%s]}`, sys, strings.Join(items, ","))
		}
		return fmt.Sprintf(`{"model":"group/g","stream":true,"max_tokens":64,"system":%q,"tools":[{"name":"Read","description":"read","input_schema":{"type":"object"}}],"messages":[%s]}`, sys, strings.Join(items, ","))
	}
	for turn := 0; turn < turns; turn++ {
		var reqs []string
		if path == "/v1/responses" {
			items = append(items, fmt.Sprintf(`{"type":"message","role":"user","content":[{"type":"input_text","text":"do thing %d"}]}`, turn))
		} else {
			items = append(items, fmt.Sprintf(`{"role":"user","content":"do thing %d"}`, turn))
		}
		reqs = append(reqs, wrap())
		for k := 0; k < tools; k++ {
			id := fmt.Sprintf("call_%d_%d", turn, k)
			if path == "/v1/responses" {
				items = append(items, fmt.Sprintf(`{"type":"function_call","call_id":%q,"name":"shell","arguments":"{}"}`, id),
					fmt.Sprintf(`{"type":"function_call_output","call_id":%q,"output":"ok"}`, id))
			} else {
				items = append(items, fmt.Sprintf(`{"role":"assistant","content":[{"type":"tool_use","id":%q,"name":"Read","input":{}}]}`, id),
					fmt.Sprintf(`{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"content":"ok"}]}`, id))
			}
			reqs = append(reqs, wrap())
		}
		if path == "/v1/responses" {
			items = append(items, `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}]}`)
		} else {
			items = append(items, `{"role":"assistant","content":"done"}`)
		}
		out = append(out, reqs)
	}
	return out
}

// One agent session, as Claude Code or Codex sends it, its session named
// in a header, every request after its first kept by affinity for its
// cache or its turn: Speed first counted none of them toward a probe
// (speedKept), so a user working in one session never had another member
// tried, however many requests went (lileo on Discord, again after
// 71d7116cf). Now one new turn in routes.ProbeEvery goes to one not
// measured lately, its tool rounds stay on it, and the turn after goes
// where routing puts first.
func TestSpeedFirstProbesWithinOneSession(t *testing.T) {
	for _, path := range []string{"/v1/messages", "/v1/responses"} {
		t.Run(strings.TrimPrefix(path, "/v1/"), func(t *testing.T) {
			// the first answers at once, the others a good deal later:
			// once measured, routing puts the first first again
			speedGroupOf(t, cachedStreamedIn(0), cachedStreamedIn(60*time.Millisecond), cachedStreamedIn(60*time.Millisecond))
			s := New()
			sid := "sess-" + strings.TrimPrefix(path, "/v1/")
			got := map[string]int{}
			var probes []int
			turns := sessionTurns(path, 4*routes.ProbeEvery, 2)
			for turn, reqs := range turns {
				var on string
				for k, body := range reqs {
					who, why := postSession(t, s, path, sid, body)
					if k > 0 {
						if who != on || why != "turn" {
							t.Fatalf("turn %d's tool round %d went to %s (%s), want %s, kept within its turn", turn, k, who, why, on)
						}
						continue
					}
					on = who
					got[who]++
					switch {
					case turn == 0:
					case who != "first" && why != "probe":
						t.Fatalf("turn %d went to %s (%s), not as a probe", turn, who, why)
					case who != "first":
						probes = append(probes, turn)
					case len(probes) > 0 && probes[len(probes)-1] == turn-1 && why != "measured":
						t.Fatalf("turn %d, after the probe, went back to the first as %q, want measured", turn, why)
					}
				}
			}
			if want := []int{routes.ProbeEvery - 1, 2*routes.ProbeEvery - 1}; !slices.Equal(probes, want) {
				t.Fatalf("probes at turns %v, want %v: one new turn in %d, the tool rounds within a turn not counted", probes, want, routes.ProbeEvery)
			}
			if got["second"] != 1 || got["third"] != 1 {
				t.Fatalf("of %d turns in one session, the members not measured got %d and %d, want one each: %v (probes at %v)", len(turns), got["second"], got["third"], got, probes)
			}
		})
	}
}

// cachedStreamedIn is cachedStreamed, its first content d after the
// request.
func cachedStreamedIn(d time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(d)
		cachedStreamed(w, r)
	}
}
