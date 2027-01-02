package redact

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// What a tool's output puts right before a value is no piece of it: git diff's
// mark, grep's line number and file, a shell's default, an option of one
// letter, a sheet's cell. Each of these took a value the same text has masked
// on a line of its own to the vendor as written.
func TestValueMaskedBehindWhatAToolPutsBefore(t *testing.T) {
	o := Options{Secrets: true, Personal: true, Route: "t"}
	type value struct{ kind, v string }
	var (
		key      = value{"", "ghp" + "_Zq81nVx0pL2mWe7RtY4uKs93HdBc56FgJa1T"}
		proj     = value{"", "sk-" + "proj-Zq81nVx0pL2mWe7RtY4uKs93HdBc56FgJa1TqLw8Xz"}
		refresh  = value{"", "1//" + "0gZq81nVx0pL2mWe7RtY4uKs93HdBc56FgJa1TqLw8Xz"}
		link     = value{"", "hy2://Zq81nVx0pL2mWe7R@203.0.113.7:8443"}
		phone    = value{"PHONE", "13834465645"}
		dashed   = value{"PHONE", "138-3446-5645"}
		mac      = value{"MAC", "3c:22:fb:1a:9e:07"}
		card     = value{"BANK_CARD", "6222020200112233440"}
		idCard   = value{"ID_CARD", "110105194912310038"}
		all      = []value{key, proj, refresh, link, phone, dashed, mac, idCard}
		personal = []value{phone, dashed, idCard}
		keys     = []value{key, proj}
	)
	for i := byte('0'); i <= '9'; i++ { // the card's last digit as Luhn has it
		if v := card.v[:len(card.v)-1] + string(i); luhn(v) {
			card.v = v
		}
	}
	all, personal = append(all, card), append(personal, card)
	for _, c := range []struct {
		pre, post string
		vs        []value
	}{
		{"", "", all},
		{"-", "", all}, {"+", "", all}, // git diff
		{"@@ -1,2 +1,2 @@\n-", "\n+x", all}, {"--", "", all}, {"++", "", all}, // and a merge's
		{"12:", "", all}, {"x\n12:", "", all}, // grep -n
		{"notes.txt:12:", "", all}, {"src/conf/app.env:12:", "", all}, {"notes.txt-12-", "", all}, // over files, with -C
		{"notes.txt:", "", all},
		{"${V:-", "}", all}, // a shell's default
		{"<td>", "</td>", all}, {`<td class="n">`, "</td>", all}, {"<w:t>", "</w:t>", all}, {"<br>", "<br>", all},
		{"# ", "", all}, {"## ", "", all},
		{"INFO: ", "", all}, {"ERROR: ", "", all},
		{"old-", "", keys}, {"backup-", ".txt", keys}, {"old_", "", keys}, {"", "-old", keys[:1]}, {"", "_bak", keys[:1]}, {"curl -u", ":x https://example.com", keys}, {"login -p", "", keys},
		{"| ", " |", personal},
	} {
		for _, v := range c.vs {
			Forget()
			text := c.pre + v.v + c.post
			out, _ := Mask(text, o)
			if strings.Contains(out, v.v) || !strings.Contains(out, "{{"+v.kind) {
				t.Errorf("Mask(%q) = %q, want %s masked", text, out, v.v)
			}
			// a phone's + is its own, and a link's scheme may take the mark
			if !strings.HasPrefix(out, strings.TrimRight(c.pre, "+")) && v != link || !strings.HasSuffix(out, c.post) {
				t.Errorf("Mask(%q) = %q, want what is around it as written", text, out)
			}
		}
	}
	for _, text := range []string{
		"text=+85291234567", "++447911839204", "-DB_PASSWORD := hunter2pass9", "-key: Zq81nVx0pL2mWe7RtY4u", "-sk: Zq81nVx0pL2mWe7RtY4u", "-sk：Zq81nVx0pL2mWe7RtY4u",
	} {
		Forget()
		if out, n := Mask(text, o); n == 0 {
			t.Errorf("Mask(%q) = %q, want it masked", text, out)
		}
	}
	for _, text := range []string{
		"12-138-3446-5645", "build-13834465645x",
		"order # 13834465645", "#13834465645", "订单 # 13834465645", "id:13834465645", "<id>13834465645</id>",
		"x:3c:22:fb:1a:9e:07", "99:3c:22:fb:1a:9e:07:11", "a=+447911839204", "1792903683+1792903687",
		"x 50:3c:22:fb:1a:9e:07", `{"key":"5d41402abc4b2a76b9719d911017c592"} {"key":"7d793037a0760186574b0282f2f435e7"}`,
		"wwn 50:3c:22:fb:1a:9e:07:11", "50:3c:22:fb:1a:9e:07:11",
		"path:1//0aaaaaaaaaaaaaaaaaaaaaaaaaaaa", "re-ask-Zq81nVx0pL2mWe7RtY4uKs93HdBc", "--no-password hunter2x",
	} {
		Forget()
		if out, n := Mask(text, o); n != 0 {
			t.Errorf("Mask(%q) = %q, want it as written", text, out)
		}
	}
}

