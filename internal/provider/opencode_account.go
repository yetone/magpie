package provider

// An OpenCode account, signed in to from magpie as OpenCode signs in to
// one, whose token signs the requests to Zen's free tier.
//
// Zen's free tier counts its free usage per account: a request signed
// with a key (a Go key, a Zen key) or with "public" is refused 429 "Free
// usage limit reached" where OpenCode, signed in to the user's account,
// is still served (CorrectRoad on X, v0.1.5592). OpenCode signed in sends
// the account's access token as its opencode provider's key
// (model-resolver's tokenSettings) and, from the Console's config asked
// with the token and the account's org (x-org-id), the x-opencode-org-id
// header. magpie signs in the same way, with OpenCode 2.4.4's device
// sign-in (packages/core/src/plugin/provider/opencode.ts, "OpenCode
// account"):
//
//  1. POST {console}/auth/device/code {client_id: "opencode-cli",
//     supports_org_scope: true} gives a device_code, the user_code and
//     the page to approve it on (verification_uri_complete, resolved
//     against the Console), with expires_in and interval;
//  2. POST {console}/auth/device/token {grant_type: device_code, …}
//     every interval answers {error: authorization_pending} until the
//     user approves (slow_down adds five seconds, any other error ends
//     it), then {access_token, refresh_token, expires_in, org_id};
//  3. GET {console}/api/user and {console}/api/orgs with the token name
//     the account and its org: org_id's, else the first org by name;
//  4. the token is refreshed, once it runs out within five minutes
//     (Credential.expiring), with POST {console}/auth/device/token
//     {grant_type: refresh_token, …}; a 400 invalid_grant ends the
//     sign-in ("Reconnect OpenCode Console to continue").
//
// The account is kept in opencode-account.json beside providers.json,
// readable by the user alone. There is one, as OpenCode keeps one active
// connection, and it signs every request to Zen's free tier, whichever
// OpenCode provider it comes from. Paid requests keep the provider's key.
// Signed out, or with a sign-in that ended, the free tier is asked as
// before.
//
// OpenCode's own sign-in (its opencode.db) is never read or written: a
// copy refreshed here would rotate OpenCode's refresh token and sign
// OpenCode out.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/redact"
)

// openCodeClientID is the client OpenCode signs in as.
const openCodeClientID = "opencode-cli"

// openCodeRefreshMargin is how long before it runs out a token is
// refreshed (Credential.expiring).
const openCodeRefreshMargin = 5 * time.Minute

// openCodeRefreshPause is how long a refresh that failed (not refused) is
// not tried again; the token goes on while it lasts.
const openCodeRefreshPause = 30 * time.Second

// openCodeAccount is the sign-in, as OpenCode keeps its oauth credential.
type openCodeAccount struct {
	Access  string `json:"access"`
	Refresh string `json:"refresh"`
	// Expires is when the access token runs out, in Unix milliseconds;
	// 0 when the Console said nothing.
	Expires   int64  `json:"expires"`
	Server    string `json:"server"`
	AccountID string `json:"accountId,omitempty"`
	Email     string `json:"email,omitempty"`
	OrgID     string `json:"orgId,omitempty"`
	OrgName   string `json:"orgName,omitempty"`
	// Ended: the Console refused the refresh token (invalid_grant), so
	// the account signs nothing until the user signs in again.
	Ended bool `json:"ended,omitempty"`
}

// openCodeAccountMu guards the file's writes.
var openCodeAccountMu sync.Mutex

// openCodeRefreshing lets one refresh run at a time; a request waits for
// it no longer than its own context.
var openCodeRefreshing = make(chan struct{}, 1)

// openCodeRefreshFailed is when a refresh last failed for want of an
// answer, under openCodeRefreshing.
var openCodeRefreshFailed time.Time

func openCodeAccountPath() string {
	return filepath.Join(filepath.Dir(Path()), "opencode-account.json")
}

// loadOpenCodeAccount is the sign-in, read once until the file changes:
// every request to Zen's free tier and every provider list asks it.
func loadOpenCodeAccount() (openCodeAccount, bool) {
	a, err := filememo.Read("opencode-account", openCodeAccountPath(), func(b []byte) (openCodeAccount, error) {
		var a openCodeAccount
		return a, json.Unmarshal(b, &a)
	})
	return a, err == nil && a.Access != ""
}

