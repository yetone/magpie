package redact

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/lazyre"
)

// mdPasswords are read whole, whatever is in them: what ends one is its
// backtick or its bar.
var mdPasswords = []string{"hunter2pass9", "k9#mPq2v17", "$k9#mPq2v1", "hunter2(pass)9!", "k3Xq9vB2mZ7rTe51", "Qaz,wsx!23;x"}

// A value written as code after its label is masked as one in quotes is.
// password: `hunter2pass9` and **密码**：`hunter2pass9` went to the vendor as
// written.
func TestCodeValueMasked(t *testing.T) {
	for _, form := range []string{
		"password: `%s`", "Password:`%s`", "**Password**: `%s`", "- **Password:** `%s`", "`password`: `%s`", "**`password`**: `%s`", "DB_PASSWORD = `%s`", "Password: ``%s``", "Password: **`%s`**",
		"密码：`%s`", "**密码**：`%s`", "**密码：** `%s`", "密码 `%s`", "密码是 `%s`，请尽快修改", "初始密码为`%s`。", "口令：`%s`", "パスワードは `%s` です", "비밀번호는 `%s`",
		"The password is `%s`.", "The password was `%s`", "Set the password to `%s` first", "Log in as `root` with password `%s`", "The password is set to `%s`",
		"**Password** is `%s`", "Your **password** was `%s`.", "Set the __password__ to `%s`", "- *Password* is set to `%s`", "***Password*** is `%s`",
		"用户名 `root`，密码 `%s`", "User: `root`, password: `%s`, port: `3306`", "账号密码：`admin` / `%s`", "用户名/密码：`admin`/`%s`", "Username and password: `admin` / `%s`", "密码：\"`%s`\"",
		"run `make x` first.\n密码：`%s`\nthen `make y`", "a ` alone, 密码：x\n密码：`%s`", "密码：`\"%s\"`", "in `C:\\new` the password is `%s`", "```sh\nmake\n```\n密码：`%s`",
	} {
		for _, pw := range mdPasswords {
			in := strings.Replace(form, "%s", pw, 1)
			if got := markedIn(in); len(got) != 1 || got[0] != pw {
				t.Errorf("%q: found %q, want %q", in, got, pw)
			}
		}
	}
	const key = "k5Xq9vB2mZ7rNf30"
	for in, want := range map[string]string{
		"API key: `" + key + "`": key, "**API Key**：`" + key + "`": key, "Your API key is `" + key + "`": key, "Your **API key** is `" + key + "`": key, "The **token** is `" + key + "`": key, "with the token `" + key + "`": key, "访问令牌：`" + key + "`": key, "密钥 `" + key + "`": key,
		"Token: `a73c9572-f1b9-8983-983d-ba3ac3cc913d`": "a73c9572-f1b9-8983-983d-ba3ac3cc913d",
		// a hash's hex digits are an id but after a credential's name
		"API key: `9f8e7d6c5b4a39281706f5e4d3c2b1a0`": "9f8e7d6c5b4a39281706f5e4d3c2b1a0", "**Password**: `9f8e7d6c5b4a3928`": "9f8e7d6c5b4a3928", "Key: `9f8e7d6c5b4a39281706f5e4d3c2b1a0`": "",
		"cacheKey: `9f8e7d6c5b4a39281706f5e4d3c2b1a0`": "", "next_page_token: `9f8e7d6c5b4a39281706f5e4d3c2b1a0`": "",
		"API key: `00001111-aaaa-2222-bbbb-3333cccc4444`": "00001111-aaaa-2222-bbbb-3333cccc4444", "password: ``hunter`2x9``": "hunter`2x9",
		// digits, or a word, alone where a name in Chinese takes them
		"密码：`123456`": "123456", "PIN码：`884213`": "884213", "密码：`opensesame`": "opensesame", "默认密码为 `admin`": "admin",
		// the two are one and the same, and only one of them is the password
		"用户名和密码是 `admin` / `admin`": "", "用户名 `nacos`，密码 `nacos`": "", "密码：`nacos/nacos`": "",
	} {
		if got := strings.Join(markedIn(in), "|"); got != want {
			t.Errorf("%q: found %q, want %q", in, got, want)
		}
	}
}

