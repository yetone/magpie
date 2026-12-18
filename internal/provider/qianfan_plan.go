package provider

// Baidu Qianfan's Token Plan Personal (qianfan.baidubce.com/v2/tokenplan/
// personal, bce-v3 keys) tells what is used of its month only to a sign-in
// on Baidu Cloud's console, never to the plan's key: the console's
//
//	GET console.bce.baidu.com/api/qianfan/charge/tokenPlanPersonal/resource
//
// answers a request without the console's session with a 302 to
// login.bce.baidu.com, a Bearer key or not, and qianfan.baidubce.com has no
// usage route (#5860, yuushabu_buyinn on X). The console's own page asks it
// with the session's cookies and X-Requested-With, and reads
//
//	{"success":true,"result":{"items":[{"resourceId","planType":"pro",
//	 "resourceStatus":"Running","billingMode":"credit"|"token",
//	 "usedCredits","totalCredits","usedTokens","totalTokens",
//	 "expiresAt","autoRenew","apiKey"},…]}}
//
// (Baidu's console bundle, useRedeemCodeActivation and caller; the same
// fields as qnnp-me/dsh-qianfan-token-plan reads). An item Released, or
// past its expiresAt, is no plan. The item's apiKey is never kept.
//
// The credit packs beside the plan (积分包, yuushabu_buyinn on X: Baidu's
// gift packs went uncounted) are the console's
//
//	GET console.bce.baidu.com/api/qianfan/charge/tokenPlanPersonal/pack/list
//
//	{"success":true,"result":{"items":[{"packId","name","packType":"gift",
//	 "status":"active","totalCredits","usedCredits","remainingCredits",
//	 "purchasedAt","expiresAt","isUsable","consumeOrder"},…]}}
//
// as its Token Plan page reads them (the resource micro-app's bundle,
// mb-static/resource/assets: the page's pack-list hook and its
// 赠送积分包余量 and 积分包余量 rows); see readQianfanPacks.
//
// As StepFun's sign-in (stepfun_plan.go), the user brings the session from
// their own browser: a bookmarklet run on the signed-in console copies its
// cookies, or the Cookie header of the console's request is pasted from
// the browser's developer tools, where the HttpOnly ones are too. magpie
// asks the console with it before keeping it, and keeps it in
// qianfan-auth.json beside providers.json, readable by the user alone, one
// per provider: two can be two Baidu accounts. One provider's keys can be
// two Baidu accounts too (enocxzlw on X: two accounts' keys in one
// provider, its one sign-in showing one account's usage): a key can carry
// its own account's sign-in, kept under "<provider id>#<key id>" beside
// the provider's, and its plan is read with that, on a card of its own
// (qianfanAccounts). A key without one keeps the provider's, as every key
// did before. A cookie the console sets
// in a reply that read the plan is kept, as the browser keeps it, so a
// session Baidu renews as it is used stays the one magpie holds. When
// Baidu ends it the card says so, the sign-in is marked ended (Ended), and
// the provider's editor asks for a new one again; a later read the console
// takes clears the mark.
//
// There is no AccessKey/SecretKey way to this: Baidu's OpenAPI (the
// Qianfan API catalog, Finance's billing API, the Token Plan Enterprise's
// seat APIs with an API key) has no read for a Token Plan Personal.
//
// The Enterprise plan (tokenplan/team) is read on the console from its
// seats' admin pages (tokenPlan/seat/admin/overview), not this one; it
// isn't read here.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/lazyre"
)

// qianfanConsole is Baidu Cloud's console, a var for tests.
var qianfanConsole = "https://console.bce.baidu.com"

const (
	qianfanResourcePath = "/api/qianfan/charge/tokenPlanPersonal/resource"
	// qianfanPackPath lists the account's credit packs (积分包): those
	// Baidu gives (赠送) and those bought (增购积分)
	qianfanPackPath = "/api/qianfan/charge/tokenPlanPersonal/pack/list"
	qianfanPlanHost = "qianfan.baidubce.com"
	// qianfanPaste starts what the bookmarklet copies, the JSON of a session
	qianfanPaste = "magpie-qianfan:"
	// qianfanUA is a browser's: the console is a page's API
	qianfanUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36"
)

// QianfanSignInURL is the console page the plan is on, where the user signs
// in and runs the bookmarklet.
const QianfanSignInURL = "https://console.bce.baidu.com/qianfan/resource/token-plan"