// readOpenCodeAccount is the file as it is now, for a write made from it;
// the caller holds openCodeAccountMu.
func readOpenCodeAccount() (openCodeAccount, bool) {
	b, err := os.ReadFile(openCodeAccountPath())
	if err != nil {
		return openCodeAccount{}, false
	}
	var a openCodeAccount
	if json.Unmarshal(b, &a) != nil {
		return openCodeAccount{}, false
	}
	return a, a.Access != ""
}

// saveOpenCodeAccount writes a, or removes the file for nil; the caller
// holds openCodeAccountMu.
func saveOpenCodeAccount(a *openCodeAccount) error {
	defer filememo.Forget()
	// what the Console gave a token no longer kept is let go; a token
	// kept keeps its answer, so a request turned away with it can still
	// be asked again without (openCodeConsoleStrip)
	if old, ok := readOpenCodeAccount(); ok && (a == nil || a.Access != old.Access) {
		defer openCodeConsoleForget(old.Access)
	}
	if a == nil {
		if err := os.Remove(openCodeAccountPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(openCodeAccountPath()), 0o700); err != nil {
		return err
	}
	if err := lastgood.KeepUnparsed(openCodeAccountPath(), lastgood.Into[openCodeAccount]); err != nil {
		return err
	}
	return writeFileAtomic(openCodeAccountPath(), b)
}

// OpenCodeAccountFor says p is an OpenCode provider whose free models the
// account signs: one at Zen or Go, magpie's own.
func OpenCodeAccountFor(p Provider) bool {
	c := p.openCodeCatalog()
	return c == "opencode" || c == "opencode-go"
}

// OpenCodeAccountState is the sign-in as the GUI shows it: never a token.
type OpenCodeAccountState struct {
	SignedIn bool   `json:"signedIn"`
	Email    string `json:"email,omitempty"`
	Org      string `json:"org,omitempty"`
	// Ended: the Console ended the sign-in; sign in again
	Ended bool `json:"ended,omitempty"`
}

// OpenCodeAccountNow is the sign-in, for the GUI.
func OpenCodeAccountNow() OpenCodeAccountState {
	a, ok := loadOpenCodeAccount()
	if !ok {
		return OpenCodeAccountState{}
	}
	return OpenCodeAccountState{SignedIn: true, Email: a.Email, Org: cmp.Or(a.OrgName, a.OrgID), Ended: a.Ended}
}

// SignOutOpenCodeAccount forgets the account. Its tokens are dropped
// here alone, as OpenCode's disconnect drops them: the Console has no
// revoke OpenCode calls.
func SignOutOpenCodeAccount() error {
	CancelOpenCodeSignIn()
	openCodeAccountMu.Lock()
	defer openCodeAccountMu.Unlock()
	return saveOpenCodeAccount(nil)
}

// openCodeConsoleTestOnly says a test binary would reach the real
// Console, which it never does.
func openCodeConsoleTestOnly() bool {
	return testing.Testing() && openCodeConsoleServer == openCodeConsoleDefault
}

// openCodeServer is the Console a sign-in is kept for, as OpenCode moves
// the old console host to the new one.
func openCodeServer(s string) string {
	s = strings.TrimSuffix(strings.TrimSpace(s), "/")
	if s == "" || s == "https://console.opencode.ai" {
		return strings.TrimSuffix(openCodeConsoleServer, "/")
	}
	return s
}

// openCodeConsoleJSON asks the Console as OpenCode does: JSON both ways,
// OpenCode's User-Agent, the token as bearer when there is one. The
// answer is read whole, up to 1MB.
func openCodeConsoleJSON(ctx context.Context, method, u, bearer string, in any) (int, []byte, error) {
	h := map[string]string{"accept": "application/json", "user-agent": OpenCodeUserAgent()}
	var body []byte
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, nil, err
		}
		body = b
		h["content-type"] = "application/json"
	}
	if bearer != "" {
		h["authorization"] = "Bearer " + bearer
	}
	res, err := openCodeConsoleDo(ctx, method, u, h, body)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, b, err
}

// openCodeTokenReply is the Console's device/token answer: a token, or
// an error.
type openCodeTokenReply struct {
	Access    string  `json:"access_token"`
	Refresh   string  `json:"refresh_token"`
	ExpiresIn float64 `json:"expires_in"`
	OrgID     *string `json:"org_id"`
	Error     string  `json:"error"`
	Detail    string  `json:"error_description"`
}

// a sign-in under way: there is one at a time
type openCodeFlow struct {
	url, code  string
	state, err string // "pending", "done" or "failed"
	cancel     context.CancelFunc
}

var openCodeFlows struct {
	sync.Mutex
	now *openCodeFlow
}

// openCodeSlowDown is what slow_down adds to the wait (OpenCode's 5s); a
// var for tests.
var openCodeSlowDown = 5 * time.Second

