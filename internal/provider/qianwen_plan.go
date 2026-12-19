package provider

// The Qwen AI platform's Token Plan (platform.qianwenai.com, sk-sp- keys at
// token-plan.maas.qianwenaiapi.com) tells its monthly or weekly window only
// to a sign-in on the platform, never to the plan's key: the console's
// usage API answers the key BailianGateway.Login.NotLogined. magpie signs in
// and reads it as the platform's own client, the QianWen CLI
// (@qianwenai/qianwen-cli, `qianwen auth login` and its Token Plan usage),
// does:
//
//  1. POST t.qianwenai.com/cli/device/code?client_id&code_challenge
//     &code_challenge_method=S256 gives a page for the user to approve the
//     sign-in on, in their own browser, and a token to wait on;
//  2. POST t.qianwenai.com/cli/device/token?client_id&token&code_verifier,
//     every Interval seconds, answers Status authorization_pending until
//     the user approves, then complete with Credentials{AccessToken,
//     ExpireTime, User}. There is no refresh token: when it runs out the
//     user signs in again, as the CLI asks;
//  3. POST cli.qianwenai.com/data/v2/api.json with Bearer the access token
//     and {product: ModelStudioRegional, action: GenerateCLIAccessToken}
//     gives a console token, cliAccessToken;
//  4. POST cs-data.qianwenai.com/cli/api.json?action=BroadScopeAspnGateway
//     &product=sfm_bailian&api=…/tokenplan/personal/api/v2/usage with Bearer
//     that token answers as Alibaba Cloud's console does (aliAskUsage), with
//     consoleSite QIANWENAI: per1MonthPercentage or per1WeekPercentage and
//     their reset times.
//
// The sign-in is kept in qianwen-auth.json beside providers.json, readable
// by the user alone, one per provider, as StepFun's is (stepfun_plan.go),
// and one for each key that has its own (qianwenKeyEntry): keys of two
// accounts in one provider, each read with its own account's sign-in, as
// Baidu Qianfan's are (qianfan_plan.go).
//
// Alibaba Cloud Bailian's Token Plan in Beijing (token-plan.cn-beijing.
// maas.aliyuncs.com) is the same service: one sk-sp- key works at both
// hosts, and Alibaba's support says so (cxzlw on Discord). Its usage is
// read with the same sign-in, when its provider has no AccessKey ID and
// Secret; with them, alibaba_usage.go reads it as before.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/redact"
)

const (
	qianwenAuthHost = "t.qianwenai.com"
	qianwenAPIHost  = "cli.qianwenai.com"
	qianwenDataHost = "cs-data.qianwenai.com"
	// qianwenUA is the User-Agent the platform's own client sends
	qianwenUA       = "qianwen-cli/1.10.0"
	qianwenRegion   = "cn-beijing"
	qianwenPlanHost = "token-plan.maas.qianwenaiapi.com"
	// bailianPlanHost is Alibaba Cloud Bailian's Token Plan in Beijing,
	// the same service under Alibaba Cloud's name
	bailianPlanHost = "token-plan.cn-beijing.maas.aliyuncs.com"
)

// QianwenPlan says p is on the Qwen AI platform's Token Plan, or Alibaba
// Cloud Bailian's in Beijing, whose usage magpie reads with a sign-in to
// the platform.
func QianwenPlan(p Provider) bool {
	if p.Account != nil {
		return false
	}
	for _, base := range []string{p.Chat, p.Anthropic, p.Responses} {
		if h := hostOf(base); h == qianwenPlanHost || h == bailianPlanHost {
			return true
		}
	}
	return false
}

// qianwenOnBailian says p is a QianwenPlan on Alibaba Cloud's host, whose
// usage its AccessKey ID and Secret read too (alibaba_usage.go).
func qianwenOnBailian(p Provider) bool {
	site, ok := aliPlanSite(p)
	return ok && site.region == qianwenRegion
}

