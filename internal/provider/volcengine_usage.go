package provider

// Volcengine Ark's Coding Plan and Agent Plan (#1427, yayoinoyume) have
// 5-hour, weekly and monthly windows, which Ark tells only to the
// account's control plane: GetCodingPlanUsage and GetAFPUsage on
// open.volcengineapi.com, signed with the account's AccessKey ID and
// Secret (AccessKeyID, SecretAccessKey), never to the plan's inference
// key. The plan a provider is on is its endpoint's: /api/coding is the
// Coding Plan's, /api/plan the Agent Plan's; pay-as-you-go (/api/v3) has
// no windows and no card.
//
// The request is signed as Volcengine's own SDK signs it
// (volc-sdk-golang base/sign.go GetSignRequest, the signer of
// volcengine-go-sdk's volcenginequery): HMAC-SHA256 over the canonical
// request with the signed headers sorted, the scope
// date/region/ark/request, and a key derived from the bare Secret.
// TestVolcSignMatchesSDK pins a signature that SDK made.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
)

const (
	volcOpenAPIHost   = "open.volcengineapi.com"
	volcAPIVersion    = "2024-01-01"
	volcDefaultRegion = "cn-beijing"
	volcService       = "ark"
	volcContentType   = "application/json"
	volcAKSKHint      = "check the AccessKey ID and Secret in the provider's editor, and that the access key may query Ark (IAM)"
)

// TakesVolcAccessKey says p is on Volcengine Ark (ark.<region>.volces.com),
// whose editor then asks for the account's AccessKey ID and Secret.
func TakesVolcAccessKey(p Provider) bool { return arkHosted(&p) }

func arkHosted(p *Provider) bool {
	if p.Account != nil {
		return false
	}
	for _, base := range []string{p.Chat, p.Responses, p.Anthropic} {
		if h := hostOf(base); strings.HasPrefix(h, "ark.") && strings.HasSuffix(h, ".volces.com") {
			return true
		}
	}
	return false
}

// volcPlanOf is the plan p's endpoint is on: the action that tells its
// windows, the plan's name and the region it is in; ok false for
// pay-as-you-go or another vendor.
func volcPlanOf(p *Provider) (action, plan, region string, ok bool) {
	if !arkHosted(p) {
		return "", "", "", false
	}
	for _, base := range []string{p.Chat, p.Anthropic, p.Responses} {
		u, err := url.Parse(base)
		if err != nil || !strings.HasSuffix(strings.ToLower(u.Host), ".volces.com") {
			continue
		}
		switch path := strings.TrimSuffix(u.Path, "/") + "/"; {
		case strings.HasPrefix(path, "/api/coding/"):
			return "GetCodingPlanUsage", "Coding Plan", volcRegion(u.Host), true
		case strings.HasPrefix(path, "/api/plan/"):
			return "GetAFPUsage", "Agent Plan", volcRegion(u.Host), true
		}
	}
	return "", "", "", false
}

// volcRegion is the region of an Ark host: ark.cn-beijing.volces.com is
// cn-beijing; cn-beijing when it names none.
func volcRegion(host string) string {
	labels := strings.Split(strings.ToLower(host), ".")
	if len(labels) == 4 && labels[0] == "ark" && labels[1] != "" {
		return labels[1]
	}
	return volcDefaultRegion
}

