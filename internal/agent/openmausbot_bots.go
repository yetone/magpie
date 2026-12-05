package agent

// A bot of OpenMausBot's keeps its model as a choice of engine, model and
// reasoning ({instanceId, model, effort?, variant?}, ModelSelection in
// packages/phone-protocol/src/wire.ts at 8eb147a) in its data folder: the
// bot's own (modelSelection), its backups (fallback) and a thread's
// (tasks[].modelSelection) in bots.json, a list of bots, a routine's
// (routines[].modelSelection) in routines.json, and in config.json the
// default for new bots (defaultModelSelection,
// newBotDefaults.profile.modelSelection) and automatic recovery's backup
// (automaticRecovery.backup).
//
// A bot picked on magpie's engine while it was a Claude endpoint saved
// Claude Code's spelling: an effort (the claude driver offers low, medium,
// high, xhigh and max, drivers/claude.ts) and a 1M model marked [1m].
// Once magpie's engine is OpenAI-compatible (openmausbot.go), that driver
// offers no effort at all, so every turn of such a bot failed with
// `effort "high" is not offered by this bot's engine` (server/index.ts),
// and its models are the ids /v1 serves, in managedModels (a user on X,
// 0.1.5136). It takes reasoning as a variant instead: with managedModels
// and no reasoningEfforts each model offers low, medium, high, xhigh and
// max (drivers/compat-reasoning.ts's MANUAL_CHOICES), sent as
// reasoning_effort.
//
// So a choice on magpie's engine, while that engine is OpenAI-compatible,
// is moved over: its effort becomes the variant of the same name (one with
// no such variant, or with a variant already, is dropped, which leaves the
// level to the model's default) and its model becomes the id the engine
// lists for it. A model the engine lists none for is left as it is, and so
// is every other choice, every other bot and every other field.
//
// Once magpie's engine is a Claude endpoint again (OpenMausBot has a claude
// to run), they are moved back: the claude driver offers no variant, so a
// choice with one failed with "model variants are not offered by this
// bot's engine". A variant becomes the effort of the same name (one with
// none such, or with an effort already, is dropped), and a model the
// endpoint doesn't list becomes Claude Code's spelling of it where the
// endpoint lists that.
//
// OpenMausBot holds its bots in memory and writes these files whole from
// that copy (registry-store.ts), so they are written only while it isn't
// running (ombBotsHeld): one written while it runs would be written back
// over, and a change of its made between magpie's read and write lost.
// While it runs with choices to move, its Agents row offers the Restart
// (AppBehind), which moves them once it has quit and before it opens again
// (appQuitDone).

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// ombBotFiles are OpenMausBot's files that hold a model choice of a bot's.
var ombBotFiles = []string{"bots.json", "routines.json", "config.json"}

// ombVariants are the reasoning variants OpenMausBot's OpenAI-compatible
// driver offers a model in managedModels: the levels its claude driver
// offered as efforts, by the same names.
var ombVariants = []string{"low", "medium", "high", "xhigh", "max"}

// ombBotsHeld says OpenMausBot may be running, so its bots' files are
// left alone: Running, which says yes on Windows, where it can't tell. A
// var so tests say.
var ombBotsHeld = func() bool { return Running(ombProc...) }

// ombMovedModels maps each model id magpie's Claude endpoint listed
// (ombModels: Claude Code's spelling, a 1M one marked [1m]) to the id its
// OpenAI-compatible engine lists for it (ombAPIModels).
func ombMovedModels() map[string]string {
	mark := claude1MFor("openmausbot")
	out := map[string]string{}
	for _, m := range sharedModels("openmausbot") {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		for _, old := range []string{provider.ClaudeSpelled(mark(m.ID)), provider.ClaudeSpelled(m.ID), mark(m.ID)} {
			if _, ok := out[old]; !ok && old != id {
				out[old] = id
			}
		}
	}
	return out
}

// ombModelFor is the id among api for model, saved under the Claude
// endpoint; model itself when api has it or has none for it.
func ombModelFor(model string, api []string, moved map[string]string) string {
	if slices.Contains(api, model) {
		return model
	}
	if m, ok := moved[model]; ok && slices.Contains(api, m) {
		return m
	}
	bare := strings.TrimSuffix(model, "[1m]")
	for _, m := range []string{provider.ClaudeRead(bare), bare} {
		if slices.Contains(api, m) {
			return m
		}
	}
	return model
}

// ombBackModels maps each model id magpie's OpenAI-compatible engine lists
// (ombAPIModels) to Claude Code's spelling of it, which its Claude endpoint
// lists (ombModels).
func ombBackModels() map[string]string {
	mark := claude1MFor("openmausbot")
	out := map[string]string{}
	for _, m := range sharedModels("openmausbot") {
		id := strings.TrimSpace(m.ID)
		if to := provider.ClaudeSpelled(mark(m.ID)); id != "" && to != id {
			if _, ok := out[id]; !ok {
				out[id] = to
			}
		}
	}
	return out
}

