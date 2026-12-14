//go:build windows

package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type testFileBasicInfo struct {
	CreationTime   int64
	LastAccessTime int64
	LastWriteTime  int64
	ChangeTime     int64
	FileAttributes uint32
	_              uint32
}

func filetimeTicks(t time.Time) int64 {
	ft := windows.NsecToFiletime(t.UnixNano())
	return int64(ft.HighDateTime)<<32 | int64(ft.LowDateTime)
}

// setCreationAndMod sets CreationTime and LastWriteTime to at, matching a
// rollout created on an earlier day.
func setCreationAndMod(t *testing.T, path string, at time.Time) {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.FILE_WRITE_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	ticks := filetimeTicks(at)
	info := testFileBasicInfo{CreationTime: ticks, LastAccessTime: ticks, LastWriteTime: ticks}
	if err := windows.SetFileInformationByHandle(h, windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		t.Fatal(err)
	}
}

// appendWithFrozenMtime appends data while holding LastWriteTime frozen via
// FileBasicInfo.LastWriteTime = -1, reproducing Windows NTFS behavior where
// LastWriteTime stays pinned to an earlier day while ChangeTime advances.
func appendWithFrozenMtime(t *testing.T, path, data string) {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.FILE_APPEND_DATA|windows.FILE_WRITE_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	freeze := testFileBasicInfo{LastWriteTime: -1}
	if err := windows.SetFileInformationByHandle(h, windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&freeze)), uint32(unsafe.Sizeof(freeze))); err != nil {
		t.Fatal(err)
	}
	var written uint32
	b := []byte(data)
	if err := windows.WriteFile(h, b, &written, nil); err != nil {
		t.Fatal(err)
	}
}

// TestWindowsSessionFrozenMtimeCallsAndStats reproduces a Windows NTFS rollout
// whose LastWriteTime remains frozen on yesterday even after the handle closes
// while ChangeTime and Size advance with today's calls.
func TestWindowsSessionFrozenMtimeCallsAndStats(t *testing.T) {
	d := setupCalls(t)
	now := time.Now().Truncate(time.Second)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	yesterday := todayStart.Add(-5 * time.Hour)
	firstCall := todayStart.Add(30 * time.Minute)
	secondCall := todayStart.Add(90 * time.Minute)

	rollout := filepath.Join(d.codex, "sessions",
		yesterday.Format("2006"), yesterday.Format("01"), yesterday.Format("02"),
		"rollout-"+yesterday.Format("2006-01-02T15-04-05")+"-0190aaaa-1111-7222-8333-444455556666.jsonl")

	meta := fmt.Sprintf(`{"timestamp":"%s","type":"session_meta","payload":{"id":"0190aaaa-1111-7222-8333-444455556666","cwd":"/work/win"}}`, yesterday.UTC().Format(time.RFC3339Nano))
	writeLines(t, rollout, meta)
	setCreationAndMod(t, rollout, yesterday)

	turn1 := fmt.Sprintf(
		`{"timestamp":"%s","type":"turn_context","payload":{"turn_id":"t1","cwd":"/work/win","model":"gpt-6.3-astra","effort":"high"}}`+"\n"+
			`{"timestamp":"%s","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":%s,"last_token_usage":%s},"rate_limits":{}}}`+"\n",
		firstCall.Add(-time.Second).UTC().Format(time.RFC3339Nano),
		firstCall.UTC().Format(time.RFC3339Nano),
		cxUse(500, 100, 0, 50, 0),
		cxUse(500, 100, 0, 50, 0),
	)
	appendWithFrozenMtime(t, rollout, turn1)

	fi, err := os.Stat(rollout)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.ModTime().Before(todayStart) {
		t.Fatalf("expected NTFS LastWriteTime to remain frozen on yesterday, got %v (todayStart=%v)", fi.ModTime(), todayStart)
	}

	if got := Calls(todayStart); len(got) != 1 || got[0].Model != "gpt-6.3-astra" {
		t.Fatalf("Calls(today) with frozen mtime: got %d calls (%+v), want 1 gpt-6.3-astra call", len(got), got)
	}
	if got := AgentCalls(todayStart, "codex"); len(got) != 1 {
		t.Fatalf("AgentCalls(today, codex) with frozen mtime: got %d calls, want 1", len(got))
	}
	st := StatsAt(1, now)
	if len(st.Days) != 1 || st.Days[0].Date != now.Format(time.DateOnly) {
		t.Fatalf("StatsAt(1) with frozen mtime: got days %+v, want today %s", st.Days, now.Format(time.DateOnly))
	}

	// Appending a second call while LastWriteTime stays frozen must still be picked up.
	turn2 := fmt.Sprintf(
		`{"timestamp":"%s","type":"turn_context","payload":{"turn_id":"t2","cwd":"/work/win","model":"gpt-6.3-astra","effort":"high"}}`+"\n"+
			`{"timestamp":"%s","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":%s,"last_token_usage":%s},"rate_limits":{}}}`+"\n",
		secondCall.Add(-time.Second).UTC().Format(time.RFC3339Nano),
		secondCall.UTC().Format(time.RFC3339Nano),
		cxUse(1100, 200, 0, 120, 0),
		cxUse(600, 100, 0, 70, 0),
	)
	appendWithFrozenMtime(t, rollout, turn2)

	if got := Calls(todayStart); len(got) != 2 {
		t.Fatalf("Calls(today) after frozen-mtime append: got %d calls, want 2", len(got))
	}
}
