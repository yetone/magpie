package chatpush

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// fake is a Telegram, Discord, Pushover, DingTalk, ServerChan or ntfy
// server: it records each request and answers with code and say.
type fake struct {
	mu   sync.Mutex
	got  []map[string]any
	reqs []string
	ct   []string
	auth []string
	size []int
	code int
	say  string
	*httptest.Server
}

func newFake(t *testing.T, code int, say string) *fake {
	f := &fake{code: code, say: say}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		f.mu.Lock()
		f.got, f.reqs, f.ct = append(f.got, m), append(f.reqs, r.Method+" "+r.URL.String()), append(f.ct, r.Header.Get("Content-Type"))
		f.auth, f.size = append(f.auth, r.Header.Get("Authorization")), append(f.size, len(b))
		f.mu.Unlock()
		if f.code == http.StatusNoContent {
			w.WriteHeader(f.code)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(f.code)
		io.WriteString(w, f.say)
	}))
	t.Cleanup(f.Close)
	old, api, po := client, TelegramAPI, PushoverAPI
	sc, sc3, scm, nt := ServerChanAPI, ServerChan3API, ServerChanMaxAPI, NtfyServer
	client = &http.Client{} // the test's own: never the system proxy, never the network
	TelegramAPI, PushoverAPI, NtfyServer = f.URL, f.URL+"/1/messages.json", f.URL
	ServerChanAPI, ServerChan3API, ServerChanMaxAPI = f.URL+"/", f.URL+"/sc3/%s/send/", f.URL+"/max/%s/"
	t.Cleanup(func() {
		client, TelegramAPI, PushoverAPI = old, api, po
		ServerChanAPI, ServerChan3API, ServerChanMaxAPI, NtfyServer = sc, sc3, scm, nt
	})
	return f
}

const (
	botToken = "7123456789:AAHfakeTokenForTestsOnly_abcdefghij"
	hookPath = "/api/webhooks/1311234567890123456/fakeWebhookTokenForTestsOnly-abcdefghijklmnop"
	// Pushover's own examples' shape: 30 letters and digits each
	appToken = "azGDORePK8gMaC0QOYAMyEEuzJnyUi"
	userKey  = "uQiRzpo4DXghDmr9QzzfQu27cmVRsG"
	// a DingTalk robot's access_token (64 hex digits) and signing secret
	dingToken = "0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c4b5a69788796a5b4c3d2e1f0"
	// DingTalk's sample's inputs (timestamp 1577262236757, secret "this is
	// secret") signed by its Python sample code: hmac.new(secret,
	// "{ts}\n{secret}", sha256), base64
	dingKnownSign = "hmPWwU+7lVdm3ZZz0r9tSfx0L4Q26jWOZr9+Gs6EZQM="
	dingSecret    = "SECfakeSecretForTestsOnly0123456789abcdef0123456789abcdef01234567"
	// ServerChan SendKeys of each kind
	sctKey  = "SCT123456TfakeSendKeyForTestsOnly"
	sctpKey = "sctp4321tfakeSendKeyForTestsOnly"
	scxKey  = "scx-77-fakeSendKeyForTestsOnly"
	// an ntfy topic, and an access token of the shape its server makes
	ntTopic = "alerts_fake-topic-ForTestsOnly"
	ntToken = "tk_fakeTokenForTestsOnly0123456789"
	ntOK    = `{"id":"xE73Iyuabi","time":1764300000,"expires":1764343200,"event":"message","topic":"t","message":"x"}`
)

// A message goes to Telegram as the Bot API documents sendMessage: a POST
// of JSON to /bot<token>/sendMessage with chat_id and text, the title over
// the body, in plain text with no link preview.
func TestTelegramSendMessage(t *testing.T) {
	f := newFake(t, 200, `{"ok":true,"result":{"message_id":7,"chat":{"id":123456789,"type":"private"},"date":1764300000,"text":"x"}}`)
	if err := PushTelegram(context.Background(), Telegram{Token: " " + botToken + " ", Chat: " 123456789 "}, "Allowance", "Claude 5h is at 90%"); err != nil {
		t.Fatal(err)
	}
	if len(f.reqs) != 1 || f.reqs[0] != "POST /bot"+botToken+"/sendMessage" || !strings.HasPrefix(f.ct[0], "application/json") {
		t.Fatalf("requests %v %v", f.reqs, f.ct)
	}
	g := f.got[0]
	if g["chat_id"] != "123456789" || g["text"] != "Allowance\nClaude 5h is at 90%" || g["parse_mode"] != nil {
		t.Errorf("sent %v", g)
	}
	if lp, _ := g["link_preview_options"].(map[string]any); lp["is_disabled"] != true {
		t.Errorf("link preview %v", g["link_preview_options"])
	}
	// a public channel's @name goes as written
	if err := PushTelegram(context.Background(), Telegram{Token: botToken, Chat: "@magpie_alerts"}, "t", "b"); err != nil || f.got[1]["chat_id"] != "@magpie_alerts" {
		t.Errorf("@name: %v %v", err, f.got[1])
	}
}

