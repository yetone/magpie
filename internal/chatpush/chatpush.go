// Package chatpush sends an alert's words to a chat app beside Bark (gandli
// on X): a Telegram bot's message to one chat (Bot API sendMessage), a
// Discord channel's webhook, and a Pushover app's message to a user or group
// (VersunPan on X), a DingTalk group's custom robot and a ServerChan
// (Server酱) SendKey's WeChat push (yingxianyu on X), and a topic on an ntfy
// server (KFCMacdonald_s on X). Each is one POST of JSON. The bot token, the
// webhook addresses, Pushover's token and user key, DingTalk's signing
// secret, the SendKey and ntfy's topic and access token are secrets: an
// error names the server's answer, never them, as the token sits in
// Telegram's address, the webhook's token in its own and the SendKey in
// ServerChan's.
package chatpush

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/redirect"
)

// client follows the app's proxy, as its other requests to the Internet do;
// a var for tests.
var client = &http.Client{Timeout: 15 * time.Second, Transport: proxied(), CheckRedirect: redirect.Keep}

func proxied() http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = netproxy.Func
	return netproxy.Dispatch(t)
}

// TelegramAPI is the Bot API's server; a var for tests, here and in the
// packages that send alerts.
var TelegramAPI = "https://api.telegram.org"

// PushoverAPI is Pushover's message API; a var for tests, as TelegramAPI.
var PushoverAPI = "https://api.pushover.net/1/messages.json"

// ServerChan's push servers, by the SendKey's kind, as its own SDK
// (easychen/serverchan-sdk) picks them: Turbo's (SCT…) is the address the
// key and ".send" follow; Server酱³'s (sctp<uid>t…) and Max's
// (scx-<uid>-…) take the key's uid for %s. Vars for tests.
var (
	ServerChanAPI    = "https://sctapi.ftqq.com/"
	ServerChan3API   = "https://%s.push.ft07.com/send/"
	ServerChanMaxAPI = "https://%s.max.ft07.com/"
)

// NtfyServer is ntfy's own server, for a topic with no other set; a var for
// tests, as TelegramAPI.
var NtfyServer = "https://ntfy.sh"

// The longest text each takes: Telegram's sendMessage 4096 characters,
// Discord's content 2000, Pushover's title 250 and message 1024.
// DingTalk's and ServerChan's documents name no limit for the text, so
// each is cut at Telegram's 4096. ServerChan's title is cut to 32, a limit
// its Turbo is said to have but its documents don't state; the whole title
// then goes over the body, so nothing is lost. ntfy counts bytes, not
// characters: a title of 1024, a message of 4096 (a longer one arrives as
// an attached file) and 8192 for the whole JSON, its server's defaults.
const (
	telegramMax        = 4096
	discordMax         = 2000
	pushoverTitleMax   = 250
	pushoverMax        = 1024
	dingtalkMax        = 4096
	serverChanTitleMax = 32
	serverChanMax      = 4096
	ntfyTitleMax       = 1024
	ntfyMax            = 4096
	ntfyJSONMax        = 8192
)

// icon is magpie's own icon, the one Bark's pushes show, for the webhook's
// messages.
const icon = "https://usemagpie.ai/apple-touch-icon.png"

// Telegram is a bot's token, from @BotFather, and the chat it writes to: a
// user's, group's or channel's numeric id, or a public @name. API is the
// Bot API server to ask, where api.telegram.org is blocked: a self-hosted
// telegram-bot-api or a proxy to Telegram's (Hexguu on X); "" is
// TelegramAPI. The token still goes in its path.
type Telegram struct {
	Token, Chat, API string
}

// On is whether there is a token and a chat to send to.
func (t Telegram) On() bool {
	return strings.TrimSpace(t.Token) != "" && strings.TrimSpace(t.Chat) != ""
}

// Discord is a channel's webhook address, as its Integrations page copies it.
type Discord struct {
	Webhook string
}

