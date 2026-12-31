package agent

// Claude Code's Manual mode with its questions checked first by a model the
// user picked (HSILIN9527 on X; #10377, #9543, #3355): from
// claudeLocalCheckEnds a Claude Code on another vendor's model has no auto
// mode, as only Anthropic's server judges one there. In Manual mode it asks
// the person about each action it has no rule for, and tells a
// PermissionRequest hook first. The switch puts such a hook of magpie's in
// settings.json: the gateway (gateway/claude_check.go) has the model the
// auto mode field names judge the action, and answers with an allow or not
// at all, which leaves Claude Code's own question.
//
// Off until the user turns it on. On writes two things in settings.json,
// each taken out again with it: the hook, after the user's own in
// hooks.PermissionRequest, and permissions.defaultMode "default", which is
// Manual, as a terminal otherwise starts in auto mode. The hook itself is
// the record of it being on, so one taken out by hand is off. What
// `hooks` and `permissions` said before is kept in the stash as written
// (claude.check_was), so turning it off, or Disconnect, leaves the file as
// it was byte for byte where nothing else in them changed since.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/jsonc"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/jsonread"
	"github.com/yetone/magpie/internal/uncpath"
)

const (
	claudeCheckHooks = "hooks.PermissionRequest"
	claudeModePath   = "permissions.defaultMode"
	claudeManualMode = "default"
)

// what a switch that can't be turned on says
var (
	errClaudeCheckRoute  = errors.New("pick a model through magpie for Claude Code first")
	errClaudeCheckModel  = errors.New("Pick the auto mode model first: one provider's model, not a routing group or a Claude model.")
	errClaudeCheckHere   = errors.New("only the Claude Code on this computer can have its actions checked")
	noticeClaudeCheckOff = newNotice("{file} turns Claude Code's hooks off ({key}), so magpie can't check its actions.")
)

// IsClaudeCheck says url, a hook's, is the gateway's check, at whatever
// address the gateway was.
func IsClaudeCheck(url string) bool {
	return strings.HasPrefix(url, "http") && strings.HasSuffix(url, gateway.ClaudeCheckPath)
}

// IsClaudeCheckHere says url is the check at this computer's own gateway,
// where magpie writes it. The same path at another address isn't magpie's
// to vouch for: whoever answers there lets Claude Code's actions through.
func IsClaudeCheckHere(url string) bool {
	return url == gateway.URL()+gateway.ClaudeCheckPath || url == gateway.SavedURL()+gateway.ClaudeCheckPath
}

func claudeCheckOurs(h gjson.Result) bool {
	return h.Get("type").Str == "http" && IsClaudeCheck(h.Get("url").Str)
}

// claudeCheckHook is the hook as it is written now for the Claude Code at a
// place: with its own key, as Claude Code doesn't put
// ANTHROPIC_AUTH_TOKEN in a hook's header (2.1.357), so a config folder's
// check is held to the accounts the folder is.
func claudeCheckHook(at place) map[string]any {
	return map[string]any{
		"type":    "http",
		"url":     strings.TrimRight(at.gw(), "/") + gateway.ClaudeCheckPath,
		"headers": map[string]any{"Authorization": "Bearer " + at.claudeKey()},
		"timeout": gateway.ClaudeCheckTimeout,
	}
}

// claudeCheckCan says whether the Claude Code at a place can have its
// actions checked: only this computer's reads a transcript the gateway can
// read too. claude-magpie's launch file and one made for another computer
// have none.
func claudeCheckCan(at place) bool {
	return at.base == nil && at.wsl == nil && !at.gen && at.id != ClaudeLaunchID
}

// claudeCheckAt is where magpie's hook is in settings.json, as an edit path,
// "" when it isn't there.
func claudeCheckAt(path string) string {
	list, _ := edit.GetJSONRaw(path, claudeCheckHooks)
	for i, g := range gjson.Parse(list).Array() {
		for j, h := range g.Get("hooks").Array() {
			if claudeCheckOurs(h) {
				return fmt.Sprintf("%s.%d.hooks.%d", claudeCheckHooks, i, j)
			}
		}
	}
	return ""
}

