package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
)

// magpie route <id> asks the running magpie why a request went where it
// did, an old one by its id alone, and prints it so it can be pasted in a
// report: no one's name, email or key unless --accounts asks for them, and
// nothing a vendor wrote reaches the terminal as a control (#10922).
func TestRouteCmd(t *testing.T) {
	groupsHome(t)
	at := time.Now().AddDate(0, 0, -9)
	rest := &gateway.Rest{Why: "rate", By: "vendor", Status: 429, Until: at.Add(time.Minute)}
	seat := func(id, account, who string) gateway.Weighed {
		return gateway.Weighed{ID: id, Provider: "rk", Name: "RK", Kind: "key", Who: who, AccountID: account, Model: "m"}
	}
	first, second, third := seat("s1", "k1", "bob@kelvarn.io"), seat("s2", "k2", "carol@kelvarn.io"), seat("s3", "k3", "dave@kelvarn.io")
	first.Known, first.Used = true, 41.6
	third.Budget = true
	kept := gateway.Route{ID: 7001, Time: at, Model: "smart", Effort: "high", Done: true, Status: 200, Served: "m-0910", Millis: 5400, TTFT: 2100, Sent: 1500, Retried: 1200, Own: 12,
		Affinity: &gateway.Affinity{Mode: "session", Why: "failed"},
		Order:    []gateway.Weighed{first, second}, Left: []gateway.Weighed{third},
		Tries: []gateway.Try{
			{ID: "s1", Model: "m", Effort: "high", Done: true, Status: 429, Millis: 1200, Fail: "rate", Error: "slow down\x1b[2J ops@kelvarn.io", Rest: rest},
			{ID: "s2", Model: "m", Effort: "medium", Wire: "m-upstream", Done: true, Status: 200, Millis: 4200, TTFT: 900},
		}}
	line, err := json.Marshal(kept)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(gateway.HistoryDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gateway.HistoryDir(), at.Format(time.DateOnly)+".jsonl"), append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(gateway.New().Handler())
	defer gw.Close()
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(gw.URL, "http://"))

	out, err := runOut(t, "route", "7001")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"route 7001 · " + at.Format(time.DateTime) + " · 200", "asked     smart · effort high", "sent      rk/m · effort medium · as m-upstream", "served    m-0910",
		"not kept on who answered last · failed", "1.2s in tries that failed · 12ms magpie's own · 1.5s until it was sent · 2.1s to the first token · 5.4s in all",
		"  1  rk/m · RK · rk/k1 · effort high\n     429 · rate limited · 1.2s · resting until " + at.Add(time.Minute).Format(time.DateTime) + ", rate limited\n     slow down",
		"  2  rk/m · RK · rk/k2 · effort medium\n     200 · 4.2s · first token 900ms\n",
		"\norder\n  1  rk/m · RK · rk/k1 · 42% used\n  2  rk/m · RK · rk/k2\n", "\nleft out\n     rk/m · RK · rk/k3 · its provider's budget is spent\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "kelvarn.io") || strings.Contains(out, "\x1b") {
		t.Errorf("it names someone, or passes a control on:\n%q", out)
	}

	out, err = runOut(t, "route", "7001", "--accounts")
	if err != nil || !strings.Contains(out, "rk/m · RK · bob@kelvarn.io · effort high") || !strings.Contains(out, "ops@kelvarn.io") || strings.Contains(out, "\x1b") {
		t.Errorf("--accounts: %v\n%q", err, out)
	}

	out, err = runOut(t, "route", "--json", "7001")
	var r gateway.SessionRoute
	if err != nil || json.Unmarshal([]byte(out), &r) != nil || r.ID != 7001 || len(r.Tries) != 2 || len(r.Order) != 2 || len(r.Left) != 1 || r.Left[0].Why != "budget" || strings.Contains(out, "@kelvarn.io") {
		t.Errorf("--json: %v\n%s", err, out)
	}

	for _, c := range []struct {
		args []string
		say  string
	}{
		{[]string{"route"}, "usage: magpie route <route id>"},
		{[]string{"route", "abc"}, "is not a route id"},
		{[]string{"route", "-5"}, "unknown argument -5"},
		{[]string{"route", "7001", "7002"}, "one route id at a time"},
		{[]string{"route", "7002"}, "no route 7002 here"},
	} {
		if out, err := runOut(t, c.args...); err == nil || !strings.Contains(err.Error(), c.say) {
			t.Errorf("magpie %s: %v %q", strings.Join(c.args, " "), err, out)
		}
	}
	if out, err := runOut(t, "route", "--help"); err != nil || !strings.Contains(out, "usage: magpie route <route id>") {
		t.Errorf("--help: %v %q", err, out)
	}
}

