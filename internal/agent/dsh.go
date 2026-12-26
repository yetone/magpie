package agent

// DeepSeek Harness (dsh) boots from its shipped rows and then applies a
// personal patch list: a YAML list of {id, config} entries, each replacing
// the whole config of the row with that id. Since 0.1.5 every profile has
// its own, ~/.dsh/profiles/<name>/cordis.patch.yml (web and desktop read it
// live); before that there was one, ~/.dsh/config.yaml.
//
// Since 0.1.5 magpie is one of dsh's custom model providers: a route named
// magpie in the llm-pi-ai entry's providers (what dsh's Models page writes
// for "Add model provider"), with the gateway as its endpoint, the catalog
// as its models and, as the key, a credential named in apiKeyEnv, which
// magpie puts in ~/.dsh/.env and dsh's own key store (the desktop app reads
// only the store); agent-default-model names the model new
// sessions start on. dsh's own DeepSeek row (llm-deepseek) is left to dsh:
// taken over, it read as DeepSeek in dsh's Models page, and a DeepSeek key
// entered there went to the gateway under magpie's credential name, over
// magpie's own (Discord: 集成进 dsh 会被 dsh 覆写). A route of the user's in
// the same entry stays as it is, and so does one dsh adds beside magpie's.
//
// Before 0.1.5, which has no custom providers, magpie took over
// llm-deepseek, with the key in the entry, and set agent-loop's main agent
// (the TUI) and api-gateway's route (`dsh -p`, `dsh web`). Entries magpie
// writes whole are marked as magpie's, the user's own entries stay as they
// are, and one magpie replaces is stashed and put back when it steps out.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	satomic "sync/atomic"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/beat"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/steady"
)

const dshMark = "# magpie"

// dshKeyRef is the credential dsh signs gateway requests with. It is not
// dshOldKeyRef, the one magpie's llm-deepseek entry named: dsh's Models page
// showed that entry as DeepSeek, so a DeepSeek key entered there may sit in
// dsh's own store under that name, which dsh reads over .env.
const (
	dshKeyRef    = "MAGPIE_GATEWAY_KEY"
	dshOldKeyRef = "MAGPIE_API_KEY"
)

// dshRoute is magpie's route among dsh's custom providers, and the
// provider agent-default-model names for a model through magpie.
const dshRoute = magpieID

// dshStartPlugin is the start plugin's name, which its config editor
// matches an entry's name against.
const dshStartPlugin = "@deepseek-ai/dsh-agent-default-model"

// dshPiRow is the row custom providers are configured on, and its plugin.
const (
	dshPiRow    = "llm-pi-ai"
	dshPiPlugin = "@deepseek-ai/dsh-llm-pi-ai"
)

// dshModels are the models dsh reaches on its own, as it ships them — under
// its own name, not DeepSeek: magpie's DeepSeek provider is a group of that
// name too, and two would read as one listed twice (#115).
//
// They are @deepseek-ai/dsh-llm-deepseek's DEFAULT_MODELS, ids and names as
// dsh has them: deepseek-flash and deepseek-v4-pro since 0.1.6, with
// deepseek-flash named "DeepSeek-V4.1-Flash" since 0.2.1 ("DeepSeek-V41-
// Flash" from 0.1.5 to 0.2.0). deepseek-v4-flash was dsh's up to 0.1.5 only;
// a dsh of today answers it "Select an available model" (Kylin_Cloud on X).
// A profile that still names it keeps it: magpie doesn't rewrite it.
var dshModels = []Option{
	{Value: "deepseek-flash", Label: "DeepSeek-V4.1-Flash", Icon: "deepseek-color", Group: "DeepSeek Harness"},
	{Value: "deepseek-v4-pro", Label: "DeepSeek-V4-Pro", Icon: "deepseek-color", Group: "DeepSeek Harness"},
}

func dsh(home string) *Agent { return dshAt(here(home)) }

// dshIn is DeepSeek Harness in a WSL distro (see wsl.go).
func dshIn(at place) *Agent { return dshAt(at) }

// dshAt is DeepSeek Harness with its home at at.home, reaching the gateway
// as at does. A distro's DSH_HOME can't be read, so there it is ~/.dsh.
func dshAt(at place) *Agent {
	var dir string
	if at.spell == nil && !at.gen {
		dir = sessions.DshDirIn(runtime.GOOS, at.home, sessions.PIDesktopAppData(runtime.GOOS, at.home), at.getenv)
	} else if d := at.getenv("DSH_HOME"); d != "" {
		dir = d
	} else {
		dir = at.join(".dsh")
	}
	if at.gen {
		// files made for another computer (gen.go): its models are the
		// generation's, and nothing of it is kept past it
		dshApps.Store(filepath.Clean(dir), at.list("dsh"))
	} else if at.spell != nil {
		// read by the distro's dsh, whose version its probe found
		dshDistros.Store(filepath.Clean(dir), at.version)
	}
	// DeepSeek Harness Desktop, on this machine (a distro has none)
	desktop := func() bool { return at.spell == nil && (&Agent{ID: "dsh"}).HasApp() }
	// the patch list magpie makes for a dsh with no profile yet: the desktop
	// app's, else the web profile's; "" for a dsh before profiles, which
	// reads config.yaml (liby233: a dsh 0.2 in WSL that hadn't booted a
	// profile yet was wired in config.yaml, which it never reads)
	fresh := func() string {
		if desktop() {
			return dshDesktopFile(dir)
		}
		version := at.version
		if at.spell == nil {
			version = dshVersion()
		}
		if dshBeforeProfiles(dir, version, at.cold) {
			return ""
		}
		return dshWebFile(dir)
	}
	// the desktop app's profile is the one whose start is shown (#5222)
	lead := func() string {
		if desktop() {
			return "desktop"
		}
		return ""
	}
	a := dshOn(at, dir, at.list("dsh"), fresh, lead)
	a.ID, a.Name, a.Icon, a.Aliases = "dsh", "DeepSeek Harness", "deepseek-color", []string{"deepseek-harness"}
	a.UA = []string{"deepseek-harness"}
	a.Bin = "dsh"
	// the desktop app installed and not opened yet has no ~/.dsh (#2279)
	a.sign = desktop
	a.Notice = func() string {
		var notes []string
		if desktop() && dshUnopened(dir) {
			// nothing of dsh's runs on it yet to be restarted
			notes = append(notes, noticeDsh5.String())
		} else if len(dshProfiles(dir)) > 0 {
			// a session dsh already has keeps the model it was on,
			// running or not: agent-default-model is read for new
			// ones only (#2359)
			notes = append(notes, noticeDsh1.String())
		} else if Running(`DeepSeek Harness\.app/`, `DSH (NEXT|Desktop)\.app/`, `(^|/)dsh( |$)`, `(^|/)deepseek-harness( |$)`, `(^|/)dsh-desktop(-next)?( |$)`) {
			// deepseek-harness is the desktop app's executable on Linux,
			// dsh-desktop-next and dsh-desktop the community shells'
			notes = append(notes, noticeDsh2.String())
		}
		if dshSearchesHere(dir) && !gateway.CanSearch() {
			notes = append(notes, noticeDsh3.String())
		}
		// only before 0.1.5 does magpie go through llm-deepseek
		if !dshModern(dir, fresh) && dshSettingsEndpoint(filepath.Join(dir, "settings.yaml")) {
			notes = append(notes, noticeDsh4.String())
		}
		return strings.Join(notes, " ")
	}
	// what magpie made for a desktop app never opened goes (#2279)
	a.Restore = func() error {
		if err := dshTidyUnopened(dir); err != nil {
			return err
		}
		return dshTidyUnbooted(dir)
	}
	return a
}

// dshModern says a dsh home's patch lists are its profiles' (dsh 0.1.5
// on): it has one, or fresh names the one magpie makes.
func dshModern(dir string, fresh func() string) bool {
	return len(dshProfilesHeld(dir)) > 0 || fresh() != ""
}

// dshOn is what a dsh home at dir is wired by, for the agent whose models
// list names (see dshListFor): fresh is the patch list magpie makes there
// while it has no profile ("" for config.yaml), and lead the profile whose
// start is shown ("" for the first). The caller names the agent, and gives
// it its sign, notice and restore.
func dshOn(at place, dir, list string, fresh, lead func() string) *Agent {
	// the gateway's address as dsh's route has it: behind the prefix a
	// local proxy took it through, when it did (DshThrough)
	gw := func() string {
		if at.cold {
			return at.gw()
		}
		return dshReach(dir, at.gw())
	}
	// profiles' patch lists, or one magpie makes, are what dsh reads
	modern := func() bool { return dshModern(dir, fresh) }
	path := filepath.Join(dir, "config.yaml")
	// a stopped distro's folder is never listed: that starts it (#3896)
	if !at.cold {
		if profile := dshLead(dir, lead()); profile != "" {
			path = profile
		}
	}
	if path == filepath.Join(dir, "config.yaml") {
		if f := fresh(); f != "" {
			path = f
		}
	}
	joined := func() bool {
		profile := dshLead(dir, lead())
		if profile == "" {
			return false
		}
		_, items, err := dshLook(profile) // dshOver changes a copy
		return err == nil && dshWired(dshOver(dir, items))
	}
	a := &Agent{
		Spelled: prefixed,
		Dir:     dir, Path: path,
		keyed: []string{filepath.Join(dir, ".env"), filepath.Join(dir, ".credentials.yaml")},
		Sync:  func() error { return dshSyncFresh(at, dir, gw(), fresh) },
		Check: func() string { return dshCheck(dir, gw(), lead()) },
		// a model of DeepSeek's own picked in dsh (saved in its settings)
		// leaves magpie's route in its list: dsh is still connected, its
		// /model has magpie's models beside DeepSeek's (Fate on Discord:
		// DSH went back to Not connected)
		Joined: joined,
		// connected so, Disconnect takes the route out, the start magpie
		// wrote and its key; the model picked in dsh stays its own
		Unwire: func() error {
			if usesMagpie(dshGet(dir, "")) {
				return nil // the model set back does it all
			}
			dshWrites.Lock()
			defer dshWrites.Unlock()
			for _, f := range dshLeadLast(dir, lead()) {
				if err := dshChange(at, f, func(at place, items []dshItem) ([]dshItem, bool, error) {
					items, err := dshPutModel(at, f, dshKeepPick(at, f, items), "", true, nil, gw())
					return items, true, err
				}); err != nil {
					return err
				}
			}
			if err := dshMirrorHome(at, dir, nil, gw(), true); err != nil {
				return err
			}
			if err := dshSettingsAgain(at, dir, nil, gw(), false); err != nil {
				return err
			}
			return dshEnv(at, dir, gw(), false, false)
		},
		Fields: []Field{{
			Key: "model", Label: "model",
			Get: func() string { return dshGet(dir, lead()) },
			Set: func(v string) error {
				// the desktop app not opened yet, or a dsh that hasn't
				// booted a profile: the profile is made as dsh makes it,
				// and dsh keeps the patch list it finds (#2279, liby233)
				if v != "" && len(dshProfiles(dir)) == 0 {
					if f := fresh(); f != "" {
						if err := dshMakeProfile(f); err != nil {
							return err
						}
					}
				}
				return dshSet(at, dir, v, gw(), lead())
			},
			// a start on a model magpie gives no longer: dsh's own back,
			// magpie's route kept with the models it still gives
			Unpick: func() error { return dshUnstart(at, dir, gw()) },
			Options: func(map[string]string) []Option {
				own := append([]Option{}, dshModels...)
				// since 0.1.5 dsh's own go to DeepSeek on its own key, its
				// llm-deepseek row left to it, and say so as every agent's
				// own do (EZN7L2C3, #955); before, magpie took that row over
				if modern() {
					for i := range own {
						own[i].Direct = "DeepSeek"
					}
				}
				return withVia(own, list, magpieID+"/")
			},
		}, {
			// the thinking effort sessions start with: agent-default-model's
			// reasoningEffort since 0.1.5 (a model through magpie offers its
			// own levels), llm-deepseek's before (off, low, high or max;
			// dsh's own default is high)
			Key: "effort", Label: "thinking",
			Get: func() string { return dshGetEffort(dir, lead()) },
			Set: func(v string) error { return dshSetEffort(at, dir, v, gw(), lead()) },
			Options: func(cur map[string]string) []Option {
				// a model through magpie that lists no levels has none in
				// dsh (its route gives it no reasoningEfforts), so none is
				// offered: dsh's own four were, and each was turned away
				if ref, ok := strings.CutPrefix(cur["model"], magpieID+"/"); ok && modern() {
					return static(dshLevelsAt(dir, ref)...)
				}
				return static(dshEfforts...)
			},
		}},
	}
	// which API magpie's models are asked on (dshProtocolField)
	a.Fields = append(a.Fields, dshProtocolField(at, dir, gw, modern, a.Sync))
	if genBase(list) == "dsh" {
		a.Fields = append(a.Fields, dshCompactField(func() bool { return !at.cold && joined() }, list))
	}
	a.through = func(prefix string) error { return dshThrough(at, dir, prefix, fresh) }
	// each list is a write of its own, and one that can't be written stops a
	// Disconnect with magpie still in the lead's (dshLeadLast): dsh is still
	// connected then, for the user to try again
	a.whole = func(do func(in *Agent) error) error {
		was := a.wasOn()
		if was["model"] == "" {
			return do(a)
		}
		in := *a
		in.Fields = slices.Clone(a.Fields)
		if usesMagpie(was["model"]) {
			// magpie's route (dshStart), on a model magpie doesn't list:
			// neither it nor its level is dsh's own to put back, and trying
			// failed the Disconnect with "unknown model"
			for i, f := range a.Fields[:2] {
				in.Fields[i].Set = func(v string) error {
					if v != "" {
						return nil
					}
					return f.Set("")
				}
			}
			return do(&in)
		}
		// the model it was on goes back, with its effort, in the write that
		// takes magpie out, not in ones after it
		in.Fields[0].Set = func(v string) error {
			if v != "" {
				return a.Fields[0].Set(v)
			}
			return dshBack(at, dir, was["model"], was["effort"], gw(), lead())
		}
		return do(&in)
	}
	return a
}

// dshCompactField picks the model DeepSeek Harness compacts its context
// on, whatever model the session is on (#5395): unset, dsh compacts on the
// session's latest model, so a switch away from one whose provider is out
// of its limit failed on its compaction. dsh's own setting for it is in
// each agent preset's whole config, which a profile patch can only replace
// whole, so it is magpie's setting (settings.DshCompactModel), read by
// the gateway on each request (gateway dshCompactTo): Live, and a change
// needs no restart. Offered while dsh is on magpie's route, and DS Bot
// follows the same compaction setting. Its
// models are spelt as the model field's, magpie/<id>, so `magpie dsh
// deepseek/flash` is still the model (the CLI gives a bare value to the
// first field offering it), and either spelling is taken. joined looks at
// nothing at a cold place: a stopped distro's files start it (#3896).
func dshCompactField(joined func() bool, list string) Field {
	return Field{
		Key: "compact_model", Label: "compaction model", Quiet: true, Live: true,
		Get: func() string {
			if m := provider.DshCompactModel(); m != "" {
				return magpieID + "/" + m
			}
			return ""
		},
		Set: func(v string) error {
			return provider.SetDshCompactModel(strings.TrimPrefix(v, magpieID+"/"))
		},
		Options: func(map[string]string) []Option {
			if !joined() {
				return nil
			}
			return viaMagpie(list, magpieID+"/")
		},
	}
}

// dshApps are the homes of the apps that run a dsh of their own on a home
// apart from ~/.dsh (DS Bot's), by folder, each with the id of the agent
// whose model list magpie writes there: a model taken out of DS Bot's list
// in magpie is not written into its home. Filled as each agent is built.
var dshApps sync.Map

// dshListFor is the agent whose models magpie writes into the dsh file or
// home at path: the app's whose home holds it, else dsh's.
func dshListFor(path string) string {
	id := "dsh"
	if path == "" {
		return id
	}
	p := filepath.Clean(path)
	dshApps.Range(func(k, v any) bool {
		if rel, err := filepath.Rel(k.(string), p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			id = v.(string)
			return false
		}
		return true
	})
	return id
}

// DshAppHome is whether dir is the home of an app that runs a dsh of its
// own there (DS Bot's): that home is the app's, not dsh's (#5624).
func DshAppHome(dir string) bool { return genBase(dshListFor(dir)) != "dsh" }

// dshProfiles are the profiles' patch lists (dsh 0.1.5 on), web's first.
func dshProfiles(dir string) []string {
	profilesDir := filepath.Join(dir, "profiles")
	entries, err := os.ReadDir(profilesDir)
	if err != nil || len(entries) == 0 {
		return nil
	}
	var web, rest []string
	for _, e := range entries {
		name := e.Name()
		f := filepath.Join(profilesDir, name, "cordis.patch.yml")
		if _, err := os.Stat(f); err != nil {
			continue
		}
		if name == "web" {
			web = append(web, f)
		} else {
			rest = append(rest, f)
		}
	}
	return append(web, rest...)
}

// dshProfilesHeld is dshProfiles looked at once while a request holds
// what it reads (provider.Held), for the looks a state poll makes for
// each row (dshModern, Joined, dshLead): each listed the profiles' folder
// again, ~2.5 MB a 40 polls. Read only; a write goes through
// dshProfiles.
func dshProfilesHeld(dir string) []string {
	return provider.Held("dsh profiles\x00"+dir, func() []string { return dshProfiles(dir) })
}

// dshProfileTemplate is the patch list dsh writes for a new profile
// (PROFILE_PATCH_TEMPLATE in DeepSeek Harness Desktop 0.2.0-rc.2's
// lib/main.js, initProfile).
const dshProfileTemplate = "# Your patch layer for this dsh profile, applied after every bundle layer:\n" +
	"# a top-level YAML array of loader patch entries (id-targeted config\n" +
	"# overrides, disables, and insert lists; `!!js` expressions allowed).\n" +
	"[]\n"

// dshDesktopFile is the desktop app's profile's patch list: the app's
// profile is $DSH_HOME/profiles/desktop (resolveDesktopPaths).
func dshDesktopFile(dir string) string {
	return filepath.Join(dir, "profiles", "desktop", "cordis.patch.yml")
}

// dshWebFile is the web profile's patch list, $DSH_HOME/profiles/web: the
// profile `dsh web` boots, the first of dsh's shipped ones (web, headless,
// acp) that magpie makes for a dsh CLI that has booted none yet. A profile
// dsh makes later is given magpie's route by the sync (dshFillNewProfiles).
func dshWebFile(dir string) string {
	return filepath.Join(dir, "profiles", "web", "cordis.patch.yml")
}

// dshProfilesSince is the first dsh whose patch lists are its profiles'.
// That is every dsh on npm: 0.0.1-rc.1, the first, already boots
// $DSH_HOME/profiles/<name>, and none of 0.0.1-rc.1, 0.0.1-rc.5,
// 0.1.0-rc.8, 0.1.1-rc.1/rc.2, 0.1.2-rc.1, 0.1.3-alpha.2 or 0.2.1-rc.5
// reads a config.yaml. A dsh saying an older version is one from before.
const dshProfilesSince = "0.0.1-rc.1"

// dshVersion is the version of the dsh CLI on this machine, "" when there is
// none or it didn't say; a var for tests.
var dshVersion = func() string { return (&Agent{ID: "dsh", Bin: "dsh"}).InstalledVersion() }

// dshBeforeProfiles says a dsh with no profile at dir is one from before
// profiles, which reads ~/.dsh/config.yaml: by its version where that is
// known, else only where config.yaml holds an entry that isn't magpie's
// (what such a dsh, or its user, wrote there). A dsh since profiles makes
// none until one is first booted, and reads no config.yaml at all. cold is
// a stopped distro's, whose files are not read.
func dshBeforeProfiles(dir, version string, cold bool) bool {
	if version != "" {
		return Newer(dshProfilesSince, version)
	}
	if cold {
		return false
	}
	_, items, err := dshRead(filepath.Join(dir, "config.yaml"))
	return err == nil && slices.ContainsFunc(items, func(it dshItem) bool { return !it.magpie })
}

// dshMakeDesktop makes the desktop app's patch list, as dsh's template,
// for an app installed and never opened (#2279, liangjinyuan-sihan): with
// no profile at all magpie had nowhere to write, and DeepSeek Harness
// Desktop has no ~/.dsh until its first start. The app's initProfile
// writes each of a profile's files only where it is missing ("Existing
// files are never touched"), so on its first start it adds its
// package.json and pnpm-workspace.yaml beside this one and keeps
// magpie's entries. The folder is owner-only, as the app makes it.
func dshMakeDesktop(dir string) error { return dshMakeProfile(dshDesktopFile(dir)) }

// dshMakeProfile makes the patch list f of a profile dsh hasn't made yet, as
// dsh's template; dsh's initProfile adds the profile's other files beside
// it on its first boot and keeps it.
func dshMakeProfile(f string) error {
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		return err
	}
	if _, err := os.Stat(f); err == nil {
		return nil
	}
	return os.WriteFile(f, []byte(dshProfileTemplate), 0o644)
}

// dshUnopened says the desktop app's profile is one magpie made and the
// app hasn't started on yet: it has no package.json, which the app's first
// start writes.
func dshUnopened(dir string) bool { return dshUnbooted(dshDesktopFile(dir)) }

// dshUnbooted says the profile whose patch list is f is one magpie made and
// dsh hasn't booted yet: it has no package.json, which dsh's first boot of
// it writes (initProfile).
func dshUnbooted(f string) bool {
	if !isFile(f) {
		return false
	}
	_, err := os.Stat(filepath.Join(filepath.Dir(f), "package.json"))
	return errors.Is(err, os.ErrNotExist)
}

// dshTidyUnopened takes out, on Disconnect, what magpie made for a desktop
// app never opened since: the profile's patch list back to dsh's template
// with nothing beside it, and the folders that leaves empty. A patch list
// holding anything else, or a profile the app has started on, stays.
func dshTidyUnopened(dir string) error { return dshTidyMade(dir, dshDesktopFile(dir)) }

// dshTidyUnbooted is dshTidyUnopened for the web profile magpie made for a
// dsh CLI that has booted none (liby233).
func dshTidyUnbooted(dir string) error { return dshTidyMade(dir, dshWebFile(dir)) }

// dshTidyMade takes out the profile patch list f magpie made, while dsh has
// not booted it and it is dsh's template alone, and the folders that leaves
// empty.
func dshTidyMade(dir, f string) error {
	if !dshUnbooted(f) {
		return nil
	}
	b, err := os.ReadFile(f)
	if err != nil || strings.ReplaceAll(string(b), "\r\n", "\n") != dshProfileTemplate {
		return nil
	}
	if es, err := os.ReadDir(filepath.Dir(f)); err != nil || len(es) != 1 {
		return nil
	}
	if err := os.Remove(f); err != nil {
		return err
	}
	// only folders left empty: os.Remove refuses one that isn't
	for _, d := range []string{filepath.Dir(f), filepath.Join(dir, "profiles")} {
		if os.Remove(d) != nil {
			break
		}
	}
	return nil
}

