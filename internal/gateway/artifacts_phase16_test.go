package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

func TestPhase16DesktopDialogAndClipboardTiersAndArgvSafety(t *testing.T) {
	fresh(t)
	caps, err := artifact.ParseCapabilities(json.RawMessage(`{"desktop":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>Desk16</title><p>ok</p>"),
		Capabilities: caps,
	})
	if err != nil {
		t.Fatal(err)
	}
	stok, err := artifact.ShellToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	h := New().Handler()

	// Stub clipboard and dialog execution cleanly.
	prevRead, prevWrite, prevDlg := clipboardReadFn, clipboardWriteFn, runDesktopDialogCmd
	t.Cleanup(func() {
		clipboardReadFn = prevRead
		clipboardWriteFn = prevWrite
		runDesktopDialogCmd = prevDlg
	})
	var clipBuf string
	clipboardWriteFn = func(s string) error { clipBuf = s; return nil }
	clipboardReadFn = func() (string, error) { return clipBuf, nil }
	runDesktopDialogCmd = func(_ *exec.Cmd) ([]byte, error) {
		return []byte("/tmp/picked-a.txt\n/tmp/picked-b.txt\n"), nil
	}

	callDesk := func(body map[string]any) *httptest.ResponseRecorder {
		body["t"] = stok
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3425"+ArtifactPagePath+a.ID+"/_api/desktop", strings.NewReader(string(b)))
		req.RemoteAddr = "127.0.0.1:54321"
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	// 1. Default tier: clipboard.writeText is allowed; clipboard.readText and dialog.* are refused 403!
	rrW := callDesk(map[string]any{"module": "clipboard", "method": "writeText", "args": []any{"hello-clip"}})
	if rrW.Code != http.StatusOK || clipBuf != "hello-clip" {
		t.Fatalf("default tier clipboard.writeText failed: code=%d clip=%q body=%s", rrW.Code, clipBuf, rrW.Body.String())
	}
	rrR := callDesk(map[string]any{"module": "clipboard", "method": "readText"})
	if rrR.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for clipboard.readText on default tier, got %d %s", rrR.Code, rrR.Body.String())
	}
	rrD := callDesk(map[string]any{"module": "dialog", "method": "showOpenDialog", "args": []any{map[string]any{"title": "Pick"}}})
	if rrD.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for dialog.showOpenDialog on default tier, got %d %s", rrD.Code, rrD.Body.String())
	}

	// 2. Grant App tier -> clipboard.readText, clipboard.clear, dialog.showOpenDialog & dialog.showSaveDialog succeed.
	if err := artifact.SetDesktopTier(a.ID, artifact.DesktopTierApp); err != nil {
		t.Fatal(err)
	}
	rrR2 := callDesk(map[string]any{"module": "clipboard", "method": "readText"})
	if rrR2.Code != http.StatusOK || !strings.Contains(rrR2.Body.String(), `"hello-clip"`) {
		t.Fatalf("app tier clipboard.readText failed: code=%d body=%s", rrR2.Code, rrR2.Body.String())
	}
	rrOpen := callDesk(map[string]any{"module": "dialog", "method": "showOpenDialog", "args": []any{map[string]any{"title": "Open", "multiple": true}}})
	if rrOpen.Code != http.StatusOK || !strings.Contains(rrOpen.Body.String(), `"/tmp/picked-a.txt"`) || !strings.Contains(rrOpen.Body.String(), `"/tmp/picked-b.txt"`) {
		t.Fatalf("app tier showOpenDialog failed: code=%d body=%s", rrOpen.Code, rrOpen.Body.String())
	}
	runDesktopDialogCmd = func(_ *exec.Cmd) ([]byte, error) { return nil, errors.New("exit status 1") }
	rrCancel := callDesk(map[string]any{"module": "dialog", "method": "showSaveDialog", "args": []any{map[string]any{"title": "Save"}}})
	if rrCancel.Code != http.StatusOK || !strings.Contains(rrCancel.Body.String(), `"canceled":true`) {
		t.Fatalf("expected canceled:true on user cancel, got %d %s", rrCancel.Code, rrCancel.Body.String())
	}

	// 3. Argv / env injection safety on Windows PowerShell & macOS osascript dialog builders.
	poison := `x"; calc.exe; $(whoami)`
	winOpen, err := desktopOpenDialogCommand(context.Background(), "windows", poison, poison, true, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, arg := range winOpen.Args {
		if strings.Contains(arg, "calc.exe") || strings.Contains(arg, "whoami") {
			t.Fatalf("Windows open dialog interpolated untrusted input into argv: %v", winOpen.Args)
		}
	}
	if !strings.Contains(strings.Join(winOpen.Env, "\n"), dialogTitleEnv+"="+poison) {
		t.Fatalf("Windows open dialog did not pass title via env var")
	}
	winSave, err := desktopSaveDialogCommand(context.Background(), "windows", poison, poison)
	if err != nil {
		t.Fatal(err)
	}
	for _, arg := range winSave.Args {
		if strings.Contains(arg, "calc.exe") {
			t.Fatalf("Windows save dialog interpolated untrusted input into argv: %v", winSave.Args)
		}
	}
	macOpen, err := desktopOpenDialogCommand(context.Background(), "darwin", poison, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(macOpen.Args) < 5 || macOpen.Args[3] != "--" || macOpen.Args[4] != poison || strings.Contains(macOpen.Args[2], "calc.exe") {
		t.Fatalf("macOS dialog did not isolate title after -- argv: %v", macOpen.Args)
	}
}
