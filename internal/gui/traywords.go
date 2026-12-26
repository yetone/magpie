package gui

import (
	"encoding/json"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"unsafe"
)

// pageWords are the page's own translations (assets/i18n.js's I18N) in
// one language, parsed from the source each time they are asked for: the
// words a usage card's window is named and counted in ("Credits",
// "credits", "5 hours") come from the vendor or a plugin in English, and
// the Usage page says them with t(). The tray's tooltip says them with the
// same table (pageWord), so a window reads in the tray as on its card, in
// every language the page has (yi_time on Discord: "Credits 0 / 500
// credits · 已用 0%").
func pageWords(lang string) map[string]string {
	b, err := assets.ReadFile("assets/i18n.js")
	if err != nil {
		return nil
	}
	src := unsafe.String(unsafe.SliceData(b), len(b))
	if m := parsePageWordsIn(src, lang)[lang]; m != nil {
		return m
	}
	return map[string]string{}
}

// The tray asks pageWord for a dozen words or so, again on every usage
// read. One language's whole table held ~2 MB of an idle tray magpie's
// heap, so only the words asked for are kept (wordsAsked); the table a
// new word was looked up in is kept a minute (wordsTable), for the other
// new words of the same card, and let go on the first ask after that.
var (
	wordsMu      sync.Mutex
	wordsLang    string
	wordsAsked   map[string]string
	wordsTable   map[string]string
	wordsTableAt time.Time
	wordsParsed  int // how many times a table was parsed, for tests
)

const (
	wordsTableFor = time.Minute
	wordsAskedMax = 512 // a vendor's names are few; past this, asked again
)

// parseLangHead matches `^  "?([\w-]+)"?: \{` without a regexp.
func parseLangHead(line string) (string, bool) {
	if len(line) < 6 || line[0] != ' ' || line[1] != ' ' {
		return "", false
	}
	i := 2
	if line[i] == '"' {
		i++
	}
	start := i
	for i < len(line) {
		c := line[i]
		if ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') || ('0' <= c && c <= '9') || c == '_' || c == '-' {
			i++
		} else {
			break
		}
	}
	if i == start {
		return "", false
	}
	id := line[start:i]
	if i < len(line) && line[i] == '"' {
		i++
	}
	if i+3 <= len(line) && line[i] == ':' && line[i+1] == ' ' && line[i+2] == '{' {
		return id, true
	}
	return "", false
}

// scanJSString scans a double-quoted string starting at s[i] == '"', returning
// the index past the closing '"', the decoded string, and whether it is valid
// JSON string syntax (plain strings with no escapes avoid json.Unmarshal).
func scanJSString(s string, i int, validUTF8 bool) (end int, val string, ok bool) {
	start := i
	i++
	hasEsc := false
	hasCtrl := false
	nonASCII := false
	for i < len(s) {
		c := s[i]
		if c == '"' {
			raw := s[start+1 : i]
			if !hasEsc && !hasCtrl && (validUTF8 || !nonASCII || utf8.ValidString(raw)) {
				return i + 1, raw, true
			}
			var u string
			if json.Unmarshal([]byte(s[start:i+1]), &u) != nil {
				return i + 1, "", false
			}
			return i + 1, u, true
		}
		if c == '\\' {
			hasEsc = true
			i += 2
			continue
		}
		if c < 0x20 {
			hasCtrl = true
		} else if c >= 0x80 {
			nonASCII = true
		}
		i++
	}
	return len(s), "", false
}

func scanPagePairs(line string, dst map[string]string, validUTF8 bool) {
	for i := 0; i < len(line); {
		q := strings.IndexByte(line[i:], '"')
		if q < 0 {
			return
		}
		i += q
		afterK, k, kok := scanJSString(line, i, validUTF8)
		if afterK >= len(line) {
			return
		}
		j := afterK
		for j < len(line) && (line[j] == ' ' || line[j] == '\t' || line[j] == '\r') {
			j++
		}
		if j >= len(line) || line[j] != ':' {
			i = afterK
			continue
		}
		j++
		for j < len(line) && (line[j] == ' ' || line[j] == '\t' || line[j] == '\r') {
			j++
		}
		if j >= len(line) || line[j] != '"' {
			i = j
			continue
		}
		afterV, v, vok := scanJSString(line, j, validUTF8)
		if kok && vok {
			dst[k] = v
		}
		i = afterV
	}
}

// parsePageWords reads I18N's language blocks from i18n.js's source: each
// `  zh: {` or `  "zh-TW": {` line starts one, and its entries are
// `    "English": "translation",` lines, one or more to a line. A string
// JSON can't read (a JS-only escape) is left out: that word reads in
// English, as the page's own fallback does.
func parsePageWords(src string) map[string]map[string]string {
	return parsePageWordsIn(src, "")
}

