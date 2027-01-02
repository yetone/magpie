package memdistill

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/sessions"
)

// sandbox points distill.json and memory.json at the test's own files,
// holds the clock, and lists the sessions given, each read as the
// transcript named for it.
type sandbox struct {
	at    time.Time
	list  []sessions.Session
	trs   map[string]sessions.Transcript
	asked []string // the sessions the model was asked about, by the first user line
	reply func(user string) (string, error)
	dir   string
}

func newSandbox(t *testing.T) *sandbox {
	t.Helper()
	dir := t.TempDir()
	sb := &sandbox{at: time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC), trs: map[string]sessions.Transcript{}, dir: dir}
	oldPath, oldMem, oldNow, oldList, oldRead := Path, memory.Path, now, list, read
	Path = func() string { return filepath.Join(dir, "distill.json") }
	memory.Path = func() string { return filepath.Join(dir, "memory.json") }
	now = func() time.Time { return sb.at }
	list = func() []sessions.Session { return sb.list }
	read = func(s sessions.Session) (sessions.Transcript, error) {
		tr, ok := sb.trs[s.ID]
		if !ok {
			return tr, sessions.ErrNoTranscript
		}
		return tr, nil
	}
	t.Cleanup(func() { Path, memory.Path, now, list, read = oldPath, oldMem, oldNow, oldList, oldRead })
	return sb
}

// session adds a readable session of codex's, last active ago, whose
// user said each of said.
func (sb *sandbox) session(id string, ago time.Duration, said ...string) *sessions.Session {
	sb.list = append(sb.list, sessions.Session{Agent: "codex", ID: id, Cwd: filepath.Join(sb.dir, "proj"), Last: sb.at.Add(-ago), Transcript: true})
	var parts []sessions.Part
	for _, s := range said {
		parts = append(parts, sessions.Part{Role: "user", Kind: "text", Text: s},
			sessions.Part{Role: "assistant", Kind: "thinking", Text: "secret thoughts"},
			sessions.Part{Role: "assistant", Kind: "tool_use", Name: "shell", Text: "rm -rf build"},
			sessions.Part{Role: "assistant", Kind: "text", Text: "Done."})
	}
	sb.trs[id] = sessions.Transcript{Parts: parts}
	return &sb.list[len(sb.list)-1]
}

func (sb *sandbox) complete(_ context.Context, model, effort, system, user string) (string, error) {
	_, conv, _ := strings.Cut(user, "Conversation:\n\n")
	first, _, _ := strings.Cut(conv, "\n")
	if effort != "" {
		model += ":" + effort
	}
	sb.asked = append(sb.asked, model+" "+first)
	if sb.reply == nil {
		return "[]", nil
	}
	return sb.reply(user)
}

func on(t *testing.T, model string) {
	t.Helper()
	if _, err := Set(true, model); err != nil {
		t.Fatal(err)
	}
}