// QianfanPlan says p is on Baidu Qianfan's Token Plan Personal, whose usage
// magpie reads with a sign-in to Baidu Cloud's console.
func QianfanPlan(p Provider) bool {
	if p.Account != nil {
		return false
	}
	for _, base := range []string{p.Chat, p.Anthropic, p.Responses} {
		if hostOf(base) == qianfanPlanHost && strings.Contains(strings.ToLower(base), "/tokenplan/personal") {
			return true
		}
	}
	return false
}

// QianfanBookmarklet is the bookmarklet the user runs on the console while
// signed in: it asks the plan's page as the console does, so a page not
// signed in says so there, and copies the page's cookies to be pasted into
// magpie.
func QianfanBookmarklet() string {
	return `javascript:(async()=>{if(location.host!=="console.bce.baidu.com"){alert("Open it on console.bce.baidu.com / 请在百度智能云控制台的页面上点它");return}` +
		`try{const r=await fetch("` + qianfanResourcePath + `",{credentials:"include",redirect:"manual",headers:{"x-requested-with":"XMLHttpRequest"}});` +
		`const j=r.ok?await r.json():{};if(j.success!==true){alert("Sign in to the Baidu Cloud console first / 请先登录百度智能云控制台");return}` +
		`const t="` + qianfanPaste + `"+JSON.stringify({cookie:document.cookie});` +
		`try{await navigator.clipboard.writeText(t);alert("Copied: paste it into magpie / 已复制，回 magpie 粘贴")}` +
		`catch{prompt("Copy this and paste it into magpie / 复制这段，回 magpie 粘贴",t)}` +
		`}catch(e){alert(String(e))}})()`
}

// qianfanSession is a sign-in on the console: its cookies, as a request's
// Cookie header.
type qianfanSession struct {
	Cookie string `json:"cookie"`
	// Ended is when the console first sent this session to sign in again
	// (RFC 3339), "" while it takes it
	Ended string `json:"ended,omitempty"`
}

var qianfanMu sync.Mutex

func qianfanPath() string { return filepath.Join(filepath.Dir(Path()), "qianfan-auth.json") }

// loadQianfan is every provider's sign-in, by provider id; the caller holds
// qianfanMu. A file that doesn't parse is no sign-in, and is left as it is
// (saveQianfan keeps it aside before a sign-in writes over it).
func loadQianfan() map[string]qianfanSession {
	out := map[string]qianfanSession{}
	b, err := os.ReadFile(qianfanPath())
	if err != nil {
		return out
	}
	if json.Unmarshal(b, &out) != nil {
		return map[string]qianfanSession{}
	}
	return out
}

func saveQianfan(all map[string]qianfanSession) error {
	defer filememo.Forget() // read again, where a request holds it
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(qianfanPath()), 0o700); err != nil {
		return err
	}
	if err := lastgood.KeepUnparsed(qianfanPath(), lastgood.Into[map[string]qianfanSession]); err != nil {
		return err
	}
	return writeFileAtomic(qianfanPath(), b)
}

// qianfanSignIn is the sign-in kept under entry (a provider's id, or
// qianfanKeyEntry's for a key's own), the file read once until it
// changes: a provider list asks it on every poll.
func qianfanSignIn(entry string) (qianfanSession, bool) {
	s, ok := qianfanSignIns()[entry]
	return s, ok && s.Cookie != ""
}

// qianfanSignIns is every sign-in kept, by entry; nil when the file can't
// be read.
func qianfanSignIns() map[string]qianfanSession {
	all, err := filememo.Read("qianfan-auth", qianfanPath(), func(b []byte) (map[string]qianfanSession, error) {
		m := map[string]qianfanSession{}
		return m, json.Unmarshal(b, &m)
	})
	if err != nil {
		return nil
	}
	return all
}

// qianfanKeyEntry is where the sign-in of the account key ref (a key's
// id) belongs to is kept: beside the provider's, under its id and the
// key's. A provider id has no "#" (Slug).
func qianfanKeyEntry(id, ref string) string { return id + "#" + strings.ToLower(ref) }

// qianfanOwns reports whether entry is the provider id's sign-in or one
// of its keys'.
func qianfanOwns(id, entry string) bool {
	rest, ok := strings.CutPrefix(entry, id)
	return ok && (rest == "" || rest[0] == '#')
}