// parsePageWordsIn is parsePageWords with only lang's block read ("" for
// every block).
func parsePageWordsIn(src, lang string) map[string]map[string]string {
	if i := strings.Index(src, "\n};"); i >= 0 {
		src = src[:i]
	}
	out := map[string]map[string]string{}
	hint := 0
	if len(src) > 64<<10 {
		hint = 4096
	}
	if lang != "" {
		// Jump straight to the requested language block when present.
		rest := src
		pos := -1
		for _, pat := range []string{"  " + lang + ": {", `  "` + lang + `": {`} {
			if strings.HasPrefix(rest, pat) {
				pos = 0
				break
			}
			if k := strings.Index(rest, "\n"+pat); k >= 0 && (pos < 0 || k+1 < pos) {
				pos = k + 1
			}
		}
		if pos < 0 {
			return out
		}
		src = rest[pos:]
	}
	validUTF8 := false
	var cur map[string]string
	for len(src) > 0 {
		var line string
		if nl := strings.IndexByte(src, '\n'); nl >= 0 {
			line, src = src[:nl], src[nl+1:]
		} else {
			line, src = src, ""
		}
		if id, ok := parseLangHead(line); ok {
			if lang != "" && cur != nil {
				break
			}
			cur = nil
			if lang == "" || id == lang {
				cur = make(map[string]string, hint)
				out[id] = cur
				end := strings.Index(src, "\n  },")
				if end >= 0 {
					validUTF8 = utf8.ValidString(src[:end])
				} else {
					validUTF8 = utf8.ValidString(src)
				}
			}
			continue
		}
		if cur == nil || len(line) < 5 || line[0] != ' ' || line[1] != ' ' || line[2] != ' ' || line[3] != ' ' || line[4] != '"' {
			continue
		}
		scanPagePairs(line, cur, validUTF8)
	}
	return out
}

// pageWord is s as the page says it in lang (its t()): s itself in
// English, or where the page has no word for it.
func pageWord(lang, s string) string {
	if v := askWord(lang, s, time.Now()); v != "" {
		return v
	}
	return s
}

func askWord(lang, s string, now time.Time) string {
	wordsMu.Lock()
	defer wordsMu.Unlock()
	if wordsLang != lang {
		wordsLang, wordsAsked, wordsTable = lang, nil, nil
	}
	if wordsTable != nil && now.Sub(wordsTableAt) >= wordsTableFor {
		wordsTable = nil
	}
	if v, ok := wordsAsked[s]; ok {
		return v
	}
	if wordsTable == nil {
		wordsTable, wordsTableAt = pageWords(lang), now
		wordsParsed++
	}
	v := strings.Clone(wordsTable[s])
	if wordsAsked == nil || len(wordsAsked) >= wordsAskedMax {
		wordsAsked = map[string]string{}
	}
	wordsAsked[s] = v
	return v
}

// pageWinWord looks up s in the window-scoped namespace ("window: " + s)
// before the general table, matching winWord in assets/i18n.js ("Daily" ->
// 每日 rather than 每日版; "issuer" -> 签发密钥, #10969).
func pageWinWord(lang, s string) string {
	if v := askWord(lang, "window: "+s, time.Now()); v != "" {
		return v
	}
	if v := askWord(lang, s, time.Now()); v != "" {
		return v
	}
	return modelWinWord(lang, s)
}

// modelWinWord is the name of a window counting one model's tokens, which
// carries that model's id, whichever it is ("kimi-k3.2-flash tokens
// (est.)", WorkBuddy's): the id stays, the words round it are the page's,
// as winWord says it in assets/i18n.js. Any other name is as given.
func modelWinWord(lang, s string) string {
	for _, says := range []string{"{model} tokens (est.)", "{model} tokens"} {
		id, ok := strings.CutSuffix(s, strings.TrimPrefix(says, "{model}"))
		if ok && !strings.ContainsAny(id, " \t") && strings.ContainsAny(id, "0123456789-./") {
			return strings.Replace(pageWord(lang, says), "{model}", id, 1)
		}
	}
	return s
}

// trayWindowName is a window's name as its card says it in lang: the
// name whole when the page has it, else each " · " part the page has
// ("Gemini · 5 hours", a pool's window named with its pool by trayShared,
// a model's with its family by trayModels), as the card writes
// pool + " · " + t(name).
func trayWindowName(lang, name string) string {
	if lang == "en" || name == "" {
		return name
	}
	if w := pageWinWord(lang, name); w != name {
		return w
	}
	parts := strings.Split(name, " · ")
	for i, p := range parts {
		parts[i] = pageWinWord(lang, p)
	}
	return strings.Join(parts, " · ")
}
