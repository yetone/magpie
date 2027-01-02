package agent

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// Infinitary (#8465) reaches the gateway as a Custom API connection, and
// its requests carry no User-Agent (node:http, customApiTransport.ts), so
// it is known by the key it is given (gateway.AppKey, or magpie-infinitary,
// the one before it), which the gateway reads as the token
// magpie-infinitary, the id after "magpie-", or by its address,
// <gateway>/agent/infinitary/v1. Since jinpwng asked on X it is an agent
// row too: magpie writes a connection file of its own (infinitary.go),
// and stays a client the gateway names.
func TestInfinitaryIsAClient(t *testing.T) {
	a, _ := FindIn(ClientsIn(All()), "infinitary")
	if a == nil || a.Name != "Infinitary" || a.Icon != "infinitary-color" {
		t.Fatalf("Infinitary's client entry = %+v", a)
	}
	if len(a.UA) != 0 {
		t.Errorf("Infinitary sends no User-Agent, but is matched by %q", a.UA)
	}
	n := 0
	for _, c := range ClientsIn(All()) {
		if c.ID == "infinitary" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("Infinitary is listed %d times among the clients", n)
	}
	if !usage.IsAgent("infinitary") || usage.AgentName("infinitary") != "Infinitary" || usage.AgentOf("infinitary") != "infinitary" {
		t.Errorf("the key's id isn't known: IsAgent %v, name %q, id %q", usage.IsAgent("infinitary"), usage.AgentName("infinitary"), usage.AgentOf("infinitary"))
	}
	if _, err := os.Stat(filepath.Join("..", "gui", "assets", "icons", "infinitary-color.svg")); err != nil {
		t.Errorf("Infinitary has no icon file: %v", err)
	}
}

// infinitaryModelKeysRead are the keys of a model Infinitary's connection
// file reader takes (MODEL_KEYS, src/core/pi/customApiFile.ts at
// 5569c4000); any other is listed on the connection as not used.
var infinitaryModelKeysRead = []string{"id", "name", "api", "baseUrl", "reasoning", "thinkingLevelMap", "input", "cost", "contextWindow", "maxTokens", "compat", "headers", "samplingParams", "samplingParamsByThinkingLevel", "infinitary"}

// infinitaryReasoningCompat are the keys of a model's compat Infinitary
// reads, beside reasoning: true alone (REASONING_COMPAT,
// src/core/pi/customApiFile.ts at b6a56d640e); any other is listed as not
// used.
var infinitaryReasoningCompat = []string{"supportsReasoningEffort", "thinkingFormat", "requiresThinkingAsText", "requiresReasoningContentOnAssistantMessages", "requiresToolResultName", "requiresAssistantAfterToolResult", "thinkingTokenBudgetField", "supportsThinkingTokenBudget", "supportsMidConvoEffort", "forceAdaptiveThinking", "allowEmptySignature"}