// An answer that isn't marked as this command's own (RouteAnswered) is never
// printed: a magpie from before redact=1 (v0.1.7293) names accounts, passes
// a vendor's words on as they came and finds only the last requests, one
// older still knows sessions alone, and v0.1.7293's own can't be told from
// theirs. They are told to restart, and not that the request isn't there.
// Another program on the port is no magpie to restart. A refusal is still
// told as it is, and so is none running.
func TestRouteCmdWithAnOlderOrNoGateway(t *testing.T) {
	groupsHome(t)
	status, body, root := 0, "", ""
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Write([]byte(root))
			return
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	defer old.Close()
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(old.URL, "http://"))
	const (
		magpie   = `{"name":"magpie","version":"0.1.7280"}`
		older    = "the running gateway is older than this command: restart magpie"
		cantTell = "can't tell: what answers on "
		today    = `{"route":{"id":7001,"time":"2026-12-24T06:00:00Z","asked":"rk/m","done":true,"status":200,"tries":[{"model":"rk/m","name":"RK","who":"bob@kelvarn.io","kind":"key","done":true,"status":429,"fail":"rate"}],"error":"slow down ops@kelvarn.io"}}`
		gone     = `{"error":{"code":null,"message":"no route 7001 here: it is no longer in the trace or the history","param":null,"type":"not_found_error"}}`
	)
	for name, c := range map[string]struct {
		root   string
		status int
		body   string
		say    string
	}{
		"v0.1.7280, one of today's": {magpie, 200, today, older},
		"v0.1.7280, an earlier one": {magpie, 404, gone, older},
		"v0.1.7293's own, masked":   {magpie, 200, `{"route":{"id":7001,"time":"2026-12-24T06:00:00Z","asked":"rk/m","done":true,"status":200,"tries":[{"model":"rk/m","name":"RK","account":"rk/k1","kind":"key","done":true,"status":200}],"order":[{"model":"rk/m","account":"rk/k1"}]}}`, older},
		"one with sessions alone":   {magpie, 200, `{"session":"s","seq":0,"route":null}`, older},
		"another program's 404":     {"<h1>kelvarn</h1>", 404, "<h1>kelvarn: no route</h1>", cantTell},
		"another program's page":    {"<h1>kelvarn</h1>", 200, "<h1>kelvarn: no route</h1>", cantTell},
		"another program's JSON":    {`{"name":"kelvarn"}`, 200, today, cantTell},
		"another program's refusal": {`{"name":"kelvarn"}`, 502, `{"error":{"message":"kelvarn: no route"}}`, cantTell},
	} {
		root, status, body = c.root, c.status, c.body
		for _, args := range [][]string{{"route", "7001"}, {"route", "7001", "--json"}, {"route", "7001", "--accounts"}} {
			out, err := runOut(t, args...)
			if err == nil || out != "" || !strings.Contains(err.Error(), c.say) || strings.Contains(err.Error(), "kelvarn") || strings.Contains(err.Error(), "no route") {
				t.Errorf("%s, %v: %v %q", name, args, err, out)
			}
		}
	}
	root, status, body = magpie, 403, `{"error":{"message":"not for this key"}}`
	if _, err := runOut(t, "route", "7001"); err == nil || !strings.Contains(err.Error(), "not for this key") {
		t.Errorf("a refusal: %v", err)
	}
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:1")
	if _, err := runOut(t, "route", "7001"); err == nil || !strings.Contains(err.Error(), "no magpie answers on") {
		t.Errorf("none: %v", err)
	}
}
