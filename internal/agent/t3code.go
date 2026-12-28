package agent

// T3 Code (pingdotgg/t3code, a GUI that drives Claude Code, Codex, Cursor
// and others; KevinXC on Discord) keeps its settings in
// ~/.t3/userdata/settings.json ($T3CODE_HOME/userdata), a sparse JSON file
// its server watches and reloads on an outside edit. Each provider it lists
// is an instance of a driver, and besides the built-in ones (keyed by the
// driver, "claudeAgent", "codex", …) it takes instances of one's own:
//
//	{"providerInstances":{"<id>":{"driver":"claudeAgent","displayName":…,
//	  "enabled":true,"environment":[{"name":…,"value":…,"sensitive":false}],
//	  "config":{"customModels":[{"slug":…,"name":…,"capabilities":
//	    {"optionDescriptors":[{"id":"effort","type":"select",…}]}}]}}}}
//
// A claudeAgent instance runs Claude Code (Anthropic's Agent SDK, the
// user's ~/.claude settings read as Claude Code reads them) with the
// instance's environment added, and lists Claude's models and its custom
// models, each sent as Claude Code's model. So magpie is an instance of its
// own, "magpie": Claude Code pointed at the gateway (ANTHROPIC_BASE_URL and
// the token Claude Code is routed with, so its requests are Claude Code's
// to the gateway, tiers and all), every magpie model one of its custom
// models, a 1M one marked [1m] as magpie marks it for Claude Code, with
// a Reasoning pick of the levels it takes and a Thinking switch
// (t3Capabilities). It is
// magpie's alone: the user's own instances, their custom models and T3's
// other keys stay as they are, and off takes only it out. A binary path or
// Claude home the user gave T3's own Claude is carried over, so it runs the
// same Claude Code.
//
// T3 Code runs each thread on the harness of the instance its model is
// picked from, so with magpie on Claude Code alone every magpie model ran
// there (karissasel_ on X: "can't pick the harness, it's Claude Code").
// So magpie has a Codex instance too, "magpie-codex" (magpie · Codex): a
// codex instance whose launchArgs, which T3 passes to `codex app-server`
// and `codex exec` (codexLaunchArgs.ts), are Codex's own -c overrides
// making magpie its model provider and magpie's model catalog for T3
// (magpie-codex-models.json beside settings.json) its catalog, so T3's
// picker lists every magpie model under it from Codex's model/list. The
// user's ~/.codex config.toml isn't written: the overrides are this
// instance's alone, and T3's own Codex stays as it is. It is written with
// magpie's instance; one the user removed in T3 isn't brought back by a
// sync (t3CodexOffered), only by turning magpie on again. Its name, whether
// it is on, and the keys magpie doesn't write are the user's; the launch
// arguments and the catalog are magpie's.
//
// The settings environment (~/.claude/settings.json's env) is applied over
// the process', so a Claude Code routed elsewhere in its own settings
// takes its requests there; one routed through magpie or not routed at all
// asks the gateway. A provider switch on there (CLAUDE_CODE_USE_BEDROCK, …)
// takes it to that cloud, which Check says.

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// t3Instance is the key of magpie's provider instance in T3 Code's
// settings.json, and t3CodexInstance that of its Codex one.
const (
	t3Instance      = "providerInstances." + magpieID
	t3CodexInstance = "providerInstances." + magpieID + "-codex"
)

// t3CodexOffered is the stash key that says magpie has written its Codex
// instance into T3 Code's settings: one gone after that the user removed in
// T3, and a sync doesn't bring it back.
const t3CodexOffered = "t3code.codex"

// what T3 Code's Claude Code is taken past magpie by (Check, Outside)
var (
	noticeT3FlagOff         = newNotice("The ANTHROPIC_BASE_URL in the launch arguments of magpie's instance in T3 Code ({file}) is {url}, not magpie's gateway at {gateway}.")
	noticeT3BaseElsewhere   = newNotice("{file} sets ANTHROPIC_BASE_URL to {url}, which Claude Code puts over magpie's instance in T3 Code: reconnect to have the instance's launch arguments name magpie, which win over it.")
	noticeT3BaseOwnSettings = newNotice("{file} sets ANTHROPIC_BASE_URL to {url}, which Claude Code puts over magpie's instance in T3 Code, whose own --settings names a file magpie leaves alone: take it out there to go through magpie.")
)

// t3Base is T3 Code's folder for home: $T3CODE_HOME, else ~/.t3. Its
// settings are userdata/settings.json in it.
func t3Base(home string) string { return appdir.T3Code(home) }

