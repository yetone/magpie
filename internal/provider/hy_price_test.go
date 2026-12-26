package provider

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// Tencent Hy's free models are priced at no cost and its previews at
// their release's price, as Tencent sold hy4-preview at hy4's; before,
// hy4-free, hy4-flash-free and hy4-preview came to Usage with tokens and
// no cost (lingran7031 on X), as no maker's catalog lists them. Another
// vendor's -free or -preview id no catalog prices stays unpriced, and a
// catalog that lists a preview itself keeps its own price.
func TestHyFreeAndPreviewPrice(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	// models.dev on 2026-12-21: Tencent's own API sells hy4, hy4-flash and
	// hy3, and no longer hy4-preview; OpenCode Zen serves hy4-flash-free at
	// $0; AiHubMix lists hy4-preview at a price of its own
	os.WriteFile(catalog.CachePath(), []byte(`{
	  "tencent-tokenhub":{"id":"tencent-tokenhub","models":{
	    "hy4":{"id":"hy4","canonical_model_id":"tencent/hy4","cost":{"input":0.834,"output":2.501,"cache_read":0.042}},
	    "hy4-flash":{"id":"hy4-flash","canonical_model_id":"tencent/hy4-flash","cost":{"input":0.07,"output":0.281,"cache_read":0.003}},
	    "hy3":{"id":"hy3","canonical_model_id":"tencent/hy3","cost":{"input":0.132,"output":0.528,"cache_read":0.033}},
	    "hy-mt3-pro":{"id":"hy-mt3-pro","cost":{"input":0.074,"output":0.295}}}},
	  "opencode":{"id":"opencode","models":{
	    "hy4-flash-free":{"id":"hy4-flash-free","canonical_model_id":"tencent/hy4-flash","cost":{"input":0,"output":0,"cache_read":0}}}},
	  "aihubmix":{"id":"aihubmix","models":{
	    "hy4-preview":{"id":"hy4-preview","cost":{"input":0.845,"output":2.535,"cache_read":0.04225}}}},
	  "zhipuai":{"id":"zhipuai","models":{
	    "glm-5":{"id":"glm-5","cost":{"input":1,"output":3.2,"cache_read":0.2}}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)

	for _, id := range []string{"hy4-free", "hy4-flash-free", "hy4free", "hy4flash-free", "hy3-free", "hy3-preview-free",
		"HY4-Flash-Free", " hy4-free ", "opencode/hy4-flash-free", "workbuddy/hy4flash-free"} {
		if pr, ok := MakerPrice(id); !ok || !zeroPrice(pr) {
			t.Errorf("MakerPrice(%q) = %+v, %v; want free, $0", id, pr, ok)
		}
	}
	for id, want := range map[string]catalog.Price{
		"hy4-preview":          {Input: 0.834, Output: 2.501, CacheRead: 0.042},
		"HY4-Preview":          {Input: 0.834, Output: 2.501, CacheRead: 0.042},
		"tencent/hy4-preview":  {Input: 0.834, Output: 2.501, CacheRead: 0.042},
		"hy4-flash-preview":    {Input: 0.07, Output: 0.281, CacheRead: 0.003},
		"hy3-preview":          {Input: 0.132, Output: 0.528, CacheRead: 0.033},
		"aihubmix/hy4-preview": {Input: 0.834, Output: 2.501, CacheRead: 0.042},
	} {
		pr, ok := MakerPrice(id)
		if !ok || pr.Input != want.Input || pr.Output != want.Output || pr.CacheRead != want.CacheRead {
			t.Errorf("MakerPrice(%q) = %+v, %v; want %+v", id, pr, ok, want)
		}
	}
	if got := PricedName("hy4-preview"); got != "hy4" {
		t.Errorf("PricedName(hy4-preview) = %q; want hy4", got)
	}
	// a provider with no list of its own, as a session file's call is
	// counted, prices the preview as hy4 too, and a relay that lists the
	// preview keeps its own price
	if pr, ok := (&Provider{ID: "some-relay"}).ListPrice("hy4-preview"); !ok || pr.Input != 0.834 {
		t.Errorf("relay ListPrice(hy4-preview) = %+v, %v; want hy4's $0.834", pr, ok)
	}
	aihubmix := Provider{ID: "aihubmix", Name: "AiHubMix", Catalog: "aihubmix"}
	if pr, ok := aihubmix.ListPrice("hy4-preview"); !ok || pr.Input != 0.845 {
		t.Errorf("AiHubMix ListPrice(hy4-preview) = %+v, %v; want its own $0.845", pr, ok)
	}
	// another vendor's -free and -preview, and Hy ids the rule doesn't
	// read: unpriced as before
	for _, id := range []string{"glm-5-preview", "glm-5-free", "kimi-k3-free", "deepseek-v4-preview", "mimo-hy4-free",
		"why4-free", "hy-free", "hy-mt3-preview", "hy4-preview-f", "hy4-free-trial-202609", "hy5-preview", "hyx-preview"} {
		if pr, ok := MakerPrice(id); ok {
			t.Errorf("MakerPrice(%q) = %+v; want unpriced", id, pr)
		}
	}
	if got := PricedName("glm-5-preview"); got != "glm-5-preview" {
		t.Errorf("PricedName(glm-5-preview) = %q", got)
	}
}
