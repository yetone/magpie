package agent

// Antigravity, Google's desktop app (2.15 and later), sends its requests to
// a gateway of the user's instead of Google when its settings file turns one
// on (~/.antigravity/settings.json up to 2.29, ~/.gemini/config/config.json
// from 2.30; antigravityFiles): Google's Antigravity Enterprise Gateway, documented at
// docs.cloud.google.com/gemini/enterprise/docs/ai-developer-tools/connect-enterprise-gateway
// (ryougi_hachi on X):
//
//	{"gateway":{"enabled":true,"url":…,"apiKey":…,"wireProtocol":"openai"},
//	 "models":{"defaultModelId":…,"list":[{"modelId":…}]}}
//
// On the openai wire protocol the app asks <url>/v1/models for its model
// picker (models.list, when there is one, narrows it) and sends a chat to
// <url>/v1/chat/completions, streamed, with apiKey as a bearer token and a
// User-Agent of antigravity/hub/<version> (auth_method=gateway). magpie's
// gateway answers both, so what magpie writes is that block at its own
// address, with a key that names the app, and the model the app starts on.
// That list's models are read by id alone, so the app (2.29.0) gives each
// one its built-in catalog doesn't know a window of 200K tokens, whatever
// the model's (YujunT46308 on X). Its models.listSource, a catalog it asks
// ahead of the list, with the gateway's key, takes one per model
// (maxTokens), so magpie points it at the gateway's
// /v1/models?format=antigravity. The user's own gateway, default model,
// model list and catalog are stashed and put back when magpie steps out.
//
// On a gateway the app asks for no Google sign-in and uses none (Google's
// docs: the two can't be used at once), and its backend asks Google for
// nothing, so what Google's servers turn on for a signed-in account, its
// experiments and the commands behind them (/boost, /teamwork, /plugin,
// /generative_ui: YujunT46308), is off while it's on magpie. Nothing in
// the file keeps both; noticeAntigravity says so where it is connected.
// The models its own sign-in gave it (Code Assist's fetchAvailableModels)
// leave its picker with it: with no account under Antigravity (agy TUI)
// or Antigravity (local agy CLI), noticeAntigravityOwn says how to have
// them back beside magpie's, through agy-tui, run by agy (T_t__biu,
// zysicyj on X; the owner, 12-11: 只建议用 agy-tui). The Antigravity
// subscription it named before is retired, and its accounts serve nothing.
//
// agy (Antigravity's CLI) reads config.json's gateway too, and has no
// setting of its own to stay off it (agyThroughApp): one not connected on
// its own row follows the app onto magpie, which its row says, and one
// connected there (modelProvider gemini) sends its chats to its own
// address but still lists the app's gateway's models. So only the user's
// pick on this row wires config.json while agy is on the machine, never a
// sync (held). admin_settings.json, which an organisation installs, and
// the AGY_LLM_GATEWAY_* variables win over this file, field by field.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
)

const (
	antigravityModel  = "models.defaultModelId"
	antigravityList   = "models.list"
	antigravitySource = "models.listSource"
	antigravityTiers  = "models.tiers"
	// agyCLI is Antigravity (local agy CLI)'s provider and agyTUI is
	// Antigravity (agy TUI)'s: agy, signed in to Google, serves its
	// account's models through either. agy-tui is the one the notice
	// names (the owner, 12-11: 只建议用 agy-tui); an agy-cli account
	// quiets it as well
	agyCLI = "agy-cli"
	agyTUI = "agy-tui"
)

// antigravityCatalog is the catalog Antigravity's app is pointed at: the
// gateway's models, each with its window (gateway.antigravityModels).
func antigravityCatalog() string { return antigravityCatalogAt(gateway.URL()) }

// antigravityCatalogAt is antigravityCatalog at gw, the gateway as the
// app's language server reaches it.
func antigravityCatalogAt(gw string) string {
	return gw + "/v1/models?format=" + gateway.AntigravityFormat
}

