package provider

// What is left on an API key, as the vendor's own balance endpoint tells
// it: DeepSeek, Kimi, OpenRouter, StepFun, Command Code, Ollama Cloud,
// Xiaomi MiMo, Vercel AI Gateway,
// AiHubMix and Zhipu/Z.ai pay-as-you-go keys are known by their hosts
// (AiHubMix tells the whole account's to its access token, BalanceToken;
// SiliconFlow's query is gone, siliconFlowRetired);
// any other provider can name an endpoint and where the amount sits in its
// reply (BalanceURL, BalancePath), the way a relay's own usage query does,
// with {key} where it wants the key in the URL (withBalanceKey).

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
)

// balanceSource is where one provider's balance is asked and how the
// reply reads.
type balanceSource struct {
	url  string
	read func(body []byte) (string, error)
	// token, when set, is sent as the whole Authorization header in place
	// of the key's: the balance is the account's, not a key's
	token string
	// failed, when set, words a refusal the vendor is known to give in
	// place of the status and body as they came (nil when it isn't one)
	failed func(status int, body []byte) error
	// split, when set, reads what the balance is made of (granted and
	// topped up), told under it on the card
	split func(body []byte) []BalancePart
	// keyed, when set, reads the body in place of read, with the key the
	// balance was asked with, for a reply that needs another of the key's
	// reads to be understood
	keyed func(ctx context.Context, key string, body []byte) (string, error)
}

// balanceSourceOf is the provider's own endpoint when it named one, else
// the one its host is known to have.
func balanceSourceOf(p Provider) (balanceSource, bool) {
	p = keyQueryOf(p)
	if p.BalanceURL != "" {
		path := balancePathOf(p)
		// a token saved beside it (a new-api relay's access token, its
		// /api/user/self telling the account's quota) is asked with
		// instead of the key
		return balanceSource{p.BalanceURL, func(b []byte) (string, error) { return readBalancePath(b, path) }, p.BalanceToken, nil, nil, nil}, true
	}
	if src, ok := zhipuBalanceSource(p); ok {
		return src, true
	}
	hosts := []string{hostOf(p.Chat), hostOf(p.Responses), hostOf(p.Anthropic)}
	for _, h := range hosts {
		switch h {
		case "api.minimaxi.com", "api.minimax.cn":
			if miniMaxChinaWalletKey(h, p.Key) {
				return balanceSource{"https://api.minimax.cn/account/query_balance", readMiniMaxBalance, "", nil, nil, nil}, true
			}
		case "api.deepseek.com":
			return balanceSource{"https://api.deepseek.com/user/balance", readDeepSeek, "", nil, readDeepSeekSplit, nil}, true
		case "api.moonshot.cn":
			return balanceSource{"https://api.moonshot.cn/v1/users/me/balance", readMoonshot("¥"), "", nil, nil, nil}, true
		case "api.moonshot.ai":
			return balanceSource{"https://api.moonshot.ai/v1/users/me/balance", readMoonshot("$"), "", nil, nil, nil}, true
		case "openrouter.ai":
			return balanceSource{openRouterCredits, readOpenRouter, "", nil, readOpenRouterSplit, nil}, true
		case "ai-gateway.vercel.sh":
			return balanceSource{vercelCreditsURL, readVercelCredits, "", vercelScoped, nil, nil}, true
		case "api.siliconflow.cn":
			return balanceSource{"https://api.siliconflow.cn/v1/user/info", readSiliconFlow("¥"), "", siliconFlowGone("https://cloud.siliconflow.cn", " (余额充值 → 代金券)"), nil, nil}, true
		case "api.siliconflow.com":
			return balanceSource{"https://api.siliconflow.com/v1/user/info", readSiliconFlow("$"), "", siliconFlowGone("https://cloud.siliconflow.com", ""), nil, nil}, true
		case "api.stepfun.com":
			return balanceSource{"https://api.stepfun.com/v1/accounts", readStepFun("¥"), "", nil, nil, nil}, true
		case "api.stepfun.ai":
			return balanceSource{"https://api.stepfun.ai/v1/accounts", readStepFun("$"), "", nil, nil, nil}, true
		case "api.commandcode.ai":
			return balanceSource{"https://api.commandcode.ai/alpha/billing/credits", readCommandCode, "", nil, nil, cmdKeyBalance}, true
		case "api-inference.modelscope.cn":
			return balanceSource{modelScopeBalanceURL, readModelScope("魔粒"), "", nil, nil, nil}, true
		case "api-inference.modelscope.ai":
			return balanceSource{modelScopeGlobalBalanceURL, readModelScope("Magicubes"), "", nil, nil, nil}, true
		case "ollama.com":
			// the credits bought past the plan's allowance (#1888)
			return balanceSource{ollamaBalanceURL, readOllamaCredits, "", nil, nil, nil}, true
		case "api.xiaomimimo.com":
			return balanceSource{"https://api.xiaomimimo.com/v1/platform/balance", readXiaomiBalance, "", nil, nil, nil}, true
		case "aihubmix.com":
			if p.BalanceToken != "" {
				return balanceSource{"https://aihubmix.com/api/user/self", readAiHubMixAccount, p.BalanceToken, nil, nil, nil}, true
			}
			return balanceSource{aiHubMixKeyRemain, readAiHubMix, "", nil, nil, nil}, true
		}
	}
	return balanceSource{}, false
}

// aiHubMixKeyRemain is AiHubMix's query for what is left on a key
const aiHubMixKeyRemain = "https://aihubmix.com/dashboard/billing/remain"

// balancePathOf is the balance field of a provider that named its Balance
// URL.
func balancePathOf(p Provider) string {
	p = keyQueryOf(p)
	if strings.TrimSpace(p.BalancePath) != "" {
		return p.BalancePath
	}
	// a query whose reply is known, with its field left out (#881)
	switch path := balanceURLPath(p.BalanceURL); {
	case path == newAPIUserSelf:
		// new-api's account query: the quota, in new-api's units, as it
		// reports it
		return newAPIQuotaPath
	case path == newAPIKeyUsage:
		// new-api's (and one-api's) query for a key: what is left on it,
		// in the same units
		return newAPIKeyPath
	case path == sub2APIProfile:
		// a sub2api panel's profile, asked with its login JWT: dollars
		return "$data.balance"
	case path == sub2APIKeyUsage:
		// a sub2api panel's query for a key, asked with the key alone:
		// what is left, in dollars, the wallet's or the key's own quota;
		// a subscription plan's "remaining" is no balance, and its
		// windows are read instead (readSub2APIPlan)
		return "$remaining"
	case strings.HasSuffix(path, creditGrants):
		// OpenAI's old credit query, which relays still answer: dollars
		return "$total_available"
	}
	return p.BalancePath
}

// new-api's two balance queries: /api/usage/token tells a key what is left
// on it and is asked with the key alone (its token check takes no access
// token), /api/user/self tells the account's quota, $1 to 500000 of it, to
// the account's access token with the user's id in New-Api-User.
const (
	newAPIKeyUsage  = "/api/usage/token"
	newAPIUserSelf  = "/api/user/self"
	newAPIQuotaPath = "$data.quota / 500000"
	newAPIKeyPath   = "$data.total_available / 500000"
	// creditGrants is OpenAI's old query for what is left on an account,
	// {"total_granted":…,"total_used":…,"total_available":…} in dollars
	creditGrants = "/dashboard/billing/credit_grants"
	// sub2APIProfile is a sub2api panel's account, told to its login JWT
	sub2APIProfile = "/api/v1/user/profile"
	// sub2APIKeyUsage is a sub2api panel's usage query for a key, which
	// tells what is left on it (remaining, USD) without a login
	sub2APIKeyUsage = "/v1/usage"
)

// newAPIUserQuotaPath is the account's quota in new-api's key query, told
// to a key the relay lets ask it ("Allow querying user quota" on the key:
// token.AllowUserQuotaQuery, data.user_quota in controller/token.go's
// GetTokenUsage), in the same units.
const newAPIUserQuotaPath = "$data.user_quota.total_available / 500000"

// newAPIUserSumPath is the account's quota with its plan's beside it,
// where a relay tells both to the key: CoreCode's user_quota carries
// subscription_available, what its plan has left, beside total_available,
// the wallet, and its dashboard's 余额 is the two together, as is the
// balance.path its "添加到 Magpie" gives (HuAustin, #9603). new-api itself
// sends no such field (controller/token.go's GetTokenUsage tells
// total_available and total_used), so a relay that doesn't is read as
// before. It is written as the relay writes it, a "$" before each path,
// since the editor's "Found by magpie" line and Use and `magpie provider`
// show it, and one copied from there to another relay should read as that
// relay's own snippet does.
const newAPIUserSumPath = "($data.user_quota.total_available + $data.user_quota.subscription_available) / 500000"

// newAPIUserSubPath is the plan's alone, where the reply tells no wallet.
const newAPIUserSubPath = "$data.user_quota.subscription_available / 500000"

// newAPIKeyField is the field of new-api's key query read for the reply
// b, and whether it is the account's. A key with a quota of its own is
// told what is left of it (data.total_available). An unlimited key has
// none to tell: new-api keeps counting its remain_quota down past 0 and
// never holds it there (model/token.go), so it was shown as a balance of
// $0 or less. The account's is read in its place when the relay tells it
// (data.user_quota), with its plan's added where the relay tells that too
// (newAPIUserSumPath), else the key is said to tell no balance. A field
// that is null, or a string that is no number, counts as not told.
func newAPIKeyField(b []byte) (string, bool, error) {
	var r struct {
		Data struct {
			Unlimited bool `json:"unlimited_quota"`
			UserQuota *struct {
				Available    any `json:"total_available"`
				Subscription any `json:"subscription_available"`
			} `json:"user_quota"`
		} `json:"data"`
	}
	if json.Unmarshal(b, &r) != nil || !r.Data.Unlimited {
		return newAPIKeyPath, false, nil
	}
	if q := r.Data.UserQuota; q != nil {
		_, wallet := number(q.Available)
		_, plan := number(q.Subscription)
		switch {
		case wallet && plan:
			return newAPIUserSumPath, true, nil
		case wallet:
			return newAPIUserQuotaPath, true, nil
		case plan:
			return newAPIUserSubPath, true, nil
		}
	}
	return "", false, errNewAPIUnlimitedKey
}

// newAPIFieldsRead is the field newAPIKeyField chose at a key's last read
// of new-api's key query, by the query and the key (hashed), so what the
// editor and `magpie provider` name as the field is the one the amount was
// read from (#9603: they said data.total_available, the key's own -$4.28,
// while the account's was shown, and the editor's Use put that in).
var newAPIFieldsRead sync.Map

func newAPIFieldKey(p Provider) string {
	return keyTag("field", strings.TrimSpace(p.BalanceURL)+" "+p.Key)
}

// balanceFieldRead is field, or the field last read in its place for p's
// new-api key query with no field of the user's.
func balanceFieldRead(p Provider, field string) string {
	if strings.TrimSpace(p.BalancePath) != "" || balanceURLPath(p.BalanceURL) != newAPIKeyUsage {
		return field
	}
	if f, ok := newAPIFieldsRead.Load(newAPIFieldKey(p)); ok {
		return f.(string)
	}
	return field
}

// errNewAPIUnlimitedKey is an unlimited new-api key whose relay keeps the
// account's quota from it.
var errNewAPIUnlimitedKey = errors.New("this key has no quota of its own (unlimited), so the relay tells it no balance: turn on \"Allow querying user quota\" for the key on the relay's site, or give the account's access token and user ID in the key's Advanced")

// tokenQueries are the account queries that only a balance token can
// ask, each with the same panel's query for a key and the field magpie
// reads from the account's reply when none is given.
var tokenQueries = []struct{ account, key, field string }{
	{sub2APIProfile, sub2APIKeyUsage, "$data.balance"},
	{newAPIUserSelf, newAPIKeyUsage, newAPIQuotaPath},
}