// volcPlanQuotas is a card for each Volcengine Ark plan a provider in use
// is on and has the account's AccessKey ID and Secret for: one for each
// access key and plan, named for the first such provider. A provider
// whose keys are of several accounts, keys carrying their own account's
// access key (KeyAccessKeys, HeavenZhi on X), has a card for each, named
// for its first key as a key's balance card is; one whose keys all go by
// one access key has the one card it always had. A plan no provider on
// it has the access key for is a card that says so (accessKeyCard,
// #1821): it was left out with nothing said.
func volcPlanQuotas(ctx context.Context) []SubscriptionQuota {
	type job struct {
		p                      Provider
		action, plan, region   string
		user, tag              string
		arkProfile, arkProduct string
		seat                   *volcSeatRead // the account's team seat, for an Agent Plan
	}
	seen := map[string]bool{}
	var jobs []job
	keyed := map[string]bool{}     // the plans a provider has the access key (or arkcli) for
	keyedKeys := map[string]bool{} // action + "\x00" + key already covered by an AK/SK provider
	var keyless []job
	var arkCfg *volcArkCLIConfig
	arkCfgRead, arkPathRead := false, false
	arkPath := ""
	discoverArkCLI := !settings.AccountDiscoveryOff()
	seats := map[string]*volcSeatRead{} // by access key and region
	seatOf := func(ak, sk, region string) *volcSeatRead {
		k := ak + " " + region
		if sr, ok := seats[k]; ok {
			return sr
		}
		var sr *volcSeatRead
		if s, err := volcSeatOf(ctx, ak, sk, region, time.Now()); err != nil {
			sr = &volcSeatRead{err: err}
		} else {
			sr = &volcSeatRead{seat: s}
		}
		seats[k] = sr
		return sr
	}
	for _, p := range planViews(All()) {
		if p.Hidden || p.Off {
			continue
		}
		action, plan, region, ok := volcPlanOf(&p)
		if !ok {
			continue
		}
		accounts := volcAccounts(p)
		if len(accounts) == 0 {
			// a custom provider is asked for none (AsksAccessKey)
			if AsksAccessKey(p) == "" {
				continue
			}
			j := job{p: p, action: action, plan: plan, region: region}
			if discoverArkCLI {
				if !arkPathRead {
					arkPath, arkPathRead = proc.FindTool("arkcli"), true
				}
				if arkPath != "" {
					if !arkCfgRead {
						arkCfg, _ = readVolcArkCLIConfig()
						arkCfgRead = true
					}
					if profile, product, yes := arkCfg.matchProvider(p, action, region); yes {
						j.arkProfile, j.arkProduct = profile, product
					}
				}
			}
			keyless = append(keyless, j)
			continue
		}
		keyed[action] = true
		for _, k := range p.KeysOn() {
			if k.Key != "" {
				keyedKeys[action+"\x00"+k.Key] = true
			}
		}
		for _, a := range accounts {
			user := ""
			if len(accounts) > 1 {
				user = a.name
			}
			card := a.p.AccessKeyID + " " + action
			var sr *volcSeatRead
			tag := keyTag("volc "+action, a.p.AccessKeyID)
			if action == "GetAFPUsage" {
				// one account can hold an individual plan and a team seat:
				// the seat is bound to one API key (GetSeatInfo's ApiKey),
				// and its card is not the individual plan's. An Agent
				// Plan's card is kept by its API key, so a key never reads
				// back another's
				sr = seatOf(a.p.AccessKeyID, a.p.SecretAccessKey, region)
				tag = keyTag("volc "+action+" key", a.p.Key)
				switch {
				case sr.err != nil:
					// the seat was not read: which card this key's is
					// isn't known, so it is not merged with another key's
					card = "unknown " + a.p.AccessKeyID + " " + a.p.Key
				case sr.seat.forKey(a.p.Key):
					card = "seat " + sr.seat.ID
				default:
					card = "personal " + a.p.AccessKeyID
				}
			}
			if seen[card] || !wantsCard(ctx, p.ID, user) {
				continue
			}
			seen[card] = true
			jobs = append(jobs, job{p: a.p, action: action, plan: plan, region: region, user: user, seat: sr, tag: tag})
		}
	}
	var missing []SubscriptionQuota
	// Prefer a real arkcli reading over the missing-access-key notice even
	// when another keyless provider of the same plan came first.
	for pass := 0; pass < 2; pass++ {
		for _, j := range keyless {
			if (pass == 0) != (j.arkProfile != "") {
				continue
			}
			if j.arkProfile != "" {
				// Skip an arkcli profile only when every active key of this
				// provider is already covered by an AK/SK provider for the
				// same plan; a distinct account without AK/SK keeps its own card.
				covered := true
				for _, k := range j.p.KeysOn() {
					if k.Key != "" && !keyedKeys[j.action+"\x00"+k.Key] {
						covered = false
						break
					}
				}
				dedupe := "arkcli " + j.action + " " + j.arkProfile
				if covered || seen[dedupe] || !wantsCard(ctx, j.p.ID, "") {
					continue
				}
				seen[dedupe] = true
				keyed[j.action] = true
				j.tag = keyTag("volc arkcli "+j.action, j.arkProfile)
				jobs = append(jobs, j)
				continue
			}
			dedupe := "none " + j.action
			if keyed[j.action] || seen[dedupe] || !wantsCard(ctx, j.p.ID, "") {
				continue
			}
			seen[dedupe] = true
			missing = append(missing, accessKeyCard(j.p, j.plan))
		}
	}
	out := make([]SubscriptionQuota, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if j.arkProfile != "" {
				out[i] = volcArkCLIQuota(ctx, j.p, j.plan, arkPath, j.arkProfile, j.arkProduct)
			} else {
				out[i] = volcPlanQuotaSeat(j.p.Via(ctx), j.p, j.action, j.plan, j.region, j.seat)
				if out[i].Error == "" {
					// what routing goes by, read just now (KeyAllowance)
					noteKeyAllowance(j.p, out[i].Windows, time.Now())
				}
			}
			out[i].User = j.user
			// a failed read shows what was last read, as a key's plan does
			out[i] = keepReading(ctx, out[i], j.tag)
			if j.user != "" {
				out[i].Key = keyID(j.p.Key) // the account's first key, which names it
			}
		}()
	}
	wg.Wait()
	return append(out, missing...)
}