// t3CodexRunsIn reports whether T3 Code's settings for home have magpie's
// Codex instance (t3CodexInstance) running Codex in the Codex home dir:
// its homePath, ~ being home, or Codex's own home when it gives none.
// Codex keeps the provider each thread was started on and resumes it
// there, whatever the instance's -c model_provider says, so the threads
// that instance starts are on magpie while config.toml names another
// provider, and are T3's to resume through magpie. Settings there that
// can't be read say yes: what they hold is unknown.
func t3CodexRunsIn(home, dir string) bool {
	path := filepath.Join(t3Base(home), "userdata", "settings.json")
	if _, err := os.Stat(path); err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	if !edit.HasJSON(path, t3CodexInstance) {
		raw, err := os.ReadFile(path)
		return err != nil || !json.Valid(raw)
	}
	h, _ := edit.GetJSON(path, t3CodexInstance+".config.homePath")
	h = strings.TrimSpace(h)
	if h == "" {
		return true
	}
	if h == "~" || strings.HasPrefix(h, "~/") || strings.HasPrefix(h, `~\`) {
		h = filepath.Join(home, h[1:])
	}
	if filepath.Clean(h) == filepath.Clean(dir) {
		return true
	}
	a, err := os.Stat(h)
	if err != nil {
		return false
	}
	b, err := os.Stat(dir)
	return err == nil && os.SameFile(a, b)
}

func t3code(home string) *Agent {
	base := t3Base(home)
	path := filepath.Join(base, "userdata", "settings.json")
	claudeOn := func() bool { return edit.HasJSON(path, t3Instance) }
	// either of magpie's instances: one the user removed in T3 leaves
	// magpie on in the other
	wired := func() bool {
		ok := edit.HasJSON(path, t3CodexInstance)
		return ok || claudeOn()
	}
	return &Agent{
		ID: "t3code", Name: "T3 Code", Icon: "t3code", Aliases: []string{"t3", "t3-code"},
		Dir: base, Path: path,
		// ~/.t3 is made at its first start; a Mac app never opened yet is
		// found by its bundle. No command: `t3` is a common name.
		detect:   func() bool { return isDir(base) || t3App(home) },
		ListOnly: true,
		Sync: func() error {
			var wrote t3Window
			if err := syncJSON(path, t3Instance, func() any {
				v, w := t3MergedAt(home, path, gateway.URL())
				wrote = w
				return v
			}); err != nil {
				return err
			}
			t3WindowsKept(wrote)
			return t3CodexSync(path, gateway.URL())
		},
		// its custom models are the models picked for it (#1508)
		ListsModels: true,
		// magpie's instance still on the gateway, as for every agent with
		// a Check (TestDriftUnwiredEveryAgent, TestPortMovesEveryAgent)
		Check: func() string {
			if !wired() {
				return ""
			}
			if why := t3CodexOff(path, gateway.URL()); why != "" {
				return why
			}
			if !claudeOn() {
				return ""
			}
			if why := wiringOff("T3 Code", path, func(k string) (string, bool) { return t3EnvOf(path, k) }, "ANTHROPIC_BASE_URL", gateway.URL()); why != "" {
				return why
			}
			// Claude Code applies its own settings' env over the instance
			// env T3 adds, so an ANTHROPIC_BASE_URL set there (CC Switch,
			// Billion Context and other Claude Code routers write one)
			// wins over magpie's; the gateway in the instance's --settings
			// wins over that (t3ClaudeArgs), and setting magpie again puts
			// it back where it is gone or off. One managed settings name is
			// Outside's, as is any while the user's own --settings names a
			// file.
			if u, ok := t3FlagBase(path); ok {
				if u == gateway.URL() || reachesMagpie(u, gateway.URL()) {
					return ""
				}
				return noticeT3FlagOff.say("file", filepath.Base(path), "url", u, "gateway", gateway.URL())
			}
			if t3OwnSettings(path) {
				return ""
			}
			at, settings := t3ClaudeAt(home, path)
			managed := claudeManagedAt(at)
			if f, u := claudeBaseURLIn(at, managed, settings, claudeGlobal(at, filepath.Dir(settings))); u != "" && f != managed {
				return noticeT3BaseElsewhere.say("file", at.native(f), "url", u)
			}
			return ""
		},
		// what setting magpie's instance again can't change: an
		// administrator's base URL, which wins over flag settings too; a
		// base URL in Claude Code's settings while the user's own
		// --settings names a file, where magpie's can't go; a provider
		// switch in a file or the shell T3 was started from, which takes
		// it to that cloud whatever the base URL. magpie only says so, as
		// those are Claude Code's, wired or not
		Outside: func() string {
			if !claudeOn() {
				return ""
			}
			at, settings := t3ClaudeAt(home, path)
			managed := claudeManagedAt(at)
			if f, u := claudeBaseURLIn(at, managed, settings, claudeGlobal(at, filepath.Dir(settings))); u != "" {
				if f == managed {
					return noticeClaudeManagedBase.say("file", at.native(f), "url", u)
				}
				if t3OwnSettings(path) {
					return noticeT3BaseOwnSettings.say("file", at.native(f), "url", u)
				}
			}
			return claudeCloud(at, settings)
		},
		Fields: []Field{{
			Key: "provider", Label: "provider", Wire: true,
			Get: func() string {
				if wired() {
					return magpieID
				}
				return ""
			},
			Set: func(v string) error {
				if v == "" {
					if err := edit.DelJSON(path, t3CodexInstance); err != nil {
						return err
					}
					os.Remove(t3CodexCatalog(path))
					forget(t3CodexOffered)
					return edit.DelJSON(path, t3Instance)
				}
				inst, wrote := t3MergedAt(home, path, gateway.URL())
				if err := edit.SetJSON(path, edit.KV{Path: t3Instance, Value: inst}); err != nil {
					return err
				}
				t3WindowsKept(wrote)
				return t3CodexPut(path, gateway.URL())
			},
			Options: func(map[string]string) []Option {
				return []Option{{Value: magpieID, Label: "magpie", Icon: "magpie", Note: "every magpie model in T3 Code twice: magpie on Claude Code, magpie · Codex on Codex; pick one in T3's model picker"}}
			},
		}},
	}
}

// t3App reports whether T3 Code's app is in a Mac's Applications, by the
// names its builds take.
func t3App(home string) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	for _, d := range macAppFolders(home) {
		// the names its builds take (resolveDesktopProductName in its
		// scripts/build-desktop-artifact.ts: "T3 Code (Nightly)" on the
		// nightly channel, else apps/desktop's productName, "T3 Code
		// (Beta)" now and "T3 Code (Alpha)" before)
		for _, n := range []string{"T3 Code (Beta).app", "T3 Code (Nightly).app", "T3 Code (Alpha).app", "T3 Code.app"} {
			if _, err := os.Stat(filepath.Join(d, n)); err == nil {
				return true
			}
		}
	}
	return false
}

// t3InstanceJSON is magpie's provider instance in T3 Code's settings.json
// at path: a claudeAgent instance named magpie on the gateway at gw, with
// every magpie model as a custom model, and the binary path and Claude
// home of T3's own Claude when the user gave them one.
func t3InstanceJSON(path, gw string) map[string]any {
	home, _ := os.UserHomeDir()
	v, _ := t3InstanceAt(home, path, gw)
	return v
}

// t3InstanceAt is t3InstanceJSON for T3 Code under home, with the windows
// of magpie's it holds (t3ClaudeArgsWindows), for t3WindowsKept once it
// is written.
func t3InstanceAt(home, path, gw string) (map[string]any, t3Window) {
	mark := claude1MFor("t3code")
	models := []map[string]any{}
	for _, m := range sharedModels("t3code") {
		// Claude Code reads a dotted Claude version as Claude Opus 4
		e := map[string]any{"slug": provider.ClaudeSpelled(mark(m.ID)), "name": m.Name}
		if c := t3Capabilities(m.ID, m.Efforts); c != nil {
			e["capabilities"] = c
		}
		models = append(models, e)
	}
	config := map[string]any{"customModels": models}
	for _, k := range []string{"binaryPath", "homePath"} {
		// the user's Claude instance, else the setting it was before T3
		// had instances
		v, _ := edit.GetJSON(path, "providerInstances.claudeAgent.config."+k)
		if v == "" {
			v, _ = edit.GetJSON(path, "providers.claudeAgent."+k)
		}
		if v = strings.TrimSpace(v); v != "" {
			config[k] = v
		}
	}
	// the gateway again as flag settings, which Claude Code puts over its
	// own settings files (t3ClaudeArgs), in the launch arguments the user
	// gave magpie's instance
	// and each model's window (t3Windows), magpie's as long as it still
	// says what magpie wrote last
	theirs, _ := edit.GetJSON(path, t3Instance+".config.launchArgs")
	had := t3WindowsWritten()
	args, wrote := t3ClaudeArgsWindows(theirs, gw, t3Windows(home, path, t3SettingsOf(theirs).inline, had), had)
	if args != "" {
		config["launchArgs"] = args
	}
	environment := []map[string]any{
		{"name": "ANTHROPIC_BASE_URL", "value": gw, "sensitive": false},
		{"name": "ANTHROPIC_AUTH_TOKEN", "value": t3Key(gw), "sensitive": false},
	}
	if t3KeyHelped(gw) {
		environment = append(environment, map[string]any{"name": t3KeyVar, "value": t3Key(gw), "sensitive": false})
	}
	// auto mode's review off unless every model it lists is one whose
	// review comes back, as for Claude Code itself (claudeReviewEnv), and
	// while the Claude Code it runs heeds it (claudeLocalCheckEnds); a value
	// in the user's ~/.claude settings comes after it
	bin, _ := config["binaryPath"].(string)
	if !claudeReviewed([]string{"t3code"}) && claudeChecksLocally(func() []string { return t3ClaudeVersions(bin) }) {
		environment = append(environment, map[string]any{"name": claudeReviewEnv, "value": "0", "sensitive": false})
	}
	// tool search on, as for Claude Code itself (claudeSearchEnv): the
	// Claude Code T3 runs may be one from before 2.1.304, which sends every
	// MCP tool's definition on each request behind magpie
	environment = append(environment, map[string]any{"name": claudeSearchEnv, "value": "true", "sensitive": false})
	return map[string]any{
		"driver": "claudeAgent", "displayName": "magpie", "enabled": true,
		"environment": environment,
		"config":      config,
	}, wrote
}

// t3Env is the environment variables of magpie's instance that magpie
// sets: the gateway's address and key, and auto mode's review. Tool search
// (claudeSearchEnv) is magpie's only until the user gives it a value there.
var t3Env = []string{"ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN", t3KeyVar, claudeReviewEnv}

// t3EnvOf is the value of the environment variable named k on magpie's
// instance in the T3 settings at path.
func t3EnvOf(path, k string) (string, bool) {
	cur, ok := edit.GetJSON(path, t3Instance+".environment")
	if !ok {
		return "", false
	}
	var env []map[string]any
	if json.Unmarshal([]byte(cur), &env) != nil {
		return "", false
	}
	for _, v := range env {
		if n, _ := v["name"].(string); n == k {
			s, _ := v["value"].(string)
			return s, true
		}
	}
	return "", false
}

// t3Merged is magpie's instance as t3InstanceJSON writes it, merged into
// the one at path: what the user set on it in T3 Code's own settings
// stays (#2030, Kanscape: its name and Auto-compact after were reset on
// every start). Its name, whether it is on, and every key magpie doesn't
// write (config.autoCompactWindow, accentColor) are theirs, as are the
// environment variables besides magpie's own and the launch arguments
// besides the gateway's in their --settings (t3ClaudeArgs). The custom
// models and the gateway's variables are magpie's, and so is a binary
// path or Claude home while T3's own Claude has one to carry over.
// Only magpie's instance is read: another, such as T3's own Claude, lends
// it nothing of the user's.
func t3Merged(path, gw string) any {
	home, _ := os.UserHomeDir()
	v, _ := t3MergedAt(home, path, gw)
	return v
}

// t3MergedAt is t3Merged for T3 Code under home, with the windows of
// magpie's it holds.
func t3MergedAt(home, path, gw string) (any, t3Window) {
	want, wrote := t3InstanceAt(home, path, gw)
	cur, ok := edit.GetJSON(path, t3Instance)
	if !ok {
		return want, wrote
	}
	var have map[string]json.RawMessage
	if json.Unmarshal([]byte(cur), &have) != nil || have == nil {
		return want, wrote
	}
	var name string
	if json.Unmarshal(have["displayName"], &name) == nil && strings.TrimSpace(name) != "" {
		want["displayName"] = name
	}
	var on bool
	if json.Unmarshal(have["enabled"], &on) == nil {
		want["enabled"] = on
	}
	var theirs []map[string]any
	if json.Unmarshal(have["environment"], &theirs) == nil {
		env := want["environment"].([]map[string]any)
		for _, v := range theirs {
			if n, _ := v["name"].(string); n == claudeSearchEnv {
				env = slices.DeleteFunc(env, func(m map[string]any) bool { return m["name"] == claudeSearchEnv })
			}
			// a provider switch would take magpie's instance past the
			// gateway (claudeClouds), so it doesn't stay on magpie's
			if n, _ := v["name"].(string); n != "" && !slices.Contains(t3Env, n) && !slices.Contains(agentenv.ClaudeProviders, n) {
				env = append(env, v)
			}
		}
		want["environment"] = env
	}
	b, err := json.Marshal(want)
	var w map[string]json.RawMessage
	if err != nil || json.Unmarshal(b, &w) != nil {
		return want, wrote
	}
	return mergeTheirs(have, w, []string{"environment"}), wrote
}

// t3EffortLabels are T3 Code's names for Claude Code's levels, as its own
// Claude models show them.
var t3EffortLabels = map[string]string{"low": "Low", "medium": "Medium", "high": "High", "xhigh": "Extra High", "max": "Max"}

// t3Capabilities is the picks T3 Code shows beside a custom model: without
// them it shows none and sends no effort, so every magpie model ran at
// whatever Claude Code took (KevinXC on Discord). Reasoning is the levels
// of Claude Code's the model takes, medium chosen first as on T3's own
// Claude models (else the lowest); T3 hands the level to Claude Code as it
// is, which sends it to the gateway. Thinking, on at first, is the switch
// T3's own Claude Haiku has, for a model that thinks at some level: T3 sets
// Claude Code's alwaysThinkingEnabled by it, and Claude Code's requests with
// thinking off ask the gateway with none. nil for a model with neither.
func t3Capabilities(id string, efforts []string) map[string]any {
	var descriptors []map[string]any
	var options []map[string]any
	for _, l := range claudeEffortsFor(id) {
		if contains(efforts, l) {
			options = append(options, map[string]any{"id": l, "label": t3EffortLabels[l]})
		}
	}
	if len(options) > 0 {
		def := options[0]
		for _, o := range options {
			if o["id"] == "medium" {
				def = o
			}
		}
		def["isDefault"] = true
		descriptors = append(descriptors, map[string]any{"id": "effort", "label": "Reasoning", "type": "select", "options": options})
	}
	if slices.ContainsFunc(efforts, func(l string) bool { return l != "none" }) {
		descriptors = append(descriptors, map[string]any{"id": "thinking", "label": "Thinking", "type": "boolean", "currentValue": true})
	}
	if len(descriptors) == 0 {
		return nil
	}
	return map[string]any{"optionDescriptors": descriptors}
}

// t3CodexCatalog is the model catalog of magpie's Codex instance in T3
// Code, beside its settings.json at path.
func t3CodexCatalog(path string) string {
	return filepath.Join(filepath.Dir(path), "magpie-codex-models.json")
}

// t3TOML is s as a TOML basic string: JSON's quoting, which TOML reads
// alike, with nothing escaped for HTML.
func t3TOML(s string) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

// t3Arg is Codex's -c override of key to the TOML value v, quoted as T3
// Code's tokenizeCliArgs reads a double-quoted argument: \ before ", \,
// $ and `, so it comes to Codex as written.
func t3Arg(key, v string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`")
	return `-c "` + r.Replace(key+"="+v) + `"`
}

// t3CodexBase is the override of the base URL magpie's Codex instance
// reaches the gateway at gw by.
func t3CodexBase(gw string) string {
	return t3Arg("model_providers."+magpieID+".base_url", t3TOML(gw+"/v1"))
}

// t3CodexArgs is the launch arguments of magpie's Codex instance: magpie
// as Codex's provider, as Codex's own [model_providers.magpie] is when
// magpie is its provider (codex.go's putProvider), and its catalog.
// requires_openai_auth is explicitly false so it never inherits
// requires_openai_auth = true from ~/.codex/config.toml (which codex.go
// writes for the Codex desktop app alongside a ChatGPT sign-in): with it
// inherited, T3 Code's account/read probe ran Codex's workspace routing
// discovery against chatgpt.com and disconnected magpie · Codex whenever
// that timed out (luckypfu on X), and Codex withheld the actor-auth image
// tool.
//
// A key that is a secret (t3Secret) isn't among them: T3 Code gives them to
// Codex on its command line, which every account on the computer reads with
// ps, and the key is asked to keep those out. Codex takes it from the
// instance's environment then (t3CodexJSON), env_key coming before an
// experimental_bearer_token of ~/.codex/config.toml's.
func t3CodexArgs(path, gw string) string {
	p := "model_providers." + magpieID + "."
	key := t3Arg(p+"experimental_bearer_token", t3TOML(keyAt(gw)))
	if t3Secret(gw) {
		key = t3Arg(p+"env_key", t3TOML(t3KeyVar))
	}
	return strings.Join([]string{
		t3Arg("model_provider", t3TOML(magpieID)),
		t3Arg(p+"name", t3TOML("magpie")),
		t3CodexBase(gw),
		t3Arg(p+"wire_api", t3TOML("responses")),
		key,
		t3Arg(p+"requires_openai_auth", "false"),
		// the image tool, as on Codex's own table (putProvider)
		t3Arg(p+"http_headers", `{"x-openai-actor-authorization"="magpie"}`),
		t3Arg("model_catalog_json", t3TOML(t3CodexCatalog(path))),
	}, " ")
}

// t3CodexJSON is magpie's Codex instance in T3 Code's settings.json at
// path, with the binary path and Codex home of T3's own Codex when the
// user gave them one.
func t3CodexJSON(path, gw string) map[string]any {
	config := map[string]any{"launchArgs": t3CodexArgs(path, gw)}
	for _, k := range []string{"binaryPath", "homePath"} {
		v, _ := edit.GetJSON(path, "providerInstances.codex.config."+k)
		if v == "" {
			v, _ = edit.GetJSON(path, "providers.codex."+k)
		}
		if v = strings.TrimSpace(v); v != "" {
			config[k] = v
		}
	}
	v := map[string]any{"driver": "codex", "displayName": "magpie · Codex", "enabled": true, "config": config}
	if t3Secret(gw) {
		v["environment"] = []map[string]any{{"name": t3KeyVar, "value": keyAt(gw), "sensitive": false}}
	}
	return v
}

// t3CodexMerged is t3CodexJSON merged into the instance at path: the
// user's name, whether it is on, keys magpie doesn't write and environment
// variables besides the key's (t3KeyVar) stay.
func t3CodexMerged(path, gw string) any {
	want := t3CodexJSON(path, gw)
	cur, ok := edit.GetJSON(path, t3CodexInstance)
	if !ok {
		return want
	}
	var have map[string]json.RawMessage
	if json.Unmarshal([]byte(cur), &have) != nil || have == nil {
		return want
	}
	var name string
	if json.Unmarshal(have["displayName"], &name) == nil && strings.TrimSpace(name) != "" {
		want["displayName"] = name
	}
	var on bool
	if json.Unmarshal(have["enabled"], &on) == nil {
		want["enabled"] = on
	}
	var env []map[string]any
	_ = json.Unmarshal(have["environment"], &env)
	theirs := slices.DeleteFunc(slices.Clone(env), func(v map[string]any) bool { return v["name"] == t3KeyVar })
	if ours, _ := want["environment"].([]map[string]any); len(ours) > 0 {
		want["environment"] = append(ours, theirs...)
	} else if len(theirs) == 0 && len(env) > 0 {
		delete(have, "environment")
	} else if len(theirs) < len(env) {
		want["environment"] = theirs
	}
	b, err := json.Marshal(want)
	var w map[string]json.RawMessage
	if err != nil || json.Unmarshal(b, &w) != nil {
		return want
	}
	return mergeTheirs(have, w, []string{"environment"})
}

// t3CodexPut writes magpie's Codex instance and its catalog into T3
// Code's settings at path.
func t3CodexPut(path, gw string) error {
	if err := t3CodexCatalogPut(path); err != nil {
		return err
	}
	if err := edit.SetJSON(path, edit.KV{Path: t3CodexInstance, Value: t3CodexMerged(path, gw)}); err != nil {
		return err
	}
	stash(map[string]string{t3CodexOffered: "1"})
	return nil
}

// t3CodexCatalogPut writes the models picked for T3 Code as Codex's
// catalog for magpie's Codex instance, when it changed. Codex reads it, so
// it has Codex's own levels, Ultra and Persistent, as well (#11036).
func t3CodexCatalogPut(path string) error {
	cat := t3CodexCatalog(path)
	b := codexcat.CatalogAt(codexCatalogModels("t3code"), "")
	if cur, err := os.ReadFile(cat); err == nil && bytes.Equal(cur, b) {
		return nil
	}
	return edit.WriteAtomic(cat, b)
}

// t3CodexSync brings magpie's Codex instance up to the catalog and the
// gateway, and writes it beside magpie's Claude Code instance an older
// magpie wrote alone. One the user removed stays removed.
func t3CodexSync(path, gw string) error {
	if !edit.HasJSON(path, t3CodexInstance) {
		if !edit.HasJSON(path, t3Instance) || t3Stashed(t3CodexOffered) {
			return nil
		}
		return t3CodexPut(path, gw)
	}
	if err := t3CodexCatalogPut(path); err != nil {
		return err
	}
	return syncJSON(path, t3CodexInstance, func() any { return t3CodexMerged(path, gw) })
}

var noticeT3CodexOff = newNotice("T3 Code's magpie · Codex launch arguments ({file}) no longer reach magpie's gateway at {gateway}.")

// t3CodexOff says when magpie's Codex instance no longer reaches the
// gateway at gw: its launch arguments lost magpie's base URL, or name
// another address that isn't a way to magpie (reachesMagpie: a proxy the
// user put in front of it is kept, as for every agent).
func t3CodexOff(path, gw string) string {
	if !edit.HasJSON(path, t3CodexInstance) {
		return ""
	}
	args, _ := edit.GetJSON(path, t3CodexInstance+".config.launchArgs")
	want := gw + "/v1"
	if v := t3CodexBaseOf(args); v == want || v != "" && reachesMagpie(v, want) {
		return ""
	}
	return noticeT3CodexOff.say("file", filepath.Base(path), "gateway", gw)
}

// t3CodexBaseOf is the base URL the -c overrides in launchArgs give
// magpie's Codex provider, as T3 tokenizes them; "" when none does.
func t3CodexBaseOf(args string) string {
	toks := t3Tokens(args)
	base := ""
	for i := 0; i+1 < len(toks); i++ {
		if toks[i] != "-c" && toks[i] != "--config" {
			continue
		}
		k, v, ok := strings.Cut(toks[i+1], "=")
		i++
		if !ok || strings.TrimSpace(k) != "model_providers."+magpieID+".base_url" {
			continue
		}
		// a TOML basic string, as t3TOML writes it; the last one wins
		var s string
		if json.Unmarshal([]byte(strings.TrimSpace(v)), &s) == nil {
			base = s
		} else {
			base = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return base
}

// t3Stashed reports whether the stash holds key.
func t3Stashed(key string) bool {
	stashMu.Lock()
	defer stashMu.Unlock()
	return stashShared()[key] != ""
}

// t3Tokens is T3 Code's tokenizeCliArgs (packages/shared/src/cliArgs.ts),
// which splits an instance's launchArgs into the arguments it passes to
// `codex app-server`, or, for a Claude instance, reads as Claude Code's.
func t3Tokens(s string) []string {
	var out []string
	for _, t := range t3Split(s) {
		out = append(out, t.v)
	}
	return out
}

// t3Tok is an argument of launchArgs as T3 Code reads it, and where it is
// in them: the runes from up to to.
type t3Tok struct {
	v        string
	from, to int
}

// t3Split is t3Tokens with where each argument is, in runes of s.
func t3Split(s string) []t3Tok {
	in := []rune(s)
	var out []t3Tok
	cur, quote, quoted, from := "", rune(0), false, -1
	space := func(r rune) bool { return strings.ContainsRune(" \t\n\r\f\v", r) }
	for i := 0; i < len(in); i++ {
		c := in[i]
		if quote != 0 {
			switch {
			case c == quote:
				quote, quoted = 0, true
			case c == '\\' && quote == '"' && i+1 < len(in) && strings.ContainsRune("\"\\$`", in[i+1]):
				cur += string(in[i+1])
				i++
			default:
				cur += string(c)
			}
			continue
		}
		if from < 0 && !space(c) {
			from = i
		}
		switch {
		case c == '\'' || c == '"':
			quote, quoted = c, true
		case space(c):
			if cur != "" || quoted {
				out = append(out, t3Tok{cur, from, i})
			}
			cur, quoted, from = "", false, -1
		case c == '\\' && i+1 < len(in) && (space(in[i+1]) || in[i+1] == '\'' || in[i+1] == '"'):
			cur += string(in[i+1])
			i++
		default:
			cur += string(c)
		}
	}
	if cur != "" || quoted {
		out = append(out, t3Tok{cur, from, len(in)})
	}
	return out
}

