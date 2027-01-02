package redact

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// hexKey and wordKey are n made-up characters, hex and of both cases with
// digits: put together here so that no scanner takes this file's for real.
func hexKey(n int) string {
	var b strings.Builder
	for i := 0; b.Len() < n; i++ {
		sum := sha256.Sum256([]byte("vendor key " + strconv.Itoa(i)))
		b.WriteString(hex.EncodeToString(sum[:]))
	}
	return b.String()[:n]
}

func wordKey(n int) string {
	var b strings.Builder
	for i := 0; b.Len() < n; i++ {
		sum := sha256.Sum256([]byte("vendor word " + strconv.Itoa(i)))
		b.WriteString(strings.NewReplacer("+", "", "/", "").Replace(base64.RawStdEncoding.EncodeToString(sum[:])))
	}
	return "aZ7" + b.String()[3:n]
}

func uuidKey() string {
	h := hexKey(32)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// vendorSamples are a key of each vendor, head and rest apart.
func vendorSamples() map[string]string {
	h, w := hexKey, wordKey
	return map[string]string{
		"nvapi-": w(20) + "-" + w(20) + "_" + w(22), "tvly-": "dev-" + w(32), "pplx-": w(48),
		"csk-": strings.ToLower(w(48)), "r8_": w(37), "fw_": w(24), "fc-": h(32),
		"AQ.": "Ab8RN6" + w(20) + "_" + w(20), "jina_": h(32) + w(28), "tgp_v1_": w(43),
		"sk_": h(48), "sk-lf-": uuidKey(), "ms-": uuidKey(), "lsv2_pt_": h(32) + "_" + h(10),
		"lsv2_sk_": h(32) + "_" + h(10), "e2b_": h(40), "bce-v3/ALTAK-": w(21) + "/" + h(40),
		"LTAI": w(20), "AKID": w(32), "AKLT": w(44), "ABSK": w(120) + "+/" + w(8) + "==",
		"bedrock-api-key-": w(200), "vcp_": w(56), "doo_v1_": h(64), "dor_v1_": h(64),
		"dapi": h(32) + "-2", "fo1_": w(43), "fm2_": w(80) + "/" + w(60) + "==", "HRKU-": "AA" + w(58),
		"pscale_tkn_": w(43), "sbp_": h(40), "sb_secret_": w(22) + "_" + w(8), "pul-": h(40),
		"hvs.": "CAESI" + w(90), "dp.pt.": w(43), "ntn_": w(46), "secret_": w(43),
		"lin_api_": w(40), "lin_oauth_": h(64), "figd_": w(20) + "-" + w(19), "dckr_pat_": w(27),
		"dckr_oat_": w(32), "PMAK-": h(24) + "-" + h(34), "phx_": w(43), "phs_": w(43),
		"glsa_": w(32) + "_" + h(8), "glc_": w(60) + "==", "whsec_": w(30) + "+" + w(8) + "=",
		"shpat_": h(32), "shpss_": h(32), "NRAK-": strings.ToUpper(w(27)), "glrt-": w(20),
		"glptt-": h(40), "xapp-": "1-A" + strings.ToUpper(w(10)) + "-123456789012-" + h(64),
		"xoxe-": "1-" + w(140), "xoxe.xoxp-": "1-" + w(140), "sntrys_": w(90) + "_" + w(43),
		"sntryu_": h(64), "rubygems_": h(48), "sgp_": h(16) + "_" + h(40),
		"ATATT3": w(180) + "=" + strings.ToUpper(h(8)), "ops_eyJ": w(300),

		"llx-": w(48), "flp_": w(46), "m0-": w(40), "mint_": w(24), "pa-": w(20) + "-" + w(22), "al-": w(43),
		"ak-": w(22), "as-": w(22), "rpa_": strings.ToUpper(w(40)), "apify_api_": w(36), "pcsk_": w(6) + "_" + w(63),
		"cpk_": h(32) + "." + h(32) + "." + w(32), "b10_": w(8) + "." + w(32), "ai71-api-": uuidKey(), "ctx7sk-": uuidKey(),
		"fk-": w(20) + "-" + w(43), "sgamp_": "user_" + w(26) + "_" + h(64), "wandb_v1_": w(27) + "_" + w(49),
		"amp_pat_": h(64) + "_" + h(8), "key_": h(64), "bu_": w(43), "bb_live_": w(27), "lov_": w(32), "luma-api-": w(36),
		"rlwy_acct_": w(43), "msk_": w(48), "cog_": strings.ToLower(w(52)), "apk_": "user_" + w(140),
		"api_org_": strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r - '0' + 'k'
			}
			return r
		}, w(34)),
		"LLM_": "1234567890123_" + w(43),

		"rnd_": w(32), "nfp_": w(36), "ddp_": w(36), "napi_": strings.ToLower(w(64)), "tskey-": "auth-" + w(17) + "-" + w(33),
		"GOCSPX-": w(28), "tk-us-": w(48), "CCDB1_": w(22) + "_" + w(40), "mdb_sa_sk_": w(40), "sha256~": w(43),
		"SWMTKN-1-": strings.ToLower(w(50)) + "-" + strings.ToLower(w(25)), "SWMKEY-1-": w(20) + "/" + w(22),
		"AGE-SECRET-KEY-PQ-1": strings.ToUpper(w(58)), "dt0": "c01." + strings.ToUpper(w(24)) + "." + strings.ToUpper(w(64)),
		"xaat-": uuidKey(), "amzn.mws.": uuidKey(),

		"ghs_": "1234567_" + w(36) + "." + w(300) + "." + w(342), "pat": w(14) + "." + h(64), "pat.": w(22) + "." + h(24) + "." + w(20),
		"pat-": "na1-" + uuidKey(), "re_": w(8) + "_" + w(24), "pk_": "12345678_" + strings.ToUpper(w(32)),
		"A3-": strings.ToUpper(w(6) + "-" + w(11) + "-" + w(5) + "-" + w(5) + "-" + w(5)), "API-": strings.ToUpper(w(26)),
		"sk_test_": w(99), "rk_test_": w(99), "sk_prod_": w(32), "sq0csp-": w(43), "EAAA": w(30) + "-" + w(29),
		"EAAC": w(180), "AKCp": w(69), "cmVmdGtu": w(56), "eyJrIjoi": w(92) + "==", "BSA": w(28), "cio": w(32), "4b1d": w(38),
		"ptr_": w(43) + "=", "oy2": strings.ToLower(w(43)), "ATBB": w(32), "ATCTT3xFfG": w(170) + "=" + strings.ToUpper(h(8)),
		"squ_": h(40), "shippo_live_": h(40), "ck_": h(40), "waka_": uuidKey(), "figo_": w(40), "tfp_": w(44), "CFPAT-": w(43),
		"CCIPAT_": w(22) + "_" + h(40), "pha_": w(43), "duffel_live_": w(43), "pdl_live_apikey_": strings.ToLower(w(26)) + "_" + w(22) + "_" + w(3),
		"sk.eyJ": w(80) + "." + w(22), "sl.": "u." + w(140), "ory_pat_": w(32), "polar_oat_": w(44), "signkey-": "prod-" + h(64),
		"xkeysib-": h(64) + "-" + w(16), "access-production-": uuidKey(), "RGAPI-": uuidKey(), "slk_": h(64), "s-s4t2ud-": h(64),
		"zpka_": h(32) + "_" + h(8), "cr-": h(58), "1000.": h(32) + "." + h(32), "VF.DM.": h(24) + "." + w(16),
		"CLOJARS_": h(60), "rdme_": strings.ToLower(w(70)), "mlsn.": h(64), "EZAK": w(54), "ramp_sec_": w(48), "secret-live-": w(35) + "=",
		"p8e-": strings.ToLower(w(32)), "ico-": w(32), "pnu_": w(36), "xau_": w(33), "FLWSECK-": h(32) + "-X", "FLWSECK_TEST-": h(12),
		"xnd_production_": w(64), "APP_USR-": "1234567890123456-010203-" + h(32) + "-123456789", "fio-u-": w(64), "aio_": w(28),
		"db-": w(29), "dub_": w(24), "tr_prod_": w(20), "GR1348941": w(20), "sm_pat_": w(16),
	}
}