// infinitaryFormat checks raw, a provider of a connection file, against
// what Infinitary's reader refuses or lists as not used: it refuses a
// connection whole for more than 100 models, a model twice, a limit that
// isn't a whole number over 0, an input other than text and image, or a
// thinking level it doesn't know; it says an apiKey, a model's own api,
// baseUrl or headers, and compat or a level map without reasoning go
// unused, as do compat without reasoning and a compat key it doesn't read.
func infinitaryFormat(t *testing.T, raw []byte) (baseURL string, ids []string) {
	t.Helper()
	var p map[string]json.RawMessage
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	for k := range p {
		if !slices.Contains([]string{"name", "baseUrl", "api", "models"}, k) {
			t.Errorf("provider key %q, which Infinitary doesn't take from magpie (an apiKey is never read)", k)
		}
	}
	var api string
	json.Unmarshal(p["baseUrl"], &baseURL)
	json.Unmarshal(p["api"], &api)
	// customProtocolSchema, src/shared/customApi.ts
	if !slices.Contains([]string{"openai-completions", "openai-responses", "anthropic-messages"}, api) {
		t.Errorf("api %q", api)
	}
	var models []map[string]any
	if err := json.Unmarshal(p["models"], &models); err != nil {
		t.Fatalf("models: %v", err)
	}
	if len(models) == 0 || len(models) > 100 {
		t.Errorf("%d models: Infinitary refuses a connection of more than 100", len(models))
	}
	for _, m := range models {
		id, _ := m["id"].(string)
		if id == "" || len(id) > 256 {
			t.Errorf("model id %q", id)
		}
		if slices.Contains(ids, id) {
			t.Errorf("%s listed twice", id)
		}
		ids = append(ids, id)
		for k := range m {
			if !slices.Contains(infinitaryModelKeysRead, k) || k == "api" || k == "baseUrl" || k == "headers" {
				t.Errorf("%s: %q, which Infinitary lists as not used", id, k)
			}
		}
		if c, ok := m["compat"]; ok {
			cm, _ := c.(map[string]any)
			if m["reasoning"] != true || len(cm) == 0 {
				t.Errorf("%s: compat %v beside reasoning %v goes unused", id, c, m["reasoning"])
			}
			for k := range cm {
				if !slices.Contains(infinitaryReasoningCompat, k) {
					t.Errorf("%s: compat %q, which Infinitary lists as not used", id, k)
				}
			}
		}
		for _, k := range []string{"contextWindow", "maxTokens"} {
			n, ok := m[k].(float64)
			if !ok || n <= 0 || n != float64(int(n)) {
				t.Errorf("%s: %s %v", id, k, m[k])
			}
		}
		if in, ok := m["input"]; ok {
			for _, x := range in.([]any) {
				if x != "text" && x != "image" {
					t.Errorf("%s: input %v", id, in)
				}
			}
		}
		if lv, ok := m["thinkingLevelMap"].(map[string]any); ok {
			if m["reasoning"] != true {
				t.Errorf("%s: a level map with no reasoning goes unused", id)
			}
			// withHonestReasoning (src/core/pi/modelRuntime.ts at
			// v0.8.20-alpha.235) reads a map with no level as no
			// reasoning, and customStatedCapabilities refuses the
			// connection whole on Approve
			if !slices.ContainsFunc(slices.Collect(maps.Values(lv)), func(v any) bool { _, ok := v.(string); return ok }) {
				t.Errorf("%s: reasoning with no level in %v: the connection is refused on Approve", id, lv)
			}
			for l, v := range lv {
				if !slices.Contains([]string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}, l) {
					t.Errorf("%s: level %q", id, l)
				}
				if s, ok := v.(string); v != nil && (!ok || len(s) > 64) {
					t.Errorf("%s: level %s = %v", id, l, v)
				}
			}
		}
		infinitaryRetention(t, api, id, m)
		if c, ok := m["cost"].(map[string]any); ok {
			for k, v := range c {
				if n, ok := v.(float64); !slices.Contains([]string{"input", "output", "cacheRead", "cacheWrite"}, k) || !ok || n < 0 || n > 1_000_000 {
					t.Errorf("%s: cost %s %v", id, k, v)
				}
			}
		}
	}
	return baseURL, ids
}

// infinitaryRetention checks model m's own infinitary keys on api as
// Infinitary's reader and Approve take them (src/core/pi/customApiFile.ts,
// customApiAccounts.ts capabilitiesOf, customApiModels.ts
// customStatedCapabilities, src/shared/customApi.ts, at
// v0.8.20-alpha.235): a key other than cacheRetention, reasoningProfile
// and compaction is listed as not used, a retention other than none, short
// and long refuses the connection, and so, on Approve, does one the model
// isn't offered. With no profile, a model the file says reasons is offered
// none and short, but none alone on Chat; one that doesn't, short on
// Messages alone. Left out, it is short on Messages, none elsewhere.
func infinitaryRetention(t *testing.T, api, id string, m map[string]any) {
	t.Helper()
	own := map[string]any{}
	if v, ok := m["infinitary"]; ok {
		if own, ok = v.(map[string]any); !ok {
			t.Errorf("%s: infinitary %v", id, v)
		}
	}
	for k := range own {
		if !slices.Contains([]string{"cacheRetention", "reasoningProfile", "compaction"}, k) {
			t.Errorf("%s: infinitary.%s, which Infinitary lists as not used", id, k)
		}
	}
	if p, ok := own["reasoningProfile"]; ok {
		// its ids are that computer's Pi catalog's (infinitaryCache)
		t.Errorf("%s: reasoningProfile %v, which refuses the connection where that Infinitary's catalog lacks it", id, p)
	}
	retention := "none"
	if api == "anthropic-messages" {
		retention = "short"
	}
	if v, ok := own["cacheRetention"]; ok {
		s, _ := v.(string)
		if !slices.Contains([]string{"none", "short", "long"}, s) {
			t.Errorf("%s: cacheRetention %v refuses the connection", id, v)
		}
		retention = s
	}
	offered := []string{"none"}
	switch {
	case m["reasoning"] == true && api != "openai-completions":
		offered = append(offered, "short")
	case m["reasoning"] != true && api == "anthropic-messages":
		offered = append(offered, "short")
	}
	if !slices.Contains(offered, retention) {
		t.Errorf("%s on %s: cacheRetention %s, where %v are offered: Approve refuses the connection", id, api, retention, offered)
	}
}

