package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// markerWords is what a request said and a vendor's refusal prints back.
const markerWords = "zebra-quartz-lantern"

// hideWords is Show request content off (on), or on.
func hideWords(t *testing.T, on bool) {
	t.Helper()
	if err := settings.Save(settings.Settings{HideRequestText: on}); err != nil {
		t.Fatal(err)
	}
}

// onDisk is what of the test's folders and of the log has word.
func onDisk(t *testing.T, logs *syncLog, word string) []string {
	t.Helper()
	var out []string
	for _, f := range filesUnder(t) {
		if strings.Contains(f, word) {
			name, _, _ := strings.Cut(f, " ")
			out = append(out, name)
		}
	}
	if strings.Contains(logs.String(), word) {
		out = append(out, "the log")
	}
	return out
}

// chenni0828's #12086: with Show request content off, a vendor's 400 that
// quoted the request left the quote in the usage ledger and the route
// history. The disk has none of a vendor's words then, however it said
// them; the status, the kind of failure and the error's type stay, a call
// that failed inside a 200 still counts as failed, and the agent's answer
// and the Routing page's live calls are as they were.
func TestVendorsWordsAreNotKeptOnDisk(t *testing.T) {
	said := "messages.0: '" + markerWords + "' is not allowed here"
	body := func(typ string) string {
		b, _ := json.Marshal(map[string]any{"type": "error", "error": map[string]string{"type": typ, "message": said}})
		return string(b)
	}
	for _, c := range []struct {
		name    string
		f       fake
		status  int    // the ledger's
		errType string // the ledger's, hidden
		rests   bool
	}{
		{"refused", fake{code: 400, ctype: "application/json", reply: body("invalid_request_error")}, 400, "invalid_request_error", false},
		{"the type quotes it", fake{code: 400, ctype: "application/json", reply: body("bad words: " + markerWords)}, 400, "", false},
		{"not JSON", fake{code: 422, ctype: "text/plain", reply: said}, 422, "", false},
		{"inside a 200", fake{reply: sse(
			"event: message_start\n"+`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"m1","content":[],"usage":{"input_tokens":3,"output_tokens":1}}}`,
			"event: content_block_start\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			"event: content_block_delta\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello"}}`,
			"event: error\ndata: "+body("invalid_request_error"))}, 200, "invalid_request_error", false},
		{"out of credit", fake{code: 402, ctype: "application/json", reply: body("billing_error")}, 402, "billing_error", true},
		{"rate limited", fake{code: 429, ctype: "application/json", reply: body("rate_limit_error")}, 429, "rate_limit_error", false},
	} {
		for _, hide := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, hidden %v", c.name, hide), func(t *testing.T) {
				fresh(t)
				quickRetries(t)
				logs := keepLog(t)
				f := c.f
				setup(t, provider.Anthropic, &f)
				hideWords(t, hide)
				s := New()
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"fake/m1","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"`+markerWords+`"}]}`)))
				if !strings.Contains(rec.Body.String(), markerWords) {
					t.Errorf("the agent isn't told the vendor's words: %d %s", rec.Code, rec.Body)
				}
				rs := s.Trace(context.Background(), 0, 0).Routes
				if len(rs) != 1 || len(rs[0].Tries) == 0 || !strings.Contains(rs[0].Tries[0].Error, markerWords) {
					t.Fatalf("the live route lacks the vendor's words: %+v", rs)
				}
				saveRoute(rs[0]) // as a done route is, where this isn't a test
				saveRests()
				saveNotices()
				if !strings.Contains(rs[0].Tries[0].Error, markerWords) {
					t.Errorf("saving the route took the words off the live one: %+v", rs[0].Tries)
				}

				got := lastUsage(t)
				if !got.Failed() || got.Canceled() || got.Status != c.status {
					t.Errorf("the row doesn't say the call failed with %d: %+v", c.status, got)
				}
				where := onDisk(t, logs, markerWords)
				if !hide {
					for _, want := range []string{"usage", "routing"} {
						if !slices.ContainsFunc(where, func(p string) bool { return strings.Contains(p, want) }) {
							t.Errorf("shown, and %s lacks the vendor's words: %q", want, where)
						}
					}
					return
				}
				if len(where) > 0 {
					t.Errorf("hidden, and the vendor's words are in %q", where)
				}
				if got.Error != notKept || got.ErrType != c.errType {
					t.Errorf("the row says %q (%q), want %q (%q)", got.Error, got.ErrType, notKept, c.errType)
				}
				if c.rests {
					if len(onDisk(t, logs, `"why":`)) == 0 {
						t.Error("no rest was kept: the case tries nothing")
					}
				}
			})
		}
	}
}