// So is one in a table, in the cell after its label's or in the column under
// it: | 密码 | hunter2pass9 | went as written.
func TestCellValueMasked(t *testing.T) {
	for _, form := range []string{
		"| 密码 | %s |", "|密码|%s|", "| Password | `%s` |", "| **Password** | %s | the default |", "| `DB_PASSWORD` | `%s` | Database password. |", "| 密码 | **%s** |", "| Password: | %s |",
		"| 密码（默认） | %s |", "| Password (root) | %s |", "| 密码 | %s（请修改） |", "| 密码 | `%s`<br>请修改 |", "| Password | %s (change it) |", "| 账号/密码 | admin / %s |", "| host | 10.0.0.2 | 密码 | %s |",
		"> | 密码 | %s |", "  | 密码 | %s |\r\n| x | y |", "| key | value |\n|---|---|\n| user | root |\n| password | %s |",
		"| 用户 | 密码 |\n|---|---|\n| root | %s |", "| User | Password | Host |\n|:--|:-:|--:|\n| root | %s | db2host9 |\n\nx | step2next", "User | Password\n--- | ---\nroot | %s", "| 用户 | **密码** |\r\n|---|---|\r\n| root | `%s` |\r\n",
		"| 用户 | 初始密码 |\n|---|---|\n| b | |\n| root | %s |", "+------+--------------+\n| user | password     |\n+------+--------------+\n| root | %s |\n+------+--------------+", " user |   password   \n------+--------------\n root | %s\n(1 row)",
	} {
		for _, pw := range mdPasswords {
			in := strings.Replace(form, "%s", pw, 1)
			if got := markedIn(in); len(got) != 1 || got[0] != pw {
				t.Errorf("%q: found %q, want %q", in, got, pw)
			}
			for range 2 { // and in JSON in the text, and in JSON in that
				var b strings.Builder
				e := json.NewEncoder(&b)
				e.SetEscapeHTML(false)
				e.Encode(map[string]string{"body": "see\n" + in + "\n"})
				in = b.String()
				if got := markedIn(in); len(got) != 1 || got[0] != pw {
					t.Errorf("%s: found %q, want %q", in, got, pw)
				}
			}
		}
	}
	const key = "k5Xq9vB2mZ7rNf30"
	for in, want := range map[string]string{
		"| API Key | " + key + " |": key, "| `api_key` | `" + key + "` | the key |": key, "| 用户 | 访问令牌 |\n|---|---|\n| a | " + key + " |": key,
		"| a | 密码 |\n|---|---|\n| x | hunter2pass9 |\n| y | k9mPq2v17 |": "hunter2pass9|k9mPq2v17", "| 密码 | 88812345 |": "88812345",
		"| API Key | 9f8e7d6c5b4a39281706f5e4d3c2b1a0 |": "9f8e7d6c5b4a39281706f5e4d3c2b1a0", "| User | Access token |\n|---|---|\n| a | a73c9572-f1b9-8983-983d-ba3ac3cc913d |": "a73c9572-f1b9-8983-983d-ba3ac3cc913d",
		"| Key | 9f8e7d6c5b4a39281706f5e4d3c2b1a0 |": "", "| Next page token | a73c9572-f1b9-8983-983d-ba3ac3cc913d |": "", "| cacheKey | 9f8e7d6c5b4a3928 |": "", "| Commit | Key |\n|---|---|\n| x | 9f8e7d6c5b4a39281706f5e4d3c2b1a0 |": "",
	} {
		if got := strings.Join(markedIn(in), "|"); got != want {
			t.Errorf("%q: found %q, want %q", in, got, want)
		}
	}
}

