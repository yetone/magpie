//go:build windows

package usage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"github.com/yetone/magpie/internal/sessions"
	"golang.org/x/sys/windows"
)

type winFileBasicInfo struct {
	CreationTime   int64
	LastAccessTime int64
	LastWriteTime  int64
	ChangeTime     int64
	FileAttributes uint32
	_              uint32
}

func winFiletimeTicks(t time.Time) int64 {
	ft := windows.NsecToFiletime(t.UnixNano())
	return int64(ft.HighDateTime)<<32 | int64(ft.LowDateTime)
}

func setWinCreationAndMod(t *testing.T, path string, at time.Time) {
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
	ticks := winFiletimeTicks(at)
	info := winFileBasicInfo{CreationTime: ticks, LastAccessTime: ticks, LastWriteTime: ticks}
	if err := windows.SetFileInformationByHandle(h, windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		t.Fatal(err)
	}
}

func appendWinFrozenMtime(t *testing.T, path string, lines []any) {
	t.Helper()
	var data []byte
	for _, line := range lines {
		b, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, b...)
		data = append(data, '\n')
	}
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
	freeze := winFileBasicInfo{LastWriteTime: -1}
	if err := windows.SetFileInformationByHandle(h, windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&freeze)), uint32(unsafe.Sizeof(freeze))); err != nil {
		t.Fatal(err)
	}
	var written uint32
	if err := windows.WriteFile(h, data, &written, nil); err != nil {
		t.Fatal(err)
	}
}

func codexUsageLines(id, session, responseID, model string, at time.Time, input, output int) []any {
	return []any{
		map[string]any{"timestamp": at.Add(-time.Second).Format(time.RFC3339Nano), "type": "turn_context",
			"payload": map[string]any{"turn_id": "turn-" + responseID, "model": model, "effort": "high"}},
		map[string]any{"timestamp": at.Format(time.RFC3339Nano), "type": "token_usage_record", "payload": map[string]any{
			"response_id": responseID, "session_id": session, "thread_id": id, "turn_id": "turn-" + responseID,
			"usage": map[string]int{
				"input_tokens": input, "cached_input_tokens": 0, "cache_write_input_tokens": 0,
				"output_tokens": output, "reasoning_output_tokens": 0, "total_tokens": input + output,
			},
		}},
	}
}

// TestWindowsFrozenMtimeTodayMatchesLast24h reproduces a Codex rollout created
// yesterday whose NTFS LastWriteTime stays frozen on yesterday while it keeps
// receiving calls after midnight. QueryPage(Today) must include today's calls
// on cold start, after live frozen-mtime appends, and after reloading from
// requests-v1.bin.
func TestWindowsFrozenMtimeTodayMatchesLast24h(t *testing.T) {
	pageHome(t)
	least := requestDiskLeast
	requestDiskLeast = 1
	t.Cleanup(func() { requestDiskLeast = least })

	realNow := time.Now().Truncate(time.Second)
	todayStart := time.Date(realNow.Year(), realNow.Month(), realNow.Day(), 0, 0, 0, 0, realNow.Location())
	// Hold logical clock at 09:00 today so yesterday 22:00 is always inside
	// last:24h regardless of wall-clock time; real NTFS ChangeTime is realNow
	// (>= todayStart).
	now := holdClock(t, todayStart.Add(9*time.Hour))
	yesterday := todayStart.Add(-5 * time.Hour)

	dir := filepath.Join(sessions.CodexDir(), "sessions", yesterday.Format("2006"), yesterday.Format("01"), yesterday.Format("02"))
	rollout := filepath.Join(dir, "rollout-"+yesterday.Format("2006-01-02T15-04-05")+"-frozen1.jsonl")
	writeCodexCall(t, rollout, "frozen1", "native-frozen1", `"cli"`, "resp-y", "gpt-6.3-astra", "high", todayStart.Add(-2*time.Hour), 100, 10)
	setWinCreationAndMod(t, rollout, yesterday)

	// Append two calls after 01:00 today while holding LastWriteTime frozen on yesterday.
	appendWinFrozenMtime(t, rollout, codexUsageLines("frozen1", "native-frozen1", "resp-t1", "gpt-6.3-astra", todayStart.Add(90*time.Minute), 200, 20))
	appendWinFrozenMtime(t, rollout, codexUsageLines("frozen1", "native-frozen1", "resp-t2", "gpt-6.3-astra", todayStart.Add(150*time.Minute), 300, 30))

	fi, err := os.Stat(rollout)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.ModTime().Before(todayStart) {
		t.Fatalf("expected NTFS LastWriteTime frozen on yesterday, got %v", fi.ModTime())
	}

	// 1. Cold start: QueryPage(Today) must include both calls from today.
	todayPage := QueryPage(Today, Filter{}, 0, 50)
	if todayPage.Total != 2 || todayPage.Sum.Input != 500 || todayPage.Sum.Output != 50 {
		t.Fatalf("cold QueryPage(Today): total=%d input=%d output=%d; want total=2 input=500 output=50",
			todayPage.Total, todayPage.Sum.Input, todayPage.Sum.Output)
	}

	// Compare with last:24h: all 3 calls (1 yesterday + 2 today) must be present.
	last24, _ := LastOf(24 * time.Hour)
	p24 := QueryPage(last24, Filter{}, 0, 50)
	if p24.Total != 3 {
		t.Fatalf("QueryPage(last:24h): total=%d, want 3 (now=%v)", p24.Total, now)
	}

	// 2. Live append with frozen mtime while cache is warm.
	appendWinFrozenMtime(t, rollout, codexUsageLines("frozen1", "native-frozen1", "resp-t3", "gpt-6.3-astra", todayStart.Add(210*time.Minute), 400, 40))
	todayWarm := QueryPage(Today, Filter{}, 0, 50)
	if todayWarm.Total != 3 || todayWarm.Sum.Input != 900 || todayWarm.Sum.Output != 90 {
		t.Fatalf("warm QueryPage(Today) after frozen append: total=%d input=%d output=%d; want total=3 input=900 output=90",
			todayWarm.Total, todayWarm.Sum.Input, todayWarm.Sum.Output)
	}

	// 3. Restart from requests-v1.bin (drop in-memory caches, keep requests-v1.bin).
	requestDiskSaves.Wait()
	ForgetPages()
	sessions.Reset()
	todayReload := QueryPage(Today, Filter{}, 0, 50)
	if todayReload.Total != 3 || todayReload.Sum.Input != 900 || todayReload.Sum.Output != 90 {
		t.Fatalf("reloaded QueryPage(Today) from requests-v1.bin: total=%d input=%d output=%d; want total=3 input=900 output=90",
			todayReload.Total, todayReload.Sum.Input, todayReload.Sum.Output)
	}
}
