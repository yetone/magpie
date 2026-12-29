package gateway

import (
	"encoding/json"
	"fmt"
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

	"github.com/yetone/magpie/internal/provider"
)

// zenCredentials is what OpenCode 2.4.4 sent Zen's free tier for
// deepseek-v4.1-flash-free in each sign-in state
// (../provider/testdata/opencode-2.4.4-credentials.json).
type zenCredentials struct {
	States []struct {
		State, Setup, Authorization string
	} `json:"states"`
	URL     string   `json:"url"`
	Headers []string `json:"headers"`
}

func readZenCredentials(t *testing.T) zenCredentials {
	t.Helper()
	b, err := os.ReadFile("../provider/testdata/opencode-2.4.4-credentials.json")
	if err != nil {
		t.Fatal(err)
	}
	var c zenCredentials
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// zenKeyServer is a gateway with an OpenCode Go key provider whose
// requests to Zen are answered by zen: Go's own gateway answers 400
// "Model is unavailable" to any model but glm-5.3. With models, the
// provider lists those and no catalog is read (a free model known
// nowhere, asked at Go first); without, models.dev's zenFreeCatalog.
func zenKeyServer(t *testing.T, models []string, zen func(auth string) (int, string)) (*Server, func() []goAsk, func() []http.Header) {
	t.Helper()
	// The servers share a Go key and model. Two tests' 429s would
	// make the gateway answer the next request without asking Zen.
	noRests()
	t.Cleanup(noRests)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	p := provider.Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Key: "sk-go-users-own",
		Chat: provider.OpenCodeGoChat, Responses: provider.OpenCodeGoChat, Anthropic: provider.OpenCodeGoAnthropic, Models: models}
	if models == nil {
		writeCatalog(t, zenFreeCatalog)
		p.Catalog = "opencode-go"
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []goAsk
	var hs []http.Header
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		auth := r.Header.Get("Authorization")
		mu.Lock()
		got = append(got, goAsk{r.URL.Host + r.URL.Path, auth, r.Header.Get("x-api-key"), string(provider.OpenCodePlain(r.Header, b))})
		hs = append(hs, r.Header.Clone())
		mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/inference/go/") {
			if !strings.Contains(string(provider.OpenCodePlain(r.Header, b)), `"model":"glm-5.3"`) {
				return &http.Response{StatusCode: 400, Header: http.Header{"Content-Type": {"application/json"}},
					Body: io.NopCloser(strings.NewReader(goUnavailable))}, nil
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
				Body: io.NopCloser(strings.NewReader(streamFor(r.URL.Path, "from go")))}, nil
		}
		code, said := zen(auth)
		if code != 200 {
			return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader(said))}, nil
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(streamFor(r.URL.Path, said)))}, nil
	})}
	asked := func() []goAsk { mu.Lock(); defer mu.Unlock(); return append([]goAsk(nil), got...) }
	headers := func() []http.Header { mu.Lock(); defer mu.Unlock(); return append([]http.Header(nil), hs...) }
	return s, asked, headers
}

