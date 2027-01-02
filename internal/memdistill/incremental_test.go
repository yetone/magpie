package memdistill

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
)

// goOn moves the clock an hour and has session id go on with parts, its
// last turn 40 minutes ago: quiet, and due again.
func (sb *sandbox) goOn(id string, parts ...sessions.Part) {
	sb.at = sb.at.Add(time.Hour)
	for i := range sb.list {
		if sb.list[i].ID == id {
			sb.list[i].Last = sb.at.Add(-40 * time.Minute)
		}
	}
	tr := sb.trs[id]
	tr.Parts = append(slices.Clone(tr.Parts), parts...)
	sb.trs[id] = tr
}

func userSaid(s string) sessions.Part {
	return sessions.Part{Role: "user", Kind: "text", Text: s}
}

// users keeps what the model was asked, each request whole.
func (sb *sandbox) users() *[]string {
	var out []string
	sb.reply = func(user string) (string, error) {
		out = append(out, user)
		return "[]", nil
	}
	return &out
}

func runOnce(t *testing.T, sb *sandbox) Result {
	t.Helper()
	res, err := Run(context.Background(), "a/m", sb.complete)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// A session that went on with no word of the user's (a line of the
// agent's own, a time stamp) asks no model: it is marked read, and its
// cursor stays where the last read ended.
func TestNoNewUserTurnAsksNoModel(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("s", time.Hour, "one", "two")
	runOnce(t, sb)
	st, _ := Load()
	c := st.Cursors["codex/s"]
	if c.N != 8 || c.Sum == "" {
		t.Fatalf("cursor %+v", c)
	}
	sb.goOn("s", sessions.Part{Role: "assistant", Kind: "text", Text: "still here"}, sessions.Part{Role: "assistant", Kind: "meta", Text: "2026-11-09T14:00:00Z"})
	if res := runOnce(t, sb); res.Read != 0 || len(sb.asked) != 1 {
		t.Fatalf("%+v %q", res, sb.asked)
	}
	st, _ = Load()
	if st.Cursors["codex/s"] != c || !st.Done["codex/s"].Equal(sb.list[0].Last) {
		t.Fatalf("%+v %v", st.Cursors, st.Done)
	}
}

// One new turn sends that turn alone, with the last turns read before as
// context, and a memory quoting only what was read before isn't kept.
func TestNewTurnAloneSent(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("s", time.Hour, "we deploy with make ship", "old words only here")
	runOnce(t, sb)
	sb.goOn("s", userSaid("from now on use pnpm"))
	sb.reply = func(user string) (string, error) {
		if !strings.Contains(user, "Earlier (already read, context only):\nUser: we deploy with make ship\n\nAssistant: Done.\n\nUser: old words only here\n\nAssistant: Done.\n") {
			t.Errorf("no earlier context:\n%s", user)
		}
		_, conv, _ := strings.Cut(user, "Conversation:\n\n")
		if conv != "User: from now on use pnpm" {
			t.Errorf("sent %q", conv)
		}
		return `[{"text":"Deploys with make ship","kind":"fact","scope":"project","quote":"we deploy with make ship"},
			{"text":"Uses pnpm","kind":"preference","scope":"global","quote":"use pnpm"}]`, nil
	}
	if res := runOnce(t, sb); res.Read != 1 || res.Added != 1 {
		t.Fatalf("%+v", res)
	}
	if ms := memories(t); len(ms) != 1 || ms[0].Text != "Uses pnpm" {
		t.Fatalf("%+v", ms)
	}
	if st, _ := Load(); st.Cursors["codex/s"].N != 9 {
		t.Fatalf("%+v", st.Cursors)
	}
}

// A session whose part the cursor ends at changed (written again from
// its start) or that is shorter now is read again whole.
func TestRewrittenSessionReadWhole(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("s", time.Hour, "first", "second")
	runOnce(t, sb)
	// the same length and more, but another text where the cursor ends
	sb.goOn("s", userSaid("third"))
	tr := sb.trs["s"]
	tr.Parts[7].Text = "Done, again."
	sb.trs["s"] = tr
	runOnce(t, sb)
	// shorter than the cursor
	sb.goOn("s")
	sb.trs["s"] = sessions.Transcript{Parts: []sessions.Part{userSaid("new start"), userSaid("and more")}}
	runOnce(t, sb)
	if !slices.Equal(sb.asked, []string{"a/m User: first", "a/m User: first", "a/m User: new start"}) {
		t.Fatalf("%q", sb.asked)
	}
	if st, _ := Load(); st.Cursors["codex/s"].N != 2 {
		t.Fatalf("%+v", st.Cursors)
	}
}

// A session longer than one read (Cut) is read on from where the last
// read ended, a part at a time across runs, and marked done only once
// its end is read.
func TestCutSessionReadOn(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("s", time.Hour)
	var all []sessions.Part
	for i := range 20 {
		all = append(all, userSaid(fmt.Sprintf("turn %d", i)))
	}
	// one read holds 12 parts, as sessions.TranscriptAfter holds what
	// fits in its size
	window := 12
	var froms []int
	readAfter = func(s sessions.Session, n int) (sessions.Transcript, error) {
		froms = append(froms, n)
		end := min(len(all), n+window)
		return sessions.Transcript{Parts: slices.Clone(all[n:end]), From: n, Cut: end < len(all)}, nil
	}
	t.Cleanup(func() { readAfter = readFrom })
	for i := range 4 {
		runOnce(t, sb)
		if st, _ := Load(); i < 2 && !st.Done["codex/s"].IsZero() {
			t.Fatalf("run %d: marked done before its end was read", i)
		}
		sb.at = sb.at.Add(time.Hour)
	}
	if !slices.Equal(sb.asked, []string{"a/m User: turn 0", "a/m User: turn 12", "a/m User: turn 16"}) {
		t.Fatalf("%q, read from %v", sb.asked, froms)
	}
	// each read from lead parts before the cursor
	if !slices.Equal(froms, []int{0, 4, 8}) {
		t.Fatalf("read from %v", froms)
	}
	st, _ := Load()
	if st.Cursors["codex/s"].N != 20 || !st.Done["codex/s"].Equal(sb.list[0].Last) {
		t.Fatalf("%+v %v", st.Cursors, st.Done)
	}
}

// A range made shorter and longer again reads no conversation twice:
// the marks of those older than the short range are kept (365, 7, 90).
func TestRangeChangesReadNothingAgain(t *testing.T) {
	sb := newSandbox(t)
	if _, err := SetRange(365); err != nil {
		t.Fatal(err)
	}
	on(t, "")
	sb.session("d1", 24*time.Hour, "d1", "x")
	sb.session("d20", 20*24*time.Hour, "d20", "x")
	runOnce(t, sb)
	if _, err := SetRange(7); err != nil {
		t.Fatal(err)
	}
	runOnce(t, sb)
	if st, _ := Load(); len(st.Done) != 2 || len(st.Cursors) != 2 {
		t.Fatalf("a shorter range dropped marks: %+v", st.Done)
	}
	if _, err := SetRange(90); err != nil {
		t.Fatal(err)
	}
	runOnce(t, sb)
	if !slices.Equal(sb.asked, []string{"a/m User: d1", "a/m User: d20"}) {
		t.Fatalf("%q", sb.asked)
	}
}

// Switched off and on again, what was read isn't read again.
func TestOffAndOnReadsNothingAgain(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("s", 6*24*time.Hour, "one", "two")
	runOnce(t, sb)
	if _, err := Set(false, ""); err != nil {
		t.Fatal(err)
	}
	// on again three days later: the session is older than the 7 days
	// looked back now, and its mark stays for a longer range picked later
	sb.at = sb.at.Add(3 * 24 * time.Hour)
	on(t, "")
	runOnce(t, sb)
	if _, err := SetRange(30); err != nil {
		t.Fatal(err)
	}
	runOnce(t, sb)
	if len(sb.asked) != 1 {
		t.Fatalf("%q", sb.asked)
	}
	if st, _ := Load(); st.Cursors["codex/s"].N != 8 {
		t.Fatalf("%+v", st.Cursors)
	}
}

// A model that fails moves neither the cursor nor the mark: the new part
// is sent again next run.
func TestModelErrorKeepsTheCursor(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("s", time.Hour, "one", "two")
	runOnce(t, sb)
	st, _ := Load()
	c, done := st.Cursors["codex/s"], st.Done["codex/s"]
	sb.goOn("s", userSaid("three"))
	sb.reply = func(string) (string, error) { return "", errors.New("down") }
	if _, err := Run(context.Background(), "a/m", sb.complete); err == nil {
		t.Fatal("no error")
	}
	if st, _ := Load(); st.Cursors["codex/s"] != c || !st.Done["codex/s"].Equal(done) {
		t.Fatalf("%+v %v", st.Cursors, st.Done)
	}
	sb.reply = nil
	runOnce(t, sb)
	if !slices.Equal(sb.asked, []string{"a/m User: one", "a/m User: three", "a/m User: three"}) {
		t.Fatalf("%q", sb.asked)
	}
}

func dismissed(t *testing.T, texts ...string) {
	t.Helper()
	for _, text := range texts {
		m, _, err := memory.Save(memory.Input{Text: &text}, memory.FromInferred, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := memory.Remove(m.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// The request names the newest 40 memories the user threw away, newest
// first, within 3000 characters, and the instructions say to propose
// none of them again in any words.
func TestRequestNamesRejected(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	var texts []string
	for i := range 45 {
		texts = append(texts, fmt.Sprintf("rejected number %02d", i))
	}
	dismissed(t, texts...)
	users := sb.users()
	sb.session("s", time.Hour, "one", "two")
	runOnce(t, sb)
	u := (*users)[0]
	head, _, _ := strings.Cut(u, "Conversation:")
	_, list, ok := strings.Cut(head, "Rejected by the user before (never propose these or the same meaning in other words):\n")
	if !ok {
		t.Fatalf("no rejected:\n%s", u)
	}
	lines := strings.Split(strings.TrimSpace(list), "\n")
	if len(lines) != 40 || lines[0] != "- rejected number 44" || lines[39] != "- rejected number 05" {
		t.Fatalf("%d %q", len(lines), lines)
	}
	if !strings.Contains(prompt, `or in "Rejected"`) || strings.Contains(strings.ToLower(prompt+u), "magpie") {
		t.Fatal("the instructions don't name Rejected, or name the app")
	}

	// long ones: held to 3000 characters, each whole
	sb2 := newSandbox(t)
	on(t, "")
	var long []string
	for i := range 10 {
		long = append(long, fmt.Sprintf("%d %s", i, strings.Repeat("长", 500)))
	}
	dismissed(t, long...)
	users = sb2.users()
	sb2.session("s", time.Hour, "one", "two")
	runOnce(t, sb2)
	head, _, _ = strings.Cut((*users)[0], "Conversation:")
	_, list, _ = strings.Cut(head, "other words):\n")
	list, _, _ = strings.Cut(list, "\n\n")
	if n := utf8.RuneCountInString(list); n > 3000 || n < 2000 || !strings.HasPrefix(list, "- 9 ") {
		t.Fatalf("%d characters: %.40q", n, list)
	}
}

// A memory proposed that says again, in other words, one the user threw
// away is left out and counted, in English and Chinese; a short one is
// compared whole, and a new one, or one alike only a memory waiting To
// review, is kept.
func TestRejectedSaidAgainLeftOut(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	dismissed(t, "Prefers tabs over spaces for indentation", "用户希望所有回答都使用中文并保持简洁", "Uses vim")
	if _, _, err := memory.Save(memory.Input{Text: ptr("Deploys go out with make ship on fridays")}, memory.FromInferred, &memory.Source{Agent: "codex", Session: "other"}, nil); err != nil {
		t.Fatal(err)
	}
	sb.session("s", time.Hour, "x y z", "more")
	sb.reply = func(string) (string, error) {
		return `[{"text":"Prefers tabs over spaces for indenting","kind":"preference","scope":"global","quote":"x"},
			{"text":"用户希望所有回答都用中文并保持简洁","kind":"preference","scope":"global","quote":"x"},
			{"text":"Uses vim.","kind":"preference","scope":"global","quote":"x"},
			{"text":"Uses emacs","kind":"preference","scope":"global","quote":"x"},
			{"text":"Deploys go out with make ship on fridays","kind":"fact","scope":"global","quote":"x"}]`, nil
	}
	res := runOnce(t, sb)
	if res.Added != 1 {
		t.Fatalf("%+v", res)
	}
	st, _ := Load()
	if st.Skipped != 2 {
		t.Fatalf("skipped %d", st.Skipped)
	}
	var texts []string
	for _, m := range memories(t) {
		texts = append(texts, m.Text)
	}
	slices.Sort(texts)
	if !slices.Equal(texts, []string{"Deploys go out with make ship on fridays", "Uses emacs"}) {
		t.Fatalf("%q", texts)
	}
	if ms := memories(t); !slices.ContainsFunc(ms, func(m *memory.Memory) bool {
		return m.Text == "Deploys go out with make ship on fridays" && len(m.Sources) == 2
	}) {
		t.Fatal("one alike a waiting memory wasn't proposed again")
	}
	// alike as measured: the threshold holds both ways
	if !nearDismissed("Prefers tabs over spaces for indenting", []string{"prefers tabs over spaces for indentation"}) ||
		nearDismissed("Prefers spaces", []string{"prefers tabs over spaces for indentation"}) ||
		nearDismissed("Uses vim!", []string{"uses vim"}) {
		t.Fatal("nearDismissed")
	}
}

// One alike in its rune pairs but saying otherwise is never left out as
// a rejected memory said again: no where it said yes, another number,
// the other of two opposites. One that says the same, no for no, is.
func TestAlikeButOppositeKept(t *testing.T) {
	for _, c := range []struct{ text, dismissed string }{
		{"用户希望把生成的文件不上传到云盘", "用户希望把生成的文件上传到云盘"},
		{"用户希望把生成的文件上传到云盘", "用户希望把生成的文件不上传到云盘"},
		{"用户希望所有回答都用英文回复", "用户希望所有回答都用中文回复"},
		{"The dev server listens on port 9090", "the dev server listens on port 8080"},
		{"Doesn't want commits signed with gpg", "wants commits signed with gpg"},
		{"Prefers the dark theme in every editor", "prefers the light theme in every editor"},
	} {
		if alike(bigrams(bare(c.text)), bigrams(bare(c.dismissed))) < dismissedSimThreshold && !strings.Contains(c.text, "Doesn't") {
			t.Errorf("%q: not alike enough to test the guard", c.text)
		}
		if nearDismissed(c.text, []string{c.dismissed}) {
			t.Errorf("%q taken for %q", c.text, c.dismissed)
		}
	}
	for _, c := range []struct{ text, dismissed string }{
		{"用户希望生成的文件都不要上传到云盘", "用户希望生成的文件都不上传到云盘"},
		{"The dev server listens on port 8080 now", "the dev server listens on port 8080"},
		{"Never pushes straight to main", "never pushes straight to the main"},
	} {
		if !nearDismissed(c.text, []string{c.dismissed}) {
			t.Errorf("%q not taken for %q", c.text, c.dismissed)
		}
	}
}

func ptr(s string) *string { return &s }

// distill.json from before cursors reads as it did, and one written now
// reads in a build without them: the new fields are left out when empty.
func TestOldStateReadsBothWays(t *testing.T) {
	sb := newSandbox(t)
	last := sb.at.Add(-time.Hour).UTC()
	old := `{"on":true,"done":{"codex/s":"` + last.Format(time.RFC3339) + `"},"reads":1}`
	if err := os.WriteFile(Path(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	sb.session("s", time.Hour, "one", "two")
	sb.session("t", time.Hour, "three", "four")
	runOnce(t, sb)
	if !slices.Equal(sb.asked, []string{"a/m User: three"}) {
		t.Fatalf("%q", sb.asked)
	}
	b, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	// an older build's State, without the new fields
	var was struct {
		On   bool                 `json:"on"`
		Done map[string]time.Time `json:"done"`
	}
	if err := json.Unmarshal(b, &was); err != nil || !was.On || len(was.Done) != 2 {
		t.Fatalf("%+v %v", was, err)
	}
	if b, _ := json.Marshal(State{On: true}); strings.Contains(string(b), "cursors") || strings.Contains(string(b), "skipped") {
		t.Fatalf("%s", b)
	}
	// back with an older build's marks alone: read again from a cursor
	// it never had, it is read whole
	st, _ := Load()
	st.Cursors = nil
	if err := save(st); err != nil {
		t.Fatal(err)
	}
	sb.goOn("t", userSaid("five"))
	runOnce(t, sb)
	if sb.asked[len(sb.asked)-1] != "a/m User: three" {
		t.Fatalf("%q", sb.asked)
	}
}

// A session only the gateway recorded is read whole and sliced at its
// cursor; the gateway's Cut (its first turns dropped) isn't taken for
// more to read.
func TestGatewaySessionSliced(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("g", time.Hour, "one", "two")
	sb.list[0].Gateway = true
	tr := sb.trs["g"]
	tr.Cut = true
	sb.trs["g"] = tr
	runOnce(t, sb)
	st, _ := Load()
	if st.Cursors["codex/g"].N != 8 || st.Done["codex/g"].IsZero() {
		t.Fatalf("%+v %v", st.Cursors, st.Done)
	}
	sb.goOn("g", userSaid("three"))
	runOnce(t, sb)
	if !slices.Equal(sb.asked, []string{"a/m User: one", "a/m User: three"}) {
		t.Fatalf("%q", sb.asked)
	}
	if st, _ := Load(); st.Cursors["codex/g"].N != 9 {
		t.Fatalf("%+v", st.Cursors)
	}
}

// windowed has readAfter read s as a file of all's parts, window of them
// at a time from n, Cut while more follow.
func windowed(t *testing.T, all *[]sessions.Part, window int) {
	readAfter = func(s sessions.Session, n int) (sessions.Transcript, error) {
		end := min(len(*all), n+window)
		return sessions.Transcript{Parts: slices.Clone((*all)[n:end]), From: n, Cut: end < len(*all)}, nil
	}
	t.Cleanup(func() { readAfter = readFrom })
}

// A long session whose first read holds no word of the user's, or one
// alone, is never marked done unread: the run goes on past the parts
// with nothing said, and one user turn in a read with more after it is
// sent, MinTurns being for a session known to be short.
func TestCutWithFewTurnsNotDoneUnread(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("s", time.Hour)
	var all []sessions.Part
	for i := range 30 {
		all = append(all, sessions.Part{Role: "assistant", Kind: "text", Text: fmt.Sprintf("working %d", i)})
	}
	all = append(all, userSaid("the one thing I said"))
	for i := range 12 {
		all = append(all, sessions.Part{Role: "assistant", Kind: "text", Text: fmt.Sprintf("more %d", i)})
	}
	windowed(t, &all, 12)
	runOnce(t, sb)
	// each read past the first starts lead parts before its cursor, so
	// the one holding the user's turn starts at part 28
	if !slices.Equal(sb.asked, []string{"a/m Assistant: working 28"}) {
		t.Fatalf("%q", sb.asked)
	}
	st, _ := Load()
	if !st.Done["codex/s"].IsZero() || st.Cursors["codex/s"].N != 32 {
		t.Fatalf("%+v %v", st.Cursors, st.Done)
	}
	// the rest holds nothing the user said: gone through, and done
	sb.at = sb.at.Add(time.Hour)
	runOnce(t, sb)
	st, _ = Load()
	if len(sb.asked) != 1 || st.Done["codex/s"].IsZero() || st.Cursors["codex/s"].N != len(all) {
		t.Fatalf("%q %+v %v", sb.asked, st.Cursors, st.Done)
	}
}

// What is sent stops once budget is full: the cursor goes to the last
// part sent, and the rest is sent next run, nothing left out between.
func TestBudgetLeavesTheRestForNextRun(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("s", time.Hour)
	var parts []sessions.Part
	for i := range 20 {
		parts = append(parts, userSaid(fmt.Sprintf("long %02d %s", i, strings.Repeat("a", 3000))))
	}
	sb.trs["s"] = sessions.Transcript{Parts: parts}
	var sent []string
	sb.reply = func(user string) (string, error) {
		_, conv, _ := strings.Cut(user, "Conversation:\n\n")
		if len(conv) > budget {
			t.Errorf("sent %d bytes", len(conv))
		}
		for _, l := range strings.Split(conv, "\n\n") {
			sent = append(sent, l[:len("User: long 00")])
		}
		return "[]", nil
	}
	for run := 0; run < 5; run++ {
		runOnce(t, sb)
		st, _ := Load()
		if c := st.Cursors["codex/s"]; c.N != min(20, 7*(run+1)) {
			t.Fatalf("run %d: %+v", run, c)
		}
		if done := !st.Done["codex/s"].IsZero(); done != (run >= 2) {
			t.Fatalf("run %d: done %v", run, done)
		}
		sb.at = sb.at.Add(time.Hour)
	}
	if len(sent) != 20 || sent[0] != "User: long 00" || sent[19] != "User: long 19" || len(sb.asked) != 3 {
		t.Fatalf("%d sent %q, asked %q", len(sent), sent, sb.asked)
	}
}

// A gateway session's Cut is never more to read, but what of it didn't
// fit in what was sent is: it is read on from the cursor next run.
func TestGatewayUnsentReadOn(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("g", time.Hour)
	sb.list[0].Gateway = true
	var parts []sessions.Part
	for i := range 10 {
		parts = append(parts, userSaid(fmt.Sprintf("gw %02d %s", i, strings.Repeat("b", 3000))))
	}
	sb.trs["g"] = sessions.Transcript{Parts: parts, Cut: true}
	runOnce(t, sb)
	st, _ := Load()
	if st.Cursors["codex/g"].N != 7 || !st.Done["codex/g"].IsZero() {
		t.Fatalf("%+v %v", st.Cursors, st.Done)
	}
	sb.at = sb.at.Add(time.Hour)
	runOnce(t, sb)
	st, _ = Load()
	if st.Cursors["codex/g"].N != 10 || st.Done["codex/g"].IsZero() || len(sb.asked) != 2 || !strings.HasPrefix(sb.asked[1], "a/m User: gw 07 ") {
		t.Fatalf("%+v %v %.30q", st.Cursors, st.Done, sb.asked)
	}
}

// A session whose last part read is the same but whose part before it
// was written again is read again whole: the cursor's Sum covers the
// sumMax parts before it, not the last alone.
func TestRewrittenBeforeTheLastPartReadWhole(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("s", time.Hour, "first", "second")
	runOnce(t, sb)
	sb.goOn("s", userSaid("third"))
	tr := sb.trs["s"]
	tr.Parts[4].Text = "first, written again"
	sb.trs["s"] = tr
	runOnce(t, sb)
	// whole again, from its first part: read on from the cursor, it
	// would have sent "third" alone
	if !slices.Equal(sb.asked, []string{"a/m User: first", "a/m User: first"}) {
		t.Fatalf("%q", sb.asked)
	}
}

// An answer that doesn't read (cut short, no array) moves neither the
// cursor nor the mark, and the run says so; [] is nothing found, read.
func TestUnreadableAnswerKeepsTheCursor(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("s", time.Hour, "one", "two")
	runOnce(t, sb)
	st, _ := Load()
	c, done := st.Cursors["codex/s"], st.Done["codex/s"]
	for _, reply := range []string{`[{"text":"Uses pnpm","kind":"pref`, "I found nothing worth keeping.", `[{"text": 1}]`} {
		sb.goOn("s", userSaid("three"))
		sb.reply = func(string) (string, error) { return reply, nil }
		if _, err := Run(context.Background(), "a/m", sb.complete); err == nil {
			t.Fatalf("%q: no error", reply)
		}
		st, _ := Load()
		if st.Cursors["codex/s"].N != c.N || st.Cursors["codex/s"].Sum != c.Sum || !st.Done["codex/s"].Equal(done) || st.Error == "" {
			t.Fatalf("%q: %+v %v %q", reply, st.Cursors, st.Done, st.Error)
		}
		sb.trs["s"] = sessions.Transcript{Parts: sb.trs["s"].Parts[:len(sb.trs["s"].Parts)-1]}
	}
	sb.goOn("s", userSaid("three"))
	sb.reply = nil
	runOnce(t, sb)
	if st, _ := Load(); st.Cursors["codex/s"].N != c.N+1 || st.Done["codex/s"].IsZero() || st.Error != "" {
		t.Fatalf("%+v %q", st.Cursors, st.Error)
	}
}

// A memory thrown away in one project is never shown to the model
// reading another's conversation; everyone's and the project's own are.
func TestRejectedOfAnotherProjectNotSent(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("s", time.Hour, "one", "two")
	here := memory.ProjectOf(sb.list[0].Cwd)
	other := &memory.Project{Key: "dir:/elsewhere", Name: "elsewhere"}
	for _, c := range []struct {
		text string
		p    *memory.Project
	}{{"Secret plan of the other project", other}, {"Fact of this project thrown away", here}, {"Everyone's thrown away", nil}} {
		text, scope, kind := c.text, memory.ScopeOf(c.p), memory.Fact
		if c.p == nil {
			scope = memory.Global
		}
		m, _, err := memory.Save(memory.Input{Text: &text, Kind: &kind, Scope: &scope}, memory.FromInferred, nil, c.p)
		if err != nil {
			t.Fatal(err)
		}
		if err := memory.Remove(m.ID); err != nil {
			t.Fatal(err)
		}
	}
	users := sb.users()
	runOnce(t, sb)
	u := (*users)[0]
	if strings.Contains(u, "secret plan") || !strings.Contains(u, "- fact of this project thrown away") || !strings.Contains(u, "- everyone's thrown away") {
		t.Fatalf("%s", u)
	}
}

// A cursor of a session read in parts and never done goes once it is
// older than keepMarks and the session is no longer listed; one listed,
// or younger, stays.
func TestOrphanCursorForgotten(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("s", time.Hour, "one", "two")
	sb.session("listed", 40*24*time.Hour, "old", "x")
	old, young := sb.at.Add(-40*24*time.Hour), sb.at.Add(-24*time.Hour)
	if _, err := change(func(s *State) {
		s.Cursors = map[string]Cursor{"codex/gone": {N: 3, Sum: "x", At: old}, "codex/young": {N: 3, Sum: "x", At: young}, "codex/listed": {N: 3, Sum: "x", At: old}, "codex/before": {N: 3, Sum: "x"}}
	}); err != nil {
		t.Fatal(err)
	}
	runOnce(t, sb)
	st, _ := Load()
	for k, kept := range map[string]bool{"codex/gone": false, "codex/before": false, "codex/young": true, "codex/listed": true, "codex/s": true} {
		if _, ok := st.Cursors[k]; ok != kept {
			t.Errorf("%s kept %v: %+v", k, ok, st.Cursors)
		}
	}
	if c := st.Cursors["codex/s"]; !c.At.Equal(sb.at) {
		t.Errorf("at %v", c.At)
	}
}

// Texts alike in their rune pairs that say the same things in the other
// order are never taken for one the user threw away: the order of the
// places, the sides and the choices named is part of what they say.
func TestAlikeButReversedKept(t *testing.T) {
	for _, c := range []struct{ text, dismissed string }{
		{"用户每天晚上把备份从D盘复制到E盘", "用户每天晚上把备份从E盘复制到D盘"},
		{"从D盘复制到E盘", "从E盘复制到D盘"},
		{"用户的共享云盘规则是允许上传禁止下载", "用户的共享云盘规则是禁止上传允许下载"},
		{"允许上传禁止下载", "禁止上传允许下载"},
		{"prefer tabs over spaces", "prefer spaces over tabs"},
		{"The user prefers tabs over spaces in Go files", "the user prefers spaces over tabs in Go files"},
	} {
		if nearDismissed(c.text, []string{c.dismissed}) {
			t.Errorf("%q taken for %q", c.text, c.dismissed)
		}
		if nearDismissed(c.dismissed, []string{c.text}) {
			t.Errorf("%q taken for %q", c.dismissed, c.text)
		}
	}
	// the long ones are alike enough that only the order tells them apart
	for _, c := range [][2]string{
		{"用户每天晚上把备份从D盘复制到E盘", "用户每天晚上把备份从E盘复制到D盘"},
		{"prefer tabs over spaces", "prefer spaces over tabs"},
	} {
		if alike(bigrams(bare(c[0])), bigrams(bare(c[1]))) < dismissedSimThreshold {
			t.Errorf("%q: not alike enough to test the order", c[0])
		}
	}
	// the same order, said again, still is
	for _, c := range [][2]string{
		{"用户每天晚上都把备份从D盘复制到E盘", "用户每天晚上把备份从D盘复制到E盘"},
		{"The user prefers tabs over spaces in Go files", "the user prefers tabs over spaces in Go files"},
		{"用户的共享云盘规则是：允许上传，禁止下载", "用户的共享云盘规则是允许上传禁止下载"},
	} {
		if !nearDismissed(c[0], []string{c[1]}) {
			t.Errorf("%q not taken for %q", c[0], c[1])
		}
	}
}

// A read that fails for now (in use, no access) marks nothing: neither
// the mark nor the cursor moves, and the next run reads the session. One
// with nothing magpie reads is marked, and tried again when it changes.
func TestFailedReadNotMarkedDone(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("s", time.Hour, "one", "two")
	sb.session("gone", time.Hour)
	delete(sb.trs, "gone")
	real := read
	read = func(s sessions.Session) (sessions.Transcript, error) {
		if s.ID == "s" {
			return sessions.Transcript{}, fmt.Errorf("open: %w", os.ErrPermission)
		}
		return real(s)
	}
	runOnce(t, sb)
	st, _ := Load()
	if !st.Done["codex/s"].IsZero() || st.Cursors["codex/s"].N != 0 || len(sb.asked) != 0 {
		t.Fatalf("a failed read moved the session on: %+v %v %q", st.Cursors, st.Done, sb.asked)
	}
	if st.Done["codex/gone"].IsZero() {
		t.Fatalf("a session with nothing to read not marked: %v", st.Done)
	}
	read = real
	sb.at = sb.at.Add(time.Hour)
	runOnce(t, sb)
	if st, _ := Load(); st.Done["codex/s"].IsZero() || !slices.Equal(sb.asked, []string{"a/m User: one"}) {
		t.Fatalf("not read once readable: %v %q", st.Done, sb.asked)
	}
}

// A session the gateway recorded past transcriptMax (400K characters) is
// read on from its cursor through what the gateway recorded
// (sessions.GatewayTranscriptAfter), to its last turn: none is left
// unread, nor marked read unread.
func TestGatewaySessionPastTranscriptMaxReadOn(t *testing.T) {
	sb := newSandbox(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(sb.dir, "config"))
	if err := sessions.SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sessions.SetGatewayRecording(false, true) })
	at := time.Now().UTC().Add(-time.Hour)
	const turns, size = 60, 7_990
	for i := range turns {
		turn := sessions.GatewayTurn{Agent: "codex", Session: "g", From: sessions.FromHere, Time: at.Add(time.Duration(i) * time.Second),
			Input:  []sessions.Part{userSaid(fmt.Sprintf("gw %02d %s", i, strings.Repeat("b", size)))},
			Output: []sessions.Part{{Role: "assistant", Kind: "text", Text: fmt.Sprintf("ok %02d", i)}}}
		if err := sessions.SaveGatewayTurn(turn); err != nil {
			t.Fatal(err)
		}
	}
	// the gateway's own reads: the first stops at transcriptMax and says
	// so (Tail); the read after it goes on to the last turn
	first, err := sessions.GatewayTranscript("codex", "g")
	if err != nil || !first.Tail || len(first.Parts) >= 2*turns || len(first.Parts) == 0 {
		t.Fatalf("first read: %d parts, tail %v, %v", len(first.Parts), first.Tail, err)
	}
	n := first.From + len(first.Parts)
	rest, err := sessions.GatewayTranscriptAfter("codex", "g", n)
	if err != nil || rest.From != n || len(rest.Parts) == 0 || rest.Tail {
		t.Fatalf("read after %d: %d parts from %d, tail %v, %v", n, len(rest.Parts), rest.From, rest.Tail, err)
	}
	if got := rest.Parts[len(rest.Parts)-1].Text; got != fmt.Sprintf("ok %02d", turns-1) {
		t.Fatalf("last part read %q", got)
	}
	if rest.Parts[0].Text == first.Parts[len(first.Parts)-1].Text {
		t.Fatalf("read after %d gave its last part again", n)
	}
	// memdistill, reading it through them run after run
	on(t, "")
	read = transcriptOf
	sb.list = append(sb.list, sessions.Session{Agent: "codex", ID: "g", Cwd: filepath.Join(sb.dir, "proj"), Last: sb.at.Add(-time.Hour), Transcript: true, Gateway: true})
	asked := sb.users()
	for range 3 * turns {
		runOnce(t, sb)
		st, _ := Load()
		if !st.Done["codex/g"].IsZero() {
			break
		}
		sb.at = sb.at.Add(time.Hour)
	}
	last := fmt.Sprintf("User: gw %02d ", turns-1)
	st, _ := Load()
	if st.Done["codex/g"].IsZero() || st.Cursors["codex/g"].N != 2*turns || !slices.ContainsFunc(*asked, func(u string) bool { return strings.Contains(u, last) }) {
		t.Fatalf("last turn never read: done %v, cursor %+v, %d asks", st.Done["codex/g"], st.Cursors["codex/g"], len(*asked))
	}
	if len(*asked) < 2 {
		t.Fatalf("read in %d ask: never past the first read", len(*asked))
	}
}

// A memory the user threw away that holds a secret, personal data or what
// they have masked isn't told to the model: it is kept in lower case, where
// the gateway's masking wouldn't know it. The others still are, 40 of them,
// and one found again is left out here all the same.
func TestRejectedWithSecretsNotSent(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	// the tests share one settings file
	was, err := os.ReadFile(settings.Path())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(settings.Path())
		if was != nil {
			if err := os.WriteFile(settings.Path(), was, 0o600); err != nil {
				t.Error(err)
			}
		}
	})
	st := settings.Load()
	st.RedactWords = []string{"Nightjar"}
	st.RedactRules = []redact.Rule{{Kind: "ticket", Regex: `PROJ-\d+`}}
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	var plain []string
	for i := range 40 {
		plain = append(plain, fmt.Sprintf("plain number %02d", i))
	}
	dismissed(t, plain...)
	dismissed(t, "The new product is called Nightjar and ships in May", "Ask about PROJ-4711 first",
		"The user's mail is li.ming@qq.com",
		// its key is taken out as it is thrown away, so the rest is listed
		"The deploy key is AKIAIOSFODNN7EXAMPLE",
		// as an earlier build kept one
		"the old key is akiaiosfodnn7exbmple")
	users := sb.users()
	old := sb.reply
	sb.reply = func(u string) (string, error) {
		_, _ = old(u)
		return `[{"text":"The new product is called Nightjar and ships in may","kind":"fact","scope":"global","quote":"one"},
			{"text":"The deploy key is AKIAIOSFODNN7EXAMPLE now","kind":"fact","scope":"global","quote":"one"}]`, nil
	}
	sb.session("s", time.Hour, "one", "two")
	if res := runOnce(t, sb); res.Added != 0 {
		t.Errorf("found again and kept: %+v", res)
	}
	u := strings.ToLower((*users)[0])
	for _, gone := range []string{"nightjar", "proj-4711", "li.ming", "akiaiosfodnn7", "the old key"} {
		if strings.Contains(u, gone) {
			t.Errorf("the request has %q", gone)
		}
	}
	if n := strings.Count(u, "- plain number "); n != 39 || !strings.Contains(u, "- the deploy key is [redacted:") {
		t.Errorf("%d of the 39 others, and the one whose key was taken out: %s", n, u)
	}
	// settings that can't be read don't say what the user has masked
	if got := rejected(nil); len(got) != 40 {
		t.Fatalf("%q", got)
	}
	if err := os.Remove(settings.Path()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(settings.Path(), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := rejected(nil); len(got) != 0 {
		t.Errorf("settings unreadable: %q", got)
	}
}
