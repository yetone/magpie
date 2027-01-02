package redact

import (
	"strings"
	"testing"
)

// passwordsOfAnyMake are the makes of password the rule for a token's or a
// key's value leaves: a number, one with signs, a short one.
var passwordsOfAnyMake = []string{"98765432101", "482913", "1234!@#$", "hunter29", "rex2019", "0417-5520-11"}

func TestPasswordOfAnyMakeMasked(t *testing.T) {
	for _, form := range []string{
		"password=%", "password: %", `password = "%"`, `{"password": "%"}`, `{\"password\":\"%\"}`, "DB_PASSWORD=%", "db_password: '%'",
		"DB_PASS=%", "db_pass: %", "smtpPass: '%'", "root_passwd=%", "passphrase: %", "newPassword=%", "password2: %",
		"pwd=%", "Pwd=%;", "Server=10.0.0.5;Database=shop;Uid=sa;Pwd=%;Encrypt=no", "userPwd: '%'", "passcode: %", "Passcode=%",
		`{"pwd":"%"}`, `{"user":"root","pass":"%"}`, "user: root\npass: %", "user=root pass=%",
		"mysql --password=% shop", "mysql --password % shop", `<password>%</password>`, "| Password | % |\n|---|---|", "**Password:** %",
		"CREATE USER 'a'@'%h' IDENTIFIED BY '%'", "curl -u admin:% https://a.internal/x", "sshpass -p % ssh root@h",
		"password := \"%\"", "'password' => '%'",
	} {
		for _, pw := range passwordsOfAnyMake {
			Forget()
			text := strings.ReplaceAll(strings.ReplaceAll(form, "%h", "\x00"), "%", pw)
			text = strings.ReplaceAll(text, "\x00", "%")
			if out, _ := Mask(text, Options{Secrets: true}); strings.Contains(out, pw) {
				t.Errorf("not masked: %q -> %q", text, out)
			}
		}
	}
	Forget()
}

func TestPasswordWithASignMasked(t *testing.T) {
	for _, text := range []string{
		`password: "Summer-Rain!"`, "DB_PASSWORD=Moon@light", `{"password":"Blue^Kettle"}`, `pwd="Tall#Grass"`,
	} {
		Forget()
		if out, n := Mask(text, Options{Secrets: true}); n == 0 {
			t.Errorf("not masked: %q -> %q", text, out)
		}
	}
	Forget()
}

func TestNoPasswordLeft(t *testing.T) {
	for _, text := range []string{
		// the folder a shell is in
		"PWD=/srv/app2/build", "OLDPWD=/home/u2/shop1", "pwd: /Users/a/proj2", `{"pwd":"/srv/app2"}`, "pwd=~/shop2/src", "pwd=build2/out1", "PWD=app/v2",
		"PWD=/private/tmp/cl-501/s/806310839818/x7Kq2Zp9", "OLDPWD=/Users/x/Kx72mQ/qP9zRt4",
		// what is about a password and is none
		"password_ttl=259200", "PASSWORD_RESET_TIMEOUT: 259200", "password_changed_at: 1735689600", "password_min_length = 123456",
		"passwords: 1204433", "password: 300000 ms", "password_hash_rounds=600000",
		// code
		"password = input1", "password = os.environ2", "password: string", "password: user.password2,", "password := getPassword2()", "pwd=$(pwd)",
		"password = ${DB_PASS2}", "password: process.env.PASSWORD!", "if password != other", "password=%s", `password="pre%s"`, "password: <your-password>",
		"password: ********", "password: !secret db_one",
		"--- PASS: TestMask2 (0.00s)", "PASS: TestMaskOrder12", "PASS: go1.26.8 ok", "pass = round12", "pass: step2b done",
		"DB_PASS= DB_HOST=db1.internal9", "UI_PASSWORD= UI_ADDR=127.0.0.1", "app --password= --listen=127.0.0.1:39117",
		`password: "float64"`, "password = sha256", "SPF_PASS=-0.001",
		// a label
		`"password": "Passwort*"`, `"password": "Password!"`, `"password": "Wachtwoord"`, `"enterPassword": "Type-it-here"`,
		// pass is a word of tests and renderers
		"--- PASS: TestMask2 (0.01s)", "PASS: src/mask2.test.js", "pass: 1204433", "render_pass: bloom2x", "firstPass = scan02x", "bypass: route66x", "compass=north90x",
		"pass = first2x",
	} {
		Forget()
		if out, _ := Mask(text, Options{Secrets: true}); out != text {
			t.Errorf("masked: %q -> %q", text, out)
		}
	}
	Forget()
}

func TestPasswordInToolArgumentsMasked(t *testing.T) {
	body := func(args string) string {
		return `{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"t","name":"login","input":` + args + `}]}]}`
	}
	for _, args := range []string{
		`{"password":"482913"}`, `{"password":"98765432101"}`, `{"pwd":"hunter2"}`, `{"userPwd":"Moonlight"}`, `{"passcode":"1234!@#$"}`, `{"db_pass":"482913"}`,
	} {
		Forget()
		if out, n := MaskJSON([]byte(body(args)), Options{Secrets: true}); n == 0 {
			t.Errorf("not masked: %s", out)
		}
	}
	for _, args := range []string{
		`{"pwd":"/srv/app2"}`, `{"password":"${DB_PASS}"}`, `{"pass":"bloom2"}`, `{"password_ttl":"259200"}`, `{"render_pass":"482913"}`,
	} {
		Forget()
		if out, n := MaskJSON([]byte(body(args)), Options{Secrets: true}); n != 0 {
			t.Errorf("masked: %s", out)
		}
	}
	Forget()
}