// around is a key as it stands in a message, with no name before it.
var around = []string{
	"the key %s was refused",
	"%s",
	"用这个%s调用，不行就换",
	"it says `%s`.",
	"[\"%s\"]",
	"curl https://api.example.com/v1/models?x=%s&y=1",
	"one\n%s\ntwo",
}

// A key pasted into a message with no name before it went to the vendor as
// it was for each of these: only the oldest vendors' shapes were known.
func TestVendorKeysWithNoNameAreMasked(t *testing.T) {
	t.Cleanup(Forget)
	Forget()
	for head, rest := range vendorSamples() {
		key := head + rest
		for _, in := range around {
			in = strings.Replace(in, "%s", key, 1)
			out, n := Mask(in, Options{Secrets: true})
			if n == 0 || strings.Contains(unmarked(out), rest[len(rest)/2:]) {
				t.Errorf("%s…: %d masked, %q", head, n, out)
			}
			if got := Restore(out, false); got != in {
				t.Errorf("%s…: put back as %q, want %q", head, got, in)
			}
		}
		// a tool's output quoted as JSON inside the request's
		quoted, _ := json.Marshal(map[string]string{"text": "a\n" + key + "\nb"})
		body, _ := json.Marshal(map[string]any{"messages": []any{map[string]any{"role": "tool", "content": string(quoted)}}})
		if out, _ := MaskJSON(body, Options{Secrets: true}); strings.Contains(unmarked(string(out)), rest[len(rest)/2:]) {
			t.Errorf("%s…: in a tool's JSON %q", head, out)
		}
	}
}

