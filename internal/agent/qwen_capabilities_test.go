package agent

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// qwenCapsHome is a home with one provider, id, whose list gave ms, and a
// qwen CLI of the version: the agent and its settings.json. Vision is off,
// so a model that takes no images is not said to.
func qwenCapsHome(t *testing.T, version, id string, ms []catalog.Model) (*Agent, string) {
	t.Helper()
	home := syncHome(t)
	qwenPinVersion(t, version)
	was := provider.Described
	provider.Described = func() bool { return false }
	t.Cleanup(func() { provider.Described = was })
	base := "https://" + id + ".example/v1"
	var ids []string
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	if err := provider.Save(provider.Provider{ID: id, Name: id, Chat: base, Key: "k", Models: ids}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(id, base, ms); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".qwen", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	a := qwen(home)
	if a.Path != path {
		t.Fatalf("path %s, want %s", a.Path, path)
	}
	return a, path
}

// qwen1xModels are providers.magpie's models in the file, by id.
func qwen1xModels(t *testing.T, path string) map[string]map[string]any {
	t.Helper()
	mp, _, _ := qwen1xFile(t, path)
	if mp == nil {
		t.Fatalf("no providers.magpie:\n%s", readFile(path))
	}
	out := map[string]map[string]any{}
	ms, _ := mp["models"].([]any)
	for _, m := range ms {
		e := m.(map[string]any)
		id, _ := e["model"].(string)
		out[id] = e
	}
	return out
}

// qwenEditFile changes settings.json by hand, as a user does in a text
// editor: change gets the whole document.
func qwenEditFile(t *testing.T, path string, change func(doc map[string]any)) {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(readFile(path)), &doc); err != nil {
		t.Fatal(err)
	}
	change(doc)
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// qwen1xEditModel changes magpie's model id in providers.magpie by hand.
func qwen1xEditModel(t *testing.T, path, id string, change func(m map[string]any)) {
	t.Helper()
	found := false
	qwenEditFile(t, path, func(doc map[string]any) {
		mp := doc["providers"].(map[string]any)["magpie"].(map[string]any)
		for _, m := range mp["models"].([]any) {
			if m := m.(map[string]any); m["model"] == id {
				change(m)
				found = true
			}
		}
	})
	if !found {
		t.Fatalf("model %s not in %s", id, path)
	}
}

// qwenEditEntry changes magpie's modelProviders.openai entry id by hand.
func qwenEditEntry(t *testing.T, path, id string, change func(m map[string]any)) {
	t.Helper()
	found := false
	qwenEditFile(t, path, func(doc map[string]any) {
		for _, m := range doc["modelProviders"].(map[string]any)["openai"].([]any) {
			if m := m.(map[string]any); m["id"] == id && m["envKey"] == qwenEnvKey {
				change(m)
				found = true
			}
		}
	})
	if !found {
		t.Fatalf("entry %s not in %s", id, path)
	}
}

// qwen1xRead reads a model's capabilities as Qwen Code 1.x's parser does
// (parseCapabilities and parseThinkingCapabilities in
// packages/core/src/provider/custom/parser.ts, v1.0.0-preview.2): whether
// it takes images, whether it thinks (thinking.modes has a member), and
// the effort levels offered. Anything the parser raises an issue for fails
// the test, since one issue makes 1.x leave the whole provider out.
func qwen1xRead(t *testing.T, id string, m map[string]any) (vision, thinks bool, levels []string) {
	t.Helper()
	all := []string{"low", "medium", "high", "xhigh", "max"}
	raw, has := m["capabilities"]
	if !has {
		return false, false, nil
	}
	caps, ok := raw.(map[string]any)
	if !ok {
		t.Fatalf("%s: capabilities %v is no object", id, raw)
	}
	for k := range caps {
		if !slices.Contains([]string{"tools", "vision", "cacheControl", "thinking"}, k) {
			t.Errorf("%s: capabilities.%s is no field of 1.x's", id, k)
		}
	}
	if v, has := caps["vision"]; has {
		if vision, ok = v.(bool); !ok {
			t.Errorf("%s: vision %v is no boolean", id, v)
		}
	}
	rawTh, has := caps["thinking"]
	if !has {
		return vision, false, nil
	}
	th, ok := rawTh.(map[string]any)
	if !ok {
		t.Fatalf("%s: thinking capability must be an object, is %v", id, rawTh)
	}
	list := func(k string, allowed []string) ([]string, bool) {
		v, has := th[k]
		if !has {
			return nil, false
		}
		xs, ok := v.([]any)
		if !ok {
			t.Errorf("%s: thinking.%s must be an array, is %v", id, k, v)
			return nil, true
		}
		var out []string
		for _, x := range xs {
			s, _ := x.(string)
			if !slices.Contains(allowed, s) {
				t.Errorf("%s: thinking.%s has %v, 1.x takes %v", id, k, x, allowed)
			} else if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
		return out, true
	}
	modes, hasModes := list("modes", []string{"enabled", "adaptive"})
	if !hasModes {
		t.Errorf("%s: thinking.modes is required for object configuration", id)
	}
	for _, k := range []string{"mode", "supportsBudget"} {
		if _, has := th[k]; has {
			t.Errorf("%s: thinking.%s has been removed", id, k)
		}
	}
	explicit, hasLevels := list("supportedEffortLevels", all)
	supports := hasLevels && len(explicit) > 0
	if v, has := th["supportsEffort"]; has {
		if supports, ok = v.(bool); !ok {
			t.Errorf("%s: thinking.supportsEffort must be a boolean, is %v", id, v)
		}
	}
	if len(explicit) > 0 && !supports {
		t.Errorf("%s: supportedEffortLevels requires supportsEffort to be true", id)
	}
	switch {
	case !supports:
	case len(explicit) > 0:
		levels = explicit
	default:
		levels = all
	}
	return vision, len(modes) > 0, levels
}

// yetone on #8363: magpie wrote a Qwen Code 1.x model as model,
// displayName and contextWindow, so 1.x, which reads what a model takes
// from models[].capabilities and has built-in answers for Alibaba's models
// alone, gave every model of magpie's vision false and thinking off. Each
// model now says it: capabilities.vision when it takes images, and
// capabilities.thinking when it thinks, with the levels 1.x names (low,
// medium, high, xhigh, max; a vendor's light and extra_high as low and
// xhigh; none, minimal, ultra and other words left out). A model that
// neither sees nor thinks has no capabilities, as before. A sync writes
// nothing while they are unchanged.
func TestQwen1xModelsCarryCapabilities(t *testing.T) {
	ms := []catalog.Model{
		{ID: "see", Name: "See", Context: 200000, Images: true, InputModalities: []string{"text", "image"},
			Efforts: []string{"max", "ultra", "LOW", "low", "none", "persistent", "High", "minimal", "xhigh", "medium"}},
		{ID: "two", Name: "Two", Efforts: []string{"high", "low", "high"}, InputModalities: []string{"text"}},
		{ID: "alias", Name: "Alias", Efforts: []string{"extra_high", "Light"}},
		// thinks with a switch alone
		{ID: "switch", Name: "Switch", Reasoning: true, InputModalities: []string{"text"}},
		// thinks at levels 1.x has no name for
		{ID: "odd", Name: "Odd", Efforts: []string{"minimal", "ultra"}},
		{ID: "eyes", Name: "Eyes", Images: true},
		{ID: "plain", Name: "Plain", Context: 8192, InputModalities: []string{"text"}},
		{ID: "unsaid", Name: "Unsaid"},
	}
	a, path := qwenCapsHome(t, "1.0.0-preview.2", "qc", ms)
	if err := a.Apply("model", "magpie/qc/see"); err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		vision, thinks bool
		levels         []string
	}{
		"qc/see":    {true, true, []string{"low", "medium", "high", "xhigh", "max"}},
		"qc/two":    {false, true, []string{"low", "high"}},
		"qc/alias":  {false, true, []string{"low", "xhigh"}},
		"qc/switch": {false, true, nil},
		"qc/odd":    {false, true, nil},
		"qc/eyes":   {true, false, nil},
		"qc/plain":  {false, false, nil},
		"qc/unsaid": {false, false, nil},
	}
	got := qwen1xModels(t, path)
	for id, w := range want {
		m, ok := got[id]
		if !ok {
			t.Errorf("%s is not in models[]: %v", id, got)
			continue
		}
		vision, thinks, levels := qwen1xRead(t, id, m)
		if vision != w.vision || thinks != w.thinks || !slices.Equal(levels, w.levels) {
			t.Errorf("%s: 1.x reads vision %v, thinking %v, levels %v; want %v, %v, %v\n%v", id, vision, thinks, levels, w.vision, w.thinks, w.levels, m["capabilities"])
		}
	}
	for _, id := range []string{"qc/plain", "qc/unsaid"} {
		if c, has := got[id]["capabilities"]; has {
			t.Errorf("%s: capabilities %v, want none", id, c)
		}
	}
	// the members as Qwen Code's own preset installer writes them
	// (buildModelEntry in packages/core/src/provider/presets/install.ts)
	if b, _ := json.Marshal(got["qc/see"]["capabilities"]); !sameJSONText(t, string(b), `{"vision":true,"thinking":{"modes":["enabled"],"supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh","max"]}}`) {
		t.Errorf("see's capabilities: %s", b)
	}
	if b, _ := json.Marshal(got["qc/switch"]["capabilities"]); !sameJSONText(t, string(b), `{"thinking":{"modes":["enabled"]}}`) {
		t.Errorf("switch's capabilities: %s", b)
	}
	if got["qc/see"]["contextWindow"] != float64(200000) || got["qc/see"]["displayName"] == nil {
		t.Errorf("see lost its window or name: %v", got["qc/see"])
	}

	b, _ := os.ReadFile(path)
	st, _ := os.Stat(path)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if b2, _ := os.ReadFile(path); !bytes.Equal(b, b2) {
		t.Errorf("sync wrote with nothing changed:\n%s\n%s", b, b2)
	}
	if st2, _ := os.Stat(path); !st2.ModTime().Equal(st.ModTime()) {
		t.Error("sync touched the file with nothing changed")
	}

	// the plain model learns images and levels, and the user says in
	// magpie that two takes no reasoning ask: the next sync writes both
	for i := range ms {
		if ms[i].ID == "plain" {
			ms[i].Images, ms[i].InputModalities = true, []string{"text", "image"}
			ms[i].Efforts = []string{"medium"}
		}
	}
	if err := catalog.SaveLive("qc", "https://qc.example/v1", ms); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelReasonless("qc/two", true); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	got = qwen1xModels(t, path)
	if vision, thinks, levels := qwen1xRead(t, "qc/plain", got["qc/plain"]); !vision || !thinks || !slices.Equal(levels, []string{"medium"}) {
		t.Errorf("plain after the change: vision %v, thinking %v, levels %v", vision, thinks, levels)
	}
	if _, thinks, _ := qwen1xRead(t, "qc/two", got["qc/two"]); thinks {
		t.Errorf("two still thinks for 1.x after Reasonless: %v", got["qc/two"])
	}
	if vision, thinks, _ := qwen1xRead(t, "qc/see", got["qc/see"]); !vision || !thinks {
		t.Errorf("see lost its capabilities when plain changed: %v", got["qc/see"])
	}
}

// A capabilities.vision or capabilities.thinking the user wrote by hand on
// one of magpie's models stays through a sync, while what magpie wrote
// follows the catalog. The user's word in magpie on the same model is
// written over theirs, and a value of a type 1.x refuses is not kept.
func TestQwen1xKeepsWhatTheUserWrote(t *testing.T) {
	ms := []catalog.Model{
		{ID: "see", Name: "See", Images: true, InputModalities: []string{"text", "image"}, Efforts: []string{"low", "medium", "high"}},
		{ID: "plain", Name: "Plain", InputModalities: []string{"text"}},
		{ID: "lvl", Name: "Lvl", Efforts: []string{"low", "high"}, InputModalities: []string{"text"}},
		{ID: "bad", Name: "Bad", Efforts: []string{"low"}, InputModalities: []string{"text"}},
	}
	a, path := qwenCapsHome(t, "1.0.0-preview.2", "qk", ms)
	if err := a.Apply("model", "magpie/qk/see"); err != nil {
		t.Fatal(err)
	}
	own := map[string]any{"modes": []string{"adaptive"}, "supportsEffort": true, "supportedEffortLevels": []string{"high"}}
	qwen1xEditModel(t, path, "qk/see", func(m map[string]any) {
		m["capabilities"] = map[string]any{"vision": false, "thinking": own}
	})
	qwen1xEditModel(t, path, "qk/plain", func(m map[string]any) {
		m["capabilities"] = map[string]any{"vision": true}
	})
	qwen1xEditModel(t, path, "qk/bad", func(m map[string]any) {
		m["capabilities"] = map[string]any{"vision": "yes", "thinking": true}
	})
	// the catalog moves on: lvl now sees and has another level
	ms[2].Images, ms[2].InputModalities = true, []string{"text", "image"}
	ms[2].Efforts = []string{"low", "high", "max"}
	if err := catalog.SaveLive("qk", "https://qk.example/v1", ms); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
	}
	// and a sync with the user's values in place writes nothing
	b, _ := os.ReadFile(path)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if b2, _ := os.ReadFile(path); !bytes.Equal(b, b2) {
		t.Errorf("sync wrote with nothing changed:\n%s\n%s", b, b2)
	}
	got := qwen1xModels(t, path)
	seeCaps, _ := got["qk/see"]["capabilities"].(map[string]any)
	if v, has := seeCaps["vision"]; !has || v != false {
		t.Errorf("see's vision %v (there %v), want the user's false", v, has)
	}
	if b, _ := json.Marshal(seeCaps["thinking"]); !sameJSONText(t, string(b), `{"modes":["adaptive"],"supportsEffort":true,"supportedEffortLevels":["high"]}`) {
		t.Errorf("see's thinking %s, want the user's", b)
	}
	if vision, thinks, _ := qwen1xRead(t, "qk/plain", got["qk/plain"]); !vision || thinks {
		t.Errorf("plain: vision %v, thinking %v; want the user's vision and no thinking: %v", vision, thinks, got["qk/plain"])
	}
	// magpie's own on lvl follows the catalog
	if vision, thinks, levels := qwen1xRead(t, "qk/lvl", got["qk/lvl"]); !vision || !thinks || !slices.Equal(levels, []string{"low", "high", "max"}) {
		t.Errorf("lvl: vision %v, thinking %v, levels %v; want magpie's new ones", vision, thinks, levels)
	}
	// a string for vision and a boolean for thinking are magpie's to mend
	if vision, thinks, levels := qwen1xRead(t, "qk/bad", got["qk/bad"]); vision || !thinks || !slices.Equal(levels, []string{"low"}) {
		t.Errorf("bad: vision %v, thinking %v, levels %v; want magpie's", vision, thinks, levels)
	}

	// the user says in magpie that see takes images: that is written over
	// the file's vision, and their thinking stays
	yes := true
	if err := provider.SetModelImage("qk/see", &yes); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	got = qwen1xModels(t, path)
	seeCaps, _ = got["qk/see"]["capabilities"].(map[string]any)
	if seeCaps["vision"] != true {
		t.Errorf("see's vision %v after Images was set in magpie, want true", seeCaps["vision"])
	}
	if b, _ := json.Marshal(seeCaps["thinking"]); !sameJSONText(t, string(b), `{"modes":["adaptive"],"supportsEffort":true,"supportedEffortLevels":["high"]}`) {
		t.Errorf("see's thinking %s after Images was set, want the user's still", b)
	}
	// and that it takes no reasoning ask: their thinking goes too
	if err := provider.SetModelReasonless("qk/see", true); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	got = qwen1xModels(t, path)
	if vision, thinks, _ := qwen1xRead(t, "qk/see", got["qk/see"]); !vision || thinks {
		t.Errorf("see after Reasonless: vision %v, thinking %v: %v", vision, thinks, got["qk/see"])
	}
}