// A Bot API server of the user's own (Hexguu on X: api.telegram.org is
// blocked where they are) takes the message in Telegram's place, with the
// token in its path after the server's own; a slash at its end is no
// matter.
func TestTelegramOwnAPIServer(t *testing.T) {
	telegram := newFake(t, 200, `{"ok":true,"result":{}}`)
	own := newFake(t, 200, `{"ok":true,"result":{"message_id":8}}`)
	TelegramAPI = telegram.URL
	for _, api := range []string{own.URL + "/tg", " " + own.URL + "/tg/ "} {
		if err := PushTelegram(context.Background(), Telegram{Token: botToken, Chat: "1", API: api}, "t", "b"); err != nil {
			t.Fatal(err)
		}
	}
	if len(telegram.reqs) != 0 {
		t.Errorf("Telegram's own server was asked: %v", telegram.reqs)
	}
	for _, r := range own.reqs {
		if r != "POST /tg/bot"+botToken+"/sendMessage" {
			t.Errorf("own server asked %v", own.reqs)
		}
	}
	if len(own.reqs) != 2 || own.got[0]["chat_id"] != "1" {
		t.Fatalf("own server got %v %v", own.reqs, own.got)
	}
	// "" is Telegram's own
	if err := PushTelegram(context.Background(), Telegram{Token: botToken, Chat: "1", API: " "}, "t", "b"); err != nil || len(telegram.reqs) != 1 {
		t.Errorf("no server of one's own: %v %v", err, telegram.reqs)
	}
	// a server of one's own that can't be reached is said without the token
	own.Close()
	if err := PushTelegram(context.Background(), Telegram{Token: botToken, Chat: "1", API: own.URL}, "t", "b"); err == nil || strings.Contains(err.Error(), botToken) {
		t.Fatalf("unreachable: %v", err)
	}
}

// Telegram's refusal is said with its description, never the token, and
// nothing is sent without a token and a chat.
func TestTelegramRefusalHidesToken(t *testing.T) {
	f := newFake(t, 400, `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`)
	err := PushTelegram(context.Background(), Telegram{Token: botToken, Chat: "1"}, "t", "b")
	if err == nil || !strings.Contains(err.Error(), "chat not found") || strings.Contains(err.Error(), botToken) {
		t.Fatalf("error %v", err)
	}
	// a 200 that says ok:false is a refusal too
	f.code, f.say = 200, `{"ok":false,"description":"Unauthorized `+botToken+`"}`
	if err := PushTelegram(context.Background(), Telegram{Token: botToken, Chat: "1"}, "t", "b"); err == nil || strings.Contains(err.Error(), botToken) {
		t.Fatalf("ok:false: %v", err)
	}
	n := len(f.reqs)
	for _, tg := range []Telegram{{Token: botToken}, {Chat: "1"}, {Token: " ", Chat: " "}} {
		if PushTelegram(context.Background(), tg, "t", "b") == nil {
			t.Errorf("%+v sent", tg)
		}
	}
	if len(f.reqs) != n {
		t.Errorf("a request went with no token or chat")
	}
	// a server that can't be reached is said without the address, which holds the token
	f.Close()
	if err := PushTelegram(context.Background(), Telegram{Token: botToken, Chat: "1"}, "t", "b"); err == nil || strings.Contains(err.Error(), botToken) || strings.Contains(err.Error(), "AAHfake") {
		t.Fatalf("unreachable: %v", err)
	}
}