func memories(t *testing.T) []*memory.Memory {
	t.Helper()
	ms, _, err := memory.All()
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

// Off by default: nothing is read, and nothing is written.
func TestOffReadsNothing(t *testing.T) {
	sb := newSandbox(t)
	sb.session("s1", time.Hour, "use pnpm", "always pnpm")
	if res, err := Run(context.Background(), "auto/m", sb.complete); err != nil || res.Read != 0 || len(sb.asked) != 0 {
		t.Fatalf("%+v %v %v", res, err, sb.asked)
	}
	if _, err := os.Stat(Path()); err == nil {
		t.Fatal("off, but distill.json was written")
	}
}

// Only a main session that has been quiet for Quiet, is readable, isn't
// magpie's own, said enough and is newer than Since is read; what it
// proposes waits as a candidate with where it came from, when it quotes
// the user (case, spaces and punctuation aside), and is dropped when the
// quote is missing or words the user never wrote; it isn't read again
// until it goes on.
func TestReadsQuietSessionsOnce(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("quiet", time.Hour, "quiet: we deploy with make ship", "never use npm here, pnpm only")
	sb.session("going", 5*time.Minute, "going: one", "two")
	sb.session("short", time.Hour, "short: hi")
	sb.session("sub", time.Hour, "sub: one", "two").ParentSession = "quiet"
	sb.session("old", 8*24*time.Hour, "old: one", "two")
	sb.session("own", time.Hour, "own: one", "two").Agent = Agent
	sb.session("unread", time.Hour).Transcript = false
	sb.reply = func(user string) (string, error) {
		return "Here they are:\n```json\n" + `[
			{"text":"Use pnpm, never npm","kind":"rule","scope":"project","why":"said so","quote":"never use npm here, pnpm only"},
			{"text":"Deploys go out with make ship","kind":"nonsense","scope":"project","quote":"We deploy with  Make ship."},
			{"text":"Prefers short answers","kind":"preference","scope":"global","quote":"pnpm only"},
			{"text":"Runs tests on mote","kind":"rule","scope":"global","quote":"heavy commands run on mote"},
			{"text":"Uses tabs","kind":"preference","scope":"global"},
			{"text":"","kind":"fact","quote":"pnpm"}
		]` + "\n```", nil
	}
	res, err := Run(context.Background(), "auto/m", sb.complete)
	if err != nil || res.Read != 1 || res.Added != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	if len(sb.asked) != 1 || sb.asked[0] != "auto/m User: quiet: we deploy with make ship" {
		t.Fatalf("asked about %q", sb.asked)
	}
	ms := memories(t)
	proj := memory.ProjectOf(filepath.Join(sb.dir, "proj"))
	want := map[string]string{"Use pnpm, never npm": "rule project:" + proj.Key, "Deploys go out with make ship": "fact project:" + proj.Key, "Prefers short answers": "preference global"}
	for _, m := range ms {
		if want[m.Text] != m.Kind+" "+m.Scope || m.Origin != memory.FromInferred || m.Status != memory.Candidate || len(m.Sources) != 1 || m.Sources[0].Session != "quiet" || m.Sources[0].Agent != "codex" {
			t.Errorf("%+v", m)
		}
		delete(want, m.Text)
	}
	if len(want) != 0 {
		t.Fatalf("not kept: %v", want)
	}
	for _, m := range ms {
		if m.Text == "Use pnpm, never npm" && (m.Sources[0].Quote != "never use npm here, pnpm only" || m.Why != "said so") {
			t.Fatalf("%+v", m)
		}
	}
	st, _ := Load()
	if st.Read != 1 || st.Added != 3 || st.LastModel != "auto/m" || st.Error != "" {
		t.Fatalf("%+v", st)
	}

	// read once
	if res, err := Run(context.Background(), "auto/m", sb.complete); err != nil || res.Read != 0 || len(sb.asked) != 1 {
		t.Fatalf("read again: %+v %v %q", res, err, sb.asked)
	}
	// it went on: read again, once quiet, with the model picked, from
	// where the last read ended (its new turn alone); the same memories
	// aren't added twice
	sb.at = sb.at.Add(time.Hour)
	sb.list[0].Last = sb.at.Add(-40 * time.Minute)
	tr := sb.trs["quiet"]
	tr.Parts = append(slices.Clone(tr.Parts), sessions.Part{Role: "user", Kind: "text", Text: "quiet: never use npm here, pnpm only"})
	sb.trs["quiet"] = tr
	on(t, "picked/m")
	if res, err := Run(context.Background(), "auto/m", sb.complete); err != nil || res.Read != 2 || res.Added != 0 {
		t.Fatalf("%+v %v %q", res, err, sb.asked)
	}
	if got := sb.asked[1:]; got[0] != "picked/m User: quiet: never use npm here, pnpm only" || got[1] != "picked/m User: going: one" {
		t.Fatalf("%q", got)
	}
	if n := len(memories(t)); n != 3 {
		t.Fatalf("%d memories", n)
	}
}

// A finding that says no scope goes where memory_save would put it
// (memory.DefaultScope, #8188): how the user wants things everywhere, a
// fact in the conversation's project.
func TestUnsaidScopeFollowsKind(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("quiet", time.Hour, "quiet: we deploy with make ship", "answer me in Chinese")
	sb.reply = func(user string) (string, error) {
		return `[
			{"text":"Answers in Chinese","kind":"preference","quote":"answer me in Chinese"},
			{"text":"Deploys go out with make ship","kind":"fact","quote":"we deploy with make ship"}
		]`, nil
	}
	if res, err := Run(context.Background(), "auto/m", sb.complete); err != nil || res.Added != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	proj := memory.ProjectOf(filepath.Join(sb.dir, "proj"))
	want := map[string]string{"Answers in Chinese": memory.Global, "Deploys go out with make ship": "project:" + proj.Key}
	for _, m := range memories(t) {
		if want[m.Text] != m.Scope {
			t.Errorf("%s: kept in %s, want %s", m.Text, m.Scope, want[m.Text])
		}
	}
}

// #10450: a finding that says scope project in a session with no folder
// to keep it for (no cwd, or a relative one) is left out, never saved as
// everyone's; an explicit global stays everyone's.
func TestExplicitProjectWithoutFolderIsDropped(t *testing.T) {
	for _, keep := range []bool{false, true} {
		for _, cwd := range []string{"", "relative/dir"} {
			t.Run(fmt.Sprintf("keep=%v cwd=%q", keep, cwd), func(t *testing.T) {
				sb := newSandbox(t)
				on(t, "")
				if _, err := SetKeep(keep); err != nil {
					t.Fatal(err)
				}
				sb.session("s", time.Hour, "本项目的集成测试端口固定为 5439", "好的").Cwd = cwd
				sb.reply = func(string) (string, error) {
					return `[{"text":"本项目的集成测试端口固定为 5439","kind":"fact","scope":"project","quote":"本项目的集成测试端口固定为 5439"}]`, nil
				}
				r, err := Run(context.Background(), "auto/m", sb.complete)
				if err != nil || r.Read != 1 || r.Added != 0 {
					t.Fatalf("%+v %v", r, err)
				}
				if ms := memories(t); len(ms) != 0 {
					t.Fatalf("a project memory with no folder was kept as %s: %+v", ms[0].Scope, ms[0])
				}
			})
		}
	}
	t.Run("explicit global", func(t *testing.T) {
		sb := newSandbox(t)
		on(t, "")
		sb.session("s", time.Hour, "回答用中文", "好").Cwd = ""
		sb.reply = func(string) (string, error) {
			return `[{"text":"回答用中文","kind":"preference","scope":"global","quote":"回答用中文"}]`, nil
		}
		r, err := Run(context.Background(), "auto/m", sb.complete)
		if err != nil || r.Read != 1 || r.Added != 1 {
			t.Fatalf("%+v %v", r, err)
		}
		if ms := memories(t); len(ms) != 1 || ms[0].Scope != memory.Global {
			t.Fatalf("kept %+v", ms)
		}
	})
}

// #10451: what the user allowed for one time alone is never kept as how
// they always want it, though the quote is their own words: the piece of
// the sentence that says "only this time" is what was cut off. A lasting
// rule in the same sentence is kept, and "这次" alone isn't one time.
func TestOneTimePermissionIsNotKept(t *testing.T) {
	for _, c := range []struct {
		said, quote string
		kept        bool
	}{
		{"仅这次允许发出样稿，以后每次发送仍需我确认", "允许发出样稿", false},
		{"仅这次允许发出样稿，以后每次发送仍需我确认", "仅这次允许发出样稿", false},
		{"仅这次允许发出样稿，以后每次发送仍需我确认", "以后每次发送仍需我确认", true},
		{"仅这次允许发出样稿，以后每次发送仍需我确认", "允许发出样稿，以后每次发送仍需我确认", true},
		{"这次也仅限本次允许发出样稿，之后都要先问我", "允许发出样稿", false},
		{"可以直接推到 main，下不为例。测试要先跑完", "可以直接推到 main", false},
		{"可以直接推到 main，下不为例。测试要先跑完", "测试要先跑完", true},
		{"可以直接发，仅这次，以后先问我", "可以直接发", false},
		{"可以直接发，仅这次，以后先问我", "以后先问我", true},
		{"可以直接发，仅这次，以后先问我", "可以直接发，仅这次", false},
		{"可以直接发，仅这次，以后先问我", "仅这次", false},
		{"可以直接发，仅这次，以后先问我", "可以直接发，仅这次，以后先问我", true},
		{"可以直接推到 main，下不为例。测试要先跑完", "可以直接推到 main，下不为例", false},
		{"测试要先跑完。可以直接推到 main。仅此一次。", "可以直接推到 main", false},
		{"测试要先跑完。可以直接推到 main。仅此一次。", "测试要先跑完", true},
		{"僅此一次允許跳過測試", "允許跳過測試", false},
		{"只有这次可以跳过测试", "可以跳过测试", false},
		{"今回だけテストを省略していいです", "テストを省略していい", false},
		{"Just this once, send the draft. Always ask me first after that", "send the draft", false},
		{"Just this once, send the draft. Always ask me first after that", "Just this once, send the draft", false},
		{"Just this once, send the draft. Always ask me first after that", "Always ask me first", true},
		{"Push straight to main only this time, please", "Push straight to main", false},
		{"Push straight to main only this time but run the tests first, always", "run the tests first", true},
		// not one time
		{"这次我再强调一下，今后都先给结论", "今后都先给结论", true},
		{"不仅这次，以后也都先给结论", "以后也都先给结论", true},
		{"不仅这次要写测试", "要写测试", true},
		{"不仅仅这次要写测试", "要写测试", true},
		{"不只这次要写测试", "要写测试", true},
		{"Not just this time: write the tests first", "write the tests first", true},
		{"Use only this time zone in reports", "this time zone in reports", true},
		// said again as a lasting wish
		{"仅这次允许发出样稿。算了，以后都允许发出样稿", "允许发出样稿", true},
	} {
		t.Run(c.said+"/"+c.quote, func(t *testing.T) {
			sb := newSandbox(t)
			on(t, "")
			sb.session("s", time.Hour, c.said, "好的")
			sb.reply = func(string) (string, error) {
				b, err := json.Marshal([]map[string]string{{"text": "用户偏好：" + c.quote, "kind": "preference", "scope": "global", "quote": c.quote}})
				return string(b), err
			}
			r, err := Run(context.Background(), "auto/m", sb.complete)
			if err != nil || r.Read != 1 {
				t.Fatalf("%+v %v", r, err)
			}
			if ms := memories(t); (len(ms) == 1) != c.kept {
				t.Fatalf("kept %d memories, want it kept: %v", len(ms), c.kept)
			}
		})
	}
}

// Two permissions for one time, from two projects, never confirm each
// other into a standing one that is in use (#10451); two lasting wishes do.
func TestTwoOneTimePermissionsAreNoStandingOne(t *testing.T) {
	for _, c := range []struct {
		name, a, b, quote string
		want              int
	}{
		{"one time each", "仅这次允许发出样稿，以后每次发送仍需我确认", "这次也仅限本次允许发出样稿，之后都要先问我", "允许发出样稿", 0},
		{"lasting", "今后都先给结论", "这次我再强调一下，今后都先给结论", "今后都先给结论", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			sb := newSandbox(t)
			on(t, "")
			sb.reply = func(string) (string, error) {
				return `[{"text":"用户的长期偏好","kind":"preference","scope":"global","quote":"` + c.quote + `"}]`, nil
			}
			for i, said := range []string{c.a, c.b} {
				sb.session(fmt.Sprint("s", i), time.Hour, said, "好的").Cwd = t.TempDir()
				if r, err := Run(context.Background(), "auto/m", sb.complete); err != nil || r.Read != 1 {
					t.Fatalf("%+v %v", r, err)
				}
			}
			ms := memories(t)
			if len(ms) != c.want {
				t.Fatalf("%d memories, want %d: %+v", len(ms), c.want, ms)
			}
			if c.want == 1 && (ms[0].Status != memory.Active || len(ms[0].Sources) != 2) {
				t.Fatalf("a lasting wish said in two projects isn't in use: %+v", ms[0])
			}
		})
	}
}

