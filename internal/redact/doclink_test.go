package redact

import (
	"strings"
	"testing"
)

// docToken is a document's id as Feishu writes one: 27 letters and digits,
// the shape a key has; shareToken is a message's share id in a link, longer
// and of the same letters. They are built here so that no such run of the
// test's own is in this file.
var (
	docToken   = strings.Join([]string{"QtX", "DaB", "3kL", "mN9", "pQ2", "rS7", "tU4", "vW8", "xY1"}, "")
	shareToken = strings.Join([]string{"AbC", "dEf", "gHi", "jKl", "mNo", "pQr", "sTu", "vWx", "yZ0", "123", "456", "789"}, "")
)

// tokenModel is a local model that takes every run of 27 letters and
// digits for a secret, as AstrLink Guard does a document's token.
func tokenModel(texts []string) [][]Found {
	out := make([][]Found, len(texts))
	for i, s := range texts {
		for j := 0; j < len(s); {
			if !isAlnumByte(s[j]) {
				j++
				continue
			}
			k := j
			for k < len(s) && isAlnumByte(s[k]) {
				k++
			}
			if k-j == 27 {
				out[i] = append(out[i], Found{Start: j, End: k, Label: "secret", Score: 1})
			}
			j = k
		}
	}
	return out
}

func isAlnumByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// TestDocLinkGoesAsWritten is a document's or a collaboration page's link
// as the agent and the user hand one on. Its id is the link's, and masked
// — by the model in the link, or because the same value was masked where a
// credential goes — the link opens nothing (AIDEV-163).
func TestDocLinkGoesAsWritten(t *testing.T) {
	t.Cleanup(Forget)
	links := []string{
		"https://acct.feishu.cn/docx/" + docToken,
		"https://acct.feishu.cn/wiki/" + docToken,
		"https://acct.feishu.cn/sheets/" + docToken,
		"https://acct.feishu.cn/base/" + docToken,
		"https://acct.feishu.cn/drive/folder/" + docToken,
		"https://acct.feishu.cn/minutes/" + docToken,
		"https://acct.feishu.cn/docx/" + docToken + "?p=view",
		"https://acct.larksuite.com/docx/" + docToken,
		"https://docs.google.com/document/d/" + docToken,
		"https://acme.notion.site/Notes-" + docToken,
		"https://www.yuque.com/team/book/" + docToken,
		"见 https://acct.feishu.cn/docx/" + docToken + " 。",
		"`https://acct.feishu.cn/docx/" + docToken + "`",
	}
	for _, link := range links {
		// the id masked where a credential goes first: from then on it is
		// known, and a link of it is still a link
		Forget()
		o := Options{Secrets: true, Personal: true, Model: tokenModel}
		if out, n := Mask("api_key="+docToken, o); n == 0 || strings.Contains(out, docToken) {
			t.Fatalf("Mask(%q) = %q (n=%d), want the id masked there first", "api_key="+docToken, out, n)
		}
		var hits []Hit
		o.Seen = func(h Hit) { hits = append(hits, h) }
		out, n := Mask(link, o)
		if out != link {
			t.Errorf("Mask(%q) = %q, want it as written (hits %+v)", link, out, hits)
		}
		if n != 0 {
			t.Errorf("Mask(%q) masked %d, want 0", link, n)
		}
	}
}

// TestShareLinkGoesAsWritten is a message's share link: the token in its
// query is the share id the link opens by, and a rule that takes it for a
// credential leaves a link that opens nothing.
func TestShareLinkGoesAsWritten(t *testing.T) {
	t.Cleanup(Forget)
	for _, link := range []string{
		"https://applink.feishu.cn/client/message/link/open?token=" + shareToken,
		"https://acct.feishu.cn/docx/" + docToken + "?from=from_copylink&token=" + shareToken,
	} {
		Forget()
		o := Options{Secrets: true, Personal: true, Model: tokenModel}
		var hits []Hit
		o.Seen = func(h Hit) { hits = append(hits, h) }
		out, n := Mask(link, o)
		if out != link {
			t.Errorf("Mask(%q) = %q, want it as written (hits %+v)", link, out, hits)
		}
		if n != 0 {
			t.Errorf("Mask(%q) masked %d, want 0", link, n)
		}
	}
}