// volcAccount is one account among a provider's keys: the provider at
// the first key of it, with the access key it is read with, and the name
// its card goes by when there are several.
type volcAccount struct {
	p    Provider
	name string
}

// volcAccounts is the accounts p's keys in use are of, first to last: a
// key with its own access key (KeyAccessKeys) is that account's, a key
// without one the provider's access key's. Keys of one access key are one
// account, read once — except that a team seat is bound to one key, so a
// key of its own is kept apart until volcPlanQuotas reads the seat. None
// when no key has an access key to be read with.
func volcAccounts(p Provider) []volcAccount {
	if p.Key == "" || len(p.KeyAccessKeys) == 0 {
		if p.AccessKeyID == "" || p.SecretAccessKey == "" {
			return nil
		}
		return []volcAccount{{p: p}}
	}
	var out []volcAccount
	at := map[string]bool{}
	for _, k := range p.KeysOn() {
		q := p
		q.setFirst(k)
		q = withKeyAccessKey(q)
		if q.AccessKeyID == "" || q.SecretAccessKey == "" || at[q.AccessKeyID+" "+q.Key] {
			continue
		}
		at[q.AccessKeyID+" "+q.Key] = true
		out = append(out, volcAccount{q, KeyShown(k.Name, k.Key)})
	}
	return out
}

// volcPlanQuota is p's plan as a card, read with its access key.
func volcPlanQuota(ctx context.Context, p Provider, action, plan, region string) SubscriptionQuota {
	return volcPlanQuotaSeat(ctx, p, action, plan, region, nil)
}

// volcPlanQuotaSeat is volcPlanQuota with the account's team seat, when it
// was read already; nil reads it here.
func volcPlanQuotaSeat(ctx context.Context, p Provider, action, plan, region string, sr *volcSeatRead) SubscriptionQuota {
	q := SubscriptionQuota{Provider: p.ID, Name: p.Name, Icon: p.Icon, Plan: plan, Windows: []QuotaWindow{}}
	now := time.Now()
	var raw []byte
	var ws []QuotaWindow
	var err error
	if action == "GetAFPUsage" {
		if sr == nil {
			if s, serr := volcSeatOf(ctx, p.AccessKeyID, p.SecretAccessKey, region, now); serr != nil {
				sr = &volcSeatRead{err: serr}
			} else {
				sr = &volcSeatRead{seat: s}
			}
		}
		var tier string
		ws, tier, raw, err = volcAgentPlanWindows(ctx, p.AccessKeyID, p.SecretAccessKey, region, p.Key, sr, now)
		if tier != "" {
			q.Plan = plan + " " + tier
		}
	} else {
		raw, err = volcOpenAPICall(ctx, p.AccessKeyID, p.SecretAccessKey, region, action, now)
		if err == nil {
			ws = volcReadCodingPlan(volcResult(raw))
		}
	}
	if err != nil {
		q.Error = err.Error()
		return q
	}
	if len(ws) == 0 {
		q.Error = fmt.Sprintf("this Volcengine account has no %s, or Ark answered %s in a form magpie doesn't know: %s", plan, action, volcHead(raw))
		return q
	}
	q.Windows = ws
	return q
}

