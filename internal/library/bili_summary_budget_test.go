package library

import (
	"testing"

	"github.com/tidwall/gjson"
)

// A summary sent to magpie's gateway gets a gateway model's time, not
// bili's 25s a target (百威 on Discord: Hy4 flash Free timed out at
// 25000ms on every compress, attempts=[t0:timeout], until the circuit
// breaker paused summaries). A budget the user wrote, any key of it, and
// a chain led by the user's own recipe are left alone.
func TestBiliSummaryGatewayBudget(t *testing.T) {
	model := "summary-fixture/deepseek-v4.1-flash"
	ours := `"magpie":{"baseUrl":"` + biliGatewayURL() + `","api":"openai","credentialRef":"magpie","models":{"` + model + `":{}}}`
	mine := `"mine":{"baseUrl":"http://127.0.0.1:1/v1","api":"openai","models":{"summary":{}}}`
	on := true
	pick := func() BiliChange { return BiliChange{Model: &model, Summary: &on} }
	nudge := func() BiliChange { return BiliChange{Nudge: &on} }
	own := "mine/summary"
	for _, c := range []struct {
		name   string
		file   string
		change func() BiliChange
		want   string // budget's raw JSON; "" for none
	}{
		{name: "new pick", file: `{}`, change: pick,
			want: `{"targetTimeoutMs":120000,"totalTimeoutMs":240000}`},
		// the reporter's file: picked before this, mended by one save of
		// any setting
		{name: "older pick, any save",
			file:   `{"providers":{` + ours + `},"compress":{"externalSummary":{"enabled":true,"targets":["magpie/` + model + `"]}}}`,
			change: nudge, want: `{"targetTimeoutMs":120000,"totalTimeoutMs":240000}`},
		{name: "user's budget",
			file:   `{"providers":{` + ours + `},"compress":{"externalSummary":{"enabled":true,"targets":["magpie/` + model + `"],"budget":{"targetTimeoutMs":30000}}}}`,
			change: pick, want: `{"targetTimeoutMs":30000}`},
		{name: "user's empty budget",
			file:   `{"providers":{` + ours + `},"compress":{"externalSummary":{"enabled":true,"targets":["magpie/` + model + `"],"budget":{}}}}`,
			change: nudge, want: `{}`},
		{name: "own recipe first",
			file:   `{"providers":{` + ours + `,` + mine + `},"compress":{"externalSummary":{"enabled":true,"targets":["magpie/` + model + `"]}}}`,
			change: func() BiliChange { return BiliChange{Target: &own} }},
		{name: "user's recipe named magpie",
			file:   `{"providers":{"magpie":{"baseUrl":"https://relay.example/v1","api":"openai","apiKeyEnv":"K","models":{"x":{}}}},"compress":{"externalSummary":{"enabled":true,"targets":["magpie/x"]}}}`,
			change: nudge},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := biliSummaryContextSandbox(t)
			write(t, p, c.file)
			if _, _, err := setBiliSettings(p, c.change()); err != nil {
				t.Fatal(err)
			}
			r := biliJSON(t, p)
			b := r.Get("compress.externalSummary.budget")
			got := ""
			if b.Exists() {
				got = gjson.Parse(b.Raw).Get("@pretty:{\"sortKeys\":true}|@ugly").Raw
			}
			if got != c.want {
				t.Errorf("budget = %s, want %s\n%s", got, c.want, r.Raw)
			}
		})
	}
}
