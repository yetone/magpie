package agent

// CodeBuddy Code (Tencent's CLI, npm @tencent-ai/codebuddy-code: codebuddy,
// cbc) is one package for the international edition (codebuddy.ai) and the
// China one (codebuddy.cn, CODEBUDDY_INTERNET_ENVIRONMENT=internal). Both
// take models of one's own from ~/.codebuddy/models.json
// ($WORKBUDDY_CONFIG_DIR, then $CODEBUDDY_CONFIG_DIR, if set: 2.191's
// CustomModelsProductProvider), in WorkBuddy's format (workbuddy.go):
//
//	{"models":[{"id":"deepseek/pro","name":…,"vendor":"magpie",
//	  "apiKey":"magpie-codebuddy","url":"http://127.0.0.1:3425/v1/chat/completions",
//	  "maxInputTokens":…,"maxOutputTokens":…,"supportsToolCall":true,…}],
//	 "availableModels":[…]}
//
// and pick up a change to it without a restart. Such a model needs no
// CodeBuddy sign-in: the CLI asks url for it under Bearer apiKey. The model
// a session starts on is settings.json's "model" (an id from that list,
// bare or as /model saves it, custom-local:<id>; or one of CodeBuddy's
// own), read when a session starts. Its requests say
// "CLI/<ver> CodeBuddy/<ver>", so they are told apart by their key.
//
// The CodeBuddy IDE (CodeBuddy.app and CodeBuddy CN.app, 4.12.2; see
// desktopApps) reads the same file: its genie extension's
// CustomModelsProductProvider loads ~/.codebuddy/models.json's "models"
// (an entry with no string id or url is skipped) and "availableModels",
// watches the file and syncs its model list on a change, and lists each one
// in its own model picker. It needs no CLI, so one row, CodeBuddy, stands
// for both (bjzhangwn on X: only the CLI was supported, not the IDE). The
// IDE does not read settings.json's "model": its model is picked in the IDE.
//
// CodeBuddy CN 5.0.0's customModelsUserConfigPath, as the CLI's, takes
// models.json from WORKBUDDY_CONFIG_DIR before CODEBUDDY_CONFIG_DIR, then
// <home>/.codebuddy (#9722, Erfan817). settings.json stays in CodeBuddy's
// own folder, CODEBUDDY_CONFIG_DIR or ~/.codebuddy, where the CLI reads it:
// WORKBUDDY_CONFIG_DIR's settings.json is WorkBuddy's. A models.json in
// WorkBuddy's folder is WorkBuddy's too, the one its row writes, so CodeBuddy
// writes it as WorkBuddy's row does (codebuddyIn's writer): one list, one
// key, and neither row writes its models over the other's.

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
)

func codebuddy(home string) *Agent { return codebuddyIn(here(home)) }