// A message goes to Discord as Execute Webhook documents it: a POST of JSON
// with content, as magpie, mentioning no one; 204 No Content is sent.
func TestDiscordExecuteWebhook(t *testing.T) {
	f := newFake(t, http.StatusNoContent, "")
	if err := PushDiscord(context.Background(), Discord{Webhook: " " + f.URL + hookPath + " "}, "Balance", "@everyone OpenRouter is down to $4.80"); err != nil {
		t.Fatal(err)
	}
	if len(f.reqs) != 1 || f.reqs[0] != "POST "+hookPath || !strings.HasPrefix(f.ct[0], "application/json") {
		t.Fatalf("requests %v %v", f.reqs, f.ct)
	}
	g := f.got[0]
	if g["content"] != "Balance\n@everyone OpenRouter is down to $4.80" || g["username"] != "magpie" {
		t.Errorf("sent %v", g)
	}
	am, _ := g["allowed_mentions"].(map[string]any)
	if p, ok := am["parse"].([]any); !ok || len(p) != 0 {
		t.Errorf("allowed_mentions %v: an @everyone in the words would ping", g["allowed_mentions"])
	}
	// with ?wait=true Discord answers 200 with the message
	f.code, f.say = 200, `{"id":"1","content":"x"}`
	if err := PushDiscord(context.Background(), Discord{Webhook: f.URL + hookPath + "?wait=true"}, "t", "b"); err != nil {
		t.Errorf("wait=true: %v", err)
	}
}

// Discord's refusal is said with its message, never the webhook's address
// or token.
func TestDiscordRefusalHidesWebhook(t *testing.T) {
	f := newFake(t, 404, `{"message": "Unknown Webhook", "code": 10015}`)
	hook := f.URL + hookPath
	err := PushDiscord(context.Background(), Discord{Webhook: hook}, "t", "b")
	if err == nil || !strings.Contains(err.Error(), "Unknown Webhook") || strings.Contains(err.Error(), "fakeWebhookToken") {
		t.Fatalf("error %v", err)
	}
	if PushDiscord(context.Background(), Discord{Webhook: "  "}, "t", "b") == nil || len(f.reqs) != 1 {
		t.Errorf("sent with no webhook")
	}
	f.Close()
	if err := PushDiscord(context.Background(), Discord{Webhook: hook}, "t", "b"); err == nil || strings.Contains(err.Error(), "fakeWebhookToken") || strings.Contains(err.Error(), "1311234567890123456") {
		t.Fatalf("unreachable: %v", err)
	}
}

// A message goes to Pushover as its Message API documents it: a POST of
// JSON to /1/messages.json with token, user, message and title. A title
// alone goes as the message, which Pushover requires.
func TestPushoverMessage(t *testing.T) {
	f := newFake(t, 200, `{"status":1,"request":"647d2300-702c-4b38-8b2f-d56326ae460b"}`)
	if err := PushPushover(context.Background(), Pushover{Token: " " + appToken + " ", User: " " + userKey + " "}, "Allowance", "Claude 5h is at 90%"); err != nil {
		t.Fatal(err)
	}
	if len(f.reqs) != 1 || f.reqs[0] != "POST /1/messages.json" || !strings.HasPrefix(f.ct[0], "application/json") {
		t.Fatalf("requests %v %v", f.reqs, f.ct)
	}
	g := f.got[0]
	if g["token"] != appToken || g["user"] != userKey || g["title"] != "Allowance" || g["message"] != "Claude 5h is at 90%" || len(g) != 4 {
		t.Errorf("sent %v", g)
	}
	if err := PushPushover(context.Background(), Pushover{Token: appToken, User: userKey}, "magpie", " "); err != nil {
		t.Fatal(err)
	}
	if g := f.got[1]; g["message"] != "magpie" || g["title"] != nil {
		t.Errorf("a title alone went as %v", g)
	}
}

// Pushover's refusal is said with its errors, never the token or the user
// key, and nothing is sent without both. A 200 is sent only with status 1.
func TestPushoverRefusalHidesKeys(t *testing.T) {
	f := newFake(t, 400, `{"user":"invalid","errors":["user identifier is not a valid user, group, or subscribed user key"],"status":0,"request":"5042853c-402d-4a18-abcb-168734a801de"}`)
	p := Pushover{Token: appToken, User: userKey}
	err := PushPushover(context.Background(), p, "t", "b")
	if err == nil || !strings.Contains(err.Error(), "not a valid user") || strings.Contains(err.Error(), appToken) || strings.Contains(err.Error(), userKey) {
		t.Fatalf("error %v", err)
	}
	// the errors may name the token; it is hidden
	f.say = `{"token":"invalid","errors":["application token is invalid: ` + appToken + `"],"status":0}`
	if err := PushPushover(context.Background(), p, "t", "b"); err == nil || !strings.Contains(err.Error(), "token is invalid") || strings.Contains(err.Error(), appToken) {
		t.Fatalf("token named: %v", err)
	}
	// over the month's messages: 429, said as Pushover's words or its status
	f.code, f.say = 429, `{"errors":["message limit reached"],"status":0}`
	if err := PushPushover(context.Background(), p, "t", "b"); err == nil || !strings.Contains(err.Error(), "429") || !strings.Contains(err.Error(), "message limit reached") {
		t.Fatalf("429: %v", err)
	}
	f.code, f.say = 500, `oops`
	if err := PushPushover(context.Background(), p, "t", "b"); err == nil || !strings.Contains(err.Error(), "Internal Server Error") {
		t.Fatalf("500: %v", err)
	}
	// a 200 that doesn't say status 1 isn't a message sent
	f.code, f.say = 200, `{"status":0,"errors":["down"]}`
	if err := PushPushover(context.Background(), p, "t", "b"); err == nil || !strings.Contains(err.Error(), "down") {
		t.Fatalf("status 0: %v", err)
	}
	n := len(f.reqs)
	for _, po := range []Pushover{{Token: appToken}, {User: userKey}, {Token: " ", User: " "}} {
		if PushPushover(context.Background(), po, "t", "b") == nil {
			t.Errorf("%+v sent", po)
		}
	}
	if len(f.reqs) != n {
		t.Errorf("a request went with no token or user key")
	}
	f.Close()
	if err := PushPushover(context.Background(), p, "t", "b"); err == nil || strings.Contains(err.Error(), appToken) || strings.Contains(err.Error(), userKey) {
		t.Fatalf("unreachable: %v", err)
	}
}

