package redact

import (
	"strings"
	"sync"
)

// fileMode says v is a file's mode as ls -l and tar -tv write it: a type,
// three times read, write and execute, and what follows for attributes, an
// ACL or a security context (@, +, .). Each kind of character is only ever
// in its own place, so nothing else is taken for one.
func fileMode(v string) bool {
	if len(v) == 11 {
		if strings.IndexByte("@+.", v[10]) < 0 {
			return false
		}
		v = v[:10]
	}
	if len(v) != 10 || strings.IndexByte("-bcdlpsDCMPnwh", v[0]) < 0 {
		return false
	}
	for i := 1; i < 10; i += 3 {
		x := "-xsS"
		if i == 7 {
			x = "-xtT"
		}
		if v[i] != '-' && v[i] != 'r' || v[i+1] != '-' && v[i+1] != 'w' || strings.IndexByte(x, v[i+2]) < 0 {
			return false
		}
	}
	return true
}

// nameExt are more endings of a file people name in Chinese, Japanese or
// Korean, beside fileExt: some are top-level domains, which fileExt has none
// of as it is asked of what follows an @.
var nameExt = sync.OnceValue(func() map[string]bool {
	return map[string]bool{
		"zip": true, "mov": true, "md": true, "map": true, "pages": true, "numbers": true, "key": true,
		"wps": true, "et": true, "dps": true, "ofd": true, "rtf": true, "odt": true, "ods": true, "odp": true,
		"epub": true, "eml": true, "msg": true, "bak": true, "sql": true, "db": true, "sqlite": true,
		"ini": true, "conf": true, "cfg": true, "env": true, "kdbx": true, "py": true, "sh": true, "bat": true,
		"ps1": true, "go": true, "java": true, "php": true, "vue": true, "exe": true, "apk": true, "ipa": true,
		"iso": true, "bz2": true, "xz": true, "zst": true, "xlsm": true, "xlsb": true, "docm": true, "ipynb": true,
		"pem": true, "crt": true, "cer": true, "p12": true, "pfx": true, "jks": true, "pub": true, "vsdx": true,
		"xmind": true, "drawio": true, "sketch": true, "fig": true,
	}
})

// namedFile says s[a:b], found after a Chinese, Japanese or Korean word for
// a password or a key, is the rest of a file's name: 带密码.xlsx,
// 服务器密码_v2.docx, 密码.txt:12 of a search (a value ends before the
// colon, secretCh). It touches the word, with no
// 是, ： or quotation mark between, and ends in a file's extension. The rule
// takes a value that touches its name (密码hunter2x), and took .xlsx for the
// password in 98 of one user's requests (DeepStock, #11458).
func namedFile(s string, a, b int) bool {
	if a == 0 || s[a-1] < 0x80 {
		return false
	}
	for _, c := range []string{"为", "為", "是", "：", "は", "는", "“", "「"} {
		if strings.HasSuffix(s[:a], c) {
			return false
		}
	}
	v := s[a:b]
	dot := strings.LastIndexByte(v, '.')
	if dot < 0 {
		return false
	}
	ext := strings.ToLower(v[dot+1:])
	return fileExt[ext] || nameExt()[ext]
}

// passwordAt says s[a:b], after a word for a password, isn't a file's name
// or a calendar date/timestamp (#11458, #11792).
func passwordAt(s string, a, b int) bool { return !namedFile(s, a, b) && !passwordDate(s, a, b) }
