package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// plugins#304: an inactive or ineligible check-in says the plugin's (or
// vendor's) reason after c, and its account line points to c for it; one
// without a reason reads as before.
func TestCheckinSaysWhyNoneWasOffered(t *testing.T) {
	const why = "Qoder check-in: Qoder offered this device's identity no daily credits campaign right now"
	now := time.Date(2026, 10, 24, 15, 0, 0, 0, time.FixedZone("CST", 8*3600))
	day := provider.CheckinDay(now)
	r := provider.WorkBuddyCheckin{User: "arno", By: "plugin:qoder", Vendor: "Qoder", Day: day, Outcome: provider.CheckinInactive, Msg: why}
	if w := checkinWords(r); w != "Qoder arno: no check-in event now · "+why {
		t.Errorf("inactive: %q", w)
	}
	if c := checkinCell(provider.SubscriptionQuota{Checkins: true, Checkin: &r}, now); !strings.Contains(c, "no event now · c says why") {
		t.Errorf("inactive cell: %q", c)
	}
	n := provider.WorkBuddyCheckin{User: "lei", By: "trae", Day: day, Outcome: provider.CheckinIneligible, Msg: "this device has checked in today"}
	if w := checkinWords(n); w != "Trae CN lei isn't eligible for the check-in · this device has checked in today" {
		t.Errorf("ineligible: %q", w)
	}
	a := r
	a.Again = true
	if w := checkinWords(a); !strings.HasSuffix(w, "magpie asks again later · "+why) {
		t.Errorf("again: %q", w)
	}
	r.Msg = ""
	if w := checkinWords(r); w != "Qoder arno: no check-in event now" {
		t.Errorf("no reason: %q", w)
	}
	if c := checkinCell(provider.SubscriptionQuota{Checkins: true, Checkin: &r}, now); strings.Contains(c, "why") {
		t.Errorf("no reason cell: %q", c)
	}
}

// plugins#2220: raccoon answers a daily claim behind a captcha with where
// to take it (its client, its web page, by 24:00). c says the plugin's
// words in place of magpie's "in its own app", and the account's line
// points to c for them; a relay's words follow magpie's sentence, and a
// captcha with none reads as before.
func TestCaptchaSaysThePluginsWhere(t *testing.T) {
	const hint = "今日每日积分待领取：请在今天 24:00 前到小浣熊客户端或网页版（https://xiaohuanxiong.com/work）「资源用量 › 积分明细」点「每日积分领取」，完成验证后到账"
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.FixedZone("CST", 8*3600))
	day := provider.CheckinDay(now)
	r := provider.WorkBuddyCheckin{User: "zey", By: "plugin:raccoon", Vendor: "Raccoon", Day: day, Outcome: provider.CheckinCaptcha, Msg: hint}
	if w := checkinWords(r); w != "Raccoon zey asks for a captcha · "+hint {
		t.Errorf("plugin's captcha: %q", w)
	}
	if c := checkinCell(provider.SubscriptionQuota{Checkins: true, Checkin: &r}, now); !strings.Contains(c, "needs a captcha · c says why") || strings.Contains(c, "its app") {
		t.Errorf("plugin's captcha cell: %q", c)
	}
	relay := provider.WorkBuddyCheckin{User: "kim", By: "relay:any", Vendor: "AnyRelay", Day: day, Outcome: provider.CheckinCaptcha, Msg: "Turnstile token is empty"}
	if w := checkinWords(relay); !strings.HasSuffix(w, "asks for a captcha: check in in its own app · Turnstile token is empty") {
		t.Errorf("relay's captcha: %q", w)
	}
	for _, msg := range []string{"", " \n "} {
		r.Msg = msg
		if w := checkinWords(r); w != "Raccoon zey asks for a captcha: check in in its own app" {
			t.Errorf("no message %q: %q", msg, w)
		}
		if c := checkinCell(provider.SubscriptionQuota{Checkins: true, Checkin: &r}, now); !strings.Contains(c, "needs a captcha · check in in its app") {
			t.Errorf("no message %q cell: %q", msg, c)
		}
	}
}

// #9960 (IceCodeNew; new_niu_ma on X): AI Studio's first monthly credits
// wait on the user taking a billing account's terms on its page. The
// plugin's action_required is said as the user's to do, with the plugin's
// words, never as no event now or a failure; c asks again once done.
func TestActionRequiredSaysWhatToDo(t *testing.T) {
	const what = "pick a billing account and accept the terms at https://aistudio.google.com/"
	now := time.Date(2026, 12, 12, 15, 0, 0, 0, time.FixedZone("CST", 8*3600))
	day := provider.CheckinDay(now)
	r := provider.WorkBuddyCheckin{User: "ice", By: "plugin:aistudio", Vendor: "Google AI Studio", Day: day, Outcome: provider.CheckinActionRequired, Msg: what}
	if w := checkinWords(r); w != "Google AI Studio ice needs your action · "+what {
		t.Errorf("action_required: %q", w)
	}
	c := checkinCell(provider.SubscriptionQuota{Checkins: true, Checkin: &r}, now)
	if !strings.Contains(c, "签到 needs your action · c says why") || strings.Contains(c, "failed") || strings.Contains(c, "no event") {
		t.Errorf("action_required cell: %q", c)
	}
	r.Msg = ""
	if w := checkinWords(r); w != "Google AI Studio ice needs your action" {
		t.Errorf("no message: %q", w)
	}
	if c := checkinCell(provider.SubscriptionQuota{Checkins: true, Checkin: &r}, now); !strings.Contains(c, "签到 needs your action") || strings.Contains(c, "why") {
		t.Errorf("no message cell: %q", c)
	}
}