// ombClaudeChoice is sel, a model choice's raw JSON object, as the Claude
// endpoint listing listed takes it, with its members in their order; ""
// when it isn't on magpie's engine or needs no change.
func ombClaudeChoice(sel gjson.Result, listed []string, back map[string]string) string {
	if !sel.IsObject() || sel.Get("instanceId").String() != magpieID {
		return ""
	}
	effort, variant := sel.Get("effort"), sel.Get("variant")
	model := sel.Get("model")
	to := model.String()
	if model.Type == gjson.String && !slices.Contains(listed, to) {
		if m, ok := back[to]; ok && slices.Contains(listed, m) {
			to = m
		}
	}
	if !variant.Exists() && (model.Type != gjson.String || to == model.String()) {
		return ""
	}
	var parts []string
	sel.ForEach(func(k, v gjson.Result) bool {
		switch k.String() {
		case "model":
			if model.Type == gjson.String {
				parts = append(parts, k.Raw+":"+jsonText(to))
				return true
			}
		case "variant":
			if e := v.String(); v.Type == gjson.String && !effort.Exists() && slices.Contains(ombVariants, e) {
				parts = append(parts, `"effort":`+jsonText(e))
			}
			return true
		}
		parts = append(parts, k.Raw+":"+v.Raw)
		return true
	})
	return "{" + strings.Join(parts, ",") + "}"
}

// ombChoice is sel, a model choice's raw JSON object, as the
// OpenAI-compatible engine takes it, with its members in their order; ""
// when it isn't on magpie's engine or needs no change.
func ombChoice(sel gjson.Result, api []string, moved map[string]string) string {
	if !sel.IsObject() || sel.Get("instanceId").String() != magpieID {
		return ""
	}
	effort, variant := sel.Get("effort"), sel.Get("variant")
	model := sel.Get("model")
	to := model.String()
	if model.Type == gjson.String {
		to = ombModelFor(model.String(), api, moved)
	}
	if !effort.Exists() && (model.Type != gjson.String || to == model.String()) {
		return ""
	}
	var parts []string
	sel.ForEach(func(k, v gjson.Result) bool {
		switch k.String() {
		case "model":
			if model.Type == gjson.String {
				parts = append(parts, k.Raw+":"+jsonText(to))
				return true
			}
		case "effort":
			if e := v.String(); v.Type == gjson.String && !variant.Exists() && slices.Contains(ombVariants, e) {
				parts = append(parts, `"variant":`+jsonText(e))
			}
			return true
		}
		parts = append(parts, k.Raw+":"+v.Raw)
		return true
	})
	return "{" + strings.Join(parts, ",") + "}"
}

// jsonText is s as a JSON string, as JSON.stringify writes it (no HTML
// escapes).
func jsonText(s string) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.Encode(s)
	return strings.TrimSpace(b.String())
}

// ombBotsFixed is raw, OpenMausBot's file named name, with every model
// choice as fix has it (ombChoice, ombClaudeChoice: "" for no change), the
// rest byte for byte as it was; nil when nothing changes, or when raw
// can't be read as that file (unknown, so left alone).
func ombBotsFixed(name string, raw []byte, fix func(gjson.Result) string) []byte {
	if !json.Valid(raw) {
		return nil
	}
	root := gjson.ParseBytes(raw)
	var sels []gjson.Result
	// member is obj's member key, its Index in raw (ForEach's, which a
	// Get on a member's own Raw wouldn't be)
	member := func(obj gjson.Result, key string, each func(gjson.Result)) {
		obj.ForEach(func(k, v gjson.Result) bool {
			if k.String() == key {
				each(v)
			}
			return true
		})
	}
	items := func(arr gjson.Result, each func(gjson.Result)) {
		if !arr.IsArray() {
			return
		}
		arr.ForEach(func(_, v gjson.Result) bool { each(v); return true })
	}
	add := func(v gjson.Result) { sels = append(sels, v) }
	switch name {
	case "bots.json":
		if !root.IsArray() {
			return nil
		}
		items(root, func(bot gjson.Result) {
			if !bot.IsObject() {
				return
			}
			member(bot, "modelSelection", add)
			member(bot, "fallback", func(f gjson.Result) { items(f, add) })
			member(bot, "tasks", func(ts gjson.Result) {
				items(ts, func(t gjson.Result) {
					if t.IsObject() {
						member(t, "modelSelection", add)
					}
				})
			})
		})
	case "routines.json":
		if !root.IsObject() {
			return nil
		}
		member(root, "routines", func(rs gjson.Result) {
			items(rs, func(r gjson.Result) {
				if r.IsObject() {
					member(r, "modelSelection", add)
				}
			})
		})
	case "config.json":
		if !root.IsObject() {
			return nil
		}
		member(root, "defaultModelSelection", add)
		member(root, "automaticRecovery", func(r gjson.Result) {
			if r.IsObject() {
				member(r, "backup", add)
			}
		})
		member(root, "newBotDefaults", func(d gjson.Result) {
			if d.IsObject() {
				member(d, "profile", func(p gjson.Result) {
					if p.IsObject() {
						member(p, "modelSelection", add)
					}
				})
			}
		})
	default:
		return nil
	}
	out := raw
	changed := false
	// from the end, so each Index still points where it did
	for i := len(sels) - 1; i >= 0; i-- {
		s := sels[i]
		with := fix(s)
		if with == "" || s.Index <= 0 || !bytes.Equal(raw[s.Index:s.Index+len(s.Raw)], []byte(s.Raw)) {
			continue
		}
		out = append(append(append([]byte(nil), out[:s.Index]...), with...), out[s.Index+len(s.Raw):]...)
		changed = true
	}
	if !changed || !json.Valid(out) {
		return nil
	}
	return out
}