// dshHomePatch is dsh's home patch layer, $DSH_HOME/cordis.patch.yml: it is
// applied over every profile's own, so an entry there replaces the profile's
// of the same id, whatever magpie wrote in that one (#804).
func dshHomePatch(dir string) string { return filepath.Join(dir, "cordis.patch.yml") }

// dshOver is a profile's patch list as dsh goes by it. A home patch only
// replaces the fields it supplies: config replaces the whole config, but
// disabled:false alone leaves the profile's config intact. For reading only.
func dshOver(dir string, items []dshItem) []dshItem {
	_, home, err := dshLook(dshHomePatch(dir))
	if err != nil || len(home) == 0 {
		return items
	}
	out := append([]dshItem{}, items...)
	for _, patch := range home {
		i := dshFindLast(out, patch.id)
		if i < 0 {
			out = append(out, patch)
			continue
		}
		n, err := dshNode(out[i])
		p, patchErr := dshNodeShared(patch) // only read: its values go into n
		if err != nil || patchErr != nil {
			out = append(out, patch)
			continue
		}
		if name, prev := yamlKey(p, "name"), yamlKey(n, "name"); name != nil && prev != nil && name.Value != "" && name.Value != prev.Value {
			continue // dsh ignores a patch naming a different plugin
		}
		for k := 0; k+1 < len(p.Content); k += 2 {
			if key := p.Content[k].Value; key != "id" && key != "name" {
				yamlSetKey(n, key, p.Content[k+1])
			}
		}
		if lines, err := dshNodeLines(n); err == nil {
			out[i].lines = lines
		}
	}
	return out
}

// dshConfigIndex is the last patch supplying this row's config. A later
// metadata-only patch must not hide it or acquire a replacement config.
func dshConfigIndex(items []dshItem, id string) int {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].id == id {
			if n, err := dshNodeShared(items[i]); err == nil && yamlKey(n, "config") != nil {
				return i
			}
		}
	}
	return -1
}

// dshHomeHas reports whether the home layer overrides this row's config.
func dshHomeHas(dir, id string) bool {
	_, home, err := dshRead(dshHomePatch(dir))
	return err == nil && dshConfigIndex(home, id) >= 0
}

// dshMirrorHome gives the home layer what magpie wrote in the profiles, for
// the entries it overrides them with: magpie's route in a llm-pi-ai entry
// there (the user's routes beside it stay), and in an agent-default-model
// there the model magpie set. Without it dsh ran the home layer's snapshot
// while magpie read as connected (#804). An entry the home layer doesn't
// have is not added: the profiles' own then apply, as written. start is
// true only for an explicit model pick or disconnect. Catalog refreshes
// leave the home layer's start model alone, as they do the profiles'.
func dshMirrorHome(at place, dir string, models []catalog.Model, gw string, start bool) error {
	files := dshProfiles(dir)
	if len(files) == 0 {
		return nil
	}
	home := dshHomePatch(dir)
	if _, _, err := dshRead(home); err != nil {
		return nil
	}
	_, web, err := dshRead(files[0])
	if err != nil {
		return nil
	}
	return dshChange(at, home, func(at place, items []dshItem) ([]dshItem, bool, error) {
		before := dshJoin(items)
		names := dshNamesIn(dir)
		if dshConfigIndex(items, dshPiRow) >= 0 {
			on := dshWired(web)
			if !on || len(models) > 0 {
				var err error
				if items, err = dshPutRoute(items, on, models, gw, names); err != nil {
					return nil, false, err
				}
			}
		}
		// a start of the home layer's own on a model now on another route of
		// magpie's goes with it, as a profile's does (dshPutRoute)
		if len(models) > 0 {
			items = dshStartOnItsRoute(items, models, names)
		}
		if i := dshFindStartConfig(items); start && i >= 0 {
			j := dshFindStartConfig(web)
			switch {
			case j >= 0 && dshOurs(web[j], names):
				if !dshOurs(items[i], names) {
					at.stash(map[string]string{dshStashKey(home, "agent-default-model"): strings.Join(items[i].lines, "\n")})
				}
				items[i] = dshItem{id: "agent-default-model", magpie: true, lines: append([]string{}, web[j].lines...)}
				// what magpie wrote there is what it wrote in the profile
				if was := at.stashShared()[dshEffortKey(files[0])]; was != "" {
					dshEffortWrote(at, home, strings.TrimPrefix(was, dshNoEffort))
				}
			case dshOurs(items[i], names):
				// magpie's start gone from the profiles: the user's back, or none
				if old := at.unstash(dshStashKey(home, "agent-default-model")); old != "" {
					items[i] = dshItem{id: "agent-default-model", lines: strings.Split(old, "\n")}
				} else {
					items = append(items[:i], items[i+1:]...)
				}
			}
		}
		return items, dshJoin(items) != before, nil
	})
}

func dshJoin(items []dshItem) string {
	var b strings.Builder
	for _, it := range items {
		b.WriteString(strings.Join(it.lines, "\n"))
		b.WriteString("\n")
	}
	return b.String()
}

// dshItem is one entry of the patch list, as its lines.
type dshItem struct {
	id     string
	magpie bool
	lines  []string
}

var dshIDLine = lazyre.New(`^(?:- |  )id:\s*['"]?([^'"#\s]+)['"]?\s*(#.*)?$`)

// dshParse splits the patch list at path into what comes before its first
// entry and the entries. A list written in flow style ([ {id: a} ], which
// dsh's own writers keep a profile's [] in) is read as the same list in block
// style, and written back so; a file that is no list is left alone.
func dshParse(path, raw string) (head []string, items []dshItem, err error) {
	if b, ok := edit.BlockList(raw); ok {
		raw = b
	}
	opened := false // a "---" or "[]" came before the first entry
	for _, l := range splitLinesKeep(raw) {
		// magpie's notes are left out, and dshWrite puts them back: a
		// route is compared with the lines magpie would write
		if edit.IsNote(l) {
			continue
		}
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(l, "- ") || l == "-":
			items = append(items, dshItem{lines: []string{l}})
		case len(items) == 0:
			// "---" is YAML's document start marker: a patch list may open
			// with one (#2667), and it stays in the head it is written back
			// with, so the file keeps it. Only at the left edge and before
			// anything but comments: a second one starts a second
			// document, which is no list magpie can edit.
			marker := dshDocStart(l) && !opened
			if t != "" && !strings.HasPrefix(t, "#") && t != "[]" && !marker {
				return nil, nil, fmt.Errorf("%s is not a list of entries magpie can edit", path)
			}
			if t != "" && !strings.HasPrefix(t, "#") {
				opened = true
			}
			if t != "[]" {
				head = append(head, l)
			}
			continue
		case t != "" && !strings.HasPrefix(t, "#") && !strings.HasPrefix(l, " "):
			return nil, nil, fmt.Errorf("%s is not a list of entries magpie can edit", path)
		default:
			items[len(items)-1].lines = append(items[len(items)-1].lines, l)
		}
		it := &items[len(items)-1]
		if m := dshIDLine.FindStringSubmatch(l); m != nil && it.id == "" {
			it.id = m[1]
			it.magpie = strings.TrimSpace(m[2]) == dshMark
		}
	}
	return head, items, nil
}

func splitLinesKeep(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func dshRead(path string) ([]string, []dshItem, error) {
	b, err := edit.Read(path)
	if err != nil {
		return nil, nil, err
	}
	return dshParse(path, string(b))
}

// dshParsed is a patch list as dshParse gave it.
type dshParsed struct {
	head  []string
	items []dshItem
}

// dshLook is dshRead for a look that writes nothing: parsed once each time
// the file changes and shared, so read only. The window's 15s drift poll
// read and parsed every profile's list again on each ask, a third of what
// forty asks allocated with real accounts.
func dshLook(path string) ([]string, []dshItem, error) {
	dshUsed()
	d, err := filememo.Read("dsh list", path, func(b []byte) (dshParsed, error) {
		head, items, err := dshParse(path, string(edit.TrimBOM(b)))
		return dshParsed{head, items}, err
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil // as dshRead, whose edit.Read gives no bytes
	}
	return d.head, d.items, err
}

// dshChange is one change to the patch list f, dsh reading it live: change
// gets its entries and gives them back as they are to be, and whether they
// are written. The list is written once, and the user's own values it
// replaces or puts back go into the stash and out of it with that write
// (place.once): one that can't be written keeps them. dsh saves its lists
// itself too (a model picked in it, its Models page), and one it saved
// meanwhile is read again, not written over.
func dshChange(at place, f string, change func(at place, items []dshItem) (_ []dshItem, write bool, err error)) error {
	return at.once(func(at place, files []string) error {
		b, err := edit.Read(files[0])
		if err != nil {
			return err
		}
		head, items, err := dshParse(f, string(b))
		if err != nil {
			return err
		}
		items, write, err := change(at, items)
		if err != nil || !write {
			return err
		}
		return dshWrite(files[0], head, items)
	}, f)
}

// dshWrite puts a patch list back together.
func dshWrite(path string, head []string, items []dshItem) error {
	out := append([]string{}, head...)
	for _, it := range items {
		out = append(out, it.lines...)
	}
	if len(items) == 0 {
		if edit.Gone(path) {
			return nil // nothing was there, nothing to write
		}
		out = append(out, "[]") // dsh wants a list, even an empty one
	}
	// a route on the gateway says so (edit.Mark)
	orig, _ := edit.Read(path)
	out = edit.MarkYAMLLines(out, string(orig))
	return edit.WriteAtomic(path, []byte(strings.Join(out, "\n")+"\n"))
}

func dshFind(items []dshItem, id string) int {
	for i, it := range items {
		if it.id == id {
			return i
		}
	}
	return -1
}

// dshFindLast is the entry of that id dsh goes by: the last, as its own
// config editor edits.
func dshFindLast(items []dshItem, id string) int {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].id == id {
			return i
		}
	}
	return -1
}

// dshFindStartConfig is the start dsh goes by: the last agent-default-model
// entry its config editor would edit (no insert list, no name or the
// plugin's own) that has a config. An entry with no config (a metadata-only
// patch) is not one: the loader applies patches in order, so the config
// before it stays in effect, and writing there would add a second source.
func dshFindStartConfig(items []dshItem) int {
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if it.id != "agent-default-model" {
			continue
		}
		n, err := dshNodeShared(it)
		if err != nil || yamlKey(n, "insert") != nil {
			continue
		}
		if yamlKey(n, "config") == nil {
			continue
		}
		name := yamlKey(n, "name")
		if name != nil && (name.Kind != yaml.ScalarNode || name.Value != "" && name.Value != dshStartPlugin) {
			continue
		}
		return i
	}
	return -1
}

// dshNode reads one entry as YAML: its mapping ({id, name, config}).
func dshNode(it dshItem) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(strings.Join(it.lines, "\n")), &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.SequenceNode || len(doc.Content[0].Content) != 1 || doc.Content[0].Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("the %s entry is not one magpie can edit", it.id)
	}
	return doc.Content[0].Content[0], nil
}

// dshNodeShared is dshNode for a look: the window's 15s drift poll asks
// each profile's entries for their config several times over (dshCheck:
// dshHomeHas, dshOver, dshConfigIndex, dshRoutesIn, dshConfig), and a parse
// each time was 257 MB in 20 polls of a copy of the owner's real ~/.dsh.
// An entry's text is parsed once and its node shared, so whoever gets it
// only reads it; a caller changing the node takes dshNode's own copy.
func dshNodeShared(it dshItem) (*yaml.Node, error) {
	// keyed by a hash of the lines, checked against a copy of them, so a
	// look that finds the entry allocates nothing: joining the lines into a
	// key each time was most of what the drift poll's dsh check still made
	dshUsed()
	key := dshLinesHash(it.lines)
	dshNodes.Lock()
	n, ok := dshNodes.find(key, it.lines)
	dshNodes.Unlock()
	if !ok {
		var err error
		if n, err = dshNode(it); err != nil {
			n = nil
		}
		dshNodes.Lock()
		if dshNodes.m == nil || dshNodes.size >= dshNodesMax {
			dshNodes.m, dshNodes.size = map[uint64][]dshNodeEntry{}, 0
		}
		if _, there := dshNodes.find(key, it.lines); !there {
			dshNodes.m[key] = append(dshNodes.m[key], dshNodeEntry{slices.Clone(it.lines), n})
			dshNodes.size++
		}
		dshNodes.Unlock()
	}
	if n == nil {
		return nil, fmt.Errorf("the %s entry is not one magpie can edit", it.id)
	}
	return n, nil
}

// dshNodesMax bounds the parsed entries kept: a few profiles' dozens of
// entries, with room for the old text of ones just changed.
const dshNodesMax = 512

var dshNodeSeed = maphash.MakeSeed()

// dshLinesHash hashes an entry's lines as the text they make.
func dshLinesHash(lines []string) uint64 {
	var h maphash.Hash
	h.SetSeed(dshNodeSeed)
	for _, l := range lines {
		h.WriteString(l)
		h.WriteByte('\n')
	}
	return h.Sum64()
}

type dshNodeEntry struct {
	lines []string // a copy: a caller may change its own slice later
	n     *yaml.Node
}

type dshNodeCache struct {
	sync.Mutex
	m    map[uint64][]dshNodeEntry
	size int
}

// find is the node parsed from these lines; the caller holds the lock.
func (c *dshNodeCache) find(key uint64, lines []string) (*yaml.Node, bool) {
	for _, e := range c.m[key] {
		if slices.Equal(e.lines, lines) {
			return e.n, true
		}
	}
	return nil, false
}

var dshNodes dshNodeCache

// dshNodeLines writes an entry read with dshNode back as lines.
func dshNodeLines(n *yaml.Node) ([]string, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{n}}); err != nil {
		return nil, err
	}
	enc.Close()
	return splitLinesKeep(buf.String()), nil
}

// yamlSame says whether a and b write out the same: every field Marshal
// reads, not where they were in the file. Comparing two Marshals of the
// dsh settings section was 13 MB of every start's allocations.
func yamlSame(a, b *yaml.Node) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Kind != b.Kind || a.Style != b.Style || a.Tag != b.Tag || a.Value != b.Value || a.Anchor != b.Anchor || a.Alias != b.Alias ||
		a.HeadComment != b.HeadComment || a.LineComment != b.LineComment || a.FootComment != b.FootComment || len(a.Content) != len(b.Content) {
		return false
	}
	for i := range a.Content {
		if !yamlSame(a.Content[i], b.Content[i]) {
			return false
		}
	}
	return true
}

func yamlKey(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func yamlSetKey(n *yaml.Node, key string, v *yaml.Node) {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			n.Content[i+1] = v
			return
		}
	}
	n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, v)
}

func yamlDelKey(n *yaml.Node, key string) {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			n.Content = append(n.Content[:i], n.Content[i+2:]...)
			return
		}
	}
}

// yamlMapping is the mapping at key, made when there is none (or the value
// there is not one).
func yamlMapping(n *yaml.Node, key string) *yaml.Node {
	if v := yamlKey(n, key); v != nil && v.Kind == yaml.MappingNode {
		return v
	}
	v := &yaml.Node{Kind: yaml.MappingNode}
	yamlSetKey(n, key, v)
	return v
}

// dshConfig reads the scalar fields of an entry's config: dsh writes them
// as it likes, quoted or not.
func dshConfig(it dshItem) map[string]string {
	n, err := dshNodeShared(it)
	if err != nil {
		return nil
	}
	out := map[string]string{}
	if c := yamlKey(n, "config"); c != nil && c.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(c.Content); i += 2 {
			if v := c.Content[i+1]; v.Kind == yaml.ScalarNode {
				out[c.Content[i].Value] = v.Value
			}
		}
	}
	return out
}

// dshRoutesIn are magpie's routes among the custom providers of a patch
// list, by key: none when there are none.
func dshRoutesIn(items []dshItem) map[string]*yaml.Node {
	providers := dshProvidersIn(items)
	var out map[string]*yaml.Node
	for _, k := range dshRouteKeys(providers) {
		if out == nil {
			out = map[string]*yaml.Node{}
		}
		out[k] = yamlKey(providers, k)
	}
	return out
}

// dshProvidersIn is the providers mapping of a patch list's llm-pi-ai
// entry, nil for none. For reading only.
func dshProvidersIn(items []dshItem) *yaml.Node {
	i := dshConfigIndex(items, dshPiRow)
	if i < 0 {
		return nil
	}
	n, err := dshNodeShared(items[i])
	if err != nil {
		return nil
	}
	return yamlKey(yamlKey(n, "config"), "providers")
}

// dshOldWiring reports whether a profile still has what magpie wrote before
// it was a custom provider: dsh's own DeepSeek row taken over.
func dshOldWiring(items []dshItem) bool {
	i := dshFind(items, "llm-deepseek")
	return i >= 0 && items[i].magpie
}

// dshOurs reports whether an entry is magpie's: marked so, or — should dsh
// rewrite it without the mark — a model on magpie's route, which is gone
// with it. A start on a route of the user's under one of magpie's keys
// (dshNames) is theirs.
func dshOurs(it dshItem, names dshNames) bool {
	return it.magpie || it.id == "agent-default-model" && names.ours(dshConfig(it)["provider"])
}

// dshWired reports whether a profile's patch list has a route of magpie's.
func dshWired(items []dshItem) bool { return len(dshRoutesIn(items)) > 0 }

// dshServes reports whether magpie gives dsh this model now: the route
// written again would list it, where one naming a model magpie no longer
// gives dsh would not.
func dshServes(dir, id string) bool {
	for _, m := range sharedModels(dshListFor(dir)) {
		if m.ID == id {
			return true
		}
	}
	return false
}

// dshRouteLists reports whether a route of magpie's carries a model with
// this id; a route there is none of lists none.
func dshRouteLists(route *yaml.Node, id string) bool {
	models := yamlKey(route, "models")
	if models == nil {
		return false
	}
	for _, m := range models.Content {
		if v := yamlKey(m, "id"); v != nil && v.Value == id {
			return true
		}
	}
	return false
}

var dshModelLine = lazyre.New(`^\s+model:\s*(.+?)\s*$`)

// dshLead is the profile whose start magpie shows: the one named lead
// when there is one (the desktop app's when DeepSeek Harness Desktop is
// installed, DS Bot's in its home), else web's. With no lead named, a web
// profile read whole and still dsh's empty template gives way to the first
// other profile with a start model (#4312): the user set up the desktop
// app's, never web's. A start in settings.yaml or the home layer goes over
// every profile, so then web's stays, and so does a web profile that
// can't be read. dsh saves a model picked in it into the profile in use
// alone (ConfigEditor.edit in dsh-config-editor), so the profiles can start
// on different models, each the user's own. Read from web's alone, the
// Agents page showed a model the desktop app's sessions don't start on,
// and picking what it showed changed nothing there (#5222).
func dshLead(dir, lead string) string {
	files := dshProfilesHeld(dir)
	if len(files) == 0 {
		return ""
	}
	if lead != "" {
		for _, f := range files {
			if filepath.Base(filepath.Dir(f)) == lead {
				return f
			}
		}
		return files[0]
	}
	first := files[0]
	_, items, err := dshLook(first)
	if err != nil || len(items) > 0 || dshStart(dir, items) != "" {
		return first
	}
	for _, f := range files[1:] {
		_, items, err := dshLook(f)
		if err == nil && dshStart(dir, items) != "" {
			return f
		}
	}
	return first
}

// dshLeadLast is the profiles' patch lists in the order magpie goes out of
// them: the lead's last, which is the one the Agents page reads. While one
// that can't be written keeps magpie in, dsh reads as connected, for the
// user to disconnect again (the agent's whole).
func dshLeadLast(dir, lead string) []string {
	files, last := dshProfiles(dir), dshLead(dir, lead)
	if i := slices.Index(files, last); i >= 0 {
		files = append(slices.Delete(files, i, i+1), last)
	}
	return files
}

// dshGet reads the model new sessions start on: the one last picked in dsh,
// saved in its settings (0.1.x), else the patch list's, the lead profile's
// (dshLead).
func dshGet(dir, lead string) string {
	f := dshLead(dir, lead)
	if f == "" {
		return dshGetLegacy(filepath.Join(dir, "config.yaml"))
	}
	_, items, err := dshLook(f)
	if err != nil {
		return ""
	}
	return dshStart(dir, items)
}

// dshStart reads the model a profile's sessions start on: the one last picked
// in dsh, saved in its settings, which go over every profile, else the
// agent-default-model entry of the home layer or the profile's own. dsh 0.2
// keeps a pick in that entry itself: a settings.yaml left by 0.1.x is
// imported into the profile it next boots and renamed settings.yaml.imported,
// which nothing reads (#1392).
func dshStart(dir string, items []dshItem) string {
	items = dshOver(dir, items)
	sel := dshStartSel(dir, items)
	switch {
	case sel["model"] == "":
		return ""
	case isDshRoute(sel["provider"]) && dshNamesIn(dir).ours(sel["provider"]),
		// set before magpie was a provider of its own, not yet moved
		sel["provider"] == "deepseek-official" && dshOldWiring(items):
		return magpieID + "/" + sel["model"]
	}
	return sel["model"]
}

// dshStartSel is the start of a profile's patch list read over the home
// layer (dshOver), as dsh names it: provider (the route) and model.
func dshStartSel(dir string, items []dshItem) map[string]string {
	sel := edit.GetYAMLMap(filepath.Join(dir, "settings.yaml"), "agent-default-model")
	if sel["model"] == "" {
		if i := dshFindStartConfig(items); i >= 0 {
			sel = dshConfig(items[i])
		}
	}
	return sel
}

// dshGetLegacy reads agent-loop's model from a config.yaml before 0.1.5.
func dshGetLegacy(path string) string {
	_, items, err := dshLook(path)
	if err != nil {
		return ""
	}
	model := ""
	if i := dshFind(items, "agent-loop"); i >= 0 {
		for _, l := range items[i].lines {
			if m := dshModelLine.FindStringSubmatch(l); m != nil {
				model = yamlScalar(m[1])
				break
			}
		}
	}
	if model != "" && dshOldWiring(items) {
		return magpieID + "/" + model
	}
	return model
}

// DshThrough points magpie's route in dsh's patch lists (a, DeepSeek
// Harness) at the gateway through prefix, an address a local proxy takes the
// gateway's after (billion-context's http://127.0.0.1:8787/bili/), "" for
// the gateway itself. dsh must be on magpie already. bili's own plugin for
// dsh (dsh plugin add billion-context) rides proxy settings of dsh's
// process, which a provider at http://127.0.0.1 never takes; its docs'
// /bili/ prefix takes any client whose model address can be edited. A
// sync, a pick and the serving round keep the prefix (dshReach).
func DshThrough(a *Agent, prefix string) error {
	if a == nil || a.ID != "dsh" || a.through == nil {
		return fmt.Errorf("not DeepSeek Harness")
	}
	return a.through(prefix)
}

