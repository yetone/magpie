package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// wbQueue is WorkBuddy as it answers while a model has a queue (#11492):
// the 429 of evaghw0088's report to every account but those in free, till
// it has been asked open times (0: always).
type wbQueue struct {
	mu   sync.Mutex
	free []string
	open int
	// limited is what an account is told of its own limit, by its key
	limited map[string]string
	keys    []string // whose key each request came with
}

func (q *wbQueue) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	q.mu.Lock()
	q.keys = append(q.keys, key)
	queued := !slices.Contains(q.free, key) && (q.open == 0 || len(q.keys) < q.open)
	own := q.limited[key]
	q.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if own != "" {
		w.WriteHeader(http.StatusTooManyRequests)
		json.NewEncoder(w).Encode(map[string]any{"msg": own})
		return
	}
	if queued {
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"msg":"queue.waiting.title"}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, `data: {"id":"x","choices":[{"index":0,"delta":{"role":"assistant","content":"from `+key+`"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`+"\n\ndata: [DONE]\n\n")
}

// asked is the keys asked since the last look.
func (q *wbQueue) asked() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	was := q.keys
	q.keys = nil
	return was
}

// wbPool signs four accounts in to WorkBuddy's plugin (id), its API at up,
// asked in one order, whichever comes first.
func wbPool(t *testing.T, id string, up http.Handler) {
	t.Helper()
	movedFake(t, id, up)
	// a second is 10ms here, the minute a provider is patient for too
	pause, patience := retryPause, singlePatience
	retryPause, singlePatience = 10*time.Millisecond, 600*time.Millisecond
	t.Cleanup(func() { retryPause, singlePatience = pause, patience })
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, k := range []string{"k2", "k3", "k4"} {
		if _, err := plugin.APIKey(ctx, id, 0, nil, k, plugin.NewAccount); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetRouting(id, provider.Ordered); err != nil {
		t.Fatal(err)
	}
}

func askWB(s *Server, model string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`)))
	return w
}

// restsNobody fails when an account of id rests or shows a limit.
func restsNobody(t *testing.T, id string) {
	t.Helper()
	if rs, ns := RestsUnder(id), LimitNoticesUnder(id); len(rs) != 0 || len(ns) != 0 {
		t.Errorf("an account pays for the model's queue: rests %+v, notices %+v", rs, ns)
	}
}

// Only a WorkBuddy account's 429 whose whole message is the queue's is the
// queue (ggbdpq's cases): its other 429s, the words with more after them or
// in what the reply repeats of the request, another status and another
// provider's are what they were.
func TestWorkBuddyQueueScope(t *testing.T) {
	fresh(t)
	wb := provider.Provider{ID: "workbuddy", Name: "WorkBuddy", Account: &provider.Account{Agent: "workbuddy", User: "u1"}}
	ai := provider.Provider{ID: "workbuddy-ai", Name: "Mine", Account: &provider.Account{Agent: "workbuddy-ai", User: "u1"}}
	s := New()
	for _, said := range []string{
		`{"msg":"queue.waiting.title"}`,
		`{"error":{"message":"WorkBuddy: queue.waiting.title"}}`,
		`{"error":{"message":"WorkBuddy AI: queue.waiting.title"}}`,
		`{"code":6020,"msg":"queue.waiting.\u0074itle"}`,
		`WorkBuddy: queue.waiting.title`,
	} {
		for _, p := range []provider.Provider{wb, ai} {
			c := candidate{p: p, model: "m", rest: p.ID + "#u1"}
			if !wbQueued(p, 429, []byte(said)) {
				t.Errorf("%s: not read as the queue: %s", p.ID, said)
			}
			if got := failureOf(&c, 429, []byte(said)); got != failOther {
				t.Errorf("%s: the queue is the account's %s: %s", p.ID, got, said)
			}
			if r := s.restAfter(&c, 429, nil, []byte(said)); r.By != "off" {
				t.Errorf("%s: the account rested for the queue: %+v", p.ID, r)
			}
		}
	}
	restsNobody(t, "workbuddy")
	for _, said := range []string{
		`{"code":6020,"msg":"too many requests"}`,
		`{"error":{"message":"WorkBuddy: too many requests"}}`,
		`{"error":{"message":"queue.waiting.title later"}}`,
		`{"error":{"message":"quota exceeded"},"request":{"message":"queue.waiting.title"}}`,
		`{"error":{"message":"Another: queue.waiting.title"}}`,
	} {
		if wbQueued(wb, 429, []byte(said)) {
			t.Errorf("read as the queue: %s", said)
		}
	}
	// a drawing's error names the host and status first
	for drawn, want := range map[string]bool{
		`copilot.tencent.com: 429 Too Many Requests: {"msg":"queue.waiting.title"}`:  true,
		`copilot.tencent.com: 429 Too Many Requests: WorkBuddy: queue.waiting.title`: true,
		`copilot.tencent.com: 429 Too Many Requests: too many requests`:              false,
		`copilot.tencent.com: 400 Bad Request: queue.waiting.title`:                  false,
	} {
		if wbQueuedDraw(wb, 429, errors.New(drawn)) != want {
			t.Errorf("want %v: %s", want, drawn)
		}
	}
	said := []byte(`{"msg":"queue.waiting.title"}`)
	if wbQueued(wb, 503, said) || wbQueued(provider.Provider{ID: "workbuddy", Key: "k"}, 429, said) ||
		wbQueued(provider.Provider{ID: "qoder", Account: &provider.Account{Agent: "qoder", User: "u1"}}, 429, said) {
		t.Error("the words are the queue's outside a WorkBuddy account's 429 too")
	}
}

// The accounts that wait in one queue: the model's, on the subscription.
// One known to be on another plan is asked for itself.
func TestWorkBuddySameQueue(t *testing.T) {
	on := func(id, model, plan string) candidate {
		return candidate{p: provider.Provider{ID: id, Account: &provider.Account{Plan: plan}}, model: model}
	}
	c := on("workbuddy", "m", "Free plan")
	for _, x := range []struct {
		by   candidate
		same bool
	}{
		{on("workbuddy", "m", "Free plan"), true},
		{on("workbuddy", "m", "free plan "), true},
		{on("workbuddy", "m", ""), true},
		{on("workbuddy", "m", "Pro"), false},
		{on("workbuddy", "m2", "Free plan"), false},
		{on("workbuddy-ai", "m", "Free plan"), false},
	} {
		if sameQueue(&c, &x.by) != x.same || sameQueue(&x.by, &c) != x.same {
			t.Errorf("sameQueue of %s/%s on %q isn't %v", x.by.p.ID, x.by.model, x.by.p.Account.Plan, x.same)
		}
	}
}

// evaghw0088: one request asked 30 accounts four times over while the model
// had a queue, and left each resting and noted as rate limited for hours.
// One account asks, again 2, 4, 8 and 16 seconds after, and the agent is
// told WorkBuddy's own 429; every account is as good as before.
func TestWorkBuddyQueueAsksOneAccount(t *testing.T) {
	for _, id := range []string{"workbuddy", "workbuddy-ai"} {
		t.Run(id, func(t *testing.T) {
			up := &wbQueue{}
			wbPool(t, id, up)
			s := New()
			w := askWB(s, id+"/fake-1")
			keys := up.asked()
			if w.Code != 429 || !strings.Contains(w.Body.String(), "queue.waiting.title") {
				t.Errorf("the agent was told %d: %s", w.Code, w.Body)
			}
			if len(keys) < 2 || len(keys) > 5 || len(slices.Compact(slices.Clone(keys))) != 1 {
				t.Errorf("asked with %v; want one account's, again after each pause", keys)
			}
			route := lastRoute(s)
			if len(route.Order) != 4 {
				t.Fatalf("want a choice of four accounts, got %+v", route.Order)
			}
			for _, try := range route.Tries {
				if try.Fail != failOther || try.Rest != nil && try.Rest.By != "off" {
					t.Fatalf("a try counts against its account: %s, rest %+v", try.Fail, try.Rest)
				}
			}
			restsNobody(t, id)
			// the queue gone, the next request is answered by the first
			// account again
			up.mu.Lock()
			up.free = []string{"k1", "k2", "k3", "k4"}
			up.mu.Unlock()
			if w := askWB(s, id+"/fake-1"); w.Code != 200 || !strings.Contains(w.Body.String(), "from "+keys[0]) {
				t.Errorf("after the queue: %d %s", w.Code, w.Body)
			}
		})
	}
}

// An account's own limit, a 429 too, rests it and is noted as before, and
// the next account is asked, whether that one answers or has the queue: the
// queue alone is waited for, and the limited account isn't asked again.
func TestWorkBuddyLimitStillRestsItsAccount(t *testing.T) {
	back := time.Now().Add(3 * time.Hour).In(time.FixedZone("", 8*3600)).Format("2006-01-02 15:04:05")
	for _, id := range []string{"workbuddy", "workbuddy-ai"} {
		for name, said := range map[string]string{
			"plain":     "too many requests",
			"frequency": "usage exceeds frequency limit, but don't worry, your usage will reset at " + back + " UTC+8",
			"zh":        "您的使用量已超出频率限制，将在 " + back + " UTC+8 重置",
		} {
			t.Run(id+"/"+name, func(t *testing.T) {
				up := &wbQueue{free: []string{"k1", "k2", "k3", "k4"}}
				wbPool(t, id, up)
				s := New()
				if w := askWB(s, id+"/fake-1"); w.Code != 200 {
					t.Fatalf("no account answers: %d %s", w.Code, w.Body)
				}
				first := up.asked()[0]
				up.mu.Lock()
				up.limited = map[string]string{first: said}
				up.mu.Unlock()
				if w := askWB(s, id+"/fake-1"); w.Code != 200 {
					t.Fatalf("the next account didn't answer: %d %s", w.Code, w.Body)
				}
				if keys := slices.Compact(up.asked()); len(keys) != 2 || keys[0] != first {
					t.Errorf("asked with %v; want %s's, then one other's", keys, first)
				}
				limited := func() {
					t.Helper()
					if rs, ns := RestsUnder(id), LimitNoticesUnder(id); len(rs) != 1 || rs[0].Status != 429 || rs[0].Why == failOther || len(ns) != 1 {
						t.Errorf("want one account resting for its limit: rests %+v, notices %+v", rs, ns)
					}
				}
				limited()
				// now the model has a queue: the limited account rests on, one
				// other waits
				up.mu.Lock()
				up.free = nil
				up.mu.Unlock()
				if w := askWB(s, id+"/fake-1"); w.Code != 429 || !strings.Contains(w.Body.String(), "queue.waiting.title") {
					t.Errorf("the agent was told %d: %s", w.Code, w.Body)
				}
				if keys := up.asked(); slices.Contains(keys, first) || len(slices.Compact(slices.Clone(keys))) != 1 {
					t.Errorf("asked with %v; want one account's, not %s's", keys, first)
				}
				limited()
			})
		}
	}
}

// A queue that ends within the pauses is waited out: the agent has its
// answer from the account that waited.
func TestWorkBuddyQueueWaitedOut(t *testing.T) {
	up := &wbQueue{open: 3}
	wbPool(t, "workbuddy", up)
	w := askWB(New(), "workbuddy/fake-1")
	keys := up.asked()
	if w.Code != 200 || len(keys) != 3 || keys[0] != keys[1] || keys[1] != keys[2] || !strings.Contains(w.Body.String(), "from "+keys[0]) {
		t.Errorf("%d %s, asked with %v", w.Code, w.Body, keys)
	}
	restsNobody(t, "workbuddy")
}

// The queue is WorkBuddy's: another vendor's member of the group answers at
// once, without the pool being asked first.
func TestWorkBuddyQueueGoesToTheNextMember(t *testing.T) {
	up := &wbQueue{}
	wbPool(t, "workbuddy", up)
	other := &keyed{}
	serveOn(t, "other", "ko", []string{"m"}, other)
	if err := provider.SaveGroup(provider.Group{Name: "Mixed", Members: []string{"workbuddy/fake-1", "other/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	w := askWB(New(), "Mixed")
	if keys := up.asked(); w.Code != 200 || !strings.Contains(w.Body.String(), "from ko") || len(keys) != 1 {
		t.Errorf("%d %s, WorkBuddy asked with %v", w.Code, w.Body, keys)
	}
	restsNobody(t, "workbuddy")
}

// An account on another plan is asked before the pool is given up on, one
// for each plan.
func TestWorkBuddyQueueAsksAnotherPlan(t *testing.T) {
	up := &wbQueue{}
	wbPool(t, "workbuddy", up)
	path := filepath.Join(filepath.Dir(provider.Path()), "logins.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var ls []map[string]any
	if err := json.Unmarshal(b, &ls); err != nil || len(ls) != 4 {
		t.Fatalf("%d sign-ins kept (%v): %s", len(ls), err, b)
	}
	for i, l := range ls {
		l["plan"] = "Free plan"
		if i == len(ls)-1 {
			l["plan"] = "Pro"
		}
	}
	b, _ = json.Marshal(ls)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	provider.ForgetAccounts()
	s := New()
	w := askWB(s, "workbuddy/fake-1")
	keys := up.asked()
	if distinct := len(slices.Compact(slices.Sorted(slices.Values(keys)))); w.Code != 429 || distinct != 2 || keys[0] == keys[1] {
		t.Fatalf("%d %s, asked with %v; want one account of each plan", w.Code, w.Body, keys)
	}
	// the other plan's isn't told to wait: it answers in the first round
	up.mu.Lock()
	up.free = []string{keys[1]}
	up.mu.Unlock()
	w = askWB(s, "workbuddy/fake-1")
	if again := up.asked(); w.Code != 200 || !strings.Contains(w.Body.String(), "from "+keys[1]) || !slices.Equal(again, keys[:2]) {
		t.Errorf("%d %s, asked with %v", w.Code, w.Body, again)
	}
	restsNobody(t, "workbuddy")
}

// A drawing goes over the accounts by a loop of its own (drawOnAccounts):
// it asks one account of a queue too.
func TestWorkBuddyQueueDrawing(t *testing.T) {
	st := &wbStudio{models: wbHunyuanModels}
	queue := &wbQueue{}
	wbSignedIn(t, "workbuddy", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/images/generations" {
			queue.ServeHTTP(w, r)
			return
		}
		st.ServeHTTP(w, r)
	}))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := plugin.APIKey(ctx, "workbuddy", 0, nil, "k2", plugin.NewAccount); err != nil {
		t.Fatal(err)
	}
	plugin.WaitListed(ctx)
	if err := provider.SetRouting("workbuddy", provider.Ordered); err != nil {
		t.Fatal(err)
	}
	code, _, raw := postImages(t, New(), "/v1/images/generations", "application/json", `{"model":"workbuddy/hunyuan-image-alpha","prompt":"a magpie"}`)
	if keys := queue.asked(); code != 429 || !strings.Contains(raw, "queue.waiting.title") || len(keys) != 1 {
		t.Errorf("%d %s, asked with %v", code, raw, keys)
	}
	restsNobody(t, "workbuddy")
}

// The notices a magpie before this one wrote for the queue are let go as it
// starts: they name no time and stood over accounts that answer. Every
// other notice stays.
func TestWorkBuddyQueueNoticesLetGo(t *testing.T) {
	fresh(t)
	at := time.Now().Add(-time.Hour).Format(time.RFC3339)
	kept := map[string]string{
		"workbuddy#u1":      `{"why":"rate","status":429,"error":"WorkBuddy: queue.waiting.title","at":"` + at + `"}`,
		"workbuddy-ai#u1":   `{"why":"rate","status":429,"error":"WorkBuddy AI: queue.waiting.title","at":"` + at + `"}`,
		"workbuddy#u1/m":    `{"why":"rate","status":429,"error":"queue.waiting.title","at":"` + at + `"}`,
		"workbuddy#limited": `{"why":"rate","status":429,"error":"WorkBuddy: too many requests","at":"` + at + `"}`,
		"workbuddy#spent":   `{"why":"quota","status":429,"error":"WorkBuddy: queue.waiting.title","at":"` + at + `"}`,
		"another#u1":        `{"why":"rate","status":429,"error":"queue.waiting.title","at":"` + at + `"}`,
	}
	var rows []string
	for k, v := range kept {
		rows = append(rows, `"`+k+`":`+v)
	}
	if err := os.MkdirAll(filepath.Dir(noticesPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(noticesPath(), []byte("{"+strings.Join(rows, ",")+"}"), 0o600); err != nil {
		t.Fatal(err)
	}
	restartNotices()
	restartNotices() // and the file is without them
	for k := range kept {
		_, ok := noticeOf(t, k)
		if want := k == "workbuddy#limited" || k == "workbuddy#spent" || k == "another#u1"; ok != want {
			t.Errorf("%s: kept %v, want %v", k, ok, want)
		}
	}
	b, err := os.ReadFile(noticesPath())
	if err != nil || strings.Count(string(b), "queue.waiting.title") != 2 {
		t.Errorf("the file still holds them (%v): %s", err, b)
	}
}
