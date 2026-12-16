package sessions

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func stubOpenCodeDelete(t *testing.T, fn func(ctx context.Context, bin, id string) error) {
	t.Helper()
	oldBin, oldRun := findOpenCodeBin, runOpenCodeDelete
	findOpenCodeBin = func() string { return "/usr/local/bin/opencode" }
	runOpenCodeDelete = fn
	t.Cleanup(func() {
		findOpenCodeBin, runOpenCodeDelete = oldBin, oldRun
	})
}

func TestOpenCodeDeleteCallsCLIAndKeepsUsage(t *testing.T) {
	inZone(t, 0)
	data, _ := setupMore(t)
	dbPath := filepath.Join(data, "opencode", "opencode.db")
	ocMakeDB(t, dbPath)
	t.Cleanup(ForceCLIGone())

	var gotBin, gotID string
	stubOpenCodeDelete(t, func(ctx context.Context, bin, id string) error {
		gotBin, gotID = bin, id
		db, err := sql.Open("sqlite", dbPath)
		if err != nil {
			return err
		}
		defer db.Close()
		// Mimic `opencode session delete <id>`: remove the session, its child
		// sessions, and their messages/parts.
		for _, q := range []string{
			`DELETE FROM part WHERE session_id = ? OR session_id IN (SELECT id FROM session WHERE parent_id = ?)`,
			`DELETE FROM message WHERE session_id = ? OR session_id IN (SELECT id FROM session WHERE parent_id = ?)`,
			`DELETE FROM session WHERE id = ? OR parent_id = ?`,
		} {
			if _, err := db.Exec(q, id, id); err != nil {
				return err
			}
		}
		return nil
	})

	row := func() (Managed, bool) {
		for _, m := range ListAgent("opencode") {
			if m.ID == ocMain {
				return m, true
			}
		}
		return Managed{}, false
	}
	m, ok := row()
	if !ok || !m.Deletable || !m.Permanent || m.Forget {
		t.Fatalf("listed installed opencode row = %+v (ok=%v)", m, ok)
	}

	callsBefore := len(readAllCallsForTest("opencode"))
	if callsBefore == 0 {
		t.Fatal("expected opencode calls before delete")
	}

	tr, err := Delete("opencode", ocMain)
	if err != nil {
		t.Fatalf("Delete(opencode): %v", err)
	}
	if gotBin != "/usr/local/bin/opencode" || gotID != ocMain {
		t.Fatalf("CLI called with (%q, %q), want (/usr/local/bin/opencode, %q)", gotBin, gotID, ocMain)
	}
	if tr.ID != ocMain || len(tr.KeptCalls) == 0 {
		t.Fatalf("Trashed = %+v", tr)
	}
	// Permanent deletion via OpenCode CLI must not leave a fake entry in Trash.
	if got := Trash(); len(got) != 0 {
		t.Fatalf("unexpected trash entries after permanent opencode delete: %+v", got)
	}
	// Session and its child session are gone from ListAgent.
	if _, still := row(); still {
		t.Fatal("deleted opencode session still listed")
	}
	// Gateway record is hidden so it doesn't reappear as gateway-only.
	if !GatewayHidden()("opencode", ocMain, m.Last) {
		t.Fatal("gateway record was not hidden after opencode delete")
	}
	// Usage still sees the calls through kept-calls.
	if callsAfter := len(readAllCallsForTest("opencode")); callsAfter != callsBefore {
		t.Fatalf("opencode calls after delete = %d, want %d", callsAfter, callsBefore)
	}
}

func TestOpenCodeDeleteRejectsActiveAndRollsBackOnError(t *testing.T) {
	inZone(t, 0)
	data, _ := setupMore(t)
	dbPath := filepath.Join(data, "opencode", "opencode.db")
	ocMakeDB(t, dbPath)
	t.Cleanup(ForceCLIGone())

	// 1. CLI error rolls back kept-calls and leaves session listed.
	stubOpenCodeDelete(t, func(ctx context.Context, bin, id string) error {
		return errors.New("opencode session delete: database is locked")
	})
	if _, err := Delete("opencode", ocMain); err == nil || !strings.Contains(err.Error(), "database is locked") {
		t.Fatalf("CLI failure: got %v", err)
	}
	if got := keptSources(); len(got) != 0 {
		t.Fatalf("kept calls not rolled back on CLI error: %+v", got)
	}

	// 2. Active session (updated within ActiveWindow) is rejected with ErrActive.
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	nowMS := time.Now().UnixMilli()
	if _, err := db.Exec(`UPDATE session SET time_updated = ? WHERE id = ?`, nowMS, ocMain); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()
	Reset()

	called := false
	stubOpenCodeDelete(t, func(ctx context.Context, bin, id string) error {
		called = true
		return nil
	})
	if _, err := Delete("opencode", ocMain); !errors.Is(err, ErrActive) {
		t.Fatalf("active opencode session: got %v, want ErrActive", err)
	}
	if called {
		t.Fatal("CLI was invoked for an active session")
	}
}

func readAllCallsForTest(agent string) []Call {
	var out []Call
	for _, src := range CallSources() {
		if src.Agent != agent {
			continue
		}
		out = append(out, ReadCallSource(src)...)
	}
	return slices.Clip(out)
}
