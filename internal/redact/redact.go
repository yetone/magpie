// Package redact keeps secrets on the machine. What the gateway sends a
// vendor has its secrets (API keys, private keys, tokens, passwords in
// connection strings and assignments), and when asked personal data and the
// user's own words, swapped for placeholders like {{API_KEY_k3v9x2mq}}; what
// the vendor says back has them swapped back, streams included, so the agent
// and the user see the real thing while the vendor never does.
//
// A placeholder is the same for the same value every time (a keyed hash of
// it), so a conversation's history reads the same turn after turn — what a
// vendor cached of it stays good, and a thinking block's signature still
// matches the text it was made for — and one placeholder is never two
// values. The values are held in memory only, by placeholder, as requests
// bring them; a restart loses nothing, since the next request brings them
// again. A value once masked is masked wherever a request has it, whatever
// words are around it (known.go): the vendor writes about a placeholder in
// words no rule knows, and the agent sends that text back with the value.
package redact

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/net/publicsuffix"

	"github.com/yetone/magpie/internal/lazyre"
)

// PluginKind is one label a rule plugin writes: the placeholder kind it
// becomes and the category switch that covers it.
type PluginKind struct {
	Kind, Cat string
	// Off is a kind whose plugin is off: its switch can't turn it on,
	// and a known value of it is not taken for a secret's.
	Off bool
}

// PluginModel is one rule pack's launcher and the labels it may write.
// Each pack's spans are read under its own labels alone, so a label it
// shares with the local model or another pack can't take another
// switch's value.
type PluginModel struct {
	Model Model
	Kinds map[string]PluginKind
}

// Options says what to mask.
type Options struct {
	Secrets  bool     // API keys, private keys, tokens, passwords
	Personal bool     // emails, phone numbers, ID and bank card numbers
	Words    []string // the user's own: names, codenames, hosts
	// WordsAnyCase matches Words in any case: Nightjar masks NIGHTJAR and
	// nightjar too. Off, a word is matched as written.
	WordsAnyCase bool
	// WordsWhole matches Words only as whole words (acmilan_ on Discord):
	// ABC masks "ABC IS" and 'ABC' but not XABCD, and 123456 masks no part
	// of 91234567, 0.123456 or 123456.78 (wholeWord). Off, a word is found
	// anywhere, inside a longer one too.
	WordsWhole bool
	Rules      []Rule // the user's own rules, masked with the secrets
	// Kinds turns each of the Categories of personal data on or off by its
	// id, where the user chose; one not in it is as its Category.On says.
	// None of them is masked while Personal is off.
	Kinds map[string]bool
	// PluginKinds are every started rule pack's labels: the placeholder
	// kind each becomes and the category its switch is saved under. A
	// label two packs share is here once for each, so one pack's switch
	// off doesn't take the other's value.
	PluginKinds []PluginKind
	// CatOn are the defaults of plugin categories the user hasn't chosen.
	CatOn map[string]bool
	// Model, where set, finds more in the texts to mask (model.go)
	Model Model
	// ExtraModels are rule plugins' launchers, asked beside Model: each
	// span is read under its own pack's labels (PluginModel.Kinds), not
	// the local model's or another pack's.
	ExtraModels []PluginModel
	// ModelGeneration is which build of Model this is: a plugin's model
	// whose files or launcher changed (pii.Model's Generation) finds
	// afresh what the old one found in a text sent before (sentSpans)
	ModelGeneration string
	// Unread is set by Model and ExtraModels, before they answer, where
	// they answer without having read every text they were asked about:
	// what they say of those is nothing yet, not that nothing is in them.
	// Without it no message is remembered as having nothing in it while
	// there is a model (cleanmemo.go).
	Unread *atomic.Bool
	// Route names where a request masked for a vendor may go (the gateway
	// sets it: the providers a model, its fallbacks or a routing group's
	// members are served by). A text sent on it before goes on it again
	// as it went (sentSpans); on another route it is masked afresh.
	Route string
	// MinScore is the score the user has Model's finds need (Settings →
	// Privacy's slider), which Model's own finds are held to already. A
	// value only the model found, masked before at a lower score, isn't
	// masked again as known under it (knownSpans).
	MinScore float64
	// NamesByModel says Model finds Chinese names itself (AstrLink
	// Guard): beside it only a nickname (小王, 老李) is found by the
	// words around it (zhNameSpans), and a name a text declares (姓名是…)
	// with its repeats in the request (name_context.go)
	NamesByModel bool
	// Shape sends a key as a made-up key of its form, not a placeholder
	// (shape.go)
	Shape bool

	// Actions is what is done with a value of a kind (a Hit's Kind) other
	// than masking it, where the user chose: Warn sends it as written,
	// Block masks it and the request is held back (the gateway's). A kind
	// not in it is masked.
	Actions map[string]string
	// Allow are values the user lets go as written, whichever finder finds
	// them: each a whole value, in any case.
	Allow []string

	// Seen, where set, is told of each value masked, warned of or blocked
	Seen func(Hit)

	// found are the spans Model found, by text, for one request's texts
	found map[string][]Found
	// names are the Chinese names the request's texts declare (姓名：…),
	// masked wherever they stand alone in it (requestChineseNameSpans)
	names map[string]bool
	// extra are each ExtraModels' spans, by text, apart from found so
	// that a pack's span is only read under that pack's labels
	extra []map[string][]Found
	// args is masking a tool call's arguments (MaskJSON): the model's
	// one-word name there is never taken for an app's (thingNamed)
	args bool
	// usccField is a string value under an explicit tool-owned USCC key.
	usccField bool
	// field is the key of the JSON string being masked, and inField that
	// there is one: a key that is the whole of it is named by it
	// (fieldKeySpans).
	field   string
	inField bool
	// sent is masking for a vendor (Mask, MaskJSON): a text masked
	// before on Route has the model's finds and the known values it had
	// then (sentSpans)
	sent bool
	// modelDone says withModel already asked Model and ExtraModels for this
	// request: MaskJSON's fallback masks the body as text without asking
	// them again
	modelDone bool
	// at, where set, is told where in the text each value apply masks,
	// warns of or blocks is, with its hit (Places)
	at func(start, end int, h Hit)
	// keys makes the keys of this request's texts (keystate.go)
	keys *textKeys
	// touched, where set, is set where something is found in a text,
	// whatever becomes of it (cleanmemo.go)
	touched *bool
}

// covers says o masks what a rule of category cat finds: "" are the
// secrets, catPersonal the personal data always masked with it, any other
// one of the Categories.
func (o Options) covers(cat string) bool {
	switch cat {
	case "":
		return o.Secrets
	case catPersonal:
		return o.Personal
	}
	if !o.Personal {
		return false
	}
	if on, ok := o.Kinds[cat]; ok {
		return on
	}
	if on, ok := o.CatOn[cat]; ok {
		return on
	}
	return categoryOn[cat]
}

// rule finds one kind of value. The match is group 1 when the pattern has
// one, else all of it; bound are the characters that may not touch it on
// either side (a key inside a longer word is no key); ok checks it further.
type rule struct {
	kind    string
	re      *lazyre.RE
	markers []string // one of these is in any text it can match
	// fold are markers too, looked for in the text in lower case, for a
	// pattern that matches its words in any case (Passport, PASSPORT)
	fold  []string
	bound string
	ok    func(string) bool
	// at checks the value at s[a:b] by what is around it: a dotted quad
	// right after "version" is no address
	at func(s string, a, b int) bool
	// fix, where set, checks the value in place of ok and may shorten it:
	// an IBAN printed in groups of four, followed by a word in capitals
	fix func(s string, a, b int) (int, int, bool)
	// back and ahead, where ahead is set, are how far before and after
	// one of fold a match can be: the pattern is only run there, as one
	// that takes its words in any case is slow over all of a long text
	back, ahead int
	// near, where set, says a match can have its fold marker at s[at]: the
	// pattern isn't run around one where none can
	near func(s string, at int) bool
	// starts, with ahead, tells whether a match can start at a word of fold,
	// s[at:end], in what is read from from on. Nil: it can at each. A match
	// that can start at other places than these has none.
	starts func(s string, from, at, end int) bool
	// cat is what turns the rule on (Options.covers): "" the secrets
	cat string
	// field is a rule that takes a value after a field's name and = or :,
	// a space allowed between them: a value that is the next field's
	// assignment is not this one's (fieldMatches)
	field bool
	// said is a rule that takes a person's or a device's value after a label
	// in words, as boldPersonal does with the marks round one
	said bool
	// yours is a rule the user wrote (customRules)
	yours bool
	// anyGroup takes the first group that matched, for a pattern with a
	// group in each of its alternatives
	anyGroup bool
	// groups, where set, are the kinds of a match's groups, each masked as
	// a value of its own (the user and the host of user@host), and groupOK
	// checks each
	groups  []string
	groupOK []func(string) bool
	// may, where set, is a cheap scan that is true of any text the
	// pattern can match, for a rule with no marker to look for: a run of
	// 51 base58 letters
	may func(string) bool
	// spots, where set, are the only places in a text its matches can be:
	// the pattern is run on them, not on all of the text (spots.go)
	spots spotsOf
}

const (
	alnum   = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	tokenCh = alnum + "_-"
	digits  = "0123456789"
)