// volcResult is a control-plane reply's Result, or nil.
func volcResult(raw []byte) json.RawMessage {
	var env struct {
		Result json.RawMessage `json:"Result"`
	}
	_ = json.Unmarshal(raw, &env)
	return env.Result
}

// volcAgentPlanWindows reads an Agent Plan's windows. A team plan's
// allowance belongs to its seat (agent_plan_enterprise): Ark refuses
// GetAFPUsage there with AccessDenied, and answers GetSeatInfo with the
// seat the access key is bound to, then GetAgentPlanSeatAFPUsage with
// that seat's windows. A plan without a seat (individual) is read with
// GetAFPUsage, as before.
//
// An account can hold both (an individual plan and a team seat on one
// access key): the seat is bound to one API key (GetSeatInfo's ApiKey),
// so a provider whose key is not that one reads the individual plan, and
// one whose key is reads the seat. A seat naming no key goes by the seat.
func volcAgentPlanWindows(ctx context.Context, ak, sk, region, planKey string, sr *volcSeatRead, now time.Time) (ws []QuotaWindow, tier string, raw []byte, err error) {
	if sr == nil {
		if s, serr := volcSeatOf(ctx, ak, sk, region, now); serr != nil {
			sr = &volcSeatRead{err: serr}
		} else {
			sr = &volcSeatRead{seat: s}
		}
	}
	if sr.err != nil {
		// which plan the key is on was not read: neither the seat's nor
		// the account's individual plan is known to be this key's
		return nil, "", nil, sr.err
	}
	if sr.seat.ID != "" && sr.seat.forKey(planKey) {
		// the key is the seat's: its plan is the seat, never the account's
		// individual plan (GetAFPUsage may answer with that one)
		seatWS, seatRaw, serr := volcSeatAFPUsage(ctx, ak, sk, region, sr.seat.ID, now)
		if serr == nil && len(seatWS) > 0 {
			return seatWS, sr.seat.Tier, seatRaw, nil
		}
		if serr == nil {
			serr = fmt.Errorf("Volcengine GetAgentPlanSeatAFPUsage: %s", volcHead(seatRaw))
		}
		return nil, "", seatRaw, serr
	}
	raw, err = volcOpenAPICall(ctx, ak, sk, region, "GetAFPUsage", now)
	if err == nil {
		if ws, tier = volcReadAFP(volcResult(raw)); len(ws) > 0 {
			return ws, tier, raw, nil
		}
	}
	return nil, "", raw, err
}

// volcSeatRead is what reading an account's team seat gave: the seat
// (zero when the account has none), or why it could not be read.
type volcSeatRead struct {
	seat volcSeat
	err  error
}

// volcSeat is an Agent Plan team seat an access key is bound to: its ID,
// its plan's tier (BizInfo / PlanType) and the API key it is bound to.
type volcSeat struct {
	ID     string
	Tier   string
	ApiKey string
}

// forKey says the seat is the plan of the provider's API key: a seat that
// names no key goes by the seat, one that names another key is that key's
// and this one reads the individual plan.
func (s volcSeat) forKey(key string) bool {
	return s.ID != "" && (s.ApiKey == "" || key == "" || s.ApiKey == key)
}

// volcSeatOf reads the Agent Plan team seat the access key is bound to;
// the zero volcSeat when the account has none, or when Ark refuses to say
// (an access key allowed to read its usage and no more): its plan is then
// read with GetAFPUsage alone, as every plan was before seats were read.
func volcSeatOf(ctx context.Context, ak, sk, region string, now time.Time) (volcSeat, error) {
	body := []byte(`{"ProjectName":"default","Scene":"agent_plan_enterprise"}`)
	raw, err := volcOpenAPICallBody(ctx, ak, sk, region, "GetSeatInfo", body, now)
	if volcRefused(err) {
		return volcSeat{}, nil
	}
	if err != nil {
		return volcSeat{}, err
	}
	var r struct {
		SeatID  string `json:"SeatID"`
		BizInfo string `json:"BizInfo"`
		ApiKey  string `json:"ApiKey"`
	}
	if json.Unmarshal(volcResult(raw), &r) != nil {
		// not quoted: the reply holds the seat's API key
		return volcSeat{}, errors.New("Volcengine GetSeatInfo: an answer in a form magpie doesn't know")
	}
	return volcSeat{
		ID:     strings.TrimSpace(r.SeatID),
		Tier:   strings.TrimSpace(r.BizInfo),
		ApiKey: strings.TrimSpace(r.ApiKey),
	}, nil
}

