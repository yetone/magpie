package gateway

// The routes a gateway key's thinking levels hold beside the four APIs
// themselves (key_levels_test.go), one test a route.

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

func bearer(secret string) http.Header {
	return http.Header{"Authorization": {"Bearer " + secret}}
}

// A key without the setting, and one that asks inside its range, has its
// request sent as it was before there was one, byte for byte.
func TestKeyLevelsInsideTheRangeChangeNothing(t *testing.T) {
	fresh(t)
	v := newLevelVendor(t)
	id, secret := heldAtLevels(t, v)
	h := New().Handler()
	for _, c := range levelClients {
		for _, m := range []string{"c/m1", "r/m1", "a/claude-opus-4-8", "g/gemini-4-argon"} {
			for _, body := range []string{levelBody(c.body, m, "medium"), levelBody(c.bare, m, "")} {
				var sent []string
				for _, held := range []string{"", "low", "medium"} {
					holdLevels(t, id, held, map[string]string{"low": "high", "medium": "high"}[held])
					if w := keyDo(h, secret, "POST", levelBody(c.path, m, ""), body); w.Code != 200 {
						t.Fatalf("%s to %s: %d %s", c.name, m, w.Code, w.Body)
					}
					sent = append(sent, v.one(t).body)
				}
				if sent[1] != sent[0] || sent[2] != sent[0] {
					t.Errorf("%s to %s, %s:\nno range  %s\nlow-high  %s\nmed-high  %s", c.name, m, body, sent[0], sent[1], sent[2])
				}
			}
		}
	}
}

