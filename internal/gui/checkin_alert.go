package gui

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// checkinNotice is the id a check-in alert is notified under, followed by
// the card it is about ("" for several providers' accounts) and "|".
const checkinNotice = "magpie-checkin-"

// checkinKind is the start of the id the alerts as are notified under
// (sendAs puts the time after it): the account's card for one, the
// provider's for several of one provider.
func checkinKind(as []provider.CheckinAlert) string {
	id := ""
	for i, a := range as {
		switch {
		case i > 0 && a.Provider != as[0].Provider:
			return checkinNotice + "|"
		case len(as) == 1 && a.User != "":
			id = a.Provider + "|" + a.User
		default:
			id = a.Provider
		}
	}
	return checkinNotice + url.QueryEscape(id) + "|"
}

// checkinView is the page a click on a check-in alert opens, rest being its
// id after checkinNotice: Usage, at the account's card, which has the
// check-in's line and its Check in now.
func checkinView(rest string) string {
	id, _, _ := strings.Cut(rest, "|")
	id, err := url.QueryUnescape(id)
	if err != nil {
		id = ""
	}
	return quotaView(id)
}

// checkinWords are a check-in alert's texts in one language.
type checkinWords struct {
	failed  string // the vendor turned it down
	captcha string // it asks for a captcha
	open    string // where that is answered, when the vendor doesn't say
	ownApp  string // only the vendor's app checks in
	action  string // the user has to do something first
	why     string // before the vendor's reason
	many    string // %d accounts of a round
	acts    string // %d accounts, all waiting for the user
	and     string // between names
	in, out string // round a provider's accounts
}

var checkinTexts = map[string]checkinWords{
	"en": {"Automatic check-in failed", "Check-in asks for a captcha", "; check in in its own app", "Automatic check-in didn't work; check in in its own app",
		"Check-in needs you to do something", ": ", "%d accounts couldn't be checked in automatically", "%d accounts need you to do something to check in", ", ", " (", ")"},
	"zh": {"自动签到失败", "签到需要验证码", "，请在它自己的 App 里签到", "自动签到没有成功，请在它自己的 App 里签到",
		"签到需要你操作", "：", "%d 个账号没能自动签到", "%d 个账号的签到需要你操作", "、", "（", "）"},
	"zh-TW": {"自動簽到失敗", "簽到需要驗證碼", "，請在它自己的 App 裡簽到", "自動簽到沒有成功，請在它自己的 App 裡簽到",
		"簽到需要你操作", "：", "%d 個帳號沒能自動簽到", "%d 個帳號的簽到需要你操作", "、", "（", "）"},
	"ja": {"自動チェックインに失敗しました", "チェックインに CAPTCHA が必要です", "。公式アプリでチェックインしてください", "自動チェックインできませんでした。公式アプリでチェックインしてください",
		"チェックインには操作が必要です", "：", "%d 件のアカウントで自動チェックインできませんでした", "%d 件のアカウントでチェックインに操作が必要です", "、", "（", "）"},
	"de": {"Automatischer Check-in fehlgeschlagen", "Der Check-in verlangt ein Captcha", "; bitte in der eigenen App einchecken", "Automatischer Check-in nicht möglich; bitte in der eigenen App einchecken",
		"Der Check-in erfordert eine Aktion von Ihnen", ": ", "%d Konten konnten nicht automatisch eingecheckt werden", "Der Check-in von %d Konten erfordert eine Aktion von Ihnen", ", ", " (", ")"},
	"ko": {"자동 출석체크에 실패했어요", "출석체크에 캡차가 필요해요", ". 해당 앱에서 직접 출석체크해 주세요", "자동 출석체크를 하지 못했어요. 해당 앱에서 직접 출석체크해 주세요",
		"출석체크를 하려면 직접 처리해야 해요", ": ", "계정 %d개를 자동으로 출석체크하지 못했어요", "계정 %d개는 출석체크를 하려면 직접 처리해야 해요", ", ", " (", ")"},
}

// checkinText is the notification of as, the alerts of one round, in the
// language (en, zh, zh-TW, ja, de or ko): one account with the vendor's
// reason, several by their providers, those that wait for the user on a
// line of their own.
func checkinText(lang string, as []provider.CheckinAlert) (title, body string) {
	w, ok := checkinTexts[lang]
	if !ok {
		w = checkinTexts["en"]
	}
	if len(as) == 1 {
		return w.one(as[0])
	}
	var failed, acts []provider.CheckinAlert
	for _, a := range as {
		if a.Outcome == provider.CheckinActionRequired {
			acts = append(acts, a)
		} else {
			failed = append(failed, a)
		}
	}
	if len(failed) == 0 {
		return fmt.Sprintf(w.acts, len(as)), w.names(acts)
	}
	title, body = fmt.Sprintf(w.many, len(as)), w.names(failed)
	if len(acts) > 0 {
		body += "\n" + w.action + w.why + w.names(acts)
	}
	return title, body
}

func (w checkinWords) one(a provider.CheckinAlert) (title, body string) {
	title = a.Name
	if a.Account != "" {
		title += " · " + a.Account
	}
	switch a.Outcome {
	case provider.CheckinOwnApp:
		return title, w.ownApp
	case provider.CheckinCaptcha:
		// a plugin's own words say where to answer it (captchaSaid in app.js)
		if a.Reason == "" || !a.Plugin {
			return title, w.captcha + w.open
		}
		body = w.captcha
	case provider.CheckinActionRequired:
		body = w.action
	default:
		body = w.failed
	}
	if a.Reason != "" {
		body += w.why + a.Reason
	}
	return title, body
}

// checkinNames and checkinProviders are the most accounts of a provider and
// the most providers a notification names; the rest are counted.
const checkinNames, checkinProviders = 3, 5

// names is as's providers, each once in the order they come, with its
// accounts after it where they have names here.
func (w checkinWords) names(as []provider.CheckinAlert) string {
	type prov struct {
		name  string
		n     int
		accts []string
	}
	var ps []*prov
	at := map[string]*prov{}
	for _, a := range as {
		p := at[a.Provider]
		if p == nil {
			p = &prov{name: a.Name}
			at[a.Provider] = p
			ps = append(ps, p)
		}
		p.n++
		if a.Account != "" && len(p.accts) < checkinNames {
			p.accts = append(p.accts, a.Account)
		}
	}
	var out []string
	for i, p := range ps {
		if i == checkinProviders {
			out = append(out, fmt.Sprintf("+%d", len(ps)-i))
			break
		}
		s := p.name
		switch more := p.n - len(p.accts); {
		case len(p.accts) == 0 && p.n > 1:
			s += fmt.Sprintf("%s%d%s", w.in, p.n, w.out)
		case len(p.accts) > 0 && more > 0:
			s += w.in + strings.Join(append(p.accts, fmt.Sprintf("+%d", more)), w.and) + w.out
		case len(p.accts) > 0:
			s += w.in + strings.Join(p.accts, w.and) + w.out
		}
		out = append(out, s)
	}
	return strings.Join(out, w.and)
}
