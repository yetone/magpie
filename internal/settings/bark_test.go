package settings

import (
	"strings"
	"testing"
)

func TestCheckBark(t *testing.T) {
	for _, c := range []struct {
		server, key, daily string
		ok                 bool
	}{
		{"", "", "", true},
		{"", "AbC123", "21:00", true},
		{"https://bark.example.com/", "k", "9:05", true},
		{"http://192.168.1.5:8080", "k", "", true},
		{"bark.example.com", "k", "", false},
		{"ftp://x.example.com", "k", "", false},
		{"https://user:pw@x.example.com", "k", "", false},
		{"https://x.example.com/?a=1", "k", "", false},
		{"", "https://api.day.app/AbC123", "", false},
		{"", "two words", "", false},
		{"", "k", "25:00", false},
		{"", "k", "evening", false},
	} {
		err := CheckBark(c.server, c.key, c.daily)
		if (err == nil) != c.ok {
			t.Errorf("%+v: %v", c, err)
		}
		if err != nil && c.key != "" && strings.Contains(err.Error(), c.key) && len(c.key) > 3 {
			t.Errorf("the error names the key: %v", err)
		}
	}
	s, k, d := normalBark(" https://bark.example.com/ ", " k ", "9:05")
	if s != "https://bark.example.com" || k != "k" || d != "09:05" {
		t.Errorf("normal: %q %q %q", s, k, d)
	}
}

// Pushover's API token and user key go together, each the 30 letters and
// digits pushover.net gives, and an error names neither (VersunPan on X).
func TestCheckPushover(t *testing.T) {
	const tok, user = "azGDORePK8gMaC0QOYAMyEEuzJnyUi", "uQiRzpo4DXghDmr9QzzfQu27cmVRsG"
	for _, c := range []struct {
		token, user string
		ok          bool
	}{
		{"", "", true},
		{tok, user, true},
		{" " + tok + " ", user, true},
		{tok, "", false},
		{"", user, false},
		{tok, user[:29], false},
		{tok, user + "x", false},
		{tok[:15] + " " + tok[16:], user, false},
		{tok, user[:29] + "-", false},
	} {
		err := CheckPushover(c.token, c.user)
		if (err == nil) != c.ok {
			t.Errorf("%q %q: %v", c.token, c.user, err)
		}
		if err != nil && (strings.Contains(err.Error(), tok[:10]) || strings.Contains(err.Error(), user[:10])) {
			t.Errorf("the error names a key: %v", err)
		}
	}
}

// A Bot API server of one's own (Hexguu on X) is an http(s) address that
// a bot's /bot<token>/ path can follow: no login, query or fragment. It
// is kept with no slash at its end, and Telegram's own is kept as "".
func TestCheckTelegramAPI(t *testing.T) {
	for _, c := range []struct {
		addr, kept string
		ok         bool
	}{
		{"", "", true},
		{" https://api.telegram.org/ ", "", true},
		{"https://tg.example.com/", "https://tg.example.com", true},
		{"http://10.0.0.2:8081", "http://10.0.0.2:8081", true},
		{" https://proxy.example.com/telegram// ", "https://proxy.example.com/telegram", true},
		{"tg.example.com", "", false},
		{"ftp://tg.example.com", "", false},
		{"https://", "", false},
		{"https://me:pw@tg.example.com", "", false},
		{"https://tg.example.com/?a=1", "", false},
		{"https://tg.example.com/?", "", false},
		{"https://tg.example.com#x", "", false},
		{"https://tg.example.com/a b", "", false},
	} {
		err := CheckTelegramAPI(c.addr)
		if (err == nil) != c.ok {
			t.Errorf("%q: %v", c.addr, err)
		}
		if c.ok && NormalTelegramAPI(c.addr) != c.kept {
			t.Errorf("%q is kept as %q, want %q", c.addr, NormalTelegramAPI(c.addr), c.kept)
		}
	}
}

// A DingTalk robot's webhook is the address its settings copy, with its
// access_token, and its signing secret, optional, starts with SEC; an error
// names neither, and a secret alone is refused (yingxianyu on X).
func TestCheckDingTalk(t *testing.T) {
	const tok = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	const hook = "https://oapi.dingtalk.com/robot/send?access_token=" + tok
	const sec = "SEC1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b"
	for _, c := range []struct {
		hook, secret string
		ok           bool
	}{
		{"", "", true},
		{hook, "", true},
		{" " + hook + " ", " " + sec + " ", true},
		{"https://oapi.dingtalk.io/robot/send?access_token=" + tok, sec, true},
		{"", sec, false},
		{"https://oapi.dingtalk.com/robot/send", "", false},
		{"https://oapi.dingtalk.com/robot/send?access_token=", "", false},
		{"oapi.dingtalk.com/robot/send?access_token=" + tok, "", false},
		{"https://oapi.dingtalk.com/other?access_token=" + tok, "", false},
		{"https://u:p@oapi.dingtalk.com/robot/send?access_token=" + tok, "", false},
		{hook, sec[3:], false},
		{hook, sec + " x", false},
	} {
		err := CheckDingTalk(c.hook, c.secret)
		if (err == nil) != c.ok {
			t.Errorf("%q %q: %v", c.hook, c.secret, err)
		}
		if err != nil && (strings.Contains(err.Error(), tok[:12]) || strings.Contains(err.Error(), sec[:12])) {
			t.Errorf("the error names a secret: %v", err)
		}
	}
}