// Connect writes magpie's connection into a file of magpie's own, which
// the user chooses in Infinitary; Infinitary's account store and settings
// are never written. Sync follows the catalog, Disconnect takes the
// connection out and leaves the file.
func TestInfinitaryConnectionFile(t *testing.T) {
	home := syncHome(t)
	if err := provider.Save(provider.Provider{ID: "resp", Name: "Resp", Key: "k", Responses: "http://127.0.0.1:1/v1", Models: []string{"gpt-5.5"}}); err != nil {
		t.Fatal(err)
	}
	a := infinitary(home, filepath.Join(home, ".config"))
	if a.Detected() {
		t.Fatal("found with no Infinitary here")
	}
	if !slices.ContainsFunc(All(), func(x *Agent) bool { return x.ID == "infinitary" }) {
		t.Fatal("Infinitary is not among the agents")
	}
	data := infinitaryDir(home, filepath.Join(home, ".config"))
	writeFile(t, filepath.Join(data, "accounts", "registry.json"), `{"accounts":[]}`)
	if !a.Detected() {
		t.Fatalf("not found with its data folder %s", data)
	}
	before := snapshot(t, data)

	path := filepath.Join(appdir.Config(), "infinitary", "models.json")
	if a.Path != path {
		t.Fatalf("path %s, want %s", a.Path, path)
	}
	f := a.Field("provider")
	if f.Get() != "" {
		t.Fatalf("connected before Connect: %q", f.Get())
	}
	// Disconnect with no file writes none
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("Disconnect made the file: %v", err)
	}
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if f.Get() != magpieID || !a.Wired() {
		t.Fatalf("not connected: %q", f.Get())
	}
	var file struct {
		Providers map[string]json.RawMessage `json:"providers"`
	}
	if err := json.Unmarshal([]byte(readFile(path)), &file); err != nil {
		t.Fatalf("%v\n%s", err, readFile(path))
	}
	base, ids := infinitaryFormat(t, file.Providers[magpieID])
	if base != gateway.AgentURL(gateway.URL(), "infinitary")+"/v1" {
		t.Errorf("baseUrl %s", base)
	}
	for _, id := range []string{"relay/glm-4.6", "resp/gpt-5.5"} {
		if !slices.Contains(ids, id) {
			t.Errorf("%s not listed: %v", id, ids)
		}
	}
	if strings.Contains(readFile(path), gateway.Token) && strings.Contains(readFile(path), "apiKey") {
		t.Error("the file carries a key")
	}
	if c := a.ChosenIn(); c.Where != "Settings › Intelligence › Connection file" || c.Key == "" || c.Err != nil || strings.Contains(readFile(path), c.Key) {
		t.Errorf("ChosenIn = %+v", c)
	}

	// a model magpie adds is in the file on the next sync
	if err := provider.Save(provider.Provider{ID: "more", Name: "More", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m-added"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	json.Unmarshal([]byte(readFile(path)), &file)
	if _, ids := infinitaryFormat(t, file.Providers[magpieID]); !slices.Contains(ids, "more/m-added") {
		t.Errorf("a model added isn't synced: %v", ids)
	}

	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if f.Get() != "" || a.Wired() {
		t.Fatal("still connected after Disconnect")
	}
	file.Providers = nil
	json.Unmarshal([]byte(readFile(path)), &file)
	if _, ok := file.Providers[magpieID]; ok {
		t.Errorf("after Disconnect: %s", readFile(path))
	}
	// off, a sync leaves it off
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if f.Get() != "" {
		t.Error("a sync connected it again")
	}
	if after := snapshot(t, data); !maps2Equal(before, after) {
		t.Errorf("Infinitary's own folder changed:\nbefore %v\nafter  %v", before, after)
	}
}

// Infinitary refuses a whole reply with its connection's key anywhere in it
// (echoes, src/core/pi/customApiTransport.ts at c6e78e76da), so the key it
// is given can't be a word a reply may have: jinpwng's agent worked in
// runbooks/magpie-infinitary-models with the key magpie-infinitary, and
// every reply naming a file there was thrown away (#11235). Nor one of the
// words magpie itself writes for it, which an agent asked about its own
// setup reads back.
func TestInfinitaryKeyIsNoWordOfAReply(t *testing.T) {
	home := syncHome(t)
	a := infinitary(home, filepath.Join(home, ".config"))
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	k := a.ChosenIn().Key
	for name, reply := range map[string]string{
		"the reporter's folder":    "{\"path\":\"/Users/u/work/runbooks/magpie-infinitary-models/README.md\"}",
		"magpie's connection file": a.Path + "\n" + readFile(a.Path),
		"magpie's address":         gateway.AgentURL(gateway.URL(), "infinitary") + "/v1",
		"magpie by name":           "magpie, magpie-infinitary, Magpie and Infinitary",
	} {
		if strings.Contains(reply, k) {
			t.Errorf("the key %q is in a reply with %s: %s", k, name, reply)
		}
	}
	// what Infinitary's form takes: printable ASCII with no space at an end
	for _, c := range k {
		if c <= ' ' || c > '~' {
			t.Errorf("Infinitary's form refuses the key: %q", k)
		}
	}
}

// Every app whose key the user pastes in it (ChosenIn) has one made for it,
// and no other agent has.
func TestAppKeyForEveryPastedKey(t *testing.T) {
	syncHome(t)
	n := 0
	for _, a := range All() {
		if a.ChosenIn != nil {
			n++
		}
		if a.ID == gateway.ClaudeOfficeID {
			// a web page, which no app key lets in: a gateway key
			// (claudeoffice.go)
			if gateway.HasAppKey(a.ID) {
				t.Errorf("%s has an app key", a.ID)
			}
		} else if has := gateway.HasAppKey(a.ID); has != (a.ChosenIn != nil) {
			t.Errorf("%s: a key of its own %v, pasted by the user %v (gateway's appKeyAgents)", a.ID, has, a.ChosenIn != nil)
		}
		if a.ChosenIn != nil && a.Left == nil {
			t.Errorf("%s: its key isn't ended by the user's Disconnect", a.ID)
		}
	}
	if n == 0 {
		t.Fatal("no agent has a key pasted")
	}
}

// The user's own Disconnect ends the pasted key, and connecting again gives
// a new one. A pause's or a quit's Disconnect, which connects it again
// after, keeps it, as do a sync and a key asked on this computer: it is
// still the one in the app.
func TestInfinitaryKeyEndsWithTheUsersDisconnect(t *testing.T) {
	home := syncHome(t)
	a := infinitary(home, filepath.Join(home, ".config"))
	f := a.Field("provider")
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	k := a.ChosenIn().Key
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if now := a.ChosenIn().Key; now != k {
		t.Fatalf("after a pause %q, was %q", now, k)
	}
	if gateway.LocalKey() == "" {
		t.Fatal("no local key")
	}
	for _, on := range []bool{true, false} {
		if err := settings.SetLocalKey(on); err != nil {
			t.Fatal(err)
		}
		if now := a.ChosenIn().Key; now != k {
			t.Fatalf("a key asked here %v: %q, was %q", on, now, k)
		}
	}
	if err := a.Leave(); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if now := a.ChosenIn(); now.Err != nil || now.Key == "" || now.Key == k {
		t.Fatalf("after the user's Disconnect: %+v, was %q", now, k)
	}
}

// While Infinitary still sends a word it was given before, its new key is
// given with what the old one does, by name: nobody would guess why a key
// turns up in a reply. The new key is never in the line.
func TestInfinitaryOldKeyIsSaid(t *testing.T) {
	home := syncHome(t)
	a := infinitary(home, filepath.Join(home, ".config"))
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if c := a.ChosenIn(); c.Old || c.Say != "" {
		t.Fatalf("before any request: %+v", c)
	}
	for _, word := range []string{"magpie-infinitary", "magpie"} {
		writeFile(t, filepath.Join(settings.Dir(), "app-key-infinitary-old"), word+"\n")
		c := a.ChosenIn()
		if !c.Old || c.Key == "" || c.Say != oldKeyNotice.say("key", word, "agent", "Infinitary") {
			t.Fatalf("with its old key %s: %+v", word, c)
		}
		if !strings.Contains(c.Say, " "+word+":") || strings.Contains(c.Say, c.Key) {
			t.Fatalf("the line doesn't name the old key, or has the new one: %q", c.Say)
		}
	}
}

// A key file that can't be read is said, with where it is, and no key is
// given in its place.
func TestInfinitaryKeyUnreadIsSaid(t *testing.T) {
	home := syncHome(t)
	a := infinitary(home, filepath.Join(home, ".config"))
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(settings.Dir(), "app-key-infinitary")
	writeFile(t, file, "not a key")
	if c := a.ChosenIn(); c.Key != "" || c.Err == nil || !strings.Contains(c.Err.Error(), file) ||
		c.Say != unreadKeyNotice.say("agent", "Infinitary", "error", c.Err.Error()) {
		t.Fatalf("ChosenIn = %+v", c)
	}
	if readFile(file) != "not a key" {
		t.Fatalf("written over: %q", readFile(file))
	}
}

// The line over a key that can't be read says to disconnect and connect
// again for a new one, and that is what it gives, whatever is in the key's
// place. What was in a folder there is still on the disk.
func TestInfinitaryUnreadKeyEndsWithADisconnect(t *testing.T) {
	for _, c := range []struct {
		name string
		put  func(t *testing.T, file string)
	}{
		{"a file no one may read", func(t *testing.T, file string) {
			if runtime.GOOS == "windows" || os.Geteuid() == 0 {
				t.Skip("a file's mode keeps no one out here")
			}
			writeFile(t, file, "local-x\n")
			if err := os.Chmod(file, 0); err != nil {
				t.Fatal(err)
			}
		}},
		{"another file", func(t *testing.T, file string) { writeFile(t, file, "not a key") }},
		{"an empty folder", func(t *testing.T, file string) {
			if err := os.MkdirAll(file, 0o700); err != nil {
				t.Fatal(err)
			}
		}},
		{"a folder with a file in it", func(t *testing.T, file string) { writeFile(t, filepath.Join(file, "mine.txt"), "kept") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := syncHome(t)
			a := infinitary(home, filepath.Join(home, ".config"))
			f := a.Field("provider")
			if err := f.Set(magpieID); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(settings.Dir(), "app-key-infinitary")
			os.Remove(file)
			c.put(t, file)
			if got := a.ChosenIn(); got.Err == nil || got.Key != "" || got.Say == "" {
				t.Fatalf("before: %+v", got)
			}
			if err := a.Leave(); err != nil {
				t.Fatalf("the Disconnect: %v", err)
			}
			if err := f.Set(magpieID); err != nil {
				t.Fatal(err)
			}
			got := a.ChosenIn()
			if got.Err != nil || got.Say != "" || !strings.HasPrefix(got.Key, "local-") {
				t.Fatalf("connected again: %+v", got)
			}
			if again := a.ChosenIn(); again.Key != got.Key {
				t.Fatalf("not kept: %q, then %q", got.Key, again.Key)
			}
			if c.name == "a folder with a file in it" {
				l, _ := filepath.Glob(file + "-aside-*/mine.txt")
				if len(l) != 1 || readFile(l[0]) != "kept" {
					t.Fatalf("what the folder held is gone: %v", l)
				}
			}
		})
	}
}

// infinitaryFileProvider is magpie's connection in the file at path, and
// its api.
func infinitaryFileProvider(t *testing.T, path string) (raw json.RawMessage, api string, models map[string]map[string]any) {
	t.Helper()
	var file struct {
		Providers map[string]json.RawMessage `json:"providers"`
	}
	if err := json.Unmarshal([]byte(readFile(path)), &file); err != nil {
		t.Fatalf("%v\n%s", err, readFile(path))
	}
	raw = file.Providers[magpieID]
	var p struct {
		API    string           `json:"api"`
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	models = map[string]map[string]any{}
	for _, m := range p.Models {
		models[m["id"].(string)] = m
	}
	infinitaryFormat(t, raw)
	return raw, p.API, models
}

// The row's Protocol picks the api of magpie's connection in Infinitary's
// file, of the three Infinitary takes (Arobotmaster, #9814: one computer's
// Infinitary passed its check on Responses, another on Chat). Unpicked it
// is Chat, the file as it was before; a pick is kept through each sync
// that follows the catalog, waits for Connect when there is no
// connection, and never touches Infinitary's own folder. On Messages an
// adaptive Claude is told it thinks adaptively, and is offered no off.
func TestInfinitaryProtocolPicked(t *testing.T) {
	home := syncHome(t)
	protoCatalog(t)
	a := infinitary(home, filepath.Join(home, ".config"))
	data := infinitaryDir(home, filepath.Join(home, ".config"))
	writeFile(t, filepath.Join(data, "accounts", "registry.json"), `{"accounts":[]}`)
	before := snapshot(t, data)
	f := a.Field("protocol")
	if f == nil || !f.Quiet || f.Label != "protocol" {
		t.Fatalf("Infinitary's protocol field: %+v", f)
	}
	var values, labels []string
	for _, o := range f.Options(nil) {
		values, labels = append(values, o.Value), append(labels, o.Label)
	}
	if !slices.Equal(values, []string{"", "openai-responses", "anthropic-messages"}) ||
		!slices.Equal(labels, []string{"OpenAI Chat Completions", "OpenAI Responses", "Anthropic Messages"}) || f.Get() != "" {
		t.Fatalf("offered %q %q, at %q", values, labels, f.Get())
	}
	if err := f.Set("google-generative-ai"); err == nil {
		t.Error("a protocol Infinitary doesn't take was picked")
	}

	// picked before Connect: no file, and Connect writes the pick
	if err := f.Set("openai-responses"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.Path); !os.IsNotExist(err) {
		t.Fatalf("a pick with no connection wrote the file: %v", err)
	}
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if _, api, ms := infinitaryFileProvider(t, a.Path); api != "openai-responses" || len(ms) == 0 {
		t.Fatalf("connected on a Responses pick: %s", readFile(a.Path))
	}

	// kept when the models change and a sync writes the file again
	if err := provider.Save(provider.Provider{ID: "more", Name: "More", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m-added"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if _, api, ms := infinitaryFileProvider(t, a.Path); api != "openai-responses" || ms["more/m-added"] == nil {
		t.Fatalf("after a sync: %s", readFile(a.Path))
	}
	if f.Get() != "openai-responses" {
		t.Errorf("reads %q", f.Get())
	}

	if err := f.Set("anthropic-messages"); err != nil {
		t.Fatal(err)
	}
	_, api, ms := infinitaryFileProvider(t, a.Path)
	if api != "anthropic-messages" {
		t.Fatalf("api %s", api)
	}
	if c := fmt.Sprint(ms["pr/claude-opus-5"]["compat"]); c != "map[forceAdaptiveThinking:true]" {
		t.Errorf("an adaptive Claude on Messages: compat %s", c)
	}
	if _, off := ms["pr/claude-opus-5"]["thinkingLevelMap"].(map[string]any)["off"]; off {
		t.Errorf("an adaptive Claude on Messages is offered off: %v", ms["pr/claude-opus-5"]["thinkingLevelMap"])
	}
	if _, ok := ms["pr/claude-sonnet-4-5"]["compat"]; ok {
		t.Errorf("a Claude with a budget is told to think adaptively: %v", ms["pr/claude-sonnet-4-5"])
	}

	// Chat again is the file as an unpicked one has it
	if err := f.Set("openai-completions"); err != nil {
		t.Fatal(err)
	}
	raw, api, _ := infinitaryFileProvider(t, a.Path)
	if f.Get() != "" || api != "openai-completions" || stashShared()[infinitaryProtocolKey] != "" {
		t.Fatalf("Chat picked: %q, api %s, stash %q", f.Get(), api, stashShared()[infinitaryProtocolKey])
	}
	want, _ := json.Marshal(infinitaryProviderJSON(gateway.URL()))
	var got, w any
	json.Unmarshal(raw, &got)
	json.Unmarshal(want, &w)
	if fmt.Sprint(got) != fmt.Sprint(w) || strings.Contains(string(raw), "compat") {
		t.Errorf("Chat: %s", raw)
	}
	if after := snapshot(t, data); !maps2Equal(before, after) {
		t.Errorf("Infinitary's own folder changed:\nbefore %v\nafter  %v", before, after)
	}
}

// The file asks Infinitary for the prompt cache wherever it takes it for a
// model with no reasoningProfile (Arobotmaster, #10853): on Responses for
// a model that reasons, which has Pi send the session's prompt_cache_key,
// and on Messages, Pi's default there already. On Chat, and on Responses
// for a model that doesn't reason, short would refuse the connection on
// Approve, so it is left at Infinitary's none (infinitaryRetention holds
// each file to that).
func TestInfinitaryPromptCache(t *testing.T) {
	home := syncHome(t)
	protoCatalog(t)
	if err := provider.Save(provider.Provider{ID: "plain", Name: "Plain", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"no-think"}}); err != nil {
		t.Fatal(err)
	}
	a := infinitary(home, filepath.Join(home, ".config"))
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	cache := func(m map[string]any) any {
		own, _ := m["infinitary"].(map[string]any)
		return own["cacheRetention"]
	}
	for _, c := range []struct {
		api           string
		thinks, plain any
	}{
		{"openai-completions", nil, nil},
		{"openai-responses", "short", nil},
		{"anthropic-messages", "short", "short"},
	} {
		if err := a.Field("protocol").Set(c.api); err != nil {
			t.Fatal(err)
		}
		_, api, ms := infinitaryFileProvider(t, a.Path)
		if api != c.api || ms["pr/gpt-6.1"] == nil || ms["plain/no-think"] == nil {
			t.Fatalf("%s: %s", c.api, readFile(a.Path))
		}
		if got := cache(ms["pr/gpt-6.1"]); got != c.thinks || ms["pr/gpt-6.1"]["reasoning"] != true {
			t.Errorf("%s: a model that reasons caches %v, want %v", c.api, got, c.thinks)
		}
		if got := cache(ms["plain/no-think"]); got != c.plain || ms["plain/no-think"]["reasoning"] == true {
			t.Errorf("%s: a model that doesn't reason caches %v, want %v", c.api, got, c.plain)
		}
	}
}

// Infinitary refuses a connection of more than 100 models whole, so the
// file lists the first 100 of the models picked for it.
func TestInfinitaryHundredModels(t *testing.T) {
	syncHome(t)
	ms := make([]string, 150)
	for i := range ms {
		ms[i] = fmt.Sprintf("m%03d", i)
	}
	if err := provider.Save(provider.Provider{ID: "big", Name: "Big", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: ms}); err != nil {
		t.Fatal(err)
	}
	if n := len(sharedModels("infinitary")); n <= InfinitaryMaxModels {
		t.Fatalf("only %d models to list", n)
	}
	b, _ := json.Marshal(infinitaryProviderJSON(gateway.URL()))
	if _, ids := infinitaryFormat(t, b); len(ids) != InfinitaryMaxModels {
		t.Errorf("%d models listed", len(ids))
	}
}

// A model that thinks keeps Pi's thinking levels beside reasoning; one that
// doesn't has none, which Infinitary would say goes unused, and a limit
// that isn't a whole number over 0 is never written.
func TestInfinitaryModelEntry(t *testing.T) {
	levels := map[string]any{"off": nil, "low": "low", "high": "high"}
	got := infinitaryModel(map[string]any{"id": "a", "name": "A", "reasoning": true, "thinkingLevelMap": levels, "contextWindow": 200000, "maxTokens": 32000, "api": "anthropic-messages", "baseUrl": "x", "compat": map[string]any{}}, openCodeChat)
	want := map[string]any{"id": "a", "name": "A", "reasoning": true, "thinkingLevelMap": levels, "contextWindow": 200000, "maxTokens": 32000}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("thinking model: %v", got)
	}
	// compat: what Infinitary reads beside reasoning, nothing else
	got = infinitaryModel(map[string]any{"id": "a", "reasoning": true, "contextWindow": 1, "maxTokens": 1, "compat": map[string]any{"forceAdaptiveThinking": true, "supportsStrictMode": true}}, openCodeChat)
	if fmt.Sprint(got["compat"]) != "map[forceAdaptiveThinking:true]" {
		t.Errorf("compat %v", got["compat"])
	}
	got = infinitaryModel(map[string]any{"id": "a", "reasoning": true, "contextWindow": 1, "maxTokens": 1, "compat": map[string]any{"supportsStrictMode": true}}, openCodeChat)
	if _, ok := got["compat"]; ok {
		t.Errorf("compat with nothing Infinitary reads: %v", got)
	}
	// a model that thinks at levels none of Pi's name: no map, as one
	// with no levels magpie knows
	got = infinitaryModel(map[string]any{"id": "a", "reasoning": true, "contextWindow": 1, "maxTokens": 1, "thinkingLevelMap": piThinkingLevels([]string{"auto"}, false)}, openCodeChat)
	if _, ok := got["thinkingLevelMap"]; ok || got["reasoning"] != true {
		t.Errorf("levels Pi has no name for: %v", got)
	}
	b, _ := json.Marshal(map[string]any{"name": "magpie", "baseUrl": "x", "api": "openai-completions", "models": []any{got}})
	infinitaryFormat(t, b)
	got = infinitaryModel(map[string]any{"id": "b", "reasoning": false, "thinkingLevelMap": levels, "contextWindow": 0, "compat": map[string]any{"forceAdaptiveThinking": true}}, openCodeChat)
	if _, ok := got["thinkingLevelMap"]; ok {
		t.Errorf("a level map without reasoning: %v", got)
	}
	if _, ok := got["compat"]; ok {
		t.Errorf("compat without reasoning: %v", got)
	}
	if n, _ := got["contextWindow"].(int); n <= 0 {
		t.Errorf("window %v", got["contextWindow"])
	}
	if n, _ := got["maxTokens"].(int); n <= 0 || n > got["contextWindow"].(int) {
		t.Errorf("output %v", got["maxTokens"])
	}
	b, _ = json.Marshal(map[string]any{"name": "magpie", "baseUrl": "http://127.0.0.1:1/agent/infinitary/v1", "api": "openai-completions", "models": []any{got, infinitaryModel(map[string]any{"id": "a", "reasoning": true, "thinkingLevelMap": levels, "contextWindow": 1, "maxTokens": 1}, openCodeChat)}})
	infinitaryFormat(t, b)
}

// snapshot is each file under dir with its contents.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out[p] = readFile(p)
		}
		return nil
	})
	return out
}

func maps2Equal(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// infinitaryDirOn is Electron's appData/infinitary on each system.
func TestInfinitaryDirOn(t *testing.T) {
	for _, c := range []struct{ goos, appData, want string }{
		{"darwin", "", filepath.Join("/h", "Library", "Application Support", "infinitary")},
		{"windows", `C:\Users\u\AppData\Roaming`, filepath.Join(`C:\Users\u\AppData\Roaming`, "infinitary")},
		{"windows", "", filepath.Join("/h", "AppData", "Roaming", "infinitary")},
		{"linux", "", filepath.Join("/cfg", "infinitary")},
	} {
		if got := infinitaryDirOn(c.goos, "/h", "/cfg", c.appData); got != c.want {
			t.Errorf("%s: %s, want %s", c.goos, got, c.want)
		}
	}
}
