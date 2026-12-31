package gui

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
)

// Why a server with a key isn't in a project's file is said in the reader's
// language: the page knows library's sentences again, takes the file and the
// reason out of them, and has its own words for each in every language.
func TestProjectKeyRefusedIsSaid(t *testing.T) {
	read := func(p string) string {
		t.Helper()
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	page, words := read("assets/plugins/library/client.js"), read("assets/plugins/library/i18n.js")
	_, list, _ := strings.Cut(page, "const KEY_SAID = [\n")
	list, _, _ = strings.Cut(list, "];")
	patterns := strings.Split(strings.TrimSpace(list), "\n")
	_, says, _ := strings.Cut(page, "function problemSaid(")
	says, _, _ = strings.Cut(says, "\n  }\n")
	sentences := regexp.MustCompile(`return t\(("(?:[^"\\]|\\.)*"), `).FindAllStringSubmatch(says, -1)
	if n := len(library.ProjectKeySaid); n == 0 || len(patterns) != n || len(sentences) != n {
		t.Fatalf("%d reasons, the page knows %d and has words for %d", n, len(patterns), len(sentences))
	}
	for i, said := range library.ProjectKeySaid {
		key := sentences[i][1]
		if n := strings.Count(words, key+":"); n != 5 {
			t.Errorf("%s is in %d languages, want zh, zh-TW, ja, de and ko", key, n)
		}
		for _, blank := range []string{"{name}", "{why}"} {
			if strings.Contains(said, blank) != strings.Contains(key, blank) {
				t.Errorf("%s of %q: the page says %s", blank, said, key)
			}
		}
		src := strings.TrimSpace(patterns[i])
		src = strings.TrimPrefix(src[:strings.LastIndex(src, "/")], "/")
		text := strings.NewReplacer("{name}", ".mcp.json", "{why}", "exit status 128 (a, b)").Replace(said)
		re := regexp.MustCompile(src)
		m := re.FindStringSubmatch(text)
		if m == nil {
			t.Errorf("%s doesn't know %q again", src, text)
			continue
		}
		want := map[string]string{"name": ".mcp.json", "why": "exit status 128 (a, b)"}
		for j, name := range re.SubexpNames() {
			if name != "" && m[j] != want[name] {
				t.Errorf("%s takes %q for {%s}", src, m[j], name)
			}
		}
		if strings.Contains(said, "{why}") != (re.SubexpIndex("why") >= 0) {
			t.Errorf("{why} of %q", said)
		}
	}
}
