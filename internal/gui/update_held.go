package gui

import (
	"strings"

	"github.com/yetone/magpie/internal/update"
)

// heldNotice is the id the word that newer versions need a newer macOS is
// notified under, and heldView what a click on it opens: Settings' Version
// row, which says the same.
const (
	heldNotice = "magpie-held-"
	heldView   = "settings&tab=about"
)

// heldTexts are that notification's title and body in each language: {v} this
// version, {needs} the macOS newer ones need, {have} this Mac's.
var heldTexts = map[string][2]string{
	"en":    {"magpie stays on {v} on this Mac", "Newer versions need macOS {needs} or newer, and this Mac has {have}. This version goes on working."},
	"zh":    {"magpie 在这台 Mac 上停在 {v}", "更新的版本需要 macOS {needs} 或更高，这台 Mac 是 {have}。现在这个版本可以继续用。"},
	"zh-TW": {"magpie 在這台 Mac 上停在 {v}", "更新的版本需要 macOS {needs} 或以上，這台 Mac 是 {have}。現在這個版本可以繼續用。"},
	"ja":    {"この Mac の magpie は {v} のままです", "新しいバージョンには macOS {needs} 以降が必要で、この Mac は {have} です。今のバージョンは引き続き使えます。"},
	"de":    {"magpie bleibt auf diesem Mac bei {v}", "Neuere Versionen brauchen macOS {needs} oder neuer, dieser Mac hat {have}. Diese Version funktioniert weiter."},
	"ko":    {"이 Mac의 magpie는 {v}에 머물러요", "새 버전에는 macOS {needs} 이상이 필요해요(이 Mac: {have}). 지금 버전은 계속 쓸 수 있어요."},
}

// heldText is the notification in the language (en, zh, zh-TW, ja, de or ko).
func heldText(lang string, h update.Held, version string) (title, body string) {
	w, ok := heldTexts[lang]
	if !ok {
		w = heldTexts["en"]
	}
	r := strings.NewReplacer("{v}", version, "{needs}", h.Needs, "{have}", h.Have)
	return r.Replace(w[0]), r.Replace(w[1])
}
