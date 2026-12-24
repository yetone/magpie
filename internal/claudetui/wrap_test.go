package claudetui

import (
	"fmt"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"
	"golang.org/x/text/width"

	"github.com/yetone/magpie/internal/tuidrive"
)

// promptCells is how many cells of a row Claude Code 2.1.332 draws a
// prompt's words in, on the helper's 200 columns: 98 wide characters,
// after "❯ " on the first row and two spaces on the rows after (#11113).
const promptCells = 196

// cells is the cells r takes on a terminal, as the grid counts them.
func cells(r rune) int {
	if k := width.LookupRune(r).Kind(); k == width.EastAsianWide || k == width.EastAsianFullwidth {
		return 2
	}
	return 1
}

// promptRows is typed as Claude Code draws it in its prompt: promptCells
// a row, a row ending where the next character doesn't fit, in the
// middle of a word as Chinese, Japanese and a mark ("[Ima" and "ge #1]")
// are, or, words, at the row's last space. A space a row ends on isn't
// drawn.
func promptRows(typed string, words bool) []string {
	var rows []string
	r := []rune(typed)
	for len(r) > 0 {
		n, used := 0, 0
		for n < len(r) && used+cells(r[n]) <= promptCells {
			used += cells(r[n])
			n++
		}
		end, next := n, n
		if words && n < len(r) && r[n] != ' ' {
			for i := n - 1; i > 0; i-- {
				if r[i] == ' ' {
					end, next = i, i+1
					break
				}
			}
		}
		rows = append(rows, strings.TrimRight(string(r[:end]), " "))
		for next < len(r) && r[next] == ' ' {
			next++
		}
		r = r[next:]
	}
	return rows
}

// promptScreen is the screen with typed in Claude Code's prompt, between
// its rules, and the hint row under it.
func promptScreen(typed string, words bool) []byte {
	rule := strings.Repeat("─", tuidrive.Cols)
	var b strings.Builder
	b.WriteString(rule + "\r\n")
	for i, row := range promptRows(typed, words) {
		if i == 0 {
			b.WriteString("❯ " + row + "\r\n")
		} else {
			b.WriteString("  " + row + "\r\n")
		}
	}
	b.WriteString(rule + "\r\n  ? for shortcuts\r\n")
	return []byte(b.String())
}

// shownTail is the words shown waits for: the last line's last 16
// characters.
func shownTail(text string) string {
	tail := strings.TrimSpace(text)
	if i := strings.LastIndexByte(tail, '\n'); i >= 0 {
		tail = strings.TrimSpace(tail[i+1:])
	}
	if r := []rune(tail); len(r) > 16 {
		tail = string(r[len(r)-16:])
	}
	return tail
}

// script is n characters of a kind of words, each seen once where it can
// be: the words' last are found nowhere else.
func script(from, to rune, n int) string {
	var r []rune
	for c := from; len(r) < n && c <= to; c++ {
		r = append(r, c)
	}
	return string(r)
}