// DshURL is the baseURL of magpie's first route in dsh's connected patch
// list (a, DeepSeek Harness), "" without one.
func DshURL(a *Agent) string {
	_, items, err := dshLook(a.Path)
	if err != nil {
		return ""
	}
	r := dshRoutesIn(dshOver(a.Dir, items))
	// magpie's first route, else, written by provider, the first on
	// Chat Completions as magpie's first is
	keys := slices.Sorted(maps.Keys(r))
	slices.SortStableFunc(keys, func(a, b string) int {
		return dshKindRank(a) - dshKindRank(b)
	})
	for _, k := range keys {
		if v := yamlKey(r[k], "baseURL"); v != nil && v.Kind == yaml.ScalarNode {
			return v.Value
		}
	}
	return ""
}

// dshKindRank is where a route of magpie's key stands among dshKinds: its
// own place, or a provider's route's by its protocol, after the four.
func dshKindRank(key string) int {
	for i, k := range dshKinds {
		if k.key == dshCanon(key) {
			return i
		}
	}
	k := dshKindOf(key)
	for i := range dshKinds {
		if k != nil && dshKinds[i].api == k.api {
			return len(dshKinds) + i
		}
	}
	return 2 * len(dshKinds)
}

// dshReach is gw behind the prefix magpie's routes in dsh's profiles go
// through (a local proxy's route on loopback before the gateway's address,
// DshThrough), gw itself when they go to the gateway or anywhere else.
func dshReach(dir, gw string) string {
	for _, f := range dshProfiles(dir) {
		_, items, err := dshLook(f)
		if err != nil {
			continue
		}
		for _, n := range dshRoutesIn(dshOver(dir, items)) {
			v := yamlKey(n, "baseURL")
			if v == nil || v.Kind != yaml.ScalarNode {
				continue
			}
			base := strings.TrimSuffix(strings.TrimSpace(v.Value), "/")
			// the Gemini route's is at /v1beta (dshBaseURL)
			base = strings.TrimSuffix(strings.TrimSuffix(base, "/v1beta"), "/v1")
			if p, ok := strings.CutSuffix(base, gw); ok && p != "" && loopbackWithPath(strings.TrimSuffix(p, "/")) {
				return p + gw
			}
			// billion-context's prefix to the gateway where it was before
			// its port moved: kept in front of where it is now (#7846)
			if p := biliToMagpie(base); p != "" {
				return p + gw
			}
		}
	}
	return gw
}

// dshThrough is DshThrough for the dsh at a place.
func dshThrough(at place, dir, prefix string, fresh func() string) error {
	if !dshWired(dshOverAll(dir)) {
		return fmt.Errorf("connect DeepSeek Harness to magpie first: pick one of magpie's models for it on the Agents page")
	}
	if len(sharedModels(dshListFor(dir))) == 0 {
		return fmt.Errorf("magpie lists no models for DeepSeek Harness yet")
	}
	return dshSyncFresh(at, dir, prefix+at.gw(), fresh)
}

// dshOverAll is the profiles' patch lists as dsh goes by them, one list.
func dshOverAll(dir string) []dshItem {
	var all []dshItem
	for _, f := range dshProfiles(dir) {
		if _, items, err := dshLook(f); err == nil {
			all = append(all, dshOver(dir, items)...)
		}
	}
	return all
}

// what dshCheck says
var (
	noticeDshHome       = newNotice("DeepSeek Harness's home patch layer ({file}) sets llm-pi-ai over every profile without magpie's route, so sessions list none of magpie's models; Reconnect writes it there too.")
	noticeDshProfile    = newNotice("DeepSeek Harness's {profile} profile ({file}) has none of magpie's models, so sessions there list DeepSeek's own alone.")
	noticeDshUnlisted   = newNotice("DeepSeek Harness starts on {model}, which magpie's route in {file} doesn't list: a session there fails with no such configured model until that route is written again (Reconnect, or pick one of magpie's models in dsh).")
	noticeDshUngiven    = newNotice("DeepSeek Harness starts on {model}, which magpie no longer gives dsh: a session there fails with no such configured model until another of magpie's is picked in dsh.")
	noticeDshOwnKey     = newNotice("DeepSeek Harness's own key store ({file}) holds another {key}, which it uses over magpie's; remove it there (dsh's Models page, Magpie's key) to go through magpie.")
	noticeDshRefusedKey = newNotice("DeepSeek Harness's own key store ({file}) holds another {key}, which it uses over magpie's and this magpie refuses; Reconnect puts magpie's key there (disconnecting puts this one back).")
	noticeDshNoKey      = newNotice("DeepSeek Harness's own key store ({file}) doesn't hold {key}: the desktop app reads the key from there, not from .env, and its sessions fail with no credential for provider route {route} until it is written (Reconnect).")
	noticeDshStripped   = newNotice("DeepSeek Harness starts on one of magpie's models, but magpie's route is out of {file} and the profiles' and there is no model list to write it back from; pick a model of magpie's again once it has one.")
)

// dshCheck says what keeps a dsh on one of magpie's models from reaching
// the gateway: magpie's route (its llm-deepseek entry before 0.1.5) pointed
// elsewhere, the model it starts on one the route doesn't list, or — since
// 0.1.5 — the key it names gone from .env, or another key under that name in
// dsh's own store, which it reads first.
func dshCheck(dir, gw, lead string) string {
	if !usesMagpie(dshGet(dir, lead)) {
		return ""
	}
	files := dshProfiles(dir)
	if len(files) == 0 {
		path := filepath.Join(dir, "config.yaml")
		_, items, _ := dshLook(path)
		base := ""
		if i := dshFind(items, "llm-deepseek"); i >= 0 {
			for _, l := range items[i].lines {
				if k, v, ok := strings.Cut(strings.TrimSpace(l), ":"); ok && k == "baseURL" {
					base = yamlScalar(strings.TrimSpace(v))
				}
			}
		}
		get := func(string) (string, bool) { return base, base != "" }
		return wiringOff("DeepSeek Harness", path, get, "baseURL", gw+"/v1")
	}
	profile := dshLead(dir, lead)
	_, items, _ := dshLook(profile)
	routeFile := profile
	if dshHomeHas(dir, dshPiRow) {
		routeFile = dshHomePatch(dir)
		// the home layer's llm-pi-ai goes over every profile's: without
		// magpie's route it lists none of magpie's models anywhere
		if !dshWired(dshOver(dir, items)) && dshWired(items) {
			return noticeDshHome.say("file", routeFile)
		}
	}
	// a profile of dsh's (its desktop app's) without magpie's route: where
	// the start still names one of magpie's models the route was stripped by
	// dsh's own save, and the serving round writes it back within a round of
	// magpie serving — so that one is not said, unless there is no catalog
	// for the round to write it from. A profile taken off magpie for real,
	// its start with it, is said as before, and so is one still on the old
	// wiring, which dshSync moves rather than this round writing beside.
	canWriteBack := len(sharedModels(dshListFor(dir))) > 0
	for _, f := range files {
		if f == profile {
			continue
		}
		_, items, err := dshLook(f)
		if err != nil || dshWired(dshOver(dir, items)) {
			continue
		}
		if canWriteBack && !dshOldWiring(items) && dshStartsOnMagpie(dir, items) {
			continue
		}
		return noticeDshProfile.say("profile", filepath.Base(filepath.Dir(f)), "file", f)
	}
	routes := dshRoutesIn(dshOver(dir, items))
	// the route gone entirely while the start still names one of magpie's
	// models is dsh's own save stripping it: the round writes it back, so
	// the check is quiet unless nothing can write it (no catalog below). A
	// start of dsh's own or of the user's fell through usesMagpie already,
	// and one on the old wiring is not this route's to speak for.
	if len(routes) == 0 && !dshOldWiring(items) && dshStartsOnMagpie(dir, items) {
		return dshCheckStripped(dir, gw)
	}
	if len(routes) == 0 && dshOldWiring(items) {
		// not moved yet; the next sync does it. dsh's DeepSeek row taken
		// over speaks Chat Completions.
		get := func(k string) (string, bool) {
			v, ok := dshConfig(items[dshFind(items, "llm-deepseek")])[k]
			return v, ok
		}
		if off := wiringOff("DeepSeek Harness", routeFile, get, "baseURL", dshBaseURL(dshKinds[0].api, gw)); off != "" {
			return off
		}
	}
	for _, key := range slices.Sorted(maps.Keys(routes)) {
		k, route := dshKindOf(key), routes[key]
		get := func(key string) (string, bool) {
			if v := yamlKey(route, key); v != nil && v.Kind == yaml.ScalarNode {
				return v.Value, true
			}
			return "", false
		}
		api, _ := get("api")
		if off := wiringOff("DeepSeek Harness", routeFile, get, "baseURL", dshBaseURL(dshAPI(api, k.api), gw)); off != "" {
			return off
		}
	}
	// dsh counts a model its provider doesn't list as none at all and refuses
	// the turn, so a model of magpie's a profile's route has not is as
	// unusable there as a route pointed elsewhere: a catalog that moved on, a
	// profile written elsewhere, or one dsh's Models page wrote leave it that
	// way. Every profile carries a route of its own, and dsh runs whichever
	// one its session names, so every profile is asked.
	for _, f := range files {
		_, it, err := dshLook(f)
		if err != nil {
			continue
		}
		over := dshOver(dir, it)
		routes := dshRoutesIn(over)
		if len(routes) == 0 {
			continue // no route yet: the sync this asks for writes one
		}
		if dshHomeHas(dir, dshPiRow) {
			f = dshHomePatch(dir)
		}
		// the route the start names (magpie's first for one still on dsh's
		// DeepSeek row), which must list its model
		on := dshStartSel(dir, over)["provider"]
		ref, viaGateway := strings.CutPrefix(dshStart(dir, it), magpieID+"/")
		if !isDshRoute(on) {
			// one still on dsh's DeepSeek row, moved to the route that
			// lists it: magpie's first, or its provider's (a start on a
			// route of the user's under magpie's key is not viaGateway)
			on = dshRoute
			for _, k := range slices.Sorted(maps.Keys(routes)) {
				if routes[on] == nil && dshRouteLists(routes[k], ref) {
					on = k
				}
			}
		}
		if viaGateway && !dshRouteLists(routes[on], ref) {
			// a route out of date is written again — Apply again, or picking
			// a model of magpie's in dsh, does it; one naming a model magpie
			// no longer gives dsh is not, so that one asks for another model
			// rather than for a click that cannot help
			if dshServes(dir, ref) {
				return noticeDshUnlisted.say("model", magpieID+"/"+ref, "file", f)
			}
			return noticeDshUngiven.say("model", magpieID+"/"+ref)
		}
	}
	env := filepath.Join(dir, ".env")
	if off := wiringOff("DeepSeek Harness", env, func(k string) (string, bool) { return edit.GetEnvFile(env, k) },
		dshKeyRef, dshKeyAt(dir, gw)); off != "" {
		return off
	}
	creds := filepath.Join(dir, ".credentials.yaml")
	if v, ok := edit.GetYAML(creds, "refs."+dshKeyRef); ok && v != dshKeyAt(dir, gw) && !gatewayTakes(v) {
		if onAnotherMachine(gw) {
			return noticeDshOwnKey.say("file", creds, "key", dshKeyRef)
		}
		return noticeDshRefusedKey.say("file", creds, "key", dshKeyRef)
	} else if !ok && dshCredsOurs(creds) {
		// the desktop app doesn't read .env (#969)
		return noticeDshNoKey.say("file", creds, "key", dshKeyRef, "route", dshRoute)
	}
	return ""
}

// dshCheckStripped says what a route dsh's own save stripped still stands on:
// quiet where a round of the serving loop can write it back, said only where
// nothing can (no catalog to write it from — the key check still runs, since
// a route written without its key would fail the turn all the same).
func dshCheckStripped(dir, gw string) string {
	if len(sharedModels(dshListFor(dir))) == 0 {
		return noticeDshStripped.say("file", dshHomePatch(dir))
	}
	env := filepath.Join(dir, ".env")
	if off := wiringOff("DeepSeek Harness", env, func(k string) (string, bool) { return edit.GetEnvFile(env, k) },
		dshKeyRef, dshKeyAt(dir, gw)); off != "" {
		return off
	}
	return ""
}

// yamlScalar reads a plain or quoted YAML scalar.
func yamlScalar(v string) string {
	if i := strings.Index(v, " #"); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}
	if strings.HasPrefix(v, `"`) {
		var s string
		if json.Unmarshal([]byte(v), &s) == nil {
			return s
		}
	}
	return strings.Trim(v, `'"`)
}

func dshStashKey(path, id string) string { return "dsh:" + path + ":" + id }

// dshWrites serializes magpie's own writers of dsh's patch lists: the sync a
// catalog change asks for, a model picked here, and the round magpie does
// while it serves the gateway. Two of them reading one file and then writing
// it would leave whichever read first as its content.
var dshWrites sync.Mutex

// dshSet writes v as the model new sessions start on: a catalog model
// through the gateway, one of dsh's own models directly, or "" for dsh's own
// default. Every profile gets it; config.yaml only where there are none.
func dshSet(at place, dir, v, gw, lead string) error {
	dshWrites.Lock()
	defer dshWrites.Unlock()
	return dshSetLocked(at, dir, v, gw, lead, nil)
}

// dshBack takes magpie out of dsh, as dshSet of "" does, and where that
// leaves dsh no start of its own, puts it on v at effort, the model it was
// on before Connect: each list in one write.
func dshBack(at place, dir, v, effort, gw, lead string) error {
	dshWrites.Lock()
	defer dshWrites.Unlock()
	f := dshLead(dir, lead)
	if f == "" {
		return dshSetLocked(at, dir, "", gw, lead, nil) // Disconnect sees what is left
	}
	left, look := "", errors.New("only a look")
	if err := at.once(func(at place, _ []string) error {
		_, items, err := dshRead(f)
		if err != nil {
			return err
		}
		if items, err = dshPutModel(at, f, items, "", true, nil, gw); err != nil {
			return err
		}
		left = dshStart(dir, items)
		return look // nothing is written, and the stash is as it was
	}, f); err != look {
		return err
	}
	if left != "" {
		return dshSetLocked(at, dir, "", gw, lead, nil)
	}
	return dshSetLocked(at, dir, v, gw, lead, &effort)
}

// dshSetLocked is dshSet with dshWrites held. With back, magpie goes out of
// each list in the write that puts v there, one of dsh's own models, at the
// effort back says (dshBack).
func dshSetLocked(at place, dir, v, gw, lead string, back *string) error {
	ref, viaGateway := strings.CutPrefix(v, magpieID+"/")
	if viaGateway && !isMagpie(ref) {
		return fmt.Errorf("unknown model %q", v)
	}
	legacy := filepath.Join(dir, "config.yaml")
	models := dshModelsAt(dir)
	files := dshProfiles(dir)
	if len(files) == 0 {
		return dshSetFile(at, legacy, v, false, models, gw)
	}
	// one that can't be read stops it before anything is written
	for _, f := range files {
		if _, _, err := dshRead(f); err != nil {
			return err
		}
	}
	if viaGateway {
		// the key before the lists that name it: dsh reads those live, and a
		// session on a route it has no key for fails
		if err := dshPutKey(at, dir, gw, true); err != nil {
			return err
		}
	} else {
		files = dshLeadLast(dir, lead)
	}
	for _, f := range files {
		if err := dshChange(at, f, func(at place, items []dshItem) (_ []dshItem, _ bool, err error) {
			if back != nil {
				if items, err = dshPutModel(at, f, items, "", true, models, gw); err != nil {
					return nil, false, err
				}
			}
			if items, err = dshPutModel(at, f, items, v, true, models, gw); err != nil {
				return nil, false, err
			}
			if back != nil && contains(dshEfforts, *back) {
				items[dshFindStartConfig(items)].lines = dshDefaultLines("deepseek-official", v, *back)
				dshEffortWrote(at, f, *back)
			}
			return items, true, nil
		}); err != nil {
			return err
		}
	}
	if err := dshMirrorHome(at, dir, models, gw, true); err != nil {
		return err
	}
	// a model picked in dsh 0.1.x is saved in its settings and goes over
	// the patch list; picking one here takes over from it
	if err := dshSettingsAgain(at, dir, models, gw, v != ""); err != nil {
		return err
	}
	// what an older dsh was given is no use now
	if _, err := os.Stat(legacy); err == nil {
		if err := dshSetFile(at, legacy, "", false, models, gw); err != nil {
			return err
		}
	}
	if !viaGateway {
		return dshEnv(at, dir, gw, false, true)
	}
	return at.once(func(_ place, files []string) error {
		return dshEnvDrop(files[0], dshOldKeyRef)
	}, filepath.Join(dir, ".env"))
}

// dshUnstart takes the start off magpie's route, in every profile and the
// home layer, where its model is one magpie no longer gives dsh (Reseat,
// with no other provider serving it): the user's start from before magpie
// wrote its own back, else none, which is dsh's own default, and magpie's
// web search entry, which asked that model, out. magpie's route stays, for the models dsh still lists through it; the catalog
// sync takes the gone one out of it. Setting dsh's own default (dshSet
// with "") takes the route out too, and one provider removed took every
// model of magpie's out of dsh's list (Howard on Discord). A dsh before
// profiles, with one model and no list, is set to its own default.
func dshUnstart(at place, dir, gw string) error {
	dshWrites.Lock()
	defer dshWrites.Unlock()
	files := dshProfiles(dir)
	if len(files) == 0 {
		return dshSetLocked(at, dir, "", gw, "", nil)
	}
	names := dshNamesIn(dir)
	for _, f := range files {
		if err := dshChange(at, f, func(at place, items []dshItem) ([]dshItem, bool, error) {
			i := dshFindStartConfig(items)
			if i < 0 || !dshOurs(items[i], names) {
				return nil, false, nil
			}
			if old := at.unstash(dshStashKey(f, "agent-default-model")); old != "" {
				items[i] = dshItem{id: "agent-default-model", lines: strings.Split(old, "\n")}
			} else {
				items = append(items[:i], items[i+1:]...)
			}
			// its web search asked the start's model, as with dsh's own
			// model picked here (dshPutModel)
			return dshPutSearch(at, items, f, "", gw), true, nil
		}); err != nil {
			return err
		}
	}
	if err := dshMirrorHome(at, dir, dshModelsAt(dir), gw, true); err != nil {
		return err
	}
	// dsh 0.1.x's pick, read over every profile's start
	settings := filepath.Join(dir, "settings.yaml")
	if sel := edit.GetYAMLMap(settings, "agent-default-model"); sel != nil && names.ours(sel["provider"]) {
		return edit.DelYAML(settings, "agent-default-model")
	}
	return nil
}

// dshKeepPick hands the start in f, a profile's patch list of items, back to
// the user where dsh saved their own pick into magpie's agent-default-model
// entry. Since 0.2 dsh no longer keeps a pick in ~/.dsh/settings.yaml: its
// /model (and the one-time import that renames settings.yaml to
// settings.yaml.imported) writes the config of the profile's last
// agent-default-model entry, which is magpie's, mark and all (#1392). A start
// there off magpie's route is the user's then, and Disconnect leaves it as it
// is, as it left a pick in settings.yaml before; what magpie stashed from
// before it wrote the entry is older than that pick. One still on the old
// wiring names DeepSeek's row for magpie's models and stays magpie's.
func dshKeepPick(at place, f string, items []dshItem) []dshItem {
	if dshOldWiring(items) {
		return items
	}
	i := dshFindStartConfig(items)
	if i < 0 || !items[i].magpie {
		return items
	}
	// a start on a route of the user's under magpie's key is theirs too
	if p := dshConfig(items[i])["provider"]; p == "" || dshNamesIn(dirOf(f)).ours(p) || dshConfig(items[i])["model"] == "" {
		return items
	}
	lines := append([]string{}, items[i].lines...)
	lines[0] = strings.TrimRight(strings.Replace(lines[0], dshMark, "", 1), " ")
	items[i] = dshItem{id: items[i].id, lines: lines}
	at.forget(dshStashKey(f, "agent-default-model"))
	return items
}

// dshEnv puts the key for the gateway in $DSH_HOME/.env and dsh's own key
// store, or with on false takes it out; the name magpie's llm-deepseek entry
// used goes either way.
func dshEnv(at place, dir, gw string, on, take bool) error {
	if err := dshCreds(at, dir, gw, on, take); err != nil {
		return err
	}
	return at.once(func(_ place, files []string) error {
		if !on {
			return dshEnvDrop(files[0], dshKeyRef, dshOldKeyRef)
		}
		if err := dshEnvPut(files[0], dir, gw); err != nil {
			return err
		}
		return dshEnvDrop(files[0], dshOldKeyRef)
	}, filepath.Join(dir, ".env"))
}

// dshPutKey is dshEnv putting the key in before the lists that name it are
// written. The name magpie's llm-deepseek entry used stays until they are
// (dshEnvDrop, after): a list not moved yet asks for it.
func dshPutKey(at place, dir, gw string, take bool) error {
	if err := dshCreds(at, dir, gw, true, take); err != nil {
		return err
	}
	return at.once(func(_ place, files []string) error {
		return dshEnvPut(files[0], dir, gw)
	}, filepath.Join(dir, ".env"))
}

// dshEnvPut puts the key for the gateway in env, the .env of the dsh home
// dir, where it has another or none.
func dshEnvPut(env, dir, gw string) error {
	if v, ok := edit.GetEnvFile(env, dshKeyRef); ok && v == dshKeyAt(dir, gw) {
		return nil
	}
	return edit.SetEnvFile(env, edit.KV{Path: dshKeyRef, Value: dshKeyAt(dir, gw)})
}

// dshEnvDrop takes keys out of env, a .env of dsh's: the old name only as
// magpie left it.
func dshEnvDrop(env string, keys ...string) error {
	for _, k := range keys {
		if v, ok := edit.GetEnvFile(env, k); ok && (k == dshKeyRef || ourKey(v)) {
			if err := edit.DelEnvFile(env, k); err != nil {
				return err
			}
		}
	}
	return nil
}

// dshKeyAt names an app running its own dsh so its requests and usage
// belong to that app even when its User-Agent names DeepSeek Harness
func dshKeyAt(dir, gw string) string {
	if id := dshListFor(dir); genBase(id) != "dsh" {
		return agentKeyAt(id, gw)
	}
	return keyAt(gw)
}

