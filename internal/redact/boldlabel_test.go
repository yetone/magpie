package redact

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// A label with Markdown's marks round it names the value after it as the
// label alone does. **Password:** hunter2pass9 went to the vendor as written:
// the marks stood between the name and its value.
func TestBoldLabelMasked(t *testing.T) {
	for _, form := range []string{
		"**Password:** %s", "**Password**: %s", "**Password:**%s", "**password** = %s", "**Password :** %s",
		"__Password__: %s", "__Password:__ %s", "*Password*: %s", "_Password:_ %s", "***Password***: %s", "_**Password:**_ %s",
		"**Wi-Fi password:** %s", "**api_key**: %s", "**Access Token:** %s", "**client_secret**: %s", "**DB_PASS**=%s", `**Password:** "%s"`,
		"**密码**：%s", "**密码：** %s", "**密码：**%s", "*密码*：%s", "_密码_: %s", "**密码** 是 %s", "**密码** %s", "**数据库密码**：%s，请尽快修改", "**访问令牌**：%s",
		"**パスワード**: %s", "**비밀번호:** %s", "**密码 / Password：** %s",
		// where a reply writes them
		"- **Password:** %s", "* **Password:** %s", "1. **密钥**：%s", "> **Password:** %s", "  - __Token__: %s", "- *密码*：%s（默认）",
		"| **Password:** %s | admin |", "| **密码**：%s |", "|**Password:** %s|", "(**Password:** %s)",
		"Here you are:\n\n**User:** root\n**Password:** %s\n**Port:** 22\n", "**Host:** 10.0.0.2, **Password:** %s, **Port:** 22", "2 * 3 * 4, a_b_c, **Token:** %s",
		// and the value between marks too
		"**Password:** **%s**", "**密码**：**%s**", "- **Token:** *%s*",
	} {
		for _, pw := range []string{"hunter2pass9", "k9#mPq2v17", "$k9#mPq2v1", "k3Xq9vB2mZ7rTe51"} {
			in := strings.Replace(form, "%s", pw, 1)
			if got := markedIn(in); len(got) != 1 || got[0] != pw {
				t.Errorf("%q: found %q, want %q", in, got, pw)
			}
		}
	}
	// digits, or letters, alone where the name in Chinese takes them
	for in, want := range map[string]string{
		"**API key**: k3Xq9vB2mZ7rTe51":                   "k3Xq9vB2mZ7rTe51",
		"**密码：** 135790":                                  "135790",
		"- **密码**：opensesame":                             "opensesame",
		"**密码**：opensesame 请改掉":                           "opensesame",
		"**Password:** k9mPq2v17 **Token:** k3Xq9vB2mZ7r": "k9mPq2v17|k3Xq9vB2mZ7r",
	} {
		if got := strings.Join(markedIn(in), "|"); got != want {
			t.Errorf("%q: found %q, want %q", in, got, want)
		}
	}
}

// Documentation has its labels in bold too, and explains them: that is as it
// is written, as is what code writes with the same characters.
func TestBoldLabelLeft(t *testing.T) {
	for _, in := range []string{
		"**Password:** required", "**Token:** see below", "**密码**：至少 8 位", "**密码**：8-16 位", "**Password length:** 8-64", "**密码长度**：6~20",
		"**Password** (required): at least 8 characters", "- **Token** – the token you made in step 2", "**Max tokens:** 4096", "**Token limit:** 200k",
		"**secretKey**: Uint8Array", "**Token**: OAuth2Token", "**applicationServerKey**：Base64-encoded `DOMString`", "- **数据库用户密码**：Halo 应用使用的数据库用户密码",
		"**密码**：MySQL 数据库的密码", "**Password:** `$DB_PASS2`", "**Password:** ${DB_PASS2}", "**Password:** $DB_PASS2", "**API key:** <your-key-2>", "**Token:** {{ token2 }}",
		"**密码：** ****", "**Password:** ********", "**Password:**\n\nstep2next", "Select **Password**, then step2next", "The **password** step2next takes", "**Primary key:** none",
		"password: *v1.Secret2", "password: *token_2", "token := *key *step2next", "password*step2next*key", "my_password_ step2next", "**/password* step2next",
		"**Keyboard** step2next", "a ** password: ** step2next", "a ** password:** step2next",
	} {
		if got := markedIn(in); len(got) != 0 {
			t.Errorf("%q: found %q", in, got)
		}
	}
}

// The marks stay round the placeholder, and what the vendor writes with it
// comes back in the same marks, whole or in any pieces.
func TestBoldLabelRestored(t *testing.T) {
	const pw, key = "Rw7#tQz4mK1x", "k5Xq9vB2mZ7rNf30"
	in := "Done.\n\n- **Password:** " + pw + "\n- __API key__: " + key + "\n- **密码：**" + pw + "\n\n| **Token**: **" + key + "** | *ok* |\n"
	out, n := Mask(in, Options{Secrets: true})
	if n != 4 || strings.Contains(out, pw) || strings.Contains(out, key) {
		t.Fatalf("%d masked: %q", n, out)
	}
	if got, want := placeholderRe.ReplaceAllString(out, "X"), strings.NewReplacer(pw, "X", key, "X").Replace(in); got != want {
		t.Fatalf("round the placeholders: %q, want %q", got, want)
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

// What is read after labels in bold is each its own, up to the next: a line of
// ten times as many is ten times the reading, not a hundred.
func TestBoldLabelsReadOnce(t *testing.T) {
	read := func(s string) uint64 {
		before := labelledBytes.Load()
		boldSpans(s, wordsOf(s))
		return labelledBytes.Load() - before
	}
	for _, s := range []string{
		"**Password:** hunter2pass9 ", "**密码** ", "**Token:**", "**Password:** \"", "*key*: a, ", "**密码：**hunter2pass9，", "**Token:** " + strings.Repeat("x", 200) + " ",
	} {
		few, many := read(strings.Repeat(s, 100)), read(strings.Repeat(s, 1000))
		if many > 11*few+2*maxMarked || many > uint64(1000*len(s))+maxMarked {
			t.Errorf("%.30q: %d bytes read for 100, %d for 1000 (%d bytes)", s, few, many, 1000*len(s))
		}
	}
}

// What the local model finds is asked whether a secret's name is before it:
// the name between marks is one, a pointer's star is no mark.
func TestAssignedSecretInBold(t *testing.T) {
	const v = "opensesame"
	for before, want := range map[string]bool{
		"password: ": true, "**Password:** ": true, "**Password**: ": true, "**Password:**": true, "- __API token__ = ": true, "*密码*：": true, "**密码：** ": true, "**密码**是": true,
		"password: *": false, "password:*": false, "a * password:*": false, "**Region:** ": false, "**Password** ": false, "the ** password: ** ": false, "a, **b**, ": false,
	} {
		if got := assignedSecret(before+v, len(before)); got != want {
			t.Errorf("%q: %v, want %v", before+v, got, want)
		}
	}
	for before, want := range map[string]bool{"**API key:** ": true, "**密码**：": true, "**Total tokens:** ": false, "**Region:** ": false} {
		if got := numberNamedSecret(before+"48213097", len(before)); got != want {
			t.Errorf("%q: %v, want %v", before, got, want)
		}
	}
}

func BenchmarkBoldLabels(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		s := strings.Repeat("- **Password:** hunter2pass9, _see_ my_file_name * 2\n", n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.SetBytes(int64(len(s)))
			for b.Loop() {
				boldSpans(s, wordsOf(s))
			}
		})
	}
}
