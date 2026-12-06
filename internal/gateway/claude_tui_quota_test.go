package gateway

import (
	"net/http"
	"testing"
)

// A local TUI error can quote account-limit words from its screen
// Those words must never put the account into a cooldown
func TestClaudeTUIQuotedScreenKeepsLocalFailure(t *testing.T) {
	for _, screen := range []string{
		"Resume this conversation? Resuming it will use about 6% of your 5-hour usage limit.",
		"The usage limit has been reached; credit balance is insufficient; rate limit exceeded",
	} {
		msg := claudeTUIErr("interactive mode didn't start: " + screen).Error()
		body := []byte(msg)
		if quotaSaid(msg) {
			t.Errorf("local screen was treated as an upstream quota refusal: %s", screen)
		}
		if code, _ := bridgeFailed("Claude Code", msg, 0); code != http.StatusBadGateway {
			t.Errorf("bridgeFailed = %d, want 502", code)
		}
		if code := streamStatus(msg); code != http.StatusBadGateway {
			t.Errorf("streamStatus = %d, want 502", code)
		}
		if retryable(http.StatusBadRequest, body) {
			t.Error("local 400 refusal was retried on another account")
		}
		for _, code := range []int{http.StatusBadRequest, http.StatusTooManyRequests, http.StatusBadGateway} {
			if why := failure(code, body); why != failOther {
				t.Errorf("failure(%d) = %q, want %q", code, why, failOther)
			}
		}
	}
	upstream := "Your 5-hour usage limit has been reached"
	if !quotaSaid(upstream) {
		t.Error("an upstream quota refusal lost its quota classification")
	}
	if code, _ := bridgeFailed("Claude Code", upstream, 0); code != http.StatusTooManyRequests {
		t.Errorf("upstream bridgeFailed = %d, want 429", code)
	}
	if code := streamStatus(upstream); code != http.StatusTooManyRequests {
		t.Errorf("upstream streamStatus = %d, want 429", code)
	}
	if !retryable(http.StatusTooManyRequests, []byte(upstream)) || failure(http.StatusTooManyRequests, []byte(upstream)) != failQuota {
		t.Error("an upstream quota refusal no longer retries with the quota cooldown")
	}
	if code, _ := bridgeFailed("Claude Code", claudeTUIErr(upstream).Error(), http.StatusForbidden); code != http.StatusForbidden {
		t.Errorf("an explicit bridge status changed from 403 to %d", code)
	}
}
