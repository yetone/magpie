package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/settings"
)

// jjaychen1e (plugins#1402): `magpie plugin options cursor
// '{"checkpoint_resume":true}'` in a terminal, beside a running magpie,
// wrote settings.json from another process. That process's plugin.Running
// is false, and the running magpie noticed plugins.json's changes only, so
// its host kept the values it started with until it was restarted. The
// window's switch hands them over itself; the terminal's are handed over
// by the process serving the gateway once it sees the write.
func TestOptionsSetInATerminalReachTheRunningHost(t *testing.T) {
	sandbox(t)
	defer ListInBackground(ListInBackground(false)) // no listing outlives the test
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/options")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	beta := func() string {
		t.Helper()
		got, err := Validate(ctx, "optco", 0, "probe", "")
		if err != nil {
			t.Fatal(err)
		}
		var v []any
		if json.Unmarshal([]byte(got), &v) != nil || len(v) != 3 {
			t.Fatalf("the plugin read %q", got)
		}
		return jsonOf(v[1])
	}
	// the host is up, with beta at its default
	if got := beta(); got != "false" {
		t.Fatalf("at start the plugin read beta %s, want false", got)
	}

	nctx, stop := context.WithCancel(context.Background())
	watched, noticing := make(chan struct{}), make(chan struct{})
	go func() { defer close(watched); filememo.Watch(nctx, settings.Path()) }()
	// a look for what the watch missed is far off: only the watch tells
	go func() { defer close(noticing); KeepNoticing(nctx, func() time.Duration { return time.Hour }) }()
	t.Cleanup(func() { stop(); <-watched; <-noticing; Told() })
	deadline := time.Now().Add(10 * time.Second)
	for filememo.OthersEvery() != time.Minute {
		if time.Now().After(deadline) {
			t.Fatal("settings.json's folder is never watched")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// the terminal's write: settings.json written whole by another
	// process, which tells this one's host nothing
	m := map[string]any{}
	if b, err := os.ReadFile(settings.Path()); err == nil {
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	m["pluginOptions"] = map[string]map[string]bool{"optco": {"beta": true}}
	b, _ := json.Marshal(m)
	if err := os.MkdirAll(filepath.Dir(settings.Path()), 0o755); err != nil {
		t.Fatal(err)
	}
	tmp := settings.Path() + ".other"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(time.Minute) // a stamp of its own, however coarse the clock
	if err := os.Chtimes(tmp, at, at); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, settings.Path()); err != nil {
		t.Fatal(err)
	}

	deadline = time.Now().Add(15 * time.Second)
	for beta() != "true" {
		if time.Now().After(deadline) {
			t.Fatal("another process turned beta on in settings.json, and the running host still reads it off: the switch waits for a restart")
		}
		time.Sleep(50 * time.Millisecond)
	}

	// and a settings.json that can't be read is no change: the host keeps
	// the values it has, not none
	if err := os.WriteFile(tmp, []byte(`{"pluginOptions": `), 0o644); err != nil {
		t.Fatal(err)
	}
	at = at.Add(time.Minute)
	if err := os.Chtimes(tmp, at, at); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, settings.Path()); err != nil {
		t.Fatal(err)
	}
	if noticeOptions(ctx) {
		t.Error("an unreadable settings.json was handed to the host as new values")
	}
	if got := beta(); got != "true" {
		t.Errorf("after settings.json became unreadable the plugin read beta %s, want true still", got)
	}
}
