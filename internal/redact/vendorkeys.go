package redact

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/lazyre"
)

// A key pasted into a message with nothing that names it ("the key
// nvapi-… was refused", 用这个 tvly-… 调用) is found by its shape alone,
// and rules has the shapes of the oldest vendors only. The rest are here:
// those of the providers and tools magpie has presets for, and of the
// services whose keys an agent meets in a project. Each vendor begins its
// keys with a head of its own so that they can be told, as its docs and
// the public secret scanners' rules have it. What follows the head is held
// to the length and the characters a key has, since some heads begin other
// names too: pplx-embed-v1 is a model, sk_ ends in task_id's first half,
// secret_name is a field.
//
// A vendor whose keys have no head (Cohere, Poe, StepFun) can't be told
// here; its keys are masked by the name they sit under (secretNames).

// vendorKey is one vendor's key: its head and what may follow.
type vendorKey struct {
	head string
	// rest says what follows the head, up to where a key of its kind ends,
	// is a key's
	rest func(string) bool
	// wide is a key whose rest is base64 or has a path's /: + / and = are
	// in it too
	wide bool
}

// vendorKeys are by the head's first letter, so that a word is held to the
// few heads it could begin with. The table is made on first use.
var vendorKeys = sync.OnceValue(func() *[128][]vendorKey {
	by := new([128][]vendorKey)
	add := func(rest func(string) bool, wide bool, heads ...string) {
		for _, h := range heads {
			by[h[0]] = append(by[h[0]], vendorKey{h, rest, wide})
		}
	}
	// providers and tools of magpie's own presets
	add(madeUp(40), false, "nvapi-", "jina_", "tgp_v1_")
	add(madeUp(20), false, "tvly-")
	add(unbroken(40), false, "pplx-", "csk-")
	add(unbroken(20), false, "fw_")
	add(madeUp(36), false, "r8_")
	add(hexParts(32), false, "fc-")
	add(madeUp(30), false, "AQ.")
	add(hexParts(48), false, "sk_")                       // ElevenLabs
	add(hexParts(8, 4, 4, 4, 12), false, "sk-lf-", "ms-") // Langfuse, ModelScope
	add(func(v string) bool {                             // Baidu Qianfan: an access key's id, then its secret
		id, key, ok := strings.Cut(v, "/")
		return ok && unbroken(10)(id) && hexParts(40)(key)
	}, true, "bce-v3/ALTAK-")
	add(hexParts(32, 10), false, "lsv2_pt_", "lsv2_sk_")
	add(hexParts(40), false, "e2b_")
	// clouds
	add(unbroken(12), false, "LTAI")
	add(unbroken(28), false, "AKID", "AKLT")
	add(madeUp(100), true, "ABSK")
	add(madeUp(40), true, "bedrock-api-key-")
	add(madeUp(24), false, "vcp_", "vck_", "vci_", "vca_", "vcr_")
	add(hexParts(64), false, "doo_v1_", "dor_v1_")
	add(func(v string) bool { // Databricks: a token rolled over ends in -2
		return hexParts(32)(v) || len(v) == 34 && v[32] == '-' && hexParts(32)(v[:32])
	}, false, "dapi")
	add(madeUp(40), false, "fo1_", "HRKU-")
	add(madeUp(100), true, "fm2_", "fm1r_", "fm1a_")
	add(madeUp(30), false, "pscale_tkn_", "pscale_oauth_", "pscale_pw_")
	add(hexParts(40), false, "sbp_", "pul-")
	add(madeUp(20), false, "sb_secret_")
	add(madeUp(24), false, "hvs.", "hvb.", "hvr.")
	add(unbroken(40), false, "dp.pt.", "dp.ct.", "dp.sa.")
	// services
	add(unbroken(40), false, "ntn_", "secret_", "lin_api_", "lin_oauth_")
	add(madeUp(36), false, "figd_")
	add(madeUp(24), false, "dckr_pat_", "dckr_oat_")
	add(hexParts(24, 34), false, "PMAK-")
	add(madeUp(40), false, "phx_", "phs_")
	add(func(v string) bool { // Grafana: 32 characters and a checksum
		return len(v) == 41 && v[32] == '_' && madeUp(32)(v[:32]) && hexParts(8)(v[33:])
	}, false, "glsa_")
	add(madeUp(32), true, "glc_", "whsec_")
	add(hexParts(32), false, "shpat_", "shpca_", "shppa_", "shpss_")
	add(unbroken(27), false, "NRAK-")
	add(madeUp(20), false, "glrt-", "gldt-", "glptt-", "glcbt-", "glft-", "glimt-", "glsoat-", "glffct-", "glagent-", "gloas-")
	add(madeUp(30), false, "xapp-")
	add(madeUp(40), false, "xoxe-", "xoxe.xoxb-", "xoxe.xoxp-")
	add(madeUp(40), true, "sntrys_")
	add(hexParts(64), false, "sntryu_")
	add(hexParts(48), false, "rubygems_")
	add(madeUp(40), false, "sgp_")
	add(madeUp(100), true, "ATATT3", "ops_eyJ")
	return by
})

