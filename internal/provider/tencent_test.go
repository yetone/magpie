package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

const (
	tcPlanChat = "https://tokenhub.tencentmaas.com/plan/v3"
	tcPlanMsgs = "https://tokenhub.tencentmaas.com/plan/anthropic"
	// where Token Plan 个人版 was before Tencent moved it (ysm119)
	tcOldPlanChat = "https://api.lkeap.cloud.tencent.com/plan/v3"
	tcOldPlanMsgs = "https://api.lkeap.cloud.tencent.com/plan/anthropic"
	tcPlanKeys    = "https://console.cloud.tencent.com/tokenhub/tokenplan"
	tcPlanDocs    = "https://cloud.tencent.com/document/product/1823/130060"
	tcCNHost      = "https://tokenhub.tencentmaas.com"
	tcCNKeys      = "https://console.cloud.tencent.com/tokenhub/apikey"
	tcCNDocs      = "https://cloud.tencent.com/document/product/1823/130078"
	tcIntlHost    = "https://tokenhub-intl.tencentmaas.com"
	tcIntlKeys    = "https://console.tencentcloud.com/tokenhub/apikey"
	tcIntlDocs    = "https://www.tencentcloud.com/document/product/1300/78939"
)

// tcRegions are Tencent Cloud's three, as the three presets they were
// before (Jorben on Discord) gave them: the old id, the region it is now,
// and what a provider there is made with.
var tcRegions = []struct {
	old, region                string
	chat, responses, anthropic string
	catalog, keys, website     string
}{
	{"tencent-token-plan", "plan", tcPlanChat, tcPlanChat, tcPlanMsgs, "tencent-token-plan, tencent-tokenhub", tcPlanKeys, tcPlanDocs},
	{"tencent-tokenhub-cn", "cn", tcCNHost + "/v1", tcCNHost + "/v1", tcCNHost, "tencent-tokenhub", tcCNKeys, tcCNDocs},
	{"tencent-tokenhub", "intl", tcIntlHost + "/v1", tcIntlHost + "/v1", tcIntlHost, "tencent-tokenhub", tcIntlKeys, tcIntlDocs},
}