// claudeCheckWas is what settings.json said before the check went in: the
// text of `hooks` and `permissions`, nil for one it didn't have.
type claudeCheckWas struct {
	Hooks       *string `json:"hooks,omitempty"`
	Permissions *string `json:"permissions,omitempty"`
}

// claudeCheck is the check of the Claude Code at a place, its settings.json
// at path; model is the auto mode field's.
type claudeCheck struct {
	at    place
	path  string
	model func() string
	// local says Claude Code here still has an auto mode check of its own
	local func() bool
}

func (c claudeCheck) key() string { return c.at.key("claude.check_was") }

func (c claudeCheck) on() bool { return claudeCheckAt(c.path) != "" }

// can says why the check can't be turned on, nil when it can.
func (c claudeCheck) can() error {
	switch {
	case !claudeCheckCan(c.at):
		return errClaudeCheckHere
	case !claudeRouted(c.at, c.path):
		return errClaudeCheckRoute
	case c.model() == "" || !gateway.ClaudeCheckable(c.model()):
		return errClaudeCheckModel
	}
	return nil
}

// stopped says what in the user's settings, or an administrator's, would
// keep Claude Code from running the hook.
func (c claudeCheck) stopped() error {
	url, _ := claudeCheckHook(c.at)["url"].(string)
	// Claude Code puts every file's allowedHttpHookUrls together
	allowed, limits := false, ""
	for i, f := range append([]string{c.path}, claudeManagedFiles()...) {
		s, err := claudeSettingsRead(f)
		if err != nil {
			return err
		}
		name := f
		if i == 0 {
			name = c.at.native(c.at.real(f))
		}
		for _, k := range []string{"disableAllHooks", "allowManagedHooksOnly"} {
			// the second is an administrator's alone
			if s.Get(k).Bool() && (i > 0 || k == "disableAllHooks") {
				return errors.New(noticeClaudeCheckOff.say("file", name, "key", k))
			}
		}
		if l := s.Get("allowedHttpHookUrls"); l.Exists() {
			limits = name
			allowed = allowed || slices.ContainsFunc(l.Array(), func(p gjson.Result) bool { return urlPattern(p.Str, url) })
		}
	}
	if limits != "" && !allowed {
		return errors.New(noticeClaudeCheckOff.say("file", limits, "key", "allowedHttpHookUrls"))
	}
	return nil
}

// urlPattern says url matches p, in which * is any run of characters.
func urlPattern(p, url string) bool {
	parts := strings.Split(p, "*")
	for i, s := range parts {
		parts[i] = regexp.QuoteMeta(s)
	}
	re, err := regexp.Compile("^" + strings.Join(parts, ".*") + "$")
	return err == nil && re.MatchString(url)
}

func (c claudeCheck) turnOn() error {
	if err := c.can(); err != nil {
		return err
	}
	if c.on() {
		return c.follow()
	}
	if err := c.stopped(); err != nil {
		return err
	}
	if m, _ := edit.GetJSONRaw(c.path, "permissions"); m != "" && !gjson.Parse(m).IsObject() {
		return fmt.Errorf("%s: permissions is not an object", c.at.native(c.at.real(c.path)))
	}
	var was claudeCheckWas
	if s, ok := edit.JSONText(c.path, "hooks"); ok {
		was.Hooks = &s
	}
	if s, ok := edit.JSONText(c.path, "permissions"); ok {
		was.Permissions = &s
	}
	b, err := json.Marshal(was)
	if err != nil {
		return err
	}
	if err := edit.AddJSONItem(c.path, claudeCheckHooks, map[string]any{"hooks": []any{claudeCheckHook(c.at)}}); err != nil {
		return err
	}
	c.at.stash(map[string]string{c.key(): string(b)})
	if m, _ := edit.GetJSON(c.path, claudeModePath); m == claudeManualMode {
		return nil
	}
	return edit.SetJSON(c.path, edit.KV{Path: claudeModePath, Value: claudeManualMode})
}

