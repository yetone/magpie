package gateway

// A 429 that doesn't say whose limit it is, from a provider magpie knows
// nothing of (provider.LimitsUntold: a custom one, a relay's key). It used
// to rest the whole key, so one model at its limit upstream took the key's
// others down with it, though they still answered (rgb_cn on X: a custom
// provider, one model limited, "整个上游都无法使用了"). It rests the model
// it was for. When another model of the key is refused so too while that
// one still rests, the limit is the key's, and it rests whole: a limit of
// the key costs one more request, not one for each of its models.
//
// What says whose limit it is keeps its scope: a refusal that names the
// model (modelNamed), or says this model, is the model's however many are
// refused, and one that speaks of the key, its user or their account
// (wholeKeyWords), or that comes with a window of the key read full
// (candidate.full), is the key's from the first. So is one that speaks of
// money, but not OpenAI's code insufficient_quota alone, which a relay
// passes on from the upstream of one model. A key refused, a subscription
// and a vendor's own API aren't read here: they rest as they did.

import (
	"net/http"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
)

// restScope is what a limit rests when nothing but unsaidLimit tells.
type restScope int

const (
	scopeKey    restScope = iota // the key or account, or what the refusal says
	scopeModel                   // the model asked: the refusal says this model
	scopeUnsaid                  // the model asked, as the refusal says nothing
)

var (
	// thisModelWords speak of the model asked without its name.
	thisModelWords = lazyre.New(`(?i)\b(?:for|on|of|to) this (?:\w+ )?model\b|\bthis model(?:'s|’s| is| has)\b|\bper[- ]model\b|(?:该|此|当前|本)模型`)
	// wholeKeyWords speak of the key, its user, or their account, in the
	// words of the vendors and of the panels relays run: new-api's
	// 「用户额度不足」, 「该令牌额度已用尽」, "token quota is not enough" and
	// 「您已达到请求数限制」 (counted by user), sub2api's 「api key 7天限额已用完」
	// and "Concurrency limit exceeded for user", LiteLLM's "Budget has been
	// exceeded! Key=…" and "Rate limit exceeded for api_key: …". Not advice
	// ("upgrade your plan to increase your limit"), and not an account that
	// may be the relay's own (sub2api's "Concurrency limit exceeded for
	// account").
	wholeKeyWords = lazyre.New(`(?i)` + strings.Join([]string{
		`\b(?:your|this) ` + ownNouns + `(?:'s|’s)? (?:(?:has|have|is|was|been|already|currently|temporarily|its|the|daily|weekly|monthly|hourly|total|overall|maximum|max|rate|request|token|usage|api|concurrency) ){0,5}(?:limits?|quota|budget|usage|allowance|exceeded|reached|limited|exhausted)\b`,
		`\b(?:limit(?:ed)?|quota|budget|usage|allowance|requests)\b[^.\n]{0,40}\b(?:for|of|on|by) (?:(?:your|this) ` + ownNouns + `|api[ _-]?key|key|user|team|organi[sz]ation)\b`,
		`\bbudget has been exceeded\b`,
		`\b(?:token|user) quota (?:is )?(?:not enough|insufficient|exhausted|exceeded)\b|\binsufficient_(?:user|token)_quota\b|\bpre_consume_token_quota_failed\b`,
		`(?:用户|令牌|密钥|api ?key)[^，。；,;\n]{0,16}(?:额度|限额|配额|余额)`,
		`(?:您|你)的(?:套餐|账号|账户|帐号|帐户|令牌|密钥)[^，。；,;\n]{0,8}(?:额度|限额|配额|余额|用量|上限|限流)`,
		`(?:您|你)已达到(?:总)?请求数限制`,
	}, "|"))
	// upstreamClause is what a refusal says of the relay's upstream, whose
	// account and keys (「上游账号额度已用完」) are not the user's.
	upstreamClause = lazyre.New(`(?i)(?:上游|渠道|\bupstream\b|\bchannel\b)[^，。；,;.\n]*`)
)

const ownNouns = `(?:api[ _-]?key|key|account|organi[sz]ation|workspace|team|project|subscription|plan)`

// unsaidLimit is what c's refusal for want of rate, quota or credit (why)
// rests, where magpie knows nothing of how its provider counts its limits.
func unsaidLimit(c *candidate, why string, status int, header http.Header, body []byte, now time.Time) restScope {
	if why != failRate && why != failQuota && why != failCredit || c.model == "" || !c.p.LimitsUntold() {
		return scopeKey
	}
	if header.Get(remoteKeyLimitHeader) != "" || header.Get(keyLimitThereHeader) != "" {
		return scopeKey // the gateway key's own, at a magpie added by hand
	}
	words := wordsOf(body)
	if why == failCredit && (status == http.StatusPaymentRequired || creditWords.Match(words)) {
		return scopeKey // a balance every model draws on
	}
	if thisModelWords.Match(words) || otherModels.Match(words) {
		return scopeModel
	}
	if wholeKeyWords.Match(upstreamClause.ReplaceAll(words, nil)) || !c.full(now).IsZero() || limitOnKey(c, now) {
		return scopeKey
	}
	return scopeUnsaid
}

// limitOnKey says c's key is known to be the one limited: it rests for a
// limit already, asked all the same as the last one left or as its rest
// has it asked again, or another of its models was refused as c's is now
// and still rests for it (Rest.unsaid).
func limitOnKey(c *candidate, now time.Time) bool {
	key := c.restKey()
	restingUntil.Lock()
	defer restingUntil.Unlock()
	if now.Before(restingUntil.m[key]) {
		switch restingUntil.note[key].Why {
		case failRate, failQuota, failCredit:
			return true
		}
	}
	for id, r := range restingUntil.note {
		if r.unsaid && r.Model != c.model && id == key+"/"+r.Model && now.Before(restingUntil.m[id]) {
			return true
		}
	}
	return false
}
