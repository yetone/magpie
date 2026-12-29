package gui

import (
	"fmt"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/uilang"
)

// trayZh is the tray menu in Chinese; the page has its own words
// (i18n.js), and these few are all the menu and the icon's tooltip show
// (#301).
var trayZh = map[string]string{
	"Restart magpie":                       "重启 magpie",
	"Open magpie":                          "打开 magpie",
	"Version %s":                           "版本 %s",
	"Restart to Update":                    "重启以更新",
	"Restart to Update to %s":              "重启以更新到 %s",
	"Quit magpie":                          "退出 magpie",
	"Restart Now to Update":                "立即重启以更新",
	"Restart Now to Update (%d in flight)": "立即重启以更新（%d 个进行中）",
	// the gateway paused from the menu (gatewaypause.go)
	"Lightweight mode": "轻量模式",
	"Pause Gateway":    "暂停网关",
	"Resume Gateway":   "恢复网关",
	// the tray icon's tooltip (trayusage.go; yi_time on Discord)
	"%s used":                             "已用 %s",
	"%s left":                             "剩余 %s",
	"pace %s":                             "增速 %s",
	"resets in %s":                        "%s 后重置",
	"reset at %s, not read since":         "%s 已重置，之后还没读过",
	"%dd %dh":                             "%d 天 %d 小时",
	"%dh %dm":                             "%d 小时 %d 分",
	"%dm":                                 "%d 分钟",
	"as of %s, couldn't be read just now": "截至 %s，暂时无法获取最新额度",
	"Jan 2 15:04":                         "1月2日 15:04",
	"Today in magpie":                     "magpie 今日",
	"Last 7 days in magpie":               "magpie 近 7 天",
	"%d requests":                         "%d 个请求",
	"%d request":                          "%d 个请求",
	", %d with no known price":            "，其中 %d 个没有已知价格",
	"%s in":                               "输入 %s",
	"%s out":                              "输出 %s",
	"%s cached":                           "缓存 %s",
	"%s tokens (%s)":                      "%s token（%s）",
	"Today: no requests yet":              "今天：还没有请求",
	"Today: %s":                           "今天：%s",
	// the tooltip's warning (trayEgressTip)
	"Claude's way out to the internet is in %s, outside Anthropic's supported regions": "Claude 的网络出口在 %s，不在 Anthropic 支持的地区内",
	"Claude's way out to the internet is %s, outside the ways out you allowed":         "Claude 的网络出口在 %s，不在你允许的出口内",

	// a ticked card magpie reads no usage of (trayWithheld, plugins#1761)
	"magpie doesn't read its usage: reading it can get the account suspended": "magpie 不读取它的额度：读取可能导致账号被封",
	"magpie reads its usage only when you refresh it":                         "magpie 只在你刷新时读取它的额度",
}

// trayZhTW is the tray menu in Traditional Chinese, with Taiwan's words.
var trayZhTW = map[string]string{
	"Restart magpie":                       "重新啟動 magpie",
	"Open magpie":                          "開啟 magpie",
	"Version %s":                           "版本 %s",
	"Restart to Update":                    "重新啟動以更新",
	"Restart to Update to %s":              "重新啟動以更新到 %s",
	"Quit magpie":                          "結束 magpie",
	"Restart Now to Update":                "立即重新啟動以更新",
	"Restart Now to Update (%d in flight)": "立即重新啟動以更新（%d 個進行中）",
	// the gateway paused from the menu (gatewaypause.go)
	"Lightweight mode": "輕量模式",
	"Pause Gateway":    "暫停閘道",
	"Resume Gateway":   "恢復閘道",
	// the tray icon's tooltip (trayusage.go; yi_time on Discord)
	"%s used":                             "已用 %s",
	"%s left":                             "剩餘 %s",
	"pace %s":                             "增速 %s",
	"resets in %s":                        "%s 後重設",
	"reset at %s, not read since":         "%s 已重設，之後還沒讀過",
	"%dd %dh":                             "%d 天 %d 小時",
	"%dh %dm":                             "%d 小時 %d 分",
	"%dm":                                 "%d 分鐘",
	"as of %s, couldn't be read just now": "截至 %s，暫時無法取得最新額度",
	"Jan 2 15:04":                         "1月2日 15:04",
	"Today in magpie":                     "magpie 今日",
	"Last 7 days in magpie":               "magpie 近 7 天",
	"%d requests":                         "%d 個請求",
	"%d request":                          "%d 個請求",
	", %d with no known price":            "，其中 %d 個沒有已知價格",
	"%s in":                               "輸入 %s",
	"%s out":                              "輸出 %s",
	"%s cached":                           "快取 %s",
	"%s tokens (%s)":                      "%s token（%s）",
	"Today: no requests yet":              "今天：還沒有請求",
	"Today: %s":                           "今天：%s",
	// the tooltip's warning (trayEgressTip)
	"Claude's way out to the internet is in %s, outside Anthropic's supported regions": "Claude 的網路出口在 %s，不在 Anthropic 支援的地區內",
	"Claude's way out to the internet is %s, outside the ways out you allowed":         "Claude 的網路出口在 %s，不在你允許的出口內",

	// a ticked card magpie reads no usage of (trayWithheld, plugins#1761)
	"magpie doesn't read its usage: reading it can get the account suspended": "magpie 不讀取它的額度：讀取可能導致帳號被停權",
	"magpie reads its usage only when you refresh it":                         "magpie 只在你重新整理時讀取它的額度",
}

