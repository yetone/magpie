package provider

// A ChatGPT API subscription is a ChatGPT plan used through OpenAI's own
// API, as OpenAI's Sign in with ChatGPT lets an open-source app that runs
// on the user's machine (#933): the account's access token is sent to
// api.openai.com/v1/responses with the agent's own instructions, nothing of
// Codex's in it. It sits beside the Codex subscription, which signs in as
// Codex CLI and asks ChatGPT's Codex backend, and changes nothing of that.
//
// The sign-in registers magpie with OpenAI on the way (a public client,
// no secret): the browser is sent to OpenAI's authorize page as
// dynamic_agent_client, and comes back with the client id OpenAI issued
// beside the code, which the code, every refresh and the sign-out go with.
// ext_agent_host_id names this machine, the same every time. Each account
// keeps its own client id. Plus shares one usage limit (five hours)
// between ChatGPT and every app it is used in; OpenAI says how much is left
// only at chatgpt.com/settings/usage.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/lazyre"
)

// ChatGPTAPIID is the subscription's id, as a provider and in logins.json.
const ChatGPTAPIID = "chatgpt-api"

// Where OpenAI's sign-in and API are; vars so tests can point them
// elsewhere. siwcResource is what the token is for, whichever API answers.
var (
	siwcIssuer       = "https://auth.openai.com"
	siwcAuthorizeURL = "https://auth.openai.com/api/accounts/authorize"
	siwcTokenURL     = "https://auth.openai.com/api/accounts/oauth/token"
	siwcAPI          = "https://api.openai.com/v1"
	// siwcCallbackAddr is where the browser is sent back to first, as
	// OpenAI's own apps are; another port when that one is busy (a Codex
	// sign-in waiting there), only the port of a loopback address may vary
	siwcCallbackAddr = "127.0.0.1:1455"
)

const (
	siwcResource = "https://api.openai.com/v1"
	// siwcDynamicClient registers the app on its first sign-in
	siwcDynamicClient = "dynamic_agent_client"
	siwcAgentName     = "magpie"
	// siwcDirectScope lets the token be sent to api.openai.com itself
	siwcDirectScope = "chatgpt.tokens.use.direct"
	siwcScopes      = "openid profile email offline_access resource.invoke " + siwcDirectScope
	// siwcMargin is how long before it expires a token is refreshed, so no
	// request starts with one about to
	siwcMargin = 3 * time.Minute
	// SIWCUsageURL is where a ChatGPT account's usage is shown
	SIWCUsageURL = "https://chatgpt.com/settings/usage"
)

var siwcClient = &http.Client{Timeout: 30 * time.Second, CheckRedirect: KeepsCredentials}

// siwcNoUsage is what a ChatGPT API account's usage line says when no
// Codex sign-in of the same ChatGPT account is known (siwcTwin): OpenAI's
// API tells no plan usage, and Codex's backend does. It used to send the
// user to add the account again as ChatGPT (tmr11235 on X: signed in to
// Codex with it already); a Codex sign-in is found by itself now.
const siwcNoUsage = "a ChatGPT API account's usage isn't told through OpenAI's API, only at " + SIWCUsageURL + "; magpie shows it here while Codex is signed in to the same ChatGPT account"

// ErrSIWCSignIn is an account OpenAI no longer refreshes: it must be
// signed in again.
var ErrSIWCSignIn = errors.New("the ChatGPT sign-in has expired — sign in again")

// siwcCreds is what a sign-in leaves: the client id OpenAI issued, this
// machine's id it was issued for, who signed in and the tokens.
type siwcCreds struct {
	ClientID string    `json:"clientId"`
	HostID   string    `json:"hostId"`
	Subject  string    `json:"sub,omitempty"`
	Email    string    `json:"email,omitempty"`
	IDToken  string    `json:"idToken,omitempty"`
	Access   string    `json:"access"`
	Refresh  string    `json:"refresh"`
	Expires  time.Time `json:"expires"`
	Scopes   []string  `json:"scopes,omitempty"`
}

func siwcSaved(l savedLogin) (siwcCreds, bool) {
	var c siwcCreds
	if json.Unmarshal(l.Auth, &c) != nil || c.ClientID == "" || c.Refresh == "" {
		return siwcCreds{}, false
	}
	return c, true
}

func siwcSide() []sideLogin {
	return sideLogins(ChatGPTAPIID, "", func(l savedLogin) bool {
		_, ok := siwcSaved(l)
		return ok
	})
}

// siwcLoginList lists the accounts, one OpenAI no longer refreshes said
// on its row (siwcRefresh's Lapsed), which then offers Sign in again: the
// lapse was kept, and shown nowhere but on a failed request.
func siwcLoginList() []Login {
	ls := siwcSide()
	for i := range ls {
		if ls[i].Lapsed == "" {
			ls[i].Lapsed = ls[i].saved.Lapsed
		}
		if c, ok := siwcSaved(ls[i].saved); ok {
			ls[i].Until = chatgptUntil(time.Now(), c.IDToken, c.Access)
		}
	}
	return loginsOf(ls)
}