// QianwenOnBailian says p is a QianwenPlan on Alibaba Cloud's host: the
// GUI says why Bailian's plan asks for a Qwen AI platform sign-in.
func QianwenOnBailian(p Provider) bool { return qianwenOnBailian(p) }

// QianwenByAccessKey says p's usage is read with its account's access key
// (aliPlanQuotas), not a sign-in to the platform.
func QianwenByAccessKey(p Provider) bool {
	return qianwenOnBailian(p) && p.AccessKeyID != "" && p.SecretAccessKey != ""
}

// qianwenSession is a sign-in on the platform.
type qianwenSession struct {
	Access string `json:"access"`
	// Expires is when the platform said the access token runs out; zero
	// when it said nothing magpie could read. It is never taken as signed
	// out: the platform still takes the token hours past it (#5829), so
	// only its refusal ends a sign-in.
	Expires  time.Time `json:"expires,omitzero"`
	Email    string    `json:"email,omitempty"`
	User     string    `json:"user,omitempty"`
	ClientID string    `json:"clientId,omitempty"`
}

var qianwenMu sync.Mutex

func qianwenPath() string { return filepath.Join(filepath.Dir(Path()), "qianwen-auth.json") }

// loadQianwen is every provider's sign-in, by provider id; the caller holds
// qianwenMu. A file that doesn't parse is no sign-in, and is left as it
// is (saveQianwen keeps it aside before a sign-in writes over it).
func loadQianwen() map[string]qianwenSession {
	out := map[string]qianwenSession{}
	b, err := os.ReadFile(qianwenPath())
	if err != nil {
		return out
	}
	if json.Unmarshal(b, &out) != nil {
		return map[string]qianwenSession{}
	}
	return out
}

func saveQianwen(all map[string]qianwenSession) error {
	defer filememo.Forget() // read again, where a request holds it
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(qianwenPath()), 0o700); err != nil {
		return err
	}
	if err := lastgood.KeepUnparsed(qianwenPath(), lastgood.Into[map[string]qianwenSession]); err != nil {
		return err
	}
	return writeFileAtomic(qianwenPath(), b)
}

// QianwenSignedIn reports whether magpie has a sign-in kept under entry
// (a provider's id, or QianwenKeyEntry's for a key's own), reading the
// file once until it changes: a provider list asks it on every poll.
func QianwenSignedIn(entry string) bool {
	s, ok := qianwenSignIn(entry)
	return ok && s.Access != ""
}

// QianwenAccount is who the sign-in kept under entry is, as the platform
// named them: an email, or "" when it gave none.
func QianwenAccount(entry string) string {
	s, _ := qianwenSignIn(entry)
	return s.Email
}

func qianwenSignIn(entry string) (qianwenSession, bool) {
	s, ok := qianwenSignIns()[entry]
	return s, ok
}

// qianwenSignIns is every sign-in kept, by entry; nil when the file can't
// be read.
func qianwenSignIns() map[string]qianwenSession {
	all, err := filememo.Read("qianwen-auth", qianwenPath(), func(b []byte) (map[string]qianwenSession, error) {
		m := map[string]qianwenSession{}
		return m, json.Unmarshal(b, &m)
	})
	if err != nil {
		return nil
	}
	return all
}

// qianwenKeyEntry is where the sign-in of the account key ref (a key's
// id) belongs to is kept: beside the provider's, under its id and the
// key's. A provider id has no "#" (Slug).
func qianwenKeyEntry(id, ref string) string { return id + "#" + strings.ToLower(ref) }

// QianwenKeyEntry is the entry a sign-in for the provider's key ref (its
// id, or a unique start of it) is kept under, for the GUI to sign it in
// and out.
func QianwenKeyEntry(id, ref string) (string, error) {
	p, err := Find(id)
	if err != nil {
		return "", err
	}
	r, ok := p.accountRef(ref)
	if !ok {
		return "", fmt.Errorf("%s has no key %q", p.Name, ref)
	}
	return qianwenKeyEntry(p.ID, r), nil
}

