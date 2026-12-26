package gui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// onAlerts is told when the Settings page turns a usage or balance alert
// on, for the process that notifies to ask the system's leave to and look
// at once; set by the process that has the tray.
var onAlerts func()

// notifyProblem says why magpie's notifications can't be shown, "" when
// they can or it isn't known: "denied" (turned off for magpie in the
// system's settings) or "unavailable" (a build or desktop without them).
// Set by the process that has the tray.
var notifyProblem func() string

var (
	hoursName = lazyre.New(`^(\d+) hours?$`)
	daysName  = lazyre.New(`^(\d+) days?$`)
)

// alertWin is a's window as named in a language by in: a quota group's
// name as the user typed it, never taken for a word to translate (a group
// named "Monthly" is not 每月; winName in app.js)
func alertWin(a provider.QuotaAlert, in func(string) string) string {
	if a.Group {
		return a.Window
	}
	return in(a.Window)
}

// alertWindowZh is a window's name in Chinese, as the page's i18n.js has
// the common ones; one it doesn't know stays as the vendor named it.
func alertWindowZh(name string) string {
	if m := hoursName.FindStringSubmatch(name); m != nil {
		return m[1] + " 小时"
	}
	if m := daysName.FindStringSubmatch(name); m != nil {
		return m[1] + " 天"
	}
	switch name {
	case "Weekly":
		return "每周"
	case "Monthly":
		return "每月"
	case "Daily":
		return "每日"
	}
	return name
}

// alertWindowZhTW is alertWindowZh in Traditional Chinese, a window
// being a 時段 as the page's zh-TW calls it.
func alertWindowZhTW(name string) string {
	if m := hoursName.FindStringSubmatch(name); m != nil {
		return m[1] + " 小時"
	}
	if m := daysName.FindStringSubmatch(name); m != nil {
		return m[1] + " 天"
	}
	switch name {
	case "Weekly":
		return "每週"
	case "Monthly":
		return "每月"
	case "Daily":
		return "每日"
	}
	return name
}

// alertClockZhTW is alertClockZh in Traditional Chinese.
func alertClockZhTW(at, now time.Time) string {
	return zhClock(at, now, [...]string{"週日", "週一", "週二", "週三", "週四", "週五", "週六"})
}