// follow writes the hook again where the gateway's address or key is
// another one by now.
func (c claudeCheck) follow() error {
	at := claudeCheckAt(c.path)
	if at == "" {
		return nil
	}
	want := claudeCheckHook(c.at)
	now, _ := edit.GetJSONRaw(c.path, at)
	h := gjson.Parse(now)
	auth, _ := want["headers"].(map[string]any)
	if h.Get("url").Str == want["url"] && h.Get("headers.Authorization").Str == auth["Authorization"] && h.Get("timeout").Int() == int64(gateway.ClaudeCheckTimeout) {
		return nil
	}
	return edit.SetJSON(c.path, edit.KV{Path: at, Value: want})
}

// turnOff takes the hook out, and puts the permission mode back as it was
// unless the user has picked another since.
func (c claudeCheck) turnOff() error {
	var was claudeCheckWas
	kept := c.at.peek(c.key())[c.key()]
	known := kept != "" && json.Unmarshal([]byte(kept), &was) == nil
	if !c.on() {
		// taken out by hand: the rest of the file is the user's as it is
		c.at.forget(c.key())
		return nil
	}
	ours := func(g gjson.Result) bool {
		hs := g.Get("hooks").Array()
		return len(hs) > 0 && !slices.ContainsFunc(hs, func(h gjson.Result) bool { return !claudeCheckOurs(h) })
	}
	if _, err := edit.DropJSONItems(c.path, claudeCheckHooks, ours); err != nil {
		return err
	}
	// one put into a group of the user's own
	for at := claudeCheckAt(c.path); at != ""; at = claudeCheckAt(c.path) {
		cut, err := edit.DropJSONItems(c.path, at[:strings.LastIndex(at, ".")], claudeCheckOurs)
		if err != nil {
			return err
		}
		if !cut {
			return fmt.Errorf("%s: magpie's hook can't be taken out", c.at.native(c.at.real(c.path)))
		}
	}
	if known {
		if err := c.putBack(was); err != nil {
			return err
		}
	}
	c.at.forget(c.key())
	return nil
}

func (c claudeCheck) putBack(was claudeCheckWas) error {
	text := func(s *string) gjson.Result {
		if s == nil {
			return gjson.Result{}
		}
		return gjson.ParseBytes(jsonc.ToJSON([]byte(*s)))
	}
	// the lists and objects made for the hook go when nothing else is in
	// them
	hooks, perms := text(was.Hooks), text(was.Permissions)
	var gone []string
	if v, _ := edit.GetJSONRaw(c.path, claudeCheckHooks); len(gjson.Parse(v).Array()) == 0 && !hooks.Get("PermissionRequest").Exists() {
		gone = append(gone, claudeCheckHooks)
	}
	if m, _ := edit.GetJSON(c.path, claudeModePath); m == claudeManualMode {
		if v := perms.Get("defaultMode"); !v.Exists() {
			gone = append(gone, claudeModePath)
		} else if v.Str != claudeManualMode {
			if err := edit.SetJSON(c.path, edit.KV{Path: claudeModePath, Value: json.RawMessage(v.Raw)}); err != nil {
				return err
			}
		}
	}
	if err := edit.DelJSON(c.path, gone...); err != nil {
		return err
	}
	for _, k := range []struct {
		key string
		was *string
	}{{"hooks", was.Hooks}, {"permissions", was.Permissions}} {
		if k.was != nil {
			if _, err := edit.PutJSONText(c.path, k.key, *k.was); err != nil {
				return err
			}
			continue
		}
		if v, _ := edit.GetJSONRaw(c.path, k.key); v != "" && gjson.Parse(v).IsObject() && len(gjson.Parse(v).Map()) == 0 {
			if err := edit.DelJSON(c.path, k.key); err != nil {
				return err
			}
		}
	}
	return nil
}