// qianwenOwns reports whether entry is the provider id's sign-in or one
// of its keys'.
func qianwenOwns(id, entry string) bool {
	rest, ok := strings.CutPrefix(entry, id)
	return ok && (rest == "" || rest[0] == '#')
}

// qianwenSame says two sign-ins are one account: the platform's user id
// when it gave one, else the access token.
func qianwenSame(a, b qianwenSession) bool {
	if a.User != "" || b.User != "" {
		return a.User == b.User
	}
	return a.Access == b.Access
}

// qianwenSessionOf is where the sign-in p's key in use is read with is
// kept (entry): the key's own, else the provider's; and the account it
// is, the first entry (the provider's before its keys') of p's holding
// a sign-in of the same account. Keys whose sign-ins are one account are
// one card. ok false when neither has one; account is then p's id.
func qianwenSessionOf(p Provider) (account, entry string, ok bool) {
	all := qianwenSignIns()
	var s qianwenSession
	entry = p.ID
	if s, ok = all[qianwenKeyEntry(p.ID, keyID(p.Key))]; p.Key != "" && ok && s.Access != "" {
		entry = qianwenKeyEntry(p.ID, keyID(p.Key))
	} else if s, ok = all[p.ID]; !ok || s.Access == "" {
		return p.ID, "", false
	}
	account = entry
	for e, o := range all {
		if e < account && o.Access != "" && qianwenOwns(p.ID, e) && qianwenSame(o, s) {
			account = e
		}
	}
	return account, entry, true
}

// qianwenKeyInfo is the key's own sign-in to the platform for its row;
// nil with none, or on a provider not on the plan.
func (p Provider) qianwenKeyInfo(key string) *KeySignInInfo {
	if key == "" || !QianwenPlan(p) {
		return nil
	}
	s, ok := qianwenSignIn(qianwenKeyEntry(p.ID, keyID(key)))
	if !ok || s.Access == "" {
		return nil
	}
	return &KeySignInInfo{Who: s.Email}
}

// SignOutQianwen forgets the sign-in kept under entry (a provider's id,
// or a key's own), and no other: a provider's keys' own stay.
func SignOutQianwen(entry string) error { return dropQianwen(entry) }

// dropQianwen forgets the sign-ins kept under entries, and stops a
// sign-in under way for them.
func dropQianwen(entries ...string) error {
	for _, e := range entries {
		CancelQianwenSignIn(e)
	}
	qianwenMu.Lock()
	all := loadQianwen()
	had := false
	for _, e := range entries {
		if _, ok := all[e]; ok {
			delete(all, e)
			had = true
		}
	}
	var err error
	if had {
		err = saveQianwen(all)
	}
	qianwenMu.Unlock()
	for _, e := range entries {
		qianwenForgetToken(e)
	}
	forgetPlanQuotas()
	forgetKeyAllowances()
	return err
}

// forgetQianwen drops the provider's sign-in, and its keys', when it is
// removed.
func forgetQianwen(id string) error {
	qianwenMu.Lock()
	gone := []string{id}
	for e := range loadQianwen() {
		if e != id && qianwenOwns(id, e) {
			gone = append(gone, e)
		}
	}
	qianwenMu.Unlock()
	return dropQianwen(gone...)
}

// forgetQianwenKeys drops the own sign-ins of the provider's keys refs
// (key ids), when they are removed.
func forgetQianwenKeys(id string, refs ...string) error {
	es := make([]string, len(refs))
	for i, r := range refs {
		es[i] = qianwenKeyEntry(id, r)
	}
	qianwenMu.Lock()
	all := loadQianwen()
	has := slices.ContainsFunc(es, func(e string) bool { _, ok := all[e]; return ok })
	qianwenMu.Unlock()
	if !has {
		return nil
	}
	return dropQianwen(es...)
}

