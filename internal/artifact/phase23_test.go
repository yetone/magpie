package artifact

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestPhase23KeepEndpointSchedulesLoop(t *testing.T) {
	dir := t.TempDir()
	origDir := Dir
	Dir = func() string { return dir }
	origTick := endpointScheduleTick
	endpointScheduleTick = 15 * time.Millisecond
	t.Cleanup(func() {
		endpointScheduleTick = origTick
		CloseDBs()
		Dir = origDir
	})

	caps, err := ParseCapabilities([]byte(`{
		"db": {},
		"endpoints": {
			"paths": {"/tick": {"post": {}}},
			"schedules": [{"name": "auto", "everySeconds": 3600, "path": "/tick", "method": "POST"}]
		}
	}`))
	if err != nil {
		t.Fatalf("ParseCapabilities: %v", err)
	}
	a, err := PublishPage(Publish{
		Title:        "Auto Schedule",
		Page:         []byte("<!doctype html><title>Auto</title><p>ok</p>"),
		Files:        map[string][]byte{"_endpoints.js": []byte(`export default async function(req, ctx) { await ctx.db.set("runs/last", { by: req.headers["x-magpie-schedule"] || "" }); return { status: 200, body: { ok: true } }; }`)},
		Capabilities: caps,
	})
	if err != nil {
		t.Fatalf("PublishPage: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		KeepEndpointSchedules(ctx)
	}()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		logs, _ := EndpointScheduleLogs(a.ID)
		if len(logs) >= 1 && logs[0].Schedule == "auto" && logs[0].Status == 200 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("KeepEndpointSchedules did not exit after cancel")
	}

	logs, err := EndpointScheduleLogs(a.ID)
	if err != nil || len(logs) != 1 || logs[0].Schedule != "auto" || logs[0].Status != 200 {
		t.Fatalf("unexpected schedule logs: %+v err=%v", logs, err)
	}
	who, _ := LocalViewer()
	db, err := OpenDB(a.ID, a.Latest().N, who)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	doc, err := db.Get("runs/last")
	if err != nil || doc == nil || doc.Data["by"] != "auto" {
		t.Fatalf("expected DB write from background schedule, got %+v err=%v", doc, err)
	}
}

func TestPhase23MotionStarterType(t *testing.T) {
	dir := t.TempDir()
	origDir := Dir
	Dir = func() string { return dir }
	t.Cleanup(func() {
		CloseDBs()
		Dir = origDir
	})

	tp, ok := ArtifactTypeByID("motion")
	if !ok {
		t.Fatal("motion built-in type missing")
	}
	if tp.Icon != "film" || len(tp.OfflineLibs) == 0 {
		t.Fatalf("unexpected motion manifest: %+v", tp)
	}
	rendered := string(RenderTypeStarter(tp, `Demo <script>x</script>`, `Keyframes & "easing"`))
	if strings.Contains(rendered, "<script>x</script>") || !strings.Contains(rendered, "/a/_libs/fonts.css") || !strings.Contains(rendered, "canvas") {
		t.Fatalf("unexpected motion starter output (len=%d)", len(rendered))
	}
	a, err := CreateFromType("motion", "Launch Reel", "Motion test", "test")
	if err != nil {
		t.Fatalf("CreateFromType(motion): %v", err)
	}
	if !a.Latest().Capabilities.Has("db") || !a.Latest().Capabilities.Has("downloads") {
		t.Fatalf("motion caps missing: %+v", a.Latest().Capabilities)
	}
	g, err := GuideWithType(nil, "motion")
	if err != nil || !strings.Contains(g, "motion (Motion Studio)") {
		t.Fatalf("GuideWithType(motion): err=%v out=%s", err, g)
	}
}