// StartOpenCodeSignIn starts a sign-in to the user's OpenCode account:
// the page to approve it on, in their browser, and the code it shows.
// magpie waits for the approval itself (OpenCodeSignInState).
func StartOpenCodeSignIn(ctx context.Context) (page, code string, err error) {
	if openCodeConsoleTestOnly() {
		return "", "", errors.New("a test never signs in at the real OpenCode Console")
	}
	server := openCodeServer("")
	status, raw, err := openCodeConsoleJSON(ctx, http.MethodPost, server+"/auth/device/code", "",
		map[string]any{"client_id": openCodeClientID, "supports_org_scope": true})
	if err != nil {
		return "", "", fmt.Errorf("couldn't reach OpenCode: %w", err)
	}
	var r struct {
		DeviceCode string  `json:"device_code"`
		UserCode   string  `json:"user_code"`
		Page       string  `json:"verification_uri_complete"`
		ExpiresIn  float64 `json:"expires_in"`
		Interval   float64 `json:"interval"`
	}
	if status/100 != 2 || json.Unmarshal(raw, &r) != nil || r.DeviceCode == "" || r.UserCode == "" || r.Page == "" {
		return "", "", fmt.Errorf("OpenCode didn't start a sign-in: %d %s", status, volcHead(raw))
	}
	base, _ := url.Parse(server + "/")
	pu, err := base.Parse(r.Page)
	if err != nil || pu.Scheme != "https" && pu.Scheme != "http" {
		return "", "", fmt.Errorf("OpenCode gave a sign-in page magpie won't open: %s", volcHead([]byte(r.Page)))
	}
	life := time.Duration(r.ExpiresIn) * time.Second
	if life <= 0 || life > 30*time.Minute {
		life = 10 * time.Minute
	}
	wait, cancel := context.WithTimeout(context.Background(), life)
	f := &openCodeFlow{url: pu.String(), code: r.UserCode, state: "pending", cancel: cancel}
	openCodeFlows.Lock()
	if old := openCodeFlows.now; old != nil && old.cancel != nil {
		old.cancel()
	}
	openCodeFlows.now = f
	openCodeFlows.Unlock()
	go func() {
		defer cancel()
		err := openCodeWait(wait, server, r.DeviceCode, devicePoll(int(r.Interval)))
		openCodeFlows.Lock()
		defer openCodeFlows.Unlock()
		if openCodeFlows.now != f {
			return // a newer sign-in, or one cancelled
		}
		if err != nil {
			f.state, f.err = "failed", redact.Scrub(err.Error())
			return
		}
		f.state = "done"
	}()
	return f.url, f.code, nil
}

// OpenCodeSignInState is how the sign-in under way goes: "pending",
// "done" or "failed" with why, or "" when none is.
func OpenCodeSignInState() (state, why string) {
	openCodeFlows.Lock()
	defer openCodeFlows.Unlock()
	if f := openCodeFlows.now; f != nil {
		return f.state, f.err
	}
	return "", ""
}

// CancelOpenCodeSignIn stops waiting on the sign-in.
func CancelOpenCodeSignIn() {
	openCodeFlows.Lock()
	defer openCodeFlows.Unlock()
	if f := openCodeFlows.now; f != nil {
		if f.cancel != nil {
			f.cancel()
		}
		openCodeFlows.now = nil
	}
}

// openCodeWait asks the Console whether the user approved the sign-in,
// until they have, it was refused, or it ran out, and keeps the account.
func openCodeWait(ctx context.Context, server, device string, every time.Duration) error {
	t := time.NewTimer(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return errors.New("the sign-in ran out before it was approved: sign in again")
			}
			return ctx.Err()
		case <-t.C:
		}
		status, raw, err := openCodeConsoleJSON(ctx, http.MethodPost, server+"/auth/device/token", "", map[string]any{
			"grant_type":  "urn:ietf:params:oauth:grant-type:device_code",
			"device_code": device,
			"client_id":   openCodeClientID,
		})
		if err != nil {
			if ctx.Err() == nil {
				t.Reset(every) // a dropped poll is asked again
			}
			continue
		}
		var r openCodeTokenReply
		if json.Unmarshal(raw, &r) != nil {
			return fmt.Errorf("OpenCode answered the sign-in %d %s", status, volcHead(raw))
		}
		switch {
		case r.Access != "":
			a, err := openCodeAccountOf(ctx, server, r)
			if err != nil {
				return err
			}
			openCodeAccountMu.Lock()
			err = saveOpenCodeAccount(&a)
			openCodeAccountMu.Unlock()
			return err
		case r.Error == "authorization_pending":
		case r.Error == "slow_down":
			every += openCodeSlowDown
		case r.Error == "access_denied":
			return errors.New("the sign-in was refused on OpenCode's page")
		case r.Error == "expired_token":
			return errors.New("the sign-in ran out before it was approved: sign in again")
		case r.Error != "":
			return fmt.Errorf("OpenCode ended the sign-in: %s", cmp.Or(r.Detail, r.Error))
		default:
			return fmt.Errorf("OpenCode answered the sign-in %d %s", status, volcHead(raw))
		}
		t.Reset(every)
	}
}

