package provider

import (
	"encoding/json"
	"errors"
	"time"
)

// WorkBuddy's and WorkBuddy AI's accounts on
// @magpie-community/opencode-workbuddy-auth (one package, a provider for
// each build). The desktop app's own sign-in goes as a marker ({source:
// "desktop"}, the package from 0.1.1 on): the plugin reads the app's file
// on each request, as the built-in does, so no refresh token is held by
// both. An account magpie signed in goes whole.
func init() {
	for _, w := range []*wbSite{wbCN, wbAI} {
		movers[w.id] = &mover{
			pkg:    "@magpie-community/opencode-workbuddy-auth",
			min:    "0.2.106", // 0.2.106: on Linux the China build signs in and chats as CodeBuddy's CLI (plugins#3155); 0.2.105: a conversation two accounts' sign-ins ended in goes to no third for ten minutes, and 0.2.104: a 401 that names no reason spends no refresh token (plugins#2156); 0.2.94: WorkBuddy AI's requests say 5.13.4 (plugins#3115); 0.2.93: a free model's ended window keeps its card and reads 0 until the next request, so free quota by expiry still has a time for it; 0.2.92: a tool schema whose $refs multiply is held to a bound, so it no longer holds up the plugin host; 0.2.90: an account refused once right after its sign-in was renewed is kept, and a read or a request that goes through takes its mark off (plugins#2156); 0.2.89: a refresh refused in words that don't end the sign-in is tried again instead of signing the account out (plugins#2156); 0.2.88: a usage read magpie makes by itself asks for the credits alone, the model lists at most every 30 minutes (plugins#2156); 0.2.87: kimi-k3.2-flash's 5-hour free window is on the usage card (plugins#2953); earlier mins in git history
			agents: []string{w.id},
			out: func() ([]Moving, error) {
				var out []Moving
				for _, a := range wbLogins(w) {
					m := Moving{User: a.User, ID: a.creds.UID, First: a.Active, On: a.On, Lapsed: a.Lapsed != "", Own: a.own, Plan: a.Plan}
					if a.own {
						m.Auth = map[string]any{"type": "oauth", "source": "desktop", "access": "", "refresh": "", "expires": 0,
							"accountId": a.User, "uid": a.creds.UID}
					} else {
						c := a.creds
						m.Auth = map[string]any{"type": "oauth", "access": c.Access, "refresh": c.Refresh, "expires": c.ExpiresAt,
							"accountId": a.User, "uid": c.UID, "domain": c.Domain}
						if c.RefreshExpiresAt > 0 {
							m.Auth["refreshExpiresAt"] = c.RefreshExpiresAt
						}
						if c.TokenType != "" {
							m.Auth["tokenType"] = c.TokenType
						}
					}
					out = append(out, m)
				}
				return out, nil
			},
			back: func(ls []savedLogin, user string, auth map[string]any) ([]savedLogin, string, error) {
				if str(auth["source"]) != "" {
					// the desktop app's: nothing of it was the plugin's
					return ls, firstNonEmpty(user, str(auth["accountId"])), nil
				}
				c := wbCreds{UID: str(auth["uid"]), Access: str(auth["access"]), Refresh: str(auth["refresh"]),
					ExpiresAt: msOf(auth["expires"]), RefreshExpiresAt: msOf(auth["refreshExpiresAt"]),
					Domain: str(auth["domain"]), TokenType: str(auth["tokenType"])}
				if c.UID == "" || c.Access == "" {
					return ls, "", errors.New(w.name + ": an unreadable plugin sign-in")
				}
				if user == "" {
					user = str(auth["accountId"])
				}
				i := backInto(&ls, w.id, user)
				b, err := json.Marshal(c)
				if err != nil {
					return ls, "", err
				}
				ls[i].Auth, ls[i].Lapsed, ls[i].Seen = b, "", time.Now().UTC().Truncate(time.Second)
				wbTokens.Lock()
				delete(wbTokens.m, w.id+"|"+c.UID)
				wbTokens.Unlock()
				return ls, ls[i].User, nil
			},
		}
	}
}

// msOf is a time in unix ms as JSON gave it.
func msOf(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	}
	return 0
}
