//go:build !nogui

package gui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/chatpush"
	"github.com/yetone/magpie/internal/settings"
)

// fakeChat is a Telegram Bot API, a Discord webhook or a Pushover server that keeps
// what it was sent, and answers code.
type fakeChat struct {
	mu   sync.Mutex
	got  []map[string]any
	path []string
	code int
	*httptest.Server
}

func newFakeChat(t *testing.T, code int) *fakeChat {
	f := &fakeChat{code: code}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		f.mu.Lock()
		f.got, f.path = append(f.got, m), append(f.path, r.URL.Path)
		code := f.code
		f.mu.Unlock()
		switch {
		case code == http.StatusNoContent:
			w.WriteHeader(code)
		case code/100 == 2:
			w.Write([]byte(`{"ok":true,"result":{"message_id":1},"status":1,"request":"r1"}`))
		default:
			w.WriteHeader(code)
			w.Write([]byte(`{"ok":false,"error_code":500,"description":"down","message":"down","status":0,"errors":["down"]}`))
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeChat) sent() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.got...)
}

// fakeTelegram points the Bot API at f for the test.
func fakeTelegram(t *testing.T, f *fakeChat) {
	old := chatpush.TelegramAPI
	chatpush.TelegramAPI = f.URL
	t.Cleanup(func() { chatpush.TelegramAPI = old })
}

// fakePushover points Pushover's API at f for the test.
func fakePushover(t *testing.T, f *fakeChat) {
	old := chatpush.PushoverAPI
	chatpush.PushoverAPI = f.URL + "/1/messages.json"
	t.Cleanup(func() { chatpush.PushoverAPI = old })
}

const (
	poToken = "aguiTokenForTestsOnly000000001"
	poUser  = "uguiUserKeyForTestsOnly0000001"
	tgToken = "7123456789:AAHguiTokenForTestsOnly_abcdefghij"
	dcHook  = "/api/webhooks/1311234567890123456/guiWebhookTokenForTestsOnly-abcdefghijk"
)

