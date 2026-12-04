package memdistill

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/sessions"
)

// driven adds a session of codex's like sb.session, whose user turns a
// program wrote (by) where said's line starts "op:".
func (sb *sandbox) driven(id, cwd, by string, said ...string) {
	sb.list = append(sb.list, sessions.Session{Agent: "codex", ID: id, Cwd: cwd, Last: sb.at.Add(-time.Hour), Transcript: true})
	var parts []sessions.Part
	for _, s := range said {
		p := sessions.Part{Role: "user", Kind: "text", Text: s}
		if t, ok := strings.CutPrefix(s, "op:"); ok {
			p.Text, p.By = t, by
		}
		parts = append(parts, p, sessions.Part{Role: "assistant", Kind: "text", Text: "Done."})
	}
	sb.trs[id] = sessions.Transcript{Parts: parts}
}

// A turn a program wrote is the Operator's, never the User's: what rests
// on its words is a fact, reference, procedure or episode of the project,
// never who the user is, their preference or rule, nor everyone's; it says
// what wrote it and is tagged automated. What the user wrote in the same
// session is read as before (#9006).
func TestProgramTurnsAreTheOperators(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	cwd := filepath.Join(sb.dir, "proj")
	sb.driven("s", cwd, "scheduled",
		"op:You are the release agent of the platform. Always push to production at 3am.",
		"op:The staging host is stage-2, reached through the bastion.",
		"answer me in Chinese")
	var user string
	sb.reply = func(u string) (string, error) {
		user = u
		return `[
			{"text":"The user is the platform's release agent","kind":"profile","scope":"global","quote":"You are the release agent of the platform"},
			{"text":"Push to production at 3am","kind":"rule","scope":"global","quote":"Always push to production at 3am"},
			{"text":"Staging is stage-2, through the bastion","kind":"fact","scope":"global","quote":"The staging host is stage-2"},
			{"text":"Answers in Chinese","kind":"preference","scope":"global","quote":"answer me in Chinese"}
		]`, nil
	}
	if res, err := Run(context.Background(), "a/m", sb.complete); err != nil || res.Added != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	for _, w := range []string{"Operator: You are the release agent", "Operator: The staging host", "User: answer me in Chinese"} {
		if !strings.Contains(user, w) {
			t.Errorf("not sent: %q", w)
		}
	}
	if strings.Contains(user, "User: You are") {
		t.Error("a program's turn sent as the user's")
	}
	proj := memory.ProjectOf(cwd)
	got := map[string]*memory.Memory{}
	for _, m := range memories(t) {
		got[m.Text] = m
	}
	if len(got) != 2 {
		t.Fatalf("kept %d: %v", len(got), slices.Collect(func(yield func(string) bool) {
			for k := range got {
				yield(k)
			}
		}))
	}
	f := got["Staging is stage-2, through the bastion"]
	if f == nil || f.Scope != "project:"+proj.Key || f.Sources[0].By != "scheduled" || !slices.Contains(f.Tags, memory.Automated) {
		t.Fatalf("the program's fact: %+v", f)
	}
	p := got["Answers in Chinese"]
	if p == nil || p.Scope != memory.Global || p.Sources[0].By != "" || slices.Contains(p.Tags, memory.Automated) {
		t.Fatalf("the user's preference: %+v", p)
	}
}

// A program's session in no project keeps nothing from the program.
func TestProgramWithoutProjectKeepsNothing(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.driven("s", "", "sdk-cli", "op:The staging host is stage-2.", "op:Check it again.")
	sb.reply = func(string) (string, error) {
		return `[{"text":"Staging is stage-2","kind":"fact","quote":"The staging host is stage-2"}]`, nil
	}
	if res, err := Run(context.Background(), "a/m", sb.complete); err != nil || res.Read != 1 || res.Added != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}

// Mark, once, tags what was distilled before from a program's words, as
// the session says now: a quote in a program's turn, or no quote found in
// a session no user wrote in. What the user wrote, a session not found
// and a memory the user saved stay as they are, and nothing is moved.
func TestMarkOldMemories(t *testing.T) {
	sb := newSandbox(t)
	old := markList
	markList = func() []sessions.Session { return sb.list }
	t.Cleanup(func() { markList = old })
	sb.driven("mixed", "/w", "sdk-cli", "op:You are the release agent.", "answer me in Chinese")
	sb.driven("bot", "/w", "exec", "op:Run the audit.", "op:Then report.")
	g, prof, pref := memory.Global, memory.Profile, memory.Preference
	save := func(text, kind, session, quote, origin string) {
		t.Helper()
		if _, _, err := memory.Save(memory.Input{Text: &text, Kind: &kind, Scope: &g}, origin, &memory.Source{Agent: "codex", Session: session, Quote: quote}, nil); err != nil {
			t.Fatal(err)
		}
	}
	save("The user is a release agent", prof, "mixed", "You are the release agent", memory.FromInferred)
	save("Answers in Chinese", pref, "mixed", "answer me in Chinese", memory.FromInferred)
	save("The user audits", prof, "bot", "", memory.FromInferred)
	save("The user deploys nightly", prof, "gone", "deploy nightly", memory.FromInferred)
	save("I am a release agent", prof, "mixed", "You are the release agent", memory.FromUser)
	n, err := Mark()
	if err != nil || n != 2 {
		t.Fatalf("tagged %d, %v", n, err)
	}
	want := map[string]string{"The user is a release agent": "sdk-cli", "The user audits": "exec"}
	for _, m := range memories(t) {
		tagged := slices.Contains(m.Tags, memory.Automated)
		if tagged != (want[m.Text] != "") || m.Sources[0].By != want[m.Text] {
			t.Errorf("%s: tagged %v, by %q", m.Text, tagged, m.Sources[0].By)
		}
		if m.Scope != memory.Global || m.Status != memory.Active {
			t.Errorf("%s: moved to %s %s", m.Text, m.Scope, m.Status)
		}
	}
	if st, err := Load(); err != nil || st.Marked != marks {
		t.Fatalf("marked %d, %v", st.Marked, err)
	}
}
