package redact

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/url"
	"strings"
	"testing"
	"time"
)

func (k keyMaker) uuid() string {
	b := k.bytes(16)
	b[6], b[8] = b[6]&15|0x40, b[8]&63|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// word is a password of letters only, drawn.
func (k keyMaker) word() string {
	b := k.bytes(14)
	for i := range b {
		b[i] = 'a' + b[i]%26
	}
	return string(b)
}

// proxyLinkTexts are texts with a node's or a subscription's credential where
// § is, and what makes one.
func proxyLinkTexts(k keyMaker) []struct {
	name, text string
	secret     func() string
} {
	std := func(f func() string) func() string {
		return func() string { return base64.StdEncoding.EncodeToString([]byte(f())) }
	}
	raw := func(f func() string) func() string {
		return func() string { return base64.RawURLEncoding.EncodeToString([]byte(f())) }
	}
	hex16 := func() string { return k.hex(16) }
	method := func() string { return "aes-256-gcm:" + k.word() }
	vmess := func() string {
		return `{"v":"2","ps":"香港 01","add":"a.example.com","port":"443","id":"` + k.uuid() + `","aid":"0","net":"ws"}`
	}
	return []struct {
		name, text string
		secret     func() string
	}{
		{"vless", "vless://§@node.example.com:443?type=tcp&security=reality&pbk=abc#home", k.uuid},
		{"vmess with a user", "vmess://§@node.example.com:443?type=ws#home", k.uuid},
		{"trojan", "trojan://§@node.example.com:443?sni=a.example.com#home", k.word},
		{"trojan-go", "trojan-go://§@node.example.com:443/?sni=a.example.com", k.word},
		{"hysteria", "hysteria://node.example.com:443?protocol=udp&auth=§&peer=a", k.word},
		{"hysteria2", "hysteria2://§@node.example.com:443/?sni=a.example.com", k.word},
		{"hysteria2's obfs", "hy2://letmein1@node.example.com:443/?obfs=salamander&obfs-password=§", k.word},
		{"tuic's user", "tuic://§:abcdefg1@node.example.com:443?alpn=h3", k.uuid},
		{"tuic's password", "tuic://" + k.uuid() + ":§@node.example.com:443?alpn=h3", k.word},
		{"juicity", "juicity://" + k.uuid() + ":§@node.example.com:443", k.word},
		{"juicity's user", "juicity://§:abcdefg1@node.example.com:443", k.uuid},
		{"anytls", "anytls://§@node.example.com:8443/?sni=a", k.word},
		{"wireguard", "wireguard://§@203.0.113.9:51820?publickey=abc", func() string { return url.QueryEscape(k.wg()) }},
		{"ss", "ss://§@node.example.com:8388#home", std(method)},
		{"ss, no padding", "ss://§@node.example.com:8388#home", raw(method)},
		{"ss in capitals", "SS://§@node.example.com:8388#home", raw(method)},
		{"ss, all of it", "ss://§#home", std(func() string { return method() + "@node.example.com:8388" })},
		{"ss 2022", "ss://2022-blake3-aes-256-gcm:§@node.example.com:8388#home", func() string { return k.b64(32) }},
		{"ss 2022, escaped", "ss://2022-blake3-aes-128-gcm%3A§@node.example.com:8388#home", func() string { return url.QueryEscape(k.b64(16)) }},
		{"ssr", "ssr://§", raw(func() string { return "node.example.com:8388:origin:aes-256-cfb:plain:" + k.word() + "/?obfsparam=" })},
		{"socks", "socks://§@node.example.com:1080#home", std(func() string { return "me:" + k.word() })},
		{"socks, all of it", "socks://§#home", std(func() string { return "me:" + k.word() + "@node.example.com:1080" })},
		{"vmess", "vmess://§", std(vmess)},
		{"links in a row", "vless://" + k.uuid() + "@a.example.com:443#a\nvmess://§\ntrojan://" + k.word() + "@b.example.com:443", std(vmess)},
		{"a Markdown link", "[the node](vmess://§), and more", std(vmess)},
		{"a subscription in base64", "sub://§#home", std(func() string { return "https://sub.example.com/link/" + k.word() })},
		{"/sub/", "https://node.example.com:2096/sub/§", hex16},
		{"/sub/ in a sentence", "the address is (https://node.example.com/sub/§).", hex16},
		{"/link/ for a client", "curl 'https://sub.example.com/link/§?clash=1'", hex16},
		{"/s/ for a client", "https://sub.example.com/s/§?a=1&flag=clash", hex16},
		{"a UUID's path", "https://node.example.com/abc/§/clash/", k.uuid},
		{"a client's link", "clash://install-config?url=https%3A%2F%2Fsub.example.com%2Flink%2F§%3Fclash%3D1&name=home", hex16},
		{"a client's link, letters", "clash://install-config?url=https%3A%2F%2Fsub.example.com%2Flink%2F§&name=home", k.word},
		{"Clash", "proxies:\n  - {name: home, type: vless, server: node.example.com, port: 443, uuid: §, tls: true}", k.uuid},
		{"Clash, a field a line", "proxies:\n  - name: home\n    type: vmess\n    server: node.example.com\n    port: 443\n    uuid: §\n    alterId: 0", k.uuid},
		{"sing-box", `{"outbounds":[{"type":"tuic","server":"node.example.com","uuid":"§","password":"x"}]}`, k.uuid},
		{"Xray's server", `{"protocol":"vless","settings":{"clients":[{"id":"§","flow":"xtls-rprx-vision"}]}}`, k.uuid},
		{"Xray's server, a user far down", `{"protocol":"vless","settings":{"clients":[` + strings.Repeat(`{"id":"none","email":"someone"},`, 40) + `{"id": "§", "email": "me"}]}}`, k.uuid},
		{"Xray's server, no more than an id", `{"inbounds":[{"protocol":"vless","settings":{"clients":[{"id":"§"}]}}]}`, k.uuid},
		{"Xray's client, VLESS", `{"protocol":"vless","settings":{"vnext":[{"address":"node.example.com","users":[{"id":"§","encryption":"none"}]}]}}`, k.uuid},
		{"Xray's client", `{"protocol":"vmess","settings":{"vnext":[{"address":"node.example.com","users":[{"id":"§","alterId":0}]}]}}`, k.uuid},
	}
}

func TestProxyLinks(t *testing.T) {
	k := keyMaker{rand.New(rand.NewSource(12133))}
	o := Options{Secrets: true}
	for _, x := range proxyLinkTexts(k) {
		for range 20 {
			v := x.secret()
			text := strings.Replace(x.text, "§", v, 1)
			got, _ := Mask(text, o)
			if strings.Contains(got, v) {
				t.Errorf("%s: written as it is: %.300s", x.name, got)
				break
			}
			if back := Restore(got, false); back != text {
				t.Errorf("%s: came back as %.300s", x.name, back)
				break
			}
			// in a tool's result, where a file's JSON is text in JSON
			v = x.secret()
			text = strings.Replace(x.text, "§", v, 1)
			body, _ := json.Marshal(map[string]any{"messages": []any{map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": "toolu_1", "content": text}}}}})
			out, _ := MaskJSON(body, o)
			if strings.Contains(string(out), v) {
				t.Errorf("%s: written as it is in a body: %.300s", x.name, out)
				break
			}
		}
	}
}

// Magpie's own log has none of them, and of a short one not its first half.
func TestScrubProxyLinks(t *testing.T) {
	k := keyMaker{rand.New(rand.NewSource(12135))}
	for _, x := range proxyLinkTexts(k) {
		v := x.secret()
		if out := ScrubKeys("dial: " + strings.Replace(x.text, "§", v, 1)); strings.Contains(out, v) {
			t.Errorf("%s: in the log as it is: %.300s", x.name, out)
		}
	}
	if out := ScrubKeys("hy2://letmein1@node.example.com:443/?obfs-password=abcd"); out != "hy2://le…@node.example.com:443/?obfs-password=a…" {
		t.Errorf("a short password: %s", out)
	}
}

// What only looks like one of them goes as written.
func TestProxyLinksLeaveTheRest(t *testing.T) {
	k := keyMaker{rand.New(rand.NewSource(12134))}
	for name, text := range map[string]string{
		"a guide's own words":       "vless://uuid@host:port and trojan://password@host:port",
		"a node's host and port":    "vless://node.example.com:443 trojan://node.example.com",
		"a socket's address":        "wss://" + k.uuid() + "@example.com/x",
		"a SOCKS user":              "socks5://someone@127.0.0.1:1080",
		"a page under /sub/":        "https://docs.example.com/sub/getting-started-with-2024-edition",
		"a page in capitals":        "https://docs.example.com/sub/CONFIG_FILE_REFERENCE_GUIDE",
		"a guide's query":           "hysteria://node.example.com:443?auth=username&obfsParam=abc",
		"a page under /s/":          "https://www.example.com/s/" + k.hex(16) + "?page=2",
		"a page under /link/":       "https://www.example.com/link/" + k.hex(16),
		"a UUID's page":             "https://www.example.com/items/" + k.uuid() + "/edit",
		"a client's own page":       "clash://install-config?url=https%3A%2F%2Fexample.com%2F",
		"an id in a text about one": `{"id":"` + k.uuid() + `","name":"vless"}`,
		"a uuid far from one":       "vless is a protocol. " + strings.Repeat("and so on ", 60) + "uuid: " + k.uuid(),
		"a uuid with none":          `{"uuid":"` + k.uuid() + `","alterId":0,"clients":[]}`,
		"another field near one":    "type: vless\nrequest-id: " + k.uuid() + "\ntrace: " + k.uuid(),
	} {
		if got, _ := Mask(text, Options{Secrets: true}); got != text {
			t.Errorf("%s: %q went as %q", name, text, got)
		}
	}
	// and so does what stands after one
	if got, _ := Mask("(https://node.example.com/sub/"+k.hex(16)+").", Options{Secrets: true}); !strings.HasSuffix(got, "}}).") {
		t.Errorf("the end of the sentence: %s", got)
	}
}

// A text made to be slow is read in one pass: twice as long takes about twice
// the time, never four times.
func TestProxyLinksAreReadOnce(t *testing.T) {
	for name, unit := range map[string]string{
		"links":           "vless://",
		"one long link":   "a?b=c&auth",
		"one long path":   "/sub/s/link",
		"protocol names":  "vless vmess tuic ",
		"UUIDs":           "uuid: 01234567-89ab-4cde-8f01-23456789abcd ",
		"dashes":          "01234567-",
		"links with more": "https://a/sub/b?clash=1 ",
		"tokens for none": "/s/aB1cD2eF3gH4iJ5k",
		"users of none":   `{"id":"01234567-89ab-4cde-8f01-23456789abcd","email":"a"},`,
	} {
		took := func(n int) time.Duration {
			s := "vless https://h" + strings.Repeat(unit, n/len(unit))
			best := time.Hour
			for range 3 {
				at := time.Now()
				proxyLinkSpans(s)
				nodeIDSpans(s)
				best = min(best, time.Since(at))
			}
			return best
		}
		small, big := took(1<<18), took(1<<21)
		t.Logf("%s: %v, 8 times as long %v", name, small, big)
		if big > 40*small+50*time.Millisecond {
			t.Errorf("%s: %v, and 8 times as long %v", name, small, big)
		}
	}
}