// Settings' Telegram and Discord are saved with their secrets kept away
// from the page, checked before they are, Test sends to the one named, a
// save of the Settings page keeps them, and the daily summary goes with
// the last one taken away.
func TestAlertChannelsSettingAndTest(t *testing.T) {
	barkSandbox(t)
	tg, dc := newFakeChat(t, 200), newFakeChat(t, http.StatusNoContent)
	fakeTelegram(t, tg)
	hook := dc.URL + dcHook
	call := func(method, path, body string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	for _, to := range []string{"telegram", "discord"} {
		if code, _ := call("POST", "/api/alert-channels/test", `{"to":"`+to+`"}`); code == http.StatusOK {
			t.Fatalf("a test to %s with nothing set sent", to)
		}
	}
	if code, _ := call("POST", "/api/alert-channels/test", `{"to":"bark"}`); code == http.StatusOK {
		t.Fatal("a test to no such channel passed")
	}
	// a token with no chat, a bad token, a bad chat and a webhook that isn't one are refused
	for _, bad := range []string{
		`{"telegramToken":"` + tgToken + `"}`,
		`{"telegramToken":"not a token","telegramChat":"1"}`,
		`{"telegramToken":"` + tgToken + `","telegramChat":"my chat"}`,
		`{"discordWebhook":"https://discord.com/channels/1/2"}`,
		`{"discordWebhook":"discord.com/api/webhooks/1/x"}`,
	} {
		code, body := call("POST", "/api/settings/alert-channels", bad)
		if code == http.StatusOK || strings.Contains(body, tgToken) {
			t.Errorf("%s: %d %s", bad, code, body)
		}
	}
	if s := settings.Load(); s.TelegramToken != "" || s.DiscordWebhook != "" {
		t.Fatalf("a refused one was saved: %+v", s)
	}
	code, body := call("POST", "/api/settings/alert-channels", `{"telegramToken":" `+tgToken+` ","telegramChat":" -1001234567890 ","discordWebhook":" `+hook+` "}`)
	s := settings.Load()
	if code != http.StatusOK || s.TelegramToken != tgToken || s.TelegramChat != "-1001234567890" || s.DiscordWebhook != hook {
		t.Fatalf("set: %d %s, saved %+v", code, body, s)
	}
	for _, b := range []string{body, func() string { _, b := call("GET", "/api/settings", ""); return b }()} {
		if strings.Contains(b, tgToken) || strings.Contains(b, "guiWebhookToken") || !strings.Contains(b, `"telegramSet":true`) || !strings.Contains(b, `"discordSet":true`) || !strings.Contains(b, `"telegramChat":"-1001234567890"`) {
			t.Errorf("the page was told %s", b)
		}
	}
	// a Settings save, with the fields blank as the page has them, keeps them
	if code, body = call("POST", "/api/settings", `{"theme":"dark","telegramToken":"","discordWebhook":""}`); code != http.StatusOK || settings.Load().TelegramToken != tgToken || settings.Load().DiscordWebhook != hook {
		t.Fatalf("save: %d %s", code, body)
	}
	for _, to := range []string{"telegram", "discord"} {
		if code, body = call("POST", "/api/alert-channels/test", `{"to":"`+to+`"}`); code != http.StatusOK {
			t.Fatalf("test %s: %d %s", to, code, body)
		}
	}
	if g := tg.sent(); len(g) != 1 || g[0]["chat_id"] != "-1001234567890" || !strings.Contains(g[0]["text"].(string), "Telegram") || tg.path[0] != "/bot"+tgToken+"/sendMessage" {
		t.Errorf("Telegram was sent %v at %v", g, tg.path)
	}
	if g := dc.sent(); len(g) != 1 || !strings.Contains(g[0]["content"].(string), "Discord") || dc.path[0] != dcHook {
		t.Errorf("Discord was sent %v at %v", g, dc.path)
	}
	// a failed test says why, never the token
	tg.mu.Lock()
	tg.code = 500
	tg.mu.Unlock()
	if code, body = call("POST", "/api/alert-channels/test", `{"to":"telegram"}`); code == http.StatusOK || !strings.Contains(body, "down") || strings.Contains(body, tgToken) {
		t.Errorf("failed test: %d %s", code, body)
	}
	// the summary stays while one is set and goes with the last
	if code, _ = call("POST", "/api/settings/bark", `{"daily":"21:00"}`); code != http.StatusOK || settings.Load().BarkDaily != "21:00" {
		t.Fatalf("daily on with Telegram and Discord: %d %+v", code, settings.Load())
	}
	if code, body = call("POST", "/api/settings/alert-channels", `{"telegramToken":"","telegramChat":""}`); code != http.StatusOK || settings.Load().TelegramToken != "" || settings.Load().BarkDaily != "21:00" || strings.Contains(body, `"telegramSet"`) {
		t.Fatalf("remove Telegram: %d %s", code, body)
	}
	if code, _ = call("POST", "/api/settings/alert-channels", `{"discordWebhook":""}`); code != http.StatusOK || settings.Load().DiscordWebhook != "" || settings.Load().BarkDaily != "" {
		t.Fatalf("remove Discord: %d, %+v", code, settings.Load())
	}
}

// Telegram's Bot API server of one's own (Hexguu on X) is saved through
// alert-channels, kept with no slash at its end, shown to the page (it is
// no secret), and Test and every alert go to it in api.telegram.org's
// place. "" takes it back to Telegram's own, and a bad one is refused.
func TestTelegramOwnAPIServerSetting(t *testing.T) {
	barkSandbox(t)
	telegram, own := newFakeChat(t, 200), newFakeChat(t, 200)
	fakeTelegram(t, telegram)
	call := func(method, path, body string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	for _, bad := range []string{`{"telegramAPI":"tg.example.com"}`, `{"telegramAPI":"ftp://tg.example.com"}`, `{"telegramAPI":"https://me:pw@tg.example.com"}`, `{"telegramAPI":"https://tg.example.com/?a=1"}`} {
		if code, body := call("POST", "/api/settings/alert-channels", bad); code == http.StatusOK || settings.Load().TelegramAPI != "" {
			t.Errorf("%s: %d %s", bad, code, body)
		}
	}
	code, body := call("POST", "/api/settings/alert-channels", `{"telegramToken":"`+tgToken+`","telegramChat":"42","telegramAPI":" `+own.URL+`/tg/ "}`)
	if code != http.StatusOK || settings.Load().TelegramAPI != own.URL+"/tg" {
		t.Fatalf("set: %d %s, kept %q", code, body, settings.Load().TelegramAPI)
	}
	for _, b := range []string{body, func() string { _, b := call("GET", "/api/settings", ""); return b }()} {
		if !strings.Contains(b, `"telegramAPI":"`+own.URL+`/tg"`) || strings.Contains(b, tgToken) {
			t.Errorf("the page was told %s", b)
		}
	}
	// a Settings save keeps it, and a Telegram token saved again too
	if code, body = call("POST", "/api/settings", `{"theme":"dark","telegramAPI":""}`); code != http.StatusOK || settings.Load().TelegramAPI != own.URL+"/tg" {
		t.Fatalf("Settings save: %d %s", code, body)
	}
	if code, body = call("POST", "/api/alert-channels/test", `{"to":"telegram"}`); code != http.StatusOK {
		t.Fatalf("test: %d %s", code, body)
	}
	n := &notifier{err: errors.New("no notifications here")}
	n.once.Do(func() {})
	n.send("Allowance", "Claude 5h is at 90%")
	for deadline := time.Now().Add(5 * time.Second); len(own.sent()) < 2 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	if g := own.sent(); len(g) != 2 || own.path[0] != "/tg/bot"+tgToken+"/sendMessage" || own.path[1] != own.path[0] || g[1]["text"] != "Allowance\nClaude 5h is at 90%" {
		t.Errorf("own server was sent %v at %v", g, own.path)
	}
	if len(telegram.sent()) != 0 {
		t.Errorf("api.telegram.org was asked with a server of one's own set: %v", telegram.path)
	}
	// "" (or Telegram's own address) is Telegram's own again
	if code, body = call("POST", "/api/settings/alert-channels", `{"telegramAPI":"https://api.telegram.org/"}`); code != http.StatusOK || settings.Load().TelegramAPI != "" || strings.Contains(body, `"telegramAPI"`) {
		t.Fatalf("back to Telegram's: %d %s", code, body)
	}
	if code, body = call("POST", "/api/alert-channels/test", `{"to":"telegram"}`); code != http.StatusOK || len(telegram.sent()) != 1 {
		t.Fatalf("test to Telegram's own: %d %s %v", code, body, telegram.path)
	}
}

// Every alert goes to Bark, Telegram and Discord, each that is set, and
// one that fails or hangs never stops the others.
func TestAlertsGoToEveryChannel(t *testing.T) {
	barkSandbox(t)
	bk, tg, dc := newFakeBark(t), newFakeChat(t, 200), newFakeChat(t, http.StatusNoContent)
	fakeTelegram(t, tg)
	n := &notifier{err: errors.New("no notifications here")}
	n.once.Do(func() {})
	wait := func(ok func() bool) {
		for deadline := time.Now().Add(5 * time.Second); !ok() && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
		}
	}
	s := settings.Load()
	s.TelegramToken, s.TelegramChat, s.DiscordWebhook = tgToken, "123", dc.URL+dcHook
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	n.send("Allowance", "Claude 5h is at 90%")
	wait(func() bool { return len(tg.sent()) == 1 && len(dc.sent()) == 1 })
	if g := tg.sent(); len(g) != 1 || g[0]["text"] != "Allowance\nClaude 5h is at 90%" {
		t.Errorf("Telegram was sent %v", g)
	}
	if g := dc.sent(); len(g) != 1 || g[0]["content"] != "Allowance\nClaude 5h is at 90%" {
		t.Errorf("Discord was sent %v", g)
	}
	if len(bk.got()) != 0 {
		t.Errorf("Bark was sent with no key")
	}
	// Telegram refuses and Bark hangs past its answer: Discord still has it
	hang := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-hang:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(hang) }) // before Close, which waits for the handler
	tg.mu.Lock()
	tg.code = 500
	tg.mu.Unlock()
	s = settings.Load()
	s.BarkServer, s.BarkKey = slow.URL, "k1"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	n.send("Balance", "OpenRouter is down to $4.80")
	wait(func() bool { return len(dc.sent()) == 2 })
	if g := dc.sent(); len(g) != 2 || g[1]["content"] != "Balance\nOpenRouter is down to $4.80" {
		t.Errorf("Discord waited on the others: %v", g)
	}
	wait(func() bool { return len(tg.sent()) == 2 })
	if len(tg.sent()) != 2 {
		t.Errorf("Telegram was not tried")
	}
}