// trayJa is the tray menu in Japanese.
var trayJa = map[string]string{
	"Restart magpie":                       "magpie を再起動",
	"Open magpie":                          "magpie を開く",
	"Version %s":                           "バージョン %s",
	"Restart to Update":                    "再起動してアップデート",
	"Restart to Update to %s":              "再起動して %s にアップデート",
	"Quit magpie":                          "magpie を終了",
	"Restart Now to Update":                "今すぐ再起動してアップデート",
	"Restart Now to Update (%d in flight)": "今すぐ再起動してアップデート（%d 件処理中）",
	// the gateway paused from the menu (gatewaypause.go)
	"Lightweight mode": "軽量モード",
	"Pause Gateway":    "ゲートウェイを一時停止",
	"Resume Gateway":   "ゲートウェイを再開",
	// the tray icon's tooltip (trayusage.go; yi_time on Discord)
	"%s used":                             "使用済み %s",
	"%s left":                             "残り %s",
	"pace %s":                             "増え方 %s",
	"resets in %s":                        "%s 後にリセット",
	"reset at %s, not read since":         "%s にリセット、以降は未取得",
	"%dd %dh":                             "%d日 %d時間",
	"%dh %dm":                             "%d時間 %d分",
	"%dm":                                 "%d分",
	"as of %s, couldn't be read just now": "%s 時点、現在は読み取れません",
	"Jan 2 15:04":                         "1月2日 15:04",
	"Today in magpie":                     "magpie の今日",
	"Last 7 days in magpie":               "magpie の過去 7 日間",
	"%d requests":                         "%d 件のリクエスト",
	"%d request":                          "%d 件のリクエスト",
	", %d with no known price":            "、うち %d 件は価格不明",
	"%s in":                               "入力 %s",
	"%s out":                              "出力 %s",
	"%s cached":                           "キャッシュ %s",
	"%s tokens (%s)":                      "%s トークン（%s）",
	"Today: no requests yet":              "今日：まだリクエストはありません",
	"Today: %s":                           "今日：%s",
	// the tooltip's warning (trayEgressTip)
	"Claude's way out to the internet is in %s, outside Anthropic's supported regions": "Claude のネットワーク出口が %s にあり、Anthropic のサポート対象地域外です",
	"Claude's way out to the internet is %s, outside the ways out you allowed":         "Claude のネットワーク出口が %s にあり、許可した出口に含まれていません",

	// a ticked card magpie reads no usage of (trayWithheld, plugins#1761)
	"magpie doesn't read its usage: reading it can get the account suspended": "magpie はこの利用枠を読み取りません：読み取るとアカウントが停止されるおそれがあります",
	"magpie reads its usage only when you refresh it":                         "magpie はこの利用枠を更新したときだけ読み取ります",
}

