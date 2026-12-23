package artifact

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
)

func TestPhase13MoeJSEventLoopTimersCryptoAndEncoding(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	caps, err := ParseCapabilities(json.RawMessage(`{"db":{},"endpoints":{"openapi":"3.1.0","paths":{"/crypto":{"post":{}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	handler := `
export default async function(req, ctx) {
  // Dangling interval must not keep event loop stuck once handler resolves.
  setInterval(() => {}, 50);
  await new Promise((resolve) => setTimeout(resolve, 15));
  const uuid = crypto.randomUUID();
  const rand = crypto.getRandomValues(new Uint8Array(16));
  const digestBuf = await crypto.subtle.digest("SHA-256", new TextEncoder().encode("hello-magpie"));
  const digestHex = Array.from(new Uint8Array(digestBuf)).map((b) => b.toString(16).padStart(2, "0")).join("");
  const key = await crypto.subtle.importKey("raw", new TextEncoder().encode("secret-k"), { name: "HMAC", hash: "SHA-256" }, false, ["sign", "verify"]);
  const sigBuf = await crypto.subtle.sign("HMAC", key, new TextEncoder().encode("payload"));
  const sigHex = Array.from(new Uint8Array(sigBuf)).map((b) => b.toString(16).padStart(2, "0")).join("");
  const valid = await crypto.subtle.verify("HMAC", key, sigBuf, new TextEncoder().encode("payload"));
  const tampered = new Uint8Array(sigBuf.slice(0));
  tampered[0] ^= 0xff;
  const invalid = await crypto.subtle.verify("HMAC", key, tampered, new TextEncoder().encode("payload"));
  const decoded = new TextDecoder().decode(new TextEncoder().encode("你好 Magpie 🚀"));
  const rt = atob(btoa("hello-b64"));
  const u = new URL("https://example.com/a?x=1&y=2");
  return {
    status: 200,
    body: {
      uuid,
      randLen: rand.length,
      digestHex,
      sigHex,
      valid,
      invalid,
      decoded,
      rt,
      q: u.searchParams.get("y"),
      perfOk: typeof performance.now() === "number",
    },
  };
}`
	a, err := PublishPage(Publish{
		Page:         []byte("<!doctype html><title>P13Crypto</title><p>ok</p>"),
		Capabilities: caps,
		Files:        map[string][]byte{"_endpoints.js": []byte(handler)},
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := InvokeEndpoint(context.Background(), a.ID, 0, EndpointRequest{Method: "POST", Path: "/crypto"}, Viewer{ID: "u1", Level: LevelOwner})
	if err != nil {
		t.Fatalf("InvokeEndpoint failed: %v", err)
	}
	m, ok := res.Body.(map[string]any)
	if !ok {
		t.Fatalf("unexpected body: %#v", res.Body)
	}
	wantSHA := sha256.Sum256([]byte("hello-magpie"))
	if m["digestHex"] != hex.EncodeToString(wantSHA[:]) {
		t.Errorf("digestHex = %v, want %s", m["digestHex"], hex.EncodeToString(wantSHA[:]))
	}
	mac := hmac.New(sha256.New, []byte("secret-k"))
	mac.Write([]byte("payload"))
	if m["sigHex"] != hex.EncodeToString(mac.Sum(nil)) {
		t.Errorf("sigHex = %v, want %s", m["sigHex"], hex.EncodeToString(mac.Sum(nil)))
	}
	if m["valid"] != true || m["invalid"] != false {
		t.Errorf("HMAC verify mismatch: valid=%v invalid=%v", m["valid"], m["invalid"])
	}
	if uuid, _ := m["uuid"].(string); len(uuid) != 36 || uuid[14] != '4' {
		t.Errorf("invalid uuid v4: %q", uuid)
	}
	if m["decoded"] != "你好 Magpie 🚀" || m["rt"] != "hello-b64" || m["q"] != "2" || m["perfOk"] != true {
		t.Errorf("encoding/URL mismatch: %#v", m)
	}
}

func TestPhase13MoeJSScopedFetchAndSSRFProtection(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// 1. Where a fetch may connect (production default: loopback refused).
	endpointAllowLoopbackForTest.Store(false)
	for _, blocked := range []string{
		"127.0.0.1", "::1", "::ffff:127.0.0.1", "10.0.0.1", "172.16.0.5", "192.168.1.1",
		"169.254.169.254", "100.64.0.1", "fe80::1", "fd00::1", "0.0.0.0", "198.18.0.7",
		// an IPv4 address inside an IPv6 one
		"64:ff9b::a9fe:a9fe", "64:ff9b::7f00:1", "64:ff9b:1::a00:1", "2002:7f00:1::", "2002:a9fe:a9fe::1",
		"2001::1", "::127.0.0.1", "fec0::1", "2001:db8::1",
	} {
		if endpointAddrOK(netip.MustParseAddr(blocked)) {
			t.Errorf("an endpoint's fetch may connect to %s", blocked)
		}
	}
	for _, open := range []string{"93.184.216.34", "2606:4700:4700::1111"} {
		if !endpointAddrOK(netip.MustParseAddr(open)) {
			t.Errorf("an endpoint's fetch may not connect to %s", open)
		}
	}

	// Spin up two loopback servers: one allowed, one disallowed (to verify origin & redirect blocks).
	otherSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "secret-other")
	}))
	defer otherSrv.Close()

	allowedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect-away" {
			http.Redirect(w, r, otherSrv.URL+"/steal", http.StatusFound)
			return
		}
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true,"method":"`+r.Method+`","echo":`+jsonQuote(string(body))+`}`)
	}))
	defer allowedSrv.Close()

	// 2. Without capabilities.network.origins, fetch must fail (zero network).
	capsNoNet, err := ParseCapabilities(json.RawMessage(`{"endpoints":{"openapi":"3.1.0","paths":{"/ping":{"post":{}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	aNoNet, err := PublishPage(Publish{
		Page:         []byte("<!doctype html><title>NoNet</title><p>ok</p>"),
		Capabilities: capsNoNet,
		Files:        map[string][]byte{"_endpoints.js": []byte(`export default async () => { const r = await fetch("` + allowedSrv.URL + `/ok"); return await r.text(); }`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := InvokeEndpoint(context.Background(), aNoNet.ID, 0, EndpointRequest{Method: "POST", Path: "/ping"}, Viewer{ID: "u1", Level: LevelOwner}); err == nil {
		t.Fatal("expected fetch without network.origins to fail")
	}

	// 3. Even when loopback origin IS declared in network.origins, SSRF guard blocks 127.0.0.1 by default!
	capsWithOrigin, err := ParseCapabilities(json.RawMessage(`{"network":{"origins":["` + allowedSrv.URL + `"]},"endpoints":{"openapi":"3.1.0","paths":{"/proxy":{"post":{}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	aWithOrigin, err := PublishPage(Publish{
		Page:         []byte("<!doctype html><title>ScopedNet</title><p>ok</p>"),
		Capabilities: capsWithOrigin,
		Files: map[string][]byte{"_endpoints.js": []byte(`
export default async function(req) {
  const r = await fetch(req.body.url, { method: req.body.method || "GET", body: req.body.payload });
  return { status: r.status, body: await r.text() };
}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := InvokeEndpoint(context.Background(), aWithOrigin.ID, 0, EndpointRequest{
		Method: "POST",
		Path:   "/proxy",
		Body:   map[string]any{"url": allowedSrv.URL + "/ok"},
	}, Viewer{ID: "u1", Level: LevelOwner}); err == nil || !strings.Contains(err.Error(), "not on the public internet") {
		t.Fatalf("expected a refusal of loopback in default mode, got err=%v", err)
	}

	// 4. Enable loopback ONLY for test server verification: declared origin succeeds,
	//    undeclared origin is blocked, and redirect to undeclared origin is blocked!
	endpointAllowLoopbackForTest.Store(true)
	defer endpointAllowLoopbackForTest.Store(false)

	okRes, err := InvokeEndpoint(context.Background(), aWithOrigin.ID, 0, EndpointRequest{
		Method: "POST",
		Path:   "/proxy",
		Body:   map[string]any{"url": allowedSrv.URL + "/hello", "method": "POST", "payload": "hi-upstream"},
	}, Viewer{ID: "u1", Level: LevelOwner})
	if err != nil {
		t.Fatalf("expected declared origin fetch to succeed, got %v", err)
	}
	if bodyStr, _ := okRes.Body.(string); !strings.Contains(bodyStr, `"echo":"hi-upstream"`) {
		t.Fatalf("unexpected upstream echo: %#v", okRes.Body)
	}

	// Undeclared origin must be refused.
	if _, err := InvokeEndpoint(context.Background(), aWithOrigin.ID, 0, EndpointRequest{
		Method: "POST",
		Path:   "/proxy",
		Body:   map[string]any{"url": otherSrv.URL + "/steal"},
	}, Viewer{ID: "u1", Level: LevelOwner}); err == nil || !strings.Contains(err.Error(), "not declared") {
		t.Fatalf("expected undeclared origin error, got %v", err)
	}

	// Redirect from allowed origin to undeclared origin must be refused.
	if _, err := InvokeEndpoint(context.Background(), aWithOrigin.ID, 0, EndpointRequest{
		Method: "POST",
		Path:   "/proxy",
		Body:   map[string]any{"url": allowedSrv.URL + "/redirect-away"},
	}, Viewer{ID: "u1", Level: LevelOwner}); err == nil || !strings.Contains(err.Error(), "not declared") {
		t.Fatalf("expected redirect to undeclared origin to be blocked, got %v", err)
	}
}

// What a name resolved to is judged whole: one address on the user's network
// refuses it. A fake-IP resolver's answers (Clash's TUN) still work.
func TestEndpointFetchResolvedAddresses(t *testing.T) {
	for _, c := range []struct {
		name    string
		answers []string
		dial    []string // nil: refused
	}{
		{"public", []string{"93.184.216.34", "2606:4700:4700::1111"}, []string{"93.184.216.34", "2606:4700:4700::1111"}},
		{"private beside public", []string{"93.184.216.34", "192.168.1.1"}, nil},
		{"NAT64 of the metadata address", []string{"64:ff9b::a9fe:a9fe"}, nil},
		{"6to4 of loopback", []string{"2002:7f00:1::"}, nil},
		{"none", nil, nil},
		{"fake IP", []string{"198.18.0.7"}, []string{"198.18.0.7"}},
		{"fake IP and its made-up AAAA", []string{"198.18.0.7", "fdfe:dcba:9876::7"}, []string{"198.18.0.7"}},
		{"that AAAA alone", []string{"fdfe:dcba:9876::7"}, nil},
		{"private beside a fake IP", []string{"198.18.0.7", "10.0.0.1"}, nil},
	} {
		var in []netip.Addr
		for _, a := range c.answers {
			in = append(in, netip.MustParseAddr(a))
		}
		out, err := endpointAddrs("api.example.com", in)
		var got []string
		for _, a := range out {
			got = append(got, a.String())
		}
		if (err != nil) != (c.dial == nil) || strings.Join(got, " ") != strings.Join(c.dial, " ") {
			t.Errorf("%s: dials %v, %v; want %v", c.name, got, err, c.dial)
		}
	}
}

// An env.json that can't be read stops the endpoint: run without its secrets
// it would take a missing key for one that was never set.
func TestEndpointEnvUnreadable(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	caps, err := ParseCapabilities(json.RawMessage(`{"db":{},"endpoints":{"openapi":"3.1.0","paths":{"/open":{"get":{}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := PublishPage(Publish{
		Page:         []byte("<!doctype html><title>Env</title><p>ok</p>"),
		Capabilities: caps,
		Files: map[string][]byte{"_endpoints.js": []byte(`
export default async function(req, ctx) {
  return { status: 200, body: ctx.env.KEY ? "locked" : "open to all" };
}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	who := Viewer{ID: "u1", Level: LevelOwner}
	get := func() (*EndpointResponse, error) {
		return InvokeEndpoint(context.Background(), a.ID, 0, EndpointRequest{Method: "GET", Path: "/open"}, who)
	}
	if _, err := SetEndpointEnv(a.ID, map[string]string{"KEY": "k"}); err != nil {
		t.Fatal(err)
	}
	if res, err := get(); err != nil || res.Body != "locked" {
		t.Fatalf("with its env: %+v, %v", res, err)
	}
	if err := os.WriteFile(endpointEnvPath(a.ID), []byte(`{"KEY": "k`), 0o600); err != nil {
		t.Fatal(err)
	}
	if res, err := get(); err == nil {
		t.Errorf("a half-written env.json: the endpoint ran and answered %v", res.Body)
	} else if strings.Contains(err.Error(), a.ID) {
		t.Errorf("the page reads where the file is: %v", err)
	}
	if out, err := RunEndpointScript(context.Background(), a.ID, 0, `return env.KEY || "none"`, nil, who); err == nil {
		t.Errorf("a half-written env.json: run_script ran and answered %v", out)
	}
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