// qianfanSessionOf is the sign-in p's key in use is read with: the key's
// own, else the provider's; and the account it is, the first entry (the
// provider's before its keys') of p's holding the same session. Keys
// whose own sign-ins are one session are one account, on one card, and
// noteQianfan keeps them one as the console renews it.
func qianfanSessionOf(p Provider) (account string, s qianfanSession, ok bool) {
	all := qianfanSignIns()
	entry := p.ID
	if s, ok = all[qianfanKeyEntry(p.ID, keyID(p.Key))]; p.Key != "" && ok && s.Cookie != "" {
		entry = qianfanKeyEntry(p.ID, keyID(p.Key))
	} else if s, ok = all[p.ID]; !ok || s.Cookie == "" {
		return p.ID, qianfanSession{}, false
	}
	account = entry
	for e, o := range all {
		if e < account && o.Cookie == s.Cookie && qianfanOwns(p.ID, e) {
			account = e
		}
	}
	return account, s, true
}

// QianfanSignedIn reports whether magpie has a sign-in for the provider,
// ended or not.
func QianfanSignedIn(id string) bool {
	_, ok := qianfanSignIn(id)
	return ok
}

// QianfanEnded reports whether the console has ended the provider's
// sign-in, so the editor asks for a new one.
func QianfanEnded(id string) bool {
	s, ok := qianfanSignIn(id)
	return ok && s.Ended != ""
}

// KeySignInInfo is a key's own sign-in as its row tells it: that it has
// one (the cookie or token never goes to the page), whether the vendor
// ended it, and who it is, where the vendor named them (the Qwen AI
// platform's email).
type KeySignInInfo struct {
	Ended bool   `json:"ended,omitempty"`
	Who   string `json:"who,omitempty"`
}

// qianfanKeyInfo is the key's own console sign-in for its row; nil with
// none, or on a provider not on the Token Plan Personal.
func (p Provider) qianfanKeyInfo(key string) *KeySignInInfo {
	if key == "" || !QianfanPlan(p) {
		return nil
	}
	s, ok := qianfanSignIn(qianfanKeyEntry(p.ID, keyID(key)))
	if !ok {
		return nil
	}
	return &KeySignInInfo{Ended: s.Ended != ""}
}

// noteQianfan records what a read of the console with the sign-in kept
// under entry said, there and wherever the provider keeps the same
// session (qianfanSessionOf): the session ended, or the cookies its reply
// set.
// Nothing is written when the sign-in has changed since (a new paste) or
// nothing changes.
func noteQianfan(entry, used string, ended bool, set []*http.Cookie) {
	qianfanMu.Lock()
	defer qianfanMu.Unlock()
	all := loadQianfan()
	s, ok := all[entry]
	if !ok || s.Cookie != used {
		return
	}
	n := s
	if ended {
		if n.Ended == "" {
			n.Ended = time.Now().UTC().Format(time.RFC3339)
		}
	} else {
		n.Ended = ""
		n.Cookie = mergeQianfanCookies(used, set)
	}
	if n == s {
		return
	}
	// the provider's and its keys' that are this session go with it
	id, _, _ := strings.Cut(entry, "#")
	for e, o := range all {
		if o.Cookie == used && qianfanOwns(id, e) {
			all[e] = n
		}
	}
	_ = saveQianfan(all)
}

// mergeQianfanCookies is the Cookie header with what a console reply set
// (for the resource's path) put in, as a browser would: a value replaced
// where it stood, a new one added, one deleted or expired taken out.
func mergeQianfanCookies(header string, set []*http.Cookie) string {
	type kv struct{ k, v string }
	var jar []kv
	for _, part := range strings.Split(header, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, "=")
		jar = append(jar, kv{k, v})
	}
	now := time.Now()
	for _, c := range set {
		if c.Name == "" || strings.ContainsAny(c.Name+c.Value, ";\r\n") ||
			c.Path != "" && !strings.HasPrefix(qianfanResourcePath, c.Path) {
			continue
		}
		gone := c.MaxAge < 0 || !c.Expires.IsZero() && !c.Expires.After(now)
		i := slices.IndexFunc(jar, func(e kv) bool { return e.k == c.Name })
		switch {
		case gone && i >= 0:
			jar = slices.Delete(jar, i, i+1)
		case gone:
		case i >= 0:
			jar[i].v = c.Value
		default:
			jar = append(jar, kv{c.Name, c.Value})
		}
	}
	out := make([]string, len(jar))
	for i, e := range jar {
		out[i] = e.k + "=" + e.v
	}
	return strings.Join(out, "; ")
}

// SignOutQianfan forgets the provider's sign-in, and no other's: its
// keys' own stay.
func SignOutQianfan(id string) error { return dropQianfan(id) }

