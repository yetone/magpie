package provider

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Codex signed in to a ChatGPT Free account is given no image generation
// tool, so the removal of the account it is signed in to signs it in to a
// Free one only when no other would do. An account whose plan isn't known
// isn't taken for Free, and the user's order picks among the rest.
func TestCodexForgetPrefersPaid(t *testing.T) {
	type account struct{ name, plan, state string }
	for _, c := range []struct {
		name  string
		saved []account // in the user's order; the one removed is not among them
		want  string
	}{
		{"a Free one first, a Plus one after it", []account{{"free", "free", "on"}, {"plus", "plus", "on"}}, "plus"},
		{"neither turned on", []account{{"free", "free", ""}, {"plus", "plus", ""}}, "plus"},
		{"the plan's name in capitals", []account{{"free", "Free", "on"}, {"plus", "plus", "on"}}, "plus"},
		{"a plan not known after a Free one", []account{{"free", "free", "on"}, {"unknown", "", "on"}}, "unknown"},
		{"a plan not known before a paid one keeps its place", []account{{"unknown", "", "on"}, {"plus", "plus", "on"}}, "unknown"},
		{"the user's order among paid ones", []account{{"free", "free", "on"}, {"plus", "plus", "on"}, {"pro", "pro", "on"}}, "plus"},
		{"the other order among paid ones", []account{{"pro", "pro", "on"}, {"plus", "plus", "on"}, {"free", "free", "on"}}, "pro"},
		{"a paid one the user turned off stays off", []account{{"plus", "plus", ""}, {"free", "free", "on"}}, "free"},
		{"a paid one whose sign-in was refused", []account{{"plus", "plus", "lapsed"}, {"free", "free", "on"}}, "free"},
		{"only Free ones", []account{{"free", "free", "on"}, {"free2", "free", "on"}}, "free"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := signIn(t)
			in := func(name, plan string) {
				claims := map[string]any{"chatgpt_account_id": "acct-" + name}
				if plan != "" {
					claims["chatgpt_plan_type"] = plan
				}
				writeFile(t, filepath.Join(home, ".codex", "auth.json"), map[string]any{
					"auth_mode": "chatgpt",
					"tokens": map[string]any{
						"id_token":      fakeJWT(map[string]any{"email": name + "@example.com", "https://api.openai.com/auth": claims}),
						"access_token":  fakeJWT(map[string]any{"exp": float64(time.Now().Add(time.Hour).Unix())}),
						"refresh_token": "r-" + name, "account_id": "acct-" + name,
					},
				})
				rememberLogins(true)
			}
			for _, a := range c.saved {
				in(a.name, a.plan)
			}
			in("current", "pro")
			loginsMu.Lock()
			var ls []savedLogin
			saved := readLogins()
			for i, a := range append(c.saved, account{"current", "pro", "on"}) {
				for _, l := range saved {
					if l.User == a.name+"@example.com" {
						l.Order = i + 1
						l.On = a.state != ""
						if a.state == "lapsed" {
							l.Lapsed = "refused"
						}
						ls = append(ls, l)
					}
				}
			}
			err := writeLogins(ls)
			loginsMu.Unlock()
			if err != nil || len(ls) != len(c.saved)+1 {
				t.Fatalf("saved %d accounts of %d: %v", len(ls), len(c.saved)+1, err)
			}
			if err := ForgetLogin("codex", "current@example.com"); err != nil {
				t.Fatal(err)
			}
			live, _ := liveLogin("codex")
			if got, _, _ := strings.Cut(live.User, "@"); got != c.want {
				t.Fatalf("Codex is signed in to %q, want %q", got, c.want)
			}
		})
	}
}
