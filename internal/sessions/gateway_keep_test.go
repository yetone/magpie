package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// How long and how much recorded gateway conversations are kept is the
// user's to choose (wangdepan on X): settings.GatewayKeepDays and
// GatewayKeepMB, 7 days and 256 MiB while unset.

func gatewayKeep(t *testing.T, days, mb int) {
	t.Helper()
	s := settings.Load()
	s.GatewayKeepDays, s.GatewayKeepMB = days, mb
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

func gatewaySay(t *testing.T, session string, at time.Time, text string) {
	t.Helper()
	turn := GatewayTurn{Agent: "pi", Session: session, Time: at,
		Input: []Part{{Role: "user", Kind: "text", Text: text}}}
	if err := SaveGatewayTurn(turn); err != nil {
		t.Fatal(err)
	}
}

// a sparse file of n bytes in a session's folder of day at, last written at
func gatewayFile(t *testing.T, at time.Time, name string, n int64) string {
	t.Helper()
	dir := filepath.Join(gatewayDir(), at.UTC().Format(time.DateOnly), name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "turns.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	err = f.Truncate(n)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
	return path
}

func gone(path string) bool {
	_, err := os.Stat(path)
	return os.IsNotExist(err)
}

// Kept for ever with no limit, nothing is pruned: not a year's old turns,
// not more than the 256 MiB the store held before, not a deleted
// session's text in the trash. Its title and transcript read back.
func TestGatewayKeptForEverNeverPruned(t *testing.T) {
	gatewayHome(t)
	if err := SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	gatewayKeep(t, -1, -1)
	now := time.Now()
	old := now.Add(-400 * 24 * time.Hour)
	gatewaySay(t, "old", old, "Plan the migration")
	gatewaySay(t, "old", now, "And now?")
	gatewaySay(t, "trashed", old, "Throw this away")
	if _, err := DeleteGateway("pi", "trashed", "Throw this away", now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	big := []string{
		gatewayFile(t, now.Add(-2*time.Hour), "big1", gatewaySessionMax/2+1),
		gatewayFile(t, now.Add(-time.Hour), "big2", gatewaySessionMax/2+1),
	}
	if err := PruneGatewayConversations(now); err != nil {
		t.Fatal(err)
	}
	for _, path := range big {
		if gone(path) {
			t.Errorf("no limit, %s was pruned for its size", path)
		}
	}
	tr, err := GatewayTranscript("pi", "old")
	if err != nil || tr.Captured != 2 {
		t.Fatalf("kept for ever, a 400-day-old turn isn't read: %d captured, %v", tr.Captured, err)
	}
	if got := GatewayTitle("pi", "old"); got != "Plan the migration" {
		t.Errorf("kept for ever, the title read is %q", got)
	}
	if paths, _ := gatewayTrashFiles(); len(paths) == 0 {
		t.Error("kept for ever, a deleted session's text expired in the trash")
	}
}

// Raised from 7 days to 30, a turn 20 days old is saved, read, titled and
// kept by the pruning, as it wasn't at 7.
func TestGatewayKeepRaisedKeepsOlder(t *testing.T) {
	gatewayHome(t)
	if err := SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	gatewayKeep(t, 30, 0)
	now := time.Now()
	gatewaySay(t, "s", now.Add(-20*24*time.Hour), "Twenty days ago")
	if err := PruneGatewayConversations(now); err != nil {
		t.Fatal(err)
	}
	if tr, err := GatewayTranscript("pi", "s"); err != nil || tr.Captured != 1 {
		t.Fatalf("kept 30 days, a 20-day-old turn: %d captured, %v", tr.Captured, err)
	}
	if got := GatewayTitle("pi", "s"); got != "Twenty days ago" {
		t.Errorf("kept 30 days, the title read is %q", got)
	}
	// and 40 days on, it is gone
	if err := PruneGatewayConversations(now.Add(20 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if paths, _ := filepath.Glob(filepath.Join(gatewayDir(), "*", gatewayIdentity("pi", "s"))); len(paths) != 0 {
		t.Errorf("past its 30 days, kept: %v", paths)
	}
}

// Lowered, the next pruning removes what is past the new limits: the days
// before the new cutoff, and the oldest files until the rest fit, never a
// newer one. What is still in the limits reads back.
func TestGatewayKeepLoweredPrunes(t *testing.T) {
	gatewayHome(t)
	if err := SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	gatewaySay(t, "s", now.Add(-3*24*time.Hour), "Three days ago")
	gatewaySay(t, "s", now, "Today")
	files := []string{
		gatewayFile(t, now.Add(-3*time.Hour), "a", 600<<10),
		gatewayFile(t, now.Add(-2*time.Hour), "b", 300<<10),
		gatewayFile(t, now.Add(-time.Hour), "c", 300<<10),
	}
	// under the defaults all of it stays
	if err := PruneGatewayConversations(now); err != nil {
		t.Fatal(err)
	}
	if tr, _ := GatewayTranscript("pi", "s"); tr.Captured != 2 {
		t.Fatalf("under 7 days, %d turns read", tr.Captured)
	}
	gatewayKeep(t, 1, 1)
	// read by the new cutoff at once, before any pruning
	if tr, _ := GatewayTranscript("pi", "s"); tr.Captured != 1 {
		t.Fatalf("lowered to a day, %d turns read before pruning", tr.Captured)
	}
	if err := PruneGatewayConversations(now); err != nil {
		t.Fatal(err)
	}
	if paths, _ := filepath.Glob(filepath.Join(gatewayDir(), now.Add(-3*24*time.Hour).UTC().Format(time.DateOnly), "*")); len(paths) != 0 {
		t.Errorf("lowered to a day, a 3-day-old day kept: %v", paths)
	}
	if !gone(files[0]) {
		t.Error("lowered to 1 MiB, the oldest file kept")
	}
	if gone(files[1]) || gone(files[2]) {
		t.Error("lowered to 1 MiB, a newer file that fits was removed")
	}
	if tr, err := GatewayTranscript("pi", "s"); err != nil || tr.Captured != 1 {
		t.Fatalf("after pruning, today's turn: %d captured, %v", tr.Captured, err)
	}
}

// With a limit under 256 MiB, one session's day can't be written past
// it either: the hourly pruning would remove the whole of it.
func TestGatewayKeepLimitsOneSession(t *testing.T) {
	gatewayHome(t)
	if err := SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	gatewayKeep(t, 0, 1)
	now := time.Now()
	dir := filepath.Join(gatewayDir(), now.UTC().Format(time.DateOnly), gatewayIdentity("pi", "s"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	line := fmt.Sprintf(`{"agent":"pi","session":"s","time":%q,"input":[{"role":"user","kind":"text","text":%q}]}`,
		now.UTC().Format(time.RFC3339Nano), strings.Repeat("x", (1<<20)-200))
	if err := os.WriteFile(filepath.Join(dir, "turns.jsonl"), []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	turn := GatewayTurn{Agent: "pi", Session: "s", Time: now, Input: []Part{{Role: "user", Kind: "text", Text: "one more"}}}
	if err := SaveGatewayTurn(turn); err == nil {
		t.Error("a session's day written past a 1 MiB limit")
	}
	gatewayKeep(t, 0, -1)
	if err := SaveGatewayTurn(turn); err != nil {
		t.Errorf("no limit, the turn after 1 MiB refused: %v", err)
	}
}