// A long message is cut within each app's limit, Telegram's 4096
// characters, Discord's 2000 and Pushover's 1024 (250 for its title), ending
// in an ellipsis, and a character
// outside the BMP is never cut in half.
func TestMessageCutToLimit(t *testing.T) {
	long := strings.Repeat("额度 near its end · 🐦 ", 400)
	f := newFake(t, 200, `{"ok":true,"result":{}}`)
	if err := PushTelegram(context.Background(), Telegram{Token: botToken, Chat: "1"}, "magpie · today", long); err != nil {
		t.Fatal(err)
	}
	tg, _ := f.got[0]["text"].(string)
	if n := len(utf16.Encode([]rune(tg))); n > telegramMax || n < telegramMax-4 || !strings.HasSuffix(tg, "…") || !strings.HasPrefix(tg, "magpie · today\n") || strings.ContainsRune(tg, '�') {
		t.Errorf("Telegram text is %d UTF-16 units, ends %q", n, tg[len(tg)-8:])
	}
	d := newFake(t, http.StatusNoContent, "")
	if err := PushDiscord(context.Background(), Discord{Webhook: d.URL + hookPath}, "magpie · today", long); err != nil {
		t.Fatal(err)
	}
	dc, _ := d.got[0]["content"].(string)
	if n := len(utf16.Encode([]rune(dc))); n > discordMax || n < discordMax-4 || !strings.HasSuffix(dc, "…") || strings.ContainsRune(dc, '�') {
		t.Errorf("Discord content is %d UTF-16 units", n)
	}
	po := newFake(t, 200, `{"status":1,"request":"r"}`)
	if err := PushPushover(context.Background(), Pushover{Token: appToken, User: userKey}, long, long); err != nil {
		t.Fatal(err)
	}
	for k, max := range map[string]int{"message": pushoverMax, "title": pushoverTitleMax} {
		v, _ := po.got[0][k].(string)
		if n := len(utf16.Encode([]rune(v))); n > max || n < max-4 || !strings.HasSuffix(v, "…") || strings.ContainsRune(v, '�') {
			t.Errorf("Pushover %s is %d UTF-16 units", k, n)
		}
	}
	dt := newFake(t, 200, `{"errcode":0,"errmsg":"ok"}`)
	if err := PushDingTalk(context.Background(), DingTalk{Webhook: dt.URL + "/robot/send?access_token=" + dingToken}, "magpie · today", long); err != nil {
		t.Fatal(err)
	}
	tx, _ := dt.got[0]["text"].(map[string]any)
	if v, _ := tx["content"].(string); len(utf16.Encode([]rune(v))) > dingtalkMax || len(utf16.Encode([]rune(v))) < dingtalkMax-4 || !strings.HasSuffix(v, "…") || strings.ContainsRune(v, '�') {
		t.Errorf("DingTalk content is %d UTF-16 units", len(utf16.Encode([]rune(v))))
	}
	// a short one goes whole
	if got := text("t", "b", 10); got != "t\nb" {
		t.Errorf("short: %q", got)
	}
}