// SignOutQianfanKey forgets the own sign-in of the provider's key ref (its
// id), whose plan is read with the provider's again.
func SignOutQianfanKey(id, ref string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	r, ok := p.accountRef(ref)
	if !ok {
		return fmt.Errorf("%s has no key %q", p.Name, ref)
	}
	err = dropQianfan(qianfanKeyEntry(id, r))
	forgetKeyAllowances()
	return err
}

// dropQianfan forgets the sign-ins kept under entries.
func dropQianfan(entries ...string) error {
	qianfanMu.Lock()
	all := loadQianfan()
	had := false
	for _, e := range entries {
		if _, ok := all[e]; ok {
			delete(all, e)
			had = true
		}
	}
	var err error
	if had {
		err = saveQianfan(all)
	}
	qianfanMu.Unlock()
	forgetPlanQuotas()
	return err
}

// forgetQianfan drops the provider's sign-in, and its keys', when it is
// removed.
func forgetQianfan(id string) error {
	qianfanMu.Lock()
	all := loadQianfan()
	var gone []string
	for e := range all {
		if e == id || strings.HasPrefix(e, id+"#") {
			gone = append(gone, e)
		}
	}
	qianfanMu.Unlock()
	if len(gone) == 0 {
		return nil
	}
	return dropQianfan(gone...)
}

// forgetQianfanKeys drops the own sign-ins of the provider's keys refs
// (key ids), when they are removed.
func forgetQianfanKeys(id string, refs ...string) error {
	es := make([]string, len(refs))
	for i, r := range refs {
		es[i] = qianfanKeyEntry(id, r)
	}
	qianfanMu.Lock()
	all := loadQianfan()
	has := slices.ContainsFunc(es, func(e string) bool { _, ok := all[e]; return ok })
	qianfanMu.Unlock()
	if !has {
		return nil
	}
	return dropQianfan(es...)
}

// moveQianfanKey moves a key's own sign-in to the key's new id, when its
// value is replaced (ReplaceKey).
func moveQianfanKey(id, was, now string) error {
	qianfanMu.Lock()
	defer qianfanMu.Unlock()
	all := loadQianfan()
	s, ok := all[qianfanKeyEntry(id, was)]
	if !ok || was == now {
		return nil
	}
	delete(all, qianfanKeyEntry(id, was))
	all[qianfanKeyEntry(id, now)] = s
	return saveQianfan(all)
}

// renameQianfan moves the provider's sign-in, and its keys', with it to
// its new id.
func renameQianfan(from, to string) error {
	qianfanMu.Lock()
	defer qianfanMu.Unlock()
	all := loadQianfan()
	var rests []string // the provider's entry (""), its keys' ("#…")
	for e := range all {
		if rest, ok := strings.CutPrefix(e, from); ok && (rest == "" || strings.HasPrefix(rest, "#")) {
			rests = append(rests, rest)
		}
	}
	if len(rests) == 0 {
		return nil
	}
	for _, rest := range rests {
		s := all[from+rest]
		delete(all, from+rest)
		all[to+rest] = s
	}
	return saveQianfan(all)
}

var (
	// a copied cURL command's cookies: -b '…' or -H 'Cookie: …'
	qianfanCurlB      = lazyre.New(`(?:^|\s)(?:-b|--cookie)\s+(?:'([^']*)'|"([^"]*)"|\$'([^']*)')`)
	qianfanCurlHeader = lazyre.New(`(?i)(?:-H|--header)\s+(?:'cookie:\s*([^']*)'|"cookie:\s*([^"]*)"|\$'cookie:\s*([^']*)')`)
)

// qianfanCookie is the Cookie header in what the user pasted: what the
// bookmarklet copied, the header as developer tools show it ("Cookie: …"
// or just its value), or a request copied as cURL. "" when it holds none.
func qianfanCookie(text string) (string, error) {
	text = strings.TrimSpace(text)
	if body, ok := strings.CutPrefix(text, qianfanPaste); ok {
		var in struct{ Cookie string }
		if json.Unmarshal([]byte(body), &in) != nil {
			return "", errors.New("that isn't what the bookmarklet copied: copy it again")
		}
		text = in.Cookie
	} else if strings.HasPrefix(text, "curl ") {
		var found string
		for _, re := range []*lazyre.RE{qianfanCurlHeader, qianfanCurlB} {
			if m := re.FindStringSubmatch(text); m != nil {
				found = m[1] + m[2] + m[3]
				break
			}
		}
		text = found
	} else if len(text) >= 7 && strings.EqualFold(text[:7], "cookie:") {
		text = text[7:]
	}
	text = strings.TrimSpace(text)
	if strings.ContainsAny(text, "\r\n") || !strings.Contains(text, "=") {
		return "", errors.New("paste what the bookmarklet copied, or the Cookie header of the console's request")
	}
	return text, nil
}

