package sessions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// cryingLiu on X (Windows 11, Codex, the sessions MCP server): five ways
// a search or a read with find missed what the session holds.

const sfMeta = `{"type":"session_meta","payload":{"id":"x"}}`

// crlfFile is saidFile with Windows' line ends.
func crlfFile(t *testing.T, dir, agent, id string, last time.Time, lines ...string) saidSession {
	t.Helper()
	path := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\r\n")+"\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return saidOf(t, Session{Agent: agent, ID: id, Path: path, Last: last})
}

func sfCall(name, args string) string {
	return fmt.Sprintf(`{"type":"response_item","payload":{"type":"function_call","name":%q,"arguments":%q,"call_id":"c1"}}`, name, args)
}

func sfOutput(out string) string {
	return fmt.Sprintf(`{"type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":%q}}`, out)
}

// 1. Two words are both in one message, anywhere in it: "alpha 和 beta"
// was found by alpha and by beta, and by "alpha beta" not at all. Words
// in quotes are side by side; words in two messages are no hit.
func TestSearchSaidEveryWordInOneMessage(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	list := []saidSession{
		crlfFile(t, dir, "codex", "x1", now, sfMeta, cxSaid("user", "alpha 和 beta 要一起改")),
		saidFile(t, dir, "codex", "x2", now.Add(-time.Hour), sfMeta, cxSaid("user", "only alpha here"), cxSaid("assistant", "and beta there")),
	}
	x := saidTestIndex(t, func() []saidSession { return list })
	ctx := context.Background()
	for _, q := range []string{"alpha", "alpha beta", "beta alpha", "Alpha   BETA", "alpha 和 beta", `"alpha 和 beta"`, `alpha "和 beta"`} {
		f, err := x.search(ctx, NeedleOf(q), "", 10)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"codex:x1"}
		if q == "alpha" {
			want = []string{"codex:x1", "codex:x2"}
		}
		if got := saidAgents(f); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: found in %v, want %v", q, got, want)
		}
	}
	f, _ := x.search(ctx, NeedleOf("alpha beta"), "", 10)
	if len(f.Hits) != 1 || f.Hits[0].Hit.Match != "alpha 和 beta" {
		t.Fatalf("the match of alpha beta: %+v", f.Hits)
	}
	if f, _ := x.search(ctx, NeedleOf(`"alpha beta"`), "", 10); len(f.Hits) != 0 {
		t.Fatalf(`"alpha beta" in quotes found in %v`, saidAgents(f))
	}
}

// 2 and 5. A tool's call and what it answered are searched too, and a
// domain is found as it was typed: a word only a tool call or its output
// held wasn't in the index at all. Codex's file has Windows' line ends.
func TestSearchSaidFindsToolCallsAndTheirAnswers(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	list := []saidSession{
		crlfFile(t, dir, "codex", "x1", now, sfMeta,
			cxSaid("user", "is the api up?"),
			sfCall("shell", `{"command":["curl","https://api.example.com/v1/ping"]}`),
			sfOutput("Resolved status.example.org to 10.0.0.1\r\nHTTP/1.1 200 OK"),
			cxSaid("assistant", "It is up.")),
		saidFile(t, dir, "claude", "c1", now.Add(-time.Hour), claudeAsked, claudeTool,
			`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"deploy.example.net answered 200"}]},"uuid":"u2"}`,
			claudeSaid),
	}
	x := saidTestIndex(t, func() []saidSession { return list })
	ctx := context.Background()
	for _, c := range []struct{ q, at, kind string }{
		{"api.example.com", "codex:x1", "tool_use"},
		{"https://api.example.com/v1", "codex:x1", "tool_use"},
		{"Status.Example.ORG", "codex:x1", "tool_result"},
		{"example.org 200", "codex:x1", "tool_result"},
		{"deploy.example.net", "claude:c1", "tool_result"},
		{"grep rainbow", "claude:c1", "tool_use"},
	} {
		f, err := x.search(ctx, NeedleOf(c.q), "", 10)
		if err != nil {
			t.Fatal(err)
		}
		if got := saidAgents(f); !reflect.DeepEqual(got, []string{c.at}) || f.Hits[0].Hit.Kind != c.kind {
			t.Errorf("%s: found in %v (%+v), want %s's %s", c.q, got, f.Hits, c.at, c.kind)
		}
	}
	// what was said still comes first: rainbow is in claude's tool call
	// and its reply
	if f, _ := x.search(ctx, NeedleOf("rainbow"), "claude", 10); len(f.Hits) != 1 || f.Hits[0].Hit.Kind != "text" {
		t.Fatalf("rainbow: %+v", f.Hits)
	}
}

