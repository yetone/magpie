package gateway

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/yetone/magpie/internal/wslrun"
	"golang.org/x/text/unicode/norm"
)

// wordsDir is a folder with a few made-up files.
func wordsDir(t *testing.T, more ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range append([]string{"notes.txt", "my notes.txt", "src/main.go", "src/été.txt", ".env"}, more...) {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("made up"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// asWritten checks that w leaves s byte for byte.
func asWritten(t *testing.T, w *callerWords, s string) {
	t.Helper()
	if got := w.text(s); got != s {
		t.Errorf("%q became %q", s, got)
	}
	parts := []map[string]any{{"type": "text", "text": s}}
	if got := w.content(parts); !reflect.DeepEqual(got, parts) {
		t.Errorf("%q became %v", s, got)
	}
}

// Code and prose that name nothing of the folder stay byte for byte.
func TestCallerWordsStayAsWritten(t *testing.T) {
	w := newCallerWords(wordsDir(t), false, true)
	if runtime.GOOS != "windows" { // where these can be paths
		asWritten(t, w, `NSLog(@"hello, %@\n", @"Loading..."); s = @"\n"; thanks @someone...`)
		asWritten(t, w, "git show @{u}..HEAD")
		asWritten(t, w, "@media(min-width:1px){.a{b:url(../c.png)}"+strings.Repeat("a{b:c}", 9000)+"}")
		asWritten(t, w, "@...")
	}
	for _, s := range []string{
		"no sign at all",
		"npm i @types/node @scope/pkg@1.2.3",
		"npm i @scope/pkg",
		"write to someone@example.com, or (ops@example.com)",
		"@Component({selector: 'app'})\n@Injectable()\nclass A {}",
		"@SuppressWarnings(\"unchecked\")\n@app.route(\"/users/<int:id>\", methods=[\"GET\"])\ndef users(id): ...",
		"import { Button } from \"@/components/ui/button\"",
		"@media (max-width: 420px) { }",
		"@media(min-width:1px){.a{b:url(c.png)}" + strings.Repeat("a{b:c}", 9000) + "}",
		"git@github.com:yetone/magpie.git",
		"thanks @someone, and @someone-else! @…",
		"@", "a @ b", "@@", "@@types/node", "@ notes.txt", "x@notes.txt", "'@notes.txt'",
		"npx @agent-infra/mcp-server-browser, and @agent-client-protocol/sdk", "@agents", "@agent", "@agent-", "@agent-/x", "@agent_x and @reagent-x", "x@agent-Plan",
		`@"Plan"`, `@"Plan(agent)"`, `@"Plan (agent) "`,
		"@.", "@()", "@source/main.go", "@notes.txt2", "@notes", "@src-utils/x", "@src/gone.txt", "@src2/#L1",
		`NSString *s = @"text";`, `x = @"";`, `c = @"#ff0000";`,
		"s = @\"on two\nlines\"", `s = @"a \"quoted\" word"`, `s = @"notes.txt2"`, `s = @"src/gone.txt"`, `s = @"my"`,
		"@Override\npublic String toString() { return name; }",
		// languages, whose joiners, fillers and marks are the caller's
		"谢谢 @小明，请看这里。", "@철수 한글\u3164과 채움", "@someone ❤\ufe0f 👩\u200d💻 ok", "@علی می\u200cخواهم این را", "شكرًا @محمد، السلام عليكم",
		"@राम को नमस्ते", "ขอบคุณที่ @สมชาย", "@Zoe\u0308 a\u0300 la carte",
	} {
		asWritten(t, w, s)
	}
}

// The same names, once the folder has them.
func TestCallerWordsOfTheFolder(t *testing.T) {
	names := []string{"types/node", "Component", "scope/pkg", "text", "Loading...", "#ff0000", "on two\nlines", "someone"}
	if runtime.GOOS == "windows" {
		names = names[:4]
	}
	bare, there := newCallerWords(wordsDir(t), false, true), newCallerWords(wordsDir(t, names...), false, true)
	for s, want := range map[string]string{
		"npm i @types/node":             "npm i @ types/node",
		"npm i @types/node@1.2.3":       "npm i @types/node@1.2.3", // another name
		"npm i @scope/pkg, then":        "npm i @ scope/pkg, then",
		"@Component({selector: 'app'})": "@Component({selector: 'app'})",
		"@Component\nclass A {}":        "@ Component\nclass A {}",
		"write to a@text":               "write to a@text",
		`NSString *s = @"text";`:        `NSString *s = @ "text";`,
		`@"Loading..."`:                 `@ "Loading..."`,
		`c = @"#ff0000";`:               `c = @ "#ff0000";`,
		"s = @\"on two\nlines\"":        "s = @ \"on two\nlines\"",
		"thanks @someone, and":          "thanks @ someone, and",
	} {
		if runtime.GOOS != "windows" || !strings.Contains(s, "..") { // a path out of the folder there
			asWritten(t, bare, s)
		}
		if !slices.ContainsFunc(names, func(name string) bool { return strings.Contains(s, name) }) {
			continue // it can't be a name there
		}
		if got := there.text(s); got != want {
			t.Errorf("%q became %q, want %q", s, got, want)
		}
	}
}

func TestCallerWordsAreText(t *testing.T) {
	dir := wordsDir(t)
	w := newCallerWords(dir, false, true)
	abs := filepath.ToSlash(filepath.Join(dir, "notes.txt"))
	for _, name := range []string{
		"notes.txt", "notes.txt.", "notes.txt,", "notes.txt#L1-2", "notes.txt#a/b", "notes.txt:12", "notes.txt:12:5,", "notes.txt(12)", "./notes.txt",
		"src", "src/", "src//main.go", "src/./main.go", "src/main.go", ".env", "../x", "src/../notes.txt", "..", "..#L1", "src/..#L1", ".#L1", "./",
		"src/#L1", "src/,", "src/main.go是什么", "src/,是", "notes.txt。", "src/e\u0301te\u0301.txt", "src/ÉTÉ.txt", "\uff4eotes.txt",
		"my", `my\`, "MY", // a name with a space in it, cut short
		`"my notes.txt"`, `"my notes.txt#L3"`, `"my notes.txt #L3"`, `"  notes.txt"`, `"."`, `"/"`, `"~/"`, `"src/"`, `" "`, "\"\n\"", `" #L1"`,
		`"/gone\"b"`, `"gone`, // one that nothing ends may be anything
		abs, `"` + abs + `"`, "/" + abs, "/", "~/x", "~/", "~", "~someone/x", "file://" + abs, `"a/../../b"`,
		// characters that may be taken out on the way
		"\u2060notes.txt", "no\u200btes.txt", "\u200e" + abs, "\x0b" + abs, "\ufeffnotes.txt", "\x1b\"my notes.txt\"", "notes.txt\ufeffand",
		"\u0301notes.txt", "\ue000notes.txt", "\u0378notes.txt", "\u3164notes.txt", "\u2800notes.txt", "\ufffdnotes.txt", "no\ue000tes.txt", "note\u0301s.txt", "\u0301" + abs, "\"\ue000notes.txt\"",
		".\u200b./x", "src/.\u2060./gone.txt", "src/\u200b./main.go", "src/\u200b/main.go", "no\vtes.txt\ufeffand", "\"no\u200btes.txt\"", "notes\ufe0f.txt",
	} {
		for _, before := range []string{"", "read ", "line\n", "see\t", "看这里。", "x\u2060", "x\ue000", "看\u0378"} {
			s := before + "@" + name + " please"
			want := before + "@ " + name + " please"
			if got := w.text(s); got != want {
				t.Errorf("%q became %q, want %q", s, got, want)
			}
		}
	}
	for s, want := range map[string]string{
		// one after another: the second begins a word once the first is parted from it
		"@@/x":                      "@@/x",
		"@\u2060@/x":                "@\u2060@ /x",
		"@../@@/x":                  "@ ../@@/x",
		`@"src" @"text" @"~/x"`:     `@ "src" @"text" @ "~/x"`,
		`@"text @/gone and @src/x"`: `@"text @ /gone and @src/x"`,
		"@src。@/x":                  "@ src。@ /x", // the space put in ends the first one's word
	} {
		if got := w.text(s); got != want {
			t.Errorf("%q became %q, want %q", s, got, want)
		}
	}
	// in a folder with every name
	if got := newCallerWords(filepath.Join(dir, "gone"), false, true).text("@a@b @@/x @@@b"); got != "@ a@b @ @ /x @ @ @ b" {
		t.Errorf("one after another: %q", got)
	}
	// another agent, or an older Claude Code, may end a quoted word elsewhere
	if got := newCallerWords(dir, false, false).text(`s = @"text", @types/node`); got != `s = @ "text", @types/node` {
		t.Errorf("a quoted word of unknown end: %q", got)
	}
}

// A message is judged as it is read, its characters composed: one written
// as another that is composed to it counts as that. Two that only look
// alike are two.
func TestCallerWordsAsComposed(t *testing.T) {
	dir := wordsDir(t)
	windows, w, print := newCallerWords(dir, true, true), newCallerWords(dir, false, true), newCallerWords(dir, false, true)
	print.print = true
	for r := rune(0x80); r <= unicode.MaxRune; r++ {
		s := string(r)
		if c := norm.NFC.String(s); c != s {
			for _, shape := range []string{"@%s", "@%s:/x", `@%s:\x`, "@agent-%s", "@agent-%s/x", "%s@/x", "/%s", "%s/x"} {
				as, is := strings.Replace(shape, "%s", s, 1), strings.Replace(shape, "%s", c, 1)
				for _, w := range []*callerWords{w, windows, print} {
					if w.text(is) != is && w.text(as) == as {
						t.Errorf("%q stays as written, and is read as %q", as, is)
					}
				}
			}
		}
		if k := norm.NFKC.String(s); strings.ContainsAny(k, "@/") {
			for _, shape := range []string{"%snotes.txt", "%sx"} {
				asWritten(t, w, strings.Replace(shape, "%s", s, 1))
				asWritten(t, print, strings.Replace(shape, "%s", s, 1))
			}
		}
	}
}

// What isn't seen by itself counts as one that may be gone when a message
// is read, by its kind and not by a list. A letter or a symbol that shows as
// nothing or as a blank is one of them, so both halves of the rule are held.
func TestUnshown(t *testing.T) {
	for what, rs := range map[string][]rune{
		"a mark":        {0x0301, 0x0488, 0x093e, 0x20e3, 0x3099, 0xfe0f},
		"a control":     {0, 0x0b, 0x1b, 0x7f, 0x9b},
		"a format":      {0x00ad, 0x061c, 0x200b, 0x200d, 0x202e, 0x2060, 0xfeff, 0xe0041},
		"private use":   {0xe000, 0xf0000, 0x10fffd},
		"no character":  {0x0378, 0x2065, 0xffff, 0xe0fff},
		"blank letters": {0x115f, 0x1160, 0x3164, 0xffa0, 0x13441, 0x13442},
		"blank symbols": {0x2800, 0xfffc, 0xfffd, 0x1d159},
	} {
		for _, r := range rs {
			if !unshown(r) {
				t.Errorf("%s: %U counts as seen", what, r)
			}
		}
	}
	for what, rs := range map[string][]rune{
		"letters":     []rune("aZéßжשعकกあ가漢ー"),
		"digits":      []rune("07٣Ⅷ"),
		"punctuation": []rune("!-_/.\"'#@。、？！…“”"),
		"symbols":     []rune("$+<~^`€∑→▪😀"),
		"spaces":      []rune(" \t\r\n\u00a0\u2003\u2028\u202f\u3000"),
	} {
		for _, r := range rs {
			if unshown(r) {
				t.Errorf("%s: %U counts as unseen", what, r)
			}
		}
	}
	// broken text is read as the character for it
	for _, s := range []string{"\xff", "\xed\xa0\x80"} {
		for _, r := range s {
			if !unshown(r) {
				t.Errorf("%q counts as seen", s)
			}
		}
	}
}

// A word that names an agent is text too, by the words in both modes: -p's
// rule covers none, and leaves the rest of a message as it is.
func TestCallerWordsAskForNoAgent(t *testing.T) {
	dir := wordsDir(t)
	w, ruled := newCallerWords(dir, false, true), newCallerWords(dir, false, true)
	ruled.ruled = true
	for _, name := range []string{
		"agent-Plan", "agent-Plan.", "agent-Plan,", "agent-general-purpose", "agent-of-mine", "agent-a:b.c@d", "agent-Plan是", "agent-Plan/x", "agent-general-purpose/",
		`"Plan (agent)"`, `"general-purpose (agent)"`, `"one of mine (agent)"`, `"agent-Plan (agent)"`,
		"\u200bagent-Plan", "ag\u200bent-Plan", "\u0301agent-Plan", "agent-\ue000Plan", "agent-\u2060Plan/x", "\"Plan (ag\u200bent)\"", "agent-" + strings.Repeat("a", 2*asksMax) + "/x",
	} {
		for _, before := range []string{"", "ask ", "line\n", "see\t", "看这里。", "x\u2060"} {
			s := before + "@" + name + " please"
			want := before + "@ " + name + " please"
			for _, w := range []*callerWords{w, ruled} {
				if got := w.text(s); got != want {
					t.Errorf("ruled %v: %q became %q, want %q", w.ruled, s, got, want)
				}
			}
		}
	}
	for _, s := range []string{
		"npx @agent-infra/mcp-server-browser, @types/node and a@b.example", "x@agent-Plan", "@agents and @agent-",
		"see @notes.txt, @" + filepath.Join(dir, "notes.txt") + `, @"my notes.txt" and @"gone`, `@"Plan"`, "@ agent-Plan",
	} {
		asWritten(t, ruled, s)
	}
	parts := []map[string]any{{"type": "text", "text": "ask @agent-"}, {"type": "text", "text": "Plan, @notes.txt"}}
	if got := ruled.content(parts); got[0]["text"] != "ask @ agent-" || got[1]["text"] != "Plan, @notes.txt" {
		t.Errorf("over two parts: %v", got)
	}
	// which agents there are isn't known: a scope may be one's name
	if got := newCallerWords(dir, false, false).text("@agent-infra/x, @agents"); got != "@ agent-infra/x, @agents" {
		t.Errorf("of another agent: %q", got)
	}
}

// What a path becomes says nothing of what is there.
func TestCallerWordsTellNothing(t *testing.T) {
	dir := wordsDir(t)
	abs := filepath.ToSlash(dir) + "/"
	base := filepath.Base(dir)
	for _, w := range []*callerWords{newCallerWords(dir, false, true), newCallerWords(dir, false, false), newCallerWords(dir, true, false)} {
		for _, name := range []string{
			abs + "%", "/" + abs + "%", "/%", "~/%", "~%", "./%", "../%", "../" + base + "/%", "src/../%", "/%/b", "./%/b",
			`C:\%`, `C:/%`, `\\host\%`, abs + "%#L1-2", abs + "%:12", `"` + abs + `%"`, `"C:\%"`, `"%`, `"./%"`, `"../` + base + `/%"`, `"src/../%"`, `" /%"`,
		} {
			for _, f := range []string{"notes.txt", "gone.txt"} {
				s := "see @" + strings.ReplaceAll(name, "%", f) + " now"
				if got, want := w.text(s), strings.Replace(s, "@", "@ ", 1); got != want {
					t.Errorf("%q became %q, want %q", s, got, want)
				}
			}
		}
	}
}

// A name whose look fails, or that is behind a link, isn't said to be
// missing: it is text as one that is there.
func TestCallerWordsCantTell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a right there, and a folder can't be shut so")
	}
	dir, away := wordsDir(t, "shut/in.txt", "seen/in.txt"), wordsDir(t)
	if err := os.Symlink(away, filepath.Join(dir, "away")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(away, "gone"), filepath.Join(dir, "dead")); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() != 0 {
		for p, mode := range map[string]os.FileMode{"shut": 0, "seen": 0o100} {
			p = filepath.Join(dir, p)
			if err := os.Chmod(p, mode); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(p, 0o700) })
		}
	}
	w := newCallerWords(dir, false, true)
	for _, name := range []string{
		"away", "away/notes.txt", "away/gone.txt", "dead", "dead/x", "notes.txt/x",
		"shut/in.txt", "shut/gone.txt", "seen/in.txt", "seen/gone.txt", `"away/gone.txt"`, `"shut/gone.txt"`,
	} {
		if os.Getuid() == 0 && strings.HasPrefix(strings.Trim(name, `"`), "s") {
			continue
		}
		if got, want := w.text("see @"+name+" now"), "see @ "+name+" now"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	// the folder itself through a link
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(away, link); err != nil {
		t.Fatal(err)
	}
	if got := newCallerWords(link, false, true).text("@notes.txt @gone.txt"); got != "@ notes.txt @gone.txt" {
		t.Errorf("in a linked folder: %q", got)
	}
}