// A budget of thinking tokens is a level too: one above the range goes at
// the highest's, one below at the lowest's, one inside as it came.
func TestKeyLevelsHoldTokenBudgets(t *testing.T) {
	fresh(t)
	v := newLevelVendor(t)
	id, secret := heldAtLevels(t, v)
	if err := provider.Save(provider.Provider{ID: "b", Name: "B", Key: "k", Models: []string{"claude-sonnet-4-5"}, Anthropic: v.URL}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "f", Name: "F", Key: "k", Models: []string{"gemini-2.5-flash"}, Gemini: v.URL + "/v1beta"}); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"b/claude-sonnet-4-5", "f/gemini-2.5-flash"} {
		if err := provider.SetModelEfforts(m, []string{"low", "medium", "high"}); err != nil {
			t.Fatal(err)
		}
	}
	h := New().Handler()
	for _, c := range []struct {
		lowest, highest string
		asked           int64
		want            int64
	}{
		{"", "medium", 24576, 10000}, {"", "low", 24576, 4096}, {"high", "", 2048, 24000},
		{"", "medium", 8000, 0}, {"high", "", 24000, 0}, {"low", "high", 24576, 0}, // 0: as with no range
	} {
		n := string(mustJSON(c.asked))
		for _, r := range []struct{ path, body, at string }{
			{"/v1/messages", `{"model":"b/claude-sonnet-4-5","max_tokens":60000,"thinking":{"type":"enabled","budget_tokens":` + n + `},"messages":[{"role":"user","content":"hi"}]}`, "thinking.budget_tokens"},
			{"/v1beta/models/f/gemini-2.5-flash:generateContent", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"thinkingConfig":{"thinkingBudget":` + n + `}}}`, "generationConfig.thinkingConfig.thinkingBudget"},
		} {
			sent := func(lowest, highest string) string {
				t.Helper()
				holdLevels(t, id, lowest, highest)
				if w := keyDo(h, secret, "POST", r.path, r.body); w.Code != 200 {
					t.Fatalf("%s: %d %s", r.path, w.Code, w.Body)
				}
				return v.one(t).body
			}
			open, held := sent("", ""), sent(c.lowest, c.highest)
			if c.want == 0 && held != open || c.want != 0 && gjson.Get(held, r.at).Int() != c.want {
				t.Errorf("%s, %q to %q, a budget of %d: went %s, with no range %s, want %d", r.path, c.lowest, c.highest, c.asked, held, open, c.want)
			}
		}
	}
}

// A model that thinks unasked is asked at the key's highest where its own
// level is above it, and as it came where it isn't; one not known to is
// never given one.
func TestUnaskedLevels(t *testing.T) {
	fresh(t)
	for _, c := range []struct {
		model string
		on    bool
		want  string
	}{
		{"claude-opus-5-5", false, "medium"}, {"claude-sonnet-5", false, "high"}, {"claude-opus-4-8", true, "high"}, {"claude-opus-4-8", false, ""},
		{"gpt-5.5", false, "medium"}, {"gpt-5.5-pro", false, "high"}, {"gpt-5.2", false, ""}, {"gpt-4.1", false, ""},
		{"gemini-3.1-pro", false, "high"}, {"openai/gpt-5.5", false, "medium"}, {"m1", false, ""}, {"m1", true, "high"},
	} {
		p := provider.Provider{ID: "x", Name: "X", Models: []string{c.model}, Chat: "https://x.example/v1"}
		if got := unaskedLevel(p, c.model, c.on, []string{"low", "medium", "high"}); got != c.want {
			t.Errorf("%s, thinking on %v: %q, want %q", c.model, c.on, got, c.want)
		}
	}
	v := newLevelVendor(t)
	for _, p := range []provider.Provider{
		{ID: "o", Name: "O", Key: "k", Models: []string{"gpt-5.5"}, Responses: v.URL + "/v1"},
		{ID: "a", Name: "A", Key: "k", Models: []string{"claude-opus-5-5"}, Anthropic: v.URL},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		if err := provider.SetModelEfforts(p.ID+"/"+p.Models[0], []string{"low", "medium", "high"}); err != nil {
			t.Fatal(err)
		}
	}
	keys, secrets := newCaller(t, "Held")
	h := New().Handler()
	for _, m := range []struct{ model, at string }{{"o/gpt-5.5", "reasoning.effort"}, {"a/claude-opus-5-5", "output_config.effort"}} {
		for _, c := range levelClients {
			for _, k := range []struct{ highest, want string }{{"low", "low"}, {"high", ""}} {
				holdLevels(t, keys[0].ID, "", "")
				keyDo(h, secrets[0], "POST", levelBody(c.path, m.model, ""), levelBody(c.bare, m.model, ""))
				open := v.one(t).body
				holdLevels(t, keys[0].ID, "", k.highest)
				keyDo(h, secrets[0], "POST", levelBody(c.path, m.model, ""), levelBody(c.bare, m.model, ""))
				held := v.one(t).body
				if k.want == "" && held != open || k.want != "" && gjson.Get(held, m.at).String() != k.want {
					t.Errorf("%s to %s, highest %s: went %s, with no range %s", c.name, m.model, k.highest, held, open)
				}
			}
		}
	}
	// Thinking turned off, to a model whose API can't be told so: it would
	// think as unasked, and is asked at the least the range has.
	off := `{"model":"o/gpt-5.5","max_tokens":64000,"thinking":{"type":"disabled"},"messages":[{"role":"user","content":"hi"}]}`
	for _, k := range []struct{ highest, want string }{{"", ""}, {"low", "low"}, {"high", ""}} {
		holdLevels(t, keys[0].ID, "", k.highest)
		if w := keyDo(h, secrets[0], "POST", "/v1/messages", off); w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		if ask := v.one(t); gjson.Get(ask.body, "reasoning.effort").String() != k.want {
			t.Errorf("off, highest %q: went %s, want %q", k.highest, ask.body, k.want)
		}
	}
}

// A count is of the request as it would go: at the level the key may use.
func TestKeyLevelsHoldCounts(t *testing.T) {
	fresh(t)
	v := newLevelVendor(t)
	id, secret := heldAtLevels(t, v)
	h := New().Handler()
	holdLevels(t, id, "", "medium")
	w := keyDo(h, secret, "POST", "/v1/messages/count_tokens", levelBody(levelClients[2].body, "a/claude-opus-4-8", "high"))
	ask := v.one(t)
	if w.Code != 200 || !strings.HasSuffix(ask.path, "/count_tokens") || gjson.Get(ask.body, "output_config.effort").String() != "medium" {
		t.Fatalf("%d %s: %s %s", w.Code, w.Body, ask.path, ask.body)
	}
}

// Whatever picks the level of a group's member, the key holds it, and each
// model tried in turn is held by itself.
func TestKeyLevelsHoldGroupsAndFallbacks(t *testing.T) {
	s, a, b := ruled(t)
	for _, m := range []string{"a/small", "b/big"} {
		if err := provider.SetModelEfforts(m, []string{"low", "medium", "high"}); err != nil {
			t.Fatal(err)
		}
	}
	keys, secrets := newCaller(t, "Held")
	h := s.Handler()
	send := func(body string) {
		t.Helper()
		if w := keyDo(h, secrets[0], "POST", "/v1/chat/completions", body); w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	holdLevels(t, keys[0].ID, "", "medium")
	setMembers(t, []string{"a/small:high", "b/big"})
	send(chat("hi", nil, 0, `,"reasoning_effort":"low"`))
	if got := sentBody(t, a)["reasoning_effort"]; got != "medium" {
		t.Errorf("a member fixed at high: %v", got)
	}
	setMembers(t, []string{"b/big", "a/small"}, provider.Rule{Use: "a/small", Tokens: 1000, UseEffort: "high"})
	send(chat(long(2000), nil, 0, `,"reasoning_effort":"low"`))
	if got := sentBody(t, a)["reasoning_effort"]; got != "medium" {
		t.Errorf("a rule's effort of high: %v", got)
	}
	// the first out of quota, the next is held as itself: it stops at low
	setMembers(t, []string{"a/small", "b/big"})
	if err := provider.SetModelEfforts("b/big", []string{"low", "high"}); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.fail = 429
	a.mu.Unlock()
	send(chat("hi", nil, 0, `,"reasoning_effort":"high"`))
	if got, next := sentBody(t, a)["reasoning_effort"], sentBody(t, b)["reasoning_effort"]; got != "medium" || next != "low" {
		t.Errorf("fallback: %v, then %v", got, next)
	}
	// the call's row says the level asked beside the one sent
	r := lastRoute(s)
	if r.Effort != "high" || len(r.Tries) != 2 || r.Tries[0].Effort != "medium" || r.Tries[1].Effort != "low" {
		t.Errorf("traced at %q: %+v", r.Effort, r.Tries)
	}
}

// A provider's own Fallback is held as the model asked is.
func TestKeyLevelsHoldAProvidersFallback(t *testing.T) {
	plan, spare := &fake{t: t, code: 429, reply: `{"error":{"message":"slow down"}}`}, &fake{t: t, reply: `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}]}`}
	twoProviders(t, plan, spare)
	for _, m := range []string{"plan/m1", "spare/m2"} {
		if err := provider.SetModelEfforts(m, []string{"low", "medium", "high"}); err != nil {
			t.Fatal(err)
		}
	}
	keys, secrets := newCaller(t, "Held")
	holdLevels(t, keys[0].ID, "", "medium")
	w := keyDo(New().Handler(), secrets[0], "POST", "/v1/chat/completions", levelBody(levelClients[0].body, "plan/m1", "high"))
	if w.Code != 200 || gjson.GetBytes(plan.got, "reasoning_effort").String() != "medium" || gjson.GetBytes(spare.got, "reasoning_effort").String() != "medium" {
		t.Fatalf("%d %s: %s, then %s", w.Code, w.Body, plan.got, spare.got)
	}
}

// The provider's own extra fields go at no level above the key's either.
func TestKeyLevelsHoldExtraFields(t *testing.T) {
	fresh(t)
	v := newLevelVendor(t)
	id, secret := heldAtLevels(t, v)
	if err := provider.Save(provider.Provider{ID: "c", Name: "C", Key: "k", Models: []string{"m1"}, Chat: v.URL + "/v1", ExtraBody: provider.ExtraBody{"!reasoning_effort": json.RawMessage(`"high"`)}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	for highest, want := range map[string]string{"": "high", "low": "low"} {
		holdLevels(t, id, "", highest)
		if w := keyDo(h, secret, "POST", "/v1/chat/completions", levelBody(levelClients[0].body, "c/m1", "low")); w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		if ask := v.one(t); gjson.Get(ask.body, "reasoning_effort").String() != want {
			t.Errorf("highest %q: %s, want %s", highest, ask.body, want)
		}
	}
}

// A model reached by another name is held as the model, and one whose id
// says its level goes under the id of a level inside the range.
func TestKeyLevelsHoldNames(t *testing.T) {
	s, up := fasted(t)
	var ms []catalog.Model
	for _, id := range []string{"gemini-4-argon-high", "gemini-4-argon-low", "gemini-4-argon-medium", "glm-5"} {
		ms = append(ms, catalog.Model{ID: id})
	}
	if err := catalog.SaveLive("rl", "https://relay.example/v1", ms); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModels("rl", []string{"glm-5", "gemini-4-argon"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelEfforts("rl/glm-5", []string{"low", "medium", "high"}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Held")
	id, h := keys[0].ID, s.Handler()
	if _, err := access.Update("aliases-key", access.Change{Key: id, Aliases: map[string]string{"gpt-4": "rl/glm-5"}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ lowest, highest, model, effort, wantModel, wantEffort string }{
		{"", "medium", "gpt-4", "high", "glm-5", "medium"},
		{"", "low", "rl/gemini-4-argon", "high", "gemini-4-argon-low", ""},
		{"", "low", "rl/gemini-4-argon", "", "gemini-4-argon-low", ""},
		{"high", "", "rl/gemini-4-argon", "low", "gemini-4-argon-high", ""},
		{"", "low", "rl/gemini-4-argon-high", "", "gemini-4-argon-low", ""},
		{"medium", "", "rl/gemini-4-argon-low", "", "gemini-4-argon-medium", ""},
		{"", "medium", "rl/gemini-4-argon-low", "", "gemini-4-argon-low", ""},
		{"", "", "rl/gemini-4-argon-high", "", "gemini-4-argon-high", ""},
	} {
		holdLevels(t, id, c.lowest, c.highest)
		body := levelBody(levelClients[0].bare, c.model, "")
		if c.effort != "" {
			body = levelBody(levelClients[0].body, c.model, c.effort)
		}
		if w := keyDo(h, secrets[0], "POST", "/v1/chat/completions", body); w.Code != 200 {
			t.Fatalf("%+v: %d %s", c, w.Code, w.Body)
		}
		_, _, _, sent := up.last(t)
		if e, _ := sent["reasoning_effort"].(string); sent["model"] != c.wantModel || c.wantEffort != "" && e != c.wantEffort {
			t.Errorf("%+v: went %v", c, sent)
		}
	}
}

// Each turn of a Responses WebSocket is held as a request is, by the key as
// it is then.
func TestKeyLevelsHoldTheResponsesSocket(t *testing.T) {
	fresh(t)
	u := &respUp{}
	sockUp(t, u)
	if err := provider.SetModelEfforts("fake/m1", []string{"low", "medium", "high"}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Held")
	holdLevels(t, keys[0].ID, "", "medium")
	_, ts := sockServer(t)
	c, resp, err := dialSock(t, ts, "/v1/responses", bearer(secrets[0]))
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	first := last(c.turn(create("", userHi, `"reasoning":{"effort":"high"}`)))
	c.turn(create(first.Get("response.id").String(), userMore, `"reasoning":{"effort":"high"}`))
	if u.calls() != 2 {
		t.Fatalf("%d calls", u.calls())
	}
	for i := range 2 {
		if e := gjson.GetBytes(u.body(i), "reasoning.effort").String(); e != "medium" {
			t.Errorf("turn %d went at %q: %s", i+1, e, u.body(i))
		}
	}
}

// Another magpie asked with this one's key gets the model at a level the
// key here may use, and a key held there holds what is asked through it.
func TestKeyLevelsHoldRemoteMagpie(t *testing.T) {
	fresh(t)
	v := newLevelVendor(t)
	_, secret := heldAtLevels(t, v)
	keys, secrets := newCaller(t, "There")
	h := New().Handler()
	var hops []string
	there := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hops = append(hops, r.URL.Path)
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(there.Close)
	office, err := provider.Add(provider.Provider{ID: "office", Name: "Office", Key: secrets[0], Preset: provider.RemoteMagpiePreset, Chat: strings.TrimPrefix(there.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find(office)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	here, _ := access.List()
	var hereID string
	for _, k := range here {
		if k.Name == "Held" {
			hereID = k.ID
		}
	}
	for _, c := range []struct{ here, there, want string }{
		{"", "", "high"}, {"medium", "", "medium"}, {"", "medium", "medium"}, {"medium", "low", "low"},
	} {
		holdLevels(t, hereID, "", c.here)
		holdLevels(t, keys[0].ID, "", c.there)
		for _, client := range levelClients[:3] {
			hops = nil
			if w := keyDo(h, secret, "POST", client.path, levelBody(client.body, office+"/c/m1", "high")); w.Code != 200 {
				t.Fatalf("%s %+v: %d %s", client.name, c, w.Code, w.Body)
			}
			if ask := v.one(t); len(hops) == 0 || gjson.Get(ask.body, "reasoning_effort").String() != c.want {
				t.Errorf("%s, highest %q here, %q there: went through %v as %s, want %s", client.name, c.here, c.there, hops, ask.body, c.want)
			}
		}
	}
}

// A vendor's own API, called through /native: a request of an API magpie
// knows, each of a batch, and a level named on any other path; what isn't a
// request goes as it came.
func TestKeyLevelsHoldTheNativeAPI(t *testing.T) {
	fresh(t)
	up := newVendorAPI(t)
	saveVendor(t, provider.Provider{ID: "vendor", Name: "Vendor", Chat: up.URL + "/v1", Key: "vk", Models: []string{"m1"}})
	saveVendor(t, provider.Provider{ID: "an", Name: "An", Anthropic: up.URL, Key: "ak", Models: []string{"claude-opus-4-8"}})
	saveVendor(t, provider.Provider{ID: "gem", Name: "Gem", Gemini: up.URL + "/v1beta", Key: "gk", Models: []string{"gemini-4-argon"}})
	for _, m := range []string{"vendor/m1", "an/claude-opus-4-8", "gem/gemini-4-argon"} {
		if err := provider.SetModelEfforts(m, []string{"low", "medium", "high"}); err != nil {
			t.Fatal(err)
		}
	}
	keys, secrets := newCaller(t, "Held")
	h := nativeServe(t)
	for _, c := range []struct{ path, asked, want string }{
		{"vendor/v1/chat/completions", `{"model":"m1","reasoning_effort":"high", "messages":[]}`, `{"model":"m1","reasoning_effort":"medium", "messages":[]}`},
		{"vendor/v1/chat/completions", `{"model":"m1","messages":[{"role":"user","content":"reasoning_effort high"}]}`, ""},
		{"vendor/v1/responses", `{"model":"m1","reasoning":{"effort":"high"},"input":"hi"}`, `{"model":"m1","reasoning":{"effort":"medium"},"input":"hi"}`},
		{"vendor/v1/other/thing", `{"model":"m1","n":1,"reasoning_effort":"high"}`, `{"model":"m1","n":1,"reasoning_effort":"medium"}`},
		{"vendor/v1/other/thing", `{"model":"m1","n":1}`, ""},
		{"an/v1/messages", `{"model":"claude-opus-4-8","max_tokens":9,"output_config":{"effort":"high"},"messages":[]}`, `{"model":"claude-opus-4-8","max_tokens":9,"output_config":{"effort":"medium"},"messages":[]}`},
		{"an/v1/messages/batches", `{"requests":[{"custom_id":"1","params":{"model":"claude-opus-4-8","output_config":{"effort":"high"},"messages":[]}},{"custom_id":"2","params":{"model":"claude-opus-4-8","output_config":{"effort":"low"},"messages":[]}}]}`,
			`{"requests":[{"custom_id":"1","params":{"model":"claude-opus-4-8","output_config":{"effort":"medium"},"messages":[]}},{"custom_id":"2","params":{"model":"claude-opus-4-8","output_config":{"effort":"low"},"messages":[]}}]}`},
		{"gem/v1beta/models/gemini-4-argon:generateContent", `{"contents":[],"generationConfig":{"thinkingConfig":{"thinkingLevel":"HIGH"}}}`, `{"contents":[],"generationConfig":{"thinkingConfig":{"thinkingLevel":"MEDIUM"}}}`},
		{"gem/v1beta/models/gemini-4-argon:batchGenerateContent", `{"batch":{"input_config":{"requests":{"requests":[{"request":{"contents":[],"generationConfig":{"thinkingConfig":{"thinkingLevel":"high"}}}}]}}}}`,
			`{"batch":{"input_config":{"requests":{"requests":[{"request":{"contents":[],"generationConfig":{"thinkingConfig":{"thinkingLevel":"medium"}}}}]}}}}`},
	} {
		for highest, want := range map[string]string{"": c.asked, "medium": c.want} {
			if want == "" {
				want = c.asked
			}
			holdLevels(t, keys[0].ID, "", highest)
			n := len(up.asked())
			rec := nativeDo(h, "POST", "http://127.0.0.1:3425"+NativePath+c.path, "127.0.0.1:1", c.asked, "Content-Type", "application/json", "Authorization", "Bearer "+secrets[0])
			got := up.asked()
			if len(got) != n+1 {
				t.Fatalf("%s: %d %s", c.path, rec.Code, rec.Body)
			}
			if got[n].body != want {
				t.Errorf("%s, highest %q: went\n%s, want\n%s", c.path, highest, got[n].body, want)
			}
		}
	}
}

// A relay's id that says its level is held there too, in a path of its own
// API as in a body.
func TestKeyLevelsHoldTheNativeAPIsNames(t *testing.T) {
	fresh(t)
	up := newVendorAPI(t)
	saveVendor(t, provider.Provider{ID: "rl", Name: "Relay", Chat: up.URL + "/v1", Gemini: up.URL + "/v1beta", Key: "rk"})
	var ms []catalog.Model
	for _, id := range []string{"gemini-4-argon-high", "gemini-4-argon-low", "gemini-4-argon-medium", "glm-5"} {
		ms = append(ms, catalog.Model{ID: id})
	}
	if err := catalog.SaveLive("rl", up.URL+"/v1", ms); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Held")
	h := nativeServe(t)
	for _, highest := range []string{"", "medium"} {
		holdLevels(t, keys[0].ID, "", highest)
		want := cmp.Or(highest, "high")
		for _, c := range []struct{ path, body, wantPath, wantBody string }{
			{"/v1beta/models/gemini-4-argon-high:generateContent", `{"contents":[]}`, "/v1beta/models/gemini-4-argon-" + want + ":generateContent", `{"contents":[]}`},
			{"/v1/chat/completions", `{"model":"gemini-4-argon-high","messages":[]}`, "/v1/chat/completions", `{"model":"gemini-4-argon-` + want + `","messages":[]}`},
		} {
			n := len(up.asked())
			rec := nativeDo(h, "POST", "http://127.0.0.1:3425"+NativePath+"rl"+c.path, "127.0.0.1:1", c.body, "Content-Type", "application/json", "Authorization", "Bearer "+secrets[0])
			got := up.asked()
			if len(got) != n+1 {
				t.Fatalf("%s: %d %s", c.path, rec.Code, rec.Body)
			}
			if got[n].uri != c.wantPath || got[n].body != c.wantBody {
				t.Errorf("highest %q: went %s %s, want %s %s", highest, got[n].uri, got[n].body, c.wantPath, c.wantBody)
			}
		}
	}
}

// The path of a vendor's own API names the same model and the same API
// however its caller escaped it.
func TestKeyLevelsHoldTheNativeAPIHoweverEscaped(t *testing.T) {
	fresh(t)
	up := newVendorAPI(t)
	saveVendor(t, provider.Provider{ID: "rl", Name: "Relay", Chat: up.URL + "/v1", Gemini: up.URL + "/v1beta", Key: "rk"})
	var ms []catalog.Model
	for _, id := range []string{"gemini-4-argon-high", "gemini-4-argon-low", "gemini-4-argon-medium", "glm-5"} {
		ms = append(ms, catalog.Model{ID: id})
	}
	if err := catalog.SaveLive("rl", up.URL+"/v1", ms); err != nil {
		t.Fatal(err)
	}
	saveVendor(t, provider.Provider{ID: "o", Name: "O", Responses: up.URL + "/v1", Key: "ok", Models: []string{"gpt-5.5"}})
	if err := provider.SetModelEfforts("o/gpt-5.5", []string{"low", "medium", "high"}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Held")
	h := nativeServe(t)
	contents, unasked := `{"contents":[]}`, `{"model":"gpt-5.5","input":"hi"}`
	for _, c := range []struct{ path, body, held string }{
		// a model whose id says its level
		{"rl/v1beta/models/gemini-4-argon-high%3AgenerateContent", contents, "/v1beta/models/gemini-4-argon-low:generateContent"},
		{"rl/v1beta/%6dodels/gemini-4-argon-high:generateContent", contents, "/v1beta/models/gemini-4-argon-low:generateContent"},
		{"rl/v1beta/models%2Fgemini-4-argon-high:generateContent", contents, "/v1beta/models/gemini-4-argon-low:generateContent"},
		{"rl/v1beta/models/gemini-4-argon-hig%68:generateContent", contents, "/v1beta/models/gemini-4-argon-low:generateContent"},
		{"rl/v1%62eta/models/gemini-4-argon-high:generateContent/", contents, "/v1%62eta/models/gemini-4-argon-low:generateContent/"},
		// one that thinks above the key's highest when no level is named
		{"o/v1/responses", unasked, ""},
		{"o/v1/respons%65s", unasked, ""},
		{"o/v1/responses/", unasked, ""},
		{"o/v1%2Fresponses", unasked, ""},
	} {
		for _, highest := range []string{"", "low"} {
			holdLevels(t, keys[0].ID, "", highest)
			n := len(up.asked())
			rec := nativeDo(h, "POST", "http://127.0.0.1:3425"+NativePath+c.path, "127.0.0.1:1", c.body, "Content-Type", "application/json", "Authorization", "Bearer "+secrets[0])
			got := up.asked()
			if len(got) != n+1 {
				t.Fatalf("%s: %d %s", c.path, rec.Code, rec.Body)
			}
			_, uri, _ := strings.Cut(c.path, "/")
			uri = "/" + uri
			if highest != "" && c.held != "" {
				uri = c.held
			}
			if got[n].uri != uri {
				t.Errorf("%s, highest %q: went to %s, want %s", c.path, highest, got[n].uri, uri)
			}
			if c.held != "" || highest == "" {
				if got[n].body != c.body {
					t.Errorf("%s, highest %q: went %s, want it as it came", c.path, highest, got[n].body)
				}
			} else if at := gjson.Get(got[n].body, "reasoning.effort").String(); at != highest {
				t.Errorf("%s, highest %q: went %s, at %q", c.path, highest, got[n].body, at)
			}
		}
	}
}

// A Realtime session's frames that name a level, and no others, are held.
func TestKeyLevelsHoldRealtime(t *testing.T) {
	_, _, ts := rtServe(t)
	keys, secrets := newCaller(t, "Held")
	holdLevels(t, keys[0].ID, "", "medium")
	c, resp, err := rtDial(t, ts, "/v1/realtime?model=oa/gpt-realtime", bearer(secrets[0]))
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	for _, f := range []struct{ sent, want string }{
		{`{"type":"session.update","session":{"reasoning":{"effort":"high"},"voice":"cedar"}}`, `{"type":"session.update","session":{"reasoning":{"effort":"medium"},"voice":"cedar"}}`},
		{`{"type":"session.update","session":{"reasoning":{"effort":"low"}}}`, `{"type":"session.update","session":{"reasoning":{"effort":"low"}}}`},
		{`{"type":"session.update","session":{"instructions":"effort: high"}}`, `{"type":"session.update","session":{"instructions":"effort: high"}}`},
	} {
		rtSend(t, c, websocket.MessageText, f.sent)
		if _, b := rtRead(t, c); gjson.Get(b, "got").Raw != f.want {
			t.Errorf("%s went as %s", f.sent, b)
		}
	}
}

// A voice call Codex joins on its own sign-in is held as a session is.
func TestKeyLevelsHoldCodexsVoice(t *testing.T) {
	u, _, ts := voiceServe(t)
	keys, secrets := newCaller(t, "Held")
	holdLevels(t, keys[0].ID, "", "medium")
	c, resp, err := rtDial(t, ts, "/v1/live/"+voiceTestCall, voiceHeaders("Bearer "+secrets[0]))
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	for range 2 { // session.created, delegation.created
		rtRead(t, c)
	}
	for _, level := range []string{"high", "low"} {
		rtSend(t, c, websocket.MessageText, `{"type":"session.update","session":{"reasoning":{"effort":"`+level+`"},"instructions":"effort: high"}}`)
		want := `{"type":"session.update","session":{"reasoning":{"effort":"` + map[string]string{"high": "medium", "low": "low"}[level] + `"},"instructions":"effort: high"}}`
		if _, b := rtRead(t, c); gjson.Get(b, "got").Raw != want {
			t.Errorf("%s: OpenAI had %s", level, b)
		}
	}
	rtSend(t, c, websocket.MessageText, `{"type":"session.close"}`)
	voiceEnded(t, u)
}

// A plugin's provider that is sent the agent's request as it came gets it
// at the key's level, and otherwise byte for byte.
func TestKeyLevelsHoldRequestsSentAsTheyCame(t *testing.T) {
	pid, seen := asSentFake(t, true, "application/json", asSentWhole)
	if err := provider.SetModelEfforts(pid+"/fake-claude", []string{"low", "medium", "high"}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Held")
	h := New().Handler()
	for _, c := range []struct{ lowest, highest, asked, want string }{{"", "medium", "high", "medium"}, {"medium", "", "low", "medium"}} {
		body := strings.Replace(claudeCodeBody(pid+"/fake-claude", false), `"messages":`, `"output_config":{"effort":"`+c.asked+`"},"messages":`, 1)
		var sent []string
		for _, on := range []bool{false, true} {
			holdLevels(t, keys[0].ID, "", "")
			if on {
				holdLevels(t, keys[0].ID, c.lowest, c.highest)
			}
			req := httptest.NewRequest("POST", "/v1/messages?beta=true", strings.NewReader(body))
			for k, v := range ccAsSentHeaders {
				req.Header.Set(k, v)
			}
			req.Header.Set("Authorization", "Bearer "+secrets[0])
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			all := seen()
			sent = append(sent, all[len(all)-1].body)
		}
		if want := strings.Replace(sent[0], `"effort":"`+c.asked+`"`, `"effort":"`+c.want+`"`, 1); want == sent[0] || sent[1] != want {
			t.Errorf("%+v: no range\n%s\nheld\n%s", c, sent[0], sent[1])
		}
	}
}

// Codex on its ChatGPT account, a turn and a compaction: the level's value
// changes and nothing else of the request does.
func TestKeyLevelsHoldCodexsOwnRequests(t *testing.T) {
	codexSignedIn(t)
	var got []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.URL.Path+" "+string(b))
		if strings.HasSuffix(r.URL.Path, "/compact") {
			w.Write([]byte(`{"output":[{"type":"compaction","encrypted_content":"gAAAAAx"}]}`))
			return
		}
		w.Write([]byte(sse(`data: {"type":"response.created","response":{"id":"r1"}}`,
			`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":9,"output_tokens":2}}}`)))
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	keys, secrets := newCaller(t, "Held")
	h := New().Handler()
	for _, rest := range []string{"/responses", "/responses/compact"} {
		for _, c := range []struct{ lowest, highest, asked, want string }{
			{"", "medium", "high", "medium"}, {"medium", "", "low", "medium"}, {"low", "high", "medium", "medium"},
		} {
			body := `{"model":"gpt-5.5","stream":true,"instructions":"effort high low","reasoning":{"effort":"` + c.asked + `","summary":"auto"},"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"go on"}]}]}`
			got = nil
			for _, on := range []bool{false, true} {
				holdLevels(t, keys[0].ID, "", "")
				if on {
					holdLevels(t, keys[0].ID, c.lowest, c.highest)
				}
				if w := keyDo(h, secrets[0], "POST", CodexPath+rest, body); w.Code != 200 {
					t.Fatalf("%s: %d %s", rest, w.Code, w.Body)
				}
			}
			if len(got) != 2 || got[1] != strings.Replace(got[0], `"effort":"`+c.asked+`"`, `"effort":"`+c.want+`"`, 1) || !strings.Contains(got[1], `"effort":"`+c.want+`"`) {
				t.Errorf("%s %+v: %q", rest, c, got)
			}
		}
	}
}