// keyQueryOf is p asking its panel's query for a key when its Balance URL
// is an account query left without the token it needs: the token removed
// after the editor's "Use …/api/v1/user/profile" (lx_78654 on Discord),
// where the key could only be refused and the card said "Allowance
// unavailable" for good. The same panel's key query is asked with the key
// instead, its field read as that query's unless the user wrote one of
// their own. The saved URL is left as the user set it; a token pasted
// again asks the account query again. One with an Authorization or Cookie
// header of the user's own still asks it as they set it.
func keyQueryOf(p Provider) Provider {
	p = keyNotToken(p)
	if p.BalanceURL == "" || strings.TrimSpace(p.BalanceToken) != "" {
		return p
	}
	for k, v := range p.Headers {
		if strings.TrimSpace(v) != "" && (strings.EqualFold(k, "Authorization") || strings.EqualFold(k, "Cookie")) {
			return p
		}
	}
	u, err := url.Parse(strings.TrimSpace(p.BalanceURL))
	if err != nil || u.Host == "" {
		return p
	}
	path := strings.TrimRight(u.Path, "/")
	for _, q := range tokenQueries {
		base, ok := strings.CutSuffix(path, q.account)
		if !ok {
			continue
		}
		u.Path, u.RawPath, u.RawQuery, u.Fragment = base+q.key, "", "", ""
		p.BalanceURL = u.String()
		if f := strings.TrimSpace(p.BalancePath); f == q.field {
			p.BalancePath = ""
		}
		return p
	}
	return p
}

// BalanceQuery is the Balance URL and field the provider's balance is
// asked at, which differ from the saved ones for an account query left
// without its token (keyQueryOf).
func BalanceQuery(p Provider) (balanceURL, field string) {
	p = keyQueryOf(p)
	if u := probedBalanceURL(p); u != "" {
		// a relay added by hand, its query found (balance_probe.go)
		p.BalanceURL = u
		return u, balanceFieldRead(p, balancePathOf(p))
	}
	return p.BalanceURL, p.BalancePath
}

// balanceURLPath is a balance URL's path, without a slash at its end.
func balanceURLPath(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.TrimRight(u.Path, "/")
}

// errKeyUsageWithToken is a balance token beside new-api's query for a key,
// which never takes it: asked, it could only be refused, so what to name in
// its place is said instead.
func errKeyUsageWithToken(raw string) error {
	self := newAPIUserSelf
	if u, err := url.Parse(strings.TrimSpace(raw)); err == nil && u.Host != "" {
		self = u.Scheme + "://" + u.Host + newAPIUserSelf
	}
	return errKeyQueryWithToken(raw, self, newAPIQuotaPath, "access token")
}

// errSub2APIKeyUsageWithToken is a login token beside sub2api's query for a
// key, which takes the key alone as new-api's does: the panel's query for
// the account is named in its place.
func errSub2APIKeyUsageWithToken(raw string) error {
	profile := sub2APIProfile
	if u, err := url.Parse(strings.TrimSpace(raw)); err == nil && u.Host != "" {
		profile = u.Scheme + "://" + u.Host + sub2APIProfile
	}
	return errKeyQueryWithToken(raw, profile, "$data.balance", "login token")
}

// errKeyQueryWithToken is a balance token beside a panel's query for a key
// (new-api's /api/usage/token, sub2api's /v1/usage), which never takes it:
// what to name in its place is said.
func errKeyQueryWithToken(raw, accountURL, accountField, token string) error {
	return fmt.Errorf("the Balance URL %s takes the API key, not the %s: set it to %s (Balance field %s) for the account's balance, or remove the token for the key's own", raw, token, accountURL, accountField)
}

// balanceRefusal is what a reply of {"success":false,"message":…} says, a
// new-api relay's way of turning a request down, with a 401 and a 200
// alike; a reply without the two is not one.
func balanceRefusal(b []byte) (string, bool) {
	var r struct {
		Success *bool  `json:"success"`
		Message string `json:"message"`
	}
	if json.Unmarshal(b, &r) != nil || r.Success == nil || *r.Success || strings.TrimSpace(r.Message) == "" {
		return "", false
	}
	return strings.TrimSpace(r.Message), true
}

// newAPIUserHint puts what to do before a new-api refusal about the
// New-Api-User header, which its /api/user/self wants beside the access
// token ("无权进行此操作，未提供 New-Api-User", "Unauthorized, New-Api-User
// header not provided", or its format error or mismatch); any other
// message is left as it came.
func newAPIUserHint(msg string) string {
	if !strings.Contains(strings.ToLower(msg), "new-api-user") {
		return msg
	}
	return "fill in your user ID (shown in the site's personal settings) under this provider's Account balance, beside its access token; the relay said: " + msg
}

// TakesBalanceToken says the provider's vendor tells the account's balance
// to a token of its own (BalanceToken), which the editor then asks for.
func TakesBalanceToken(p Provider) bool {
	if p.BalanceURL != "" {
		return true
	}
	for _, h := range []string{hostOf(p.Chat), hostOf(p.Responses), hostOf(p.Anthropic)} {
		if h == "aihubmix.com" {
			return true
		}
	}
	return false
}

// money is an amount with its currency's sign in front: "¥12.34".
func money(sign string, v float64) string {
	return sign + strconv.FormatFloat(v, 'f', 2, 64)
}

func currencySign(code string) string {
	switch strings.ToUpper(code) {
	case "CNY", "RMB":
		return "¥"
	case "USD":
		return "$"
	case "":
		return ""
	}
	return strings.ToUpper(code) + " "
}

// number reads an amount given as a JSON number or as a string of one.
func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, isAmount(x)
	case string:
		return parseAmount(x)
	case json.Number:
		return parseAmount(x.String())
	}
	return 0, false
}

// deepSeekAmount is one currency of a DeepSeek account: its total, and
// the granted (赠送) and topped-up (充值) amounts it is made of, when the
// reply tells them.
type deepSeekAmount struct {
	code                   string
	total, granted, topped float64
	split                  bool
}

// deepSeekAmounts: {"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"110.00","granted_balance":"10.00","topped_up_balance":"100.00"}]}
func deepSeekAmounts(b []byte) ([]deepSeekAmount, error) {
	var r struct {
		Infos []struct {
			Currency string `json:"currency"`
			Total    any    `json:"total_balance"`
			Granted  any    `json:"granted_balance"`
			Topped   any    `json:"topped_up_balance"`
		} `json:"balance_infos"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	var amts []deepSeekAmount
	for _, in := range r.Infos {
		v, ok := number(in.Total)
		if !ok {
			continue
		}
		a := deepSeekAmount{code: strings.ToUpper(in.Currency), total: v}
		g, gok := number(in.Granted)
		t, tok := number(in.Topped)
		if gok && tok {
			a.granted, a.topped, a.split = g, t, true
		}
		amts = append(amts, a)
	}
	if len(amts) == 0 {
		return nil, errors.New("no balance in the reply")
	}
	// DeepSeek lists an account's currencies (CNY, USD) in an order that
	// changes from one read to the next (gakki on Discord), so they are
	// put in one of magpie's own: a currency with money left first, then
	// by its code. The first is the one the trend follows and an alert
	// reads (balanceSeries, BalanceNumber), so it mustn't swap places
	// between reads either.
	slices.SortStableFunc(amts, func(a, b deepSeekAmount) int {
		if (a.total > 0) != (b.total > 0) {
			if a.total > 0 {
				return -1
			}
			return 1
		}
		return strings.Compare(a.code, b.code)
	})
	return amts, nil
}

func readDeepSeek(b []byte) (string, error) {
	amts, err := deepSeekAmounts(b)
	if err != nil {
		return "", err
	}
	parts := make([]string, len(amts))
	for i, a := range amts {
		parts[i] = money(currencySign(a.code), a.total)
	}
	return strings.Join(parts, " · "), nil
}

// readXiaomiBalance reads a pay-as-you-go MiMo account's balance:
//
//	{"balance_infos":[{"currency":"CNY","total_available":"500.50"}]}
func readXiaomiBalance(b []byte) (string, error) {
	var r struct {
		Infos []struct {
			Currency string `json:"currency"`
			Total    any    `json:"total_available"`
		} `json:"balance_infos"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", err
	}
	parts := make([]string, 0, len(r.Infos))
	for _, in := range r.Infos {
		total, ok := number(in.Total)
		if !ok {
			continue
		}
		parts = append(parts, money(currencySign(in.Currency), total))
	}
	if len(parts) == 0 {
		return "", errors.New("no balance in the reply")
	}
	return strings.Join(parts, " · "), nil
}

// Split labels: what a balance is made of, each a key the GUI words in
// the user's language (the TUI and CLI say it in English).
const (
	SplitGranted = "Granted"
	SplitTopUp   = "Topped up"
	// SplitGrants is a part the vendor's API doesn't tell: OpenRouter's
	// grants (readOpenRouterSplit), with no amount and why as its Error
	SplitGrants = "Grants not included"
)

// SplitWords is a balance's split on one line, in English, for the TUI
// and the CLI: "granted ¥10.00 · topped up ¥100.00".
func SplitWords(split []BalancePart) string {
	out := make([]string, 0, len(split))
	for _, p := range split {
		if p.Expires != nil {
			// through the last day it counts: "¥20.00 until Nov 13"
			out = append(out, p.Text+" until "+p.Expires.Add(-time.Second).Format("Jan 2"))
			continue
		}
		if p.Error != "" {
			// a part not told: "grants not included"
			out = append(out, strings.ToLower(strings.TrimSpace(p.Label+" "+p.Text)))
			continue
		}
		out = append(out, strings.ToLower(p.Label)+" "+p.Text)
	}
	return strings.Join(out, " · ")
}

// BalanceRepeated is whether q's Balance is what one of its windows has
// left, the same money told twice (FrankYa25198244 on X: a custom
// provider's balance beside the quota group read from it; Copilot's
// premium requests): a window's Limit less its Amount, or a wallet
// window's Balance, at the balance's decimals and in its currency when
// both name one; never a window told Apart. The TUI leaves such a
// balance out, as the GUI does
// (balanceRepeated, plugins/usage/page.js); routing reads it as before.
func BalanceRepeated(q SubscriptionQuota) bool {
	m := balanceFigure.FindStringSubmatch(q.Balance)
	if q.Error != "" || len(q.BalanceParts) > 0 || m == nil || balanceScaled.MatchString(m[4]) {
		return false
	}
	n, err := strconv.ParseFloat(strings.ReplaceAll(m[2], ",", "")+"."+cmp.Or(m[3], "0"), 64)
	if err != nil {
		return false
	}
	near := 0.5/math.Pow(10, float64(len(m[3]))) + 1e-9
	cur := map[string]string{"$": "USD", "¥": "CNY", "€": "EUR", "£": "GBP"}[strings.TrimSpace(m[1]+m[4])]
	for _, w := range q.Windows {
		if w.Apart {
			continue // other money in the same currency (Token Pass)
		}
		left := math.NaN()
		if w.Balance != nil {
			left = *w.Balance
		} else if w.Limit > 0 && !w.Text && !w.Unlimited {
			left = w.Limit - w.Amount
		}
		money := w.Unit == "USD" || w.Unit == "CNY" || w.Unit == "EUR" || w.Unit == "GBP"
		if cur != "" && w.Unit == "requests" {
			// requests left are never money: OpenRouter's $0.00 beside
			// its free models' 50 of 50 used is no repeat (#4599)
			continue
		}
		if math.Abs(left-n) <= near && (cur == "" || !money || w.Unit == cur) {
			return true
		}
	}
	return false
}

var (
	balanceFigure = lazyre.New(`^([^\d-]*)(-?\d[\d,]*)(?:\.(\d+))?(\D*)$`)
	balanceScaled = lazyre.New(`^\s*(?i:[kmb]|万|亿)`)
)

// readDeepSeekSplit is what each currency's balance is made of: the
// granted credit apart from the money topped up (wwcraft_ on Discord),
// for a currency that has some granted. One with none granted is all
// topped up, its total already that, so it adds nothing.
func readDeepSeekSplit(b []byte) []BalancePart {
	amts, err := deepSeekAmounts(b)
	if err != nil {
		return nil
	}
	var out []BalancePart
	for _, a := range amts {
		if !a.split || a.granted == 0 {
			continue
		}
		sign := currencySign(a.code)
		out = append(out, BalancePart{Label: SplitGranted, Text: money(sign, a.granted)}, BalancePart{Label: SplitTopUp, Text: money(sign, a.topped)})
	}
	return out
}

func readMiniMaxBalance(b []byte) (string, error) {
	var r struct {
		Base struct {
			Code *int   `json:"status_code"`
			Msg  string `json:"status_msg"`
		} `json:"base_resp"`
		Available any `json:"available_amount"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", err
	}
	if r.Base.Code == nil {
		return "", errors.New("no MiniMax balance status in the reply")
	}
	if *r.Base.Code != 0 {
		return "", fmt.Errorf("MiniMax balance status %d: %s", *r.Base.Code, r.Base.Msg)
	}
	v, ok := number(r.Available)
	if !ok {
		return "", errors.New("no balance in the reply")
	}
	return money("¥", v), nil
}

// readMoonshot: {"code":0,"data":{"available_balance":49.58,…},"status":true}
func readMoonshot(sign string) func([]byte) (string, error) {
	return func(b []byte) (string, error) {
		var r struct {
			Data struct {
				Available any `json:"available_balance"`
			} `json:"data"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return "", err
		}
		v, ok := number(r.Data.Available)
		if !ok {
			return "", errors.New("no balance in the reply")
		}
		return money(sign, v), nil
	}
}