// An agent's tool given a phone alone, or answering one, sends a phone.
func TestPhoneAloneInAToolsText(t *testing.T) {
	o := Options{Personal: true, Route: "t"}
	for _, text := range []string{
		`{"old_string":"13834465645","new_string":"13934465645"}`, `{"oldText": "13834465645", "newText": "13934465645"}`,
		`{"old_str":"13834465645","new_str":"13934465645"}`, `{"pattern":"13834465645","command":"13934465645"}`,
		`{"result":"13834465645","output":"13934465645"}`, `{\"old_string\":\"13834465645\",\"new_string\":\"13934465645\"}`,
	} {
		Forget()
		if out, n := Mask(text, o); n != 2 || strings.Contains(out, "34465645") {
			t.Errorf("Mask(%q) = %q (%d masked), want both phones masked", text, out, n)
		}
	}
	for _, text := range []string{
		"line: 13834465645", "result=13834465645", `{"order_line":"13834465645"}`, `{"id":"13834465645"}`, `{"request":"13834465645"}`,
	} {
		Forget()
		if out, n := Mask(text, o); n != 0 {
			t.Errorf("Mask(%q) = %q, want it as written", text, out)
		}
	}
}

// A password in prose's brackets, in a table or before a closing tag is one,
// though code's types stand in the same places.
func TestPasswordInBracketsMasked(t *testing.T) {
	o := Options{Secrets: true, Route: "t"}
	for _, c := range []struct{ text, v string }{
		{"admin (password: Passw0rd123)", "Passw0rd123"},
		{"admin (password: Summer2027)", "Summer2027"},
		{"[password: Passw0rd123]", "Passw0rd123"},
		{"| password: Passw0rd123 |", "Passw0rd123"},
		{"user: admin, password: Summer2027, port: 22", "Summer2027"},
		{"<td>password: hunter2pass9</td>", "hunter2pass9"},
		{"(key: Zq81nVx0pL2mWe7RtY4u)", "Zq81nVx0pL2mWe7RtY4u"},
		{"(x-api-key:ab12cd34ef56)", "ab12cd34ef56"},
		{"token: Lk8x9QmP2vR4, next", "Lk8x9QmP2vR4"},
	} {
		Forget()
		if out, _ := Mask(c.text, o); strings.Contains(out, c.v) || !strings.Contains(out, "{{SECRET_") {
			t.Errorf("Mask(%q) = %q, want %s masked", c.text, out, c.v)
		}
	}
	for _, text := range []string{
		"(secretKey: Uint8Array) =>", "secretKey: Uint8Array;", "privateKey: details.2, x", "key: secp256k1PrivateKey2, x",
		"key: ed25519Key2, x", "password: sha512Digest, x", "(secret: sha512)", "secret: hmac256, y", "(token: OAuth2Token)",
		"fn(token: token_v2)", "password: user.password2, x", "(apiKey: ApiKeyV2) =>", "(password: string2)",
		"password: process.env.PW123, x", "password: hashOf256, x", "password: curve25519, x", "(secret: secp256k1)", "password: cfg.pass2027, x", "(secret: aesCipher256)", "key: AesGcmSivCipher256, x",
	} {
		Forget()
		if out, n := Mask(text, o); n != 0 {
			t.Errorf("Mask(%q) = %q, want it as written", text, out)
		}
	}
}

