package gui

import (
	"strings"
	"testing"
)

// The notice tells the reader, in their language, what to do: quit the
// magpie running as administrator by the tray menu's own words for it.
func TestElevatedNoticeSaysWhatToDo(t *testing.T) {
	_, en := elevatedNotice("en")
	for _, lang := range []string{"en", "zh", "zh-TW", "ja", "de", "ko"} {
		title, body := elevatedNotice(lang)
		quit := trayText(lang, "Quit magpie")
		if title == "" || !strings.Contains(body, quit) || strings.Contains(body, "%") {
			t.Errorf("%s: %q %q (Quit is %q)", lang, title, body, quit)
		}
		if lang != "en" && body == en {
			t.Errorf("%s isn't translated", lang)
		}
	}
	if title, body := elevatedNotice("pt"); title != elevatedWords["en"][0] || !strings.Contains(body, `"Quit magpie"`) {
		t.Errorf("a language without words falls back to English: %q %q", title, body)
	}
}