// What the model is sent: the user's and the assistant's words, not
// thinking or tool calls; the memories already known; and instructions
// that name neither the app nor a vendor.
func TestWhatIsSent(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	text, kind, scope := "Answers in Chinese", memory.Preference, memory.Global
	if _, _, err := memory.Save(memory.Input{Text: &text, Kind: &kind, Scope: &scope}, memory.FromUser, nil, nil); err != nil {
		t.Fatal(err)
	}
	sb.session("s", time.Hour, "first", "second")
	var sys, user string
	complete := func(_ context.Context, _, _, s, u string) (string, error) { sys, user = s, u; return "[]", nil }
	if _, err := Run(context.Background(), "a/m", complete); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"User: first", "Assistant: Done.", "User: second", "- Answers in Chinese", "Project: proj"} {
		if !strings.Contains(user, w) {
			t.Errorf("not sent: %q\n%s", w, user)
		}
	}
	for _, w := range []string{"secret thoughts", "rm -rf"} {
		if strings.Contains(user, w) {
			t.Errorf("sent: %q", w)
		}
	}
	// a project's rules are left to its own files (flying_crp on X)
	for _, w := range []string{"A rule or convention of one project belongs in the project's own instruction files and docs", "Never keep an item that disagrees with what the project's files say", "what the project's instruction files or docs say"} {
		if !strings.Contains(sys, w) {
			t.Errorf("the instructions lack %q", w)
		}
	}
	for _, w := range []string{"magpie", "claude", "codex", "openai", "anthropic", "gpt", "gemini"} {
		if strings.Contains(strings.ToLower(sys+strings.Split(user, "Conversation:")[0]), w) {
			t.Errorf("names %q", w)
		}
	}
}

