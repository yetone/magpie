package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// The usage summary is narrowed by agent, gateway key and model together,
// as the Requests log is (#10921, jinpwng on X): every host reported as
// one agent ("Infinitary") and was told apart only by its gateway key. An
// agent given twice keeps either. A key held to a budget still sees its
// own calls alone, whatever key it names.
func TestUsageFiltersCombine(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	keys, secrets := newCaller(t, "Host A", "Host B", "Held")
	if _, err := access.Update("limit-key", access.Change{Key: keys[2].ID, Limit: &access.Limit{Period: "day", Tokens: 1_000_000}}); err != nil {
		t.Fatal(err)
	}
	a, b, held := keys[0].ID, keys[1].ID, keys[2].ID
	now := time.Now()
	for i, r := range []usage.Record{
		{Agent: "Infinitary", CallerKeyID: a, Provider: "relay", Model: "m1", Input: 100, CacheRead: 300},
		{Agent: "Infinitary", CallerKeyID: a, Provider: "relay", Model: "m2", Input: 10},
		{Agent: "Infinitary", CallerKeyID: b, Provider: "relay", Model: "m1", Input: 1000},
		{Agent: "codex", CallerKeyID: a, Provider: "relay", Model: "m1", Input: 7},
		{Agent: "Infinitary", CallerKeyID: held, Provider: "relay", Model: "m1", Input: 5},
		{Agent: "codex", CallerKeyID: held, Provider: "relay", Model: "m1", Input: 3},
	} {
		r.Time, r.Status = now.Add(-time.Duration(10-i)*time.Minute), 200
		usage.Append(r)
	}
	h := lanGuard(New().Handler())
	get := func(path string, hdr ...string) (int, []byte) {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "127.0.0.1:5000"
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.Bytes()
	}
	for _, tc := range []struct {
		query       string
		calls       int
		input       int
		agents, kss int
	}{
		{"", 6, 1125, 2, 3},
		{"agent=Infinitary", 4, 1115, 1, 3},
		{"agent=Infinitary&callerKey=" + a, 2, 110, 1, 1},
		{"callerKey=" + a + "&agent=Infinitary&model=m1", 1, 100, 1, 1},
		{"agent=Infinitary&agent=codex&callerKey=" + a, 3, 117, 2, 1},
		{"agent=codex&callerKey=" + b, 0, 0, 0, 0},
		{"callerKey=none", 0, 0, 0, 0},
		// a narrowed summary leaves the cached whole one as it was
		{"", 6, 1125, 2, 3},
	} {
		var sum usageapi.Usage
		c, body := get("/v1/magpie/usage?period=all&" + tc.query)
		if c != 200 || json.Unmarshal(body, &sum) != nil || sum.Calls != tc.calls || sum.Input != tc.input || len(sum.Agents) != tc.agents || len(sum.CallerKeys) != tc.kss {
			t.Errorf("summary %s: %d calls=%d input=%d agents=%d keys=%d, want %+v", tc.query, c, sum.Calls, sum.Input, len(sum.Agents), len(sum.CallerKeys), tc)
		}
		var page usageapi.Ledger
		c, body = get("/v1/magpie/usage/requests?period=all&" + tc.query)
		if c != 200 || json.Unmarshal(body, &page) != nil || page.Total != tc.calls {
			t.Errorf("requests %s: %d total=%d, want %d", tc.query, c, page.Total, tc.calls)
		}
	}
	// a parameter the summary doesn't take is still named
	if c, _ := get("/v1/magpie/usage?period=all&agents=Infinitary"); c != http.StatusBadRequest {
		t.Error("agents= answered", c)
	}

	// the held key: no summary, and its own calls alone for any filter
	if c, _ := get("/v1/magpie/usage?period=all&callerKey="+held, "x-api-key", secrets[2]); c != http.StatusForbidden {
		t.Error("held key's own summary answered", c)
	}
	for _, q := range []string{"agent=Infinitary&callerKey=" + a, "agent=Infinitary&agent=codex", "callerKey=none&agent=codex"} {
		var page usageapi.Ledger
		c, body := get("/v1/magpie/usage/requests?period=all&"+q, "x-api-key", secrets[2])
		if c != 200 || json.Unmarshal(body, &page) != nil {
			t.Fatal(q, c, string(body))
		}
		for _, r := range page.Rows {
			if r.CallerKeyID != held {
				t.Errorf("held key naming %s was told of %s's call", url.QueryEscape(q), r.CallerKeyID)
			}
		}
		want := map[string]int{"agent=Infinitary&callerKey=" + a: 1, "agent=Infinitary&agent=codex": 2, "callerKey=none&agent=codex": 1}[q]
		if page.Total != want {
			t.Errorf("held key naming %s: %d rows, want %d", q, page.Total, want)
		}
	}
}
