package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/routes"
)

// In turn with Stays on Auto keeps a DeepSeek conversation on the key that
// answered it while DeepSeek still has it cached (danuonuo365 on X: "对于
// dpsk这种provider缓存有数小时的他也会在一个turn结束以后直接换账号 … 连5分钟
// 都没有就自动轮换账号了"). DeepSeek clears an unused cache "within a few
// hours to a few days"; going round at each message sent the whole
// conversation again, uncached, to the next key every turn. Once cold it
// goes round; Within a turn, Session and Off are as they were, and so is
// every other vendor, an Anthropic hour cache and an OpenAI key included.
func TestRotateKeepsADeepSeekCacheAcrossTurns(t *testing.T) {
	provider.ForgetReorders() // an earlier test's, which clocks put back below are before
	deepseek := func(key string) candidate {
		return candidate{p: provider.Provider{ID: "deepseek", Key: key, Chat: "https://api.deepseek.com/v1", Anthropic: "https://api.deepseek.com/anthropic", Routing: provider.Rotate}, model: "deepseek-v4-pro", rest: "deepseek"}
	}
	anthropic := func(key string) candidate {
		return candidate{p: provider.Provider{ID: "ant", Key: key, Anthropic: "https://api.anthropic.com", Routing: provider.Rotate}, model: "claude-sonnet-5-5", rest: "ant"}
	}
	openai := func(key string) candidate {
		return candidate{p: provider.Provider{ID: "oai", Key: key, Chat: "https://api.openai.com/v1", Routing: provider.Rotate}, model: "gpt-6-luna", rest: "oai"}
	}
	first := []byte(`{"messages":[{"role":"user","content":"fix the bug"}]}`)
	again := []byte(`{"messages":[{"role":"user","content":"fix the bug"},{"role":"assistant","content":"done"},{"role":"user","content":"now the tests"}]}`)
	tool := []byte(`{"messages":[{"role":"user","content":"fix the bug"},{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"ls","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"a.go"}]}]}`)
	cached := Usage{Input: 300, CacheRead: 13696}
	for i, c := range []struct {
		name       string
		mode       string
		last, next candidate
		u          Usage
		body       []byte
		ago        time.Duration
		why        string
	}{
		{"DeepSeek, the next turn 2 minutes on", "", deepseek("sk-a"), deepseek("sk-b"), cached, again, 2 * time.Minute, "cache"},
		{"DeepSeek, 26 minutes on", "", deepseek("sk-a"), deepseek("sk-b"), cached, again, 26 * time.Minute, "cache"},
		{"DeepSeek, past its window", "", deepseek("sk-a"), deepseek("sk-b"), cached, again, deepseekCold + time.Minute, "new-turn"},
		{"DeepSeek, nothing worth keeping cached", "", deepseek("sk-a"), deepseek("sk-b"), Usage{Input: 300, CacheRead: 100}, again, 2 * time.Minute, "new-turn"},
		{"DeepSeek, within a turn", "", deepseek("sk-a"), deepseek("sk-b"), cached, tool, 2 * time.Minute, "turn"},
		{"DeepSeek, Stays within a turn", provider.AffinityTurn, deepseek("sk-a"), deepseek("sk-b"), cached, again, 2 * time.Minute, "new-turn"},
		{"DeepSeek, Stays off", provider.AffinityOff, deepseek("sk-a"), deepseek("sk-b"), cached, again, 2 * time.Minute, "off"},
		{"Anthropic key, 2 minutes on", "", anthropic("sk-a"), anthropic("sk-b"), cached, again, 2 * time.Minute, "new-turn"},
		{"Anthropic key, an hour cache", "", anthropic("sk-a"), anthropic("sk-b"), Usage{Input: 300, CacheRead: 13696, CacheWrite: 2000, CacheWrite1h: 2000}, again, 2 * time.Minute, "new-turn"},
		{"OpenAI key, 2 minutes on", "", openai("sk-a"), openai("sk-b"), cached, again, 2 * time.Minute, "new-turn"},
	} {
		h := http.Header{}
		h.Set("x-claude-code-session-id", "rotate-deepseek-"+string(rune('a'+i)))
		cs := []candidate{c.next, c.last}
		pl := planned{order: []Weighed{{}, {}}}
		_, _, _, key := affine("t", c.mode, true, false, false, false, h, provider.Anthropic, first, first, cs, pl)
		answered(key, &c.last, 1, c.u)
		t.Cleanup(func() { sticks.Lock(); delete(sticks.m, key); sticks.Unlock() })
		sticks.Lock()
		st := sticks.m[key]
		st.at = st.at.Add(-c.ago)
		st.hour.at = st.hour.at.Add(-c.ago)
		sticks.m[key] = st
		sticks.Unlock()
		got, _, a, _ := affine("t", c.mode, true, false, false, false, h, provider.Anthropic, c.body, c.body, cs, pl)
		kept := c.why == "cache" || c.why == "turn"
		if a.Why != c.why || a.Kept != kept {
			t.Fatalf("%s: why %q kept %v, want %q", c.name, a.Why, a.Kept, c.why)
		}
		want := c.next
		if kept {
			want = c.last
		}
		if got[0].who() != want.who() {
			t.Fatalf("%s: went to %s, want %s", c.name, got[0].who(), want.who())
		}
	}
}