// Keys with a form and no head, and the addresses that are secrets
// themselves: the part that makes them one is masked, the host stays.
func TestBotTokensAndWebhooksAreMasked(t *testing.T) {
	t.Cleanup(Forget)
	h, w := hexKey, wordKey
	bot := "7123456789:AA" + w(33)
	b64 := base64.StdEncoding.EncodeToString
	discordBot := base64.RawURLEncoding.EncodeToString([]byte("1234567890123456789")) + "." + w(6) + "." + w(38)
	azure := b64([]byte(w(64)))
	file := b64([]byte("-----BEGIN " + "RSA PRIVATE KEY-----\n" + w(64) + "\n" + w(64) + "\n-----END RSA PRIVATE KEY-----\n"))
	lines := file[:76] + "\n    " + file[76:152] + "\n    " + file[152:]
	jwk := w(43)
	putty := w(64) + "\r\n" + w(64) + "\r\n" + w(44)
	for _, c := range []struct{ in, gone, kept string }{
		{"the bot is " + bot, bot, "the bot is "},
		{"curl https://api.telegram.org/bot" + bot + "/getMe", bot, "https://api.telegram.org/bot"},
		{"Ollama 的 " + h(32) + "." + w(11) + "_" + w(12) + " 不行", h(32) + "." + w(11) + "_" + w(12), "不行"},
		{"DISCORD=" + discordBot, discordBot, "DISCORD="},
		{"the bot " + discordBot + ".", discordBot, "the bot "},
		{"智谱的 " + h(32) + "." + w(16) + " 不行", h(32) + "." + w(16), "不行"},
		{"https://discord.com/api/webhooks/123456789012345678/" + w(68), w(68), "https://discord.com/api/webhooks/123456789012345678/"},
		{"https://discordapp.com/api/v10/webhooks/1234567890123456789/" + w(68) + "?wait=true", w(68), "?wait=true"},
		{"https://hooks.slack.com/services/T01ABCDEFGH/B01ABCDEFGH/" + w(24), w(24), "https://hooks.slack.com/services/T01ABCDEFGH/B01ABCDEFGH/"},
		{"https://open.feishu.cn/open-apis/bot/v2/hook/" + uuidKey(), uuidKey(), "https://open.feishu.cn/open-apis/bot/v2/hook/"},
		{"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=" + uuidKey(), uuidKey(), "/cgi-bin/webhook/send?key="},
		{"https://oapi.dingtalk.com/robot/send?access_token=" + h(64), h(64), "/robot/send?access_token="},
		{"https://acme.webhook.office.com/webhookb2/3f0c1a52-7d3e-4b61-9a8f-2c5d7e90b1a4@8b2e6d10-15cf-4e7a-b3d9-60a1f4c87e25/IncomingWebhook/" + h(32) + "/3f0c1a52-7d3e-4b61-9a8f-2c5d7e90b1a4", h(32), "/IncomingWebhook/"},
		{"DefaultEndpointsProtocol=https;AccountName=acme;AccountKey=" + azure + ";EndpointSuffix=core.windows.net", azure, ";EndpointSuffix=core.windows.net"},
		{"https://acme.blob.core.windows.net/a/b.zip?sv=2026-01-01&se=2027-01-01&sr=b&sp=r&sig=" + w(43) + "%3D", w(43), "/a/b.zip?sv=2026-01-01&se=2027-01-01&sr=b&sp=r&sig="},
		{"az login says abc8Q~" + w(34) + " is wrong", w(34), " is wrong"},
		{"the token " + w(14) + ".atlasv1." + w(67) + " expired", w(67), " expired"},
		{"GeoIP " + w(6) + "_" + w(29) + "_mmk here", w(29), " here"},
		{`{"auths": {"ghcr.io": {"auth": "` + b64([]byte("acme:"+w(30))) + `"}}}`, b64([]byte("acme:" + w(30))), `{"auths": {"ghcr.io": {"auth": "`},
		{"//registry.npmjs.org/:_auth=" + b64([]byte("acme:"+w(20))) + "\n", b64([]byte("acme:" + w(20))), "//registry.npmjs.org/:_auth="},
		{"    client-key-data: " + file + "\n    x: 1", file, "    client-key-data: "},
		{"  tls.key: |\n    " + lines + "\n  y: 2", file[80:150], "\n  y: 2"},
		{`{"kty":"EC","crv":"P-256","x":"` + h(43) + `","d":"` + jwk + `"}`, jwk, h(43)},
		{"Private-Lines: 3\r\n" + putty + "\r\nPrivate-MAC: x", w(60), "\r\nPrivate-MAC: x"},
	} {
		out, n := Mask(c.in, Options{Secrets: true})
		if n != 1 || strings.Contains(out, c.gone) || !strings.Contains(out, c.kept) {
			t.Errorf("%q: %d masked, %q", c.in, n, out)
		}
		if got := Restore(out, false); got != c.in {
			t.Errorf("put back as %q, want %q", got, c.in)
		}
	}
}