// A message whose last line wraps in the middle of a word, as one with no
// space for a row's width does (Chinese, Japanese and Korean written
// without spaces, fullwidth punctuation, Chinese with English words), is
// seen taken once the prompt shows it, and so is an image's or a long
// paste's mark after it, wrapped in the middle too: the prompt's rows
// joined with a space showed "前半 后半" for words that have none, and each
// such turn waited out pasteWait, 10s, before Enter; the image's
// "[Ima"/"ge #1]" fell back to claude -p (#11113, Suge8; 99 to 113 wide
// characters, and again each row after). Seen both in what was drawn
// since the paste and on the screen as it stands.
func TestPromptWrappedMidWordSeenTaken(t *testing.T) {
	mixed := func(n int) string {
		var b []rune
		words := []string{" README ", " setup.sh ", " Claude Code ", "，", "。"}
		cjk := []rune(script('一', '鿿', 400))
		for i, j := 0, 0; len(b) < n; i++ {
			b = append(b, cjk[i*5:i*5+5]...)
			b = append(b, []rune(words[j%len(words)])...)
			j++
		}
		return string(b[:n])
	}
	punct := func(n int) string {
		var b []rune
		marks := []rune("，。！？：；（）「」、")
		cjk := []rune(script('一', '鿿', 400))
		for i := 0; len(b) < n; i++ {
			b = append(b, cjk[i])
			if i%4 == 3 {
				b = append(b, marks[i/4%len(marks)])
			}
		}
		return string(b[:n])
	}
	kinds := map[string]func(n int) string{
		"Chinese":  func(n int) string { return script('一', '鿿', n) },
		"Japanese": func(n int) string { return string([]rune(script('ぁ', 'ゖ', 86) + script('ァ', 'ヺ', 90))[:n]) },
		"Korean":   func(n int) string { return script('가', '힣', n) },
		"punct":    punct,
		"mixed":    mixed,
	}
	for name, kind := range kinds {
		for n := 80; n <= 140; n++ {
			words := kind(n)
			for _, wrapAtWords := range []bool{false, true} {
				for _, since := range []bool{true, false} {
					at := fmt.Sprintf("%s, %d characters (word wrap %v, drawn since the paste %v)", name, n, wrapAtWords, since)
					screen := func(typed string) *shim {
						b := promptScreen(typed, wrapAtWords)
						if since {
							return drawn(b, 0)
						}
						// drawn before the paste, nothing since but the cursor
						return drawn(append(b, "\x1b[3;3H"...), len(b))
					}
					if s := screen(words); !taken(s, shownTail(words), 0) {
						t.Errorf("%s: not seen taken, on %q", at, s.prompt())
					}
					if s := screen(words + "[Image #1]"); s.imageTaken(0) != 1 {
						t.Errorf("%s: the image after them seen as %d, want 1, on %q", at, s.imageTaken(0), s.prompt())
					}
					if s := screen(words + "[Pasted text #12 +40 lines]"); !takenAs(s, "", 11, 12) {
						t.Errorf("%s: the paste after them not seen as 12, on %q", at, s.prompt())
					}
				}
			}
		}
	}
}

func taken(s *shim, tail string, after int) bool {
	_, ok := s.textTaken(tail, after)
	return ok
}

func takenAs(s *shim, tail string, after, want int) bool {
	n, ok := s.textTaken(tail, after)
	return ok && n == want
}

// Words the prompt draws otherwise than they were typed are seen taken:
// its letters composed, without what shows as nothing, and with a mark or
// two of a script whose marks take no room lost to the letters after them.
// The prompts are what a real 2.1.357's showed. Words that differ in a
// letter, or in an accent of one, are another message's.
func TestPromptShowsWordsAsRead(t *testing.T) {
	for _, c := range []struct {
		msg, drawnAs string
		seen         bool
	}{
		{norm.NFD.String("Tiếng Việt"), "Tiếng Việt", true},
		{norm.NFD.String("le café est très bon"), "le café est très bon", true},
		{norm.NFD.String("한국어 파일"), "한국어 파일", true},
		{norm.NFD.String("がぎ です"), "がぎ です", true},
		{"a\u200bb here", "ab here", true},
		{"नमस्ते क्षत्रिय", "नमस्तक्षत्रिय", true},
		{"नमस्ते क्षत्रिय", "नमस्तक्षत्र य", true},
		{norm.NFD.String("한국어 " + strings.Repeat("파일", 90)), "한국어 " + strings.Repeat("파일", 90), true},
		// the last 16 characters begin in the middle of a letter
		{norm.NFD.String("각") + " and on and on", "각 and on and on", true},
		{norm.NFD.String("le café"), "le cafe", false},
		{norm.NFD.String("le café"), "le caf", false},
		{norm.NFD.String("le café") + "\n \u200b\n", "le café", true},
		{strings.Repeat("x\n", 9000) + norm.NFD.String("le café") + strings.Repeat("\n", 9000), "le café", true},
		{norm.NFD.String("나는"), "너는", false},
		{norm.NFD.String("é ＡＢ"), "é AB", false},
		{"नमस्ते", "नमन", false},
	} {
		for _, since := range []bool{true, false} {
			b := promptScreen(c.drawnAs, false)
			s := drawn(b, 0)
			if !since {
				s = drawn(append(b, "\x1b[3;3H"...), len(b))
			}
			seen, asWritten := seenTail(c.msg, shownTail(c.msg))
			if asWritten {
				t.Errorf("%+q is looked for as written alone", c.msg)
			}
			if got := s.seenTaken(seen); got != c.seen {
				t.Errorf("%+q seen taken %v on a prompt showing %q (drawn since %v)", c.msg, got, s.prompt(), since)
			}
		}
	}
	for _, msg := range []string{"hello there", "le café est très bon", "这是一条普通的消息，请继续。", "한국어 파일", "น้ำ", "मन"} {
		if _, asWritten := seenTail(msg, shownTail(msg)); asWritten != !strings.ContainsFunc(msg, Unshown) {
			t.Errorf("%q: looked for as written alone %v", msg, asWritten)
		}
	}
}

