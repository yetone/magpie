package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A window the usage reads can't take is answered 400 with the parameter
// named, never as the 30-day default (#10921, jinpwng on X). The reporter's
// own four requests: today and 7d were read, while 1d and last=24h were both
// answered as 30 days, 271,080 calls where a day's were asked for.
func TestUsageParamsRefused(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	h := lanGuard(New().Handler())
	get := func(path string) (int, string, string) {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "127.0.0.1:5000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var e struct {
			Error struct {
				Message, Type string
				Param, Code   any
			}
		}
		json.Unmarshal(w.Body.Bytes(), &e)
		p, _ := e.Error.Param.(string)
		b := w.Body.String()
		if len(b) > 400 {
			b = b[:400] + "…"
		}
		return w.Code, p, b
	}
	for _, path := range []string{
		"/v1/magpie/usage", "/v1/magpie/usage?period=today", "/v1/magpie/usage?period=7d",
		"/v1/magpie/usage?period=30d", "/v1/magpie/usage?period=all",
		"/v1/magpie/usage?period=last:24h", "/v1/magpie/usage?period=2026-12-01..2026-12-20",
		"/v1/magpie/usage/requests?period=last:90m&limit=5&offset=0&failed=1&retried=0&via=through",
		"/v1/magpie/usage/requests?period=today&failed=true&day=2026-12-20&route=3",
	} {
		if c, _, b := get(path); c != 200 {
			t.Errorf("%s: %d %s", path, c, b)
		}
	}
	for _, tc := range []struct{ path, param, says string }{
		{"/v1/magpie/usage?period=1d", "period", "period=last:24h;"},
		{"/v1/magpie/usage?period=24h", "period", "period=last:24h;"},
		{"/v1/magpie/usage?period=1.5d", "period", "period=last:36h;"},
		{"/v1/magpie/usage?period=90m", "period", "period=last:1h30m;"},
		{"/v1/magpie/usage?period=yesterday", "period", "last:<duration>"},
		{"/v1/magpie/usage?last=24h", "last", "period=last:24h"},
		{"/v1/magpie/usage?days=3", "days", "period=last:72h"},
		{"/v1/magpie/usage?period=today&tz=Asia/Shanghai", "tz", "tz"},
		{"/v1/magpie/usage/requests?period=1d", "period", "period=last:"},
		{"/v1/magpie/usage/requests?last=24h", "last", "period=last:"},
		{"/v1/magpie/usage/requests?since=2026-12-01", "since", "YYYY-MM-DD..YYYY-MM-DD"},
		{"/v1/magpie/usage/requests?key=abc", "key", "callerKey"},
		{"/v1/magpie/usage/requests?limit=ten", "limit", "limit"},
		{"/v1/magpie/usage/requests?offset=-1", "offset", "offset"},
		{"/v1/magpie/usage/requests?failed=yes", "failed", "failed"},
		{"/v1/magpie/usage/requests?via=proxy", "via", "via"},
		{"/v1/magpie/usage/requests?day=12/20", "day", "YYYY-MM-DD"},
		{"/v1/magpie/usage/requests?route=main", "route", "route"},
		{"/v1/magpie/usage/requests?period=today&cursor=x&stream=yes", "stream", "stream"},
	} {
		c, p, b := get(tc.path)
		if c != http.StatusBadRequest || p != tc.param || !strings.Contains(b, tc.says) || !strings.Contains(b, "invalid_request_error") {
			t.Errorf("%s: %d param=%q %s", tc.path, c, p, b)
		}
	}
}