// Tencent Cloud is one preset (Jorben on Discord), its Token Plan and
// TokenHub's China and global pay as you go its regions, each as its own
// preset had it: the plan's sk-tp- endpoints under /plan with its own
// models, TokenHub's at its hosts with Responses, models.dev's
// tencent-tokenhub and no models given.
func TestTencentCloud(t *testing.T) {
	var tc []PresetDef
	for _, pr := range Presets() {
		if pr.Icon == "tencentcloud-color" {
			tc = append(tc, pr)
		}
	}
	if len(tc) != 1 || tc[0].ID != "tencent-cloud" || tc[0].Name != "Tencent Cloud" || tc[0].Kind != KindVendor || !tc[0].Hosts || tc[0].NoList || tc[0].NoKey {
		t.Fatalf("Tencent Cloud's presets: %+v", tc)
	}
	pr := &tc[0]
	if len(pr.Regions) != 4 {
		t.Fatalf("regions: %+v", pr.Regions)
	}
	for i, c := range tcRegions {
		r := pr.Regions[i]
		if r.ID != c.region || r.Chat != c.chat || r.Responses != c.responses || r.Anthropic != c.anthropic ||
			r.Catalog != c.catalog || r.KeysURL != c.keys || r.Website != c.website {
			t.Fatalf("region %d: %+v", i, r)
		}
		// the old id names the preset, and builds a provider at its region
		if Preset(c.old) == nil || Preset(c.old).ID != pr.ID {
			t.Fatalf("%s: %+v", c.old, Preset(c.old))
		}
		p, err := FromPreset(c.old)
		if err != nil {
			t.Fatal(err)
		}
		if p.ID != "tencent-cloud" || p.Preset != "tencent-cloud" || p.Chat != c.chat || p.Responses != c.responses || p.Anthropic != c.anthropic ||
			p.Catalog != c.catalog || p.KeysURL != c.keys || p.Website != c.website || p.Icon != "tencentcloud-color" {
			t.Fatalf("FromPreset(%s): %+v", c.old, p)
		}
		// as normalized, nothing moves
		if n := normalize(p); n.Catalog != c.catalog || n.KeysURL != c.keys || n.Website != c.website {
			t.Fatalf("normalized %s: %+v", c.old, n)
		}
	}
	// the default is the plan, as the add sheet's Tencent Cloud was
	p, _ := FromPreset("tencent-cloud")
	p = normalize(p)
	if p.Chat != tcPlanChat || p.Anthropic != tcPlanMsgs || p.Responses != tcPlanChat || p.Catalog != tcRegions[0].catalog || p.KeysURL != tcPlanKeys {
		t.Fatalf("default: %+v", p)
	}
	for _, id := range pr.Regions[0].Models {
		if id != strings.ToLower(id) {
			t.Fatalf("model ids are lowercase on the plan: %q", id)
		}
	}
	// before its list is fetched: the plan's models; a list it gave is
	// kept whole
	if got := p.planModels(nil); len(got) != len(pr.Regions[0].Models) || got[0].ID != "tc-code-latest" {
		t.Fatalf("plan's: %+v", got)
	}
	if got := p.planModels([]catalog.Model{{ID: "glm-5.3"}, {ID: "hy3"}}); len(got) != 2 || got[0].ID != "glm-5.3" {
		t.Fatalf("listed: %+v", got)
	}
	// pay as you go gives none of the plan's: its list is its own
	for _, old := range []string{"tencent-tokenhub", "tencent-tokenhub-cn"} {
		p, _ := FromPreset(old)
		if got := p.planModels(nil); got != nil {
			t.Fatalf("%s given the plan's models: %+v", old, got)
		}
	}
	// models.dev's tencent-tokenhub is still Tencent Cloud's logo
	if IconForCatalog("tencent-tokenhub") != "tencentcloud-color" {
		t.Fatal("tencent-tokenhub has no icon")
	}
	// an entry imported from another app is the preset at the region its
	// endpoints are, whichever API it was set up on
	for _, c := range tcRegions {
		var es []endpoints
		if c.region == "plan" {
			es = []endpoints{{anthropic: c.anthropic}, {chat: c.chat}}
		} else {
			es = []endpoints{{chat: c.chat + "/"}, {responses: c.responses}, {anthropic: c.anthropic}}
		}
		for _, e := range es {
			im, _ := imported("Tencent", "sk-x", e, nil)
			im = normalize(im)
			if im.Preset != "tencent-cloud" || im.Icon != "tencentcloud-color" || im.Catalog != c.catalog || im.KeysURL != c.keys {
				t.Fatalf("imported from %+v: %+v", e, im)
			}
			if got := slices.DeleteFunc([]string{im.Chat, im.Responses, im.Anthropic}, func(s string) bool { return s == "" }); !slices.Contains([]string{c.chat, c.responses, c.anthropic}, got[0]) {
				t.Fatalf("imported from %+v at %+v", e, im)
			}
		}
	}
	// a magpie://import link: Tencent Cloud at a region, an old link by
	// its old id, and an old id at another region, each where it says
	for _, c := range tcRegions {
		for _, link := range []string{
			"magpie://import?preset=tencent-cloud&region=" + c.region,
			"magpie://import?preset=" + c.old,
			"magpie://import?preset=tencent-tokenhub&region=" + c.region,
		} {
			p, err := ParseImport(link)
			if err != nil {
				t.Fatalf("%s: %v", link, err)
			}
			if p.Preset != "tencent-cloud" || p.Chat != c.chat || p.Responses != c.responses || p.Anthropic != c.anthropic ||
				p.Catalog != c.catalog || p.KeysURL != c.keys || p.Website != c.website {
				t.Fatalf("%s: %+v", link, p)
			}
		}
	}
}

