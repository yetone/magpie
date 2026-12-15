package gui

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

func TestAlertText(t *testing.T) {
	now := time.Date(2026, 10, 1, 9, 0, 0, 0, time.Local)
	reset := time.Date(2026, 10, 1, 14, 30, 0, 0, time.Local)
	w := provider.QuotaAlert{Provider: "claude", Name: "Claude Code", User: "a@b.c", Window: "5 hours", Used: 82.34, ResetsAt: &reset}
	b := provider.QuotaAlert{Provider: "deepseek", Name: "DeepSeek", Balance: "¥4.20"}
	for _, c := range []struct {
		lang        string
		a           provider.QuotaAlert
		left        bool
		title, body string
	}{
		{"en", w, false, "Claude Code · a@b.c", "5 hours: 82.3% used, resets 14:30"},
		{"en", w, true, "Claude Code · a@b.c", "5 hours: 17.7% left, resets 14:30"},
		{"zh", w, false, "Claude Code · a@b.c", "5 小时窗口已用 82.3%，14:30 重置"},
		{"zh", w, true, "Claude Code · a@b.c", "5 小时窗口剩余 17.7%，14:30 重置"},
		{"en", b, false, "DeepSeek", "Balance down to ¥4.20 (alert at 5)"},
		{"zh", b, false, "DeepSeek", "余额已降至 ¥4.20（提醒线 5）"},
		{"zh-TW", w, false, "Claude Code · a@b.c", "5 小時時段已用 82.3%，14:30 重置"},
		{"zh-TW", w, true, "Claude Code · a@b.c", "5 小時時段剩餘 17.7%，14:30 重置"},
		{"zh-TW", b, false, "DeepSeek", "餘額已降至 ¥4.20（提醒線 5）"},
		{"de", w, false, "Claude Code · a@b.c", "5 Stunden: 82,3% verbraucht, Zurücksetzung um 14:30"},
		{"de", w, true, "Claude Code · a@b.c", "5 Stunden: 17,7% übrig, Zurücksetzung um 14:30"},
		{"de", b, false, "DeepSeek", "Guthaben auf ¥4.20 gesunken (Warnschwelle 5)"},
		{"ko", w, false, "Claude Code · a@b.c", "5시간 사용량 82.3% 사용됨, 14:30에 초기화"},
		{"ko", w, true, "Claude Code · a@b.c", "5시간 사용량 17.7% 남음, 14:30에 초기화"},
		{"ko", b, false, "DeepSeek", "잔액이 ¥4.20까지 줄었어요 (알림 기준 5)"},
	} {
		title, body := alertText(c.lang, c.a, 5, c.left, now)
		if title != c.title || body != c.body {
			t.Errorf("%s left=%v: %q / %q, want %q / %q", c.lang, c.left, title, body, c.title, c.body)
		}
	}
	tomorrow := reset.Add(24 * time.Hour)
	week := provider.QuotaAlert{Name: "Codex", Window: "7 days", Used: 80, ResetsAt: &tomorrow}
	if _, body := alertText("zh", week, 0, false, now); body != "7 天窗口已用 80%，明天 14:30 重置" {
		t.Errorf("zh tomorrow: %q", body)
	}
	weekly := provider.QuotaAlert{Name: "Codex", Window: "Weekly", Used: 80, ResetsAt: &tomorrow}
	if _, body := alertText("zh-TW", weekly, 0, false, now); body != "每週時段已用 80%，明天 14:30 重置" {
		t.Errorf("zh-TW tomorrow: %q", body)
	}
	if in3 := now.Add(72 * time.Hour); alertClockZhTW(in3, now) != "週日 09:00" || alertClockZh(in3, now) != "周日 09:00" {
		t.Errorf("weekday: %q / %q", alertClockZhTW(in3, now), alertClockZh(in3, now))
	}
	if _, body := alertText("ja", week, 0, false, now); body != "7 日枠を 80% 使用、明日 14:30 にリセット" {
		t.Errorf("ja tomorrow: %q", body)
	}
	if _, body := alertText("ja", week, 0, true, now); body != "7 日枠の残り 20%、明日 14:30 にリセット" {
		t.Errorf("ja left: %q", body)
	}
	if _, body := alertText("de", week, 0, false, now); body != "7 Tage: 80% verbraucht, Zurücksetzung morgen um 14:30" {
		t.Errorf("de tomorrow: %q", body)
	}
	if _, body := alertText("ko", weekly, 0, false, now); body != "주간 사용량 80% 사용됨, 내일 14:30에 초기화" {
		t.Errorf("ko tomorrow: %q", body)
	}
	if in3, in9 := now.Add(72*time.Hour), now.Add(9*24*time.Hour); alertClockKo(in3, now) != "일요일 09:00" || alertClockKo(in9, now) != "10월 10일 09:00" {
		t.Errorf("ko weekday, date: %q / %q", alertClockKo(in3, now), alertClockKo(in9, now))
	}
	// a quota group the user named "Monthly" is said as named, in every
	// language, while a vendor's Monthly window is translated
	group := provider.QuotaAlert{Name: "Relay", Window: "Monthly", Group: true, Used: 80}
	for lang, want := range map[string]string{"zh": "Monthly窗口已用 80%", "zh-TW": "Monthly時段已用 80%", "ja": "Monthly枠を 80% 使用", "de": "Monthly: 80% verbraucht", "ko": "Monthly 사용량 80% 사용됨", "en": "Monthly: 80% used"} {
		if _, body := alertText(lang, group, 0, false, now); body != want {
			t.Errorf("%s group: %q, want %q", lang, body, want)
		}
	}
	group.Group = false
	if _, body := alertText("zh", group, 0, false, now); body != "每月窗口已用 80%" {
		t.Errorf("zh window: %q", body)
	}
	reminder := provider.QuotaAlert{Name: "Relay", Window: "Monthly", Group: true, Used: 20, ResetsAt: &tomorrow, Kind: "renews"}
	if _, body := alertText("zh", reminder, 0, false, now); !strings.HasPrefix(body, "Monthly窗口还剩") {
		t.Errorf("zh group reminder: %q", body)
	}
}

