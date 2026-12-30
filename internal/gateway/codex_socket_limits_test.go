package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// zyh6036 on X: a week reset showed 100% left, then a while later
// yesterday's 29% again. A kept socket's handshake says the account's
// windows as they were when it was opened, and every later turn on it said
// them again, over what the turn's own event tells. A later turn says its
// own event's windows, and none at all when it has no such event.
func TestCodexKeptSocketSaysTheTurnsOwnWindows(t *testing.T) {
	socketOn(t)
	now := time.Now().Truncate(time.Second)
	was, renewed := now.Add(6*24*time.Hour), now.Add(7*24*time.Hour)
	f := &fakeSocketBackend{keep: true, shake: map[string]string{
		"x-codex-secondary-used-percent":    "71",
		"x-codex-secondary-window-minutes":  "10080",
		"x-codex-secondary-reset-at":        strconv.FormatInt(was.Unix(), 10),
		"x-codex-credits-has-credits":       "False",
		"x-codex-plan-type":                 "pro",
		"x-codex-active-limit":              "secondary",
		"x-spark-secondary-used-percent":    "64",
		"x-spark-limit-name":                "Spark",
		"x-codex-turn-state":                "ts-1",
		"x-codex-rate-limit-reached-type":   "secondary",
		"x-codex-secondary-over-limit-note": "said of then",
	}}
	reply := keptReply(f)
	f.frames = func(turn socketTurn) []string {
		if strings.Contains(string(turn.msg), "after the reset") {
			return append([]string{fmt.Sprintf(`{"type":"codex.rate_limits","plan_type":"pro","rate_limits":{"allowed":true,`+
				`"primary":null,"secondary":{"used_percent":0,"window_minutes":10080,"reset_at":%d}}}`, renewed.Unix())}, reply(turn)...)
		}
		return reply(turn)
	}
	chatgpt(t, f.ServeHTTP)
	say := func(items ...string) http.Header {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(keptTurn("conv-1", "gpt-5.5", items...)))
		req.Header.Set("Authorization", "Bearer chatgpt-token-acct-1")
		req.Header.Set("chatgpt-account-id", "acct-1")
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
			t.Fatalf("%d: %s", rec.Code, rec.Body.String())
		}
		return rec.Header()
	}
	week := func(h http.Header) []provider.CodexLimit { return codexHeaderLimits(h, now) }

	first := say(userPing)
	if ls := week(first); len(ls) != 1 || ls[0].Used != 71 || !ls[0].Resets.Equal(was) {
		t.Fatalf("the first turn's windows: %+v", ls)
	}
	reset := strings.Replace(userAgain, "again", "after the reset", 1)
	second := say(userPing, asstPong, reset)
	if ls := week(second); len(ls) != 1 || ls[0].Used != 0 || !ls[0].Resets.Equal(renewed) {
		t.Errorf("a turn after the reset says %+v, want 0%% till %v", ls, renewed)
	}
	if v := second.Get("x-codex-plan-type"); v != "pro" {
		t.Errorf("the event's plan is lost: %q", v)
	}
	third := say(userPing, asstPong, reset, asstPong, userAgain)
	if ls := week(third); len(ls) != 0 {
		t.Errorf("a turn that tells no windows says the handshake's: %+v", ls)
	}
	for k := range first {
		l := strings.ToLower(k)
		if l != "x-codex-turn-state" && (strings.HasPrefix(l, "x-codex-") || strings.HasPrefix(l, "x-spark-")) && third.Get(k) != "" {
			t.Errorf("%s: %q is the handshake's", k, third.Get(k))
		}
	}
	if f.opened() != 1 {
		t.Fatalf("%d sockets, want one kept", f.opened())
	}
}