// A compaction asked in one piece is held at the level it names, and given
// none where it names none.
func TestKeyLevelsHoldAUnaryCompaction(t *testing.T) {
	fresh(t)
	v := newLevelVendor(t)
	id, secret := heldAtLevels(t, v)
	h := New().Handler()
	holdLevels(t, id, "", "medium")
	for asked, want := range map[string]string{`"reasoning":{"effort":"high"},`: "medium", "": ""} {
		if w := keyDo(h, secret, "POST", "/v1/responses/compact", `{"model":"r/m1",`+asked+`"input":[{"type":"message","role":"user","content":"hi"}]}`); w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		if ask := v.one(t); !strings.HasSuffix(ask.path, "/compact") || gjson.Get(ask.body, "reasoning.effort").String() != want {
			t.Errorf("asked %q: %+v", asked, ask)
		}
	}
}

// Codex's web search, asked of a provider that searches by itself.
func TestKeyLevelsHoldCodexsSearch(t *testing.T) {
	fresh(t)
	relay := newSearchingRelay(t)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "relay-k", Responses: relay.URL + "/v1", Models: []string{"gpt-5.5"}, Searches: true}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelEfforts("relay/gpt-5.5", []string{"low", "medium", "high"}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Held")
	holdLevels(t, keys[0].ID, "", "medium")
	body := strings.Replace(codexSearchBody("relay/gpt-5.5"), "{", `{"reasoning":{"effort":"high"},`, 1)
	if w := keyDo(New().Handler(), secrets[0], "POST", "/v1/alpha/search", body); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	relay.mu.Lock()
	defer relay.mu.Unlock()
	if len(relay.bodies) != 1 || relay.paths[0] != "/v1/alpha/search" {
		t.Fatalf("reached %v", relay.paths)
	}
	if r, _ := relay.bodies[0]["reasoning"].(map[string]any); r["effort"] != "medium" {
		t.Errorf("searched at %v", relay.bodies[0]["reasoning"])
	}
}