// openCodeOrg is one of the account's organizations, as /api/orgs lists it.
type openCodeOrg struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// openCodeAccountOf is the account a new token is for: who, from
// /api/user, and its org, from /api/orgs: the one the token names, else
// the first by name, then id (OpenCode's own pick).
func openCodeAccountOf(ctx context.Context, server string, r openCodeTokenReply) (openCodeAccount, error) {
	status, raw, err := openCodeConsoleJSON(ctx, http.MethodGet, server+"/api/user", r.Access, nil)
	var user struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	}
	if err != nil || status != 200 || json.Unmarshal(raw, &user) != nil || user.ID == "" {
		return openCodeAccount{}, fmt.Errorf("OpenCode didn't say whose account it signed in: %d %s", status, volcHead(raw))
	}
	status, raw, err = openCodeConsoleJSON(ctx, http.MethodGet, server+"/api/orgs", r.Access, nil)
	var orgs []openCodeOrg
	if err != nil || status != 200 || json.Unmarshal(raw, &orgs) != nil {
		return openCodeAccount{}, fmt.Errorf("OpenCode didn't list the account's organizations: %d %s", status, volcHead(raw))
	}
	slices.SortStableFunc(orgs, func(a, b openCodeOrg) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	a := openCodeAccount{Access: r.Access, Refresh: r.Refresh, Server: server, AccountID: user.ID, Email: user.Email}
	if r.ExpiresIn > 0 {
		a.Expires = time.Now().Add(time.Duration(r.ExpiresIn * float64(time.Second))).UnixMilli()
	}
	switch {
	case r.OrgID != nil && *r.OrgID != "":
		i := slices.IndexFunc(orgs, func(o openCodeOrg) bool { return o.ID == *r.OrgID })
		if i < 0 {
			return openCodeAccount{}, errors.New("the organization approved isn't one of the account's: sign in again")
		}
		a.OrgID, a.OrgName = orgs[i].ID, orgs[i].Name
	case len(orgs) > 0:
		a.OrgID, a.OrgName = orgs[0].ID, orgs[0].Name
	}
	return a, nil
}

// openCodeAccountToken is the account's access token and org, refreshed
// first when it runs out within five minutes; ok is false signed out, or
// when the sign-in ended or ran out unrefreshed, and the request goes as
// it would without it.
func openCodeAccountToken(ctx context.Context) (access, org string, ok bool) {
	a, ok := loadOpenCodeAccount()
	if !ok || a.Ended {
		return "", "", false
	}
	if !openCodeExpiring(a, time.Now()) {
		return a.Access, a.OrgID, true
	}
	got, err := openCodeRefresh(ctx, a.Access)
	if err == nil {
		return got.Access, got.OrgID, true
	}
	if errors.Is(err, errOpenCodeEnded) {
		return "", "", false
	}
	// a refresh that failed: the token goes while it lasts
	if a.Expires != 0 && time.Now().UnixMilli() < a.Expires {
		return a.Access, a.OrgID, true
	}
	return "", "", false
}

func openCodeExpiring(a openCodeAccount, now time.Time) bool {
	return a.Expires != 0 && a.Expires <= now.Add(openCodeRefreshMargin).UnixMilli()
}

// errOpenCodeEnded: signed out, or the Console ended the sign-in; its
// token is never sent again.
var errOpenCodeEnded = errors.New("OpenCode ended the sign-in: sign in again")