// field is the switch, on the auto mode field's model: offered once that is
// a model that can check, or while it is on. Own: only the user turns it on,
// so no profile, Reapply or restore does; Disconnect takes it out with the
// wiring (unroute in claudeAt).
func (c claudeCheck) field(settled func()) Field {
	return Field{
		Key: "action_check", Label: "action check", Quiet: true, Own: true,
		Get: func() string {
			if c.on() {
				return "on"
			}
			return ""
		},
		Set: func(v string) error {
			switch v {
			case "", "off":
				return c.turnOff()
			case "on":
				if err := c.turnOn(); err != nil {
					return err
				}
				settled()
				return nil
			}
			return fmt.Errorf("the action check is on or off, not %q", v)
		},
		Options: func(map[string]string) []Option {
			if c.on() {
				return []Option{{Value: "on", Note: c.beside()}}
			}
			switch err := c.can(); {
			case errors.Is(err, errClaudeCheckModel):
				// said where it is picked, not missing without a word
				return []Option{{Value: "", Note: err.Error()}}
			case err != nil:
				return nil
			}
			note := c.beside()
			if note == "" && !c.local() {
				note = claudeCheckOnlyUse
			}
			return []Option{{Value: "on", Note: note}}
		},
	}
}

// claudeCheckOnlyUse is said beside the switch while it is off and Claude
// Code has no local check left the model could run.
const claudeCheckOnlyUse = "Claude Code no longer has an auto mode on another vendor's model. While this is off, the model picked here isn't used."

const claudeCheckBeside = "Your settings.json has a permission hook of its own. The tools it covers aren't checked by magpie."

// beside is what the user is told when settings.json has a permission hook
// that isn't magpie's.
func (c claudeCheck) beside() string {
	if claudeAsksElse(c.path) {
		return claudeCheckBeside
	}
	return ""
}

// claudeAsksElse says the settings.json at path has a PermissionRequest hook
// that isn't magpie's.
func claudeAsksElse(path string) bool {
	list, _ := edit.GetJSONRaw(path, claudeCheckHooks)
	for _, g := range gjson.Parse(list).Array() {
		if slices.ContainsFunc(g.Get("hooks").Array(), func(h gjson.Result) bool { return !claudeCheckOurs(h) }) {
			return true
		}
	}
	return false
}

// claudeCheckFor is gateway.ClaudeCheckFor: the model the user has check the
// Claude Code whose transcript this is, or "" and why not. The transcript
// says which: Claude Code keeps it in the config folder it runs on
// (<folder>/projects/<project>/<session>.jsonl). One anywhere else is
// nobody's here.
func claudeCheckFor(transcript, cwd, tool string) (model, why string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "no home folder"
	}
	at, ok := claudePlaceOf(home, transcript)
	if !ok {
		return "", "not a session of Claude Code's here"
	}
	path := filepath.Join(at.claudeDir(), "settings.json")
	switch {
	case !claudeRouted(at, path):
		return "", "Claude Code isn't on magpie"
	case claudeCheckAt(path) == "":
		return "", "the check is off"
	}
	v, _ := edit.GetJSON(path, "env."+claudeAutoModeEnv)
	if model = claudeReadOwn(v); model == "" {
		return "", "no model is picked"
	}
	if by := claudeAsker(at.claudeDir(), cwd, tool); by != "" {
		return "", "another hook answers: " + by
	}
	return model, ""
}

// claudePlaceOf is the Claude Code on this computer whose config folder
// transcript is in.
func claudePlaceOf(home, transcript string) (place, bool) {
	if !filepath.IsAbs(transcript) || filepath.Ext(transcript) != ".jsonl" {
		return place{}, false
	}
	folder, err := filepath.EvalSymlinks(filepath.Dir(transcript))
	if err != nil {
		return place{}, false
	}
	if fi, err := os.Lstat(filepath.Join(folder, filepath.Base(transcript))); err != nil || !fi.Mode().IsRegular() {
		return place{}, false
	}
	is := func(dir string) bool {
		p, err := filepath.EvalSymlinks(filepath.Join(dir, "projects"))
		return err == nil && filepath.Dir(folder) == p
	}
	if is(appdir.ClaudeDirIn(home)) {
		return here(home), true
	}
	names, byName := claudeDirsIn(home)
	for _, n := range names {
		if is(byName[n]) {
			return place{home: home, id: "claude#" + n, dir: byName[n]}, true
		}
	}
	return place{}, false
}

