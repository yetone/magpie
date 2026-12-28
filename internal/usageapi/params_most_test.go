package usageapi

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// A usage read's query has a limit: each pick is compared with those before
// it and with every call of the period, and a request's headers have room
// for more than 100,000 of them.
func TestUsageQueryHasALimit(t *testing.T) {
	picks := func(n int) string {
		var b []string
		for i := range n {
			b = append(b, strconv.Itoa(i))
		}
		return strings.Join(b, "%0A")
	}
	repeated := func(n int) string { return strings.Repeat("&provider=p", n) }
	for _, c := range []struct{ name, query, param string }{
		{"200 models", "period=7d&model=" + picks(200), "ok"},
		{"201 models", "period=7d&model=" + picks(201), "model"},
		{"201 agents", "period=7d&agent=" + picks(201), "agent"},
		{"201 providers, a parameter each", "period=7d" + repeated(201), "provider"},
		{"200 providers, a parameter each", "period=7d" + repeated(200), "ok"},
		{"a long query", "period=7d&model=" + strings.Repeat("m", 40<<10), ""},
	} {
		u := &url.URL{Path: "/v1/magpie/usage", RawQuery: c.query}
		_, err := ReadRequestsQuery(u)
		_, _, sum := SummaryQuery(u)
		for read, err := range map[string]*ParamError{"requests": err, "summary": sum} {
			got := "ok"
			if err != nil {
				got = err.Param
			}
			if got != c.param {
				t.Errorf("%s, %s: %q, want %q (%v)", c.name, read, got, c.param, err)
			}
		}
	}
}