// Code and tables are also where documentation names and explains things: a
// type, a variable, what a field is for.
func TestMdValueLeft(t *testing.T) {
	for _, v := range []string{
		"required", "string", "none", "null", "password", "passwd", "<your password>", "<your-password2>", "your_password", "your-password", "process.env.X", "process.env.DB_PASS2", "$VAR", "$DB_PASS2", "${DB_PASS2}", "{{ password2 }}",
		"getPassword()", "getPassword2()", "hash(password, 12)", "varchar(64)", "varchar(255)", "char64", "base64", "sha256", "aes-256-gcm", "ed25519", "int32", "8-16", "admin_password2", "dbPassword1", "DB_PASSWORD_2",
		"/auth/v1/token", "/login", "./secrets/db2.txt", "~/.ssh/id_ed25519", "db2.password.txt", "config/db2.yaml", "Ctrl+F5", "********", "...", "true", "OPENAI_API_KEY2",
	} {
		for _, form := range []string{
			"password: `%s`", "**Password**: `%s`", "密码：`%s`", "密码 `%s`", "The password is `%s`", "| 密码 | %s |", "| Password | `%s` | the password |", "| 用户 | 密码 |\n|---|---|\n| root | %s |",
			"token: `%s`", "**API key**: `%s`", "访问令牌：`%s`", "| Token | `%s` |", "| `api_key` | %s |",
		} {
			in := strings.Replace(form, "%s", v, 1)
			if got := markedIn(in); len(got) != 0 {
				t.Errorf("%q: found %q", in, got)
			}
		}
	}
	for _, in := range []string{
		"| 密码 | 说明 |", "| 字段 | 类型 | 说明 |\n|---|---|---|\n| password | string | 至少 8 位 |\n| token2 | string | v2 |", "| password | varchar(255) | NOT NULL | step2next |", "| Password | Hash |\n|---|---|\n| 见下 | step2next |",
		"| Name | Token |\n|---|---|\n| gray | gray-dark-200 |\n| x | corretto@11 |", "| pin | GPIO14 |", "| Key | exposeDockerAPIOnTCP2375 |", "| key | step2next2 |", "| Max tokens | 128000 |", "| 密码长度 | hunter2pass9 |", "| Password policy | step2next |",
		"| x | gmail-app-password | GixZThfitWP21x2gQFpD |", "| App | Credential |\n|---|---|\n| y | gmailOAuth2 |", "| Read the Service Access Keys | a73c9572-f1b9-8983-983d-ba3ac3cc913d |", "密码 | 说明2x", "password | step2next", "if (password || step2next) {}", "password | step2next | tee x",
		"a 335k-token `claude-sonnet-5` request", "the token is `corretto@11`", "a subject token `access-token1`", "send the email and password to `/auth/v1/token`", "the `password` `step2next` field", "密码字段 `step2next`", "`password`, `step2next`", "**Password** is needed by `step2next`", "**Password reset** is `step2next`", "密码长度：`8`",
		"password: `none`, step2next", "password: ``", "password: ` `", "password: `", "`password` `", "密码：```\nstep2next\n```", "password: `run step2next`", "| password |", "| * | _ |", "| ** | * | ` |", "| 密码 | ` |", "| 密码 | * |", "| 密码 | ** |", "|", "||", "| 密码 |\\", "|\n|---|\n|",
	} {
		if got := markedIn(in); len(got) != 0 {
			t.Errorf("%q: found %q", in, got)
		}
	}
}

// The backticks and the bars stay round the placeholder, and what the vendor
// writes with it comes back in them, whole or in any pieces.
func TestMdValueRestored(t *testing.T) {
	const pw, key = "Rw7#tQz4mK1x", "k5Xq9vB2mZ7rNf30"
	in := "Done.\n\n- **密码**：`" + pw + "`\n- API key: ``" + key + "``\n\n| 用户 | 密码 | 说明 |\n|---|:-:|---|\n| root | " + pw + " | *ok* |\n| app | `" + key + "`（默认） | |\n\n| Password | **" + pw + "** |\n"
	out, n := Mask(in, Options{Secrets: true})
	if n != 5 || strings.Contains(out, pw) || strings.Contains(out, key) {
		t.Fatalf("%d masked: %q", n, out)
	}
	if got, want := placeholderRe.ReplaceAllString(out, "X"), strings.NewReplacer(pw, "X", key, "X").Replace(in); got != want {
		t.Fatalf("round the placeholders: %q, want %q", got, want)
	}
	if again, n := Mask(out, Options{Secrets: true}); n != 0 || again != out {
		t.Fatalf("masked twice, %d: %q", n, again)
	}
	if back := Restore(out, false); back != in {
		t.Fatalf("restored %q, want %q", back, in)
	}
	for _, p := range protos(rand.New(rand.NewSource(1))) {
		for k := 1; k <= 40; k++ {
			if got := runStream(p, runeSplits(out, k)); got != in {
				t.Fatalf("%s in pieces of %d: %q", p.name, k, got)
			}
		}
	}
}

// What is read is each label with its own value, once: ten times as many are
// ten times the reading, not a hundred.
func TestMdValuesReadOnce(t *testing.T) {
	read := func(s string) uint64 {
		before := labelledBytes.Load()
		codeSpans(s)
		cellSpans(s)
		return labelledBytes.Load() - before
	}
	for _, s := range []string{
		"密码：`hunter2pass9` ", "密码`a1b2`", "- password: `hunter2pass9`\n", "账号密码：`admin` / `hunter2pass9`，", "| 密码 | hunter2pass9 |\n", "| 密码 | a1b2c3 ", "|a1b2c3", strings.Repeat("x", 300) + "密码`a1b2`",
		`| 密码 | hunter2pass9 |\n`, "password `", "`",
	} {
		for _, head := range []string{"", "| 密码 " + strings.Repeat("| 密码 ", 20) + "|\n|---|\n"} {
			few, many := read(head+strings.Repeat(s, 100)), read(head+strings.Repeat(s, 1000))
			if many > 11*few+4096 || many > uint64(4000*len(s)+4096) {
				t.Errorf("%.30q: %d bytes read for 100, %d for 1000 (%d bytes)", s, few, many, 1000*len(s))
			}
		}
	}
	// and no value is lost where one batch ends and the next starts
	var in strings.Builder
	for i := range 5000 {
		fmt.Fprintf(&in, "密码：`hunt%05dx`\n| 密码 | pass%05dy |\n", i, i)
	}
	if got := len(markedIn(in.String())); got != 10000 {
		t.Errorf("%d found of 10000", got)
	}
}

