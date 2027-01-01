package redact

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"maps"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

// keyMaker makes keys no text has had before: a value masked once is known
// from then on, so one used twice would be masked whatever stands by it.
type keyMaker struct{ r *rand.Rand }

func (k keyMaker) bytes(n int) []byte {
	b := make([]byte, n)
	k.r.Read(b)
	return b
}
func (k keyMaker) b64(n int) string { return base64.StdEncoding.EncodeToString(k.bytes(n)) }
func (k keyMaker) hex(n int) string { return hex.EncodeToString(k.bytes(n)) }

// wg is a private key as wg genkey makes one.
func (k keyMaker) wg() string {
	b := k.bytes(32)
	b[0] &= 248
	b[31] = b[31]&127 | 64
	return base64.StdEncoding.EncodeToString(b)
}

// keyFormTexts are texts with a key in them, K where the secret is and P
// where something that is none is.
func keyFormTexts(k keyMaker) map[string]string {
	pem := "\n" + "L48\nL48\nL48\n"
	return map[string]string{
		// #12133, as wg prints it
		"wg show dump":           "K\tP\t51820\toff\nP\tK\t203.0.113.9:51820\t10.0.0.2/32\t1767240000\t1234\t5678\t25\nP\tK\t(none)\t10.0.0.3/32\t0\t0\t0\toff\n",
		"wg show dump, spaces":   "K    P   51820   0xca6c\nP K [2001:db8::1]:51820 10.0.0.2/32 1767240000 1234 5678 25\n",
		"wg show dump, no PSK":   "K\tP\t51820\toff\nP\t(none)\t203.0.113.9:51820\t10.0.0.2/32\t1767240000\t1234\t5678\t25\n",
		"wg show all dump":       "wg0\tK\tP\t51820\toff\nwg0\tP\tK\t203.0.113.9:51820\t10.0.0.2/32\t0\t0\t0\t25\n",
		"wg show dump, one line": "K\tP\t51820\toff",
		"wg show preshared-keys": "K\tK\nK\tK\n",
		"wg show private-key":    "K\n",
		"wg show all private":    "wg0\tK\nwg1\tK\n",
		"wg show allowed-ips":    "$ wg show wg0 allowed-ips\nP\t10.0.0.2/32\nP\t(none)\n",
		"wg show, keys shown":    "interface: wg0\n  public key: P\n  private key: K\n  listening port: 51820\n\npeer: P\n  preshared key: K\n  endpoint: 203.0.113.9:51820\n",
		"wg genkey":              "$ wg genkey\nK\n$ wg genpsk\nK\n$ wg pubkey < privatekey\nP\n",
		"wg genkey alone":        "K",
		"wg pubkey":              "echo K | wg pubkey",
		"wg set":                 "wg set wg0 peer P preshared-key <(echo K) allowed-ips 10.0.0.2/32",
		"wg conf":                "[Interface]\nPrivateKey = K\n# old: K\n[Peer]\nPublicKey = P\nPresharedKey = K\nAllowedIPs = 10.0.0.2/32\n",
		"networkd":               "[WireGuard]\nPrivateKey=K\n[WireGuardPeer]\nPublicKey=P\nPresharedKey=K\n",
		"clash":                  "private-key: K\npublic-key: P\npre-shared-key: K\n",
		"sing-box":               `{"private_key":"K","peers":[{"public_key":"P","pre_shared_key":"K"}]}`,
		"xray":                   `{"secretKey":"K","peers":[{"publicKey":"P","preSharedKey":"K"}]}`,
		"RouterOS":               `add private-key="K" public-key="P" preshared-key="K"`,
		"a key's file, numbered": "     1→K\n",
		"cat -n":                 "     1\tK\n",
		"grep -r":                "/etc/wireguard/privatekey:K\n/etc/wireguard/publickey:P\n",
		"openssl rand":           "$ openssl rand -base64 32\nK\n",

		// what goes as written
		"go.sum":        "golang.zx2c4.com/wireguard v0.0.0-20231211153847-12269c276173 h1:P\ngolang.zx2c4.com/wireguard v0.0.0-20231211153847-12269c276173/go.mod h1:P\n",
		"JSON, no name": "const a = {\"a\":\"P\",\"b\":[\"P\"]}",
		"SRI":           `<script src="/a.js" integrity="sha256-P"></script>`,
		"CSP":           "script-src 'sha256-P' 'sha256-P'",
		"nix":           "  hash = \"sha256-P\";\n  trusted-public-keys = cache.example.org-1:P\n",
		"a digest":      "$ openssl dgst -sha256 -binary a.js | base64\nP\n",
		"pin":           `pin-sha256="P"; max-age=5184000`,
		"digest json":   `{"sha256":"P","size":12}`,
		"test vector":   "\twant := \"P\"\n",
		"SPKI":          "-----BEGIN PUBLIC KEY-----\nQ48\nP\n-----END PUBLIC KEY-----\n",

		"psk quoted":     "network={\n\tssid=\"home\"\n\tpsk=\"W\"\n}\n",
		"psk hex":        "network={\n\tssid=\"home\"\n\tpsk=H\n}\n",
		"psk json":       `{"ssid":"home","psk":"H"}`,
		"wifiPsk":        `wifiPsk: "H",`,
		"ipsec.secrets":  "203.0.113.1 203.0.113.2 : PSK \"W\"\n",
		"ipsec base64":   "@a @b : PSK 0sH\n",
		"OpenVPN":        "<tls-auth>\n-----BEGIN OpenVPN Static key V1-----\nX16\nX16\n-----END OpenVPN Static key V1-----\n</tls-auth>\n",
		"SSH2":           "---- BEGIN SSH2 ENCRYPTED PRIVATE KEY ----\nComment: \"a\"\nL48\n---- END SSH2 ENCRYPTED PRIVATE KEY ----\n",
		"minisign":       "untrusted comment: minisign encrypted secret key\nRWRTY0IyL150\n",
		"signify":        "untrusted comment: signify secret key\nRWRCSwAAL96\n",
		"Tauri":          "T",
		"ZeroTier":       "a1b2c3d4e5:0:G64:X64\n",
		"Tor":            "250-PrivateKey=ED25519-V3:L64\n",
		"pgpass":         "db.example.com:5432:app:me:W1\n*:*:*:postgres:W1\n",
		"shadow":         "root:$6$Zk3.pQ9x$L63:19000:0:99999:7:::\n",
		"htpasswd":       "me:$2y$10$L39\n",
		"compiler error": "cmd/main.go:5432:12:undefined:foo1234\n",

		"head of a key":           "-----BEGIN PRIVATE KEY-----" + pem,
		"head, encrypted":         "-----BEGIN RSA PRIVATE KEY-----\nProc-Type: 4,ENCRYPTED\nDEK-Info: AES-256-CBC,0A1B2C\n" + pem,
		"head, numbered":          "     1→-----BEGIN OPENSSH PRIVATE KEY-----\n     2→L48\n     3→L48\n",
		"head, and a word":        "-----BEGIN EC PRIVATE KEY-----\nL48\nL9\ndone, that is all of it\n",
		"head in a string":        `{\"private_key\":\"-----BEGIN PRIVATE KEY-----\nL48\nL48`,
		"tail of a key":           "L48\nL48\nL9\n-----END PRIVATE KEY-----\n",
		"tail, numbered":          "    26\tL48\n    27\tL9\n    28\t-----END RSA PRIVATE KEY-----\n",
		"a header said in prose":  "It begins with -----BEGIN PRIVATE KEY----- and a line of base64.",
		"a header in code":        "if strings.Contains(s, \"-----BEGIN PRIVATE KEY-----\") {\n\treturn errPrivateKeyInTheRequestBody\n}\n",
		"a header, then its name": "-----BEGIN PRIVATE KEY-----\n...\nThat is where it starts.\n",
	}
}