// ombBotsWanted is each of OpenMausBot's bot files in dir that has a
// choice to move to magpie's engine at path, as the driver it is on now
// takes it, as it is to be written. A file that can't be read or parsed is
// left out.
func ombBotsWanted(path, dir string) map[string][]byte {
	driver := ombDriver(path)
	if driver != ombAPIDriver && driver != "claudeAgent" {
		return nil
	}
	listed := ombSaved(path)
	if len(listed) == 0 {
		return nil
	}
	var fix func(gjson.Result) string
	out := map[string][]byte{}
	for _, name := range ombBotFiles {
		f := filepath.Join(dir, name)
		raw, err := os.ReadFile(f)
		if err != nil || !bytes.Contains(raw, []byte(`"`+magpieID+`"`)) {
			continue
		}
		if fix == nil {
			if driver == ombAPIDriver {
				moved := ombMovedModels()
				fix = func(s gjson.Result) string { return ombChoice(s, listed, moved) }
			} else {
				back := ombBackModels()
				fix = func(s gjson.Result) string { return ombClaudeChoice(s, listed, back) }
			}
		}
		if b := ombBotsFixed(name, raw, fix); b != nil {
			out[f] = b
		}
	}
	return out
}

// ombMoveBots writes the bots' choices on magpie's engine at path over to
// it (ombBotsWanted), each file through a temp file and a rename. The
// caller knows OpenMausBot isn't running.
func ombMoveBots(path, dir string) error {
	var errs []error
	for f, b := range ombBotsWanted(path, dir) {
		if err := edit.WriteAtomic(f, b); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	ombPendingSeen.forget()
	return errors.Join(errs...)
}

// ombMoveBotsIdle is ombMoveBots while OpenMausBot isn't running.
func ombMoveBotsIdle(path, dir string) error {
	if !ombBotsPending(path, dir) || ombBotsHeld() {
		return nil
	}
	return ombMoveBots(path, dir)
}

// ombPendingSeen holds what ombBotsPending last read, by the files' sizes
// and times and the engine's list: the Agents page asks AppBehind on
// every poll, and bots.json holds every thread of every bot.
var ombPendingSeen ombSeen

type ombSeen struct {
	mu  sync.Mutex
	key string
	was bool
}

func (s *ombSeen) forget() { s.mu.Lock(); s.key = ""; s.mu.Unlock() }

// ombBotsPending says a bot's choice in dir is still to be moved to
// magpie's engine at path.
func ombBotsPending(path, dir string) bool {
	driver := ombDriver(path)
	if driver != ombAPIDriver && driver != "claudeAgent" {
		return false
	}
	var key strings.Builder
	key.WriteString(path + "\n" + driver + "\n" + strings.Join(ombSaved(path), "\n"))
	for _, name := range ombBotFiles {
		if st, err := os.Stat(filepath.Join(dir, name)); err == nil {
			key.WriteString("\n" + name + " " + st.ModTime().Format(time.RFC3339Nano) + " " + strconv.FormatInt(st.Size(), 10))
		}
	}
	ombPendingSeen.mu.Lock()
	defer ombPendingSeen.mu.Unlock()
	if ombPendingSeen.key == key.String() {
		return ombPendingSeen.was
	}
	was := len(ombBotsWanted(path, dir)) > 0
	ombPendingSeen.key, ombPendingSeen.was = key.String(), was
	return was
}
