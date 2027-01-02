package redact

import (
	"strings"
	"testing"
	"time"
)

// A secret is masked where neither a colon nor an equals sign is between its
// name and it: a command's flags, words, a page's tags, a pair of fields, a
// call. All of these went to the vendor as written.
func TestApartValueMasked(t *testing.T) {
	for _, form := range []string{
		// a flag and its argument
		`mysql --password %s -u root`, `tool --api-key '%s' --verbose`, `tool --token "%s"`, "helm install x \\\n  --db-password \\\n  %s \\\n  --wait", `keytool -storepass %s -alias a`,
		`openssl enc -aes-256-cbc -pass pass:%s -in a`, `redis-server --requirepass %s`, `New-LocalUser a -Password "%s"`, `$(tool --password %s)`, `"tool --password %s"`,
		`["tool", "--password", "%s", "-v"]`, `['tool','--api-key','%s']`, "args:\n  - --password\n  - %s\n  - -v", "args:\n  - \"--password\"\n  - \"%s\"\n",
		// a command's short flag
		`mysql -u root -p%s db`, `mysqldump -uroot -p'%s' db > a.sql`, `sshpass -p %s ssh a@b`, `sshpass -p%s ssh a@b`, `sudo sshpass -p "%s" scp a b:`, `["sshpass", "-p", "%s", "ssh"]`,
		`redis-cli -h h -a %s ping`, `mongosh -u a -p %s`, `docker login -u a -p %s reg.io`, "docker login \\\n  -u a \\\n  -p %s", `7z a -p%s x.7z d`, `unzip -P %s x.zip`, `ldapsearch -D cn=a -w %s`,
		`curl -u admin:%s https://x.io`, `curl -uadmin:%s https://x.io`, `curl -s --user 'admin:%s' https://x.io`, `curl --proxy-user a:%s https://x.io`, `/usr/bin/curl -u "admin:%s" https://x.io`, `smbclient //a/b -U admin%%%s`,
		// words
		`the password is %s`, `My password is %s.`, `the password is "%s"`, `the staging db password is '%s', use it`, `password for the staging db is %s`, `password was %s`, `password is now %s`, `password has been changed to %s`,
		`the password is: %s`, `the password is **%s**`, `**password** is %s`, `the API key is %s`, `access token is %s`,
		// a space
		"FROM a\nENV DB_PASSWORD %s\n", `setx DB_PASSWORD "%s"`, `set -x DB_PASSWORD %s`, `set -gx API_TOKEN %s`, `machine h login u password %s`, "port 6379\nrequirepass %s\n", "masterauth %s",
		`CREATE USER a IDENTIFIED BY '%s';`, `ALTER USER 'a'@'%%' IDENTIFIED WITH caching_sha2_password BY '%s';`, `CREATE ROLE a LOGIN PASSWORD '%s';`, `create user a with encrypted password '%s'`,
		`ConvertTo-SecureString "%s" -AsPlainText -Force`,
		// tags
		`<b>Password</b>: %s`, `<b>Password:</b> %s`, `<strong>Password</strong>: <code>%s</code>`, `Password: <code>%s</code>`, `<tr><td>Password</td><td>%s</td></tr>`, "<tr>\n  <th>API key</th>\n  <td class=\"v\">%s</td>\n</tr>", `<dt>Password</dt><dd>%s</dd>`,
		`<password>%s</password>`, `<wsse:Password Type="text">%s</wsse:Password>`, `<string name="api_key">%s</string>`, `<property name="hibernate.connection.password">%s</property>`,
		`<property name="password" value="%s"/>`, `<add key="DbPassword" value="%s" />`, `<input type="password" name="pw" value="%s">`,
		// a pair of fields
		`{"name": "DB_PASSWORD", "value": "%s"}`, `[{"name":"DB_PASSWORD","value":"%s"},{"name":"A","value":"b"}]`, "{\n  \"key\": \"api_key\",\n  \"value\": \"%s\"\n}", "env:\n  - name: DB_PASSWORD\n    value: %s\n", "- name: DB_PASSWORD\n  value: \"%s\"",
		// a call
		`.WithPassword("%s")`, `db.password('%s').build()`, `setApiKey("%s")`, `c.SetAuthToken( "%s" )`,
		// an assignment of another kind
		"DB_PASSWORD := %s\nall:\n", "API_KEY ?= %s", "export API_KEY ::= %s", `{{ $password := %s }}`, `password += "%s"`, `password <- "%s"`, `password <- '%s'`,
		// a user's name and it
		`username/password: admin/%s`, `user/password: admin / %s`,
	} {
		for _, pw := range []string{"hunter2pass9", "k9mPq2v17Zt4Xw8Rb"} {
			for _, esc := range []string{"", `\`} { // and in a string
				if esc != "" && strings.Contains(form, "\\\n") {
					continue
				}
				Forget() // a value masked once is masked after any label
				in := strings.ReplaceAll(strings.Replace(form, "%s", pw, 1), "%%", "%")
				if esc != "" {
					in = strings.NewReplacer(`"`, `\"`, "\n", `\n`).Replace(in)
					in = `{"text":"` + in + `"}`
				} else {
					in = "x\n" + in + "\ny"
				}
				if got := markedIn(in); len(got) != 1 || got[0] != pw {
					t.Errorf("%q: found %q, want %q", in, got, pw)
				}
				if esc != "" {
					continue
				}
				Forget()
				if raw, n := MaskJSON([]byte(`{"messages":[{"role":"user","content":`+quoteJSON(in)+`}]}`), Options{Secrets: true}); n != 1 || strings.Contains(string(raw), pw) {
					t.Errorf("%q in JSON: %d masked in %s", in, n, raw)
				}
			}
		}
	}
	// in quotes it is judged as it is after an equals sign; without, any word
	// can be there
	for in, want := range map[string]string{`tool --token "summer24"`: "summer24", "DB_PASSWORD := summer24": "summer24", `{"name": "TOKEN", "value": "summer24"}`: "summer24", `tool --token summer24`: ""} {
		Forget()
		if got := strings.Join(markedIn(in), "|"); got != want {
			t.Errorf("%q: found %q, want %q", in, got, want)
		}
	}
	// each command has its own flags, and each argument its own value
	Forget()
	if got := strings.Join(markedIn("sshpass -p k9mPq2v17 ssh -p 22022 a; mysql -pk3Xq9vB2mZ -P 33061 | cp -p a1b2c3d4 e5f6g7h8\nssh -p 220221 b"), "|"); got != "k9mPq2v17|k3Xq9vB2mZ" {
		t.Errorf("two commands: found %q", got)
	}
}