// What magpie asks a model of its own settings for a request, a web search
// here, is held to the key's highest and not to its lowest.
func TestKeyLevelsHoldMagpiesOwnAsks(t *testing.T) {
	fresh(t)
	v := newLevelVendor(t)
	id, secret := heldAtLevels(t, v)
	s := New()
	for _, c := range []struct{ lowest, highest, picked, want string }{
		{"", "", "high", "high"}, {"", "medium", "high", "medium"}, {"", "medium", "low", "low"}, {"medium", "", "low", "low"},
	} {
		holdLevels(t, id, c.lowest, c.highest)
		who, ok := access.Authenticate(secret)
		if !ok {
			t.Fatal("the key isn't known")
		}
		s.searchWith(access.WithIdentity(t.Context(), who), provider.Provider{ID: "a"}, "claude-opus-4-8", "q", c.picked)
		if got := gjson.Get(v.one(t).body, "output_config.effort").String(); got != c.want {
			t.Errorf("%+v: asked at %q", c, got)
		}
	}
}

// A group's decision model is asked at no level above the key's highest;
// the key's lowest is about the turn, not about the model that routes it.
func TestKeyLevelsHoldTheDecisionModel(t *testing.T) {
	s, _, b, c := intented(t, provider.Rule{Use: "b/big", Intent: "writing or fixing tests"})
	p, err := provider.Find("c")
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "c", Name: "C", Key: "kc", Models: []string{"cls", "gpt-5.5"}, Chat: p.Chat}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("c", p.Chat, []catalog.Model{{ID: "gpt-5.5", Context: 32000}}); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"b/big", "c/gpt-5.5"} {
		if err := provider.SetModelEfforts(m, []string{"low", "medium", "high"}); err != nil {
			t.Fatal(err)
		}
	}
	// magpie asks it not to think, so its level is one a group gives it
	if err := provider.SaveGroup(provider.Group{Name: "Judge", Members: []string{"c/gpt-5.5:medium"}}); err != nil {
		t.Fatal(err)
	}
	g, _, _ := provider.FindGroup("group/r")
	g.Classifier = "group/judge"
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	c.set("1", 0)
	keys, secrets := newCaller(t, "Held")
	h := s.Handler()
	var asked []string
	for i, k := range [][2]string{{"", ""}, {"", "low"}, {"high", ""}} {
		holdLevels(t, keys[0].ID, k[0], k[1])
		n := c.n()
		if w := keyDo(h, secrets[0], "POST", "/v1/chat/completions", chat("add a unit test for the parser "+strings.Repeat("x", i), nil, 0, `,"reasoning_effort":"medium"`)); w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		if c.n() != n+1 {
			t.Fatalf("decision model asked %d times", c.n()-n)
		}
		asked = append(asked, gjson.Get(c.last(), "reasoning_effort").String())
		if got, want := sentBody(t, b)["reasoning_effort"], []string{"medium", "low", "high"}[i]; got != want {
			t.Errorf("%v: the turn went at %v, want %s", k, got, want)
		}
	}
	if !slices.Equal(asked, []string{"medium", "low", "medium"}) {
		t.Errorf("the decision model was asked at %q", asked)
	}
}