// readOpenRouter: {"data":{"total_credits":20,"total_usage":3.5}}, in dollars.
func readOpenRouter(b []byte) (string, error) {
	var r struct {
		Data struct {
			Credits any `json:"total_credits"`
			Usage   any `json:"total_usage"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", err
	}
	credits, ok := number(r.Data.Credits)
	if !ok {
		return "", errors.New("no credits in the reply")
	}
	used, _ := number(r.Data.Usage)
	return money("$", credits-used), nil
}

// OpenRouter's account credits, and the asking key's own reads (its
// limits, and the free models' requests a day) at /key, with the same key.
const (
	openRouterCredits = "https://openrouter.ai/api/v1/credits"
	openRouterKey     = "https://openrouter.ai/api/v1/key"
)

// readOpenRouterFreeDaily reads the free models' requests a day from
// OpenRouter's /key (leon38998 on Discord, #4599):
// {"data":{…,"free_model_daily_requests":{"used":12,"limit":50,
// "remaining":38}}}, "requests recorded so far in the current UTC day",
// "allowed per UTC day" (openrouter.ai/docs/api_reference/limits). 50 a
// day before 10 credits are bought, 1000 after; the requests are those to
// a model whose id ends in ":free". It is a window of its own, in
// requests, beside the dollar balance, starting again at 00:00 UTC. Used
// may pass the limit (the docs' own example has 1004 of 1000): the count
// is told as it is, the share held at 100%. Its numbers may come as
// strings. No field, or a limit that isn't one, is no window: unknown,
// never zero. Using it up stops the free models only, so it is Aside.
func readOpenRouterFreeDaily(b []byte, now time.Time) (QuotaWindow, bool) {
	var r struct {
		Data struct {
			Free *struct {
				Used      any `json:"used"`
				Limit     any `json:"limit"`
				Remaining any `json:"remaining"`
			} `json:"free_model_daily_requests"`
		} `json:"data"`
	}
	if json.Unmarshal(b, &r) != nil || r.Data.Free == nil {
		return QuotaWindow{}, false
	}
	limit, ok := number(r.Data.Free.Limit)
	if !ok || limit <= 0 || math.IsInf(limit, 0) || math.IsNaN(limit) {
		return QuotaWindow{}, false
	}
	used, ok := number(r.Data.Free.Used)
	if !ok {
		left, ok := number(r.Data.Free.Remaining)
		if !ok {
			return QuotaWindow{}, false
		}
		used = limit - left
	}
	used = max(0, used)
	reset := now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	return QuotaWindow{
		Name:     openRouterFreeDaily,
		Span:     24 * time.Hour,
		Used:     min(100, used/limit*100),
		Amount:   used,
		Limit:    limit,
		Unit:     "requests",
		ResetsAt: &reset,
		Aside:    true,
	}, true
}

// vercelCredits is Vercel AI Gateway's /v1/credits, asked with the key as
// Bearer (vercel.com/docs/ai-gateway/sdks-and-apis/rest-api, "Check
// credit balance", as of 2026-12-17; leon38998 on Discord):
//
//	{"balance":"95.50","token_pass":{"remaining":"12.34",
//	 "resets_at":"2026-12-01T00:00:00.000Z","window":{"limit":"4.00",
//	 "used":"1.25","started_at":"2026-11-15T12:00:00.000Z",
//	 "resets_at":"2026-11-15T17:00:00.000Z"}},"total_used":"4.50"}
//
// its amounts in US dollars and as strings. balance is what is left of
// the team's AI Gateway credits, Token Pass credit not in it. token_pass
// is null with no pass; its remaining is the month's credit left, null
// when Vercel can't read it, and resets_at when that credit starts again.
// window is the pass's fixed 5-hour window: limit the most one window
// spends (20% of the month's grant), used what this one has, "0" with
// none running, when started_at and resets_at are null. It is null on
// Token Pass Plus, which has no 5-hour windows, and on a pass with no
// window limit.
type vercelCredits struct {
	Balance   any `json:"balance"`
	TokenPass *struct {
		Remaining any           `json:"remaining"`
		ResetsAt  *string       `json:"resets_at"`
		Window    *vercelWindow `json:"window"`
	} `json:"token_pass"`
}

// vercelWindow is Token Pass's 5-hour window in /v1/credits' reply.
type vercelWindow struct {
	Limit     any     `json:"limit"`
	Used      any     `json:"used"`
	StartedAt *string `json:"started_at"`
	ResetsAt  *string `json:"resets_at"`
}

// vercelScoped is Vercel AI Gateway refusing /v1/credits with a 403: a
// key scoped to Token Pass, which "can only be used with Token Pass
// models. Requests to any other model or endpoint fail with a 403"
// (vercel.com/docs/ai-gateway/token-pass, Scoped API keys). The key isn't
// told the team's credits, so it has no card (errNoBalance), as a key
// with no balance to ask has none; before, its card said "403 Forbidden"
// and the reply, for a key that serves the pass's models as it should
// (justacati on X). A key refused for itself (401) is still said as it
// came.
func vercelScoped(status int, _ []byte) error {
	if status == http.StatusForbidden {
		return errNoBalance
	}
	return nil
}

// readVercelCredits is the team's AI Gateway credits left, in dollars. A
// reply without a balance that reads as a number is an error, never $0.
func readVercelCredits(b []byte) (string, error) {
	var r vercelCredits
	if err := json.Unmarshal(b, &r); err != nil {
		return "", err
	}
	v, ok := number(r.Balance)
	if !ok || math.IsInf(v, 0) || math.IsNaN(v) {
		return "", errors.New("no balance in the reply")
	}
	return money("$", v), nil
}

// Token Pass's windows on a Vercel key's card: its 5 hours and its month.
const (
	vercelPassWindow = "Token Pass · 5 hours"
	vercelPassMonth  = "Token Pass · Month"
)

// readVercelPass is the team's Token Pass as windows beside its AI
// Gateway credits (tmr11235 on X): the 5-hour window's dollars spent of
// its limit, with when it ends, and the month's spent of its grant
// (vercelPassGrant), with when it starts again; a month whose grant isn't
// known (no window, numbers that don't add up) is what it has left
// alone. Both are Aside, since a standard key spends the credits
// once either is used up (vercel.com/docs/ai-gateway/token-pass, "Use AI
// Gateway credits after limits"), and Apart, their dollars being the
// pass's and not the balance's. No pass adds nothing; a figure Vercel
// can't read (a null remaining, a window with no limit) leaves its window
// out, never a zero. A 5-hour window not running yet is told at 0 spent,
// with no end: it starts at the next request.
func readVercelPass(b []byte, now time.Time) []QuotaWindow {
	if _, err := readVercelCredits(b); err != nil {
		return nil
	}
	var r vercelCredits
	if json.Unmarshal(b, &r) != nil || r.TokenPass == nil {
		return nil
	}
	finite := func(x any) (float64, bool) {
		v, ok := number(x)
		return v, ok && !math.IsInf(v, 0) && !math.IsNaN(v)
	}
	when := func(s *string) *time.Time {
		if s == nil {
			return nil
		}
		t, err := time.Parse(time.RFC3339Nano, *s)
		if err != nil {
			return nil
		}
		return &t
	}
	var ws []QuotaWindow
	if w := r.TokenPass.Window; w != nil {
		limit, okL := finite(w.Limit)
		used, okU := finite(w.Used)
		if okL && okU && limit > 0 {
			used = max(0, used)
			q := QuotaWindow{Name: vercelPassWindow, Span: vercelPassSpan, Amount: math.Round(used*100) / 100, Limit: limit, Unit: "USD",
				Used: min(100, used/limit*100), Aside: true, Apart: true}
			if end := when(w.ResetsAt); end != nil && end.After(now) {
				q.ResetsAt = end
				q.StartsAt = when(w.StartedAt)
			} else if end != nil {
				// read after it ended: a new one starts at the next request
				q.Amount, q.Used = 0, 0
			}
			ws = append(ws, q)
		}
	}
	if left, ok := finite(r.TokenPass.Remaining); ok {
		left = math.Round(max(0, left)*100) / 100
		q := QuotaWindow{Name: vercelPassMonth, Unit: "USD", Aside: true, Apart: true}
		if grant, ok := vercelPassGrant(r.TokenPass.Window, left, now, finite, when); ok {
			// spent of the month's grant, drawn as the 5 hours are
			// (justacati on X)
			q.Amount, q.Limit = math.Round((grant-left)*100)/100, grant
			q.Used = min(100, q.Amount/grant*100)
		} else {
			q.Balance = &left
		}
		if end := when(r.TokenPass.ResetsAt); end != nil && end.After(now) {
			q.ResetsAt = end
		}
		ws = append(ws, q)
	}
	return ws
}

// vercelPassGrant is the month's Token Pass grant, in dollars, from the
// 5-hour window's limit: /v1/credits tells no total, but documents the
// window's limit as "Maximum allowance available in one 5-hour window
// (20% of the monthly grant)" (vercel.com/docs/ai-gateway/sdks-and-apis/
// rest-api, "Check credit balance"), so the grant is five of it. Not
// known (false), and the month told by what is left alone, when there is
// no window (Token Pass Plus has none, nor a legacy plan), its limit isn't
// a positive number, or the parts don't add up: more left than the grant,
// or the running window's spending more than the month has spent.
func vercelPassGrant(w *vercelWindow, left float64, now time.Time, finite func(any) (float64, bool), when func(*string) *time.Time) (float64, bool) {
	if w == nil {
		return 0, false
	}
	limit, ok := finite(w.Limit)
	if !ok || limit <= 0 {
		return 0, false
	}
	grant := math.Round(limit*vercelPassWindows*100) / 100
	const cent = 0.005 // the reply's figures are to the cent
	if left > grant+cent {
		return 0, false
	}
	if end := when(w.ResetsAt); end != nil && end.After(now) {
		used, ok := finite(w.Used)
		if !ok || used > grant-left+cent {
			return 0, false
		}
	}
	return grant, true
}

// vercelPassWindows is how many 5-hour windows' limits make Token Pass's
// month: each is 20% of the monthly grant (vercel.com/docs/ai-gateway/
// sdks-and-apis/rest-api; "capped at 20% of your monthly allowance",
// vercel.com/docs/ai-gateway/token-pass).
const vercelPassWindows = 5

// vercelPassSpan is Token Pass's fixed window, from its first request
// (vercel.com/docs/ai-gateway/token-pass/billing).
const vercelPassSpan = 5 * time.Hour

// openRouterNoGrants is why an OpenRouter balance leaves its grants out.
const openRouterNoGrants = "OpenRouter's API doesn't report grants, so this is the credits purchased less what was used"

// readOpenRouterSplit says what an OpenRouter balance leaves out: the
// grants an account has (a newsletter's credit, a promotion's) beside the
// credits bought. /credits tells only total_credits, "Total credits
// purchased", and total_usage (openrouter.ai/docs, Get remaining
// credits), and /key no grant either, so the balance is the purchased
// credits left, which OpenRouter's own Credits page shows apart from its
// grants ("$5.79 purchased • $100.00 in grants", iamai_omni on X). The
// card says so under the figure rather than passing it off as all that is
// left.
func readOpenRouterSplit(b []byte) []BalancePart {
	if _, err := readOpenRouter(b); err != nil {
		return nil
	}
	return []BalancePart{{Label: SplitGrants, Error: openRouterNoGrants}}
}

// readSiliconFlow: {"code":20000,"data":{"totalBalance":"88.88",…}}
func readSiliconFlow(sign string) func([]byte) (string, error) {
	return func(b []byte) (string, error) {
		var r struct {
			Data struct {
				Total any `json:"totalBalance"`
			} `json:"data"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return "", err
		}
		v, ok := number(r.Data.Total)
		if !ok {
			return "", errors.New("no balance in the reply")
		}
		return money(sign, v), nil
	}
}