// Names that begin as a vendor's keys do go as written: a masked model id
// or field's name is one the agent can't use.
func TestNamesLikeVendorKeysGoAsWritten(t *testing.T) {
	t.Cleanup(Forget)
	Forget()
	for _, in := range []string{
		"pplx-embed-context-v1-0.6b", "pplx-decider-flash-v1.3", "jina-embeddings-v3", "jina_embeddings_v3_multilingual_text_retrieval_2024",
		"fw_attention_kernel_size_2", "secret_name_for_the_database_connection_2", "secret_auth_storage",
		"ms-browser-extension", "ms-python.vscode-pylance-2024.12.1", "sk_buff_head_init", "task_" + hexKey(32),
		"fc_" + hexKey(48), "fc-cache-2.14.1", "AQ.Ab8RN6-not-a-real-key", "tvly-good-0001", "phc_" + wordKey(43),
		"hvs.example.com", "dapi_client_v2", "dapi-" + uuidKey(), "shpat_token", "whsec_test", "nvapi-your-key-here-1",
		"LTAI-key", "AKID/20261230/us-east-1", "glc_context_2", "e2b_code_interpreter", "vcr_cassettes_v2_dir",
		"sha256:" + hexKey(64), hexKey(32) + ".js", hexKey(32) + ".bundle0123456789", uuidKey(), "12345678:AAAA",
		"2026-12-30 10:08:00:AA", "https://hooks.slack.com/services", "https://discord.com/api/webhooks/",
		"https://github.com/acme/app/blob/" + hexKey(40) + "/hook.go",
		"napi_create_string_utf8_2", "napi_" + strings.Repeat("get_value_", 5) + "2", "rnd_state_2", "rnd_" + hexKey(32),
		"API-Reference-2026", "API-ERROR-1234", "pat-na1-token", "pat.example.com", "patterns.2026", "re_search_pattern_for_2",
		"re_compile_the_whole_expression_12", "sm_pat_name_1", "pa-IN", "al-Khwarizmi-2024-the-father-of-algebra-and-more", "ak-47",
		"as-a-service-2026-comparison-table", "BSA-Compliance-Report-2024-Final", "cio-dashboard-2024-q3-numbers-final",
		"key_0123456789", "key_" + uuidKey(), "db-migrations-2026-01-01-add-users", "cr-2026-01-01", "secret-santa-2026",
		"secret-key-base-for-production-2026", "sk_test_AbCd_2", "pk_live_" + wordKey(40), "access-sandbox-2", "tr_dev_environment_2",
		"tskey-auth-xxxxx", "GOCSPX-xxxx", "ptr_to_the_first_element_of_the_array_2", "st.session_state.the_value_2",
		"sl.example.com/2026", "1000.00", "1000.5.2", "cog_wheel_2", "dub_audio_track_2", "mint_condition_2", "msk_eu_1",
		"ory_kratos_2", "waka_time_2", "ico-sprite-2024", "fk-users-organization-id-2", "lov_columns_2", "bu_id_2",
		"oy2", "4b1dc0de" + hexKey(32), "EAAA" + strings.Repeat("A", 60),
		// public keys that hold the heads of Brave's and crates.io's keys
		"/BSACtIlpekte/sM9eQLS5L7o9lONDe/86c2emUj6tU=", "x/cioB4d9Kf2Lq7Xw+Zp3Rt8Vn5Ys1Gh6Jm=",
		"MTIzNDU2", "NODE_OPTIONS.x.y", "OpenAI.ChatCompletion.create",
		"call_" + wordKey(24), "msg_" + wordKey(24), "req_" + wordKey(24), "resp_" + hexKey(48), "toolu_" + wordKey(24),
		"run_" + wordKey(24), "chatcmpl-" + wordKey(29), "org-" + wordKey(24), "user_" + wordKey(27), "cs_live_" + wordKey(60),
		"pi_" + wordKey(24), "cus_" + wordKey(14), "price_" + wordKey(24),
		"AccountKey=<your-account-key>", "https://acme.example/a?sv=1&sig=abc", `"auth": "required"`, `"auth": "bWlzc2luZw=="`,
		`{"auth":"oauth2/pkce/flow"}`, "_auth=token", `{"kty":"EC","x":"` + wordKey(43) + `","y":"` + hexKey(43) + `"}`,
		"client-certificate-data: " + base64.StdEncoding.EncodeToString([]byte("-----BEGIN CERTIFICATE-----\n"+wordKey(120))),
		base64.StdEncoding.EncodeToString([]byte("-----BEGIN PUBLIC KEY-----\n" + wordKey(120))),
	} {
		if out, n := Mask("see "+in+" there", Options{Secrets: true}); n != 0 {
			t.Errorf("%q: %d masked, %q", in, n, out)
		}
	}
}