func BenchmarkMdValues(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		s := strings.Repeat("- **密码**：`hunter2pass9`, see `my_file_name`\n| Password | k9mPq2v17 | x |\n", n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.SetBytes(int64(len(s)))
			for b.Loop() {
				codeSpans(s)
				cellSpans(s)
			}
		})
	}
}

// labelPhrases are the words of a pattern's source, and each two of them
// together, as names have them.
func labelPhrases(src string) []string {
	word := regexp.MustCompile(`[a-z]{2,}|[^\x00-\x7f]+`)
	var words, out []string
	for _, w := range word.FindAllString(regexp.MustCompile(`\\.`).ReplaceAllString(src, " "), -1) {
		if !slices.Contains(words, w) {
			words = append(words, w)
		}
	}
	for _, w := range words {
		out = append(out, w, w+"s")
		for _, first := range words {
			for _, joint := range []string{"", " ", "_", "-"} {
				out = append(out, first+joint+w, first+joint+w+"s")
			}
		}
	}
	return out
}

// labelPatterns are the labels written as patterns, by kind: a password, one
// key, any token, any key.
func labelPatterns() []*lazyre.RE {
	return []*lazyre.RE{
		lazyre.New(`(?:password|passwd|passphrase|passcode|pwd|(?:^|[^a-z])pass|` + strings.Join(lowerAll(cjkPasswordNames), "|") + `)s?$`),
		lazyre.New(`(?:(?:api|access|secret|account|master|license|auth|signing|encryption|instrumentation|subscription)[-_ ]?key|` +
			`(?:client|app|api|shared|webhook|jwt|auth|consumer)[-_ ]?secret|(?:access|api|auth|bearer|bot|refresh)[-_ ]?token|credential|` +
			`api[ ]?(?:密钥|密鑰|秘钥|秘鑰|金钥|金鑰|キー|키)|アクセスキー|访问令牌|存取權杖|アクセストークン)s?$`),
		lazyre.New(`(?:token|令牌|权杖|權杖|トークン|토큰)s?$`),
		lazyre.New(`(?:secret|key|` + strings.Join(lowerAll(cjkKeyNames), "|") + `)s?$`),
	}
}

// labelKindOf tells a label in English by its last letter. It says of each
// name what the labels' patterns do.
func TestLabelKindIsItsPatterns(t *testing.T) {
	kinds := []labelKind{password, oneKey, anyToken, anyKey}
	patterns := labelPatterns()
	byPattern := func(name string) labelKind {
		cut := max(0, len(name)-48)
		for cut < len(name) && !utf8.RuneStart(name[cut]) {
			cut++
		}
		name = lowerASCII(name[cut:])
		for i, re := range patterns {
			if re.MatchString(name) {
				return kinds[i]
			}
		}
		return noLabel
	}
	few := []string{"", "s", "ss", "bypass", "by pass", "pas", "é pass", "\xffpass", "compass", "api-_key", "api__key", "password key"}
	n := map[labelKind]int{}
	seen := map[string]bool{}
	check := func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		want := byPattern(name)
		if n[want]++; labelKindOf(name) != want {
			t.Fatalf("labelKindOf(%q) = %d, want %d", name, labelKindOf(name), want)
		}
	}
	phrases := 0
	for _, re := range patterns { // some 18,000 in all: each as it is, and some in every way
		for i, x := range labelPhrases(re.String()) {
			if phrases++; i%20 == 0 {
				few = append(few, x)
			}
			for _, name := range []string{x, x + "s", "x" + x, "my " + strings.ToUpper(x), x + "x"} {
				check(name)
			}
		}
	}
	if phrases < 10000 {
		t.Errorf("only %d phrases", phrases)
	}
	for _, x := range few {
		for _, before := range []string{"", "x", "my ", "9", "my_", "é", strings.Repeat("a", 44), strings.Repeat("é ", 20)} {
			for _, after := range []string{"", "s", "ss", "S", "x", " ", "密钥", "d"} {
				check(before + x + after)
				check(strings.ToUpper(before+x) + after)
			}
		}
		for i := range x { // and each of its ends and beginnings
			check(x[:i])
			check(x[i:])
		}
	}
	ends := 0
	for _, s := range spotTexts(t) {
		for i := 1; i < len(s) && i < 4<<10; i++ { // the names in real texts: where a word ends
			if !alnumByte(s[i-1]) || alnumByte(s[i]) {
				continue
			}
			if ends++; ends%7 == 0 {
				check(s[max(0, i-28):i]) // the longest labels are among the phrases
			}
		}
	}
	for _, k := range append(kinds, noLabel) {
		if n[k] < 100 {
			t.Errorf("only %d names of kind %d", n[k], k)
		}
	}
}