// volcSeatAFPUsage reads the windows of one seat:
//
//	{"SeatAFPUsages":[{"SeatID":"seat-…","PlanType":"large",
//	  "AFPFiveHour":{"Quota":50000,"Used":269.16,…},
//	  "AFPDaily":{…},"AFPWeekly":{…},"AFPMonthly":{…}}]}
func volcSeatAFPUsage(ctx context.Context, ak, sk, region, seat string, now time.Time) ([]QuotaWindow, []byte, error) {
	body, err := json.Marshal(struct {
		SeatIDs []string `json:"SeatIDs"`
	}{SeatIDs: []string{seat}})
	if err != nil {
		return nil, nil, err
	}
	raw, err := volcOpenAPICallBody(ctx, ak, sk, region, "GetAgentPlanSeatAFPUsage", body, now)
	if err != nil {
		return nil, raw, err
	}
	ws, _ := volcReadSeatAFP(volcResult(raw))
	return ws, raw, nil
}

// volcHead is the head of a reply, for a card to say what was answered,
// its secrets taken out (QuotedReply).
func volcHead(raw []byte) string {
	s := strings.TrimSpace(QuotedReply(raw))
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

// volcSign is the Authorization header of a POST to the control plane's
// "/" with query and body, at now, as volc-sdk-golang's GetSignRequest
// makes it for the headers volcOpenAPICall sends: Content-Type, Host,
// X-Content-Sha256 and X-Date, signed in that (sorted) order.
func volcSign(ak, sk, region string, query url.Values, body []byte, now time.Time) (auth, xDate, contentSHA string) {
	xDate = now.UTC().Format("20060102T150405Z")
	date := xDate[:8]
	contentSHA = volcHex(body)
	const signed = "content-type;host;x-content-sha256;x-date"
	canonical := strings.Join([]string{
		http.MethodPost,
		"/",
		volcQuery(query),
		"content-type:" + volcContentType + "\n" +
			"host:" + volcOpenAPIHost + "\n" +
			"x-content-sha256:" + contentSHA + "\n" +
			"x-date:" + xDate + "\n",
		signed,
		contentSHA,
	}, "\n")
	scope := date + "/" + region + "/" + volcService + "/request"
	toSign := strings.Join([]string{"HMAC-SHA256", xDate, scope, volcHex([]byte(canonical))}, "\n")
	key := volcMAC([]byte(sk), date)
	for _, s := range []string{region, volcService, "request"} {
		key = volcMAC(key, s)
	}
	sig := hex.EncodeToString(volcMAC(key, toSign))
	return "HMAC-SHA256 Credential=" + ak + "/" + scope + ", SignedHeaders=" + signed + ", Signature=" + sig, xDate, contentSHA
}

// volcQuery is a query as the SDK signs and sends it: sorted by key,
// percent-encoded, a space as %20 (its normquery).
func volcQuery(v url.Values) string {
	return strings.ReplaceAll(v.Encode(), "+", "%20")
}

func volcMAC(key []byte, s string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(s))
	return m.Sum(nil)
}

func volcHex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// volcOpenAPICall asks the control plane's action, signed with the access
// key ak and its Secret sk, and gives the reply's body. The access key is
// sent nowhere but open.volcengineapi.com.
func volcOpenAPICall(ctx context.Context, ak, sk, region, action string, now time.Time) ([]byte, error) {
	return volcOpenAPICallBody(ctx, ak, sk, region, action, []byte("{}"), now)
}