// openCodeRefresh refreshes the token that was had as had, unless another
// refresh already replaced it, as OpenCode refreshes a credential: a new
// access and refresh token, and the org the Console names. A 400
// invalid_grant ends the sign-in.
func openCodeRefresh(ctx context.Context, had string) (openCodeAccount, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case openCodeRefreshing <- struct{}{}:
	case <-ctx.Done():
		return openCodeAccount{}, ctx.Err()
	}
	defer func() { <-openCodeRefreshing }()
	openCodeAccountMu.Lock()
	a, ok := readOpenCodeAccount()
	openCodeAccountMu.Unlock()
	switch {
	case !ok:
		return openCodeAccount{}, errOpenCodeEnded
	case a.Ended:
		return openCodeAccount{}, errOpenCodeEnded
	case a.Access != had && !openCodeExpiring(a, time.Now()):
		return a, nil // refreshed while this waited
	case a.Refresh == "":
		return openCodeAccount{}, errors.New("the OpenCode sign-in has no refresh token")
	case time.Since(openCodeRefreshFailed) < openCodeRefreshPause:
		return openCodeAccount{}, errors.New("OpenCode's refresh failed a moment ago")
	case openCodeConsoleTestOnly():
		return openCodeAccount{}, errors.New("a test never refreshes at the real OpenCode Console")
	}
	status, raw, err := openCodeConsoleJSON(ctx, http.MethodPost, openCodeServer(a.Server)+"/auth/device/token", "", map[string]any{
		"grant_type":    "refresh_token",
		"refresh_token": a.Refresh,
		"client_id":     openCodeClientID,
	})
	var r openCodeTokenReply
	if err == nil && json.Unmarshal(raw, &r) != nil {
		err = fmt.Errorf("OpenCode answered the refresh %d %s", status, volcHead(raw))
	}
	if err == nil && status == http.StatusBadRequest && r.Error == "invalid_grant" {
		openCodeAccountMu.Lock()
		defer openCodeAccountMu.Unlock()
		if now, ok := readOpenCodeAccount(); ok && now.Refresh == a.Refresh {
			now.Ended = true
			_ = saveOpenCodeAccount(&now)
		}
		return openCodeAccount{}, errOpenCodeEnded
	}
	if err == nil && (status/100 != 2 || r.Access == "") {
		err = fmt.Errorf("OpenCode answered the refresh %d %s", status, volcHead(raw))
	}
	if err != nil {
		openCodeRefreshFailed = time.Now()
		return openCodeAccount{}, err
	}
	openCodeRefreshFailed = time.Time{}
	openCodeAccountMu.Lock()
	defer openCodeAccountMu.Unlock()
	now, ok := readOpenCodeAccount()
	if !ok || now.Refresh != a.Refresh {
		// signed out, or in again, while this asked
		return openCodeAccount{}, errors.New("the OpenCode sign-in changed")
	}
	now.Access = r.Access
	if r.Refresh != "" {
		now.Refresh = r.Refresh
	}
	now.Expires = 0
	if r.ExpiresIn > 0 {
		now.Expires = time.Now().Add(time.Duration(r.ExpiresIn * float64(time.Second))).UnixMilli()
	}
	if r.OrgID != nil && *r.OrgID != "" && *r.OrgID != now.OrgID {
		now.OrgID, now.OrgName = *r.OrgID, *r.OrgID
	}
	return now, saveOpenCodeAccount(&now)
}

// openCodeAccountRefused takes a 401 to a request signed with the
// account's token as the token gone, so the next request refreshes it
// first.
func openCodeAccountRefused(req *http.Request, res *http.Response) {
	if req == nil || res == nil || res.StatusCode != http.StatusUnauthorized || !zenFreeTier(req) {
		return
	}
	if !openCodeAccountSent(req) {
		return
	}
	sent := openCodeSentKey(req)
	openCodeAccountMu.Lock()
	defer openCodeAccountMu.Unlock()
	if now, ok := readOpenCodeAccount(); ok && now.Access == sent && now.Expires != 1 {
		now.Expires = 1 // runs out now: refreshed before it is sent again
		_ = saveOpenCodeAccount(&now)
	}
}

// openCodeAccountSent says req was signed with the account's token.
func openCodeAccountSent(req *http.Request) bool {
	sent := openCodeSentKey(req)
	a, ok := loadOpenCodeAccount()
	return ok && sent != "" && sent == a.Access
}

// openCodeSignWith puts the account's token on req in place of the key
// it was signed with, in every header the key went in.
func openCodeSignWith(req *http.Request, access string) {
	set := false
	for _, k := range []string{"x-api-key", "x-goog-api-key"} {
		if req.Header.Get(k) != "" {
			req.Header.Set(k, access)
			set = true
		}
	}
	if req.Header.Get("Authorization") != "" || !set {
		req.Header.Set("Authorization", "Bearer "+access)
	}
}

// bytesReader is a body for the Console's requests.
func bytesReader(b []byte) io.Reader {
	if b == nil {
		return nil
	}
	return bytes.NewReader(b)
}
