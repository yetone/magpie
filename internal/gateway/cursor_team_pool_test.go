package gateway

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// plugins#1785 (gtk96): a Cursor Team account whose Other Models pool was
// used up, with no on-demand, was refused cursor/auto-smart (Cursor
// Router, which counts against the pool of the model it routes to) with
// "Your team has reached its usage limit", while composer-2.5 and
// grok-4.7@500k answered in the same minute. The refusal rests auto-smart
// alone, not the account: its words and the plugin's numeric code say
// nothing of credit, and Other Models, which counts it, is a pool of some
// models only. The windows are those cursor 0.2.62's usage() returns at
// the reporter's reading (72.48% / 100% / 76.91% aside), the bodies the
// plugin's errorResponse, before and after 0.2.62 says which pool is out.
// 0.2.62's words name the model too, which rests it alone on their own
// (modelNamed), with no reading needed.
func TestCursorTeamOtherModelsOutRestsAutoAlone(t *testing.T) {
	now := time.Now()
	ends := now.Add(3 * 24 * time.Hour).UTC().Format(time.RFC3339)
	pool := `["auto","composer-2.5","grok-4.7@500k","grok-4.7","default","composer-2"]`
	usage := []byte(`{"windows":[` +
		`{"name":"Cursor Models","used":72.48,"resetsAt":"` + ends + `","span":604800,"models":` + pool + `},` +
		`{"name":"Other Models","used":100,"resetsAt":"` + ends + `","span":604800,"notModels":` + pool + `},` +
		`{"name":"Total","used":76.91,"resetsAt":"` + ends + `","span":604800,"aside":true}]}`)
	said := "usage limit reached: Your team has reached its usage limit: Please reach out to an admin to enable on-demand usage, or return on 12/4/2026 when your limit resets."
	hinted := strings.TrimSuffix(said, ".") + " — auto-smart routes to models this account's Other Models pool counts, and that pool is used up (100%). Its Cursor Models pool (72% used) still has room: pick one of its models by name (composer-2.5, grok-4.7@500k)"
	body := func(msg string) []byte {
		return []byte(`{"error":{"message":"` + msg + `","type":"cursor_error","code":429}}`)
	}

	for _, way := range []struct{ name, msg string }{{"cursor 0.2.61", said}, {"cursor 0.2.62", hinted}} {
		t.Run(way.name, func(t *testing.T) {
			old, oldAwait := allowances, awaitAllowance
			defer func() { allowances, awaitAllowance = old, oldAwait }()
			defer narrowing.Wait()
			fresh(t)
			al := map[string]provider.Allowance{"team@x.com": provider.PluginAllowanceForTest(usage, now)}
			allowances = func(string) map[string]provider.Allowance { return al }
			acct := func(model string) candidate {
				return candidate{p: provider.Provider{ID: "cursor", Account: &provider.Account{Agent: "plugin:cursor", User: "team@x.com"}}, model: model, rest: "cursor"}
			}
			s := &Server{}

			auto := acct("auto-smart")
			if why := failureOf(&auto, http.StatusTooManyRequests, body(way.msg)); why != failQuota {
				t.Fatalf("the refusal reads as %v, want out of quota", why)
			}
			r := s.restAfter(&auto, http.StatusTooManyRequests, http.Header{}, body(way.msg))
			if r.Why != failQuota || r.Key != auto.restID() {
				t.Fatalf("auto-smart refused rests %+v, want auto-smart alone out of quota", r)
			}
			if _, ok := restOf(auto.restKey()); ok {
				t.Fatal("auto-smart refused rests the whole account")
			}
			for _, m := range []string{"composer-2.5", "grok-4.7@500k", "auto"} {
				if _, ok := restingOf(acct(m)); ok {
					t.Fatalf("auto-smart refused rests %s, which Cursor Models counts", m)
				}
			}
			if _, ok := restingOf(auto); !ok {
				t.Fatal("auto-smart isn't resting after its refusal")
			}
		})
	}
}