// The index made before tool answers were in it is taken away, not kept
// beside the new one.
func TestSaidIndexTakesTheOldOneAway(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"said-v1.db", "said-v1.db-wal", "said-v1.db-shm", "said-v2.db", "said-v2.db-wal", "said-v2.db-shm", "said-v3.db", "said-v3.db-wal", "said-v3.db-shm"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, filepath.Base(SaidPath()))
	x := &saidIndex{where: func() string { return file }, list: func() []saidSession { return nil }, whole: saidTestWhole}
	db, err := x.open()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, f := range []string{"said-v1.db", "said-v1.db-wal", "said-v1.db-shm", "said-v2.db", "said-v2.db-wal", "said-v2.db-shm", "said-v3.db", "said-v3.db-wal", "said-v3.db-shm"} {
		if _, err := os.Stat(filepath.Join(dir, f)); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", f, err)
		}
	}
}

var readHow = TextHow{
	From:  func(_ Session, n int) string { return fmt.Sprintf("from=%d", n) },
	Whole: func(_ Session, n int) string { return fmt.Sprintf("from=%d full", n) },
}

// 3. A read with find shows the words even when the messages before
// them, or the message itself, are more than max_chars: it started a few
// messages before, and cut the read off before it got to them.
func TestReadFindShowsTheWords(t *testing.T) {
	filler := func(n int) string { return strings.Repeat("lorem ipsum ", n/12) }
	var lines []string
	for i := range 10 {
		lines = append(lines, fmt.Sprintf(`{"type":"user","message":{"role":"user","content":"q%d %s"},"uuid":"u%d"}`, i, filler(900), i))
	}
	lines = append(lines,
		`{"type":"user","message":{"role":"user","content":"`+filler(5000)+` so where is the Zanzibar key now? `+filler(1500)+`"},"uuid":"z"}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"in the drawer"}]},"uuid":"a"}`)
	s := claudeFile(t, lines...)

	text, err := SessionText(s, ReadAsk{Find: "zanzibar KEY", MaxChars: 1000}, readHow)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "[10] user:\n…") || !strings.Contains(text, "where is the Zanzibar key now?") || !strings.Contains(text, "from=10 full") {
		t.Fatalf("read at the words:\n%s", text)
	}
	if len(text) > 1000+200 {
		t.Fatalf("%d characters for max_chars 1000:\n%s", len(text), text)
	}
	// the words past the message's first 8000 characters, read whole
	long := strings.Repeat("dolor sit amet ", 700) // 10,500
	s2 := claudeFile(t, `{"type":"user","message":{"role":"user","content":"`+long+` the Zanzibar key `+long+`"},"uuid":"z"}`)
	if text, err := SessionText(s2, ReadAsk{Find: "zanzibar key"}, readHow); err != nil || !strings.Contains(text, "the Zanzibar key") {
		t.Fatalf("past 8000: %v\n%.300s", err, text)
	}

	// and in --json, the found part is among the parts
	tr, err := ReadTranscript(s, ReadAsk{Find: "zanzibar key", MaxChars: 1000})
	if err != nil {
		t.Fatal(err)
	}
	held := false
	for _, p := range tr.Parts {
		held = held || strings.Contains(p.Text, "Zanzibar key")
	}
	if !held || tr.From > 10 || tr.From+len(tr.Parts) <= 10 {
		t.Fatalf("--json from %d, %d parts, holds it %v", tr.From, len(tr.Parts), held)
	}
}

