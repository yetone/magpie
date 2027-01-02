package artifact

import (
	"encoding/json"
	"regexp"
	"testing"
)

// The viewer's shell says everything in every language it has: a word one
// of them has and another lacks is drawn in English there, as Korean's
// "Browse data" was beside 데이터 지우기.
func TestShellWordsInEveryLanguage(t *testing.T) {
	words := regexp.MustCompile(`(?s)\n  var WORDS = \{\n(.*?)\n  \};`).FindSubmatch(shellJS)
	if words == nil {
		t.Fatal("shell.js has no WORDS")
	}
	langs := map[string]map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^    "?([A-Za-z-]+)"?: (\{.*\}),?$`).FindAllSubmatch(words[1], -1) {
		var w map[string]string
		if err := json.Unmarshal(m[2], &w); err != nil {
			t.Fatalf("%s: %v", m[1], err)
		}
		langs[string(m[1])] = w
	}
	for _, l := range []string{"zh", "zh-TW", "ja", "de", "ko"} {
		if langs[l] == nil {
			t.Errorf("no words read for %s", l)
		}
	}
	for has, w := range langs {
		for en := range w {
			for l, o := range langs {
				if o[en] == "" {
					t.Errorf("%s has no %q, which %s has", l, en, has)
				}
			}
		}
	}
}
