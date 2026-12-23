package gateway

// How long a gateway key's Skydive sessions go on, which its
// SkydiveMinutes hold it to. ChatGPT doesn't say what a session spends, so
// time is what a key is held by. It is counted while a session the gateway
// reads goes on, and ends it when it is used up.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
)

// skydiveMinutes says n minutes of Skydive.
func skydiveMinutes(n int) string {
	if n == 1 {
		return "1 minute of Skydive"
	}
	return fmt.Sprintf("%d minutes of Skydive", n)
}

// skydiveUsedUp is what who has t is told once none of it is left.
func skydiveUsedUp(t *access.SkydiveTime) string {
	_, reset := access.Window("day", access.Now())
	return fmt.Sprintf("the gateway key %q has used its %s for today; it has more at %s", t.Key, skydiveMinutes(t.Minutes), reset.Format("2006-01-02 15:04 MST"))
}

// skydiveToday is who's own minutes of Skydive a day and the seconds of
// them used today, nil when it has no limit of them.
func skydiveToday(who *access.Identity) map[string]any {
	if who == nil || who.KeyID == "" || who.SkydiveMinutes <= 0 {
		return nil
	}
	out := map[string]any{"minutes": who.SkydiveMinutes}
	if used, err := access.SkydiveUsed(who.KeyID); err == nil {
		out["usedSeconds"] = int(used.Seconds())
	}
	return out
}

// skydiveSpent refuses who a session once its time today is used up, and
// while that can't be told; 0 lets it have one.
func skydiveSpent(w http.ResponseWriter, who access.Identity) (int, string) {
	t, err := access.SkydiveLeft(who)
	switch {
	case err != nil:
		return http.StatusServiceUnavailable, err.Error()
	case t == nil || t.Left > 0:
		return 0, ""
	}
	now := access.Now()
	_, reset := access.Window("day", now)
	w.Header().Set("Retry-After", strconv.Itoa(max(int(reset.Sub(now).Seconds()+0.999), 1)))
	return http.StatusTooManyRequests, skydiveUsedUp(t)
}

// skydiveMay is why a session of who's may not go on, by what the user has
// set since it began: code is a client's, "rate_limit_exceeded" for the
// time used up, as ChatGPT's own is. steps says each of its model's steps
// is a request of the caller's own, held to what the key is by itself.
func skydiveMay(who access.Identity, steps bool) (code, why string) {
	if !settings.Shared().Skydive {
		return "session_ended", "Skydive was turned off in magpie"
	}
	if who.KeyID == "" {
		return "", ""
	}
	now, ok := access.Lately(who)
	if !ok {
		return "session_ended", fmt.Sprintf("the gateway key %q may no longer be used", who.KeyName)
	}
	if why := skydiveBarred(now); why != "" && !steps {
		return "session_ended", why
	}
	t, err := access.SkydiveLeft(now)
	if err != nil {
		return "session_ended", err.Error()
	}
	if t != nil && t.Left == 0 {
		return "rate_limit_exceeded", skydiveUsedUp(t)
	}
	return "", ""
}

// goesOn counts the session's time, and says whether it may go on; last is
// what its client is told of one that may not.
func (t *skydiveTry) goesOn() (last []byte, on bool) {
	if t.bridge.Came() {
		t.count(false)
	}
	code, why := skydiveMay(access.Caller(t.r.Context()), false)
	if why == "" {
		return nil, true
	}
	t.notes.say("magpie ended it: " + why)
	return skydiveError(code, why), false
}

// count adds the time since it was last counted to what the session's key
// has used today. The bridge asks goesOn, and then says ended, one at a
// time.
func (t *skydiveTry) count(over bool) {
	t.counted = skydiveCount(t.r, t.counted, over)
}

// skydiveCount adds the time since to what r's key has used today, and
// gives until when it is counted.
func skydiveCount(r *http.Request, since time.Time, over bool) time.Time {
	now := time.Now()
	access.SkydiveSpend(access.Caller(r.Context()), now.Sub(since), over)
	return now
}

// skydiveError is an error as a session's client is told one.
func skydiveError(code, msg string) []byte {
	b, _ := json.Marshal(map[string]any{"type": "error", "error": map[string]any{"type": "magpie", "code": code, "message": msg}})
	return b
}