// endsInLabel is asked before the patterns that read a label, to spare a
// text's code and cells them, so it may never turn away what they'd find: a
// word added to one of them needs its end in labelEnds or cjkLabels.
func TestEndsInLabelMissesNone(t *testing.T) {
	n := 0
	for _, re := range append(labelPatterns(), copulaRe) {
		for _, name := range labelPhrases(re.String()) {
			for _, name := range []string{name, strings.ToUpper(name), "the " + name + " is", name + " set to"} {
				if labelKindOf(name) == noLabel && !copulaRe.MatchString(name) {
					continue
				}
				if n++; !endsInLabel(name) {
					t.Errorf("%q is a label, and endsInLabel says it ends in none", name)
				}
			}
		}
	}
	for _, name := range cjkLabels() {
		if n++; !endsInLabel(name) || !endsInLabel("数据库"+name) {
			t.Errorf("%q is a label, and endsInLabel says it ends in none", name)
		}
	}
	if n < 1000 {
		t.Errorf("only %d labels looked at", n)
	}
	for _, s := range []string{"", "make", "root", "用户名", "git status", "keyboard", "passed"} {
		if endsInLabel(s) {
			t.Errorf("endsInLabel(%q)", s)
		}
	}
}

// The rules of a name in English before 为, 是 or ： are run only around the
// marks such a name can stand before (namedBefore), and find what they found
// around every one.
func TestNamedBeforeMissesNone(t *testing.T) {
	n := 0
	for i, r := range append(append([]rule{}, rules...), markLabels...) {
		src := r.re.String()
		copula := strings.Index(src, `[为為是]`)
		if r.near == nil || copula < 0 { // drawnRules' near turns none away
			continue
		}
		names := labelPhrases(src[:copula])
		long := []string{"key", "pin", "PIN code", "the pin", "spring.datasource.app2.password", strings.Repeat("a", 90) + "_token"}
		for k, name := range append(long, names...) {
			for _, joint := range []string{"为", " 是 ", "：", " 為：", "是 ： ", "\"：\"", `\"：\"`, "'：“", "\t：", "：为 "} {
				value := "k9mPq2v17x"
				if k < len(long) {
					value = strings.Repeat(value, 30) // more than is read past a mark
				}
				s := "先看：" + name + joint + value + "，下一个是别的"
				every := r
				every.near = nil
				low := lowerASCII(s)
				want, got := every.matches(s, low), r.matches(s, low)
				n += len(want)
				// after a long name more of the value can be read than before
				if len(got) < len(want) || len(want) > 0 && (got[len(got)-1][0] != want[len(want)-1][0] || got[len(got)-1][1] < want[len(want)-1][1]) {
					t.Errorf("rule %d, %q: found %v, want %v", i, s, got, want)
				}
			}
		}
	}
	if n < 1000 {
		t.Errorf("only %d matches looked at", n)
	}
	// a name longer than what is read before a mark, with no other mark near
	if got := markedIn("spring.datasource.reporting.password：k9mPq2v17x"); len(got) != 1 || got[0] != "k9mPq2v17x" {
		t.Errorf("after a long name: found %q", got)
	}
}

// A table's header can have as many labels as somebody writes into a page or
// a tool's answer, and each row under it was measured against all of them:
// 1 MB of it took 44 s, and four times as much sixteen times that.
func TestTableUnderAHeaderOfManyLabels(t *testing.T) {
	const kb = 1 << 10
	s := strings.Repeat("|密码", 512*kb/7) + "\n|-|\n" + strings.Repeat("|\n", 512*kb/2) + "|x|hunter2pass9|\n"
	at := time.Now()
	found := cellSpans(s)
	if took := time.Since(at); took > 10*time.Second {
		t.Errorf("1 MB took %v", took)
	}
	// what is under a label is still found, in the last row too
	if len(found) != 1 || s[found[0].start:found[0].end] != "hunter2pass9" {
		t.Errorf("found %v", found)
	}
}