// dshCreds puts the key for the gateway in dsh's own key store,
// $DSH_HOME/.credentials.yaml (refs), or with on false takes magpie's out.
// Only the product CLI loads the .env files into what dsh resolves keys
// from: the desktop app reads this store and its own environment, and with
// the key in .env alone its sessions failed with "no credential for provider
// route magpie" (#969). The store wins over .env, so a key of the user's
// there is left as it is by the sync and the serving round (the check says
// so). take is a model picked, or Apply again: that replaces a key there
// this gateway refuses, which only fails every turn through magpie, and
// stashes it for Disconnect to put back (#1419, DannyJRu: Reconnect said
// done and the row stayed red). A key the gateway takes stays, and so does
// any key for a gateway on another machine, which only that one can judge.
// dsh refuses a store any other user can read, so a new one is made
// owner-only; one in a layout other than version 1 is dsh's to move and
// isn't touched.
func dshCreds(at place, dir, gw string, on, take bool) error {
	creds := filepath.Join(dir, ".credentials.yaml")
	ours := false
	if err := at.once(func(at place, files []string) error {
		file := files[0]
		if _, err := edit.Read(file); err != nil {
			return err
		}
		if ours = dshCredsOurs(file); !ours {
			return nil
		}
		if on {
			return dshCredsPut(at, file, dir, gw, take)
		}
		for _, k := range []string{dshKeyRef, dshOldKeyRef} {
			if v, ok := edit.GetYAML(file, "refs."+k); ok && (ourKey(v) || v == dshKeyAt(dir, gw)) {
				if err := edit.DelYAML(file, "refs."+k); err != nil {
					return err
				}
			}
		}
		if v := at.unstash(dshStashKey(creds, dshKeyRef)); v != "" {
			if _, ok := edit.GetYAML(file, "refs."+dshKeyRef); !ok {
				return edit.SetYAML(file, edit.KV{Path: "refs." + dshKeyRef, Value: v})
			}
		}
		return nil
	}, creds); err != nil || !on || !ours {
		return err
	}
	// one there already, the user's or an older magpie's, may be readable
	// by others: dsh refuses it then
	return at.ownerOnly(creds)
}

// dshCredsPut is dshCreds putting the key in creds, the text of the key
// store of the dsh home dir.
func dshCredsPut(at place, creds, dir, gw string, take bool) error {
	v, ok := edit.GetYAML(creds, "refs."+dshKeyRef)
	if ok && v == dshKeyAt(dir, gw) {
		return nil
	}
	if ok && !ourKey(v) {
		if !take || gatewayTakes(v) || onAnotherMachine(gw) {
			return nil
		}
		at.stash(map[string]string{dshStashKey(at.real(creds), dshKeyRef): v})
	}
	raw, err := edit.Read(creds)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		edit.Private(creds)
		if err := edit.WriteAtomic(creds, []byte("version: 1\n")); err != nil {
			return err
		}
	}
	return edit.SetYAML(creds, edit.KV{Path: "refs." + dshKeyRef, Value: dshKeyAt(dir, gw)})
}

// dshCredsOurs says whether magpie may write dsh's key store: there is none
// yet, or it is in the version 1 layout.
func dshCredsOurs(creds string) bool {
	raw, err := edit.Read(creds)
	if err != nil {
		return false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return true // none there, or an empty one
	}
	v, ok := edit.GetYAML(creds, "version")
	return ok && v == "1"
}

// dshSettings is $DSH_HOME/settings.yaml: since dsh 0.2 the CLI and the
// desktop app import it into the active profile once and rename it, but
// deepseek-acp (dsh in an editor over ACP: Zed, CodeG) reads it and nothing
// else. Its llm-pi-ai section is the routes deepseek-acp has, and only a
// settings.yaml that names llm-pi-ai loads the plugin there at all
// (composition/pi-ai.js, settingsMentionsPiAi), so with magpie's route in
// the profiles alone an editor listed DeepSeek's own models (liby233).
func dshSettings(dir string) string { return filepath.Join(dir, "settings.yaml") }

// dshSettingsRoute puts magpie's routes for models under llm-pi-ai's
// providers in settings.yaml, or with on false takes them out, as
// dshPutProviders does in a patch list: the user's routes and every other
// section stay. A settings.yaml there isn't made for a route off, nor for
// an empty catalog; one magpie can't read is left as it is. dsh 0.2 eats
// the file at each start (it renames it to settings.yaml.imported, over the
// one before), so it is written again whenever magpie syncs; an import of
// the user's own before magpie's first is kept aside once, as
// settings.yaml.imported.kept. path is that settings.yaml, or its text while
// a change is made (dshSettingsAgain).
func dshSettingsRoute(path, dir string, on bool, models []catalog.Model, gw string) error {
	if on && len(models) == 0 {
		return nil
	}
	raw, err := edit.Read(path)
	if err != nil {
		return err
	}
	// keyed as in the profiles: dsh imports this file into one
	names := dshNamesIn(dir)
	if len(bytes.TrimSpace(raw)) == 0 {
		if !on {
			return nil
		}
		providers := &yaml.Node{Kind: yaml.MappingNode}
		if err := dshPutProviders(providers, true, models, gw, names); err != nil {
			return err
		}
		dshProfilesCompat(dir, providers)
		dshProfilesEfforts(dir, providers, gw)
		if err := dshKeepImported(dir); err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		edit.Private(path) // dsh keeps its settings owner-only too
		return edit.SetYAML(path, edit.KV{Path: dshPiRow + ".providers", Value: providers})
	}
	var doc yaml.Node
	if yaml.Unmarshal(raw, &doc) != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	pi := yamlKey(doc.Content[0], dshPiRow)
	if pi == nil || pi.Kind == yaml.ScalarNode && pi.ShortTag() == "!!null" {
		if !on {
			return nil
		}
		providers := &yaml.Node{Kind: yaml.MappingNode}
		if err := dshPutProviders(providers, true, models, gw, names); err != nil {
			return err
		}
		dshProfilesCompat(dir, providers)
		dshProfilesEfforts(dir, providers, gw)
		return edit.SetYAML(path, edit.KV{Path: dshPiRow + ".providers", Value: providers})
	}
	if pi.Kind != yaml.MappingNode {
		return nil // not a section dsh reads: the user's to mend
	}
	return edit.EditYAMLNode(path, dshPiRow, func(n *yaml.Node) (bool, bool) {
		if n == nil || n.Kind != yaml.MappingNode {
			return false, false
		}
		was := yamlCopy(n)
		providers := yamlMapping(n, "providers")
		if err := dshPutProviders(providers, on, models, gw, names); err != nil {
			return false, false
		}
		dshProfilesCompat(dir, providers)
		dshProfilesEfforts(dir, providers, gw)
		if !on && len(providers.Content) == 0 {
			yamlDelKey(n, "providers")
		}
		if yamlSame(was, n) {
			return false, false
		}
		// a tree that differs can still write out the same (a tag
		// spelled out or left to resolve)
		before, _ := yaml.Marshal(was)
		after, _ := yaml.Marshal(n)
		if bytes.Equal(before, after) {
			return false, false
		}
		// a section left empty by magpie's routes going goes with them
		return true, len(n.Content) == 0
	})
}

// dshProfilesCompat carries the compat switches set by hand on magpie's
// routes in the profiles' patch lists (dsh's Models page writes them there)
// into providers, settings.yaml's, as dshKeepCompat does within one file.
// dsh imports settings.yaml into the profile it starts on (dsh-settings'
// importLegacyDocument), so a settings.yaml without them took them out of
// that profile at each start of dsh: a forceAdaptiveThinking added by hand
// went on restart (#6778). The web profile's are taken first.
func dshProfilesCompat(dir string, providers *yaml.Node) {
	for _, f := range dshProfiles(dir) {
		_, items, err := dshRead(f)
		if err != nil {
			continue
		}
		i := dshConfigIndex(items, dshPiRow)
		if i < 0 {
			continue
		}
		n, err := dshNode(items[i])
		if err != nil {
			continue
		}
		from := yamlKey(yamlKey(n, "config"), "providers")
		if from == nil || from.Kind != yaml.MappingNode {
			continue
		}
		for _, k := range dshRouteKeys(from) {
			cur, route := yamlKey(from, k), yamlKey(providers, k)
			if cur != nil && cur.Kind == yaml.MappingNode && route != nil && route.Kind == yaml.MappingNode {
				dshKeepCompat(cur, route)
			}
		}
	}
}

// dshSettingsAgain gives settings.yaml magpie's routes while the profiles
// have them (the web's, first, as dshMirrorHome reads it), and takes them
// out when they don't; with unpick, the model dsh 0.1.x saved there as
// picked goes in the same write. A dsh before profiles is left as it is.
func dshSettingsAgain(at place, dir string, models []catalog.Model, gw string, unpick bool) error {
	files := dshProfiles(dir)
	if len(files) == 0 {
		return nil
	}
	_, web, err := dshRead(files[0])
	on := dshWired(web)
	route := err == nil && !(on && len(models) == 0)
	if !route && !unpick {
		return nil
	}
	return at.once(func(_ place, in []string) error {
		if route {
			if err := dshSettingsRoute(in[0], dir, on, models, gw); err != nil {
				return err
			}
		}
		if unpick && edit.GetYAMLMap(in[0], "agent-default-model") != nil {
			return edit.DelYAML(in[0], "agent-default-model")
		}
		return nil
	}, dshSettings(dir))
}

// dshKeepImported copies settings.yaml.imported, what dsh imported from the
// user's settings.yaml, to settings.yaml.imported.kept before magpie makes a
// settings.yaml of its own: dsh's next start renames that one over it. One
// that is only magpie's route, or one kept already, isn't copied.
func dshKeepImported(dir string) error {
	imported := dshSettings(dir) + ".imported"
	raw, err := os.ReadFile(imported)
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	kept := imported + ".kept"
	if _, err := os.Stat(kept); err == nil {
		return nil
	}
	if dshOnlyOurRoute(raw) {
		return nil
	}
	return steady.WriteFile(kept, raw, 0o600)
}

// dshOnlyOurRoute says raw, a settings.yaml, holds nothing but magpie's
// routes under llm-pi-ai: what dshSettingsRoute makes.
func dshOnlyOurRoute(raw []byte) bool {
	var doc map[string]any
	if yaml.Unmarshal(raw, &doc) != nil || len(doc) != 1 {
		return false
	}
	pi, ok := doc[dshPiRow].(map[string]any)
	if !ok || len(pi) != 1 {
		return false
	}
	providers, ok := pi["providers"].(map[string]any)
	if !ok || len(providers) == 0 {
		return false
	}
	for k, v := range providers {
		// a route of the user's under magpie's key is theirs (dshMagpies)
		var route yaml.Node
		if dshKindOf(k) == nil || route.Encode(v) != nil || !dshMagpies(&route) {
			return false
		}
	}
	return true
}

