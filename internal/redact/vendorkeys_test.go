package redact

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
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
	for _, c := range []struct{ in, gone, kept string }{
		{"the bot is " + bot, bot, "the bot is "},
		{"curl https://api.telegram.org/bot" + bot + "/getMe", bot, "https://api.telegram.org/bot"},
		{"智谱的 " + h(32) + "." + w(16) + " 不行", h(32) + "." + w(16), "不行"},
		{"https://discord.com/api/webhooks/123456789012345678/" + w(68), w(68), "https://discord.com/api/webhooks/123456789012345678/"},
		{"https://discordapp.com/api/v10/webhooks/1234567890123456789/" + w(68) + "?wait=true", w(68), "?wait=true"},
		{"https://hooks.slack.com/services/T01ABCDEFGH/B01ABCDEFGH/" + w(24), w(24), "https://hooks.slack.com/services/T01ABCDEFGH/B01ABCDEFGH/"},
		{"https://open.feishu.cn/open-apis/bot/v2/hook/" + uuidKey(), uuidKey(), "https://open.feishu.cn/open-apis/bot/v2/hook/"},
		{"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=" + uuidKey(), uuidKey(), "/cgi-bin/webhook/send?key="},
		{"https://oapi.dingtalk.com/robot/send?access_token=" + h(64), h(64), "/robot/send?access_token="},
		{"https://acme.webhook.office.com/webhookb2/3f0c1a52-7d3e-4b61-9a8f-2c5d7e90b1a4@8b2e6d10-15cf-4e7a-b3d9-60a1f4c87e25/IncomingWebhook/" + h(32) + "/3f0c1a52-7d3e-4b61-9a8f-2c5d7e90b1a4", h(32), "/IncomingWebhook/"},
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

func BenchmarkVendorKeySpans(b *testing.B) {
	s := strings.Repeat("func (s *server) task_id(ctx context.Context) error { return s.fw_run(ctx, 12345) }\n", 12000)
	b.SetBytes(int64(len(s)))
	for b.Loop() {
		if len(vendorKeySpans(s)) != 0 {
			b.Fatal("found one")
		}
	}
}