// siliconFlowGone words SiliconFlow's answer to /v1/user/info since it
// retired the query on 2026-08-14 (410, {"code":20092,"message":"This
// endpoint is deprecated and is no longer available.","data":null}, #1094):
// it has no API for the balance in its place yet (its release notes of
// 2026-08-11 promise an account-level one "in due course", and none is
// listed up to 2026-11), and the balance given before 2025-12 is a voucher
// now, so both are read on the console, where the card's button opens
// (siliconFlowRetired). A key refused for itself (401 30014) is still
// said as it came.
func siliconFlowGone(console, where string) func(int, []byte) error {
	return func(status int, b []byte) error {
		var r struct {
			Code int `json:"code"`
		}
		_ = json.Unmarshal(b, &r)
		if status != http.StatusGone && r.Code != 20092 {
			return nil
		}
		return siliconFlowRetired{console, where}
	}
}

// siliconFlowRetired is SiliconFlow's retired balance query: not a read
// that failed for now, so its card says where the balance is shown and
// opens that console (SeeAt), and keeps no balance read before the query
// went (nam.haid on Discord: every SiliconFlow card said only
// "Allowance unavailable").
type siliconFlowRetired struct{ console, where string }

func (e siliconFlowRetired) Error() string {
	return "SiliconFlow retired its balance query (/v1/user/info) and has no API for it in its place yet; the balance and vouchers are on " + e.console + e.where
}

// zhipuBalanceSource is Zhipu's (BigModel's) and Z.ai's account report,
// /api/biz/account/query-customer-account-report on the API's own host,
// which their consoles read and which takes the API key as a Bearer: it
// is not in docs.bigmodel.cn, so a reply in another shape is said as
// unread, never as a balance. Asked with a GLM Coding Plan's endpoints it
// isn't: the plan's windows are that key's card (planQuotaSourceOf), and
// its cash balance, ¥0 for most, would be noise beside them. nam.haid on
// Discord: a Zhipu key had no card at all.
func zhipuBalanceSource(p Provider) (balanceSource, bool) {
	host, payg := "", false
	for _, base := range []string{p.Chat, p.Responses, p.Anthropic} {
		h := hostOf(base)
		if !zhipuHost(h) {
			continue
		}
		if strings.Contains(base, "/api/coding/") {
			return balanceSource{}, false
		}
		host = strings.ToLower(h)
		payg = payg || basePath(strings.TrimRight(strings.TrimSpace(base), "/")) == zhipuPaygPath
	}
	if host == "" {
		return balanceSource{}, false
	}
	sign := "¥"
	if host == "api.z.ai" {
		sign = "$"
	}
	u := "https://" + host + zhipuAccountReport
	return balanceSource{u, readZhipuBalance(u, sign, payg), "", nil, nil, nil}, true
}

// zhipuAccountReport is the account report's path on both hosts.
const zhipuAccountReport = "/api/biz/account/query-customer-account-report"

// readZhipuBalance reads the account report, as BigModel and Z.ai answer
// it to a key (asked 2026-11-03):
//
//	{"code":200,"msg":"操作成功","data":{"balance":0E-9,"rechargeAmount":0.000000,
//	  "giveAmount":0.000000,"totalSpendAmount":0E-9,"todaySpendAmount":null,
//	  "availableBalance":0E-9,"frozenBalance":0E-9,"creditBalance":null,
//	  "availableCreditBalance":null,"creditStatus":"NOT_OPEN",…},"success":true}
//
// availableBalance being what is left to spend, the frozen part taken
// out. A refusal comes 200 too, in the platform's envelope ({"code":1000,
// "msg":"身份验证失败。","success":false}): a refused key is said as one
// (zhipuRefused), any other code with its words. Asked at only the
// Anthropic endpoint, which a Coding Plan's key shares, an account that
// was never paid or given anything has no card (errNoBalance); at the
// pay-as-you-go endpoint its ¥0.00 is the balance it has.
func readZhipuBalance(u, sign string, payg bool) func([]byte) (string, error) {
	return func(b []byte) (string, error) {
		if code, msg, ok := zhipuEnvelope(b); ok {
			if ZhipuKeyRefused(code) {
				return "", zhipuRefused(u, zhipuKeyRefusal{msg})
			}
			if msg == "" {
				msg = "refused"
			}
			return "", fmt.Errorf("%s answered the balance read with code %d: %s", zhipuVendor(u), code, msg)
		}
		var r struct {
			Data *struct {
				Available any `json:"availableBalance"`
				Balance   any `json:"balance"`
				Recharged any `json:"rechargeAmount"`
				Given     any `json:"giveAmount"`
			} `json:"data"`
		}
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		if err := d.Decode(&r); err != nil {
			return "", err
		}
		if r.Data == nil {
			return "", fmt.Errorf("%s's account report has no data in it", zhipuVendor(u))
		}
		v, ok := number(r.Data.Available)
		if !ok {
			return "", fmt.Errorf("%s's account report has no availableBalance in it", zhipuVendor(u))
		}
		if !payg {
			bal, _ := number(r.Data.Balance)
			paid, _ := number(r.Data.Recharged)
			given, _ := number(r.Data.Given)
			if v == 0 && bal == 0 && paid == 0 && given == 0 {
				return "", errNoBalance
			}
		}
		return money(sign, v), nil
	}
}

// zhipuVendor names the vendor of a Zhipu or Z.ai URL.
func zhipuVendor(u string) string {
	if hostOf(u) == "api.z.ai" {
		return "Z.ai"
	}
	return "Zhipu"
}

// readStepFun: {"object":"account","type":"prepaid","balance":26.00,
// "total_cash_balance":0.00,"total_voucher_balance":26.00}, balance being
// what is left to spend, vouchers included, and the totals what was ever
// paid in and given. A Step Plan key tells it too: the plan's key is the
// account's, and the account's balance is what it spends past the plan.
func readStepFun(sign string) func([]byte) (string, error) {
	return func(b []byte) (string, error) {
		var r struct {
			Balance any `json:"balance"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return "", err
		}
		v, ok := number(r.Balance)
		if !ok {
			return "", errors.New("no balance in the reply")
		}
		return money(sign, v), nil
	}
}

// modelScopeBalanceURL is ModelScope's 魔粒 balance in its OpenAPI
// (modelscope.cn/.well-known/openapi.json, GET /magicubes/balance), asked
// with the same API token API-Inference takes, as a Bearer (jiabubu on
// Discord). The page's daily list (/magicubes/transactions) is not in the
// OpenAPI, so what is spent a day is the card's own trend.
const modelScopeBalanceURL = "https://modelscope.cn/openapi/v1/magicubes/balance"

// modelScopeGlobalBalanceURL is ModelScope Global's, in Magicubes: its
// OpenAPI (modelscope.ai/.well-known/openapi.json, servers
// https://modelscope.ai/openapi/v1) has the same GET /magicubes/balance,
// asked with a modelscope.ai token.
const modelScopeGlobalBalanceURL = "https://modelscope.ai/openapi/v1/magicubes/balance"

// readModelScope: {"success":true,"data":{"total_balance":1500,
// "available_balance":1300,"frozen_amount":200},"request_id":"…"}, in
// unit (魔粒 in China, Magicubes on the global site). What can be spent is
// available_balance: the total holds what running tasks have frozen. A
// refusal ({"success":false,"message":…}) is told by balanceRefusal
// before this.
func readModelScope(unit string) func([]byte) (string, error) {
	return func(b []byte) (string, error) {
		var r struct {
			Data struct {
				Available any `json:"available_balance"`
			} `json:"data"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return "", err
		}
		v, ok := number(r.Data.Available)
		if !ok {
			return "", errors.New("no balance in the reply")
		}
		return strconv.FormatFloat(v, 'f', -1, 64) + " " + unit, nil
	}
}

// readAiHubMix: {"object":"list","total_usage":12.5}, what is left on the
// key in dollars, despite the name. A key without a limit has no balance
// of its own: AiHubMix answered it -1 of its units ($1 is 500000 of them),
// and now 100000000 dollars (#7434). The account's balance is told only to
// the account's management key (readAiHubMixAccount), not to a key.
func readAiHubMix(b []byte) (string, error) {
	var r struct {
		Remain any `json:"total_usage"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", err
	}
	v, ok := number(r.Remain)
	if !ok {
		return "", errors.New("no balance in the reply")
	}
	if v < 0 || v == 100_000_000 {
		return "", errors.New("this key has no limit: add the account's management key (AiHubMix → Developer → Management Key) in this provider's settings to see the account's balance, or give the API key a limit in AiHubMix's console")
	}
	return money("$", v), nil
}

// readCommandCode reads the dollars left on a Command Code key's account
// (see cmdCredits): bought and free credits, and the month's only on a
// known dollar plan. Go, GOAT and Pro spend usage-value credits instead
// of dollars, and a plan cmdPlans doesn't list has no known dollar value
// for its month either.
func readCommandCode(b []byte) (string, error) {
	var c cmdCredits
	if err := json.Unmarshal(b, &c); err != nil {
		return "", err
	}
	return cmdBalanceOf(c)
}

func cmdBalanceOf(c cmdCredits) (string, error) {
	_, monthly, units := cmdPlanOf(c.Credits.PlanID)
	if left, _ := number(c.Credits.Monthly); left != 0 && (monthly == 0 || units) {
		c.Credits.Monthly = nil
	}
	_, left, ok := cmdLeft(c)
	if !ok {
		return "", errors.New("no balance in the reply")
	}
	return money("$", left), nil
}

// errCmdPlanUnread: a month of credits whose plan, and so whose unit, can't
// be told. The month is neither added nor dropped: Balance answers with
// this, and the card keeps its last good amount.
var errCmdPlanUnread = errors.New("the plan couldn't be read, so the month's credits have no known unit")

// cmdKeyBalance is the keyed preset's balance (balanceSource.keyed). The
// credits reply usually leaves the plan out, so a month left is told by the
// key's plan, the one its windows read (cmdKeyPlan); a month of zero needs
// no plan.
func cmdKeyBalance(ctx context.Context, key string, b []byte) (string, error) {
	var c cmdCredits
	if err := json.Unmarshal(b, &c); err != nil {
		return "", err
	}
	if monthly, ok := number(c.Credits.Monthly); ok && monthly > 0 && c.Credits.PlanID == "" {
		id, _, _, known := cmdKeyPlan(ctx, key)
		if !known {
			return "", errCmdPlanUnread
		}
		c.Credits.PlanID = id
	}
	return cmdBalanceOf(c)
}

// readAiHubMixAccount: {"success":true,"data":{"quota":2500000,…}}, the
// account's balance in AiHubMix's units, $1 to 500000 of them.
func readAiHubMixAccount(b []byte) (string, error) {
	var r struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Data    struct {
			Quota any `json:"quota"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", err
	}
	if !r.Success {
		if r.Message == "" {
			r.Message = "AiHubMix didn't take the access token"
		}
		return "", errors.New(r.Message)
	}
	v, ok := number(r.Data.Quota)
	if !ok {
		return "", errors.New("no balance in the reply")
	}
	return money("$", v/500000), nil
}

// readBalancePath picks the amount out of a reply by a dotted path, array
// items by their index: "data.total_available", "balance_infos.0.total_balance".
// It can be sums of paths and numbers, with + - * / and brackets, for a
// relay counting in its own units ("data.total_available / 500000") or
// telling what was used of a plan ("(1 - credits.monthlyCredits / 70) %").
// A "$" or "¥" before it is put in front of the amount; a "%" after it
// shows it as a percent of 1 (0.25 is 25%). A path alone that is not a
// number is shown as it is. A path through a list's items ("a.*.used",
// "a[status=active].used") is several values, which sum(), max(), min()
// or count() make one (balanceExpr). Several amounts, each with a label if
// wanted, go apart by ";" and are shown together: "5h: windowLimits.
// fiveHour.used / windowLimits.fiveHour.cap %; week: …; $credits.
// monthlyCredits" is "5h 0% · week 3.4% · $70.00"; one of them the reply
// hasn't is "—" while the others show. A part ending in "@" is a time
// (readBalanceTime): a Unix time in seconds or milliseconds, or a date in
// RFC 3339, shown as its date: "重置: quota.ResetsAt@".
func readBalancePath(b []byte, path string) (string, error) {
	parts, err := readBalanceParts(b, path)
	if err != nil {
		return "", err
	}
	return joinBalanceParts(parts), nil
}

