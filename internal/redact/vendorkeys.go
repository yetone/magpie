package redact

import (
	"bytes"
	"cmp"
	"encoding/base64"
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
	// also is what may be in the rest beside letters, digits, - and _: the
	// + / and = of base64 or a path, the dots of a key in parts
	also string
}

// What a key's rest has beside letters, digits, - and _ (vendorKey.also).
const (
	base64Too = "+/="
	dotsToo   = "."

	// longestInParts is more than any key of these has: Amazon Bedrock's
	// short-lived ones, a presigned address in base64, are the longest at
	// 2 to 3 KB. What goes on for longer is a file's bytes
	longestInParts = 8 << 10

	letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
)

// vendorHeads are the heads of vendors' keys by their first letter, and a bit
// for each second letter they have after it.
type vendorHeads struct {
	by     [128][]vendorKey
	second [128]uint64
	chars  [256]bool // what is in a key's first leastKey bytes, whichever it is
}

// leastKey is the length of the shortest of vendorKeySpans' keys.
const leastKey = 16

// vendorKeys are by the head's first letter, so that a word is held to the
// few heads it could begin with. The table is made on first use.
var vendorKeys = sync.OnceValue(func() *vendorHeads {
	keys := new(vendorHeads)
	add := func(rest func(string) bool, also string, heads ...string) {
		for _, h := range heads {
			keys.by[h[0]] = append(keys.by[h[0]], vendorKey{h, rest, also})
			keys.second[h[0]] |= 1 << (h[1] & 63)
			for _, c := range []byte(h) {
				keys.chars[c] = true
			}
		}
	}
	keys.chars = tokenBytes
	for _, c := range []byte(base64Too + dotsToo + ":") { // and a Telegram bot's
		keys.chars[c] = true
	}
	// providers and tools of magpie's own presets
	add(madeUp(40), "", "nvapi-", "jina_", "tgp_v1_")
	add(madeUp(20), "", "tvly-")
	add(unbroken(40), "", "pplx-", "csk-")
	add(unbroken(20), "", "fw_")
	add(madeUp(36), "", "r8_")
	add(hexParts(32), "", "fc-")
	add(madeUp(30), "", "AQ.")
	add(hexParts(48), "", "sk_")                       // ElevenLabs
	add(hexParts(8, 4, 4, 4, 12), "", "sk-lf-", "ms-") // Langfuse, ModelScope
	add(func(v string) bool {                          // Baidu Qianfan: an access key's id, then its secret
		id, key, ok := strings.Cut(v, "/")
		return ok && unbroken(10)(id) && hexParts(40)(key)
	}, base64Too, "bce-v3/ALTAK-")
	add(hexParts(32, 10), "", "lsv2_pt_", "lsv2_sk_")
	add(hexParts(40), "", "e2b_")
	add(unbroken(40), "", "llx-", "flp_")                             // LlamaCloud, Friendli
	add(unbroken(24), "", "m0-", "mint_")                             // mem0, Mintlify
	add(scrambled(43, 43), "", "pa-", "al-")                          // Voyage AI
	add(scrambled(20, 40), "", "ak-", "as-")                          // Modal
	add(unbroken(30), "", "rpa_", "apify_api_")                       // RunPod, Apify
	add(dotted(32, 32, 32), dotsToo, "cpk_")                          // Chutes
	add(dotted(8, 32), dotsToo, "b10_")                               // Baseten
	add(hexParts(8, 4, 4, 4, 12), "", "ai71-api-", "ctx7sk-")         // AI71, Context7
	add(madeUp(40), "", "pcsk_", "fk-", "sgamp_", "wandb_v1_")        // Pinecone, Factory, Amp, Weights & Biases
	add(hexParts(64, 8), "", "amp_pat_")                              // Amp
	add(oneOf(hexParts(64), hexParts(128), hexParts(28)), "", "key_") // Cursor, Runway, Retell
	add(scrambled(32, 64), "", "bu_")                                 // Browser Use
	add(madeUp(20), "", "bb_live_", "lov_")                           // Browserbase, Lovable
	add(madeUp(24), "", "luma-api-")
	add(unbroken(32), "", "rlwy_acct_", "rlwy_wksp_", "msk_") // Railway, Mastra
	add(unbroken(52), "", "cog_")                             // Devin
	add(madeUp(80), "", "apk_")                               // Devin
	add(func(v string) bool {                                 // Hugging Face, an organization's: letters only
		return len(v) == 34 && strings.Trim(v, letters) == "" && strings.ToLower(v) != v && strings.ToUpper(v) != v
	}, "", "api_org_")
	add(func(v string) bool { // Llama API: LLM_, a number, the key
		id, key, ok := strings.Cut(v, "_")
		return ok && len(id) >= 6 && strings.Trim(id, digits) == "" && madeUp(20)(key)
	}, "", "LLM_")
	// clouds
	add(unbroken(12), "", "LTAI")
	add(unbroken(28), "", "AKID", "AKLT")
	add(madeUp(100), base64Too, "ABSK")
	add(madeUp(40), base64Too, "bedrock-api-key-")
	add(madeUp(24), "", "vcp_", "vck_", "vci_", "vca_", "vcr_")
	add(hexParts(64), "", "doo_v1_", "dor_v1_")
	add(func(v string) bool { // Databricks: a token rolled over ends in -2
		return hexParts(32)(v) || len(v) == 34 && v[32] == '-' && hexParts(32)(v[:32])
	}, "", "dapi")
	add(madeUp(40), "", "fo1_", "HRKU-")
	add(madeUp(100), base64Too, "fm2_", "fm1r_", "fm1a_")
	add(madeUp(30), "", "pscale_tkn_", "pscale_oauth_", "pscale_pw_")
	add(hexParts(40), "", "sbp_", "pul-")
	add(madeUp(20), "", "sb_secret_")
	add(madeUp(24), "", "hvs.", "hvb.", "hvr.")
	add(unbroken(40), "", "dp.pt.", "dp.ct.", "dp.sa.")
	add(scrambled(26, 40), "", "rnd_")            // Render
	add(unbroken(36), "", "nfp_", "ddp_", "ddo_") // Netlify, Deno
	add(unbroken(40), "", "napi_")                // Neon
	add(madeUp(20), "", "tskey-")                 // Tailscale
	add(mixed(28), "", "GOCSPX-")                 // a Google OAuth client's secret
	add(madeUp(48), "", "tk-us-")                 // Scalingo
	add(madeUp(60), "", "CCDB1_", "tsec_")        // CockroachDB, Tigris
	add(madeUp(40), "", "mdb_sa_sk_")             // MongoDB Atlas
	add(unbroken(26), "", "ucat_", "ajkey_")      // UpCloud, Arcjet
	add(madeUp(43), "", "sha256~")                // OpenShift
	add(madeUp(60), "", "SWMTKN-1-")              // Docker Swarm
	add(madeUp(40), base64Too, "SWMKEY-1-")
	add(unbroken(58), "", "AGE-SECRET-KEY-PQ-1")
	add(dotted(3, 24, 64), dotsToo, "dt0") // Dynatrace: dt0c01.<id>.<secret>
	add(hexParts(8, 4, 4, 4, 12), "", "xaat-", "xapt-", "amzn.mws.")
	// services
	add(unbroken(40), "", "ntn_", "secret_", "lin_api_", "lin_oauth_")
	add(madeUp(36), "", "figd_")
	add(madeUp(24), "", "dckr_pat_", "dckr_oat_")
	add(hexParts(24, 34), "", "PMAK-")
	add(madeUp(40), "", "phx_", "phs_")
	add(func(v string) bool { // Grafana: 32 characters and a checksum
		return len(v) == 41 && v[32] == '_' && madeUp(32)(v[:32]) && hexParts(8)(v[33:])
	}, "", "glsa_")
	add(madeUp(32), base64Too, "glc_", "whsec_")
	add(hexParts(32), "", "shpat_", "shpca_", "shppa_", "shpss_")
	add(unbroken(27), "", "NRAK-")
	add(madeUp(20), "", "glrt-", "gldt-", "glptt-", "glcbt-", "glft-", "glimt-", "glsoat-", "glffct-", "glagent-", "gloas-")
	add(madeUp(30), "", "xapp-")
	add(madeUp(40), "", "xoxe-", "xoxe.xoxb-", "xoxe.xoxp-")
	add(madeUp(40), base64Too, "sntrys_")
	add(hexParts(64), "", "sntryu_")
	add(hexParts(48), "", "rubygems_")
	add(madeUp(40), "", "sgp_")
	add(madeUp(100), base64Too, "ATATT3", "ops_eyJ")
	add(func(v string) bool { // a GitHub App's token in its newer form: ghs_<app>_ and a JWT
		id, jwt, ok := strings.Cut(v, "_")
		return ok && id != "" && strings.Trim(id, digits) == "" && dotted(10, 20, 20)(jwt)
	}, dotsToo, "ghs_")
	add(func(v string) bool { // Airtable
		return len(v) == 79 && v[14] == '.' && !strings.ContainsAny(v[:14], "-_.") && hexParts(64)(v[15:])
	}, dotsToo, "pat")
	add(dotted(22, 24, 20), dotsToo, "pat.", "sat.") // Harness
	add(func(v string) bool {                        // HubSpot: pat-na1-<uuid>
		at, id, ok := strings.Cut(v, "-")
		return ok && (len(at) == 2 || len(at) == 3) && hexParts(8, 4, 4, 4, 12)(id)
	}, "", "pat-")
	add(func(v string) bool { // Resend: re_<8>_<24>
		return len(v) == 33 && v[8] == '_' && scrambled(33, 33)(v)
	}, "", "re_")
	add(func(v string) bool { // ClickUp: pk_<user>_<32>
		id, key, ok := strings.Cut(v, "_")
		return ok && len(id) >= 7 && strings.Trim(id, digits) == "" && len(key) == 32 && unbroken(32)(key) && strings.ToUpper(key) == key
	}, "", "pk_")
	add(func(v string) bool { // a 1Password account's secret key
		return strings.ToUpper(v) == v && strings.ContainsAny(v, digits) &&
			(inRuns('-', 6, 6, 5, 5, 5, 5)(v) || inRuns('-', 6, 11, 5, 5, 5)(v))
	}, "", "A3-")
	add(func(v string) bool { // Octopus Deploy
		return len(v) == 26 && unbroken(26)(v) && strings.ToUpper(v) == v
	}, "", "API-")
	add(unbroken(24), "", "sk_test_", "rk_test_", "sk_prod_", "rk_prod_") // Stripe, Clerk
	add(madeUp(24), "", "sk_staging_", "sk_production_")
	add(madeUp(22), "", "sq0atp-", "sq0csp-") // Square
	// more of base64 than these keys begins as they do: its + / and = are
	// read with it, for the key's own characters to rule it out
	add(both(noBase64(madeUp(60)), upTo(60)), base64Too, "EAAA")
	add(unbroken(100), base64Too, "EAAM", "EAAC") // Meta
	add(both(unbroken(60), upTo(90)), base64Too, "AKCp")
	add(both(unbroken(50), upTo(64)), base64Too, "cmVmdGtu") // Artifactory's reference tokens
	add(both(madeUp(70), upTo(400)), base64Too, "eyJrIjoi")  // Grafana's older keys
	add(noBase64(scrambled(24, 40)), base64Too, "BSA")       // Brave Search
	add(noBase64(scrambled(32, 32)), base64Too, "cio")       // crates.io
	add(scrambled(38, 38), "", "4b1d")                       // ClickHouse Cloud
	add(scrambled(32, 60), base64Too, "ptr_")                // Portainer
	add(both(unbroken(43), upTo(43)), "", "oy2")             // NuGet
	add(unbroken(28), "", "ATBB")                            // Bitbucket
	add(madeUp(100), base64Too, "ATCTT3xFfG")                // Atlassian
	add(hexParts(40), "", "squ_", "sqp_", "sqa_", "bkua_", "shippo_live_", "shippo_test_", "ck_", "cs_")
	add(madeUp(36), "", "waka_", "figo_", "figu_", "figdr_", "figdh_", "figor_", "figoh_", "figur_", "figuh_")
	add(madeUp(40), "", "tfp_", "CFPAT-", "CCIPAT_", "CCIPRJ_", "pha_", "phr_", "pina_", "pinr_", "duffel_test_", "duffel_live_", "pdl_live_apikey_", "pdl_sdbx_apikey_")
	add(madeUp(60), dotsToo, "sk.eyJ", "tk.eyJ") // Mapbox
	add(madeUp(100), dotsToo, "sl.", "vk1.a.")   // Dropbox, VK
	add(madeUp(24), dotsToo, "ory_pat_", "ory_apikey_", "ory_wak_", "ory_st_", "ory_at_", "ory_rt_", "ory_ac_")
	add(madeUp(24), "", "polar_at_", "polar_oat_", "polar_rt_", "polar_pat_", "signkey-", "mercury_production_", "mercury_sandbox_")
	add(madeUp(80), "", "xkeysib-", "xsmtpsib-")                                                      // Brevo
	add(hexParts(8, 4, 4, 4, 12), "", "access-production-", "access-sandbox-", "access-development-") // Plaid
	add(hexParts(8, 4, 4, 4, 12), "", "RGAPI-", "rh-api-", "persona_production_", "persona_sandbox_") // Riot, Robinhood, Persona
	add(hexParts(64), "", "slk_", "rootly_", "aks_", "s-s4t2ud-", "s-s4t2af-")                        // Sourcegraph, Rootly, WarpStream, 42
	add(hexParts(32), "", "bpk-", "ES_")                                                              // Builder.io, hCaptcha
	add(hexParts(32, 8), "", "zpka_")                                                                 // Zuplo
	add(hexParts(58), "", "cr-")                                                                      // CodeRabbit
	add(dotted(32, 32), dotsToo, "1000.")                                                             // Zoho
	add(dotted(24, 32, 32), dotsToo, "st.")                                                           // Infisical
	add(dotted(24, 16), dotsToo, "VF.DM.", "VF.WS.")                                                  // Voiceflow
	add(dotted(20, 20), dotsToo, "hawk.")                                                             // StackHawk
	add(unbroken(60), "", "CLOJARS_", "rdme_", "permit_key_", "mlsn.")                                // Clojars, ReadMe, Permit, MailerSend
	add(unbroken(54), "", "EZAK", "EZTK")                                                             // EasyPost
	add(unbroken(40), "", "ramp_sec_", "tgpak_", "tgpat_", "secret-", "ion_")                         // Ramp, Tolgee, Statsig, Ionic
	add(madeUp(35), base64Too, "secret-live-", "secret-test-")                                        // Stytch
	add(unbroken(32), "", "p8e-", "ico-", "pnu_", "pnb_", "xau_", "tkcapi_")                          // Adobe, Intercom, Prefect, Xata, Testkube
	add(madeUp(12), "", "FLWSECK-", "FLWSECK_TEST-")                                                  // Flutterwave
	add(madeUp(50), "", "xnd_production_", "xnd_development_", "APP_USR-")                            // Xendit, Mercado Pago
	add(madeUp(60), "", "fio-u-")                                                                     // Frame.io
	add(unbroken(28), "", "aio_")                                                                     // Adafruit IO
	add(both(unbroken(29), upTo(29)), "", "db-")                                                      // Databento
	add(scrambled(24, 24), "", "dub_")                                                                // Dub
	add(unbroken(20), "", "tr_dev_", "tr_prod_", "tr_stg_", "tr_pat_", "unkey_", "vtwn_")             // Trigger.dev, Unkey, Val Town
	add(mixed(20), "", "GR1348941")                                                                   // GitLab's older runners
	add(unbroken(16), "", "sm_aat_", "sm_pat_", "sm_sat_")                                            // SettleMint
	return keys
})