// TestDocLinkKeepsItsCredential is what a document's link holds in a place
// a credential goes: it is masked as before, while the page's id stays.
func TestDocLinkKeepsItsCredential(t *testing.T) {
	t.Cleanup(Forget)
	Forget()
	key := "sk-" + strings.Repeat("a1B2", 8) // 35 characters, a rule's
	for _, c := range []struct{ in, name string }{
		{"https://acct.feishu.cn/docx/" + docToken + "?access_token=" + key, "access_token="},
		{"https://acct.feishu.cn/docx/" + docToken + "?p=view&app_secret=" + key, "app_secret="},
	} {
		o := Options{Secrets: true, Personal: true, Model: tokenModel}
		out, n := Mask(c.in, o)
		if n == 0 {
			t.Errorf("Mask(%q) masked nothing, want the key masked after %s", c.in, c.name)
			continue
		}
		if strings.Contains(out, key) {
			t.Errorf("Mask(%q) = %q, want the key gone", c.in, out)
		}
		if !strings.Contains(out, docToken) {
			t.Errorf("Mask(%q) = %q, want the page's id as written", c.in, out)
		}
	}
}

// TestSecretOutsideDocLinkStillMasked is the other half: an id of the
// document's shape where a credential goes stays masked, on a link of a
// host that is no document's or none at all, and so does a password in a
// document's link.
func TestSecretOutsideDocLinkStillMasked(t *testing.T) {
	t.Cleanup(Forget)
	for _, c := range []struct{ in, name string }{
		{"token: " + docToken, "token:"},
		{"api_key=" + docToken, "api_key="},
		{"sshpass -p " + docToken + " ssh root@10.0.0.1", "sshpass -p"},
		{"https://api.example.com/v1/items?access_token=" + docToken, "?access_token="},
		{"https://api.example.com/v1/items?token=" + docToken, "?token= on no document's host"},
		{"https://user:" + docToken + "@acct.feishu.cn/docx/x", "user:"},
	} {
		Forget()
		o := Options{Secrets: true, Personal: true, Model: tokenModel}
		out, n := Mask(c.in, o)
		if n == 0 || strings.Contains(out, docToken) {
			t.Errorf("Mask(%q) = %q (n=%d), want the value gone after %s", c.in, out, n, c.name)
		}
	}
}

// TestDocLinkKeepsARealSecret is a key written in a document host's link:
// a key in a vendor's format in its path, a Feishu bot's webhook (its
// path is the bot's key), a Feishu API's tenant_access_token and a key
// in its fragment. Each is masked as before.
func TestDocLinkKeepsARealSecret(t *testing.T) {
	t.Cleanup(Forget)
	gh := "ghp_" + strings.Repeat("Zx9Kq2", 6)
	for _, c := range []struct{ in, gone string }{
		{"https://acct.feishu.cn/docx/" + gh, gh},
		{"https://docs.google.com/document/d/" + docToken + "/edit?ghtoken=" + gh, gh},
		{"https://open.feishu.cn/open-apis/bot/v2/hook/" + docToken, docToken},
		{"https://acct.feishu.cn/open-apis/bot/v2/hook/" + docToken, docToken},
		{"https://acct.feishu.cn/docx/" + docToken + "?tenant_access_token=t-" + docToken, "t-" + docToken},
		{"https://acct.feishu.cn/docx/x#access_token=" + docToken, docToken},
	} {
		Forget()
		o := Options{Secrets: true, Personal: true, Model: tokenModel}
		if out, _ := Mask(c.in, o); strings.Contains(out, c.gone) {
			t.Errorf("Mask(%q) = %q, want %s gone", c.in, out, c.gone)
		}
	}
}
