package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/claudetui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/wslrun"
)

// The refusals below are written from the wording of Claude Code's errors
// page, and their fields as Claude Code 2.1.337 and 2.1.357 hand on such an
// answer of a stand-in API's: no real one was seen.
const (
	tooOldModelSaid = "API Error: 400 Claude Code 2.1.337 does not support this model; version 2.1.990 or newer is required. Run 'claude update', or update the Claude desktop app, then try again."
	tooOldOrgSaid   = "API Error: 400 Claude Code 2.1.990 or later is required for your organization. You're on 2.1.337. Run 'claude update', or update the Claude desktop app, to continue."
	tooOldGuardSaid = "API Error: 400 Auto mode needs a newer version of Claude Code. Run 'claude update', then try again."
	tooOldPolicy    = "API Error: 400 Claude Code 2.1.337 is older than the minimum version required by your organization's policy. Run 'claude update'."

	// the model the stand-in's old Claude Code is refused, and another
	newModel, oldModel = "claude-opus-5-5", "claude-sonnet-5"
)

func tooOldResult(text, code string) string {
	m := map[string]any{"type": "result", "subtype": "success", "is_error": true, "result": text, "api_error_status": 400}
	if code != "" {
		m["api_error_code"] = code
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// tooOldHarness is a resumeHarness with two Claude Codes: the ordinary one,
// 2.1.337, which answers every turn of newModel with result, and newer,
// 2.1.995, which answers "ok". The second is on this computer once here is
// set. tui: the interactive mode is on. The ordinary one answers every turn
// that asks for auto mode's check with guardResult, once refuseGuard set it.
type tooOldHarness struct {
	*resumeHarness
	ordinary, newer string
	guardResult     string
	here            atomic.Bool
	taps            atomic.Bool  // the newer one loads the tap
	fetched         atomic.Int32 // how often one was asked for
	fetch           func() error // what the download comes to: nil has it here
}

func newTooOldHarness(t *testing.T, result string, tui bool) *tooOldHarness {
	t.Helper()
	h := &tooOldHarness{guardResult: filepath.Join(t.TempDir(), "guard-result")}
	h.resumeHarness = newScriptHarness(t, "ok", `echo "ran ${MG_NEWER:-old} ${MG_TEST_TUI:-print}" >> $log
if [ -z "$MG_NEWER" ]; then
  refusal=
  case " $* " in *`+newModel+`*) refusal='`+strings.ReplaceAll(result, "'", `'"'"'`)+`' ;; esac
  # a run is given ANTHROPIC_BETAS with the check and only then
  if [ -n "${ANTHROPIC_BETAS+set}" ] && [ -f '`+h.guardResult+`' ]; then refusal=$(cat '`+h.guardResult+`'); fi
  if [ -n "$refusal" ]; then
  # a test of a model (askClaude) reads one object, and gives its message with no line end
  case " $* " in *" json "*) ;; *) echo '{"type":"system","subtype":"init","session_id":"'$sid'"}' ;; esac
  while read -r line || [ -n "$line" ]; do
    case $line in *'"type":"control_request"'*)
      id=$(printf '%s' "$line" | sed 's/.*"request_id":"\([^"]*\)".*/\1/')
      echo '{"type":"control_response","response":{"subtype":"success","request_id":"'$id'"}}'
      continue ;;
    esac
    printf '%s\n' "$refusal"
  done
  exit 0
  fi
fi`)
	h.ordinary = claudeFind()
	h.newer = filepath.Join(t.TempDir(), "claude")
	testenv.Program(t, h.newer, "#!/bin/sh\nMG_NEWER=newer; export MG_NEWER\nexec '"+h.ordinary+"' \"$@\"\n")
	if tui {
		claudeTUIRuns = true
		helper := filepath.Join(t.TempDir(), "magpie")
		testenv.Program(t, helper, `#!/bin/sh
[ "$1" = "`+claudetui.Command+`" ] || exit 9
MG_TEST_TUI=tui; export MG_TEST_TUI
shift; claude=$1; shift
exec "$claude" "$@"
`)
		claudeTUIHelper = helper
	}
	need, fetch, taps, version := claudeForNeed, claudeFetchNewer, claudeLoadsTap, claudeCodeVersion
	forget := func() {
		claudeNeeds.Lock()
		clear(claudeNeeds.m)
		claudeNeeds.Unlock()
		claudeServedNewer.Lock()
		clear(claudeServedNewer.m)
		claudeServedNewer.Unlock()
		claudeGuarded.Store(false)
	}
	forget()
	t.Cleanup(func() {
		claudeTUIRuns, claudeTUIHelper = false, ""
		claudeForNeed, claudeFetchNewer, claudeLoadsTap, claudeCodeVersion = need, fetch, taps, version
		forget()
	})
	claudeCodeVersion = func(p string) string {
		if p == h.newer {
			return "2.1.995"
		}
		return "2.1.337"
	}
	claudeForNeed = func(n claudecode.Need) string {
		for _, p := range []string{h.ordinary, h.newer} {
			if n.Met(claudeCodeVersion(p)) && (p != h.newer || h.here.Load()) {
				return p
			}
		}
		return ""
	}
	claudeFetchNewer = func(ctx context.Context, n claudecode.Need) (string, error) {
		if p := claudeForNeed(n); p != "" {
			return p, nil
		}
		h.fetched.Add(1)
		if h.fetch != nil {
			if err := h.fetch(); err != nil {
				return "", err
			}
		}
		h.here.Store(true)
		return claudeForNeed(n), nil
	}
	claudeLoadsTap = func(p string) bool { return p != h.newer || h.taps.Load() }
	return h
}

// refuseGuard has the ordinary Claude Code refused every turn that asks for
// auto mode's check.
func (h *tooOldHarness) refuseGuard() {
	h.t.Helper()
	if err := os.WriteFile(h.guardResult, []byte(tooOldResult(tooOldGuardSaid, "")+"\n"), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// say asks h's Claude subscription model a turn; extra is fields of the
// request, each with a comma after it.
func (h *tooOldHarness) say(model, extra string, said ...string) (int, string, string) {
	h.t.Helper()
	var msgs []map[string]string
	for i, m := range said {
		if i > 0 {
			msgs = append(msgs, map[string]string{"role": "assistant", "content": "ok"})
		}
		msgs = append(msgs, map[string]string{"role": "user", "content": m})
	}
	b, _ := json.Marshal(msgs)
	body := `{"model":"` + model + `","max_tokens":100,` + extra + `"system":"rules","tools":[{"name":"read","input_schema":{"type":"object"}}],"messages":` + string(b) + `}`
	rec := httptest.NewRecorder()
	var u Usage
	code, msg := h.s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, h.p, model, []byte(body), &u)
	return code, msg, rec.Body.String()
}

// ran is how many runs there were of each kind: "old tui", "newer print"…
func (h *tooOldHarness) ran() map[string]int {
	out := map[string]int{}
	for _, log := range h.runs() {
		for _, line := range strings.Split(log, "\n") {
			if kind, ok := strings.CutPrefix(line, "ran "); ok {
				out[kind]++
			}
		}
	}
	return out
}

func (h *tooOldHarness) want(want map[string]int) {
	h.t.Helper()
	got := h.ran()
	for k, n := range want {
		if got[k] != n {
			h.t.Fatalf("runs %v, want %v", got, want)
		}
	}
	if len(got) != len(want) {
		h.t.Fatalf("runs %v, want %v", got, want)
	}
}

const guarded = `"safeguards":[{"type":"dangerous_tool_use"}],`

func TestClaudeTooOldIn(t *testing.T) {
	for _, c := range []struct {
		status     int
		code, text string
		want       *claudeTooOld
	}{
		{400, claudeTooOldCode, tooOldModelSaid, &claudeTooOld{need: claudecode.Need{Min: "2.1.990", Not: "2.1.337"}, model: true}},
		{400, "", tooOldModelSaid, &claudeTooOld{need: claudecode.Need{Min: "2.1.990", Not: "2.1.337"}, model: true}},
		{400, "", strings.TrimPrefix(tooOldModelSaid, "API Error: 400 "), &claudeTooOld{need: claudecode.Need{Min: "2.1.990", Not: "2.1.337"}, model: true}},
		{400, "", tooOldOrgSaid, &claudeTooOld{need: claudecode.Need{Min: "2.1.990", Not: "2.1.337"}, org: true}},
		{400, "", tooOldPolicy, &claudeTooOld{org: true}},
		{0, claudeTooOldCode, "API Error: something new", &claudeTooOld{}},
		// any other refusal goes back as it is
		{0, "", tooOldModelSaid, nil},
		{429, "", tooOldModelSaid, nil},
		{400, "", "API Error: 400 messages: \"Claude Code 2.1.337 does not support this model; version 2.1.990 or newer is required\"", nil},
		{400, "", tooOldGuardSaid, &claudeTooOld{need: claudecode.Need{Min: guardMin}, guard: true}},
		{429, "", tooOldGuardSaid, nil},
		{400, "", "API Error: 400 messages.0: Auto mode needs a newer version of Claude Code", nil},
		{400, "auto_mode_gateway_check_retired", "API Error: 400 no", nil},
		{400, "", "API Error: 400 This model is not supported", nil},
	} {
		got := claudeTooOldIn(c.status, c.code, c.text)
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%d %q %.90s: %+v, want %+v", c.status, c.code, c.text, got, c.want)
		}
	}
}

// A turn Anthropic refuses as made by too old a Claude Code, with nothing
// of its reply said, is asked again once on a newer one, in the mode the
// user has chosen, and the client has its answer. The model's next turns
// run there from the start, and another model's stay where they were.
func TestClaudeTooOldAskedOnNewer(t *testing.T) {
	for name, result := range map[string]string{
		"the code":       tooOldResult(tooOldModelSaid, claudeTooOldCode),
		"its words":      tooOldResult(tooOldModelSaid, ""),
		"organization":   tooOldResult(tooOldOrgSaid, claudeTooOldCode),
		"policy":         tooOldResult(tooOldPolicy, ""),
		"the code alone": tooOldResult("API Error: 400 other words", claudeTooOldCode),
	} {
		for _, tui := range []bool{true, false} {
			for _, stream := range []bool{false, true} {
				mode, extra := "print", ""
				if tui {
					mode = "tui"
				}
				if stream {
					extra = `"stream":true,`
				}
				t.Run(name+"/"+mode+map[bool]string{true: "/stream"}[stream], func(t *testing.T) {
					h := newTooOldHarness(t, result, tui)
					if code, msg, body := h.say(newModel, extra, "first"); code != 200 || !strings.Contains(body, "ok") || strings.Contains(body, "API Error") {
						t.Fatalf("%d %.300s %.400s", code, msg, body)
					}
					h.want(map[string]int{"old " + mode: 1, "newer " + mode: 1})
					// its next turn goes on in that run, another
					// conversation's starts one on the newer
					if code, msg, _ := h.say(newModel, extra, "first", "second"); code != 200 {
						t.Fatalf("%d %.300s", code, msg)
					}
					if code, msg, _ := h.say(newModel, extra, "another"); code != 200 {
						t.Fatalf("%d %.300s", code, msg)
					}
					h.want(map[string]int{"old " + mode: 1, "newer " + mode: 2})
					if code, msg, _ := h.say(oldModel, extra, "hello"); code != 200 {
						t.Fatalf("%d %.300s", code, msg)
					}
					h.want(map[string]int{"old " + mode: 2, "newer " + mode: 2})
					if n := h.fetched.Load(); n != 1 {
						t.Fatalf("a newer Claude Code was asked for %d times, want once", n)
					}
				})
			}
		}
	}
}

// Any other 400 goes back as it did, with no second try, and nothing is
// looked for.
func TestClaudeOtherRefusalNotAskedOnNewer(t *testing.T) {
	for _, tui := range []bool{true, false} {
		h := newTooOldHarness(t, tooOldResult("API Error: 400 messages.0: Claude Code 2.1.337 does not support this", ""), tui)
		code, msg, _ := h.say(newModel, "", "first")
		if code != 400 || strings.Contains(msg, "magpie:") {
			t.Fatalf("%d %.300s", code, msg)
		}
		if n := h.fetched.Load(); n != 0 || len(h.runs()) != 1 {
			t.Fatalf("asked for a newer one %d times, %v", n, h.ran())
		}
	}
}

// With no newer Claude Code to be had the turn is answered, with the version
// needed and what to do, and no account rests for it.
func TestClaudeTooOldNoNewer(t *testing.T) {
	for _, c := range []struct {
		name  string
		fetch error
		code  int
		says  []string
	}{
		{"downloading", claudecode.ErrNewerDownloading, 503, []string{claudeMissingSaid, "2.1.990 or later", "magpie is downloading", "240 MB"}},
		{"download off", claudecode.ErrDownloadOff, 400, []string{tooOldModelSaid, "2.1.990 or later", "`claude update`", "Download Claude Code automatically"}},
		{"newest too old", &claudecode.NewestTooOld{Newest: "2.1.800", Need: claudecode.Need{Min: "2.1.990"}}, 400, []string{tooOldModelSaid, "newest build is 2.1.800"}},
		{"failed", errors.New("a refused connection"), 400, []string{tooOldModelSaid, "2.1.990 or later", "`claude update`"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newTooOldHarness(t, tooOldResult(tooOldModelSaid, claudeTooOldCode), true)
			h.fetch = func() error { return c.fetch }
			code, msg, body := h.say(newModel, "", "first")
			if code != c.code {
				t.Fatalf("%d %.500s", code, msg)
			}
			for _, s := range c.says {
				if !strings.Contains(msg, s) {
					t.Errorf("%q isn't in %s", s, msg)
				}
			}
			h.want(map[string]int{"old tui": 1})
			// routing reads what it is answered with: the account is fine
			b := []byte(body)
			if tooLong(code, body) || provider.QuotaWords.Match(b) || modelRefused(code, b) || claudeOffWords.Match(b) || refusedWords.Match(b) {
				t.Errorf("read as another failure: %s", body)
			}
			if code == 503 != claudeNoRoom(code, b) {
				t.Errorf("the 503 rests the account: %s", body)
			}
			if code == 400 && retryable(code, b) {
				t.Errorf("asked of the next account: %s", body)
			}
			// it is there by the next turn, which is told nothing
			h.fetch = nil
			if code, msg, _ := h.say(newModel, "", "first"); code != 200 {
				t.Fatalf("%d %.500s", code, msg)
			}
			h.want(map[string]int{"old tui": 2, "newer tui": 1})
		})
	}
}

// A Claude Code in WSL is the distro's, beside the sign-in it runs on: magpie
// downloads none for it, runs no other in its place, and says where to update
// it.
func TestClaudeTooOldInWSL(t *testing.T) {
	h := newTooOldHarness(t, "", true)
	ran := claudeCLI{path: "/home/me/.local/bin/claude", wsl: &wslrun.Tool{Distro: "Ubuntu", Home: "/home/me"}}
	again, code, msg := claudeTooOldIn(400, claudeTooOldCode, tooOldModelSaid).answer(t.Context(), newerAsk{account: "acct", model: newModel}, ran, "", tooOldModelSaid, "", false)
	if again || code != 400 || !strings.Contains(msg, tooOldModelSaid) || !strings.Contains(msg, "2.1.990 or later") || !strings.Contains(msg, "`claude update` in WSL") {
		t.Fatalf("again %v: %d %s", again, code, msg)
	}
	if n := h.fetched.Load(); n != 0 {
		t.Fatalf("a Claude Code was asked for %d times", n)
	}
}

// A turn is asked again once: refused on the newer Claude Code too, it is
// answered with that.
func TestClaudeTooOldNewerRefusedToo(t *testing.T) {
	h := newTooOldHarness(t, tooOldResult(tooOldPolicy, claudeTooOldCode), true)
	testenv.Program(t, h.newer, "#!/bin/sh\nexec '"+h.ordinary+"' \"$@\"\n") // refused as the ordinary one is
	code, msg, _ := h.say(newModel, "", "first")
	if code != 400 || !strings.Contains(msg, tooOldPolicy) || !strings.Contains(msg, "refused there too") {
		t.Fatalf("%d %.500s", code, msg)
	}
	h.want(map[string]int{"old tui": 2})
}

// Once some of the reply, or a stream's keepalive, has reached the client
// the turn isn't asked again: its error says the next one runs on the newer
// Claude Code, which is had for it.
func TestClaudeTooOldReplyBegun(t *testing.T) {
	h := newTooOldHarness(t, "", true)
	old := claudeTooOldIn(400, claudeTooOldCode, tooOldModelSaid)
	calls := 0
	ask := func(begunWant bool) func(*claudeTooOld, string, bool) (bool, int, string) {
		return func(o *claudeTooOld, msg string, begun bool) (bool, int, string) {
			if calls++; begun != begunWant {
				t.Errorf("begun %v", begun)
			}
			return o.answer(t.Context(), newerAsk{account: "acct", model: newModel}, claudeCLI{path: h.ordinary}, "2.1.337", msg, "", begun)
		}
	}
	for _, stream := range []bool{true, false} {
		events := make(chan Event, 3)
		if stream {
			events <- Event{Kind: KAlive}
		} else {
			events <- Event{Kind: KText, Text: "some of it"}
		}
		events <- Event{Kind: KError, Text: tooOldModelSaid, Status: 400, Code: "invalid_request_error", tooOld: old}
		close(events)
		rec := httptest.NewRecorder()
		var u Usage
		hw := newHoldWriter(rec, false)
		code, msg := relayFailing(hw, httptest.NewRequest("POST", "/v1/messages", nil), provider.Anthropic, "Claude Code",
			&Request{Model: newModel, Stream: stream, tooOld: ask(true)}, events, &u, func(int, string) {}, nil, func(string, string, bool) {})
		if code == redoAsNewer || !strings.Contains(msg, "2.1.337 does not support") || !strings.Contains(msg, "ask again") {
			t.Fatalf("stream %v: %d %.500s", stream, code, msg)
		}
		if stream {
			hw.release()
			if !strings.Contains(rec.Body.String(), "ask again") {
				t.Fatalf("the client isn't told: %s", rec.Body.String())
			}
			// a reply that breaks off with it is no failure of the account's
			if n := failedNamed(hw.header, namedStatus([]byte(msg))); n != 400 || retryable(n, []byte(msg)) {
				t.Fatalf("status %d of %q", n, msg)
			}
		}
	}
	if calls != 2 || !h.here.Load() {
		t.Fatalf("%d calls, the newer one here %v", calls, h.here.Load())
	}
	if p := newerClaudeFor(newerAsk{account: "other", model: newModel}); p != h.newer {
		t.Fatalf("the next turn runs on %q", p)
	}
}

// What was refused is kept by the model when it is the model's, by the
// account and the model when it is the account's organization's, and for
// every request that asks for auto mode's check when it is that.
func TestClaudeNeedOf(t *testing.T) {
	newTooOldHarness(t, "", false)
	noteClaudeNeed(newerAsk{account: "a", model: "Claude-Opus-5-5[1m]"}, claudeTooOldIn(400, "", tooOldModelSaid))
	noteClaudeNeed(newerAsk{account: "a", model: oldModel}, claudeTooOldIn(400, "", tooOldOrgSaid))
	noteClaudeNeed(newerAsk{account: "a", model: oldModel, guard: true}, claudeTooOldIn(400, "", tooOldGuardSaid))
	for _, c := range []struct {
		ask newerAsk
		min string
	}{
		{newerAsk{"a", newModel, false}, "2.1.990"},
		{newerAsk{"b", newModel, false}, "2.1.990"},
		{newerAsk{"a", oldModel, false}, "2.1.990"},
		{newerAsk{"b", oldModel, false}, ""},
		{newerAsk{"a", "claude-haiku-4-5", false}, ""},
		{newerAsk{"b", oldModel, true}, guardMin},
		{newerAsk{"b", "claude-haiku-4-5", true}, guardMin},
		{newerAsk{"b", newModel, true}, "2.1.990"},
	} {
		if got := claudeNeedOf(c.ask); got.Min != c.min || got.Set() != (c.min != "") {
			t.Errorf("%+v: %+v, want %q", c.ask, got, c.min)
		}
	}
}

// Auto mode's check comes back from a newer Claude Code only as claude -p
// where it loads no tap: a request that asks for it runs so there, the next
// one without it in the interactive mode, and the provider page is told.
func TestClaudeNewerGuardRunsAsPrint(t *testing.T) {
	h := newTooOldHarness(t, tooOldResult(tooOldModelSaid, claudeTooOldCode), true)
	if code, msg, _ := h.say(newModel, guarded, "first"); code != 200 {
		t.Fatalf("%d %.300s", code, msg)
	}
	h.want(map[string]int{"old tui": 1, "newer print": 1})
	if m := ClaudeModeNow(); !m.Guard || len(m.Newer) != 0 {
		t.Fatalf("%+v", m)
	}
	if code, msg, _ := h.say(newModel, "", "other"); code != 200 {
		t.Fatalf("%d %.300s", code, msg)
	}
	h.want(map[string]int{"old tui": 1, "newer print": 1, "newer tui": 1})
	// a conversation in the interactive mode whose next turn asks for it
	if code, msg, _ := h.say(newModel, guarded, "other", "more"); code != 200 {
		t.Fatalf("%d %.300s", code, msg)
	}
	h.want(map[string]int{"old tui": 1, "newer print": 2, "newer tui": 1})
	// the ordinary Claude Code gives it back in the interactive mode
	if code, msg, _ := h.say(oldModel, guarded, "first"); code != 200 {
		t.Fatalf("%d %.300s", code, msg)
	}
	h.want(map[string]int{"old tui": 2, "newer print": 2, "newer tui": 1})
	if m := ClaudeModeNow(); m.Guard {
		t.Fatalf("still told of: %+v", m)
	}
}

// A newer Claude Code that loads the tap gives the check back in the
// interactive mode, and its replies as they are written.
func TestClaudeNewerThatLoadsTheTap(t *testing.T) {
	h := newTooOldHarness(t, tooOldResult(tooOldModelSaid, claudeTooOldCode), true)
	h.taps.Store(true)
	if code, msg, _ := h.say(newModel, guarded, "first"); code != 200 {
		t.Fatalf("%d %.300s", code, msg)
	}
	h.want(map[string]int{"old tui": 1, "newer tui": 1})
	if m := ClaudeModeNow(); m.Guard || len(m.Newer) != 0 {
		t.Fatalf("%+v", m)
	}
}

// The provider page is told of the models served by a newer Claude Code
// than the others, once one was and for as long as it is.
func TestClaudeModeNewer(t *testing.T) {
	h := newTooOldHarness(t, tooOldResult(tooOldModelSaid, claudeTooOldCode), true)
	if code, msg, _ := h.say(oldModel, "", "first"); code != 200 {
		t.Fatalf("%d %.300s", code, msg)
	}
	noteClaudeNeed(newerAsk{model: "claude-fable-6"}, claudeTooOldIn(400, "", tooOldModelSaid)) // refused, never served
	if m := ClaudeModeNow(); len(m.Newer) != 0 {
		t.Fatalf("%+v", m)
	}
	if code, msg, _ := h.say(newModel, "", "first"); code != 200 {
		t.Fatalf("%d %.300s", code, msg)
	}
	if m := ClaudeModeNow(); len(m.Newer) != 1 || m.Newer[0] != (ClaudeNewer{Model: newModel, Needs: "2.1.990"}) {
		t.Fatalf("%+v", m)
	}
	// the ordinary one was updated past what the model needs
	was := claudeCodeVersion
	claudeCodeVersion = func(string) string { return "2.1.996" }
	if m := ClaudeModeNow(); len(m.Newer) != 0 {
		t.Fatalf("%+v", m)
	}
	claudeCodeVersion = was
	h.taps.Store(true)
	if m := ClaudeModeNow(); len(m.Newer) != 0 {
		t.Fatalf("%+v", m)
	}
	h.taps.Store(false)
	claudeTUIRuns = false
	if m := ClaudeModeNow(); m.TUI || len(m.Newer) != 0 {
		t.Fatalf("%+v", m)
	}
}

// A model an organization's policy asks a newer Claude Code for isn't said
// to be one Anthropic serves to newer ones only.
func TestClaudeModeNewerNotTheOrganizations(t *testing.T) {
	h := newTooOldHarness(t, tooOldResult(tooOldOrgSaid, claudeTooOldCode), true)
	if code, msg, _ := h.say(newModel, "", "first"); code != 200 {
		t.Fatalf("%d %.300s", code, msg)
	}
	if m := ClaudeModeNow(); len(m.Newer) != 0 {
		t.Fatalf("%+v", m)
	}
}

// The provider editor's test of a model asks it on a newer Claude Code too,
// and says what is needed when there is none.
func TestAskClaudeTooOld(t *testing.T) {
	for _, tui := range []bool{true, false} {
		mode := map[bool]string{true: "tui", false: "print"}[tui]
		t.Run(mode, func(t *testing.T) {
			h := newTooOldHarness(t, tooOldResult(tooOldModelSaid, claudeTooOldCode), tui)
			h.fetch = func() error { return claudecode.ErrDownloadOff }
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			if err := askClaude(ctx, h.config, newModel); err == nil || !strings.Contains(err.Error(), "does not support this model") || !strings.Contains(err.Error(), "Download Claude Code automatically") {
				t.Fatal(err)
			}
			h.fetch = nil
			if err := askClaude(ctx, h.config, newModel); err != nil {
				t.Fatal(err)
			}
			h.want(map[string]int{"old " + mode: 2, "newer " + mode: 1})
			if err := askClaude(ctx, h.config, newModel); err != nil {
				t.Fatal(err)
			}
			h.want(map[string]int{"old " + mode: 2, "newer " + mode: 2})
		})
	}
}

// Auto mode's check refused as asked for by too old a Claude Code: the turn
// is asked again once on a newer one, as claude -p, which gives the check
// back there. The next requests that ask for the check go there from the
// start, whatever their model; one that doesn't ask for it runs as it did.
func TestClaudeAutoModeTooOldAskedOnNewer(t *testing.T) {
	for _, tui := range []bool{true, false} {
		for _, stream := range []bool{true, false} {
			mode, extra := map[bool]string{true: "tui", false: "print"}[tui], map[bool]string{true: `"stream":true,`}[stream]
			t.Run(mode+map[bool]string{true: "/stream"}[stream], func(t *testing.T) {
				h := newTooOldHarness(t, "", tui)
				h.refuseGuard()
				say := func(model, extra string, said ...string) {
					t.Helper()
					if code, msg, body := h.say(model, extra, said...); code != 200 || !strings.Contains(body, "ok") || strings.Contains(body, "API Error") {
						t.Fatalf("%d %.300s %.400s", code, msg, body)
					}
				}
				say(oldModel, extra, "before")
				h.want(map[string]int{"old " + mode: 1})
				say(oldModel, extra+guarded, "first")
				h.want(map[string]int{"old " + mode: 2, "newer print": 1})
				if m := ClaudeModeNow(); m.Guard != tui || len(m.Newer) != 0 {
					t.Fatalf("the provider page is told %+v", m)
				}
				// its next turn, another model's, and one of a
				// conversation begun without the check
				say(oldModel, extra+guarded, "first", "second")
				say("claude-haiku-4-5", extra+guarded, "another")
				say(oldModel, extra+guarded, "before", "with it")
				if got := h.ran(); got["old "+mode] != 2 || got["newer print"] < 3 || len(got) != 2 {
					t.Fatalf("runs %v", got)
				}
				was := h.ran()["newer print"]
				say(oldModel, extra, "without it")
				h.want(map[string]int{"old " + mode: 3, "newer print": was})
				if n := h.fetched.Load(); n != 1 {
					t.Fatalf("a newer Claude Code was asked for %d times, want once", n)
				}
			})
		}
	}
}

// The same words for a request that asked for no check go back as they
// came, with no second try, and nothing is looked for or kept.
func TestClaudeAutoModeRefusalWithoutTheCheck(t *testing.T) {
	for _, tui := range []bool{true, false} {
		h := newTooOldHarness(t, tooOldResult(tooOldGuardSaid, ""), tui)
		code, msg, _ := h.say(newModel, "", "first")
		if code != 400 || !strings.Contains(msg, "Auto mode needs a newer version") || strings.Contains(msg, "magpie") {
			t.Fatalf("%d %.300s", code, msg)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		if err := askClaude(ctx, h.config, newModel); err == nil || !strings.Contains(err.Error(), "Auto mode needs a newer version") || strings.Contains(err.Error(), "magpie") {
			t.Fatal(err)
		}
		if n := h.fetched.Load(); n != 0 || h.ran()["newer print"]+h.ran()["newer tui"] != 0 {
			t.Fatalf("asked for a newer one %d times, %v", n, h.ran())
		}
		if n := claudeNeedOf(newerAsk{model: newModel, guard: true}); n.Set() {
			t.Fatalf("kept %+v", n)
		}
	}
}

// With no newer Claude Code to be had, a request that asks for the check is
// answered with the version needed and what to do.
func TestClaudeAutoModeNoNewer(t *testing.T) {
	for _, c := range []struct {
		name  string
		fetch error
		code  int
		says  []string
	}{
		{"downloading", claudecode.ErrNewerDownloading, 503, []string{claudeMissingSaid, "auto mode's check needs " + guardMin + " or later", "magpie is downloading"}},
		{"download off", claudecode.ErrDownloadOff, 400, []string{tooOldGuardSaid, "auto mode's check needs a newer Claude Code, " + guardMin + " or later", "`claude update`", "Download Claude Code automatically"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newTooOldHarness(t, "", true)
			h.refuseGuard()
			h.fetch = func() error { return c.fetch }
			code, msg, _ := h.say(oldModel, guarded, "first")
			if code != c.code {
				t.Fatalf("%d %.500s", code, msg)
			}
			for _, s := range c.says {
				if !strings.Contains(msg, s) {
					t.Errorf("%q isn't in %s", s, msg)
				}
			}
			h.want(map[string]int{"old tui": 1})
			// one that doesn't ask for it is answered all the same
			if code, msg, _ := h.say(oldModel, "", "other"); code != 200 {
				t.Fatalf("%d %.300s", code, msg)
			}
			h.want(map[string]int{"old tui": 2})
		})
	}
}

// A turn that asks for the check is asked again once: refused on the newer
// Claude Code too, it is answered with that.
func TestClaudeAutoModeNewerRefusedToo(t *testing.T) {
	h := newTooOldHarness(t, "", true)
	h.refuseGuard()
	testenv.Program(t, h.newer, "#!/bin/sh\nexec '"+h.ordinary+"' \"$@\"\n") // refused as the ordinary one is
	code, msg, _ := h.say(oldModel, guarded, "first")
	if code != 400 || !strings.Contains(msg, tooOldGuardSaid) || !strings.Contains(msg, "refused there too") {
		t.Fatalf("%d %.500s", code, msg)
	}
	h.want(map[string]int{"old tui": 1, "old print": 1})
}

// A newer Claude Code that loads the tap gives the check back in the
// interactive mode, and the ordinary one is run again once it is new enough.
func TestClaudeAutoModeStaysInteractiveWhereItCan(t *testing.T) {
	h := newTooOldHarness(t, "", true)
	h.refuseGuard()
	h.taps.Store(true)
	if code, msg, _ := h.say(oldModel, guarded, "first"); code != 200 {
		t.Fatalf("%d %.300s", code, msg)
	}
	h.want(map[string]int{"old tui": 1, "newer tui": 1})
	if m := ClaudeModeNow(); m.Guard {
		t.Fatalf("%+v", m)
	}
	// the ordinary one was updated past what the check needs
	claudeCodeVersion = func(string) string { return "2.1.996" }
	if err := os.Remove(h.guardResult); err != nil {
		t.Fatal(err)
	}
	if code, msg, _ := h.say(oldModel, guarded, "another"); code != 200 {
		t.Fatalf("%d %.300s", code, msg)
	}
	h.want(map[string]int{"old tui": 2, "newer tui": 1})
}