// A JSON number whose field says it is a phone, a card or an ID is one; any
// other is a count, an id or a time.
func TestNamedJSONNumberMasked(t *testing.T) {
	o := Options{Personal: true, Route: "t"}
	for _, c := range []struct {
		text, kind string
		n          int
	}{
		{`{"phone": 13834465645}`, "PHONE", 1},
		{`{"phone":13834465645,"id":13834465646}`, "PHONE", 1},
		{`{"Phone Number": 13834465645}`, "PHONE", 1},
		{`{"手机号": 13834465645}`, "PHONE", 1},
		{"{\"mobiles\": [\n  1,\n  13834465645,\n  13934465645\n]}", "PHONE", 2},
		{`{\"phone\": 13834465645}`, "PHONE", 1},
		{`{"id_card": 110105194912310038}`, "ID_CARD", 1},
		{`{"bankCard": 4111111111111111}`, "BANK_CARD", 1},
	} {
		Forget()
		if out, n := Mask(c.text, o); n != c.n || !strings.Contains(out, "{{"+c.kind+"_") {
			t.Errorf("Mask(%q) = %q (%d masked), want %d masked as %s", c.text, out, n, c.n, c.kind)
		}
	}
	for _, text := range []string{
		`{"timestamp": 13834465645}`, `{"ids": [13834465645, 13934465645]}`, `[1, 13834465645]`, `{"contact_id": 13834465645}`,
		`{"sms_count":13834465645}`, `{"phoneVerifiedAt": 17912345678}`, `{"seq": 110105194912310038}`, `{"phone": {"id": 13834465645}}`,
		`{"phone": "x", "n": 13834465645}`, `{"cardId": 4111111111111111}`,
	} {
		Forget()
		if out, n := Mask(text, o); n != 0 {
			t.Errorf("Mask(%q) = %q, want it as written", text, out)
		}
	}
	// in a tool call's arguments the placeholder is a string, so they stay JSON
	Forget()
	body := `{"messages":[{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"save","arguments":"{\"phone\": 13834465645}"}}]}]}`
	out, n := MaskJSON([]byte(body), o)
	if n != 1 || strings.Contains(string(out), "13834465645") || !strings.Contains(string(out), `{\"phone\": \"{{PHONE_`) {
		t.Errorf("MaskJSON(%s) = %s (%d masked)", body, out, n)
	}
}

// Numbers joined into one long run were each told from an id, or from an
// array's, by reading the whole run again: 40,000 of them took 14 seconds.
func TestManyNumbersTakeNoTime(t *testing.T) {
	defer Forget()
	most := 8 * time.Second // one or two on a quiet machine
	if raceOn {
		most = time.Minute
	}
	for name, c := range map[string]struct {
		before, each string
		masked       bool
	}{
		"an array":            {`{"ids":[1`, ",138%08d", false},
		"an array of phones":  {`{"phones":[1`, ",138%08d", true},
		"dashes":              {"", "138%08d-", true},
		"dashes, hex":         {"", "138%08dab-", false},
		"grep's line numbers": {"", "12-138%08d-", true},
	} {
		took := most
		for try := 0; try < 3 && took >= most; try++ {
			var b strings.Builder
			b.WriteString(c.before)
			for i := range 40_000 {
				fmt.Fprintf(&b, c.each, i*977+try)
			}
			if c.before != "" {
				b.WriteString("]}")
			}
			Forget()
			at := time.Now()
			_, hits := Mask(b.String(), Options{Personal: true})
			took = time.Since(at)
			if masked := hits > 30_000; masked != c.masked || !masked && hits > 0 {
				t.Errorf("%s: %d masked", name, hits)
			}
		}
		if t.Logf("%s: %v", name, took); took >= most {
			t.Errorf("%s: 40,000 numbers took %v to mask", name, took)
		}
	}
}