// antigravityAdmin is where an organisation's admin_settings.json is kept
// on this system (Google's docs), whose gateway outranks the user's; under
// a test's home in a test binary (proc.SystemDirs).
func antigravityAdmin() string {
	p := "/etc/antigravity/admin_settings.json"
	switch runtime.GOOS {
	case "darwin":
		p = "/Library/Application Support/Antigravity/admin_settings.json"
	case "windows":
		d := os.Getenv("ProgramData")
		if d == "" {
			return ""
		}
		p = filepath.Join(d, "Antigravity", "admin_settings.json")
	}
	return proc.SystemDirs(p)[0]
}

// antigravityAdminPath is antigravityAdmin, swapped by a test.
var antigravityAdminPath = antigravityAdmin

// antigravityAdminAt is the admin_settings.json of the system the app's
// language server runs on at a place: a WSL distro's own
// /etc/antigravity, the Linux path its language server reads (2.35.1's
// language_server names it), as magpie opens it; this machine's otherwise.
func antigravityAdminAt(at place) string {
	if at.sys != nil {
		return at.sys("/etc/antigravity/admin_settings.json")
	}
	return antigravityAdminPath()
}

// antigravityFiles are the files Antigravity's app takes its gateway from,
// newest first: ~/.gemini/config/config.json from 2.30 on, where the app
// also keeps its userSettings and plugins, and ~/.antigravity/settings.json
// up to 2.29. Each version reads its own alone (2.30.0 and 2.29.0's
// language servers, headless: a gateway in the other file goes unread and
// the app asks for a Google sign-in), and an update moves nothing across,
// so a file magpie wired for 2.29 left 2.30 off magpie (YujunT46308 on
// X, Windows). magpie writes the same block into both.
func antigravityFiles(home string) []string {
	return []string{
		filepath.Join(home, ".gemini", "config", "config.json"),
		filepath.Join(home, ".antigravity", "settings.json"),
	}
}

// agyFile is the wiring of one of antigravityFiles.
type agyFile struct {
	path                                          string
	stashGateway, stashModel, stashList, stashSrc string
	// gw is the gateway as the language server that reads the file
	// reaches it: a WSL distro's way to Windows (distro.base) for one
	// there, or its relay under NAT; nil: gateway.URL
	gw func() string
	// key is the key the file gives it; nil: agentKeyAt at gw
	key func() string
	// ready makes gw answer before the file names it (a distro's relay),
	// tried again at once for a pick; nil: nothing to do
	ready func(pick bool)
	// unready takes away what ready left in place, as the file leaves
	// magpie (the relay's start in a distro); nil: nothing to do
	unready func()
}

func newAgyFile(path string) agyFile {
	k := "antigravity:" + path + ":"
	return agyFile{path: path, stashGateway: k + "gateway", stashModel: k + "defaultModelId", stashList: k + "list", stashSrc: k + "listSource"}
}

// newAgyFileAt is newAgyFile for a file at a place, read by a language
// server that reaches the gateway as the place does.
func newAgyFileAt(at place, path string) agyFile {
	f := newAgyFile(path)
	f.gw = at.gw
	if d := at.wsl; d != nil && d.relayed() {
		// the language server ignores a gateway at an http address
		// beyond loopback ("uses plain http to a non-loopback host"), and
		// asks for a Google sign-in: under NAT it is given the relay at
		// 127.0.0.1 there, with the key Windows' address on the WSL
		// network takes (wslrelay.go)
		dd := *d
		f.gw = func() string { return "http://127.0.0.1:" + gateway.Port() }
		f.key = func() string { return agentKeyAt("antigravity", dd.base()) }
		f.ready = func(pick bool) {
			if dd.live() { // a stopped distro isn't started for it
				antigravityRelay(dd, pick)
			}
		}
		f.unready = func() { antigravityUnhook(dd) }
	} else if d != nil {
		// one moved to mirrored networking reaches the gateway at
		// 127.0.0.1 itself: the relay's start left there under NAT goes
		dd := *d
		f.ready = func(bool) {
			if dd.live() {
				antigravityUnhook(dd)
			}
		}
	}
	return f
}

// apiKey is the key the file gives the gateway.
func (f agyFile) apiKey() string {
	if f.key != nil {
		return f.key()
	}
	return agentKeyAt("antigravity", f.url())
}