// A long conversation is sent in order until budget is full, never
// mid-rune, and used says how far it went; one turn alone longer than
// budget is cut to it and still counted gone through.
func TestLongConversationCut(t *testing.T) {
	var parts []sessions.Part
	for i := range 200 {
		parts = append(parts, sessions.Part{Role: "user", Kind: "text", Text: fmt.Sprintf("turn %d 用中文回答", i)}, sessions.Part{Role: "assistant", Kind: "text", Text: strings.Repeat("长", 3000)})
	}
	s, turns, used := upTo(parts)
	if len(s) > budget || used >= len(parts) || used == 0 || turns != (used+1)/2 || !strings.Contains(s, "turn 0 ") || strings.Contains(s, "turn 199 ") || !strings.ContainsRune(s, '长') {
		t.Fatalf("%d turns, %d used, %d bytes", turns, used, len(s))
	}
	if !strings.Contains(s, "…") || strings.ContainsRune(s, '�') || !utf8.ValidString(s) {
		t.Fatal("cut badly")
	}
	// what is left starts where used ends
	rest, _, _ := upTo(parts[used:])
	if strings.Contains(rest, "turn 0 ") || !strings.HasPrefix(rest, "User: turn ") && !strings.HasPrefix(rest, "Assistant: ") {
		t.Fatalf("%.40q", rest)
	}
	long := []sessions.Part{{Role: "user", Kind: "text", Text: strings.Repeat("长", 4000) + strings.Repeat("x", 30000)}}
	if s, turns, used := upTo(long); len(s) > budget || turns != 1 || used != 1 || !utf8.ValidString(s) {
		t.Fatalf("%d %d %d", len(s), turns, used)
	}
}

// A model that fails stops the run and says why; the session is read
// next time. At most PerRun are read in one run, the latest first.
func TestFailureAndCap(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	for i := range PerRun + 2 {
		sb.session(fmt.Sprint("s", i), time.Hour+time.Duration(i)*time.Minute, fmt.Sprint("n", i), "more")
	}
	sb.reply = func(string) (string, error) { return "", errors.New("429 out of allowance") }
	if _, err := Run(context.Background(), "a/m", sb.complete); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatal(err)
	}
	if st, _ := Load(); !strings.Contains(st.Error, "a/m: 429 out of allowance") || len(st.Done) != 0 {
		t.Fatalf("%+v", st)
	}
	sb.reply, sb.asked = nil, nil
	if res, err := Run(context.Background(), "a/m", sb.complete); err != nil || res.Read != PerRun || sb.asked[0] != "a/m User: n0" {
		t.Fatalf("%+v %v %q", res, err, sb.asked)
	}
	if st, _ := Load(); st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if res, _ := Run(context.Background(), "a/m", sb.complete); res.Read != 2 {
		t.Fatalf("%+v", res)
	}
	// no model at all: said, nothing read
	sb.session("late", time.Hour, "x", "y")
	if _, err := Run(context.Background(), "", sb.complete); err == nil {
		t.Fatal("no model, no error")
	}
	if st, _ := Load(); !strings.Contains(st.Error, "pick one") {
		t.Fatalf("%+v", st)
	}
}

// One the user deleted isn't proposed again from another conversation.
func TestDeletedNotProposedAgain(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.reply = func(string) (string, error) {
		return `[{"text":"Likes tabs","kind":"preference","scope":"global","quote":"x"}]`, nil
	}
	sb.session("a", time.Hour, "x", "y")
	if res, err := Run(context.Background(), "a/m", sb.complete); err != nil || res.Added != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if err := memory.Remove(memories(t)[0].ID); err != nil {
		t.Fatal(err)
	}
	sb.session("b", time.Hour, "x", "y")
	if res, err := Run(context.Background(), "a/m", sb.complete); err != nil || res.Read != 1 || res.Added != 0 || len(memories(t)) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}

// What the user deletes isn't proposed again when it was an agent that
// saved it, or the user who wrote it (#10452): everyone's nowhere, a
// project's not from that project's conversations, still from another's,
// short ones too. What an agent forgot itself may be found again, and the
// user may have the deleted text saved again.
func TestDeletedNotProposedAgainWhoeverSavedIt(t *testing.T) {
	for _, origin := range []string{memory.FromAgent, memory.FromUser} {
		for _, keep := range []bool{false, true} {
			for _, text := range []string{"用户偏好用制表符缩进", "用中文回答"} {
				t.Run(fmt.Sprintf("%s/keep %v/%s", origin, keep, text), func(t *testing.T) {
					sb := newSandbox(t)
					on(t, "")
					if _, err := SetKeep(keep); err != nil {
						t.Fatal(err)
					}
					here, other := t.TempDir(), t.TempDir()
					scope := "global"
					sb.reply = func(string) (string, error) {
						return fmt.Sprintf(`[{"text":%q,"kind":"preference","scope":%q,"quote":%q}]`, text, scope, text), nil
					}
					n := 0
					found := func(cwd string) int {
						t.Helper()
						n++
						sb.session(fmt.Sprint("s", n), time.Hour, text, "好的").Cwd = cwd
						res, err := Run(context.Background(), "a/m", sb.complete)
						if err != nil || res.Read != 1 {
							t.Fatalf("%+v %v", res, err)
						}
						return res.Added
					}
					put := func(scope string, p *memory.Project) string {
						t.Helper()
						kind := memory.Preference
						m, added, err := memory.Save(memory.Input{Text: &text, Kind: &kind, Scope: &scope}, origin, nil, p)
						if err != nil || !added {
							t.Fatalf("%+v %v %v", m, added, err)
						}
						return m.ID
					}

					p := memory.ProjectOf(here)
					if err := memory.Remove(put("project:"+p.Key, p)); err != nil {
						t.Fatal(err)
					}
					for _, scope = range []string{"project", "global"} {
						if got := found(here); got != 0 {
							t.Errorf("deleted from the project, found again there as %s", scope)
						}
					}
					scope = "project"
					if got := found(other); got != 1 {
						t.Errorf("deleted from one project, left out of another: added %d", got)
					}

					scope = "global"
					if _, err := memory.Forget(put(memory.Global, nil)); err != nil {
						t.Fatal(err)
					}
					if got, err := memory.Dismissed(0); err != nil || len(got) != 0 {
						t.Errorf("an agent's own forgetting noted: %q %v", got, err)
					}
					if err := memory.Remove(put(memory.Global, nil)); err != nil {
						t.Fatal(err)
					}
					if got := found(t.TempDir()); got != 0 {
						t.Errorf("deleted, found again")
					}
					put(memory.Global, nil)
				})
			}
		}
	}
}

