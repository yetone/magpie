package artifact

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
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

	// 1. Direct SSRF IP classification check (production default: loopback forbidden).
	endpointAllowLoopbackForTest.Store(false)
	for _, blocked := range []string{"127.0.0.1", "::1", "::ffff:127.0.0.1", "10.0.0.1", "172.16.0.5", "192.168.1.1", "169.254.169.254", "100.64.0.1", "fe80::1", "0.0.0.0"} {
		ip := net.ParseIP(blocked)
		if !isForbiddenEndpointIP(ip) {
			t.Fatalf("expected IP %s to be forbidden by SSRF guard", blocked)
		}
	}
	if isForbiddenEndpointIP(net.ParseIP("93.184.216.34")) {
		t.Fatal("expected public IP 93.184.216.34 to be allowed")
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
	}, Viewer{ID: "u1", Level: LevelOwner}); err == nil || !strings.Contains(err.Error(), "SSRF") {
		t.Fatalf("expected SSRF refusal on loopback in default mode, got err=%v", err)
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

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