// moveQianwenKey moves a key's own sign-in to the key's new id, when its
// value is replaced (ReplaceKey).
func moveQianwenKey(id, was, now string) error {
	if was == now {
		return nil
	}
	qianwenMu.Lock()
	defer qianwenMu.Unlock()
	all := loadQianwen()
	s, ok := all[qianwenKeyEntry(id, was)]
	if !ok {
		return nil
	}
	delete(all, qianwenKeyEntry(id, was))
	all[qianwenKeyEntry(id, now)] = s
	qianwenForgetToken(qianwenKeyEntry(id, was))
	return saveQianwen(all)
}

// renameQianwen moves the provider's sign-in, and its keys', with it to
// its new id.
func renameQianwen(from, to string) error {
	qianwenMu.Lock()
	defer qianwenMu.Unlock()
	all := loadQianwen()
	var rests []string // the provider's entry (""), its keys' ("#…")
	for e := range all {
		if qianwenOwns(from, e) {
			rests = append(rests, strings.TrimPrefix(e, from))
		}
	}
	if len(rests) == 0 {
		return nil
	}
	for _, rest := range rests {
		all[to+rest] = all[from+rest]
		delete(all, from+rest)
		qianwenForgetToken(from + rest)
	}
	return saveQianwen(all)
}

// a sign-in under way, by provider id
type qianwenFlow struct {
	url    string
	state  string // "pending", "done" or "failed"
	err    string
	cancel context.CancelFunc
}

var qianwenFlows = struct {
	sync.Mutex
	m map[string]*qianwenFlow
}{m: map[string]*qianwenFlow{}}

// qianwenPoll is how often the platform is asked whether the user has
// approved, when it says nothing itself; a test shortens it.
var qianwenPoll = 2 * time.Second

func qianwenUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// qianwenPKCE is a code verifier and its S256 challenge.
func qianwenPKCE() (verifier, challenge string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	verifier = base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

// qianwenPost posts to the platform as its client does, the reply read
// whole (up to 1MB).
func qianwenPost(ctx context.Context, u, contentType string, body []byte, bearer string) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, rd)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", qianwenUA)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, b, err
}

// StartQianwenSignIn starts a sign-in to the Qwen AI platform kept under
// id (a provider's id, or QianwenKeyEntry's for a key's own): the page the
// user approves it on, in their browser. magpie waits for the approval
// itself (QianwenSignInState), until the page runs out.
func StartQianwenSignIn(ctx context.Context, id string) (string, error) {
	clientID := qianwenUUID()
	verifier, challenge := qianwenPKCE()
	q := url.Values{"client_id": {clientID}, "code_challenge": {challenge}, "code_challenge_method": {"S256"}}
	code, raw, err := qianwenPost(ctx, "https://"+qianwenAuthHost+"/cli/device/code?"+q.Encode(), "", nil, "")
	if err != nil {
		return "", fmt.Errorf("couldn't reach the Qwen AI platform: %w", err)
	}
	var r struct {
		Success bool
		Data    *struct {
			Token           string
			VerificationURL string `json:"VerificationUrl"`
			ExpiresIn       float64
			Interval        float64
		}
	}
	if code >= 300 || json.Unmarshal(raw, &r) != nil || !r.Success || r.Data == nil || r.Data.Token == "" || r.Data.VerificationURL == "" {
		return "", fmt.Errorf("the Qwen AI platform didn't start a sign-in: %d %s", code, volcHead(raw))
	}
	life := time.Duration(r.Data.ExpiresIn) * time.Second
	if life <= 0 || life > 15*time.Minute {
		life = 5 * time.Minute
	}
	every := time.Duration(r.Data.Interval) * time.Second
	if every <= 0 {
		every = qianwenPoll
	}
	every = min(every, qianwenPoll)
	wait, cancel := context.WithTimeout(context.Background(), life)
	f := &qianwenFlow{url: r.Data.VerificationURL, state: "pending", cancel: cancel}
	qianwenFlows.Lock()
	if old := qianwenFlows.m[id]; old != nil && old.cancel != nil {
		old.cancel()
	}
	qianwenFlows.m[id] = f
	qianwenFlows.Unlock()
	go func() {
		defer cancel()
		err := qianwenWait(wait, id, clientID, r.Data.Token, verifier, every)
		qianwenFlows.Lock()
		defer qianwenFlows.Unlock()
		if qianwenFlows.m[id] != f {
			return // a newer sign-in, or one cancelled
		}
		if err != nil {
			f.state, f.err = "failed", redact.Scrub(err.Error())
			return
		}
		f.state = "done"
	}()
	return f.url, nil
}