// claudeManagedFiles are an administrator's settings: managed-settings.json
// and those in managed-settings.d beside it.
func claudeManagedFiles() []string {
	f := claudeManaged()
	more, _ := filepath.Glob(filepath.Join(filepath.Dir(f), "managed-settings.d", "*.json"))
	return append([]string{f}, more...)
}

// claudeSettingsMost is the largest settings file read.
const claudeSettingsMost = 64 << 20

// claudeSettingsRead is a settings file, or a plugin's; empty when it isn't
// there. An error is one that can't be read, not an empty one. It is asked
// for files in the folder a session works in, which someone else may have
// written: a pipe there would hold whoever opens it for ever.
func claudeSettingsRead(path string) (gjson.Result, error) {
	if fi, err := os.Stat(path); err == nil && (!fi.Mode().IsRegular() || fi.Size() > claudeSettingsMost) {
		return gjson.Result{}, fmt.Errorf("%s isn't a file of at most %d MB", path, claudeSettingsMost>>20)
	}
	raw, err := edit.Read(path)
	if err != nil {
		return gjson.Result{}, err
	}
	b := jsonc.ToJSON(raw)
	if len(strings.TrimSpace(string(b))) == 0 {
		return gjson.Result{}, nil
	}
	if !jsonread.ValidBytes(b) || !gjson.ParseBytes(b).IsObject() {
		return gjson.Result{}, fmt.Errorf("%s isn't valid JSON", path)
	}
	return gjson.ParseBytes(b), nil
}

// claudeAsker is the file with a PermissionRequest hook other than magpie's
// that Claude Code runs for tool too, "" with none. Claude Code takes the
// answer that comes first, so magpie's allow could come before the user's
// own hook says no: magpie leaves the action to that one. Looked at in every
// settings file that can hold one for a session in cwd and in the plugins
// that are on. A file that can't be read counts as one with a hook. Hooks
// given on the command line, by the SDK, or in a skill's or a subagent's
// front matter are in no file that says so.
func claudeAsker(dir, cwd, tool string) string {
	if !filepath.IsAbs(cwd) {
		return "an unknown folder's"
	}
	files := append([]string{filepath.Join(dir, "settings.json")}, claudeManagedFiles()...)
	project := func(d string) {
		files = append(files, filepath.Join(d, ".claude", "settings.json"), filepath.Join(d, ".claude", "settings.local.json"))
	}
	for d := filepath.Clean(cwd); ; d = filepath.Dir(d) {
		project(d)
		// a git worktree's settings.local.json is the main checkout's
		main, away := worktreeOf(d)
		if away {
			return filepath.Join(d, ".git") // not looked at: as one that can't be read
		}
		if main != "" {
			project(main)
		}
		if d == filepath.Dir(d) {
			break
		}
	}
	on := map[string]bool{} // a plugin a settings file turns on or off
	for _, f := range files {
		s, err := claudeSettingsRead(f)
		if err != nil || claudeHookCovers(s.Get("hooks"), tool) {
			return f
		}
		s.Get("enabledPlugins").ForEach(func(k, v gjson.Result) bool {
			on[k.Str] = on[k.Str] || v.Type != gjson.False
			return true
		})
	}
	record := filepath.Join(dir, "plugins", "installed_plugins.json")
	plugins, err := claudeSettingsRead(record)
	if err != nil {
		return record
	}
	by := ""
	plugins.Get("plugins").ForEach(func(id, installs gjson.Result) bool {
		if want, said := on[id.Str]; said && !want {
			return true
		}
		for _, i := range installs.Array() {
			if p := i.Get("installPath").Str; p != "" && claudePluginAsks(p, tool) {
				by = p
				return false
			}
		}
		return true
	})
	return by
}

