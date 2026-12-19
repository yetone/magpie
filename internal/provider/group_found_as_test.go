package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// foundAsHome is a sandbox HOME with models.dev's GLM-5 models as the
// catalog (zai's, and mistral's zai-glm-5-3-flash, which models.dev
// lists so), Qoder's and Qoder CN's plugin lists as qoder 0.2.108 gives
// them (gmodel named GLM-5.3, gfmodel GLM-5.3-Flash; Qoder CN's tagged
// "(Qoder)" as cxzlw's screenshot named it), and ps saved in order.
func foundAsHome(t *testing.T, ps ...Provider) {
	t.Helper()
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", "")
	models := func(ids ...string) map[string]any {
		out := map[string]any{}
		for _, id := range ids {
			out[id] = map[string]any{"id": id, "name": id}
		}
		return out
	}
	cat := map[string]any{
		"zai": map[string]any{"id": "zai", "models": models("glm-5.4", "glm-5.3", "glm-5.3-flash", "glm-5.3-flashx", "glm-5.3-flashx-legal", "glm-5.2")},
		// models.dev's mistral lists GLM-5.3-Flash as zai-glm-5-3-flash,
		// the spelling AutoClaw's group was listed by before
		"mistral": map[string]any{"id": "mistral", "models": models("zai-glm-5-3", "zai-glm-5-3-flash")},
		// and words routers and tiers go by, as models.dev lists them
		"router": map[string]any{"id": "router", "models": models("auto", "fast", "free", "glm-latest")},
	}
	b, _ := json.Marshal(cat)
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), b, 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)

	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const spec = "@magpie-community/opencode-qoder-auth"
	write("plugins.json", map[string]any{"plugins": []map[string]any{{"spec": spec}}})
	write("plugin-auth.json", map[string]any{
		"qoder":    map[string]any{"type": "api", "key": "qoder-key"},
		"qoder-cn": map[string]any{"type": "api", "key": "qoder-cn-key"},
	})
	qoder := func(id, name, flash string) plugin.Provider {
		return plugin.Provider{ID: id, Spec: spec, Name: name, NPM: agyTUINPM, Models: []plugin.Model{
			{ID: "ultimate", Name: "Ultimate", NPM: agyTUINPM},
			{ID: "gmodel", Name: "GLM-5.3", NPM: agyTUINPM},
			{ID: "gfmodel", Name: flash, NPM: agyTUINPM},
		}}
	}
	plugin.UseCached([]plugin.Provider{qoder("qoder", "Qoder", "GLM-5.3-Flash"), qoder("qoder-cn", "Qoder CN", "GLM-5.3-Flash(Qoder)")})
	t.Cleanup(func() { plugin.UseCached(nil) })
	for _, id := range []string{"qoder", "qoder-cn"} {
		if err := Save(Provider{ID: id, Models: []string{"ultimate", "gmodel", "gfmodel"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range ps {
		p.Name, p.Key, p.Chat = p.ID, "k", "http://127.0.0.1:1/v1"
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
}

// cxzlw on Discord: the Routing page had GLM-5.3 and GLM-5.3-Flash twice
// each, ZCode's, WorkBuddy's and CodeArts' in one group and Qoder's and
// Qoder CN's in another, and AutoClaw's two accounts in groups of their
// own (auto/zai-glm-5-3-flash, …): Qoder lists the models by codes
// (gmodel, gfmodel) that only their names tie to GLM, and AutoClaw puts
// "zai_" or "zaicoding_" in front of the model's id. Each is one group of
// its model now; a model that is another stays apart (GLM-5.3-FlashX-Legal
// is not GLM-5.3-Flash, Flash not GLM-5.3), as does an id whose name is no
// model models.dev knows (Qoder's Ultimate) or a router's word with no
// version (AutoClaw's zai_auto, though models.dev lists an auto). Every
// group is listed by an id of its own, and every id a group was listed by
// before is still served, by the group the model is in now. zrelay and
// wrelay stand in for ZCode and WorkBuddy, clawa and clawb for AutoClaw's
// two accounts, as their lists name the models.
func TestFoundGroupTakesAModelByItsNameOrTheMakerInFront(t *testing.T) {
	autoclaw := []string{"zai_auto", "zai_glm-5.4", "zaicoding_glm-5.3", "zai_glm-5.3-flash", "zai_glm-5.3-flashx-legal"}
	foundAsHome(t,
		Provider{ID: "zrelay", Models: []string{"GLM-5.4", "GLM-5.3", "GLM-5.3-Flash", "GLM-5.2"}},
		Provider{ID: "wrelay", Models: []string{"glm-5.4", "glm-5.3", "glm-5.3-flash", "glm-5.2"}},
		Provider{ID: "clawa", Models: autoclaw},
		Provider{ID: "clawb", Models: autoclaw},
	)
	want := map[string][]string{
		"auto-glm-5-4": {"zrelay/GLM-5.4", "wrelay/glm-5.4", "clawa/zai_glm-5.4", "clawb/zai_glm-5.4"},
		"auto-glm-5-3": {"zrelay/GLM-5.3", "wrelay/glm-5.3", "clawa/zaicoding_glm-5.3", "clawb/zaicoding_glm-5.3",
			"qoder/gmodel", "qoder-cn/gmodel"},
		"auto-glm-5-3-flash": {"zrelay/GLM-5.3-Flash", "wrelay/glm-5.3-flash", "clawa/zai_glm-5.3-flash", "clawb/zai_glm-5.3-flash",
			"qoder/gfmodel", "qoder-cn/gfmodel"},
		"auto-glm-5-3-flashx-legal": {"clawa/zai_glm-5.3-flashx-legal", "clawb/zai_glm-5.3-flashx-legal"},
		"auto-glm-5-2":              {"zrelay/GLM-5.2", "wrelay/glm-5.2"},
		"auto-zai-auto":             {"clawa/zai_auto", "clawb/zai_auto"},
		"auto-ultimate":             {"qoder/ultimate", "qoder-cn/ultimate"},
	}
	refs := map[string]string{
		"auto-glm-5-4": "auto/glm-5.4", "auto-glm-5-3": "auto/glm-5.3", "auto-glm-5-3-flash": "auto/glm-5.3-flash",
		"auto-glm-5-3-flashx-legal": "auto/glm-5.3-flashx-legal",
	}
	seen := map[string]string{}
	for _, g := range Groups() {
		if !g.Auto {
			continue
		}
		ms, ok := want[g.ID]
		if !ok {
			t.Errorf("a group %s (%s) of %v", g.ID, g.Ref(), g.Members)
			continue
		}
		got := slices.Clone(g.Members)
		slices.Sort(got)
		ms = slices.Clone(ms)
		slices.Sort(ms)
		if !slices.Equal(got, ms) {
			t.Errorf("%s: members %v, want %v", g.ID, got, ms)
		}
		if r := refs[g.ID]; r != "" && g.Ref() != r {
			t.Errorf("%s is listed as %s, want %s", g.ID, g.Ref(), r)
		}
		// one id a group, and that id is the group's
		if was, ok := seen[g.Ref()]; ok {
			t.Errorf("%s and %s are both listed as %s", was, g.ID, g.Ref())
		}
		seen[g.Ref()] = g.ID
		if c := CanonicalRef(g.Ref()); c != GroupPrefix+g.ID {
			t.Errorf("%s is listed as %s, which is %s", g.ID, g.Ref(), c)
		}
		delete(want, g.ID)
	}
	for id := range want {
		t.Errorf("no group %s", id)
	}

	for _, c := range [][2]string{
		{"qoder", "gmodel"}, {"qoder-cn", "gmodel"}, {"qoder-cn", "gfmodel"},
		{"clawa", "zai_glm-5.3-flash"}, {"clawa", "zai_glm-5.3-flashx-legal"}, {"clawa", "zai_auto"},
	} {
		wants := map[string]string{"gmodel": "auto-glm-5-3", "gfmodel": "auto-glm-5-3-flash", "zai_glm-5.3-flash": "auto-glm-5-3-flash",
			"zai_glm-5.3-flashx-legal": "auto-glm-5-3-flashx-legal", "zai_auto": "auto-zai-auto"}
		if got := AutoGroupOf(c[0], c[1]); got != wants[c[1]] {
			t.Errorf("AutoGroupOf(%s, %s) = %s, want %s", c[0], c[1], got, wants[c[1]])
		}
	}

	// the ids the groups were listed by before: an agent set to one is
	// served by the group the model is in now
	for id, gid := range map[string]string{
		"auto/gmodel": "auto-glm-5-3", "group/auto-gmodel": "auto-glm-5-3", "auto/gfmodel": "auto-glm-5-3-flash",
		"auto/zai-glm-5-3-flash": "auto-glm-5-3-flash", "group/auto-zai-glm-5-3-flash": "auto-glm-5-3-flash",
		"auto/zaicoding_glm-5.3": "auto-glm-5-3", "auto/zai_glm-5.4": "auto-glm-5-4",
		"auto/zai_glm-5.3-flashx-legal": "auto-glm-5-3-flashx-legal",
	} {
		p, m, ok := Resolve(id)
		if !ok {
			t.Errorf("%s isn't served", id)
			continue
		}
		if g := foundGroup(t, gid); !slices.Contains(g.Members, p.ID+"/"+m) {
			t.Errorf("%s goes to %s/%s, not a member of %s", id, p.ID, m, gid)
		}
	}
}

// Qoder alone, its groups of one off: an agent still on the group Qoder
// and Qoder CN made of gmodel, auto/gmodel, is served by Qoder's gmodel,
// as AutoStandIn serves a group that is gone with a provider; no group
// GLM-5.3 of one is there to take it.
func TestFormerFoundGroupOfANamedModelStandsIn(t *testing.T) {
	foundAsHome(t)
	// Qoder's and Qoder CN's alone: listed by the model, not by gmodel,
	// which is still the group's
	for id, ref := range map[string]string{"auto-glm-5-3": "auto/glm-5.3", "auto-glm-5-3-flash": "auto/glm-5.3-flash"} {
		g := foundGroup(t, id)
		if g.Ref() != ref {
			t.Errorf("%s is listed as %s, want %s", id, g.Ref(), ref)
		}
		if c := CanonicalRef(g.Ref()); c != GroupPrefix+id {
			t.Errorf("%s is %s", g.Ref(), c)
		}
	}
	for _, id := range []string{"auto/gmodel", "group/auto-gmodel", "auto/gfmodel"} {
		if p, m, ok := Resolve(id); !ok || p.ID != "qoder" && p.ID != "qoder-cn" || !strings.HasPrefix(m, "g") {
			t.Errorf("Resolve(%s) = %s %s %v", id, p.ID, m, ok)
		}
	}
	if err := Delete("qoder-cn"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"group/auto-gmodel", "group/auto-glm-5-3"} {
		if sid, ok := AutoStandIn(id); !ok || sid != "qoder/gmodel" {
			t.Errorf("AutoStandIn(%s) = %q %v, want qoder/gmodel", id, sid, ok)
		}
		if GoneAutoGroup(id) {
			t.Errorf("%s is told gone", id)
		}
	}
}

func TestMakerGlued(t *testing.T) {
	foundAsHome(t)
	for id, want := range map[string]string{
		"zai_glm-5.3-flash":        "glm-5.3-flash",
		"ZAI_GLM-5.3-Flash":        "glm-5.3-flash",
		"zaicoding_glm-5.3":        "glm-5.3",
		"zai_coding_glm-5.3":       "glm-5.3",
		"zai_glm-5.3-flashx-legal": "glm-5.3-flashx-legal",
		"zai_glm-5.3-flashx":       "glm-5.3-flashx",
		"zai_glm-5.3-flash@1m":     "glm-5.3-flash",
		"zai_auto":                 "", // a router's word, no model
		"zai_fast":                 "",
		"zai_glm-latest":           "",
		"zai_glm-9":                "",
		"glm-5.3-flash":            "", // nothing in front
		"zai-glm-5-3-flash":        "", // a dash: models.dev's own id
		"v2_glm-5.3":               "", // a version is no maker's name
		"qmodel_latest":            "",
		"dashscope_qmodel":         "",
	} {
		if got := makerGlued(id); got != want {
			t.Errorf("makerGlued(%s) = %q, want %q", id, got, want)
		}
	}
}

func TestNamedAs(t *testing.T) {
	foundAsHome(t)
	for _, c := range []struct{ pid, id, name, want string }{
		{"qoder", "gmodel", "GLM-5.3", "glm-5.3"},
		{"qoder", "gfmodel", "GLM-5.3-Flash", "glm-5.3-flash"},
		{"qoder-cn", "gfmodel", "GLM-5.3-Flash(Qoder)", "glm-5.3-flash"},
		{"qoder-cn", "gfmodel", "GLM-5.3-Flash (Qoder)", "glm-5.3-flash"},
		{"qoder", "gfmodel", "GLM 5.3 Flash", "glm-5.3-flash"},
		{"qoder", "gfmodel", "GLM-5.3-FlashX", "glm-5.3-flashx"},
		// another's tag is part of the name, and the name no model
		{"cursor", "gfmodel", "GLM-5.3-Flash(Qoder)", ""},
		{"qoder", "ultimate", "Ultimate", ""},
		{"qoder", "qmodel", "Auto", ""},
		{"qoder", "qmodel", "Fast (Qoder)", ""},
		{"qoder", "qmodel", "GLM Latest", ""},
		{"qoder", "gmodel", "", ""},
		{"qoder", "gmodel", "gmodel", ""},
		// an id models.dev knows keeps its own, whatever it is named
		{"relay", "glm-5.3-flash", "GLM-5.3", ""},
		{"relay", "glm-5.2", "GLM-5.3", ""},
	} {
		if got := namedAs(c.pid, c.id, c.name); got != c.want {
			t.Errorf("namedAs(%s, %s, %q) = %q, want %q", c.pid, c.id, c.name, got, c.want)
		}
	}
}