// A ServerChan SendKey is Turbo's SCT…, Server酱³'s sctp<uid>t… or Max's
// scx-<uid>-…, as its SDK tells them apart, and nothing that would leave its
// place in the address; an error never names it.
func TestCheckServerChan(t *testing.T) {
	for _, c := range []struct {
		key string
		ok  bool
	}{
		{"", true},
		{"SCT123456TAbCdEfGhIjKlMnOpQrStUvWx", true},
		{" sctp12345tAbCdEfGhIjKlMnOpQrStUvWxYz ", true},
		{"scx-42-AbCdEfGhIjKlMnOpQrStUvWx", true},
		{"sctpAbCdEf", false},
		{"sctp12345t", false},
		{"scx-042-AbCdEf", false},
		{"scx-42-", false},
		{"SCT12/../x", false},
		{"SCT12 34", false},
		{"https://sctapi.ftqq.com/SCT123456TAbCdEf.send", false},
		{"AbCdEfGhIjKlMnOp", false},
	} {
		err := CheckServerChan(c.key)
		if (err == nil) != c.ok {
			t.Errorf("%q: %v", c.key, err)
		}
		if err != nil && len(c.key) > 6 && strings.Contains(err.Error(), c.key) {
			t.Errorf("the error names the key: %v", err)
		}
	}
}

func TestCheckNtfy(t *testing.T) {
	const topic, token = "alerts_checkTopic-0123", "tk_checkTokenForTestsOnly012345678"
	for _, c := range []struct {
		server, topic, token string
		ok                   bool
	}{
		{"", "", "", true},
		{"", topic, "", true},
		{" https://ntfy.example.com/ ", " " + topic + " ", " " + token + " ", true},
		{"http://192.168.1.20:8080", topic, token, true}, // a server at home
		{"http://[::1]:2586", topic, "", true},
		{"", "https://ntfy.sh/" + topic, "", true}, // pasted from the browser
		{"https://ntfy.example.com/" + topic, topic, "", true},
		{"", strings.Repeat("a", 64), "", true},
		{"", strings.Repeat("a", 65), "", false},
		{"", topic + " x", "", false},
		{"", "主题", "", false},
		{"", "https://ntfy.sh/", "", false},
		{"", "https://ntfy.sh/v1/" + topic, "", false},
		{"", "https://u:" + topic + "@ntfy.example.com/" + topic, "", false},
		{"https://ntfy.example.com", "", token, true}, // set apart from the topic
		{"https://ntfy.example.com/ntfy", "", "", false},
		{"", "", token[3:], false},
		{"ntfy.example.com", topic, "", false},
		{"ftp://ntfy.example.com", topic, "", false},
		{"https://", topic, "", false},
		{"https://u:" + token + "@ntfy.example.com", topic, "", false},
		{"https://ntfy.example.com/ntfy", topic, "", false},
		{"https://ntfy.example.com?auth=" + token, topic, "", false},
		{"https://ntfy.example.com?", topic, "", false},
		{"https://ntfy.example.com#", topic, "", false},
		{"https://ntfy.example.com/#" + topic, topic, "", false},
		{"https://ntfy.exa mple.com", topic, "", false},
		{"", topic, token[3:], false},
		{"", topic, "Bearer " + token, false},
		{"", topic, token + "\nX: y", false},
	} {
		err := CheckNtfy(c.server, c.topic, c.token)
		if (err == nil) != c.ok {
			t.Errorf("%q %q %q: %v", c.server, c.topic, c.token, err)
		}
		if err != nil && (strings.Contains(err.Error(), "check") && strings.Contains(err.Error(), "0123")) {
			t.Errorf("the error names a secret: %v", err)
		}
	}
}

// What is kept is the server and the topic apart, however they were pasted.
func TestNormalNtfy(t *testing.T) {
	for in, want := range map[[3]string][3]string{
		{"", " mytopic ", " tk_x "}:                                 {"", "mytopic", "tk_x"},
		{"https://NTFY.sh/", "mytopic", ""}:                         {"", "mytopic", ""},
		{"https://ntfy.example.com//", "mytopic", ""}:               {"https://ntfy.example.com", "mytopic", ""},
		{"", "https://ntfy.sh/mytopic", ""}:                         {"", "mytopic", ""},
		{"", "ntfy.sh/mytopic/", ""}:                                {"", "mytopic", ""},
		{"", "http://192.168.1.20:8080/mytopic", ""}:                {"http://192.168.1.20:8080", "mytopic", ""},
		{"https://ntfy.sh", "https://ntfy.example.com/mytopic", ""}: {"https://ntfy.example.com", "mytopic", ""},
		{"https://ntfy.example.com/mytopic", "mytopic", ""}:         {"https://ntfy.example.com", "mytopic", ""},
		{"https://ntfy.sh/mytopic", "mytopic", ""}:                  {"", "mytopic", ""},
		{"https://ntfy.example.com/other", "mytopic", ""}:           {"https://ntfy.example.com/other", "mytopic", ""},
		{"https://mytopic", "mytopic", ""}:                          {"https://mytopic", "mytopic", ""},
		{"", "", ""}:                                                {"", "", ""},
	} {
		var got [3]string
		got[0], got[1], got[2] = NormalNtfy(in[0], in[1], in[2])
		if got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
		again := [3]string{}
		again[0], again[1], again[2] = NormalNtfy(got[0], got[1], got[2])
		if again != got {
			t.Errorf("%q: %q the second time", in, again)
		}
	}
}