// What a search API or a classifier said, and an app.log line of either,
// go the same way: both were asked with the request's words.
func TestSearchAndClassifierWordsAreNotKeptOnDisk(t *testing.T) {
	t.Run("search", func(t *testing.T) {
		// the whole query is taken out of a row anyway (logSearch): this API
		// says back a part of it
		const query = markerWords + " prices"
		fresh(t)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(400)
			fmt.Fprintf(w, `{"detail":{"error":"no results for %s"}}`, markerWords)
		}))
		defer srv.Close()
		if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: "tavily", Key: "tvly-k-0001", URL: srv.URL}); err != nil {
			t.Fatal(err)
		}
		for _, hide := range []bool{false, true} {
			logs := keepLog(t) // its own: the words are in the first one's
			forgetSearchKeys()
			set := settings.Load()
			set.HideRequestText = hide
			if err := settings.Save(set); err != nil {
				t.Fatal(err)
			}
			if hide {
				os.Remove(usage.Path())
			}
			if _, _, err := New().apiSearch(context.Background(), query); err == nil || !strings.Contains(err.Error(), markerWords) {
				t.Fatalf("the caller isn't told the API's words: %v", err)
			}
			rows, _ := searchRows(t)
			if len(rows) != 1 || !rows[0].Failed() || rows[0].Status != 400 {
				t.Fatalf("hidden %v: rows %+v", hide, rows)
			}
			if where := onDisk(t, logs, markerWords); (len(where) > 0) == hide {
				t.Errorf("hidden %v: the API's words are in %q", hide, where)
			}
		}
	})
	t.Run("classifier", func(t *testing.T) {
		resetClassified(t)
		s, _, _, c := intented(t, provider.Rule{Use: "b/big", Intent: "refactoring"})
		logs := keepLog(t)
		hideWords(t, true)
		c.set("", 400)
		const says = "classifier down" // clsUp's
		_, r := postOK(t, s, "kw1", chat("rename this package", nil, 0, ""))
		if r.Rule == nil || r.Rule.Classified == nil || !strings.Contains(r.Rule.Classified.Error, says) {
			t.Fatalf("the live route lacks the classifier's words: %+v", r.Rule)
		}
		saveRoute(r)
		if where := onDisk(t, logs, says); len(where) > 0 {
			t.Errorf("the classifier's words are in %q", where)
		}
		if !strings.Contains(r.Rule.Classified.Error, says) {
			t.Error("saving the route took the words off the live one")
		}
	})
}

// Every string of a route that can be a vendor's words is left out, in
// each place a route has one, and nothing of the route itself changes.
func TestKeptRouteLeavesOutEveryWord(t *testing.T) {
	fresh(t)
	hideWords(t, true)
	rest := func() *Rest { return &Rest{Why: failCredit, By: "vendor", Error: markerWords} }
	hit := func() *RuleHit {
		return &RuleHit{Classified: &Classified{By: "c/cls", Intents: []string{"writing"}, Said: markerWords, Error: markerWords, EffortError: markerWords, Tried: []ClassifierTry{{Error: markerWords}}}}
	}
	route := func() Route {
		return Route{ID: 7, Error: markerWords, Rule: hit(), Dynamic: &DynamicDecision{ClassifierError: markerWords},
			Nested: []NestedRule{{Rule: hit()}}, Order: []Weighed{{ID: "a", Rest: rest()}}, Left: []Weighed{{ID: "b", Rest: rest()}},
			CapHeld: &Weighed{ID: "c", Rest: rest()},
			Tries:   []Try{{ID: "a", Status: 402, Fail: failCredit, Error: markerWords, Rest: rest(), Auto: []provider.AutoPick{{Model: "m", Skipped: markerWords, Refused: markerWords}}}}}
	}
	r := route()
	k := keptRoute(r)
	b, err := json.Marshal(k)
	if err != nil || strings.Contains(string(b), markerWords) {
		t.Errorf("kept: %v %s", err, b)
	}
	if !reflect.DeepEqual(r, route()) {
		t.Errorf("the live route changed: %+v", r)
	}
	if k.ID != 7 || k.Tries[0].Status != 402 || k.Tries[0].Fail != failCredit || k.Order[0].Rest.Why != failCredit || k.Rule.Classified.By != "c/cls" {
		t.Errorf("more than the words went: %s", b)
	}
	// a number, or an intent of the user's, says nothing of the request
	for _, said := range []string{"2", "0.5", "writing", noIntent, ""} {
		h := hit()
		h.Classified.Said = said
		if got := keptRule(h).Classified.Said; got != said {
			t.Errorf("Said %q became %q", said, got)
		}
	}
	hideWords(t, false)
	if k := keptRoute(r); !reflect.DeepEqual(k, r) {
		t.Errorf("shown, and the kept route differs: %+v", k)
	}
}