// Another case is the same name where the disk takes it for one.
func TestCallerWordsCase(t *testing.T) {
	dir := wordsDir(t)
	want := "@ Notes.TXT"
	if _, err := os.Lstat(filepath.Join(dir, "NOTES.txt")); err != nil {
		want = "@Notes.TXT"
	}
	if got := newCallerWords(dir, false, true).text("@Notes.TXT"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Past what is read for one message, every word gets the space, and a
// message made to take long doesn't.
func TestCallerWordsLimit(t *testing.T) {
	w := newCallerWords(wordsDir(t), false, true)
	var b strings.Builder
	for i := range callerWordsRead/wordLook + 10 {
		fmt.Fprintf(&b, "@n%d ", i)
	}
	if got := w.text(b.String()); got != strings.ReplaceAll(b.String(), "@", "@ ") {
		t.Errorf("the first %q, the last %q", got[:20], got[len(got)-20:])
	}
	// past the limit nothing more is read: with this one it was minutes
	run := strings.Repeat("@", 200000)
	if got := w.text(b.String() + run + "n"); !strings.HasSuffix(got, strings.ReplaceAll(run, "@", "@ ")+"n") {
		t.Errorf("a run of them ends %q", got[len(got)-20:])
	}
	if got := w.text("@n0 @notes.txt"); got != "@n0 @ notes.txt" {
		t.Errorf("the next message: %q", got)
	}
	long := strings.Repeat("a\ufeff", 200)
	if got := w.text("@" + long); got != "@ "+long {
		t.Error("a word that may be read in more ways than are looked up is as written")
	}
}

// Texts of one message are read together too, and the message given is
// left as it was.
func TestCallerWordsOverParts(t *testing.T) {
	w := newCallerWords(wordsDir(t), false, true)
	mark := map[string]any{"type": "ephemeral"}
	parts := []map[string]any{
		{"type": "text", "text": "look at @no", "cache_control": mark},
		{"type": "image", "source": "x"},
		{"type": "text", "text": "tes.txt and @"},
		{"type": "text", "text": "src/main.go"},
	}
	before, _ := json.Marshal(parts)
	got := w.content(parts)
	want := []map[string]any{
		{"type": "text", "text": "look at @ no", "cache_control": mark},
		{"type": "image", "source": "x"},
		{"type": "text", "text": "tes.txt and @ "},
		{"type": "text", "text": "src/main.go"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
	if after, _ := json.Marshal(parts); string(after) != string(before) {
		t.Errorf("the message itself was changed: %s", after)
	}
	if got := (*callerWords)(nil).content(parts); !reflect.DeepEqual(got, parts) {
		t.Errorf("without callerWords: %v", got)
	}
}

// What a request says in broken text is written so too: what is read is what
// the JSON says, the character for it where it says none.
func TestCallerWordsBrokenText(t *testing.T) {
	w := newCallerWords(wordsDir(t), false, true)
	for _, raw := range []string{`"see @\ud800notes.txt"`, `"see \udfff@notes.txt"`, "\"see @\xffnotes.txt\"", "\"see @no\xc3tes.txt\"", `"see @\u0000notes.txt"`} {
		var s string
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			t.Fatal(err)
		}
		if got, want := w.text(s), strings.Replace(s, "@", "@ ", 1); got != want {
			t.Errorf("%q became %q, want %q", s, got, want)
		}
	}
	for s, want := range map[string]string{
		"see\r@notes.txt\rnow": "see\r@ notes.txt\rnow",
		"see @\rnotes.txt":     "see @\rnotes.txt", // a line break
		"@\ue000@notes.txt":    "@\ue000@ notes.txt",
	} {
		if got := w.text(s); got != want {
			t.Errorf("%q became %q, want %q", s, got, want)
		}
	}
	parts := []map[string]any{{"type": "text", "text": "see @\ue000"}, {"type": "text", "text": "notes.txt, and x\ue000"}, {"type": "text", "text": "@notes.txt"}}
	want := []map[string]any{{"type": "text", "text": "see @ \ue000"}, {"type": "text", "text": "notes.txt, and x\ue000"}, {"type": "text", "text": "@ notes.txt"}}
	if got := w.content(parts); !reflect.DeepEqual(got, want) {
		t.Errorf("over parts: %q", got)
	}
}

// In -p a text that begins with a slash has one space before it, each text
// of a message alike and whatever follows the slash; every other text, and
// every one of the interactive mode's, is as the caller wrote it.
func TestCallerWordsSlashFirst(t *testing.T) {
	print, ruled, tui := newCallerWords(wordsDir(t), false, false), newCallerWords(wordsDir(t), false, true), newCallerWords(wordsDir(t), false, true)
	print.print, ruled.print, ruled.ruled = true, true, true
	for s, changed := range map[string]bool{
		"/": true, "/x": true, "/x y z": true, "/a-b:c": true, "//": true, "// a note": true, "/\n": true,
		"/etc/hosts is what?": true, "/x\nand more": true, "/字": true, "/x a@b.example": true,
		"": false, " /x": false, "\n/x": false, "\t/x": false, "\u00a0/x": false, "\u3000/x": false,
		"\u0085/x": true, "\u200b/x": true, "\ufeff/x": true, " \u200b/x": false, "\ufeff\n \u3000/x": false,
		"see /x": false, "a/b": false, "\\x": false, "!x": false, "# x": false, "&x": false, "say\n/x": false,
	} {
		want := s
		if changed {
			want = " " + s
		}
		if got := print.text(s); got != want {
			t.Errorf("%q became %q, want %q", s, got, want)
		}
		if got := ruled.text(s); got != want {
			t.Errorf("with the rule %q became %q, want %q", s, got, want)
		}
		wantQueued := s
		if strings.HasPrefix(strings.TrimLeft(s, "\n\t \u00a0\u3000\ufeff\u0085\u200b"), "/") {
			wantQueued = "[user message]\n" + s
		}
		if got := print.queued(s); got != wantQueued {
			t.Errorf("queued, %q became %q, want %q", s, got, wantQueued)
		}
		if got := tui.queued(s); got != s {
			t.Errorf("queued in the interactive mode, %q became %q", s, got)
		}
		if got := print.text(want); got != want {
			t.Errorf("%q became %q when told again", want, got)
		}
		if got := tui.text(s); got != s {
			t.Errorf("in the interactive mode %q became %q", s, got)
		}
	}

	mark := map[string]any{"type": "ephemeral"}
	parts := []map[string]any{
		{"type": "text", "text": "/x", "cache_control": mark},
		{"type": "image", "source": "/x"},
		{"type": "text", "text": "and"},
		{"type": "text", "text": "/y @agent-Plan"},
	}
	before, _ := json.Marshal(parts)
	want := []map[string]any{
		{"type": "text", "text": " /x", "cache_control": mark},
		{"type": "image", "source": "/x"},
		{"type": "text", "text": "and"},
		{"type": "text", "text": " /y @ agent-Plan"},
	}
	if got := ruled.content(parts); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
	if after, _ := json.Marshal(parts); string(after) != string(before) {
		t.Errorf("the message itself was changed: %s", after)
	}
}

// A folder that can't be looked in is taken to have every name.
func TestCallerWordsFolderUnknown(t *testing.T) {
	w := newCallerWords(filepath.Join(t.TempDir(), "gone"), true, true)
	for s, want := range map[string]string{
		"see @a/b.txt":   "see @ a/b.txt",
		"see @/etc":      "see @ /etc",
		`see @C:\a.txt`:  `see @ C:\a.txt`,
		"to a@b.example": "to a@b.example",
	} {
		if got := w.text(s); got != want {
			t.Errorf("%q became %q, want %q", s, got, want)
		}
	}
}

// The rule goes in -p's settings beside what they had, and only with a
// Claude Code it was measured on.
func TestTextOnlyRule(t *testing.T) {
	args := claudeCLIArgs("m", `{}`, "", false, false)
	was := slices.Clone(args)
	got := textOnlyArgs(args)
	if !slices.Equal(args, was) {
		t.Error("the args given were changed")
	}
	i := slices.Index(got, "--settings") + 1
	var before, after map[string]any
	if json.Unmarshal([]byte(was[i]), &before) != nil || json.Unmarshal([]byte(got[i]), &after) != nil {
		t.Fatal(got[i])
	}
	if d, _ := json.Marshal(after["permissions"]); string(d) != `{"deny":["`+textOnlyRule+`"]}` {
		t.Errorf("permissions: %s", d)
	}
	delete(after, "permissions")
	if !reflect.DeepEqual(before, after) {
		t.Errorf("settings %v became %v", before, after)
	}
	got[i] = was[i]
	if !slices.Equal(got, was) {
		t.Errorf("args %v became %v", was, got)
	}

	old := claudeCodeVersion
	t.Cleanup(func() { claudeCodeVersion = old })
	for v, want := range map[string]bool{"": false, "2.1.38": false, "2.1.290": false, textRuleFrom: true, "2.1.356": true, "2.2.0": true} {
		claudeCodeVersion = func(string) string { return v }
		if got := (claudeCLI{path: "claude"}).hasTextRule(); got != want {
			t.Errorf("%q: %v", v, got)
		}
		if (claudeCLI{path: "claude", wsl: &wslrun.Tool{}}).hasTextRule() {
			t.Errorf("%q in WSL: its version isn't known", v)
		}
	}
	if slices.Contains(claudeUsageArgs(), wordsOnlyFlag) {
		t.Error("magpie's own read of the usage is a command, and is started without them")
	}
	if strings.Contains(claudeRunSettings, "permissions") {
		t.Error("the interactive mode is started with these settings: its images are pasted as files")
	}
	for _, set := range []string{claudeRunSettings, claudeFastRunSettings} {
		if !strings.Contains(set, `"workflowKeywordTriggerEnabled":false`) {
			t.Errorf("%s: a word of the caller's adds a line to their message", set)
		}
	}
}
