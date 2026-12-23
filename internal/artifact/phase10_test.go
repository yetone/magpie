package artifact

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestPhase10EndpointsBunSandboxEnvTimersAndScopedFetch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	bin := endpointBunBin()
	if bin == "" {
		t.Skip("bun binary not available in test environment")
	}

	// Spin up an allowed target origin and a disallowed target origin.
	allowedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "secret=dropme")
		_ = json.NewEncoder(w).Encode(map[string]any{"remote": "ok", "auth": r.Header.Get("X-Api-Key")})
	}))
	defer allowedSrv.Close()

	blockedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"evil":true}`))
	}))
	defer blockedSrv.Close()

	capsRaw := `{"db":{},"network":{"origins":[` + mustJSON(allowedSrv.URL) + `]},"endpoints":{"openapi":"3.1.0","paths":{"/check":{"post":{}}}}}`
	caps, err := ParseCapabilities(json.RawMessage(capsRaw))
	if err != nil {
		t.Fatalf("ParseCapabilities: %v", err)
	}
	handler := `export default async function(req, ctx) {
		await new Promise((r) => setTimeout(r, 15));
		const buf = await crypto.subtle.digest("SHA-256", new TextEncoder().encode("magpie"));
		const hex = Array.from(new Uint8Array(buf)).map((b) => b.toString(16).padStart(2, "0")).join("");
		await ctx.db.set("notes/n1", { ok: true, keyLen: (ctx.env.API_KEY || "").length });
		const doc = await ctx.db.get("notes/n1");
		const r = await fetch(req.body.url, { headers: { "X-Api-Key": ctx.env.API_KEY || "" } });
		const remote = await r.json();
		return {
			status: 200,
			body: {
				hexPrefix: hex.slice(0, 8),
				bunType: typeof Bun,
				procType: typeof process,
				doc: doc && doc.data,
				remote,
				gotCookie: r.headers.get("set-cookie"),
			}
		};
	}`
	a, err := PublishPage(Publish{
		Page:         []byte("<!doctype html><title>EP10</title><p>ok</p>"),
		Capabilities: caps,
		Files:        map[string][]byte{"_endpoints.js": []byte(handler)},
	})
	if err != nil {
		t.Fatalf("PublishPage: %v", err)
	}

	// Secret env storage: validates keys, persists 0600, lists keys without values.
	if _, err := SetEndpointEnv(a.ID, map[string]string{"123BAD": "x"}); err == nil {
		t.Fatal("expected invalid env key error")
	}
	keys, err := SetEndpointEnv(a.ID, map[string]string{"API_KEY": "sk-secret-42", "TEMP_KEY": "rm-me"})
	if err != nil || !slices.Equal(keys, []string{"API_KEY", "TEMP_KEY"}) {
		t.Fatalf("SetEndpointEnv: keys=%v err=%v", keys, err)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(endpointEnvPath(a.ID))
		if err != nil {
			t.Fatalf("stat env.json: %v", err)
		}
		if perm := fi.Mode().Perm(); perm != 0o600 {
			t.Fatalf("env.json perms = %o, want 0600", perm)
		}
	}
	if del, err := DeleteEndpointEnv(a.ID, "TEMP_KEY"); err != nil || !del {
		t.Fatalf("DeleteEndpointEnv: del=%v err=%v", del, err)
	}
	if gotKeys, err := EndpointEnvKeys(a.ID); err != nil || !slices.Equal(gotKeys, []string{"API_KEY"}) {
		t.Fatalf("EndpointEnvKeys: %v %v", gotKeys, err)
	}

	who := Viewer{ID: "u_owner", Level: LevelOwner}

	// 1. Undeclared origin must be rejected even before dialing.
	if _, err := InvokeEndpoint(context.Background(), a.ID, 0, EndpointRequest{
		Method: "POST", Path: "/check", Body: map[string]any{"url": blockedSrv.URL + "/x"},
	}, who); err == nil || !strings.Contains(err.Error(), "not_granted") {
		t.Fatalf("expected undeclared origin rejection, got %v", err)
	}

	// 2. Declared loopback origin MUST be rejected by SSRF guard when allowLoopbackEndpointFetch is false.
	if _, err := InvokeEndpoint(context.Background(), a.ID, 0, EndpointRequest{
		Method: "POST", Path: "/check", Body: map[string]any{"url": allowedSrv.URL + "/ok"},
	}, who); err == nil || !strings.Contains(err.Error(), "blocked address") {
		t.Fatalf("expected SSRF loopback rejection, got %v", err)
	}

	// 3. With test loopback opt-in, scoped fetch + timers + crypto.subtle + db + ctx.env + global isolation all succeed.
	prevLoop := allowLoopbackEndpointFetch
	allowLoopbackEndpointFetch = true
	defer func() { allowLoopbackEndpointFetch = prevLoop }()

	res, err := InvokeEndpoint(context.Background(), a.ID, 0, EndpointRequest{
		Method: "POST", Path: "/check", Body: map[string]any{"url": allowedSrv.URL + "/ok"},
	}, who)
	if err != nil {
		t.Fatalf("InvokeEndpoint (bun): %v", err)
	}
	bm, ok := res.Body.(map[string]any)
	if !ok {
		t.Fatalf("unexpected body: %#v", res.Body)
	}
	if bm["bunType"] != "undefined" || bm["procType"] != "undefined" {
		t.Fatalf("host globals leaked into Bun sandbox: %#v", bm)
	}
	if bm["gotCookie"] != nil {
		t.Fatalf("Set-Cookie leaked through scoped fetch: %#v", bm["gotCookie"])
	}
	rem, _ := bm["remote"].(map[string]any)
	if rem["remote"] != "ok" || rem["auth"] != "sk-secret-42" {
		t.Fatalf("unexpected remote response: %#v", rem)
	}
	doc, _ := bm["doc"].(map[string]any)
	if doc["keyLen"] != float64(len("sk-secret-42")) {
		t.Fatalf("db round-trip mismatch: %#v", doc)
	}

	// 4. Verify run_script in Bun sandbox & moejs fallback both see ctx.env.
	sr, err := RunEndpointScript(context.Background(), a.ID, 0, `console.log("hi"); return { k: env.API_KEY, hasTimer: typeof setTimeout === "function" };`, nil, who)
	if err != nil || sr.Error != "" {
		t.Fatalf("RunEndpointScript (bun): sr=%+v err=%v", sr, err)
	}
	sm, _ := sr.Result.(map[string]any)
	if sm["k"] != "sk-secret-42" || sm["hasTimer"] != true || !strings.Contains(sr.Logs, "hi") {
		t.Fatalf("RunEndpointScript (bun) result mismatch: %+v", sr)
	}

	prevBin := endpointBunBin
	endpointBunBin = func() string { return "" }
	defer func() { endpointBunBin = prevBin }()
	srMoe, err := RunEndpointScript(context.Background(), a.ID, 0, `return { k: env.API_KEY };`, nil, who)
	if err != nil || srMoe.Error != "" {
		t.Fatalf("RunEndpointScript (moejs fallback): sr=%+v err=%v", srMoe, err)
	}
	smMoe, _ := srMoe.Result.(map[string]any)
	if smMoe["k"] != "sk-secret-42" {
		t.Fatalf("RunEndpointScript (moejs fallback) env mismatch: %+v", srMoe)
	}
}

func TestPhase10ServerOTConcurrentTextSplice(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	caps, err := ParseCapabilities(json.RawMessage(`{"server":{}}`))
	if err != nil {
		t.Fatalf("ParseCapabilities: %v", err)
	}
	a, err := PublishPage(Publish{
		Page:         []byte("<!doctype html><title>OT10</title><p>ok</p>"),
		Capabilities: caps,
	})
	if err != nil {
		t.Fatalf("PublishPage: %v", err)
	}
	alice := Viewer{ID: "u_alice", Level: LevelOwner}
	bob := Viewer{ID: "u_bob", Level: LevelOwner}

	// Initial text at seq=1: "Hello World"
	initText := "Hello World"
	snap1, err := SyncServerOps(context.Background(), a.ID, 0, 0, []ServerOp{
		{ID: "op1", Kind: "text", Key: "doc", TextOp: &ServerTextOp{Set: &initText}},
	}, alice)
	if err != nil || snap1.Seq != 1 || snap1.Texts["doc"] != "Hello World" {
		t.Fatalf("seed sync failed: snap=%+v err=%v", snap1, err)
	}

	// Concurrent edits both based on seq=1:
	// Alice inserts "Beautiful " at index 6 -> "Hello Beautiful World" (seq=2)
	snap2, err := SyncServerOps(context.Background(), a.ID, 0, 1, []ServerOp{
		{ID: "op2", Kind: "text", Key: "doc", TextOp: &ServerTextOp{Index: 6, Delete: 0, Insert: "Beautiful ", BaseSeq: 1}},
	}, alice)
	if err != nil || snap2.Texts["doc"] != "Hello Beautiful World" {
		t.Fatalf("alice sync failed: snap=%+v err=%v", snap2, err)
	}

	// Bob appends "!" at index 11 with BaseSeq=1 (before seeing Alice's seq=2 edit).
	// OT must shift index 11 -> 21 so the result is "Hello Beautiful World!".
	snap3, err := SyncServerOps(context.Background(), a.ID, 0, 1, []ServerOp{
		{ID: "op3", Kind: "text", Key: "doc", TextOp: &ServerTextOp{Index: 11, Delete: 0, Insert: "!", BaseSeq: 1}},
	}, bob)
	if err != nil || snap3.Texts["doc"] != "Hello Beautiful World!" {
		t.Fatalf("OT concurrent insert failed: got %q, want %q (err=%v)", snap3.Texts["doc"], "Hello Beautiful World!", err)
	}

	// Concurrent overlapping deletion: Alice deletes "Hello " (0..6) at baseSeq=3,
	// Bob simultaneously deletes "o Beau" (4..10) at baseSeq=3.
	if _, err := SyncServerOps(context.Background(), a.ID, 0, 3, []ServerOp{
		{ID: "op4", Kind: "text", Key: "doc", TextOp: &ServerTextOp{Index: 0, Delete: 6, Insert: "", BaseSeq: 3}},
	}, alice); err != nil {
		t.Fatalf("alice delete failed: %v", err)
	}
	snap5, err := SyncServerOps(context.Background(), a.ID, 0, 3, []ServerOp{
		{ID: "op5", Kind: "text", Key: "doc", TextOp: &ServerTextOp{Index: 4, Delete: 6, Insert: "W", BaseSeq: 3}},
	}, bob)
	if err != nil {
		t.Fatalf("bob overlapping delete failed: %v", err)
	}
	// After Alice deletes 0..6, text is "Beautiful World!".
	// Bob's delete of 4..10 overlapped 4..6 (already deleted), so Bob deletes 0..4 ("Beau") and inserts "W" -> "Wtiful World!".
	if snap5.Texts["doc"] != "Wtiful World!" {
		t.Fatalf("OT overlapping delete mismatch: got %q, want %q", snap5.Texts["doc"], "Wtiful World!")
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
