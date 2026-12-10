package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// codexReads is how Codex reads a 429's body (codex-rs codex-api
// api_bridge.rs UsageErrorResponse): when this fails to parse, or its
// type is none of these, the 429 is RetryLimit and Codex sleeps the whole
// Retry-After before it asks again.
func codexReads(t *testing.T, b []byte) (typ string, resetsAt int64) {
	t.Helper()
	var v struct {
		Error struct {
			Code     *string `json:"code"`
			Type     *string `json:"type"`
			PlanType *string `json:"plan_type"`
			ResetsAt *int64  `json:"resets_at"`
		} `json:"error"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("Codex can't read the body (%v), so it is RetryLimit: %s", err, b)
	}
	if v.Error.Type != nil {
		typ = *v.Error.Type
	}
	if v.Error.ResetsAt != nil {
		resetsAt = *v.Error.ResetsAt
	}
	return typ, resetsAt
}

// promoReadable: x-codex-promo-message is a header Codex can read
// (visible ASCII) and says magpie's words.
func promoReadable(t *testing.T, h http.Header, words string) {
	t.Helper()
	p := h.Get("X-Codex-Promo-Message")
	if p == "" || !strings.Contains(p, words) {
		t.Fatalf("x-codex-promo-message %q, want magpie's words with %q", p, words)
	}
	for _, r := range p {
		if r < 0x20 || r > 0x7e {
			t.Fatalf("x-codex-promo-message has %q, which Codex can't read: %q", r, p)
		}
	}
	if strings.HasSuffix(p, ".") {
		t.Errorf("x-codex-promo-message ends in a period, before Codex's \", or try again at\": %q", p)
	}
}

// @canlee886 on X: every Codex account at its usage cap set in magpie,
// the cap's window back in 3 hours. The 429 said "wait 3 hours" and
// nothing Codex stops on, so Codex slept the Retry-After on "Thinking",
// the turn never ending. It is told as Codex's own usage limit now:
// usage_limit_reached with resets_at, magpie's words in the promo header,
// which Codex never retries and shows. The request is in the log as the
// refusal it was.
func TestEveryAccountCappedEndsCodexTurn(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	b := newResetBackend(t)
	capUsage(t, map[string]float64{"me@example.com": 75, "spare@example.com": 92})
	for user, cap := range map[string]float64{"me@example.com": 70, "spare@example.com": 90} {
		if err := provider.SetAccountCap("codex", user, cap); err != nil {
			t.Fatal(err)
		}
	}
	srv := New()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-5.5","stream":true,"input":"ping"}`))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("chatgpt-account-id", "acct-1")
	srv.Handler().ServeHTTP(rec, req)
	if tried, _ := b.seen(); rec.Code != 429 || tried != "" {
		t.Fatalf("%d tried %q: %s", rec.Code, tried, rec.Body)
	}
	typ, at := codexReads(t, rec.Body.Bytes())
	if typ != "usage_limit_reached" {
		t.Fatalf("type %q: Codex sleeps the Retry-After on it, want usage_limit_reached: %s", typ, rec.Body)
	}
	if back := time.Now().Add(3 * time.Hour).Unix(); at < back-120 || at > back+120 {
		t.Errorf("resets_at %d, want the cap's window back (%d)", at, back)
	}
	promoReadable(t, rec.Header(), "usage cap")
	if got := rec.Header().Get("X-Should-Retry"); got != "false" {
		t.Errorf("X-Should-Retry %q, want false", got)
	}
	// what a magpie in front reads to rest the account is still said
	if ra, _ := strconv.Atoi(rec.Header().Get("Retry-After")); ra < 2*3600 {
		t.Errorf("Retry-After %q, want the window's reset kept", rec.Header().Get("Retry-After"))
	}
	if msg := gjson.Get(rec.Body.String(), "error.message").String(); !strings.Contains(msg, "past its 70% cap") {
		t.Errorf("magpie's words are gone from the message: %q", msg)
	}
	if calls := srv.Recent(); len(calls) == 0 || calls[0].Status != 429 || calls[0].Error != "every account at its usage cap" {
		t.Fatalf("request log %+v", calls)
	}
}