// A DingTalk robot's message is a POST of JSON to its webhook, msgtype text
// with the title over the body. With a signing secret the address also
// carries timestamp and sign: HMAC-SHA256 keyed with the secret over
// "<timestamp ms>\n<secret>", in base64, as DingTalk's security settings
// page documents it (its Python sample's answer for these inputs, worked
// out by hand below).
func TestDingTalkSignedText(t *testing.T) {
	f := newFake(t, 200, `{"errcode":0,"errmsg":"ok"}`)
	oldNow := now
	now = func() time.Time { return time.UnixMilli(1764300000123) }
	t.Cleanup(func() { now = oldNow })
	hook := f.URL + "/robot/send?access_token=" + dingToken
	if err := PushDingTalk(context.Background(), DingTalk{Webhook: " " + hook + " ", Secret: " " + dingSecret + " "}, "magpie · Allowance", "Claude 5h is at 90%"); err != nil {
		t.Fatal(err)
	}
	if len(f.reqs) != 1 || !strings.HasPrefix(f.ct[0], "application/json") {
		t.Fatalf("requests %v %v", f.reqs, f.ct)
	}
	u, _ := url.Parse(strings.TrimPrefix(f.reqs[0], "POST "))
	q := u.Query()
	m := hmac.New(sha256.New, []byte(dingSecret))
	m.Write([]byte("1764300000123\n" + dingSecret))
	want := base64.StdEncoding.EncodeToString(m.Sum(nil))
	if u.Path != "/robot/send" || q.Get("access_token") != dingToken || q.Get("timestamp") != "1764300000123" || q.Get("sign") != want {
		t.Errorf("address %s, sign want %s", f.reqs[0], want)
	}
	// the sign goes URL-encoded, as DingTalk's sample's quote_plus has it
	if raw := u.RawQuery; strings.Contains(want, "+") && !strings.Contains(raw, "%2B") || strings.Contains(want, "/") && !strings.Contains(raw, "%2F") {
		t.Errorf("sign not encoded: %s", raw)
	}
	g := f.got[0]
	tx, _ := g["text"].(map[string]any)
	if g["msgtype"] != "text" || tx["content"] != "magpie · Allowance\nClaude 5h is at 90%" || len(g) != 2 {
		t.Errorf("sent %v", g)
	}
	// with no secret, the webhook goes as written; errcode as a string is
	// taken too, as DingTalk's own example writes it
	f.say = `{"errcode":"0","errmsg":"ok"}`
	if err := PushDingTalk(context.Background(), DingTalk{Webhook: hook}, "Balance", "OpenRouter is down to $4.80"); err != nil {
		t.Fatal(err)
	}
	if f.reqs[1] != "POST /robot/send?access_token="+dingToken {
		t.Errorf("unsigned address %s", f.reqs[1])
	}
	// a text that doesn't name magpie is headed with it, so a robot whose
	// keyword is magpie takes it
	if tx, _ := f.got[1]["text"].(map[string]any); tx["content"] != "magpie · Balance\nOpenRouter is down to $4.80" {
		t.Errorf("keyword head: %v", f.got[1])
	}
}

// The signature matches the one DingTalk's own sample code makes: for
// timestamp 1577262236757 and secret "this is secret" the base64 HMAC-SHA256
// below, worked out with Python's hmac as the sample does.
func TestDingTalkSignKnownAnswer(t *testing.T) {
	if got := dingtalkSign(1577262236757, "this is secret"); got != dingKnownSign {
		t.Errorf("sign %s, want %s", got, dingKnownSign)
	}
}

// DingTalk's refusal (a 200 with an errcode) is said with its errcode and
// errmsg, never the access_token, the webhook or the secret, and nothing is
// sent without a webhook.
func TestDingTalkRefusalHidesSecrets(t *testing.T) {
	f := newFake(t, 200, `{"errcode":310000,"errmsg":"sign not match, more: [https://ding-doc.dingtalk.com/doc#/serverapi2/qf2nxq] access_token=`+dingToken+`"}`)
	d := DingTalk{Webhook: f.URL + "/robot/send?access_token=" + dingToken, Secret: dingSecret}
	err := PushDingTalk(context.Background(), d, "t", "b")
	if err == nil || !strings.Contains(err.Error(), "310000") || !strings.Contains(err.Error(), "sign not match") || strings.Contains(err.Error(), dingToken) || strings.Contains(err.Error(), dingSecret) {
		t.Fatalf("error %v", err)
	}
	f.say = `{"errcode":300001,"errmsg":"token is not exist"}`
	if err := PushDingTalk(context.Background(), d, "t", "b"); err == nil || !strings.Contains(err.Error(), "token is not exist") {
		t.Fatalf("300001: %v", err)
	}
	// a 200 with no errcode isn't a message sent
	f.say = `{}`
	if err := PushDingTalk(context.Background(), d, "t", "b"); err == nil {
		t.Fatal("a 200 with no errcode passed")
	}
	f.code, f.say = 502, `bad gateway`
	if err := PushDingTalk(context.Background(), d, "t", "b"); err == nil || !strings.Contains(err.Error(), "Bad Gateway") {
		t.Fatalf("502: %v", err)
	}
	n := len(f.reqs)
	if PushDingTalk(context.Background(), DingTalk{Webhook: " ", Secret: dingSecret}, "t", "b") == nil || len(f.reqs) != n {
		t.Errorf("sent with no webhook")
	}
	f.Close()
	if err := PushDingTalk(context.Background(), d, "t", "b"); err == nil || strings.Contains(err.Error(), dingToken) || strings.Contains(err.Error(), dingSecret) {
		t.Fatalf("unreachable: %v", err)
	}
}