// A space only a row's end can hide: words whose space falls where a row
// ends are seen taken, the space not drawn. Words shown with a space
// where the message has none, or none where it has one, in the middle of
// a row, are another message's, and are not: a prompt read with its
// spaces left out would take them.
func TestPromptSpaceAtWrapOnly(t *testing.T) {
	row := script('一', '鿿', promptCells/2) // a row's width
	for _, msg := range []string{
		row + " abcdefghijklm",   // the space at the row's end
		row[:len(row)-3] + " 丁戊", // the space at the row's last cell, the next word wide
	} {
		for _, since := range []bool{true, false} {
			b := promptScreen(msg, false)
			s := drawn(b, 0)
			if !since {
				s = drawn(append(b, "\x1b[3;3H"...), len(b))
			}
			if !taken(s, shownTail(msg), 0) {
				t.Errorf("%q (drawn since %v): not seen taken, on %q", shownTail(msg), since, s.prompt())
			}
		}
	}
	for _, c := range []struct{ msg, drawnAs string }{
		{"甲乙丙丁 戊己庚辛壬癸子丑寅卯", "甲乙丙丁戊己庚辛壬癸子丑寅卯"},
		{"甲乙丙丁戊己庚辛壬癸子丑寅卯", "甲乙丙丁 戊己庚辛壬癸子丑寅卯"},
		{"see the README file", "see theREADME file"},
		{"see theREADME file", "see the README file"},
		{"甲乙丙丁戊[Image #1]", "甲乙丙丁戊[Image#1]"},
	} {
		for _, since := range []bool{true, false} {
			b := promptScreen(c.drawnAs, false)
			s := drawn(b, 0)
			if !since {
				s = drawn(append(b, "\x1b[3;3H"...), len(b))
			}
			if taken(s, shownTail(c.msg), 0) {
				t.Errorf("%q seen taken on a prompt showing %q (drawn since %v)", c.msg, s.prompt(), since)
			}
			if strings.HasSuffix(c.msg, "]") && s.imageTaken(0) != 0 {
				t.Errorf("an image seen taken on a prompt showing %q", s.prompt())
			}
		}
	}
}

// A mark's number that a row's end cuts ("[Image #1" and "2]") is read
// whole.
func TestPromptMarkNumberWrapped(t *testing.T) {
	row := script('一', '鿿', promptCells/2-5) + "a" // "[Image #1" ends the row
	b := promptScreen(row+"[Image #12]", false)
	if rows := promptRows(row+"[Image #12]", false); len(rows) != 2 || rows[1] != "2]" {
		t.Fatalf("the fixture's rows: %q", rows)
	}
	for _, s := range []*shim{drawn(b, 0), drawn(append(b, "\x1b[3;3H"...), len(b))} {
		if n := s.imageTaken(11); n != 12 {
			t.Errorf("the image seen as %d, want 12, on %q", n, s.prompt())
		}
	}
}