// Each client protocol is told a far 429 in the words its agents stop on,
// and a near one (a rate limit) goes out as it was, byte for byte.
func TestFarResetEndsTheTurnInEveryProtocol(t *testing.T) {
	const msg = "usage cap reached: every account that serves “m1” is held — 5h window at 100%."
	serve := func(path, retryAfter string, proto provider.Protocol, status int) *httptest.ResponseRecorder {
		h := retryCapped(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if retryAfter != "" {
				w.Header().Set("Retry-After", retryAfter)
			}
			writeError(w, proto, status, msg)
			w.(http.Flusher).Flush() // held: written whole at the end
		}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader("{}")))
		return rec
	}
	far := strconv.Itoa(int((3 * time.Hour).Seconds()))
	date := time.Now().Add(26 * time.Hour).UTC().Format(http.TimeFormat)
	for _, tc := range []struct {
		name, path string
		proto      provider.Protocol
		check      func(t *testing.T, rec *httptest.ResponseRecorder)
	}{
		{"responses", "/v1/responses", provider.Responses, func(t *testing.T, rec *httptest.ResponseRecorder) {
			typ, at := codexReads(t, rec.Body.Bytes())
			if typ != "usage_limit_reached" || at < time.Now().Add(2*time.Hour).Unix() {
				t.Fatalf("type %q resets_at %d: %s", typ, at, rec.Body)
			}
			if c := gjson.Get(rec.Body.String(), "error.code").String(); c != "insufficient_quota" {
				t.Errorf("code %q, want insufficient_quota (OpenCode's quota)", c)
			}
			promoReadable(t, rec.Header(), "usage cap reached: every account that serves \"m1\" is held - 5h window at 100%")
		}},
		{"chat", "/v1/chat/completions", provider.Chat, func(t *testing.T, rec *httptest.ResponseRecorder) {
			if c := gjson.Get(rec.Body.String(), "error.code").String(); c != "insufficient_quota" {
				t.Errorf("code %q, want insufficient_quota: %s", c, rec.Body)
			}
		}},
		{"anthropic", "/v1/messages", provider.Anthropic, func(t *testing.T, rec *httptest.ResponseRecorder) {
			if typ := gjson.Get(rec.Body.String(), "error.type").String(); typ != "rate_limit_error" {
				t.Errorf("type %q: %s", typ, rec.Body)
			}
		}},
		{"gemini", "/v1beta/models/gemini-3-pro:streamGenerateContent", provider.Gemini, func(t *testing.T, rec *httptest.ResponseRecorder) {
			d := gjson.Get(rec.Body.String(), `error.details.#(@type=="type.googleapis.com/google.rpc.RetryInfo").retryDelay`).String()
			secs, err := strconv.Atoi(strings.TrimSuffix(d, "s"))
			if err != nil || secs <= 300 {
				t.Fatalf("RetryInfo retryDelay %q, want past Gemini CLI's 300s: %s", d, rec.Body)
			}
			if gjson.Get(rec.Body.String(), "error.status").String() != "RESOURCE_EXHAUSTED" {
				t.Errorf("status gone: %s", rec.Body)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, ra := range []string{far, date} {
				rec := serve(tc.path, ra, tc.proto, 429)
				if rec.Code != 429 {
					t.Fatalf("status %d", rec.Code)
				}
				if got := rec.Header().Get("X-Should-Retry"); got != "false" {
					t.Errorf("X-Should-Retry %q, want false", got)
				}
				if rec.Header().Get("Retry-After") != ra {
					t.Errorf("Retry-After %q, want %q kept", rec.Header().Get("Retry-After"), ra)
				}
				if m := gjson.Get(rec.Body.String(), "error.message").String(); m != msg {
					t.Errorf("message %q, want magpie's own", m)
				}
				tc.check(t, rec)
			}
			// a rate limit's moment, no wait at all, and a far wait on a
			// status other than 429: as they were
			for _, c := range []struct {
				ra     string
				status int
			}{{"30", 429}, {"300", 429}, {"", 429}, {far, 503}} {
				rec := serve(tc.path, c.ra, tc.proto, c.status)
				want := httptest.NewRecorder()
				writeError(want, tc.proto, c.status, msg)
				if rec.Code != c.status || rec.Body.String() != want.Body.String() || rec.Header().Get("X-Should-Retry") != "" || rec.Header().Get("X-Codex-Promo-Message") != "" {
					t.Errorf("Retry-After %q, %d: changed to %d %v %s", c.ra, c.status, rec.Code, rec.Header(), rec.Body)
				}
			}
		})
	}
}

