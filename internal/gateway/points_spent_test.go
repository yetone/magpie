package gateway

import (
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/routes"
)

// pointsSpent are refusals of an account whose 积分 (points) are used up,
// under the request-error statuses vendors pick for it. FarSignalX on X
// said only "积分已经用完"; the JSON around these words, an OpenAI-style
// gateway's error shapes, is not a captured reply.
var pointsSpentReplies = []struct {
	status int
	body   string
}{
	{400, `{"error":{"message":"积分已经用完","type":"invalid_request_error"}}`},
	{400, `{"error":{"message":"当前积分不足，无法调用该模型","type":"invalid_request_error"}}`},
	{400, `{"code":40001,"msg":"积分不足"}`},
	{422, `{"error":{"message":"您的剩余积分为 0。"}}`},
	{403, `{"error":{"message":"积分不足"}}`},
	{429, `{"error":{"message":"您的积分已用完","type":"rate_limit"}}`},
}

// An account's 积分 used up is the account out of credit, whatever the
// status: another member may have points left, so the request goes on to
// it, and the spent one rests as out of credit. Under a 400 or a 422 it
// read as the request's own fault, so the request ended there and nothing
// rested. A rate limit in Chinese, and a request's own fault that says
// 点数, are as they were.
func TestPointsUsedUpIsOutOfCredit(t *testing.T) {
	for _, r := range pointsSpentReplies {
		b := []byte(r.body)
		if got := failure(r.status, b); got != failCredit {
			t.Errorf("%d %s: %s, want %s", r.status, r.body, got, failCredit)
		}
		if !retryable(r.status, b) {
			t.Errorf("%d %s: not handed to the next member", r.status, r.body)
		}
	}
	for _, r := range []struct {
		status int
		body   string
		want   string
	}{
		{429, `{"error":{"message":"请求频率过高，请稍后再试"}}`, failRate},
		{429, `{"error":{"message":"Too many requests: rate limit points exhausted, retry in 10s"}}`, failRate},
		{400, `{"error":{"message":"采样点数不足","type":"invalid_request_error"}}`, failOther},
		{400, `{"error":{"message":"本模型积分为0.5倍","type":"invalid_request_error"}}`, failOther},
	} {
		if got := failure(r.status, []byte(r.body)); got != r.want {
			t.Errorf("%d %s: %s, want %s", r.status, r.body, got, r.want)
		}
	}
	if retryable(400, []byte(`{"error":{"message":"采样点数不足","type":"invalid_request_error"}}`)) {
		t.Error("a request's own fault naming 点数 went on to the next member")
	}
}

// FarSignalX on X: in a group routed Speed first, the members whose 积分
// were used up were tried again and again, and the calls failed. A fast
// member that answers 400 "积分已经用完", measured fastest lately and
// listed first, and a slower one that answers: under every routing a
// group can take, each request is answered by the slower one, and the
// spent one is asked once, then rests out of credit.
func TestGroupSkipsMemberWithPointsSpent(t *testing.T) {
	for _, routing := range []string{"", provider.Fastest, provider.Ordered, provider.Rotate, provider.LeastUsed, provider.Pace,
		provider.Weighted, provider.FreeFirst, provider.Cheapest, provider.Drain, provider.PaceDrain, provider.FreeExpiring,
		provider.FreeCheapest, provider.SmallFirst} {
		t.Run("routing="+routing, func(t *testing.T) {
			fresh(t)
			forgetSpeeds()
			t.Cleanup(forgetSpeeds)
			routes.Forget(provider.GroupPrefix + "g")
			t.Cleanup(func() { routes.Forget(provider.GroupPrefix + "g") })
			var spentAsked, okAsked atomic.Int32
			serveOn(t, "spent", "sk-spent", []string{"m"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				spentAsked.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				io.WriteString(w, `{"error":{"message":"积分已经用完","type":"invalid_request_error"}}`)
			}))
			serveOn(t, "healthy", "sk-healthy", []string{"m"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				okAsked.Add(1)
				time.Sleep(20 * time.Millisecond)
				streamed(w, r)
			}))
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"spent/m", "healthy/m"}, Routing: routing}); err != nil {
				t.Fatal(err)
			}
			// the spent member answered fastest lately, before its points
			// ran out: Speed first puts it first
			now := time.Now()
			fast := candidate{p: provider.Provider{ID: "spent"}, rest: "spent", model: "m"}
			speeds.edit(func(recs map[string]speedRec) bool {
				recs[fast.restID()] = speedRec{TTFT: 100, TTFTW: 5, At: now, TPS: 100, TPSW: 5, TPSAt: now}
				return true
			})

			s := New()
			const n = 4
			for i := 0; i < n; i++ {
				code, body := postAs(t, s, "", fmt.Sprintf(`{"model":"group/g","stream":true,"messages":[{"role":"user","content":"q %d"}]}`, i))
				if code != http.StatusOK {
					t.Fatalf("request %d failed with %d, the healthy member unasked (%d): %s", i, code, okAsked.Load(), body)
				}
			}
			if got := spentAsked.Load(); got != 1 {
				t.Errorf("the spent member was asked %d times in %d requests, want once", got, n)
			}
			if got := okAsked.Load(); got != n {
				t.Errorf("the healthy member answered %d of %d requests", got, n)
			}
			r, ok := restOf("spent")
			if !ok {
				for _, id := range []string{fast.restID(), fast.restKey()} {
					if r, ok = restOf(id); ok {
						break
					}
				}
			}
			if !ok || r.Why != failCredit {
				t.Errorf("the spent member rests %v as %q, want out of credit", ok, r.Why)
			}
		})
	}
}
