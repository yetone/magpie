package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

const (
	// inactiveBody and wafPage are what #10532's reporter was answered,
	// byte for byte and by the page's parts.
	inactiveBody = `{"error":{"code":"account_inactive","message":"account is not active","param":null,"type":"permission_error"}}`
	wafPage      = `405 <!doctypehtml><html lang="zh-cn"><head><meta charset="utf-8"><title>405</title></head><body><div data-spm="a3c0e"><script>var renderData = {"traceid":"0a0205ce17974925053943663e0072","lang":"cn"};</script><a href="https://errors.aliyun.com/error"></a><div id="block_message">_waf_</div></div></body></html>`
	outOfMoney   = `402 {"error":{"message":"insufficient balance","type":"insufficient_quota","code":"insufficient_balance"}}`
)

// The reporter's own case (#10532, baijiu666): a subscription of seven
// accounts, one met by a firewall's page, three not active, two out of
// balance and one that answers. Each request walked the inactive ones
// again, as two of them saying so took back each other's rest. They rest
// now, and the next request goes straight to the one that answers.
func TestInactiveAccountsRest(t *testing.T) {
	f := pluginGroup(t, "bonus", 7, false)
	f.says(func(key, _ string) string {
		switch key {
		case "k1":
			return wafPage
		case "k2", "k3", "k4":
			return inactiveBody
		case "k5", "k6":
			return outOfMoney
		}
		return ""
	})
	s := New()
	got, _ := f.turns(t, s, "conv-1", 1, 200)
	if first := strings.Fields(got[0]); len(first) != 7 || first[6] != "k7" {
		t.Fatalf("the first request asked %q, want each account once and k7 last", got[0])
	}
	for _, k := range []string{"k2", "k3", "k4"} {
		if r, ok := grokRest(t, f, k); !ok || r.Why != failRestricted || r.By != "restricted" || time.Until(r.Until) < restrictedRest-time.Minute {
			t.Errorf("%s rests %v %+v, want as one restricted", k, ok, r)
		}
	}
	for _, k := range []string{"k5", "k6"} {
		// the plugin lists free models beside this one, so it alone is out
		if rs := RestsUnder(f.pid + "@" + strings.ToLower(f.ids[k])); len(rs) != 1 || rs[0].Why != failCredit {
			t.Errorf("%s rests %+v, want out of credit as before", k, rs)
		}
	}
	got, _ = f.turns(t, s, "conv-1", 3, 200)
	wantAsked(t, "after it", got, "k7", "k7", "k7")
	got, _ = f.turns(t, s, "conv-2", 1, 200)
	wantAsked(t, "another conversation", got, "k7")

	// active again, Try now brings it back at once
	r, _ := grokRest(t, f, "k3")
	s.Unrest(r.Key)
	f.says(func(string, string) string { return "" })
	got, _ = f.turns(t, s, "conv-3", 1, 200)
	wantAsked(t, "tried again", got, "k3")
}

// Said by its code alone, by its sentence alone, or by both, to an agent of
// any protocol, an account not active rests, and its mates are still asked.
func TestInactiveAccountInEveryProtocol(t *testing.T) {
	f := pluginGroup(t, "bonus", 3, false)
	for _, a := range []struct{ path, body string }{
		{"/v1/messages", `{"model":"group/g","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/messages", `{"model":"group/g","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/responses", `{"model":"group/g","stream":true,"input":"hi"}`},
		{"/v1/chat/completions", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`},
	} {
		for name, said := range map[string]string{
			"both":     inactiveBody,
			"code":     `{"error":{"code":"account_inactive","message":"Contact support."}}`,
			"sentence": `{"error":{"message":"Account is not active.","type":"permission_error"}}`,
		} {
			f.again()
			f.says(func(key, _ string) string {
				if key != "k3" {
					return said
				}
				return ""
			})
			s := New()
			for i, want := range []string{"k1 k2 k3", "k3"} {
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", a.path, strings.NewReader(a.body)))
				if got := f.since(); rec.Code != 200 || got != want {
					t.Errorf("%s %s, request %d: %d, asked %q, want %q; tries %+v", a.path, name, i+1, rec.Code, got, want, lastRoute(s).Tries)
				}
			}
			for _, k := range []string{"k1", "k2"} {
				if r, ok := grokRest(t, f, k); !ok || r.Why != failRestricted || r.By != "restricted" {
					t.Errorf("%s %s: %s rests %v %+v", a.path, name, k, ok, r)
				}
			}
		}
	}
}

// Nothing else that isn't active is the account's, a body that says its
// credit, quota or rate is that whatever its code, and a 403 that says
// nothing of why is still one its mates' take back (plugins#243).
func TestOnlyTheAccountIsInactive(t *testing.T) {
	c := candidate{p: provider.Provider{ID: "bonus", Name: "Bonus"}, model: "m"}
	said := func(code, message string) string {
		return fmt.Sprintf(`{"error":{"code":%q,"message":%q,"type":"permission_error"}}`, code, message)
	}
	for _, x := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"the reporter's", 403, inactiveBody, failRestricted},
		{"at the top level", 403, `{"code":"ACCOUNT_INACTIVE","message":"no"}`, failRestricted},
		{"told by magpie", 403, `{"type":"error","error":{"type":"permission_error","message":"Bonus: account is not active (HTTP 403, account_inactive)"}}`, failRestricted},
		{"told by magpie, code alone", 403, `{"type":"error","error":{"type":"permission_error","message":"Bonus: Contact support. (HTTP 403, account_inactive, request id r1)"}}`, failRestricted},

		{"a model", 403, said("model_inactive", "model m is not active"), failOther},
		{"a key", 403, said("api_key_inactive", "API key is not active"), failOther},
		{"a project", 403, said("project_inactive", "project p is not active"), failOther},
		{"a service account", 403, said("forbidden", "service account is not active"), failOther},
		{"a longer sentence", 403, said("forbidden", "account is not active for model m"), failOther},
		{"the code in its words", 403, said("forbidden", `the tool said {"code":"account_inactive"}`), failOther},
		{"an account inactive in another field", 403, `{"error":{"message":"Forbidden","param":"account_inactive"}}`, failOther},
		{"Factory's, plugins#243", 403, `{"error":{"message":"Forbidden"}}`, failOther},
		{"OpenAI's billing", 403, said("billing_not_active", "Your account is not active, please check your billing details on our website."), ""},
		{"its credit", 403, said("account_inactive", "insufficient balance"), failCredit},
		{"its quota", 403, said("account_inactive", "You've hit your usage limit"), failQuota},
		{"its rate", 429, said("account_inactive", "Too many requests"), failRate},
		{"a server's fault", 500, inactiveBody, failOther},
	} {
		got := failureOf(&c, x.status, []byte(x.body))
		if x.want == "" && got == failRestricted || x.want != "" && got != x.want {
			t.Errorf("%s: reads as %q, want %q", x.name, got, x.want)
		}
		if plain := plainForbidden(&c, x.status, []byte(x.body)); plain != (x.status == 403 && got == failOther) {
			t.Errorf("%s: a plain 403 %v, read as %q", x.name, plain, got)
		}
		if riskRefused(&c, x.status, http.Header{}, []byte(x.body)) {
			t.Errorf("%s: walls off the provider's other accounts", x.name)
		}
	}
}
