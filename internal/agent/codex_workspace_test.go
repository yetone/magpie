package agent

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

const rulesOpenAI = `allowed_model_providers = ["openai"]`

// codexRules is a workspace's rules as Codex keeps them, signed: rules are
// the fragments of requirements_toml.
func codexRules(user, workspace string, version int, expires time.Time, rules ...string) []byte {
	type fragment struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Contents string `json:"contents"`
	}
	managed := []fragment{}
	for i, r := range rules {
		managed = append(managed, fragment{fmt.Sprint("r", i), "Acme policy", r})
	}
	b, _ := json.Marshal(managed)
	signed := fmt.Sprintf(`{"version":%d,"cached_at":%q,"expires_at":%q,"chatgpt_user_id":%q,"account_id":%q,"bundle":{"config_toml":{"enterprise_managed":[]},"requirements_toml":{"enterprise_managed":%s}}}`,
		version, expires.Add(-time.Hour).UTC().Format(time.RFC3339Nano), expires.UTC().Format(time.RFC3339Nano), user, workspace, b)
	mac := hmac.New(sha256.New, []byte(codexRulesKey))
	mac.Write([]byte(signed))
	var out bytes.Buffer
	json.Indent(&out, []byte(`{"signed_payload":`+signed+`,"signature":"`+base64.StdEncoding.EncodeToString(mac.Sum(nil))+`"}`), "", "  ")
	return out.Bytes()
}