// A made-up key of the same form (Options.Shape) keeps a vendor's head, by
// which the agent knows whose key it is.
func TestVendorHeadStaysInAMadeUpKey(t *testing.T) {
	t.Cleanup(Forget)
	Forget()
	for _, head := range []string{"nvapi-", "lsv2_pt_", "sb_secret_", "ntn_", "PMAK-", "dckr_pat_"} {
		key := head + vendorSamples()[head]
		out, _ := Mask("the key "+key+" was refused", Options{Secrets: true, Shape: true})
		if !strings.HasPrefix(out, "the key "+head) || strings.Contains(out, key) || strings.Contains(out, "{{") {
			t.Errorf("%s…: %q", head, out)
		}
		if got := Restore(out, false); got != "the key "+key+" was refused" {
			t.Errorf("%s…: put back as %q", head, got)
		}
	}
}

// ScrubKeys is the same shapes for magpie's log, cut for good.
func TestScrubKeys(t *testing.T) {
	for head, rest := range vendorSamples() {
		if got, want := ScrubKeys("the key "+head+rest+" was refused"), "the key "+head+"… was refused"; got != want {
			t.Errorf("%s…: %q, want %q", head, got, want)
		}
	}
	in := "POST https://discord.com/api/webhooks/123456789012345678/" + wordKey(68) + ": 404"
	if got, want := ScrubKeys(in), "POST https://discord.com/api/webhooks/123456789012345678/aZ7"; !strings.HasPrefix(got, want) || !strings.HasSuffix(got, "…: 404") || strings.Contains(got, wordKey(68)) {
		t.Errorf("%q", got)
	}
	if in := "nothing here: pplx-embed-v1"; ScrubKeys(in) != in {
		t.Errorf("%q", ScrubKeys(in))
	}
}