// SaveQianfanPaste keeps the console session the user pasted for the
// provider id, once the console has taken it.
func SaveQianfanPaste(ctx context.Context, id, text string) error {
	return saveQianfanPaste(ctx, id, text)
}

// SaveQianfanKeyPaste keeps the console session the user pasted as the
// own sign-in of the provider's key ref (its id), the account
// the key belongs to, once the console has taken it: that key's plan is
// read with it, on a card of its own.
func SaveQianfanKeyPaste(ctx context.Context, id, ref, text string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	if !QianfanPlan(*p) {
		return fmt.Errorf("%s isn't on Baidu Qianfan's Token Plan Personal", p.Name)
	}
	r, ok := p.accountRef(ref)
	if !ok {
		return fmt.Errorf("%s has no key %q", p.Name, ref)
	}
	if err := saveQianfanPaste(ctx, qianfanKeyEntry(id, r), text); err != nil {
		return err
	}
	forgetKeyAllowances()
	return nil
}

func saveQianfanPaste(ctx context.Context, entry, text string) error {
	cookie, err := qianfanCookie(text)
	if err != nil {
		return err
	}
	_, set, err := qianfanResource(ctx, cookie)
	if err != nil {
		if errors.Is(err, errQianfanSession) {
			// the bookmarklet sees only the cookies a page may read
			return errors.New("Baidu's console didn't take that sign-in: copy the Cookie header of the console's tokenPlanPersonal/resource request from your browser's developer tools (Network) and paste it here")
		}
		return fmt.Errorf("Baidu's console didn't take the sign-in: %w", err)
	}
	qianfanMu.Lock()
	all := loadQianfan()
	all[entry] = qianfanSession{Cookie: mergeQianfanCookies(cookie, set)}
	err = saveQianfan(all)
	qianfanMu.Unlock()
	forgetPlanQuotas()
	return err
}

// errQianfanSession is a session the console no longer takes.
var errQianfanSession = errors.New("signed out of the Baidu Cloud console: sign in again in the provider's settings")

// qianfanClient asks the console without following its redirect to the
// sign-in page, which is how it says the session has ended.
func qianfanClient() *http.Client {
	c := *http.DefaultClient
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// qianfanResource asks the console for the account's Token Plan Personal
// as the session, and reads its result and the cookies a reply that read it
// set.
func qianfanResource(ctx context.Context, cookie string) (json.RawMessage, []*http.Cookie, error) {
	return qianfanAsk(ctx, cookie, qianfanResourcePath)
}

// qianfanAsk asks the console's path as its page does, with the session,
// and reads the result of a reply that succeeded and the cookies it set.
func qianfanAsk(ctx context.Context, cookie, path string) (json.RawMessage, []*http.Cookie, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, qianfanConsole+path, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Accept", "application/json;charset=UTF-8")
	req.Header.Set("Referer", QianfanSignInURL)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("User-Agent", qianfanUA)
	res, err := qianfanClient().Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	switch {
	case res.StatusCode >= 300 && res.StatusCode < 400,
		res.StatusCode == http.StatusUnauthorized, res.StatusCode == http.StatusForbidden:
		return nil, nil, errQianfanSession
	case res.StatusCode >= 400:
		return nil, nil, fmt.Errorf("Baidu's console answered %s", res.Status)
	}
	var r struct {
		Success any             `json:"success"`
		Result  json.RawMessage `json:"result"`
		Message any             `json:"message"`
		Code    any             `json:"code"`
	}
	if json.Unmarshal(b, &r) != nil {
		// a sign-in page served as 200 is a session ended too
		if strings.Contains(strings.ToLower(string(b[:min(len(b), 2048)])), "<html") {
			return nil, nil, errQianfanSession
		}
		return nil, nil, fmt.Errorf("Baidu's console answered what isn't JSON: %s", volcHead(b))
	}
	if r.Success != true {
		msg := strings.TrimSpace(fmt.Sprint(r.Message))
		if m, ok := r.Message.(map[string]any); ok {
			msg = strings.TrimSpace(fmt.Sprint(m["global"]))
		}
		code := strings.ToLower(fmt.Sprint(r.Code))
		if strings.Contains(code, "login") || strings.Contains(code, "session") || strings.Contains(code, "unauth") {
			return nil, nil, errQianfanSession
		}
		if msg == "" || msg == "<nil>" {
			msg = volcHead(b)
		}
		return nil, nil, fmt.Errorf("Baidu's console refused: %s", msg)
	}
	return r.Result, res.Cookies(), nil
}

// qianfanItem is one plan the console lists, its apiKey left out.
type qianfanItem struct {
	PlanType     string `json:"planType"`
	Status       string `json:"resourceStatus"`
	BillingMode  string `json:"billingMode"`
	UsedCredits  any    `json:"usedCredits"`
	TotalCredits any    `json:"totalCredits"`
	UsedTokens   any    `json:"usedTokens"`
	TotalTokens  any    `json:"totalTokens"`
	ExpiresAt    any    `json:"expiresAt"`
	AutoRenew    any    `json:"autoRenew"`
}

// qianfanTime reads the console's time: RFC 3339, its "2006-01-02
// 15:04:05" in Beijing time, or seconds or milliseconds.
func qianfanTime(v any) (time.Time, bool) {
	if s, ok := v.(string); ok {
		s = strings.TrimSpace(s)
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t, true
		}
		for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02"} {
			if t, err := time.ParseInLocation(layout, s, time.FixedZone("CST", 8*3600)); err == nil {
				return t, true
			}
		}
	}
	return stepfunTime(v)
}