// The Claude subscription, answered through Claude Code.
func TestKeyLevelsHoldClaudeCode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for Claude Code")
	}
	fresh(t)
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("TMPDIR", t.TempDir())
	far := time.Now().Add(24 * time.Hour).UnixMilli()
	auth := map[string]any{"claudeAiOauth": map[string]any{"accessToken": "tok", "refreshToken": "r", "expiresAt": far, "subscriptionType": "max"}}
	os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	os.WriteFile(filepath.Join(home, ".claude", ".credentials.json"), mustJSON(auth), 0o600)
	os.WriteFile(filepath.Join(home, ".claude.json"), mustJSON(map[string]any{"oauthAccount": map[string]any{"emailAddress": "me@example.com", "accountUuid": "u-me"}}), 0o600)
	os.MkdirAll(filepath.Dir(provider.Path()), 0o755)
	os.WriteFile(filepath.Join(filepath.Dir(provider.Path()), "logins.json"), mustJSON([]map[string]any{
		{"agent": "claude", "user": "me@example.com", "plan": "max", "on": true, "seen": time.Now(), "auth": auth}}), 0o600)
	dir := t.TempDir()
	testenv.Program(t, filepath.Join(dir, "claude"), `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn":true,"authMethod":"oauth_token","apiProvider":"firstParty"}'; exit 0; fi
printf '%s\n' "$@" > `+dir+`/args
while read -r line; do
  echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-opus-5-5","usage":{"input_tokens":1}}}}'
  echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}}'
  echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}}'
  echo '{"type":"stream_event","event":{"type":"message_stop"}}'
  echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
done
`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
	keys, secrets := newCaller(t, "Held")
	s := New()
	t.Cleanup(s.subscription.abortAll)
	h := s.Handler()
	for i, c := range []struct{ lowest, highest, body, want string }{
		{"", "", levelClients[2].body, "--effort high"},
		{"", "low", levelClients[2].body, "--effort low"},
		{"", "low", levelClients[2].bare, "--effort low"},
		{"max", "", levelClients[2].body, "--effort max"},
	} {
		holdLevels(t, keys[0].ID, c.lowest, c.highest)
		os.Remove(filepath.Join(dir, "args"))
		body := strings.Replace(levelBody(c.body, "claude/claude-opus-5-5", "high"), `"hi"`, quote("hi "+strings.Repeat("x", i)), 1)
		if w := keyDo(h, secrets[0], "POST", "/v1/messages", body); w.Code != 200 {
			t.Fatalf("%+v: %d %s", c, w.Code, w.Body)
		}
		b, _ := os.ReadFile(filepath.Join(dir, "args"))
		if args := strings.Join(strings.Fields(string(b)), " "); !strings.Contains(args, c.want) {
			t.Errorf("%q to %q: no %q in %q", c.lowest, c.highest, c.want, args)
		}
	}
}