func switchSIWCLogin(user string) error { return switchSideLogin(ChatGPTAPIID, user, siwcSide()) }

func setSIWCLoginOn(user string, on bool) error {
	return setSideLoginOn(ChatGPTAPIID, user, on, siwcSide())
}

// forgetSIWCLogin removes an account, and has OpenAI revoke its refresh
// token: signed out, it is gone there too. The revoke leaves through the
// account's own proxy, as its sign-in and requests did (#1663), read
// before the account is forgotten.
func forgetSIWCLogin(user string) error {
	via := ViaLogin(context.Background(), ChatGPTAPIID, user)
	return forgetSideLogin(ChatGPTAPIID, user, siwcSide(), func(l savedLogin) {
		if c, ok := siwcSaved(l); ok {
			go func() {
				ctx, cancel := context.WithTimeout(via, 15*time.Second)
				defer cancel()
				_ = siwcRevoke(ctx, c)
			}()
		}
	})
}

// siwcName is the name a ChatGPT API account l goes by among the saved
// ones ls. OpenAI binds each client id it issues to one user and the
// workspace picked when it was registered, and asks for a record per
// client id: an email, and its sub, are the same in every workspace
// (developers.openai.com/siwc). Kept by email alone, a sign-in to a second
// ChatGPT Business workspace of one email was written over the first's
// (AAAblwzw on X). A registration signed in to again (its client id saved)
// keeps the name it has; a new one takes its email, or, when another
// registration goes by that, the email with a number after it. A saved
// one whose credentials can't be read, so no one's registration, is taken
// over by name, as before. Other agents' names are left as they are.
func siwcName(ls []savedLogin, l savedLogin) string {
	c, ok := siwcSaved(l)
	if l.Agent != ChatGPTAPIID || !ok {
		return l.User
	}
	for _, x := range ls {
		if xc, ok := siwcSaved(x); ok && x.Agent == ChatGPTAPIID && xc.ClientID == c.ClientID {
			return x.User
		}
	}
	taken := func(name string) bool {
		return slices.ContainsFunc(ls, func(x savedLogin) bool {
			_, ok := siwcSaved(x)
			return ok && x.Agent == ChatGPTAPIID && strings.EqualFold(x.User, name)
		})
	}
	name := l.User
	for n := 2; taken(name); n++ {
		name = fmt.Sprintf("%s · %d", l.User, n)
	}
	return name
}

func siwcLookup(user string) (siwcCreds, bool) {
	loginsMu.Lock()
	defer loginsMu.Unlock()
	for _, l := range readLogins() {
		if l.Agent == ChatGPTAPIID && strings.EqualFold(l.User, user) {
			return siwcSaved(l)
		}
	}
	return siwcCreds{}, false
}

// siwcHostID is this machine's id for OpenAI, made once and kept.
func siwcHostID() (string, error) {
	path := filepath.Join(appdir.Config(), "chatgpt-api-host")
	if b, err := os.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(b)); strings.HasPrefix(id, "urn:uuid:") {
			return id, nil
		}
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80 // a version 4 UUID
	h := hex.EncodeToString(b)
	id := "urn:uuid:" + h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	return id, os.WriteFile(path, []byte(id+"\n"), 0o600)
}

// ---- the sign-in ------------------------------------------------------------

// listenSIWCCallback takes the port the browser is sent back to.
func listenSIWCCallback() (net.Listener, error) {
	if ln, err := net.Listen("tcp", siwcCallbackAddr); err == nil {
		return ln, nil
	}
	return net.Listen("tcp", "127.0.0.1:0")
}

// siwcAuthorize is OpenAI's page the sign-in opens. A new account
// registers magpie (dynamic_agent_client, named magpie); one signed in to
// again (again, its saved credentials) goes with the client id OpenAI
// issued it and the hints that pick the same account, as OpenAI asks:
// signing in again makes no new client.
func siwcAuthorize(redirect, state, nonce, challenge, hostID string, again siwcCreds) string {
	q := url.Values{}
	if again.ClientID != "" {
		q.Set("client_id", again.ClientID)
		if siwcHintLive(again.IDToken) {
			q.Set("id_token_hint", again.IDToken)
		}
		if again.Email != "" {
			q.Set("login_hint", again.Email)
		}
	} else {
		q.Set("client_id", siwcDynamicClient)
		q.Set("agent_name_hint", siwcAgentName)
	}
	q.Set("ext_agent_host_id", hostID)
	q.Set("response_type", "code")
	q.Set("redirect_uri", redirect)
	q.Set("resource", siwcResource)
	q.Set("scope", siwcScopes)
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	return siwcAuthorizeURL + "?" + q.Encode()
}

