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
			min:    "0.2.76", // 0.2.76: ask as WorkBuddy AI 5.12.5, with its Electron app's user agent on check-in, English credit reads and its build in /v2/report (plugins#2732); 0.2.73: normalize unsupported file/input_file/document/input_audio content blocks before /v2/chat/completions (plugins#2573); 0.2.72: ask as WorkBuddy 5.13.1 and keep revoked sign-ins out of routing (plugins#2564); 0.2.71: WorkBuddy AI checks in daily through its own /v2 meter, as China does, since its 5.12.5 turned the check-in on (plugins#2538); 0.2.70: a failed check-in read says what the reply's body said (plugins#2394); 0.2.69: a reply of a chat that offered tools that is only DeepSeek's closing tool-call tags (</｜｜DSML｜｜ invoke>, </｜｜DSML｜｜ calls>) ends as cut short, so magpie asks again or the next member, and the tags never reach the agent (plugins#2381); 0.2.68: a custom model's chat goes without X-Agent-Intent too, as the CLI's does (plugins#2320); 0.2.67: chats carry X-Private-Data: true, as WorkBuddy's CLI 2.181.0 sends it when the user's data is not used to optimize models; none on a custom model's chat, the model list or usage (plugins#2313); 0.2.66: chats carry the current desktop apps' client headers (WorkBuddy 5.12.3, WorkBuddy AI 5.12.4, CLI 2.181.0, openai 7.39.0), read from the vendor's own builds (plugins#2312); 0.2.63: a renewal a request makes is made under magpie's renewal lock (client.auth.lock), so two plugin hosts no longer spend one refresh token and get the sign-in revoked (12153; plugins#332, plugins#2156, #8763); the reasons for earlier mins are in this line's git history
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
