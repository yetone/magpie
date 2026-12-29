package redact

import (
	"strings"
	"testing"
)

// unmasked masks each text and wants it back as written.
func unmasked(t *testing.T, o Options, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if out, n := Mask(s, o); n != 0 || out != s {
			t.Errorf("Mask(%q) = %q (n=%d), want it as written", s, out, n)
		}
	}
}

// stillMasked masks each text and wants gone taken out of it.
func stillMasked(t *testing.T, o Options, cases ...[2]string) {
	t.Helper()
	for _, c := range cases {
		Forget()
		if out, n := Mask(c[0], o); n == 0 || strings.Contains(out, c[1]) {
			t.Errorf("Mask(%q) = %q (n=%d), want %q gone", c[0], out, n, c[1])
		}
	}
}

// TestFileModeIsNoSecret is DeepStock's (#11458): the local model took
// drwxr-xr-x@ of ls -la on a Mac for a secret, and it went as a placeholder
// some 168,000 times, most of them as a value seen before.
func TestFileModeIsNoSecret(t *testing.T) {
	t.Cleanup(Forget)
	modes := []string{"drwxr-xr-x@", "lrwxr-xr-x@", "-rw-r--r--+", "drwxr-xr-x", "drwxrwxrwt", "-rwsr-xr-x.", "crw--w----"}
	model := &fakeModel{values: map[string]string{}}
	for _, m := range modes {
		model.values[m] = "secret"
	}
	for _, shape := range []bool{false, true} {
		Forget()
		o := Options{Secrets: true, Personal: true, Shape: shape}
		m := o
		m.Model = model.find
		for _, mode := range modes {
			line := mode + "  5 macos staff 160 Dec 14 14:55 Documents"
			unmasked(t, m, line)
			unmasked(t, o, line) // and it isn't remembered
		}
		// what a magpie before this one had taken and written down
		for _, mode := range modes {
			noteScores(mode, []span{{0, len(mode), "SECRET", ByModel, 0.97, false, knownByUnknown, ""}})
			addKnown(tag("SECRET", mode), mode)
			unmasked(t, o, mode+"  6 macos staff 192 Dec 14 14:55 Movies")
		}
	}
	// a secret made of the same letters is none
	near := &fakeModel{values: map[string]string{"drwxr-xr-xQ9": "secret", "rwxrwxrwxr7x": "secret"}}
	stillMasked(t, Options{Secrets: true, Model: near.find},
		[2]string{"it is drwxr-xr-xQ9 now", "drwxr-xr-xQ9"}, [2]string{"it is rwxrwxrwxr7x now", "rwxrwxrwxr7x"})
}

// TestFileNamedForAPasswordIsNoPassword is #11458's 带密码.xlsx, whose
// ending went as the password in 98 requests.
func TestFileNamedForAPasswordIsNoPassword(t *testing.T) {
	t.Cleanup(Forget)
	Forget()
	names := []string{
		"带密码.xlsx", "打开 带密码.xlsx 看看", "密码.txt", "服务器密码.xlsx", "密码2026.xlsx", "/tmp/无密码.docx",
		"密码.tar.gz", "带密码.XLSX", "パスワード.xlsx", "비밀번호.xlsx", "密码.numbers", "密码_v2.xlsx",
		"密码-final.pdf", "密码.txt:12:", "密码.txt:12:5", "令牌v2.json", "密钥2026.xlsx", `{"file": "带密码.xlsx"}`,
	}
	for _, shape := range []bool{false, true} {
		unmasked(t, Options{Secrets: true, Personal: true, Shape: shape}, names...)
	}
	// what a magpie before this one had taken for the password of a name
	addKnown(tag("PASSWORD", "2026.xlsx"), "2026.xlsx")
	unmasked(t, Options{Secrets: true, Personal: true}, "密码2026.xlsx")

	stillMasked(t, Options{Secrets: true, Personal: true},
		[2]string{"密码hunter2x", "hunter2x"},
		[2]string{"密码：hunter2.pdf", "hunter2.pdf"}, // said to be the password
		[2]string{"密码是hunter2.pdf", "hunter2.pdf"},
		[2]string{"密码 .hunter2X", "hunter2X"},
		[2]string{"密码.hunter2X9", "hunter2X9"}, // no file ends so
	)
}