// vendorKeySpans walks a run of a key's characters at once, and asks each kind
// of key only where its first characters can be. It finds what asking every
// kind at every word does, whatever two keys stand side by side.
func TestVendorKeysFoundWhereverTwoMeet(t *testing.T) {
	eachWord := func(s string) (found []span) {
		for i := 0; i < len(s); i++ {
			if !alnumByte(s[i]) || i > 0 && tokenByte(s[i-1]) {
				continue
			}
			n, kind := telegramToken(s[i:]), "TOKEN"
			if n == 0 {
				n, kind = zhipuKey(s[i:]), "API_KEY"
			}
			if n == 0 {
				n, kind = discordToken(s[i:]), "TOKEN"
			}
			if n == 0 {
				n, kind = privateKeyInBase64(s[i:]), "PRIVATE_KEY"
			}
			if n == 0 {
				var runs [2]struct{ from, to int }
				n, kind = max(vendorKeys().at(s, i, &runs)-i, 0), "API_KEY"
			}
			if n > 0 {
				found = append(found, span{i, i + n, kind, ByRule, 0, false, knownByUnknown, ""})
				i += n
			}
		}
		return found
	}
	discord := func(id string) string {
		return base64.RawURLEncoding.EncodeToString([]byte(id)) + "." + wordKey(6) + "." + wordKey(38)
	}
	keys := []string{
		"7123456789:AA" + wordKey(33), "91234567:AA" + wordKey(33), hexKey(32) + "." + wordKey(16),
		discord("1234567890123456789"), discord("4234567890123456789"), discord("9234567890123456789"),
		base64.StdEncoding.EncodeToString([]byte("-----BEGIN " + "RSA PRIVATE KEY-----\n" + wordKey(64) + "\n" + wordKey(64) + "\n-----END RSA PRIVATE KEY-----\n")),
	}
	for _, k := range keys {
		if len(vendorKeySpans(k)) != 1 {
			t.Fatalf("%.12s… is no key alone", k)
		}
	}
	for head, rest := range vendorSamples() {
		keys = append(keys, head+rest)
	}
	had := 0
	for _, a := range keys {
		for _, b := range keys {
			for _, by := range []string{"", " ", "-", "_", "x", "/", ".", ". ", "=", "é", "\n"} {
				for _, s := range []string{by + a + by + b + by, a + by + b} {
					got, want := vendorKeySpans(s), eachWord(s)
					if !slices.Equal(got, want) {
						t.Fatalf("%.12s… and %.12s… with %q: %v, want %v", a, b, by, got, want)
					}
					had += len(want)
				}
			}
		}
	}
	if had < 20000 {
		t.Errorf("only %d keys found", had)
	}
}