// siwcHintLive is whether an ID token can go as id_token_hint: one past
// its exp is left out (login_hint still names the account), so a sign-in
// again long after the last one never hangs on a stale hint.
func siwcHintLive(idToken string) bool {
	if idToken == "" {
		return false
	}
	exp, ok := jwtClaims(idToken)["exp"].(float64)
	return ok && time.Unix(int64(exp), 0).After(time.Now().Add(time.Minute))
}

// siwcDone finishes a sign-in whose browser came back with q.
func (s *signInFlow) siwcDone(ctx context.Context, w http.ResponseWriter, q url.Values) {
	clientID := strings.TrimSpace(q.Get("client_id"))
	var err error
	if s.clientID != "" {
		// signed in again: OpenAI may leave the client id out, and one
		// other than the account's is not taken in its place
		if clientID != "" && clientID != s.clientID {
			err = errors.New("ChatGPT sign-in: OpenAI answered for another client than this account's; start it again")
		}
		clientID = s.clientID
	}
	var user, plan string
	if err == nil {
		user, plan, err = siwcSignedIn(ctx, q.Get("code"), clientID, s.verifier, s.redirect, s.nonce, s.hostID, s.subject)
	}
	if err != nil {
		s.finish(SignInState{State: "failed", Error: err.Error()})
		signInPage(w, false, "Sign-in didn't finish", err.Error())
		return
	}
	s.finish(SignInState{State: "done", User: user, Plan: plan, Using: strings.EqualFold(activeOf(siwcSide()), user)})
	signInPage(w, true, "You're signed in", fmt.Sprintf("%s is added to magpie. You can close this tab.", user))
}

// siwcSignedIn trades the code for the account's tokens and keeps it.
// subject, when set, is the account signed in to again: another one
// signed in in the browser keeps nothing.
func siwcSignedIn(ctx context.Context, code, clientID, verifier, redirect, nonce, hostID, subject string) (user, plan string, err error) {
	if clientID == "" {
		return "", "", errors.New("ChatGPT sign-in: OpenAI didn't finish registering magpie (no client id came back); start it again")
	}
	tok, err := siwcPostToken(ctx, url.Values{"grant_type": {"authorization_code"}, "client_id": {clientID},
		"code": {code}, "code_verifier": {verifier}, "redirect_uri": {redirect}, "resource": {siwcResource}})
	if err != nil {
		return "", "", fmt.Errorf("ChatGPT sign-in: %w", err)
	}
	if tok.IDToken == "" {
		return "", "", errors.New("ChatGPT sign-in: OpenAI sent no ID token")
	}
	c, err := siwcFromToken(tok, siwcCreds{ClientID: clientID, HostID: hostID})
	if err != nil {
		return "", "", fmt.Errorf("ChatGPT sign-in: %w", err)
	}
	id := jwtClaims(tok.IDToken)
	if err := siwcCheckID(id, clientID, nonce); err != nil {
		return "", "", fmt.Errorf("ChatGPT sign-in: %w", err)
	}
	c.Subject, c.Email = claimString(id, "sub"), claimString(id, "email")
	if subject != "" && c.Subject != subject {
		return "", "", fmt.Errorf("ChatGPT sign-in: %s signed in, not the account being signed in to again; add it as a new account instead", firstNonEmpty(c.Email, "another account"))
	}
	user = firstNonEmpty(c.Email, c.Subject)
	if user == "" {
		return "", "", errors.New("ChatGPT sign-in: OpenAI didn't say which account signed in")
	}
	plan = siwcPlan(c)
	auth, err := json.Marshal(c)
	if err != nil {
		return "", "", err
	}
	l := savedLogin{Agent: ChatGPTAPIID, User: user, Plan: plan, Auth: auth}
	if err := keepLogin(ctx, func() error {
		return addSideLoginNamed(&l, "", func(savedLogin) {})
	}); err != nil {
		return "", "", err
	}
	user = l.User // another workspace of the same email reads apart (siwcName)
	// signed in again: whatever OpenAI refused before is over
	_ = editSideLogin(ChatGPTAPIID, user, func(ls []savedLogin, i int) ([]savedLogin, error) {
		ls[i].Lapsed = ""
		return ls, nil
	})
	forgetAccountCaches()
	// the account's own list, so the picker has it before its first request
	if ms, err := siwcFetchModels(ctx, user); err == nil {
		_ = siwcSaveList(user, ms)
	}
	return user, plan, nil
}

