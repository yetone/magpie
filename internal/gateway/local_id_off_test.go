package gateway

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// renamedOff is a relay whose model big-1 the user lists as "cheap" and
// whose list is what the vendor's endpoint gave. picks are the models
// ticked, by the vendor's ids, none for every one.
func renamedOff(t *testing.T, picks ...string) *keyed {
	t.Helper()
	fresh(t)
	v := &keyed{}
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	var ms []catalog.Model
	for _, id := range []string{"big-1", "big-1@500k", "small-1"} {
		ms = append(ms, catalog.Model{ID: id, Context: 128000})
	}
	if err := catalog.SaveLive("relay", up.URL+"/v1", ms); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: picks, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := provider.SetModelID("relay/big-1", "cheap"); err != nil {
		t.Fatal(err)
	}
	return v
}

// everyTalk are the routes that hold a conversation, asked for model.
func everyTalk(model string) []struct{ name, path, body string } {
	return []struct{ name, path, body string }{
		{"chat", "/v1/chat/completions", `{"model":"` + model + `","messages":[{"role":"user","content":"hi"}]}`},
		{"messages", "/v1/messages", `{"model":"` + model + `","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`},
		{"responses", "/v1/responses", `{"model":"` + model + `","input":"hi"}`},
		{"count_tokens", "/v1/messages/count_tokens", `{"model":"` + model + `","messages":[{"role":"user","content":"hi"}]}`},
		{"gemini", "/v1beta/models/" + model + ":generateContent", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`},
	}
}

// A model the user lists by an id of their own and disabled is refused by
// the vendor's id of it too, however that is spelled: the list of disabled
// models has the id it is listed by alone, and a request naming the
// vendor's went out.
func TestDisabledRenamedModelRefusedByItsOwnID(t *testing.T) {
	v := renamedOff(t)
	if err := provider.DisableModels("relay/cheap"); err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{"relay/cheap", "relay/big-1", "relay/BIG-1", "relay/big-1[1m]"} {
		for _, c := range everyTalk(model) {
			code, body := askAt(t, c.path, c.body)
			if code != 403 || !strings.Contains(body, "is disabled in magpie") || len(v.tried) != 0 {
				t.Errorf("%s as %s: %d %.200s, tried %v", c.name, model, code, body, v.tried)
			}
			v.tried = nil
		}
	}
	// the rest of the relay's stays, and the model once it is enabled
	for _, model := range []string{"relay/small-1", "relay/big-1@500k"} {
		if code, body := askAt(t, "/v1/chat/completions", everyTalk(model)[0].body); code != 200 {
			t.Errorf("%s: %d %s", model, code, body)
		}
	}
	if _, err := provider.EnableModels("relay/cheap"); err != nil {
		t.Fatal(err)
	}
	if code, body := askAt(t, "/v1/chat/completions", everyTalk("relay/big-1")[0].body); code != 200 {
		t.Errorf("enabled again: %d %s", code, body)
	}
}

// The vendor's id given to another of its models is that model, not the
// disabled one it was the id of.
func TestDisabledRenamedModelLeavesTheIDsNewOwner(t *testing.T) {
	renamedOff(t)
	if _, _, err := provider.SetModelID("relay/big-1@500k", "big-1"); err != nil {
		t.Fatal(err)
	}
	if err := provider.DisableModels("relay/cheap"); err != nil {
		t.Fatal(err)
	}
	if code, body := askAt(t, "/v1/chat/completions", everyTalk("relay/big-1")[0].body); code != 200 {
		t.Errorf("relay/big-1 is big-1@500k now: %d %s", code, body)
	}
	if code, _ := askAt(t, "/v1/chat/completions", everyTalk("relay/cheap")[0].body); code != 403 {
		t.Errorf("relay/cheap: %d", code)
	}
}

// Unticked in the provider's list, a model listed by the user's id isn't
// sent there by the vendor's id either; ticked, it is.
func TestUntickedRenamedModelNotServedByItsOwnID(t *testing.T) {
	v := renamedOff(t, "small-1")
	for _, model := range []string{"relay/cheap", "relay/big-1", "relay/BIG-1"} {
		for _, c := range everyTalk(model) {
			code, body := askAt(t, c.path, c.body)
			if code != 403 || !strings.Contains(body, "ticked") || len(v.tried) != 0 {
				t.Errorf("%s as %s: %d %.200s, tried %v", c.name, model, code, body, v.tried)
			}
			v.tried = nil
		}
	}
	if err := provider.SetModels("relay", []string{"small-1", "cheap"}); err != nil {
		t.Fatal(err)
	}
	if code, body := askAt(t, "/v1/chat/completions", everyTalk("relay/big-1")[0].body); code != 200 {
		t.Errorf("ticked: %d %s", code, body)
	}
}

// The routes that are no conversation refuse it too.
func TestDisabledRenamedMediaModelsRefusedByTheirOwnID(t *testing.T) {
	fresh(t)
	shop := &mediaShop{asked: map[string][]string{}}
	up := httptest.NewServer(shop)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "shop", Name: "Shop", Chat: up.URL + "/v1", Key: "key",
		Models: []string{"embed-1", "rerank-1", "tts-1", "whisper-1", "gpt-image-1", "vid-1"}}); err != nil {
		t.Fatal(err)
	}
	for id, kind := range map[string]string{"shop/vid-1": provider.KindVideo, "shop/gpt-image-1": provider.KindImage} {
		if err := provider.SetModelKind(id, kind); err != nil {
			t.Fatal(err)
		}
	}
	s := New()
	for _, c := range []struct{ path, own, listed, rest string }{
		{"/v1/embeddings", "embed-1", "vectors", `"input":"hi"`},
		{"/v1/rerank", "rerank-1", "ranks", `"query":"hi","documents":["a"]`},
		{"/v1/audio/speech", "tts-1", "say", `"input":"hi","voice":"alloy"`},
		{"/v1/audio/transcriptions", "whisper-1", "hear", ""},
		{"/v1/images/generations", "gpt-image-1", "paint", `"prompt":"a magpie"`},
		{"/v1/videos", "vid-1", "film", `"prompt":"a magpie"`},
	} {
		if _, _, err := provider.SetModelID("shop/"+c.own, c.listed); err != nil {
			t.Fatal(err)
		}
		if err := provider.DisableModels("shop/" + c.listed); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"shop/" + c.listed, "shop/" + c.own, c.own} {
			ctype, body := "application/json", `{"model":"`+id+`",`+c.rest+`}`
			if c.rest == "" {
				var form []byte
				form, ctype = audioFormBody(t, "model", id)
				body = string(form)
			}
			code, _, raw := postAudio(t, s, c.path, ctype, []byte(body))
			shop.mu.Lock()
			got := slices.Clone(shop.asked[c.path])
			shop.asked[c.path] = nil
			shop.mu.Unlock()
			if len(got) != 0 || code < 400 || strings.HasPrefix(id, "shop/") && (code != 403 || !strings.Contains(string(raw), "is disabled in magpie")) {
				t.Errorf("%s as %s: %d, the vendor was asked for %q: %.200s", c.path, id, code, got, raw)
			}
		}
	}
}

// thinkers is a relay that lists one model by an id for each level, which
// magpie lists as one (gemini-4-argon), and a second whose levels the user
// set, listed as "quick".
func thinkers(t *testing.T, picks ...string) *keyed {
	t.Helper()
	fresh(t)
	v := &keyed{}
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	var ms []catalog.Model
	for _, id := range []string{"gemini-4-argon-high", "gemini-4-argon-low", "gemini-4-argon-medium", "glm-5", "small-1"} {
		ms = append(ms, catalog.Model{ID: id, Context: 128000})
	}
	if err := catalog.SaveLive("relay", up.URL+"/v1", ms); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: picks, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelEfforts("relay/glm-5", []string{"low", "medium", "high"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := provider.SetModelID("relay/glm-5", "quick"); err != nil {
		t.Fatal(err)
	}
	return v
}

// A model turned off is off by the ids that name it at a level: those of a
// relay's it is made of, and its own with a level after it.
func TestDisabledModelRefusedByItsLevelIDs(t *testing.T) {
	for _, how := range []string{"disabled", "unticked"} {
		t.Run(how, func(t *testing.T) {
			var v *keyed
			why := "ticked"
			if how == "disabled" {
				v, why = thinkers(t), "is disabled in magpie"
				if err := provider.DisableModels("relay/gemini-4-argon", "relay/quick"); err != nil {
					t.Fatal(err)
				}
			} else {
				v = thinkers(t, "small-1")
			}
			for _, model := range []string{"relay/gemini-4-argon", "relay/gemini-4-argon-high", "relay/Gemini-4-Argon-HIGH",
				"relay/quick", "relay/glm-5", "relay/quick-high", "relay/glm-5-high", "relay/GLM-5-high"} {
				for _, c := range everyTalk(model) {
					code, body := askAt(t, c.path, c.body)
					if code != 403 || !strings.Contains(body, why) || len(v.tried) != 0 {
						t.Errorf("%s as %s: %d %.200s, tried %v", c.name, model, code, body, v.tried)
					}
					v.tried = nil
				}
			}
			if code, body := askAt(t, "/v1/chat/completions", everyTalk("relay/small-1")[0].body); code != 200 {
				t.Errorf("relay/small-1: %d %s", code, body)
			}
		})
	}
}

// Listed apart, as the user gave one of them an id, each of a relay's level
// ids is a model of its own: the others are served with one disabled.
func TestDisabledLevelIDListedApartLeavesTheOthers(t *testing.T) {
	thinkers(t)
	// given its id before the relay listed the rest, which made them one model
	listAs(t, "relay/argon", "gemini-4-argon-low")
	if err := provider.DisableModels("relay/argon"); err != nil {
		t.Fatal(err)
	}
	for model, want := range map[string]int{"relay/argon": 403, "relay/gemini-4-argon-low": 403, "relay/gemini-4-argon-high": 200, "relay/gemini-4-argon-medium": 200} {
		if code, body := askAt(t, "/v1/chat/completions", everyTalk(model)[0].body); code != want {
			t.Errorf("%s: %d %.200s, want %d", model, code, body, want)
		}
	}
}

// A group whose member is written by another of the model's ids doesn't
// reach it with the model disabled.
func TestDisabledModelNotReachedByAGroup(t *testing.T) {
	v := thinkers(t)
	if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: []string{"relay/glm-5", "relay/gemini-4-argon-high", "relay/small-1"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.DisableModels("relay/gemini-4-argon", "relay/quick", "relay/small-1"); err != nil {
		t.Fatal(err)
	}
	for _, c := range everyTalk("group/g") {
		code, body := askAt(t, c.path, c.body)
		if code < 400 || len(v.tried) != 0 {
			t.Errorf("%s: %d %.200s, tried %v", c.name, code, body, v.tried)
		}
		v.tried = nil
	}
}

// One of Codex's own models the user lists by an id of theirs and disabled
// is refused by OpenAI's, which Codex asks for it by.
func TestDisabledRenamedCodexModelRefused(t *testing.T) {
	up := codexSubagentSetup(t)
	listAs(t, "codex/mine", "gpt-6-astra")
	if err := provider.DisableModels("codex/mine"); err != nil {
		t.Fatal(err)
	}
	s := New()
	for model, want := range map[string]int{"gpt-6-astra": 403, "GPT-6-Astra": 403, "gpt-5.5": 200} {
		had := len(up.asked())
		rec := codexAsks(s, model, "", leadAsk)
		if asked := up.asked()[had:]; rec.Code != want || (want == 200) != (len(asked) == 1) {
			t.Errorf("%s: %d %.200s, ChatGPT asked for %v, want %d", model, rec.Code, rec.Body, asked, want)
		}
	}
}

// listAs has the user's settings list own, a provider's model, by ref.
func listAs(t *testing.T, ref, own string) {
	t.Helper()
	st := settings.Load()
	if st.ModelIDs == nil {
		st.ModelIDs = map[string]string{}
	}
	st.ModelIDs[ref] = own
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
}

// A gateway key held to a range of thinking levels is held to it by the ids
// that say a level, whoever's spelling they are: the vendor's own id of a
// model the user lists by another, and any case a relay may ignore.
func TestKeyLevelsHoldEverySpellingOfALevelID(t *testing.T) {
	fresh(t)
	v := newLevelVendor(t)
	var ms []catalog.Model
	for _, id := range []string{"gemini-4-argon-high", "gemini-4-argon-low", "gemini-4-argon-medium", "glm-5"} {
		ms = append(ms, catalog.Model{ID: id})
	}
	if err := catalog.SaveLive("rl", v.URL+"/v1", ms); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "rl", Name: "Relay", Key: "k", Chat: v.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelEfforts("rl/glm-5", []string{"low", "medium", "high"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := provider.SetModelID("rl/glm-5", "quick"); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Held")
	holdLevels(t, keys[0].ID, "", "low")
	h := New().Handler()
	for _, model := range []string{"rl/gemini-4-argon-high", "rl/Gemini-4-Argon-HIGH", "rl/quick-high", "rl/glm-5-high", "rl/GLM-5-high",
		"rl/models/gemini-4-argon-high", "rl/gemini-4-argon-high:latest", "rl//gemini-4-argon-high", "rl/models/glm-5-high", "rl/quick-high:latest"} {
		if w := keyDo(h, secrets[0], "POST", "/v1/chat/completions", levelBody(levelClients[0].bare, model, "")); w.Code != 200 {
			t.Fatalf("%s: %d %s", model, w.Code, w.Body)
		}
		ask := v.one(t)
		if sent := gjson.Get(ask.body, "model").String(); strings.HasSuffix(strings.ToLower(sent), "-high") || !strings.HasSuffix(sent, "-low") && gjson.Get(ask.body, "reasoning_effort").String() != "low" {
			t.Errorf("%s with a key held to low went as %s", model, ask.body)
		}
	}
}

// otherwise are the ways to write a relay's model id that name the same
// model to one vendor or another: Google's models/, Ollama's :latest, and a
// slash more, which a server cleans away.
func otherwise(id string) []string {
	return []string{"models/" + id, "MODELS/" + id, "/" + id, id + "/", id + ":latest", id + ":LATEST", "models/models/" + id, "models//" + id + ":latest"}
}

// A model turned off is off however a request writes its id, where the
// vendor reads the other spelling as the same model.
func TestDisabledModelRefusedByEverySpellingAVendorTakes(t *testing.T) {
	for _, how := range []string{"disabled", "unticked"} {
		t.Run(how, func(t *testing.T) {
			var v *keyed
			if how == "disabled" {
				v = thinkers(t)
				if err := provider.DisableModels("relay/gemini-4-argon", "relay/quick", "relay/small-1"); err != nil {
					t.Fatal(err)
				}
			} else {
				v = thinkers(t, "gemini-4-argon")
				if err := provider.SetModels("relay", []string{"other"}); err != nil {
					t.Fatal(err)
				}
			}
			var ids []string
			for _, id := range []string{"small-1", "quick", "glm-5", "glm-5-high", "gemini-4-argon", "gemini-4-argon-high"} {
				ids = append(ids, otherwise(id)...)
			}
			s := New()
			for _, id := range ids {
				for _, c := range everyTalk("relay/" + id) {
					code, body := askOf(s, c.path, c.body)
					// 307: the mux sends a Gemini path with // to its clean one
					if code < 400 && code != http.StatusTemporaryRedirect || len(v.tried) != 0 {
						t.Errorf("%s as relay/%s: %d %.200s, tried %v", c.name, id, code, body, v.tried)
					}
					v.tried = nil
				}
			}
		})
	}
}

// A provider that lists its models as models/x (Google's), or as x:latest
// (Ollama's), has one off by the bare id too.
func TestDisabledModelRefusedByItsBareID(t *testing.T) {
	fresh(t)
	v := &keyed{}
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	var ms []catalog.Model
	for _, id := range []string{"models/gem-1", "models/gem-2", "llama9:latest", "llama8", "llama8:latest"} {
		ms = append(ms, catalog.Model{ID: id, Context: 128000})
	}
	if err := catalog.SaveLive("goog", up.URL+"/v1", ms); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "goog", Name: "Goog", Key: "k", Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.DisableModels("goog/models/gem-1", "goog/llama9:latest", "goog/llama8:latest"); err != nil {
		t.Fatal(err)
	}
	s := New()
	for _, model := range []string{"goog/models/gem-1", "goog/gem-1", "goog/GEM-1", "goog//gem-1", "gem-1", "models/gem-1",
		"goog/llama9:latest", "goog/llama9", "goog/models/llama9", "goog/llama8:latest"} {
		for _, c := range everyTalk(model) {
			code, body := askOf(s, c.path, c.body)
			if code < 400 && code != http.StatusTemporaryRedirect || len(v.tried) != 0 {
				t.Errorf("%s as %s: %d %.200s, tried %v", c.name, model, code, body, v.tried)
			}
			v.tried = nil
		}
	}
	// what it lists beside them is a model of its own
	for _, model := range []string{"goog/models/gem-2", "goog/gem-2", "goog/llama8"} {
		if code, body := askOf(s, "/v1/chat/completions", everyTalk(model)[0].body); code != 200 {
			t.Errorf("%s: %d %s", model, code, body)
		}
	}
}

// A ticked model stays served by the spelling its vendor takes for it.
func TestTickedModelServedByEverySpelling(t *testing.T) {
	thinkers(t, "small-1", "gemini-4-argon")
	s := New()
	for _, model := range []string{"relay/small-1", "relay/models/small-1", "relay/small-1:latest", "relay/models/gemini-4-argon-high"} {
		if code, body := askOf(s, "/v1/chat/completions", everyTalk(model)[0].body); code != 200 {
			t.Errorf("%s: %d %s", model, code, body)
		}
	}
}

// askOf is askAt of one gateway.
func askOf(s *Server, path, body string) (int, string) {
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
	return rec.Code, rec.Body.String()
}
