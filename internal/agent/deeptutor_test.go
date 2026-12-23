package agent

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// deeptutorUser is a model_catalog.json of a DeepTutor on a provider of the
// user's own (DeepSeek, two models, the second one picked), laid out as
// DeepTutor's json.dump(indent=2, ensure_ascii=False) writes it: an
// embedding profile with a model, a search service, a fallback, and keys
// magpie never touches.
const deeptutorUser = `{
  "version": 1,
  "connections": [],
  "services": {
    "llm": {
      "active_profile_id": "llm-profile-ds",
      "active_model_id": "llm-model-ds-r",
      "profiles": [
        {
          "id": "llm-profile-ds",
          "name": "DeepSeek",
          "binding": "deepseek",
          "base_url": "https://api.deepseek.com",
          "api_key": "sk-mine",
          "api_version": "",
          "extra_headers": {},
          "api_format": "openai_chat",
          "wire_api": "chat_completions",
          "models": [
            {
              "id": "llm-model-ds-chat",
              "name": "deepseek-chat",
              "model": "deepseek-chat"
            },
            {
              "id": "llm-model-ds-r",
              "name": "推理",
              "model": "deepseek-reasoner"
            }
          ]
        },
        {
          "id": "llm-profile-keys",
          "name": "Keys only",
          "binding": "openai",
          "base_url": "",
          "api_key": "sk-x",
          "provider_only": true,
          "models": []
        }
      ],
      "fallbacks": [
        {
          "profile_id": "llm-profile-ds",
          "model_id": "llm-model-ds-chat"
        }
      ]
    },
    "embedding": {
      "active_profile_id": "emb-1",
      "active_model_id": "emb-m",
      "profiles": [
        {
          "id": "emb-1",
          "name": "SiliconFlow",
          "binding": "openai",
          "base_url": "https://api.siliconflow.cn/v1",
          "api_key": "sk-emb",
          "models": [
            {
              "id": "emb-m",
              "name": "bge-m3",
              "model": "BAAI/bge-m3",
              "dimension": "1024"
            }
          ]
        }
      ]
    },
    "search": {
      "active_profile_id": null,
      "profiles": []
    }
  },
  "future": {
    "x": 1
  }
}
`

// deeptutorSandbox is a home with Open DeepTutor's settings folder where
// this OS's Open DeepTutor keeps it, holding body as model_catalog.json
// ("" for none).
func deeptutorSandbox(t *testing.T, body string) (home, path string) {
	t.Helper()
	home = syncHome(t)
	dir := filepath.Join(deeptutorHome(home, filepath.Join(home, ".config")), "data", "user", "settings")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, "model_catalog.json")
	if body != "" {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return home, path
}

// deeptutorFixture puts Open DeepTutor's model catalog, as it writes it
// at its first start, where this OS's Open DeepTutor keeps it under home
// (the config folder All() reads), so the every-agent tests can connect
// it: before that file is there, its Apply refuses (errDeepTutorFirst).
func deeptutorFixture(t *testing.T, home string) {
	t.Helper()
	_, cfg := homes()
	writeFile(t, filepath.Join(deeptutorHome(home, cfg), "data", "user", "settings", "model_catalog.json"), deeptutorUser)
}

func deeptutorAgent(home string) *Agent {
	return deeptutor(home, filepath.Join(home, ".config"))
}

// deeptutorRest drops the keys a connect may change, so what is left
// is compared whole.
func deeptutorRest(t *testing.T, body string) string {
	t.Helper()
	root := gjson.Parse(body)
	var b strings.Builder
	root.ForEach(func(k, v gjson.Result) bool {
		if k.String() != "services" {
			b.WriteString(k.String() + "=" + v.Raw + "\n")
		}
		return true
	})
	root.Get("services").ForEach(func(k, v gjson.Result) bool {
		if k.String() != "llm" {
			b.WriteString(k.String() + "=" + v.Raw + "\n")
		}
		return true
	})
	return b.String()
}