// siwcCheckID checks the ID token is this sign-in's: OpenAI's, for the
// client it issued, with the nonce the sign-in sent, not expired.
func siwcCheckID(id map[string]any, clientID, nonce string) error {
	if id == nil {
		return errors.New("OpenAI sent an unreadable ID token")
	}
	if iss := claimString(id, "iss"); strings.TrimRight(iss, "/") != strings.TrimRight(siwcIssuer, "/") {
		return fmt.Errorf("the ID token is from %q, not OpenAI", iss)
	}
	aud := false
	switch v := id["aud"].(type) {
	case string:
		aud = v == clientID
	case []any:
		aud = slices.Contains(v, any(clientID))
	}
	if !aud {
		return errors.New("the ID token is for another app")
	}
	if claimString(id, "nonce") != nonce {
		return errors.New("the ID token isn't this sign-in's")
	}
	if exp, ok := id["exp"].(float64); ok && time.Unix(int64(exp), 0).Before(time.Now().Add(-time.Minute)) {
		return errors.New("the ID token has expired")
	}
	return nil
}

// siwcPlan is the ChatGPT plan a token names, "" when none does.
func siwcPlan(c siwcCreds) string {
	for _, t := range []string{c.IDToken, c.Access} {
		if p := claimString(jwtClaims(t), "https://api.openai.com/auth", "chatgpt_plan_type"); p != "" {
			return p
		}
	}
	return ""
}

// siwcTokenReply is the token endpoint's answer.
type siwcTokenReply struct {
	Access    string  `json:"access_token"`
	Refresh   string  `json:"refresh_token"`
	IDToken   string  `json:"id_token"`
	ExpiresIn float64 `json:"expires_in"`
	Scope     string  `json:"scope"`
}

// siwcTokenError is the token endpoint's refusal, with its OAuth code.
type siwcTokenError struct {
	Status int
	Code   string
	Msg    string
}

func (e *siwcTokenError) Error() string {
	return strings.TrimSpace(fmt.Sprintf("%s %s", firstNonEmpty(e.Code, http.StatusText(e.Status)), e.Msg))
}

