package agent

// OpenChamber (a desktop, web and VS Code front end for OpenCode, #321) runs
// an OpenCode of its own — the desktop app bundles OpenCode 2 — on the
// user's OpenCode config: $OPENCODE_CONFIG_DIR, else
// $XDG_CONFIG_HOME/opencode (openCodeDir). Its own settings are under
// $OPENCHAMBER_DATA_DIR, ~/.config/openchamber by default (not moved by
// XDG_CONFIG_HOME):
//
//	preferences.json  {"version":1,"fields":{"<key>":{"value":…,"updatedAt":<ms>}}}: the profile
//	settings.json     the instance's facts, plus a copy of the profile's values for older builds
//
// Each new session is sent the model it picks, in this order: the project's
// defaultModel (settings.json projects[]), the profile's defaultModel, the
// agent's own, and only then OpenCode's model — so a defaultModel of its own
// wins over the one magpie sets for OpenCode. Its small model (titles, commit
// messages) is smallModelOverride once smallModelUseDefault is false, else
// OpenCode's small_model. A model is "provider/model" as OpenCode names it,
// so one of magpie's needs magpie's provider in the OpenCode config.

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
)

// openChamberDir is where OpenChamber keeps its settings.
func openChamberDir(home string) string {
	if d := appdir.Getenv("OPENCHAMBER_DATA_DIR"); d != "" {
		if abs, err := filepath.Abs(d); err == nil {
			return abs
		}
	}
	return filepath.Join(home, ".config", "openchamber")
}

// ocStore reads and writes OpenChamber's profile as it does: a key in
// preferences.json wins over its copy in settings.json, which is all a
// build from before the split reads, and seeds preferences.json when that
// is missing.
type ocStore struct{ dir string }

func (s ocStore) prefs() string    { return filepath.Join(s.dir, "preferences.json") }
func (s ocStore) settings() string { return filepath.Join(s.dir, "settings.json") }

// hasPrefs says whether preferences.json is there; an error when it is
// but isn't a version-1 document, which OpenChamber doesn't write to either.
func (s ocStore) hasPrefs() (bool, error) {
	b, err := os.ReadFile(s.prefs())
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var doc struct {
		Version int             `json:"version"`
		Fields  json.RawMessage `json:"fields"`
	}
	if json.Unmarshal(b, &doc) != nil || doc.Version != 1 || len(doc.Fields) == 0 || doc.Fields[0] != '{' {
		return false, fmt.Errorf("OpenChamber's %s isn't a preferences file it can read; fix or remove it first", s.prefs())
	}
	return true, nil
}

func (s ocStore) get(key string) string {
	if v, ok := edit.GetJSON(s.prefs(), "fields."+key+".value"); ok {
		return v
	}
	v, _ := edit.GetJSON(s.settings(), key)
	return v
}

// set writes key = v, or takes key out for a nil v, in both files, each
// in one write: the copy in settings.json only where that file is, or the
// profile has nowhere else to go.
func (s ocStore) set(kvs map[string]any) error {
	has, err := s.hasPrefs()
	if err != nil {
		return err
	}
	var paths []string
	if has {
		paths = append(paths, s.prefs())
	}
	if _, err := os.Stat(s.settings()); err == nil || !has {
		paths = append(paths, s.settings())
	}
	now := time.Now().UnixMilli()
	return edit.OnceEach(paths, func(files []string) error {
		for i, file := range files {
			for _, key := range sortedKeys(kvs) {
				v, at := kvs[key], key
				set := []edit.KV{{Path: key, Value: v}}
				if paths[i] == s.prefs() {
					at = "fields." + key
					set = []edit.KV{{Path: at + ".value", Value: v}, {Path: at + ".updatedAt", Value: now}}
				}
				var err error
				if v == nil {
					err = edit.DelJSON(file, at)
				} else {
					err = edit.SetJSON(file, set...)
				}
				if err != nil {
					return err
				}
			}
		}
		return nil
	}, nil)
}

// model and small are the models OpenChamber sends, "" when it leaves them
// to OpenCode's config.
func (s ocStore) model() string { return s.get("defaultModel") }
func (s ocStore) small() string {
	if s.get("smallModelUseDefault") != "false" {
		return ""
	}
	return s.get("smallModelOverride")
}

// projectModels are the projects that pick a default model of their own,
// name → model.
func (s ocStore) projectModels() map[string]string {
	raw, ok := edit.GetJSON(s.settings(), "projects")
	if !ok {
		return nil
	}
	var ps []struct {
		Label, Path, DefaultModel string
	}
	json.Unmarshal([]byte(raw), &ps)
	out := map[string]string{}
	for _, p := range ps {
		if p.DefaultModel == "" {
			continue
		}
		name := p.Label
		if name == "" {
			name = filepath.Base(p.Path)
		}
		out[name] = p.DefaultModel
	}
	return out
}

// openChamberOnMagpie says whether OpenChamber sends one of magpie's
// models: OpenCode's config must keep magpie's provider for it.
func openChamberOnMagpie() bool {
	home, _ := os.UserHomeDir()
	s := ocStore{openChamberDir(home)}
	return usesMagpie(s.model(), s.small())
}