// madeUp is n characters or more that read as made up, not as words put
// together with - and _.
func madeUp(n int) func(string) bool {
	return func(v string) bool {
		return len(v) >= n && (strings.ContainsAny(v, digits) || drawnLetters(v)) && notASlug(v)
	}
}

// unbroken is n letters and digits or more, both of them there or letters
// drawn at random, with no - or _ among them.
func unbroken(n int) func(string) bool {
	return func(v string) bool {
		return len(v) >= n && (letterAndDigit(v) || drawnLetters(v)) &&
			!strings.ContainsFunc(v, func(r rune) bool { return r > 'z' || !alnumByte(byte(r)) })
	}
}

// mixed is made up, or has both cases when no digit happens to be in it.
func mixed(n int) func(string) bool {
	return func(v string) bool {
		return madeUp(n)(v) || len(v) >= n && strings.ToUpper(v) != v && strings.ToLower(v) != v && notASlug(v)
	}
}

// noBase64 is ok of a run with none of base64's own + / and = in it.
func noBase64(ok func(string) bool) func(string) bool {
	return func(v string) bool { return !strings.ContainsAny(v, base64Too) && ok(v) }
}

// scrambled is letters and digits, - and _ or + / and = among them, of least to most
// characters, that change between small, capital and digit as drawn ones do
// and words don't: for a head so short that names begin with it too
// (BSA-Compliance-Report-2024, rnd_state).
func scrambled(least, most int) func(string) bool {
	return func(v string) bool {
		if len(v) < least || len(v) > most {
			return false
		}
		var seen [3]bool
		turns, last := 0, -1
		for _, c := range []byte(v) {
			kind := 0
			switch {
			case c == '-' || c == '_' || strings.IndexByte(base64Too, c) >= 0:
				continue
			case c >= '0' && c <= '9':
			case c >= 'a' && c <= 'z':
				kind = 1
			case c >= 'A' && c <= 'Z':
				kind = 2
			default:
				return false
			}
			if last >= 0 && kind != last {
				turns++
			}
			seen[kind], last = true, kind
		}
		return seen[0] && seen[1] && seen[2] && turns*3 >= len(v)
	}
}