// On is whether there is a webhook to send to.
func (d Discord) On() bool { return strings.TrimSpace(d.Webhook) != "" }

// Pushover is an application's API token, from the app made on
// pushover.net, and the user's (or a group's) key it sends to.
type Pushover struct {
	Token, User string
}

// On is whether there is a token and a user key to send to.
func (p Pushover) On() bool {
	return strings.TrimSpace(p.Token) != "" && strings.TrimSpace(p.User) != ""
}

// text is the title over the body, cut to max characters.
func text(title, body string, max int) string {
	s := strings.TrimSpace(title)
	if b := strings.TrimSpace(body); b != "" {
		if s != "" {
			s += "\n"
		}
		s += b
	}
	return cut(s, max)
}

// cut is s cut to max characters (counted in UTF-16 units, which is no more
// than any of the apps counts) with an ellipsis.
func cut(s string, max int) string {
	if len(utf16.Encode([]rune(s))) <= max {
		return s
	}
	n := 0
	for i, r := range s {
		w := utf16.RuneLen(r)
		if n+w > max-1 {
			return strings.TrimRight(s[:i], " \n") + "…"
		}
		n += w
	}
	return s
}

// cutBytes is s cut to max bytes between two characters, with an ellipsis.
func cutBytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	n := max - len("…")
	if n < 0 {
		return ""
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.TrimRight(s[:n], " \n") + "…"
}

// hide takes each secret out of an error's text.
func hide(s string, secrets ...string) string {
	for _, k := range secrets {
		if k = strings.TrimSpace(k); k != "" {
			s = strings.ReplaceAll(s, k, "…")
		}
	}
	return s
}

// reach is a request's failure to reach the server, said without its
// address, which holds the secret.
func reach(who string, err error, secrets ...string) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("%s: %s", who, hide(err.Error(), secrets...))
}

func post(ctx context.Context, addr string, payload any) (*http.Response, []byte, error) {
	b, _ := json.Marshal(payload)
	return postJSON(ctx, client, addr, b, "")
}

// postJSON posts b with c, and bearer as its Authorization when there is one.
func postJSON(ctx context.Context, c *http.Client, addr string, b []byte, bearer string) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", addr, bytes.NewReader(b))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	return resp, raw, nil
}

// PushTelegram sends title and body to t's chat as one plain-text message.
func PushTelegram(ctx context.Context, t Telegram, title, body string) error {
	if !t.On() {
		return errors.New("no Telegram bot token and chat are set")
	}
	token, chat := strings.TrimSpace(t.Token), strings.TrimSpace(t.Chat)
	payload := map[string]any{
		"chat_id":              chat,
		"text":                 text(title, body, telegramMax),
		"link_preview_options": map[string]bool{"is_disabled": true},
	}
	base := strings.TrimSpace(t.API)
	if base == "" {
		base = TelegramAPI
	}
	resp, raw, err := post(ctx, strings.TrimRight(base, "/")+"/bot"+token+"/sendMessage", payload)
	if err != nil {
		return reach("Telegram", err, token)
	}
	var reply struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	json.Unmarshal(raw, &reply)
	if resp.StatusCode/100 == 2 && reply.OK {
		return nil
	}
	say := strings.TrimSpace(reply.Description)
	if say == "" {
		say = http.StatusText(resp.StatusCode)
	}
	return fmt.Errorf("Telegram answered %d: %s", resp.StatusCode, hide(say, token))
}