func (f agyFile) url() string {
	if f.gw != nil {
		return f.gw()
	}
	return gateway.URL()
}

// gateway is magpie's gateway block for the file
func (f agyFile) gateway() map[string]any {
	return map[string]any{"enabled": true, "url": f.url(), "apiKey": f.apiKey(), "wireProtocol": "openai"}
}

func (f agyFile) catalog() string { return antigravityCatalogAt(f.url()) }

func (f agyFile) model() string { return jsonGet(f.path, antigravityModel)() }

// wired: the file's gateway is on and carries a key magpie gave it
func (f agyFile) wired() bool {
	on, _ := edit.GetJSON(f.path, "gateway.enabled")
	key, _ := edit.GetJSON(f.path, "gateway.apiKey")
	return on == "true" && gatewayKey(key)
}

// keepSource stashes a catalog of the user's that a file wired before
// magpie wrote one holds, to come back with their gateway
func (f agyFile) keepSource() {
	v, _ := edit.GetJSON(f.path, antigravitySource)
	if v != "" && !strings.Contains(v, "format="+gateway.AntigravityFormat) && unstashPeek(f.stashSrc) == "" {
		raw, _ := edit.GetJSONRaw(f.path, antigravitySource)
		stash(map[string]string{f.stashSrc: raw})
	}
}

// startOn writes the model the app starts on, cur, at the level its
// picker offers for want (the effort picked, "" for the row's), when it
// is magpie's and the file is on magpie
func (f agyFile) startOn(cur, want string) error {
	if cur == "" || !f.wired() {
		return nil
	}
	base, at := antigravityBase(cur), ""
	if want == "" {
		want = provider.AgentEffort("antigravity")
		if _, at = provider.MemberEffort(cur); at != "" {
			want = at // the level it starts on stays, if offered
		}
	}
	if !isMagpie(base) {
		return nil
	}
	if to := gateway.AntigravityModel(base, want); to != cur {
		return edit.SetJSON(f.path, edit.KV{Path: antigravityModel, Value: to})
	}
	return nil
}

// putRaw writes back what was stashed as it was, or takes key out
func (f agyFile) putRaw(key, raw string) error {
	if raw == "" {
		return edit.DelJSON(f.path, key)
	}
	return edit.SetJSON(f.path, edit.KV{Path: key, Value: json.RawMessage(raw)})
}

// antigravityTier is one of the app's model tiers (models.tiers), which
// its language server (2.42.0, admincontrols.TieredModelConfig) reads from
// the user's file as lists of model ids: flashLite, flash and pro. On a
// gateway (gateway.applyConfiguredModelTiers) a tier set there takes the
// place of the one the app makes from its catalog
// (buildResponseFromAdminModelList): the models whose ids say
// "flash-lite", then those that say "flash", each of the two falling back
// to the other and then to the model it starts on (defaultModelId, or the
// catalog's first when that isn't listed). A tier's first id is the one
// asked (modelutils.modelIDForTier). Conversation and chapter titles,
// suggested replies and its other small tasks go to flashLite, else flash
// (modelutils.ResolveUtilityModel), and a subagent that asks for a tier
// is given that tier's model. Unset here, a tier is the app's own pick;
// set, it is a model of magpie's, written while the file is on magpie
// (辰林鸭~ on Discord: computer use ran on the app's flash pick, which
// they couldn't set).
type antigravityTier struct{ key, label, path string }

var antigravityTierFields = []antigravityTier{
	{"flash", "flash model", antigravityTiers + ".flash"},
	{"flashlite", "flash-lite model", antigravityTiers + ".flashLite"},
}

func (f agyFile) stashTier(path string) string { return "antigravity:" + f.path + ":" + path }

// tier is the first model of the file's tier at path, the one the app asks
func (f agyFile) tier(path string) string {
	raw, _ := edit.GetJSONRaw(f.path, path)
	var ids []string
	if json.Unmarshal([]byte(raw), &ids) != nil || len(ids) == 0 {
		return ""
	}
	return ids[0]
}