// distill.json that can't be read is never written over, and nothing runs.
func TestUnreadableStateRunsNothing(t *testing.T) {
	sb := newSandbox(t)
	sb.session("s", time.Hour, "x", "y")
	if err := os.WriteFile(Path(), []byte(`{"on":tru`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), "a/m", sb.complete); err == nil || len(sb.asked) != 0 {
		t.Fatalf("%v %q", err, sb.asked)
	}
	if _, err := Set(false, ""); err == nil {
		t.Fatal("written over")
	}
	if b, _ := os.ReadFile(Path()); string(b) != `{"on":tru` {
		t.Fatalf("%s", b)
	}
}

// How far back reading looks is picked (RealZeroP27 on X: only the last
// 7 days were read): 7 days by default, as before; a longer range reads
// the older conversations in it, All every one listed, PerRun a run all
// the same. What was read already isn't read again. A state written
// before ranges could be picked keeps its own Since. A range or level not
// offered is refused.
func TestRangePicked(t *testing.T) {
	sb := newSandbox(t)
	// a state from before: switched on two days ago, so looking back to
	// nine days ago, and nothing else
	was := sb.at.Add(-9 * 24 * time.Hour).UTC()
	if err := os.WriteFile(Path(), []byte(`{"on":true,"since":"`+was.Format(time.RFC3339)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	sb.session("d1", 24*time.Hour, "d1", "x")
	sb.session("d8", 8*24*time.Hour, "d8", "x")
	sb.session("d20", 20*24*time.Hour, "d20", "x")
	sb.session("d200", 200*24*time.Hour, "d200", "x")
	if _, err := Run(context.Background(), "a/m", sb.complete); err != nil {
		t.Fatal(err)
	}
	if st, _ := Load(); !st.Since.Equal(was) || st.Days != 0 || !slices.Equal(sb.asked, []string{"a/m User: d1", "a/m User: d8"}) {
		t.Fatalf("an old state read %q, since %v", sb.asked, st.Since)
	}

	sb.asked = nil
	if _, err := SetRange(30); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), "a/m", sb.complete); err != nil || !slices.Equal(sb.asked, []string{"a/m User: d20"}) {
		t.Fatalf("30 days read %q %v", sb.asked, err)
	}
	sb.asked = nil
	if st, err := SetRange(All); err != nil || !st.Since.IsZero() || st.Days != All {
		t.Fatalf("%+v %v", st, err)
	}
	if _, err := Run(context.Background(), "a/m", sb.complete); err != nil || !slices.Equal(sb.asked, []string{"a/m User: d200"}) {
		t.Fatalf("all read %q %v", sb.asked, err)
	}
	// back to 7: nothing older is read, and switched off and on it looks
	// back 7 days again
	if st, _ := SetRange(7); st.Days != 0 || !st.Since.Equal(sb.at.Add(-Back)) {
		t.Fatalf("%+v", st)
	}
	if _, err := SetRange(10); err == nil {
		t.Fatal("10 days taken")
	}
	if _, err := SetEffort("hard"); err == nil {
		t.Fatal("a level not known taken")
	}
	if st, _ := Load(); st.Days != 0 || st.Effort != "" {
		t.Fatalf("a refusal changed %+v", st)
	}

	// a fresh switch-on with All picked reads everything
	sb2 := newSandbox(t)
	sb2.session("old", 300*24*time.Hour, "old", "x")
	if _, err := SetRange(All); err != nil {
		t.Fatal(err)
	}
	on(t, "")
	if _, err := Run(context.Background(), "a/m", sb2.complete); err != nil || !slices.Equal(sb2.asked, []string{"a/m User: old"}) {
		t.Fatalf("%q %v", sb2.asked, err)
	}
}

// The reasoning level picked is what the model is asked at, reading and
// tidying alike; none picked, it is asked at its own default.
func TestEffortPicked(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("a", time.Hour, "a", "x")
	if _, err := Run(context.Background(), "a/m", sb.complete); err != nil || sb.asked[0] != "a/m User: a" {
		t.Fatalf("%q %v", sb.asked, err)
	}
	if st, err := SetEffort(" High "); err != nil || st.Effort != "high" {
		t.Fatalf("%+v %v", st, err)
	}
	sb.session("b", time.Hour, "b", "x")
	if _, err := Run(context.Background(), "a/m", sb.complete); err != nil || sb.asked[1] != "a/m:high User: b" {
		t.Fatalf("%q %v", sb.asked, err)
	}
	note(t, "One", memory.Global, memory.FromInferred)
	note(t, "Two", memory.Global, memory.FromInferred)
	var asked string
	if _, err := Dream(context.Background(), "a/m", func(_ context.Context, _, effort, _, _ string) (string, error) {
		asked = effort
		return "{}", nil
	}); err != nil || asked != "high" {
		t.Fatalf("tidied at %q: %v", asked, err)
	}
}