// the reset reminder's lines (#720): what is left of a window, and resets
// about to run out
func TestReminderText(t *testing.T) {
	now := time.Date(2026, 10, 1, 9, 0, 0, 0, time.Local)
	at := time.Date(2026, 10, 2, 14, 30, 0, 0, time.Local)
	r := provider.QuotaAlert{Name: "Codex", User: "a@b.c", Window: "7 days", Used: 45, ResetsAt: &at, Kind: "renews"}
	c := provider.QuotaAlert{Name: "Codex", User: "a@b.c", ResetsAt: &at, Kind: "expires", Credits: 2}
	l := provider.QuotaAlert{Name: "Kiro", User: "a@b.c", Window: "Kiro re:Invent bonus credits", ResetsAt: &at, Kind: "lapses", Amount: 9679.93, Unit: "credits"}
	for _, x := range []struct {
		lang string
		a    provider.QuotaAlert
		body string
	}{
		{"en", r, "7 days: 55% left, renews tomorrow 14:30 — use it before then"},
		{"zh", r, "7 天窗口还剩 55%，明天 14:30 重置，记得用掉"},
		{"ja", r, "7 日枠が 55% 残っています、明日 14:30 にリセット"},
		{"de", r, "7 Tage: noch 55% übrig, Zurücksetzung morgen um 14:30"},
		{"en", c, "2 resets unused, expiring tomorrow 14:30"},
		{"en", l, "Kiro re:Invent bonus credits: 9679.93 credits left, expiring tomorrow 14:30 — use it before then"},
		{"zh", l, "Kiro re:Invent bonus credits还剩 9679.93 积分，将于 明天 14:30 过期，记得用掉"},
		{"zh-TW", l, "Kiro re:Invent bonus credits還剩 9679.93 點數，將於 明天 14:30 過期，記得用掉"},
		{"ja", l, "Kiro re:Invent bonus creditsが 9679.93 クレジット 残っています、明日 14:30 に期限切れになります"},
		{"de", l, "Kiro re:Invent bonus credits: noch 9679,93 Credits übrig, verfällt morgen um 14:30"},
		{"zh", c, "2 张重置卡尚未使用，将于 明天 14:30 过期"},
		{"zh-TW", r, "7 天時段還剩 55%，明天 14:30 重置，記得用掉"},
		{"zh-TW", c, "2 張重置卡尚未使用，將於 明天 14:30 過期"},
		{"ja", c, "未使用のリセット 2 回分が 明日 14:30 に期限切れになります"},
		{"de", c, "2 ungenutzte Resets verfallen morgen um 14:30"},
		{"ko", r, "7일 사용량 55% 남음, 내일 14:30에 초기화. 그 전에 사용하세요"},
		{"ko", l, "Kiro re:Invent bonus credits 9679.93 크레딧 남음, 내일 14:30에 만료. 그 전에 사용하세요"},
		{"ko", c, "사용하지 않은 초기화권 2개가 내일 14:30에 만료돼요"},
	} {
		title, body := alertText(x.lang, x.a, 0, true, now)
		if title != x.a.Name+" · a@b.c" || body != x.body {
			t.Errorf("%s %s: %q %q, want %q", x.lang, x.a.Kind, title, body, x.body)
		}
	}
}