// madeUp is n characters or more that read as made up, not as words put
// together with - and _.
func madeUp(n int) func(string) bool {
	return func(v string) bool {
		return len(v) >= n && strings.ContainsAny(v, digits) && notASlug(v)
	}
}

// unbroken is n letters and digits or more, both of them there, with no -
// or _ among them.
func unbroken(n int) func(string) bool {
	return func(v string) bool {
		return len(v) >= n && strings.ContainsAny(v, digits) && strings.Trim(v, digits) != "" &&
			!strings.ContainsFunc(v, func(r rune) bool { return r > 'z' || !alnumByte(byte(r)) })
	}
}

// hexParts is hex in runs of these lengths, a - or _ between them.
func hexParts(ns ...int) func(string) bool {
	return func(v string) bool {
		for i, n := range ns {
			if i > 0 {
				if v == "" || v[0] != '-' && v[0] != '_' {
					return false
				}
				v = v[1:]
			}
			if len(v) < n {
				return false
			}
			for j := range n {
				if c := v[j]; !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
					return false
				}
			}
			v = v[n:]
		}
		return v == ""
	}
}

func tokenByte(c byte) bool { return alnumByte(c) || c == '-' || c == '_' }

// vendorHead is the head of v, "" where v is no vendor's key as a whole.
func vendorHead(v string) string {
	if v == "" || v[0] >= 128 {
		return ""
	}
	for _, k := range vendorKeys()[v[0]] {
		if rest, ok := strings.CutPrefix(v, k.head); ok && k.rest(rest) {
			return k.head
		}
	}
	return ""
}

// vendorKeySpans are the keys in s told by their vendor's head, a
// Telegram bot's token and a Zhipu key, which have a form and no head. One
// starts only where a word begins, so s is gone through once.
func vendorKeySpans(s string) (found []span) {
	take := func(a, b int, kind string) int {
		found = append(found, span{a, b, kind, ByRule, 0, false, knownByUnknown, ""})
		return b
	}
	keys := vendorKeys()
words:
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !alnumByte(c) || i > 0 && tokenByte(s[i-1]) {
			continue
		}
		if n := telegramToken(s[i:]); n > 0 {
			i = take(i, i+n, "TOKEN")
			continue
		}
		if n := zhipuKey(s[i:]); n > 0 {
			i = take(i, i+n, "API_KEY")
			continue
		}
		for _, k := range keys[c] {
			if !strings.HasPrefix(s[i:], k.head) {
				continue
			}
			from := i + len(k.head)
			to := from
			for to < len(s) && (tokenByte(s[to]) || k.wide && strings.IndexByte("+/=", s[to]) >= 0) {
				to++
			}
			if k.rest(s[from:to]) {
				i = take(i, to, "API_KEY")
				continue words
			}
		}
	}
	return found
}

// telegramToken is how long the bot token s begins with is, 0 for none:
// the bot's number, a colon and 35 characters that begin AA. In the API's
// own URL it comes right after the word bot, which hookRules look for.
func telegramToken(s string) int {
	n := 0
	for n < len(s) && n < 12 && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	if n < 8 || !strings.HasPrefix(s[n:], ":AA") || len(s) < n+36 {
		return 0
	}
	for _, c := range []byte(s[n+1 : n+36]) {
		if !tokenByte(c) {
			return 0
		}
	}
	if len(s) > n+36 && tokenByte(s[n+36]) {
		return 0
	}
	return n + 36
}