// Each kind of SendKey goes where ServerChan's SDK sends it: Turbo's SCT…
// to sctapi.ftqq.com/<key>.send, Server酱³'s sctp<uid>t… to
// <uid>.push.ft07.com/send/<key>.send and Max's scx-<uid>-… to
// <uid>.max.ft07.com/<key>.send; an sctp or scx- key with no uid goes
// nowhere.
func TestServerChanURL(t *testing.T) {
	for key, want := range map[string]string{
		sctKey:              "https://sctapi.ftqq.com/" + sctKey + ".send",
		" " + sctpKey + " ": "https://4321.push.ft07.com/send/" + sctpKey + ".send",
		scxKey:              "https://77.max.ft07.com/" + scxKey + ".send",
		"sctpXt1":           "",
		"scx-0-abc":         "",
		"scx-77":            "",
	} {
		if got := ServerChanURL(key); got != want {
			t.Errorf("%q: %q, want %q", key, got, want)
		}
	}
}

// A ServerChan push is a POST of JSON with title and desp: the title on one
// line, cut to 32 characters with the whole of it over the body then, and
// the body's lines each a Markdown paragraph. It is sent only on code 0.
func TestServerChanSend(t *testing.T) {
	f := newFake(t, 200, `{"code":0,"message":"","data":{"pushid":"1","readkey":"r","error":"SUCCESS","errno":0}}`)
	if err := PushServerChan(context.Background(), ServerChan{Key: " " + sctKey + " "}, "Allowance", "Claude 5h is at 90%\nCodex weekly is at 80%"); err != nil {
		t.Fatal(err)
	}
	if len(f.reqs) != 1 || f.reqs[0] != "POST /"+sctKey+".send" || !strings.HasPrefix(f.ct[0], "application/json") {
		t.Fatalf("requests %v %v", f.reqs, f.ct)
	}
	if g := f.got[0]; g["title"] != "Allowance" || g["desp"] != "Claude 5h is at 90%\n\nCodex weekly is at 80%" || len(g) != 2 {
		t.Errorf("sent %v", g)
	}
	f.say = `{"code":0,"message":"SUCCESS","data":{"pushid":"2"}}`
	long := "magpie · " + strings.Repeat("额度", 30) + "\nsecond line"
	if err := PushServerChan(context.Background(), ServerChan{Key: sctpKey}, long, "body"); err != nil {
		t.Fatal(err)
	}
	g := f.got[1]
	title, _ := g["title"].(string)
	if f.reqs[1] != "POST /sc3/4321/send/"+sctpKey+".send" || len(utf16.Encode([]rune(title))) > serverChanTitleMax || !strings.HasSuffix(title, "…") || strings.Contains(title, "\n") {
		t.Errorf("Server酱³: %s %q", f.reqs[1], title)
	}
	if desp, _ := g["desp"].(string); !strings.HasPrefix(desp, "magpie · 额度") || !strings.Contains(desp, "second line\n\nbody") {
		t.Errorf("a cut title isn't over the body: %q", desp)
	}
	if err := PushServerChan(context.Background(), ServerChan{Key: scxKey}, "t", "b"); err != nil || f.reqs[2] != "POST /max/77/"+scxKey+".send" {
		t.Errorf("Max: %v %v", err, f.reqs)
	}
}