// PushDiscord posts title and body to d's channel, as magpie, mentioning no
// one whatever the words hold.
func PushDiscord(ctx context.Context, d Discord, title, body string) error {
	if !d.On() {
		return errors.New("no Discord webhook is set")
	}
	hook := strings.TrimSpace(d.Webhook)
	payload := map[string]any{
		"content":          text(title, body, discordMax),
		"username":         "magpie",
		"avatar_url":       icon,
		"allowed_mentions": map[string]any{"parse": []string{}},
	}
	// the address, its path and its last part (the webhook's token), as a
	// server or a proxy may say any of them back
	secrets := []string{hook}
	if u, err := url.Parse(hook); err == nil {
		last := u.Path[strings.LastIndexByte(u.Path, '/')+1:]
		for _, p := range []string{u.String(), u.Path, last} {
			if len(p) >= 8 {
				secrets = append(secrets, p)
			}
		}
	}
	resp, raw, err := post(ctx, hook, payload)
	if err != nil {
		return reach("Discord webhook", err, secrets...)
	}
	if resp.StatusCode/100 == 2 {
		return nil
	}
	var reply struct {
		Message string `json:"message"`
	}
	json.Unmarshal(raw, &reply)
	say := strings.TrimSpace(reply.Message)
	if say == "" {
		say = http.StatusText(resp.StatusCode)
	}
	return fmt.Errorf("Discord answered %d: %s", resp.StatusCode, hide(say, secrets...))
}

// PushPushover sends title and body to p's user as one plain-text message:
// the title as Pushover's title, the body as its message.
func PushPushover(ctx context.Context, p Pushover, title, body string) error {
	if !p.On() {
		return errors.New("no Pushover API token and user key are set")
	}
	token, user := strings.TrimSpace(p.Token), strings.TrimSpace(p.User)
	title, msg := strings.TrimSpace(title), strings.TrimSpace(body)
	if msg == "" {
		// a message is required; a title alone is said as one
		title, msg = "", title
	}
	payload := map[string]any{
		"token":   token,
		"user":    user,
		"message": cut(msg, pushoverMax),
	}
	if title != "" {
		payload["title"] = cut(title, pushoverTitleMax)
	}
	resp, raw, err := post(ctx, PushoverAPI, payload)
	if err != nil {
		return reach("Pushover", err, token, user)
	}
	var reply struct {
		Status int      `json:"status"`
		Errors []string `json:"errors"`
	}
	json.Unmarshal(raw, &reply)
	if resp.StatusCode/100 == 2 && reply.Status == 1 {
		return nil
	}
	say := strings.TrimSpace(strings.Join(reply.Errors, "; "))
	if say == "" {
		say = http.StatusText(resp.StatusCode)
	}
	return fmt.Errorf("Pushover answered %d: %s", resp.StatusCode, hide(say, token, user))
}

// DingTalk is a DingTalk group's custom robot (自定义机器人): its webhook
// address, as the robot's settings copy it
// (https://oapi.dingtalk.com/robot/send?access_token=…), and its signing
// secret (加签, SEC…), "" for a robot that checks a keyword or the
// sender's IP instead.
type DingTalk struct {
	Webhook, Secret string
}

// On is whether there is a webhook to send to.
func (d DingTalk) On() bool { return strings.TrimSpace(d.Webhook) != "" }

// now is the clock a DingTalk signature is made with; a var for tests.
var now = time.Now

// dingtalkSign is DingTalk's 加签: HMAC-SHA256, keyed with the secret, of
// the timestamp in milliseconds, a newline and the secret, in base64 (its
// "customize robot security settings" page). The request carries it, and
// the timestamp, in its query; DingTalk takes one made within the hour.
func dingtalkSign(ms int64, secret string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(strconv.FormatInt(ms, 10) + "\n" + secret))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