// DeepTutor: Connect adds magpie's profile to the chat service, in the
// shape DeepTutor's own setup writes, and makes it the active one, every
// profile of the user's and every other service kept as written; a sync
// with nothing new writes nothing, and follows the gateway when it moves;
// Disconnect takes magpie's profile out and puts back the user's active
// ids.
func TestDeepTutorConnect(t *testing.T) {
	home, path := deeptutorSandbox(t, deeptutorUser)
	if !slices.ContainsFunc(All(), func(x *Agent) bool {
		return x.ID == "deeptutor" && x.Name == "DeepTutor" && x.Icon == "deeptutor-color"
	}) {
		t.Fatal("DeepTutor is not among the agents")
	}
	a := deeptutorAgent(home)
	if a.Path != path {
		t.Fatalf("path %s", a.Path)
	}
	if !a.Detected() {
		t.Fatal("DeepTutor not found by its runtime home")
	}
	f := a.Field("model")
	if f.Get() != "deepseek-reasoner" {
		t.Fatalf("the user's model reads %q", f.Get())
	}
	var vals []string
	for _, o := range f.Options(a.Values()) {
		vals = append(vals, o.Value)
	}
	if !slices.Contains(vals, "deepseek-chat") || !slices.Contains(vals, "deepseek-reasoner") || !slices.Contains(vals, "relay/glm-4.6") {
		t.Fatalf("options: %v", vals)
	}
	if a.Wired() || a.Notice() != "" {
		t.Fatal("wired before Connect")
	}

	for range 2 { // twice: the user's active ids are kept aside once
		if err := a.Pick("model", "relay/glm-4.6"); err != nil {
			t.Fatal(err)
		}
	}
	gw := gateway.URL()
	got, _ := os.ReadFile(path)
	root := gjson.ParseBytes(got)
	if root.Get("services.llm.active_profile_id").String() != "llm-profile-magpie" || root.Get("services.llm.active_model_id").String() != "llm-model-magpie" {
		t.Fatalf("active ids:\n%s", got)
	}
	ps := root.Get("services.llm.profiles").Array()
	if len(ps) != 3 || ps[0].Raw != gjson.Get(deeptutorUser, "services.llm.profiles.0").Raw || ps[1].Raw != gjson.Get(deeptutorUser, "services.llm.profiles.1").Raw {
		t.Fatalf("the user's profiles changed:\n%s", got)
	}
	want := map[string]string{
		"id": "llm-profile-magpie", "name": "magpie", "binding": "custom",
		"base_url": gw + "/v1", "api_key": agentKeyAt(deeptutorID, gw),
		"api_format": "openai_chat", "wire_api": "chat_completions",
		"models.0.id": "llm-model-magpie", "models.0.model": "relay/glm-4.6",
	}
	for k, w := range want {
		if g := ps[2].Get(k).String(); g != w || w == "" {
			t.Fatalf("%s = %q, want %q\n%s", k, g, w, got)
		}
	}
	if deeptutorRest(t, string(got)) != deeptutorRest(t, deeptutorUser) || root.Get("services.llm.fallbacks").Raw != gjson.Get(deeptutorUser, "services.llm.fallbacks").Raw {
		t.Fatalf("a setting magpie doesn't own changed:\n%s", got)
	}
	if !strings.Contains(string(got), `"name": "推理"`) {
		t.Fatalf("the user's own words were escaped:\n%s", got)
	}
	if f.Get() != "relay/glm-4.6" || !a.Wired() || a.Check() != "" {
		t.Fatalf("connected: %q wired %v check %q", f.Get(), a.Wired(), a.Check())
	}
	// DeepTutor writes the zero byte it locks into an empty lock file;
	// magpie takes the same lock, and leaves it as DeepTutor would
	if b, err := os.ReadFile(filepath.Join(filepath.Dir(path), ".locks", "model_catalog.json.lock")); err != nil || string(b) != "\x00" {
		t.Fatalf("lock file %q, %v", b, err)
	}

	// nothing new: nothing written
	stamp := time.Now().Add(-time.Hour).Truncate(time.Second)
	os.Chtimes(path, stamp, stamp)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); !fi.ModTime().Equal(stamp) {
		t.Fatal("a sync with nothing new wrote model_catalog.json")
	}
	// the gateway moves: the address and the key follow it
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:43999")
	gw2 := gateway.URL()
	if gw2 == gw {
		t.Fatal("the gateway didn't move")
	}
	if a.Check() == "" {
		t.Fatal("no word of the gateway's old address")
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(path)
	if gjson.GetBytes(got, "services.llm.profiles.2.base_url").String() != gw2+"/v1" || gjson.GetBytes(got, "services.llm.profiles.2.api_key").String() != agentKeyAt(deeptutorID, gw2) || a.Check() != "" {
		t.Fatalf("after the move:\n%s\ncheck %q", got, a.Check())
	}
	// a fallback the user added on magpie's profile goes with it
	fb := strings.Replace(string(got), `"fallbacks": [`, `"fallbacks": [{"profile_id": "llm-profile-magpie", "model_id": "llm-model-magpie"},`, 1)
	os.WriteFile(path, []byte(fb), 0o644)

	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(path)
	if !jsonSame(t, gjson.GetBytes(got, "services.llm").Raw, gjson.Get(deeptutorUser, "services.llm").Raw) || deeptutorRest(t, string(got)) != deeptutorRest(t, deeptutorUser) {
		t.Fatalf("after Disconnect:\n%s", got)
	}
	if a.Wired() || f.Get() != "deepseek-reasoner" {
		t.Fatalf("after Disconnect: wired %v, model %q", a.Wired(), f.Get())
	}
	if len(peek("deeptutor:"+path+":was")) != 0 {
		t.Fatal("the stash kept the user's ids after Disconnect")
	}
}