// ServerChan's refusal is said with its message, never the SendKey, and a
// 200 is sent only with code 0.
func TestServerChanRefusalHidesKey(t *testing.T) {
	f := newFake(t, 200, `{"code":40001,"message":"bad pushtoken `+sctKey+`","data":null}`)
	c := ServerChan{Key: sctKey}
	err := PushServerChan(context.Background(), c, "t", "b")
	if err == nil || !strings.Contains(err.Error(), "bad pushtoken") || strings.Contains(err.Error(), sctKey) {
		t.Fatalf("error %v", err)
	}
	f.say = `{"code":20001,"message":""}`
	if err := PushServerChan(context.Background(), c, "t", "b"); err == nil || !strings.Contains(err.Error(), "code 20001") {
		t.Fatalf("code only: %v", err)
	}
	f.say = `{"message":"ok"}`
	if err := PushServerChan(context.Background(), c, "t", "b"); err == nil {
		t.Fatal("a 200 with no code passed")
	}
	f.code, f.say = 500, `oops`
	if err := PushServerChan(context.Background(), c, "t", "b"); err == nil || !strings.Contains(err.Error(), "Internal Server Error") {
		t.Fatalf("500: %v", err)
	}
	n := len(f.reqs)
	for _, k := range []string{" ", "sctpnouid", "scx-0-x"} {
		if PushServerChan(context.Background(), ServerChan{Key: k}, "t", "b") == nil {
			t.Errorf("%q sent", k)
		}
	}
	if len(f.reqs) != n {
		t.Errorf("a request went with no usable SendKey")
	}
	f.Close()
	if err := PushServerChan(context.Background(), c, "t", "b"); err == nil || strings.Contains(err.Error(), sctKey) {
		t.Fatalf("unreachable: %v", err)
	}
}

// An alert is published as ntfy's "Publish as JSON" documents it
// (KFCMacdonald_s on X): a POST to the server's address itself, never the
// topic's, with the topic, the title and the message in the JSON, and the
// access token, where there is one, as a bearer.
func TestNtfyPublish(t *testing.T) {
	f := newFake(t, 200, ntOK)
	own := newFake(t, 200, ntOK)
	NtfyServer = f.URL
	for _, c := range []struct {
		n                    Ntfy
		to                   *fake
		title, body          string
		auth, wTitle, wWords string
	}{
		{Ntfy{Topic: " " + ntTopic + " "}, f, "Allowance", "Claude 5h is at 90%", "", "Allowance", "Claude 5h is at 90%"},
		{Ntfy{Topic: ntTopic, Token: " " + ntToken + " "}, f, " 额度 ", "Claude 5h <90% & \"low\"\n", "Bearer " + ntToken, "额度", "Claude 5h <90% & \"low\""},
		{Ntfy{Server: own.URL + "/", Topic: ntTopic, Token: ntToken}, own, "Allowance", "at 90%", "Bearer " + ntToken, "Allowance", "at 90%"},
		// an empty message would arrive as "triggered"
		{Ntfy{Topic: ntTopic}, f, "Only a title", " ", "", "", "Only a title"},
	} {
		if err := PushNtfy(context.Background(), c.n, c.title, c.body); err != nil {
			t.Fatal(err)
		}
		i := len(c.to.reqs) - 1
		if i < 0 || c.to.reqs[i] != "POST /" || !strings.HasPrefix(c.to.ct[i], "application/json") || c.to.auth[i] != c.auth {
			t.Fatalf("%q: requests %v %v %v", c.title, c.to.reqs, c.to.ct, c.to.auth)
		}
		g := c.to.got[i]
		title, _ := g["title"].(string)
		if g["topic"] != ntTopic || title != c.wTitle || g["message"] != c.wWords || len(g) > 3 {
			t.Errorf("sent %v", g)
		}
	}
	if len(f.reqs) != 3 || len(own.reqs) != 1 {
		t.Errorf("sent %v and %v", f.reqs, own.reqs)
	}
	if err := PushNtfy(context.Background(), Ntfy{Server: f.URL, Token: ntToken}, "a", "b"); err == nil || len(f.reqs) != 3 {
		t.Errorf("sent with no topic: %v", err)
	}
}