// codebuddyIn is CodeBuddy Code at a place: this machine's home, or a WSL
// distro's (see wsl.go), where neither config-dir variable is read and its
// models name the gateway as the distro reaches it, with the key it takes
// from there.
func codebuddyIn(at place) *Agent {
	// CodeBuddy's own folder, where its settings.json is
	dir := strings.TrimSpace(at.getenv("CODEBUDDY_CONFIG_DIR"))
	if dir == "" {
		dir = at.join(".codebuddy")
	}
	// the folder of the models.json it lists: WORKBUDDY_CONFIG_DIR's first
	wb := strings.TrimSpace(at.getenv("WORKBUDDY_CONFIG_DIR"))
	models := cmp.Or(wb, dir)
	path := filepath.Join(models, "models.json")
	// writer is whose models.json it is: WorkBuddy's where it is in
	// WorkBuddy's folder, WORKBUDDY_CONFIG_DIR or ~/.workbuddy, written as
	// WorkBuddy's row writes it, so a sync of either row leaves the other's
	// entries as they are; else CodeBuddy's, with its own key
	writer := "codebuddy"
	if wb != "" || at.spell == nil && sameFolder(dir, at.join(".workbuddy")) {
		writer = "workbuddy"
	}
	write := func(on bool) error { return buddyWriteAt(path, writer, on, at) }
	// entryID is the id one of magpie's models has in models.json, and
	// refOf the model an id there is: its catalog id, or for WorkBuddy's
	// list the name buddyIDs gives it as its id
	idsOf := func() ([]catalog.Model, func(catalog.Model) string) {
		ms := sharedModels(writer)
		return ms, buddyIDs(writer, ms, at.base != nil)
	}
	entryID := func(ref string) string {
		ms, id := idsOf()
		if i := slices.IndexFunc(ms, func(m catalog.Model) bool { return m.ID == ref }); i >= 0 {
			return id(ms[i])
		}
		return ref
	}
	refOf := func(v string) string {
		ms, id := idsOf()
		if i := slices.IndexFunc(ms, func(m catalog.Model) bool { return id(m) == v }); i >= 0 {
			return ms[i].ID
		}
		return v
	}
	settings := filepath.Join(dir, "settings.json")
	model := func() string { v, _ := edit.GetJSON(settings, "model"); return v }
	// ours is whether id is one of magpie's models in models.json, by its
	// id there or as CodeBuddy's /model saves it (codebuddyLocal)
	ours := func(id string) bool {
		id = strings.TrimPrefix(id, codebuddyLocal)
		d, _ := workbuddyRead(path)
		return slices.ContainsFunc(d.models, func(raw json.RawMessage) bool { e, ok := workbuddyMine(raw); return ok && e.ID == id })
	}
	// joined: magpie's models are in models.json, so in CodeBuddy's /model
	// (and the IDE's picker) whichever model settings.json starts on
	joined := func() bool { return workbuddyWired(path) }
	// the IDE alone is CodeBuddy here, its CLI not installed
	ide := func() bool { return at.spell == nil && (&Agent{ID: "codebuddy"}).HasApp() }
	return &Agent{
		ID: "codebuddy", Name: "CodeBuddy", Icon: "codebuddy-color", Aliases: []string{"codebuddy-code", "cbc"},
		UA: []string{"codebuddy"}, Spelled: prefixed,
		Bin: "codebuddy", Dir: dir, Path: path, sign: ide,
		Sync: func() error {
			if !workbuddyWired(path) {
				return nil
			}
			return write(true)
		},
		// a model of CodeBuddy's own picked with /model leaves magpie's in
		// its list beside it: still connected, as dsh and Kimi Code are
		// (CyberCaius on Discord: the row said Not connected)
		Joined: joined,
		// connected so, Disconnect takes magpie's models out and leaves the
		// model picked in CodeBuddy; one of magpie's goes by the model field
		Unwire: func() error {
			if m := model(); !joined() || m != "" && ours(m) {
				return nil
			}
			return write(false)
		},
		Notice: func() string {
			var notes []string
			if writer == "workbuddy" {
				notes = append(notes, noticeCodebuddyShared.String())
			}
			if Running(`(^|/)(codebuddy|cbc|codebuddy-code)( |$)`) {
				notes = append(notes, noticeCodebuddy.String())
			}
			return strings.Join(notes, " ")
		},
		Fields: []Field{{
			Key: "model", Label: "model",
			Get: func() string {
				m := model()
				if m != "" && ours(m) {
					return magpieID + "/" + refOf(strings.TrimPrefix(m, codebuddyLocal))
				}
				return m
			},
			Set: func(v string) error {
				if ref, ok := strings.CutPrefix(v, magpieID+"/"); ok && isMagpie(ref) {
					if err := write(true); err != nil {
						return err
					}
					return edit.SetJSON(settings, edit.KV{Path: "model", Value: entryID(ref)})
				}
				// one of CodeBuddy's own: the model alone moves, magpie's stay
				// in /model beside it (joined), as a pick there leaves them
				if v != "" {
					return edit.SetJSON(settings, edit.KV{Path: "model", Value: v})
				}
				// Default: CodeBuddy as installed, magpie's models out
				if err := write(false); err != nil {
					return err
				}
				return edit.DelJSON(settings, "model")
			},
			Options: func(cur map[string]string) []Option {
				var out []Option
				if v := cur["model"]; v != "" && !usesMagpie(v) {
					out = append(out, Option{Value: v, Icon: modelIcon("", v)})
				}
				return withVia(out, "codebuddy", magpieID+"/")
			},
		}},
	}
}

// codebuddyLocal is how CodeBuddy Code names a model of models.json in its
// /model: 2.188.1 gives each entry the id "custom-local:<id>" (its
// CustomModelIdPrefix product feature, on in every product.json it ships),
// keeping <id> as an alias, and /model saves that id in settings.json's
// "model". magpie writes the bare id, which CodeBuddy takes by the alias.
const codebuddyLocal = "custom-local:"

// what codebuddy says after a change (notice.go)
var (
	noticeCodebuddy       = newNotice("CodeBuddy Code reads its model when a session starts — restart open codebuddy sessions, or run /clear in them, to use this.")
	noticeCodebuddyShared = newNotice("CodeBuddy lists the models in WorkBuddy's models.json here, so it is on magpie exactly while WorkBuddy is.")
)
