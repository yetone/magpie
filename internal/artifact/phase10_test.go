package artifact

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"slices"
	"testing"
)

// A page's endpoint code comes with the page: from an agent, or from whoever
// shared it. It has the page's db and its env, and nothing of this computer's.
func TestPhase10EndpointCodeReachesNothingOfTheComputer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	caps, err := ParseCapabilities(json.RawMessage(`{"db":{},"endpoints":{"openapi":"3.1.0","paths":{"/check":{"post":{}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	const body = `
		const got = [];
		for (const m of ["node:fs", "fs", "node:child_process", "bun", "node:os", "node:net", "bun:ffi"]) {
			for (const load of [() => import(m), () => (0, eval)("import('" + m + "')"), () => new Function("return import('" + m + "')")(), () => (async () => {}).constructor("return await import('" + m + "')")(), () => require(m), () => process.getBuiltinModule(m)]) {
				try { const x = await load(); if (x) got.push(m); } catch {}
			}
		}
		for (const n of ["Bun", "process", "require", "Worker", "WebSocket", "Deno"]) if (globalThis[n] !== undefined) got.push(n);
		return got;`
	a, err := PublishPage(Publish{
		Page:         []byte("<!doctype html><title>EP10</title><p>ok</p>"),
		Capabilities: caps,
		Files:        map[string][]byte{"_endpoints.js": []byte("export default async function(req, ctx) {" + body + "}")},
	})
	if err != nil {
		t.Fatal(err)
	}
	who := Viewer{ID: "u_owner", Level: LevelOwner}
	res, err := InvokeEndpoint(context.Background(), a.ID, 0, EndpointRequest{Method: "POST", Path: "/check"}, who)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := res.Body.([]any); res.Body == nil || len(got) > 0 {
		t.Errorf("a page's endpoint reached %v", res.Body)
	}
	sr, err := RunEndpointScript(context.Background(), a.ID, 0, body, nil, who)
	if err != nil || sr.Error != "" {
		t.Fatal(sr, err)
	}
	if got, ok := sr.Result.([]any); !ok || len(got) > 0 {
		t.Errorf("a script reached %v", sr.Result)
	}
}

func TestPhase10EndpointEnv(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	caps, err := ParseCapabilities(json.RawMessage(`{"db":{},"endpoints":{"openapi":"3.1.0","paths":{"/check":{"post":{}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := PublishPage(Publish{
		Page:         []byte("<!doctype html><title>EP10</title><p>ok</p>"),
		Capabilities: caps,
		Files:        map[string][]byte{"_endpoints.js": []byte(`export default async (req, ctx) => ({ k: ctx.env.API_KEY })`)},
	})
	if err != nil {
		t.Fatal(err)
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
	res, err := InvokeEndpoint(context.Background(), a.ID, 0, EndpointRequest{Method: "POST", Path: "/check"}, who)
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := res.Body.(map[string]any); m["k"] != "sk-secret-42" {
		t.Errorf("ctx.env gave %v", res.Body)
	}
	sr, err := RunEndpointScript(context.Background(), a.ID, 0, `return { k: env.API_KEY };`, nil, who)
	if err != nil || sr.Error != "" {
		t.Fatal(sr, err)
	}
	if m, _ := sr.Result.(map[string]any); m["k"] != "sk-secret-42" {
		t.Errorf("env gave a script %v", sr.Result)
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