// ntfy counts bytes: a title over 1024 is refused, and a message over 4096,
// or JSON over 8192, isn't shown as one. What is cut stays whole characters.
func TestNtfyCutToBytes(t *testing.T) {
	f := newFake(t, 200, ntOK)
	for name, c := range map[string]struct{ title, body string }{
		"three bytes each":    {strings.Repeat("额", 700), strings.Repeat("度", 3000)},
		"four bytes each":     {strings.Repeat("🐦", 500), "a" + strings.Repeat("🐦", 2000)},
		"quotes and newlines": {strings.Repeat(`"`, 2000), strings.Repeat("\"\n", 3000)},
		"control characters":  {"t", strings.Repeat("\x01", 5000)},
		"angle brackets":      {"t", strings.Repeat("<&>", 1300)},
		"not UTF-8":           {"t\xff", strings.Repeat("\xffa", 5000)},
	} {
		if err := PushNtfy(context.Background(), Ntfy{Topic: ntTopic}, c.title, c.body); err != nil {
			t.Fatal(err)
		}
		i := len(f.got) - 1
		title, _ := f.got[i]["title"].(string)
		msg, _ := f.got[i]["message"].(string)
		if len(title) > 1024 || len(msg) > 4096 || f.size[i] > 8192 {
			t.Errorf("%s: a title of %d bytes, a message of %d, %d in all", name, len(title), len(msg), f.size[i])
		}
		if !utf8.ValidString(title) || !utf8.ValidString(msg) || (name != "not UTF-8" && strings.Contains(title+msg, "\uFFFD")) {
			t.Errorf("%s: a character was cut in two", name)
		}
		// no more is cut than has to be
		if name == "angle brackets" {
			if msg != c.body {
				t.Errorf("%s: cut to %d of %d bytes", name, len(msg), len(c.body))
			}
		} else if !strings.HasSuffix(msg, "…") || (len(msg) < 4000 && f.size[i] < 8000) {
			t.Errorf("%s: cut to %d bytes, %d in all", name, len(msg), f.size[i])
		}
	}
	// one at the limit goes whole
	if err := PushNtfy(context.Background(), Ntfy{Topic: ntTopic}, strings.Repeat("x", 1024), strings.Repeat("y", 4096)); err != nil {
		t.Fatal(err)
	}
	if g := f.got[len(f.got)-1]; g["title"] != strings.Repeat("x", 1024) || g["message"] != strings.Repeat("y", 4096) {
		t.Error("a message at the limit was cut")
	}
}

// Why ntfy refused is said in its own words, the topic and the token never.
func TestNtfyRefusalHidesSecrets(t *testing.T) {
	f := newFake(t, 200, "")
	for _, c := range []struct {
		code      int
		say, want string
	}{
		{401, `{"code":40101,"http":401,"error":"unauthorized","link":"https://ntfy.sh/docs/publish/#authentication"}`, "ntfy answered 401: unauthorized"},
		{403, `{"code":40301,"http":403,"error":"no ` + ntToken + ` for ` + ntTopic + `"}`, "ntfy answered 403: no … for …"},
		{429, `{"code":42901,"http":429,"error":"limit reached: too many requests"}`, "ntfy answered 429: limit reached: too many requests"},
		{502, "<html>" + ntTopic + "</html>", "ntfy answered 502: Bad Gateway"},
		// a web page or another service at the address took nothing
		{200, "<!doctype html><title>Welcome</title>", "ntfy answered 200, but not as an ntfy server does: check the server's address"},
		{200, `{"ok":true}`, "ntfy answered 200, but not as an ntfy server does: check the server's address"},
	} {
		f.code, f.say = c.code, c.say
		if err := PushNtfy(context.Background(), Ntfy{Topic: ntTopic, Token: ntToken}, "a", "b"); err == nil || err.Error() != c.want {
			t.Errorf("%d %s: %v", c.code, c.say, err)
		}
	}
	f.Close()
	if err := PushNtfy(context.Background(), Ntfy{Topic: ntTopic, Token: ntToken}, "a", "b"); err == nil || strings.Contains(err.Error(), ntTopic) || strings.Contains(err.Error(), ntToken) || !strings.Contains(err.Error(), "ntfy") {
		t.Errorf("unreachable: %v", err)
	}
}

// A server that redirects gets the topic and the token itself and no one
// else does: not the address it names, nor its own by way of a GET, which
// ntfy answers 200 with its web page. The error says where it moved.
func TestNtfyFollowsNoRedirect(t *testing.T) {
	other := newFake(t, 200, ntOK)
	for _, code := range []int{301, 302, 307, 308} {
		for _, to := range []string{other.URL + "/" + ntTopic + "?auth=" + ntToken, "/elsewhere"} {
			reqs := 0
			moved := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reqs++
				w.Header().Set("Location", to)
				w.WriteHeader(code)
			}))
			err := PushNtfy(context.Background(), Ntfy{Server: moved.URL, Topic: ntTopic, Token: ntToken}, "a", "b")
			moved.Close()
			want := moved.URL
			if strings.HasPrefix(to, "http") {
				want = other.URL
			}
			if err == nil || !strings.Contains(err.Error(), "moved to "+want+";") || strings.Contains(err.Error(), ntTopic) || strings.Contains(err.Error(), ntToken) {
				t.Errorf("%d to %s: %v", code, to, err)
			}
			if reqs != 1 || len(other.reqs) != 0 {
				t.Errorf("%d to %s: %d requests, and %v went to the other server", code, to, reqs, other.reqs)
			}
		}
	}
}
