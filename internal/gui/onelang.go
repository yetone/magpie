package gui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/jsascii"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/uilang"
)

// The page is given its own language's words only. i18n.js and the built-in
// plugins' i18n.js say everything in five languages, 6.8 MB of the 11.6 MB
// of scripts a page loads, and a browser keeps a script's source and its
// strings for as long as the page is open: ~30 MB of WebKit's memory for
// languages nobody was reading (#2278).
//
// The page names each words file with the language it will read in
// (i18n.js?v=…&l=ja, spokenPage), and such an address answers with the
// other languages' blocks left out. Without l the file is whole, as it was.
// A page that turns out to read in another language, or is switched to one,
// asks for that one's words of every file at once: words.js?l=de (i18n.js
// wordsFor).

// allWords is the address of one language's words of every file.
const allWords = "words.js"

// wordLangs are the languages the words files have, English apart, which
// is what the code itself says.
var wordLangs = []string{"zh", "zh-TW", "ja", "de", "ko"}

// isWords says name is a file of words: i18n.js, or a built-in plugin's.
func isWords(name string) bool { return path.Base(name) == "i18n.js" }

// wordsTag is lang when the words files know it, English included, else "".
func wordsTag(lang string) string {
	if lang == "en" {
		return lang
	}
	for _, l := range wordLangs {
		if l == lang {
			return l
		}
	}
	return ""
}

// readsIn is the language the page r asks for will read in, by the rule
// i18n.js picks it with (localeOf): ?locale=, else the one set in Settings,
// else the browser's first, or in magpie's own window, which sends none,
// the system's. Guessed wrong, the page still reads right: it asks for the
// other's words before it draws (i18n.js).
func readsIn(r *http.Request) string {
	l := r.URL.Query().Get("locale")
	if l == "" {
		l = settings.Shared().Lang
	}
	if l != "" && l != "system" {
		if l = wordsTag(l); l == "" {
			l = "en" // one without a words file
		}
		return l
	}
	return uilang.Pick("system", func() string {
		if l, _, _ := strings.Cut(r.Header.Get("Accept-Language"), ","); l != "" {
			l, _, _ = strings.Cut(l, ";")
			return strings.TrimSpace(l)
		}
		return systemLangOnce()
	})
}

// systemLangOnce is the system's language as this process first found it:
// on a Mac it is a command to run, and an app reads the change of it at its
// next start.
var systemLangOnce = sync.OnceValue(systemLang)

// wordsHead is the language whose block of words line opens, or "".
func wordsHead(line []byte) string {
	if len(line) < 3 || line[0] != ' ' || line[1] != ' ' || line[2] == ' ' {
		return "" // a word, as nearly every line is: no string made of it
	}
	l, ok := parseLangHead(string(bytes.TrimRight(line, "\r\n")))
	if !ok || l == "en" {
		return ""
	}
	return wordsTag(l)
}

// wordsEnd says line closes a language's block.
func wordsEnd(line []byte) bool {
	line = bytes.TrimRight(line, "\r\n") // no string made of it, as wordsHead
	return string(line) == "  }," || string(line) == "  }"
}

// inOneLang is the words file src with lang's block alone, and the code
// around the words as it is.
func inOneLang(src []byte, lang string) []byte {
	out := make([]byte, 0, len(src)/3)
	for away := false; len(src) > 0; {
		n := bytes.IndexByte(src, '\n') + 1
		if n == 0 {
			n = len(src)
		}
		line := src[:n]
		src = src[n:]
		if away {
			away = !wordsEnd(line)
			continue
		}
		if l := wordsHead(line); l != "" && l != lang {
			away = true
			continue
		}
		out = append(out, line...)
	}
	return out
}

// blockOf is the lines inside lang's block of the words file src.
func blockOf(src []byte, lang string) []byte {
	for in, at := false, 0; at < len(src); {
		n := bytes.IndexByte(src[at:], '\n') + 1
		if n == 0 {
			n = len(src) - at
		}
		line := src[at : at+n]
		at += n
		switch {
		case !in:
			if in = wordsHead(line) == lang; in {
				src, at = src[at:], 0
			}
		case wordsEnd(line):
			return src[:at-n]
		}
	}
	return nil
}

// wordsOf is what the address name?l=lang answers: a words file in lang
// alone, or for allWords every file's words in lang, handed to the page. It is
// ASCII, so that WebKit keeps it once: with a character above U+00FF it keeps
// the words at two bytes a character beside the bytes as they came, 3.4 MB of
// Chinese for the 1.8 MB of them in ASCII.
func wordsOf(name, lang string) ([]byte, bool) {
	if name != allWords {
		b, err := fs.ReadFile(staticFS(), name)
		if err != nil {
			return nil, false
		}
		return jsascii.Escape(inOneLang(b, lang)), true
	}
	if lang == "en" {
		return nil, false
	}
	out := []byte("takeWords(\"" + lang + "\", {\n")
	err := fs.WalkDir(staticFS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !isWords(p) {
			return err
		}
		b, err := fs.ReadFile(staticFS(), p)
		if err == nil {
			out = append(out, blockOf(b, lang)...)
		}
		return err
	})
	if err != nil {
		return nil, false
	}
	return jsascii.Escape(append(out, "});\n"...)), true
}

// wordsFile is a script tag's own words file (pageFile).
var wordsFile = lazyre.New(`src="((?:[A-Za-z0-9_.-]+/)*i18n\.js)"`)

// spokenPage is the page with its words files named in lang alone, by the
// hash of what that address answers.
func spokenPage(page []byte, lang string) []byte {
	return wordsFile.ReplaceAllFunc(page, func(m []byte) []byte {
		name := string(m[len(`src="`) : len(m)-1])
		b, ok := wordsOf(name, lang)
		if !ok {
			return m
		}
		return []byte(`src="` + name + "?v=" + wordsHash(b) + "&l=" + lang + `"`)
	})
}

// wordsHash is the v of an address that answers b.
func wordsHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:6])
}

// serveWords answers a words file asked for in one language, and says
// whether r was for one. As the page's other files are (revalidated), it is
// kept for good at the address with its hash and asked for again at any
// other.
func serveWords(rw http.ResponseWriter, r *http.Request, name string) bool {
	if name != allWords && !isWords(name) {
		return false
	}
	q := r.URL.Query()
	lang := wordsTag(q.Get("l"))
	if lang == "" {
		return false
	}
	b, ok := wordsOf(name, lang)
	if !ok {
		return false
	}
	hash := wordsHash(b)
	rw.Header().Set("ETag", `"`+hash+`"`)
	rw.Header().Set("Cache-Control", "no-cache")
	if q.Get("v") == hash {
		rw.Header().Set("Cache-Control", "max-age=31536000, immutable")
	}
	http.ServeContent(rw, r, name, time.Time{}, bytes.NewReader(b))
	return true
}