// 3 and 5. Words in a tool's answer past what a read shows of it (its
// first 400 characters) are shown, round them.
func TestReadFindInAToolAnswer(t *testing.T) {
	dir := t.TempDir()
	ss := crlfFile(t, dir, "codex", "x1", time.Now(), sfMeta,
		cxSaid("user", "is the api up?"),
		sfCall("shell", `{"command":["dig","status.example.org"]}`),
		sfOutput(strings.Repeat("; <<>> DiG 9.10.6 <<>> noise\r\n", 100)+"status.example.org. 300 IN A 10.0.0.1\r\n"+strings.Repeat("tail\r\n", 50)),
		cxSaid("assistant", "It resolves."))
	text, err := SessionText(saidTestWhole([]*saidSession{&ss})[0], ReadAsk{Find: "example.org 10.0.0.1", MaxChars: 1000}, readHow)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "[2] tool answered: …") || !strings.Contains(text, "status.example.org. 300 IN A 10.0.0.1") {
		t.Fatalf("read at the tool's answer:\n%s", text)
	}
}

// 3. A find no message holds says so, and how to read from the start,
// where it gave the session's start as if the words were there.
func TestReadFindNotThere(t *testing.T) {
	s := claudeFile(t, claudeAsked, claudeTool, claudeSaid)
	_, err := SessionText(s, ReadAsk{Find: "zanzibar", MaxChars: 1000}, readHow)
	if !errors.Is(err, ErrNotSaid) || !strings.Contains(err.Error(), `"zanzibar"`) || !strings.Contains(err.Error(), "from=0") {
		t.Fatalf("not there: %v", err)
	}
	if _, err := ReadTranscript(s, ReadAsk{Find: "zanzibar"}); !errors.Is(err, ErrNotSaid) {
		t.Fatalf("--json not there: %v", err)
	}
	// from wins over find, as before
	if text, err := SessionText(s, ReadAsk{Find: "zanzibar", FromSet: true}, readHow); err != nil || !strings.Contains(text, "[0] user:") {
		t.Fatalf("from 0: %v\n%s", err, text)
	}
}

// 4. An agent is its id or its name, in any case; one not known says
// which are here.
func TestAgentOf(t *testing.T) {
	was := AgentNames
	t.Cleanup(func() { AgentNames = was })
	AgentNames = func() map[string][]string {
		return map[string][]string{"codex": {"Codex", "Codex"}, "claude": {"Claude Code", "Claude Code"}, "cursor-agent": {"Cursor", "Cursor CLI"}}
	}
	codex := t.TempDir()
	t.Setenv("CODEX_HOME", codex)
	claude := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	for _, d := range []string{filepath.Join(codex, "sessions"), filepath.Join(claude, "projects")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for typed, want := range map[string]string{
		"": "", "codex": "codex", "Codex": "codex", " CODEX ": "codex", "claude": "claude",
		"claude code": "claude", "Claude-Code": "claude", "cursor cli": "cursor-agent",
	} {
		if got, err := AgentOf(typed); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", typed, got, err, want)
		}
	}
	_, err := AgentOf("Codx")
	if !errors.Is(err, ErrUnknownAgent) || !strings.Contains(err.Error(), "claude (Claude Code), codex") {
		t.Fatalf("unknown: %v", err)
	}
}