// CorrectRoad on X: deepseek-v4.1-flash-free on an OpenCode Go key
// answered 429 "OpenCode Go free usage limit has been reached" through
// magpie, while OpenCode on the same computer was served. magpie asked
// Zen's free tier with "public", which OpenCode sends only holding no key
// of the user's; holding one (OPENCODE_API_KEY, a key saved for OpenCode,
// an account signed in) it sends "Bearer <key>" and every other header
// the same, as captured from the 2.4.4 binary. A Go key's request for one
// of Zen's free models goes so now, on every API the agent speaks, with
// the headers OpenCode sent and no others.
func TestZenFreeOnGoSignedAsOpenCodeHoldingTheKey(t *testing.T) {
	c := readZenCredentials(t)
	byState := map[string]string{}
	for _, s := range c.States {
		byState[s.State] = s.Authorization
	}
	if byState["signed out"] != "Bearer public" || byState["key in OPENCODE_API_KEY"] != "Bearer sk-FAKEENVKEY" {
		t.Fatalf("capture says %v", byState)
	}
	transport := map[string]bool{"host": true, "content-length": true, "accept-encoding": true, "connection": true}
	var want []string
	for _, h := range c.Headers {
		if !transport[strings.ToLower(h)] {
			want = append(want, strings.ToLower(h))
		}
	}
	slices.Sort(want)
	t.Cleanup(provider.OpenCodeGzipForTests(true))

	s, asked, headers := zenKeyServer(t, nil, func(string) (int, string) { return 200, "from zen" })
	for _, c2 := range []struct{ path, body string }{
		{"/v1/chat/completions", `{"model":"go/deepseek-v4.1-flash-free","stream":true,"messages":[{"role":"user","content":"hello"}]}`},
		{"/v1/messages", `{"model":"go/deepseek-v4.1-flash-free","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hello"}]}`},
		{"/v1/responses", `{"model":"go/deepseek-v4.1-flash-free","stream":true,"input":"hello"}`},
	} {
		n := len(asked())
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", c2.path, strings.NewReader(c2.body))
		req.Header.Set("anthropic-version", "2023-06-01")
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from zen") {
			t.Fatalf("%s answered %d %s", c2.path, rec.Code, rec.Body)
		}
		a, h := asked()[n:], headers()[n:]
		if len(a) != 1 || a[0].url != "opencode.ai"+c.URL || !strings.Contains(a[0].body, `"model":"deepseek-v4.1-flash-free"`) {
			t.Fatalf("%s asked %+v", c2.path, a)
		}
		// as OpenCode holding the key sent it: the key itself, in
		// Authorization alone
		if a[0].auth != "Bearer sk-go-users-own" || a[0].apiKey != "" {
			t.Errorf("%s signed %q, x-api-key %q; OpenCode holding a key sends %q", c2.path, a[0].auth, a[0].apiKey, "Bearer <key>")
		}
		var sent []string
		for k := range h[0] {
			sent = append(sent, strings.ToLower(k))
		}
		slices.Sort(sent)
		if !slices.Equal(sent, want) {
			t.Errorf("%s sent headers %v, OpenCode 2.4.4 sent %v", c2.path, sent, want)
		}
	}
}

// A Go key Zen's free tier turns away as a key (401, 402, 403) is not
// the end: the request is asked again signed out, with "public", as
// OpenCode holding no key asks it and magpie asked it before, and the
// agent gets that answer. A 429 to the key is Zen's answer, not asked
// again.
func TestZenFreeOnGoRefusedKeyAskedSignedOut(t *testing.T) {
	for _, code := range []int{401, 402, 403} {
		s, asked, _ := zenKeyServer(t, nil, func(auth string) (int, string) {
			if auth == "Bearer public" {
				return 200, "from zen signed out"
			}
			return code, `{"type":"error","error":{"type":"AuthError","message":"Invalid API key."}}`
		})
		rec := askGo(s, "deepseek-v4.1-flash-free")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from zen signed out") {
			t.Fatalf("%d: answered %d %s", code, rec.Code, rec.Body)
		}
		a := asked()
		if len(a) != 2 || a[0].auth != "Bearer sk-go-users-own" || a[1].auth != "Bearer public" ||
			a[1].url != a[0].url || strings.Contains(a[1].auth+a[1].apiKey, "sk-go") || a[1].body != a[0].body {
			t.Fatalf("%d: asked %+v", code, a)
		}
	}

	s, asked, _ := zenKeyServer(t, nil, func(auth string) (int, string) {
		return 429, `{"type":"error","error":{"type":"FreeUsageLimitError","message":"Free usage limit reached."}}`
	})
	rec := askGo(s, "deepseek-v4.1-flash-free")
	checkZenFreeRefusal(t, rec, asked(), "Free usage limit reached.")
}

func checkZenFreeRefusal(t *testing.T, rec *httptest.ResponseRecorder, a []goAsk, want string) {
	t.Helper()
	if len(a) != 1 || a[0].url != "opencode.ai/inference/openai/v1/chat/completions" || a[0].auth != "Bearer sk-go-users-own" {
		t.Fatalf("asked %q, want one request to Zen with the Go key", askedWhere(a))
	}
	if a[0].apiKey != "" {
		t.Errorf("sent x-api-key %q to Zen", a[0].apiKey)
	}
	if !strings.Contains(a[0].body, `"model":"deepseek-v4.1-flash-free"`) {
		t.Error("Zen request did not name deepseek-v4.1-flash-free")
	}
	if rec.Code != 429 || !strings.Contains(rec.Body.String(), want) {
		t.Fatalf("answered %d %s, want 429 with %q", rec.Code, rec.Body, want)
	}
}

