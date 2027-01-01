package gui

import (
	"bytes"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/MoeForge/moejs"

	"github.com/yetone/magpie/internal/jsascii"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// wordsFiles are the files of words the page loads, i18n.js first, as
// index.html names them.
func wordsFiles(t *testing.T) []string {
	t.Helper()
	page, err := fs.ReadFile(staticFS(), "index.html")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range regexp.MustCompile(`src="([^"]*i18n\.js)"`).FindAllSubmatch(page, -1) {
		names = append(names, string(m[1]))
	}
	if len(names) < 7 || names[0] != "i18n.js" {
		t.Fatalf("the page's words files: %q", names)
	}
	return names
}

// readWords runs scripts as a page does and gives the words it has then,
// by language, and which of them it says it has. A word said twice in a
// language fails the test, as the page logs it (kernel.js strings).
func readWords(t *testing.T, scripts ...[]byte) (map[string]map[string]string, []string) {
	t.Helper()
	rt := moejs.NewRuntime(moejs.Options{})
	run := func(name, src string) {
		script, err := moejs.CompileScript(name, src)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := rt.RunScript(script); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	run("before", `
		var twice = [], written = [];
		var window = {}, navigator = { language: "en" }, location = { search: "" };
		var URLSearchParams = function () { return { get() { return null; } }; };
		var document = { readyState: "loading", write(s) { written.push(s); } };
		var magpie = { strings(dict) {
			for (const [lang, words] of Object.entries(dict)) {
				const to = (I18N[lang] ||= {});
				for (const [k, v] of Object.entries(words)) { if (k in to) twice.push(lang + " " + k); else to[k] = v; }
			}
		} };`)
	for i, s := range scripts {
		run("words"+string(rune('0'+i)), string(s))
	}
	script, err := moejs.CompileScript("after", `({ words: I18N, here: [...wordsHere], twice, written })`)
	if err != nil {
		t.Fatal(err)
	}
	v, err := rt.RunScript(script)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Words   map[string]map[string]string `json:"words"`
		Here    []string                     `json:"here"`
		Twice   []string                     `json:"twice"`
		Written []string                     `json:"written"`
	}
	if err := rt.Unmarshal(v, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Twice) > 0 || len(out.Written) > 0 {
		t.Fatalf("said twice: %q, written: %q", out.Twice, out.Written)
	}
	return out.Words, out.Here
}

// A page is given its own language's words alone, five languages of them
// were ~30 MB of the window's memory (#2278): each words file asked for in
// one language says exactly what the whole file says in it and nothing in
// another, its code the same, and words.js, what a page switched to a
// language asks for, says that language's of every file.
func TestWordsInOneLanguage(t *testing.T) {
	names := wordsFiles(t)
	var whole [][]byte
	size := 0
	for _, n := range names {
		b, err := fs.ReadFile(staticFS(), n)
		if err != nil {
			t.Fatal(err)
		}
		whole = append(whole, b)
		size += len(jsascii.Escape(b))
	}
	all, here := readWords(t, whole...)
	langs := append([]string{"en"}, wordLangs...)
	if !slices.Equal(here, langs) || len(all) != len(wordLangs) {
		t.Fatalf("the whole files have %q, the page's languages are %q", here, langs)
	}
	for _, lang := range langs {
		var parts [][]byte
		n := 0
		for _, name := range names {
			b, ok := wordsOf(name, lang)
			if !ok {
				t.Fatalf("no %s in %s", name, lang)
			}
			parts = append(parts, b)
			n += len(b)
			asciiWords(t, name, lang, b)
		}
		got, here := readWords(t, parts...)
		if lang == "en" {
			if len(got) != 0 || !slices.Equal(here, []string{"en"}) {
				t.Errorf("a page in English has words in %d languages, says %q", len(got), here)
			}
		} else if len(got) != 1 || !maps.Equal(got[lang], all[lang]) || !slices.Equal(here, []string{"en", lang}) {
			t.Errorf("a page in %s has words in %d languages, %d of the %d it reads in, says %q", lang, len(got), len(got[lang]), len(all[lang]), here)
		}
		if n*3 > size {
			t.Errorf("a page in %s loads %d bytes of words of %d", lang, n, size)
		}
		// the code after the words, the same in ASCII
		mark := []byte("\nconst wordsHere = ")
		if code := jsascii.Escape(whole[0][bytes.Index(whole[0], mark):]); !bytes.HasSuffix(parts[0], code) {
			t.Errorf("i18n.js in %s changed its code", lang)
		}
		if lang == "en" {
			continue
		}
		// from a page in English, switched to it
		en := make([][]byte, 0, len(names)+1)
		for _, name := range names {
			b, _ := wordsOf(name, "en")
			en = append(en, b)
		}
		late, ok := wordsOf(allWords, lang)
		if !ok {
			t.Fatalf("no %s in %s", allWords, lang)
		}
		asciiWords(t, allWords, lang, late)
		got, here = readWords(t, append(en, late)...)
		if len(got) != 1 || !maps.Equal(got[lang], all[lang]) || !slices.Equal(here, []string{"en", lang}) {
			t.Errorf("a page switched to %s has %d of its %d words, says %q", lang, len(got[lang]), len(all[lang]), here)
		}
	}
}

// asciiWords fails t when the words served as name in lang have a character
// above U+007F: a single one has WebKit keep them a second time, at two bytes
// a character, for as long as a page is open.
func asciiWords(t *testing.T, name, lang string, b []byte) {
	t.Helper()
	if at := bytes.IndexFunc(b, func(r rune) bool { return r > 0x7f }); at >= 0 {
		t.Errorf("%s in %s isn't ASCII at %q", name, lang, b[at:min(at+20, len(b))])
	}
}

// Words files as Windows' git may write them, and one whose last block has
// no comma, are cut the same.
func TestWordsCutAtTheirBlocks(t *testing.T) {
	src := "f({\n  zh: {\n    \"a\": \"甲\",\n  },\n  \"zh-TW\": {\n    \"a\": \"乙\",\n    \"  },\": \"}\",\n  },\n  other: {\n    de: {\n    b: 1,\n    },\n  },\n  ja: {\n    \"a\": \"丙\"\n  }\n});\n"
	for name, eol := range map[string]string{"LF": "\n", "CRLF": "\r\n"} {
		in := []byte(strings.ReplaceAll(src, "\n", eol))
		want := func(s string) string { return strings.ReplaceAll(s, "\n", eol) }
		other := "  other: {\n    de: {\n    b: 1,\n    },\n  },\n"
		for lang, block := range map[string]string{
			"zh":    "f({\n  zh: {\n    \"a\": \"甲\",\n  },\n" + other + "});\n",
			"zh-TW": "f({\n  \"zh-TW\": {\n    \"a\": \"乙\",\n    \"  },\": \"}\",\n  },\n" + other + "});\n",
			"ja":    "f({\n" + other + "  ja: {\n    \"a\": \"丙\"\n  }\n});\n",
			"en":    "f({\n" + other + "});\n",
		} {
			if got := string(inOneLang(in, lang)); got != want(block) {
				t.Errorf("%s in %s: %q, want %q", name, lang, got, want(block))
			}
		}
		if got, w := string(blockOf(in, "zh-TW")), want("    \"a\": \"乙\",\n    \"  },\": \"}\",\n"); got != w {
			t.Errorf("%s: the block is %q, want %q", name, got, w)
		}
		if got := blockOf(in, "de"); got != nil {
			t.Errorf("%s: a block it hasn't: %q", name, got)
		}
	}
}

// saveLang sets Settings' language.
func saveLang(t *testing.T, lang string) {
	t.Helper()
	s := settings.Load()
	s.Lang = lang
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

// readerIn is a request for path by a browser whose first language is lang
// ("" sends none, as magpie's own window does).
func readerIn(path, lang string) *http.Request {
	r := httptest.NewRequest("GET", path, nil)
	if lang != "" {
		r.Header.Set("Accept-Language", lang)
	}
	return r
}

// The page is taken to read in the language i18n.js picks: ?locale=, then
// Settings', then the browser's first, then the system's.
func TestPageReadsIn(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	was := systemLangOnce
	t.Cleanup(func() { systemLangOnce = was })
	systemLangOnce = func() string { return "ko-KR" }
	for _, c := range []struct{ lang, path, browser, want string }{
		{"", "/", "", "ko"},
		{"system", "/?mode=panel", "", "ko"},
		{"system", "/", "ja,en-US;q=0.9", "ja"},
		{"", "/", "zh-TW;q=1, zh;q=0.8", "zh-TW"},
		{"", "/", "zh-Hant-HK", "zh-TW"},
		{"", "/", "zh-CN,zh", "zh"},
		{"", "/", "fr-FR,de;q=0.7", "en"},
		{"de", "/", "ja", "de"},
		{"en", "/", "", "en"},
		{"de", "/?locale=zh-TW", "ja", "zh-TW"},
		{"de", "/?locale=system", "ja", "ja"},
		{"de", "/?locale=xx", "ja", "en"},
	} {
		saveLang(t, c.lang)
		if got := readsIn(readerIn(c.path, c.browser)); got != c.want {
			t.Errorf("%s set to %q, a browser in %q: %q, want %q", c.path, c.lang, c.browser, got, c.want)
		}
	}
}

// The page names each words file in the reader's language alone, at an
// address that answers just that and is kept for good; the same file asked
// for with no language, or one there isn't, is whole as before, and another
// version's address isn't kept.
func TestPageNamesItsLanguagesWords(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	srv := webPageHandler(t, webHost{}, nil)
	get := func(r *http.Request) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, r)
		return rec
	}
	names := wordsFiles(t)
	tag := regexp.MustCompile(`src="((?:[^"?]*/)?i18n\.js)(\?[^"]*)"`)
	tags := map[string]bool{}
	for _, lang := range []string{"en", "zh", "zh-TW", "ja", "de", "ko"} {
		page := get(readerIn("/", lang))
		if v := strings.Join(page.Header().Values("Vary"), ","); !strings.Contains(v, "Accept-Language") {
			t.Errorf("the page differs by Accept-Language, Vary is %q", v)
		}
		if e := page.Header().Get("ETag"); e == "" || tags[e] {
			t.Errorf("the page in %s has ETag %q, another language's", lang, e)
		} else {
			tags[e] = true
		}
		found := tag.FindAllStringSubmatch(page.Body.String(), -1)
		if len(found) != len(names) {
			t.Fatalf("the page in %s names %d words files of %d", lang, len(found), len(names))
		}
		for i, m := range found {
			if m[1] != names[i] || !strings.HasSuffix(m[2], "&l="+lang) {
				t.Errorf("the page in %s names %s%s", lang, m[1], m[2])
			}
			want, _ := wordsOf(names[i], lang)
			rec := get(httptest.NewRequest("GET", "/"+m[1]+m[2], nil))
			if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), want) || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
				t.Errorf("%s%s: %d, %d bytes of %d, %v", m[1], m[2], rec.Code, rec.Body.Len(), len(want), rec.Header())
			}
			old := get(httptest.NewRequest("GET", "/"+m[1]+"?v=0123456789ab&l="+lang, nil))
			if old.Code != 200 || old.Header().Get("Cache-Control") != "no-cache" {
				t.Errorf("%s at another version's address: %d, %v", m[1], old.Code, old.Header())
			}
			again := httptest.NewRequest("GET", "/"+m[1]+"?l="+lang, nil)
			again.Header.Set("If-None-Match", rec.Header().Get("ETag"))
			if rec := get(again); rec.Code != http.StatusNotModified {
				t.Errorf("%s in %s, had already: %d", m[1], lang, rec.Code)
			}
		}
		late := get(httptest.NewRequest("GET", "/words.js?l="+lang, nil))
		if want, ok := wordsOf(allWords, lang); ok && (late.Code != 200 || !bytes.Equal(late.Body.Bytes(), want)) || !ok && late.Code != 404 {
			t.Errorf("words.js in %s: %d, %d bytes", lang, late.Code, late.Body.Len())
		}
	}
	whole, err := fs.ReadFile(staticFS(), "i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/i18n.js", "/i18n.js?l=fr", "/i18n.js?l="} {
		if rec := get(httptest.NewRequest("GET", path, nil)); rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), whole) {
			t.Errorf("%s: %d, %d bytes of %d", path, rec.Code, rec.Body.Len(), len(whole))
		}
	}
	for _, path := range []string{"/words.js", "/words.js?l=fr", "/words.js?l=en"} {
		if rec := get(httptest.NewRequest("GET", path, nil)); rec.Code != 404 {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
}

// whatsnew.js has the notes' Chinese names of its areas itself, as a page
// in Traditional Chinese reads those notes without the Simplified words:
// they are i18n.js's.
func TestNoteAreasInChinese(t *testing.T) {
	src, err := os.ReadFile("assets/whatsnew.js")
	if err != nil {
		t.Fatal(err)
	}
	list := func(name string) []string {
		m := regexp.MustCompile(`const ` + name + ` = \[(.*)\];`).FindSubmatch(src)
		if m == nil {
			t.Fatalf("no %s", name)
		}
		var out []string
		for _, q := range regexp.MustCompile(`"([^"]*)"`).FindAllSubmatch(m[1], -1) {
			out = append(out, string(q[1]))
		}
		return out
	}
	areas, said := list("NOTE_AREAS"), list("NOTE_AREAS_ZH")
	if len(areas) < 12 || len(said) != len(areas) {
		t.Fatalf("%d areas, %d in Chinese", len(areas), len(said))
	}
	b, err := os.ReadFile("assets/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	words := parsePageWordsIn(string(b), "zh")["zh"]
	for i, k := range areas {
		want := words[k]
		if want == "" {
			want = k
		}
		if said[i] != want {
			t.Errorf("%s is %q in whatsnew.js, %q in i18n.js", k, said[i], want)
		}
	}
}

// Every line of the languages left out of the words is asked whether it ends
// one: none of them becomes a string for it (14 MB of them a page load).
func TestWordsEndMakesNoString(t *testing.T) {
	word := []byte("    \"Add a provider\": \"" + strings.Repeat("Anbieter hinzufügen ", 40) + "\",\n")
	for l, want := range map[string]bool{"  },\n": true, "  }\n": true, "  },\r\n": true, "  }": true, string(word): false, "  }, x\n": false, "    },\n": false, "\n": false} {
		if got := wordsEnd([]byte(l)); got != want {
			t.Errorf("wordsEnd(%q) = %v", l, got)
		}
	}
	if n := testenv.AllocsPerRun(100, func() { wordsEnd(word) }); n != 0 && !raceOn {
		t.Errorf("a word's line allocates %v times", n)
	}
}