// The daily summary goes with any channel set, to each of them; one that
// took it is enough, and only when every one failed is it tried again.
func TestDailySummaryToEveryChannel(t *testing.T) {
	barkSandbox(t)
	tg, dc := newFakeChat(t, 200), newFakeChat(t, 500)
	fakeTelegram(t, tg)
	d := &barkDaily{path: t.TempDir() + "/bark-daily.json"}
	day := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)
	build := func() (string, string) { return "magpie · today", "$3.50 · 12 requests" }
	s := settings.Settings{TelegramToken: tgToken, TelegramChat: "123", DiscordWebhook: dc.URL + dcHook, BarkDaily: "21:00"}
	send := func(title, body string) error { return pushAll(t.Context(), channels(s), title, body) }
	if !d.step(day.Add(21*time.Hour), s, build, send) {
		t.Fatal("not pushed with Telegram up and Discord down")
	}
	if len(tg.sent()) != 1 || len(dc.sent()) != 1 || tg.sent()[0]["text"] != "magpie · today\n$3.50 · 12 requests" {
		t.Fatalf("sent %v %v", tg.sent(), dc.sent())
	}
	// tomorrow both are down: it is tried again after the pause
	tg.mu.Lock()
	tg.code = 500
	tg.mu.Unlock()
	next := day.Add(24*time.Hour + 21*time.Hour)
	if d.step(next, s, build, send) {
		t.Fatal("counted with every channel down")
	}
	tg.mu.Lock()
	tg.code = 200
	tg.mu.Unlock()
	if !d.step(next.Add(barkRetry+time.Minute), s, build, send) || len(tg.sent()) != 3 {
		t.Fatalf("not retried: %d", len(tg.sent()))
	}
	// with nothing set it is off, the time notwithstanding
	if d.step(day.Add(72*time.Hour+21*time.Hour), settings.Settings{BarkDaily: "21:00"}, build, send) {
		t.Fatal("pushed with nowhere to go")
	}
}

