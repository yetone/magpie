package provider

import (
	"net/http"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/lazyre"
)

// PointsSpent: AStudio's (iFlytek Astron Studio) 429 for an account
// whose points are spent, "Astron points exhausted" (煮酒 on Discord: on
// DeepSeek, GLM-5.2 and Auto, which spend 通用积分). It names no credit or
// quota, so it read as a rate limit: the account was asked again and
// again, the request held for the provider's patience, and the agent told
// it was rate limited. Points are the account's money, as a wallet's
// balance is (the gateway's creditWords, brokeWords). Only Astron's words:
// "points exhausted" alone is also a rate limiter's (rate-limiter-flexible
// counts requests as points), which a moment does mend.
//
// 积分 used up or short, in Chinese, is the account's points too
// ("当前积分不足", "积分已用完", "剩余积分为 0"): a rate limiter counts in
// 次 and words its limit 频率 or 限流. Not 点数, which a request's own
// fault can say ("采样点数不足"). Under a 400 or a 422 none of these
// words was known, so such a refusal read as the request's own fault: the
// request ended there, unanswered, under every routing, nothing rested,
// and the next request went to the same spent member first again
// (FarSignalX on X: a group routed Speed first kept trying the members
// whose 积分 were used up, and the calls failed).
const PointsSpent = `\bastron points exhausted\b|积分[^。，；,.;!！]{0,8}(?:不足|不够|用完|用尽|用光|耗尽|为\s*0(?:$|[^.\d])|为零)`

// QuotaWords are how vendors say "out of quota" or "slow down" when their
// status code doesn't: some answer 400 or 403 with it. AStudio's spent
// points (PointsSpent) too. The gateway rests an account on them
// (its quotaWords); a model test reads a refusal that says them as the
// account's moment, never as the key's lack of the model (Result.Refused).
var QuotaWords = lazyre.New(`(?i)quota|insufficient|balance|credit|billing|` + PointsSpent + `|out of budget|budget (exceeded|exhausted)|exceeded|rate.?limit|usage.?limit|limit.?reached|(?:hit|reached) your .*limit|limit.{0,24}resets|too many requests|overloaded|余额|额度|欠费|限流|频率|频繁|速率|套餐|用量|上限`)

// keyLacksModel says a vendor's answer to a test of one model turned the
// key away from that model: a 401, 403 or 404 that says nothing of a
// quota, a balance or a rate limit, or a 400 or 422 that says the model
// isn't served (modelUnservedHere). otherAPI and unserved are the
// answer's own word that another API serves it, or that this API serves
// the key nothing (catalog.WrongEndpoint, catalog.APIRefused): neither is
// about the model. A 429, a 5xx, a timeout or a broken connection never
// is. The 401 and 403 that refuse the key itself say the same to every
// model; TestEveryKey tells those apart by the key's other answers.
func keyLacksModel(status int, body []byte, otherAPI, unserved bool) bool {
	if otherAPI || unserved {
		return false
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return !QuotaWords.Match(catalog.Words(body))
	}
	return modelUnservedHere(status, body)
}