// QianwenSignInState is how the provider's sign-in under way goes:
// "pending", "done" or "failed" with why, or "" when none is.
func QianwenSignInState(id string) (state, why string) {
	qianwenFlows.Lock()
	defer qianwenFlows.Unlock()
	f := qianwenFlows.m[id]
	if f == nil {
		return "", ""
	}
	return f.state, f.err
}

// CancelQianwenSignIn stops waiting on the provider's sign-in.
func CancelQianwenSignIn(id string) {
	qianwenFlows.Lock()
	defer qianwenFlows.Unlock()
	if f := qianwenFlows.m[id]; f != nil {
		if f.cancel != nil {
			f.cancel()
		}
		delete(qianwenFlows.m, id)
	}
}

var qianwenStatusWord = lazyre.New(`(?i)expired|access_denied|slow_down`)

// qianwenWait asks the platform whether the user approved the sign-in,
// until they have, refused, or the page ran out, and keeps it.
func qianwenWait(ctx context.Context, id, clientID, token, verifier string, every time.Duration) error {
	q := url.Values{"client_id": {clientID}, "token": {token}, "code_verifier": {verifier}}
	u := "https://" + qianwenAuthHost + "/cli/device/token?" + q.Encode()
	t := time.NewTimer(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return errors.New("the sign-in page ran out before it was approved: sign in again")
			}
			return ctx.Err()
		case <-t.C:
		}
		code, raw, err := qianwenPost(ctx, u, "", nil, "")
		status := ""
		var r qianwenReply
		switch {
		case err != nil:
			if ctx.Err() != nil {
				continue
			}
			status = "authorization_pending" // a dropped poll is asked again
		case code >= 300:
			// the client reads an error's text for these three
			status = strings.ToLower(qianwenStatusWord.FindString(string(raw)))
			if status == "expired" {
				status = "expired_token"
			}
			if status == "" {
				return fmt.Errorf("the Qwen AI platform: %d %s", code, volcHead(raw))
			}
		default:
			var ok bool
			if r, ok = readQianwenReply(raw); !ok {
				return fmt.Errorf("the Qwen AI platform answered in a form magpie doesn't know: %s", volcHead(raw))
			}
			status = r.status
		}
		switch status {
		case "authorization_pending":
		case "slow_down":
			every += every
		case "complete":
			if r.access == "" {
				return errors.New("the Qwen AI platform approved the sign-in but gave no token: sign in again")
			}
			s := qianwenSession{Access: r.access, Expires: qianwenTime(r.expires), ClientID: clientID, Email: r.email, User: r.user}
			qianwenMu.Lock()
			all := loadQianwen()
			all[id] = s
			err := saveQianwen(all)
			qianwenMu.Unlock()
			qianwenForgetToken(id)
			forgetPlanQuotas()
			return err
		case "expired_token":
			return errors.New("the sign-in page ran out before it was approved: sign in again")
		case "access_denied":
			return errors.New("the sign-in was refused on the Qwen AI platform's page")
		default:
			return fmt.Errorf("the Qwen AI platform ended the sign-in: %s", status)
		}
		t.Reset(every)
	}
}