// fill puts new values where t has a letter for one: what it gives are the
// text, the secrets in it and what must stay.
func (k keyMaker) fill(t string) (text string, secrets, stays []string) {
	var out strings.Builder
	num := func(i int) (n, end int) {
		for end = i; end < len(t) && '0' <= t[end] && t[end] <= '9'; end++ {
			n = n*10 + int(t[end]-'0')
		}
		return n, end
	}
	edge := func(i int) bool { return i < 0 || i >= len(t) || !isLetter(t[i]) }
	for i := 0; i < len(t); i++ {
		c := t[i]
		n, end := num(i + 1)
		prev := edge(i-1) || i > 1 && t[i-2] == '\\' || strings.HasSuffix(t[:i], "RWRTY0Iy") || strings.HasSuffix(t[:i], "RWRCSwAA") || strings.HasSuffix(t[:i], "0s")
		v, secret := "", true
		switch {
		case !prev || !edge(end):
		case n > 0 && c == 'L':
			v = k.b64(n)
		case n > 0 && c == 'X':
			v = k.hex(n)
		case n > 0 && c == 'G':
			v, secret = k.hex(n), false
		case n == 48 && c == 'Q':
			v, secret = k.b64(n), false
		case n == 1 && c == 'W':
			v = "Tr0ub4dor-" + k.hex(4)
		case n > 0:
		case c == 'K':
			v = k.wg()
		case c == 'P':
			v, secret = k.b64(32), false
		case c == 'H':
			v = k.hex(32)
		case c == 'W':
			v = "correct horse " + k.hex(4)
		case c == 'T':
			v = base64.StdEncoding.EncodeToString([]byte("untrusted comment: rsign encrypted secret key\nRWRTY0Iy" + k.b64(150) + "\n"))
		}
		if v == "" {
			out.WriteByte(c)
			continue
		}
		out.WriteString(v)
		if secret {
			secrets = append(secrets, v)
		} else {
			stays = append(stays, v)
		}
		i = end - 1
	}
	return out.String(), secrets, stays
}

func TestKeyForms(t *testing.T) {
	k := keyMaker{rand.New(rand.NewSource(12133))}
	o := Options{Secrets: true, Personal: true}
	forms := keyFormTexts(k)
	for _, name := range slices.Sorted(maps.Keys(forms)) { // so the same keys each time
		form := forms[name]
		t.Run(name, func(t *testing.T) { testKeyForm(t, k, form, o) })
	}
}