// ownerOnly takes the group's and others' bits off a file of dsh's: its
// key store is refused, and deepseek-acp won't start, when anyone else can
// read it ("run chmod 600"). Windows has no such bits, and dsh doesn't ask
// there. In a WSL distro the file is chmodded there: one written through
// \\wsl.localhost comes out 0644 whatever mode magpie asks for.
func (p place) ownerOnly(path string) error {
	if p.chmod != nil {
		return p.chmod(path)
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm()&0o077 == 0 {
		return nil
	}
	return os.Chmod(path, fi.Mode().Perm()&^0o077)
}

// dshSetFile writes v into one patch list; modern is the layout of dsh
// 0.1.5 on.
func dshSetFile(at place, path, v string, modern bool, models []catalog.Model, gw string) error {
	return dshChange(at, path, func(at place, items []dshItem) ([]dshItem, bool, error) {
		items, err := dshPutModel(at, path, items, v, modern, models, gw)
		return items, true, err
	})
}

// dshPutModel is dshSetFile on items, the entries of the patch list path.
func dshPutModel(at place, path string, items []dshItem, v string, modern bool, models []catalog.Model, gw string) (_ []dshItem, err error) {
	names := dshNamesIn(dirOf(path))
	ref, viaGateway := strings.CutPrefix(v, magpieID+"/")
	effort := ""
	if modern {
		effort = dshEffortOf(items)
	} else {
		effort = dshEffortIn(items)
	}
	put := func(id string, lines []string) {
		i := dshFind(items, id)
		if id == "agent-default-model" {
			i = dshFindStartConfig(items)
		}
		if i >= 0 && !dshOurs(items[i], names) {
			at.stash(map[string]string{dshStashKey(path, id): strings.Join(items[i].lines, "\n")})
		}
		it := dshItem{id: id, magpie: true, lines: lines}
		if i >= 0 {
			items[i] = it
		} else {
			items = append(items, it)
		}
	}
	drop := func(id string) {
		i := dshFind(items, id)
		if id == "agent-default-model" {
			i = dshFindStartConfig(items)
		}
		if i < 0 || !dshOurs(items[i], names) {
			return
		}
		if old := at.unstash(dshStashKey(path, id)); old != "" {
			items[i] = dshItem{id: id, lines: strings.Split(old, "\n")}
			return
		}
		items = append(items[:i], items[i+1:]...)
	}

	switch {
	case v == "":
		drop("agent-default-model")
		drop("api-gateway")
		drop("agent-loop")
		drop("llm-deepseek")
		if items, err = dshPutRoute(items, false, nil, gw, names); err != nil {
			return nil, err
		}
		if modern {
			items = dshPutSearch(at, items, path, "", gw)
		}
	case modern && viaGateway:
		drop("llm-deepseek") // magpie's before it was a provider of its own
		if items, err = dshPutRoute(items, true, models, gw, names); err != nil {
			return nil, err
		}
		route := names.with(dshProvidersIn(items)).key(dshRouteFor(ref, models))
		if route == "" {
			return nil, dshNoName(dshRouteFor(ref, models))
		}
		// a route with a level of the user's own starts on it, not on
		// magpie's effort carried over (dshRouteLevel)
		if !contains(dshLevelsAt(path, ref), effort) || dshLevelFor(path, items, route) != "" {
			effort = ""
		}
		put("agent-default-model", dshDefaultLines(route, ref, effort))
		dshEffortWrote(at, path, effort)
		items = dshPutSearch(at, items, path, dshSearchModel(ref), gw)
	case modern:
		drop("llm-deepseek")
		if items, err = dshPutRoute(items, false, nil, gw, names); err != nil {
			return nil, err
		}
		items = dshPutSearch(at, items, path, "", gw)
		if !contains(dshEfforts, effort) {
			effort = ""
		}
		put("agent-default-model", dshDefaultLines("deepseek-official", v, effort))
		dshEffortWrote(at, path, effort)
	case viaGateway:
		put("llm-deepseek", dshProviderLines(effort, models, gw))
		put("agent-loop", dshLoopLines(ref))
		put("api-gateway", dshRouteLines(ref))
	default:
		drop("api-gateway")
		drop("llm-deepseek")
		put("agent-loop", dshLoopLines(v))
	}
	return items, nil
}

// dshPutRoute puts magpie's route, with the catalog as it is now, among the
// custom providers of the llm-pi-ai entry, or with on false takes it out.
// Other routes there, the user's or ones dsh added beside magpie's, stay; an
// entry left with nothing goes.
func dshPutRoute(items []dshItem, on bool, models []catalog.Model, gw string, names dshNames) ([]dshItem, error) {
	i := dshConfigIndex(items, dshPiRow)
	if i < 0 {
		i = dshFindLast(items, dshPiRow)
	}
	if i < 0 && !on {
		return items, nil
	}
	var n *yaml.Node
	if i >= 0 {
		var err error
		if n, err = dshNode(items[i]); err != nil {
			return nil, err
		}
	} else {
		items = append(items, dshItem{id: dshPiRow, magpie: true, lines: []string{"- id: " + dshPiRow + " " + dshMark, "  name: " + yamlQuote(dshPiPlugin)}})
		i = len(items) - 1
		n, _ = dshNode(items[i])
	}
	config := yamlMapping(n, "config")
	providers := yamlMapping(config, "providers")
	names = names.with(providers)
	if err := dshPutProviders(providers, on, models, gw, names); err != nil {
		return nil, err
	}
	if on {
		items = dshStartOnItsRoute(items, models, names)
	} else {
		if len(providers.Content) == 0 {
			yamlDelKey(config, "providers")
		}
		if len(config.Content) == 0 {
			yamlDelKey(n, "config")
		}
		if yamlKey(n, "config") == nil && len(n.Content) <= 4 { // id and name alone
			return append(items[:i], items[i+1:]...), nil
		}
	}
	lines, err := dshNodeLines(n)
	if err != nil {
		return nil, err
	}
	items[i] = dshItem{id: dshPiRow, magpie: items[i].magpie, lines: lines}
	return items, nil
}

// dshPutProviders puts magpie's routes for models into providers, a
// llm-pi-ai config's providers mapping, or with on false takes them out. The
// user's own routes there stay, and so do the protocol, compat switches and
// reasoningEfforts picked for magpie's in dsh's Models page. A route of the user's under one
// of magpie's keys is never written over or taken out: magpie's goes under
// the key names gives it (dshNames.key).
func dshPutProviders(providers *yaml.Node, on bool, models []catalog.Model, gw string, names dshNames) error {
	if !on {
		for _, k := range dshRouteKeys(providers) {
			yamlDelKey(providers, k)
		}
		return nil
	}
	// each model on the route of the API it is best asked on; a route
	// left with none goes, the first stays when every one would
	byRoute := map[string][]catalog.Model{}
	for _, m := range models {
		byRoute[dshRouteOf(m)] = append(byRoute[dshRouteOf(m)], m)
	}
	// each kind under the key it goes by in this home, the user's routes
	// passed over; byRoute stays by magpie's own keys
	names = names.with(providers)
	var kinds, canon []dshKind
	for _, k := range dshRouteKinds(models) {
		at := k
		if at.key = names.key(k.key); at.key != "" {
			kinds, canon = append(kinds, at), append(canon, k)
		}
	}
	if len(kinds) == 0 {
		return nil
	}
	// magpie's routes as they are in the file, those about to go too: a
	// model moved onto another route (Provider before model names turned
	// on or off, or the route of its API left with none) keeps what the
	// user set on it there, its maxTokens and compat switches (#9102)
	var prev []*yaml.Node
	for _, k := range dshRouteKeys(providers) {
		if n := yamlKey(providers, k); n != nil && n.Kind == yaml.MappingNode {
			prev = append(prev, n)
		}
	}
	// a route of the other way of writing them goes: by provider's
	// when Provider before model names is turned off, magpie's by
	// protocol when it is turned on
	for _, k := range dshRouteKeys(providers) {
		if !slices.ContainsFunc(kinds, func(o dshKind) bool { return o.key == k }) {
			yamlDelKey(providers, k)
		}
	}
	type routeOf struct {
		key string
		cfg dshPiRoute
		cur *yaml.Node
	}
	var routes []routeOf
	for j, k := range kinds {
		ms := byRoute[canon[j].key]
		if len(ms) == 0 && (canon[j].key != dshRoute || len(models) > 0) {
			yamlDelKey(providers, k.key)
			continue
		}
		// the wire protocol the user picked for the route in dsh's
		// Models page stays, when it is one the gateway speaks
		api := ""
		if v := yamlKey(yamlKey(providers, k.key), "api"); v != nil && v.Kind == yaml.ScalarNode {
			api = v.Value
		}
		routes = append(routes, routeOf{k.key, dshKindConfig(k, ms, api, gw), yamlKey(providers, k.key)})
	}
	keys := make([]string, len(routes))
	cfgs := make([]*dshPiRoute, len(routes))
	curs := make([]*yaml.Node, len(routes))
	for i := range routes {
		keys[i], cfgs[i], curs[i] = routes[i].key, &routes[i].cfg, routes[i].cur
	}
	dshOutputsKept(cfgs, prev, gw)
	dshDefaultOutputsKept(keys, cfgs, curs, gw)
	encoded := make([]yaml.Node, len(routes))
	for i := range routes {
		if err := encoded[i].Encode(routes[i].cfg); err != nil {
			return err
		}
	}
	dshEffortsKept(encoded, curs, prev, gw)
	for i, r := range routes {
		route, cur := &encoded[i], r.cur
		// the compat switches of the route's own models first, then of
		// a model that was on another route of the same protocol
		if cur != nil && cur.Kind == yaml.MappingNode {
			dshKeepCompat(cur, route)
		}
		for _, p := range prev {
			if p != cur {
				dshKeepCompat(p, route)
			}
		}
		// what dsh's Models page added to it (a default level, headers)
		// stays; magpie's fields are put as they are now
		if cur != nil && cur.Kind == yaml.MappingNode {
			for j := 0; j+1 < len(route.Content); j += 2 {
				if k := route.Content[j].Value; k == dshIdleKey && yamlKey(cur, k) != nil {
					continue // the user's own value, or the one magpie wrote
				}
				yamlSetKey(cur, route.Content[j].Value, route.Content[j+1])
			}
		} else {
			yamlSetKey(providers, r.key, route)
		}
	}
	if canon[0].key != dshRoute {
		dshRoutesInOrder(providers, kinds)
	}
	return nil
}

// dshRouteKeys are the keys of magpie's routes in a providers mapping: a
// key of magpie's (dshKindOf) holding a route that is magpie's by what it
// holds (dshMagpies). A route the user made in dsh's Models page under one
// of those keys is theirs, not magpie's: chen on Discord had a magpie of
// their own in Docker as a provider named magpie, and magpie, which told
// its route by the key alone, wrote its list and key over it and took it
// out at Disconnect.
func dshRouteKeys(providers *yaml.Node) []string {
	if providers == nil || providers.Kind != yaml.MappingNode {
		return nil
	}
	var out []string
	for i := 0; i+1 < len(providers.Content); i += 2 {
		if k := providers.Content[i].Value; isDshRoute(k) && dshMagpies(providers.Content[i+1]) {
			out = append(out, k)
		}
	}
	return out
}

// dshMagpies reports whether a route is one magpie wrote: every route of
// magpie's names dshKeyRef as its apiKeyEnv, from its first (471956c837).
// dsh's Models page keeps the apiKeyEnv a route has when it is edited
// there, and gives one only to a route with none (deriveKeyRef of the
// key: MAGPIE_API_KEY for one the user names magpie), so the mark holds
// through dsh's own saves, which a comment in the file doesn't. A route
// naming no key and no address of its own is only a switch set on
// magpie's (its api, say, in settings.yaml), and one that is no mapping
// holds nothing to keep: both are magpie's to write.
func dshMagpies(route *yaml.Node) bool {
	if route == nil || route.Kind != yaml.MappingNode {
		return true
	}
	if v := yamlKey(route, "apiKeyEnv"); v != nil {
		return v.Kind == yaml.ScalarNode && v.Value == dshKeyRef
	}
	return yamlKey(route, "baseURL") == nil
}

// dshAltRoute starts the key magpie's route goes under in a dsh home where
// a route of the user's holds magpie's own key: magpie-gateway for magpie,
// magpie-gateway-responses for magpie-responses, magpie-gateway-by-<p> for
// magpie-by-<p> (dshAltKey). The user's route stays as they made it, and
// dsh lists both.
const dshAltRoute = dshRoute + "-gateway"

// dshAltKey is the key magpie's route of key goes under when the user's
// holds key.
func dshAltKey(key string) string { return dshAltRoute + strings.TrimPrefix(key, dshRoute) }

// dshCanon is the key of magpie's a route's key stands for: key itself,
// or for one under dshAltKey, the key it was moved from.
func dshCanon(key string) string {
	if rest, ok := strings.CutPrefix(key, dshAltRoute); ok && (rest == "" || strings.HasPrefix(rest, "-")) {
		return dshRoute + rest
	}
	return key
}

// dshNames is how magpie's routes are keyed in one dsh home: decided for
// the home as a whole, every profile's list, the home layer and
// settings.yaml, which dsh imports into the profile it starts on (a key
// that differed between them would let that import put magpie's route
// over the user's).
type dshNames struct {
	// theirs are the keys of magpie's form a route of the user's holds
	theirs map[string]bool
	// moved are magpie's keys (dshCanon) whose route sits under
	// dshAltKey already: it stays there, where the user's sessions on it
	// find it, should the user's route go
	moved map[string]bool
}

// dshNamesIn reads the names of the dsh home dir, as its files are now.
func dshNamesIn(dir string) dshNames {
	var n dshNames
	for _, f := range append(dshProfiles(dir), dshHomePatch(dir)) {
		_, items, err := dshLook(f)
		if err != nil {
			continue
		}
		for _, it := range items {
			if it.id != dshPiRow {
				continue
			}
			if node, err := dshNodeShared(it); err == nil {
				n.add(yamlKey(yamlKey(node, "config"), "providers"))
			}
		}
	}
	providers, _ := filememo.Read("dsh settings routes", dshSettings(dir), func(b []byte) (*yaml.Node, error) {
		var doc yaml.Node
		if yaml.Unmarshal(edit.TrimBOM(b), &doc) != nil || len(doc.Content) == 0 {
			return nil, nil
		}
		return yamlKey(yamlKey(doc.Content[0], dshPiRow), "providers"), nil
	})
	n.add(providers)
	return n
}

// add takes the routes of a providers mapping into n.
func (n *dshNames) add(providers *yaml.Node) {
	if providers == nil || providers.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(providers.Content); i += 2 {
		k := providers.Content[i].Value
		switch {
		case !isDshRoute(k):
		case !dshMagpies(providers.Content[i+1]):
			if n.theirs == nil {
				n.theirs = map[string]bool{}
			}
			n.theirs[k] = true
		case dshCanon(k) != k:
			if n.moved == nil {
				n.moved = map[string]bool{}
			}
			n.moved[dshCanon(k)] = true
		}
	}
}

// with is n with the routes of providers, the mapping about to be
// written, taken in too: whatever n was read from, a route of the user's
// in the mapping written is never written over.
func (n dshNames) with(providers *yaml.Node) dshNames {
	out := dshNames{theirs: maps.Clone(n.theirs), moved: maps.Clone(n.moved)}
	out.add(providers)
	return out
}

// key is the key magpie's route of key c (dshRouteOf's) goes under: c,
// or dshAltKey(c) where a route of the user's holds c or magpie's sits
// there already; "" where the user's hold both.
func (n dshNames) key(c string) string {
	a := dshAltKey(c)
	switch {
	case !n.theirs[c] && !n.moved[c]:
		return c
	case !n.theirs[a]:
		return a
	case !n.theirs[c]:
		return c
	}
	return ""
}

// ours reports whether a start naming route key goes by magpie's route:
// a key of magpie's no route of the user's holds.
func (n dshNames) ours(key string) bool { return isDshRoute(key) && !n.theirs[key] }

// dshNoName is the error for a route of magpie's both of whose keys the
// user's routes hold.
func dshNoName(c string) error {
	return fmt.Errorf("DeepSeek Harness has providers of its own named %s and %s: magpie writes its route under one of them, and won't over either; rename one in dsh's Models page", c, dshAltKey(c))
}

// dshRoutesInOrder puts magpie's routes of a providers mapping in the
// order of kinds, where the first of them stands: dsh lists the routes
// past its own in the order its config has them, and a provider's route
// added since would otherwise go last.
func dshRoutesInOrder(providers *yaml.Node, kinds []dshKind) {
	if providers == nil || providers.Kind != yaml.MappingNode {
		return
	}
	rank := map[string]int{}
	for i, k := range kinds {
		rank[k.key] = i
	}
	type pair struct{ k, v *yaml.Node }
	var ours []pair
	at := -1
	var rest []*yaml.Node
	for i := 0; i+1 < len(providers.Content); i += 2 {
		k, v := providers.Content[i], providers.Content[i+1]
		if _, ok := rank[k.Value]; ok {
			if at < 0 {
				at = len(rest)
			}
			ours = append(ours, pair{k, v})
			continue
		}
		rest = append(rest, k, v)
	}
	if at < 0 {
		return
	}
	slices.SortStableFunc(ours, func(a, b pair) int { return rank[a.k.Value] - rank[b.k.Value] })
	out := make([]*yaml.Node, 0, len(providers.Content))
	out = append(out, rest[:at]...)
	for _, p := range ours {
		out = append(out, p.k, p.v)
	}
	out = append(out, rest[at:]...)
	providers.Content = out
}

// dshKeepCompat carries the compat switches set by hand in dsh's Models page
// (maxTokensField, say) from route cur, as it is in the file, into route,
// as magpie writes it now (#2504, h4rk8s): a model that works only with
// them would fail again after each sync. They stay on the same model of a
// route still on the same protocol, or of another of magpie's routes on
// that protocol it moved from (dshPutProviders: Provider before model
// names turned on or off, #9102); a new model, or one whose protocol
// changed, starts without them. A switch magpie sets itself
// is put as magpie has it now, unless it stands false in the file: magpie
// writes its switches only as true (omitempty), so a false there is the
// user's, and it stays (forceAdaptiveThinking turned off by hand on a model
// magpie came to tell to think adaptively, #6778).
func dshKeepCompat(cur, route *yaml.Node) {
	api := yamlKey(cur, "api")
	if api == nil || yamlKey(route, "api") == nil || api.Value != yamlKey(route, "api").Value {
		return
	}
	old := map[string]*yaml.Node{}
	if ms := yamlKey(cur, "models"); ms != nil && ms.Kind == yaml.SequenceNode {
		for _, m := range ms.Content {
			c := yamlKey(m, "compat")
			if id := yamlKey(m, "id"); id != nil && c != nil && c.Kind == yaml.MappingNode {
				old[id.Value] = c
			}
		}
	}
	ms := yamlKey(route, "models")
	if ms == nil || ms.Kind != yaml.SequenceNode {
		return
	}
	for _, m := range ms.Content {
		id := yamlKey(m, "id")
		if id == nil || old[id.Value] == nil {
			continue
		}
		c := yamlMapping(m, "compat")
		for j := 0; j+1 < len(old[id.Value].Content); j += 2 {
			k, v := old[id.Value].Content[j].Value, old[id.Value].Content[j+1]
			if yamlKey(c, k) == nil || v.Kind == yaml.ScalarNode && v.ShortTag() == "!!bool" && v.Value == "false" {
				yamlSetKey(c, k, v)
			}
		}
	}
}

// dshOutputsKept keeps a maxTokens the user typed into one of magpie's
// models on routes curs, in dsh's Models page or by hand, in rs, the
// routes as magpie writes them (outputsKept). curs are every route of
// magpie's in the file now, those going too, so a model that moves to
// another route keeps it (#9102). One record serves every route and every file dsh keeps
// them in: what magpie wanted for a model is the same in each. Every
// route goes in one call: a call a route wrote the record with only its
// own models, so each sync wrote stash.json once a route, each dropping
// what the routes before had recorded (and every cache built on the files
// read with it), and a maxTokens typed into a model of any route but the
// last had no record to stay by, and was written over.
//
// A model magpie lists with no maxTokens (dshRouteMaxTokens) is in want as
// 0: a value magpie wrote for it before goes, one the user typed stays.
//
// The record is the stash's "dsh:routes", one for every dsh folder; the
// routes written for another computer (Generate, its gateway a
// magpie-gen- address) keep theirs in the generation's memory, as every
// other agent's file under the generation's folder does, never in this
// computer's stash.
func dshOutputsKept(rs []*dshPiRoute, curs []*yaml.Node, gw string) {
	want := map[string]int{}
	for _, r := range rs {
		for _, m := range r.Models {
			want[m.ID] = m.MaxTokens
		}
	}
	if len(want) == 0 {
		return
	}
	have := map[string]int{}
	for _, cur := range curs {
		if cur == nil || cur.Kind != yaml.MappingNode {
			continue
		}
		if ms := yamlKey(cur, "models"); ms != nil && ms.Kind == yaml.SequenceNode {
			for _, m := range ms.Content {
				id, mt := yamlKey(m, "id"), yamlKey(m, "maxTokens")
				if id != nil && mt != nil {
					n, _ := strconv.Atoi(mt.Value)
					have[id.Value] = n
				}
			}
		}
	}
	path := "dsh:routes"
	if isGenKey(gw) {
		path += "@" + gw
	}
	kept := outputsKept(path, want, have)
	for _, r := range rs {
		for i := range r.Models {
			if n := kept[r.Models[i].ID]; n > 0 {
				r.Models[i].MaxTokens = n
			}
		}
	}
}

// dshDefaultOutputsKept keeps a defaultMaxTokens the user typed on one of
// magpie's dsh routes, while upgrading values magpie itself wrote (including
// the fixed 32768 written before #10288, seeded via outputsKeptSeed) when a
// route's largest omitted model changes.
func dshDefaultOutputsKept(keys []string, rs []*dshPiRoute, curs []*yaml.Node, gw string) {
	want := make(map[string]int, len(rs))
	have := make(map[string]int, len(rs))
	for i, r := range rs {
		want[keys[i]] = r.DefaultMaxTokens
		if cur := curs[i]; cur != nil && cur.Kind == yaml.MappingNode {
			if v := yamlKey(cur, dshDefaultOutputKey); v != nil {
				n, _ := strconv.Atoi(v.Value)
				have[keys[i]] = n
			}
		}
	}
	if len(want) == 0 {
		return
	}
	path := "dsh:defaults"
	if isGenKey(gw) {
		path += "@" + gw
	}
	kept := outputsKeptSeed(path, want, have, dshDefaultOutput)
	for i, r := range rs {
		if n := kept[keys[i]]; n > 0 {
			r.DefaultMaxTokens = n
		}
	}
}

// dshPiRoute is magpie's route as llm-pi-ai takes a custom provider (the
// shape dsh's Models page writes): one of the gateway's APIs (dshAPI), the
// key a credential named here, the catalog as its models.
type dshPiRoute struct {
	DisplayName string       `yaml:"displayName"`
	APIKeyEnv   string       `yaml:"apiKeyEnv"`
	API         string       `yaml:"api"`
	BaseURL     string       `yaml:"baseURL"`
	Models      []dshPiModel `yaml:"models"`
	// StreamIdleTimeoutMs is dshIdleWait.
	StreamIdleTimeoutMs int `yaml:"streamIdleTimeoutMs,omitempty"`
	// DefaultMaxTokens is dshDefaultOutput.
	DefaultMaxTokens int `yaml:"defaultMaxTokens,omitempty"`
}

// dshIdleWait is how long llm-pi-ai waits on magpie's route for the next
// event of a reply before it gives the turn up, in ms: the gateway's own
// wait for a reply's headers (upstreamHeaderWait, 10 minutes). llm-pi-ai's
// own is 5 minutes (DEFAULT_STREAM_IDLE_TIMEOUT_MS, 0.1.5 to 0.2.2), and
// it counts pi-ai's events only: the ": keepalive" comments the gateway
// sends while a request waits in a provider's queue (keepQueued) or on a
// slow first byte (keepQuiet) aren't events, and pi-ai has none before the
// reply's headers. So a turn queued behind dsh's own title request on a
// plugin that serves one at a time (magpie-gemini-web, maxConcurrency 1)
// was cut at 5 minutes, recorded as 499, while magpie and the plugin were
// still within their waits (tim on Discord). Codex's comment-blind limit
// is met by agentQuietMost in the gateway; dsh's is a setting of the
// route. A value already on the route (one set in dsh, or by hand) stays.
const dshIdleWait = 600000

// dshIdleKey is the route's field dshIdleWait goes in.
const dshIdleKey = "streamIdleTimeoutMs"

// dshPiModel is one model of the route. Without contextWindow dsh takes it
// for the route's defaultContextWindow (llm-pi-ai's 262144, 1000000 from
// 0.2.2), without maxTokens it asks the route's defaultMaxTokens and
// reserves none (dshRouteMaxTokens), and without input it takes it for a
// text-only one; without reasoningEfforts it offers none.
type dshPiModel struct {
	ID               string       `yaml:"id"`
	Name             string       `yaml:"name,omitempty"`
	ContextWindow    int          `yaml:"contextWindow,omitempty"`
	MaxTokens        int          `yaml:"maxTokens,omitempty"`
	Input            []string     `yaml:"input,omitempty,flow"`
	ReasoningEfforts *dshPiLevels `yaml:"reasoningEfforts,omitempty"`
	Compat           *dshPiCompat `yaml:"compat,omitempty"`
}

// dshPiCompat is a model's compat switches. On Anthropic's Messages API
// pi-ai asks a model for a thinking budget unless forceAdaptiveThinking is
// set, and a Claude that thinks only adaptively turns a budget away. Z.ai's
// GLM-5.2 and GLM-5.3, and Gemini 3 and later, are told so too: a budget
// can't ask them for xhigh or max (dshKindConfig, gateway.AsksAdaptively). On OpenAI's Responses API supportsStrictMode has pi-ai
// say strict: false on an ordinary tool: with strict left out the API
// normalizes a tool's schema as a strict-mode one, where every property is
// required, and a tool's optional parameters come back filled (#3055).
type dshPiCompat struct {
	ForceAdaptiveThinking bool `yaml:"forceAdaptiveThinking,omitempty"`
	SupportsStrictMode    bool `yaml:"supportsStrictMode,omitempty"`
}

// dshAPIs are the wire protocols of llm-pi-ai's (pi-ai's api names) a route
// of magpie's may speak, the gateway serving each: openai-completions at
// /v1/chat/completions, openai-responses at /v1/responses and
// anthropic-messages at /v1/messages. dsh's Models page offers them as
// OpenAI Chat Completions, OpenAI Responses and Anthropic Messages, set for
// a route as a whole (llm-pi-ai has no api of a model's own); the gateway
// takes every model on each.
var dshAPIs = []string{"openai-completions", "openai-responses", "anthropic-messages"}

// dshGeminiAPI is llm-pi-ai's name for Google's Generative Language API
// (generateContent), which the gateway serves at /v1beta. Only a dsh from
// dshGeminiSince on knows it, and it is dsh's alone: Pi's and omp's
// protocol pickers (piProtocols) stay on dshAPIs.
const dshGeminiAPI = "google-generative-ai"

// dshGeminiSince is the first dsh whose llm-pi-ai serves dshGeminiAPI
// (PROTOCOLS in @deepseek-ai/dsh-llm-pi-ai 0.2.2-rc.2; 0.2.1-rc.2,
// 0.2.1-rc.5 and 0.2.2-rc.1 lack it). An older one refuses a route naming
// it while its config is read (llm-pi-ai's schema takes an api of its own
// list alone), so a home only such a dsh reads keeps its Gemini models
// on the Chat route.
const dshGeminiSince = "0.2.2-rc.2"

// dshKind is one of magpie's routes in llm-pi-ai: its key among the
// providers (what agent-default-model and a session name it by), the wire
// protocol it is written with, and the name dsh's model list groups it
// under.
type dshKind struct {
	key, api, name string
}

// dshKinds are magpie's routes, one per protocol a model is best asked on
// (Discord, 01huadalang: 可以按不同协议分成组来注入，例如 chat 一个组，response
// 一个组). llm-pi-ai sets the api for a route as a whole, so one route had
// every model on Chat Completions, and the gateway translated each turn of
// a GPT served on Responses or a Claude served on Messages from Chat: its
// sealed reasoning (Responses' encrypted_content, Messages' signed
// thinking) never went back to it between tool calls. A model goes on the
// route of the API its provider serves it on natively (catalog.Model.APIs,
// as Pi's, omp's and droid's are asked), and every other one — a group, a
// Chat provider's, a sign-in served through its agent's own API — on
// magpie's first route, which keeps its key.
var dshKinds = []dshKind{
	{dshRoute, "openai-completions", "Magpie"},
	{dshRoute + "-responses", "openai-responses", "Magpie · Responses"},
	{dshRoute + "-anthropic", "anthropic-messages", "Magpie · Anthropic"},
	// Discord (01huadalang): dsh 支持 gemini 协议了 — a Gemini served on
	// Google's API, asked on it with its thought signatures kept, for a
	// dsh that knows it (dshAsked)
	{dshRoute + "-gemini", dshGeminiAPI, "Magpie · Gemini"},
}

// isDshRoute reports whether a provider route dsh names is one of magpie's.
func isDshRoute(key string) bool {
	return dshKindOf(key) != nil
}

// dshKindOf is magpie's route of this key, nil for a route of anyone else's.
// A route of one provider's (dshByPrefix) is the kind of its protocol, by
// its own key.
func dshKindOf(key string) *dshKind {
	if c := dshCanon(key); c != key {
		k := dshKindOf(c)
		if k == nil {
			return nil
		}
		at := *k
		at.key = key
		return &at
	}
	for i := range dshKinds {
		if dshKinds[i].key == key {
			return &dshKinds[i]
		}
	}
	rest, ok := strings.CutPrefix(key, dshByPrefix)
	if !ok || rest == "" {
		return nil
	}
	k := dshKinds[0]
	for _, p := range dshKinds[1:] {
		if strings.HasSuffix(rest, dshBySep+strings.TrimPrefix(p.key, dshRoute+"-")) {
			k = p
		}
	}
	k.key = key
	return &k
}

// dshByPrefix starts the key of a route of one provider's: with Provider
// before model names (provider.SuffixFirst) magpie writes dsh a route per
// provider and protocol, magpie-by-<provider>[--<protocol>], since dsh's
// model picker (its desktop app's and /model) heads its models by route
// and has no other heading a model can carry (Kanade_01022 on X: dsh 什么
// 时候适配). Its displayName is the provider's name, the heading.
const (
	dshByPrefix      = dshRoute + "-by-"
	dshBySep         = "--"
	dshGroupsHeading = "Routing groups"
	dshGroupsKey     = "routing-groups"
)

// dshRouteOf is the route of magpie's a model goes on: the one for the API
// its provider serves it on natively, the first otherwise; in a list that
// heads its models by provider (catalog.Model.Heading), that provider's
// route for the API.
func dshRouteOf(m catalog.Model) string {
	k := dshRoute
	switch {
	case slices.Contains(m.APIs, string(provider.Gemini)):
		k = dshKinds[3].key
	case slices.Contains(m.APIs, string(provider.Responses)):
		k = dshKinds[1].key
	case slices.Contains(m.APIs, string(provider.Anthropic)):
		k = dshKinds[2].key
	}
	if m.Heading == "" {
		return k
	}
	by := dshGroupsKey
	if m.HeadingKey != "" {
		by = dshSlug(m.HeadingKey)
	}
	if p := strings.TrimPrefix(k, dshRoute); p != "" {
		by += dshBySep + strings.TrimPrefix(p, "-")
	}
	return dshByPrefix + by
}

// dshSlug is a provider's id as it goes in a route's key: lower case,
// letters and digits, single dashes between, so the protocol after "--"
// is never read into it.
func dshSlug(id string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(id) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		} else {
			dash = true
		}
	}
	return cmp.Or(b.String(), "provider")
}

// dshRouteKinds are the routes models go on, in the order dsh is to list
// them: magpie's four by protocol, or, in a list headed by provider, one
// per provider in the order their models come, each named by its provider
// (dshOneAPIPerHeading has put each provider's models on one protocol).
func dshRouteKinds(models []catalog.Model) []dshKind {
	if len(models) == 0 || models[0].Heading == "" {
		return dshKinds
	}
	var out []dshKind
	for _, m := range models {
		key := dshRouteOf(m)
		if slices.ContainsFunc(out, func(k dshKind) bool { return k.key == key }) {
			continue
		}
		k := *dshKindOf(key)
		k.name = m.Heading
		out = append(out, k)
	}
	return out
}

// dshOneAPIPerHeading puts every model of a heading (catalog.Model.Heading,
// in a list headed by provider) on the one API dshHeadingAPIs picks for
// it, in place, so a provider is one route of magpie's and one heading in
// dsh's picker. A route speaks one API as a whole (llm-pi-ai has no api of
// a model's own), so a provider whose models were each on the route of the
// API it is best on showed as "Relay", "Relay · Responses" and "Relay ·
// Anthropic" (Kanade_01022 on X). A model asked
// on another API than its best is relayed there where its provider serves
// it so, and translated by the gateway where the models share no API, as
// on Chat before dsh had a route per API. Every other list is left as it
// is.
func dshOneAPIPerHeading(models []catalog.Model) {
	if len(models) == 0 || models[0].Heading == "" {
		return
	}
	heads := map[string][]int{}
	for i, m := range models {
		heads[m.HeadingKey] = append(heads[m.HeadingKey], i)
	}
	ms := make([]catalog.Model, 0, len(models))
	for _, at := range heads {
		ms = ms[:0]
		for _, i := range at {
			ms = append(ms, models[i])
		}
		apis := dshHeadingAPIs(ms)
		for _, i := range at {
			models[i].APIs = apis
		}
	}
}

// dshHeadingAPIs are the APIs every model of one heading goes on in dsh
// (catalog.Model.APIs, read by dshRouteOf): of Gemini's, Responses,
// Messages and Chat, the ones every model takes as it is — best there, or
// relayed there (catalog.Model.Endpoints), or translated anyway, which
// has no say — and of those the one most of them are best on, the first
// in that order on a tie; Chat where none is taken by all, or none of
// them is best on any. So a vendor
// whose models are each relayed on every API of its stays relayed, and
// one whose models share none goes on Chat, as a routing group whose
// members share none does (dshGroupAPIs, provider.GroupAPI).
func dshHeadingAPIs(ms []catalog.Model) []string {
	order := []provider.Protocol{provider.Gemini, provider.Responses, provider.Anthropic, provider.Chat}
	path := map[provider.Protocol]string{provider.Chat: "/v1/chat/completions", provider.Responses: "/v1/responses", provider.Anthropic: "/v1/messages"}
	best := func(m catalog.Model) provider.Protocol {
		for _, pr := range order[:3] {
			if slices.Contains(m.APIs, string(pr)) {
				return pr
			}
		}
		return provider.Chat
	}
	pick, most := provider.Protocol(""), -1
	for _, pr := range order {
		n, all := 0, true
		for _, m := range ms {
			anyway := len(m.APIs) == 0 && len(m.Endpoints) == 0
			if !anyway && !slices.Contains(m.APIs, string(pr)) && !slices.Contains(m.Endpoints, path[pr]) {
				all = false
				break
			}
			if !anyway && best(m) == pr {
				n++
			}
		}
		// one no model is best on is never picked over Chat
		if all && n > most && (n > 0 || pr == provider.Chat) {
			pick, most = pr, n
		}
	}
	if pick == "" || pick == provider.Chat {
		return nil
	}
	return []string{string(pick)}
}

// dshRouteFor is the route of magpie's the catalog model id goes on.
func dshRouteFor(id string, models []catalog.Model) string {
	for _, m := range models {
		if m.ID == id {
			return dshRouteOf(m)
		}
	}
	return dshRoute
}