// volcOpenAPICallBody is volcOpenAPICall with the action's request body
// (GetSeatInfo, GetAgentPlanSeatAFPUsage take parameters).
func volcOpenAPICallBody(ctx context.Context, ak, sk, region, action string, body []byte, now time.Time) ([]byte, error) {
	query := url.Values{"Action": {action}, "Version": {volcAPIVersion}}
	auth, xDate, contentSHA := volcSign(ak, sk, region, query, body, now)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+volcOpenAPIHost+"/?"+volcQuery(query), strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", volcContentType)
	req.Header.Set("X-Date", xDate)
	req.Header.Set("X-Content-Sha256", contentSHA)
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	res, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var env struct {
		ResponseMetadata struct {
			Error *struct{ Code, Message string } `json:"Error"`
		} `json:"ResponseMetadata"`
	}
	_ = json.Unmarshal(raw, &env)
	if e := env.ResponseMetadata.Error; e != nil && (e.Code != "" || e.Message != "") {
		msg := fmt.Sprintf("Volcengine %s: %s %s", action, e.Code, e.Message)
		if res.StatusCode >= 300 {
			// the HTTP status, so a passing failure (5xx) reads as one
			// (keepLast)
			msg += " (" + res.Status + ")"
		}
		if volcRefusesKey(e.Code) || res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
			msg += "; " + volcAKSKHint
		}
		return nil, &volcAPIError{status: res.StatusCode, code: e.Code, msg: msg}
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return nil, &volcAPIError{status: res.StatusCode, msg: fmt.Sprintf("Volcengine %s: %s; %s", action, res.Status, volcAKSKHint)}
	case res.StatusCode >= 300:
		return nil, &volcAPIError{status: res.StatusCode, msg: fmt.Sprintf("Volcengine %s: %s: %s", action, res.Status, volcHead(raw))}
	}
	return raw, nil
}

// volcAPIError is a control-plane call Ark answered with an error.
type volcAPIError struct {
	status int
	code   string // ResponseMetadata.Error.Code, empty without one
	msg    string
}

func (e *volcAPIError) Error() string { return e.msg }

// volcRefused says err is Ark refusing the call itself (AccessDenied, an
// action the account has no use for), which it will answer the next time
// too: not a failure that passes (5xx, 429, no answer).
func volcRefused(err error) bool {
	var e *volcAPIError
	if !errors.As(err, &e) || e.status == http.StatusTooManyRequests || e.status == http.StatusRequestTimeout {
		return false
	}
	return e.status >= 400 && e.status < 500 || e.status < 300 && volcRefusesKey(e.code)
}

// volcRefusesKey says a control-plane error code is about the access key
// or its rights (InvalidAccessKey, SignatureDoesNotMatch, AccessDenied…),
// not the plan.
func volcRefusesKey(code string) bool {
	c := strings.ToLower(code)
	for _, w := range []string{"accesskey", "signature", "accessdenied", "unauthorized", "forbidden", "credential", "authfailure"} {
		if strings.Contains(c, w) {
			return true
		}
	}
	return false
}

// volcReadCodingPlan reads GetCodingPlanUsage's Result:
//
//	{"QuotaUsage":[{"Level":"session","Percent":10.5,"ResetTimestamp":1758100000},
//	  {"Level":"weekly",…},{"Level":"monthly",…}]}
//
// Percent is the share used; ResetTimestamp is in seconds.
func volcReadCodingPlan(result json.RawMessage) []QuotaWindow {
	var r struct {
		QuotaUsage []struct {
			Level          string `json:"Level"`
			Percent        any    `json:"Percent"`
			ResetTimestamp any    `json:"ResetTimestamp"`
		} `json:"QuotaUsage"`
	}
	if json.Unmarshal(result, &r) != nil {
		return nil
	}
	var out []QuotaWindow
	for _, u := range r.QuotaUsage {
		w, ok := volcWindow(u.Level)
		if !ok {
			continue
		}
		used, ok := volcNum(u.Percent)
		if !ok {
			continue
		}
		w.Used, w.ResetsAt = used, volcTime(u.ResetTimestamp)
		out = append(out, w)
	}
	return out
}

// volcReadAFP reads GetAFPUsage's Result: AFPFiveHour, AFPWeekly and
// AFPMonthly (AFPDaily isn't shown by Ark's own console either), each
// with what was used of its quota and when it resets, and the plan's
// Tier. What each bucket carries is from tools built on it, not from a
// reply seen here: Used of Quota (lordqyxz/dsh-ark-quota), Used of Total
// or Percent (arkcli's struct tags, HaydenSmith1121/dsh-ark-plans), and a
// reset in ResetTime or ResetTimestamp, seconds or milliseconds.
func volcReadAFP(result json.RawMessage) ([]QuotaWindow, string) {
	var r struct {
		Tier        string         `json:"Tier"`
		AFPFiveHour *volcAFPBucket `json:"AFPFiveHour"`
		AFPWeekly   *volcAFPBucket `json:"AFPWeekly"`
		AFPMonthly  *volcAFPBucket `json:"AFPMonthly"`
	}
	if json.Unmarshal(result, &r) != nil {
		return nil, ""
	}
	return volcAFPWindows(r.AFPFiveHour, r.AFPWeekly, r.AFPMonthly), strings.TrimSpace(r.Tier)
}