// magpieTier is the model of magpie's the file's tier at path names, ""
// for none: a tier of the user's own, or none at all
func (f agyFile) magpieTier(path string) string {
	if b := antigravityBase(f.tier(path)); b != "" && isMagpie(b) {
		return b
	}
	return ""
}

// tierID is ref as the file's catalog lists it beside the model the file
// starts on (gateway.AntigravityListed)
func (f agyFile) tierID(ref string) string {
	return gateway.AntigravityListed(ref, antigravityBase(f.model()), provider.AgentEffort("antigravity"))
}

// setTier names ref, one of magpie's models, for the file's tier at path;
// what the user had there is stashed the first time ("-": nothing)
func (f agyFile) setTier(path, ref string) error {
	k := f.stashTier(path)
	if unstashPeek(k) == "" {
		raw, _ := edit.GetJSONRaw(f.path, path)
		if raw == "" || f.magpieTier(path) != "" {
			raw = "-"
		}
		stash(map[string]string{k: raw})
	}
	return edit.SetJSON(f.path, edit.KV{Path: path, Value: []string{f.tierID(ref)}})
}

// untier takes magpie's model out of the file's tier at path and puts
// back what the user had there. A tier magpie never set, or one the user
// has written since, is theirs and stays.
func (f agyFile) untier(path string) error {
	was := unstash(f.stashTier(path))
	if was == "" || f.tier(path) != "" && f.magpieTier(path) == "" {
		return nil
	}
	if was == "-" {
		was = ""
	}
	if err := f.putRaw(path, was); err != nil {
		return err
	}
	return antigravityTidy(f.path)
}