// t3Settings is the --settings argument T3 Code reads from a Claude
// instance's launchArgs (readClaudeLaunchArgSettings): the last one, as
// parseCliArgs keeps it, with --append-system-prompt taking the argument
// after it whatever it is, and nothing after a bare -- read. at is false
// when there is none; inline is its JSON when the value is inline JSON,
// nil when it names a file or can't be read (the user's own, which magpie
// leaves alone).
type t3Settings struct {
	at       bool
	from, to int // runes of launchArgs the flag and its value take up
	inline   map[string]any
}

func t3SettingsOf(args string) t3Settings {
	toks := t3Split(args)
	var s t3Settings
	for i := 0; i < len(toks); i++ {
		v := toks[i].v
		if v == "--" {
			break
		}
		if !strings.HasPrefix(v, "--") {
			continue
		}
		start := toks[i].from
		name, val, eq := strings.Cut(v[2:], "=")
		end, has := toks[i].to, eq
		if !eq && i+1 < len(toks) && (name == "append-system-prompt" || !strings.HasPrefix(toks[i+1].v, "--")) {
			val, end, has = toks[i+1].v, toks[i+1].to, true
			i++
		}
		if name != "settings" {
			continue
		}
		s = t3Settings{at: true, from: start, to: end}
		var m map[string]any
		if t := strings.TrimSpace(val); has && strings.HasPrefix(t, "{") && json.Unmarshal([]byte(t), &m) == nil && m != nil {
			s.inline = m
		}
	}
	return s
}