// qianwenReply is the platform's answer to a device/token poll, as the
// QianWen CLI 1.10.0 reads it (ul and ll in its dist/bin/qianwen.js):
// Data.Status, else status, else authorization_pending; the access token
// from Data.Credentials.AccessToken, else credentials.access_token; its
// end from ExpireTime, else expire_time; who from User{Id, Email}, else
// user{id, email}. There is no refresh token: one the reply carries is
// not read, as the CLI reads none.
type qianwenReply struct {
	status, access string
	expires        any
	user, email    string
}

// readQianwenReply reads raw as the CLI's JSON.parse and ?? chains do: by
// each name as written, a value of a type it doesn't expect taken as
// absent, never failing the whole reply. Decoding into a struct failed a
// complete sign-in (@imthe99galaxy on X, v0.1.4159): encoding/json matches
// names whatever their case and fails on a value of another type, where
// the CLI looks at the names it wants alone. false when raw is no JSON
// object.
func readQianwenReply(raw []byte) (qianwenReply, bool) {
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))))
	d.UseNumber()
	var top map[string]any
	if d.Decode(&top) != nil || top == nil {
		return qianwenReply{}, false
	}
	obj := func(m map[string]any, k string) map[string]any { v, _ := m[k].(map[string]any); return v }
	str := func(m map[string]any, k string) string {
		switch v := m[k].(type) {
		case string:
			return v
		case json.Number:
			return v.String()
		}
		return ""
	}
	data, creds, alt := obj(top, "Data"), obj(obj(top, "Data"), "Credentials"), obj(top, "credentials")
	r := qianwenReply{status: strings.ToLower(cmp.Or(str(data, "Status"), str(top, "status"), "authorization_pending"))}
	r.access = cmp.Or(str(creds, "AccessToken"), str(alt, "access_token"))
	if v, ok := creds["ExpireTime"]; ok && v != nil {
		r.expires = v
	} else {
		r.expires = alt["expire_time"]
	}
	if u := obj(creds, "User"); u != nil {
		r.user, r.email = str(u, "Id"), str(u, "Email")
	} else if u := obj(alt, "user"); u != nil {
		r.user, r.email = str(u, "id"), str(u, "email")
	}
	return r, true
}

// qianwenTime reads ExpireTime as the client's Date.parse would: a date
// and time, or a number of seconds or milliseconds; zero when it can't.
func qianwenTime(v any) time.Time {
	switch x := v.(type) {
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return qianwenTime(f)
		}
	case float64:
		if t, ok := stepfunTime(x); ok {
			return t
		}
	case string:
		x = strings.TrimSpace(x)
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			return qianwenTime(f)
		}
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05", time.RFC1123, time.RFC1123Z} {
			if t, err := time.ParseInLocation(layout, x, time.Local); err == nil {
				return t
			}
		}
	}
	return time.Time{}
}

// errQianwenSession is a sign-in the platform refused (NeedLogin,
// NotLogin, a 401 or 403, or a fresh console token turned away): it has no
// refresh token, so the user signs in again. A sign-in past its saved
// expires is not one until the platform says so (#5829).
var errQianwenSession = errors.New("signed out of the Qwen AI platform: sign in again in the provider's settings")

// qianwenNoSignIn is why a Qwen AI platform plan's card has no windows
// while magpie has no sign-in for it.
func qianwenNoSignIn(p Provider) string {
	if qianwenOnBailian(p) {
		// Alibaba Cloud's, whose account's access key reads it too
		return "this plan's usage is told only to a sign-in on the Qwen AI platform or the account's AccessKey ID and Secret: give either in " + p.Name + "'s settings"
	}
	return "this plan's usage is told only to a sign-in on the Qwen AI platform: sign in in " + p.Name + "'s settings"
}

var (
	qianwenTokensMu sync.Mutex
	qianwenTokens   = map[string]aliToken{}
)

func qianwenForgetToken(id string) {
	qianwenTokensMu.Lock()
	delete(qianwenTokens, id)
	qianwenTokensMu.Unlock()
}