// Settings' Pushover is saved with its token and user key kept away from
// the page, checked before it is, tested, kept by a save of the Settings
// page, sent every alert, and the daily summary goes with it alone
// (VersunPan on X).
func TestPushoverAlertChannel(t *testing.T) {
	barkSandbox(t)
	po := newFakeChat(t, 200)
	fakePushover(t, po)
	call := func(method, path, body string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	if code, _ := call("POST", "/api/alert-channels/test", `{"to":"pushover"}`); code == http.StatusOK {
		t.Fatal("a test to Pushover with nothing set sent")
	}
	// a token with no user key, a key too short and one with a space are refused
	for _, bad := range []string{
		`{"pushoverToken":"` + poToken + `"}`,
		`{"pushoverUser":"` + poUser + `"}`,
		`{"pushoverToken":"` + poToken + `","pushoverUser":"uShort"}`,
		`{"pushoverToken":"aguiToken ForTestsOnly00000001","pushoverUser":"` + poUser + `"}`,
	} {
		code, body := call("POST", "/api/settings/alert-channels", bad)
		if code == http.StatusOK || strings.Contains(body, poToken) || strings.Contains(body, poUser) {
			t.Errorf("%s: %d %s", bad, code, body)
		}
	}
	if s := settings.Load(); s.PushoverToken != "" || s.PushoverUser != "" {
		t.Fatalf("a refused one was saved: %+v", s)
	}
	code, body := call("POST", "/api/settings/alert-channels", `{"pushoverToken":" `+poToken+` ","pushoverUser":" `+poUser+` "}`)
	if s := settings.Load(); code != http.StatusOK || s.PushoverToken != poToken || s.PushoverUser != poUser {
		t.Fatalf("set: %d %s, saved %+v", code, body, s)
	}
	_, got := call("GET", "/api/settings", "")
	_, state := call("GET", "/api/state", "")
	for _, b := range []string{body, got, state} {
		if strings.Contains(b, poToken) || strings.Contains(b, poUser) {
			t.Errorf("the page was told the token or the user key: %s", b)
		}
	}
	if !strings.Contains(body, `"pushoverSet":true`) || !strings.Contains(got, `"pushoverSet":true`) {
		t.Errorf("the page wasn't told Pushover is set: %s", got)
	}
	// a Settings save, with the fields blank as the page has them, keeps them
	if code, body = call("POST", "/api/settings", `{"theme":"dark","pushoverToken":"","pushoverUser":""}`); code != http.StatusOK || settings.Load().PushoverToken != poToken || settings.Load().PushoverUser != poUser {
		t.Fatalf("save: %d %s", code, body)
	}
	if code, body = call("POST", "/api/alert-channels/test", `{"to":"pushover"}`); code != http.StatusOK {
		t.Fatalf("test: %d %s", code, body)
	}
	if g := po.sent(); len(g) != 1 || g[0]["token"] != poToken || g[0]["user"] != poUser || g[0]["title"] != "magpie" || !strings.Contains(g[0]["message"].(string), "Pushover") || po.path[0] != "/1/messages.json" {
		t.Errorf("Pushover was sent %v at %v", g, po.path)
	}
	// an alert goes to it, the title and the words apart
	n := &notifier{err: errors.New("no notifications here")}
	n.once.Do(func() {})
	n.send("Allowance", "Claude 5h is at 90%")
	for deadline := time.Now().Add(5 * time.Second); len(po.sent()) < 2 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	if g := po.sent(); len(g) != 2 || g[1]["title"] != "Allowance" || g[1]["message"] != "Claude 5h is at 90%" {
		t.Errorf("the alert went as %v", g)
	}
	// a failed test says why, never the token or the user key
	po.mu.Lock()
	po.code = 500
	po.mu.Unlock()
	if code, body = call("POST", "/api/alert-channels/test", `{"to":"pushover"}`); code == http.StatusOK || !strings.Contains(body, "down") || strings.Contains(body, poToken) || strings.Contains(body, poUser) {
		t.Errorf("failed test: %d %s", code, body)
	}
	// the summary is on with Pushover alone, and goes with it
	if code, _ = call("POST", "/api/settings/bark", `{"daily":"21:00"}`); code != http.StatusOK || settings.Load().BarkDaily != "21:00" {
		t.Fatalf("daily on with Pushover: %d %+v", code, settings.Load())
	}
	if code, body = call("POST", "/api/settings/alert-channels", `{"pushoverToken":"","pushoverUser":""}`); code != http.StatusOK || settings.Load().PushoverToken != "" || settings.Load().PushoverUser != "" || settings.Load().BarkDaily != "" || strings.Contains(body, `"pushoverSet"`) {
		t.Fatalf("remove Pushover: %d %s %+v", code, body, settings.Load())
	}
}

// fakeCN is a DingTalk robot and a ServerChan server in one: it keeps what
// it was sent and where, and answers both errcode and code with code.
type fakeCN struct {
	mu   sync.Mutex
	got  []map[string]any
	url  []string
	code int
	*httptest.Server
}

func newFakeCN(t *testing.T) *fakeCN {
	f := &fakeCN{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		f.mu.Lock()
		f.got, f.url = append(f.got, m), append(f.url, r.URL.String())
		code := f.code
		f.mu.Unlock()
		if code == 0 {
			w.Write([]byte(`{"errcode":0,"errmsg":"ok","code":0,"message":"","data":{}}`))
			return
		}
		fmt.Fprintf(w, `{"errcode":%d,"errmsg":"down","code":%d,"message":"down"}`, code, code)
	}))
	old := chatpush.ServerChanAPI
	chatpush.ServerChanAPI = f.URL + "/sc/"
	t.Cleanup(func() { chatpush.ServerChanAPI = old; f.Close() })
	return f
}