// magpie's own sentences stay with the content hidden: a cancel is told
// from a failure by its words.
func TestOwnWordsAreKept(t *testing.T) {
	fresh(t)
	hideWords(t, true)
	for _, rec := range []usage.Record{
		{Status: 200},
		{Status: usage.StatusCanceled, Error: usage.AgentCanceled, ErrType: usage.CanceledErrType},
		{Status: 404, Error: "unknown model"},
		{Status: 502, Error: emptyReply},
	} {
		if got := keptRow(rec); got != rec {
			t.Errorf("%+v became %+v", rec, got)
		}
	}
	if got := keptRow(usage.Record{Status: 200, Error: markerWords}); got.Error != notKept || !got.Failed() {
		t.Errorf("a failure inside a 200 became %+v", got)
	}
}

// A rest kept without its words is the same rest after the next start:
// what it holds, why and till when. OpenAI's for an account that can't
// share its plan still says what works instead.
func TestRestWithoutItsWordsHoldsAfterARestart(t *testing.T) {
	fresh(t)
	forgetRated(t)
	keyWindows(t, nil)
	c := keyedOpenAI(t)
	s := New()
	hideWords(t, true)
	r := s.restAfter(&c, 429, http.Header{}, []byte(`{"error":{"message":"You exceeded your current quota for `+markerWords+`","code":"insufficient_quota"}}`))
	saveRests()
	if live, _ := restOf(r.Key); !strings.Contains(live.Error, markerWords) {
		t.Fatalf("the live rest lacks the vendor's words: %+v", live)
	}
	restartRests()
	got, ok := restOf(r.Key)
	if !ok || !got.Until.Equal(r.Until) || got.Why != r.Why || got.By != r.By || got.Error != notKept {
		t.Fatalf("after a restart %+v, want %+v without its words", got, r)
	}
	if got := restWords("ineligible", markerWords); strings.Contains(got, markerWords) || !strings.HasSuffix(got, " — "+provider.SIWCNotEligibleHint) {
		t.Errorf("an ineligible account's rest says %q", got)
	}
	if got := restWords("ineligible", ""); got != "" {
		t.Errorf("an unsaid rest says %q", got)
	}
}

// A picture's description tells what the request's picture shows, and
// Claude Code's screen in interactive mode shows the conversation: neither
// is written with the content hidden. Why the interactive mode ended is.
func TestDescriptionsAndScreensAreNotKeptOnDisk(t *testing.T) {
	fresh(t)
	logs := keepLog(t)
	hideWords(t, true)
	key := fmt.Sprintf("%064x", 7)
	s := New()
	s.saveSight(key, markerWords, "probe/eye")
	w := &lockedWriter{run: &subscriptionRun{}}
	screen := "claude-tui: Claude Code did not take the message\nclaude-tui: screen| ❯ " + markerWords + "\n"
	_, _ = w.Write([]byte(screen))
	if where := onDisk(t, logs, markerWords); len(where) > 0 {
		t.Errorf("hidden, and it is in %q", where)
	}
	if !strings.Contains(logs.String(), "claude: Claude Code did not take the message") {
		t.Errorf("why it ended isn't logged: %q", logs.String())
	}
	if !strings.Contains(w.run.stderr.String(), markerWords) {
		t.Error("the run's own copy, in memory, lost the screen")
	}
	hideWords(t, false)
	s.saveSight(key, markerWords, "probe/eye")
	_, _ = w.Write([]byte(screen))
	if where := onDisk(t, logs, markerWords); len(where) != 2 {
		t.Errorf("shown, and it is only in %q", where)
	}
}

// A log line of a vendor's words asks the same.
func TestLogWords(t *testing.T) {
	fresh(t)
	logs := keepLog(t)
	hideWords(t, true)
	log.Printf("m: %s", logWords(markerWords))
	log.Printf("m: %s", provider.WordsToKeep(markerWords))
	if got := logs.String(); strings.Contains(got, markerWords) || strings.Count(got, notKept) != 2 {
		t.Errorf("hidden: %q", got)
	}
	hideWords(t, false)
	if got := logWords(markerWords); got != markerWords {
		t.Errorf("shown: %q", got)
	}
}