// What is no secret stays as it is, for the vendor's model to read.
func TestApartTextLeft(t *testing.T) {
	for _, in := range []string{
		"usage: mysql --password string", "use --password instead", "--token TOKEN", "--api-key YOUR_API_KEY", "--api-key <key1234567>", `--password "$DB_PASSWORD1"`, "--password $PASS1234", "--password ${PASS1234}", "--password=", "--password -v1234567",
		"--token-limit 4096", "--max-tokens 4096", "--no-password hunter2x", "echo x | docker login --password-stdin reg1.example.com", "--password-file /run/secrets/db1", "--key id_rsa2.pem", "--password prod-db1-password", "the password is prod-db1-password", "- --token\n- $(TOKEN1)",
		"docker run -p 8080:80 nginx", "docker compose -p myproj4417x up", "mycli; ssh -p host4417x7", "mycli\nssh -p host4417x7", "docker run -p 127.0.0.1:5432:5432 pg", "mysql -p -h db1.example.com", "mysql -p db1production2", "cp -p file1.txt file2.txt", "ssh -p 22022 host1", "mkdir -p a1b2c3/d4", "tar -p x1y2z3 a.tar",
		`curl -u "$USER:$PASS1" https://x`, "curl -u user1234 https://x", "curl -u admin: https://x", "openssl enc -pass env:MYPASS12 -in a", "openssl enc -pass env:Zt4Xw8Rb17 -in a", "openssl enc -pass file:/run/p1",
		"the password is required", "the password is 8-64 characters", "the password is 12characters or more", "password is sha256 hashed", "the password is bcrypt-hashed", "password to server01", "add a password to postgres14", "send the password to bob@example.com", "send the password to bob4417x@example.com", "the password is bob4417x@example.com",
		"the token is 0X7FFE0300", "API key is stored in config1.json", "token is 4096 tokens long", "the token is refreshed2 times", "the password was changed on 2026-12-25", "the token is valid for 24hours", "the second pass is O(n2log)", "password oauth2 flow", "password manager 1Password",
		"unknown key 9f8e7d6c5b4a39281706f5e4d3c2b1a0", "unknown key PeterNeumann+c74f20a4", "unknown key k9Zt4Qw8Lm2Xv7Rb", "minisign public key 9D92931126AE543F", "the public key is 9D92931126AE543F", "#define TEST_PASS\t\t0x00800000", "#define OBJ_challengePassword OBJ_pkcs9,7L", `t.Run("pass", "case1234x")`,
		`<label>Password</label><input id="a1b2c3d4">`, "<div>Password</div><div>Address</div>", "<password>Passwort</password>", "<password>{{ .Pass1234 }}</password>", `<input type="password" name="password" placeholder="Password1">`,
		`{"name": "password", "type": "string"}`, `{"name": "password", "value": ""}`, `{"key": "token", "value": "color-primary"}`, `{"name": "DB_PASSWORD", "valueFrom": {"secretKeyRef": {"name": "db1secret2"}}}`, "- name: DB_PASSWORD\n  value: $(PASS1234)",
		`getPassword("db1primary")`, `getSecret("prod/db1")`, `env("DB_PASSWORD")`, "validatePassword(input1234)", `f(password("x"), "first1name")`, `SetCredentials("user1234", "x")`, `identified by "test1sha256x"`,
		"password := k9mPq2v17Zt4", "password := user1Password", "DB_PASSWORD := $(PASS1x2y3)", "API_KEY := key2", "PASS := test1", "$password += user1Password", "$token := $cfg2.token", "TOKEN ?= v1.2.3", "SECRET_KEY := build/key2.pem", `password += suffix1x2`, "if token <- ch1x2y3 {", "$token := fetch1x2(a)", `password += "word"`,
		"username/password: required", "user/password authentication2 flow",
	} {
		Forget()
		if got := markedIn(in); len(got) > 0 {
			t.Errorf("%q: found %q", in, got)
		}
	}
}

// longText is how long a text of one line over and over is read in the tests
// that time it: 1 MB, a quarter of that under -race. There the slowest line
// takes some thirty times as long, 13 of its 20 seconds on a quiet machine
// and 28 beside other suites.
var longText = func() int {
	if raceOn {
		return 1 << 18
	}
	return 1 << 20
}()

// A long text takes no longer for what is in it.
func TestApartValueLong(t *testing.T) {
	for _, line := range []string{"mysql --password hunter2pass9\n", "--password ", `"--password","`, "the password is ", "password for a b c ", "<td>password</td> <td>", `<password a="`, `name="password" a="b" c="d" `, `"name":"password",   `, "curl -u a", "sshpass -p", `password("`, "password", `password\\\\\\`, "identified by ", "username/password: a ", "DB_PASSWORD := "} {
		s := strings.Repeat(line, longText/len(line))
		start := time.Now()
		apartSpans(s, 0)
		if took := time.Since(start); took > 20*time.Second {
			t.Errorf("%d bytes of %q took %v", len(s), line, took)
		} else {
			t.Logf("%d bytes of %q: %v", len(s), line, took)
		}
	}
}