// Claude Code asking one of Zen's free models Go turns away (51bit.eth's
// case): asked again at Zen's free tier with the user's key, as OpenCode
// holding it asks there, and signed out when Zen turns the key away.
func TestOpenCodeGoRefusedFreeModelAskedAtZenWithTheKey(t *testing.T) {
	for _, refuse := range []bool{false, true} {
		s, asked, _ := zenKeyServer(t, []string{"deepseek-v4.1-flash-free"}, func(auth string) (int, string) {
			if refuse && auth != "Bearer public" {
				return 401, `{"type":"error","error":{"type":"AuthError","message":"Invalid API key."}}`
			}
			return 200, "from zen"
		})
		// a free model known to no catalog: asked at Go first
		rec := goClaudeAsk(s, "go/deepseek-v4.1-flash-free")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from zen") {
			t.Fatalf("refuse=%v: answered %d %s", refuse, rec.Code, rec.Body)
		}
		a := asked()
		want := 2
		if refuse {
			want = 3
		}
		if len(a) != want || !strings.Contains(a[0].url, "/inference/go/") || strings.Contains(a[1].url, "/inference/go/") {
			t.Fatalf("refuse=%v: asked %+v", refuse, a)
		}
		if a[1].auth != "Bearer sk-go-users-own" {
			t.Errorf("refuse=%v: Zen asked with %q, want the user's key", refuse, a[1].auth)
		}
		if refuse && (a[2].auth != "Bearer public" || a[2].apiKey != "" && a[2].apiKey != "public" || a[2].url != a[1].url) {
			t.Errorf("signed out again with %+v", a[2])
		}
	}
}

// CorrectRoad on X again (v0.1.5573): group/deepseek-v4-1-flash, whose one
// member is DeepSeek V4.1 Flash Free on an OpenCode Go key, answered 429
// insufficient_quota "OpenCode Go: Free usage limit reached. Free models
// work in OpenCode …". A group's pick takes the same way as the model
// asked by name: once to Zen's free tier, with the user's Go key, and the
// agent gets Zen's own 429 with Zen's words. The later asks magpie holds
// until Zen's Retry-After say the same words. A free-limit rest is not
// kept across the update's restart, so on v0.1.5573 that answer was Zen
// refusing a request made with the key, not a rest left from "public".
func TestZenFreeOnGoThroughAGroup(t *testing.T) {
	const refusal = `{"type":"error","error":{"type":"FreeUsageLimitError","message":"Free usage limit reached. Free models work in OpenCode (https://opencode.ai); subscribe to OpenCode Go to keep going: https://opencode.ai/go"}}`
	s, asked, _ := zenKeyServer(t, nil, func(string) (int, string) { return 429, refusal })
	if err := provider.SaveGroup(provider.Group{ID: "deepseek-v4-1-flash", Name: "deepseek-v4-1-flash", Members: []string{"go/deepseek-v4.1-flash-free"}}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"group/deepseek-v4-1-flash","stream":true,"messages":[{"role":"user","content":"hello"}]}`)))
	checkZenFreeRefusal(t, rec, asked(), "Free usage limit reached. Free models work in OpenCode")
}

// consoleFake is OpenCode's Console answering GET /api/v2/config with
// providers, as it names the providers of a key's workspace, and what
// it was asked with.
func consoleFake(t *testing.T, providers string) func() []http.Header {
	t.Helper()
	var mu sync.Mutex
	var got []http.Header
	c := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Header.Clone())
		mu.Unlock()
		if r.URL.Path != "/console/api/v2/config" || r.Header.Get("Authorization") != "Bearer sk-go-users-own" {
			http.Error(w, `{"_tag":"Unauthorized"}`, 401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"providers":`+providers+`}`)
	}))
	t.Cleanup(c.Close)
	t.Cleanup(provider.OpenCodeConsoleForTests(c.URL + "/console"))
	return func() []http.Header { mu.Lock(); defer mu.Unlock(); return slices.Clone(got) }
}