var qianfanPlanNames = map[string]string{"mini": "Mini", "lite": "Lite", "pro": "Pro", "max": "Max"}

// readQianfanPlan is the console's resource result as a card's plan, the
// time it runs until, whether it renews then, and its month's window. The
// plan is the one Running, the latest to end of several; one Released or
// past its end is none, as the console reads it. A reply with no plan, or
// none whose used and total amounts are told, is an error: unknown, never
// none left.
func readQianfanPlan(raw []byte, now time.Time) (plan string, until *time.Time, renew string, w QuotaWindow, err error) {
	var r struct {
		Items []qianfanItem `json:"items"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return "", nil, "", w, fmt.Errorf("Baidu's console answered a plan magpie can't read: %s", volcHead(raw))
	}
	type held struct {
		it  qianfanItem
		end time.Time
	}
	var live []held
	for _, it := range r.Items {
		end, ok := qianfanTime(it.ExpiresAt)
		if strings.EqualFold(it.Status, "Released") || ok && !end.After(now) {
			continue
		}
		live = append(live, held{it, end})
	}
	if len(live) == 0 {
		return "", nil, "", w, errQianfanNoPlan
	}
	slices.SortStableFunc(live, func(a, b held) int {
		ra, rb := strings.EqualFold(a.it.Status, "Running"), strings.EqualFold(b.it.Status, "Running")
		if ra != rb {
			if ra {
				return -1
			}
			return 1
		}
		return b.end.Compare(a.end)
	})
	it, end := live[0].it, live[0].end
	used, total, unit := it.UsedTokens, it.TotalTokens, "tokens"
	if strings.EqualFold(it.BillingMode, "credit") {
		used, total, unit = it.UsedCredits, it.TotalCredits, "credits"
	}
	u, uok := number(used)
	l, lok := number(total)
	if !uok || !lok || l <= 0 {
		return "", nil, "", w, errors.New("Baidu's console told no quota for this Token Plan")
	}
	w = QuotaWindow{Name: "Month", Span: 30 * 24 * time.Hour, Amount: u, Limit: l, Unit: unit,
		Used: max(0, min(100, u/l*100))}
	plan = "Token Plan"
	if n, ok := qianfanPlanNames[strings.ToLower(it.PlanType)]; ok {
		plan += " " + n
	}
	if !end.IsZero() {
		until = &end
		// a month's plan: its quota is the month's, and ends with it
		if end.Sub(now) <= 32*24*time.Hour {
			w.ResetsAt = &end
		}
	}
	switch v := it.AutoRenew.(type) {
	case bool:
		renew = map[bool]string{true: "auto", false: "off"}[v]
	case string:
		switch strings.ToLower(v) {
		case "true", "1":
			renew = "auto"
		case "false", "0":
			renew = "off"
		}
	}
	return plan, until, renew, w, nil
}

// errQianfanNoPlan is an account the console lists no running plan for.
var errQianfanNoPlan = errors.New("this Baidu Cloud account has no Token Plan Personal")

// qianfanPack is one credit pack the console lists (pack/list's items), as
// its page reads them (the bundle's Token Plan Personal page: packType
// "gift" is Baidu's gift, 赠送积分包, counted only with an expiresAt still
// ahead; status "active" packs that are neither gift nor guoqing_lite or
// guoqing_pro are the ones bought, 积分包; isUsable says the credits can
// be spent now).
type qianfanPack struct {
	PackType  string `json:"packType"`
	Status    string `json:"status"`
	Total     any    `json:"totalCredits"`
	Used      any    `json:"usedCredits"`
	Remaining any    `json:"remainingCredits"`
	ExpiresAt any    `json:"expiresAt"`
	IsUsable  any    `json:"isUsable"`
}

// readQianfanPacks is the console's pack/list result as the card's rows
// beside the plan's month: "Gift credits", Baidu's gift packs still live,
// and "Credit packs", the active ones bought, each the packs' credits
// summed, as the console's page sums them, and when the soonest of what is
// left in them runs out. A kind the account has none of has no row. spare
// is whether any pack can be spent now with credits left: Baidu spends
// them once the plan's are used up (套餐额度 → 赠送积分包 → 常规积分包), so
// the month used up doesn't stop the account. A reply magpie can't read,
// or a pack whose amounts it doesn't tell, is an error: unknown, never
// none. aside sets the gift packs aside from routing, as when the account
// has a plan, whose month is its allowance.
func readQianfanPacks(raw []byte, now time.Time, aside bool) (ws []QuotaWindow, spare bool, err error) {
	var r struct {
		Items []qianfanPack `json:"items"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return nil, false, fmt.Errorf("Baidu's console answered credit packs magpie can't read: %s", volcHead(raw))
	}
	type sum struct {
		total, left float64
		out         time.Time // the soonest end of a pack with credits left
		outLeft     float64
		any         bool
	}
	var gift, bought sum
	for _, p := range r.Items {
		kind := strings.ToLower(p.PackType)
		end, hasEnd := qianfanTime(p.ExpiresAt)
		var s *sum
		switch {
		case kind == "gift":
			if !hasEnd || !end.After(now) {
				continue
			}
			s = &gift
		case kind == "guoqing_lite" || kind == "guoqing_pro" || !strings.EqualFold(p.Status, "active"):
			continue
		default:
			if hasEnd && !end.After(now) {
				continue
			}
			s = &bought
		}
		total, ok := number(p.Total)
		if !ok || total < 0 {
			return nil, false, errors.New("Baidu's console told no amount for a credit pack")
		}
		left, ok := number(p.Remaining)
		if !ok {
			used, uok := number(p.Used)
			if !uok {
				return nil, false, errors.New("Baidu's console told no amount for a credit pack")
			}
			left = total - used
		}
		left = max(0, left)
		s.any = true
		s.total += total
		s.left += left
		if left > 0 && hasEnd {
			switch {
			case s.out.IsZero() || end.Before(s.out):
				s.out, s.outLeft = end, left
			case end.Equal(s.out):
				s.outLeft += left
			}
		}
		if left > 0 && qianfanTrue(p.IsUsable) {
			spare = true
		}
	}
	// bought packs are spent only under a plan (积分包需订购套餐才可抵扣), so
	// they never hold the account; the gift packs are its allowance when
	// it has no plan (not aside)
	for _, k := range []struct {
		name  string
		s     sum
		aside bool
	}{{"Gift credits", gift, aside}, {"Credit packs", bought, true}} {
		if !k.s.any {
			continue
		}
		w := QuotaWindow{Name: k.name, Unit: "credits", Amount: k.s.total - k.s.left, Limit: k.s.total, Aside: k.aside}
		if k.s.total > 0 {
			w.Used = max(0, min(100, w.Amount/k.s.total*100))
		} else {
			w.Used = 100
		}
		if !k.s.out.IsZero() {
			out := k.s.out
			w.RunsOutAt, w.RunsOut = &out, k.s.outLeft
		}
		ws = append(ws, w)
	}
	return ws, spare, nil
}