// refitTiers names each tier's model of magpie's as the catalog lists it
// now: at a level, or by its id alone (tierID)
func (f agyFile) refitTiers() error {
	for _, t := range antigravityTierFields {
		if b := f.magpieTier(t.path); b != "" {
			if id := f.tierID(b); id != f.tier(t.path) {
				if err := edit.SetJSON(f.path, edit.KV{Path: t.path, Value: []string{id}}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// connect puts the file on magpie's gateway, starting on ref (one of
// magpie's models, "" to leave the model as it is), the user's gateway,
// model, list and catalog stashed the first time
func (f agyFile) connect(ref string) error {
	if f.ready != nil {
		f.ready(true)
	}
	on := f.wired()
	if !on {
		g, _ := edit.GetJSONRaw(f.path, "gateway")
		m, _ := edit.GetJSONRaw(f.path, antigravityModel)
		l, _ := edit.GetJSONRaw(f.path, antigravityList)
		c, _ := edit.GetJSONRaw(f.path, antigravitySource)
		stash(map[string]string{f.stashGateway: g, f.stashModel: m, f.stashList: l, f.stashSrc: c})
	}
	// a list of the user's would hide magpie's models from the picker,
	// and it is read ahead of the catalog that gives each its window; it
	// is stashed with their gateway
	if err := edit.DelJSON(f.path, antigravityList); err != nil {
		return err
	}
	// set again on magpie, what the user added to its block stays
	block := any(f.gateway())
	if on {
		f.keepSource()
		block = theirsKept(f.path, "gateway", func() any { return f.gateway() })()
	}
	kv := []edit.KV{{Path: "gateway", Value: block}, {Path: antigravitySource, Value: f.catalog()}}
	if ref != "" {
		kv = append(kv, edit.KV{Path: antigravityModel, Value: gateway.AntigravityModel(ref, provider.AgentEffort("antigravity"))})
	} else if !on {
		// a model of the user's own isn't one of the gateway's
		if err := edit.DelJSON(f.path, antigravityModel); err != nil {
			return err
		}
	}
	return edit.SetJSON(f.path, kv...)
}

// leave takes the file off magpie onto v, a model of the user's own, or
// what they had (""); a file not there is made for v only when always
func (f agyFile) leave(v string, always bool) error {
	if f.unready != nil {
		f.unready()
	}
	if f.wired() {
		// back to what the user had; magpie's tiers name models of the
		// gateway's, and go with it
		for _, t := range antigravityTierFields {
			if err := f.untier(t.path); err != nil {
				return err
			}
		}
		if err := f.putRaw("gateway", unstash(f.stashGateway)); err != nil {
			return err
		}
		if err := f.putRaw(antigravityList, unstash(f.stashList)); err != nil {
			return err
		}
		if err := f.putRaw(antigravitySource, unstash(f.stashSrc)); err != nil {
			return err
		}
		if v == "" {
			if err := f.putRaw(antigravityModel, unstash(f.stashModel)); err != nil {
				return err
			}
			return antigravityTidy(f.path)
		}
		forget(f.stashModel)
	} else if !always && !isFile(f.path) {
		// nothing of the user's to change, and no file to make for it
		return nil
	}
	if v == "" {
		if err := edit.DelJSON(f.path, antigravityModel); err != nil {
			return err
		}
	} else if err := edit.SetJSON(f.path, edit.KV{Path: antigravityModel, Value: v}); err != nil {
		return err
	}
	return antigravityTidy(f.path)
}

// sync brings a wired file's gateway and catalog to the gateway's current
// address, and the model it starts on to a level the catalog lists
func (f agyFile) sync() error {
	if f.ready != nil {
		f.ready(false)
	}
	if err := syncJSON(f.path, "gateway", theirsKept(f.path, "gateway", func() any { return f.gateway() })); err != nil {
		return err
	}
	// the catalog at the gateway's address, and on a file wired before
	// magpie wrote one, so its windows reach it too
	if v, _ := edit.GetJSON(f.path, antigravitySource); v != f.catalog() {
		f.keepSource()
		if err := edit.SetJSON(f.path, edit.KV{Path: antigravitySource, Value: f.catalog()}); err != nil {
			return err
		}
	}
	// the model it starts on as its catalog lists it now: a model with
	// levels is listed once a level, and an id the catalog doesn't list
	// starts the app on its first model instead; its tiers' models too
	if err := f.startOn(f.model(), ""); err != nil {
		return err
	}
	return f.refitTiers()
}

func antigravity(home string) *Agent { return antigravityIn(here(home)) }

// antigravityIn is the app's wiring at a place: this machine's home, or a
// WSL distro's the app is connected to. In WSL mode (2.30 on, its
// dist/wsl.js) the Windows app starts its language server in the distro
// (wsl.exe -d <distro> --exec sh -c …, installed at
// $HOME/.antigravity-server/bin/<version>/language_server), and that
// language server reads the gateway in the distro's own
// ~/.gemini/config/config.json, not Windows': with only Windows' wired,
// the app connected to WSL asked for a Google sign-in (leezi52033 on X).
// The distro's has only config.json: the WSL mode came after 2.29, the
// last to read ~/.antigravity/settings.json.
func antigravityIn(at place) *Agent {
	home := at.home
	paths := antigravityFiles(home)
	if at.spell != nil {
		paths = paths[:1]
	}
	files := make([]agyFile, len(paths))
	for i, p := range paths {
		files[i] = newAgyFileAt(at, at.open(p))
	}
	legacy := files[len(files)-1]
	dir, path := filepath.Dir(legacy.path), legacy.path
	// on is the first file on magpie, the one the model is read from
	on := func() (agyFile, bool) {
		for _, f := range files {
			if f.wired() {
				return f, true
			}
		}
		return agyFile{}, false
	}
	wired := func() bool { _, ok := on(); return ok }
	// held is whether f is the app's config.json that a sync leaves
	// unwired beside a wired settings.json: agy is on this machine, and
	// it reads that file's gateway too, with no setting of its own to
	// stay off it (agyThroughApp). Wired by a sync, an agy signed in to
	// Google went onto magpie's gateway with nothing said, its own
	// commands gone and its saved model swapped for magpie's first
	// (Melvin on Discord). Only picking a model on this row wires it. A
	// distro's place has config.json alone.
	held := func(f agyFile) bool {
		return len(files) > 1 && f.path == files[0].path && !f.wired() &&
			(isDir(filepath.Join(home, ".gemini", "antigravity-cli")) || isFile(filepath.Join(home, ".local", "bin", "agy")))
	}
	// model is the model the app starts on: the wired file's, else the
	// first one's that names one
	model := func() string {
		if f, ok := on(); ok {
			return f.model()
		}
		for _, f := range files {
			if v := f.model(); v != "" {
				return v
			}
		}
		return ""
	}
	return &Agent{
		ID: "antigravity", Name: "Antigravity", Icon: "antigravity-color", Aliases: []string{"antigravity-app", "agy-app"},
		Spelled: prefixed,
		// ~/.antigravity is also where Antigravity IDE (a VS Code fork) and
		// agy keep theirs, so it says nothing of the app: the app is its
		// bundle (2.15 or later, the first to take a gateway) or the file
		// only its own backend writes
		Dir: dir, Path: path, dirShared: true, keyed: paths,
		sign: func() bool {
			if v := (&Agent{ID: "antigravity"}).AppVersion(); v != "" && !Newer("2.15.0", v) {
				return true
			}
			return isFile(filepath.Join(home, ".gemini", "antigravity", "agyhub_summaries_proto.pb"))
		},
		// its picker lists the gateway's models as asked with its key, by
		// the names its catalog gives them (antigravityCatalog)
		ListsModels: true,
		Notice: func() string {
			if !wired() {
				return ""
			}
			if len(provider.Logins(agyCLI)) == 0 && len(provider.Logins(agyTUI)) == 0 {
				return noticeAntigravity.String() + " " + noticeAntigravityOwn.String()
			}
			return noticeAntigravity.String()
		},
		Sync: func() error {
			w, ok := on()
			if !ok {
				return nil
			}
			cur := w.model()
			for _, f := range files {
				if f.wired() {
					if err := f.sync(); err != nil {
						return err
					}
					continue
				}
				if held(f) {
					continue
				}
				// a file wired by a magpie before it knew this one, or
				// for the app's other version: the same block in it, at
				// the level the wired file starts on
				ref := ""
				if b := antigravityBase(cur); isMagpie(b) {
					ref = b
				}
				if err := f.connect(ref); err != nil {
					return err
				}
				if ref != "" {
					if err := edit.SetJSON(f.path, edit.KV{Path: antigravityModel, Value: cur}); err != nil {
						return err
					}
				}
				if err := f.startOn(f.model(), ""); err != nil {
					return err
				}
				// and the tiers magpie names in the wired file
				for _, t := range antigravityTierFields {
					if b := w.magpieTier(t.path); b != "" && f.magpieTier(t.path) == "" {
						if err := f.setTier(t.path, b); err != nil {
							return err
						}
					}
				}
			}
			return nil
		},
		Check: func() string {
			if !wired() {
				return ""
			}
			if p := antigravityAdminAt(at); p != "" {
				if u, ok := edit.GetJSON(p, "gateway.url"); ok && u != "" {
					return noticeAntigravityAdmin.say("path", at.native(p))
				}
			}
			// a distro's variables aren't magpie's to read
			if u := antigravityEnvURL(at); u != "" && u != gateway.URL() {
				return noticeAntigravityEnv.say("url", u)
			}
			for _, f := range files {
				if held(f) {
					continue
				}
				if s := wiringOff("Antigravity", f.path, func(k string) (string, bool) { return edit.GetJSON(f.path, "gateway."+k) },
					"url", f.url(), "apiKey", f.apiKey()); s != "" {
					return s
				}
			}
			if d := at.wsl; d != nil && d.relayed() {
				if err := antigravityRelayErr(*d); err != "" {
					return err
				}
			}
			return ""
		},
		// held is no wiring to set again (Rewire): only the user's own
		// pick on this row, which moves agy too, wires the file
		Outside: func() string {
			if wired() && held(files[0]) {
				return noticeAntigravityHeld.String()
			}
			return ""
		},
		Fields: []Field{{
			Key: "model", Label: "model",
			Get: func() string {
				if v := model(); wired() && v != "" {
					// the level its picker starts on is the effort's
					return magpieID + "/" + antigravityBase(v)
				}
				return model()
			},
			Set: func(v string) error {
				if ref, ok := strings.CutPrefix(v, magpieID+"/"); ok && isMagpie(ref) {
					for _, f := range files {
						if err := f.connect(ref); err != nil {
							return err
						}
						// the levels the catalog lists follow the start
						if err := f.refitTiers(); err != nil {
							return err
						}
					}
				} else {
					for _, f := range files {
						if err := f.leave(v, f.path == legacy.path); err != nil {
							return err
						}
					}
				}
				// the app in WSL mode reads the distro's file, not these
				// (antigravity_wslmode.go): the pick is made there too
				if at.spell == nil && !at.gen && antigravityPicked != nil {
					antigravityPicked(v)
				}
				return nil
			},
			Options: func(cur map[string]string) []Option {
				// the user's own model is Google's, on their sign-in, or their
				// own gateway's
				var own []Option
				if c := cur["model"]; c != "" && !prefixed(c) {
					own = []Option{{Value: c, Icon: modelIcon("", c), Direct: "Google"}}
				}
				return withVia(group("Antigravity", own), "antigravity", magpieID+"/")
			},
		}, {
			// how hard its models reason (MDX-Tom, #4838). The app's own
			// picker offers a level for a model the catalog lists at
			// each of its levels (gateway.antigravityModels), and the
			// level picked there goes with the request, ahead of this
			// one. This is the level the app starts on, and what a
			// model it can't offer levels for is asked for
			// (provider.AgentEffort); with none, those go as it asks.
			Key: "effort", Label: "effort",
			Get: func() string { return provider.AgentEffort("antigravity") },
			Set: func(v string) error {
				if err := provider.SetAgentEffort("antigravity", v); err != nil {
					return err
				}
				for _, f := range files {
					if err := f.startOn(f.model(), v); err != nil {
						return err
					}
					if f.wired() {
						if err := f.refitTiers(); err != nil {
							return err
						}
					}
				}
				return nil
			},
			Options: func(map[string]string) []Option {
				if !wired() {
					return nil
				}
				return pickedEfforts("antigravity")
			},
		}, antigravityTierField(antigravityTierFields[0], files, on), antigravityTierField(antigravityTierFields[1], files, on)},
	}
}

// antigravityTierField is the model of magpie's the app's tier t asks
// (antigravityTier), under Advanced in its settings: Own, so no row's
// picker draws it, and Disconnect leaves it to leave, which takes it out
// of the file with the gateway. Empty is the app's own pick for the tier,
// as it is when nothing was ever set here. It is offered only while the
// app is on magpie, the only time it is written.
func antigravityTierField(t antigravityTier, files []agyFile, on func() (agyFile, bool)) Field {
	return Field{
		Key: t.key, Label: t.label, Quiet: true, Own: true,
		Get: func() string {
			f, ok := on()
			if !ok {
				return ""
			}
			if b := f.magpieTier(t.path); b != "" {
				return magpieID + "/" + b
			}
			return f.tier(t.path)
		},
		Set: func(v string) error {
			v = strings.TrimSpace(v)
			ref := strings.TrimPrefix(v, magpieID+"/")
			if v != "" && !isMagpie(ref) {
				return fmt.Errorf("Antigravity's %s: %q isn't one of magpie's models", t.label, v)
			}
			if _, ok := on(); !ok && v != "" {
				return fmt.Errorf("Antigravity's %s: Antigravity isn't on magpie; pick one of magpie's models for it first", t.label)
			}
			for _, f := range files {
				if !f.wired() {
					continue
				}
				var err error
				if v == "" {
					err = f.untier(t.path)
				} else {
					err = f.setTier(t.path, ref)
				}
				if err != nil {
					return err
				}
			}
			return nil
		},
		Options: func(map[string]string) []Option {
			if _, ok := on(); !ok {
				return nil
			}
			return withVia(nil, "antigravity", magpieID+"/")
		},
	}
}

func init() {
	// the model the app starts on goes first in its catalog's 32
	// entries (gateway.antigravityFit), its levels included
	gateway.AntigravityStart = func() string {
		home, _ := homes()
		for _, p := range antigravityFiles(home) {
			if f := newAgyFile(p); f.wired() {
				return antigravityBase(f.model())
			}
		}
		return ""
	}
	// the models the app's tiers name get their effort menu before the
	// last of the others get a place (gateway.antigravityFit), so the
	// entry a tier names stays one the catalog lists
	gateway.AntigravityTiers = func() []string {
		home, _ := homes()
		for _, p := range antigravityFiles(home) {
			if f := newAgyFile(p); f.wired() {
				var out []string
				for _, t := range antigravityTierFields {
					if b := antigravityBase(f.tier(t.path)); b != "" {
						out = append(out, b)
					}
				}
				return out
			}
		}
		return nil
	}
	// and in WSL mode, the start model of a running distro's server:
	// a stopped distro is never woken by a read here
	gateway.AntigravityStartWSL = func() string {
		if !wslLooks() {
			return ""
		}
		for _, d := range wslKnown() {
			if d.Home == "" || !d.live() {
				continue
			}
			if f := newAgyFile(d.local(d.Home + "/.gemini/config/config.json")); f.wired() {
				return antigravityBase(f.model())
			}
		}
		return ""
	}
	// what agy on this machine is set to start on, and the app's
	// config.json, which agy reads, for the gateway to tell agy's fallback
	// (gateway.agyFellBack). An agy started on its own row's model takes
	// it by --model, which no file here says.
	gateway.AgySaved = func() (string, string) {
		home, _ := homes()
		dir := filepath.Join(home, ".gemini", "antigravity-cli")
		if usesMagpie(jsonGet(filepath.Join(dir, agyOverride), "model")()) {
			return "", ""
		}
		return jsonGet(filepath.Join(dir, "settings.json"), "model")(), jsonGet(antigravityFiles(home)[0], antigravityModel)()
	}
}

// antigravityEnvURL is AGY_LLM_GATEWAY_URL as the app's language server at
// a place has it: this machine's; "" for a distro's, whose variables
// magpie can't read.
func antigravityEnvURL(at place) string {
	if at.spell != nil {
		return ""
	}
	return os.Getenv("AGY_LLM_GATEWAY_URL")
}

// antigravityBase is the model the app starts on without the level its
// picker starts it at (gateway.AntigravityModel).
func antigravityBase(id string) string {
	m, _ := provider.MemberEffort(id)
	return m
}

// antigravityTidy takes out a models object magpie left empty, and its
// tiers.
func antigravityTidy(path string) error {
	if v, ok := edit.GetJSON(path, antigravityTiers); ok && strings.TrimSpace(v) == "{}" {
		if err := edit.DelJSON(path, antigravityTiers); err != nil {
			return err
		}
	}
	if v, ok := edit.GetJSON(path, "models"); ok && strings.TrimSpace(v) == "{}" {
		return edit.DelJSON(path, "models")
	}
	return nil
}

// what antigravity says after a change (notice.go)
var (
	noticeAntigravity      = newNotice("Antigravity reads its gateway at start-up — restart Antigravity to use magpie's models. On a gateway it uses no Google sign-in, so what Google turns on for your account (its experiments, and commands such as /boost, /teamwork, /plugin and /generative_ui) is gone while it's on magpie; turning it off here gives that back. agy reads the same file, so it goes through magpie too, without its Google sign-in.")
	noticeAntigravityOwn   = newNotice("The models your own Google sign-in gives Antigravity leave its list too; install Antigravity (agy TUI) from Plugins and sign in with Google, and they come back beside magpie's, run by agy.")
	noticeAntigravityAdmin = newNotice("Antigravity's {path} sets a gateway of its own, which wins over ~/.antigravity/settings.json, so it doesn't reach magpie.")
	noticeAntigravityEnv   = newNotice("AGY_LLM_GATEWAY_URL is set to {url}, which wins over ~/.antigravity/settings.json, so Antigravity started with it doesn't reach magpie.")
	// a sync leaves the file agy reads alone (antigravityIn's held)
	noticeAntigravityHeld = newNotice("Antigravity 2.30 and later take their gateway from ~/.gemini/config/config.json, which agy reads too, so magpie hasn't written it: agy keeps its Google sign-in, and Antigravity 2.30 or later isn't on magpie. Pick a model on this row again to put both on magpie.")
)