// BalancePart is one amount of a balance field, for a card to show each
// of several on a line of its own, its label apart from its figure, rather
// than all of them run together: Percent is its share, 0 to 100, when it
// was asked as one ("%" after it), for a meter.
type BalancePart struct {
	Label   string   `json:"label,omitempty"`
	Text    string   `json:"text"`
	Percent *float64 `json:"percent,omitempty"`
	// Error is why the amount couldn't be read, its Text then "—", or
	// why the vendor tells none (OpenRouter's grants), its Text empty.
	Error string `json:"error,omitempty"`
	// Expires is when the part counts no more, for a balance typed with
	// credit that expires (key_balance_own.go); the GUI says in how many
	// days, its Label then empty
	Expires *time.Time `json:"expires,omitempty"`
}

// joinBalanceParts is the amounts on one line, as Balance tells them:
// "5h 0% · week 3.4% · $70.00".
func joinBalanceParts(parts []BalancePart) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p.Label != "" {
			out = append(out, p.Label+" "+p.Text)
		} else {
			out = append(out, p.Text)
		}
	}
	return strings.Join(out, " · ")
}

// readBalanceParts is readBalancePath's amounts, each apart.
func readBalanceParts(b []byte, path string) ([]BalancePart, error) {
	if !strings.Contains(path, ";") && !strings.Contains(path, ":") {
		v, pct, err := readBalanceOne(b, path)
		if err != nil {
			return nil, err
		}
		return []BalancePart{{Text: v, Percent: pct}}, nil
	}
	var out []BalancePart
	var first error
	read := false
	for part := range strings.SplitSeq(path, ";") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		label, expr, ok := strings.Cut(part, ":")
		if !ok {
			label, expr = "", part
		}
		label = strings.TrimSpace(label)
		v, pct, err := readBalanceOne(b, expr)
		if err != nil {
			// one amount the reply hasn't (an index past the list's end, a
			// window whose cap is 0) is "—", and the others still show
			// (#1993); the whole fails only when none can be read
			if label != "" {
				err = fmt.Errorf("%s: %w", label, err)
			}
			if first == nil {
				first = err
			}
			out = append(out, BalancePart{Label: label, Text: "—", Error: err.Error()})
			continue
		}
		read = true
		out = append(out, BalancePart{Label: label, Text: v, Percent: pct})
	}
	if len(out) == 0 {
		return nil, errors.New("no balance path: where in the reply the amount is, e.g. data.balance")
	}
	if !read {
		return nil, first
	}
	return out, nil
}

// readBalanceOne is one amount of a balance path, and its share in percent
// when it was asked as one; a path ending in "@" is a time, not an amount.
func readBalanceOne(b []byte, path string) (string, *float64, error) {
	path = strings.TrimSpace(path)
	if rest, ok := strings.CutSuffix(path, "@"); ok {
		// a time rather than a number: the same dotted path, read as one
		v, err := readBalanceTime(b, strings.TrimSpace(rest))
		return v, nil, err
	}
	sign := ""
	for _, s := range []string{"$", "¥", "€", "£"} {
		if rest, ok := strings.CutPrefix(path, s); ok {
			sign, path = s, strings.TrimSpace(rest)
			break
		}
	}
	percent := false
	if rest, ok := strings.CutSuffix(path, "%"); ok {
		percent, path = true, strings.TrimSpace(rest)
	}
	if path == "" {
		return "", nil, errors.New("no balance path: where in the reply the amount is, e.g. data.balance")
	}
	var reply any
	if err := json.Unmarshal(b, &reply); err != nil {
		return "", nil, errors.New("the reply is not JSON")
	}
	e := &balanceExpr{src: path, reply: reply}
	if e.lone() {
		// a path alone: its value, a number or not
		v, err := e.at(path)
		if err != nil {
			return "", nil, err
		}
		if n, ok := number(v); ok {
			return balanceAmount(sign, n, percent), balanceShare(n, percent), nil
		}
		if s, ok := v.(string); ok && s != "" && !percent {
			return sign + s, nil, nil
		}
		return "", nil, fmt.Errorf("%q in the reply is not an amount", path)
	}
	n, err := e.number()
	if err != nil {
		return "", nil, err
	}
	if !isAmount(n) {
		return "", nil, fmt.Errorf("the balance path divides by nothing")
	}
	if sign == "" && e.dollar {
		sign = "$"
	}
	return balanceAmount(sign, n, percent), balanceShare(n, percent), nil
}

// readBalanceNumber is a balance field's amount as a number, with the
// sign before it ("$", "¥", "€", "£", "" for none) and whether it was
// asked as a share ("%" after it, the number then 0.25 for 25%).
func readBalanceNumber(b []byte, path string) (n float64, sign string, percent bool, err error) {
	path = strings.TrimSpace(path)
	for _, s := range []string{"$", "¥", "€", "£"} {
		if rest, ok := strings.CutPrefix(path, s); ok {
			sign, path = s, strings.TrimSpace(rest)
			break
		}
	}
	if rest, ok := strings.CutSuffix(path, "%"); ok {
		percent, path = true, strings.TrimSpace(rest)
	}
	if path == "" {
		return 0, sign, percent, errors.New("no path: where in the reply the amount is, e.g. data.used")
	}
	var reply any
	if err := json.Unmarshal(b, &reply); err != nil {
		return 0, sign, percent, errors.New("the reply is not JSON")
	}
	e := &balanceExpr{src: path, reply: reply}
	if e.lone() {
		v, err := e.at(path)
		if err != nil {
			return 0, sign, percent, err
		}
		n, ok := number(v)
		if !ok {
			return 0, sign, percent, fmt.Errorf("%q in the reply is not an amount", path)
		}
		return n, sign, percent, nil
	}
	if n, err = e.number(); err != nil {
		return 0, sign, percent, err
	}
	if !isAmount(n) {
		return 0, sign, percent, fmt.Errorf("%q divides by nothing", path)
	}
	if sign == "" && e.dollar {
		sign = "$"
	}
	return n, sign, percent, nil
}

// readBalanceTime is what a balance field's part ending in "@" shows of the
// reply, at the dotted path it names: a time. It is a Unix time in seconds
// (or in milliseconds, when it is past 1e11), a number or a string of one,
// or a date in RFC 3339 or in a date alone; it shows as its date in
// figures (2026-12-10), or as its time of day (09:30) on the day it falls
// on, on this computer's clock.
// A field time still ahead is worth naming as a reset; anything the reply
// hasn't, or can't be read as a time, fails as an amount does.
func readBalanceTime(b []byte, path string) (string, error) {
	if path == "" {
		return "", errors.New(`a time needs a path before its "@", e.g. quota.resetsAt@`)
	}
	t, err := readBalanceClock(b, path)
	if err != nil {
		return "", err
	}
	// figures only, so a card in any language reads it: no month names
	if y, m, d := time.Now().Date(); t.Year() == y && t.Month() == m && t.Day() == d {
		return t.Format("15:04"), nil
	}
	return t.Format("2006-01-02"), nil
}

// readBalanceClock is the time at path in the reply b (balanceClock).
func readBalanceClock(b []byte, path string) (time.Time, error) {
	path = strings.TrimSpace(path)
	var reply any
	if err := json.Unmarshal(b, &reply); err != nil {
		return time.Time{}, errors.New("the reply is not JSON")
	}
	e := &balanceExpr{src: path, reply: reply}
	v, err := e.at(path)
	if err != nil {
		return time.Time{}, err
	}
	t, err := balanceClock(v)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q in the reply is not a time: %w", path, err)
	}
	return t, nil
}

// balanceClock reads v as a time: a Unix time in seconds, or milliseconds
// past 1e11, a number or a string of one; or RFC 3339 text, or a date alone
// (2026-12-10), which is midnight local.
func balanceClock(v any) (time.Time, error) {
	if s, ok := v.(string); ok {
		s = strings.TrimSpace(s)
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return unixClock(f)
		}
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
				return t.In(time.Local), nil
			}
		}
		return time.Time{}, fmt.Errorf("%q is not a date", s)
	}
	if n, ok := number(v); ok {
		return unixClock(n)
	}
	return time.Time{}, errors.New("not a date or a number")
}

// unixClock is a Unix time in seconds, or in milliseconds when it is past
// 1e11 (year 5138 in seconds), as this computer's clock. A number too small
// to be a time (a count of 5, the epoch itself) is refused rather than
// shown as 1970: a field naming a time names one ahead.
func unixClock(f float64) (time.Time, error) {
	if f != f || math.IsInf(f, 0) || f < 1e9 || f >= 1<<63 {
		return time.Time{}, errors.New("not a time")
	}
	// 1e11 seconds is year 5138; past it the figure is milliseconds
	if f >= 1e11 {
		return time.UnixMilli(int64(f)).In(time.Local), nil
	}
	return time.Unix(int64(f), 0).In(time.Local), nil
}

// balanceShare is an amount asked as a percent, 0.25 as 25; nil for one
// that wasn't.
func balanceShare(n float64, percent bool) *float64 {
	if !percent {
		return nil
	}
	p := n * 100
	return &p
}

func balanceAmount(sign string, n float64, percent bool) string {
	if percent {
		return sign + strings.TrimSuffix(strconv.FormatFloat(n*100, 'f', 1, 64), ".0") + "%"
	}
	return money(sign, n)
}

// balanceExpr reads a balance path's sum: paths into the reply, numbers,
// + - * / and brackets. A path can go through every item of a list ("*",
// "data.subscriptions.*.used") or those of them that match ("[status=
// active]", "[plan.kind!=free]"), and is then several values, which
// sum(), max(), min() or count() make one (#1993): "sum(a.*.used) /
// sum(a.*.cap)", "max(a.*.used / a.*.cap)". Several values left as they
// are, outside those, are an error rather than a guess at which of them
// was meant. Within them, an item without the path, or one divided by 0,
// is left out.
type balanceExpr struct {
	src   string
	i     int
	reply any
	// dollar: a path in the sum was written with "$" before it, as
	// "($data.a + $data.b) / 500000", the form a relay hands out for a sum
	// (CoreCode's "添加到 Magpie", #9603): the path is read without it, and
	// the amount gets the sign, as "$data.a / 500000" does
	dollar bool
}

// balanceVal is a number, or several (many) when a path went through a
// list; NaN stands for an item that has none.
type balanceVal struct {
	n    float64
	ns   []float64
	many bool
	// items are a path's own values, for count() to count those that are
	// there, numbers or not
	items []any
}

// balanceFuncs make a path's several values one.
var balanceFuncs = map[string]func([]float64) (float64, error){
	"sum": func(ns []float64) (float64, error) {
		s := 0.0
		for _, n := range ns {
			if !math.IsNaN(n) {
				s += n
			}
		}
		return s, nil
	},
	"count": func(ns []float64) (float64, error) {
		c := 0.0
		for _, n := range ns {
			if !math.IsNaN(n) {
				c++
			}
		}
		return c, nil
	},
	"max": func(ns []float64) (float64, error) { return balanceExtreme(ns, "max", 1) },
	"min": func(ns []float64) (float64, error) { return balanceExtreme(ns, "min", -1) },
}

func balanceExtreme(ns []float64, name string, sign float64) (float64, error) {
	best, found := 0.0, false
	for _, n := range ns {
		if !math.IsNaN(n) && (!found || (n-best)*sign > 0) {
			best, found = n, true
		}
	}
	if !found {
		return 0, fmt.Errorf("%s() of the balance path has nothing to take it of", name)
	}
	return best, nil
}

func (e *balanceExpr) space() {
	for e.i < len(e.src) && e.src[e.i] == ' ' {
		e.i++
	}
}

// lone is whether the whole is one path, to one value.
func (e *balanceExpr) lone() bool {
	return !strings.ContainsAny(e.src, "+-*/() [") && e.src != "" && !isDigit(e.src[0])
}

// number is the whole's one number.
func (e *balanceExpr) number() (float64, error) {
	v, err := e.sum()
	if err == nil && e.i < len(e.src) {
		err = fmt.Errorf("the balance path has %q it can't read", e.src[e.i:])
	}
	if err == nil && v.many {
		err = errors.New("the balance path has several values where one is wanted: put them in sum(), max(), min() or count()")
	}
	return v.n, err
}

func (e *balanceExpr) sum() (balanceVal, error) {
	v, err := e.product()
	for err == nil {
		e.space()
		if e.i >= len(e.src) || (e.src[e.i] != '+' && e.src[e.i] != '-') {
			break
		}
		op := e.src[e.i]
		e.i++
		var w balanceVal
		if w, err = e.product(); err == nil {
			v, err = balanceOp(v, w, op)
		}
	}
	return v, err
}