// The same through the gateway, for a provider's keys routed In turn and
// for a group routed In turn over two DeepSeek providers: the second turn,
// sent at once, reads the first key's cache rather than going round. A
// provider of another vendor still goes round.
func TestRotateKeepsADeepSeekCacheThroughTheGateway(t *testing.T) {
	const (
		turn1 = `{"role":"user","content":"hi"}`
		turn2 = `,{"role":"assistant","content":"yo"},{"role":"user","content":"more"}`
	)
	at := func(t *testing.T, s *Server, v *keyed) {
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			v.ServeHTTP(rec, r)
			res := rec.Result()
			res.Request = r
			return res, nil
		})
	}
	for _, c := range []struct {
		name, host, model string
		group             bool
		moves             bool
		why               string
	}{
		{"DeepSeek's keys", "https://api.deepseek.com", "ds/deepseek-v4-pro", false, false, "cache"},
		{"a group of two DeepSeek providers", "https://api.deepseek.com", "group/pair", true, false, "cache"},
		{"another vendor's keys", "https://relay.example.com/v1", "ds/deepseek-v4-pro", false, true, "new-turn"},
	} {
		fresh(t)
		v := &keyed{}
		if c.group {
			for _, id := range []string{"da", "db"} {
				if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k-" + id, Models: []string{"deepseek-v4-pro"}, Chat: c.host}); err != nil {
					t.Fatal(err)
				}
			}
			if err := provider.SaveGroup(provider.Group{Name: "Pair", Members: []string{"da/deepseek-v4-pro", "db/deepseek-v4-pro"}, Routing: provider.Rotate}); err != nil {
				t.Fatal(err)
			}
			routes.Forget(provider.GroupPrefix + "pair")
		} else {
			p := provider.Provider{ID: "ds", Name: "DS", Key: "k1", Keys: []provider.KeyAccount{{Key: "k2"}}, Models: []string{"deepseek-v4-pro"}, Chat: c.host, Routing: provider.Rotate}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			routes.Forget("ds")
		}
		s := New()
		at(t, s, v)
		postAs(t, s, "s1", `{"model":"`+c.model+`","messages":[`+turn1+`]}`)
		postAs(t, s, "s1", `{"model":"`+c.model+`","messages":[`+turn1+turn2+`]}`)
		if len(v.tried) != 2 {
			t.Fatalf("%s: asked %v", c.name, v.tried)
		}
		r := s.trace.routes[len(s.trace.routes)-1]
		if moved := v.tried[0] != v.tried[1]; moved != c.moves || r.Affinity == nil || r.Affinity.Why != c.why {
			t.Errorf("%s: keys %v (%+v), want moved %v by %s", c.name, v.tried, r.Affinity, c.moves, c.why)
		}
	}
}
