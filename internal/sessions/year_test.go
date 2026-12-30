package sessions

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestActivityThrough(t *testing.T) {
	claude, _ := setup(t)
	inZone(t, 0)
	const id = "81234567-1234-1234-1234-123456789abc"
	dest := filepath.Join(claude, "projects", "-year-test", id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		t.Fatal(err)
	}
	lines := `{"type":"user","message":{"role":"user","content":"one"},"timestamp":"2024-02-29T21:30:00Z","sessionId":"` + id + `"}
{"type":"assistant","message":{"role":"assistant","id":"a","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"t1","name":"Skill","input":{"skill":"private-name"}},{"type":"tool_use","id":"t2","name":"Bash","input":{}}],"usage":{"input_tokens":8,"output_tokens":3}},"timestamp":"2024-02-29T21:30:08Z","sessionId":"` + id + `"}
{"type":"assistant","message":{"role":"assistant","id":"b","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"t3","name":"Edit","input":{}}],"usage":{"input_tokens":1,"output_tokens":2}},"timestamp":"2024-03-01T00:00:03Z","sessionId":"` + id + `"}
`
	if err := os.WriteFile(dest, []byte(lines), 0600); err != nil {
		t.Fatal(err)
	}
	end := time.Date(2024, 2, 29, 23, 59, 0, 0, time.UTC)
	x, err := ActivityThrough(t.Context(), end)
	if err != nil || len(x.Tool) != 60 || x.Tool[59] != 2 || x.Skill[59] != 1 || x.SkillKinds != 1 || x.ToolSessions != 1 || x.Categories["Bash"] != 1 || x.Categories["Edit"] != 0 || x.Hours[1][21] == 0 {
		t.Fatalf("activity through leap day: %+v, %v", x, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ActivityThrough(ctx, end); err != context.Canceled {
		t.Error("did not cancel")
	}
}

// An Agy subagent can acquire its parent between opening Sessions and
// playing the year in review. Keep its tool use, but count one fewer
// conversation even if both writes have the same file time (#8088).
func TestActivityThroughAgyBranch(t *testing.T) {
	dir := putAgy(t)
	inZone(t, 0)
	putAgySubagents(t, dir)
	path := filepath.Join(dir, "conversation_summaries.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stamp := time.Now()
	// both reads are within 2s of the write, however slow the machine
	stampNow = func() time.Time { return stamp }
	t.Cleanup(func() { stampNow = time.Now })
	day := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	i := day.YearDay() - 1
	read := func(parent string) YearActivity {
		t.Helper()
		if _, err := db.Exec("UPDATE conversation_summaries SET parent_conversation_id = ? WHERE conversation_id = ?", parent, agyChild); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		a, err := ActivityThrough(t.Context(), day)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	own, joined := read(""), read(agyTwoTurns)
	if joined.Sessions != own.Sessions-1 || joined.SessionDays[i] != own.SessionDays[i]-1 {
		t.Errorf("after attaching a subagent: %d to %d sessions, %d to %d on October 25, want one fewer", own.Sessions, joined.Sessions, own.SessionDays[i], joined.SessionDays[i])
	}
	if joined.Tool[i] == 0 || joined.Tool[i] != own.Tool[i] {
		t.Errorf("tool calls on October 25 changed from %d to %d", own.Tool[i], joined.Tool[i])
	}
}