// 4. At the most a search gives, the reply says to narrow it, never to
// ask for more; a search out of time says the same.
func TestSaidTextAtTheMost(t *testing.T) {
	how := TextHow{More: "ask for a higher limit (up to 50)", Most: 50, Narrow: "an agent, days, or more words"}
	hits := make([]SaidHit, 50)
	for i := range hits {
		hits[i] = SaidHit{Session: Session{Agent: "codex", ID: fmt.Sprint(i)}, Hit: Hit{Match: "x"}}
	}
	text := SaidText(SaidFound{Hits: hits, Cut: true}, "x", how)
	if strings.Contains(text, "higher limit") || !strings.Contains(text, "50 is the most one search gives. Narrow it: an agent, days, or more words.") {
		t.Fatalf("at 50:\n%s", text[strings.LastIndex(text, "\n"):])
	}
	text = SaidText(SaidFound{Hits: hits[:10], Cut: true}, "x", how)
	if !strings.Contains(text, "ask for a higher limit (up to 50), or narrow it") {
		t.Fatalf("at 10:\n%s", text[strings.LastIndex(text, "\n"):])
	}
	text = SaidText(SaidFound{Hits: hits[:3], Cut: true, Slow: true}, "x", how)
	if strings.Contains(text, "higher limit") || !strings.Contains(text, "Narrow it") {
		t.Fatalf("out of time:\n%s", text[strings.LastIndex(text, "\n"):])
	}
}

// 2. A domain written URL-escaped (lucgry on Discord: a redacted example
// held %2Fapi.example.com) is found by the domain as it is typed, in the
// index, the hit and a read with find.
func TestSearchFindsWordsInsideURLEscapes(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	list := []saidSession{
		saidFile(t, dir, "claude", "c1", now,
			`{"type":"user","message":{"role":"user","content":"the callback is https%3A%2F%2Fapi.example.com%2Fv1%2Flogin, redacted"},"uuid":"u1"}`,
			`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"ok"}]},"uuid":"a1"}`),
		crlfFile(t, dir, "codex", "x1", now.Add(-time.Hour), sfMeta, cxSaid("user", "see %2Fapi.example.com%2Fdocs")),
		crlfFile(t, dir, "codex", "x2", now.Add(-2*time.Hour), sfMeta,
			sfCall("shell", `{"command":["curl","-s","https://h.test/?u=https%3A%2F%2Fstatus.example.org%2Fping"]}`)),
	}
	x := saidTestIndex(t, func() []saidSession { return list })
	ctx := context.Background()
	for q, want := range map[string][]string{
		"api.example.com":          {"claude:c1", "codex:x1"},
		"api.example.com/v1/login": {"claude:c1"},
		"example.com docs":         {"codex:x1"},
		"status.example.org/ping":  {"codex:x2"},
	} {
		f, err := x.search(ctx, NeedleOf(q), "", 10)
		if err != nil {
			t.Fatal(err)
		}
		if got := saidAgents(f); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: found in %v, want %v", q, got, want)
			continue
		}
		if q == "api.example.com/v1/login" && f.Hits[0].Hit.Match != q {
			t.Errorf("%s: hit %+v", q, f.Hits[0].Hit)
		}
	}
	// a read cut round the words, in a message longer than it has room for
	long := saidFile(t, dir, "claude", "c2", now,
		`{"type":"user","message":{"role":"user","content":"`+strings.Repeat("lorem ipsum ", 400)+`the callback is https%3A%2F%2Fapi.example.com%2Fv1%2Flogin `+strings.Repeat("dolor sit ", 400)+`"},"uuid":"u1"}`)
	text, err := SessionText(saidTestWhole([]*saidSession{&long})[0], ReadAsk{Find: "api.example.com/v1/login", MaxChars: 1000}, readHow)
	if err != nil || !strings.Contains(text, "callback is https://api.example.com/v1/login") {
		t.Fatalf("read at the escaped words: %v\n%s", err, text)
	}

	// an escape that makes no character is left as it is
	if got, escaped := urlUnescaped("100%25 of %ZZ and %e4%bd%a0%"); !escaped || got != "100% of %ZZ and 你%" {
		t.Errorf("unescaped %q %v", got, escaped)
	}
	if _, escaped := urlUnescaped("50% off, %C3"); escaped {
		t.Error("nothing to undo, said undone")
	}
	// a file is looked at for a word's pieces a URL may part
	if got := rawWords(NeedleOf("api.example.com/v1?x=1")); !reflect.DeepEqual(got, []string{"api.example.com", "v1", "x", "1"}) {
		t.Errorf("raw words %q", got)
	}
}