// Token Plan 企业版 (#1574) is at TokenHub's hosts under /plan with chat
// completions, Responses and Anthropic messages: in China at the plan's
// region, which 个人版 is at too since Tencent moved it there (ysm119), in
// Singapore at a region of its own, each with its own models before a
// list: an entry imported at its endpoints, a link and a provider moved
// there in the editor each land on it, and TokenHub's pay as you go at
// the same hosts stays where it was.
func TestTencentCloudEnterprisePlan(t *testing.T) {
	pr := Preset("tencent-cloud")
	for _, c := range []struct{ region, host, keys, docs, catalog, first string }{
		{"plan", tcCNHost, tcPlanKeys, tcPlanDocs, "tencent-token-plan, tencent-tokenhub", "tc-code-latest"},
		{"enterprise-intl", tcIntlHost, "https://console.tencentcloud.com/tokenhub/tokenplan", "https://cloud.tencent.com/document/product/1823/130659", "", "auto"},
	} {
		var r *Region
		for i := range pr.Regions {
			if pr.Regions[i].ID == c.region {
				r = &pr.Regions[i]
			}
		}
		if r == nil || r.Chat != c.host+"/plan/v3" || r.Responses != c.host+"/plan/v3" || r.Anthropic != c.host+"/plan/anthropic" ||
			r.Catalog != c.catalog || r.KeysURL != c.keys || r.Website != c.docs ||
			len(r.Models) == 0 || r.Models[0] != c.first {
			t.Fatalf("%s: %+v", c.region, r)
		}
		for _, id := range r.Models {
			if id != strings.ToLower(id) {
				t.Fatalf("%s: model ids are lowercase: %q", c.region, id)
			}
		}
		for _, e := range []endpoints{{chat: r.Chat}, {responses: r.Responses}, {anthropic: r.Anthropic}} {
			im, _ := imported("Tencent", "sk-x", e, nil)
			im = normalize(im)
			if im.Preset != "tencent-cloud" || im.KeysURL != c.keys || im.Catalog != c.catalog {
				t.Fatalf("imported from %+v: %+v", e, im)
			}
			if got := im.regionOf(pr); got == nil || got.ID != c.region {
				t.Fatalf("imported from %+v at %+v", e, got)
			}
		}
		p, err := ParseImport("magpie://import?preset=tencent-cloud&region=" + c.region)
		if err != nil || p.Chat != r.Chat || p.Responses != r.Responses || p.Anthropic != r.Anthropic || p.KeysURL != c.keys {
			t.Fatalf("link: %v %+v", err, p)
		}
		if got := p.planModels(nil); len(got) != len(r.Models) || got[0].ID != c.first {
			t.Fatalf("%s's models: %+v", c.region, got)
		}
		// pay as you go at the same host moved here takes the plan's key
		// page, docs and default catalog
		q, _ := FromPreset("tencent-cloud")
		q.Chat, q.Responses, q.Anthropic, q.Catalog, q.KeysURL, q.Website = c.host+"/v1", c.host+"/v1", c.host, "tencent-tokenhub", "", ""
		if got := q.regionOf(pr); got == nil || got.ID == c.region {
			t.Fatalf("pay as you go at %+v", got)
		}
		q.Chat, q.Responses, q.Anthropic, q.Catalog = r.Chat, r.Responses, r.Anthropic, ""
		if n := normalize(q); n.KeysURL != c.keys || n.Website != r.Website || n.Catalog != c.catalog {
			t.Fatalf("moved to %s: %+v", c.region, n)
		}
	}
}