// qianfanTrue reads the console's flag: true, or "true" or 1.
func qianfanTrue(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return strings.EqualFold(x, "true") || x == "1"
	case float64:
		return x == 1
	}
	return false
}

// qianfanNow is the clock readQianfanPlan is read at, a var for tests.
var qianfanNow = time.Now

// qianfanPlanQuota is the Token Plan Personal of p's key in use as a
// card, read with the key's own sign-in, else the provider's
// (qianfanSessionOf).
func qianfanPlanQuota(ctx context.Context, p Provider) SubscriptionQuota {
	q := SubscriptionQuota{Provider: p.ID, Name: p.Name, Icon: p.Icon, Plan: "Token Plan", Windows: []QuotaWindow{}}
	entry, s, ok := qianfanSessionOf(p)
	if !ok {
		q.Error = errQianfanSession.Error()
		return q
	}
	raw, set, err := qianfanResource(ctx, s.Cookie)
	if errors.Is(err, errQianfanSession) {
		noteQianfan(entry, s.Cookie, true, nil)
	} else if err == nil && (len(set) > 0 || s.Ended != "") {
		noteQianfan(entry, s.Cookie, false, set)
	}
	if err != nil {
		q.Error = err.Error()
		return q
	}
	now := qianfanNow()
	plan, until, renew, w, err := readQianfanPlan(raw, now)
	if err != nil && !errors.Is(err, errQianfanNoPlan) {
		q.Error = err.Error()
		return q
	}
	noPlan := err != nil
	// the credit packs beside the plan, with the session as the plan's
	// read left it
	packs, spare, perr := qianfanPacks(ctx, mergeQianfanCookies(s.Cookie, set), now, !noPlan)
	if noPlan {
		// with no plan, Baidu spends the gift packs straight away; an
		// account with none of them, or none read, has nothing to show
		if perr != nil || len(packs) == 0 {
			q.Error = errQianfanNoPlan.Error()
			return q
		}
		q.Windows = append(q.Windows, packs...)
		return q
	}
	q.Plan, q.Until, q.Renew = plan, until, renew
	// Baidu goes on to the packs once the month is used up
	w.Credits = spare
	q.Windows = append(q.Windows, w)
	if perr != nil {
		// not read is unknown, never no packs
		q.Windows = append(q.Windows, QuotaWindow{Name: "Credit packs", Text: true, Aside: true, Display: "Unknown"})
		return q
	}
	q.Windows = append(q.Windows, packs...)
	return q
}