// TestDateAfterPasswordIsNoPassword is #11792: a calendar date or timestamp
// right after a CJK word for password isn't masked or spread via knownSpans.
func TestDateAfterPasswordIsNoPassword(t *testing.T) {
	t.Cleanup(Forget)
	Forget()
	texts := []string{
		"密码 2026年12月28日 创建",
		"비밀번호 2026년 12월 28일 변경",
		"密码 2026-12-28 创建时为默认配置",
		"密码：2026-12-28 更新记录",
		"**密码** 2026-12-28 创建",
		"密码 2026/12/28 过期",
		"密码 2026.12.28 变更",
		"密码 28/12/2026 过期",
		"密码 05/12/2026 过期",
		"密码 2026-12-28 14:30:00 重置",
		"密码 2026-12-28T14:30:00+08:00 重置",
		"パスワード 2026-12-28 変更",
		"비밀번호 2026-12-28 변경",
		"密码 2026 年更新过",
		"密码 2026-12 更新",
	}
	for _, shape := range []bool{false, true} {
		unmasked(t, Options{Secrets: true, Personal: true, Shape: shape}, texts...)
		unmasked(t, Options{Secrets: true, Personal: true, Shape: shape}, `{"start_date":"2026-12-28","at":"2026-12-28 14:30:00"}`)
	}
	// A date already in the known table as a rule-found PASSWORD does not spread.
	p := tag("PASSWORD", "2026-12-28")
	mu.Lock()
	addKnown(p, "2026-12-28")
	mu.Unlock()
	unmasked(t, Options{Secrets: true, Personal: true, Shape: true}, `{"start_date":"2026-12-28"}`, "2026-12-28 09:00:00")

	// A date may also have been found under a different, explicit label.
	for _, by := range []knower{knownByYours, knownByPlugin} {
		const day = "2026-12-28"
		const cat = "plugin:test:date"
		o := Options{Secrets: true, Personal: true, Shape: true,
			Kinds: map[string]bool{cat: true}, PluginKinds: []PluginKind{{Kind: "USER_DATE", Cat: cat}}}
		Forget()
		p := tag("PASSWORD", day)
		mu.Lock()
		addKnown(p, day)
		addKnownSourceLocked(day, knownSource{kind: "PASSWORD", by: knownByRule})
		addKnownSourceLocked(day, knownSource{kind: "USER_DATE", by: by, cat: cat, score: 1})
		mu.Unlock()
		if got := knownSpans(day, o); len(got) != 1 || got[0].origin != by {
			t.Errorf("date from %v: got %v, want the explicit rule", by, got)
		}
	}

	// Real passwords, numeric PINs and 8-digit passwords stay masked.
	stillMasked(t, Options{Secrets: true, Personal: true, Shape: true},
		[2]string{"密码：2026-02-30T14", "2026-02-30T14"},
		[2]string{"密码：2026-12-28T99", "2026-12-28T99"},
		[2]string{"密码：hunter2x", "hunter2x"},
		[2]string{"密码：20261228", "20261228"},
		[2]string{"密码：Abc2026-12-28!", "Abc2026-12-28"},
		[2]string{"密码：135790", "135790"},
		[2]string{"密码：2026，请尽快修改", "2026"},
		[2]string{"密码 2026-13 更新", "2026-13"},
		// all its line says is that this is the password
		[2]string{"密码：1990-05-12", "1990-05-12"},
		[2]string{"用户名：li\n密码是 1990/05/12\n主机：db", "1990/05/12"},
		[2]string{"**密码：** `1990.05.12`", "1990.05.12"},
	)
}

// TestSentenceAfterAuthorizationIsNoCredential is #11458's message file: a
// sentence in Chinese has no spaces, so it was read as the header's one
// word, a credential, and went whole.
func TestSentenceAfterAuthorizationIsNoCredential(t *testing.T) {
	t.Cleanup(Forget)
	Forget()
	texts := []string{
		`"authorization": "此任务未获授权或已暂停、完成、取消；请核对当前范围。"`,
		`{"cookie": "我们使用Cookie；继续浏览即表示同意。"}`,
		`"authorization": "このタスクは承認されていません。"`,
		`"authorization": "승인되지않은작업입니다확인하세요"`,
		`"authorization": "Token 已过期，请重新登录后再试"`,
		`"authorization": "OAuth2.0授权已过期，请重新登录"`,
		"Authorization: 需要先登录才能访问这个页面",
	}
	for _, shape := range []bool{false, true} {
		unmasked(t, Options{Secrets: true, Personal: true, Shape: shape}, texts...)
	}
	key := "8f2kQz91Lm0pXw77"
	stillMasked(t, Options{Secrets: true, Personal: true},
		[2]string{"Authorization: " + key, key},
		[2]string{"Authorization: Bearer " + key + "。", key},
		[2]string{`{"Authorization": "Bearer ` + key + `"}`, key},
		[2]string{"Authorization: " + key + "（测试环境）", key},
		[2]string{"Authorization: “" + key + "”", key},
		[2]string{"Authorization: 令牌" + key + "请勿外传", key},
		[2]string{"Authorization: " + key + "请勿外传", key},
		[2]string{`"Cookie": "sid=8f2kQz91Lm0; lang=zh"`, "8f2kQz91Lm0"},
		[2]string{`"Cookie": "name=张三丰"`, "张三丰"},
	)
}

// TestCookieBesideAChineseNameIsMasked: a pair named in Chinese made the
// whole Cookie line prose, and the session beside it went as written. So did
// a short credential with a Chinese note right after or before it.
func TestCookieBesideAChineseNameIsMasked(t *testing.T) {
	t.Cleanup(Forget)
	Forget()
	stillMasked(t, Options{Secrets: true, Personal: true},
		[2]string{"Cookie: sessionid=ab10ef0123456789; 用户=张三", "ab10ef0123456789"},
		[2]string{"Cookie: 用户=张三; sessionid=ab11ef0123456789", "ab11ef0123456789"},
		[2]string{"> cookie: sid=8f12k9xk2m1q; 昵称=张三; theme=dark", "8f12k9xk2m1q"},
		[2]string{"curl -H 'Cookie: sid=8f13k9xk2m1q; 名前=山田' https://x.example", "8f13k9xk2m1q"},
		[2]string{`{"cookie": "이름=김; sid=8f14k9xk2m1q"}`, "8f14k9xk2m1q"},
		[2]string{"Authorization: 8f20k9xk2m1q测试环境", "8f20k9xk2m1q"},
		[2]string{"Authorization: Bearer 8f21k9xk2m1q测试环境用", "8f21k9xk2m1q"},
		[2]string{`{"authorization": "Bearer 测试环境8f22k9xk2m1q"}`, "8f22k9xk2m1q"},
	)
	for _, shape := range []bool{false, true} {
		unmasked(t, Options{Secrets: true, Personal: true, Shape: shape},
			`"cookie": "说明=仅用于登录；状态=已过期"`,
			`"authorization": "SHA256withRSA签名已过期，请重新登录"`,
			`"authorization": "请先阅读https://x.example/a1b2c3d4再登录"`,
		)
	}
}