func (f *fakeCN) sent() ([]map[string]any, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.got...), append([]string(nil), f.url...)
}

// Settings' DingTalk and ServerChan (yingxianyu on X) are saved with the
// robot's webhook, its signing secret and the SendKey kept away from the
// page, checked before they are, tested, kept by a save of the Settings
// page, sent every alert, and the daily summary goes with the last one
// taken away. A DingTalk webhook taken away takes its secret with it.
func TestDingTalkServerChanAlertChannels(t *testing.T) {
	barkSandbox(t)
	f := newFakeCN(t)
	const token, secret, key = "guiDingTalkAccessTokenForTestsOnly0123", "SECguiDingTalkSecretForTestsOnly", "SCT77TguiServerChanKeyForTestsOnly"
	hook := f.URL + "/robot/send?access_token=" + token
	call := func(method, path, body string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	hidden := func(b string) bool {
		return !strings.Contains(b, token) && !strings.Contains(b, secret) && !strings.Contains(b, key)
	}
	for _, to := range []string{"dingtalk", "serverchan"} {
		if code, _ := call("POST", "/api/alert-channels/test", `{"to":"`+to+`"}`); code == http.StatusOK {
			t.Fatalf("a test to %s with nothing set sent", to)
		}
	}
	for _, bad := range []string{
		`{"dingtalkSecret":"` + secret + `"}`,
		`{"dingtalkWebhook":"` + f.URL + `/robot/send"}`,
		`{"dingtalkWebhook":"` + f.URL + `/elsewhere?access_token=` + token + `"}`,
		`{"dingtalkWebhook":"` + hook + `","dingtalkSecret":"notASecret"}`,
		`{"serverChanKey":"` + key + ` x"}`,
		`{"serverChanKey":"sctp12"}`,
	} {
		code, body := call("POST", "/api/settings/alert-channels", bad)
		if code == http.StatusOK || !hidden(body) {
			t.Errorf("%s: %d %s", bad, code, body)
		}
	}
	if s := settings.Load(); s.DingTalkWebhook != "" || s.DingTalkSecret != "" || s.ServerChanKey != "" {
		t.Fatalf("a refused one was saved: %+v", s)
	}
	code, body := call("POST", "/api/settings/alert-channels", `{"dingtalkWebhook":" `+hook+` ","dingtalkSecret":" `+secret+` ","serverChanKey":" `+key+` "}`)
	if s := settings.Load(); code != http.StatusOK || s.DingTalkWebhook != hook || s.DingTalkSecret != secret || s.ServerChanKey != key {
		t.Fatalf("set: %d %s, saved %+v", code, body, s)
	}
	_, got := call("GET", "/api/settings", "")
	_, state := call("GET", "/api/state", "")
	for _, b := range []string{body, got, state} {
		if !hidden(b) {
			t.Errorf("the page was told a webhook, secret or key: %s", b)
		}
	}
	if !strings.Contains(got, `"dingtalkSet":true`) || !strings.Contains(got, `"serverChanSet":true`) {
		t.Errorf("the page wasn't told they are set: %s", got)
	}
	// a Settings save, with the fields blank as the page has them, keeps them
	if code, body = call("POST", "/api/settings", `{"theme":"dark","dingtalkWebhook":"","dingtalkSecret":"","serverChanKey":""}`); code != http.StatusOK {
		t.Fatalf("save: %d %s", code, body)
	}
	if s := settings.Load(); s.DingTalkWebhook != hook || s.DingTalkSecret != secret || s.ServerChanKey != key {
		t.Fatalf("a Settings save changed them: %+v", s)
	}
	for _, to := range []string{"dingtalk", "serverchan"} {
		if code, body = call("POST", "/api/alert-channels/test", `{"to":"`+to+`"}`); code != http.StatusOK {
			t.Fatalf("test %s: %d %s", to, code, body)
		}
	}
	g, at := f.sent()
	if len(g) != 2 {
		t.Fatalf("sent %v", g)
	}
	// each test names its channel in the language magpie speaks
	lang := trayLang(settings.Load().Lang, systemLang)
	ding, _ := url.Parse(at[0])
	if text, _ := g[0]["text"].(map[string]any); ding.Path != "/robot/send" || ding.Query().Get("access_token") != token ||
		ding.Query().Get("sign") == "" || ding.Query().Get("timestamp") == "" || g[0]["msgtype"] != "text" ||
		!strings.Contains(fmt.Sprint(text["content"]), "magpie") || !strings.Contains(fmt.Sprint(text["content"]), channelName("dingtalk", lang)) {
		t.Errorf("DingTalk was sent %v at %s", g[0], at[0])
	}
	if at[1] != "/sc/"+key+".send" || g[1]["title"] != "magpie" || !strings.Contains(fmt.Sprint(g[1]["desp"]), channelName("serverchan", lang)) {
		t.Errorf("ServerChan was sent %v at %s", g[1], at[1])
	}
	// an alert goes to both
	n := &notifier{err: errors.New("no notifications here")}
	n.once.Do(func() {})
	n.send("Allowance", "Claude 5h is at 90%")
	for deadline := time.Now().Add(5 * time.Second); len(g) < 4 && time.Now().Before(deadline); g, at = f.sent() {
		time.Sleep(10 * time.Millisecond)
	}
	if len(g) != 4 {
		t.Fatalf("the alert went as %v", g)
	}
	for i := 2; i < 4; i++ {
		if strings.HasPrefix(at[i], "/sc/") {
			if g[i]["title"] != "Allowance" || g[i]["desp"] != "Claude 5h is at 90%" {
				t.Errorf("ServerChan got %v", g[i])
			}
		} else if text, _ := g[i]["text"].(map[string]any); text["content"] != "magpie · Allowance\nClaude 5h is at 90%" {
			t.Errorf("DingTalk got %v", g[i])
		}
	}
	// a failed test says why, never the token, the secret or the key
	f.mu.Lock()
	f.code = 310000
	f.mu.Unlock()
	for _, to := range []string{"dingtalk", "serverchan"} {
		if code, body = call("POST", "/api/alert-channels/test", `{"to":"`+to+`"}`); code == http.StatusOK || !strings.Contains(body, "down") || !hidden(body) {
			t.Errorf("failed test %s: %d %s", to, code, body)
		}
	}
	// the summary is on with these alone, and goes with the last taken away
	if code, _ = call("POST", "/api/settings/bark", `{"daily":"21:00"}`); code != http.StatusOK || settings.Load().BarkDaily != "21:00" {
		t.Fatalf("daily on: %d %+v", code, settings.Load())
	}
	if code, body = call("POST", "/api/settings/alert-channels", `{"dingtalkWebhook":""}`); code != http.StatusOK || strings.Contains(body, `"dingtalkSet"`) {
		t.Fatalf("remove DingTalk: %d %s", code, body)
	}
	if s := settings.Load(); s.DingTalkWebhook != "" || s.DingTalkSecret != "" || s.ServerChanKey != key || s.BarkDaily != "21:00" {
		t.Fatalf("after DingTalk went: %+v", s)
	}
	if code, body = call("POST", "/api/settings/alert-channels", `{"serverChanKey":""}`); code != http.StatusOK || settings.Load().ServerChanKey != "" || settings.Load().BarkDaily != "" {
		t.Fatalf("remove ServerChan: %d %s %+v", code, body, settings.Load())
	}
}

// fakeNtfy is an ntfy server: it records each request, its bearer and what
// was published, and answers as ntfy does, or with code.
type fakeNtfy struct {
	mu   sync.Mutex
	got  []map[string]any
	reqs []string
	code int
	*httptest.Server
}

func newFakeNtfy(t *testing.T) *fakeNtfy {
	f := &fakeNtfy{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		f.mu.Lock()
		f.got, f.reqs = append(f.got, m), append(f.reqs, r.Method+" "+r.URL.String()+" "+r.Header.Get("Authorization"))
		code := f.code
		f.mu.Unlock()
		if code != 0 {
			w.WriteHeader(code)
			fmt.Fprintf(w, `{"code":%d01,"http":%d,"error":"forbidden"}`, code, code)
			return
		}
		w.Write([]byte(`{"id":"fake","time":1764300000,"event":"message"}`))
	}))
	old := chatpush.NtfyServer
	chatpush.NtfyServer = f.URL
	t.Cleanup(func() { chatpush.NtfyServer = old; f.Close() })
	return f
}