// A provider added under any of the three presets Tencent Cloud was keeps
// working with nothing done: its id, key, endpoints, models, catalog
// (names and prices), key page and docs as they were, the routing group
// naming it finding it, and the add sheet counting it as Tencent Cloud's;
// a save from the editor (which sends no key page or docs) keeps them,
// and moving it to another region takes that region's.
func TestTencentCloudOldPresetsKeepWorking(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	// providers.json as an older magpie wrote it
	old := `{"providers":[
{"id":"tencent-token-plan","name":"Tencent Cloud Token Plan","icon":"tencentcloud-color","preset":"tencent-token-plan","key":"sk-tp-plan",
 "chat":"` + tcOldPlanChat + `","anthropic":"` + tcOldPlanMsgs + `","models":["glm-5.3","hy3"],"website":"` + tcPlanDocs + `","keysUrl":"` + tcPlanKeys + `"},
{"id":"tencent-tokenhub-cn","name":"Tencent Cloud TokenHub (China)","icon":"tencentcloud-color","preset":"tencent-tokenhub-cn","key":"sk-cn",
 "chat":"` + tcCNHost + `/v1","responses":"` + tcCNHost + `/v1","anthropic":"` + tcCNHost + `","models":["hy3","deepseek-v4-pro"],"catalog":"tencent-tokenhub","website":"` + tcCNDocs + `","keysUrl":"` + tcCNKeys + `"},
{"id":"tencent-tokenhub","name":"Tencent Cloud TokenHub","icon":"tencentcloud-color","preset":"tencent-tokenhub","key":"sk-intl",
 "chat":"` + tcIntlHost + `/v1","responses":"` + tcIntlHost + `/v1","anthropic":"` + tcIntlHost + `","models":["hy3"],"catalog":"tencent-tokenhub","website":"` + tcIntlDocs + `","keysUrl":"` + tcIntlKeys + `"}],
"groups":[{"id":"hy","name":"Hy","members":["tencent-token-plan/hy3","tencent-tokenhub-cn/hy3","tencent-tokenhub/hy3"]}]}`
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{"tencent-token-plan": "sk-tp-plan", "tencent-tokenhub-cn": "sk-cn", "tencent-tokenhub": "sk-intl"}
	models := map[string][]string{"tencent-token-plan": {"glm-5.3", "hy3"}, "tencent-tokenhub-cn": {"hy3", "deepseek-v4-pro"}, "tencent-tokenhub": {"hy3"}}
	check := func(when string) {
		t.Helper()
		for _, c := range tcRegions {
			p, err := Find(c.old)
			if err != nil {
				t.Fatalf("%s: %s: %v", when, c.old, err)
			}
			if p.ID != c.old || p.Preset != "tencent-cloud" || p.Key != keys[c.old] || !slices.Equal(p.Models, models[c.old]) ||
				p.Chat != c.chat || p.Responses != c.responses || p.Anthropic != c.anthropic ||
				p.Catalog != c.catalog || p.KeysURL != c.keys || p.Website != c.website || p.Icon != "tencentcloud-color" {
				t.Fatalf("%s: %s: %+v", when, c.old, p)
			}
			// the plan's own models before its list, TokenHub none of them
			if got := p.planModels(nil); (c.region == "plan") != (len(got) > 0) {
				t.Fatalf("%s: %s's models: %+v", when, c.old, got)
			}
			// its region, as the editor shows it
			if r := p.regionOf(Preset(p.Preset)); r == nil || r.ID != c.region {
				t.Fatalf("%s: %s at %+v", when, c.old, r)
			}
		}
		// the routing group naming each by its id finds all three
		_, ms, ok := FindGroup(GroupPrefix + "hy")
		if !ok || len(ms) != 3 {
			t.Fatalf("%s: group: %v %+v", when, ok, ms)
		}
		for i, c := range tcRegions {
			if ms[i].Provider.ID != c.old || ms[i].Model != "hy3" || ms[i].Provider.Chat != c.chat {
				t.Fatalf("%s: member %d: %+v", when, i, ms[i])
			}
		}
	}
	check("read")
	// the editor's Save: the provider's own fields, no key page or docs
	for _, c := range tcRegions {
		p, _ := Find(c.old)
		p.Website, p.KeysURL = "", ""
		if err := Save(*p); err != nil {
			t.Fatal(err)
		}
	}
	check("saved")

	// a plan moved to pay as you go in the editor takes TokenHub's key
	// page, docs and catalog, and back again the plan's
	p, _ := Find("tencent-token-plan")
	p.Chat, p.Responses, p.Anthropic, p.Website, p.KeysURL = tcIntlHost+"/v1", tcIntlHost+"/v1", tcIntlHost, "", ""
	if n := normalize(*p); n.Catalog != "tencent-tokenhub" || n.KeysURL != tcIntlKeys || n.Website != tcIntlDocs {
		t.Fatalf("to pay as you go: %+v", n)
	}
	p, _ = Find("tencent-tokenhub-cn")
	p.Chat, p.Responses, p.Anthropic, p.Website, p.KeysURL = tcPlanChat, "", tcPlanMsgs, "", ""
	if n := normalize(*p); n.Catalog != tcRegions[0].catalog || n.KeysURL != tcPlanKeys || n.Website != tcPlanDocs {
		t.Fatalf("to the plan: %+v", n)
	}
	// a catalog the user gave stays wherever it is
	p.Catalog = "deepseek"
	if n := normalize(*p); n.Catalog != "deepseek" {
		t.Fatalf("own catalog: %q", n.Catalog)
	}
}

