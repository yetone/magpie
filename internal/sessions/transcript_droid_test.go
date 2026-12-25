package sessions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The lines Droid 1.x writes, by the schema its CLI reads them with: a
// message's visibility, isUserVisible, hiddenFromUserViews, hookEventName,
// sender and userMessageSource, and a compaction_state's summaryText.
var droidTalk = []string{
	`{"type":"session_start","id":"` + droidMain + `","title":"House style","owner":"me","version":2,"cwd":"/work/droid"}`,
	`{"type":"message","id":"m1","timestamp":"2026-12-20T08:00:00.000Z","message":{"role":"user","content":[{"type":"text","text":"the rules of the house"}],"visibility":"llm_only"}}`,
	`{"type":"message","id":"m2","timestamp":"2026-12-20T08:00:01.000Z","message":{"role":"user","content":[{"type":"text","text":"<system-reminder>today is Sunday</system-reminder>\nnever use tabs here <system-notification>one file changed</system-notification>"},{"type":"image","source":{"type":"base64","mediaType":"image/png","data":"AAAA"}}],"userMessageSource":"cli_tui"},"parentId":"m1"}`,
	`{"type":"message","id":"m3","timestamp":"2026-12-20T08:00:02.000Z","message":{"role":"assistant","modelId":"claude-opus-5-5","content":[{"type":"thinking","thinking":"tabs or spaces","signature":"x"},{"type":"text","text":"<b>Spaces</b>, then."},{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"a.go"}}]},"tokens":12}`,
	`{"type":"message","id":"m4","timestamp":"2026-12-20T08:00:03.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"package a"}]}]}}`,
	`{"type":"message","id":"m5","timestamp":"2026-12-20T08:00:04.000Z","message":{"role":"user","content":[{"type":"text","text":"hook said hi"}],"hookEventName":"PostToolUse","hookStatus":"completed"}}`,
	`{"type":"message","id":"m6","timestamp":"2026-12-20T08:00:05.000Z","message":{"role":"user","content":[{"type":"text","text":"hidden one"}],"hiddenFromUserViews":true}}`,
	`{"type":"message","id":"m7","timestamp":"2026-12-20T08:00:06.000Z","message":{"role":"user","content":[{"type":"text","text":"unseen one"}],"isUserVisible":false}}`,
	`{"type":"compaction_state","id":"c1","timestamp":"2026-12-20T08:01:00.000Z","summaryText":"They talked of tabs","summaryTokens":5,"summaryKind":"llm_summary","anchorMessage":{"id":"m7","index":6},"removedCount":6}`,
	`{"type":"message","id":"m8","timestamp":"2026-12-20T08:02:00.000Z","message":{"role":"user","content":[{"type":"text","text":"do the next mission"}],"sender":{"kind":"orchestrator","sessionId":"s1"}}}`,
	`{"type":"message","id":"m9","timestamp":"2026-12-20T08:03:00.000Z","message":{"role":"user","content":"run the nightly","userMessageSource":"automation"}}`,
	`{"type":"message","id":"m10","timestamp":"2026-12-20T08:04:00.000Z","message":{"role":"assistant","content":"Done."}}`,
	`{"type":"todo_state","id":"d1","timestamp":"2026-12-20T08:04:01.000Z","todos":{"todos":"a \"message\""}}`,
}

const droidTalkSaid = `user/context: the rules of the house
user/context: <system-reminder>today is Sunday</system-reminder> <system-notification>one file changed</system-notification>
user/text: never use tabs here
user/image: [image]
assistant/thinking: tabs or spaces (claude-opus-5-5)
assistant/text: <b>Spaces</b>, then. (claude-opus-5-5)
assistant/tool_use Read: { "file_path": "a.go" } (claude-opus-5-5)
tool/tool_result Read: package a
user/context: hook said hi
user/context: hidden one
user/context: unseen one
user/context: They talked of tabs
user/text: do the next mission by orchestrator
user/text: run the nightly by automation
assistant/text: Done.
`

func TestDroidTranscript(t *testing.T) {
	inZone(t, 0)
	home := setupAgents(t)
	t.Setenv("FACTORY_HOME_OVERRIDE", "")
	putDroid(t, home)
	path := filepath.Join(home, ".factory", "sessions", "-work-droid", droidMain+".jsonl")
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(strings.Join(droidTalk, "\n") + "\n")
	s := find(t, List(0), "droid", droidMain)
	if !s.Transcript {
		t.Fatal("listed with no conversation to read")
	}
	tr, err := TranscriptOf(s)
	if err != nil {
		t.Fatal(err)
	}
	if got := spokenAs(tr.Parts); got != droidTalkSaid {
		t.Fatalf("got:\n%s\nwant:\n%s", got, droidTalkSaid)
	}
	if hit, ok, err := SearchSession(t.Context(), s, NeedleOf("never use tabs")); err != nil || !ok || hit.Kind != "text" {
		t.Fatalf("search: %v %v %+v", err, ok, hit)
	}
	// the line being written waits; those before it are read
	write(strings.Join(droidTalk[:3], "\n") + "\n" + droidTalk[3][:80])
	if tr, err := TranscriptOf(s); err != nil || !strings.HasSuffix(spokenAs(tr.Parts), "user/image: [image]\n") {
		t.Fatalf("half written: %v\n%s", err, spokenAs(tr.Parts))
	}
}