// A DeepTutor that had no chat model picked (its fresh catalog: no
// profiles, active ids null) gets them back as they were.
func TestDeepTutorFreshCatalog(t *testing.T) {
	fresh := `{
  "version": 1,
  "connections": [],
  "services": {
    "llm": {
      "active_profile_id": null,
      "active_model_id": null,
      "profiles": []
    },
    "embedding": {
      "active_profile_id": null,
      "active_model_id": null,
      "profiles": []
    }
  }
}
`
	home, path := deeptutorSandbox(t, fresh)
	a := deeptutorAgent(home)
	if err := a.Pick("model", "relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	if n := len(gjson.Get(mustRead(t, path), "services.llm.profiles").Array()); n != 1 || a.Field("model").Get() != "relay/glm-4.6" {
		t.Fatalf("%d profiles, model %q", n, a.Field("model").Get())
	}
	// no embedding model: the row says magpie doesn't set one
	if a.Notice() != noticeDeepTutorEmbed.String() {
		t.Fatalf("notice %q", a.Notice())
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	got := mustRead(t, path)
	if !jsonSame(t, gjson.Get(got, "services.llm").Raw, gjson.Get(fresh, "services.llm").Raw) {
		t.Fatalf("after Disconnect:\n%s", got)
	}
}

// anan_0615 on X: DeepTutor can pick magpie's embedding models, so with
// none set the row says to pick one of them there when magpie has any,
// rather than that magpie has nothing to do with it; one picked, there is
// nothing to say, and magpie's own writes leave it as it is.
func TestDeepTutorNoticeNamesMagpiesEmbeddings(t *testing.T) {
	home, path := deeptutorSandbox(t, `{"services":{"llm":{"profiles":[]},"embedding":{"active_profile_id":null,"active_model_id":null,"profiles":[]}}}`)
	was := deeptutorProc
	t.Cleanup(func() { deeptutorProc = was })
	deeptutorProc = []string{"no process is called this"}
	a := deeptutorAgent(home)
	if err := a.Pick("model", "relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	if a.Notice() != noticeDeepTutorEmbed.String() {
		t.Fatalf("with no embedding model in magpie: %q", a.Notice())
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"object":"list","data":[{"id":"qwen3.7-plus","object":"model"},{"id":"text-embedding-v4","object":"model"}]}`)
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "qw", Name: "Qwen", Chat: up.URL + "/v1", Key: "k", Models: []string{"qwen3.7-plus"}}); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find("qw")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	if a.Notice() != noticeDeepTutorPick.String() {
		t.Fatalf("with an embedding model in magpie: %q", a.Notice())
	}
	const picked = `{"active_profile_id":"e","active_model_id":"m","profiles":[{"id":"e","provider_ref":{"service":"llm","profile_id":"llm-profile-magpie"},"models":[{"id":"m","model":"qw/text-embedding-v4","dimension":"1024"}]}]}`
	if err := edit.SetJSON(path, edit.KV{Path: "services.embedding", Value: json.RawMessage(picked)}); err != nil {
		t.Fatal(err)
	}
	if a.Notice() != "" {
		t.Fatalf("with one picked: %q", a.Notice())
	}
	for _, act := range []func() error{a.Sync, func() error { return a.Pick("model", "qw/qwen3.7-plus") }, a.Disconnect} {
		if err := act(); err != nil {
			t.Fatal(err)
		}
		if got := gjson.Get(mustRead(t, path), "services.embedding").Raw; !jsonSame(t, got, picked) {
			t.Fatalf("magpie changed the embedding service: %s", got)
		}
	}
}

// Another model picked in magpie changes that model in DeepTutor and
// nothing else of magpie's provider there: the list DeepTutor fetched from
// it, without which its Models pages don't offer it, the services the user
// set it to be used for, a model they added under it and its name stay.
// What DeepTutor kept of the model before goes with that model.
func TestDeepTutorModelChangeKeepsTheProvider(t *testing.T) {
	home, path := deeptutorSandbox(t, deeptutorUser)
	a := deeptutorAgent(home)
	if err := a.Pick("model", "relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	const at = "services.llm.profiles.2."
	theirs := map[string]string{
		"name":              `"My magpie"`,
		"extra_headers":     `{"X-Team":"a"}`,
		"discovery":         `{"status":"connected","models":[{"id":"relay/glm-4.6"},{"id":"relay/bge-m3","services":["embedding"]}],"capabilities":[{"category":"embedding","evidence":"metadata"}]}`,
		"service_overrides": `{"tts":{"enabled":false},"search":{"enabled":true,"binding":"tavily","base_url":"https://mine.example/search"}}`,
		"models":            `[{"id":"mine","name":"Mine","model":"relay/qwen3"},{"id":"llm-model-magpie","name":"relay/glm-4.6","model":"relay/glm-4.6","context_window":"200000"}]`,
	}
	var set []edit.KV
	for k, v := range theirs {
		set = append(set, edit.KV{Path: at + k, Value: json.RawMessage(v)})
	}
	// and what is magpie's to set right again
	set = append(set, edit.KV{Path: at + "api_key", Value: "sk-other"}, edit.KV{Path: at + "wire_api", Value: "responses"}, edit.KV{Path: at + "provider_only", Value: true})
	if err := edit.SetJSON(path, set...); err != nil {
		t.Fatal(err)
	}
	same := func(a, b string) bool { return gjson.Get(a, "@ugly").Raw == gjson.Get(b, "@ugly").Raw }
	theirs["models"] = strings.Replace(theirs["models"], `"name":"relay/glm-4.6","model":"relay/glm-4.6","context_window":"200000"`, `"name":"relay/kimi-k3","model":"relay/kimi-k3"`, 1)
	for range 2 { // the same model picked again changes nothing
		if err := a.Pick("model", "relay/kimi-k3"); err != nil {
			t.Fatal(err)
		}
		got := gjson.Get(mustRead(t, path), strings.TrimSuffix(at, "."))
		for k, v := range theirs {
			if !same(got.Get(k).Raw, v) {
				t.Fatalf("%s is now %s, not %s", k, got.Get(k).Raw, v)
			}
		}
		if got.Get("api_key").String() != agentKeyAt(deeptutorID, gateway.URL()) || got.Get("wire_api").String() != "chat_completions" || got.Get("provider_only").Bool() {
			t.Fatalf("magpie's own fields: %s", got.Raw)
		}
		if a.Field("model").Get() != "relay/kimi-k3" || !a.Wired() {
			t.Fatalf("model %q, wired %v", a.Field("model").Get(), a.Wired())
		}
	}
	// magpie's own model removed there: back, before the user's
	if err := edit.SetJSON(path, edit.KV{Path: at + "models", Value: json.RawMessage(`[{"id":"mine","name":"Mine","model":"relay/qwen3"}]`)}); err != nil {
		t.Fatal(err)
	}
	if err := a.Pick("model", "relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	if got := gjson.Get(mustRead(t, path), at+"models").Raw; !same(got, `[{"id":"llm-model-magpie","name":"relay/glm-4.6","model":"relay/glm-4.6"},{"id":"mine","name":"Mine","model":"relay/qwen3"}]`) {
		t.Fatalf("models %s", got)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, path); !jsonSame(t, gjson.Get(got, "services.llm").Raw, gjson.Get(deeptutorUser, "services.llm").Raw) {
		t.Fatalf("after Disconnect:\n%s", got)
	}
}

// Before Open DeepTutor first ran there is no catalog: magpie asks for
// one run rather than make a file DeepTutor would merge its defaults
// into. A catalog magpie can't read is left alone, never written over.
func TestDeepTutorNoCatalog(t *testing.T) {
	home, path := deeptutorSandbox(t, "")
	a := deeptutorAgent(home)
	if err := a.Pick("model", "relay/glm-4.6"); !errors.Is(err, errDeepTutorFirst) {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("magpie made model_catalog.json")
	}
	for _, bad := range []string{
		`{"services": {"llm": {"profiles": [`, // cut short
		// a comment, which edit reads as JSONC but DeepTutor's json.load
		// refuses (and starts again from its defaults)
		"// mine\n{\"version\": 1, \"services\": {\"llm\": {\"profiles\": []}}}\n",
		`[]`,
	} {
		os.WriteFile(path, []byte(bad), 0o644)
		if err := a.Pick("model", "relay/glm-4.6"); err == nil {
			t.Fatalf("no error for %q", bad)
		}
		if mustRead(t, path) != bad {
			t.Fatalf("magpie wrote over %q", bad)
		}
	}
}

// magpie reads and writes the catalog under DeepTutor's own lock: while
// a DeepTutor holds it, magpie's change waits, then lands once it lets
// go.
func TestDeepTutorTakesItsLock(t *testing.T) {
	home, path := deeptutorSandbox(t, deeptutorUser)
	lp := filepath.Join(filepath.Dir(path), ".locks", "model_catalog.json.lock")
	os.MkdirAll(filepath.Dir(lp), 0o755)
	os.WriteFile(lp, []byte{0}, 0o644)
	unlock, held := filelock.Lock(lp, time.Second)
	if !held {
		t.Fatal("the test couldn't take the lock")
	}
	a := deeptutorAgent(home)
	done := make(chan error, 1)
	go func() { done <- a.Pick("model", "relay/glm-4.6") }()
	// held: nothing lands. A wrong pass here is a slow magpie, never a
	// red for a right one
	select {
	case err := <-done:
		unlock()
		t.Fatalf("the change didn't wait for DeepTutor's lock (err %v)", err)
	case <-time.After(300 * time.Millisecond):
	}
	if mustRead(t, path) != deeptutorUser {
		unlock()
		t.Fatal("written under DeepTutor's lock")
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !a.Wired() {
		t.Fatal("not wired once the lock was let go")
	}
}

// A model of the user's own is picked by its profile and model ids; one
// spelled like magpie's (an OpenRouter "vendor/model") stays theirs while
// magpie's profile isn't the active one.
func TestDeepTutorOwnModel(t *testing.T) {
	own := strings.Replace(deeptutorUser, `"model": "deepseek-chat"`, `"model": "relay/glm-4.6"`, 1)
	home, path := deeptutorSandbox(t, own)
	a := deeptutorAgent(home)
	f := a.Field("model")
	if err := a.Pick("model", "relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	// relay/glm-4.6 is magpie's here (a magpie provider): Connect
	if !a.Wired() {
		t.Fatal("magpie's relay/glm-4.6 not wired")
	}
	// back to the user's own reasoner: magpie's profile goes, theirs is active
	if err := a.Pick("model", "deepseek-reasoner"); err != nil {
		t.Fatal(err)
	}
	got := mustRead(t, path)
	if a.Wired() || f.Get() != "deepseek-reasoner" || strings.Contains(got, "llm-profile-magpie") {
		t.Fatalf("wired %v, model %q\n%s", a.Wired(), f.Get(), got)
	}
	// the user's own model of the same spelling, picked in DeepTutor
	if err := a.Pick("model", "deepseek-chat"); err == nil {
		t.Fatal("deepseek-chat isn't a model here, but was picked")
	}
	os.WriteFile(path, []byte(strings.Replace(own, `"active_model_id": "llm-model-ds-r"`, `"active_model_id": "llm-model-ds-chat"`, 1)), 0o644)
	if a.Wired() || f.Get() != "relay/glm-4.6" || a.Spelled("relay/glm-4.6") {
		t.Fatalf("the user's own relay/glm-4.6 read as magpie's: wired %v", a.Wired())
	}
	if err := a.Pick("model", "deepseek-reasoner"); err != nil {
		t.Fatal(err)
	}
	if gjson.Get(mustRead(t, path), "services.llm.active_model_id").String() != "llm-model-ds-r" {
		t.Fatal("the user's own model not picked by its ids")
	}
}

// Open DeepTutor's runtime home on each OS (apps/desktop/src/main.mjs).
func TestDeepTutorHome(t *testing.T) {
	home := syncHome(t)
	cfg := filepath.Join(home, "xdg")
	var base string
	switch runtime.GOOS {
	case "darwin":
		base = filepath.Join(home, "Library", "Application Support")
	case "windows":
		base = os.Getenv("LOCALAPPDATA")
	default:
		base = cfg
	}
	if got := deeptutorHome(home, cfg); got != filepath.Join(base, "Open DeepTutor", "workspace") || base == "" {
		t.Fatalf("%s (base %s)", got, base)
	}
}

// While Open DeepTutor runs on the chat settings it resolved, the row says
// to restart it and offers a Restart on macOS; closed, it says nothing
// of that.
func TestDeepTutorRestart(t *testing.T) {
	if runtime.GOOS == "windows" {
		// the Restart is a Mac's: findRestartable matches the bundle's
		// executable by filepath.Join, "\" here (#4115)
		return
	}
	home := restartSandbox(t)
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro"}}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(deeptutorHome(home, filepath.Join(home, ".config")), "data", "user", "settings")
	os.MkdirAll(dir, 0o755)
	path := filepath.Join(dir, "model_catalog.json")
	os.WriteFile(path, []byte(deeptutorUser), 0o644)
	apps := filepath.Join(home, "Applications")
	bundle := macApp(t, apps, "Open DeepTutor.app", "org.deeptutor.open-desktop", "Open DeepTutor")
	restartOnMac = true
	appFolders = func() []string { return []string{apps} }
	if restartApps[deeptutorID].mac.id != deeptutorMac.id {
		t.Fatal("no Restart of Open DeepTutor.app")
	}
	start := time.Now().Add(-time.Hour)
	exe := filepath.Join(bundle, "Contents", "MacOS", "Open DeepTutor")
	cmd := filepath.ToSlash(exe)
	running = func(pat string) []runningProc {
		if regexp.MustCompile(pat).MatchString(cmd) {
			return []runningProc{{time.Since(start), exe}}
		}
		return nil
	}
	open := true
	wasRunning := Running
	Running = func(pats ...string) bool {
		for _, p := range pats {
			if open && regexp.MustCompile(p).MatchString(cmd) {
				return true
			}
		}
		return false
	}
	t.Cleanup(func() { Running = wasRunning })
	reads := func(cmd string) bool {
		return slices.ContainsFunc(deeptutorProc, func(p string) bool { return regexp.MustCompile(p).MatchString(cmd) })
	}
	for _, cmd := range []string{
		"/Applications/Open DeepTutor.app/Contents/MacOS/Open DeepTutor",
		"/Applications/Open DeepTutor.app/Contents/MacOS/Open DeepTutor --flag",
		"/opt/open-deeptutor/open-deeptutor", "/usr/bin/open-deeptutor --no-sandbox",
	} {
		if !reads(cmd) {
			t.Fatalf("%s doesn't read as Open DeepTutor", cmd)
		}
	}
	for _, cmd := range []string{
		"/Applications/Open DeepTutor.app/Contents/Frameworks/Open DeepTutor Helper (Renderer).app/Contents/MacOS/Open DeepTutor Helper (Renderer)",
		"/usr/bin/open-deeptutor-helper", "python -m deeptutor_cli.main serve",
	} {
		if reads(cmd) {
			t.Fatalf("%s reads as Open DeepTutor", cmd)
		}
	}

	a := deeptutorAgent(home)
	if a.AppBehind() != nil || a.Notice() != "" {
		t.Fatal("a Restart or notice before magpie changed anything")
	}
	if err := a.Pick("model", "deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if a.Notice() != noticeDeepTutor.String() {
		t.Fatalf("notice: %q", a.Notice())
	}
	open = false
	// closed, with an embedding model of the user's: nothing to say
	if a.Notice() != "" {
		t.Fatalf("notice with DeepTutor closed: %q", a.Notice())
	}
	open = true
	wrote := time.Now().Add(-30 * time.Minute)
	os.Chtimes(path, wrote, wrote)
	if a.AppBehind() == nil {
		t.Fatal("no Restart for Open DeepTutor started before magpie wrote its catalog")
	}
	start = time.Now().Add(-10 * time.Second)
	if a.AppBehind() != nil {
		t.Fatal("a Restart for Open DeepTutor started after magpie's write")
	}
}