// TokenHub's /v1/models, as its docs show it, asked with the key as a
// Bearer: its language models are kept, the embedding one kept for
// /v1/embeddings, out of the chat models (#5339).
func TestTencentTokenHubList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer sk-test" {
			rw.WriteHeader(http.StatusUnauthorized)
			return
		}
		rw.Write([]byte(`{"object":"list","data":[
{"id":"hy3","object":"model","name":"Hy3","created":1783267200,"status":"online"},
{"id":"deepseek-v4-pro","object":"model","name":"DeepSeek-V4-Pro","created":1776960000,"status":"online"},
{"id":"kinfra-text-embedding-0.6b","object":"model","name":"KInfra Embedding","created":1776960000,"status":"online"}]}`))
	}))
	defer srv.Close()
	ms, _, err := catalog.FetchAt(context.Background(), srv.URL+"/v1", "sk-test", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if chat := catalog.Chat(ms); len(chat) != 2 || chat[0].ID != "hy3" || chat[1].ID != "deepseek-v4-pro" {
		t.Fatalf("%+v", ms)
	}
	if len(ms) != 3 || ms[2].ID != "kinfra-text-embedding-0.6b" || ms[2].Serves != catalog.ServesEmbedding {
		t.Fatalf("the embedding model: %+v", ms)
	}
}