// t3ClaudeArgs is launchArgs, the ones of magpie's Claude instance, with
// magpie's gateway at gw and its key in the env of their --settings: so
// Claude Code takes them as flag settings, which win over its own
// settings files, where another router's ANTHROPIC_BASE_URL (CC Switch's,
// Billion Context's) beat the instance env T3 adds, and the instance
// stayed off magpie whatever Reconnect wrote (jimlee0824v2 on X). An
// inline --settings of the user's keeps all the rest of it; one that
// names a file is theirs, left as it is, and false says magpie's aren't
// there.
func t3ClaudeArgs(args, gw string) (string, bool) {
	out, _ := t3ClaudeArgsWindows(args, gw, t3Window{}, t3Window{})
	return out, out != args || t3SettingsOf(args).inline != nil
}

// t3ClaudeArgsWindows is t3ClaudeArgs with the windows of want in the
// --settings too (t3Windows): the window Claude Code is told and each
// model's auto-compact window. A value there that isn't the one magpie
// wrote last (had) is the user's and stays; magpie's that want no longer
// has goes. It answers what of magpie's is there now, for the next time.
func t3ClaudeArgsWindows(args, gw string, want, had t3Window) (string, t3Window) {
	var wrote t3Window
	s := t3SettingsOf(args)
	if s.at && s.inline == nil {
		return args, wrote
	}
	m := s.inline
	if m == nil {
		m = map[string]any{}
	}
	env, _ := m["env"].(map[string]any)
	if env == nil {
		env = map[string]any{}
	}
	env["ANTHROPIC_BASE_URL"] = gw
	t3ClaudeKey(m, env, gw)
	// the thread's model for every call Claude Code makes beside its
	// turns, not the models Claude Code's own settings name (t3Thread); a
	// value of the user's own here stays
	for _, k := range t3Thread {
		if v, ok := env[k]; !ok || v == gateway.T3ThreadModel {
			env[k] = gateway.T3ThreadModel
		}
	}
	// and its subagents on the thread's model too: an empty model is
	// none, so the one set in Claude Code's settings.json isn't taken
	if _, ok := env["CLAUDE_CODE_SUBAGENT_MODEL"]; !ok {
		env["CLAUDE_CODE_SUBAGENT_MODEL"] = ""
	}
	// the window Claude Code is told, for the models it doesn't know
	// (claudeContextEnv): the largest of magpie's, as each below it is
	// held to its own under modelSettings
	v, has := env[claudeContextEnv]
	cur, _ := v.(string)
	switch {
	case has && (had.Top == 0 || cur != strconv.Itoa(had.Top)):
		// the user's
	case want.Top > 0:
		env[claudeContextEnv] = strconv.Itoa(want.Top)
		wrote.Top = want.Top
	default:
		delete(env, claudeContextEnv)
	}
	m["env"] = env
	// each model's own auto-compact window, as Claude Code and T3 Code
	// look it up by the model's id, [1m] dropped
	per, _ := m["modelSettings"].(map[string]any)
	if per == nil {
		per = map[string]any{}
	}
	at := func(k string) (float64, bool, bool) {
		e, _ := per[k].(map[string]any)
		v, has := e["autoCompactWindow"]
		n, num := v.(float64)
		return n, has, num
	}
	ids := slices.Sorted(maps.Keys(want.Models))
	for k, n := range had.Models {
		if _, keep := want.Models[k]; keep {
			continue
		}
		if v, _, num := at(k); num && v == float64(n) {
			e := per[k].(map[string]any)
			delete(e, "autoCompactWindow")
			if len(e) == 0 {
				delete(per, k)
			}
		}
	}
	for _, k := range ids {
		n := want.Models[k]
		v, has, num := at(k)
		if has && !(num && had.Models[k] != 0 && v == float64(had.Models[k])) {
			continue // the user's own
		}
		e, _ := per[k].(map[string]any)
		if e == nil {
			e = map[string]any{}
		}
		e["autoCompactWindow"] = n
		per[k] = e
		if wrote.Models == nil {
			wrote.Models = map[string]int{}
		}
		wrote.Models[k] = n
	}
	if len(per) > 0 {
		m["modelSettings"] = per
	} else {
		delete(m, "modelSettings")
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if e.Encode(m) != nil {
		return args, t3Window{}
	}
	arg := "--settings " + t3Quote(strings.TrimSuffix(b.String(), "\n"))
	if !s.at {
		return strings.TrimSpace(strings.TrimSpace(args) + " " + arg), wrote
	}
	in := []rune(args)
	return string(in[:s.from]) + arg + string(in[s.to:]), wrote
}

// t3Window is the windows magpie gives the Claude Code T3 Code runs on
// magpie's instance: the one it is told (Top, claudeContextEnv) and each
// model's auto-compact window under modelSettings, by its id there.
type t3Window struct {
	Top    int            `json:"top,omitempty"`
	Models map[string]int `json:"models,omitempty"`
}

func (w t3Window) empty() bool { return w.Top == 0 && len(w.Models) == 0 }

func (w t3Window) same(o t3Window) bool { return w.Top == o.Top && maps.Equal(w.Models, o.Models) }

// t3WindowsKey is the stash key of the windows magpie last wrote into
// its instance's --settings (t3Window), so one the user wrote there is
// never taken for magpie's.
const t3WindowsKey = "t3code.windows"

// t3WindowsKept records what of the windows magpie's instance holds is
// magpie's, once it is written there.
func t3WindowsKept(w t3Window) {
	if w.same(t3WindowsWritten()) {
		return
	}
	if w.empty() {
		forget(t3WindowsKey)
		return
	}
	if b, err := json.Marshal(w); err == nil {
		stash(map[string]string{t3WindowsKey: string(b)})
	}
}

func t3WindowsWritten() t3Window {
	var w t3Window
	_ = json.Unmarshal([]byte(stashShared()[t3WindowsKey]), &w)
	return w
}

// t3Windows is the windows of magpie's models in T3 Code, as Claude Code
// takes them (#8790). T3 Code hands Claude Code no window of a custom
// model's (its customModels are a slug, a name and capabilities), and
// Claude Code runs a model it doesn't know at the one window it is told
// (claudeContextEnv), else its own default, 1M since 2.1.327: a routing
// group at 344K showed "/ 1m" in a T3 thread and compacted past its
// window. T3 passes Claude Code the flag settings in the instance's
// launch arguments, which Claude Code puts over its own settings files,
// and its own context meter reads the auto-compact window from the same
// places in the same order (ClaudeAdapterV2's resolveAutoCompactWindow:
// the variable, then modelSettings.<id without [1m]>.autoCompactWindow,
// then the top-level one, flag settings first). So magpie's flag
// settings tell Claude Code the largest window and hold each model
// below it to its own, as claudePlan does for the models Claude Desktop
// lists: each compacts where Claude Code itself would on magpie
// (desktopPlan's work), against the top-level autoCompactWindow of the
// Claude Code settings T3 runs it on (t3ClaudeAt), magpie's or the
// user's. inline is the --settings already there, whose modelSettings
// entries other than magpie's last (had) are the user's: those stay, as
// T3 Code's own Auto-compact after (config.autoCompactWindow) does.
func t3Windows(home, path string, inline map[string]any, had t3Window) t3Window {
	s := settings.Load().ForAgent("claude")
	at, file := t3ClaudeAt(home, path)
	cur, userTop := edit.GetJSON(file, "autoCompactWindow")
	userTop = userTop && cur != "" && cur != stashShared()[at.key("claude.compact_default")]
	base, _ := strconv.Atoi(cur)
	work := func(id string, listed1M, typed bool) int {
		if n := provider.CompactSet(id); n > 0 {
			return n
		}
		if claudeModel(id) || provider.ClaudeGroup(id) {
			return -1
		}
		if s.CompactAt == 0 && userTop {
			return 0
		}
		if s.CompactAt == 0 && (typed || listed1M) {
			return -1
		}
		return cmp.Or(s.Compact(), -1)
	}
	mark := claude1MFor("t3code")
	var models, named []claudeBudget
	for _, m := range sharedModels("t3code") {
		slug := provider.ClaudeSpelled(mark(m.ID))
		long := strings.HasSuffix(slug, "[1m]")
		typed := provider.WindowTypedFor("t3code", m.ID)
		b := claudeBudget{id: slug, window: m.Context, long: long, compact: work(m.ID, long && m.Context >= claudeLong, typed)}
		if claudeModel(m.ID) || provider.ClaudeGroup(m.ID) {
			// Claude Code runs a Claude name at the window it knows it
			// by; one the user typed is the one it runs to (#7970)
			b.named, b.behaves = true, typed && m.Context > 0
			named = append(named, b)
			continue
		}
		models = append(models, b)
	}
	switch {
	case !userTop && base > 0:
		// magpie's top-level window would hold a Claude model too
		models = append(models, named...)
	case !userTop:
		for _, b := range named {
			if b.behaves || b.compact > 0 {
				models = append(models, b)
			}
		}
	}
	// the user's own windows, in the flag settings or in Claude Code's
	// own, are never written over
	theirs := map[string]string{}
	raw, _ := edit.GetJSON(file, "modelSettings")
	var ours map[string]int
	_ = json.Unmarshal([]byte(stashShared()[at.key("claude.model_budgets")]), &ours)
	for k, v := range budgetsRead(raw) {
		if n, ok := ours[k]; ok && v == strconv.Itoa(n) {
			continue
		}
		theirs[budgetKey(k)] = v
	}
	if per, _ := inline["modelSettings"].(map[string]any); per != nil {
		b, _ := json.Marshal(per)
		for k, v := range budgetsRead(string(b)) {
			if n, ok := had.Models[k]; ok && v == strconv.Itoa(n) {
				continue
			}
			theirs[budgetKey(k)] = v
		}
	}
	top, entries := claudePlan(models, base, theirs)
	return t3Window{Top: top, Models: entries}
}

// t3Thread is the variables of Claude Code's that name a model for its
// calls beside a turn: its tiers, its small fast model and its auto mode
// classifier's. Claude Code reads them from its own settings.json too,
// where magpie writes them to follow the model Claude Code itself is on
// (follow), so a T3 thread pinned to one model had its side calls
// on the providers Claude Code was set to (target_current_ on X). Flag
// settings win over those; magpie's instance names the thread's model
// for each (gateway.T3ThreadModel), which the gateway puts on the model
// the thread's own turns are on. The Fable tier is left as it is: magpie
// sets it for a Fable model alone (follow).
var t3Thread = []string{
	tierEnv("haiku"), tierEnv("sonnet"), tierEnv("opus"),
	"ANTHROPIC_SMALL_FAST_MODEL", claudeAutoModeEnv,
}

// t3KeyVar is the environment variable magpie's instances in T3 Code have
// their key in while it is a secret (t3Secret). A name of its own: what an
// agent there runs inherits it, magpie too, which takes MAGPIE_KEY for its
// plugins' (internal/plugin).
const t3KeyVar = "MAGPIE_T3CODE_KEY"

// t3KeyHelper is the command Claude Code asks its key of then
// (apiKeyHelper): the shell's own echo, so the key is on no command line
// here either.
const t3KeyHelper = "echo $" + t3KeyVar

// t3Secret says the key magpie's instances reach the gateway at gw with is
// one it asks for (the local key, the sharing key), not gateway.Token,
// which anyone may know. T3 Code hands an instance's launch arguments to
// the agent on its command line, and any account on the computer reads
// that with ps, but not a process' environment.
func t3Secret(gw string) bool { return keyAt(gw) != gateway.Token }

// t3KeyHelped says magpie's Claude instance takes its key by t3KeyHelper:
// a secret one, but on Windows, where another account can't read a
// process' command line and the shell isn't sh.
func t3KeyHelped(gw string) bool { return t3Secret(gw) && t3OS != "windows" }

// t3OS is runtime.GOOS, a var for the tests.
var t3OS = runtime.GOOS

// t3ClaudeKey puts the key for the gateway at gw in m, the --settings of
// magpie's Claude instance, whose env is env.
//
// One to be kept off the command line (t3KeyHelped) goes by apiKeyHelper,
// which Claude Code asks once it has no ANTHROPIC_AUTH_TOKEN: an empty one
// here is none, whatever its own settings files say. T3 Code's probe of the
// instance takes the env from here and not the helper, and with no key at
// all it read the user's own Claude sign-in as the instance's, its address
// and plan limits shown on magpie; ANTHROPIC_API_KEY is there for it, the
// name the gateway knows the instance by and no secret (Claude Code sends
// it as x-api-key beside the helper's Authorization). An apiKeyHelper the
// user gave magpie's instance gives way, as an ANTHROPIC_AUTH_TOKEN does:
// it had no say beside magpie's token.
func t3ClaudeKey(m, env map[string]any, gw string) {
	name := gateway.TokenFor(gateway.T3Key)
	if t3KeyHelped(gw) {
		env["ANTHROPIC_AUTH_TOKEN"] = ""
		if v, _ := env["ANTHROPIC_API_KEY"].(string); v == "" {
			env["ANTHROPIC_API_KEY"] = name
		}
		m["apiKeyHelper"] = t3KeyHelper
		return
	}
	env["ANTHROPIC_AUTH_TOKEN"] = t3Key(gw)
	if m["apiKeyHelper"] == t3KeyHelper {
		delete(m, "apiKeyHelper")
		if env["ANTHROPIC_API_KEY"] == name {
			delete(env, "ANTHROPIC_API_KEY")
		}
	}
}

// t3Key is the key magpie's Claude instance in T3 Code reaches the
// gateway at gw with: one that names it (gateway.T3Key), which the
// gateway counts as Claude Code's and keeps on the thread's model.
func t3Key(gw string) string { return agentKeyAt(gateway.T3Key, gw) }

// t3Quote is v as one argument for T3 Code's tokenizer: in single quotes,
// where nothing is escaped, unless it has one; else in double quotes, \
// before ", \, $ and `.
func t3Quote(v string) string {
	if !strings.Contains(v, "'") {
		return "'" + v + "'"
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`")
	return `"` + r.Replace(v) + `"`
}

// t3FlagBase is the ANTHROPIC_BASE_URL the inline --settings of magpie's
// Claude instance at path gives Claude Code, and whether it has one.
func t3FlagBase(path string) (string, bool) {
	args, _ := edit.GetJSON(path, t3Instance+".config.launchArgs")
	s := t3SettingsOf(args)
	env, _ := s.inline["env"].(map[string]any)
	u, ok := env["ANTHROPIC_BASE_URL"].(string)
	return strings.TrimSpace(u), ok && strings.TrimSpace(u) != ""
}

// t3OwnSettings reports whether magpie's Claude instance at path has a
// --settings of the user's that magpie leaves alone: one naming a file.
func t3OwnSettings(path string) bool {
	args, _ := edit.GetJSON(path, t3Instance+".config.launchArgs")
	s := t3SettingsOf(args)
	return s.at && s.inline == nil
}

// t3ClaudeAt is the Claude Code magpie's Claude instance at path runs: its
// place, and the settings.json T3 has it read, in the Claude home given
// the instance (config.homePath, ~ being home), else Claude Code's own.
func t3ClaudeAt(home, path string) (place, string) {
	at := here(home)
	dir := at.claudeDir()
	if h, _ := edit.GetJSON(path, t3Instance+".config.homePath"); strings.TrimSpace(h) != "" {
		h = strings.TrimSpace(h)
		if h == "~" || strings.HasPrefix(h, "~/") || strings.HasPrefix(h, `~\`) {
			h = at.join(h[1:])
		}
		dir = h
	}
	return at, filepath.Join(dir, "settings.json")
}