// dshGroupAPIs are the APIs a routing group not on Responses
// (provider.GroupAPI) goes on in dsh, and whether it is asked adaptively
// on Messages: the APIs every member's own list has (modelAPIs), so a
// group of members each best on Messages, or on Gemini's, goes on that
// route as each would alone, every member relaying it as it is (01huadalang
// on Discord: a group of Gemini CLI models went on Chat). A member every
// request to is translated anyway has no say. Messages is left out when
// the members don't all ask adaptively, or all not (gateway.AsksAdaptively,
// which the group's id doesn't answer): pi-ai asks the group one way for
// every member. A group whose members share neither has none and stays on
// Chat. Gemini's is the first where dsh speaks it, and the one after, if
// any, where it doesn't (dshAskedOne), as for a lone Gemini model.
func dshGroupAPIs(ms []provider.Member) (apis []string, adaptive bool) {
	found, split := false, false
	for _, m := range ms {
		own := modelAPIs(&m.Provider, m.Model)
		if len(own) == 0 {
			continue
		}
		asks := gateway.AsksAdaptively(m.Model)
		if !found {
			apis, adaptive, found = own, asks, true
			continue
		}
		apis = slices.DeleteFunc(apis, func(a string) bool { return !slices.Contains(own, a) })
		split = split || asks != adaptive
	}
	if split {
		apis = slices.DeleteFunc(apis, func(a string) bool { return a == string(provider.Anthropic) })
	}
	apis = slices.DeleteFunc(apis, func(a string) bool { return a != string(provider.Anthropic) && a != string(provider.Gemini) })
	if len(apis) == 0 {
		return nil, false
	}
	return apis, adaptive && slices.Contains(apis, string(provider.Anthropic))
}

// dshAPI is the wire protocol a route of magpie's speaks, given the one it
// has now and the one it is written with: the one it has when the gateway
// speaks it — a user who switched a route to OpenAI Responses in dsh's
// Models page keeps it, where each round put Chat Completions back
// (Discord, 01huadalang: 这些协议怎么改 responses，在 dsh 改了一会就会被 magpie
// 接管) — and the route's own otherwise, none or one the gateway has no
// endpoint for. Google's is kept only on the Gemini route, which is
// written only for a dsh that takes it (dshSpeaksGemini): picked for
// another route, an older dsh would refuse the whole config.
func dshAPI(cur, own string) string {
	if contains(dshAPIs, cur) || cur == own {
		return cur
	}
	return own
}

// dshBaseURL is the gateway's address for a route on api. pi-ai hands the
// base to the vendor's SDK as it is, and Anthropic's adds /v1/messages
// itself, so Anthropic's Messages API is at the gateway's root; OpenAI's
// SDK adds only /chat/completions or /responses, so those are at its /v1.
// Google's SDK is given the base with no version of its own (pi-ai sets
// apiVersion ""), and adds /models/<id>:streamGenerateContent, so Gemini's
// API is at the gateway's /v1beta, where Google's own is.
func dshBaseURL(api, gw string) string {
	switch api {
	case "anthropic-messages":
		return gw
	case dshGeminiAPI:
		return gw + "/v1beta"
	}
	return gw + "/v1"
}

// dshPiLevels maps each of dsh's thinking levels a model takes to the
// reasoning_effort sent for it; a level left out is not offered.
type dshPiLevels struct {
	Off     string `yaml:"off,omitempty"`
	Minimal string `yaml:"minimal,omitempty"`
	Low     string `yaml:"low,omitempty"`
	Medium  string `yaml:"medium,omitempty"`
	High    string `yaml:"high,omitempty"`
	XHigh   string `yaml:"xhigh,omitempty"`
	Max     string `yaml:"max,omitempty"`
}

// dshThinking are dsh's thinking levels (pi-ai's), in its order.
var dshThinking = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// dshModelLevels are the levels of dsh's a catalog model takes, each with
// the effort sent for it: the model's own name for it (modelEffort), so a
// plugin's light and extra_high are dsh's low and xhigh and are sent as
// light and extra_high, and off for its none.
func dshModelLevels(efforts []string) ([]string, *dshPiLevels) {
	var levels []string
	var out dshPiLevels
	for _, l := range dshThinking {
		w := l
		if l == "off" {
			w = "none"
		}
		e := modelEffort(efforts, w)
		if e == "" {
			continue
		}
		levels = append(levels, l)
		switch l {
		case "off":
			out.Off = e
		case "minimal":
			out.Minimal = e
		case "low":
			out.Low = e
		case "medium":
			out.Medium = e
		case "high":
			out.High = e
		case "xhigh":
			out.XHigh = e
		case "max":
			out.Max = e
		}
	}
	// dsh turns away a model offering no level but off
	if len(levels) == 0 || len(levels) == 1 && levels[0] == "off" {
		return nil, nil
	}
	return levels, &out
}

// dshGeminiLevels are dshModelLevels for a model on Gemini's API: the
// levels whose effort Google takes as a thinking level (minimal, low,
// medium or high), and off. pi-ai's Google adapter refuses any other
// before it sends ("Unsupported Google thinking level mapping",
// resolveGoogleThinkingLevel), so a Gemini's xhigh or max failed the turn
// there, where the gateway fitted it to the model on Chat; a level left out
// is not offered (pi-ai clamps a start's level to one that is). Pi's
// models.json leaves the same ones out (#3282).
func dshGeminiLevels(levels []string, l *dshPiLevels) ([]string, *dshPiLevels) {
	if l == nil {
		return nil, nil
	}
	google := func(e string) string {
		switch strings.ToLower(e) {
		case "minimal", "low", "medium", "high":
			return e
		}
		return ""
	}
	out := dshPiLevels{Off: l.Off, Minimal: google(l.Minimal), Low: google(l.Low), Medium: google(l.Medium), High: google(l.High), XHigh: google(l.XHigh), Max: google(l.Max)}
	var kept []string
	for _, lv := range levels {
		e := map[string]string{"off": out.Off, "minimal": out.Minimal, "low": out.Low, "medium": out.Medium, "high": out.High, "xhigh": out.XHigh, "max": out.Max}[lv]
		if e != "" {
			kept = append(kept, lv)
		}
	}
	// dsh turns away a model offering no level but off
	if len(kept) == 0 || len(kept) == 1 && kept[0] == "off" {
		return nil, nil
	}
	return kept, &out
}

// dshLevelsOn are dshModelLevels for a model on a route speaking api.
func dshLevelsOn(efforts []string, api string) ([]string, *dshPiLevels) {
	levels, l := dshModelLevels(efforts)
	if api == dshGeminiAPI {
		return dshGeminiLevels(levels, l)
	}
	return levels, l
}

// dshLevels are the thinking levels dsh offers for a catalog model of list
// on the route it goes on where Gemini's API is not spoken (dshAsked).
func dshLevels(list, ref string) []string {
	return dshLevelsWith(list, ref, false, "", dshStays{})
}

// dshLevelsAt are the thinking levels dsh offers for a catalog model in
// the dsh home holding path, on the route it goes on there.
func dshLevelsAt(path, ref string) []string {
	return dshLevelsWith(dshListFor(path), ref, dshSpeaksGemini(path), dshProtocolPick(path), dshStaysAt(path))
}

// dshLevelsWith is dshLevelsAt for a dsh of list that speaks Gemini's API
// or doesn't, with the protocol pick picked for it ("" for none) and the
// routes kept there.
func dshLevelsWith(list, ref string, gemini bool, pick string, kept dshStays) []string {
	for _, m := range sharedModels(list) {
		if m.ID != ref {
			continue
		}
		asked := dshAskedOne(m, gemini)
		sig := m.APIsSet
		if m.Heading != "" {
			// on its provider's one route (dshOneAPIPerHeading)
			var same []catalog.Model
			for _, o := range sharedModels(list) {
				if o.Heading != "" && o.HeadingKey == m.HeadingKey {
					same = append(same, dshAskedOne(o, gemini))
				}
			}
			asked.APIs, sig = dshHeadingAPIs(same), dshStaySig(same)
		}
		// on the route kept for it (dshOnStays)
		if r, ok := kept.of(dshStayKey(m), sig); ok && (gemini || r.API != string(provider.Gemini)) {
			asked.APIs = dshStayAPIs(r.API)
		}
		// on the route of the protocol picked (dshOnPick)
		if apis, ok := dshPickAPIs(pick); ok {
			asked.APIs = apis
		}
		levels, _ := dshLevelsOn(m.Efforts, dshKindOf(dshRouteOf(asked)).api)
		return levels
	}
	return nil
}

// dshDistros are the dsh homes in WSL distros magpie has wired, by folder,
// each with the version the distro's dsh said at its probe ("" when it
// didn't): a home there is read by that dsh, not by this machine's.
var dshDistros sync.Map

// dshAppVersion is the version of dsh the desktop apps installed here run,
// the oldest when there are several: DeepSeek Harness Desktop's own, a
// community shell's the dsh it bundles (dshBundledVersion), not the shell's
// (DSH NEXT 2.0.24-next runs dsh 0.2.2-rc.5); "" when there is none,
// "unknown" when one doesn't say. A var for tests (dshAppsVersion).
var dshAppVersion = dshAppsVersion

// dshAppsVersion is dshAppVersion as it reads this machine.
func dshAppsVersion() string {
	oldest := ""
	for i, b := range desktopApps["dsh"].builds() {
		if !b.installed() {
			continue
		}
		v := b.version()
		if i > 0 {
			v = dshBundledVersion(b)
		}
		if v == "" {
			return "unknown"
		}
		if oldest == "" || Newer(oldest, v) {
			oldest = v
		}
	}
	return oldest
}

// dshBundledVersion is the dsh a community shell's Mac bundle runs: the
// @deepseek-ai/dsh its Contents/Resources/app/package.json pins (DSH
// NEXT's mac extraResources); "" when no bundle of it says, or names a
// range. Elsewhere that manifest is inside app.asar, so it is "".
func dshBundledVersion(app desktopApp) string {
	for _, bundle := range macBundles(app) {
		if info, ok := bundleInfo(bundle); !ok || info.id != app.id {
			continue
		}
		b, err := os.ReadFile(filepath.Join(bundle, "Contents", "Resources", "app", "package.json"))
		if err != nil {
			continue
		}
		var m struct {
			Dependencies map[string]string `json:"dependencies"`
		}
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		if v := strings.TrimSpace(m.Dependencies["@deepseek-ai/dsh"]); v != "" && v[0] >= '0' && v[0] <= '9' {
			return v
		}
	}
	return ""
}

// dshSpeaksGemini says every dsh that reads the dsh home holding path
// takes a route on Gemini's API (dshGeminiSince): the distro's dsh for a
// home in WSL; this machine's CLI and desktop app, each where installed,
// for ~/.dsh. A version not known is taken as too old, and so is DS Bot's
// own dsh, whose version magpie doesn't read: a route an old dsh can't
// read fails its whole config, where a Gemini on the Chat route is only
// translated.
func dshSpeaksGemini(path string) bool {
	if path == "" || genBase(dshListFor(path)) != "dsh" {
		return false
	}
	p := filepath.Clean(path)
	var vs []string
	distro := false
	dshDistros.Range(func(k, v any) bool {
		if rel, err := filepath.Rel(k.(string), p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			vs, distro = []string{v.(string)}, true
			return false
		}
		return true
	})
	if !distro {
		vs = provider.Held("dsh versions", func() []string {
			var out []string
			for _, v := range []string{dshVersion(), dshAppVersion()} {
				if v != "" {
					out = append(out, v)
				}
			}
			return out
		})
	}
	if len(vs) == 0 {
		return false
	}
	for _, v := range vs {
		if v == "" || v == "unknown" || Newer(dshGeminiSince, v) {
			return false
		}
	}
	return true
}

// dshAskedOne is m as a dsh is given it: without Gemini's API where that
// dsh can't speak it (gemini false), so it goes on the route of the API
// the gateway translates it from, as before dsh had Gemini's.
func dshAskedOne(m catalog.Model, gemini bool) catalog.Model {
	if !gemini && slices.Contains(m.APIs, string(provider.Gemini)) {
		m.APIs = slices.DeleteFunc(slices.Clone(m.APIs), func(a string) bool { return a == string(provider.Gemini) })
	}
	return m
}

// dshAsked is models (a copy of magpie's list, written in place) as the
// dsh home holding path is given them (dshAskedOne), each on the route
// kept for it there (dshStays), on the protocol picked for it
// (dshOnPick).
func dshAsked(path string, models []catalog.Model) []catalog.Model {
	gemini := dshSpeaksGemini(path)
	lost := map[string]bool{}
	if !gemini {
		for _, m := range models {
			if slices.Contains(m.APIs, string(provider.Gemini)) {
				lost[dshStayKey(m)] = true
			}
		}
	}
	models = dshAskedAll(models, gemini)
	// each model on the route kept for it (dshOnStays) before the pick,
	// and the routes found to keep that aren't yet kept
	dshStay(path, dshOnStays(models, dshStaysAt(path), gemini, lost))
	return dshOnPick(models, dshProtocolPick(path))
}

// dshAskedAll is models (written in place) as a dsh is given them: each
// as dshAskedOne, then a provider's on one API (dshOneAPIPerHeading).
func dshAskedAll(models []catalog.Model, gemini bool) []catalog.Model {
	for i := range models {
		models[i] = dshAskedOne(models[i], gemini)
	}
	dshOneAPIPerHeading(models)
	return models
}

// dshModelsAt is the catalog magpie writes into the dsh home holding path.
func dshModelsAt(path string) []catalog.Model {
	return dshAsked(path, magpieModels(dshListFor(path)))
}

// dshMaxTokens is the maxTokens magpie lists m with. dsh takes a listed
// maxTokens as every request's output and reserves it, with 65536 of
// headroom, out of contextWindow before it decides when to compact
// (compaction-basic's resolveCompactSpec: the threshold is the smaller of
// 80% of the window and window - maxTokens - 65536). A vendor's reply limit
// near its window leaves dsh compacting at a sliver of it, or failing to
// (#2823): 500000 with 393216 compacted at 41248; 524288 with 524288, and
// 131072 with 65536, left it no budget at all. So the vendor's figure is
// held to what leaves dsh half the window to compact in (window/2 - 65536),
// or to a quarter of the window, as VS Code's and Copilot's are, where that
// is more: a window under 262144 has no half to spare. A quarter alone cut
// DeepSeek's 393216 on its 1000000 window to 250000, where dsh compacts at
// 541248 with all of it (#3298); 500000 with 393216 is held to 184464 and
// compacts at 250000. A Max output the user set stays as they set it
// (outputOr). Only the llm-deepseek entry of a dsh before 0.1.5 is
// written with it now, whose adapter reserves 256000 for a model listed
// without one; magpie's llm-pi-ai routes have dshRouteMaxTokens.
func dshMaxTokens(m catalog.Model) int {
	if m.Context <= 0 {
		return maxTokens(m)
	}
	room := max(m.Context/4, m.Context/2-dshHeadroom)
	return outputOr(m, min(maxTokens(m), max(1, room)))
}

// dshHeadroom is compaction-basic's default headroomTokens: what dsh keeps
// free beside a request's maxTokens before it compacts.
const dshHeadroom = 65536

// dshRouteMaxTokens is the maxTokens magpie lists m with on its llm-pi-ai
// routes, 0 for none. llm-pi-ai hands dsh a listed maxTokens as the
// model's defaultMaxTokens, which compaction-basic reserves, with
// dshHeadroom, out of the window: it compacts at the smaller of 80% of the
// window and window - maxTokens - 65536. A model left without one reserves
// nothing (reservedCompletionTokens: "no declared cap means no
// reservation"), so dsh compacts it where it compacts a model of its own
// catalog, and its requests ask the route's defaultMaxTokens
// (dshDefaultOutput). dshMaxTokens' half-a-window rule still had a 200K
// model compact at 84464 and a 256K one at 126464, where dsh's own route
// to the same model compacts at 134464 and 190464 (mathfournity on X:
// "会导致上下文提前压缩"; #2561's Codex at 62464).
//
// Even a limit held to leave 80% (window*0.2 - 65536) kept dsh from
// compacting later than that: a thresholdRatio the user raised in dsh
// still met window - maxTokens - 65536 first (mathfournity: 1000000 with
// 384000 compacted at 55% whatever the ratio). So a vendor limit at or
// above what dsh asks unlisted (dshDefaultOutput) is not listed: the
// model compacts where dsh's own route has it, at the user's ratio, and
// replies within dshDefaultOutput, as dsh's own models did before 0.2.2.
// A limit under it is listed, sparing the vendor a request above it,
// where dsh still compacts at half of where it would without it or later;
// where it doesn't (100000 with 32000 left dsh 2464 tokens, under what
// compaction-basic keeps of the conversation, so it failed), the request
// asks dshDefaultOutput and the gateway asks again within the limit the
// vendor's refusal names (refitOverOutput). A Max output the user set
// stays as they set it.
func dshRouteMaxTokens(m catalog.Model) int {
	out := maxTokens(m)
	switch {
	case out <= 0:
		return 0
	case m.OutputSet:
		return out
	case out >= dshDefaultOutput:
		return 0
	case m.Context <= 0:
		return out
	}
	// where dsh compacts m listed without a maxTokens, at its default ratio
	own := min(m.Context*8/10, m.Context-dshHeadroom)
	if m.Context-out-dshHeadroom >= own/2 {
		return out
	}
	return 0
}

// dshDefaultOutput is the defaultMaxTokens floor magpie puts on its llm-pi-ai
// routes when no model on the route whose maxTokens is omitted lists a larger
// reply limit. When omitted models list a larger limit (e.g. 64K/128K/384K),
// dshKindConfig raises the route's defaultMaxTokens to that maximum so dsh
// still reserves nothing before compacting, and the gateway caps each DSH
// request to that model's own published limit (or dshDefaultOutput when
// unknown; #9522, #10288). A value the user typed on the route stays
// (dshDefaultOutputsKept).
const dshDefaultOutput = gateway.DshDefaultOutput

// dshDefaultOutputKey is the route's field dshDefaultOutput goes in.
const dshDefaultOutputKey = "defaultMaxTokens"

// dshRouteConfig is magpie's first route with every one of models on it.
func dshRouteConfig(models []catalog.Model, api, gw string) dshPiRoute {
	return dshKindConfig(dshKinds[0], models, api, gw)
}

// dshKindConfig is magpie's route k for models, of the catalog one round
// read: what the round decides from and what it writes come from the same
// list. api is the wire protocol the route has now, kept when the gateway
// speaks it (dshAPI). A model's reasoningEfforts go on every one of them:
// llm-pi-ai makes them pi-ai's thinkingLevelMap, sent as reasoning_effort
// on Chat Completions, reasoning.effort on Responses and, for a Claude
// thinking adaptively, output_config.effort on Messages.
func dshKindConfig(k dshKind, models []catalog.Model, api, gw string) dshPiRoute {
	api = dshAPI(api, k.api)
	r := dshPiRoute{DisplayName: k.name, APIKeyEnv: dshKeyRef, API: api, BaseURL: dshBaseURL(api, gw), Models: []dshPiModel{}, StreamIdleTimeoutMs: dshIdleWait, DefaultMaxTokens: dshDefaultOutput}
	for _, m := range models {
		e := dshPiModel{ID: m.ID, Name: m.Name, ContextWindow: m.Context}
		if m.Output > 0 {
			e.MaxTokens = dshRouteMaxTokens(m)
			if e.MaxTokens == 0 && !m.OutputSet {
				if out := maxTokens(m); out > r.DefaultMaxTokens {
					r.DefaultMaxTokens = out
				}
			}
		}
		switch {
		case m.Images:
			e.Input = []string{"text", "image"}
		case m.ImageInput != nil:
			e.Input = []string{"text"}
		}
		_, e.ReasoningEfforts = dshLevelsOn(m.Efforts, api)
		// each switch is magpie's own, put as magpie has it now: a user's
		// hand-set one of the same name says what magpie writes again says
		switch {
		// pi-ai's budget path clamps xhigh and max to high (16384), so a
		// model that takes adaptive thinking with its level (Z.ai's GLM-5.3,
		// a Gemini 3 or later: #6778) is asked adaptively too: pi-ai then
		// sends the level itself, max as max (gateway.AsksAdaptively, the
		// rule Pi's models.json is written by too)
		// (a routing group by its members, catalog.Model.AsksAdaptively)
		case api == "anthropic-messages" && (gateway.AsksAdaptively(m.ID) || m.AsksAdaptively):
			e.Compat = &dshPiCompat{ForceAdaptiveThinking: true}
		case api == "openai-responses":
			// by the api the route stands on (the one the user picked in
			// dsh's Models page kept), not by its name: a tool of a turn
			// asked there with strict left out has every property taken as
			// required, its optional ones filled (#3055)
			e.Compat = &dshPiCompat{SupportsStrictMode: true}
		}
		r.Models = append(r.Models, e)
	}
	return r
}

// dshStartOnItsRoute moves a start (agent-default-model) on a model of
// magpie's to the route that model is on now: dsh finds a model by its
// route and id, and fails a session started on a route that no longer has
// it. A start on a model by an id magpie lists it by no longer (a found
// group's group/auto-<slug>, now auto/<model>; a renamed provider's) moves
// onto the id the route lists: dsh finds no model by the old one, and its
// desktop app showed no model picked (zyh6036 on X). The effort and
// everything else in the entry stay, and so does a start on a model magpie
// no longer gives dsh (dshCheck says so).
func dshStartOnItsRoute(items []dshItem, models []catalog.Model, names dshNames) []dshItem {
	i := dshFindStartConfig(items)
	if i < 0 {
		return items
	}
	it := items[i]
	c := dshConfig(it)
	// a start on a route of the user's under magpie's key stays theirs
	if !names.ours(c["provider"]) || c["model"] == "" {
		return items
	}
	want, id := "", c["model"]
	// each ref is worked out only when the one before it isn't listed:
	// PublicRef and RenamedRef of an auto ref look at the whole catalog
	refs := []func(string) string{
		func(id string) string { return id },
		provider.PublicRef,
		provider.RenamedRef,
		func(id string) string { return provider.PublicRef(provider.RenamedRef(id)) },
	}
	for _, of := range refs {
		ref := of(c["model"])
		for _, m := range models {
			if m.ID == ref {
				want, id = names.key(dshRouteOf(m)), ref
			}
		}
		if want != "" {
			break
		}
	}
	if want == "" || want == c["provider"] && id == c["model"] {
		return items
	}
	n, err := dshNode(it)
	if err != nil {
		return items
	}
	yamlSetKey(yamlMapping(n, "config"), "provider", &yaml.Node{Kind: yaml.ScalarNode, Value: want})
	yamlSetKey(yamlMapping(n, "config"), "model", &yaml.Node{Kind: yaml.ScalarNode, Value: id, Style: yaml.DoubleQuotedStyle})
	if lines, err := dshNodeLines(n); err == nil {
		items[i].lines = lines
	}
	return items
}

func yamlQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// dshProviderLines is the llm-deepseek entry pointing a dsh before 0.1.5 at
// the gateway, with the catalog as the models its /model offers and the key
// in the entry. effort is the thinking effort sessions start with, high
// (dsh's own default) when "".
func dshProviderLines(effort string, models []catalog.Model, gw string) []string {
	if effort == "" {
		effort = "high"
	}
	lines := []string{
		"- id: llm-deepseek " + dshMark,
		"  config:",
		"    apiKey: " + yamlQuote(keyAt(gw)),
		"    baseURL: " + yamlQuote(gw+"/v1"),
		"    thinking: enabled",
		"    reasoningEffort: " + effort,
		"    models:",
	}
	ms := models
	if len(ms) == 0 {
		lines[len(lines)-1] = "    models: []"
	}
	for _, m := range ms {
		lines = append(lines, "      - id: "+yamlQuote(m.ID), "        name: "+yamlQuote(m.Name))
		// what dsh would otherwise take for every model: a million tokens
		// of context, 256K out, and text only
		if m.Context > 0 {
			lines = append(lines, fmt.Sprintf("        contextWindow: %d", m.Context))
		}
		if m.Output > 0 {
			lines = append(lines, fmt.Sprintf("        maxTokens: %d", dshMaxTokens(m)))
		}
		if m.Images {
			lines = append(lines, "        inputModalities: [text, image]")
		}
	}
	return lines
}

// dshDefaultLines is the agent-default-model entry: the model new sessions
// start on, in every entry point, on provider's route, and the thinking
// effort they start with when effort isn't "".
func dshDefaultLines(provider, model, effort string) []string {
	lines := []string{
		"- id: agent-default-model " + dshMark,
		"  config:",
		"    provider: " + provider,
		"    model: " + yamlQuote(model),
	}
	if effort != "" {
		lines = append(lines, "    reasoningEffort: "+yamlQuote(effort))
	}
	return lines
}

// dshLoopLines is the agent-loop entry dsh ships, with model in place.
func dshLoopLines(model string) []string {
	return []string{
		"- id: agent-loop " + dshMark,
		"  config:",
		"    agents:",
		"      - id: main",
		"        provider: deepseek-official",
		"        model: " + yamlQuote(model),
		"        cwd: !!js process.cwd()",
	}
}

// dshRouteLines is the api-gateway entry: the route headless and web
// sessions start on.
func dshRouteLines(model string) []string {
	return []string{
		"- id: api-gateway " + dshMark,
		"  config:",
		"    provider: deepseek-official",
		"    model: " + yamlQuote(model),
	}
}

// dshSync puts the catalog as it is now into magpie's route (its
// llm-deepseek entry before 0.1.5), in every patch list that has it; a
// profile still on dsh's DeepSeek row taken over moves to the route.
// Nothing else in the patch lists changes.
func dshSync(dir, gw string) error {
	return dshSyncFresh(here(""), dir, gw, func() string { return "" })
}

// dshSyncFresh is dshSync for a dsh whose first profile, when it has none
// yet, is fresh's patch list ("" for a dsh before profiles). A model of
// magpie's set in config.yaml, which no dsh since profiles reads, goes to the
// profiles when none of them is wired: magpie wrote it there for a dsh that
// hadn't booted a profile yet (liby233), and dsh's first boot made the
// profile without it.
func dshSyncFresh(at place, dir, gw string, fresh func() string) error {
	dshWrites.Lock()
	defer dshWrites.Unlock()
	models := dshModelsAt(dir)
	files := dshProfiles(dir)
	made := ""
	if len(files) == 0 {
		if made = fresh(); made == "" {
			return dshSyncLegacy(at, filepath.Join(dir, "config.yaml"), models, gw)
		}
	}
	if v := dshGetLegacy(filepath.Join(dir, "config.yaml")); dshCarried(v, files) && edit.GetYAMLMap(filepath.Join(dir, "settings.yaml"), "agent-default-model") == nil {
		if made != "" {
			if err := dshMakeProfile(made); err != nil {
				return err
			}
		}
		return dshSetLocked(at, dir, v, gw, "", nil)
	}
	if len(files) == 0 {
		return nil
	}
	defer func() {
		// the key under the name the route gives it, moved from the old one
		if _, items, err := dshRead(files[0]); err == nil && dshWired(items) {
			dshEnv(at, dir, gw, true, false)
		}
	}()
	for _, f := range files {
		_, items, err := dshRead(f)
		if err != nil {
			continue
		}
		if dshOldWiring(items) {
			if err := dshMove(at, f, items, models, gw); err != nil {
				return err
			}
			continue
		}
		if !dshWired(items) {
			continue
		}
		if _, err := dshRouteAgainSaid(at, f, models, gw); err != nil {
			return err
		}
	}
	if err := dshFillNewProfiles(at, files, models, gw); err != nil {
		return err
	}
	if err := dshMirrorHome(at, dir, models, gw, false); err != nil {
		return err
	}
	return dshSettingsAgain(at, dir, models, gw, false)
}

// dshCarried says v, the model config.yaml starts on, is one of magpie's
// that profiles which have none of magpie's route take over.
func dshCarried(v string, files []string) bool {
	ref, ok := strings.CutPrefix(v, magpieID+"/")
	if !ok || !isMagpie(ref) {
		return false
	}
	for _, f := range files {
		_, items, err := dshRead(f)
		if err != nil || dshWired(items) || dshOldWiring(items) {
			return false
		}
		// a start of the user's own, picked in dsh since
		if i := dshFindStartConfig(items); i >= 0 && !dshOurs(items[i], dshNamesIn(dirOf(f))) {
			return false
		}
	}
	return true
}

// dshStartsOnMagpie reports whether the model a profile's sessions start on
// is one of magpie's, read the way dsh starts sessions.
func dshStartsOnMagpie(dir string, items []dshItem) bool {
	return strings.HasPrefix(dshStart(dir, items), magpieID+"/")
}

// dshRouteAgain writes magpie's route again in one patch list where it is no
// longer what magpie would write, and says whether it wrote; magpie's web
// search entry in a profile goes to the gateway's address with it. It is the one
// thing that may be done again at any time: the route is magpie's list of
// its own models, while the model a session starts on is the user's pick
// (see dshCheck). A patch list without magpie's route is written back only
// while the start still names one of magpie's models — dsh's own save keeps
// a snapshot and can write the list back without the route, and stripping
// the route under a start magpie still owes is not the user taking magpie
// out; a start of dsh's own or of the user's says that they were. One
// written between the read and the write is the newer of the two, and is
// read again (dshChange). models is the catalog the round
// read: with none there is no route to write, and writing an empty one
// would take a working list away.
func dshRouteAgain(f string, models []catalog.Model, gw string) (bool, error) {
	what, err := dshRouteAgainSaid(here(""), f, models, gw)
	return what != "", err
}

// dshRouteAgainSaid is dshRouteAgain saying what it wrote, for the log:
// "route", or "search" when only magpie's web search entry moved to follow
// the model the profile starts on now — what dsh's own save of a model
// picked in it leaves for the next round, which is not magpie writing over
// that pick (#5222); "" for nothing written.
func dshRouteAgainSaid(at place, f string, models []catalog.Model, gw string) (what string, _ error) {
	if len(models) == 0 {
		return "", nil
	}
	if _, _, err := dshRead(f); err != nil {
		return "", nil
	}
	err := dshChange(at, f, func(at place, items []dshItem) ([]dshItem, bool, error) {
		what = ""
		if !dshWired(items) {
			// no route of magpie's in the list: write it back only where the
			// start still names one of magpie's models — the route was stripped
			// under it, not taken out. dshPutRoute reads the entry dsh wrote in
			// its own style, so the route is added beside the user's own. A list
			// still on the old wiring is dshSync's to move (dshMove), not this
			// round's to write beside.
			if dshOldWiring(items) || !dshStartsOnMagpie(dirOf(f), items) {
				return nil, false, nil
			}
			// The home layer is only written into where it already holds an
			// llm-pi-ai entry of its own: its config replaces every profile's
			// whole entry (dshOver), so one magpie added there would take the
			// user's own providers out of dsh's list (#804). A profile's own
			// list may be given the entry, as magpie's apply path does.
			if !dshProfileList(f) && dshFindLast(items, dshPiRow) < 0 {
				return nil, false, nil
			}
		}
		wired, before := dshWired(items), dshJoin(items)
		items, err := dshPutRoute(items, true, models, gw, dshNamesIn(dirOf(f)))
		if err != nil {
			return nil, false, nil
		}
		if dshJoin(items) != before {
			what = "route"
		}
		if !wired {
			return items, what != "", nil
		}
		// magpie's effort yields to a level the user set on the route since
		moved := dshJoin(items)
		if items = dshStartYields(at, f, items); what == "" && dshJoin(items) != moved {
			what = "level"
		}
		if dshProfileList(f) {
			moved = dshJoin(items)
			if items = dshSearchAgain(at, items, f, gw); what == "" && dshJoin(items) != moved {
				what = "search"
			}
		}
		return items, what != "", nil
	})
	return what, err
}

// dshProfileList reports whether f is a profile's own patch list rather than
// the home layer, which applies over every profile's.
func dshProfileList(f string) bool {
	return filepath.Base(filepath.Dir(filepath.Dir(f))) == "profiles"
}

// dirOf is the dsh home a patch list belongs to.
func dirOf(f string) string {
	if dshProfileList(f) {
		return filepath.Dir(filepath.Dir(filepath.Dir(f)))
	}
	return filepath.Dir(f)
}

// dshWiredEvery is how often a magpie serving the gateway looks at dsh's
// patch lists.
const dshWiredEvery = 30 * time.Second

// KeepDshWired keeps magpie's route in dsh's patch lists as magpie's catalog
// is now, for as long as magpie serves the gateway. dsh reads a patch list
// live, so one left behind by something else writing the file — dsh's own
// Models page, an older magpie — fails every session there with no such
// configured model until the route is written again. What is written is
// magpie's own list, never the model a session starts on.
func KeepDshWired(ctx context.Context) {
	keepDshWired(ctx, dshWiredEvery)
}

// keepDshWired is KeepDshWired at an interval the tests can shorten. One
// round at a time, each after the one before it has finished, and a round
// that could not write something is said once rather than every round.
// A round is done at once too when dsh writes a file the rounds keep: its
// Models page saves magpie's route with the models it fetched, and a
// model fetched there is text-only (dsh reads no input types from a
// listing), so an image sent in the 30 seconds before the next round was
// refused as one the model doesn't take (POM_JUMPING on X).
func keepDshWired(ctx context.Context, every time.Duration) {
	var said dshSaidOnce
	rounds := dshHomesRounds()
	var f dshFollow
	defer f.end()
	for {
		if trouble := dshRoundsOnce(rounds); said.first(trouble) {
			log.Print(trouble)
		}
		f.over(ctx, dshFollowed(rounds))
		select {
		case <-ctx.Done():
			return
		case <-beat.Next(every):
		case <-f.changed:
			// dsh's save done whole before it is read: what it writes
			// next in the same save is one round with it
			select {
			case <-ctx.Done():
				return
			case <-time.After(dshSettle):
			}
			select {
			case <-f.changed:
			default:
			}
		}
	}
}

// dshSettle is how long a round waits after dsh writes a file it keeps.
const dshSettle = 200 * time.Millisecond

// dshFollowed are the files rounds keep, in each dsh home there is: every
// profile's patch list, the home layer and the settings dsh imports.
func dshFollowed(rounds []*dshRounds) []string {
	var paths []string
	for _, r := range rounds {
		home := r.home
		if home == nil {
			home = dshHome
		}
		dir := home()
		if dir == "" {
			continue
		}
		files := dshProfiles(dir)
		if len(files) == 0 {
			continue
		}
		paths = append(paths, files...)
		paths = append(paths, dshHomePatch(dir), filepath.Join(dir, "settings.yaml"))
	}
	return paths
}

// dshFollow is the watch on the files keepDshWired's rounds keep, told on
// changed. It is begun again only when those files are others: a watch
// that can't be had is not tried again every round.
type dshFollow struct {
	changed chan struct{}
	paths   string
	stop    context.CancelFunc
	done    chan struct{}
}

// over has f follow paths, from ctx, in place of what it followed.
func (f *dshFollow) over(ctx context.Context, paths []string) {
	if f.changed == nil {
		f.changed = make(chan struct{}, 1)
	}
	key := strings.Join(paths, "\x00")
	if key == f.paths && f.stop != nil {
		return
	}
	f.end()
	f.paths = key
	if len(paths) == 0 {
		return
	}
	c, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	f.stop, f.done = stop, done
	tell := func() {
		select {
		case f.changed <- struct{}{}:
		default:
		}
	}
	go func() {
		defer close(done)
		if err := filememo.Follow(c, tell, paths...); err != nil {
			log.Printf("dsh: following its patch lists: %v", err)
		}
	}()
}

// end stops f's watch and waits for it to end.
func (f *dshFollow) end() {
	if f.stop == nil {
		return
	}
	f.stop()
	<-f.done
	f.stop, f.done = nil, nil
}

// dshSaidOnce is what a round could not write, as it was last said: a round
// repeating it says nothing, so a profile magpie cannot write to is reported
// once rather than every 30s.
type dshSaidOnce struct{ last string }

// first reports whether this trouble has not been said yet, and is to be said.
func (s *dshSaidOnce) first(trouble string) bool {
	if trouble == s.last {
		return false
	}
	s.last = trouble
	return trouble != ""
}

// dshModelsFor is how long a round takes magpie's models as built before
// while provider.StampNow says nothing changed: what the stamp can't see
// (another app rewriting an account's file, a model retired by its date)
// reaches dsh's lists within it, and a new day builds them again for the
// models retired by date. At 5 minutes each build (~42 MB allocated with a
// real catalog) was most of what an idle magpie allocated.
const dshModelsFor = 30 * time.Minute

// dshModelsStale says whether models built at at are to be built again now.
func dshModelsStale(at, now time.Time) bool {
	if now.Sub(at) >= dshModelsFor {
		return true
	}
	y1, m1, d1 := at.Date()
	y2, m2, d2 := now.Date()
	return y1 != y2 || m1 != m2 || d1 != d2
}

// The idle wiring rounds repeatedly join the same paths even on machines
// with no DSH apps (#10863). Keep one root per fixed suffix, never the
// result of a filesystem or environment lookup.
func dshPathUnder(suffix string) func(string) string {
	type joined struct{ root, path string }
	var last satomic.Pointer[joined]
	return func(root string) string {
		if v := last.Load(); v != nil && v.root == root {
			return v.path
		}
		path := filepath.Join(root, suffix)
		last.Store(&joined{root, path})
		return path
	}
}

// dshHomesRounds are a round for each dsh home magpie keeps wired: dsh's
// own, DataElement's DSH Desktop, and DS Bot's, each running its own dsh
// on a home of its own and reading its patch list live as dsh does.
func dshHomesRounds() []*dshRounds {
	return []*dshRounds{{}, {home: dshDesktopDataDir, list: dshDesktopID}, {home: dsbotDataDir, list: dsbotID}}
}

// dshRoundsOnce does each of rounds once, and says what any could not write.
func dshRoundsOnce(rounds []*dshRounds) string {
	var trouble []string
	for _, r := range rounds {
		if t := r.once(); t != "" {
			trouble = append(trouble, t)
		}
	}
	return strings.Join(trouble, "; ")
}

// dshRounds is what keepDshWired's last round read, so that a round with
// nothing changed since does nothing. Every 30 seconds a round built
// magpie's whole catalog and every route again to write nothing: 12 GB of
// the 35.7 GB a user's magpie allocated in 48 minutes, with ~157 MB live.
// A round is done again when dsh's files it reads, the gateway's address
// or magpie's models are other than when the last one found nothing to
// write. The zero dshRounds does every round.
type dshRounds struct {
	// home is the dsh home the rounds keep wired, "" when there is none
	// or it can't be told; nil: dsh's own (dshHome). list is the agent
	// whose models are written there; "": dsh's.
	home func() string
	list string
	// the stamp and time the models were last built at, their sum in
	// last: the list itself is not kept between rounds, where it was the
	// largest thing an idle magpie held (~9 MB with real accounts, and the
	// catalog it was built from with it), and is built again only for a
	// round that writes
	stamp provider.Stamp
	at    time.Time
	built bool
	// what the last round went by, and whether it wrote nothing, nothing
	// else wrote while it ran, and nothing troubled it
	last dshRoundKey
	done bool
	// the last magpie's rounds were looked at (dshRoundKept)
	seeded bool
}

// dshRoundKey is what a round goes by: dsh's files it reads, the gateway's
// address and magpie's models, each as a sum.
type dshRoundKey struct {
	files  uint64
	gw     string
	models uint64
}

// dshFilesSum sums the files a round reads, by path and bytes: each
// profile's patch list, the home layer, and the settings, keys and old
// config dsh reads beside them. A file that can't be read for another
// reason than not being there sums differently every time: unknown, never
// taken for what it was last round. The sum is the same in every magpie
// process, so a start can go by the last one's (dshRoundKept).
func dshFilesSum(dir string, files []string) uint64 {
	h := sha256.New()
	bp := dshSumBufs.Get().(*[]byte)
	defer dshSumBufs.Put(bp)
	sum := func(f string) {
		io.WriteString(h, f)
		h.Write([]byte{0})
		switch err := dshSumFile(h, f, *bp); {
		case err == nil:
		case errors.Is(err, os.ErrNotExist):
			h.Write([]byte{2})
		default:
			io.WriteString(h, time.Now().String())
		}
		h.Write([]byte{0})
	}
	for _, f := range files {
		sum(f)
	}
	for _, name := range []string{"cordis.patch.yml", "settings.yaml", ".env", ".credentials.yaml", "config.yaml"} {
		sum(filepath.Join(dir, name))
	}
	return dshSum64(h.Sum(nil))
}

// dshSum64 is a sha256 sum's first 8 bytes.
func dshSum64(b []byte) uint64 { return binary.BigEndian.Uint64(b[:8]) }

// dshSumFile writes 1 and f's bytes into h, read through buf rather than
// whole: a patch list names every model magpie serves, and each round of
// both dsh homes read every file of them into memory again only to hash
// it. The sum is the same as for the bytes written at once.
func dshSumFile(h io.Writer, f string, buf []byte) error {
	r, err := os.Open(f)
	if err != nil {
		return err
	}
	defer r.Close()
	h.Write([]byte{1})
	for {
		n, err := r.Read(buf)
		h.Write(buf[:n])
		switch {
		case err == io.EOF:
			return nil
		case err != nil:
			return err
		}
	}
}

// dshSumBufs are dshFilesSum's read buffers.
var dshSumBufs = sync.Pool{New: func() any { b := make([]byte, 32<<10); return &b }}

// dshModelsSum sums the models a round writes the route from.
func dshModelsSum(models []catalog.Model) uint64 {
	b, err := json.Marshal(models)
	if err != nil {
		return uint64(time.Now().UnixNano()) // unknown: done again
	}
	sum := sha256.Sum256(b)
	return dshSum64(sum[:])
}

// dshWiredOnce writes magpie's route again in every patch list whose route
// is not what magpie would write now, in each dsh home, and says what could
// not be written.
func dshWiredOnce() string {
	rounds := [3]dshRounds{
		{},
		{home: dshDesktopDataDir, list: dshDesktopID},
		{home: dsbotDataDir, list: dsbotID},
	}
	var trouble []string
	for i := range rounds {
		if t := rounds[i].once(); t != "" {
			trouble = append(trouble, t)
		}
	}
	if len(trouble) == 0 {
		return ""
	}
	return strings.Join(trouble, "; ")
}

// once is dshWiredOnce, done only when something the round reads changed
// since r's last round that found nothing to write.
func (r *dshRounds) once() string {
	dshWrites.Lock()
	defer dshWrites.Unlock()
	home, list := r.home, r.list
	if home == nil {
		home = dshHome
	}
	if list == "" {
		list = "dsh"
	}
	dir := home()
	if dir == "" {
		r.done = false
		return ""
	}
	files := dshProfiles(dir)
	if len(files) == 0 {
		// no dsh: the catalog isn't built for nothing every round, ~34 MB
		// of garbage a minute in a magpie at rest
		r.done = false
		return ""
	}
	// one catalog for the whole round: outside a Hold, each PublicRef,
	// RenamedRef and Exposed the round asks built every provider's models
	// again, 158 MB of what a real account's magpie allocated in its first
	// minute
	defer provider.Hold()()
	key := dshRoundKey{files: dshFilesSum(dir, files), gw: gateway.URL(), models: r.last.models}
	// the stamp is read before the models are built: a change while they
	// are moves it past the one kept, and the next round builds them again
	var models []catalog.Model
	if stamp := provider.StampNow(); !r.built || stamp != r.stamp || dshModelsStale(r.at, time.Now()) {
		models = dshAsked(dir, magpieModels(list))
		r.stamp, r.at, r.built = stamp, time.Now(), true
		key.models = dshModelsSum(models)
	}
	if !r.done && !r.seeded {
		// a start's first round: the last magpie's, when it found nothing
		// to write with what this one reads
		r.seeded = true
		r.last, r.done = dshRoundKept(dir, list)
	}
	if r.done && key == r.last {
		return ""
	}
	if dshHandWired(list) {
		// nothing here is magpie's to keep: kept as read, the round is
		// done again once a file changes (a Connect writes them)
		r.last, r.done = key, true
		return ""
	}
	if models == nil {
		models = dshAsked(dir, magpieModels(list))
	}
	dshRoundsWorked.Add(1)
	trouble := dshWiredWith(dir, files, models)
	// kept only when the round wrote nothing and nothing else wrote while
	// it ran: a file written by either is read again next round
	r.last, r.done = key, trouble == "" && dshFilesSum(dir, dshProfiles(dir)) == key.files
	if r.done {
		dshKeepRound(dir, list, key)
	}
	return trouble
}

// dshHandWired reports whether the agent whose dsh home a round keeps
// (dsh, or DS Bot by its list) is one magpie never set up (handWired), as
// the catalog sync asks before it writes there. A provider the user added
// by hand in dsh's Models page and named magpie reads as magpie's route,
// and the round wrote magpie's over it every 30 seconds: its models
// replaced with magpie's whole list, and its apiKeyEnv, MAGPIE_API_KEY
// as dsh names the key typed for that route, with magpie's own key name
// (Howard on Discord: 获取模型列表之后 cordis.patch.yml 会被修改).
func dshHandWired(list string) bool {
	home, _ := homes()
	var a *Agent
	switch list {
	case dshDesktopID:
		a = dshDesktop(home)
	case dsbotID:
		a = dsbot(home)
	default:
		a = dsh(home)
	}
	return a.handWired()
}