// qianfanPacks reads the account's credit packs as the card's rows
// (readQianfanPacks), set aside from routing when the plan is the
// account's allowance.
func qianfanPacks(ctx context.Context, cookie string, now time.Time, aside bool) ([]QuotaWindow, bool, error) {
	raw, _, err := qianfanAsk(ctx, cookie, qianfanPackPath)
	if err != nil {
		return nil, false, err
	}
	return readQianfanPacks(raw, now, aside)
}

// qianfanAccount is one Baidu account among a provider's keys: the
// provider at the first key of it, the entry its sign-in is kept under,
// and the name its card goes by when there are several.
type qianfanAccount struct {
	p     Provider
	entry string
	name  string
}

// qianfanAccounts is the accounts p's keys in use are of, first to last:
// a key with its own sign-in (qianfanKeyEntry) is that account's, a key
// without one the provider's sign-in's. Keys of one sign-in are one
// account, read once. A provider whose keys all go by its own sign-in
// has the one unnamed card it always had; none when nothing is signed in.
func qianfanAccounts(p Provider) []qianfanAccount {
	keys := p.KeysOn()
	if len(keys) == 0 {
		if !QianfanSignedIn(p.ID) {
			return nil
		}
		return []qianfanAccount{{p: p, entry: p.ID}}
	}
	var out []qianfanAccount
	seen := map[string]bool{}
	for _, k := range keys {
		q := p
		q.setFirst(k)
		e, _, ok := qianfanSessionOf(q)
		if !ok || seen[e] {
			continue
		}
		seen[e] = true
		out = append(out, qianfanAccount{q, e, KeyShown(k.Name, k.Key)})
	}
	if len(out) == 1 {
		out[0].name = ""
	}
	return out
}

// qianfanCardTag is what the card of the sign-in kept under entry is kept
// on disk by (keepLast): the provider's id, as before keys had their own,
// else the entry.
func qianfanCardTag(entry string) string { return keyTag("qianfan", entry) }

// qianfanPlanQuotas is a card for each Token Plan Personal account in use
// that magpie has a sign-in for: one per provider, as two can be two
// accounts, and one per account among a provider's keys that carry their
// own (qianfanAccounts), named for the account's first key.
func qianfanPlanQuotas(ctx context.Context) []SubscriptionQuota {
	var jobs []qianfanAccount
	for _, p := range All() {
		if p.Hidden || p.Off || !QianfanPlan(p) {
			continue
		}
		for _, a := range qianfanAccounts(p) {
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
			out[i] = qianfanPlanQuota(a.p.Via(ctx), a.p)
			out[i].User = a.name
			if out[i].Error == "" {
				// what routing goes by, read just now (KeyAllowance)
				noteKeyAllowance(a.p, out[i].Windows, time.Now())
			}
			out[i] = keepReading(ctx, out[i], qianfanCardTag(a.entry))
			if a.name != "" {
				out[i].Key = keyID(a.p.Key) // the account's first key, which names it
			}
		}()
	}
	wg.Wait()
	return out
}