// A page an agent reads can hold a head over and over, each where a word
// begins inside one run of a key's characters. Read to the run's end at
// each, a megabyte of it held a request for minutes.
func TestHeadsOverAndOverAreReadOnce(t *testing.T) {
	for _, one := range []string{"pat.", "ABSK/", "sl.", "eyJrIjoi/", "LS0tLS1CRUdJTiBD/", "MTIz.", hexKey(32) + "."} {
		done := make(chan int, 1)
		go func() { done <- len(vendorKeySpans(strings.Repeat(one, 1<<20/len(one)))) }()
		select {
		case n := <-done:
			if n != 0 {
				t.Errorf("%s: %d found", one, n)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("%s: a megabyte of it isn't read in 30 seconds", one)
		}
	}
}

func BenchmarkVendorKeySpans(b *testing.B) {
	s := strings.Repeat("func (s *server) task_id(ctx context.Context) error { return s.fw_run(ctx, 12345) }\n", 12000)
	b.SetBytes(int64(len(s)))
	for b.Loop() {
		if len(vendorKeySpans(s)) != 0 {
			b.Fatal("found one")
		}
	}
}

// next stops at the first leastKey of a key's characters on end, wherever they
// are, and passes over what is shorter.
func TestVendorKeysAreLookedForInLongRuns(t *testing.T) {
	keys := vendorKeys()
	for n := range 2*leastKey + 2 {
		for long := leastKey - 2; long < 2*leastKey+2; long++ {
			for _, pre := range []string{strings.Repeat(" ", n), strings.Repeat("a ", n), strings.Repeat("a", leastKey-1) + strings.Repeat(" ", n+1)} {
				for _, after := range []string{"", " ", " abc ", strings.Repeat(" ", leastKey)} {
					s := pre + strings.Repeat("k", long) + after
					from, to := len(pre), len(pre)+long
					if long < leastKey {
						from, to = len(s), len(s)
					}
					if a, b := keys.next(s, 0); a != from || b != to {
						t.Fatalf("%q: %d to %d, want %d to %d", s, a, b, from, to)
					}
				}
			}
		}
	}
}

// No key is shorter than leastKey, and its first leastKey bytes are of chars:
// what vendorKeySpans passes over holds none, wherever a key stands.
func TestVendorKeysAreNoneTooShort(t *testing.T) {
	keys := vendorKeys()
	const letters = "k9Zt4Qw8Lm2Xv7Rb"
	shapes := []string{letters, hexKey(16), "0123456789012345", "abcdefghijklmnop", "aaaaaaaaaaaaaaaa", "A-b_C-d_E-f_G-h_", "a1.b2.c3.d4.e5.f", "a+1/b=2+c/3=d+4/"}
	heads := 0
	for _, by := range keys.by {
		for _, k := range by {
			heads++
			for n := 0; len(k.head)+n < leastKey; n++ {
				for _, x := range shapes {
					if k.rest(x[:n]) {
						t.Errorf("%s with %q is a key", k.head, x[:n])
					}
				}
			}
		}
	}
	if heads < 150 {
		t.Errorf("only %d heads", heads)
	}
	all := []string{"7123456789:AA" + wordKey(33), hexKey(32) + "." + wordKey(16)}
	for head, rest := range vendorSamples() {
		all = append(all, head+rest)
	}
	for _, key := range all {
		if len(key) < leastKey {
			t.Errorf("%.12s… has %d bytes", key, len(key))
			continue
		}
		for _, c := range []byte(key[:leastKey]) {
			if !keys.chars[c] {
				t.Errorf("%.12s… has %q", key, c)
			}
		}
		for n := range 2*leastKey + 2 {
			for _, pre := range []string{strings.Repeat(" ", n), strings.Repeat("a ", n), strings.Repeat(" ", n) + "ab "} {
				if got := vendorKeySpans(pre + key + " x"); len(got) != 1 || got[0].start != len(pre) {
					t.Fatalf("%.12s… after %q: %v", key, pre, got)
				}
			}
		}
	}
}
