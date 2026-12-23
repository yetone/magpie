package artifact

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPhase3CapabilityParsers(t *testing.T) {
	// network: normalizes, deduplicates, rejects invalid origins
	nc, err := ParseNetworkConfig(json.RawMessage(`{"origins":["HTTPS://API.Example.COM/","https://api.example.com","http://localhost:8080"]}`))
	if err != nil {
		t.Fatalf("ParseNetworkConfig valid: %v", err)
	}
	if !slices.Equal(nc.Origins, []string{"https://api.example.com", "http://localhost:8080"}) {
		t.Fatalf("normalized origins = %v", nc.Origins)
	}
	for _, bad := range []string{
		`{"origins":["ftp://example.com"]}`,
		`{"origins":["https://example.com/path"]}`,
		`{"origins":["https://example.com?q=1"]}`,
		`{"origins":["https://user:pass@example.com"]}`,
	} {
		if _, err := ParseNetworkConfig(json.RawMessage(bad)); err == nil {
			t.Errorf("expected error for network config %s", bad)
		}
	}

	// reads: object sources, array sources, aliases, Resolve
	targetID := "aaaaaaaaaaaaaaaaaaaaaaaaaa"
	rc, err := ParseReadsConfig(json.RawMessage(`{"sources":{"inv":"http://127.0.0.1:3425/a/` + targetID + `/","direct":"` + targetID + `"}}`))
	if err != nil {
		t.Fatalf("ParseReadsConfig object: %v", err)
	}
	if rc.Resolve("inv") != targetID || rc.Resolve("direct") != targetID || rc.Resolve("undeclared") != "" {
		t.Fatalf("reads Resolve mismatch: inv=%q direct=%q undeclared=%q", rc.Resolve("inv"), rc.Resolve("direct"), rc.Resolve("undeclared"))
	}
	rcArr, err := ParseReadsConfig(json.RawMessage(`{"sources":[{"alias":"sales","artifact":"` + targetID + `"}]}`))
	if err != nil || rcArr.Resolve("sales") != targetID {
		t.Fatalf("ParseReadsConfig array: %v %+v", err, rcArr)
	}
	if _, err := ParseReadsConfig(json.RawMessage(`{"aliases":["bad alias!"]}`)); err == nil {
		t.Error("expected error for invalid reads alias")
	}

	// embed: valid pins vs traversal
	ec, err := ParseEmbedConfig(json.RawMessage(`{"frames":true,"pins":[{"uuid":"123e4567-e89b-12d3-a456-426614174000","path":"_dep/0/","module":true}]}`))
	if err != nil || !ec.Frames || len(ec.Pins) != 1 {
		t.Fatalf("ParseEmbedConfig valid: %v %+v", err, ec)
	}
	if _, err := ParseEmbedConfig(json.RawMessage(`{"pins":[{"uuid":"u1","path":"../escape/"}]}`)); err == nil {
		t.Error("expected error for traversal embed pin path")
	}

	// ui & session
	if uc, err := ParseUIConfig(json.RawMessage(`{"composer":true}`)); err != nil || !uc.Composer {
		t.Fatalf("ParseUIConfig: %v %+v", err, uc)
	}
	if sc, err := ParseSessionConfig(json.RawMessage(`{"model":"claude-sonnet","system":"Be concise."}`)); err != nil || sc.System != "Be concise." {
		t.Fatalf("ParseSessionConfig: %v %+v", err, sc)
	}
	if _, err := ParseSessionConfig(json.RawMessage(`{"system":"` + strings.Repeat("a", 20000) + `"}`)); err == nil {
		t.Error("expected error for oversized session system prompt")
	}

	// Full ParseCapabilities accepts all Phase 3 capabilities including 7 device perms
	caps, err := ParseCapabilities(json.RawMessage(`{
		"paste": {}, "network": {"origins": ["https://api.example.com"]},
		"reads": {"sources": {"inv": "` + targetID + `"}},
		"embed": {"frames": true}, "ui": {"composer": true}, "trace": {}, "session": {},
		"camera": {}, "microphone": {}, "geolocation": {}, "midi": {}, "motion": {}, "screenshare": {}, "speech": {}
	}`))
	if err != nil {
		t.Fatalf("ParseCapabilities phase 3: %v", err)
	}
	for _, name := range append([]string{"paste", "network", "reads", "embed", "ui", "trace", "session"}, DeviceCaps...) {
		if !caps.Has(name) || !slices.Contains(ServedCaps, name) {
			t.Errorf("capability %q missing from parsed caps or ServedCaps", name)
		}
	}
}

func TestSessionStoreThreadsUpdateAndWatch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	art, err := PublishPage(Publish{
		Page:         []byte("<!doctype html><title>Sess</title><p>hi</p>"),
		Capabilities: Capabilities{"session": json.RawMessage(`{}`)},
	})
	if err != nil {
		t.Fatal(err)
	}

	ch, stop := SessionWatch(art.ID)
	defer stop()

	m1, err := SessionAppend(art.ID, SessionMessage{Thread: "alpha", Role: "user", Text: "Hello"})
	if err != nil {
		t.Fatalf("SessionAppend alpha: %v", err)
	}
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("expected SessionWatch notification on append")
	}

	m2, err := SessionAppend(art.ID, SessionMessage{Thread: "alpha", Role: "assistant", Text: "Part 1", Status: "streaming"})
	if err != nil {
		t.Fatalf("SessionAppend assistant: %v", err)
	}
	if _, err := SessionAppend(art.ID, SessionMessage{Thread: "beta", Role: "user", Text: "Other thread"}); err != nil {
		t.Fatalf("SessionAppend beta: %v", err)
	}

	if err := SessionUpdate(art.ID, m2.ID, func(m *SessionMessage) {
		m.Text = "Part 1 + Part 2"
		m.Status = "done"
	}); err != nil {
		t.Fatalf("SessionUpdate: %v", err)
	}

	alpha, err := SessionMessages(art.ID, "alpha")
	if err != nil || len(alpha) != 2 {
		t.Fatalf("alpha messages = %+v, err=%v", alpha, err)
	}
	if alpha[0].ID != m1.ID || alpha[1].Text != "Part 1 + Part 2" || alpha[1].Status != "done" {
		t.Fatalf("unexpected alpha contents: %+v", alpha)
	}
	all, err := SessionMessages(art.ID, "")
	if err != nil || len(all) != 3 {
		t.Fatalf("all messages = %d, err=%v", len(all), err)
	}
}
