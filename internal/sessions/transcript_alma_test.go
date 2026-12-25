package sessions

import (
	"database/sql"
	"strings"
	"testing"
)

// almaTalk are a thread's rows as Alma writes them: its UIMessage parts, and
// the metadata its rule for a turn no person took reads
// (shared/lib/conversationTime.ts), a compaction's, a teammate's and a
// chat's among them. A row's id is its place here.
var almaTalk = []struct{ message, meta, parent string }{
	{`{"id":"1","role":"user","parts":[{"type":"text","text":"never use tabs here"},{"type":"file","mediaType":"image/png","url":"data:x"},{"type":"file","mediaType":"application/pdf","filename":"spec.pdf","url":"x"}]}`, `{"source":"app"}`, ""},
	{`{"id":"2","role":"assistant","parts":[{"type":"step-start"},{"type":"reasoning","text":"tabs or spaces"},{"type":"tool-Bash","toolCallId":"c1","state":"output-available","input":{"command":"ls"},"output":"a.go"},{"type":"dynamic-tool","toolName":"mcp_search","toolCallId":"c2","state":"output-error","input":{},"errorText":"no such server"},{"type":"text","text":"Spaces, then."}]}`, `{}`, ""},
	{`{"id":"3","role":"assistant","parts":[{"type":"text","text":"a subagent speaking"}]}`, `{"subagentTaskId":"t1"}`, "c1"},
	{`{"id":"4","role":"assistant","parts":[{"type":"text","text":"🗜️ **Context Compacted**"}]}`, `{"isCompactionIndicator":true,"compactionSummary":"They talked of tabs"}`, ""},
	{`{"id":"5","role":"user","parts":[{"type":"text","text":"the answer I took back"}]}`, `{"source":"app"}`, ""},
	{`{"id":"6","role":"user","parts":[{"type":"text","text":"[System: The app was restarted mid-task. Go on.]"}]}`, `{"source":"recovery","automated":true,"isRecoveryInjected":true}`, ""},
	{`{"id":"7","role":"user","parts":[{"type":"text","text":"[System: The app was restarted while you were in the middle of a task. Go on.]"}]}`, `{}`, ""},
	{`{"id":"8","role":"user","parts":[{"type":"text","text":"keep going at the goal"}]}`, `{"source":"goal"}`, ""},
	{`{"id":"9","role":"user","parts":[{"type":"text","text":"[System Event - CronJob \"digest\"] sum up the mail"}]}`, `{}`, ""},
	{`{"id":"10","role":"user","parts":[{"type":"text","text":"a report came in"}]}`, `{"source":"dispatch","automated":true}`, ""},
	{`{"id":"11","role":"user","parts":[{"type":"text","text":"I like tabs"}]}`, `{"source":"team","teamAuthor":{"memberId":"m1","name":"Kim"}}`, ""},
	{`{"id":"12","role":"user","parts":[{"type":"text","text":"[System: The user is chatting via Discord [x].\n\nKeep it short.]\n\nask me before a push"}]}`, `{"source":"discord"}`, ""},
	{`{"id":"13","role":"user","parts":[{"type":"text","text":"[System: Previous thread (t) is still processing.]\n\n⚠️ RECENT GROUP CHAT HISTORY\nLee: tabs!\n---END HISTORY---\n\n[From: Lee (@lee)] use tabs"},{"type":"file","mediaType":"image/png","url":"x"}]}`, `{"source":"discord"}`, ""},
	{`{"id":"14","role":"user","parts":[{"type":"text","text":"[System: You just promised to do something in your last message. Do it now.]"}]}`, `{"source":"discord"}`, ""},
	{`{"id":"15","role":"user","parts":[{"type":"text","text":"<b> is not a tag I use"}]}`, `{"source":"app"}`, ""},
}

const almaTalkSaid = `user/text: never use tabs here
user/image: [image]
user/context: [file] spec.pdf
assistant/thinking: tabs or spaces
assistant/tool_use Bash: { "command": "ls" }
tool/tool_result Bash: a.go
assistant/tool_use mcp_search: {}
tool/tool_result mcp_search: no such server
assistant/text: Spaces, then.
user/context: They talked of tabs
user/context: [System: The app was restarted mid-task. Go on.]
user/context: [System: The app was restarted while you were in the middle of a task. Go on.]
user/text: keep going at the goal by goal
user/text: [System Event - CronJob "digest"] sum up the mail by cron
user/text: a report came in by dispatch
user/text: I like tabs by teammate
user/context: [System: The user is chatting via Discord [x]. Keep it short.]
user/text: ask me before a push
user/context: ⚠️ RECENT GROUP CHAT HISTORY Lee: tabs! ---END HISTORY--- [System: Previous thread (t) is still processing.]
user/text: [From: Lee (@lee)] use tabs by discord
user/image: [image] by discord
user/text: [System: You just promised to do something in your last message. Do it now.] by system
user/text: <b> is not a tag I use
`

func TestAlmaTranscript(t *testing.T) {
	inZone(t, 0)
	setup(t)
	db, err := sql.Open("sqlite", almaFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO chat_threads (id, title, created_at, updated_at) VALUES ('th/1', 'House style', '2026-12-20T10:00:00.000Z', '2026-12-20T10:00:30.000Z')`)
	for i, m := range almaTalk {
		id, at := "r"+string(rune('a'+i)), "2026-12-20T10:00:"+string(rune('1'+i/10))+string(rune('0'+i%10))+".000Z"
		var parent any
		if m.parent != "" {
			parent = m.parent
		}
		exec(`INSERT INTO chat_messages (id, thread_id, slot_id, depth, message, timestamp, metadata, created_at, updated_at, parent_tool_call_id)
		 VALUES (?, 'th/1', ?, '0', ?, ?, ?, ?, ?, ?)`, id, id, m.message, at, m.meta, at, at, parent)
	}
	s := almaSession(t, List(0), "th/1")
	if !s.Transcript {
		t.Fatal("listed with no conversation to read")
	}
	said := func() string {
		t.Helper()
		tr, err := TranscriptOf(s)
		if err != nil {
			t.Fatal(err)
		}
		return spokenAs(tr.Parts)
	}
	// no activePath yet: every version of a message, by time
	if got := said(); !strings.Contains(got, "user/context: They talked of tabs\nuser/text: the answer I took back\n") {
		t.Fatalf("by time:\n%s", got)
	}
	// Alma shows what activePath names: rf's other version is rowed "re"
	exec(`UPDATE chat_threads SET metadata = '{"activePath":["ra","rb","rc","rd","rf","rg","rh","ri","rj","rk","rl","rm","rn","ro","gone"]}' WHERE id = 'th/1'`)
	if got := said(); got != almaTalkSaid {
		t.Fatalf("got:\n%s\nwant:\n%s", got, almaTalkSaid)
	}
	if hit, ok, err := SearchSession(t.Context(), s, NeedleOf("never use tabs")); err != nil || !ok || hit.Kind != "text" {
		t.Fatalf("search: %v %v %+v", err, ok, hit)
	}
	// a thread that names no message there is falls back to them all
	exec(`UPDATE chat_threads SET metadata = '{"activePath":["gone"]}' WHERE id = 'th/1'`)
	if got := said(); !strings.Contains(got, "the answer I took back") {
		t.Fatalf("a path of nothing:\n%s", got)
	}
}
