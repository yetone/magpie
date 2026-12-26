//go:build !nogui

package gui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/services/notifications"
	"github.com/yetone/magpie/internal/provider"
)

// A click on a check-in alert (join_xin on X) opens Usage at the account's
// card, where its check-in is; of several accounts of a provider at that
// provider's, of several providers the overview. A Linux dismissal opens
// nothing.
func TestCheckinAlertOpensItsCard(t *testing.T) {
	a := func(p, u string) provider.CheckinAlert { return provider.CheckinAlert{Provider: p, User: u} }
	for _, c := range []struct {
		goos   string
		as     []provider.CheckinAlert
		action string
		want   string
	}{
		{"darwin", []provider.CheckinAlert{a("acme", "a@example.com")}, notifications.DefaultActionIdentifier, "usage&tab=usage&provider=acme&card=acme%7Ca%40example.com"},
		{"windows", []provider.CheckinAlert{a("acme", "")}, notifications.DefaultActionIdentifier, "usage&tab=usage&provider=acme"},
		{"linux", []provider.CheckinAlert{a("acme", "x|y&z")}, linuxClick, "usage&tab=usage&provider=acme&card=acme%7Cx%7Cy%26z"},
		{"linux", []provider.CheckinAlert{a("acme", "ann")}, notifications.DefaultActionIdentifier, ""},
		{"darwin", []provider.CheckinAlert{a("acme", "ann"), a("acme", "bob")}, notifications.DefaultActionIdentifier, "usage&tab=usage&provider=acme"},
		{"darwin", []provider.CheckinAlert{a("acme", "ann"), a("other", "ann")}, notifications.DefaultActionIdentifier, "usage&tab=usage"},
	} {
		id := fmt.Sprintf("%s%d", checkinKind(c.as), time.Now().UnixNano())
		r := notifications.NotificationResponse{ID: id, ActionIdentifier: c.action}
		if got := clickView(c.goos, r); got != c.want {
			t.Errorf("clickView(%s, %s %s) = %q, want %q", c.goos, id, c.action, got, c.want)
		}
	}
}

// One account's notification names its provider, the account when it has a
// name here, and the vendor's reason, in every language.
func TestCheckinTextOfOne(t *testing.T) {
	al := func(outcome, reason string, plugin bool) provider.CheckinAlert {
		return provider.CheckinAlert{Provider: "acme", Name: "Acme", User: "13800138000", Account: "work", Outcome: outcome, Reason: reason, Plugin: plugin}
	}
	failed := al(provider.CheckinFailed, "busy", true)
	for _, c := range []struct {
		lang string
		a    provider.CheckinAlert
		want string
	}{
		{"en", failed, "Automatic check-in failed: busy"},
		{"en", al(provider.CheckinFailed, "", true), "Automatic check-in failed"},
		{"en", al(provider.CheckinCaptcha, "", true), "Check-in asks for a captcha; check in in its own app"},
		{"en", al(provider.CheckinCaptcha, "open Acme", true), "Check-in asks for a captcha: open Acme"},
		{"en", al(provider.CheckinCaptcha, "Turnstile token is empty", false), "Check-in asks for a captcha; check in in its own app"},
		{"en", al(provider.CheckinOwnApp, "", false), "Automatic check-in didn't work; check in in its own app"},
		{"en", al(provider.CheckinActionRequired, "accept the terms", true), "Check-in needs you to do something: accept the terms"},
		{"en", al(provider.CheckinActionRequired, "", true), "Check-in needs you to do something"},
		{"xx", failed, "Automatic check-in failed: busy"},
		{"zh", failed, "自动签到失败：busy"},
		{"zh", al(provider.CheckinCaptcha, "", true), "签到需要验证码，请在它自己的 App 里签到"},
		{"zh", al(provider.CheckinOwnApp, "", false), "自动签到没有成功，请在它自己的 App 里签到"},
		{"zh", al(provider.CheckinActionRequired, "同意条款", true), "签到需要你操作：同意条款"},
		{"zh-TW", failed, "自動簽到失敗：busy"},
		{"zh-TW", al(provider.CheckinActionRequired, "", true), "簽到需要你操作"},
		{"ja", failed, "自動チェックインに失敗しました：busy"},
		{"ja", al(provider.CheckinCaptcha, "", true), "チェックインに CAPTCHA が必要です。公式アプリでチェックインしてください"},
		{"de", failed, "Automatischer Check-in fehlgeschlagen: busy"},
		{"ko", failed, "자동 출석체크에 실패했어요: busy"},
	} {
		if title, body := checkinText(c.lang, []provider.CheckinAlert{c.a}); title != "Acme · work" || body != c.want {
			t.Errorf("%s %s: %q / %q, want %q", c.lang, c.a.Outcome, title, body, c.want)
		}
	}
	failed.Account = ""
	if title, body := checkinText("en", []provider.CheckinAlert{failed}); title != "Acme" || strings.Contains(title+body, "138") {
		t.Errorf("an account with no name here: %q / %q", title, body)
	}
	// every text in every language
	for lang, w := range checkinTexts {
		for i, s := range []string{w.failed, w.captcha, w.open, w.ownApp, w.action, w.why, w.many, w.acts, w.and, w.in, w.out} {
			if s == "" {
				t.Errorf("%s: text %d is missing", lang, i)
			}
		}
	}
	for _, lang := range []string{"en", "zh", "zh-TW", "ja", "de", "ko"} {
		if checkinTexts[lang].failed == "" {
			t.Errorf("no texts in %s", lang)
		}
	}
}