// dotted is parts between dots, each of its length here or longer, that
// read as made up together.
func dotted(least ...int) func(string) bool {
	return func(v string) bool {
		if strings.Count(v, ".") != len(least)-1 {
			return false
		}
		parts := strings.Split(v, ".")
		for i, p := range parts {
			if len(p) < least[i] {
				return false
			}
		}
		return madeUp(0)(strings.Join(parts, ""))
	}
}

// inRuns is letters and digits in runs of these lengths, sep between them.
func inRuns(sep byte, ns ...int) func(string) bool {
	return func(v string) bool {
		parts := strings.Split(v, string(sep))
		return slices.EqualFunc(parts, ns, func(p string, n int) bool {
			return len(p) == n && strings.Trim(p, digits+letters) == ""
		})
	}
}

func upTo(n int) func(string) bool { return func(v string) bool { return len(v) <= n } }

func both(a, b func(string) bool) func(string) bool {
	return func(v string) bool { return a(v) && b(v) }
}

func oneOf(any ...func(string) bool) func(string) bool {
	return func(v string) bool {
		return slices.ContainsFunc(any, func(is func(string) bool) bool { return is(v) })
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

// tokenBytes is tokenByte of every byte.
var tokenBytes = func() (t [256]bool) {
	for c := range t {
		t[c] = tokenByte(byte(c))
	}
	return
}()

// vendorHead is the head of v, "" where v is no vendor's key as a whole.
func vendorHead(v string) string {
	if v == "" || v[0] >= 128 {
		return ""
	}
	for _, k := range vendorKeys().by[v[0]] {
		if rest, ok := strings.CutPrefix(v, k.head); ok && k.rest(rest) {
			return k.head
		}
	}
	return ""
}

// vendorKeySpans are the keys in s told by their vendor's head, and those
// that have a form and no head: a Telegram and a Discord bot's token, a
// Zhipu and an Ollama key, a private key's file in base64. One starts only
// where a word begins, so s is gone through once, and only what of it has
// leastKey of a key's characters on end is gone through by the byte.
func vendorKeySpans(s string) (found []span) {
	// the runs of a key's characters read last, with base64's and with dots
	var runs [2]struct{ from, to int }
	keys := vendorKeys()
	to := 0
	for i := 0; i < len(s); i++ {
		if i >= to {
			if i, to = keys.next(s, i); i == len(s) {
				break
			}
		}
		if !tokenBytes[s[i]] {
			continue
		}
		if alnumByte(s[i]) && (i == 0 || !tokenBytes[s[i-1]]) {
			if n, kind := issuedKey(s[i:]); n > 0 {
				found = append(found, span{i, i + n, kind, ByRule, 0, false, knownByUnknown, ""})
				i += n
				continue
			}
			if to := keys.at(s, i, &runs); to > 0 {
				found = append(found, span{i, to, "API_KEY", ByRule, 0, false, knownByUnknown, ""})
				i = to
				continue
			}
		}
		for i+1 < len(s) && tokenBytes[s[i+1]] { // no other word starts in it
			i++
		}
	}
	return found
}

// next is the first stretch of s[from:] that a key can start in: of no fewer
// than leastKey of chars; len(s) twice for none.
func (keys *vendorHeads) next(s string, from int) (int, int) {
	for from+leastKey <= len(s) {
		at := from + leastKey - 1
		for at >= from && keys.chars[s[at]] {
			at--
		}
		if at >= from { // nothing that long starts up to it
			from = at + 1
			continue
		}
		to := from + leastKey
		for to < len(s) && keys.chars[s[to]] {
			to++
		}
		return from, to
	}
	return len(s), len(s)
}

// issuedKey is how long the key s begins with is, and its kind, for the keys
// without a head of a vendor's own; 0 for none.
func issuedKey(s string) (int, string) {
	if s[0] <= '9' {
		if n := telegramToken(s); n > 0 {
			return n, "TOKEN"
		}
	}
	if len(s) > 32 && s[32] == '.' {
		if n := zhipuKey(s); n > 0 {
			return n, "API_KEY"
		}
	}
	switch s[0] {
	case 'M', 'N', 'O':
		return discordToken(s), "TOKEN"
	case 'L':
		return privateKeyInBase64(s), "PRIVATE_KEY"
	}
	return 0, ""
}

// at is the end of the vendor's key that starts at s[i], a letter or a digit;
// 0 for none.
func (keys *vendorHeads) at(s string, i int, runs *[2]struct{ from, to int }) int {
	c := s[i]
	// most words are told from every head by their second letter
	if i+1 == len(s) || keys.second[c]>>(s[i+1]&63)&1 == 0 {
		return 0
	}
	for j := range keys.by[c] {
		k := &keys.by[c][j]
		if !strings.HasPrefix(s[i:], k.head) {
			continue
		}
		from := i + len(k.head)
		to := from
		if k.also == "" {
			for to < len(s) && tokenByte(s[to]) {
				to++
			}
		} else {
			// a word begins at each / or . inside such a run, and a head
			// can be at each: the run's end is looked for once
			run := &runs[0]
			if k.also == dotsToo {
				run = &runs[1]
			}
			if from < run.from || from >= run.to {
				for to < len(s) && (tokenByte(s[to]) || strings.IndexByte(k.also, s[to]) >= 0) {
					to++
				}
				run.from, run.to = from, to
			}
			if to = run.to; to-from > longestInParts {
				continue
			}
		}
		for to > from && s[to-1] == '.' { // a sentence's, not the key's
			to--
		}
		if k.rest(s[from:to]) {
			return to
		}
	}
	return 0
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
// file named by its hash (d41d8c….bundle0123456789) doesn't have. Ollama's
// keys are the same with 24 characters, - and _ among them.
func zhipuKey(s string) int {
	if len(s) < 49 || s[32] != '.' || !hexParts(32)(s[:32]) {
		return 0
	}
	n := 33
	for n < len(s) && tokenByte(s[n]) {
		n++
	}
	rest := s[33:n]
	if !(len(rest) == 16 && unbroken(16)(rest) || len(rest) == 24 && madeUp(24)(rest)) ||
		strings.ToLower(rest) == rest || strings.ToUpper(rest) == rest {
		return 0
	}
	return n
}

// discordToken is how long the Discord bot token s begins with is, 0 for
// none: the bot's number in base64, when the token was made, and its
// signature, a dot between them.
func discordToken(s string) int {
	if s[0] < 'M' || s[0] > 'O' { // a digit is first in the number's base64
		return 0
	}
	n := 0
	for i, size := range [...][2]int{{23, 28}, {6, 7}, {27, 60}} {
		if i > 0 {
			if n == len(s) || s[n] != '.' {
				return 0
			}
			n++
		}
		from := n
		for n < len(s) && tokenByte(s[n]) {
			n++
		}
		if n-from < size[0] || n-from > size[1] {
			return 0
		}
		if i == 0 {
			if id, err := base64.RawURLEncoding.DecodeString(s[:n]); err != nil || strings.Trim(string(id), digits) != "" {
				return 0
			}
		}
	}
	return n
}

// privateKeyInBase64 is how long the private key's file in base64 that s
// begins with is, 0 for none: a kubeconfig's client-key-data, a Kubernetes
// secret's tls.key. A certificate's file in base64 stays, as it does when
// it isn't. One broken into lines, as base64 prints it, is masked whole.
func privateKeyInBase64(s string) int {
	if !strings.HasPrefix(s, "LS0tLS1CRUdJTiB") { // -----BEGIN and a space
		return 0
	}
	if len(s) < 60 {
		return 0
	}
	if text, err := base64.StdEncoding.DecodeString(s[:60]); err != nil || !strings.Contains(string(text), "PRIVATE KEY") {
		return 0
	}
	line := func(from int) int {
		to := from
		for to < len(s) && (alnumByte(s[to]) || strings.IndexByte(base64Too, s[to]) >= 0) {
			to++
		}
		return to - from
	}
	n := line(0)
	for width := n; ; {
		from := n
		if strings.HasPrefix(s[from:], "\r") {
			from++
		}
		if !strings.HasPrefix(s[from:], "\n") {
			return n
		}
		for from++; from < len(s) && (s[from] == ' ' || s[from] == '\t'); {
			from++
		}
		next := line(from)
		if next == 0 || next > width || from+next < len(s) && strings.IndexByte("\r\n\"'", s[from+next]) < 0 {
			return n
		}
		n = from + next
		if next < width { // the last one
			return n
		}
	}
}

// hookRules are the addresses that are secrets themselves: whoever has a
// chat webhook's posts to its chat. The part of the path that makes it one
// is masked, and the host stays, for the agent to know what it is. After
// them are the keys that have no head but stand in a form of their own.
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
	// an Azure storage or Cosmos account's key in its connection string
	{kind: "SECRET", re: lazyre.New(`AccountKey=([A-Za-z0-9+/]{86}==)`), markers: []string{"AccountKey="}},
	// the signature of an address that opens what it names for whoever has
	// it: an Azure SAS, a Logic App's or a flow's trigger
	{kind: "SECRET", re: lazyre.New(`[?&;]sig=([A-Za-z0-9%+/_-]{40,}={0,2})`), markers: []string{"sig="}, ok: madeUp(40)},
	// an Entra app's client secret
	{kind: "SECRET", re: lazyre.New(`[A-Za-z0-9_~.-]{3}\dQ~[A-Za-z0-9_~.-]{30,33}[A-Za-z0-9_~-]`), markers: []string{"Q~"}, bound: tokenCh + "~"},
	{kind: "TOKEN", re: lazyre.New(`[A-Za-z0-9]{14}\.atlasv1\.[A-Za-z0-9_=-]{60,}`), markers: []string{".atlasv1."}, bound: tokenCh}, // HCP Terraform
	{kind: "API_KEY", re: lazyre.New(`[A-Za-z0-9]{6}_[A-Za-z0-9]{29}_mmk`), markers: []string{"_mmk"}, bound: tokenCh},               // MaxMind
	// the sign-ins docker's config.json and an .npmrc keep: user:password
	// in base64
	{kind: "SECRET", re: lazyre.New(`(?:"auth"[ \t]*:[ \t]*"|_auth[ \t]*=[ \t]*"?)([A-Za-z0-9+/]{8,}={0,2})`),
		markers: []string{`"auth":`, `"auth" :`, "_auth=", "_auth ="}, bound: tokenCh, ok: basicSignIn},
	// a private JSON Web Key's own numbers; its x, y, n and e are public
	{kind: "PRIVATE_KEY", re: lazyre.New(`"(?:d|p|q|dp|dq|qi|k)"\s*:\s*"([A-Za-z0-9_-]{40,})"`), markers: []string{`"kty"`}},
	// PuTTY's key file, down to its Private-MAC
	{kind: "PRIVATE_KEY", re: lazyre.New(`Private-Lines: \d+\r?\n((?:[A-Za-z0-9+/=]+\r?\n)*[A-Za-z0-9+/=]{16,})`), markers: []string{"Private-Lines:"}},
}

// basicSignIn is whether v is a user and a password in base64.
func basicSignIn(v string) bool {
	text, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(v, "="))
	return err == nil && bytes.IndexByte(text, ':') > 0 &&
		!bytes.ContainsFunc(text, func(r rune) bool { return r < ' ' || r > '~' })
}

// headless are the rules of the keys with no head.
var headless = slices.Concat(hookRules, keyFormRules)

// vendorSpans are the keys, the chat addresses and the proxies' links in s.
func vendorSpans(s string) []span {
	found := slices.Concat(vendorKeySpans(s), keyFormSpans(s), proxyLinkSpans(s), nodeIDSpans(s))
	for _, r := range headless {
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
			out.WriteString(v[:min(4, len(v)/4)])
		}
		out.WriteString("…")
		at = f.end
	}
	out.WriteString(s[at:])
	return out.String()
}