// CorrectRoad on X (v0.1.5573): OpenCode 2.4.3's request to Zen's free
// tier, which was served, carried x-opencode-org-id; magpie's, signed
// with the Go key and refused 429 "Free usage limit reached", didn't.
// OpenCode holding a key asks the Console's config with it and sends the
// headers the Console gives its opencode provider. A Go key's request for
// one of Zen's free models carries them too, the Console asked once for
// the key; asked again signed out it carries none, as OpenCode signed out
// asks no Console.
func TestZenFreeOnGoCarriesTheConsolesOrg(t *testing.T) {
	consoleAsked := consoleFake(t, `{"opencode":{"headers":{"x-opencode-org-id":"wrk_01FAKE","Authorization":"Bearer not-this","x-opencode-session":"not-this"}},"opencode-go":{"headers":{"x-go-only":"1"}}}`)
	signedOut := false
	s, asked, headers := zenKeyServer(t, nil, func(auth string) (int, string) {
		if signedOut && auth != "Bearer public" {
			return 401, `{"type":"error","error":{"type":"AuthError","message":"Invalid API key."}}`
		}
		return 200, "from zen"
	})
	for range 2 {
		if rec := askGo(s, "deepseek-v4.1-flash-free"); rec.Code != 200 {
			t.Fatalf("answered %d %s", rec.Code, rec.Body)
		}
	}
	a, h := asked(), headers()
	if len(a) != 2 {
		t.Fatalf("asked %+v", a)
	}
	for i, x := range h {
		if a[i].auth != "Bearer sk-go-users-own" || x.Get("x-opencode-org-id") != "wrk_01FAKE" ||
			x.Get("x-go-only") != "" || strings.Contains(x.Get("x-opencode-session"), "not-this") {
			t.Fatalf("request %d went %q with %v", i, a[i].auth, x)
		}
	}
	c := consoleAsked()
	if len(c) != 1 || c[0].Get("Accept") != "application/json" || !strings.HasPrefix(c[0].Get("User-Agent"), "opencode/latest/") {
		t.Fatalf("the Console was asked %v", c)
	}

	// refused as a key, asked signed out: no Console's header goes
	signedOut = true
	n := len(asked())
	if rec := askGo(s, "deepseek-v4.1-flash-free"); rec.Code != 200 {
		t.Fatalf("answered %d %s", rec.Code, rec.Body)
	}
	a, h = asked()[n:], headers()[n:]
	if len(a) != 2 || a[1].auth != "Bearer public" || h[0].Get("x-opencode-org-id") != "wrk_01FAKE" || h[1].Get("x-opencode-org-id") != "" {
		t.Fatalf("asked %+v with %v", a, h)
	}
}

// A Console that names no header for the key, or refuses it, adds none,
// and the request goes as it did.
func TestZenFreeOnGoConsoleSilent(t *testing.T) {
	for _, providers := range []string{`{}`, `{"opencode":{"headers":{}}}`, `"not an object"`} {
		consoleAsked := consoleFake(t, providers)
		s, asked, headers := zenKeyServer(t, nil, func(string) (int, string) { return 200, "from zen" })
		if rec := askGo(s, "deepseek-v4.1-flash-free"); rec.Code != 200 {
			t.Fatalf("%s: answered %d %s", providers, rec.Code, rec.Body)
		}
		if a, h := asked(), headers(); len(a) != 1 || a[0].auth != "Bearer sk-go-users-own" || h[0].Get("x-opencode-org-id") != "" {
			t.Fatalf("%s: asked %+v with %v", providers, a, h)
		}
		if len(consoleAsked()) != 1 {
			t.Fatalf("%s: the Console was asked %d times", providers, len(consoleAsked()))
		}
	}
}

// askedWhere is where each request went and how it was signed, without its body.
func askedWhere(a []goAsk) []string {
	var s []string
	for _, x := range a {
		s = append(s, x.url+" "+x.auth)
	}
	return s
}