func (e *balanceExpr) product() (balanceVal, error) {
	v, err := e.unary()
	for err == nil {
		e.space()
		if e.i >= len(e.src) || (e.src[e.i] != '*' && e.src[e.i] != '/') {
			break
		}
		op := e.src[e.i]
		e.i++
		var w balanceVal
		if w, err = e.unary(); err == nil {
			v, err = balanceOp(v, w, op)
		}
	}
	return v, err
}

// balanceOp is v op w, item by item when either is several values: two
// lists by the same path go together, a number with each of a list's.
func balanceOp(v, w balanceVal, op byte) (balanceVal, error) {
	one := func(a, b float64) float64 {
		switch op {
		case '+':
			return a + b
		case '-':
			return a - b
		case '*':
			return a * b
		}
		if b == 0 {
			return math.NaN()
		}
		return a / b
	}
	if !v.many && !w.many {
		if op == '/' && w.n == 0 {
			return v, errors.New("the balance path divides by 0")
		}
		return balanceVal{n: one(v.n, w.n)}, nil
	}
	if v.many && w.many && len(v.ns) != len(w.ns) {
		return v, fmt.Errorf("the balance path puts %d values with %d", len(v.ns), len(w.ns))
	}
	size := max(len(v.ns), len(w.ns))
	out := make([]float64, size)
	for i := range out {
		a, b := v.n, w.n
		if v.many {
			a = v.ns[i]
		}
		if w.many {
			b = w.ns[i]
		}
		out[i] = one(a, b)
	}
	return balanceVal{ns: out, many: true}, nil
}

func (e *balanceExpr) unary() (balanceVal, error) {
	e.space()
	if e.i >= len(e.src) {
		return balanceVal{}, errors.New("the balance path ends where a number or a path should be")
	}
	switch c := e.src[e.i]; {
	case c == '-':
		e.i++
		v, err := e.unary()
		if err != nil {
			return v, err
		}
		return balanceOp(balanceVal{n: 0}, v, '-')
	case c == '(':
		e.i++
		return e.closed(e.sum())
	case isDigit(c) || c == '.':
		j := e.i
		for j < len(e.src) && (isDigit(e.src[j]) || e.src[j] == '.') {
			j++
		}
		n, err := strconv.ParseFloat(e.src[e.i:j], 64)
		if err != nil {
			return balanceVal{}, fmt.Errorf("the balance path has %q, not a number", e.src[e.i:j])
		}
		e.i = j
		return balanceVal{n: n}, nil
	}
	j := e.i
	for j < len(e.src) {
		c := e.src[j]
		if c == '[' {
			k := strings.IndexByte(e.src[j:], ']')
			if k < 0 {
				return balanceVal{}, errors.New("the balance path has a [ without its ]")
			}
			j += k + 1
			continue
		}
		// "*" right after a dot, or at the start, is every item of a list
		if c == '*' && (j == e.i || e.src[j-1] == '.') {
			j++
			continue
		}
		if strings.IndexByte("+-*/() ", c) >= 0 {
			break
		}
		j++
	}
	if j == e.i {
		return balanceVal{}, fmt.Errorf("the balance path has %q where a number or a path should be", e.src[e.i:])
	}
	path := e.src[e.i:j]
	e.i = j
	if rest, ok := strings.CutPrefix(path, "$"); ok && rest != "" {
		path, e.dollar = rest, true
	}
	if f, ok := balanceFuncs[path]; ok && e.i < len(e.src) && e.src[e.i] == '(' {
		e.i++
		v, err := e.closed(e.sum())
		if err != nil {
			return v, err
		}
		ns := v.ns
		if !v.many {
			ns = []float64{v.n}
		}
		if path == "count" && v.items != nil {
			ns = make([]float64, 0, len(v.items))
			for _, x := range v.items {
				if x != nil {
					ns = append(ns, 1)
				}
			}
		}
		n, err := f(ns)
		return balanceVal{n: n}, err
	}
	vs, many, err := e.all(path)
	if err != nil {
		return balanceVal{}, err
	}
	if !many {
		n, ok := number(vs[0])
		if !ok {
			return balanceVal{}, fmt.Errorf("%q in the reply is not a number", path)
		}
		return balanceVal{n: n}, nil
	}
	ns := make([]float64, len(vs))
	for i, x := range vs {
		ns[i] = math.NaN()
		if n, ok := number(x); ok {
			ns[i] = n
		}
	}
	return balanceVal{ns: ns, many: true, items: vs}, nil
}

// closed is a bracket's inside, with the ) after it.
func (e *balanceExpr) closed(v balanceVal, err error) (balanceVal, error) {
	if err != nil {
		return v, err
	}
	e.space()
	if e.i >= len(e.src) || e.src[e.i] != ')' {
		return v, errors.New("the balance path has a ( without its )")
	}
	e.i++
	return v, nil
}

// at is what is at a dotted path in the reply, the path to one value.
func (e *balanceExpr) at(path string) (any, error) {
	vs, many, err := e.all(path)
	if err != nil {
		return nil, err
	}
	if many {
		return nil, fmt.Errorf("%q is several values: put it in sum(), max(), min() or count()", path)
	}
	return vs[0], nil
}

// all is what is at a dotted path in the reply: one value, or, when the
// path goes through a list by "*" or "[…]", every item's (many), nil for
// an item without the rest of the path.
func (e *balanceExpr) all(path string) ([]any, bool, error) {
	segs, err := balanceSegments(path)
	if err != nil {
		return nil, false, err
	}
	vs, many := []any{e.reply}, false
	for _, s := range segs {
		var next []any
		for _, v := range vs {
			if v == nil {
				next = append(next, nil)
				continue
			}
			next = append(next, s.step(v)...)
		}
		many = many || s.spreads()
		vs = next
		if !many && (len(vs) != 1 || vs[0] == nil) {
			return nil, false, fmt.Errorf("nothing at %q in the reply", path)
		}
	}
	return vs, many, nil
}

// balanceSegment is one step of a path: a key, an index or "*", and the
// tests an item must pass, "[status=active]": a list's items that pass,
// or an object when it does.
type balanceSegment struct {
	key   string
	tests []balanceTest
}

type balanceTest struct {
	path []string
	not  bool
	want string
}

func (s balanceSegment) spreads() bool { return s.key == "*" || len(s.tests) > 0 }

// step is what one value leads to: one value, or a list's items.
func (s balanceSegment) step(v any) []any {
	if s.key == "*" {
		v = balanceItems(v)
	} else if s.key != "" {
		v = balanceChild(v, s.key)
	}
	if len(s.tests) == 0 {
		if s.key == "*" {
			return v.([]any)
		}
		return []any{v}
	}
	// a list's items that pass, or an object itself when it does
	items, ok := v.([]any)
	if !ok {
		items = []any{v}
	}
	var out []any
	for _, x := range items {
		if x != nil && s.passes(x) {
			out = append(out, x)
		}
	}
	return out
}

func (s balanceSegment) passes(x any) bool {
	for _, t := range s.tests {
		v := x
		for _, k := range t.path {
			if v = balanceChild(v, k); v == nil {
				break
			}
		}
		got := ""
		switch y := v.(type) {
		case string:
			got = y
		case float64:
			got = strconv.FormatFloat(y, 'f', -1, 64)
		case bool:
			got = strconv.FormatBool(y)
		}
		if (v != nil && got == t.want) == t.not {
			return false
		}
	}
	return true
}

// balanceChild is a key of an object, or an index of a list.
func balanceChild(v any, k string) any {
	switch x := v.(type) {
	case map[string]any:
		return x[k]
	case []any:
		if i, err := strconv.Atoi(k); err == nil && i >= 0 && i < len(x) {
			return x[i]
		}
	}
	return nil
}

// balanceItems is a list's items, or an object's values by key.
func balanceItems(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case map[string]any:
		keys := slices.Sorted(maps.Keys(x))
		out := make([]any, len(keys))
		for i, k := range keys {
			out[i] = x[k]
		}
		return out
	}
	return []any{}
}

// balanceSegments splits a path at its dots, a "[…]" test kept whole.
func balanceSegments(path string) ([]balanceSegment, error) {
	var out []balanceSegment
	for rest := path; ; {
		end := 0
		for end < len(rest) && rest[end] != '.' {
			if rest[end] == '[' {
				k := strings.IndexByte(rest[end:], ']')
				if k < 0 {
					return nil, errors.New("the balance path has a [ without its ]")
				}
				end += k
			}
			end++
		}
		seg, err := balanceSegmentOf(rest[:end], path)
		if err != nil {
			return nil, err
		}
		out = append(out, seg)
		if end == len(rest) {
			return out, nil
		}
		rest = rest[end+1:]
	}
}

func balanceSegmentOf(raw, path string) (balanceSegment, error) {
	key, tests, _ := strings.Cut(raw, "[")
	s := balanceSegment{key: key}
	if key == "" && tests == "" {
		return s, fmt.Errorf("nothing at %q in the reply", path)
	}
	for tests != "" {
		body, after, ok := strings.Cut(tests, "]")
		if !ok {
			return s, errors.New("the balance path has a [ without its ]")
		}
		t := balanceTest{}
		left, want, ok := strings.Cut(body, "=")
		if !ok || strings.TrimSpace(left) == "" {
			return s, fmt.Errorf("the balance path has [%s], not a test like [status=active]", body)
		}
		if l, isNot := strings.CutSuffix(left, "!"); isNot {
			t.not, left = true, l
		}
		t.path = strings.Split(strings.TrimSpace(left), ".")
		t.want = strings.Trim(strings.TrimSpace(want), `'"`)
		s.tests = append(s.tests, t)
		tests = strings.TrimPrefix(after, "[")
	}
	return s, nil
}

// Balance asks the vendor what is left on the provider's key in use. ok is
// false when there is no way to ask it. A key given limits and no quota of
// its own has what its fullest window has left: what it can spend now.
func Balance(ctx context.Context, p Provider) (amount string, ok bool, err error) {
	amount, ok, _, err = BalanceWithGroups(ctx, p)
	return amount, ok, err
}

// BalanceWithGroups is Balance, and the windows of p's quota groups as
// read (quota_groups.go), for the editor's check.
func BalanceWithGroups(ctx context.Context, p Provider) (amount string, ok bool, groups []QuotaWindow, err error) {
	amount, _, ok, groups, err = balanceWithAll(ctx, p)
	return amount, ok, groups, err
}

// BalanceUntold is Balance, and what the vendor's API leaves out of the
// amount (OpenRouter's grants), as the card says it under the figure.
func BalanceUntold(ctx context.Context, p Provider) (amount string, untold []BalancePart, ok bool, err error) {
	amount, split, ok, _, err := balanceWithAll(ctx, p)
	for _, s := range split {
		if s.Error != "" {
			untold = append(untold, s)
		}
	}
	return amount, untold, ok, err
}

func balanceWithAll(ctx context.Context, p Provider) (amount string, split []BalancePart, ok bool, groups []QuotaWindow, err error) {
	amount, _, split, ws, _, ok, err := balanceRead(ctx, p)
	for _, w := range ws {
		if w.Group {
			groups = append(groups, w)
		}
	}
	if !ok && errors.Is(err, errNoBalance) {
		// a relay added by hand whose balance was found nowhere: no
		// balance to ask, as with no Balance URL
		return "", nil, false, nil, nil
	}
	// a quota group is its own window, not what the key has left, and
	// a plan with no limit (a sub2api one's) has no amount left
	ws = slices.DeleteFunc(ws, func(w QuotaWindow) bool { return w.Group || w.Unlimited })
	if err == nil && amount == "" && len(ws) > 0 {
		left := ws[0].Limit - ws[0].Amount
		for _, w := range ws[1:] {
			left = min(left, w.Limit-w.Amount)
		}
		amount = money("$", max(0, left))
	}
	return amount, split, ok, groups, err
}

// balanceRead is what Balance reads, with the amounts of a balance field
// the user wrote each apart (nil for a vendor magpie reads itself), what a
// vendor's balance is made of when it tells that (split), and the
// key's own usage windows when its reply tells them (a sub2api key's
// limits, readSub2APIKeyLimits), and whether what it tells is the
// account's, the same to each of its keys (wide, balanceAccountWide).
func balanceRead(ctx context.Context, p Provider) (amount string, parts, split []BalancePart, ws []QuotaWindow, wide, ok bool, err error) {
	return balanceReadSeen(ctx, p, nil)
}

