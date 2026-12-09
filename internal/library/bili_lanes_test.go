package library

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
)

// TestBiliServeDetectsOncePerLook: KeepLinked runs keepBiliServe every
// 30 s. Where bili is installed, each tick built and detected every agent
// magpie knows (~0.9 MB) to find which go through bili's prefix. Which
// agents are here is looked for once in biliLanesEvery, and again after a
// lane is switched; whether a lane goes through bili is read every tick,
// so bili start is started again as soon as a lane needs it.
func TestBiliServeDetectsOncePerLook(t *testing.T) {
	h := sandbox(t)
	dir := filepath.Join(h, "zed-config")
	t.Setenv("MAGPIE_ZED_CONFIG_DIR", dir)
	zs := filepath.Join(dir, "settings.json")
	gw := gateway.URL() + "/v1"
	zed := func(url string) {
		write(t, zs, `{"language_models":{"openai_compatible":{"magpie":{"api_url":"`+url+`","available_models":[]}}}}`)
	}
	zed(gw)

	path, det, serve, serving := biliPath, detected, biliServe, biliServing
	t.Cleanup(func() {
		biliPath, detected, biliServe, biliServing = path, det, serve, serving
		forgetBiliLanes()
	})
	forgetBiliLanes()
	biliPath = func() string { return filepath.Join(h, "bin", "bili") }
	asked, served := 0, 0
	detected = func() []*agent.Agent { asked++; return det() }
	biliServe = func(string) error { served++; return nil }
	biliServing = func() bool { return false }

	for range 3 {
		keepBiliServe(context.Background())
	}
	if asked != 1 || served != 0 {
		t.Fatalf("lane off: agents detected %d times, bili started %d; want 1, 0", asked, served)
	}
	zed(biliPrefix + gw)
	keepBiliServe(context.Background())
	if asked != 1 || served != 1 {
		t.Fatalf("lane on: agents detected %d times, bili started %d; want 1, 1", asked, served)
	}
	biliLanesSeen.Lock()
	biliLanesSeen.at = time.Now().Add(-biliLanesEvery)
	biliLanesSeen.Unlock()
	keepBiliServe(context.Background())
	if asked != 2 || served != 2 {
		t.Fatalf("after %v: agents detected %d times, bili started %d; want 2, 2", biliLanesEvery, asked, served)
	}
	forgetBiliLanes()
	keepBiliServe(context.Background())
	if asked != 3 {
		t.Fatalf("after a lane was switched: agents detected %d times, want 3", asked)
	}
}

// BenchmarkKeepBiliServe is one tick of KeepLinked's billion-context
// keeper where bili is installed and answering, with Zed's lane on.
func BenchmarkKeepBiliServe(b *testing.B) {
	h := b.TempDir()
	b.Setenv("HOME", h)
	dir := filepath.Join(h, "zed-config")
	b.Setenv("MAGPIE_ZED_CONFIG_DIR", dir)
	p := filepath.Join(dir, "settings.json")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"language_models":{"openai_compatible":{"magpie":{"api_url":"`+biliPrefix+gateway.URL()+`/v1","available_models":[]}}}}`), 0o600); err != nil {
		b.Fatal(err)
	}
	path, serving := biliPath, biliServing
	b.Cleanup(func() { biliPath, biliServing = path, serving; forgetBiliLanes() })
	biliPath = func() string { return filepath.Join(h, "bin", "bili") }
	biliServing = func() bool { return true }
	b.ReportAllocs()
	for b.Loop() {
		keepBiliServe(context.Background())
	}
}