func testKeyForm(t *testing.T, k keyMaker, form string, o Options) {
	for range 200 {
		text, secrets, stays := k.fill(form)
		out, _ := Mask(text, o)
		for _, v := range secrets {
			if strings.Contains(out, v) {
				t.Fatalf("%s went as written:\n%s\n%s", v, text, out)
			}
		}
		for _, v := range stays {
			if !strings.Contains(out, v) {
				t.Fatalf("%s was masked:\n%s\n%s", v, text, out)
			}
		}
		if len(secrets) == 0 && out != text {
			t.Fatalf("changed:\n%s\n%s", text, out)
		}
		if back := Restore(out, false); back != text {
			t.Fatalf("came back as\n%s\nnot\n%s", back, text)
		}
	}
}

// The same in a request's body: in a message, and in the arguments of a tool
// call, JSON inside JSON.
func TestKeyFormsInABody(t *testing.T) {
	k := keyMaker{rand.New(rand.NewSource(12134))}
	o := Options{Secrets: true, Personal: true}
	forms := keyFormTexts(k)
	for _, name := range slices.Sorted(maps.Keys(forms)) { // so the same keys each time
		form := forms[name]
		for _, nested := range []bool{false, true} {
			t.Run(name+map[bool]string{true: " nested"}[nested], func(t *testing.T) { testKeyFormInABody(t, k, form, nested, o) })
		}
	}
}

func testKeyFormInABody(t *testing.T, k keyMaker, form string, nested bool, o Options) {
	for range 20 {
		text, secrets, stays := k.fill(form)
		msg := map[string]any{"role": "tool", "tool_call_id": "call_1", "content": text}
		if nested {
			args, _ := json.Marshal(map[string]string{"text": text})
			msg = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"id": "call_1", "type": "function",
				"function": map[string]any{"name": "write", "arguments": string(args)}}}}
		}
		body, _ := json.Marshal(map[string]any{"model": "m", "messages": []any{msg}})
		out, _ := MaskJSON(body, o)
		var got, want any
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		plain := strings.ReplaceAll(string(out), `\/`, `/`)
		for _, v := range secrets {
			if strings.Contains(plain, v) {
				t.Fatalf("%s went as written:\n%s", v, out)
			}
		}
		for _, v := range stays {
			if !strings.Contains(plain, v) {
				t.Fatalf("%s was masked:\n%s", v, out)
			}
		}
		back := RestoreJSON(out)
		json.Unmarshal(body, &want)
		if err := json.Unmarshal(back, &got); err != nil {
			t.Fatalf("back: %v\n%s", err, back)
		}
		a, _ := json.Marshal(got)
		b, _ := json.Marshal(want)
		if string(a) != string(b) {
			t.Fatalf("came back as\n%s\nnot\n%s", a, b)
		}
	}
}

// What the protocol itself has in 32 bytes of base64 goes as written, an id
// the vendor tells users apart by, and so does what a tool's argument says is
// no secret.
func TestKeyFormsLeaveTheProtocol(t *testing.T) {
	k := keyMaker{rand.New(rand.NewSource(12135))}
	for _, field := range []string{"user", "safety_identifier", "prompt_cache_key", "previous_response_id"} {
		v := k.b64(32)
		body, _ := json.Marshal(map[string]any{"model": "m", field: v, "messages": []any{map[string]any{"role": "user", "content": "hi"}}})
		if out, _ := MaskJSON(body, Options{Secrets: true, Personal: true}); string(out) != string(body) {
			t.Errorf("%s: %s", field, out)
		}
	}
	for field, secret := range map[string]bool{"checksum": false, "public_key": false, "nonce": false, "etag": false,
		"value": true, "wgPrivate": true, "psk": true, "stdin": true} {
		v := k.wg()
		args, _ := json.Marshal(map[string]string{field: v})
		for how, call := range map[string]any{
			"input": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": "t1", "name": "set", "input": json.RawMessage(args)}}},
			"arguments": map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"id": "t1", "type": "function",
				"function": map[string]any{"name": "set", "arguments": string(args)}}}},
		} {
			body, _ := json.Marshal(map[string]any{"model": "m", "messages": []any{call}})
			out, _ := MaskJSON(body, Options{Secrets: true, Personal: true})
			if got := !strings.Contains(string(out), v); got != secret {
				t.Errorf("%s in %s: masked %v\n%s", field, how, got, out)
			}
		}
	}
}

func TestScrubKeyForms(t *testing.T) {
	k := keyMaker{rand.New(rand.NewSource(12136))}
	for _, name := range []string{"wg show dump", "wg genkey", "ZeroTier", "minisign", "head of a key"} {
		text, secrets, _ := k.fill(keyFormTexts(k)[name])
		out := ScrubKeys(text)
		for _, v := range secrets {
			if strings.Contains(out, v) {
				t.Errorf("%s: %s is in the log:\n%s", name, v, out)
			}
		}
	}
}