// The lists a key is given name the levels it may use alone, and Codex's is
// another list, by its ETag, for a key held otherwise.
func TestKeyLevelsInModelLists(t *testing.T) {
	chatgpt(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `W/"up"`)
		w.Write([]byte(`{"models":[{"slug":"gpt-6","priority":1,"default_reasoning_level":"medium","supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"}]}]}`))
	})
	codexSignedIn(t)
	v := newLevelVendor(t)
	id, secret := heldAtLevels(t, v)
	h := New().Handler()
	list := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		// the key beside a ChatGPT sign-in, which the backend's own list
		// is read with
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer chatgpt-token")
		r.Header.Set("X-Api-Key", secret)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w
	}
	tags := map[string]bool{}
	for _, c := range []struct{ lowest, highest, want string }{
		{"", "", "low,medium,high"}, {"", "medium", "low,medium"}, {"medium", "", "medium,high"}, {"high", "high", "high"},
	} {
		holdLevels(t, id, c.lowest, c.highest)
		if got := strings.Join(levelsListed(t, list("/v1/models").Body.Bytes(), "c/m1"), ","); got != c.want {
			t.Errorf("/v1/models, %q to %q: %s, want %s", c.lowest, c.highest, got, c.want)
		}
		for _, path := range []string{CodexPath + "/models", CodexCatalogPath} {
			w := list(path + "?client_version=0.162.1")
			if path != CodexCatalogPath { // which has none
				tags[w.Header().Get("ETag")] = true
			}
			for _, slug := range []string{"c/m1", "gpt-6"} {
				m := gjson.Get(w.Body.String(), `models.#(slug=="`+slug+`")`)
				if !m.Exists() {
					if slug == "c/m1" || path != CodexCatalogPath {
						t.Fatalf("%s lists no %s: %s", path, slug, w.Body)
					}
					continue
				}
				var got []string
				for _, l := range m.Get("supported_reasoning_levels.#.effort").Array() {
					got = append(got, l.String())
				}
				want := c.want
				if slug == "c/m1" && c.highest == "" {
					want += ",ultra" // Codex's own, after a model's levels
				}
				if strings.Join(got, ",") != want {
					t.Errorf("%s, %s, %q to %q: %v, want %s", path, slug, c.lowest, c.highest, got, want)
				}
				if d := m.Get("default_reasoning_level").String(); d != "" && !slices.Contains(got, d) {
					t.Errorf("%s, %s, %q to %q: %s by default, of %v", path, slug, c.lowest, c.highest, d, got)
				}
			}
		}
	}
	if len(tags) != 4 {
		t.Errorf("%d ETags for four lists: %v", len(tags), tags)
	}
}