// dshWiredWith is a round's work, with the models it writes the route from.
func dshWiredWith(dir string, files []string, models []catalog.Model) string {
	var trouble []string
	at := here("")
	// a prefix a local proxy has put before the gateway stays (DshThrough)
	gw := dshReach(dir, gateway.URL())
	// a profile dsh has just made — the desktop app's, opened for the first
	// time while magpie runs — is its empty template: given magpie's route
	// and start as the catalog sync would, rather than left listing dsh's
	// own models alone until magpie's next start (star on Discord). One with
	// entries of its own and no route is the user's, left to Reapply.
	fill := []string{}
	fresh := false
	for _, f := range files {
		_, items, err := dshRead(f)
		switch {
		case err != nil:
		case len(items) == 0:
			fill, fresh = append(fill, f), true
		case dshWired(items):
			fill = append(fill, f)
		}
	}
	if fresh {
		if err := dshFillNewProfiles(at, fill, models, gw); err != nil {
			trouble = append(trouble, "giving dsh's new profile magpie's route: "+dshWriteError(err))
		}
	}
	files = append(files, dshHomePatch(dir)) // left as it is without magpie's route
	for _, f := range files {
		what, err := dshRouteAgainSaid(at, f, models, gw)
		if err != nil {
			trouble = append(trouble, fmt.Sprintf("writing dsh's route again in %s: %s", f, dshWriteError(err)))
			continue
		}
		switch what {
		case "route":
			log.Printf("wrote dsh's route again in %s", f)
		case "search":
			// agent-default-model left as dsh saved it (#5222)
			log.Printf("dsh's web search in %s follows the model it starts on now", f)
		case "level":
			log.Printf("dsh's start in %s goes by its route's own thinking level", f)
		}
	}
	// deepseek-acp's, which dsh 0.2 takes away at each start
	if err := dshSettingsAgain(at, dir, models, gw, false); err != nil {
		trouble = append(trouble, "writing dsh's route again in "+dshSettings(dir)+": "+dshWriteError(err))
	}
	return strings.Join(trouble, "; ")
}

// dshWriteError is why a write failed, without the name of the temporary file
// the atomic write makes: that name is new every attempt, and a trouble that
// reads differently every round would be said every round (see dshSaidOnce).
func dshWriteError(err error) string {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Op + ": " + pe.Err.Error()
	}
	return err.Error()
}

// dshHome is where dsh keeps its profiles: $DSH_HOME, DSH NEXT / DSH Desktop's
// chosen data directory, $DSH_DESKTOP_NEXT_HOME, or ~/.dsh (#10954).
func dshHome() string {
	return sessions.DshDir()
}

// dshMove moves a profile magpie wired by taking over dsh's DeepSeek row
// onto magpie's route, the model and effort kept.
func dshMove(at place, f string, items []dshItem, models []catalog.Model, gw string) error {
	model := ""
	if i := dshFindStartConfig(items); i >= 0 {
		if c := dshConfig(items[i]); c["provider"] == "deepseek-official" {
			model = c["model"]
		}
	}
	if model == "" || !isMagpie(model) {
		// nothing of magpie's to start on: dsh's own row back alone
		return dshChange(at, f, func(at place, items []dshItem) ([]dshItem, bool, error) {
			i := dshFind(items, "llm-deepseek")
			if i < 0 {
				return nil, false, nil // gone since
			}
			if old := at.unstash(dshStashKey(f, "llm-deepseek")); old != "" {
				items[i] = dshItem{id: "llm-deepseek", lines: strings.Split(old, "\n")}
			} else {
				items = append(items[:i], items[i+1:]...)
			}
			return items, true, nil
		})
	}
	// the key the route names, before the list does (dshSetLocked)
	if err := dshPutKey(at, dirOf(f), gw, false); err != nil {
		return err
	}
	return dshSetFile(at, f, magpieID+"/"+model, true, models, gw)
}

// dshSyncLegacy is dshSync on a config.yaml before 0.1.5.
func dshSyncLegacy(at place, f string, models []catalog.Model, gw string) error {
	if len(models) == 0 {
		return nil
	}
	if _, _, err := dshRead(f); err != nil {
		return nil
	}
	return dshChange(at, f, func(_ place, items []dshItem) ([]dshItem, bool, error) {
		i := dshFind(items, "llm-deepseek")
		if i < 0 || !items[i].magpie {
			return nil, false, nil
		}
		lines := dshProviderLines(dshEffortIn(items), models, gw)
		if slices.Equal(lines, items[i].lines) {
			return nil, false, nil
		}
		items[i].lines = lines
		return items, true, nil
	})
}

// dshFillNewProfiles gives a profile dsh made after magpie set it up — the
// desktop app's, opened for the first time after the web's was wired —
// magpie's route, and the model magpie set in the others when it starts on
// none of the user's: until then it lists dsh's own models alone. Where no
// wired profile starts on magpie's route (the user picked one of dsh's own
// there), the route alone is given, beside dsh's models (zyh6036 on X).
func dshFillNewProfiles(at place, files []string, models []catalog.Model, gw string) error {
	if len(models) == 0 {
		return nil
	}
	model, wired := "", false
	var bare []string
	for _, f := range files {
		_, items, err := dshRead(f)
		if err != nil {
			continue
		}
		if !dshWired(items) {
			bare = append(bare, f)
			continue
		}
		wired = true
		if i := dshFindStartConfig(items); i >= 0 && model == "" {
			if c := dshConfig(items[i]); dshNamesIn(dirOf(f)).ours(c["provider"]) {
				model = c["model"]
			}
		}
	}
	if !wired {
		return nil // dsh not set up through magpie: nothing to give
	}
	for _, f := range bare {
		if err := dshChange(at, f, func(at place, items []dshItem) ([]dshItem, bool, error) {
			names := dshNamesIn(dirOf(f))
			if i := dshFindStartConfig(items); model != "" && (i < 0 || dshOurs(items[i], names)) {
				items, err := dshPutModel(at, f, items, magpieID+"/"+model, true, models, gw)
				return items, true, err
			}
			// a model of the user's: magpie's are listed beside it
			items, err := dshPutRoute(items, true, models, gw, names)
			return items, err == nil, nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// dshEfforts are the thinking efforts dsh's own DeepSeek row takes: its
// reasoningEffort is off, low, high or max (low since 0.1.1), sent as
// reasoning_effort before 0.1.7 and output_config.effort from it on.
var dshEfforts = []string{"off", "low", "high", "max"}

// dshEffortIn is the reasoningEffort of the llm-deepseek entry magpie
// wrote, "" when there is none.
func dshEffortIn(items []dshItem) string {
	i := dshFind(items, "llm-deepseek")
	if i < 0 || !items[i].magpie {
		return ""
	}
	for _, l := range items[i].lines {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), ":"); ok && k == "reasoningEffort" {
			return yamlScalar(strings.TrimSpace(v))
		}
	}
	return ""
}

// dshEffortOf is the effort sessions start with in a profile (0.1.5 on):
// agent-default-model's, else, not yet moved, magpie's llm-deepseek's.
func dshEffortOf(items []dshItem) string {
	if i := dshFindStartConfig(items); i >= 0 {
		if e := dshConfig(items[i])["reasoningEffort"]; e != "" {
			return e
		}
	}
	return dshEffortIn(items)
}

// A route of magpie's can carry a thinking level of the user's own,
// providers.<route>.reasoning in the llm-pi-ai entry, set by hand (magpie
// never writes it). llm-pi-ai starts each model of the route on it unless
// the session names an effort (options.reasoningEffort ?? profile.reasoning,
// dsh-llm-pi-ai 0.2.2), and agent-default-model's reasoningEffort is the
// effort every new session names. magpie's thinking setting is one default
// for every route, and it wrote that reasoningEffort, so a level set on a
// route never applied: the user's per-route level read as overwritten
// (ming_li52905 on X). Now the route's own level wins over magpie's
// default: a start magpie writes on such a route has no effort of magpie's,
// one magpie wrote there before goes (dshStartYields), and the thinking
// setting reads and sets the route's level. An effort dsh saved into the
// entry (a pick in its composer, #1392) is the user's and stays: magpie
// keeps what it last wrote into each list's start (dshEffortKey) to tell
// the two apart.

// dshRouteLevel is the reasoning level set on magpie's route in a patch
// list's llm-pi-ai entry, "" for none.
func dshRouteLevel(items []dshItem, route string) string {
	if v := yamlKey(dshRoutesIn(items)[route], "reasoning"); v != nil && v.Kind == yaml.ScalarNode {
		return v.Value
	}
	return ""
}

// dshLevelFor is the level route has where dsh reads patch list f, whose
// entries are items: a profile's over the home layer; for the home layer,
// its own llm-pi-ai entry, else the first profile's. A config.yaml from
// before profiles has no routes.
func dshLevelFor(f string, items []dshItem, route string) string {
	if !isDshRoute(route) {
		return ""
	}
	dir := dirOf(f)
	if dshProfileList(f) {
		return dshRouteLevel(dshOver(dir, items), route)
	}
	if f != dshHomePatch(dir) {
		return ""
	}
	if dshConfigIndex(items, dshPiRow) >= 0 {
		return dshRouteLevel(items, route)
	}
	files := dshProfiles(dir)
	if len(files) == 0 {
		return ""
	}
	_, web, err := dshLook(files[0])
	if err != nil {
		return ""
	}
	return dshRouteLevel(dshOver(dir, web), route)
}

// dshEffortKey is the stash key of the effort magpie last wrote into patch
// list f's start, dshNoEffort for none.
func dshEffortKey(f string) string { return "dsh-effort:" + f }

const dshNoEffort = "-"

// dshEffortWrote records effort as the one magpie wrote into f's start.
func dshEffortWrote(at place, f, effort string) {
	if effort == "" {
		effort = dshNoEffort
	}
	if at.stashShared()[dshEffortKey(f)] != effort {
		at.stash(map[string]string{dshEffortKey(f): effort})
	}
}

// dshStartYields takes the effort out of magpie's start in patch list f
// where the start's route has a level of its own, another one, and the
// effort is the one magpie wrote. A start magpie wrote before it kept
// that record is taken for one with magpie's effort.
func dshStartYields(at place, f string, items []dshItem) []dshItem {
	i := dshFindStartConfig(items)
	if i < 0 || !items[i].magpie {
		return items
	}
	c := dshConfig(items[i])
	e := c["reasoningEffort"]
	if e == "" {
		return items
	}
	if r := dshLevelFor(f, items, c["provider"]); r == "" || r == e {
		return items
	}
	if was := at.stashShared()[dshEffortKey(f)]; was != "" && was != e {
		return items // dsh's own save since magpie's: the user's pick
	}
	n, err := dshNode(items[i])
	if err != nil {
		return items
	}
	yamlDelKey(yamlMapping(n, "config"), "reasoningEffort")
	lines, err := dshNodeLines(n)
	if err != nil {
		return items
	}
	items[i].lines = lines
	dshEffortWrote(at, f, "")
	return items
}

// dshSetRouteLevel sets v as route's reasoning in a patch list's llm-pi-ai
// entry where the route has one already, and says whether it did.
func dshSetRouteLevel(items []dshItem, route, v string) bool {
	i := dshConfigIndex(items, dshPiRow)
	if i < 0 || dshRouteLevel(items, route) == "" || dshRouteLevel(items, route) == v {
		return false
	}
	n, err := dshNode(items[i])
	if err != nil {
		return false
	}
	r := yamlKey(yamlKey(yamlKey(n, "config"), "providers"), route)
	yamlSetKey(r, "reasoning", &yaml.Node{Kind: yaml.ScalarNode, Value: v})
	lines, err := dshNodeLines(n)
	if err != nil {
		return false
	}
	items[i].lines = lines
	return true
}

// dshSettingsLevel sets v as route's level in settings.yaml, which dsh 0.2
// merges into the profile it boots, where the route has one there.
func dshSettingsLevel(dir, route, v string) error {
	path := dshSettings(dir)
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	return edit.EditYAMLNode(path, dshPiRow+".providers."+route, func(n *yaml.Node) (bool, bool) {
		r := yamlKey(n, "reasoning")
		if r == nil || r.Kind != yaml.ScalarNode || r.Value == v {
			return false, false
		}
		yamlSetKey(n, "reasoning", &yaml.Node{Kind: yaml.ScalarNode, Value: v})
		return true, false
	})
}

// dshFiles are the patch lists magpie writes: every profile's, else
// config.yaml.
func dshFiles(dir string) []string {
	if files := dshProfiles(dir); len(files) > 0 {
		return files
	}
	return []string{filepath.Join(dir, "config.yaml")}
}

// DshPatchFiles are the patch lists of the dsh whose home is dir, as magpie
// writes them: every profile's (web's first), else config.yaml.
func DshPatchFiles(dir string) []string { return dshFiles(dir) }

// dshGetEffort reads the effort sessions start with, in the lead profile
// (dshLead).
func dshGetEffort(dir, lead string) string {
	f := dshLead(dir, lead)
	if f == "" {
		_, items, err := dshLook(filepath.Join(dir, "config.yaml"))
		if err != nil {
			return ""
		}
		return dshEffortIn(items)
	}
	_, items, err := dshLook(f)
	if err != nil {
		return ""
	}
	if e := dshEffortOf(dshOver(dir, items)); e != "" {
		return e
	}
	// none named: sessions start on their route's own level
	return dshLevelFor(f, items, dshStartSel(dir, dshOver(dir, items))["provider"])
}

// dshSetEffort writes v as the effort sessions start with: into
// agent-default-model (0.1.5 on), or into magpie's llm-deepseek entry
// before, dsh's own row being used whole when there is none. The levels
// offered are the lead profile's model's (dshLead), as the picker shows it.
func dshSetEffort(at place, dir, v, gw, lead string) error {
	dshWrites.Lock()
	defer dshWrites.Unlock()
	files := dshProfiles(dir)
	if len(files) > 0 {
		home := dshHomePatch(dir)
		files = append(files, home)
		model := dshGet(dir, lead)
		ref, viaGateway := strings.CutPrefix(model, magpieID+"/")
		levels := dshEfforts
		if viaGateway {
			levels = dshLevelsAt(dir, ref)
		}
		route := dshRoute
		names := dshNamesIn(dir)
		if viaGateway {
			if route = names.key(dshRouteFor(ref, dshModelsAt(dir))); route == "" {
				return dshNoName(dshRouteFor(ref, dshModelsAt(dir)))
			}
		}
		if v != "" && len(levels) == 0 {
			return fmt.Errorf("DeepSeek Harness has no thinking levels for %s: magpie knows of none the model takes", ref)
		}
		if v != "" && !contains(levels, v) {
			return fmt.Errorf("DeepSeek Harness takes an effort of %s for this model, not %q", strings.Join(levels, ", "), v)
		}
		if model == "" {
			if v == "" {
				return nil
			}
			return fmt.Errorf("pick a model for DeepSeek Harness first; the effort is kept with it")
		}
		// a start on a route with a level of its own: that level is the
		// one set (dshRouteLevel), everywhere the route has one, each
		// profile's list, the home layer and settings.yaml
		level := false
		if viaGateway && v != "" {
			_, items, err := dshLook(dshLead(dir, lead))
			level = err == nil && dshLevelFor(dshLead(dir, lead), items, route) != ""
		}
		start := dshHomeHas(dir, "agent-default-model")
		for _, f := range files {
			if _, _, err := dshRead(f); err != nil {
				continue
			}
			if err := dshChange(at, f, func(at place, items []dshItem) ([]dshItem, bool, error) {
				set := level && dshSetRouteLevel(items, route, v)
				if f == home && !start {
					return items, set, nil // no start there to go over the profiles'
				}
				// each profile keeps the model it starts on
				p, m := "deepseek-official", ref
				if viaGateway {
					p = route
				}
				i := dshFindStartConfig(items)
				if i >= 0 {
					if c := dshConfig(items[i]); c["model"] != "" && c["provider"] != "" {
						p, m = c["provider"], c["model"]
					}
				}
				if i >= 0 && !dshOurs(items[i], names) {
					at.stash(map[string]string{dshStashKey(f, "agent-default-model"): strings.Join(items[i].lines, "\n")})
				}
				e := v
				if dshLevelFor(f, items, p) != "" {
					e = ""
				}
				it := dshItem{id: "agent-default-model", magpie: true, lines: dshDefaultLines(p, m, e)}
				if i >= 0 {
					items[i] = it
				} else {
					items = append(items, it)
				}
				dshEffortWrote(at, f, e)
				return items, true, nil
			}); err != nil {
				return err
			}
		}
		if level {
			return dshSettingsLevel(dir, route, v)
		}
		return nil
	}

	if v != "" && !contains(dshEfforts, v) {
		return fmt.Errorf("DeepSeek Harness takes an effort of %s, not %q", strings.Join(dshEfforts, ", "), v)
	}
	f := filepath.Join(dir, "config.yaml")
	if _, items, err := dshRead(f); err == nil {
		if i := dshFind(items, "llm-deepseek"); i >= 0 && items[i].magpie {
			models := magpieModels(dshListFor(dir))
			if len(models) == 0 {
				return fmt.Errorf("DeepSeek Harness has no models to write: magpie has none to hand it")
			}
			return dshChange(at, f, func(_ place, items []dshItem) ([]dshItem, bool, error) {
				i := dshFind(items, "llm-deepseek")
				if i < 0 || !items[i].magpie {
					return nil, false, nil // gone since
				}
				items[i].lines = dshProviderLines(v, models, gw)
				return items, true, nil
			})
		}
	}
	if v != "" {
		return fmt.Errorf("pick a model through magpie for DeepSeek Harness first; the effort is kept with magpie's DeepSeek entry")
	}
	return nil
}

// dshSettingsEndpoint reports whether dsh's own settings carry an
// llm-deepseek section with an endpoint or key, which dsh puts over the
// patch list.
func dshSettingsEndpoint(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	in := false
	for _, l := range splitLinesKeep(string(b)) {
		if l != "" && !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "#") {
			in = strings.HasPrefix(l, "llm-deepseek:")
			continue
		}
		t := strings.TrimSpace(l)
		if in && (strings.HasPrefix(t, "baseURL:") || strings.HasPrefix(t, "apiKey:")) {
			return true
		}
	}
	return false
}

// what dsh says after a change (notice.go)
var (
	noticeDsh1 = newNotice("New dsh sessions start on this. A session made before keeps its model, open now or reopened later, until you pick another in it with /model or the model button by its message box. A dsh started with -p or in a terminal reads it at start-up.")
	noticeDsh2 = newNotice("dsh reads its config at start-up — restart open dsh sessions to use this.")
	noticeDsh3 = newNotice("dsh's web search goes through magpie, which has nothing to search with yet: set up a provider that searches by itself (DeepSeek, Claude, Codex, …) or a search API under Settings › Models › Web search.")
	noticeDsh4 = newNotice("~/.dsh/settings.yaml sets its own DeepSeek endpoint or key, which dsh puts over magpie's; clear it in dsh's Models page to go through magpie.")
	noticeDsh5 = newNotice("DeepSeek Harness Desktop hasn't been opened yet: it starts on this the first time it opens.")
)

// dshDocStart says whether l is YAML's document start marker, "---" at the
// left edge with at most a comment after it.
func dshDocStart(l string) bool {
	r, ok := strings.CutPrefix(l, "---")
	if !ok {
		return false
	}
	if r == "" {
		return true
	}
	if r[0] != ' ' && r[0] != '\t' {
		return false
	}
	r = strings.TrimSpace(r)
	return r == "" || strings.HasPrefix(r, "#")
}

// dshRoundRecord is what the last magpie's rounds found nothing to write with:
// a start's first round reads every dsh profile through the yaml emitter,
// ~43 MB of a real account's first minute, to learn the same again.
// It is this magpie version's only: another may write the files otherwise.
type dshRoundRecord struct {
	Version string                      `json:"version"`
	Rounds  map[string]dshRoundRecorded `json:"rounds"`
}

type dshRoundRecorded struct {
	Files  uint64 `json:"files"`
	GW     string `json:"gw"`
	Models uint64 `json:"models"`
}

var dshKeptMu sync.Mutex

// dshRoundsWorked counts the rounds that read and wrote dsh's files.
var dshRoundsWorked satomic.Int64

func dshKeptPath() string {
	c := appdir.Cache()
	if c == "" {
		return ""
	}
	return filepath.Join(c, "dsh-rounds.json")
}

// dshKeptRead is the record, or none when it can't be read, is
// another version's or this magpie is a dev build.
func dshKeptRead() (dshRoundRecord, bool) {
	p := dshKeptPath()
	if p == "" || gateway.Version == "" || gateway.Version == "dev" {
		return dshRoundRecord{}, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return dshRoundRecord{}, false
	}
	var k dshRoundRecord
	if json.Unmarshal(b, &k) != nil || k.Version != gateway.Version {
		return dshRoundRecord{}, false
	}
	return k, true
}

// dshRoundKept is the key the last magpie's round of dir and list ended
// on with nothing to write, and whether there is one.
func dshRoundKept(dir, list string) (dshRoundKey, bool) {
	dshKeptMu.Lock()
	defer dshKeptMu.Unlock()
	k, ok := dshKeptRead()
	if !ok {
		return dshRoundKey{}, false
	}
	r, ok := k.Rounds[dir+"\x00"+list]
	if !ok {
		return dshRoundKey{}, false
	}
	return dshRoundKey{files: r.Files, gw: r.GW, models: r.Models}, true
}

// dshKeepRound records a round that found nothing to write, for the next
// magpie's first round.
func dshKeepRound(dir, list string, key dshRoundKey) {
	p := dshKeptPath()
	if p == "" || gateway.Version == "" || gateway.Version == "dev" {
		return
	}
	dshKeptMu.Lock()
	defer dshKeptMu.Unlock()
	k, ok := dshKeptRead()
	if !ok {
		k = dshRoundRecord{Version: gateway.Version}
	}
	r := dshRoundRecorded{Files: key.files, GW: key.gw, Models: key.models}
	id := dir + "\x00" + list
	if was, ok := k.Rounds[id]; ok && was == r {
		return
	}
	if k.Rounds == nil {
		k.Rounds = map[string]dshRoundRecorded{}
	}
	k.Rounds[id] = r
	b, err := json.Marshal(k)
	if err != nil {
		return
	}
	os.MkdirAll(filepath.Dir(p), 0o700)
	edit.WriteAtomic(p, b)
}

// DshDesktopCLI is the dsh command DeepSeek Harness Desktop carries, and
// the app's version, the dsh it runs; "" when the official app isn't
// installed here or carries none. It is the one dsh that may change the
// app's own profile, profiles/desktop: the npm CLI refuses `--profile
// desktop` ("managed exclusively by the Electron application", apps/cli's
// rejectElectronProfile), while this one runs the CLI as the app's carrier
// (manageDesktopProfile, with the app's own pnpm: runDesktopCli in
// apps/desktop-host/src/cli.ts). The app ships it as
// runtime/cli/bin/dsh in its resources, dsh.cmd on Windows
// (apps/desktop/scripts/prepare-cli.ts, since 0.2.1). The community's
// shells (DSH NEXT, DSH Desktop) carry none.
func DshDesktopCLI() (bin, version string) {
	app := desktopApps["dsh"]
	for _, bundle := range macBundles(app) {
		info, ok := bundleInfo(bundle)
		if !ok || info.id != app.id || info.version == "" {
			continue
		}
		if p := filepath.Join(bundle, "Contents", "Resources", "runtime", "cli", "bin", "dsh"); isFile(p) {
			return p, info.version
		}
	}
	// on Windows, beside the exe its installer registered with the version
	dir, v := app.registered()
	if dir == "" || v == "" {
		return "", ""
	}
	if p := filepath.Join(dir, "resources", "runtime", "cli", "bin", "dsh.cmd"); isFile(p) {
		return p, v
	}
	return "", ""
}