// Tencent moved Token Plan 个人版 from api.lkeap.cloud.tencent.com to
// TokenHub's host (ysm119 on Discord, 11-02; product/1823/130060): a
// Tencent Cloud provider saved at the old endpoints is at the new ones,
// with the Responses API served there beside them, and at the plan's
// region; an endpoint the user gave a provider of no preset, or another
// API's they set, is left as it is. A key on 企业版 in China, a region
// now the plan's, is on the plan. An app still set up at the old host
// (Tencent's OpenClaw page gives it) is imported at the new one.
func TestTencentPlanMovedFromLkeap(t *testing.T) {
	pr := Preset("tencent-cloud")
	n := normalize(Provider{ID: "tc", Preset: "tencent-cloud", Chat: tcOldPlanChat, Anthropic: tcOldPlanMsgs, Key: "sk-tp-1"})
	if n.Chat != tcPlanChat || n.Responses != tcPlanChat || n.Anthropic != tcPlanMsgs {
		t.Fatalf("moved: %+v", n)
	}
	if r := n.regionOf(pr); r == nil || r.ID != "plan" {
		t.Fatalf("at %+v", r)
	}
	// as a hand-edited file may have it
	if n := normalize(Provider{ID: "tc", Preset: "tencent-token-plan", Chat: "HTTPS://api.lkeap.cloud.tencent.com/plan/v3/ "}); n.Chat != tcPlanChat || n.Responses != tcPlanChat || n.Anthropic != "" {
		t.Fatalf("written another way: %+v", n)
	}
	// Anthropic's alone: no other API is added
	if n := normalize(Provider{ID: "tc", Preset: "tencent-cloud", Anthropic: tcOldPlanMsgs}); n.Anthropic != tcPlanMsgs || n.Chat != "" || n.Responses != "" {
		t.Fatalf("messages alone: %+v", n)
	}
	// a Responses endpoint the user set stays theirs
	if n := normalize(Provider{ID: "tc", Preset: "tencent-cloud", Chat: tcOldPlanChat, Responses: "https://relay.example.com/v1"}); n.Chat != tcPlanChat || n.Responses != "https://relay.example.com/v1" {
		t.Fatalf("own Responses: %+v", n)
	}
	// a provider of no preset is asked where the user said
	if n := normalize(Provider{ID: "mine", Chat: tcOldPlanChat, Anthropic: tcOldPlanMsgs}); n.Chat != tcOldPlanChat || n.Responses != "" || n.Anthropic != tcOldPlanMsgs {
		t.Fatalf("own endpoints: %+v", n)
	}
	// keys on the China 企业版 region are on the plan's
	k := normalize(Provider{ID: "tc", Preset: "tencent-cloud", Chat: tcIntlHost + "/plan/v3", KeyPlan: "enterprise",
		Keys: []KeyAccount{{Key: "sk-tp-2", Plan: "enterprise"}, {Key: "sk-tp-3", Plan: "cn"}}})
	if k.KeyPlan != "plan" || k.Keys[0].Plan != "plan" || k.Keys[1].Plan != "cn" {
		t.Fatalf("key plans: %q %+v", k.KeyPlan, k.Keys)
	}
	if got := k.atKeyPlan(k.KeyPlan); got.Chat != tcCNHost+"/plan/v3" {
		t.Fatalf("a China 企业版 key asked at %s", got.Chat)
	}
	// another preset's key plan named so is its own
	if v := normalize(Provider{ID: "v", Preset: "volcengine", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3", KeyPlan: "enterprise"}); v.KeyPlan != "enterprise" {
		t.Fatalf("volcengine: %q", v.KeyPlan)
	}
	// an import link made when 企业版 China was a region of its own
	l, err := ParseImport("magpie://import?preset=tencent-cloud&region=enterprise")
	if err != nil || l.Chat != tcPlanChat || l.Anthropic != tcPlanMsgs {
		t.Fatalf("link to the old region: %+v %v", l, err)
	}
	// Tencent's OpenClaw page's baseUrl, imported from the app
	for _, e := range []endpoints{{chat: tcOldPlanChat}, {anthropic: tcOldPlanMsgs + "/"}} {
		im, _ := imported("TencentCloud_Token_Plan", "sk-tp-x", e, nil)
		if im.Preset != "tencent-cloud" || strings.Contains(im.Chat+im.Responses+im.Anthropic, "lkeap") || im.KeysURL != tcPlanKeys {
			t.Fatalf("imported from %+v: %+v", e, im)
		}
		if r := im.regionOf(pr); r == nil || r.ID != "plan" {
			t.Fatalf("imported from %+v at %+v", e, r)
		}
	}
}

// The plans' models are Tencent's model tables (big_yooooo on X, 11-28:
// the list was out of date): 130060's 通用 and Hy tables and 130659's
// 广州 one for China, 130659's 新加坡 one for Singapore, as updated
// 2026-11-25. A model Tencent took off (minimax-m2.7, 11-17) or takes off
// within two weeks (hy4-preview, deepseek-v4-flash-202605) is left out,
// and so are ids no table has any more.
func TestTencentPlanModelsAsDocumented(t *testing.T) {
	pr := Preset("tencent-cloud")
	want := map[string][]string{
		"plan": {"tc-code-latest", "auto", "hy4", "hy4-flash", "hy3",
			"glm-5.4", "glm-5.3", "glm-5.3-flash", "glm-5.3-flashx", "glm-5.2",
			"kimi-k3.1-pro", "kimi-k3.1-pro-highspeed", "kimi-k3", "kimi-k2.7-code", "kimi-k2.7-code-highspeed", "kimi-k2.6",
			"deepseek-v4.1-flash-1017", "deepseek-v4.1-flash", "deepseek-v4-pro", "deepseek-v4-pro-0813", "deepseek-v4-pro-202606",
			"minimax-m3.1-flash", "minimax-m3", "mimo-v2.6-pro", "mimo-v2.6-flash"},
		"enterprise-intl": {"auto", "hy4", "hy4-flash",
			"glm-5.3", "glm-5.3-flash", "glm-5.3-flashx", "glm-5.2",
			"kimi-k3.1-pro", "kimi-k3.1-pro-highspeed", "kimi-k3", "kimi-k2.7-code", "kimi-k2.7-code-highspeed",
			"deepseek-v4.1-flash-1017", "deepseek-v4.1-flash", "deepseek-v4-pro", "deepseek-v4-pro-0813", "deepseek-v4-pro-202606",
			"minimax-m3.1-flash", "minimax-m3", "mimo-v2.6-pro", "mimo-v2.6-flash"},
	}
	gone := []string{"hy4-preview", "minimax-m2.7", "deepseek-v4-flash-202605", "deepseek-v4-flash-0731", "glm-5.1", "glm-5"}
	got := map[string][]string{}
	for _, r := range pr.Regions {
		if r.Models != nil {
			got[r.ID] = r.Models
		}
	}
	if len(got) != len(want) {
		t.Fatalf("regions with models: %v", got)
	}
	for id, w := range want {
		if !slices.Equal(got[id], w) {
			t.Errorf("%s:\n got %q\nwant %q", id, got[id], w)
		}
		for _, g := range gone {
			if slices.Contains(got[id], g) {
				t.Errorf("%s still gives %s", id, g)
			}
		}
	}
	// Singapore sells less than China, never a model China hasn't
	for _, m := range got["enterprise-intl"] {
		if !slices.Contains(got["plan"], m) {
			t.Errorf("Singapore's %s isn't China's", m)
		}
	}
}

// The plan's own /models comes first: a list it answers is the
// provider's, whole, and the documented models stand in only when it
// answers none.
func TestTencentPlanListBeforeDocumented(t *testing.T) {
	azureHome(t)
	var lists bool
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/plan/v3/models" || !lists {
			http.NotFound(rw, r)
			return
		}
		rw.Write([]byte(`{"object":"list","data":[{"id":"glm-5.4","object":"model"},{"id":"hy5","object":"model"}]}`))
	}))
	defer srv.Close()
	p := Provider{ID: "tc", Name: "Tencent Cloud", Preset: "tencent-cloud", Key: "sk-tp-x",
		Chat: srv.URL + "/plan/v3", Responses: srv.URL + "/plan/v3", Anthropic: srv.URL + "/plan/anthropic"}
	if r := p.regionOf(Preset("tencent-cloud")); r == nil || r.ID != "plan" {
		t.Fatalf("at %+v", r)
	}
	ids := func(ms []catalog.Model) (out []string) {
		for _, m := range ms {
			out = append(out, m.ID)
		}
		return out
	}
	// none listed (a 404): the fetch fails, and the plan's documented
	// models stand in
	if ms, err := p.Fetch(context.Background()); err == nil {
		t.Logf("no list: fetch gave %v", ids(ms))
	}
	if got := ids(p.planModels(nil)); len(got) == 0 || got[0] != "tc-code-latest" || !slices.Contains(got, "glm-5.4") || slices.Contains(got, "hy4-preview") {
		t.Fatalf("documented: %v", got)
	}
	lists = true
	ms, err := p.Fetch(context.Background())
	if err != nil || !slices.Equal(ids(catalog.Chat(ms)), []string{"glm-5.4", "hy5"}) {
		t.Fatalf("listed: %v %v", ids(ms), err)
	}
}
