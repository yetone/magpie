package provider

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// magpie's log names a WorkBuddy account it tells of as signed out by the
// number the plugin's own lines give it (#2156): not its name, which is
// often a phone number, nor its id, enterprise or a token.
func TestWorkBuddySignInAlertLogNamesNoOne(t *testing.T) {
	for _, id := range []string{"workbuddy", "workbuddy-ai"} {
		t.Run(id, func(t *testing.T) {
			ctx, _, _ := timedWorld(t, id, nil)
			auth := map[string]any{"type": "oauth", "refresh": "refresh-tok", "access": "access-tok", "expires": 9e15,
				"accountId": "13800138000", "uid": "uid-of-13800138000", "enterpriseId": " ent-9 "}
			k, err := plugin.Import(ctx, id, auth)
			if err != nil {
				t.Fatal(err)
			}
			saveLogins(t, savedLogin{Agent: "plugin:" + id, User: "13800138000", Home: k, On: true, Lapsed: "signed out"})
			forgetAccountCaches()
			got := checkSignIns(filepath.Join(t.TempDir(), "alerts.json"), signInStates(), time.Now())
			if len(got) != 1 || got[0].User != "13800138000" {
				t.Fatalf("alerts: %+v", got)
			}
			line := got[0].logged()
			// sha256("sign-in\nuid-of-13800138000\nent-9"), as invalidKey
			// in the plugin's index.mjs makes it
			if !strings.HasSuffix(line, " sign-in a07cc137") || !strings.HasPrefix(line, "sign-in alert: lapsed ") {
				t.Errorf("the line: %q", line)
			}
			for _, secret := range []string{"138", "uid-of", "ent-9", "tok"} {
				if strings.Contains(line, secret) {
					t.Errorf("%q is in the line: %q", secret, line)
				}
			}
			// one the plugin has no number for is named by none
			for _, a := range []map[string]any{{"source": "desktop", "uid": "u"}, {"source": "key", "uid": "u"}, {"uid": "anonymous_1"}, {}, nil} {
				if n := workBuddyNumber(a); n != "" {
					t.Errorf("%v has number %q", a, n)
				}
			}
			if line := (SignInAlert{Provider: id, Name: "WorkBuddy", User: "13800138000", Kind: "lapsed"}).logged(); line != "sign-in alert: lapsed WorkBuddy" {
				t.Errorf("the line of an account with no number: %q", line)
			}
		})
	}
	// another provider's account is named as it was
	if line := (SignInAlert{Provider: "claude", Name: "Claude", User: "a@x.co", Kind: "ending"}).logged(); line != "sign-in alert: ending Claude a@x.co" {
		t.Errorf("Claude's line: %q", line)
	}
}