// PushDingTalk sends title and body to d's group as one text message. A
// robot whose security is a keyword sends only what holds it, so a text
// that doesn't name magpie is headed "magpie · ", and "magpie" is a
// keyword every alert holds.
func PushDingTalk(ctx context.Context, d DingTalk, title, body string) error {
	if !d.On() {
		return errors.New("no DingTalk robot webhook is set")
	}
	hook, secret := strings.TrimSpace(d.Webhook), strings.TrimSpace(d.Secret)
	secrets := []string{hook, secret}
	u, err := url.Parse(hook)
	if err != nil {
		return errors.New("DingTalk: the robot's webhook isn't an address")
	}
	if tok := u.Query().Get("access_token"); len(tok) >= 8 {
		secrets = append(secrets, tok)
	}
	if secret != "" {
		q := u.Query()
		ms := now().UnixMilli()
		q.Set("timestamp", strconv.FormatInt(ms, 10))
		q.Set("sign", dingtalkSign(ms, secret))
		u.RawQuery = q.Encode()
	}
	title = strings.TrimSpace(title)
	if !strings.Contains(strings.ToLower(title+" "+body), "magpie") {
		if title == "" {
			title = "magpie"
		} else {
			title = "magpie · " + title
		}
	}
	payload := map[string]any{
		"msgtype": "text",
		"text":    map[string]string{"content": text(title, body, dingtalkMax)},
	}
	resp, raw, err := post(ctx, u.String(), payload)
	if err != nil {
		return reach("DingTalk", err, secrets...)
	}
	// errcode is a number, though DingTalk's own example writes it "0"
	var reply struct {
		Code json.Number `json:"errcode"`
		Msg  string      `json:"errmsg"`
	}
	json.Unmarshal(raw, &reply)
	if resp.StatusCode/100 == 2 && reply.Code == "0" {
		return nil
	}
	say := strings.TrimSpace(reply.Code.String() + " " + strings.TrimSpace(reply.Msg))
	if say == "" {
		say = http.StatusText(resp.StatusCode)
	}
	return fmt.Errorf("DingTalk answered %d: %s", resp.StatusCode, hide(say, secrets...))
}

// ServerChan is a ServerChan (Server酱) SendKey: Turbo's SCT…, Server酱³'s
// sctp<uid>t… or Max's scx-<uid>-…, as sct.ftqq.com or sc3.ft07.com shows
// it.
type ServerChan struct {
	Key string
}

// On is whether there is a SendKey to send with.
func (c ServerChan) On() bool { return strings.TrimSpace(c.Key) != "" }

var (
	serverChan3Key   = lazyre.New(`^sctp([0-9]+)t`)
	serverChanMaxKey = lazyre.New(`^scx-([1-9][0-9]{0,19})-.+$`)
)

// ServerChanURL is where key's pushes go, as ServerChan's SDK picks it from
// the key's start; "" for an sctp or scx- key with no uid in it, which its
// SDK refuses too rather than send it to Turbo.
func ServerChanURL(key string) string {
	key = strings.TrimSpace(key)
	path := url.PathEscape(key) + ".send"
	switch {
	case strings.HasPrefix(key, "scx-"):
		if m := serverChanMaxKey.FindStringSubmatch(key); m != nil {
			return fmt.Sprintf(ServerChanMaxAPI, m[1]) + path
		}
		return ""
	case strings.HasPrefix(key, "sctp"):
		if m := serverChan3Key.FindStringSubmatch(key); m != nil {
			return fmt.Sprintf(ServerChan3API, m[1]) + path
		}
		return ""
	}
	return ServerChanAPI + path
}

// PushServerChan sends title and body with c's SendKey: the title (one
// line, cut to 32 characters) as its title, the body as desp, which
// ServerChan reads as Markdown, so each line is its own paragraph. A title
// that was cut goes whole over the body.
func PushServerChan(ctx context.Context, c ServerChan, title, body string) error {
	if !c.On() {
		return errors.New("no ServerChan SendKey is set")
	}
	key := strings.TrimSpace(c.Key)
	addr := ServerChanURL(key)
	if addr == "" {
		return errors.New("ServerChan: the SendKey has no uid after sctp or scx-")
	}
	// the title may hold no line break
	title = strings.Join(strings.Fields(title), " ")
	body = strings.TrimSpace(body)
	short := cut(title, serverChanTitleMax)
	if short == "" {
		short = "magpie"
	}
	if short != title && title != "" {
		body = strings.TrimSpace(title + "\n" + body)
	}
	payload := map[string]any{
		"title": short,
		"desp":  strings.ReplaceAll(cut(body, serverChanMax), "\n", "\n\n"),
	}
	resp, raw, err := post(ctx, addr, payload)
	if err != nil {
		return reach("ServerChan", err, key)
	}
	var reply struct {
		Code    *json.Number `json:"code"`
		Message string       `json:"message"`
	}
	json.Unmarshal(raw, &reply)
	if resp.StatusCode/100 == 2 && reply.Code != nil && *reply.Code == "0" {
		return nil
	}
	say := strings.TrimSpace(reply.Message)
	if say == "" && reply.Code != nil {
		say = "code " + reply.Code.String()
	}
	if say == "" {
		say = http.StatusText(resp.StatusCode)
	}
	return fmt.Errorf("ServerChan answered %d: %s", resp.StatusCode, hide(say, key))
}

