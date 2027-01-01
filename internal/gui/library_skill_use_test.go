package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
)

// The Skills page's rows say when each skill was last called up, from the
// sessions of every agent (CHENGJIAHEGOXIS on X, #12176): Claude Code's a
// minute ago and Codex's three days ago count on one row, a Claude
// plugin's `plugin:skill` on the skill taken from that plugin and on no
// other of its name, and a skill nobody called has no answer.
func TestLibrarySkillUse(t *testing.T) {
	home := sandboxHome(t)
	forgetStats()
	t.Cleanup(forgetStats)
	repotest.Put(t, filepath.Join(settings.Dir(), "library.json"), `{"version":1,"skills":[
{"name":"pdf"},{"name":"tdd","bundle":"superpowers"},{"name":"review"},{"name":"never"}]}`)
	putAt := func(t *testing.T, p, body string, at time.Time) {
		t.Helper()
		repotest.Put(t, p, body)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	claude := func(id string, at time.Time, skills ...string) {
		stamp := at.UTC().Format(time.RFC3339Nano)
		body := fmt.Sprintf(`{"type":"user","sessionId":%[1]q,"cwd":"/work","timestamp":%[2]q,"uuid":"u-%[1]s","message":{"role":"user","content":"hello"}}`+"\n", id, stamp)
		for i, s := range skills {
			body += fmt.Sprintf(`{"type":"assistant","sessionId":%[1]q,"cwd":"/work","timestamp":%[2]q,"uuid":"a-%[1]s-%[4]d","message":{"id":"msg_%[1]s_%[4]d","role":"assistant","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"t-%[1]s-%[4]d","name":"Skill","input":{"skill":%[3]q}}],"usage":{"input_tokens":1,"output_tokens":1}}}`+"\n", id, stamp, s, i)
		}
		putAt(t, filepath.Join(sessions.ClaudeDir(), "projects", "p", id+".jsonl"), body, at)
	}
	claude("use-now", now.Add(-time.Second), "pdf", "pdf", "superpowers:tdd")
	claude("use-old", now.AddDate(0, 0, -5), "acme:review", "pdf")
	at := now.AddDate(0, 0, -3)
	id := "019fdaf9-90aa-78b1-8db0-2ff9edf69052"
	cmd, _ := json.Marshal(map[string]string{"cmd": "cat " + filepath.ToSlash(filepath.Join(home, ".codex", "skills", "pdf", "SKILL.md"))})
	line := func(s string, d time.Duration) string {
		return fmt.Sprintf(`{"timestamp":%q,%s}`+"\n", at.Add(d).UTC().Format("2006-01-02T15:04:05.000Z"), s)
	}
	putAt(t, filepath.Join(home, ".codex", "sessions", at.Format("2006"), at.Format("01"), at.Format("02"), "rollout-"+at.Format("2006-01-02T15-04-05")+"-"+id+".jsonl"),
		line(`"type":"session_meta","payload":{"id":"`+id+`","cwd":"/work"}`, 0)+
			line(`"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"make a pdf"}]}`, time.Second)+
			line(fmt.Sprintf(`"type":"response_item","payload":{"type":"function_call","name":"exec_command","arguments":%q,"call_id":"c1"}`, cmd), 2*time.Second), at.Add(2*time.Second))

	mux := http.NewServeMux()
	libraryRoutes(mux, nil)
	var got struct {
		Days   int                  `json:"days"`
		Skills map[string]skillUsed `json:"skills"`
	}
	getJSON(t, mux, "/api/sessions/library-skills", &got)
	if got.Days != 30 {
		t.Errorf("days %d", got.Days)
	}
	if u := got.Skills["pdf"]; u.Calls != 4 || !u.Now || u.Ago > 1 {
		t.Errorf("pdf, two agents' and one still going: %+v", u)
	}
	if u := got.Skills["tdd"]; u.Calls != 1 || !u.Now {
		t.Errorf("tdd, by its plugin's name: %+v", u)
	}
	if u, ok := got.Skills["review"]; ok {
		t.Errorf("another plugin's review counted for the library's: %+v", u)
	}
	if _, ok := got.Skills["never"]; ok || len(got.Skills) != 2 {
		t.Errorf("skills nobody called: %+v", got.Skills)
	}
}

// Ago is the days between the dates, in the zone they were counted in.
func TestSkillsUsedAgo(t *testing.T) {
	now := time.Date(2026, 8, 7, 0, 30, 0, 0, sessions.Local())
	got := skillsUsed(map[string][]string{"a": {"a", "p:a"}, "b": {"b"}, "c": {"c"}, "d": {"d"}}, map[string]sessions.SkillLast{
		"a": {Calls: 1, Last: "2026-08-01"}, "p:a": {Calls: 2, Last: "2026-08-06", Now: true},
		"b": {Calls: 1, Last: "2026-08-07"}, "c": {Calls: 1, Last: "2026-07-09"}, "other": {Calls: 9, Last: "2026-08-07"},
	}, now)
	want := map[string]skillUsed{
		"a": {Calls: 3, Last: "2026-08-06", Ago: 1, Now: true},
		"b": {Calls: 1, Last: "2026-08-07"},
		"c": {Calls: 1, Last: "2026-07-09", Ago: 29},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