// A round's accounts are one notification that names their providers, and
// the accounts of a provider with several.
func TestCheckinTextOfSeveral(t *testing.T) {
	al := func(p, account, outcome string) provider.CheckinAlert {
		return provider.CheckinAlert{Provider: strings.ToLower(p), Name: p, Account: account, Outcome: outcome, Reason: "busy"}
	}
	f, act := provider.CheckinFailed, provider.CheckinActionRequired
	round := []provider.CheckinAlert{al("Acme", "", f), al("Beta", "home", f), al("Beta", "work", provider.CheckinCaptcha)}
	many := []provider.CheckinAlert{al("Acme", "a", f), al("Acme", "b", f), al("Acme", "c", f), al("Acme", "d", f), al("Acme", "", f), al("Beta", "", f), al("Beta", "", f)}
	for i := range 6 {
		many = append(many, al(fmt.Sprintf("P%d", i), "", f))
	}
	for _, c := range []struct {
		lang        string
		as          []provider.CheckinAlert
		title, body string
	}{
		{"en", round, "3 accounts couldn't be checked in automatically", "Acme, Beta (home, work)"},
		{"zh", round, "3 个账号没能自动签到", "Acme、Beta（home、work）"},
		{"zh-TW", round, "3 個帳號沒能自動簽到", "Acme、Beta（home、work）"},
		{"ja", round, "3 件のアカウントで自動チェックインできませんでした", "Acme、Beta（home、work）"},
		{"de", round, "3 Konten konnten nicht automatisch eingecheckt werden", "Acme, Beta (home, work)"},
		{"ko", round, "계정 3개를 자동으로 출석체크하지 못했어요", "Acme, Beta (home, work)"},
		{"en", many, "13 accounts couldn't be checked in automatically", "Acme (a, b, c, +2), Beta (2), P0, P1, P2, +3"},
		{"en", []provider.CheckinAlert{al("Acme", "", act), al("Beta", "", act)}, "2 accounts need you to do something to check in", "Acme, Beta"},
		{"zh", []provider.CheckinAlert{al("Acme", "", act), al("Beta", "", act)}, "2 个账号的签到需要你操作", "Acme、Beta"},
		{"zh", append([]provider.CheckinAlert{al("Zed", "", act)}, round...), "4 个账号没能自动签到", "Acme、Beta（home、work）\n签到需要你操作：Zed"},
	} {
		if title, body := checkinText(c.lang, c.as); title != c.title || body != c.body {
			t.Errorf("%s: %q / %q, want %q / %q", c.lang, title, body, c.title, c.body)
		}
	}
}