// qianwenMint makes the console token from the sign-in's access token.
func qianwenMint(ctx context.Context, access string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"product": "ModelStudioRegional", "action": aliACSAction, "region": qianwenRegion,
		"params": map[string]any{}, "version": aliACSVersion,
	})
	code, raw, err := qianwenPost(ctx, "https://"+qianwenAPIHost+"/data/v2/api.json", "application/json", body, access)
	if err != nil {
		return "", err
	}
	var r struct {
		Code            string `json:"code"`
		Message         string `json:"message"`
		SuccessResponse bool   `json:"successResponse"`
		Data            struct {
			CliAccessToken string `json:"cliAccessToken"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &r)
	tok := strings.TrimSpace(r.Data.CliAccessToken)
	switch {
	case r.Code == "200" && r.SuccessResponse && tok != "" && tok != access:
		return tok, nil
	case strings.Contains(r.Code, "NeedLogin"), strings.Contains(r.Code, "NotLogin"),
		code == http.StatusUnauthorized, code == http.StatusForbidden:
		return "", errQianwenSession
	case r.Code != "" || r.Message != "":
		return "", fmt.Errorf("the Qwen AI platform's %s: %s %s", aliACSAction, r.Code, r.Message)
	}
	return "", fmt.Errorf("the Qwen AI platform's %s gave no token: %d %s", aliACSAction, code, volcHead(raw))
}

// qianwenConsole is the platform's console gateway.
func qianwenConsole() aliConsole {
	return aliConsole{
		url:    "https://" + qianwenDataHost + "/cli/api.json?action=BroadScopeAspnGateway&product=sfm_bailian&api=" + url.QueryEscape(aliUsageAPI),
		region: qianwenRegion, site: "QIANWENAI", who: "the Qwen AI platform's console", ua: qianwenUA,
	}
}

// qianwenReadUsage reads the plan's windows with the sign-in kept under
// entry (a provider's, or a key's own): the console token kept for it, made again once when the console says it
// isn't logged in; a fresh one refused is a sign-in ended. The sign-in's
// expires is not checked here: the platform answers its token past that
// time (#5829), so only a refusal is signed out, and a read that failed
// otherwise is an error, never signed out.
func qianwenReadUsage(ctx context.Context, id string, now func() time.Time) ([]QuotaWindow, error) {
	// id is the entry: a provider's id, or a key's own (qianwenKeyEntry)
	s, ok := qianwenSignIn(id)
	if !ok || s.Access == "" {
		return nil, errQianwenSession
	}
	for try := 0; ; try++ {
		qianwenTokensMu.Lock()
		t, kept := qianwenTokens[id]
		qianwenTokensMu.Unlock()
		fresh := !kept || try > 0 || now().Sub(t.at) > aliTokenTTL
		if fresh {
			tok, err := qianwenMint(ctx, s.Access)
			if err != nil {
				return nil, err
			}
			t = aliToken{tok, now()}
			qianwenTokensMu.Lock()
			qianwenTokens[id] = t
			qianwenTokensMu.Unlock()
		}
		raw, err := aliAskUsage(ctx, t.token, qianwenConsole())
		if err == errAliNotLogged {
			qianwenForgetToken(id)
			if !fresh {
				continue
			}
			return nil, errQianwenSession
		}
		if err != nil {
			return nil, err
		}
		ws := aliReadWindows(raw)
		if len(ws) == 0 {
			return nil, fmt.Errorf("the Qwen AI platform told no window for this account (it may have no personal Token Plan): %s", volcHead(raw))
		}
		return ws, nil
	}
}

// qianwenPlanQuota is p's plan as a card, read with the sign-in of p's key
// in use: its own, else the provider's (qianwenSessionOf).
func qianwenPlanQuota(ctx context.Context, p Provider) SubscriptionQuota {
	q := SubscriptionQuota{Provider: p.ID, Name: p.Name, Icon: p.Icon, Plan: aliPlanName, Windows: []QuotaWindow{}}
	_, entry, ok := qianwenSessionOf(p)
	if !ok {
		q.Error, q.NeedsAccessKey = qianwenNoSignIn(p), true
		return q
	}
	if entry != p.ID {
		q.SignInKey = keyID(p.Key)
	}
	q.User = QianwenAccount(entry)
	ws, err := qianwenReadUsage(ctx, entry, time.Now)
	if err != nil {
		q.Error = err.Error()
		q.NeedsAccessKey = errors.Is(err, errQianwenSession)
		return q
	}
	q.Windows = ws
	return q
}

// qianwenAccount is one platform account among a provider's keys: the
// provider at the first key of it, the entry the account's card goes by
// (qianwenSessionOf), and the name its card goes by when there are
// several.
type qianwenAccount struct {
	p       Provider
	account string
	signed  bool
	name    string
}

// qianwenAccounts is the accounts p's keys in use are of, first to last:
// a key with its own sign-in (qianwenKeyEntry) is that account's, a key
// without one the provider's sign-in's, or, with none, one card that says
// to sign in. Keys of one account are one card, read once. A provider
// whose keys all go by its own sign-in has the one unnamed card it always
// had.
func qianwenAccounts(p Provider) []qianwenAccount {
	keys := p.KeysOn()
	if len(keys) == 0 {
		a, _, ok := qianwenSessionOf(p)
		return []qianwenAccount{{p: p, account: a, signed: ok}}
	}
	var out []qianwenAccount
	seen := map[string]bool{}
	for _, k := range keys {
		q := p
		q.setFirst(k)
		a, _, ok := qianwenSessionOf(q)
		if seen[a] {
			continue
		}
		seen[a] = true
		out = append(out, qianwenAccount{q, a, ok, KeyShown(k.Name, k.Key)})
	}
	if len(out) == 1 {
		out[0].name = ""
	}
	return out
}

// qianwenCardTag is what the card of the account kept under entry is kept
// on disk by (keepLast): the provider's id, as before keys had their own,
// else the entry.
func qianwenCardTag(entry string) string { return keyTag("qianwen", entry) }

// qianwenPlanQuotas is a card for each Qwen AI platform plan in use: one
// per provider, as two can be two accounts, and one per account among a
// provider's keys that carry their own sign-in (qianwenAccounts), named
// for the account's first key. One magpie has no sign-in for says so,
// with the way to its settings. Alibaba Cloud's plan in Beijing is read
// here while its provider has no access key; with one, aliPlanQuotas
// reads it, and a provider with no sign-in says nothing while another has
// the access key (its card is the account's, as aliPlanQuotas has it).
func qianwenPlanQuotas(ctx context.Context) []SubscriptionQuota {
	all := All()
	keyed := slices.ContainsFunc(all, func(p Provider) bool { return !p.Hidden && !p.Off && QianwenByAccessKey(p) })
	var jobs []qianwenAccount
	for _, p := range all {
		if p.Hidden || p.Off || !QianwenPlan(p) || QianwenByAccessKey(p) {
			continue
		}
		for _, a := range qianwenAccounts(p) {
			if !a.signed && keyed && qianwenOnBailian(p) {
				continue
			}
			if wantsCard(ctx, p.ID, a.name) {
				jobs = append(jobs, a)
			}
		}
	}
	out := make([]SubscriptionQuota, len(jobs))
	var wg sync.WaitGroup
	for i, a := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = qianwenPlanQuota(a.p.Via(ctx), a.p)
			if out[i].Error == "" {
				// what routing goes by, read just now (KeyAllowance)
				noteKeyAllowance(a.p, out[i].Windows, time.Now())
			}
			if a.name != "" {
				out[i].User = a.name
			}
			if a.signed {
				out[i] = keepReading(ctx, out[i], qianwenCardTag(a.account))
			}
			if a.name != "" {
				out[i].Key = keyID(a.p.Key) // the account's first key, which names it
			}
		}()
	}
	wg.Wait()
	return out
}
