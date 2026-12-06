package agent

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

func TestKunModelCapabilitiesConnectAndSync(t *testing.T) {
	home := syncHome(t)
	const base = "https://kun-models.example/v1"
	if err := provider.Save(provider.Provider{ID: "kun-meta", Name: "Models", Chat: base, Key: "test-key", Models: []string{"vision", "words", "reason"}}); err != nil {
		t.Fatal(err)
	}
	models := []catalog.Model{
		{ID: "vision", Images: true, Efforts: []string{"high", "light", "medium", "extra_high", "high", "ultra"}, DefaultEffort: "extra_high"},
		{ID: "words", InputModalities: []string{"text"}},
		{ID: "reason", Reasoning: true},
	}
	saveModels := func() {
		t.Helper()
		if err := catalog.SaveLive("kun-meta", base, models); err != nil {
			t.Fatal(err)
		}
	}
	saveModels()
	f := &fakeKun{dir: filepath.Join(home, ".kun", "data")}
	f.write(f.read())
	oldLive := kunLive
	kunLive = func(string) *kunClient {
		return &kunClient{http: &http.Client{Transport: handlerTransport{f.handler("")}}, base: "http://localhost"}
	}
	t.Cleanup(func() { kunLive = oldLive })
	a := kun(home)
	if err := a.Field("model").Set("magpie/kun-meta/vision"); err != nil {
		t.Fatal(err)
	}
	readCaps := func() map[string]map[string]any {
		t.Helper()
		doc := f.read()
		var caps map[string]map[string]any
		data, err := json.Marshal(doc.Profiles["magpie"]["modelCapabilities"])
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &caps); err != nil {
			t.Fatal(err)
		}
		return caps
	}
	var vision map[string]any
	if err := json.Unmarshal([]byte(`{
	  "id":"kun-meta/vision", "inputModalities":["text","image"],
	  "outputModalities":["text"], "supportsToolCalling":true,
	  "messageParts":["text","image_url"], "supportsReasoning":true,
	  "reasoning":{"supportedEfforts":["low","medium","high","xhigh"],"defaultEffort":"xhigh","requestProtocol":"openai-chat-completions",
	    "nativeEfforts":["high","light","medium","extra_high"],
	    "effortMapping":{"low":"light","medium":"medium","high":"high","xhigh":"extra_high"}}
	}`), &vision); err != nil {
		t.Fatal(err)
	}
	got := readCaps()
	for _, id := range []string{"kun-meta/vision", "kun-meta/words", "kun-meta/reason"} {
		capability := got[id]
		for _, field := range []string{"inputModalities", "outputModalities", "messageParts"} {
			if values, ok := capability[field].([]any); !ok || len(values) == 0 {
				t.Fatalf("%s capability %s = %#v", id, field, capability[field])
			}
		}
		if capability["id"] != id || capability["supportsToolCalling"] != true {
			t.Fatalf("%s capability = %+v", id, capability)
		}
	}
	if !reflect.DeepEqual(got["kun-meta/vision"], vision) {
		t.Fatalf("vision capability = %+v, want %+v", got["kun-meta/vision"], vision)
	}
	if got["kun-meta/words"]["supportsReasoning"] != false || got["kun-meta/words"]["reasoning"] != nil {
		t.Fatalf("words capability = %+v", got["kun-meta/words"])
	}
	if got["kun-meta/reason"]["supportsReasoning"] != true {
		t.Fatalf("reason capability = %+v", got["kun-meta/reason"])
	}
	before := f.read().Revision
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if after := f.read().Revision; after != before {
		t.Fatalf("unchanged capabilities patched revision %d to %d", before, after)
	}
	models[0].Images = false
	models[0].Efforts = []string{"none", "low", "high"}
	models[0].DefaultEffort = "low"
	saveModels()
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	vision["inputModalities"] = []any{"text"}
	vision["messageParts"] = []any{"text"}
	vision["reasoning"] = map[string]any{
		"supportedEfforts": []any{"off", "low", "high"}, "defaultEffort": "low", "requestProtocol": "openai-chat-completions",
		// Kun sends off as minimal unless it is mapped to the model's none
		"nativeEfforts": []any{"none", "low", "high"},
		"effortMapping": map[string]any{"off": "none", "low": "low", "high": "high"},
	}
	if got := readCaps()["kun-meta/vision"]; !reflect.DeepEqual(got, vision) {
		t.Fatalf("vision capability after refresh = %+v, want %+v", got, vision)
	}
	if got := a.Field("model").Get(); got != "magpie/kun-meta/vision" {
		t.Fatalf("capability refresh changed the selected model to %q", got)
	}
	doc := f.read()
	delete(doc.Profiles["magpie"], "modelCapabilities")
	f.write(doc)
	if err := a.Field("model").Set("magpie/kun-meta/vision"); err != nil {
		t.Fatal(err)
	}
	if got := readCaps()["kun-meta/vision"]; !reflect.DeepEqual(got, vision) {
		t.Fatalf("existing connection vision capability = %+v, want %+v", got, vision)
	}
	doc = f.read()
	stored := doc.Profiles["magpie"]["modelCapabilities"].(map[string]any)["kun-meta/words"].(map[string]any)
	stored["contextWindowTokens"] = float64(64000)
	metadata := map[string]any{"schemaVersion": float64(1), "overrides": map[string]any{"supportsReasoning": true}, "observations": []any{}}
	stored["metadata"] = metadata
	f.write(doc)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	words := readCaps()["kun-meta/words"]
	if words["contextWindowTokens"] != float64(64000) || !reflect.DeepEqual(words["metadata"], metadata) || words["supportsReasoning"] != true {
		t.Fatalf("catalog refresh lost Kun metadata or an explicit override = %+v", words)
	}
	before = f.read().Revision
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if after := f.read().Revision; before != after {
		t.Fatalf("an explicit Kun override caused repeated patches %d to %d", before, after)
	}
}