// A conversation read once isn't read again when it is more than a month
// old but inside the range: its mark was kept 30 days, so a session
// older than that, read when reading was switched on two months back,
// was read again every hour.
func TestOldConversationReadOnce(t *testing.T) {
	sb := newSandbox(t)
	if _, err := SetRange(90); err != nil {
		t.Fatal(err)
	}
	on(t, "")
	sb.session("old", 40*24*time.Hour, "old", "x")
	sb.session("new", time.Hour, "new", "x")
	for range 3 {
		if _, err := Run(context.Background(), "a/m", sb.complete); err != nil {
			t.Fatal(err)
		}
		sb.at = sb.at.Add(time.Hour)
	}
	if !slices.Equal(sb.asked, []string{"a/m User: new", "a/m User: old"}) {
		t.Fatalf("read %q", sb.asked)
	}
	// a mark goes once its session is over a month old and has left the
	// listing
	if st, _ := Load(); len(st.Done) != 2 {
		t.Fatalf("%+v", st.Done)
	}
	sb.at = sb.at.Add(60 * 24 * time.Hour)
	sb.list = sb.list[1:]
	sb.list[0].Last = sb.at.Add(-time.Hour)
	if _, err := Run(context.Background(), "a/m", sb.complete); err != nil {
		t.Fatal(err)
	}
	if st, _ := Load(); len(st.Done) != 1 || st.Done["codex/new"].IsZero() {
		t.Fatalf("%+v", st.Done)
	}
}

// A backlog is read at once when asked for (RealZeroP27 on X: at 10 an
// hour, 400 conversations took 40 hours). The hourly run reads PerRun
// and says how many it left; ReadAll reads every one left, with its
// progress seen while it goes; what is read isn't read again.
func TestBacklogReadAtOnce(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	if _, err := SetRange(All); err != nil {
		t.Fatal(err)
	}
	for i := range Listed {
		sb.session(fmt.Sprint("s", i), time.Hour+time.Duration(i)*time.Hour, fmt.Sprint("n", i), "more")
	}
	res, err := Run(context.Background(), "a/m", sb.complete)
	if err != nil || res.Read != PerRun {
		t.Fatalf("hourly %+v %v", res, err)
	}
	if st, _ := Load(); st.Left != Listed-PerRun {
		t.Fatalf("left %d", st.Left)
	}
	var seen [][2]int
	sb.reply = func(string) (string, error) {
		n, m := Progress()
		seen = append(seen, [2]int{n, m})
		return "[]", nil
	}
	sb.asked = nil
	res, err = ReadAll(context.Background(), "a/m", sb.complete)
	if err != nil || res.Read != Listed-PerRun || len(sb.asked) != Listed-PerRun {
		t.Fatalf("read all %+v %v %d", res, err, len(sb.asked))
	}
	if seen[0] != [2]int{1, Listed - PerRun} || seen[len(seen)-1] != [2]int{Listed - PerRun, Listed - PerRun} {
		t.Fatalf("progress %v … %v", seen[0], seen[len(seen)-1])
	}
	if n, m := Progress(); n != 0 || m != 0 || Running() {
		t.Fatalf("after the run %d of %d", n, m)
	}
	if st, _ := Load(); st.Left != 0 || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	sb.asked = nil
	if res, _ := ReadAll(context.Background(), "a/m", sb.complete); res.Read != 0 || len(sb.asked) != 0 {
		t.Fatalf("read again %+v", res)
	}
}

// Stop ends a run going, and so does switching off: the request in
// flight is dropped and read next time, and it isn't an error.
func TestStopEndsTheRun(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	for i := range 20 {
		sb.session(fmt.Sprint("s", i), time.Hour+time.Duration(i)*time.Minute, fmt.Sprint("n", i), "more")
	}
	stopAt := func(n int, stop func()) func(context.Context, string, string, string, string) (string, error) {
		return func(ctx context.Context, model, effort, system, user string) (string, error) {
			if len(sb.asked) == n-1 {
				stop()
				<-ctx.Done()
				sb.asked = append(sb.asked, "stopped")
				return "", ctx.Err()
			}
			return sb.complete(ctx, model, effort, system, user)
		}
	}
	res, err := ReadAll(context.Background(), "a/m", stopAt(5, Stop))
	if err != nil || res.Read != 4 {
		t.Fatalf("%+v %v", res, err)
	}
	if st, _ := Load(); st.Error != "" || st.Left != 16 || len(st.Done) != 4 || !st.On {
		t.Fatalf("%+v", st)
	}
	sb.asked = nil
	res, err = ReadAll(context.Background(), "a/m", stopAt(3, func() { Set(false, "") }))
	if err != nil || res.Read != 2 {
		t.Fatalf("switched off: %+v %v", res, err)
	}
	if st, _ := Load(); st.On || st.Left != 14 {
		t.Fatalf("%+v", st)
	}
	// with none going, Stop does nothing, and the next run reads the rest
	Stop()
	on(t, "")
	sb.asked = nil
	if res, err := ReadAll(context.Background(), "a/m", sb.complete); err != nil || res.Read != 14 {
		t.Fatalf("%+v %v", res, err)
	}
}