func (f *fakeNtfy) sent() ([]map[string]any, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.got...), append([]string(nil), f.reqs...)
}

func (f *fakeNtfy) answer(code int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.code = code
}

// Settings' ntfy (KFCMacdonald_s on X) is saved with its topic and access
// token kept away from the page, checked before it is, tested, kept by a
// save of the Settings page, sent every alert and, alone, the daily summary,
// which goes with it. The topic taken away takes its server and token, and a
// token never goes to a server it wasn't set with.
func TestNtfyAlertChannel(t *testing.T) {
	barkSandbox(t)
	f, own := newFakeNtfy(t), newFakeNtfy(t)
	chatpush.NtfyServer = f.URL
	const topic, token = "guiNtfyTopicForTestsOnly", "tk_guiNtfyTokenForTestsOnly0123456"
	call := func(method, path, body string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	hidden := func(b string) bool { return !strings.Contains(b, topic) && !strings.Contains(b, token) }
	if code, _ := call("POST", "/api/alert-channels/test", `{"to":"ntfy"}`); code == http.StatusOK {
		t.Fatal("a test with nothing set sent")
	}
	for _, bad := range []string{
		`{"ntfyToken":"Bearer ` + token + `"}`,
		`{"ntfyServer":"` + own.URL + `/` + topic + `"}`,
		`{"ntfyTopic":"` + topic + ` x"}`,
		`{"ntfyTopic":"` + topic + `","ntfyToken":"Bearer ` + token + `"}`,
		`{"ntfyTopic":"` + topic + `","ntfyServer":"https://u:` + token + `@ntfy.example.com"}`,
		`{"ntfyTopic":"` + topic + `","ntfyServer":"` + own.URL + `/sub"}`,
	} {
		if code, body := call("POST", "/api/settings/alert-channels", bad); code == http.StatusOK || !hidden(body) {
			t.Errorf("%s: %d %s", bad, code, body)
		}
	}
	if s := settings.Load(); s.NtfyServer != "" || s.NtfyTopic != "" || s.NtfyToken != "" {
		t.Fatalf("a refused one was saved: %+v", s)
	}
	// the topic alone goes to ntfy's own server
	code, body := call("POST", "/api/settings/alert-channels", `{"ntfyTopic":" `+topic+` ","ntfyServer":"https://ntfy.sh/","ntfyToken":""}`)
	if s := settings.Load(); code != http.StatusOK || s.NtfyServer != "" || s.NtfyTopic != topic || s.NtfyToken != "" {
		t.Fatalf("set: %d %s, saved %+v", code, body, s)
	}
	if code, body = call("POST", "/api/alert-channels/test", `{"to":"ntfy"}`); code != http.StatusOK {
		t.Fatalf("test: %d %s", code, body)
	}
	lang := trayLang(settings.Load().Lang, systemLang)
	if g, at := f.sent(); len(g) != 1 || at[0] != "POST / " || g[0]["topic"] != topic || g[0]["title"] != "magpie" || !strings.Contains(fmt.Sprint(g[0]["message"]), channelName("ntfy", lang)) {
		t.Fatalf("sent %v at %v", g, at)
	}
	// a token for ntfy.sh isn't one's own server's, named by a pasted topic
	if code, body = call("POST", "/api/settings/alert-channels", `{"ntfyServer":"","ntfyToken":"`+token+`"}`); code != http.StatusOK || settings.Load().NtfyToken != token {
		t.Fatalf("token: %d %s", code, body)
	}
	code, body = call("POST", "/api/settings/alert-channels", `{"ntfyTopic":"`+own.URL+`/`+topic+`"}`)
	if s := settings.Load(); code != http.StatusOK || s.NtfyServer != own.URL || s.NtfyTopic != topic || s.NtfyToken != "" {
		t.Fatalf("pasted: %d %s, saved %+v", code, body, s)
	}
	// one's own server and its access token, and another topic there
	call("POST", "/api/settings/alert-channels", `{"ntfyServer":" `+own.URL+`/ ","ntfyToken":" `+token+` "}`)
	call("POST", "/api/settings/alert-channels", `{"ntfyTopic":"other"}`)
	code, body = call("POST", "/api/settings/alert-channels", `{"ntfyTopic":"`+own.URL+`/`+topic+`"}`)
	if s := settings.Load(); code != http.StatusOK || s.NtfyServer != own.URL || s.NtfyTopic != topic || s.NtfyToken != token {
		t.Fatalf("set: %d %s, saved %+v", code, body, s)
	}
	_, got := call("GET", "/api/settings", "")
	_, state := call("GET", "/api/state", "")
	for _, b := range []string{body, got, state} {
		if !hidden(b) {
			t.Errorf("the page was told the topic or the token: %s", b)
		}
	}
	if !strings.Contains(got, `"ntfySet":true`) || !strings.Contains(got, `"ntfyTokenSet":true`) || !strings.Contains(got, `"ntfyServer":"`+own.URL+`"`) {
		t.Errorf("the page wasn't told it is set, and where: %s", got)
	}
	// a Settings save, with the fields blank as the page has them, keeps them
	if code, body = call("POST", "/api/settings", `{"theme":"dark","ntfyServer":"","ntfyTopic":"","ntfyToken":""}`); code != http.StatusOK {
		t.Fatalf("save: %d %s", code, body)
	}
	if s := settings.Load(); s.NtfyServer != own.URL || s.NtfyTopic != topic || s.NtfyToken != token {
		t.Fatalf("a Settings save changed them: %+v", s)
	}
	// every alert goes to it
	n := &notifier{err: errors.New("no notifications here")}
	n.once.Do(func() {})
	n.send("Allowance", "Claude 5h is at 90%")
	g, at := own.sent()
	for deadline := time.Now().Add(5 * time.Second); len(g) < 1 && time.Now().Before(deadline); g, at = own.sent() {
		time.Sleep(10 * time.Millisecond)
	}
	if len(g) != 1 || at[0] != "POST / Bearer "+token || g[0]["topic"] != topic || g[0]["title"] != "Allowance" || g[0]["message"] != "Claude 5h is at 90%" {
		t.Fatalf("the alert went as %v at %v", g, at)
	}
	// and the daily summary, on with it alone
	if code, _ = call("POST", "/api/settings/bark", `{"daily":"21:00"}`); code != http.StatusOK || settings.Load().BarkDaily != "21:00" {
		t.Fatalf("daily on: %d %+v", code, settings.Load())
	}
	d, s := &barkDaily{path: t.TempDir() + "/bark-daily.json"}, settings.Load()
	send := func(title, body string) error { return pushAll(t.Context(), channels(s), title, body) }
	if !d.step(time.Date(2026, 11, 11, 21, 0, 0, 0, time.UTC), s, func() (string, string) { return "magpie · today", "$3.50 · 12 requests" }, send) {
		t.Fatal("the daily summary wasn't sent")
	}
	if g, _ = own.sent(); len(g) != 2 || g[1]["title"] != "magpie · today" || g[1]["message"] != "$3.50 · 12 requests" {
		t.Errorf("the summary went as %v", g)
	}
	// a failed test says why, never the topic or the token
	own.answer(403)
	if code, body = call("POST", "/api/alert-channels/test", `{"to":"ntfy"}`); code == http.StatusOK || !strings.Contains(body, "forbidden") || !hidden(body) {
		t.Errorf("failed test: %d %s", code, body)
	}
	// taken away, all of it goes, the summary with it
	if code, body = call("POST", "/api/settings/alert-channels", `{"ntfyTopic":""}`); code != http.StatusOK || strings.Contains(body, `"ntfy`) {
		t.Fatalf("remove: %d %s", code, body)
	}
	if s := settings.Load(); s.NtfyServer != "" || s.NtfyTopic != "" || s.NtfyToken != "" || s.BarkDaily != "" {
		t.Fatalf("after it went: %+v", s)
	}
}