// openCodeListOf is the agent whose models magpie's provider in this
// machine's OpenCode config lists, for an OpenCode started by client: the
// OPENCODE_CLIENT it runs with, which magpie's plugin tells the gateway
// (?client=), "" when not told. OpenChamber runs its OpenCode with
// OPENCODE_CLIENT=openchamber (prepareManagedOpenCodeEnv in
// packages/web/server/lib/opencode/managed-opencode-env.ts at v2.9.1, on
// the desktop, web and VS Code alike) on the config OpenCode reads, while
// each has its own models picked on its page. So with OpenChamber on
// magpie, its OpenCode lists OpenChamber's (mlf6669, plugins#2239: it
// listed OpenCode's 24 for the 9 picked for OpenChamber), and so does
// one that doesn't say, an OpenChamber's run as a shared service or
// OpenCode's own, while OpenCode itself is off magpie: the provider is
// there for OpenChamber alone. Otherwise OpenCode's.
func openCodeListOf(client string) string {
	if !openChamberOnMagpie() {
		return "opencode"
	}
	if client == "openchamber" || !openCodeOnMagpie() {
		return "openchamber"
	}
	return "opencode"
}

// openCodeOnMagpie says whether this machine's OpenCode config sends one
// of magpie's models itself: its model, or its small model in either
// OpenCode's words.
func openCodeOnMagpie() bool {
	home, cfg := homes()
	path := opencode(home, cfg).Path
	m, _ := edit.GetJSON(path, "model")
	return usesMagpie(m, ocFile{path: path}.small(), ocFile{path: path, two: true}.small())
}

func openChamber(home, cfg string) *Agent {
	s := ocStore{openChamberDir(home)}
	oc := opencode(home, cfg)
	ocPath := oc.Path
	auth := filepath.Join(home, ".local", "share", "opencode", "auth.json")
	// on the protocol picked in OpenCode's row, as OpenCode's own Sync
	// writes it (opencode_protocol.go)
	block := openCodeBlockAt(here(home), "opencode")
	// the OpenCode config as the OpenCode on PATH reads it, which writes
	// it in OpenCode 2's words for an OpenCode 2 (ocFile), as OpenCode's
	// own Sync does: the two never write it in each other's
	file := func() ocFile { return openCodeFileAt(here(""), ocPath, "opencode", block) }
	opts := func(key string) func(map[string]string) []Option {
		return func(cur map[string]string) []Option {
			return withVia(ownOptions(auth, cur[key]), "opencode", magpieID+"/")
		}
	}
	// whose models magpie's provider in the OpenCode config lists follows
	// whether OpenChamber is on magpie (openCodeListOf): a change of model
	// writes it again with them
	relist := func() error { return file().sync(false) }
	// stepped off magpie: its provider goes too, when nothing else in the
	// OpenCode config names one of its models
	tidy := func() error {
		m, _ := edit.GetJSON(ocPath, "model")
		if usesMagpie(m, file().small(), s.model(), s.small()) {
			return relist()
		}
		if err := edit.DelJSON(ocPath, "provider."+magpieID, openCodeNativeKey); err != nil {
			return err
		}
		return openCodePluginGone(ocPath)
	}
	return &Agent{
		ID: "openchamber", Name: "OpenChamber", Icon: "openchamber", Aliases: []string{"chamber"}, Spelled: openCodeSpelled(ocPath, gatewayV1),
		// its model requests are its OpenCode's, and counted as OpenCode's
		Bin: "openchamber", Dir: s.dir, Path: s.prefs(),
		Notice: func() string {
			var notes []string
			if usesMagpie(s.model()) {
				ps := s.projectModels()
				for _, name := range slices.Sorted(maps.Keys(ps)) {
					if m := ps[name]; !usesMagpie(m) {
						notes = append(notes, noticeOpenchamber1.say("project", name, "model", m))
					}
				}
			}
			if Running(`OpenChamber\.app/`, `(^|/)openchamber( |$)`) {
				notes = append(notes, noticeOpenchamber2.String())
			}
			return strings.Join(notes, " ")
		},
		Check: func() string {
			if !usesMagpie(s.model(), s.small()) {
				return ""
			}
			return openCodeWiringOff("OpenChamber", ocPath, gatewayV1(), hereKey())
		},
		ListOnly: true,
		Sync: func() error {
			// and the copy under providers its own form writes (#3883)
			return file().sync(usesMagpie(s.model(), s.small()))
		},
		Fields: []Field{
			{Key: "model", Label: "model", Get: s.model, Options: opts("model"), Set: func(v string) error {
				if v == "" {
					if err := s.set(map[string]any{"defaultModel": nil, "defaultVariant": nil}); err != nil {
						return err
					}
					return tidy()
				}
				v, err := openCodeRef(ocPath, "opencode", v)
				if err != nil {
					return err
				}
				kv := map[string]any{"defaultModel": v}
				// the variant was the old model's, as OpenChamber's own
				// picker has it
				if v != s.model() {
					kv["defaultVariant"] = nil
				}
				if err := s.set(kv); err != nil {
					return err
				}
				return relist()
			}},
			{Key: "small", Label: "small", Get: s.small, Options: opts("small"), Set: func(v string) error {
				if v == "" {
					if err := s.set(map[string]any{"smallModelUseDefault": nil, "smallModelOverride": nil}); err != nil {
						return err
					}
					return tidy()
				}
				v, err := openCodeRef(ocPath, "opencode", v)
				if err != nil {
					return err
				}
				if err := s.set(map[string]any{"smallModelUseDefault": false, "smallModelOverride": v}); err != nil {
					return err
				}
				return relist()
			}},
		},
	}
}

// what openchamber says after a change (notice.go)
var (
	noticeOpenchamber1 = newNotice("OpenChamber's project {project} has a default model of its own ({model}), which it uses there instead.")
	noticeOpenchamber2 = newNotice("OpenChamber takes the new model for new sessions; sessions already open keep theirs.")
)