func siwcPostToken(ctx context.Context, form url.Values) (siwcTokenReply, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, siwcTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return siwcTokenReply{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := siwcClient.Do(req)
	if err != nil {
		return siwcTokenReply{}, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		var e struct {
			Error any    `json:"error"`
			Desc  string `json:"error_description"`
			Code  string `json:"code"`
		}
		_ = json.Unmarshal(b, &e)
		out := &siwcTokenError{Status: res.StatusCode, Code: e.Code, Msg: e.Desc}
		switch v := e.Error.(type) {
		case string:
			out.Code = firstNonEmpty(out.Code, v)
		case map[string]any:
			code, _ := v["code"].(string)
			msg, _ := v["message"].(string)
			out.Code, out.Msg = firstNonEmpty(out.Code, code), firstNonEmpty(out.Msg, msg)
		}
		if out.Code == "" && out.Msg == "" {
			out.Msg = APIError(b, res.Status)
		}
		return siwcTokenReply{}, out
	}
	var tok siwcTokenReply
	if err := json.Unmarshal(b, &tok); err != nil {
		return siwcTokenReply{}, fmt.Errorf("unreadable token answer: %w", err)
	}
	return tok, nil
}

// siwcFromToken is c with the tokens of a token answer in it.
func siwcFromToken(tok siwcTokenReply, c siwcCreds) (siwcCreds, error) {
	if tok.Access == "" || tok.Refresh == "" {
		return c, errors.New("OpenAI sent no token")
	}
	if tok.ExpiresIn <= 0 {
		return c, errors.New("OpenAI's token has no lifetime")
	}
	scopes := strings.Fields(tok.Scope)
	if !slices.Contains(scopes, siwcDirectScope) {
		return c, errors.New("OpenAI didn't grant magpie the use of the subscription through its API (" + siwcDirectScope + "): this ChatGPT account may not be eligible")
	}
	c.Access, c.Refresh, c.Scopes = tok.Access, tok.Refresh, scopes
	c.Expires = time.Now().Add(time.Duration(tok.ExpiresIn * float64(time.Second))).UTC()
	if tok.IDToken != "" {
		c.IDToken = tok.IDToken
	}
	return c, nil
}

// siwcDead are the refusals of a refresh token that will never work again.
var siwcDead = []string{"invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired",
	"refresh_token_invalidated", "refresh_token_reused"}

// siwcRefreshing keeps two requests from refreshing at once, in this
// magpie and across magpies (two run at once while a restart hands the
// gateway over): the refresh token rotates, and the second would send the
// one the first used up. The account is looked up again once it is held.
var siwcRefreshing = filelock.Mutex{Path: func() string { return loginsPath() + ".siwc.lock" }}

// siwcFresh is an account's credentials with an access token that isn't
// about to expire, refreshed when it is, or when force is set (OpenAI
// turned the one in hand away).
func siwcFresh(ctx context.Context, user string, force bool) (siwcCreds, error) {
	c, ok := siwcLookup(user)
	if !ok {
		return siwcCreds{}, fmt.Errorf("no ChatGPT account %q", user)
	}
	if !force && time.Until(c.Expires) > siwcMargin {
		return c, nil
	}
	siwcRefreshing.Lock()
	defer siwcRefreshing.Unlock()
	// refreshed by another request while this one waited
	n, ok := siwcLookup(user)
	if !ok {
		return siwcCreds{}, fmt.Errorf("no ChatGPT account %q", user) // removed meanwhile
	}
	if n.Refresh != c.Refresh && time.Until(n.Expires) > siwcMargin {
		return n, nil
	}
	c = n
	// what comes back, new tokens or a refusal, is about the sign-in sent
	// alone: signed in to again while the refresh was out, by this magpie
	// or another, the account keeps that one, which serves who asked
	sent := c.Refresh
	keep := func(f func(l *savedLogin)) (newer *siwcCreds, err error) {
		err = editSideLogin(ChatGPTAPIID, user, func(ls []savedLogin, i int) ([]savedLogin, error) {
			if n, ok := siwcSaved(ls[i]); ok && n.Refresh != sent {
				newer = &n
			}
			if newer != nil || f == nil {
				return nil, errUnchanged
			}
			f(&ls[i])
			return ls, nil
		})
		if errors.Is(err, errUnchanged) {
			err = nil
		}
		return newer, err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	tok, err := siwcPostToken(ctx, url.Values{"grant_type": {"refresh_token"}, "client_id": {c.ClientID},
		"refresh_token": {c.Refresh}, "resource": {siwcResource}})
	var te *siwcTokenError
	dead := errors.As(err, &te) && slices.Contains(siwcDead, te.Code)
	if err != nil {
		var mark func(l *savedLogin)
		if dead {
			mark = func(l *savedLogin) { l.Lapsed = user + "'s ChatGPT sign-in has expired — sign in again" }
		}
		if newer, _ := keep(mark); newer != nil {
			return *newer, nil
		}
	}
	if dead {
		return siwcCreds{}, fmt.Errorf("%s: %w", user, ErrSIWCSignIn)
	}
	if errors.As(err, &te) && te.Code == "invalid_client" {
		return siwcCreds{}, fmt.Errorf("ChatGPT: OpenAI no longer knows the client magpie registered for %s (%s) — sign in again", user, te.Error())
	}
	if err != nil {
		if !force && time.Until(c.Expires) > 0 {
			return c, nil // a hiccup: the token in hand still does
		}
		return siwcCreds{}, fmt.Errorf("ChatGPT token refresh: %w", err)
	}
	if c, err = siwcFromToken(tok, c); err != nil {
		return siwcCreds{}, fmt.Errorf("ChatGPT token refresh: %w", err)
	}
	auth, err := json.Marshal(c)
	if err != nil {
		return siwcCreds{}, err
	}
	newer, err := keep(func(l *savedLogin) {
		l.Auth, l.Lapsed = auth, ""
		if p := siwcPlan(c); p != "" {
			l.Plan = p
		}
	})
	if err != nil {
		return siwcCreds{}, err
	}
	if newer != nil {
		return *newer, nil // what the refresh gave is dropped
	}
	return c, nil
}

// siwcRevoke has OpenAI revoke an account's refresh token, at the
// revocation endpoint its discovery document names.
func siwcRevoke(ctx context.Context, c siwcCreds) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(siwcIssuer, "/")+"/.well-known/openid-configuration", nil)
	if err != nil {
		return err
	}
	res, err := siwcClient.Do(req)
	if err != nil {
		return err
	}
	var d struct {
		Revoke string `json:"revocation_endpoint"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&d)
	res.Body.Close()
	if err != nil || d.Revoke == "" {
		return errors.New("ChatGPT: OpenAI names no revocation endpoint")
	}
	form := url.Values{"token": {c.Refresh}, "token_type_hint": {"refresh_token"}, "client_id": {c.ClientID}}
	req, err = http.NewRequestWithContext(ctx, http.MethodPost, d.Revoke, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if res, err = siwcClient.Do(req); err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("ChatGPT sign-out: %s", res.Status)
	}
	return nil
}

// ---- models and requests ----------------------------------------------------

// siwcFetchModels is the account's model list: OpenAI's /v1/models for
// the token, the ones it lists for a picker, in its order.
func siwcFetchModels(ctx context.Context, user string) ([]catalog.Model, error) {
	c, err := siwcFresh(ctx, user, false)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(siwcAPI, "/")+"/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Access)
	res, err := siwcClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode != http.StatusOK {
		msg := "ChatGPT models: " + APIError(b, res.Status)
		if more := siwcExplain(res.StatusCode, b); more != "" {
			msg += " — " + more
		}
		return nil, errors.New(msg)
	}
	ms, hidden := parseSIWCModels(b)
	ms = siwcWithCodex(ms, hidden)
	if len(ms) == 0 {
		return nil, errors.New("ChatGPT lists no models for this account")
	}
	return ms, nil
}

// siwcWithCodex adds to the account's catalog the models Codex lists for a
// ChatGPT plan: the token is served as Codex on the plan (a model it can't
// run is "not supported when using Codex with a ChatGPT account"), and runs
// Codex's newest models the catalog leaves out (#933: gpt-6-luna,
// gpt-6-sol and gpt-6.1-sol ran, listed by neither). Codex's list is the
// one magpie's Codex subscription last fetched, else Codex CLI's cache; a
// model the catalog hides stays out.
func siwcWithCodex(ms []catalog.Model, hidden []string) []catalog.Model {
	codex, _, ok := catalog.Live("codex")
	if !ok {
		codex = catalog.Codex()
	}
	for _, m := range codex {
		if m.ID == "" || strings.Contains(m.ID, "/") || slices.Contains(hidden, m.ID) || slices.ContainsFunc(ms, func(o catalog.Model) bool { return o.ID == m.ID }) {
			continue
		}
		// Codex's tiers are the ChatGPT backend's: OpenAI's API names its
		// own for the sign-in, or none (siwcTiers)
		m.Provider, m.APIs, m.Tiers = "openai", []string{string(Responses)}, nil
		ms = append(ms, m)
	}
	return ms
}

// siwcSaveList keeps the list OpenAI gave user: the subscription's, and
// the account's own, which says its plan's speeds (siwcTiers), as Codex's
// accounts keep theirs.
func siwcSaveList(user string, ms []catalog.Model) error {
	_ = catalog.SaveLive(accountModels(ChatGPTAPIID, user), siwcAPI, ms)
	return catalog.SaveLive(ChatGPTAPIID, siwcAPI, ms)
}

// siwcTiers are the service tiers OpenAI's API serves model at for each
// ChatGPT API account in use, by its list for the sign-in (#7493): the
// account's own, else the subscription's last. A tier one of them lacks,
// or one whose list was never read, is offered on none: a pick may go out
// on any of them.
func siwcTiers(model string) []string {
	var out []string
	read := false
	for _, l := range siwcSide() {
		if !l.On {
			continue
		}
		ms, _, ok := catalog.Live(accountModels(ChatGPTAPIID, l.User))
		if !ok {
			if ms, _, ok = catalog.Live(ChatGPTAPIID); !ok {
				return nil
			}
		}
		var ts []string
		if i := slices.IndexFunc(ms, func(m catalog.Model) bool { return m.ID == model }); i >= 0 {
			ts = ms[i].Tiers
		}
		if !read {
			out, read = slices.Clone(ts), true
			continue
		}
		out = slices.DeleteFunc(out, func(t string) bool { return !slices.Contains(ts, t) })
	}
	return out
}

// parseSIWCModels gives the catalog's models to list, and the slugs of
// those it hides.
func parseSIWCModels(b []byte) (out []catalog.Model, hidden []string) {
	var list struct {
		Models []struct {
			Slug        string   `json:"slug"`
			DisplayName string   `json:"display_name"`
			Visibility  string   `json:"visibility"`
			Input       []string `json:"input_modalities"`
			Levels      []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
			Context int `json:"context_window"`
			Max     int `json:"max_context_window"`
			Tiers   []struct {
				ID string `json:"id"`
			} `json:"service_tiers"`
		} `json:"models"`
	}
	if json.Unmarshal(b, &list) != nil {
		return nil, nil
	}
	for _, m := range list.Models {
		if m.Slug == "" {
			continue
		}
		if m.Visibility != "" && m.Visibility != "list" {
			hidden = append(hidden, m.Slug)
			continue
		}
		mm := catalog.Model{ID: m.Slug, Name: m.DisplayName, Provider: "openai", Context: m.Context, APIs: []string{string(Responses)}}
		if m.Max > m.Context {
			mm.MaxContext = m.Max
		}
		if m.Input != nil {
			yes := slices.Contains(m.Input, "image")
			mm.ImageInput, mm.Images = &yes, yes
			// every kind it lists, audio too, not image alone: a model
			// Codex sends a sound to (gpt-6.3-astra) is listed as one
			// that takes it, and the gateway sends it one (takesAudio)
			mm.InputModalities = catalog.Kinds(m.Input)
		}
		for _, l := range m.Levels {
			mm.Efforts = append(mm.Efforts, l.Effort)
		}
		// the speeds OpenAI serves the model at for this sign-in, as
		// Codex's list says them (#7493): what siwcTiers offers
		for _, t := range m.Tiers {
			if t.ID != "" {
				mm.Tiers = append(mm.Tiers, t.ID)
			}
		}
		out = append(out, mm)
	}
	return out, hidden
}

// siwcDropped are the Responses fields Sign in with ChatGPT refuses: the
// request goes without them. previous_response_id too: nothing is stored,
// so the whole conversation is sent each time.
var siwcDropped = []string{"background", "conversation", "max_output_tokens", "max_tool_calls", "metadata",
	"moderation", "multi_agent", "prompt", "prompt_cache_retention", "safety_identifier", "temperature",
	"top_logprobs", "top_p", "truncation", "user", "previous_response_id"}

// siwcHostedTools are the tools OpenAI runs itself that it won't run for
// a ChatGPT token: a request offering one is refused whole.
var siwcHostedTools = []string{"image_generation", "file_search", "code_interpreter", "computer_use",
	"computer_use_preview", "computer", "mcp", "tool_search"}

// siwcBody makes a Responses request one Sign in with ChatGPT takes:
// stored nowhere and streamed, without the fields and tools it refuses,
// and a system message as the developer one it takes in its place. The
// instructions stay the agent's own.
func siwcBody(body []byte) []byte {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil {
		return body
	}
	for _, k := range siwcDropped {
		delete(m, k)
	}
	m["store"], m["stream"] = false, true
	switch in := m["input"].(type) {
	case string:
		m["input"] = []any{map[string]any{"type": "message", "role": "user",
			"content": []any{map[string]any{"type": "input_text", "text": in}}}}
	case []any:
		for _, it := range in {
			item, ok := it.(map[string]any)
			if !ok {
				continue
			}
			if item["role"] == "system" {
				item["role"] = "developer"
			}
			// Codex's Lite hands its tools over as an input item
			if tools, ok := item["tools"].([]any); ok && item["type"] == "additional_tools" {
				item["tools"] = siwcOwnTools(tools)
			}
		}
	}
	// the conversation is named, as on a Codex account: OpenAI keeps a
	// ChatGPT sign-in's cached prompt by it (#933)
	if k, _ := m["prompt_cache_key"].(string); k == "" {
		own, _ := m["instructions"].(string)
		input, _ := m["input"].([]any)
		if k = conversationKey(own, input); k != "" {
			m["prompt_cache_key"] = k
		}
	}
	// GPT-6.2 reads top-level instructions after the input, uncached
	// every turn: they go first in it (InstructionsAfterInput)
	if own, _ := m["instructions"].(string); own != "" {
		if model, _ := m["model"].(string); InstructionsAfterInput(model) {
			input, _ := m["input"].([]any)
			m["input"] = append([]any{DeveloperMessage(own)}, input...)
			delete(m, "instructions")
		}
	}
	if tools, ok := m["tools"].([]any); ok {
		if tools = siwcOwnTools(tools); len(tools) == 0 {
			delete(m, "tools")
			delete(m, "tool_choice")
		} else {
			m["tools"] = tools
		}
	}
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}

// siwcOwnTools is tools without those OpenAI would run itself.
func siwcOwnTools(tools []any) []any {
	return slices.DeleteFunc(tools, func(t any) bool {
		tm, _ := t.(map[string]any)
		typ, _ := tm["type"].(string)
		return slices.Contains(siwcHostedTools, typ)
	})
}

// siwcErrorCode is the code an API refusal names: error.code, or a
// detail's.
func siwcErrorCode(body []byte) (code, param string) {
	var e struct {
		Error struct {
			Code  string `json:"code"`
			Type  string `json:"type"`
			Param string `json:"param"`
		} `json:"error"`
		Detail any `json:"detail"`
	}
	if json.Unmarshal(body, &e) != nil {
		return "", ""
	}
	if e.Error.Code != "" {
		return e.Error.Code, e.Error.Param
	}
	switch d := e.Detail.(type) {
	case map[string]any:
		code, _ = d["code"].(string)
		param, _ = d["param"].(string)
		return code, param
	case string:
		for _, c := range []string{"subscription_sharing_", "chatpass_v2_"} {
			if i := strings.Index(d, c); i >= 0 {
				end := strings.IndexFunc(d[i:], func(r rune) bool { return !(r == '_' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') })
				if end < 0 {
					end = len(d) - i
				}
				return d[i : i+end], ""
			}
		}
	}
	return e.Error.Type, ""
}

// SIWCNotEligibleHint is what magpie adds to OpenAI's 403 for a ChatGPT
// account it won't let share its plan through the API
// (subscription_sharing_user_not_eligible, "The ChatGPT user is not
// eligible for subscription sharing.", zyh6036 on X: a Pro plan signed in
// fine, and every model's test said only OpenAI's words). OpenAI's
// recovery for it is to explain the restriction, not to repeat the
// request or sign in again, and to offer another way to pay: the same
// account works as the ChatGPT subscription, which signs in as Codex
// does. The gateway reads it as the account out (SIWCNotEligible), and
// the GUI words it in the reader's language (tHint).
const SIWCNotEligibleHint = "OpenAI doesn't let this ChatGPT account share its plan through OpenAI's API. It's the account, not the sign-in: signing in again won't change it. Add the same account as the ChatGPT subscription instead"

// siwcNotEligibleWords are OpenAI's words for that refusal, its code or
// its message, wherever they sit: a detail string, an error without its
// code, or an error event a stream carried.
var siwcNotEligibleWords = lazyre.New(`(?i)subscription_sharing_user_not_eligible|not eligible for subscription sharing`)

// SIWCNotEligible says status and body are OpenAI's refusal of a ChatGPT
// API account as not eligible for subscription sharing: a ruling on the
// account, which no other model or request changes.
//
// Only the code in its own field (error.code, detail.code) is read at any
// 4xx: OpenAI sets it, the caller can't. Words anywhere else, a detail
// string included, count only on the 403 that refusal is: OpenAI's 400 for
// a bad value quotes the value back ("Invalid value: '…'"), so any request
// through the gateway could carry the phrase into a 400 and switch the
// owner's account off until they checked it.
func SIWCNotEligible(status int, body []byte) bool {
	if status < 400 || status >= 500 {
		return false
	}
	if siwcFieldCode(body) == "subscription_sharing_user_not_eligible" {
		return true
	}
	return status == http.StatusForbidden && siwcNotEligibleWords.Match(body)
}

// siwcFieldCode is the code an error carries in a field of its own,
// error.code or detail.code; never one read out of a message.
func siwcFieldCode(body []byte) string {
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
		Detail any `json:"detail"`
	}
	if json.Unmarshal(body, &e) != nil {
		return ""
	}
	if e.Error.Code != "" {
		return e.Error.Code
	}
	if d, ok := e.Detail.(map[string]any); ok {
		code, _ := d["code"].(string)
		return code
	}
	return ""
}

// siwcExplain says what the user can do about a refusal of OpenAI's.
func siwcExplain(status int, body []byte) string {
	code, param := siwcErrorCode(body)
	switch {
	case code == "subscription_sharing_usage_limit_exceeded":
		return "the ChatGPT plan's usage limit, shared with ChatGPT and the other apps it is used in, is reached; see " + SIWCUsageURL
	case code == "subscription_sharing_usage_unavailable", code == "subscription_sharing_user_unavailable":
		return "OpenAI can't tell the account's usage right now; try again in a moment"
	case SIWCNotEligible(status, body):
		return SIWCNotEligibleHint
	case code == "subscription_sharing_unsupported_capability":
		if param != "" {
			return "a ChatGPT sign-in can't use " + param + " through OpenAI's API"
		}
		return "a ChatGPT sign-in can't use part of this request through OpenAI's API"
	case code == "subscription_sharing_route_not_supported":
		return "a ChatGPT sign-in can't use this endpoint of OpenAI's API"
	case code == "subscription_sharing_invalid_user":
		return "OpenAI no longer takes this ChatGPT sign-in; sign in again"
	case strings.HasPrefix(code, "chatpass_v2_"):
		return "ChatGPT refused the account (" + code + ")"
	case status == http.StatusUnauthorized:
		return "OpenAI turned the ChatGPT sign-in away; sign in again"
	}
	return ""
}

func siwcProvider(l Login) Provider {
	user := l.User
	a := &Account{Agent: ChatGPTAPIID, User: user, Plan: l.Plan, Stream: true}
	a.sign = func(ctx context.Context, req *http.Request, body []byte) error {
		c, err := siwcFresh(ctx, user, false)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.Access)
		if body != nil {
			sessionHeaders(req.Header, body)
		}
		return nil
	}
	a.body, a.uncapped = siwcBody, true
	// the GPT models' efforts and windows, for those its list leaves out
	a.models = catalog.Codex
	a.fetch = func(ctx context.Context) ([]catalog.Model, error) {
		ms, err := siwcFetchModels(ctx, user)
		if err != nil {
			return nil, err
		}
		return ms, siwcSaveList(user, ms)
	}
	a.explain = siwcExplain
	return Provider{ID: ChatGPTAPIID, Name: "ChatGPT API", Icon: "openai", Responses: siwcAPI,
		Website: "https://chatgpt.com", Account: a}
}

func siwcAccount() (Provider, bool) {
	ls := siwcLoginList()
	if len(ls) == 0 {
		return Provider{}, false
	}
	return siwcProvider(ls[0]), true
}

// SIWCForTest points the sign-in and the API at test servers.
func SIWCForTest(issuer, api string) func() {
	oldI, oldA, oldT, oldS := siwcIssuer, siwcAuthorizeURL, siwcTokenURL, siwcAPI
	siwcIssuer, siwcAuthorizeURL, siwcTokenURL, siwcAPI = issuer, issuer+"/api/accounts/authorize", issuer+"/api/accounts/oauth/token", api
	return func() { siwcIssuer, siwcAuthorizeURL, siwcTokenURL, siwcAPI = oldI, oldA, oldT, oldS }
}

// siwcAlsoOn is the ChatGPT API accounts in use behind the first; withOff,
// those turned off too, marked off.
func siwcAlsoOn(withOff bool) []Provider {
	var out []Provider
	for _, l := range siwcLoginList() {
		if !l.Active && (l.On || withOff) {
			out = append(out, offIf(siwcProvider(l), !l.On))
		}
	}
	return out
}
