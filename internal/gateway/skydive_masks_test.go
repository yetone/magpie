package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// skydiveSet changes the settings as a page does.
func skydiveSet(t *testing.T, f func(*settings.Settings)) {
	t.Helper()
	s := settings.Load()
	f(&s)
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

func skydiveMasking(t *testing.T, on bool) {
	t.Helper()
	skydiveSet(t, func(s *settings.Settings) { s.Redact = on })
}

// skydiveUnmaskedAccount sets whether ChatGPT is sent requests unmasked.
func skydiveUnmaskedAccount(t *testing.T, on bool) {
	t.Helper()
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	p.Unredacted = on
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
}

func skydiveAgentMasks(t *testing.T, mode string) {
	t.Helper()
	if err := access.SetAgentRedact("pi", mode); err != nil {
		t.Fatal(err)
	}
}

// skydiveMeanwhile are what may be set while a session goes on that nothing
// masks: who opens it, as before has it, and whether it is over with then.
var skydiveMeanwhile = map[string]struct {
	key    bool // a gateway key's, else an agent's of this computer
	before func(t *testing.T, id string)
	then   func(t *testing.T, id string)
	why    string // "" when it goes on
}{
	"masking turned on": {
		then: func(t *testing.T, _ string) { skydiveMasking(t, true) },
		why:  "masking was turned on",
	},
	"a key's session": {
		key:  true,
		then: func(t *testing.T, _ string) { skydiveMasking(t, true) },
		why:  "masking was turned on",
	},
	"its agent set to follow": {
		before: func(t *testing.T, _ string) { skydiveMasking(t, true); skydiveAgentMasks(t, "off") },
		then:   func(t *testing.T, _ string) { skydiveAgentMasks(t, "follow") },
		why:    "masking was turned on",
	},
	"its agent set to mask": {
		then: func(t *testing.T, _ string) { skydiveAgentMasks(t, "on") },
		why:  "can't mask what a Skydive session sees",
	},
	"its key set to follow": {
		key: true,
		before: func(t *testing.T, id string) {
			skydiveMasking(t, true)
			skydiveChange(t, "redact-key", access.Change{Key: id, Redact: "off"})
		},
		then: func(t *testing.T, id string) {
			skydiveChange(t, "redact-key", access.Change{Key: id, Redact: "follow"})
		},
		why: "masking was turned on",
	},
	"its account no longer sent unmasked": {
		before: func(t *testing.T, _ string) { skydiveMasking(t, true); skydiveUnmaskedAccount(t, true) },
		then:   func(t *testing.T, _ string) { skydiveUnmaskedAccount(t, false) },
		why:    "masking was turned on",
	},
	"an account sent unmasked": {
		before: func(t *testing.T, _ string) { skydiveUnmaskedAccount(t, true) },
		then:   func(t *testing.T, _ string) { skydiveMasking(t, true) },
	},
	"an agent never masked": {
		before: func(t *testing.T, _ string) { skydiveAgentMasks(t, "off") },
		then:   func(t *testing.T, _ string) { skydiveMasking(t, true) },
	},
	"a key never masked": {
		key:    true,
		before: func(t *testing.T, id string) { skydiveChange(t, "redact-key", access.Change{Key: id, Redact: "off"}) },
		then:   func(t *testing.T, _ string) { skydiveMasking(t, true) },
	},
}

// skydiveBegun is one of skydiveMeanwhile's going on, looked at every look,
// and its then.
func skydiveBegun(t *testing.T, name string, look time.Duration) (s *Server, client, far *skydiveEnd, then func()) {
	t.Helper()
	c := skydiveMeanwhile[name]
	was := skydiveLook
	skydiveLook = look
	t.Cleanup(func() { skydiveLook = was })
	s = skydiveServer(t)
	far, _ = skydiveChatGPT(t, nil)
	keys, secrets := newCaller(t, "Team")
	who := TokenFor("pi")
	if c.key {
		who = secrets[0]
	}
	if c.before != nil {
		c.before(t, keys[0].ID)
	}
	client, offer := skydiveOffered(t, "")
	skydiveJoin(t, client, far, skydiveKeyed(s, offer, who))
	client.send(t, `{"type":"input.text.append","text":"open the page"}`)
	if got := far.hears(t); !strings.Contains(got, "open the page") {
		t.Fatalf("ChatGPT was told %s", got)
	}
	return s, client, far, func() { t.Helper(); c.then(t, keys[0].ID) }
}

// A session is masked or not as it begins, so one that isn't is over once
// it would be: the app connects one before the user says anything
// (skydiveDesk.ahead), and what they said after turning masking on went to
// ChatGPT as it was written. One of who isn't masked either way goes on.
func TestSkydiveMasksMeanwhile(t *testing.T) {
	for name, c := range skydiveMeanwhile {
		t.Run(name, func(t *testing.T) {
			s, client, far, then := skydiveBegun(t, name, 10*time.Millisecond)
			then()
			if c.why == "" {
				time.Sleep(100 * time.Millisecond) // looked at a few times
				client.send(t, `{"type":"input.text.append","text":"use `+skydiveSecret+`"}`)
				if got := far.hears(t); !strings.Contains(got, skydiveSecret) {
					t.Errorf("ChatGPT was told %s", got)
				}
				return
			}
			if got := client.hears(t); gjson.Get(got, "error.code").Str != "session_ended" || !strings.Contains(gjson.Get(got, "error.message").Str, c.why) {
				t.Errorf("the client was told %s", got)
			}
			skydiveTold(t, s, s.Recent()[0].Route, "magpie ended it: ")
			skydiveEnds(t, s, 0)
		})
	}
}

// And nothing said before it is looked at goes out.
func TestSkydiveMasksAtOnce(t *testing.T) {
	for name, c := range skydiveMeanwhile {
		if !strings.Contains(c.why, "turned on") {
			continue
		}
		t.Run(name, func(t *testing.T) {
			_, client, far, then := skydiveBegun(t, name, time.Hour)
			then()
			client.send(t, `{"type":"input.text.append","text":"use `+skydiveSecret+`"}`)
			if got := client.hears(t); gjson.Get(got, "error.code").Str != "held_back" || !strings.Contains(gjson.Get(got, "error.message").Str, c.why) {
				t.Errorf("the client was told %s", got)
			}
			// what has none of the user's words goes on, and is the next
			// ChatGPT has
			did := `{"type":"computer.command.results","results":[{"command_id":"c1","status":"succeeded","timestamp":1.5}],"held_modifiers":["shift"]}`
			client.send(t, did)
			if got := far.hears(t); got != did {
				t.Errorf("ChatGPT was told %s", got)
			}
		})
	}
}

// One the gateway carries sealed ends as well: it can't hold back what is
// said in it. A key's that is never masked goes on.
func TestSkydiveSealedMasksMeanwhile(t *testing.T) {
	s, open := skydiveCarrier(t)
	keys, secrets := newCaller(t, "Team", "Never")
	skydiveChange(t, "redact-key", access.Change{Key: keys[1].ID, Redact: "off"})
	mine, never := open(""), open(secrets[1])
	open(secrets[0])
	skydiveEnds(t, s, 3)
	skydiveMasking(t, true)
	skydiveEnds(t, s, 1)
	if skydiveReaches(t, mine, 300*time.Millisecond) {
		t.Error("a sealed session goes on with masking on")
	}
	if !skydiveReaches(t, never, 20*time.Second) {
		t.Error("a key that is never masked had its session ended")
	}
	// and another isn't begun
	r := httptest.NewRequest("POST", "/realtime/sd", strings.NewReader(skydiveAsk))
	r.RemoteAddr = "127.0.0.1:50123"
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("a sealed session was opened with masking on: %d %s", w.Code, w.Body)
	}
}