// volcReadSeatAFP reads GetAgentPlanSeatAFPUsage's Result: the same
// buckets under the seat, and the plan's PlanType as its tier.
func volcReadSeatAFP(result json.RawMessage) ([]QuotaWindow, string) {
	var r struct {
		SeatAFPUsages []struct {
			PlanType    string         `json:"PlanType"`
			AFPFiveHour *volcAFPBucket `json:"AFPFiveHour"`
			AFPWeekly   *volcAFPBucket `json:"AFPWeekly"`
			AFPMonthly  *volcAFPBucket `json:"AFPMonthly"`
		} `json:"SeatAFPUsages"`
	}
	if json.Unmarshal(result, &r) != nil || len(r.SeatAFPUsages) == 0 {
		return nil, ""
	}
	s := r.SeatAFPUsages[0]
	return volcAFPWindows(s.AFPFiveHour, s.AFPWeekly, s.AFPMonthly), strings.TrimSpace(s.PlanType)
}

// volcAFPBucket is one AFP window as Ark writes it: what was used of its
// quota, or the share used, and when it resets.
type volcAFPBucket struct {
	Used, Quota, Total, Percent, ResetTime, ResetTimestamp any
}

// volcAFPWindows is the three windows an Agent Plan shows (AFPDaily isn't
// shown by Ark's own console either); a bucket with no quota is not on
// the plan.
func volcAFPWindows(fiveHour, weekly, monthly *volcAFPBucket) []QuotaWindow {
	var out []QuotaWindow
	for _, b := range []struct {
		level string
		b     *volcAFPBucket
	}{{"session", fiveHour}, {"weekly", weekly}, {"monthly", monthly}} {
		if b.b == nil {
			continue
		}
		w, _ := volcWindow(b.level)
		used, ok := volcNum(b.b.Percent)
		if !ok {
			n, nok := volcNum(b.b.Used)
			of, ook := volcNum(b.b.Quota)
			if !ook {
				of, ook = volcNum(b.b.Total)
			}
			if !nok || !ook || of <= 0 {
				continue // no quota: not on this plan
			}
			used = n / of * 100
			w.Amount, w.Limit = n, of
		}
		w.Used = used
		if w.ResetsAt = volcTime(b.b.ResetTime); w.ResetsAt == nil {
			w.ResetsAt = volcTime(b.b.ResetTimestamp)
		}
		out = append(out, w)
	}
	return out
}

// volcWindow is the window a level names, as other plans' are named.
func volcWindow(level string) (QuotaWindow, bool) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "session", "5h":
		return QuotaWindow{Name: "5 hours", Span: 5 * time.Hour}, true
	case "weekly":
		return QuotaWindow{Name: "Weekly", Span: 7 * 24 * time.Hour}, true
	case "monthly":
		return QuotaWindow{Name: "Month", Span: 30 * 24 * time.Hour}, true
	}
	return QuotaWindow{}, false
}

// volcNum is a JSON number, or a string of one.
func volcNum(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, isAmount(x)
	case string:
		return parseAmount(x)
	}
	return 0, false
}

// volcTime is a reset as Ark gives it: epoch seconds (Coding Plan),
// milliseconds (Agent Plan) or RFC 3339; nil for none.
func volcTime(v any) *time.Time {
	if s, ok := v.(string); ok {
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(s)); err == nil {
			return &t
		}
	}
	n, ok := volcNum(v)
	if !ok || n <= 0 {
		return nil
	}
	// 1e11 seconds is the year 5138, 1e11 ms 1973: no reset is on the
	// wrong side of it
	var t time.Time
	if n > 1e11 {
		t = time.UnixMilli(int64(n))
	} else {
		t = time.Unix(int64(n), 0)
	}
	return &t
}