// Qwen Code 0.x reads what a model takes from its entry's
// generationConfig.modalities ({image, pdf, audio, video}) and, with none,
// guesses from the model's name, text only for a name it doesn't know
// (defaultModalities in packages/core/src/core/modalityDefaults.ts,
// 0.29.1). magpie wrote the window alone. Each entry now says the kinds
// its model takes: image when it sees, and the pdf, audio and video its
// source listed; {} for a model known to take text alone; nothing where
// its input isn't known, which leaves 0.x its guess. One the user wrote by
// hand stays through a sync.
func TestQwenEntriesCarryModalities(t *testing.T) {
	ms := []catalog.Model{
		{ID: "all", Name: "All", Context: 1000000, Images: true, InputModalities: []string{"text", "video", "image", "audio", "pdf"}},
		{ID: "eyes", Name: "Eyes", Images: true},
		{ID: "paper", Name: "Paper", InputModalities: []string{"text", "pdf"}},
		{ID: "text", Name: "Text", Context: 8192, InputModalities: []string{"text"}},
		{ID: "unsaid", Name: "Unsaid", Context: 4096},
		{ID: "bare", Name: "Bare"},
	}
	a, path := qwenCapsHome(t, "0.29.1", "qm", ms)
	if err := a.Apply("model", "magpie/qm/all"); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"qm/all":    `{"contextWindowSize":1000000,"modalities":{"image":true,"pdf":true,"audio":true,"video":true}}`,
		"qm/eyes":   `{"modalities":{"image":true}}`,
		"qm/paper":  `{"modalities":{"pdf":true}}`,
		"qm/text":   `{"contextWindowSize":8192,"modalities":{}}`,
		"qm/unsaid": `{"contextWindowSize":4096}`,
		"qm/bare":   `null`,
	}
	check := func(want map[string]string) {
		t.Helper()
		byID, _, _ := qwenFile(t, path)
		for id, w := range want {
			e, ok := byID[id]
			if !ok {
				t.Errorf("%s is not in modelProviders.openai", id)
				continue
			}
			if b, _ := json.Marshal(e["generationConfig"]); !sameJSONText(t, string(b), w) {
				t.Errorf("%s generationConfig %s, want %s", id, b, w)
			}
		}
	}
	check(want)

	b, _ := os.ReadFile(path)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if b2, _ := os.ReadFile(path); !bytes.Equal(b, b2) {
		t.Errorf("sync wrote with nothing changed:\n%s\n%s", b, b2)
	}

	// the user says by hand that unsaid takes images and video and that
	// all takes images alone, and gives text a list where 0.x takes an
	// object; the catalog then learns that paper sees
	qwenEditEntry(t, path, "qm/unsaid", func(m map[string]any) {
		m["generationConfig"].(map[string]any)["modalities"] = map[string]any{"image": true, "video": true}
	})
	qwenEditEntry(t, path, "qm/all", func(m map[string]any) {
		m["generationConfig"].(map[string]any)["modalities"] = map[string]any{"image": true}
	})
	qwenEditEntry(t, path, "qm/text", func(m map[string]any) {
		m["generationConfig"].(map[string]any)["modalities"] = []string{"image"}
	})
	ms[2].Images, ms[2].InputModalities = true, []string{"text", "image", "pdf"}
	if err := catalog.SaveLive("qm", "https://qm.example/v1", ms); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
	}
	want["qm/unsaid"] = `{"contextWindowSize":4096,"modalities":{"image":true,"video":true}}`
	want["qm/all"] = `{"contextWindowSize":1000000,"modalities":{"image":true}}`
	want["qm/paper"] = `{"modalities":{"image":true,"pdf":true}}`
	check(want)

	// the user says in magpie that all takes no images: that is written
	// over the file's
	no := false
	if err := provider.SetModelImage("qm/all", &no); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	want["qm/all"] = `{"contextWindowSize":1000000,"modalities":{"pdf":true,"audio":true,"video":true}}`
	check(want)
}