// balanceReadSeen is balanceRead, telling seen (when not nil) what was
// asked and told: a card's plan (KeyBalances).
func balanceReadSeen(ctx context.Context, p Provider, seen *balanceSeen) (amount string, parts, split []BalancePart, ws []QuotaWindow, wide, ok bool, err error) {
	if !hasQuotaGroups(p) {
		return balanceReadMain(ctx, p, seen)
	}
	if seen == nil {
		seen = &balanceSeen{}
	}
	amount, parts, split, ws, wide, ok, err = balanceReadMain(ctx, p, seen)
	if err != nil && !errors.Is(err, errNoBalance) {
		// the query failing says nothing of what its groups hold
		return amount, parts, split, ws, wide, ok, err
	}
	if errors.Is(err, errNoBalance) {
		// no balance here, still the groups the user named
		amount, parts, split, ws, wide, err = "", nil, nil, nil, false, nil
	}
	gs, err := readQuotaGroups(ctx, p, *seen)
	if err != nil {
		return "", nil, nil, nil, false, true, err
	}
	return amount, parts, split, append(ws, gs...), wide, true, nil
}

// balanceSeen is what balanceReadMain asked and was told, for the quota
// groups read beside it: the provider as asked, its query, and the reply.
type balanceSeen struct {
	p    Provider
	src  balanceSource
	body []byte
	set  bool
	// plan is a sub2api key's subscription plan, when its reply told
	// one (readSub2APIPlan), for its card's plan and end
	plan *sub2APIPlan
	// account is whose the balance is, hashed, when that was told apart
	// from the balance (fireworksBalance)
	account string
}

// balanceReadMain is balanceRead without the quota groups, telling seen
// (when not nil) what it asked and the reply.
func balanceReadMain(ctx context.Context, p Provider, seen *balanceSeen) (amount string, parts, split []BalancePart, ws []QuotaWindow, wide, ok bool, err error) {
	ctx = p.Via(ctx)
	p = keyQueryOf(p)
	// the editor's check asks with the form's headers as they are, a user
	// id typed as a header's name among them (userIDHeader)
	p.Headers = userIDHeader(p.Headers)
	src, ok := balanceSourceOf(p)
	if !ok && fireworksBalanceKey(p) {
		// asked in several steps, its plan first (fireworks_plan.go)
		left, whose, err := fireworksBalance(ctx, p)
		if seen != nil {
			seen.account = whose
		}
		return left, nil, nil, nil, err == nil, !errors.Is(err, errNoBalance), err
	}
	if !ok && probesBalance(p) {
		// a relay added by hand: its balance where relays tell it, or
		// no card (balance_probe.go)
		u, found, probeErr := probeBalance(ctx, p)
		if probeErr != nil {
			return "", nil, nil, nil, false, true, probeErr
		}
		if !found {
			return "", nil, nil, nil, false, false, errNoBalance
		}
		p.BalanceURL = u
		src, ok = balanceSourceOf(p)
	}
	if !ok && p.Account == nil && p.Key != "" && openCodeZen(p) {
		// a balance the vendor keeps from the key: said so, not left out
		return "", nil, nil, nil, false, true, errOpenCodeNoBalance
	}
	if !ok || p.Account != nil || p.Key == "" {
		return "", nil, nil, nil, false, false, nil
	}
	if src.token != "" && p.BalanceURL != "" {
		switch balanceURLPath(p.BalanceURL) {
		case newAPIKeyUsage:
			return "", nil, nil, nil, false, true, errKeyUsageWithToken(p.BalanceURL)
		case sub2APIKeyUsage:
			return "", nil, nil, nil, false, true, errSub2APIKeyUsageWithToken(p.BalanceURL)
		}
	}
	method := http.MethodGet
	if p.BalanceURL != "" {
		// the method the user named goes with their own Balance URL only;
		// a vendor magpie knows is asked as it answers
		if method, err = balanceMethodOf(p.BalanceMethod); err != nil {
			return "", nil, nil, nil, false, true, err
		}
	}
	if seen != nil {
		seen.p, seen.src, seen.set = p, src, true
	}
	b, err := balanceAsk(ctx, p, src, src.url, method)
	if err != nil {
		return "", nil, nil, nil, false, true, err
	}
	if seen != nil {
		seen.body = b
	}
	if p.BalanceURL != "" {
		if sub2APIKeyLimits(p) {
			ws, _ = readSub2APIKeyLimits(b)
			if plan, isPlan, err := readSub2APIPlan(b, time.Now()); isPlan {
				// a key on a subscription plan: the plan's windows are
				// what it has left, and its "remaining" no balance; a
				// field the user wrote is read beside them
				if seen != nil {
					seen.plan = &plan
				}
				if sub2APIPlanField(p.BalancePath) {
					if err != nil {
						return "", nil, nil, nil, false, true, err
					}
					return "", nil, nil, plan.ws, balanceAccountWide(p, src, b), true, nil
				}
				ws = plan.ws
			}
		}
		path, ownWide := balancePathOf(p), false
		if strings.TrimSpace(p.BalancePath) == "" && balanceURLPath(p.BalanceURL) == newAPIKeyUsage {
			// new-api's key query, as the key is: its own quota, or the
			// account's where the key has none of its own
			if path, ownWide, err = newAPIKeyField(b); err != nil {
				newAPIFieldsRead.Delete(newAPIFieldKey(p))
				return "", nil, nil, nil, false, true, err
			}
			newAPIFieldsRead.Store(newAPIFieldKey(p), path)
		}
		// the field the user wrote: its amounts each apart, as well
		if parts, err = readBalanceParts(b, path); err != nil {
			if len(ws) > 0 && strings.TrimSpace(p.BalancePath) == "" {
				// a key given limits and no quota of its own has no
				// "remaining": its windows are what it has left
				return "", nil, nil, ws, false, true, nil
			}
			return "", nil, nil, nil, false, true, err
		}
		return joinBalanceParts(parts), parts, nil, ws, ownWide || balanceAccountWide(p, src, b), true, nil
	}
	if src.keyed != nil {
		amount, err = src.keyed(ctx, p.Key, b)
	} else {
		amount, err = src.read(b)
	}
	if err == nil && src.split != nil {
		split = src.split(b)
	}
	if err == nil {
		ws = balanceWindowsOf(ctx, p, src, b)
	}
	return amount, nil, split, ws, balanceAccountWide(p, src, b), true, err
}

// balanceWindowsOf is what a vendor's balance query tells as windows
// beside the balance once the balance was read: Vercel's Token Pass from
// the same reply b, and OpenRouter's free models' requests a day from
// another of its reads. Nothing when that read fails: the balance
// stands, and the window is unknown, never zero.
func balanceWindowsOf(ctx context.Context, p Provider, src balanceSource, b []byte) []QuotaWindow {
	if src.url == vercelCreditsURL {
		return readVercelPass(b, time.Now())
	}
	if src.url != openRouterCredits || p.BalanceURL != "" {
		return nil
	}
	ws, _ := openRouterFreeWindows(ctx, p)
	return ws
}

// vercelCreditsURL is Vercel AI Gateway's credits, its Token Pass with them.
const vercelCreditsURL = "https://ai-gateway.vercel.sh/v1/credits"

// balanceAsk asks u with method as src, p's balance query, is asked: with
// its token when it has one, else with the key as a chat request carries
// it, and the provider's headers. The reply's body, or why it said no:
// a refusal, a failing status, too many asks.
func balanceAsk(ctx context.Context, p Provider, src balanceSource, u, method string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, withBalanceKey(u, p.Key, true), nil)
	if err != nil {
		return nil, err
	}
	if src.token != "" {
		// a named endpoint still gets the provider's headers, which is
		// where a new-api relay's New-Api-User goes
		if p.BalanceURL != "" || u != src.url {
			for k, v := range p.SentHeaders(ctx) {
				req.Header.Set(k, withBalanceKey(v, p.Key, false))
			}
		}
		req.Header.Set("Authorization", balanceAuthorization(src.token))
	} else {
		for k, v := range AuthHeaders(p, Chat) {
			req.Header.Set(k, v)
		}
		for k, v := range p.SentHeaders(ctx) {
			req.Header.Set(k, withBalanceKey(v, p.Key, false))
		}
	}
	req.Header.Set("Accept", "application/json")
	// a pause a 429 asked for is said as such; then each key at its own
	// pace (BalanceEvery, slowed after a 429), unless the user asked for
	// the card again
	if err := balanceReadLimits.cooldownError(req.URL.String()); err != nil {
		return nil, err
	}
	_, again := refreshing(ctx)
	if err := balanceReadLimits.due(method, req.URL.String(), p.Key+"\x00"+src.token, p.BalanceReadEvery(), again); err != nil {
		return nil, err
	}
	if err := balanceReadLimits.take(ctx, req.URL.String()); err != nil {
		return nil, err
	}
	res, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		if k := url.QueryEscape(p.Key); k != "" && strings.Contains(err.Error(), k) {
			// the URL in the error has the key in it: not shown on a card
			return nil, errors.New(strings.ReplaceAll(err.Error(), k, Mask(p.Key)))
		}
		return nil, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode == http.StatusTooManyRequests {
		if err := balanceReadLimits.rateLimited(req.URL.String(), res.Header.Get("Retry-After"), b); err != nil {
			return nil, err
		}
	} else {
		balanceReadLimits.clear(req.URL.String())
	}
	if msg, refused := balanceRefusal(b); refused {
		// said as the relay says it, whatever the status: not a field
		// missing from a reply that was never the balance
		msg = newAPIUserHint(msg)
		if res.StatusCode >= 300 {
			msg = res.Status + ": " + msg
		}
		return nil, errors.New(msg)
	}
	if res.StatusCode >= 300 && src.failed != nil {
		if err := src.failed(res.StatusCode, b); err != nil {
			return nil, err
		}
	}
	if res.StatusCode >= 300 {
		// what a JSON reply says, on one line; a page of HTML says nothing
		msg := strings.Join(strings.Fields(string(b)), " ")
		if !strings.HasPrefix(msg, "{") {
			return nil, errors.New(res.Status)
		}
		if r := []rune(msg); len(r) > 200 {
			msg = string(r[:200]) + "…"
		}
		return nil, fmt.Errorf("%s: %s", res.Status, msg)
	}
	return b, nil
}

// balanceAccountWide says what a balance query told is the account's,
// the same whichever of the account's keys asks, rather than the key's
// own (mimi on Discord: three keys of one site each showed its $8.39).
// It goes by what was asked, never the vendor's name: an account query
// asked with its token; a vendor's own query magpie knows (DeepSeek's
// /user/balance, Moonshot's /users/me/balance, OpenRouter's /credits,
// SiliconFlow's, StepFun's, Command Code's, Ollama's and Vercel AI
// Gateway's /v1/credits, the team's), all but
// AiHubMix's /dashboard/billing/remain, which tells the key's own; and a
// sub2api key's /v1/usage when the key has no quota or limits of its own
// (mode "unrestricted"), which tells the user's wallet or the group's
// subscription. new-api's /api/usage/token and any other query the user
// named are a key's own.
func balanceAccountWide(p Provider, src balanceSource, body []byte) bool {
	if src.token != "" {
		return true
	}
	if p.BalanceURL == "" {
		return src.url != aiHubMixKeyRemain
	}
	if !sub2APIKeyLimits(p) {
		return false
	}
	var r struct {
		Mode string `json:"mode"`
	}
	return json.Unmarshal(body, &r) == nil && r.Mode == "unrestricted"
}

// OpenCodeConsole is where OpenCode shows a workspace's credits: the
// Credits card on the console's Overview, to its owners and admins.
const OpenCodeConsole = "https://opencode.ai/console"

// errOpenCodeNoBalance is a Zen key's balance, which OpenCode tells no
// key: Zen's routes (/zen/v1, the inference API's /inference/v1) have no
// usage or balance query, only Go's /zen/go/v1/usage, which tells Go's
// windows and not the credits (proxyInference's paths in sst/opencode's
// packages/console/app/src/lib/inference-proxy.ts; /zen/v1/usage and
// /inference/v1/usage answer 404), and its docs give the balance only on
// the console's Credits card (console/billing.mdx, "Check your balance").
// The card used to be left out unsaid (ttmrmx on X).
var errOpenCodeNoBalance = errors.New("OpenCode tells no API key its balance: Zen's pay-as-you-go credits are shown only in the OpenCode console (" + OpenCodeConsole + ", Overview → Credits, to the workspace's owners and admins)")

// openCodeZen says p is at OpenCode Zen, whose credits OpenCode keeps from
// the key, and not at Go, whose windows are its card (planQuotaSourceOf).
func openCodeZen(p Provider) bool {
	zen := false
	for _, b := range []string{p.Chat, p.Responses, p.Anthropic} {
		switch openCodeGateway(b) {
		case "go":
			return false
		case "zen":
			zen = true
		}
	}
	return zen
}