// CorrectRoad on X (v0.1.5592): OpenCode signed in to an account sends
// Zen's free tier the account's access token and the org the Console
// names for it, where magpie sent the Go key. Signed in to the account in
// magpie, a free model goes so; a paid one keeps the key. Zen turning the
// token away has it refreshed before the next request, and the request
// asked again signed out, with no header the Console gave the token.
func TestZenFreeSignedWithTheOpenCodeAccount(t *testing.T) {
	var mu sync.Mutex
	var console []string
	c := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		console = append(console, r.URL.Path+" "+r.Header.Get("Authorization")+" "+r.Header.Get("x-org-id"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/console/auth/device/token" && strings.Contains(string(b), `"refresh_token":"oc-refresh-1"`):
			io.WriteString(w, `{"access_token":"oc-access-2","refresh_token":"oc-refresh-2","expires_in":3600}`)
		case r.URL.Path == "/console/api/v2/config" && strings.HasPrefix(r.Header.Get("Authorization"), "Bearer oc-access-") && r.Header.Get("x-org-id") == "org_1":
			io.WriteString(w, `{"providers":{"opencode":{"headers":{"x-opencode-org-id":"wrk_account"}}}}`)
		case r.URL.Path == "/console/api/v2/config" && r.Header.Get("Authorization") == "Bearer sk-go-users-own":
			io.WriteString(w, `{"providers":{"opencode":{"headers":{"x-opencode-org-id":"wrk_key"}}}}`)
		default:
			http.Error(w, `{"error":"invalid_grant"}`, 400)
		}
	}))
	t.Cleanup(c.Close)
	t.Cleanup(provider.OpenCodeConsoleForTests(c.URL + "/console"))
	refuse := false
	s, asked, headers := zenKeyServer(t, nil, func(auth string) (int, string) {
		if refuse && auth == "Bearer oc-access-1" {
			return 401, `{"type":"error","error":{"type":"AuthError","message":"Invalid API key."}}`
		}
		return 200, "from zen"
	})
	account := `{"access":"oc-access-1","refresh":"oc-refresh-1","expires":` + fmt.Sprint(time.Now().Add(time.Hour).UnixMilli()) +
		`,"server":"` + c.URL + `/console","accountId":"acc_1","email":"a@example.com","orgId":"org_1","orgName":"One"}`
	if err := os.WriteFile(filepath.Join(filepath.Dir(provider.Path()), "opencode-account.json"), []byte(account), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, m := range []string{"deepseek-v4.1-flash-free", "glm-5.3"} {
		if rec := askGo(s, m); rec.Code != 200 {
			t.Fatalf("%s answered %d %s", m, rec.Code, rec.Body)
		}
	}
	a, h := asked(), headers()
	if len(a) != 2 || !strings.HasPrefix(a[0].url, "opencode.ai/inference/") || strings.HasPrefix(a[0].url, "opencode.ai/inference/go/") ||
		a[0].auth != "Bearer oc-access-1" || h[0].Get("x-opencode-org-id") != "wrk_account" {
		t.Fatalf("the free model went %q with %v", askedWhere(a), h)
	}
	if !strings.HasPrefix(a[1].url, "opencode.ai/inference/go/") || a[1].auth != "Bearer sk-go-users-own" || h[1].Get("x-opencode-org-id") != "" {
		t.Fatalf("the paid model went %q with %v", askedWhere(a[1:]), h[1])
	}

	refuse = true
	n := len(asked())
	if rec := askGo(s, "deepseek-v4.1-flash-free"); rec.Code != 200 {
		t.Fatalf("answered %d %s", rec.Code, rec.Body)
	}
	a, h = asked()[n:], headers()[n:]
	if len(a) != 2 || a[0].auth != "Bearer oc-access-1" || a[1].auth != "Bearer public" || h[1].Get("x-opencode-org-id") != "" {
		t.Fatalf("turned away, asked %q with %v", askedWhere(a), h)
	}
	n = len(asked())
	if rec := askGo(s, "deepseek-v4.1-flash-free"); rec.Code != 200 {
		t.Fatalf("answered %d %s", rec.Code, rec.Body)
	}
	a, h = asked()[n:], headers()[n:]
	if len(a) != 1 || a[0].auth != "Bearer oc-access-2" || h[0].Get("x-opencode-org-id") != "wrk_account" {
		t.Fatalf("refreshed, asked %q with %v", askedWhere(a), h)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Contains(console, "/console/auth/device/token  ") {
		t.Fatalf("the Console was asked %q", console)
	}
}