var rules = slices.Concat([]rule{
	{kind: "PRIVATE_KEY", re: lazyre.New(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----[\s\S]+?-----END (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`), markers: []string{"PRIVATE KEY"}},
	{kind: "API_KEY", re: lazyre.New(`sk-(?:ant-|proj-|or-|svcacct-|admin-)?[A-Za-z0-9_-]{20,}`), markers: []string{"sk-"}, bound: tokenCh, ok: notASlug},
	// a gateway's or a relay's own: oc_sk_…, or_sk_… (#195)
	{kind: "API_KEY", re: lazyre.New(`[a-z]{2,4}_sk_[A-Za-z0-9_-]{20,}`), markers: []string{"_sk_"}, bound: tokenCh, ok: secretValue},
	// Volcano Ark and the relays in front of it issue keys with an ark-
	// prefix (#2946)
	{kind: "API_KEY", re: lazyre.New(`ark-[A-Za-z0-9][A-Za-z0-9_-]{15,}`), markers: []string{"ark-"}, bound: tokenCh, ok: secretValue},
	{kind: "API_KEY", re: lazyre.New(`(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{40,}|glpat-[A-Za-z0-9_-]{20,})`), markers: []string{"gh", "github_pat_", "glpat-"}, bound: tokenCh},
	{kind: "API_KEY", re: lazyre.New(`AIza[0-9A-Za-z_-]{35}`), markers: []string{"AIza"}, bound: tokenCh},
	// Google's OAuth tokens, where a CLI, an env file or a message writes
	// them with no field's name around them: an access token begins ya29.,
	// a refresh token 1//0, and both go on as base64url
	// (developers.google.com/identity/protocols/oauth2). One a service
	// account or a federated identity is issued has a dot in the middle
	// (ya29.c.<base64url>), so a dot may be inside the match; the last
	// character never is, which leaves a sentence's full stop alone.
	// Under a JSON field named access_token or refresh_token secretNames
	// catches them already.
	{kind: "TOKEN", re: lazyre.New(`ya29\.[A-Za-z0-9_.-]{19,}[A-Za-z0-9_-]`), markers: []string{"ya29."}, bound: tokenCh},
	{kind: "TOKEN", re: lazyre.New(`1//0[A-Za-z0-9_-]{20,}`), markers: []string{"1//0"}, at: refreshTokenAt},
	// AWS IAM Identity Center (SSO) and Builder ID issue OIDC tokens a Kiro
	// sign-in carries too: an access token begins aoaAAAA, a refresh token
	// aorAAAA, then base64url (docs.aws.amazon.com/singlesignon/latest/OIDCAPIReference).
	// A client sometimes prints its client secret after the token, with a
	// colon.
	{kind: "TOKEN", re: lazyre.New(`ao[ar]A{4}[A-Za-z0-9_-]{40,}(?::[A-Za-z0-9+/=]{20,})?`), markers: []string{"aoaAAAA", "aorAAAA"}, bound: tokenCh},
	// the management token of a share on usemagpie.ai, as magpie hands it
	// out (groupshare.Token): whoever has it can change or stop the share
	{kind: "TOKEN", re: lazyre.New(`mgs_[a-z2-7]{12}_[A-Za-z0-9_-]{20,}`), markers: []string{"mgs_"}, bound: tokenCh},
	{kind: "API_KEY", re: lazyre.New(`xox[abposr]-[0-9A-Za-z-]{10,}`), markers: []string{"xox"}, bound: tokenCh},
	{kind: "API_KEY", re: lazyre.New(`(?:sk|rk)_live_[0-9A-Za-z]{20,}`), markers: []string{"_live_"}, bound: tokenCh},
	{kind: "API_KEY", re: lazyre.New(`(?:AKIA|ASIA)[0-9A-Z]{16}`), markers: []string{"AKIA", "ASIA"}, bound: alnum},
	{kind: "API_KEY", re: lazyre.New(`(?:hf_[A-Za-z0-9]{30,}|gsk_[A-Za-z0-9]{40,}|xai-[A-Za-z0-9]{40,}|npm_[A-Za-z0-9]{36}|pypi-[A-Za-z0-9_-]{50,}|dop_v1_[a-f0-9]{64}|SG\.[A-Za-z0-9_-]{22}\.[A-Za-z0-9_-]{43})`),
		markers: []string{"hf_", "gsk_", "xai-", "npm_", "pypi-", "dop_v1_", "SG."}, bound: tokenCh},
	// Cloudflare's: the scannable prefixes of a user token, an account
	// token, a Global API Key and a Wrangler OAuth token (cfut_, cfat_,
	// cfk_, cfoat_; 40 characters and a checksum,
	// developers.cloudflare.com/fundamentals/api/get-started/token-formats),
	// an Origin CA key (always v1.0-, two hex runs), and a tunnel token
	// (base64 of {"a":account,"t":tunnel,"s":secret}, so it starts eyJhIjoi).
	// The unprefixed older tokens and keys are 40 letters or 37 to 45 hex
	// and have no shape of their own; they are masked by the name they sit
	// under (secretNames).
	{kind: "API_KEY", re: lazyre.New(`cf(?:ut|at|k|oat)_[A-Za-z0-9_-]{40,}`), markers: []string{"cfut_", "cfat_", "cfk_", "cfoat_"}, bound: tokenCh},
	{kind: "API_KEY", re: lazyre.New(`v1\.0-[A-Za-z0-9]{16,}-[A-Za-z0-9]{40,}`), markers: []string{"v1.0-"}, bound: tokenCh},
	{kind: "TOKEN", re: lazyre.New(`eyJhIjoi[A-Za-z0-9+/_-]{40,}={0,2}`), markers: []string{"eyJhIjoi"}, bound: tokenCh},
	// X-Auth-Key (the Global API Key) and X-Auth-User-Service-Key (the
	// Origin CA key) headers, whatever the key looks like
	{kind: "SECRET", re: lazyre.New(`(?i)x-auth-(?:user-service-)?key["']?[ \t]*[:=][ \t]*["']?([A-Za-z0-9._-]{16,})`),
		fold: []string{"x-auth-"}, ahead: 120, ok: notAVariable},
	// An R2 Access Key ID (32 hex, the id of its API token) is an id and
	// goes as written (TestIDsGoAsWritten); its Secret Access Key (64 hex)
	// is masked under a secret's name.
	{kind: "TOKEN", re: lazyre.New(`eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`), markers: []string{"eyJ"}, bound: tokenCh},
	// the password of user:password@host, or of :password@host as a Redis
	// URL has it with no user. A password written with a raw @ in it ends
	// at the last @ before the host, as net/url and redis-cli read it:
	// redis://:root@agent2026@123@11.22.33.44:6379 went with only root
	// masked and agent2026@123 as written.
	{kind: "PASSWORD", re: lazyre.New(`[A-Za-z][A-Za-z0-9+.-]*://[^\s:@/?#"'<>]*:([^\s/?#"'<>]{3,})@`), markers: []string{"://"}, spots: urlPasswordSpots, ok: notVariableLike, at: hiddenInURL},
	// password = …, API_KEY: "…", as .env files and configs have them
	{kind: "SECRET", re: lazyre.New(`(?i)[A-Za-z0-9_.-]*(?:` + secretNames.pattern() + `)[A-Za-z0-9_.-]*` + quote + `[ \t]*[:=][ \t]*` + quote + `(` + secretCh + `{8,})`),
		fold: secretFold, spots: fieldSpots(8, secretNamed), ok: secretValue, at: fieldAt, field: true},
	// an env var's name says what it holds in the upper case: a
	// SERVICE_X_KEY, a DB_PASS (#2946). The names above have a word for the
	// secret in them; these only end in one, and only in the upper case is
	// that a secret's name — in the lower case a name that ends in key is
	// code's: a sort key, a cache key, a public key (notAPlainKey turns the
	// upper-case ones of those away too).
	{kind: "SECRET", re: lazyre.New(`(?:^|[^A-Za-z0-9_.-])[A-Za-z0-9_.-]*_(?:KEY|PASS)` + quote + `[ \t]*[:=][ \t]*` + quote + `(` + secretCh + `{8,})`),
		markers: []string{"_KEY", "_PASS"}, spots: fieldSpots(8, envNamed), ok: secretValue, at: namedSecretAt, field: true},
	// a password's name alone says what a value of any make is: digits only,
	// six characters, pwd= in a connection string (passwordfield.go)
	passwordField,
	// an Authorization or Cookie header's value is a secret whatever it
	// looks like: an opaque bearer token, a session value (#2946). The
	// header is written at a line's start, as an HTTP dump has it, or
	// after curl -v's > (what it sent) and < (what came back); a proxy's
	// Proxy-Authorization is one too.
	{kind: "SECRET", re: lazyre.New(`(?im)^[ \t]*(?:[<>][ \t]*)?(?:proxy-)?(?:authorization|cookie)[ \t]*:[ \t]*(\S[^\r\n]{7,})`),
		fold: headerFold, spots: headerSpots("authorization", "cookie"), ok: headerValue},
	// the same headers in a command, curl -H 'Cookie: …', or as a quoted
	// key in a dict or JSON text, {"Cookie": "…"}: the value ends at its
	// quote
	{kind: "SECRET", re: lazyre.New(`(?i)(?:(?:^|\s)(?:-H|--header)[ \t]*=?[ \t]*\\?["']|\\?["'])(?:proxy-)?(?:authorization|cookie)(?:\\?["'])?[ \t]*:[ \t]*(?:\[[ \t]*)?(?:\\?["'])?(\S[^\r\n"'\\]{7,})`),
		fold: headerFold, spots: headerSpots("authorization", "cookie"), ok: headerValue},
	// a reply's Set-Cookie: the cookie's value, as curl -i and -v print it
	// and a dict or JSON text of the reply's headers holds it. Its name
	// and its attributes (Path, Expires, HttpOnly) go as written.
	{kind: "SECRET", re: lazyre.New(`(?im)^[ \t]*(?:[<>][ \t]*)?set-cookie2?[ \t]*:[ \t]*[^=;\s]+[ \t]*=[ \t]*"?([^;\s"]{8,})`),
		fold: setCookieFold, spots: headerSpots("cookie", "cookie2"), ok: notVariableLike},
	{kind: "SECRET", re: lazyre.New(`(?i)\\?["']set-cookie2?\\?["'][ \t]*:[ \t]*(?:\[[ \t]*)?\\?["'][^=;\s"'\\]+=([^;\s"'\\]{8,})`),
		fold: setCookieFold, spots: headerSpots("cookie", "cookie2"), ok: notVariableLike},
	// a field called key and nothing more, as providers.json has one: "key":
	// "oc_sk_…" (#195). Only a long value of letters and digits both, since
	// code calls anything a key: a map's "key": "value", sort_key, keyboard.
	{kind: "SECRET", re: lazyre.New(`(?i)(?:^-{0,2}|\n--?|[^A-Za-z0-9_.-])` + quote + `key` + quote + `[ \t]*[:=][ \t]*` + quote + `(` + secretCh + `{16,})`),
		fold: []string{"key"}, spots: fieldSpots(16, keyNamed), ok: secretValue, at: bareKeyAt, field: true},
	// a password after its name in Chinese, Japanese or Korean, as people
	// write one into a message: 密码：786kih, 密碼是 hunter2, パスワード: … .
	// Unlike password = in a config, nothing in code is called 密码, so
	// any value of four or more is taken, digits only too (CyberCaius on
	// Discord); a sentence's closing stop is no part of it.
	{kind: "PASSWORD", re: cjkNamed(cjkPasswordNames), fold: lowerAll(cjkPasswordNames), back: 64, ahead: 100, ok: notAVariable, at: passwordAt, field: true},
	// a key, a secret or a token after its name the same way: 密钥为 …,
	// 令牌是 …, 金鑰： … . A key of digits only is taken after 为, 是, ：
	// or = when it has six or more and counts nothing, so 密钥为12231241
	// is masked and 密钥为 2048 位 is left.
	{kind: "SECRET", re: cjkNamed(cjkKeyNames), fold: lowerAll(cjkKeyNames), back: 64, ahead: 100, at: keyAt, field: true},
	// an English name for one before 为, 為, 是 or ：, as a Chinese message
	// has it: apikey 为 …, token 是 …, API Key：… (CyberCaius on Discord).
	// password = … and API_KEY: … in a config are the SECRET rule's above.
	{kind: "SECRET", re: lazyre.New(`(?i)(?:` + secretNames.pattern() + `|pwd|api[ ]key|access[ ]key|secret[ ]key|key|\bpin(?:[ ]?code)?)` + quote +
		`[ \t]*(?:[为為是][ \t]*[:：]?|：)[ \t]*(?:\\?["'“「])?(` + secretCh + `{3,}[A-Za-z0-9_\-/+=~!@#%^&*])`),
		fold: cjkCopulas, back: 24, ahead: 260, near: namedBefore, at: keyAt, field: true},

	{kind: "EMAIL", re: lazyre.New(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`), markers: []string{"@"}, spots: emailSpots, bound: alnum + "_%+-", ok: realEmail, at: emailAt, cat: catPersonal},
	{kind: "ID_CARD", re: lazyre.New(`[1-9]\d{5}(?:18|19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dXx]`), bound: alnum, spots: runsOf(inID, 18, digitRun(17)), ok: chineseID, at: orderIDAt, cat: catPersonal},
	{kind: "PHONE", re: lazyre.New(`(?:(?:\+|00)?86[- ]?)?1[3-9]\d{9}`), bound: alnum, spots: runsOf(inPhone, 11, digitRun(11)), at: phoneAt, cat: catPersonal},
	{kind: "BANK_CARD", re: lazyre.New(`[3-6]\d{3}(?:[ -]?\d{4}){2,3}(?:[ -]?\d{1,3})?`), bound: alnum, spots: runsOf(inCard, 12, spacedDigits(12)), ok: luhn, at: orderIDAt, cat: catPersonal},
}, moreRules, cryptoRules, hookRules, keyFormRules, authRules, ownedKeyRules, cookieRules, phoneFormRules)

// The rules below have no word to look for, so each ran its pattern
// over every text a request has: on a Claude Code turn, 1,307 strings too
// short to be remembered (memoRules), each read by the phone, card, ID,
// MAC and IBAN patterns, and by the password = … patterns wherever a
// "token" or a "key" was in it. These scans are true of every text their
// rule can match, so a text they are false of is skipped, and what is
// found is the same.

// digitRun is true of a text with n digits in a row: a phone number, a
// Chinese ID.
func digitRun(n int) func(string) bool {
	return func(s string) bool {
		run := 0
		for i := 0; i < len(s); i++ {
			if s[i] >= '0' && s[i] <= '9' {
				if run++; run >= n {
					return true
				}
			} else {
				run = 0
			}
		}
		return false
	}
}

// spacedDigits is digitRun with a space or a dash allowed between two
// digits, as a card number is printed.
func spacedDigits(n int) func(string) bool {
	return func(s string) bool {
		run := 0
		for i := 0; i < len(s); i++ {
			switch c := s[i]; {
			case c >= '0' && c <= '9':
				if run++; run >= n {
					return true
				}
			case (c == ' ' || c == '-') && i > 0 && s[i-1] >= '0' && s[i-1] <= '9':
			default:
				run = 0
			}
		}
		return false
	}
}

// hasAssign is true of a text with a : or an =, which a value after its
// name needs.
func hasAssign(s string) bool { return strings.ContainsAny(s, ":=") }

// cjkPasswordNames are what a password is called in Chinese, Japanese and
// Korean.
var cjkPasswordNames = []string{"密码", "密碼", "口令", "PIN码", "PIN碼", "PIN 码", "安全码", "安全碼", "パスワード", "暗証番号", "비밀번호", "암호", "비번"}

// cjkKeyNames are what a key, a secret or a token is called in Chinese,
// Simplified and Traditional, Japanese and Korean.
var cjkKeyNames = []string{
	"密钥", "密鑰", "秘钥", "秘鑰", "私钥", "私鑰", "金钥", "金鑰", "令牌", "权杖", "權杖", "授权码", "授權碼",
	"秘密鍵", "トークン", "シークレット", "APIキー", "アクセスキー",
	"토큰", "비밀키", "API 키", "API키",
}

// cjkCopulas are what stands between a name and its value in a Chinese
// message: 为, 為, 是, a full-width colon.
var cjkCopulas = []string{"为", "為", "是", "："}

// lowerAll is names as fold has them, in lower case.
func lowerAll(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = strings.ToLower(n)
	}
	return out
}

// cjkNamed is a value after one of names: after ：, :, =, 为, 為, 是, は
// or 는, quoted or not, or after nothing but a space.
func cjkNamed(names []string) *lazyre.RE {
	return lazyre.New(`(?i)(?:` + strings.Join(names, "|") + `)[ \t]*(?:[:：=][ \t]*|[为為是][ \t]*[:：]?[ \t]*|は[ \t]*|는[ \t]*)?(?:\\?["'“「])?(` + secretCh + `{3,63}[A-Za-z0-9_\-/+=~!@#%^&*])`)
}

// fieldNames are what a field that holds a secret is called: a pattern for
// each name, and text that any match of it has in it, so a rule's markers
// and the names its pattern takes come from one list and can't drift apart.
type fieldNames []struct{ re, marker string }

// secretNames are what a field holding a secret has in its name:
// DB_PASSWORD, apiKey, x-api-key, client_secret.
var secretNames = fieldNames{
	{"password", "pass"}, {"passwd", "pass"},
	// an exchange's API passphrase (OKX, Coinbase, KuCoin)
	{"passphrase", "pass"},
	{"secret", "secret"},
	{"token", "token"},
	// a VPN's or a Wi-Fi network's pre-shared key, PresharedKey (#12133)
	{`shared[_-]?key`, "shared"},
	{`api[_-]?key`, "key"}, {`access[_-]?key`, "key"}, {`private[_-]?key`, "key"}, {`priv[_-]?key`, "key"},
	{"credential", "credential"},
}

func (f fieldNames) pattern() string {
	res := make([]string, len(f))
	for i, n := range f {
		res[i] = n.re
	}
	return strings.Join(res, "|")
}

// What the rules that take a name in any case look for first, in any case too:
// pASSWORD, as Caps Lock has it, and PAssword name a secret as password does.
var (
	secretFold = secretNames.fold()
	// a header that holds a secret: Authorization, Proxy-Authorization,
	// Cookie, Set-Cookie
	headerFold    = []string{"authorization", "cookie"}
	setCookieFold = []string{"cookie"}
)

// fold are each name's marker, once each, in lower case, as rule.fold has
// them.
func (f fieldNames) fold() []string {
	var out []string
	for _, n := range f {
		if !slices.Contains(out, n.marker) {
			out = append(out, n.marker)
		}
	}
	return out
}

const (
	// quote is a field's or a value's quote, if it has one: " or ', or \"
	// in JSON written inside a string
	quote = `(?:\\?["'])?`
	// secretCh are the characters of a secret's value
	secretCh = `[A-Za-z0-9_\-./+=~!@#%^&*]`
)

// placeholderRe is a placeholder as Mask writes it.
var placeholderRe = lazyre.New(`\{\{[A-Z][A-Z0-9_]*_[a-z2-7]{8}\}\}`)

// PlaceholderLen is how long the placeholder s starts with is, written as
// Mask writes one (placeholderRe), and 0 when s starts with none.
func PlaceholderLen(s string) int {
	if len(s) < len("{{A_abcdefgh}}") || s[0] != '{' || s[1] != '{' || s[2] < 'A' || s[2] > 'Z' {
		return 0
	}
	end := 3
	for end < len(s) && (s[end] == '_' || '0' <= s[end] && s[end] <= '9' || 'A' <= s[end] && s[end] <= 'Z' || 'a' <= s[end] && s[end] <= 'z') {
		end++
	}
	key := end - 8
	if key < 4 || s[key-1] != '_' || !strings.HasPrefix(s[end:], "}}") {
		return 0
	}
	for i := 3; i < end; i++ {
		c := s[i]
		if small := 'a' <= c && c <= 'z'; i < key && small || i >= key && !small && (c < '2' || c > '7') {
			return 0
		}
	}
	return end + len("}}")
}

// notAVariable turns away what stands in for a value: ${PASS}, <password>, ****.
func notAVariable(v string) bool {
	if strings.ContainsAny(v[:1], "$%{<[*") {
		return false
	}
	return strings.Trim(v, "*xX.") != ""
}

// keyValue is a key's or a token's value, not a word or a number: letters
// and digits both, or 16 characters or more that aren't all digits. token 是
// expired, key 是 value and 密钥为 2048 are left.
func keyValue(v string) bool {
	if !notAVariable(v) {
		return false
	}
	letter := strings.IndexFunc(v, func(r rune) bool { return r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' }) >= 0
	return letter && (strings.ContainsAny(v, digits) || len(v) >= 16)
}

// keyAt is keyValue for s[a:b], or six digits or more right after 为, 為,
// 是, ：, :, =, は or 는 that count nothing: a key said in a message is
// often a number (密钥为12231241, token 是 20261025, CyberCaius on
// Discord), while 密钥为 2048 位 and 令牌 300000 毫秒 are a size and a
// time.
func keyAt(s string, a, b int) bool {
	v := s[a:b]
	if namedFile(s, a, b) {
		return false // 令牌v2.json
	}
	if pathValue(v) || versionValue(v) || timestampValue(v) || mathValue(v) || charClassValue(v) {
		// where a key is kept: 私钥 ~/.ssh/id_ed25519, a release's
		// version: token 是 0.15.0-rc1, a moment: 令牌是
		// 2026-08-30T11:44:31, or a math expression: token 是 1.03773e-07
		// (fieldvalue.go), or a regexp's character class: 令牌是
		// A-Za-z0-9_-
		return false
	}
	if keyValue(v) {
		return true
	}
	if len(v) < 6 || strings.Trim(v, digits) != "" {
		return false
	}
	before := strings.TrimRight(s[:a], " \t\"'“「\\")
	after := strings.TrimLeft(s[b:], " \t")
	return slices.ContainsFunc(keySeparators, func(c string) bool { return strings.HasSuffix(before, c) }) &&
		!slices.ContainsFunc(quantityUnits, func(u string) bool { return strings.HasPrefix(after, u) })
}

// keySeparators are what stands between a name and a key's value.
var keySeparators = []string{"为", "為", "是", "：", ":", "=", "は", "는"}

// quantityUnits are what a number counts when one follows it: bits, bytes,
// a time, a count.
var quantityUnits = []string{"位", "比特", "字节", "字節", "个", "個", "次", "秒", "毫秒", "分钟", "分鐘", "小时", "小時", "天", "年", "bit", "byte", "ms", "sec", "min", "ビット", "バイト", "비트", "바이트"}

// secretValue is a value that looks like a secret, not code: letters and
// digits both, and not a call, a reference or a placeholder of its own.
func secretValue(v string) bool {
	if !notAVariable(v) || strings.HasPrefix(v, "process.env") || strings.HasPrefix(v, "os.") {
		return false
	}
	return strings.ContainsAny(v, digits) && strings.IndexFunc(v, func(r rune) bool { return r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' }) >= 0
}

// identPath is a name in code, or a field read through one: Uint8Array,
// details.2, opts.token2.
var identPath = lazyre.New(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z0-9_]+)*$`)

// notCode turns away a value at s[a:b] that is code naming a secret, not
// the secret: a call (privateKey: toBase64Url(…), secretKey =
// fromBase64Url(…)), or, unquoted after a colon, a type or a read that
// code goes on from (secretKey: Uint8Array;, private_key: details.2,).
// A secret written in code is a string, so in quotes; one after = or at a
// line's end (.env files, logs, YAML) is kept (Kieran Zhang on X, 10-25).
func notCode(s string, a, b int) bool {
	if !identPath.MatchString(s[a:b]) {
		return true
	}
	rest := strings.TrimLeft(s[b:], " \t")
	if strings.HasPrefix(rest, "(") {
		return false
	}
	if a > 0 && (s[a-1] == '"' || s[a-1] == '\'') || !strings.HasSuffix(strings.TrimRight(s[:a], " \t"), ":") {
		return true
	}
	return rest == "" || strings.IndexByte(codeAfter, rest[0]) < 0 || strings.HasPrefix(rest, "</") || drawn(s[a:b])
}

// drawn says v, a run of letters and digits, is no name of code's by where
// its digits are: among the letters as in no word (Passw0rd123, Lk8x9QmP2vR4),
// or three and more at the end that are no size (Summer2027, not hash256). So
// "admin (password: Summer2027)" is a password, "(key: Uint8Array)" a type.
func drawn(v string) bool {
	low := lowerASCII(v)
	for _, curve := range []string{"256k1", "256r1", "25519"} {
		if strings.Contains(low, curve) {
			return false
		}
	}
	if scattered(v) {
		return true
	}
	n := len(v) - len(strings.TrimRight(v, digits))
	return n > 2 && !strings.Contains(v, ".") && !nameNumbers[v[len(v)-n:]]
}

// codeAfter is what code goes on with after a type or a read (notCode).
const codeAfter = ";,)}]|?&<>"

// notUserinfo turns away what looks like an email at s[a:b] but is a
// URL's user:password@host or user@host: its @ ends the userinfo, so
// what is before it is a user name or a password and what is after it
// the host. postgres://app:hunter2pass@db.acme-corp.cn:5432/x went as
// app:{{EMAIL_…}}:5432, the password and the host one address, where the
// password is the PASSWORD rule's and the host stays (#3538). An address
// in a URL's path or query (?to=bob@acme.cn) and in mailto: is an
// email still.
func notUserinfo(s string, a, _ int) bool {
	return !inUserinfo(s, a)
}

// emailAt is where an email at s[a:b] can be: not in a URL's userinfo
// (notUserinfo), and with no dot touching it that makes it part of a
// longer name: none before it, and none after it that a letter, digit,
// - or _ follows (a@b.io.12 is no address). A dot after it that ends a
// sentence is the sentence's: "The user's email address is
// jo@quill.dev." masked nothing while the dot was a bound character, and
// the address went to the vendor as written.
func emailAt(s string, a, b int) bool {
	if a > 0 && s[a-1] == '.' {
		return false
	}
	if b+1 < len(s) && s[b] == '.' && strings.IndexByte(tokenCh, s[b+1]) >= 0 {
		return false
	}
	return notUserinfo(s, a, b)
}

// inUserinfo says s[a] is inside a URL's authority, after its scheme://
// and before the host: nothing from there back to the // is a /, ?, #,
// space, quote, < or > or @.
func inUserinfo(s string, a int) bool {
	i := a
	for i > 0 && !strings.ContainsRune(" \t\r\n/?#\"'<>@`", rune(s[i-1])) {
		i--
	}
	if i < 3 || s[i-1] != '/' || s[i-2] != '/' || s[i-3] != ':' {
		return false
	}
	j := i - 3 // the scheme ends at s[j], its colon
	k := j
	for k > 0 && (s[k-1] >= 'a' && s[k-1] <= 'z' || s[k-1] >= 'A' && s[k-1] <= 'Z' || s[k-1] >= '0' && s[k-1] <= '9' || strings.IndexByte("+.-", s[k-1]) >= 0) {
		k--
	}
	for k < j && !(s[k] >= 'a' && s[k] <= 'z' || s[k] >= 'A' && s[k] <= 'Z') {
		k++ // a scheme starts with a letter
	}
	return k < j
}

// hiddenInURL says the password at s[a:b], in a URL's user:password@,
// is hidden by masking it: it is not also written as it is elsewhere in
// the same URL, as its user name, a part of its host or of its path. A
// test database's URL often gives one word for all three:
// postgresql://geodatafusion:geodatafusion@127.0.0.1:55432/geodatafusion
// is the PostGIS test of the geodatafusion repo. Its password was masked
// while the URL still had it twice as written, and once masked the word
// was known (knownSpans): the project's folders, its crate, its .toml
// and cargo test -p geodatafusion went to the vendor as a made-up word
// for the rest of the run, as a password (xuanwo on X, 10-29: "很多项目名
// 被识别成了 password", 26M masked in a day). postgres:postgres,
// root:root and guest:guest are the same: anyone who reads the user
// reads the password. A password not written elsewhere in its URL is
// masked as before, whatever it looks like: app:geodatafusion@ masks it
// there and, as known, wherever it is next.
func hiddenInURL(s string, a, b int) bool {
	pw := s[a:b]
	i := strings.LastIndex(s[:a], "//")
	if i < 0 || s[a-1] != ':' {
		return true
	}
	if s[i+2:a-1] == pw {
		return false // the user name
	}
	// the host and the path, to the URL's end
	end := b + 1
	for end < len(s) && !strings.ContainsRune(" \t\r\n\"'<>`\\)]}", rune(s[end])) {
		end++
	}
	if b+1 > end {
		return true
	}
	for _, part := range strings.FieldsFunc(s[b+1:end], func(r rune) bool { return strings.ContainsRune("/:.?#&=;,@", r) }) {
		if part == pw {
			return false
		}
	}
	return true
}

// realEmail is whether v, matched as an address, is someone's. git@ is
// the user every git host is reached by over SSH (git@github.com:o/r.git,
// git@gitee.com, a company's own git@git.corp.com), no one's mailbox, and
// was masked so a remote no longer read as one (jumy on Discord).
// notASlug is false for words in lower case joined by hyphens, as a
// page's address names an article about SK hynix
// (cnbc.com/…/sk-hynix-third-quarter-profit.html), which went to the model
// as a key. A key's characters are random: it has a capital, or a run of
// 16 or more with no hyphen (DeepSeek's sk- and 32 hex digits, OpenRouter's
// sk-or-v1- and 64), or hex digits alone, as a UUID's groups (sk- and a
// UUID in lower case) are, which no word but a few like "face" is.
func notASlug(v string) bool {
	if strings.ContainsFunc(v, func(r rune) bool { return r >= 'A' && r <= 'Z' }) {
		return true
	}
	if !strings.ContainsFunc(strings.TrimPrefix(v, "sk-"), func(r rune) bool {
		return r != '-' && r != '_' && (r < '0' || r > '9') && (r < 'a' || r > 'f')
	}) {
		return true
	}
	for _, w := range strings.FieldsFunc(v, func(r rune) bool { return r == '-' || r == '_' }) {
		if len(w) >= 16 {
			return true
		}
	}
	return false
}

// headerCredential says cred, the one word of a header's value (after its
// scheme's), is a credential: eight characters or more, with a digit or a
// sign in it. A sentence in Chinese or Japanese has no spaces and so is one
// word too, and none of its characters is an English letter: a translation
// file's "authorization": "此任务未获授权或已暂停…" went as {{SECRET_…}}
// whole (DeepStock, #11458). So where there are characters of such a script,
// what is asked is whether a credential stands among them: at the start, with
// a note after it (8f2k…（测试环境）), or a run anywhere that is long enough
// to be one, or that mixes its letters and digits as only a made-up one does.
func headerCredential(cred string) bool {
	notLetter := func(r rune) bool { return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z') }
	wide := func(r rune) bool { return r >= utf8.RuneSelf }
	if strings.IndexFunc(cred, wide) < 0 {
		// a word alone is prose's: a credential has a digit or a sign in it
		return len(cred) >= 8 && !headerVariable(cred) && strings.IndexFunc(cred, notLetter) >= 0
	}
	// “8f2k…”: a quotation mark is no word of a sentence
	cred = strings.TrimLeftFunc(cred, func(r rune) bool { return wide(r) && !unicode.IsLetter(r) })
	if n := strings.IndexFunc(cred, wide); n < 0 || n >= 8 {
		run, next := cred, rune(0)
		if n >= 0 {
			run = cred[:n]
			next, _ = utf8.DecodeRuneInString(cred[n:])
		}
		// OAuth2.0授权已过期 is a sentence that begins with a name
		if !unicode.IsLetter(next) && !headerVariable(run) && strings.IndexFunc(run, notLetter) >= 0 {
			return true
		}
	}
	return slices.ContainsFunc(strings.FieldsFunc(cred, wide), func(run string) bool {
		if len(run) < 8 || !notAVariable(run) || strings.Contains(run, "://") {
			return false
		}
		return len(run) >= 16 && keyValue(run) && strings.ContainsAny(run, digits) || letterDigitTurns(run) >= 3
	})
}

// letterDigitTurns is how often v goes from a letter to a digit or back:
// 8 in 8f2k9xk2m1q7, one or two in a name (OAuth2.0, SHA256withRSA).
func letterDigitTurns(v string) (n int) {
	kind := func(c byte) int {
		switch {
		case c >= '0' && c <= '9':
			return 1
		case c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z':
			return 2
		}
		return 0
	}
	for i := 1; i < len(v); i++ {
		if a, b := kind(v[i-1]), kind(v[i]); a != b && a != 0 && b != 0 {
			n++
		}
	}
	return n
}

// headerValue says the rest of an Authorization or Cookie line is a
// header's value, not prose that begins with the word ("Authorization:
// the user must sign in first"): a credential, after a scheme word or
// alone (Bearer …, Basic …), or a cookie's name=value pairs. One that
// stands for a variable (${TOKEN}, <token>, ****) is left alone.
func headerValue(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	if headerVariable(v) {
		return false
	}
	notLetter := func(r rune) bool { return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z') }
	f := strings.Fields(v)
	if len(f) == 1 || len(f) == 2 && strings.IndexFunc(f[0], notLetter) < 0 {
		if headerCredential(f[len(f)-1]) {
			return true
		}
		if len(f) == 2 || strings.IndexFunc(v, func(r rune) bool { return r >= utf8.RuneSelf }) < 0 {
			return false
		}
		// a cookie whose value is in such a script: name=张三
	}
	// a pair named in such a script is no cookie's alone, but beside one that
	// is (sessionid=…; 用户=张三) it takes nothing from it: the line is a
	// cookie's, with the session in it
	cookie := false
	for _, kv := range strings.Split(v, ";") {
		if kv = strings.TrimSpace(kv); kv == "" {
			continue
		}
		name, _, ok := strings.Cut(kv, "=")
		if !ok || name == "" || strings.IndexFunc(name, func(r rune) bool { return r <= ' ' }) >= 0 {
			return false
		}
		if strings.IndexFunc(name, func(r rune) bool { return r >= utf8.RuneSelf }) < 0 {
			cookie = true
		}
	}
	return cookie
}

// notAPlainKey turns away the upper-case name before the value at s[:a]
// when it only ends in key and holds no secret: a sort key, a cache key, a
// prompt cache key, a public key (#2946).
func notAPlainKey(s string, a, b int) bool {
	i := a
	for i > 0 && strings.IndexByte(`"' `+"\t:=", s[i-1]) >= 0 {
		i--
	}
	end := i
	for i > 0 && strings.IndexByte(alnum+"_.-", s[i-1]) >= 0 {
		i--
	}
	name := strings.ToLower(s[i:end])
	return !strings.HasSuffix(name, "sort_key") && !strings.HasSuffix(name, "cache_key") &&
		!strings.HasSuffix(name, "prompt_cache_key") && !strings.HasSuffix(name, "public_key")
}

// notPlainKeyOrCode keeps both boundaries on a name that only ends in _KEY
// or _PASS: plain keys stay as written, and so does code naming a secret.
func notPlainKeyOrCode(s string, a, b int) bool {
	return notAPlainKey(s, a, b) && notCode(s, a, b)
}

// namedSecretAt is notPlainKeyOrCode with the value-side reading the SECRET
// rules' fieldAt gained later: a const TOKEN_KEY = "access_token_v2" is
// code naming a token, and its value reads as a version, so both stay.
func namedSecretAt(s string, a, b int) bool {
	return notPlainKeyOrCode(s, a, b) && fieldAt(s, a, b)
}

func realEmail(v string) bool {
	at := strings.LastIndexByte(v, '@')
	if strings.EqualFold(v[:at], "git") {
		return false
	}
	host := strings.ToLower(v[at+1:])
	if !mailHost(v[:at], host) {
		return false
	}
	if fileHost(host) {
		// the end of a file's name: an address before its extension
		// (alice.smith@acme.com.pdf, export-rina.k@fastmail.com.png) is
		// someone's all the same; a scale or a word (@2x.jpg, @final.pdf)
		// is no domain
		if host = fileStem(host); !strings.Contains(host, ".") || fileHost(host) || !mailHost(v[:at], host) {
			return false
		}
	}
	if docFiles[host] || !mailTLD(host[strings.LastIndexByte(host, '.')+1:]) {
		return false
	}
	for _, fake := range []string{"example.com", "example.org", "example.net", "localhost", ".test", ".invalid", ".example"} {
		if host == strings.TrimPrefix(fake, ".") || strings.HasSuffix(host, fake) {
			return false
		}
	}
	return !strings.HasPrefix(host, "noreply") && !strings.Contains(v, "noreply@")
}

// mailHost is whether host, after local and an @, can be a mail domain:
// it has a dot, labels of letters, digits and hyphens (or a name's own
// script's: 例子.中国), and is not a
// linker's table; and local has no @ of its own. A disassembly's symbols
// read as addresses: system@plt, puts@got.plt, a version after one @ or
// two (memcpy@GLIBC_2.14, foo@@GLIBC_2.2.5, foo@Base). .got is a
// top-level domain, and the local model took system@got for an email, so
// a reverse engineer had to turn masking off (ch35tnut_ on X, 10-28).
func mailHost(local, host string) bool {
	if strings.HasSuffix(local, "@") || !strings.Contains(host, ".") || strings.Trim(host, ".") != host {
		return false
	}
	linker := true
	for _, l := range strings.Split(host, ".") {
		if l == "" || strings.ContainsFunc(l, func(r rune) bool { return r < 0x80 && r != '-' && !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') }) {
			return false
		}
		if !linkerWords[l] {
			linker = false
		}
	}
	return !linker
}

// linkerWords are the names of a binary's tables a symbol is reached
// through (system@plt, puts@got.plt, foo@plt.sec), no domain's labels.
var linkerWords = map[string]bool{"plt": true, "got": true, "sec": true, "iplt": true, "igot": true}

// docFiles are the files agents read by name, on a domain's ending
// (.md): "@AGENTS.md" after a word, as a prompt names one, is no address
// (ydzh on Discord: xxx@Agents.md was masked).
var docFiles = map[string]bool{
	"agents.md": true, "claude.md": true, "gemini.md": true, "readme.md": true, "skill.md": true,
	"changelog.md": true, "contributing.md": true, "license.md": true, "lessons.md": true, "todo.md": true,
	"copilot-instructions.md": true, "crush.md": true, "qwen.md": true, "iflow.md": true, "warp.md": true,
}

// localTLDs are names an organisation's own mail can end in that no
// registry has: an address there is someone's all the same.
var localTLDs = map[string]bool{"local": true, "internal": true, "lan": true, "corp": true, "home": true, "intranet": true, "localdomain": true}

// mailTLD is whether tld, an address's last label, is one mail can be
// sent to: in the public suffix list's ICANN part, or an organisation's
// own. A decorator's or a module's attribute after a name
// (x@pytest.fixture, ydzh on Discord) ends in a word no registry has.
func mailTLD(tld string) bool {
	if localTLDs[tld] {
		return true
	}
	_, icann := publicsuffix.PublicSuffix(tld)
	return icann
}

// fileExt are file name extensions that are no top-level domain, so
// what ends in one is a file's name and not an address: an image a Mac
// saved at twice its size, 261020_14-16-11@2x.jpg, went to the model as
// {{EMAIL_…}} and Pi could no longer read the file (#3029).
// Other files are named so too (intro@2x.mp4, strings@base.json), and
// none of these is a domain either (IANA's list, checked 2026-10-21).
var fileExt = map[string]bool{
	"jpg": true, "jpeg": true, "png": true, "gif": true, "webp": true, "svg": true, "heic": true, "heif": true,
	"avif": true, "bmp": true, "tif": true, "tiff": true, "ico": true, "icns": true, "pdf": true,
	"svgz": true, "apng": true, "jxl": true, "psd": true, "eps": true, "lottie": true,
	"mp4": true, "m4v": true, "webm": true, "mkv": true, "avi": true, "mp3": true, "m4a": true, "wav": true,
	"ogg": true, "flac": true, "aac": true, "ttf": true, "otf": true, "woff": true, "woff2": true, "eot": true,
	"json": true, "yaml": true, "yml": true, "toml": true, "xml": true, "txt": true, "csv": true, "tsv": true,
	"log": true, "html": true, "htm": true, "css": true, "scss": true, "less": true, "js": true, "mjs": true,
	"cjs": true, "jsx": true, "ts": true, "tsx": true, "doc": true, "docx": true, "xls": true, "xlsx": true,
	"ppt": true, "pptx": true, "gz": true, "tgz": true, "tar": true, "rar": true, "7z": true, "dmg": true,
}

// scaleExt are file extensions that are top-level domains too (.zip,
// .mov, .md, .map): a name ending in one is a file's only with a scale
// before it, icon@2x.zip, intro@1.5x.mov, while ops@files.zip is an
// address.
var scaleExt = map[string]bool{"zip": true, "mov": true, "md": true, "map": true}

var scaleRe = lazyre.New(`^[0-9]+(?:\.[0-9]+)?x$`)

// fileHost says host, what follows the @ of what looks like an address,
// is the end of a file's name: an extension no domain has (fileExt), or a
// scale and an extension that is a domain too (scaleExt).
func fileHost(host string) bool {
	dot := strings.LastIndexByte(host, '.')
	ext := host[dot+1:]
	return fileExt[ext] || dot > 0 && scaleExt[ext] && scaleRe.MatchString(host[:dot])
}

// fileStem is host with the file extensions at its end taken off
// (acme.com.tar.gz is acme.com), for a host fileHost took for a file's.
func fileStem(host string) string {
	for {
		dot := strings.LastIndexByte(host, '.')
		if dot < 0 || !fileExt[host[dot+1:]] {
			return host
		}
		host = host[:dot]
	}
}

func chineseID(v string) bool {
	w := []int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}
	sum := 0
	for i := 0; i < 17; i++ {
		sum += int(v[i]-'0') * w[i]
	}
	return strings.ToUpper(v[17:]) == string("10X98765432"[sum%11])
}

func luhn(v string) bool {
	var ds []int
	for _, r := range v {
		if r >= '0' && r <= '9' {
			ds = append(ds, int(r-'0'))
		}
	}
	if len(ds) < 15 || len(ds) > 19 {
		return false
	}
	sum := 0
	for i := range ds {
		d := ds[len(ds)-1-i]
		if i%2 == 1 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}

// ---- placeholders ---------------------------------------------------------------

var (
	mu     sync.RWMutex
	values = map[string]string{} // placeholder → value
	kinds  = map[string]bool{}   // the kinds of values, for wordTail
	// used is when each placeholder was last made or met again, by
	// clock: makeRoom lets the ones used longest ago go first
	used    = map[string]uint64{}
	clock   uint64
	keyOf   []byte
	keyPath string // guarded by mu, as keyOf is
)

// maxValues bounds what is held; past it the half used longest ago is let
// go, and a request that still has them brings them back.
const maxValues = 200_000

func key() []byte {
	mu.RLock()
	k := keyOf
	mu.RUnlock()
	if k != nil {
		return k
	}
	mu.Lock()
	defer mu.Unlock()
	if keyOf != nil {
		return keyOf
	}
	keyOf = loadKey()
	return keyOf
}

// SetKeyPath chooses where the placeholder key is kept across restarts;
// "" keeps it in memory only. The gateway's owner sets it before requests
// arrive. Once the key is loaded, both it and its path stay fixed.
func SetKeyPath(path string) {
	mu.Lock()
	defer mu.Unlock()
	if keyOf == nil {
		keyPath = path
	}
}

// loadKey is called with mu held.
func loadKey() []byte {
	if keyPath != "" {
		if b, err := os.ReadFile(keyPath); err == nil && len(b) >= 32 {
			return b[:32]
		}
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	if keyPath != "" {
		_ = os.MkdirAll(filepath.Dir(keyPath), 0o700)
		_ = os.WriteFile(keyPath, b, 0o600)
	}
	return b
}

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// tag is the placeholder v of kind goes as, made and not remembered: a
// value sent as written (Warn) is named by it in the record of what was
// found, and a preview names each value by it.
func tag(kind, v string) string {
	k := takeKeys()
	defer giveKeys(k)
	var name [8]byte
	b32.Encode(name[:], k.tag(key(), kind, v)[:5])
	for i, c := range name {
		if 'A' <= c && c <= 'Z' {
			name[i] = c + 'a' - 'A'
		}
	}
	return "{{" + kind + "_" + string(name[:]) + "}}"
}

func placeholder(kind, v string) string {
	p := tag(kind, v)
	mu.Lock()
	if _, ok := values[p]; !ok {
		makeRoom()
		// v is a cut of the string it was found in (apply), and the cut
		// holds the whole decoded string it came in: a clone is kept, so
		// a string no request still has is let go (#9996)
		v = strings.Clone(v)
		values[p] = v
		kinds[kind] = true
		addKnown(p, v)
	}
	touch(p)
	mu.Unlock()
	return p
}

// touch says p was used now; called with mu held.
func touch(p string) {
	clock++
	used[p] = clock
}

// makeRoom lets the half of values used longest ago go when they are
// full; called with mu held. What a request in flight has just masked, or
// met again, is the newest: let go at random, a value masked a moment
// before could be gone by the time its placeholder came back, and the
// answer kept the placeholder.
func makeRoom() {
	if len(values) < maxValues {
		return
	}
	ps := make([]string, 0, len(values))
	for p := range values {
		ps = append(ps, p)
	}
	sort.Slice(ps, func(i, j int) bool { return used[ps[i]] < used[ps[j]] })
	for _, p := range ps[:len(ps)/2] {
		delete(values, p)
		delete(shapes, p)
		delete(used, p)
		delete(homes, p)
	}
	if len(sources) > 0 {
		live := make(map[string]struct{}, len(values))
		for _, v := range values {
			live[v] = struct{}{}
		}
		for v := range sources {
			if _, ok := live[v]; !ok {
				delete(sources, v)
			}
		}
	}
	reindexKnown()
	reindexShapes()
}

// put is how o sends a value: as its placeholder, or as a made-up key of
// its form (Shape).
func (o Options) put() func(kind, v string) string {
	if o.Shape {
		return standIn(o.shaped)
	}
	return standIn(placeholder)
}

// ---- masking --------------------------------------------------------------------

type span struct {
	start, end int
	kind       string
	by         string  // which finder found it: one of the By constants
	score      float64 // the model's score for one it found, else 0
	// bare: a whole bare value of JSON text (inStrings), whose
	// placeholder goes in quoted
	bare bool
	// origin is the finder a known value was replayed from, so its
	// source survives the sent cache without changing the reported By.
	origin knower
	// cat is the rule pack's category id for a plugin's span, so a known
	// value keeps the switch of the pack that found it.
	cat string
}

func (f span) yours() bool {
	return f.by == ByYours || f.origin == knownByYours
}

func (f span) plugin() bool {
	return f.by == ByPlugin || f.origin == knownByPlugin || f.cat != ""
}

// Which finder found a value (Hit.By): magpie's rules, the user's own
// rules, the user's words, the local model (with the Chinese names it
// brings, which run only with it), or a value masked before (known.go).
const (
	ByRule   = "rule"
	ByYours  = "yours"
	ByWord   = "word"
	ByModel  = "model"
	ByPlugin = "plugin"
	ByKnown  = "known"
)

// What is done with a value of a kind (Options.Actions) other than
// masking it.
const (
	Warn  = "warn"  // sent as written, and recorded
	Block = "block" // masked, and the request held back
)

// Hit is one value found: its kind, the finder that found it, the
// placeholder it went as (or would have, for one sent as written), what
// was done with it ("" masked, Warn, Block) and its Hint. It never holds
// the value itself.
type Hit struct {
	Kind, By, Placeholder, Action string
	Head                          string
	Len                           int
}

// Value is the value behind placeholder p, while this run of magpie
// remembers it.
func Value(p string) (string, bool) {
	mu.RLock()
	v, ok := values[p]
	mu.RUnlock()
	if ok {
		return v, true
	}
	warnedMu.Lock()
	defer warnedMu.Unlock()
	w, ok := warned[p]
	return w.v, ok
}

// warned is what each value sent as written (Warn) was, by the placeholder
// its record names it by, for Value alone: the Masking page marks such a
// value where it stands in the request, as it marks one masked (Mahiro on
// Discord: under Warn the page couldn't show where in the text a value
// was found). Kept apart from values, so nothing that masks, puts back or
// tells placeholders apart reads it; in memory only, as values are, and
// never for a preview (#1977). Past maxWarned the half kept longest ago
// is let go.
var (
	warnedMu    sync.Mutex
	warned      = map[string]warnedValue{}
	warnedClock uint64
)

type warnedValue struct {
	v  string
	at uint64
}

const maxWarned = 20_000

func rememberWarned(p, v string) {
	warnedMu.Lock()
	defer warnedMu.Unlock()
	warnedClock++
	if w, ok := warned[p]; ok {
		w.at = warnedClock
		warned[p] = w
		return
	}
	if len(warned) >= maxWarned {
		ps := make([]string, 0, len(warned))
		for q := range warned {
			ps = append(ps, q)
		}
		sort.Slice(ps, func(i, j int) bool { return warned[ps[i]].at < warned[ps[j]].at })
		for _, q := range ps[:len(ps)/2] {
			delete(warned, q)
		}
	}
	// a clone, as placeholder keeps: v is a cut of the request's text (#9996)
	warned[p] = warnedValue{v: strings.Clone(v), at: warnedClock}
}

// Hint is as much of v as may be kept where v itself may not: its first
// character (the first few of a key's, which name its kind: sk-, ghp_)
// and how many characters it has.
func Hint(kind, v string) (head string, n int) {
	_, personal := kindCats[kind]
	return hintKind(kind, personal, v)
}

func hintKind(kind string, personal bool, v string) (head string, n int) {
	n = utf8.RuneCountInString(v)
	if n < 2 {
		return "", n
	}
	k := 1
	if !personal && kind != "TERM" && n >= 16 {
		// a key's prefix, up to where its random part starts
		k = 0
		for _, c := range v {
			if k >= 4 || !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-_", c) {
				break
			}
			k++
			if c == '-' || c == '_' {
				break
			}
		}
		k = max(k, 1)
	}
	r := []rune(v)
	return string(r[:k]), n
}

// anyCases are the patterns that find a user's word in any case, by word.
// Capped at maxAnyCases so dynamic caller input cannot grow memory without bound.
var anyCases struct {
	sync.Mutex
	m map[string]*regexp.Regexp
}

const maxAnyCases = 4096

// anyCase finds w as written but in any case (Unicode's simple folding, so
// a word whose case changes its length in bytes is still found whole).
func anyCase(w string) *regexp.Regexp {
	anyCases.Lock()
	re, ok := anyCases.m[w]
	anyCases.Unlock()
	if ok {
		return re
	}
	re = regexp.MustCompile(`(?i)` + regexp.QuoteMeta(w))
	anyCases.Lock()
	if anyCases.m == nil || len(anyCases.m) >= maxAnyCases {
		anyCases.m = make(map[string]*regexp.Regexp)
	}
	anyCases.m[w] = re
	anyCases.Unlock()
	return re
}

func isASCIIBytes(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// hasCrossScriptASCIIFold reports whether ASCII w contains 'k'/'K' (folds to
// Kelvin sign U+212A) or 's'/'S' (folds to Latin small letter long s U+017F)
// under Unicode simple case folding used by Go's RE2 (?i).
func hasCrossScriptASCIIFold(w string) bool {
	for i := 0; i < len(w); i++ {
		switch w[i] {
		case 'k', 'K', 's', 'S':
			return true
		}
	}
	return false
}

// indexFoldASCII finds the first ASCII case-insensitive match of lowerW (which
// must be pure ASCII and already lowercased, len >= 1) in s, scanning in L1-
// friendly chunks with SIMD strings.IndexByte.
func indexFoldASCII(s string, lowerW []byte) int {
	n := len(lowerW)
	if n == 0 {
		return 0
	}
	if len(s) < n {
		return -1
	}
	c0lo := lowerW[0]
	c0hi := c0lo
	if c0lo >= 'a' && c0lo <= 'z' {
		c0hi = c0lo - ('a' - 'A')
	}
	limit := len(s) - n + 1
	if c0lo == c0hi {
		for off := 0; off < limit; {
			k := strings.IndexByte(s[off:limit], c0lo)
			if k < 0 {
				return -1
			}
			pos := off + k
			if matchFoldASCIITail(s[pos+1:pos+n], lowerW[1:]) {
				return pos
			}
			off = pos + 1
		}
		return -1
	}
	const chunk = 4096
	for off := 0; off < limit; {
		end := min(off+chunk, limit)
		sub := s[off:end]
		a := strings.IndexByte(sub, c0lo)
		bLim := len(sub)
		if a >= 0 {
			bLim = a
		}
		b := strings.IndexByte(sub[:bLim], c0hi)
		hit := a
		if b >= 0 {
			hit = b
		}
		if hit < 0 {
			off = end
			continue
		}
		pos := off + hit
		if matchFoldASCIITail(s[pos+1:pos+n], lowerW[1:]) {
			return pos
		}
		off = pos + 1
	}
	return -1
}

func matchFoldASCIITail(s string, lowerTail []byte) bool {
	for i, want := range lowerTail {
		c := s[i]
		if c == want {
			continue
		}
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != want {
			return false
		}
	}
	return true
}

// wordRune says r is a letter, a digit or _ of a script that puts spaces
// between words. Chinese and Japanese don't, so a word of theirs is found
// inside their text, and a Latin word right beside a Chinese letter
// ("用ABC做") is still whole.
func wordRune(r rune) bool {
	if r == '_' {
		return true
	}
	if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
		return false
	}
	return !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
}

// wholeWord says s[a:b], a word the user asked to mask, is a word of its
// own in s: where its first or last letter is a wordRune, the letter
// beside it in s isn't one. A number is one with its decimals, so a digit
// at its edge also has no "." and digit beside it: 123456 is not whole in
// 0.123456 or 123456.78, while "v1." ends a sentence.
func wholeWord(s string, a, b int) bool {
	first, _ := utf8.DecodeRuneInString(s[a:b])
	last, _ := utf8.DecodeLastRuneInString(s[a:b])
	if wordRune(first) && a > 0 {
		r, n := utf8.DecodeLastRuneInString(s[:a])
		if wordRune(r) && !afterEscape(s, a) {
			return false
		}
		if unicode.IsDigit(first) && r == '.' {
			if p, _ := utf8.DecodeLastRuneInString(s[:a-n]); unicode.IsDigit(p) {
				return false
			}
		}
	}
	if wordRune(last) && b < len(s) {
		r, n := utf8.DecodeRuneInString(s[b:])
		if wordRune(r) {
			return false
		}
		if unicode.IsDigit(last) && r == '.' {
			if f, _ := utf8.DecodeRuneInString(s[b+n:]); unicode.IsDigit(f) {
				return false
			}
		}
	}
	return true
}

// Mask swaps what o covers in s for placeholders, and says how many.
func Mask(s string, o Options) (string, int) {
	o.sent = true
	o.keys = takeKeys()
	defer giveKeys(o.keys)
	return mask(s, withModel(o, []string{s}), o.put(), false)
}

// Preview is Mask with nothing remembered: each value goes as the
// placeholder, or with Options.Shape the made-up key, it would have (a
// user name its made-up name, an IP address its public-ip- name), which
// isn't kept for Restore or as a value seen before (known.go).
func Preview(s string, o Options) string {
	out, _ := mask(s, withModel(o, []string{s}), o.previewPut(), false)
	return out
}

// PreviewEach is Preview of each of ts, the model asked about them all at
// once. seen is told of what is found in each.
func PreviewEach(ts []string, o Options, seen func(i int, h Hit)) []string {
	o = withModel(o, ts)
	put := o.previewPut()
	out := make([]string, len(ts))
	for i, t := range ts {
		o.Seen = func(h Hit) { seen(i, h) }
		out[i], _ = mask(t, o, put, false)
	}
	return out
}

// previewPut names a value as Preview does.
func (o Options) previewPut() func(kind, v string) string {
	put := tag
	if o.Shape {
		put = func(kind, v string) string {
			name, k := splitName(v)
			if f, ok := o.shapeOf(kind, k); ok {
				return name + f
			}
			return tag(kind, v)
		}
	}
	tagOrShape := put
	put = func(kind, v string) string {
		if kind == "USERNAME" {
			return standInOf(v) // a user name's made-up name (shape.go)
		}
		if kind == "IP" {
			if at, _, ok := ipStandIns(v); ok {
				return at(0) // an address's public-ip- name (shape.go)
			}
		}
		return tagOrShape(kind, v)
	}
	return put
}

// mask swaps what o covers in s for what put makes of each value.
//
// escaped says s holds JSON text of its own (asJSON: a tool call's
// arguments), which the vendor reads after one more unescaping. There the
// finders read s as the vendor does (unescapedView): the \n before
// @mcp.tool is a newline, not an n that starts an address, and the \n
// before jo@quill.dev is no letter of it either. No value starts or ends
// inside an escape (outsideEscapes), and what is kept to put back is the
// value as it reads unescaped, so Restore, which escapes it again in
// arguments, gives the agent what it wrote. Read as plain text, the n of
// a \n went as the first letter of n@mcp.tool, the backslash was left
// before the placeholder (\{{EMAIL_…}}), the arguments were JSON no
// longer, and Ollama Cloud turned away every turn that replayed the call
// with 400 "invalid tool call arguments" (#3022).
func mask(raw string, o Options, put func(kind, v string) string, escaped bool) (string, int) {
	if len(raw) < 3 {
		return raw, 0
	}
	s := raw // what the finders read: as long as raw, a place in one is the same in the other
	if escaped {
		s = unescapedView(raw)
		put = unescapedPut(put)
	}
	var found []span
	sASCIIChecked, sASCII := false, false
	for _, w := range o.Words {
		if w = strings.TrimSpace(w); len(w) < 2 {
			continue
		}
		// a date is matched as that date, however it is written (dateword.go)
		if spans, ok := dateSpans(s, w); ok {
			found = append(found, spans...)
			continue
		}
		// next finds w at or after i; one inside a longer word, where the
		// user asked for whole words, is passed over a letter at a time, so
		// "XABC ABC" still finds the second
		var lowerStack [64]byte
		var lowerW []byte
		var anyRe *regexp.Regexp
		useASCIIFold := false
		if o.WordsAnyCase {
			if isASCIIBytes(w) {
				if !hasCrossScriptASCIIFold(w) {
					useASCIIFold = true
				} else {
					if !sASCIIChecked {
						sASCIIChecked, sASCII = true, isASCIIBytes(s)
					}
					useASCIIFold = sASCII
				}
			}
			if useASCIIFold {
				if len(w) <= len(lowerStack) {
					lowerW = lowerStack[:len(w)]
				} else {
					lowerW = make([]byte, len(w))
				}
				for k := 0; k < len(w); k++ {
					c := w[k]
					if c >= 'A' && c <= 'Z' {
						c += 'a' - 'A'
					}
					lowerW[k] = c
				}
			} else {
				anyRe = anyCase(w)
			}
		}
		for i := 0; i <= len(s); {
			a, b := -1, -1
			switch {
			case useASCIIFold:
				if j := indexFoldASCII(s[i:], lowerW); j >= 0 {
					a, b = i+j, i+j+len(lowerW)
				}
			case anyRe != nil:
				if m := anyRe.FindStringIndex(s[i:]); m != nil {
					a, b = i+m[0], i+m[1]
				}
			default:
				if j := strings.Index(s[i:], w); j >= 0 {
					a, b = i+j, i+j+len(w)
				}
			}
			if a < 0 {
				break
			}
			if o.WordsWhole && !wholeWord(s, a, b) {
				_, n := utf8.DecodeRuneInString(s[a:])
				i = a + max(n, 1)
				continue
			}
			found = append(found, span{a, b, "TERM", ByWord, 0, false, knownByUnknown, ""})
			i = max(b, a+1)
		}
	}
	found = append(found, ruleSpans(s, o)...)
	found = fieldKeySpans(s, found, o)
	if o.usccField && usccOK(s) {
		found = append(found, span{0, len(s), "USCC", ByRule, 0, false, knownByUnknown, ""})
	}
	// after the rules', so where a rule finds the same value it keeps the
	// kind it has always had
	if o.sent {
		// the model was asked about raw
		now := append(modelSpans(raw, o), pluginSpans(raw, o)...)
		if len(now) > 0 {
			o.touch()
		}
		kept := sentSpans(sentModel, raw, o, func() []span { return now })
		learnLate(raw, now, kept, o, escaped)
		found = append(found, kept...)
		found = append(found, sentSpans(sentKnown, s, o, func() []span { return knownSpans(s, o) })...)
	} else {
		found = append(found, modelSpans(raw, o)...) // the model was asked about raw
		found = append(found, pluginSpans(raw, o)...)
		found = append(found, knownSpans(s, o)...)
	}
	if len(found) > 0 {
		o.touch()
	}
	if escaped {
		found = inStrings(raw, outsideEscapes(raw, found))
	}
	// a document's or a collaboration page's link is an address, not a
	// secret (doclink.go), after the other finders so that a value known
	// from elsewhere is no placeholder in a link of it either
	found = notSecrets(s, found)
	found = quotedSpans(raw, found, o, escaped)
	if o.sent {
		noteScores(raw, found) // what is masked for a vendor, not a preview
	}
	return apply(raw, found, put, o)
}

// notSecrets is found without the ids, numbers, links and code that only
// look like a value.
func notSecrets(s string, found []span) []span {
	return noAnchors(s, noCharClasses(s, noDocLinks(s, noNumbers(s, noIDs(s, found)))))
}

// ruleSpans are what the rules, magpie's and the user's own, find in s,
// the text the finders read.
func ruleSpans(s string, o Options) []span {
	return memoRules(s, o, func() []span {
		ruleRuns.Add(1)
		var found []span
		all := rules
		if o.Secrets && len(o.Rules) > 0 {
			// the user's first: where one of theirs and one of magpie's find
			// the same value, it goes by the name they gave it
			all = append(customRules(o.Rules), rules...)
		}
		var words textWords
		words.read(s)
		// split are matches a rule took apart into values of their own
		// (rkato@box17 as a user and a host): what another rule found from
		// the same place in them, an email, goes
		var split []span
		own := len(all) - len(rules)
		for i := range all {
			r := &all[i]
			if !o.covers(r.cat) {
				continue
			}
			var asked *wordList
			if i >= own {
				asked = words.book.rules[i-own]
			}
			if len(r.markers) > 0 && !words.anyIn(asked, r.markers, false) {
				continue
			}
			if r.may != nil && !r.may(s) {
				continue
			}
			if len(r.fold) > 0 && !words.anyIn(asked, r.fold, true) {
				continue
			}
			if len(r.fold) > 0 && r.ahead > 0 {
				// matches looks for each of them again: for those it has only
				few := *r
				few.fold = words.ofFold(r.fold)
				r = &few
				words.lowered()
			}
			for _, m := range r.matches(s, words.lower) {
				if len(r.groups) > 0 {
					took := false
					for g, kind := range r.groups {
						if a, b := m[2*g+2], m[2*g+3]; a >= 0 && r.takes(s, a, b, r.groupOK[g]) {
							found = append(found, span{a, b, kind, r.by(), 0, false, knownByUnknown, ""})
							took = true
						}
					}
					if took {
						split = append(split, span{m[2], m[1], "", "", 0, false, knownByUnknown, ""})
					}
					continue
				}
				if a, b, ok := r.value(s, m); ok {
					found = append(found, span{a, b, r.kind, r.by(), 0, false, knownByUnknown, ""})
				}
			}
		}
		if o.Secrets {
			found = append(found, vendorKeySpans(s)...) // vendorkeys.go
			found = append(found, keyFormSpans(s)...)   // keyforms.go
			found = append(found, proxyLinkSpans(s)...) // proxylinks.go
			if words.anyFold(nodeNames) {
				found = append(found, nodeIDSpans(s)...) // the same
			}
			if words.any(harNames()) {
				found = append(found, harSpans(s)...) // har.go
			}
			found = append(found, markedSpans(s, &words)...)     // marked.go
			found = append(found, boldSpans(s, &words)...)       // boldlabel.go
			found = append(found, anchoredSpans(s)...)           // yamlanchor.go
			found = append(found, codeSpans(s)...)               // mdvalue.go
			found = append(found, codeValueSpans(s, &words)...)  // codevalue.go
			found = append(found, cellSpans(s)...)               // mdvalue.go
			found = append(found, apartSpans(s, words.apart)...) // apartvalue.go
		}
		if words.anyFold(saidWords()) {
			found = append(found, boldPersonal(s, &words, o)...) // boldperson.go
		}
		for _, sp := range split {
			found = slices.DeleteFunc(found, func(f span) bool {
				return f.kind == "EMAIL" && f.start == sp.start && f.end <= sp.end
			})
		}
		return found
	})
}

// value is where the value is in m, a match of r in s, and whether r takes it.
func (r rule) value(s string, m []int) (a, b int, ok bool) {
	a, b = m[0], m[1]
	for g := 1; 2*g+1 < len(m); g++ {
		if m[2*g] >= 0 {
			a, b = m[2*g], m[2*g+1]
			break
		}
		if !r.anyGroup {
			break
		}
	}
	is := r.ok
	if r.fix != nil {
		if a, b, ok = r.fix(s, a, b); !ok {
			return a, b, false
		}
		is = nil
	}
	return a, b, r.takes(s, a, b, is)
}

// learnLate makes known what the model finds in raw now that it didn't
// the first time raw was sent on o.Route (now, beside kept): raw goes as
// it went, but a value in it the model has read since is masked in new
// text, as it would be had raw been masked with it (known.go). Nothing
// is told (o.Seen): it isn't masked here.
func learnLate(raw string, now, kept []span, o Options, escaped bool) {
	if len(now) == 0 {
		return
	}
	// looked up, not looked for: a table of 100,000 names has that many of
	// each
	type place struct {
		start, end int
		kind       string
	}
	had := make(map[place]bool, len(kept))
	for _, k := range kept {
		had[place{k.start, k.end, k.kind}] = true
	}
	var late []span
	for _, f := range now {
		if !had[place{f.start, f.end, f.kind}] {
			late = append(late, f)
		}
	}
	if len(late) == 0 {
		return
	}
	if escaped {
		late = outsideEscapes(raw, late)
	}
	noteScores(raw, late)
	o.Seen = nil
	put := o.put()
	if escaped {
		put = unescapedPut(put)
	}
	apply(raw, late, put, o)
}

// unescapedView is s, JSON text, as long as s and read as the vendor reads
// it once unescaped, as far as the finders tell: an escape that stands for
// a newline, a tab or another control character has its letter read as
// one (\n as \ and a newline), and a \u escape's u and digits as line
// breaks, so neither starts or ends a word. A backslash, a quote and a
// slash escaped stay as written: the rules read \" as a quote and C:\\Users
// as a Windows path.
func unescapedView(s string) string {
	if strings.IndexByte(s, '\\') < 0 {
		return s
	}
	b := []byte(s)
	for i := 0; i+1 < len(b); i++ {
		if b[i] != '\\' {
			continue
		}
		i++
		switch b[i] {
		case 'n', 'b', 'f':
			b[i] = '\n'
		case 'r':
			b[i] = '\r'
		case 't':
			b[i] = '\t'
		case 'u':
			for j := i; j < i+5 && j < len(b); j++ {
				b[j] = '\n'
			}
			i += 4
		}
	}
	return string(b)
}

// unescapedPut is put given each value unescaped, as the vendor and the
// agent read it: a private key's \n are newlines. A value that isn't a
// JSON string's text goes as it is.
func unescapedPut(put func(kind, v string) string) func(kind, v string) string {
	return func(kind, v string) string {
		if strings.IndexByte(v, '\\') >= 0 {
			var u string
			if json.Unmarshal([]byte(`"`+v+`"`), &u) == nil {
				v = u
			}
		}
		return put(kind, v)
	}
}

// outsideEscapes is found with no value starting or ending inside one of
// the escapes of s, JSON text: after an escape's backslash, as the n of
// \n, or among a \u00e9's digits. Masked there, it would leave a
// backslash before the placeholder or cut one off from its letter, and s
// would be JSON no longer (#3022). A value is cut back to the escapes'
// edges instead, so what it holds is still masked: the zoe@quill.dev of a
// model's "nzoe@quill.dev" read in \nzoe@quill.dev, a user's rule that
// reads up to the backslash of \". One left with nothing goes. Every
// finder's values go through here: the rules', the user's words, the
// model's and those known before.
// escapeAt reports whether pos (0 <= pos <= len(s)) falls strictly inside a
// JSON escape sequence (start < pos < end) of length 2 (\x) or 6 (\uXXXX,
// clamped to len(s)). Because no escape exceeds 6 bytes, a gap of 5 consecutive
// non-backslash bytes guarantees a fresh scan boundary, making the lookup O(1)
// in normal text. ok=false when the backward chain exceeds maxBack bytes, in
// which case the caller falls back to a linear single pass.
func escapeAt(s string, pos int) (from, to int, inside, ok bool) {
	if pos <= 0 {
		return 0, 0, false, true
	}
	lo := max(0, pos-5)
	if strings.LastIndexByte(s[lo:pos], '\\') < 0 {
		return 0, 0, false, true
	}
	const maxBack = 1024
	cur := lo
	for cur > 0 {
		if pos-cur > maxBack {
			return 0, 0, false, false
		}
		w := max(0, cur-5)
		k := strings.LastIndexByte(s[w:cur], '\\')
		if k < 0 {
			break
		}
		cur = w + k
	}
	for i := cur; i < pos; {
		k := strings.IndexByte(s[i:pos], '\\')
		if k < 0 {
			return 0, 0, false, true
		}
		i += k
		n := 2
		if i+1 < len(s) && s[i+1] == 'u' {
			n = 6
		}
		end := min(i+n, len(s))
		if pos < end {
			return i, end, true, true
		}
		i = end
	}
	return 0, 0, false, true
}

func outsideEscapesLinear(s string, found []span) []span {
	type endPt struct {
		pos   int
		idx   int
		isEnd bool
	}
	var stack [64]endPt
	var pts []endPt
	if len(found)*2 <= len(stack) {
		pts = stack[:0]
	} else {
		pts = make([]endPt, 0, len(found)*2)
	}
	maxPos := 0
	for i, f := range found {
		pts = append(pts, endPt{f.start, i, false}, endPt{f.end, i, true})
		maxPos = max(maxPos, f.start, f.end)
	}
	slices.SortFunc(pts, func(a, b endPt) int { return a.pos - b.pos })
	p := 0
	for i := 0; i < maxPos && p < len(pts); {
		k := strings.IndexByte(s[i:maxPos], '\\')
		if k < 0 {
			break
		}
		i += k
		n := 2
		if i+1 < len(s) && s[i+1] == 'u' {
			n = 6
		}
		end := min(i+n, len(s))
		for p < len(pts) && pts[p].pos <= i {
			p++
		}
		for p < len(pts) && pts[p].pos < end {
			if pts[p].isEnd {
				found[pts[p].idx].end = i
			} else {
				found[pts[p].idx].start = end
			}
			p++
		}
		i = end
	}
	out := found[:0]
	for _, f := range found {
		if f.start < f.end {
			out = append(out, f)
		}
	}
	return out
}

func outsideEscapes(s string, found []span) []span {
	if len(found) == 0 {
		return found
	}
	out := found[:0]
	for i := range found {
		f := found[i]
		_, to, inS, okS := escapeAt(s, f.start)
		if !okS {
			return append(out, outsideEscapesLinear(s, found[i:])...)
		}
		from, _, inE, okE := escapeAt(s, f.end)
		if !okE {
			return append(out, outsideEscapesLinear(s, found[i:])...)
		}
		if inS {
			f.start = to
		}
		if inE {
			f.end = from
		}
		if f.start < f.end || (!inS && !inE && strings.IndexByte(s, '\\') < 0) {
			out = append(out, f)
		}
	}
	return out
}

// inStrings is found, for s JSON text (a tool call's arguments), with
// each value inside the one string it starts in: cut at that string's
// closing quote, or started at the first string inside it. A value that
// is a whole bare value (a number under "password":) is kept, and its
// placeholder goes in quoted (span.bare); one in nothing else, across a
// key's quotes, a colon or a brace, goes. Masked over the quote, the
// arguments were JSON no longer: the local model reads a password's ! and
// the "} after it as one token, and {"cmd":"export DB_PASSWORD=Hunt3r!"}
// went as {"cmd":"export DB_PASSWORD={{SECRET_…}}}; a user's rule
// tok-\S+ took the "} too. The vendor turned away every turn that
// replayed the call, and Codex reconnected over and over
// (xiaojiang091499 on X). Every finder's values go through here, as
// through outsideEscapes. Text that isn't JSON is left as it is.
func inStrings(s string, found []span) []span {
	if len(found) == 0 || !json.Valid(unsafe.Slice(unsafe.StringData(s), len(s))) {
		return found
	}
	n := len(found)
	var orderStack [32]int
	var order []int
	if n <= len(orderStack) {
		order = orderStack[:n]
	} else {
		order = make([]int, n)
	}
	for i := range n {
		order[i] = i
	}
	// Insertion sort keeps small span lists allocation-free; slices.SortFunc
	// handles larger slices in O(n log n).
	if n <= 32 {
		for i := 1; i < n; i++ {
			v := order[i]
			sv := found[v].start
			j := i - 1
			for j >= 0 && found[order[j]].start > sv {
				order[j+1] = order[j]
				j--
			}
			order[j+1] = v
		}
	} else {
		slices.SortFunc(order, func(a, b int) int { return found[a].start - found[b].start })
	}
	var keepMask uint64
	var keepSlice []bool
	if n > 64 {
		keepSlice = make([]bool, n)
	}
	setKeep := func(idx int) {
		if n <= 64 {
			keepMask |= 1 << uint(idx)
		} else {
			keepSlice[idx] = true
		}
	}
	isKept := func(idx int) bool {
		if n <= 64 {
			return keepMask&(1<<uint(idx)) != 0
		}
		return keepSlice[idx]
	}
	// Sweep non-empty string literal interiors [strA, strB) using SIMD
	// strings.IndexByte, advancing only as far as needed by sorted starts.
	scanPos := 0
	strA, strB := 0, 0
	hasStr := false
	nextStr := func() bool {
		for scanPos < len(s) {
			k := strings.IndexByte(s[scanPos:], '"')
			if k < 0 {
				scanPos = len(s)
				return false
			}
			open := scanPos + k
			j := open + 1
			for j < len(s) {
				q := strings.IndexByte(s[j:], '"')
				if q < 0 {
					scanPos = len(s)
					return false
				}
				closeQ := j + q
				bs := 0
				for p := closeQ - 1; p > open && s[p] == '\\'; p-- {
					bs++
				}
				if bs%2 == 0 {
					scanPos = closeQ + 1
					if closeQ > open+1 {
						strA, strB = open+1, closeQ
						return true
					}
					break
				}
				j = closeQ + 1
			}
		}
		return false
	}
	for _, idx := range order {
		f := found[idx]
		for !hasStr || strB <= f.start {
			if !nextStr() {
				hasStr = false
				break
			}
			hasStr = true
		}
		if hasStr && strA < f.end {
			found[idx].start = max(f.start, strA)
			found[idx].end = min(f.end, strB)
			setKeep(idx)
		} else if bareValue(s, f.start, f.end) {
			found[idx].bare = true
			setKeep(idx)
		}
	}
	out := found[:0]
	for i := range n {
		if isKept(i) {
			out = append(out, found[i])
		}
	}
	return out
}

// bareValue says s[a:b], JSON text outside its strings, is all of one
// bare value: an object's (after :) or an array's (after [ or ,), with
// the , } or ] that ends it after it.
func bareValue(s string, a, b int) bool {
	if a >= b || strings.ContainsAny(s[a:b], " \t\r\n{}[]\",:") {
		return false
	}
	i := a - 1
	for i >= 0 && isSpace(s[i]) {
		i--
	}
	k := b
	for k < len(s) && isSpace(s[k]) {
		k++
	}
	return i >= 0 && strings.IndexByte(":[,", s[i]) >= 0 && (k == len(s) || strings.IndexByte(",}]", s[k]) >= 0)
}

// noCharClasses are found without a regexp's character class
// (charClassValue), whichever finder took it: the rules after a secret's
// name, the local model, or a value known from another text. What the
// user chose (their words, their rules) and a rule pack's finds stay
// theirs.
func noCharClasses(s string, found []span) []span {
	return slices.DeleteFunc(found, func(f span) bool {
		return f.by != ByWord && !f.yours() && !f.plugin() && charClassValue(s[f.start:f.end])
	})
}

// noNumbers is found without what is a piece of a decimal number of s:
// digits right after the point of 5.13800138000, or right before the
// point of 13800138000.5. A number is judged whole, and the fraction of
// a height, a price or a coordinate is not a phone or a card number
// because its digits happen to check (willz on Discord). Nor is a number
// that stands bare as a JSON value: "timestamp": 17929036837 in a session
// file is a count or a time, and a phone, a card or an ID number in JSON
// is a string (id.null on Discord), or has a field that says so
// (namedNumber). Only personal data's kinds, whoever
// found them (a rule, the model, a value known before): a secret is
// masked wherever it is, and what the user chose (their words, their
// rules) stays theirs.
func noNumbers(s string, found []span) []span {
	var in numberArray
	return slices.DeleteFunc(found, func(f span) bool {
		_, personal := kindCats[f.kind]
		return personal && f.by != ByWord && !f.yours() && !f.plugin() && (inDecimal(s, f.start, f.end) || in.unnamed(s, f.start, f.end, f.kind))
	})
}

// numberArray is where the last element asked about was, and its array's [ or
// -1: an array of 40,000 numbers is gone back over once, not once for each of
// them, which took 14 seconds.
type numberArray struct{ at, open int }

// opens is the [ of the array of numbers that s[i], a [ or a , is in, or -1.
func (n *numberArray) opens(s string, i int) int {
	open := -1
	for j := i; j >= 0; j-- {
		if s[j] == '[' {
			open = j
			break
		}
		if j > 0 && j == n.at {
			open = n.open
			break
		}
		if strings.IndexByte(digits+",.-+eE \t\r\n", s[j]) < 0 {
			break
		}
	}
	n.at, n.open = i, open
	return open
}

// unnamed says s[a:b] is a JSON number whose field doesn't call it a kind.
func (n *numberArray) unnamed(s string, a, b int, kind string) bool {
	i, ok := n.jsonNumber(s, a, b)
	return ok && !namedNumber(s, i, kind)
}

// jsonNumber says s[a:b] is all of a bare JSON number, by where it sits:
// digits only, an object's value ("key": …) or an element of an array of
// numbers ([…, …]), and nothing after it but the , } or ] that ends a
// value. "phone": "13800138000" is a string, and phone:13800138000 and
// "call 13800138000, thanks" are text, so each is still masked. at is the :
// before it, or its array's [.
func (n *numberArray) jsonNumber(s string, a, b int) (at int, ok bool) {
	if a >= b || strings.Trim(s[a:b], digits) != "" {
		return 0, false
	}
	space := func(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }
	k := b
	for k < len(s) && space(s[k]) {
		k++
	}
	if k < len(s) && strings.IndexByte(",}]", s[k]) < 0 {
		return 0, false
	}
	i := a - 1
	for i >= 0 && space(s[i]) {
		i--
	}
	if i < 0 {
		return 0, false
	}
	switch s[i] {
	case ':':
		at = i
		for i--; i >= 0 && space(s[i]); i-- {
		}
		return at, i >= 0 && s[i] == '"'
	case '[', ',':
		at = n.opens(s, i)
		return at, at >= 0
	}
	return 0, false
}

// namedNumber says the JSON number whose field's : or whose array's [ is at
// s[i] is of kind by that field's name: "phone": 13800138000, "mobiles":
// [13800138000], as a table exported with its phones as numbers has them.
func namedNumber(s string, i int, kind string) bool {
	name := strings.TrimRight(s[max(0, i-80):i], ": \t\r\n")
	if rest, quoted := strings.CutSuffix(name, `"`); quoted {
		name = rest[strings.LastIndexByte(rest, '"')+1:]
	} else {
		name = name[nameStart(name, len(name)):]
	}
	name = strings.ReplaceAll(name, " ", "_")
	words := nameWords(name)
	if len(words) > 0 && slices.Contains([]string{"id", "ids", "count", "size", "total", "index", "at", "time", "ts", "timestamp", "version"}, words[len(words)-1]) {
		return false // contact_id, sms_count, phone_verified_at
	}
	switch kind {
	case "PHONE":
		return phoneName(name)
	case "ID_CARD", "BANK_CARD":
		return cardName(name)
	}
	return kind == "SSN" || kind == "PASSPORT" // found by their names alone
}

// inDecimal says s[a:b] starts with a digit that is a decimal's fraction
// (a digit and a point before it) or ends with a digit that is its whole
// part (a point and a digit after it).
func inDecimal(s string, a, b int) bool {
	isDigit := func(i int) bool { return i >= 0 && i < len(s) && s[i] >= '0' && s[i] <= '9' }
	return isDigit(a) && a >= 2 && s[a-1] == '.' && isDigit(a-2) ||
		isDigit(b-1) && b+1 < len(s) && s[b] == '.' && isDigit(b+1)
}

// by is the finder r is, for Hit.By.
func (r rule) by() string {
	if r.yours {
		return ByYours
	}
	return ByRule
}

// matches are r's matches in s, lower being lowerASCII(s), as
// FindAllStringSubmatchIndex has them: in all of s, or, for a rule with
// ahead set, only around its fold markers.
func (r rule) matches(s, lower string) [][]int {
	if r.ahead == 0 {
		return r.findAll(s)
	}
	type window struct {
		a, b int
		on   bool // whether a match can start in it
	}
	var wins []window
	for _, f := range r.fold {
		for i := 0; ; {
			j := strings.Index(lower[i:], f)
			if j < 0 {
				break
			}
			at := i + j
			i = at + len(f)
			if r.near != nil && !r.near(s, at) {
				continue
			}
			// from the line's start, or from where a word starts no further
			// back than back: what the pattern takes for the text's start is
			// where a line or a word starts in s too. The line's start is
			// looked for no further back than that: a text of one long
			// line, as a request body is, isn't read back to its start for
			// each marker.
			start := max(0, at-r.back)
			if nl := strings.LastIndexByte(s[start:at], '\n'); nl >= 0 {
				start += nl + 1
			} else if start > 0 && r.near == nil {
				for start < at && (strings.IndexByte(alnum+"_.-", s[start-1]) >= 0 || s[start]&0xc0 == 0x80) {
					start++
				}
				if start == at && strings.IndexByte(alnum+"_", s[at-1]) >= 0 {
					if r.starts != nil && r.starts(s, 0, at, i) {
						wins = append(wins, window{at, at, true}) // read in the window of one before it
					}
					continue // inside a longer word
				}
			} else {
				// the name near has seen can end a longer word:
				// spring.datasource.reporting.password：
				for s[start]&0xc0 == 0x80 {
					start++
				}
			}
			wins = append(wins, window{start, min(len(s), i+r.ahead), r.starts == nil || r.starts(s, start, at, i)})
		}
	}
	sort.Slice(wins, func(i, j int) bool { return wins[i].a < wins[j].a })
	var out [][]int
	for k := 0; k < len(wins); k++ {
		w := wins[k]
		for k+1 < len(wins) && wins[k+1].a <= w.b {
			k++
			w.b = max(w.b, wins[k].b)
			w.on = w.on || wins[k].on
		}
		if !w.on {
			continue
		}
		for _, m := range r.findAll(s[w.a:w.b]) {
			for x := range m {
				if m[x] >= 0 {
					m[x] += w.a
				}
			}
			out = append(out, m)
		}
	}
	return out
}

// namedBefore says a name of a secret in English can end right before the 为,
// 是 or ： at s[at], as few of a Chinese text's do.
func namedBefore(s string, at int) bool {
	head := strings.TrimRight(s[max(0, at-64):at], " \t")
	for _, c := range cjkCopulas {
		if t, ok := strings.CutSuffix(head, c); ok { // 密钥为：
			head = strings.TrimRight(t, " \t")
			break
		}
	}
	if t := strings.TrimRight(head, `"'`); len(head)-len(t) == 1 {
		head = strings.TrimSuffix(t, `\`)
	}
	return head != "" && head[len(head)-1] < 0x80 && (endsInLabel(head) || endsInPin(head))
}

// endsInPin says s ends in pin, pincode or pin code.
func endsInPin(s string) bool {
	if n := len(s) - len("code"); n > 0 && strings.EqualFold(s[n:], "code") {
		s = strings.TrimSuffix(s[:n], " ")
	}
	return len(s) >= 3 && strings.EqualFold(s[len(s)-3:], "pin")
}

// findAll are r's matches in s: each of them, or, for a rule that reads
// a field's value after its name (field), none whose value is the next
// field (fieldMatches).
func (r rule) findAll(s string) [][]int {
	if r.spots == nil {
		return r.findIn(s)
	}
	var out [][]int
	for a, b := r.spots(s, 0); a >= 0; a, b = r.spots(s, b) {
		for _, m := range r.findIn(s[a:b]) {
			for x := range m {
				if m[x] >= 0 {
					m[x] += a
				}
			}
			out = append(out, m)
		}
	}
	return out
}

// findIn are the pattern's matches in s, run over all of it.
func (r rule) findIn(s string) [][]int {
	if r.field {
		return fieldMatches(r.re.Regexp(), s)
	}
	return r.re.FindAllStringSubmatchIndex(s, -1)
}

// can says s may have a match of the pattern in it.
func (r rule) can(s string) bool {
	if r.spots != nil {
		a, _ := r.spots(s, 0)
		return a >= 0
	}
	return r.may == nil || r.may(s)
}

// lowerASCII is s with its ASCII letters in lower case, as long as s, so a
// place in one is the same place in the other (a byte of a character
// outside ASCII is never an ASCII letter). It is s itself, not a copy,
// where s has no capital.
func lowerASCII(s string) string {
	from := unsafe.Slice(unsafe.StringData(s), len(s))
	i := 0
	for i+8 <= len(from) && capitals(binary.LittleEndian.Uint64(from[i:])) == 0 {
		i += 8
	}
	for i < len(s) && !('A' <= s[i] && s[i] <= 'Z') {
		i++
	}
	if i == len(s) {
		return s
	}
	b := []byte(s)
	for ; i+8 <= len(b); i += 8 {
		w := binary.LittleEndian.Uint64(b[i:])
		binary.LittleEndian.PutUint64(b[i:], w|capitals(w)>>2) // the 0x20 of each
	}
	for ; i < len(b); i++ {
		if c := b[i]; 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return unsafe.String(unsafe.SliceData(b), len(b)) // nothing writes to b any more
}

// capitals has the high bit of each of w's eight bytes that is a capital A to Z.
func capitals(w uint64) uint64 {
	const each = 0x0101010101010101
	low := w & (0x7f * each)
	return (low + (0x80-'A')*each) &^ (low + (0x80-'Z'-1)*each) &^ w & (0x80 * each)
}

// takes says s[a:b] is a value r masks: nothing it may not touch beside
// it, and its checks pass.
func (r rule) takes(s string, a, b int, ok func(string) bool) bool {
	if b <= a {
		return false
	}
	if r.bound != "" && (boundBefore(s, a, r.bound) || boundAfter(s, b, r.bound)) {
		return false
	}
	if ok != nil && !ok(s[a:b]) {
		return false
	}
	return r.at == nil || r.at(s, a, b)
}

// apply swaps each of found in s for what put makes of its value, the
// first and longest where they overlap, nothing inside a placeholder. A
// value o allows is left as it is, and one of a kind o warns of is left
// and told. A warned value does not hide a mask or a block inside it:
// it is left and told, and the inner value is masked too (#9232).
// o.Seen, where set, is told of each.
//
// Where one of two overlapping values is the user's own (a rule or a
// word of theirs), what the other has past it is masked still, as a
// value of its own (pastUsers): the user's rule adds to what is masked
// and never stops magpie's from masking.
//
// The user's Masked words win over Never mask: a value on both lists is
// masked, and so is a word inside a value Never mask lets go, since of
// two things the user asked for the one that keeps the value from the
// vendor is the safe one. Never mask wins over everything else, the
// user's own rules too: a value it names is the exception to them. It
// holds from the next text on: a text sent masked on o.Route before
// keeps its value masked, so a vendor's cache of it still matches
// (allowkept.go).
func apply(s string, found []span, put func(kind, v string) string, o Options) (string, int) {
	if len(found) == 0 {
		return s, 0
	}
	// nothing inside a placeholder already there, or a made-up key
	found = outsideShapes(s, found)
	if strings.Contains(s, "{{") {
		for _, p := range placeholderRe.FindAllStringIndex(s, -1) {
			found = slices.DeleteFunc(found, func(f span) bool { return f.start < p[1] && f.end > p[0] })
		}
		if len(found) == 0 {
			return s, 0
		}
	}
	// the first to start, and of those the longest, wins where they overlap;
	// of two the same, the rule found first, so a value's placeholder is the
	// same every time (an API key in API_KEY=… is an API_KEY, not a SECRET)
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].start != found[j].start {
			return found[i].start < found[j].start
		}
		return found[i].end > found[j].end
	})
	var b strings.Builder
	last, next, n := 0, 0, 0 // next: where the next value may start
	kept := 0                // the end of a value let go; only a word is masked before it
	// the end of a value a Never mask pattern let go: a key inside it,
	// which no pattern lets go, is masked still (keyInPattern)
	keptWild := 0
	// a text sent on a route keeps what was masked in it before, Never
	// mask added since or not (allowkept.go): its hash, once one is needed
	remember := o.sent && o.Route != ""
	var text uint64
	textOf := func() uint64 {
		if text == 0 {
			text = keptText(o.Route, s) | 1
		}
		return text
	}
	nextBy := "" // the finder of the value that ends at next
	warnEnd := 0 // the end of the value warned of before
	warnBy := "" // the finder of that value
	for _, f := range found {
		act := o.Actions[f.kind]
		if act != Warn && act != Block {
			act = ""
		}
		if f.start < next {
			a, ok := pastUsers(s, f, next, nextBy)
			if !ok {
				continue
			}
			f.start = a
		}
		if act == Warn && f.start < warnEnd {
			// a warn inside a value warned of is not told again
			a, ok := pastUsers(s, f, warnEnd, warnBy)
			if !ok {
				continue
			}
			f.start = a
		}
		if f.start < kept && f.by != ByWord {
			continue
		}
		if f.start < keptWild && f.by != ByWord && !keyInPattern(f, o) {
			continue
		}
		v := s[f.start:f.end]
		kind := f.kind
		if f.yours() {
			// a rule of the user's own lets its value go only written out
			// in full, whatever the user named its kind
			kind = ""
		}
		if f.by != ByWord && o.allows(kind, v) && (!remember || !maskedBefore(textOf(), v)) {
			if o.allowsWhole(v) {
				kept = max(kept, f.end)
			} else {
				keptWild = max(keptWild, f.end)
			}
			continue
		}
		h := Hit{Kind: f.kind, By: f.by, Action: act}
		h.Head, h.Len = hintKind(f.kind, o.pluginPersonalKind(f.kind) || f.cat != "", v)
		if act == Warn {
			// a value warned of goes as written, and so moves no cursor:
			// a mask or a block inside it still masks (#9232)
			warnEnd, warnBy = f.end, f.by
			if o.Seen != nil || o.at != nil {
				h.Placeholder = tag(f.kind, v)
			}
			if o.Seen != nil {
				if o.sent {
					// a request's, not a preview's (Mask, MaskJSON)
					rememberWarned(h.Placeholder, v)
				}
				o.Seen(h)
			}
			if o.at != nil {
				o.at(f.start, f.end, h)
			}
			continue
		}
		next, nextBy = f.end, f.by
		if b.Cap() == 0 {
			b.Grow(len(s) + 64)
		}
		b.WriteString(s[last:f.start])
		h.Placeholder = put(f.kind, v)
		if o.sent {
			noteHome(h.Placeholder, homeOf(s, f.start, v))
		}
		if f.bare {
			b.WriteString(`"` + h.Placeholder + `"`)
		} else {
			b.WriteString(h.Placeholder)
		}
		if remember {
			keepMasked(textOf(), v)
		}
		if o.Seen != nil {
			o.Seen(h)
		}
		if o.at != nil {
			o.at(f.start, f.end, h)
		}
		last, n = f.end, n+1
	}
	b.WriteString(s[last:])
	return b.String(), n
}

// pastUsers is where the part of f, a value that starts before next, the
// end of the value masked before it (found by winner), starts past that
// value, with the separators there (/ . : and spaces) left out; false
// when there is no such part of minCustomLen bytes or more, or neither
// value is the user's own and f is not a known value. A user's rule for a
// domain took "aaa.com.cn" out of https://aaa.com.cn/2dP9…vud/, and the
// token another finder had from "cn/" on went as written, while with no
// rule for the domain it was masked (LisonFan, #8552). A known value was
// masked whole before, so none of it goes as written for starting in
// another: the domain is known too once the rule has masked it, and stays
// known with the rule taken out. Between magpie's other finders the first
// and longest wins, as before.
func pastUsers(s string, f span, next int, winner string) (int, bool) {
	users := func(by string) bool { return by == ByYours || by == ByWord }
	if f.end <= next || !users(f.by) && !users(winner) && f.by != ByKnown {
		return 0, false
	}
	a := next
	for a < f.end && s[a] < utf8.RuneSelf && !wordByte(s[a]) {
		a++
	}
	return a, f.end-a >= minCustomLen
}

// Allows says Never mask (Options.Allow) lets v, found as kind by by, go as
// written from the next message on: never one of the user's own Masked words
// (ByWord), and a value from one of the user's own rules (ByYours) only when
// written out in full.
func (o Options) Allows(kind, by, v string) bool {
	if by == ByWord {
		return false
	}
	if by == ByYours {
		kind = ""
	}
	return o.allows(kind, v)
}

// allows says the user lets v, found as kind, go as written
// (Options.Allow): one value in full, in any case, or a pattern with * in
// it for a kind of host or route name met as it comes (*-singapore-*,
// binedge-*; StringKe, #7973). A pattern needs minLiteral characters
// besides its stars, or it is only the value it is written as: * alone
// would let everything go. Nor does a pattern let a vendor's key or token
// go (a rule's kind other than SECRET, a crypto wallet's, the user's own
// rules'): a pattern meant for host names can match one by chance, so
// only the key written out in full lets it go.
func (o Options) allows(kind, v string) bool {
	for _, a := range o.Allow {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if strings.EqualFold(a, v) {
			return true
		}
		if wildcard(a) && o.wildKind(kind) && wildcardEqual(a, v) {
			return true
		}
	}
	return false
}

// allowsWhole says v is on Never mask written out in full: all of it goes
// as written, whatever is found inside it. A value a pattern lets go keeps
// what no pattern lets go masked inside it (keyInPattern).
func (o Options) allowsWhole(v string) bool {
	for _, a := range o.Allow {
		if a = strings.TrimSpace(a); a != "" && strings.EqualFold(a, v) {
			return true
		}
	}
	return false
}

// keyInPattern says f, found inside a value a Never mask pattern let go,
// is masked still: a value no pattern lets go on its own (a vendor's key,
// a rule of the user's own; wildKind), as it would be with the pattern
// taken out. "deploy*" for a deploy name the local model found let the
// GitHub key in deploy.ghp_… go as written.
func keyInPattern(f span, o Options) bool {
	kind := f.kind
	if f.yours() {
		kind = ""
	}
	return !o.wildKind(kind)
}

// minLiteral is how many characters other than * a pattern on the Never
// mask list has at least.
const minLiteral = 4

// wildcard says the Never mask value a is a pattern.
func wildcard(a string) bool {
	return strings.Contains(a, "*") && len(a)-strings.Count(a, "*") >= minLiteral
}

// wildKind says a pattern may let a value of kind go: personal data, a
// network's names (kindCats), or a value the local model or a secret's
// name found (SECRET).
func wildKind(kind string) bool {
	_, ok := kindCats[kind]
	return ok || kind == "SECRET"
}

func (o Options) wildKind(kind string) bool {
	return wildKind(kind) || o.pluginPersonalKind(kind)
}

// wildcardEqual matches pattern, in which * stands for any run of
// characters (none too), against v, ignoring case.
func wildcardEqual(pattern, v string) bool {
	parts := strings.Split(strings.ToLower(pattern), "*")
	v = strings.ToLower(v)
	if len(v) < len(parts[0])+len(parts[len(parts)-1]) || !strings.HasPrefix(v, parts[0]) || !strings.HasSuffix(v, parts[len(parts)-1]) {
		return false
	}
	v = v[len(parts[0]) : len(v)-len(parts[len(parts)-1])]
	for _, p := range parts[1 : len(parts)-1] {
		k := strings.Index(v, p)
		if k < 0 {
			return false
		}
		v = v[k+len(p):]
	}
	return true
}

func containsAny(s string, subs []string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

// ---- restoring ------------------------------------------------------------------

// placeholderBody is a placeholder without its braces, as a model may write
// one back: API_KEY_k3v9x2mq, phone_b5puzbfv, PHONE_B5PUZBFV.
//
// Its hash may have any letter or digit: a model that read the placeholder
// off an image's pixels (imgmask draws it in the box) writes a 1 for an
// l, a 0 for an o (lookalike), and may leave a letter out or put one in
// (miscopied).
var placeholderBody = lazyre.New(`[A-Za-z][A-Za-z0-9_]*_[A-Za-z0-9]{6,10}`)

// The ways a model writes a placeholder's braces and the spaces in them
// back: as given; percent-encoded, in a link's target; as an HTML page's
// entities; escaped, as Markdown has a brace.
var (
	openBraces  = []string{`\{`, "{", "%7B", "%7b", "&#123;", "&#x7b;", "&#x7B;", "&lbrace;", "&lcub;"}
	closeBraces = []string{`\}`, "}", "%7D", "%7d", "&#125;", "&#x7d;", "&#x7D;", "&rbrace;", "&rcub;"}
	braceSpaces = []string{" ", "\t", "%20"}
)

// Restore puts the values back in s. escaped is for text that is itself
// JSON (a tool call's arguments), where a value goes in escaped.
//
// A model doesn't always write a placeholder back as it was given: it
// writes {{ PHONE_b5puzbfv }} as a template has it, drops a brace, or the
// braces, or changes the case. Any of those is put back too when what is
// left names a placeholder this magpie made: its kind and the 8 of its
// hash, which no other text has by chance (shensmart on Discord).
func Restore(s string, escaped bool) string { return restore(nil, s, escaped, nil, nil) }

// restore is Restore, counting in put, when it isn't nil, each
// placeholder it put a value back for, and in unresolved each placeholder
// it no longer has a value for. g is the placeholders the model was given,
// for one it misread or miscopied (lookalike, miscopied); nil puts back
// only one copied right. Where it put each value back is
// remembered (putback.go): a turn the vendor signs goes back with its
// placeholder there, and nowhere else.
func restore(g *given, s string, escaped bool, put map[string]int, unresolved *int) string {
	return restoreText(nil, g, s, escaped, put, unresolved)
}

// restoreText is restore for a piece of a text an answer shows, readied in
// in (shown.reader).
func restoreText(in *shown, g *given, s string, escaped bool, put map[string]int, unresolved *int) string {
	out, backs := restoreIn(in, g, s, escaped, put, unresolved, true)
	if len(backs) > 0 {
		t := trail{json: escaped, whole: true}
		rememberPutBack(t.contexts(out, backs, nil))
	}
	return out
}

// restoreNoting is restore, with where in what it gives back each value
// was put back when note is set.
func restoreNoting(g *given, s string, escaped bool, put map[string]int, unresolved *int, note bool) (string, []putBack) {
	return restoreIn(nil, g, s, escaped, put, unresolved, note)
}

// restoreIn is restoreNoting that leaves each placeholder in the address of
// a picture as it is (image_address.go). in, when it isn't nil, has read all
// of what it gives back once it does.
func restoreIn(in *shown, g *given, s string, escaped bool, put map[string]int, unresolved *int, note bool) (string, []putBack) {
	mu.RLock()
	defer mu.RUnlock()
	if unresolved != nil {
		*unresolved += unresolvedIn(g, s)
	}
	if len(values) == 0 {
		in.feed(s)
		return s, nil
	}
	var shaped []putBack
	if note && len(shapes) > 0 {
		got := map[string]int{}
		s = restoreShapesIn(in, s, got)
		for f, n := range got {
			if put != nil {
				put[f] += n
			}
		}
		shaped = shapeBacks(s, got)
	} else {
		s = restoreShapesIn(in, s, put)
	}
	if !mayPlace(s) {
		in.feed(s)
		return s, shaped
	}
	var backs []putBack
	// the made-up keys put back, where they are once the placeholders
	// after them are
	moved := func(upTo, shift int) {
		for len(shaped) > 0 && shaped[0].at < upTo {
			backs = append(backs, putBack{v: shaped[0].v, at: shaped[0].at + shift})
			shaped = shaped[1:]
		}
	}
	var b strings.Builder
	last, fed := 0, 0
	for _, m := range placeholderBody.FindAllStringIndex(s, -1) {
		a, z := m[0], m[1]
		if a >= 2 && s[a-2] == '%' && s[a-1] == '7' && (s[a] == 'B' || s[a] == 'b') && a+1 < z && isLetter(s[a+1]) {
			a++ // found from the B of a link's %7B
		}
		if a < last || a > 0 && isWordByte(s[a-1]) && !encodedBefore(s[:a]) || z < len(s) && isWordByte(s[z]) {
			continue
		}
		p, ok := meant(g, s, a, z)
		if !ok {
			continue
		}
		v := values[p]
		a, z, enc := braces(s, a, z)
		if a < last {
			continue
		}
		if in != nil {
			in.feed(s[fed:max(a, fed)])
			fed = max(a, fed)
			if in.hot(p) {
				continue
			}
		}
		if put != nil {
			put[p]++
		}
		if note {
			moved(a, b.Len()-last)
		}
		b.WriteString(s[last:a])
		if note && enc == 0 {
			// encoded, it isn't the value a signed turn has
			backs = append(backs, putBack{v: v, at: b.Len()})
		}
		switch enc {
		case '%':
			v = url.PathEscape(v)
		case '&':
			v = html.EscapeString(v)
		}
		if escaped {
			v = jsonEscape(v)
		}
		b.WriteString(v)
		in.feed(v)
		last, fed = z, z
	}
	in.feed(s[fed:])
	if last == 0 {
		return s, shaped
	}
	if note {
		moved(len(s)+1, b.Len()-last)
	}
	b.WriteString(s[last:])
	return b.String(), backs
}

// unresolvedIn counts placeholders in s that values has no value for.
// A canonical placeholder is enough to know magpie made one: its kind and
// eight-letter hash are not ordinary text (canonical).
func unresolvedIn(g *given, s string) int {
	if !strings.Contains(s, "{{") || !strings.Contains(s, "_") {
		return 0
	}
	n := 0
	for _, m := range placeholderRe.FindAllStringIndex(s, -1) {
		if _, ok := meant(g, s, m[0]+2, m[1]-2); !ok {
			n++
		}
	}
	return n
}

// canonical is the placeholder Mask wrote for body, whatever its case.
func canonical(body string) string {
	cut := len(body) - 8
	return "{{" + strings.ToUpper(body[:cut]) + strings.ToLower(body[cut:]) + "}}"
}

func isWordByte(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_'
}

// encodedBefore says pre, the text before a placeholder's body, ends in
// a percent-encoded brace, and the spaces after it, as a link's target
// has them (%7B%7B%20): they end in a word's letters and digits, and the
// body after them is a word of its own all the same.
func encodedBefore(pre string) bool {
	for strings.HasSuffix(pre, "%20") {
		pre = pre[:len(pre)-3]
	}
	return len(pre) >= 3 && strings.EqualFold(pre[len(pre)-3:], "%7B")
}

// braces widens s[a:z], a placeholder's body, over the braces the model
// wrote around it, and the spaces inside them: both of {{ and }}, or one
// of them dropped ({{X} or {X}}), or just {{ or just }}. A single brace
// on one side alone is the text's own ({X as in code) and stays. A brace
// may be written in any of openBraces' and closeBraces' ways, Markdown's
// \{ only with a \} on the other side: alone, its backslash is a Windows
// path's (C:\dir\{{X}}). enc is how the braces widened over were
// encoded: '%' percent-encoded, '&' as HTML, so the value goes in the
// same way, or 0.
func braces(s string, a, z int) (int, int, byte) {
	la, l, lenc, lmd := widen(s, a, -1, openBraces)
	rz, r, renc, rmd := widen(s, z, 1, closeBraces)
	if lmd && !rmd {
		la, l, lenc, _ = widen(s, a, -1, openBraces[1:])
	}
	if rmd && !lmd {
		rz, r, renc, _ = widen(s, z, 1, closeBraces[1:])
	}
	var enc byte
	if l == 2 || l == 1 && r >= 1 {
		a, enc = la, lenc
	}
	if r == 2 || r == 1 && l >= 1 {
		z, enc = rz, max(enc, renc)
	}
	return a, z, enc
}

// widen goes from i in s, back (dir -1) or on (1), over the spaces
// inside a placeholder's braces and then up to two of the braces in bs.
// It says where it ended, how many braces it went over, how they were
// encoded (encodedAs) and whether one was Markdown's (bs[0]).
func widen(s string, i, dir int, bs []string) (end, n int, enc byte, md bool) {
	next := func(ts []string) string {
		for _, t := range ts {
			if dir < 0 && strings.HasSuffix(s[:i], t) || dir > 0 && strings.HasPrefix(s[i:], t) {
				return t
			}
		}
		return ""
	}
	for t := next(braceSpaces); t != ""; t = next(braceSpaces) {
		i += dir * len(t)
		if len(t) > 1 {
			enc = '%'
		}
	}
	for ; n < 2; n++ {
		t := next(bs)
		if t == "" {
			break
		}
		i += dir * len(t)
		enc = max(enc, encodedAs(t))
		md = md || t[0] == '\\'
	}
	return i, n, enc, md
}

// encodedAs is how a brace written as t is encoded: '%', '&' or 0.
func encodedAs(t string) byte {
	switch t[0] {
	case '%', '&':
		return t[0]
	}
	return 0
}

// maxPlaceholder is the longest placeholder Mask writes: {{, a kind (a
// user's rule may name one up to maxKind long), _, the 8 of the hash, }}.
const maxPlaceholder = len("{{") + maxKind + len("_") + 8 + len("}}")

// partialTail is how much of the end of s may be the start of a
// placeholder the next piece of a stream finishes, in any of the ways
// Restore takes one back: {{API_, {{ phone_b5, PHONE_b5puzbfv} — or, with
// no brace before it, a last word that starts as a placeholder this magpie
// made does (PHO, PHONE_b5pu), or is one whose }} may still come.
func partialTail(s string) int {
	if n := max(braceTail(s), encodedTail(s)); n > 0 {
		return n
	}
	return max(wordTail(s), shapeTail(s))
}

// encodedTail is braceTail for braces written in another of openBraces'
// and closeBraces' ways (%7B%7BAPI_, SECRET_k3v9x2mq%7D), read as the
// braces they are, and for the start of one such brace the next piece
// finishes (%7, &#12).
func encodedTail(s string) int {
	w := s[max(0, len(s)-3*maxPlaceholder-16):]
	if !strings.ContainsAny(w, `%&\`) {
		return 0
	}
	var plain []byte
	var at []int // where each byte of plain starts in w
	part := -1   // where the start of a brace the next piece finishes is
	tokens := [][]string{openBraces, closeBraces, braceSpaces}
	for j := 0; j < len(w); {
		var c byte
		n := 0
		for k, ts := range tokens {
			for _, t := range ts {
				if len(t) > 1 && strings.HasPrefix(w[j:], t) {
					c, n = "{} "[k], len(t)
					break
				}
			}
			if n > 0 {
				break
			}
		}
		if n == 0 {
			for _, ts := range tokens[:2] {
				for _, t := range ts {
					if len(t) > len(w)-j && strings.HasPrefix(t, w[j:]) {
						part = j
					}
				}
			}
			if part >= 0 {
				break
			}
			c, n = w[j], 1
		}
		plain = append(plain, c)
		at = append(at, j)
		j += n
	}
	if part < 0 {
		if n := braceTail(string(plain)); n > 0 {
			return len(w) - at[len(plain)-n]
		}
		return 0
	}
	// the start of a brace held, and what is before it as braceTail
	// would hold it: {{X} with %7 to come, which may be its last brace
	hold := len(w) - part
	if n := braceTail(string(plain)); n > 0 {
		hold = len(w) - at[len(plain)-n]
	}
	at = append(at, part)
	for _, c := range []byte("{} ") {
		if n := braceTail(string(append(plain, c))); n > 0 {
			hold = max(hold, len(w)-at[len(plain)+1-n])
		}
	}
	return hold
}

// braceTail is a tail from {, or {{, on: then spaces, a placeholder's body
// or the start of one, then spaces and one } at most.
func braceTail(s string) int {
	i := strings.LastIndexByte(s, '{')
	if i < 0 {
		return 0
	}
	if i > 0 && s[i-1] == '{' {
		i--
	}
	t := s[i:]
	if len(t) >= maxPlaceholder+4 || strings.Contains(t, "}}") {
		return 0
	}
	body := strings.TrimLeft(t, "{")
	body = strings.TrimLeft(body, " \t")
	if body == "" {
		return len(t) // {, {{, {{␠
	}
	if c := body[0]; !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
		return 0
	}
	j := 0
	for j < len(body) && isWordByte(body[j]) {
		j++
	}
	rest := strings.TrimLeft(body[j:], " \t")
	if rest != "" && rest != "}" {
		return 0
	}
	if j < len(body) && placeholderBody.FindString(body[:j]) != body[:j] {
		return 0 // a space or a brace after something that is no placeholder
	}
	return len(t)
}

// wordTail is the last word of s, where it may be a placeholder's body as
// a model writes one without braces: the start of one of the kinds this
// magpie has made placeholders of, up to the 8 of its hash. A word of
// text that only starts like a kind is held for an event and then goes
// on, unchanged.
func wordTail(s string) int {
	i := len(s)
	for i > 0 && isWordByte(s[i-1]) {
		i--
	}
	w := s[i:]
	if w == "" || len(w) > maxKind+9 || !(w[0] >= 'A' && w[0] <= 'Z') {
		return 0
	}
	u := strings.ToUpper(w)
	mu.RLock()
	defer mu.RUnlock()
	for k := range kinds {
		k += "_"
		// read alike, as lookalike puts one back: PASSW0RD_duypn1
		if looksPrefix(k, u) {
			return len(w)
		}
		if len(u) > len(k) && len(u)-len(k) <= 8 && looksPrefix(u[:len(k)], k) && strings.Trim(strings.ToLower(u[len(k):]), "abcdefghijklmnopqrstuvwxyz0123456789") == "" {
			return len(w)
		}
	}
	return 0
}