// OpenCode's variants are a model's levels by name.
func TestOpenCodeVariantsAtAKeysLevels(t *testing.T) {
	for _, c := range []struct{ entry, want string }{
		{`{"id":"m","variants":{"low":{"a":1},"high":{"a":2},"high-fast":{"a":3},"mine":{}},"z":1}`, `{"id":"m","variants":{"low":{"a":1},"mine":{}},"z":1}`},
		{`{"variants":[{"id":"low"},{"id":"medium-fast"},{"id":"high"}]}`, `{"variants":[{"id":"low"},{"id":"medium-fast"}]}`},
		{`{"id":"m"}`, `{"id":"m"}`},
	} {
		if got := string(mustJSON(openCodeAtLevels(json.RawMessage(c.entry), []string{"low", "medium"}))); got != c.want {
			t.Errorf("%s: %s, want %s", c.entry, got, c.want)
		}
	}
}

// The request's row keeps the level asked beside the one it was sent at, so
// Usage tells what the key's range changed; one inside the range says the
// same twice, as without a range.
func TestKeyLevelsInUsage(t *testing.T) {
	fresh(t)
	v := newLevelVendor(t)
	id, secret := heldAtLevels(t, v)
	holdLevels(t, id, "low", "medium")
	h := New().Handler()
	for i, k := range []struct{ asked, sent string }{{"high", "medium"}, {"low", "low"}} {
		if w := keyDo(h, secret, "POST", "/v1/chat/completions", levelBody(levelClients[0].body, "c/m1", k.asked)); w.Code != 200 {
			t.Fatalf("asked %s: %d %s", k.asked, w.Code, w.Body)
		}
		var rows []string
		for until := time.Now().Add(20 * time.Second); len(rows) <= i && time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
			b, _ := os.ReadFile(usage.Path())
			rows = strings.Split(strings.TrimSpace(string(b)), "\n")
			if len(b) == 0 {
				rows = nil
			}
		}
		if len(rows) != i+1 {
			t.Fatalf("asked %s: %d rows in the ledger, want %d", k.asked, len(rows), i+1)
		}
		if row := gjson.Parse(rows[i]); row.Get("asked_effort").String() != k.asked || row.Get("effort").String() != k.sent {
			t.Errorf("asked %s: the row says asked %s, sent %s, want sent %s: %s", k.asked, row.Get("asked_effort"), row.Get("effort"), k.sent, rows[i])
		}
	}
}
