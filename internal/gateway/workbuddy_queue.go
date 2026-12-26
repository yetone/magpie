package gateway

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// queueWaiting is WorkBuddy's 429 when the model has a queue: its message
// is the name of its client's text and nothing else, as it came or with
// the provider's name before it, as the plugin tells it. Only the whole
// message is read: one that goes on, or another 429 of WorkBuddy's ("too
// many requests"), is the account's as before.
var queueWaiting = lazyre.New(`^(?:WorkBuddy[^:]{0,12}: )?queue\.waiting\.title$`)

// wbQueued says p, a WorkBuddy account, was told to wait in the model's
// queue (#11492). It says nothing of the account: 30 accounts were told the
// same within seconds, each rested and noted as rate limited, and the whole
// pool was asked four times over for one request. So no account rests or
// gets a notice for it (restAfterMarked), the accounts in the same queue
// aren't asked for that request (sameQueue), and the one that was isn't
// asked again a second later (passingOwn), only at the patience's rounds.
func wbQueued(p provider.Provider, status int, body []byte) bool {
	return status == http.StatusTooManyRequests && isWorkBuddy(p) &&
		queueWaiting.MatchString(strings.TrimSpace(provider.VendorWords(body)))
}

// wbQueuedDraw is wbQueued for a drawing's error, which puts the host and
// the status before the vendor's words.
func wbQueuedDraw(p provider.Provider, status int, err error) bool {
	if err == nil {
		return false
	}
	said := err.Error()
	if _, words, ok := strings.Cut(said, ": "+strconv.Itoa(status)+" "+http.StatusText(status)+": "); ok {
		said = words
	}
	return wbQueued(p, status, []byte(said))
}

// sameQueue says b waits in the queue a was told of: the same model on the
// same subscription. An account known to be on another plan may not: the
// error WorkBuddy's own client reads the queue from names the account's
// type beside its place, so one of each plan is asked before the pool is
// given up on. That a plan has a queue of its own isn't proven.
func sameQueue(a, b *candidate) bool {
	if a.p.ID != b.p.ID || a.model != b.model {
		return false
	}
	x, y := planOf(a), planOf(b)
	return x == y || x == "" || y == ""
}

// planOf is the plan c's account was last read to be on, "" for one not
// known.
func planOf(c *candidate) string {
	if c.p.Account == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(c.p.Account.Plan))
}

// queueNotice says n was written for the model's queue by a magpie that
// read it as the account's rate limit: it names no time and stood for days
// over accounts that answer.
func queueNotice(key string, n LimitNotice) bool {
	id, _, _ := strings.Cut(key, "#")
	return (id == "workbuddy" || id == provider.WorkBuddyAIID) && n.Why == failRate && n.Status == http.StatusTooManyRequests &&
		queueWaiting.MatchString(strings.TrimSpace(n.Error))
}