// The copy the real Codex 0.180.0 wrote (a made-up sign-in against a fake
// ChatGPT whose workspace allows "openai" alone) is taken as Codex takes
// it, and not once it is expired, another user's or workspace's, changed
// or cut off.
func TestCodexRulesAsCodexWroteThem(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "codexrules", "codex-0.180.0.json"))
	if err != nil {
		t.Fatal(err)
	}
	const user, workspace = "user-fake0000000000000000", "11111111-1111-4111-8111-111111111111"
	written := time.Date(2026, 12, 27, 0, 43, 55, 0, time.UTC)
	for _, c := range []struct {
		name            string
		raw             []byte
		user, workspace string
		now             time.Time
		want            bool
	}{
		{"as written", raw, user, workspace, written.Add(time.Minute), true},
		{"in its last minute", raw, user, workspace, written.Add(59 * time.Minute), true},
		{"expired", raw, user, workspace, written.Add(61 * time.Minute), false},
		{"another user", raw, "user-other", workspace, written, false},
		{"another workspace", raw, user, "22222222-2222-4222-8222-222222222222", written, false},
		{"no user known", raw, "", workspace, written, false},
		{"changed", bytes.Replace(raw, []byte("Acme policy"), []byte("Other policy"), 1), user, workspace, written, false},
		{"its life made longer", bytes.Replace(raw, []byte(`"expires_at": "2026`), []byte(`"expires_at": "2027`), 1), user, workspace, written, false},
		{"no signature", bytes.Replace(raw, []byte(`"signature"`), []byte(`"other"`), 1), user, workspace, written, false},
		{"cut off", raw[:len(raw)/2], user, workspace, written, false},
		{"empty", nil, user, workspace, written, false},
		{"not Codex's", []byte("[]"), user, workspace, written, false},
	} {
		if got := codexRulesDropMagpie(c.raw, c.user, c.workspace, "", c.now); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// Only rules that keep Codex on OpenAI's own provider and leave magpie's
// out are said: with none about providers, with magpie's among them, with
// another provider Codex ends on or a gateway of the workspace's own, the
// line would be untrue.
func TestCodexRulesThatDropMagpie(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		name  string
		own   string // Codex's own model_provider
		rules []string
		want  bool
	}{
		{"openai alone", "", []string{rulesOpenAI}, true},
		{"openai set in the config too", "openai", []string{rulesOpenAI}, true},
		{"openai pinned", "", []string{"model_provider = \"openai\"\nallowed_model_providers = [\"bedrock\", \"openai\"]"}, true},
		{"the first fragment with a list has it", "", []string{"approval_policy = \"never\"", rulesOpenAI, `allowed_model_providers = ["openai", "magpie"]`}, true},
		{"no rules", "", nil, false},
		{"rules about something else", "", []string{`allowed_approval_policies = ["on-request"]`}, false},
		{"magpie allowed", "", []string{`allowed_model_providers = ["openai", "magpie"]`}, false},
		{"magpie allowed by the fragment that wins", "", []string{`allowed_model_providers = ["openai", "magpie"]`, rulesOpenAI}, false},
		{"nothing allowed", "", []string{`allowed_model_providers = []`}, false},
		{"openai not allowed", "", []string{`allowed_model_providers = ["bedrock"]`}, false},
		{"another one first", "", []string{`allowed_model_providers = ["bedrock", "openai"]`}, false},
		{"another one pinned", "openai", []string{"model_provider = \"bedrock\"\nallowed_model_providers = [\"openai\", \"bedrock\"]"}, false},
		{"another one in the config", "bedrock", []string{rulesOpenAI}, false},
		{"a gateway of the workspace's", "", []string{rulesOpenAI + "\n[gateway]\nurl = \"https://gateway.example.com\""}, false},
		{"a fragment that doesn't parse", "", []string{rulesOpenAI, "allowed_model_providers = ["}, false},
	} {
		raw := codexRules("u", "ws", 1, now.Add(time.Hour), c.rules...)
		if got := codexRulesDropMagpie(raw, "u", "ws", c.own, now); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if codexRulesDropMagpie(codexRules("u", "ws", 2, now.Add(time.Hour), rulesOpenAI), "u", "ws", "", now) {
		t.Error("a copy of a version Codex doesn't take is read")
	}
}

// Codex's row says that the workspace keeps Codex off magpie: for a
// signed-in workspace on a plan Codex fetches rules for ("business" is
// ChatGPT Enterprise), and for none of the rest. Reading leaves every file
// as it was, and the doctor, which answers a gateway key, says only that
// Codex isn't using magpie.
func TestCodexRulesOnItsRow(t *testing.T) {
	signIn := func(plan, workspace string) string {
		claims, _ := json.Marshal(map[string]any{"https://api.openai.com/auth": map[string]any{
			"chatgpt_plan_type": plan, "chatgpt_user_id": "u-1", "chatgpt_account_id": workspace}})
		return `{"auth_mode":"chatgpt","tokens":{"access_token":"x","refresh_token":"r","account_id":"` + workspace + `","id_token":"h.` + base64.RawURLEncoding.EncodeToString(claims) + `.s"}}`
	}
	good := codexRules("u-1", "ws-1", 1, time.Now().Add(time.Hour), rulesOpenAI)
	new180 := []CodexReader{{Kind: "cli", Version: "0.180.0"}, {Kind: "ide", Version: "0.181.0-alpha.3"}}
	home, read := codexHome(t, signIn("business", "ws-1"), "model = \"gpt-5.5\"\n")
	dir := filepath.Join(home, ".codex")
	was := codexReaders
	t.Cleanup(func() { codexReaders = was })
	codexReaders = func(place) []CodexReader { return new180 }
	look := codexLook
	t.Cleanup(func() { codexLook = look })
	codexLook = func(string) (os.FileInfo, error) { return nil, fs.ErrNotExist }
	cx := codex(home)
	if err := cx.Apply("model", "fake/m1"); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !cx.Wired() || !strings.Contains(cfg, "openai_base_url") || strings.Contains(cfg, "model_provider =") {
		t.Fatalf("not beside its ChatGPT sign-in:\n%s", cfg)
	}
	wired := read()
	put := func(name, s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name            string
		plan, workspace string
		rules           []byte
		readers         []CodexReader
		config          string
		want            bool
	}{
		{"ChatGPT Enterprise", "business", "ws-1", good, new180, wired, true},
		{"ChatGPT Edu", "edu", "ws-1", good, new180, wired, true},
		{"written in capitals", "Enterprise", "ws-1", good, new180, wired, true},
		{"ChatGPT Business, which has no rules", "team", "ws-1", good, new180, wired, false},
		{"a personal plan", "plus", "ws-1", good, new180, wired, false},
		{"no copy", "business", "ws-1", nil, new180, wired, false},
		{"another workspace's copy", "business", "ws-2", good, new180, wired, false},
		{"another user's copy", "business", "ws-1", codexRules("u-2", "ws-1", 1, time.Now().Add(time.Hour), rulesOpenAI), new180, wired, false},
		{"an expired copy", "business", "ws-1", codexRules("u-1", "ws-1", 1, time.Now().Add(-time.Minute), rulesOpenAI), new180, wired, false},
		{"a broken copy", "business", "ws-1", good[:len(good)-40], new180, wired, false},
		{"an older Codex, which knows no such rule", "business", "ws-1", good, []CodexReader{{Kind: "cli", Version: "0.180.0"}, {Kind: "ide", Version: "0.175.2"}}, wired, false},
		{"a Codex of no known version", "business", "ws-1", good, []CodexReader{{Kind: "cli", Version: "0.180.0"}, {Kind: "ide"}}, wired, false},
		{"no Codex seen", "business", "ws-1", good, nil, wired, false},
		{"not on magpie", "business", "ws-1", good, new180, "model = \"gpt-5.5\"\n", false},
	} {
		put("auth.json", signIn(c.plan, c.workspace))
		put("config.toml", c.config)
		os.Remove(filepath.Join(dir, "cloud-config-bundle-cache.json"))
		if c.rules != nil {
			put("cloud-config-bundle-cache.json", string(c.rules))
		}
		codexReaders = func(place) []CodexReader { return c.readers }
		before := filesOf(t, dir)
		cx := codex(home)
		said := cx.Outside()
		if (said == noticeCodexRules.String()) != c.want || !c.want && said != "" {
			t.Errorf("%s: says %q, want it said: %v", c.name, said, c.want)
		}
		if after := filesOf(t, dir); !slices.Equal(before, after) {
			t.Errorf("%s: files before:\n%s\nafter:\n%s", c.name, strings.Join(before, "\n"), strings.Join(after, "\n"))
		}
		if !c.want {
			continue
		}
		// the row shows the words themselves, with nothing to press that
		// couldn't help, and none of what the copy holds
		d := cx.DriftShown()
		if d == nil || d.Kind != "outside" || !d.Unserved || d.Detail != said {
			t.Errorf("%s: drift %+v", c.name, d)
		}
		b, _ := json.Marshal(d)
		for _, secret := range []string{"Acme", "ws-1", "u-1", "allowed_model_providers"} {
			if strings.Contains(string(b), secret) {
				t.Errorf("%s: the row says %s: %s", c.name, secret, b)
			}
		}
		was := running
		running = func(string) []runningProc { return nil }
		all := Doctor()
		running = was
		all = slices.DeleteFunc(all, func(f gateway.Finding) bool { return f.About != "codex" })
		if len(all) != 1 || all[0].State != gateway.DoctorProblem || !strings.Contains(all[0].Why, "isn't using magpie") {
			t.Errorf("%s: the doctor says of Codex: %+v", c.name, all)
		}
		b, _ = json.Marshal(all)
		for _, w := range []string{"workspace", "admin", "plan", "rule", "polic", "provider", "chatgpt", "enterprise", "Acme", "ws-1", "u-1"} {
			if strings.Contains(strings.ToLower(string(b)), strings.ToLower(w)) {
				t.Errorf("%s: the doctor says %q to whoever holds a key: %s", c.name, w, b)
			}
		}
	}

	// rules on the device can change what the workspace's do
	put("auth.json", signIn("business", "ws-1"))
	put("config.toml", wired)
	put("cloud-config-bundle-cache.json", string(good))
	codexReaders = func(place) []CodexReader { return new180 }
	for name, found := range map[string]error{"rules on the device": nil, "a device that can't be looked at": fs.ErrPermission} {
		codexLook = func(string) (os.FileInfo, error) { return nil, found }
		if said := codex(home).Outside(); said != "" {
			t.Errorf("%s: %q", name, said)
		}
	}
	codexLook = func(string) (os.FileInfo, error) { return nil, fs.ErrNotExist }

	// with sign-ins left unread, nothing is known of the workspace
	if codex(home).Outside() == "" {
		t.Fatal("not said before discovery is off")
	}
	if err := settings.Save(settings.Settings{NoAccountDiscovery: true}); err != nil {
		t.Fatal(err)
	}
	if said := codex(home).Outside(); said != "" {
		t.Errorf("discovery off: %q", said)
	}
}

// A computer's own rules for Codex are looked for where Codex takes them
// from, and only there: a WSL distro's in the distro.
func TestCodexDeviceRules(t *testing.T) {
	look := codexLook
	t.Cleanup(func() { codexLook = look })
	distro := here("/home/me")
	distro.sys = func(p string) string { return "//wsl.localhost/Ubuntu" + p }
	const managed = "/Library/Managed Preferences/"
	for _, c := range []struct {
		goos string
		at   place
		file string // the one there is
		want bool
	}{
		{"linux", here("/home/me"), "", false},
		{"linux", here("/home/me"), "/etc/codex/requirements.toml", true},
		{"linux", here("/home/me"), "/etc/codex/managed_config.toml", true},
		{"linux", here("/home/me"), "/etc/codex/config.toml", true},
		{"linux", here("/home/me"), managed + "com.openai.codex.plist", false},
		{"darwin", here("/Users/me"), "", false},
		{"darwin", here("/Users/me"), "/etc/codex/requirements.toml", true},
		{"darwin", here("/Users/me"), "/etc/codex/managed_config.toml", true},
		{"darwin", here("/Users/me"), managed + "com.openai.codex.plist", true},
		{"darwin", here("/Users/me"), managed + osUser() + "/com.openai.codex.plist", true},
		{"darwin", here("/Users/me"), managed + "someone-else/com.openai.codex.plist", false},
		{"darwin", here("/Users/me"), managed + "com.example.other.plist", false},
		{"windows", distro, "", false},
		{"windows", distro, "//wsl.localhost/Ubuntu/etc/codex/requirements.toml", true},
		{"windows", distro, "/etc/codex/requirements.toml", false},
	} {
		codexLook = func(p string) (os.FileInfo, error) {
			if p == c.file {
				return nil, nil
			}
			return nil, fs.ErrNotExist
		}
		if got := codexDeviceRules(c.goos, c.at); got != c.want {
			t.Errorf("%s with %q: %v, want %v", c.goos, c.file, got, c.want)
		}
	}
}