// alertClockZh is provider.ResetClock in Chinese.
func alertClockZh(at, now time.Time) string {
	return zhClock(at, now, [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"})
}

// zhClock is provider.ResetClock in Chinese with these weekday names.
func zhClock(at, now time.Time, weekdays [7]string) string {
	loc := settings.Location()
	at, now = at.In(loc), now.In(loc)
	day := func(t time.Time) time.Time { y, m, d := t.Date(); return time.Date(y, m, d, 0, 0, 0, 0, loc) }
	switch days := int(math.Round(day(at).Sub(day(now)).Hours() / 24)); {
	case days <= 0:
		return at.Format("15:04")
	case days == 1:
		return "明天 " + at.Format("15:04")
	case days < 7:
		return weekdays[at.Weekday()] + " " + at.Format("15:04")
	}
	return fmt.Sprintf("%d月%d日 %s", at.Month(), at.Day(), at.Format("15:04"))
}

// alertWindowJa is a window's name in Japanese, as alertWindowZh.
func alertWindowJa(name string) string {
	if m := hoursName.FindStringSubmatch(name); m != nil {
		return m[1] + " 時間"
	}
	if m := daysName.FindStringSubmatch(name); m != nil {
		return m[1] + " 日"
	}
	switch name {
	case "Weekly":
		return "週間"
	case "Monthly":
		return "月間"
	case "Daily":
		return "日次"
	}
	return name
}

// alertClockJa is provider.ResetClock in Japanese.
func alertClockJa(at, now time.Time) string {
	loc := settings.Location()
	at, now = at.In(loc), now.In(loc)
	day := func(t time.Time) time.Time { y, m, d := t.Date(); return time.Date(y, m, d, 0, 0, 0, 0, loc) }
	switch days := int(math.Round(day(at).Sub(day(now)).Hours() / 24)); {
	case days <= 0:
		return at.Format("15:04")
	case days == 1:
		return "明日 " + at.Format("15:04")
	case days < 7:
		return [...]string{"日曜", "月曜", "火曜", "水曜", "木曜", "金曜", "土曜"}[at.Weekday()] + " " + at.Format("15:04")
	}
	return fmt.Sprintf("%d月%d日 %s", at.Month(), at.Day(), at.Format("15:04"))
}

// alertWindowDe is a window's name in German; one it doesn't know stays as
// the vendor named it.
func alertWindowDe(name string) string {
	if m := hoursName.FindStringSubmatch(name); m != nil {
		if m[1] == "1" {
			return "1 Stunde"
		}
		return m[1] + " Stunden"
	}
	if m := daysName.FindStringSubmatch(name); m != nil {
		if m[1] == "1" {
			return "1 Tag"
		}
		return m[1] + " Tage"
	}
	switch name {
	case "Weekly":
		return "Wöchentlich"
	case "Monthly":
		return "Monatlich"
	case "Daily":
		return "Täglich"
	}
	return name
}

// alertClockDe is provider.ResetClock in German.
func alertClockDe(at, now time.Time) string {
	loc := settings.Location()
	at, now = at.In(loc), now.In(loc)
	day := func(t time.Time) time.Time { y, m, d := t.Date(); return time.Date(y, m, d, 0, 0, 0, 0, loc) }
	switch days := int(math.Round(day(at).Sub(day(now)).Hours() / 24)); {
	case days <= 0:
		return "um " + at.Format("15:04")
	case days == 1:
		return "morgen um " + at.Format("15:04")
	case days < 7:
		return [...]string{"So.", "Mo.", "Di.", "Mi.", "Do.", "Fr.", "Sa."}[at.Weekday()] + " um " + at.Format("15:04")
	}
	return at.Format("2.1. um 15:04")
}

// alertWindowKo is a window's name in Korean, as alertWindowZh.
func alertWindowKo(name string) string {
	if m := hoursName.FindStringSubmatch(name); m != nil {
		return m[1] + "시간"
	}
	if m := daysName.FindStringSubmatch(name); m != nil {
		return m[1] + "일"
	}
	switch name {
	case "Weekly":
		return "주간"
	case "Monthly":
		return "월간"
	case "Daily":
		return "일간"
	}
	return name
}

// alertClockKo is provider.ResetClock in Korean.
func alertClockKo(at, now time.Time) string {
	loc := settings.Location()
	at, now = at.In(loc), now.In(loc)
	day := func(t time.Time) time.Time { y, m, d := t.Date(); return time.Date(y, m, d, 0, 0, 0, 0, loc) }
	switch days := int(math.Round(day(at).Sub(day(now)).Hours() / 24)); {
	case days <= 0:
		return at.Format("15:04")
	case days == 1:
		return "내일 " + at.Format("15:04")
	case days < 7:
		return [...]string{"일요일", "월요일", "화요일", "수요일", "목요일", "금요일", "토요일"}[at.Weekday()] + " " + at.Format("15:04")
	}
	return fmt.Sprintf("%d월 %d일 %s", at.Month(), at.Day(), at.Format("15:04"))
}

// alertText is a usage alert as a notification says it, in the language
// (en, zh, zh-TW, ja, de or ko): the card, and what reached the line. left says a
// window by how much of it is left, as the Usage page does when set to.
func alertText(lang string, a provider.QuotaAlert, bal float64, left bool, now time.Time) (title, body string) {
	title = a.Name
	if a.User != "" {
		title += " · " + provider.AccountAlerted(a.Provider, a.User) // as its card names it (#4416), a phone number cut
	}
	if a.Kind != "" {
		return title, reminderText(lang, a, now)
	}
	if a.Window == "" {
		line := strconv.FormatFloat(bal, 'f', -1, 64)
		switch lang {
		case "zh":
			return title, fmt.Sprintf("余额已降至 %s（提醒线 %s）", a.Balance, line)
		case "zh-TW":
			return title, fmt.Sprintf("餘額已降至 %s（提醒線 %s）", a.Balance, line)
		case "ja":
			return title, fmt.Sprintf("残高が %s まで減りました（通知ライン %s）", a.Balance, line)
		case "de":
			return title, fmt.Sprintf("Guthaben auf %s gesunken (Warnschwelle %s)", a.Balance, line)
		case "ko":
			return title, fmt.Sprintf("잔액이 %s까지 줄었어요 (알림 기준 %s)", a.Balance, line)
		}
		return title, fmt.Sprintf("Balance down to %s (alert at %s)", a.Balance, line)
	}
	n := a.Used
	if left {
		n = max(0, 100-n)
	}
	pct := strconv.FormatFloat(math.Round(n*10)/10, 'f', -1, 64) + "%"
	if lang == "zh" {
		body = fmt.Sprintf("%s窗口已用 %s", alertWin(a, alertWindowZh), pct)
		if left {
			body = fmt.Sprintf("%s窗口剩余 %s", alertWin(a, alertWindowZh), pct)
		}
		if a.ResetsAt != nil {
			body += "，" + alertClockZh(*a.ResetsAt, now) + " 重置"
		}
		return title, body
	}
	if lang == "zh-TW" {
		body = fmt.Sprintf("%s時段已用 %s", alertWin(a, alertWindowZhTW), pct)
		if left {
			body = fmt.Sprintf("%s時段剩餘 %s", alertWin(a, alertWindowZhTW), pct)
		}
		if a.ResetsAt != nil {
			body += "，" + alertClockZhTW(*a.ResetsAt, now) + " 重置"
		}
		return title, body
	}
	if lang == "ja" {
		body = fmt.Sprintf("%s枠を %s 使用", alertWin(a, alertWindowJa), pct)
		if left {
			body = fmt.Sprintf("%s枠の残り %s", alertWin(a, alertWindowJa), pct)
		}
		if a.ResetsAt != nil {
			body += "、" + alertClockJa(*a.ResetsAt, now) + " にリセット"
		}
		return title, body
	}
	if lang == "de" {
		pct = strings.Replace(pct, ".", ",", 1) // German decimal comma
		body = fmt.Sprintf("%s: %s verbraucht", alertWin(a, alertWindowDe), pct)
		if left {
			body = fmt.Sprintf("%s: %s übrig", alertWin(a, alertWindowDe), pct)
		}
		if a.ResetsAt != nil {
			body += ", Zurücksetzung " + alertClockDe(*a.ResetsAt, now)
		}
		return title, body
	}
	if lang == "ko" {
		body = fmt.Sprintf("%s 사용량 %s 사용됨", alertWin(a, alertWindowKo), pct)
		if left {
			body = fmt.Sprintf("%s 사용량 %s 남음", alertWin(a, alertWindowKo), pct)
		}
		if a.ResetsAt != nil {
			body += ", " + alertClockKo(*a.ResetsAt, now) + "에 초기화"
		}
		return title, body
	}
	body = fmt.Sprintf("%s: %s used", a.Window, pct)
	if left {
		body = fmt.Sprintf("%s: %s left", a.Window, pct)
	}
	if a.ResetsAt != nil {
		body += ", resets " + provider.ResetClock(*a.ResetsAt, now)
	}
	return title, body
}

// reminderText is a reset reminder's line (#720): a long window renewing
// soon with much of it left, or reset credits about to run out unused.
func reminderText(lang string, a provider.QuotaAlert, now time.Time) string {
	if a.ResetsAt == nil {
		return ""
	}
	at := *a.ResetsAt
	if a.Kind == "lapses" {
		n := strconv.FormatFloat(math.Round(a.Amount*100)/100, 'f', -1, 64)
		if u := a.Unit; u != "" {
			if u == "credits" {
				u = map[string]string{"zh": "积分", "zh-TW": "點數", "ja": "クレジット", "de": "Credits", "ko": "크레딧"}[lang]
				if u == "" {
					u = "credits"
				}
			}
			n += " " + u
		}
		switch lang {
		case "zh":
			return fmt.Sprintf("%s还剩 %s，将于 %s 过期，记得用掉", alertWin(a, alertWindowZh), n, alertClockZh(at, now))
		case "zh-TW":
			return fmt.Sprintf("%s還剩 %s，將於 %s 過期，記得用掉", alertWin(a, alertWindowZhTW), n, alertClockZhTW(at, now))
		case "ja":
			return fmt.Sprintf("%sが %s 残っています、%s に期限切れになります", alertWin(a, alertWindowJa), n, alertClockJa(at, now))
		case "de":
			return fmt.Sprintf("%s: noch %s übrig, verfällt %s", alertWin(a, alertWindowDe), strings.Replace(n, ".", ",", 1), alertClockDe(at, now))
		case "ko":
			return fmt.Sprintf("%s %s 남음, %s에 만료. 그 전에 사용하세요", alertWin(a, alertWindowKo), n, alertClockKo(at, now))
		}
		return fmt.Sprintf("%s: %s left, expiring %s — use it before then", a.Window, n, provider.ResetClock(at, now))
	}
	if a.Kind == "expires" {
		switch lang {
		case "zh":
			return fmt.Sprintf("%d 张重置卡尚未使用，将于 %s 过期", a.Credits, alertClockZh(at, now))
		case "zh-TW":
			return fmt.Sprintf("%d 張重置卡尚未使用，將於 %s 過期", a.Credits, alertClockZhTW(at, now))
		case "ja":
			return fmt.Sprintf("未使用のリセット %d 回分が %s に期限切れになります", a.Credits, alertClockJa(at, now))
		case "de":
			return fmt.Sprintf("%d ungenutzte Resets verfallen %s", a.Credits, alertClockDe(at, now))
		case "ko":
			return fmt.Sprintf("사용하지 않은 초기화권 %d개가 %s에 만료돼요", a.Credits, alertClockKo(at, now))
		}
		if a.Credits == 1 {
			return "1 reset unused, expiring " + provider.ResetClock(at, now)
		}
		return fmt.Sprintf("%d resets unused, expiring %s", a.Credits, provider.ResetClock(at, now))
	}
	pct := strconv.FormatFloat(math.Round(max(0, 100-a.Used)*10)/10, 'f', -1, 64) + "%"
	switch lang {
	case "zh":
		return fmt.Sprintf("%s窗口还剩 %s，%s 重置，记得用掉", alertWin(a, alertWindowZh), pct, alertClockZh(at, now))
	case "zh-TW":
		return fmt.Sprintf("%s時段還剩 %s，%s 重置，記得用掉", alertWin(a, alertWindowZhTW), pct, alertClockZhTW(at, now))
	case "ja":
		return fmt.Sprintf("%s枠が %s 残っています、%s にリセット", alertWin(a, alertWindowJa), pct, alertClockJa(at, now))
	case "de":
		return fmt.Sprintf("%s: noch %s übrig, Zurücksetzung %s", alertWin(a, alertWindowDe), strings.Replace(pct, ".", ",", 1), alertClockDe(at, now))
	case "ko":
		return fmt.Sprintf("%s 사용량 %s 남음, %s에 초기화. 그 전에 사용하세요", alertWin(a, alertWindowKo), pct, alertClockKo(at, now))
	}
	return fmt.Sprintf("%s: %s left, renews %s — use it before then", a.Window, pct, provider.ResetClock(at, now))
}
