package settings

import (
	"errors"
	"net/url"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

var (
	// a bot's token as @BotFather gives it: the bot's id, a colon, its secret
	telegramToken = lazyre.New(`^[0-9]+:[A-Za-z0-9_-]+$`)
	// a chat's numeric id (a group's and a channel's are negative) or a
	// public chat's @name
	telegramChat = lazyre.New(`^(-?[0-9]+|@[A-Za-z][A-Za-z0-9_]{3,})$`)
	// Pushover's application token and user (or group) key: 30 letters and
	// digits each, as pushover.net gives them
	pushoverKey = lazyre.New(`^[A-Za-z0-9]{30}$`)
	// a DingTalk robot's signing secret, as its security settings show it
	// under 加签
	dingtalkSecret = lazyre.New(`^SEC[A-Za-z0-9]+$`)
	// a ServerChan SendKey, as its SDK tells the kinds apart: Server酱³'s
	// sctp<uid>t…, Max's scx-<uid>-… (its uid with no leading 0) and
	// Turbo's SCT…; nothing that would leave the key's place in the address
	serverChanKey = lazyre.New(`^(sctp[0-9]+t[A-Za-z0-9]+|scx-[1-9][0-9]{0,19}-[A-Za-z0-9_-]+|SCT[A-Za-z0-9]+)$`)
	// an ntfy topic and access token, as ntfy's server tells them
	ntfyTopic = lazyre.New(`^[-_A-Za-z0-9]{1,64}$`)
	ntfyToken = lazyre.New(`^tk_[-_A-Za-z0-9]+$`)
)

// CheckTelegram says what is wrong with a Telegram bot's token and chat
// (both "" is off), or nil. The token is never named in the error.
func CheckTelegram(token, chat string) error {
	token, chat = strings.TrimSpace(token), strings.TrimSpace(chat)
	if token == "" && chat == "" {
		return nil
	}
	if token == "" || chat == "" {
		return errors.New("a Telegram alert needs both the bot's token and the chat it writes to")
	}
	if !telegramToken.MatchString(token) {
		return errors.New("a Telegram bot token looks like 123456789:AAH…, as @BotFather gives it")
	}
	if !telegramChat.MatchString(chat) {
		return errors.New("a Telegram chat is its numeric id, like 123456789 or -1001234567890, or a public @name")
	}
	return nil
}

// TelegramAPIDefault is Telegram's own Bot API server, the one an empty
// TelegramAPI asks.
const TelegramAPIDefault = "https://api.telegram.org"

// NormalTelegramAPI is a Bot API server as it is kept: trimmed, with no
// slash at its end, and "" for Telegram's own.
func NormalTelegramAPI(addr string) string {
	addr = strings.TrimRight(strings.TrimSpace(addr), "/")
	if strings.EqualFold(addr, TelegramAPIDefault) {
		return ""
	}
	return addr
}

// CheckTelegramAPI says what is wrong with a Bot API server's address (""
// is Telegram's own), or nil: an http:// or https:// address with no login,
// query or fragment, as a bot's /bot<token>/ path is put after it.
func CheckTelegramAPI(addr string) error {
	addr = NormalTelegramAPI(addr)
	if addr == "" {
		return nil
	}
	u, err := url.Parse(addr)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		strings.HasSuffix(addr, "?") || strings.HasSuffix(addr, "#") || strings.ContainsAny(addr, " \t\r\n") {
		return errors.New("a Telegram Bot API server is an http:// or https:// address, like https://api.telegram.org or https://tg.example.com")
	}
	return nil
}

// CheckDiscord says what is wrong with a Discord webhook address ("" is
// off), or nil. The address holds the webhook's token and is never named
// in the error.
func CheckDiscord(hook string) error {
	hook = strings.TrimSpace(hook)
	if hook == "" {
		return nil
	}
	u, err := url.Parse(hook)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.Fragment != "" ||
		!strings.Contains(u.Path, "/webhooks/") || strings.ContainsAny(hook, " \t\r\n") {
		return errors.New("a Discord webhook is the address the channel's Integrations › Webhooks copies, like https://discord.com/api/webhooks/…")
	}
	return nil
}

// CheckPushover says what is wrong with a Pushover application's API token
// and the user key it sends to (both "" is off), or nil. Neither is named in
// the error.
func CheckPushover(token, user string) error {
	token, user = strings.TrimSpace(token), strings.TrimSpace(user)
	if token == "" && user == "" {
		return nil
	}
	if token == "" || user == "" {
		return errors.New("a Pushover alert needs both your user key and an application's API token")
	}
	if !pushoverKey.MatchString(user) {
		return errors.New("a Pushover user key is the 30 letters and digits pushover.net shows at the top of your dashboard")
	}
	if !pushoverKey.MatchString(token) {
		return errors.New("a Pushover API token is the 30 letters and digits of an application you created on pushover.net")
	}
	return nil
}

// CheckDingTalk says what is wrong with a DingTalk robot's webhook address
// and its signing secret ("" for none; both "" is off), or nil. Neither is
// named in the error.
func CheckDingTalk(hook, secret string) error {
	hook, secret = strings.TrimSpace(hook), strings.TrimSpace(secret)
	if hook == "" {
		if secret != "" {
			return errors.New("a DingTalk signing secret needs its robot's webhook")
		}
		return nil
	}
	u, err := url.Parse(hook)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.Fragment != "" ||
		!strings.HasSuffix(u.Path, "/robot/send") || u.Query().Get("access_token") == "" || strings.ContainsAny(hook, " \t\r\n") {
		return errors.New("a DingTalk robot's webhook is the address its settings copy, like https://oapi.dingtalk.com/robot/send?access_token=…")
	}
	if secret != "" && !dingtalkSecret.MatchString(secret) {
		return errors.New("a DingTalk signing secret starts with SEC, as the robot's security settings show it under 加签")
	}
	return nil
}

// CheckServerChan says what is wrong with a ServerChan SendKey ("" is
// off), or nil. The key is never named in the error.
func CheckServerChan(key string) error {
	key = strings.TrimSpace(key)
	if key == "" || serverChanKey.MatchString(key) {
		return nil
	}
	return errors.New("a ServerChan SendKey starts with SCT, sctp or scx-, as sct.ftqq.com or sc3.ft07.com shows it")
}

// NtfyDefault is ntfy's own server, the one an empty NtfyServer means.
const NtfyDefault = "https://ntfy.sh"

// NormalNtfy is an ntfy server, topic and access token as they are kept:
// trimmed, the server with no slash at its end and "" for ntfy's own. A
// topic pasted as its whole address (https://ntfy.sh/mytopic, or
// ntfy.sh/mytopic as ntfy's documents write it) is its server and topic,
// and a server's address that ends in the topic is the server's alone.
func NormalNtfy(server, topic, token string) (string, string, string) {
	server, topic, token = strings.TrimRight(strings.TrimSpace(server), "/"), strings.TrimRight(strings.TrimSpace(topic), "/"), strings.TrimSpace(token)
	if strings.Contains(topic, "/") {
		if !strings.Contains(topic, "://") {
			topic = "https://" + topic
		}
		i := strings.LastIndexByte(topic, '/')
		server, topic = strings.TrimRight(topic[:i], "/"), topic[i+1:]
	}
	if u, err := url.Parse(server); err == nil && topic != "" && u.Host != "" && u.Path == "/"+topic {
		server = strings.TrimSuffix(server, u.Path)
	}
	if strings.EqualFold(server, NtfyDefault) {
		server = ""
	}
	return server, topic, token
}

// CheckNtfy says what is wrong with an ntfy topic ("" is off), its server
// ("" is ntfy's own) and its access token ("" for none), or nil. The server
// and the token are kept with no topic too, for they are set apart. A server
// is an address with no login, path, query or fragment: ntfy can't be served
// under a path, and a message posted to one would be taken for that topic's
// words. The topic and the token are never named in the error.
func CheckNtfy(server, topic, token string) error {
	server, topic, token = NormalNtfy(server, topic, token)
	if topic != "" && !ntfyTopic.MatchString(topic) {
		return errors.New("an ntfy topic is up to 64 letters, digits, - and _, as you subscribed to it in ntfy")
	}
	if server != "" {
		u, err := url.Parse(server)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" ||
			strings.HasSuffix(server, "?") || strings.HasSuffix(server, "#") || strings.ContainsAny(server, " \t\r\n") {
			return errors.New("an ntfy server is an http:// or https:// address with no path, like https://ntfy.sh or https://ntfy.example.com")
		}
	}
	if token != "" && !ntfyToken.MatchString(token) {
		return errors.New("an ntfy access token starts with tk_, as your account on the server shows it")
	}
	return nil
}
