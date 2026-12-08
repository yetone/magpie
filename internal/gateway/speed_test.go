package gateway

import (
	"fmt"
	"io"
	"math"
	"net/http"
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
	noteSpeed(c, 1000, 0, 0, t0)
	if ttft, tps := speedOf(c, t0); ttft != 1000 || tps != 0 {
		t.Fatalf("one sample without a pace: %v %v", ttft, tps)
	}
	// a sample a half-life later counts double the first: (1000*0.5 + 4000)/1.5
	noteSpeed(c, 4000, 100, 1000, t0.Add(speedHalfLife))
	ttft, tps := speedOf(c, t0.Add(speedHalfLife))
	if math.Abs(ttft-3000) > 0.01 || tps != 100 {
		t.Fatalf("after a half-life: ttft %v tps %v, want 3000 and 100", ttft, tps)
	}
	// a reply that wasn't streamed tells nothing
	noteSpeed(c, 0, 50, 1000, t0.Add(speedHalfLife))
	if again, _ := speedOf(c, t0.Add(speedHalfLife)); again != ttft {
		t.Fatalf("an unstreamed reply moved the average: %v", again)
	}
	// stale: not measured lately
	if ttft, tps := speedOf(c, t0.Add(speedHalfLife+speedStale+time.Second)); ttft != 0 || tps != 0 {
		t.Fatalf("an hour and more on, still measured: %v %v", ttft, tps)
	}
	// another model of the same key is its own
	if ttft, _ := speedOf(candidate{p: c.p, rest: "v", model: "n"}, t0); ttft != 0 {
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
	speeds.Lock()
	for id, r := range speeds.m {
		if strings.HasPrefix(id, "slowv") && r.ttft > 0 {
			slowID = id
		}
	}
	speeds.Unlock()
	if slowID == "" {
		t.Fatal("the streamed answer wasn't measured")
	}
	// what each has answered at lately, as many answers would leave it
	now := time.Now()
	speeds.Lock()
	speeds.m[slowID] = speedRec{ttft: 3000, ttftW: 5, at: now, tps: 40, tpsW: 5, tpsAt: now}
	speeds.m[strings.Replace(slowID, "slowv", "fastv", 1)] = speedRec{ttft: 800, ttftW: 5, at: now, tps: 60, tpsW: 5, tpsAt: now}
	speeds.Unlock()

	last := ask()
	if last.Order[0].Provider != "fastv" {
		t.Fatalf("Speed first went to %q first, want fastv: %+v", last.Order[0].Provider, last.Order)
	}
	if last.Order[0].LateTTFT < 700 || last.Order[0].LateTTFT > 800 || last.Order[0].LateTPS == 0 {
		t.Fatalf("the trace row doesn't tell fastv's speed: %+v", last.Order[0])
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
	fresh(t)
	forgetSpeeds()
	t.Cleanup(forgetSpeeds)
	routes.Forget(provider.GroupPrefix + "g")
	t.Cleanup(func() { routes.Forget(provider.GroupPrefix + "g") })
	for _, v := range []string{"first", "second", "third"} {
		serveOn(t, v, "sk-"+v, []string{"m"}, h)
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

// A conversation affinity keeps where it is isn't a request Speed first
// decides: it doesn't count toward the next probe, and a probe's turn
// that fell on it goes to the next request routing decides. Counted, a
// long conversation spent the turns on its own requests, and new
// conversations went on to the first as well (lileo on Discord).
func TestSpeedFirstProbeSkipsKeptConversations(t *testing.T) {
	ask := speedGroup(t, cachedStreamed)
	sys := strings.Repeat("system ", 40)
	// a conversation of turns turns: its first goes where routing says,
	// and every later one stays there for its cache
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
			} else if who != on || why != "cache" {
				t.Fatalf("%s turn %d went to %s (%s), want %s kept for its cache", name, turn, who, why, on)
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
