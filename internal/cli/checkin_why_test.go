package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// plugins#304: an inactive or ineligible check-in says the plugin's (or
// vendor's) reason beside its label; one without a reason reads as before.
func TestCheckinSaysWhyNoneWasOffered(t *testing.T) {
	const why = "Qoder check-in: Qoder offered this device's identity no daily credits campaign right now"
	old := checkinAll
	t.Cleanup(func() { checkinAll = old })
	checkinAll = func(context.Context) []provider.WorkBuddyCheckin {
		return []provider.WorkBuddyCheckin{
			{User: "arno", By: "plugin:qoder", Vendor: "Qoder", Outcome: provider.CheckinInactive, Msg: why},
			{User: "lei", By: "trae", Outcome: provider.CheckinIneligible, Msg: "this device has checked in today"},
			{User: "ann", By: "plugin:qoder", Vendor: "Qoder", Outcome: provider.CheckinInactive},
			{User: "bo", By: "plugin:qoder", Vendor: "Qoder", Outcome: provider.CheckinInactive, Msg: why, Again: true},
		}
	}
	out, err := stdoutOf(t, func() error { return checkinWorkBuddy(false) })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Qoder arno no check-in event now · " + why,
		"Trae CN lei not eligible for the check-in · this device has checked in today",
		"Qoder bo no check-in event now · " + why + " · magpie asks again later",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "Qoder ann") && !strings.HasSuffix(strings.TrimSpace(l), "ann no check-in event now") {
			t.Errorf("no reason, as before: %q", l)
		}
	}
}

// plugins#2220: `magpie accounts checkin` says a captcha's plugin message
// in place of "in its own app": raccoon's names its client, its web page
// and the day's deadline. A relay's follows the sentence; none reads as
// before.
func TestCaptchaSaysThePluginsWhere(t *testing.T) {
	const hint = "今日每日积分待领取：请在今天 24:00 前到小浣熊客户端或网页版（https://xiaohuanxiong.com/work）「资源用量 › 积分明细」点「每日积分领取」，完成验证后到账"
	for _, c := range []struct {
		r    provider.WorkBuddyCheckin
		want string
	}{
		{provider.WorkBuddyCheckin{By: "plugin:raccoon", Outcome: provider.CheckinCaptcha, Msg: hint}, "asks for a captcha · " + hint},
		{provider.WorkBuddyCheckin{By: "relay:any", Outcome: provider.CheckinCaptcha, Msg: "Turnstile token is empty"}, "asks for a captcha: check in in its own app · Turnstile token is empty"},
		{provider.WorkBuddyCheckin{By: "plugin:raccoon", Outcome: provider.CheckinCaptcha}, "asks for a captcha: check in in its own app"},
		{provider.WorkBuddyCheckin{By: "plugin:raccoon", Outcome: provider.CheckinCaptcha, Msg: " \n "}, "asks for a captcha: check in in its own app"},
	} {
		if got := captchaWords(c.r); got != c.want {
			t.Errorf("%+v: %q, want %q", c.r, got, c.want)
		}
	}
}