// Ntfy is a topic on an ntfy server and, where the topic asks for one, an
// access token (tk_…). Server is its address, "" for NtfyServer. Whoever
// knows a topic can read it, so it is as secret as the token.
type Ntfy struct {
	Server, Topic, Token string
}

// On is whether there is a topic to send to.
func (n Ntfy) On() bool { return strings.TrimSpace(n.Topic) != "" }

// ntfyJSON is the message ntfy's server is posted, each part within what it
// takes, and the message cut further should its quotes and line breaks
// carry the JSON past the longest one it reads.
func ntfyJSON(topic, title, msg string) []byte {
	with := func(max int) []byte {
		in := map[string]string{"topic": topic, "message": cutBytes(msg, max)}
		if title != "" {
			in["title"] = cutBytes(title, ntfyTitleMax)
		}
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false) // six bytes for each & < >
		e.Encode(in)
		return b.Bytes()
	}
	if b := with(ntfyMax); len(b) <= ntfyJSONMax {
		return b
	}
	return with(sort.Search(ntfyMax, func(n int) bool { return len(with(n+1)) > ntfyJSONMax }))
}

// PushNtfy publishes title and body to n's topic as ntfy's "Publish as
// JSON" says: a POST to the server's own address, not the topic's, with the
// title as its title and the body as its message. It follows no redirect,
// which would hand the topic to another server, or turn the POST into a GET
// that ntfy answers 200 with its web page.
func PushNtfy(ctx context.Context, n Ntfy, title, body string) error {
	if !n.On() {
		return errors.New("no ntfy topic is set")
	}
	topic, token := strings.TrimSpace(n.Topic), strings.TrimSpace(n.Token)
	title, msg := strings.TrimSpace(strings.ToValidUTF8(title, "\uFFFD")), strings.TrimSpace(strings.ToValidUTF8(body, "\uFFFD"))
	if msg == "" {
		// an empty message arrives as "triggered"; a title alone is said as one
		title, msg = "", title
	}
	base := strings.TrimRight(strings.TrimSpace(n.Server), "/")
	if base == "" {
		base = NtfyServer
	}
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, raw, err := postJSON(ctx, &c, base+"/", ntfyJSON(topic, title, msg), token)
	if err != nil {
		return reach("ntfy", err, token, topic)
	}
	var reply struct {
		ID    string `json:"id"`
		Error string `json:"error"`
	}
	json.Unmarshal(raw, &reply)
	if resp.StatusCode/100 == 2 {
		if reply.ID != "" {
			return nil
		}
		return fmt.Errorf("ntfy answered %d, but not as an ntfy server does: check the server's address", resp.StatusCode)
	}
	if resp.StatusCode/100 == 3 {
		if to, err := resp.Location(); err == nil && to.Host != "" {
			return fmt.Errorf("ntfy answered %d: it moved to %s; if that is your server, set that address", resp.StatusCode, hide(to.Scheme+"://"+to.Host, token, topic))
		}
	}
	say := strings.TrimSpace(reply.Error)
	if say == "" {
		say = http.StatusText(resp.StatusCode)
	}
	return fmt.Errorf("ntfy answered %d: %s", resp.StatusCode, hide(say, token, topic))
}
