package gateway

import (
	"net"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// Volcengine Ark's refusals of the account itself, for its plan or its
// money (docs.volcengine.com/docs/82379/1299023, 错误码, as of 2026-12-19;
// the same table in volcengine/ark-cli's arkcli-doctor error-codes.md):
//
//   - 400 InvalidSubscription, type Forbidden: "Your account
//     ({account_identifier}) does not have a valid coding plan
//     subscription, or your subscription has expired." — Coding Plan 套餐
//     未订阅或已过期;
//   - 403 AccountOverdueError: "The request failed because your account
//     has an overdue balance." — 欠费;
//   - 403 OperationDenied.ServiceOverdue: "Operation is denied because
//     your account balance is overdue…".
//
// None is about the model or what was asked: the same request goes
// through on another account. Volcengine's own gateway (volcengine/
// OpenViking, openviking_gateway/proxy.py OVERDUE_CODES) fails over on
// the three alike. The two overdue ones say "overdue", which creditWords
// reads as out of credit whoever sends it; InvalidSubscription says
// nothing failure knows, so its 400 was the agent's and a group stopped
// at its member (cheez_ai on X: a DeepSeek group whose Ark Coding Plan
// member had expired failed now and then, its next members never asked).
// The envelope is OpenAI's, {"error":{"code","message","param","type"}}
// (volcengine-go-sdk arkruntime/model/error.go). A body retold in another
// API's shape keeps the message, not always the code, so either is read.
var (
	arkAccountCodes = lazyre.New(`"code"\s*:\s*"(?:InvalidSubscription|AccountOverdueError|OperationDenied\.ServiceOverdue)"`)
	arkPlanWords    = lazyre.New(`(?i)does not have a valid [a-z ]{0,24}subscription,? or your subscription has expired`)
)

// arkAccountOut says p, a key at Volcengine Ark (arkKey), was refused for
// its plan or its money (arkAccountCodes, arkPlanWords): out of credit,
// as failureOf reads it, so another member or key is asked and this one
// rests on creditLadder until it is renewed or topped up ("Try now" lifts
// it at once). Another vendor's same code or words are its own: a relay
// in front of Ark answers for its own account, and its other keys may
// still serve.
func arkAccountOut(p provider.Provider, status int, body []byte) bool {
	if status < 400 || status >= 500 || !arkKey(p) {
		return false
	}
	w := wordsOf(body)
	return arkAccountCodes.Match(w) || arkPlanWords.Match(w)
}

// arkKey says p is a key at Volcengine Ark: one of its endpoints is at
// ark.<region>.volces.com (or BytePlus ModelArk's .bytepluses.com) — the
// Coding Plan's /api/coding, the Agent Plan's /api/plan and pay-as-you-go
// /api/v3 alike — or p is the Volcengine preset at another host (a mirror,
// a test's fake vendor). Never an account, a plugin or another magpie.
func arkKey(p provider.Provider) bool {
	if p.Account != nil || p.IsPlugin() || p.IsRemoteMagpie() {
		return false
	}
	if p.Preset == "volcengine" {
		return true
	}
	for _, to := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
		h := provider.HostOf(p.Base(to))
		if host, _, err := net.SplitHostPort(h); err == nil {
			h = host
		}
		if strings.HasPrefix(h, "ark.") && (strings.HasSuffix(h, ".volces.com") || strings.HasSuffix(h, ".bytepluses.com")) {
			return true
		}
	}
	return false
}

// retryableOn is retryable, with the refusals only p's vendor's words
// make one another member may answer: Ark's account refusals
// (arkAccountOut).
func retryableOn(p provider.Provider, status int, body []byte) bool {
	return retryable(status, body) || arkAccountOut(p, status, body)
}