// trayDe is the tray menu in German.
var trayDe = map[string]string{
	"Restart magpie":                       "magpie neu starten",
	"Open magpie":                          "magpie öffnen",
	"Version %s":                           "Version %s",
	"Restart to Update":                    "Zum Aktualisieren neu starten",
	"Restart to Update to %s":              "Zum Aktualisieren auf %s neu starten",
	"Quit magpie":                          "magpie beenden",
	"Restart Now to Update":                "Jetzt neu starten und aktualisieren",
	"Restart Now to Update (%d in flight)": "Jetzt neu starten und aktualisieren (%d laufend)",
	// the gateway paused from the menu (gatewaypause.go)
	"Lightweight mode": "Ressourcensparmodus",
	"Pause Gateway":    "Zugangspunkt pausieren",
	"Resume Gateway":   "Zugangspunkt fortsetzen",
	// the tray icon's tooltip (trayusage.go; yi_time on Discord)
	"%s used":                             "%s verbraucht",
	"%s left":                             "%s übrig",
	"pace %s":                             "Tempo %s",
	"resets in %s":                        "Reset in %s",
	"reset at %s, not read since":         "Reset %s, seitdem nicht gelesen",
	"%dd %dh":                             "%d T %d h",
	"%dh %dm":                             "%d h %d min",
	"%dm":                                 "%d min",
	"as of %s, couldn't be read just now": "Stand %s, konnte gerade nicht gelesen werden",
	"Jan 2 15:04":                         "2.1. 15:04",
	"Today in magpie":                     "Heute in magpie",
	"Last 7 days in magpie":               "Letzte 7 Tage in magpie",
	"%d requests":                         "%d Anfragen",
	"%d request":                          "%d Anfrage",
	", %d with no known price":            ", %d ohne bekannten Preis",
	"%s in":                               "%s Eingabe",
	"%s out":                              "%s Ausgabe",
	"%s cached":                           "%s Cache",
	"%s tokens (%s)":                      "%s Token (%s)",
	"Today: no requests yet":              "Heute: noch keine Anfragen",
	"Today: %s":                           "Heute: %s",
	// the tooltip's warning (trayEgressTip)
	"Claude's way out to the internet is in %s, outside Anthropic's supported regions": "Claudes Weg ins Internet führt über %s, außerhalb der von Anthropic unterstützten Regionen",
	"Claude's way out to the internet is %s, outside the ways out you allowed":         "Claudes Weg ins Internet führt über %s, keinen der von dir erlaubten Ausgänge",

	// a ticked card magpie reads no usage of (trayWithheld, plugins#1761)
	"magpie doesn't read its usage: reading it can get the account suspended": "magpie liest dieses Kontingent nicht: Das Lesen kann das Konto sperren lassen",
	"magpie reads its usage only when you refresh it":                         "magpie liest dieses Kontingent nur, wenn du es aktualisierst",
}

// trayKo is the tray menu in Korean.
var trayKo = map[string]string{
	"Restart magpie":                       "magpie 재시작",
	"Open magpie":                          "magpie 열기",
	"Version %s":                           "버전 %s",
	"Restart to Update":                    "재시작하여 업데이트",
	"Restart to Update to %s":              "재시작하여 %s 버전으로 업데이트",
	"Quit magpie":                          "magpie 종료",
	"Restart Now to Update":                "지금 재시작하여 업데이트",
	"Restart Now to Update (%d in flight)": "지금 재시작하여 업데이트 (%d개 진행 중)",
	// the gateway paused from the menu (gatewaypause.go)
	"Lightweight mode": "경량 모드",
	"Pause Gateway":    "게이트웨이 일시 중지",
	"Resume Gateway":   "게이트웨이 재개",
	// the tray icon's tooltip (trayusage.go; yi_time on Discord)
	"%s used":                             "%s 사용됨",
	"%s left":                             "%s 남음",
	"pace %s":                             "소진 속도 %s",
	"resets in %s":                        "%s 후 초기화",
	"reset at %s, not read since":         "%s에 초기화됨, 이후 아직 읽지 않음",
	"%dd %dh":                             "%d일 %d시간",
	"%dh %dm":                             "%d시간 %d분",
	"%dm":                                 "%d분",
	"as of %s, couldn't be read just now": "%s 기준, 방금은 읽지 못했어요",
	"Jan 2 15:04":                         "1월 2일 15:04",
	"Today in magpie":                     "오늘 magpie 사용량",
	"Last 7 days in magpie":               "최근 7일 magpie 사용량",
	"%d requests":                         "request %d개",
	"%d request":                          "request %d개",
	", %d with no known price":            ", 그중 %d개는 단가를 알 수 없음",
	"%s in":                               "입력 %s",
	"%s out":                              "출력 %s",
	"%s cached":                           "캐시 %s",
	"%s tokens (%s)":                      "%s 토큰 (%s)",
	"Today: no requests yet":              "오늘: 아직 request가 없어요",
	"Today: %s":                           "오늘: %s",
	// the tooltip's warning (trayEgressTip)
	"Claude's way out to the internet is in %s, outside Anthropic's supported regions": "Claude의 인터넷 출구가 %s에 있어 Anthropic 지원 지역 밖이에요",
	"Claude's way out to the internet is %s, outside the ways out you allowed":         "Claude의 인터넷 출구가 허용한 출구 밖이에요: %s",

	// a ticked card magpie reads no usage of (trayWithheld, plugins#1761)
	"magpie doesn't read its usage: reading it can get the account suspended": "magpie는 이 사용량을 읽지 않아요: 읽으면 계정이 정지될 수 있어요",
	"magpie reads its usage only when you refresh it":                         "magpie는 새로 고침할 때만 이 사용량을 읽어요",
}