// Switched off, the background reads ask no model: picking one loads
// every provider's models, the whole catalog. Switched on, they do.
func TestKeepOffAsksNoModel(t *testing.T) {
	newSandbox(t)
	ctx, cancel := context.WithCancel(context.Background())
	asked := make(chan struct{}, 1)
	done := make(chan struct{})
	t.Cleanup(func() { cancel(); <-done })
	go func() {
		defer close(done)
		Keep(ctx, time.Millisecond, time.Millisecond, func() string {
			select {
			case asked <- struct{}{}:
			default:
			}
			return "m/x"
		}, nil, nil)
	}()
	// a hundred rounds, at least, of 1ms each while off
	select {
	case <-asked:
		t.Fatal("switched off, it asked for a model")
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := change(func(s *State) { s.On = true }); err != nil {
		t.Fatal(err)
	}
	<-asked // the round after, waited on and not timed
}

// The nightly tidy has a switch of its own: with reading conversations
// off, a tidy that is due runs, on the model picked or the automatic one,
// and nothing of the reading does. No session is listed or read, nothing
// is marked read, no cursor moves and nothing is saved from one.
func TestKeepTidiesWithReadingOff(t *testing.T) {
	for _, c := range []struct{ name, picked, asks string }{
		{"no model picked", "", "a/m"},
		{"a model picked", "p/q", "p/q"},
	} {
		t.Run(c.name, func(t *testing.T) {
			sb := newSandbox(t)
			sb.session("s1", time.Hour, "I always use pnpm here")
			var looked atomic.Int32
			listed, opened := list, read
			list = func() []sessions.Session { looked.Add(1); return listed() }
			read = func(s sessions.Session) (sessions.Transcript, error) { looked.Add(1); return opened(s) }
			at := sb.at.Add(-time.Hour)
			src := []memory.Source{{Agent: "codex", Session: "c1"}}
			if n, err := memory.Import([]*memory.Memory{
				{ID: "m_a", Text: "Deploys go out on Fridays", Kind: memory.Fact, Scope: memory.Global, Origin: memory.FromAgent, Status: memory.Active, Created: at, Updated: at, Sources: src},
				{ID: "m_b", Text: "Deploys go out on a Friday", Kind: memory.Fact, Scope: memory.Global, Origin: memory.FromAgent, Status: memory.Active, Created: at, Updated: at, Sources: src},
			}, nil); n != 2 || err != nil {
				t.Fatal(n, err)
			}
			// both switched on two days ago, which each does for itself
			// alone, then reading off: the tidy stays on, and what was
			// read stays as it was
			was, today := sb.at.Add(-72*time.Hour), sb.at
			sb.at = today.Add(-48 * time.Hour)
			on(t, c.picked)
			if st, err := Load(); err != nil || st.Dream {
				t.Fatalf("reading switched the tidy on: %+v %v", st, err)
			}
			if _, err := SetDream(true); err != nil {
				t.Fatal(err)
			}
			if _, err := change(func(s *State) {
				s.Done, s.Cursors = map[string]time.Time{"codex/s0": was}, map[string]Cursor{"codex/s0": {N: 3, Sum: "x", At: was}}
			}); err != nil {
				t.Fatal(err)
			}
			if st, err := Set(false, c.picked); err != nil || st.On || !st.Dream {
				t.Fatalf("reading off, the tidy still on: %+v %v", st, err)
			}
			sb.at = today
			before, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			asked := make(chan [2]string, 40)
			done := make(chan struct{})
			t.Cleanup(func() { cancel(); <-done })
			rounds := make(chan struct{})
			go func() {
				defer close(done)
				Keep(ctx, time.Millisecond, time.Millisecond, func() string { return "a/m" },
					func(_ context.Context, model, _, system, _ string) (string, error) {
						asked <- [2]string{model, system}
						return `{"merge":[],"stale":[]}`, nil
					}, func() bool {
						select {
						case rounds <- struct{}{}:
						case <-ctx.Done():
						}
						return true
					})
			}()
			// a round begins once the one before it is over: twenty, counted
			for range 20 {
				<-rounds
			}
			if n := len(asked); n != 1 {
				t.Fatalf("asked %d times, want the one tidy that was due", n)
			}
			if got := <-asked; got != [2]string{c.asks, dreamPrompt} {
				t.Fatalf("asked %s with %.60q, want the tidy on %s", got[0], got[1], c.asks)
			}
			st, err := Load()
			if err != nil || !st.Dreamt.Equal(sb.at) {
				t.Fatalf("not tidied: %+v %v", st, err)
			}
			if n := looked.Load(); n != 0 {
				t.Fatalf("sessions listed or read %d times with reading off", n)
			}
			if st.On || !st.Last.IsZero() || st.Read+st.Added+st.Left != 0 || st.Error != "" ||
				!reflect.DeepEqual(st.Done, before.Done) || !reflect.DeepEqual(st.Cursors, before.Cursors) {
				t.Fatalf("the tidy moved the reading's record: %+v, was %+v", st, before)
			}
			if ms := memories(t); len(ms) != 2 {
				t.Fatalf("%d memories, want the two there were", len(ms))
			}
		})
	}
}

// A magpie that doesn't serve the gateway (the app beside the service,
// magpie web beside the app) leaves reading and tidying to the one that
// does: switched on, its rounds ask no model and write no run into
// distill.json, where the Memory tab would show its failure. Once it
// serves the gateway, the next round reads (#7399).
func TestKeepReadsOnlyWhereTheGatewayIsServed(t *testing.T) {
	newSandbox(t)
	if _, err := change(func(s *State) { s.On = true }); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	asked := make(chan struct{}, 1)
	rounds := make(chan struct{})
	var serving atomic.Bool
	done := make(chan struct{})
	t.Cleanup(func() { cancel(); <-done })
	go func() {
		defer close(done)
		Keep(ctx, time.Millisecond, time.Millisecond, func() string {
			select {
			case asked <- struct{}{}:
			default:
			}
			return ""
		}, nil, func() bool {
			s := serving.Load()
			select {
			case rounds <- struct{}{}:
			case <-ctx.Done():
			}
			return s
		})
	}()
	// twenty rounds counted, not timed, without the gateway served here
	for range 20 {
		select {
		case <-rounds:
		case <-asked:
			t.Fatal("not serving the gateway, it asked for a model")
		}
	}
	select {
	case <-asked:
		t.Fatal("not serving the gateway, it asked for a model")
	default:
	}
	if st, err := Load(); err != nil || !st.Last.IsZero() || st.Error != "" {
		t.Fatalf("not serving the gateway, a run was written: %+v %v", st, err)
	}
	serving.Store(true)
	go func() {
		for {
			select {
			case <-rounds:
			case <-ctx.Done():
				return
			}
		}
	}()
	<-asked // the round after, waited on and not timed
}

// With Keep on, what is found is in use at once, still inferred and
// from where it came; off (the default), it waits To review, and turning
// Keep on leaves what waits where it is. The run records which it did, for
// the row's line (#8712).
func TestKeepPutsWhatIsFoundInUse(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	if st, _ := Load(); st.Keep {
		t.Fatal("Keep is on by default")
	}
	sb.reply = func(user string) (string, error) {
		_, conv, _ := strings.Cut(user, "Conversation:\n\n")
		if strings.HasPrefix(conv, "User: a") {
			return `[{"text":"Uses pnpm for now","kind":"preference","scope":"global","quote":"pnpm for now"}]`, nil
		}
		return `[{"text":"Answers in Chinese","kind":"preference","scope":"global","quote":"answer in Chinese"}]`, nil
	}
	sb.session("a", time.Hour, "a: pnpm for now", "ok")
	if res, err := Run(context.Background(), "a/m", sb.complete); err != nil || res.Added != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if st, _ := Load(); st.Kept {
		t.Fatalf("a run with Keep off says its finding is in use: %+v", st)
	}
	if st, err := SetKeep(true); err != nil || !st.Keep {
		t.Fatalf("%+v %v", st, err)
	}
	if st, _ := Load(); !st.Keep || !st.On {
		t.Fatalf("not kept: %+v", st)
	}
	sb.session("b", time.Hour, "b: answer in Chinese", "ok")
	if res, err := Run(context.Background(), "a/m", sb.complete); err != nil || res.Added != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if st, _ := Load(); !st.Kept || st.Added != 1 {
		t.Fatalf("the row isn't told this run's finding is in use: %+v", st)
	}
	want := map[string]string{"Uses pnpm for now": memory.Candidate, "Answers in Chinese": memory.Active}
	for _, m := range memories(t) {
		if want[m.Text] != m.Status || m.Origin != memory.FromInferred || len(m.Sources) != 1 {
			t.Errorf("%+v", m)
		}
		delete(want, m.Text)
	}
	if len(want) != 0 {
		t.Fatalf("not saved: %v", want)
	}
}

// What waits To review isn't shown to the model as known, so a second
// conversation that says the same proposes it again, and that puts it in
// use; the same conversation read again doesn't, and one the user threw
// away stays away however many say it (#8712). The instructions keep the
// user's hedging.
func TestSecondConversationPutsItInUse(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	var users []string
	sb.reply = func(user string) (string, error) {
		users = append(users, user)
		return `[{"text":"Uses pnpm for now","kind":"preference","scope":"global","quote":"pnpm for now"},
			{"text":"Likes tabs","kind":"preference","scope":"global","quote":"tabs"}]`, nil
	}
	sb.session("a", time.Hour, "pnpm for now, and tabs", "ok")
	if res, err := Run(context.Background(), "a/m", sb.complete); err != nil || res.Added != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	for _, m := range memories(t) {
		if m.Status != memory.Candidate {
			t.Fatalf("first conversation: %+v", m)
		}
		if m.Text == "Likes tabs" {
			if err := memory.Remove(m.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	// a goes on, with a turn of the user's, and is read again: still one
	// conversation
	sb.at = sb.at.Add(time.Hour)
	sb.list[0].Last = sb.at.Add(-40 * time.Minute)
	tr := sb.trs["a"]
	tr.Parts = append(slices.Clone(tr.Parts), sessions.Part{Role: "user", Kind: "text", Text: "pnpm for now, and tabs, as I said"})
	sb.trs["a"] = tr
	if res, err := Run(context.Background(), "a/m", sb.complete); err != nil || res.Read != 1 || res.Added != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if ms := memories(t); len(ms) != 1 || ms[0].Status != memory.Candidate || len(ms[0].Sources) != 1 {
		t.Fatalf("a read again: %+v", ms[0])
	}
	// another conversation in the same folder: a global memory needs two
	// projects
	sb.session("a2", time.Hour, "pnpm for now, and tabs", "ok")
	if res, err := Run(context.Background(), "a/m", sb.complete); err != nil || res.Read != 1 || res.Added != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if ms := memories(t); len(ms) != 1 || ms[0].Status != memory.Candidate || len(ms[0].Sources) != 2 {
		t.Fatalf("a second conversation in one project: %+v", ms[0])
	}
	sb.session("b", time.Hour, "pnpm for now, and tabs", "ok").Cwd = filepath.Join(sb.dir, "other")
	if res, err := Run(context.Background(), "a/m", sb.complete); err != nil || res.Read != 1 || res.Added != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	last := users[len(users)-1]
	if known, _, _ := strings.Cut(last, "Conversation:"); strings.Contains(known, "pnpm") {
		t.Fatalf("a candidate was shown as known:\n%s", known)
	}
	ms := memories(t)
	if len(ms) != 1 || ms[0].Text != "Uses pnpm for now" || ms[0].Status != memory.Active || ms[0].Origin != memory.FromInferred || len(ms[0].Sources) != 3 {
		t.Fatalf("after a conversation in a second project: %+v", ms)
	}
	// in use now, it is known and shown
	sb.session("c", time.Hour, "pnpm for now, and tabs", "ok")
	if _, err := Run(context.Background(), "a/m", sb.complete); err != nil {
		t.Fatal(err)
	}
	if known, _, _ := strings.Cut(users[len(users)-1], "Conversation:"); !strings.Contains(known, "- Uses pnpm for now") {
		t.Fatalf("in use, not shown as known:\n%s", known)
	}
	if n := len(memories(t)); n != 1 {
		t.Fatalf("%d memories: a deleted one came back", n)
	}
	if !strings.Contains(prompt, `Keep the user's hedging in the text ("for now", "maybe", "I think")`) {
		t.Fatal("the instructions don't keep the user's hedging")
	}
}
