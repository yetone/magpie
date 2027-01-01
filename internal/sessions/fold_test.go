package sessions

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

func TestFoldWord(t *testing.T) {
	for _, c := range []struct {
		b, needle string
		want      bool
	}{
		{"The Redis cache", "redis", true},
		{"THE REDIS CACHE", "redis", true},
		{"rRedis", "redis", true},
		{"rediS", "redis", true},
		{"redi", "redis", false},
		{"Rxdis redix", "redis", false},
		{"登录失败", "登录", true},
		{"登", "登录", false},
		{"", "a", false},
		{"abc", "", true},
		{"", "", true},
		{"xyZ", "z", true},
		{"xy", "z", false},
		// 0x20 away from what the word has, without being its capital
		{"user_name", "user-name", false},
		{"user\x7fname", "user_name", false},
		{"v\x11", "v1", false},
		{"t\x05st `est", "test", false},
	} {
		w := newFoldWord(c.needle)
		if got := w.in([]byte(c.b)); got != c.want {
			t.Errorf("%q in %q = %v", c.needle, c.b, got)
		}
	}
}

// foldPlain is what foldWord.in must answer, said the plain way.
func foldPlain(b []byte, word string) bool {
	low := bytes.Clone(b)
	for i, c := range low {
		if 'A' <= c && c <= 'Z' {
			low[i] = c + 'a' - 'A'
		}
	}
	return bytes.Contains(low, []byte(word))
}

// The word is found at every place of a line of every length, in either
// case, whatever is around it, and isn't where one byte of it is wrong: the
// steps of 32 and 8 places and the last few leave none out.
func TestFoldWordIsFoundAtEveryPlace(t *testing.T) {
	words := []string{"q", "e", "ee", "v1", "test", "timeout", "登录", "x登", "session_id", "0190aaaa-1111-7222-8333-444455556666"}
	for _, word := range words {
		w := newFoldWord(word)
		for _, around := range []string{".", "e", "T", "登", word[:1], word[len(word)-1:]} {
			for room := 0; room <= 75; room++ {
				line := []byte(strings.Repeat(around, room+len(word))[:room+len(word)])
				if got, want := w.in(line), foldPlain(line, word); got != want {
					t.Fatalf("%q in %q = %v", word, line, got)
				}
				for at := 0; at <= room; at++ {
					b := bytes.Clone(line)
					copy(b[at:], word)
					if !w.in(b) {
						t.Fatalf("%q isn't found at %d of %q", word, at, b)
					}
					copy(b[at:], strings.ToUpper(word))
					if !w.in(b) {
						t.Fatalf("%q isn't found at %d of %q", word, at, b)
					}
					b[at+room%len(word)] = 0x01
					if got, want := w.in(b), foldPlain(b, word); got != want {
						t.Fatalf("%q in %q = %v", word, b, got)
					}
				}
			}
		}
	}
}

// Over lines made of the words' own letters it answers what the plain way
// does, wherever its two bytes come together without the word.
func TestFoldWordAnswersAsThePlainWay(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	yes, no := 0, 0
	for _, letters := range []string{"tesTES", "eErRoO ", "a登录\x99\xbb", "01-_\x10\x11\r", "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"} {
		for range 6000 {
			line := make([]byte, r.IntN(200))
			for i := range line {
				line[i] = letters[r.IntN(len(letters))]
			}
			word := make([]byte, 1+r.IntN(5))
			for i := range word {
				word[i] = letters[r.IntN(len(letters))]
			}
			for i, c := range word {
				if 'A' <= c && c <= 'Z' {
					word[i] = c + 'a' - 'A'
				}
			}
			low := string(word)
			w := newFoldWord(low)
			got, want := w.in(line), foldPlain(line, low)
			if got != want {
				t.Fatalf("%q in %q = %v", low, line, got)
			}
			if want {
				yes++
			} else {
				no++
			}
		}
	}
	if yes < 3000 || no < 3000 {
		t.Fatalf("%d lines with the word and %d without", yes, no)
	}
}

// A word is looked for by the two bytes of it that session files have
// fewest of, not by its first, which stops the search every dozen bytes;
// and the word a line is least likely to have is looked for first.
func TestFoldWordsAreLookedForByTheirRarestBytes(t *testing.T) {
	for word, want := range map[string]string{
		"q": "qq", "ee": "ee", "test": "st", "timeout": "mu", "zqxjkv": "zx", "config": "fg", "v1": "1v", "session_id": "_d", "登录": "\x99\xbb",
	} {
		w := newFoldWord(word)
		if got := word[w.p1:w.p1+1] + word[w.p2:w.p2+1]; got != want {
			t.Errorf("%q is looked for by %q, want %q", word, got, want)
		}
		if len(word) > 1 && w.p1 == w.p2 {
			t.Errorf("%q is looked for by one place", word)
		}
	}
	var got []string
	for _, w := range foldWords([]string{"test", "error", "timeout", "登录", "e"}) {
		got = append(got, w.word)
	}
	if want := []string{"登录", "timeout", "error", "test", "e"}; !slices.Equal(got, want) {
		t.Errorf("looked for in the order %q, want %q", got, want)
	}
}

func TestFoldCommonHasEveryASCIIByteOnce(t *testing.T) {
	for c := byte(0x20); c < 0x7f; c++ {
		want := 1
		if 'A' <= c && c <= 'Z' {
			want = 0
		}
		if n := strings.Count(foldCommon, string(rune(c))); n != want {
			t.Errorf("%q is in it %d times", c, n)
		}
	}
}

func TestFoldWordCopiesNothing(t *testing.T) {
	line := []byte(strings.Repeat("the test server times out; ", 400))
	w := newFoldWord("timeout")
	if n := testenv.AllocsPerRun(50, func() { w.in(line) }); n != 0 {
		t.Errorf("%v allocations a line", n)
	}
}

func BenchmarkFoldWord(b *testing.B) {
	line := []byte(strings.Repeat(`{"type":"tool_result","content":"ok  	internal/sessions	4.1s\nthe quick fox reads it","is_err":false},`, 80))
	for _, word := range []string{"test", "error", "timeout", "登录"} {
		b.Run(fmt.Sprintf("%q", word), func(b *testing.B) {
			w := newFoldWord(word)
			b.SetBytes(int64(len(line)))
			for b.Loop() {
				if w.in(line) {
					b.Fatal("found")
				}
			}
		})
	}
}
