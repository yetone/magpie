package gui

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// The tray menu is in the page's language: the setting, or the system's
// when it follows the system (#301).
func TestTrayMenuLabels(t *testing.T) {
	zhSys := func() string { return "zh-Hans-CN" }
	enSys := func() string { return "en-US" }
	for _, c := range []struct {
		pref string
		sys  func() string
		want string
	}{
		{"zh", enSys, "zh"},
		{"en", zhSys, "en"},
		{"system", zhSys, "zh"},
		{"system", enSys, "en"},
		{"", func() string { return "zh_CN.UTF-8" }, "zh"},
		{"system", func() string { return "" }, "en"},
		{"ja", enSys, "ja"},
		{"system", func() string { return "ja-JP" }, "ja"},
		{"", func() string { return "ja_JP.UTF-8" }, "ja"},
		{"de", enSys, "de"},
		{"system", func() string { return "de-DE" }, "de"},
		{"", func() string { return "de_AT.UTF-8" }, "de"},
		{"ko", enSys, "ko"},
		{"system", func() string { return "ko-KR" }, "ko"},
		{"", func() string { return "ko_KR.UTF-8" }, "ko"},
		{"zh-TW", enSys, "zh-TW"},
		{"system", func() string { return "zh-Hant-TW" }, "zh-TW"},
		{"system", func() string { return "zh-TW" }, "zh-TW"},
		{"system", func() string { return "zh-HK" }, "zh-TW"},
		{"system", func() string { return "zh-Hant" }, "zh-TW"},
		{"", func() string { return "zh_TW.UTF-8" }, "zh-TW"},
		{"", func() string { return "zh_HK" }, "zh-TW"},
		{"system", func() string { return "zh-Hans-HK" }, "zh"},
		{"system", func() string { return "zh-SG" }, "zh"},
	} {
		if got := trayLang(c.pref, c.sys); got != c.want {
			t.Errorf("trayLang(%q, %s) = %s, want %s", c.pref, c.sys(), got, c.want)
		}
	}
	de := trayMenuLabels("de", "0.1.500", "0.1.501", false)
	if de != (trayLabels{"magpie öffnen", "Ressourcensparmodus", "Zugangspunkt pausieren", "Version 0.1.500", "Zum Aktualisieren auf 0.1.501 neu starten", "magpie beenden"}) {
		t.Errorf("de: %+v", de)
	}
	for lang, want := range map[string]string{"de": "en", "ko": "en", "en": "en", "zh": "zh", "zh-TW": "zh"} {
		if got := notesLang(lang); got != want {
			t.Errorf("notesLang(%q) = %q, want %q", lang, got, want)
		}
	}
	zh := trayMenuLabels("zh", "0.1.500", "", false)
	if zh != (trayLabels{"打开 magpie", "轻量模式", "暂停网关", "版本 0.1.500", "重启 magpie", "退出 magpie"}) {
		t.Errorf("zh: %+v", zh)
	}
	if tw := trayMenuLabels("zh-TW", "0.1.500", "0.1.501", false); tw != (trayLabels{"開啟 magpie", "輕量模式", "暫停閘道", "版本 0.1.500", "重新啟動以更新到 0.1.501", "結束 magpie"}) {
		t.Errorf("zh-TW: %+v", tw)
	}
	if ja := trayMenuLabels("ja", "0.1.500", "", false); ja != (trayLabels{"magpie を開く", "軽量モード", "ゲートウェイを一時停止", "バージョン 0.1.500", "magpie を再起動", "magpie を終了"}) {
		t.Errorf("ja: %+v", ja)
	}
	if ko := trayMenuLabels("ko", "0.1.500", "0.1.501", false); ko != (trayLabels{"magpie 열기", "경량 모드", "게이트웨이 일시 중지", "버전 0.1.500", "재시작하여 0.1.501 버전으로 업데이트", "magpie 종료"}) {
		t.Errorf("ko: %+v", ko)
	}
	if l := trayMenuLabels("zh", "0.1.500", "0.1.501", false); l.restart != "重启以更新到 0.1.501" {
		t.Errorf("zh restart: %q", l.restart)
	}
	en := trayMenuLabels("en", "0.1.500", "0.1.501", false)
	if en != (trayLabels{"Open magpie", "Lightweight mode", "Pause Gateway", "Version 0.1.500", "Restart to Update to 0.1.501", "Quit magpie"}) {
		t.Errorf("en: %+v", en)
	}
	// paused, the menu's line resumes the gateway (me2seeks on X)
	for lang, want := range map[string]string{"en": "Resume Gateway", "zh": "恢复网关", "zh-TW": "恢復閘道", "ja": "ゲートウェイを再開", "de": "Zugangspunkt fortsetzen", "ko": "게이트웨이 재개"} {
		if l := trayMenuLabels(lang, "0.1.500", "", true); l.pause != want {
			t.Errorf("%s paused: %q, want %q", lang, l.pause, want)
		}
	}
}

// A language changed on the Settings page relabels the tray menu; a save
// that leaves it as it was doesn't.
func TestSettingsLangRelabelsTray(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	if err := settings.Save(settings.Settings{Lang: "en"}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	onLang = func() { calls++ }
	t.Cleanup(func() { onLang = nil })
	post := func(body string) {
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
	post(`{"theme":"dark","lang":"en"}`)
	if calls != 0 {
		t.Fatalf("relabelled %d times with the language unchanged", calls)
	}
	post(`{"theme":"dark","lang":"zh"}`)
	if calls != 1 {
		t.Fatalf("relabelled %d times after en → zh, want 1", calls)
	}
	if l := trayMenuLabels(trayLang(settings.Load().Lang, systemLang), "1", "", false); l.quit != "退出 magpie" {
		t.Fatalf("after the change the menu reads %+v", l)
	}
}