// zhipuKey is how long the Zhipu key s begins with is, 0 for none: 32 hex
// digits, a dot and 16 letters and digits. They are in both cases, which a
// file named by its hash (d41d8c….bundle0123456789) doesn't have.
func zhipuKey(s string) int {
	if len(s) < 49 || s[32] != '.' || !hexParts(32)(s[:32]) || len(s) > 49 && tokenByte(s[49]) {
		return 0
	}
	rest := s[33:49]
	if !unbroken(16)(rest) || strings.ToLower(rest) == rest || strings.ToUpper(rest) == rest {
		return 0
	}
	return 49
}

// hookRules are the addresses that are secrets themselves: whoever has a
// chat webhook's posts to its chat. The part of the path that makes it one
// is masked, and the host stays, for the agent to know what it is.
var hookRules = []rule{
	{kind: "TOKEN", re: lazyre.New(`discord(?:app)?\.com/api/(?:v\d+/)?webhooks/\d{15,22}/([A-Za-z0-9_-]{50,})`),
		markers: []string{"/webhooks/"}, bound: tokenCh},
	{kind: "TOKEN", re: lazyre.New(`hooks\.slack(?:-gov)?\.com/(?:services|workflows|triggers)/[A-Z0-9]+/[A-Z0-9]+/([A-Za-z0-9/]{20,})`),
		markers: []string{"hooks.slack"}, bound: tokenCh},
	{kind: "TOKEN", re: lazyre.New(`/open-apis/bot/(?:v\d+/)?hook/([A-Za-z0-9-]{20,})`), // Feishu, Lark
		markers: []string{"/open-apis/bot/"}, bound: tokenCh},
	{kind: "TOKEN", re: lazyre.New(`/cgi-bin/webhook/(?:send|upload_media)\?(?:[a-z_]+=[a-z_]+&)*key=([A-Za-z0-9-]{20,})`), // WeCom
		markers: []string{"/cgi-bin/webhook/"}, bound: tokenCh},
	{kind: "TOKEN", re: lazyre.New(`/robot/send\?access_token=([A-Za-z0-9]{40,})`), // DingTalk
		markers: []string{"/robot/send?"}, bound: tokenCh},
	{kind: "TOKEN", re: lazyre.New(`\.webhook\.office\.com/webhookb2/[A-Za-z0-9@-]+/IncomingWebhook/([A-Za-z0-9]{20,})`), // Teams
		markers: []string{"/IncomingWebhook/"}, bound: tokenCh},
	// a bot's calls, api.telegram.org/bot<token>/sendMessage
	{kind: "TOKEN", re: lazyre.New(`/bot(\d{8,12}:AA[A-Za-z0-9_-]{33})(?:[^A-Za-z0-9_-]|$)`), markers: []string{":AA"}},
}

// vendorSpans are the keys and the chat addresses in s.
func vendorSpans(s string) []span {
	found := vendorKeySpans(s)
	for _, r := range hookRules {
		if !containsAny(s, r.markers) {
			continue
		}
		for _, m := range r.matches(s, "") {
			if a, b, ok := r.value(s, m); ok {
				found = append(found, span{a, b, r.kind, ByRule, 0, false, knownByUnknown, ""})
			}
		}
	}
	return found
}

// ScrubKeys is s with each key these shapes know cut to its first
// characters and an ellipsis, for magpie's own log (internal/applog),
// which masks what it quotes for good.
func ScrubKeys(s string) string {
	found := vendorSpans(s)
	if view, at := quotedView(s); at != nil {
		found = append(found, at.inText(vendorSpans(view))...)
	}
	if len(found) == 0 {
		return s
	}
	slices.SortFunc(found, func(a, b span) int { return cmp.Or(a.start-b.start, b.end-a.end) })
	var out strings.Builder
	at := 0
	for _, f := range found {
		if f.start < at {
			continue
		}
		v := s[f.start:f.end]
		out.WriteString(s[at:f.start])
		if h := vendorHead(v); h != "" {
			out.WriteString(h)
		} else {
			out.WriteString(v[:4])
		}
		out.WriteString("…")
		at = f.end
	}
	out.WriteString(s[at:])
	return out.String()
}