// balanceMethodOf is the HTTP method a Balance URL is asked with: GET
// when none is named, else GET or POST in any case. Another is an error,
// never a GET in its place.
func balanceMethodOf(m string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(m)) {
	case "", http.MethodGet:
		return http.MethodGet, nil
	case http.MethodPost:
		return http.MethodPost, nil
	}
	return "", fmt.Errorf("the balance method %q is neither GET nor POST", m)
}

// sub2APIKeyLimits says the provider's Balance URL is a sub2api panel's
// query for a key, whose reply tells the key's own limits when it has
// some.
func sub2APIKeyLimits(p Provider) bool {
	p = keyQueryOf(p)
	return p.BalanceURL != "" && balanceURLPath(p.BalanceURL) == sub2APIKeyUsage
}

// balanceKeyNames are what a Balance URL or a header's value names the
// key by, for a vendor that wants it somewhere of its own, in the query
// most often (…/balance?key={key}) or a header (Authorization: Bearer
// {token}): each key the provider has on is put in its own ask, so each
// card tells that key's balance. Any case, in one or two braces or as
// ${…}: {key}, {apiKey}, {api_key}, {API_KEY}, {token}, {{key}}, ${API_KEY}.
// {token} is the key too: it is what a vendor's own error names the value
// in "Authorization: Bearer {token}" (lx_78654 on Discord, whose header
// went with "{token}" in it as written, and the vendor refused it).
var balanceKeyNames = lazyre.New(`(?i)\$?\{\{?\s*(?:key|api[_-]?key|token)\s*\}?\}`)

// withBalanceKey is s with the key in place of its names, escaped for a
// URL's query when inURL.
func withBalanceKey(s, key string, inURL bool) string {
	if inURL {
		key = url.QueryEscape(key)
	}
	return balanceKeyNames.ReplaceAllLiteralString(s, key)
}

// keyNotToken is p without a balance token that is only its own key
// pasted there: the query is asked as with no token, the key as a Bearer
// the way a chat request sends it, not the key bare in Authorization as
// a new-api access token goes, which a vendor that wants "Bearer <key>"
// refuses (lx_78654 on Discord).
func keyNotToken(p Provider) Provider {
	t := strings.TrimSpace(p.BalanceToken)
	if len(t) > 7 && strings.EqualFold(t[:7], "bearer ") {
		t = strings.TrimSpace(t[7:])
	}
	if t != "" && t == strings.TrimSpace(p.Key) {
		p.BalanceToken = ""
	}
	return p
}

var keyBalanceCache struct {
	sync.Mutex
	at   time.Time
	data []SubscriptionQuota
}

// ForgetBalances has the next KeyBalances ask again, after a provider's
// key or balance token changed.
func ForgetBalances() {
	keyBalanceCache.Lock()
	keyBalanceCache.data = nil
	keyBalanceCache.Unlock()
	// nor is a key's allowance as last read, which may be another key's
	forgetKeyAllowances()
}

// KeyBalances is the balance of every provider magpie can ask one of, the
// key in use and each other key it has on — or its account's, once, when
// it has a token for that — as cards beside the subscriptions' allowances.
// What was asked less than a minute ago is not asked again, unless the
// providers were saved since (ForgetBalances).
func KeyBalances(ctx context.Context) []SubscriptionQuota {
	c := &keyBalanceCache
	_, again := refreshing(ctx) // one card read again (RefreshUsage)
	c.Lock()
	// with allowances read only when asked, the cards stand as they were
	// last read till the user asks (#1518)
	if !again && c.data != nil && (time.Since(c.at) < time.Minute || servedKept(ctx)) {
		defer c.Unlock()
		return c.data
	}
	kept := c.data
	c.Unlock()
	ctx, seq := quotaReading(ctx)
	type job struct {
		p    Provider
		user string
		// own: the key's balance typed by hand, with nothing to ask
		own bool
		// account: asked with the key's own account token, at the
		// panel's account query (keyAccountQuery)
		account bool
	}
	var jobs []job
	for _, p := range All() {
		if p.Hidden || p.Off || p.Account != nil || p.Key == "" {
			continue
		}
		src, ok := balanceSourceOf(p)
		zen := !ok && openCodeZen(p)
		if !ok && !clineKeyCard(p) && !zen && !probesBalance(p) && !hasQuotaGroups(p) && !fireworksBalanceKey(p) {
			// A key with a balance the user typed has a card of its own.
			if p.TakesOwnBalance() {
				for _, k := range ownBalanceKeys(p) {
					jobs = append(jobs, job{k.p, k.user, true, false})
				}
				continue
			}
			// A secondary key may have a balance source even when the first
			// key is on a plan, as with MiniMax China.
			ok = slices.ContainsFunc(p.Keys, func(k KeyAccount) bool {
				if k.Off || k.Key == "" || k.Key == p.Key {
					return false
				}
				q := p.atKeyPlan(k.Plan)
				q.Key = k.Key
				return hasBalanceSource(q)
			})
			if !ok {
				continue
			}
		}
		if !zen && hasKeyBalanceAuth(p) {
			// keys of more than one account, each asked with its own
			// account's token, or the provider's (key_balance_auth.go)
			for _, k := range keyBalanceAuthJobs(p, ok) {
				jobs = append(jobs, job{p: k.p, user: k.user, account: k.account})
			}
			continue
		}
		others := 0
		if src.token != "" || zen {
			// the account's balance is the same whichever key asks
			jobs = append(jobs, job{p, "", false, false})
			continue
		}
		for _, k := range p.Keys {
			if !k.Off && k.Key != "" && k.Key != p.Key {
				others++
			}
		}
		// a key on a plan with no balance query of its own (a GLM Coding
		// Plan's, whose windows are its card) has no balance card; a
		// provider read some other way (ClinePass) keeps its card
		keyCard := func(q Provider) bool { return !ok || hasBalanceSource(q) }
		if others == 0 {
			if keyCard(p.atKeyPlan(p.KeyPlan)) {
				jobs = append(jobs, job{p, "", false, false})
			}
			continue
		}
		first := KeyShown(p.KeyName, p.Key)
		// each key asked at its own plan's host (KeyAccount.Plan):
		// SiliconFlow's China key and its international one
		if q := p.atKeyPlan(p.KeyPlan); keyCard(q) {
			jobs = append(jobs, job{q, first, false, false})
		}
		for _, k := range p.Keys {
			if k.Off || k.Key == "" || k.Key == p.Key {
				continue
			}
			q := p.atKeyPlan(k.Plan)
			q.Key = k.Key
			if !keyCard(q) {
				continue
			}
			jobs = append(jobs, job{q, KeyShown(k.Name, k.Key), false, false})
		}
	}
	jobs = slices.DeleteFunc(jobs, func(j job) bool {
		return !wantsCard(ctx, j.p.ID, j.user) && !sharesAskedCard(ctx, kept, j.p.ID, j.user)
	})
	out := make([]SubscriptionQuota, len(jobs))
	var wg sync.WaitGroup
	var slots keySlots
	for i, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer slots.take(ctx, j.p.ID)()
			if j.own {
				out[i], _ = ownBalanceCard(j.p, j.p.Key, j.user)
				return
			}
			q := SubscriptionQuota{Provider: j.p.ID, Name: j.p.Name, Icon: j.p.Icon, User: j.user, Windows: []QuotaWindow{}}
			if clineKeyCard(j.p) {
				// ClinePass's limits beside the credits (cline_usage.go)
				if ws, amount, err := clineKeyUsage(ctx, j.p); err != nil {
					// a balance read beside limits that weren't is kept
					q.Error, q.Balance = err.Error(), amount
				} else {
					q.Windows = append(q.Windows, ws...)
					q.Balance = amount
					now := time.Now()
					q.ReadAt = &now
					// what routing goes by, read just now (KeyAllowance)
					noteKeyAllowance(j.p, ws, now)
				}
				out[i] = keepReading(ctx, q, keyTag("balance", j.p.Key))
				return
			}
			if j.account {
				j.p = keyAccountQuery(ctx, j.p)
			}
			var seen balanceSeen
			amount, parts, split, ws, wide, _, err := balanceReadSeen(ctx, j.p, &seen)
			if seen.plan != nil {
				// a sub2api key's subscription: its name and end in the
				// card's head, as a plan card has them
				q.Plan, q.Until = seen.plan.name, seen.plan.until
			}
			if errors.Is(err, errNoBalance) {
				// a reply with no balance for this key, or a relay where
				// none was found: the balance typed for it, else no card
				if j.p.TakesOwnBalance() {
					out[i], _ = ownBalanceCard(j.p, j.p.Key, j.user)
				}
				return
			}
			if errors.Is(err, errOpenCodeNoBalance) {
				// nothing to read or keep: where the balance is shown
				q.Error, q.SeeAt = err.Error(), OpenCodeConsole
				out[i] = q
				return
			}
			var gone siliconFlowRetired
			if errors.As(err, &gone) {
				// the same: a balance read before the query went is stale
				q.Error, q.SeeAt = err.Error(), gone.console
				out[i] = q
				return
			}
			if err != nil {
				q.Error = err.Error()
			} else {
				q.Balance = amount
				q.BalanceParts = cardParts(parts)
				q.BalanceSplit = split
				q.Windows = append(q.Windows, ws...)
				q.whose = balanceWhose(seen, wide)
				now := time.Now()
				q.ReadAt = &now
				// what routing goes by, read just now rather than in a minute,
				// for a key routing weighs by its balance: one weighed by its
				// plan (a Step Plan key) keeps the plan's windows
				// its own card just read, never this card's none
				// (nor an OpenRouter key's free models' requests a day, read
				// beside its credits: none told here may be a read that
				// failed, so what routing knows stands)
				if !keyWindowsOfPlan(j.p) && (len(ws) > 0 || !openRouterFreeKey(j.p)) {
					noteKeyAllowance(j.p, ws, now)
				}
			}
			// the vendor failing a while shows the balance last read
			out[i] = keepReading(ctx, q, keyTag("balance", j.p.Key))
		}()
	}
	wg.Wait()
	for i, j := range jobs {
		if j.user != "" && out[i].Provider != "" {
			out[i].Key = keyID(j.p.Key) // the key the card names (SubscriptionQuota.Key)
		}
	}
	out = slices.DeleteFunc(out, func(q SubscriptionQuota) bool { return q.Provider == "" })
	if ctx.Err() == nil && !leftUnread(ctx) { // that one read nothing
		// each balance kept, and drawn over time with its runs-out, on
		// the cards themselves (an estimate is neither: noteBalanceHistory)
		noteBalanceHistory(out, time.Now())
		// each card's windows over time, as an account's are: a quota
		// group's, ClinePass's limits, a sub2api key's (leon38998 on
		// Discord: a ClinePass card had no Left over time)
		noteQuotaHistory(out, time.Now())
		// the history of the cards read now and of those kept, a partial
		// read (one card's refresh) keeping the others
		h := sharedBalanceHist(slices.Concat(kept, out))
		c.Lock()
		// the keys that read one account's balance, told apart afresh
		// over every card (balance_shared.go)
		c.data = shareBalances(cacheCards(c.data, out, seq, again), h)
		if !again {
			c.at, out = time.Now(), c.data
		} else {
			for i := range out {
				for _, k := range c.data {
					if sameCard(k, out[i]) {
						out[i].SharedBalance, out[i].MaybeShared = k.SharedBalance, k.MaybeShared
					}
				}
			}
		}
		c.Unlock()
	}
	return out
}

// hasBalanceSource says magpie knows where p's balance is asked.
func hasBalanceSource(p Provider) bool {
	_, ok := balanceSourceOf(p)
	return ok
}

// cardParts are the amounts a balance's card shows each apart, the
// percent a meter: several, or one asked as a percent; nil for one amount
// alone, the figure as it always was.
func cardParts(parts []BalancePart) []BalancePart {
	if len(parts) > 1 || len(parts) == 1 && parts[0].Percent != nil {
		return parts
	}
	return nil
}

// balanceAuthorization is a balance token as its Authorization header: a
// new-api access token goes as it is, a JWT (a sub2api panel's login token)
// as a bearer, as does anything pasted with its scheme already in front.
func balanceAuthorization(token string) string {
	if strings.Contains(token, " ") {
		return token
	}
	if strings.HasPrefix(token, "eyJ") && strings.Count(token, ".") == 2 {
		return "Bearer " + token
	}
	return token
}