// The ChatGPT backend's own usage_limit_reached, and a body too long to
// be an error object, go out as they came.
func TestFarResetKeepsWhatItCantSayBetter(t *testing.T) {
	own := `{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached","plan_type":"plus","resets_at":1900000000}}` + "\n"
	long := `{"error":{"message":"` + strings.Repeat("x", farBodyMost) + `"}}`
	for _, body := range []string{own, long} {
		h := retryCapped(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "20000")
			w.Header().Set("X-Codex-Primary-Used-Percent", "100")
			w.WriteHeader(429)
			io.WriteString(w, body[:len(body)/2])
			io.WriteString(w, body[len(body)/2:])
		}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", nil))
		if rec.Code != 429 || rec.Body.String() != body || rec.Header().Get("X-Codex-Promo-Message") != "" {
			t.Errorf("changed: %d %v %.200s", rec.Code, rec.Header(), rec.Body)
		}
		if rec.Header().Get("X-Should-Retry") != "false" {
			t.Errorf("X-Should-Retry %q", rec.Header().Get("X-Should-Retry"))
		}
	}
}

// Over the Responses socket (Codex's default to an https provider), a
// vendor's own 429 with a reset days away, passed on with its Retry-After
// (keepRetry), reaches Codex's error frame as usage_limit_reached with
// the promo header, which Codex reads as the HTTP route's.
func TestFarResetEndsCodexSocketTurn(t *testing.T) {
	fresh(t)
	u := &respUp{}
	u.reply = func(w http.ResponseWriter, r *http.Request, n int) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "221106")
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"error":{"type":"rate_limit_error","message":"weekly quota used up"}}`)
	}
	sockUp(t, u)
	_, ts := sockServer(t)
	c, _, err := dialSock(t, ts, "/v1/responses", nil)
	if err != nil {
		t.Fatal(err)
	}
	e := last(c.turn(create("", userHi)))
	if e.Get("type").String() != "error" || e.Get("status").Int() != 429 {
		t.Fatalf("%v", e)
	}
	typ, at := codexReads(t, []byte(e.Raw))
	if typ != "usage_limit_reached" || at < time.Now().Add(24*time.Hour).Unix() {
		t.Fatalf("type %q resets_at %d: Codex sleeps on it: %s", typ, at, e.Raw)
	}
	if p := e.Get("headers.x-codex-promo-message").String(); !strings.Contains(p, "weekly quota used up") {
		t.Errorf("promo %q: %s", p, e.Raw)
	}
}

func TestPromoWords(t *testing.T) {
	for in, want := range map[string]string{
		"held — back at 5 pm… ":               "held - back at 5 pm",
		"a  “b”\n c.":                         "a \"b\" c",
		"使用上限 usage cap; ":                    "usage cap",
		strings.Repeat("word ", 200) + "end.": strings.TrimSpace(strings.Repeat("word ", 120)),
	} {
		if got := promoWords(in); got != want {
			t.Errorf("promoWords(%q) = %q, want %q", in, got, want)
		}
	}
}