// trayWords are the tray menu's and the tray icon's tooltip's
// translations by language.
var trayWords = map[string]map[string]string{"zh": trayZh, "zh-TW": trayZhTW, "ja": trayJa, "de": trayDe, "ko": trayKo}

// onLight ticks the tray menu's Lightweight mode, or unticks it, when that
// setting changes, whoever saved it; nil where there is no tray.
var onLight func()

// setLightweight saves lightweight mode on or off, as its line in the tray
// menu does: without opening Settings (LockUrLep on X). The rest follows it
// as it does a save of the page's (settings_follow.go).
func setLightweight(on bool) error {
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Lightweight = &on
		return nil
	}); err != nil {
		return err
	}
	settingsFollowed.look()
	return nil
}

// onLang relabels the tray menu when the Settings page changes the
// language; set by the process that has the tray.
var onLang func()

// trayLang is the language the tray menu is in, as the page picks its own
// (uilang.Pick).
func trayLang(pref string, system func() string) string { return uilang.Pick(pref, system) }

// systemLang is the system's language (uilang.System).
func systemLang() string { return uilang.System() }

// notesLang is the language release notes are asked in for lang: there are
// no German or Korean ones, so those ask for the English, and Traditional
// Chinese asks for the Chinese ones.
func notesLang(lang string) string {
	switch lang {
	case "de", "ko":
		return "en"
	case "zh-TW":
		return "zh"
	}
	return lang
}

// trayText is a menu line in the language, English where it has none.
func trayText(lang, key string, args ...any) string {
	if s, ok := trayWords[lang][key]; ok {
		key = s
	}
	if len(args) == 0 {
		return key
	}
	return fmt.Sprintf(key, args...)
}

// trayLabels are the tray menu's lines: open, light (lightweight mode, a
// ticked line), pause (the gateway's, or its resume), version, restart and
// quit.
type trayLabels struct{ open, light, pause, version, restart, quit string }

// trayMenuLabels are the lines in the language; update is the version
// waiting for a restart, if there is one; paused, the gateway is.
func trayMenuLabels(lang, version, update string, paused bool) trayLabels {
	l := trayLabels{
		open:    trayText(lang, "Open magpie"),
		light:   trayText(lang, "Lightweight mode"),
		pause:   trayText(lang, "Pause Gateway"),
		version: trayText(lang, "Version %s", version),
		// no update waiting: magpie restarts as it is (restart.go)
		restart: trayText(lang, "Restart magpie"),
		quit:    trayText(lang, "Quit magpie"),
	}
	if update != "" {
		l.restart = trayText(lang, "Restart to Update to %s", update)
	}
	if paused {
		l.pause = trayText(lang, "Resume Gateway")
	}
	return l
}

// trayRestartNow is the restart item while a restart waits for the
// gateway (#577): a click restarts at once, cutting short what b has in
// flight.
func trayRestartNow(lang string, b gateway.Busy) string {
	if n := b.Requests + b.Tools; n > 0 {
		return trayText(lang, "Restart Now to Update (%d in flight)", n)
	}
	return trayText(lang, "Restart Now to Update")
}