// worktreeOf is the main checkout of the git worktree at dir, "" when dir is
// none: its .git is a file naming <main>/.git/worktrees/<name>. away is
// whether that is on a stranger's computer (uncpath.LedAway).
func worktreeOf(dir string) (main string, away bool) {
	f := filepath.Join(dir, ".git")
	if fi, err := os.Lstat(f); err != nil || !fi.Mode().IsRegular() || fi.Size() > 4096 {
		return "", false
	}
	b, _ := os.ReadFile(f)
	to, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
	if !ok {
		return "", false
	}
	if to = strings.TrimSpace(to); uncpath.LedAway(to, dir) != "" {
		return "", true
	}
	if to = filepath.FromSlash(to); !filepath.IsAbs(to) {
		to = filepath.Join(dir, to)
	}
	if trees := filepath.Dir(to); filepath.Base(trees) == "worktrees" && filepath.Base(filepath.Dir(trees)) == ".git" {
		return filepath.Dir(filepath.Dir(trees)), false
	}
	return "", false
}

// claudePluginAsks says the plugin in dir has a PermissionRequest hook for
// tool: in hooks/hooks.json, or where its plugin.json says.
func claudePluginAsks(dir, tool string) bool {
	asks := func(f string) bool {
		s, err := claudeSettingsRead(f)
		return err != nil || claudeHookCovers(s.Get("hooks"), tool)
	}
	if asks(filepath.Join(dir, "hooks", "hooks.json")) {
		return true
	}
	s, err := claudeSettingsRead(filepath.Join(dir, ".claude-plugin", "plugin.json"))
	if err != nil {
		return true
	}
	h := s.Get("hooks")
	if h.IsObject() {
		return claudeHookCovers(h, tool) || claudeHookCovers(h.Get("hooks"), tool)
	}
	for _, f := range h.Array() {
		if f.IsObject() {
			if claudeHookCovers(f, tool) || claudeHookCovers(f.Get("hooks"), tool) {
				return true
			}
		} else if f.Str != "" && asks(filepath.Join(dir, filepath.FromSlash(f.Str))) {
			return true
		}
	}
	return false
}

// claudeHookCovers says hooks, a file's by event, has a PermissionRequest
// hook other than magpie's that runs for tool and can answer (an async one
// can't).
func claudeHookCovers(hooks gjson.Result, tool string) bool {
	l := hooks.Get("PermissionRequest")
	if l.Exists() && !l.IsArray() {
		return true // no list Claude Code or magpie knows how to read
	}
	for _, g := range l.Array() {
		if !claudeMatcherCovers(g.Get("matcher").Str, tool) {
			continue
		}
		if slices.ContainsFunc(g.Get("hooks").Array(), func(h gjson.Result) bool {
			return !claudeCheckOurs(h) && !h.Get("async").Bool()
		}) {
			return true
		}
	}
	return false
}

// claudeMatcherCovers says a hook's matcher takes tool, as Claude Code reads
// one (its hooks page): empty or * is every tool, names between | or , are
// those tools, and anything else is a regular expression, JavaScript's,
// which magpie doesn't run and takes for one that covers.
func claudeMatcherCovers(m, tool string) bool {
	if m = strings.TrimSpace(m); m == "" || m == "*" {
		return true
	}
	if strings.ContainsFunc(m, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_- ,|", r))
	}) {
		return true
	}
	for _, n := range strings.FieldsFunc(m, func(r rune) bool { return r == '|' || r == ',' }) {
		n = strings.TrimSpace(n)
		switch {
		case n == tool, n == "Bash" && tool == "Monitor",
			(n == "Task" || n == "Agent") && (tool == "Task" || tool == "Agent"),
			strings.HasPrefix(n, "mcp__") && strings.HasPrefix(tool, n):
			return true
		}
	}
	return false
}
