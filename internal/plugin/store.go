// Package plugin runs OpenCode's provider plugins for magpie.
//
// A subscription a vendor may object to being used outside its own app is
// not built into magpie: a plugin signs in to it and makes its requests,
// the way OpenCode's plugins do (opencode-gemini-auth and the like), and
// magpie runs those same plugins. They are npm packages (or local files)
// written against OpenCode's plugin API (@opencode-ai/plugin, v1): their
// auth hook gives the sign-in methods and a loader whose fetch carries the
// requests, their config and provider hooks the models. magpie runs them
// under Bun, downloaded the first time a plugin is added, in one process
// (host.js) it talks to over stdin and stdout.
//
// What magpie keeps: plugins.json, the plugins and the config handed to
// them (OpenCode's, its provider section: a plugin's options); the npm
// packages under plugins/; plugin-auth.json, the sign-ins, in OpenCode's
// auth.json shape (so one can be moved between the two).
package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/beat"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
	"github.com/yetone/magpie/internal/update"
)

// Entry is one plugin the user added.
type Entry struct {
	// Spec is how it was added: an npm package (name, name@version), a git
	// repository (github:owner/repo, git+https://…) or a path to a file
	// or folder.
	Spec string `json:"spec"`
	// Off is set on a plugin the user turned off.
	Off bool `json:"off,omitempty"`
	// Options are handed to the plugin as its second argument, as
	// OpenCode's ["name", {options}] does.
	Options map[string]any `json:"options,omitempty"`
	// AutoUpdate is the user's own choice of whether magpie updates it by
	// itself: "on", "off", or "" for magpie's default (AutoUpdates).
	AutoUpdate string `json:"autoUpdate,omitempty"`
	// AddedAt is when the plugin was first added to plugins.json (UTC).
	// Preserved across updates/re-adds; empty for plugins installed before
	// this field was recorded (see InstalledAt).
	AddedAt time.Time `json:"addedAt,omitzero"`
	// Kept is set on a plugin the user keeps though it goes unused: the
	// Plugins page no longer offers to switch it off or remove it as
	// unused (Freedom on Discord, #11126).
	Kept bool `json:"kept,omitempty"`
}

// List is plugins.json.
type List struct {
	Plugins []Entry `json:"plugins"`
	// Config is OpenCode's config the plugins are handed: its provider
	// section says what a plugin reads of it
	// (provider.google.options.projectId).
	Config map[string]any `json:"config,omitempty"`
	// Prefer is the plugin the user picked for a provider id more than
	// one plugin signs in to (a plugin of their own beside a third
	// party's): provider id → that plugin's spec. Without it the last of
	// them in Plugins serves the id, as in OpenCode, except that a third
	// party's package never takes one from a community plugin (auths in
	// host.js).
	Prefer map[string]string `json:"prefer,omitempty"`
	// Left is what the plugins the user removed had of theirs, set aside
	// by package (Remove) and put back when that package is installed
	// again (add), so a plugin removed by mistake costs nothing (chen on
	// Discord). The leftKeep removed last are kept.
	Left []Left `json:"left,omitempty"`
}

// Left is a removed plugin's entry, as the user had it: its options (a
// page's own among them), on or off, its automatic updates, the provider
// ids picked for it (Prefer) and its place in the list, which is the
// sidebar's order of the plugins' pages before any drag. Package is its
// PackageName, as providers.json's pluginLeft keeps its picks.
type Left struct {
	Package    string         `json:"package"`
	Options    map[string]any `json:"options,omitempty"`
	Off        bool           `json:"off,omitempty"`
	AutoUpdate string         `json:"autoUpdate,omitempty"`
	Kept       bool           `json:"kept,omitempty"`
	Prefer     []string       `json:"prefer,omitempty"`
	At         int            `json:"at"`
}

// leftKeep is how many removed plugins' entries are kept: each holds a
// plugin's options, up to MaxOptions.
const leftKeep = 20

// setLeft sets aside e, at i in l.Plugins, as Left: one set aside before
// for its package gives way to it.
func setLeft(l *List, e Entry, i int) {
	key := PackageName(e.Spec)
	var ids []string
	for id, s := range l.Prefer {
		if s == e.Spec {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	l.Left = slices.DeleteFunc(l.Left, func(x Left) bool { return x.Package == key })
	l.Left = append(l.Left, Left{Package: key, Options: cloneMap(e.Options), Off: e.Off, AutoUpdate: e.AutoUpdate, Kept: e.Kept, Prefer: ids, At: i})
	if n := len(l.Left) - leftKeep; n > 0 {
		l.Left = slices.Delete(l.Left, 0, n)
	}
}

// takeLeft puts back what was set aside of the package pkg into e, a new
// entry of spec, and gives the place it had in l.Plugins (len, the end,
// for none). A provider id picked for another plugin since stays that
// plugin's. The record is used up: what the user sets after is theirs.
func takeLeft(l *List, e *Entry, spec, pkg string) int {
	j := slices.IndexFunc(l.Left, func(x Left) bool { return x.Package == pkg })
	if j < 0 {
		return len(l.Plugins)
	}
	x := l.Left[j]
	l.Left = slices.Delete(l.Left, j, j+1)
	if len(l.Left) == 0 {
		l.Left = nil
	}
	e.Options, e.Off, e.AutoUpdate, e.Kept = x.Options, x.Off, x.AutoUpdate, x.Kept
	for _, id := range x.Prefer {
		if _, taken := l.Prefer[id]; taken {
			continue
		}
		if l.Prefer == nil {
			l.Prefer = map[string]string{}
		}
		l.Prefer[id] = spec
	}
	return min(max(x.At, 0), len(l.Plugins))
}

var listMu sync.Mutex

// On Windows a steady stream of Load calls can keep plugins.json
// open through every rename attempt (#10207). Give a pending writer
// a turn. This is separate from listMu: a mutator reads under it.
var listIOMu sync.RWMutex

// listFileMu is held through every read a change is made from and its
// write of plugins.json (the mutators below): the gateway that runs all
// day and a magpie run from a terminal (`magpie plugin options …`, the
// plugin manager) are separate processes, and listMu never saw the other
// one, so the later whole-list write went out with what the other had
// saved since its read (#4666). Under it every change reads the file
// afresh, so both changes stand. A lock another magpie holds is waited
// for up to filelock.Wait, then gone on without, as before there was
// one; the same shape as mcpauth's fileMu.
var listFileMu = filelock.Mutex{Path: func() string { return listPath() + ".lock" }}

// bunMu is held through each bun command that changes plugins/ (add,
// update, remove). Two at once read package.json and bun.lock before
// either writes them, so one's change is lost (#2002, anganing: after an
// update, the hourly plugin updates and the moved subscriptions' ran
// together at start). The dependency a git plugin is found by is then
// gone from package.json, and the plugin can't be loaded.
var installMu sync.Mutex

// runBun runs a bun command that changes plugins/, one at a time: from
// Bun's cache when ctx is one of fetchFirst's.
func runBun(ctx context.Context, bun string, args ...string) ([]byte, error) {
	installMu.Lock()
	defer installMu.Unlock()
	mendPackageJSON()
	defer mendPackageJSON()
	mendDist(ctx, bun)
	if ok, err := fromCache(ctx, bun, args...); ok || err != nil {
		return nil, err
	}
	out, err := bunCommand(ctx, bun, Dir(), args...).CombinedOutput()
	// a dependency no plugin is installed as that Bun couldn't install
	// fails every command: taken out, and the command run again
	if err != nil && len(dropBroken(&bunRunError{err, string(out)})) > 0 {
		out, err = bunCommand(ctx, bun, Dir(), args...).CombinedOutput()
	}
	return out, err
}

// mendPackageJSON cuts what follows plugins/package.json's object off. Bun
// on Windows can write a shorter package.json over a longer one without
// truncating it (klmno1993, plugins#405: a bun remove left the old file's
// last 56 bytes after the closing brace), and every bun add after it
// fails on bun's "failed to read/parse package.json", whatever
// the plugin. The object is kept as written; the whole file is kept as
// package.json.broken. A file whose start isn't an object is left alone.
// installMu held.
func mendPackageJSON() {
	cutPackageJSON()
	// and a spec's token out of what bun keeps of it (#8194)
	leaveUsersOutOfBun()
}

// cutPackageJSON is mendPackageJSON's cut. installMu held.
func cutPackageJSON() {
	pj := filepath.Join(Dir(), "package.json")
	b, err := os.ReadFile(pj)
	if err != nil || json.Valid(b) {
		return
	}
	d := json.NewDecoder(bytes.NewReader(b))
	var obj map[string]any
	if d.Decode(&obj) != nil || obj == nil {
		return
	}
	head := append(bytes.Clone(bytes.TrimRight(b[:d.InputOffset()], " \t\r\n")), '\n')
	if !json.Valid(head) {
		return
	}
	_ = os.WriteFile(pj+".broken", b, 0o644)
	_ = edit.WriteAtomic(pj, head)
}

// Dir is the folder magpie installs npm plugins into.
func Dir() string { return filepath.Join(settings.Dir(), "plugins") }

// AuthPath is the plugins' sign-ins, OpenCode's auth.json in shape.
func AuthPath() string { return filepath.Join(settings.Dir(), "plugin-auth.json") }

// authLockStale is how long plugin-auth.json.lock is held at most: one
// older was left by a host or a magpie that died holding it.
const authLockStale = 10 * time.Second

// lockAuth takes plugin-auth.json.lock, which host.js takes too, for a
// change to plugin-auth.json read afresh under it: two hosts (one being
// restarted) and magpie never write each other's accounts away. It gives
// the unlock.
func lockAuth() func() {
	lock := AuthPath() + ".lock"
	start := time.Now()
	for {
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return func() { os.Remove(lock) }
		}
		if !os.IsExist(err) && !os.IsPermission(err) {
			return func() {} // no folder to lock in: no file to change either
		}
		if fi, err := os.Stat(lock); err == nil && time.Since(fi.ModTime()) > authLockStale || time.Since(start) > 2*authLockStale {
			os.Remove(lock)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func listPath() string { return appdir.Join(settings.Dir(), "plugins.json") }

// ListPath is plugins.json's path.
func ListPath() string { return listPath() }

// pluginsList is plugins.json as last read, with the bytes it was parsed
// from. The file is read every time: an edit that keeps the file's size and
// time (a swap of two accounts of one length, a replaced file whose time is
// put back) would be missed by a stamp, and only the parse is reused.
var pluginsList struct {
	sync.Mutex
	path string
	raw  []byte
	list List
}

// list is plugins.json, read now, with no plugins when it can't be read:
// what it gives is for a reader, and shared, never to be changed. Load
// gives the mutable copy, and LoadNow the one a change is made from.
func list() List {
	l, _ := readList()
	return l
}

// readListFile is lastgood.Read; a test makes one read of the list fail,
// as a read can that the write after it doesn't (too many files open).
var readListFile = lastgood.Read

// readList is plugins.json, read now: no plugins when it isn't there, an
// error when it is and can't be read (neither it nor its .bak, #1505).
func readList() (List, error) {
	path := listPath()
	// one a crash left all zero (#1505) is its last good generation: the
	// plugins installed are unknown, never none
	if runtime.GOOS == "windows" {
		listIOMu.RLock()
	}
	b, err := readListFile(path, lastgood.JSON)
	if runtime.GOOS == "windows" {
		listIOMu.RUnlock()
	}
	if errors.Is(err, fs.ErrNotExist) {
		return List{}, nil
	}
	if err != nil {
		// Do not cache read failures; a later call will read the file again.
		return List{}, err
	}
	pluginsList.Lock()
	defer pluginsList.Unlock()
	if pluginsList.path == path && bytes.Equal(pluginsList.raw, b) {
		return pluginsList.list, nil
	}
	var l List
	// Preserve partially decoded values on type errors, as Load has always done.
	_ = json.Unmarshal(b, &l)
	// a spec an older version kept with its token is read without it
	// (#8194); LeaveUsersOut has the file follow
	leaveUsersOut(&l)
	pluginsList.path, pluginsList.raw, pluginsList.list = path, b, l
	return l, nil
}

// Load reads plugins.json. What it gives is the caller's to change at every
// level, but a list that can't be read is given as no plugins: a change is
// made from LoadNow's.
func Load() List {
	return cloneList(list())
}

// ErrListUnreadable is plugins.json there and not read: what is installed
// is unknown, never nothing.
var ErrListUnreadable = errors.New("plugins.json can't be read")

// LoadNow is Load for a change to the list, or for a decision that
// something isn't on it: one that can't be read now is an error, never no
// plugins. An add made from that saved a list of its one plugin, every
// other the user had installed gone with nothing to say so (#8183). Each
// mutator (Add, Remove, SetOff, SetOptions) gets its own copy, so nothing
// it changes reaches what list keeps.
func LoadNow() (List, error) {
	l, err := readList()
	if err != nil {
		return List{}, fmt.Errorf("%w (%w); nothing on it was changed", ErrListUnreadable, err)
	}
	return cloneList(l), nil
}

// LoadChecked is LoadNow for a safety decision that must not mistake a
// list it couldn't fully decode for no plugins: a JSON value of the wrong
// type is ErrListUnreadable rather than an empty or partial list.
func LoadChecked() (List, error) {
	path := listPath()
	if runtime.GOOS == "windows" {
		listIOMu.RLock()
	}
	b, err := readListFile(path, lastgood.JSON)
	if runtime.GOOS == "windows" {
		listIOMu.RUnlock()
	}
	if errors.Is(err, fs.ErrNotExist) {
		return List{}, nil
	}
	if err != nil {
		return List{}, fmt.Errorf("%w (%w); nothing on it was changed", ErrListUnreadable, err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil || fields == nil {
		return List{}, fmt.Errorf("%w (the list isn't a JSON object); nothing on it was changed", ErrListUnreadable)
	}
	rawPlugins, ok := fields["plugins"]
	if !ok {
		return List{}, fmt.Errorf("%w (it has no plugins field); nothing on it was changed", ErrListUnreadable)
	}
	trimmed := bytes.TrimSpace(rawPlugins)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return List{}, fmt.Errorf("%w (its plugins field isn't a list); nothing on it was changed", ErrListUnreadable)
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(trimmed, &entries); err != nil {
		return List{}, fmt.Errorf("%w (its plugins field isn't a list); nothing on it was changed", ErrListUnreadable)
	}
	for i, rawEntry := range entries {
		var entry map[string]json.RawMessage
		if err := json.Unmarshal(rawEntry, &entry); err != nil || entry == nil {
			return List{}, fmt.Errorf("%w (plugin entry %d isn't an object); nothing on it was changed", ErrListUnreadable, i)
		}
		rawSpec, ok := entry["spec"]
		var spec string
		if !ok || json.Unmarshal(rawSpec, &spec) != nil || strings.TrimSpace(spec) == "" {
			return List{}, fmt.Errorf("%w (plugin entry %d has no valid spec); nothing on it was changed", ErrListUnreadable, i)
		}
		if rawOff, ok := entry["off"]; ok && bytes.Equal(bytes.TrimSpace(rawOff), []byte("null")) {
			return List{}, fmt.Errorf("%w (plugin entry %d has no valid off value); nothing on it was changed", ErrListUnreadable, i)
		}
	}
	var l List
	if err := json.Unmarshal(b, &l); err != nil {
		return List{}, fmt.Errorf("%w (%w); nothing on it was changed", ErrListUnreadable, err)
	}
	leaveUsersOut(&l)
	return cloneList(l), nil
}

func cloneList(l List) List {
	return List{Plugins: clonePlugins(l.Plugins), Config: cloneMap(l.Config), Prefer: maps.Clone(l.Prefer), Left: cloneLeft(l.Left)}
}

// cloneLeft copies the entries set aside, their options and picks with
// them.
func cloneLeft(ls []Left) []Left {
	if ls == nil {
		return nil
	}
	out := make([]Left, len(ls))
	for i, x := range ls {
		out[i] = x
		out[i].Options = cloneMap(x.Options)
		out[i].Prefer = slices.Clone(x.Prefer)
	}
	return out
}

// clonePlugins copies the entries, their options with them.
func clonePlugins(es []Entry) []Entry {
	if es == nil {
		return nil
	}
	out := make([]Entry, len(es))
	for i, e := range es {
		out[i] = e
		out[i].Options = cloneMap(e.Options)
	}
	return out
}

// cloneMap copies a JSON object and everything under it.
func cloneMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = cloneJSON(v)
	}
	return out
}

// cloneJSON copies a JSON value: Unmarshal into any gives only objects,
// arrays, strings, numbers, bools and nil, so this reaches every part of one.
func cloneJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return cloneMap(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cloneJSON(e)
		}
		return out
	default:
		return v
	}
}

// writeWhole writes b to p by a rename, so a magpie or the host reading
// p meanwhile reads the old file or the new one, never one half-written,
// and flushed to the disk first, so a machine that goes down meanwhile
// doesn't leave p all zero (#1505); read back with steady.ReadFile, which
// waits out the rename on Windows.
func writeWhole(p string, b []byte) error {
	return steady.WriteFile(p, b, 0o600)
}

func save(l List) error {
	if err := saveUnseen(l); err != nil {
		return err
	}
	seeList(true)
	return nil
}

// saveUnseen writes the list without acknowledging its host inputs
// A middleware-only write must compare them against the host's old view
func saveUnseen(l List) error {
	leaveUsersOut(&l) // never written with a token (#8194)
	if l.Plugins == nil {
		l.Plugins = []Entry{}
	}
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		return err
	}
	if err := lastgood.KeepEdited(listPath(), lastgood.JSON, 0o600); err != nil { // an edit by hand is theirs
		return err
	}
	// the list an older version kept with a token is the .bak now
	defer leaveUsersOutOfBak()
	defer filememo.Forget() // what follows plugins.json looks again (Written)
	defer lookAgain()
	if runtime.GOOS == "windows" {
		listIOMu.Lock()
		defer listIOMu.Unlock()
	}
	if err := writeWhole(listPath(), append(b, '\n')); err != nil {
		return err
	}
	return nil
}

// listSeen is plugins.json as this magpie last wrote or read it, and
// what of it the host is handed (hostPart)
var listSeen struct {
	sync.Mutex
	stamp string
	host  string
	set   bool
}

// seeList notes the current list and what the host loads from it
// A write between the reads must not be recorded as the host's state
// under an older stamp: the next checkList must replace that host
func seeList(set bool) {
	// magpie changed them, bun's own files with no Forget: a request under
	// way that looked before looks again
	filememo.Again()
	st := seenStamp()
	hp := hostPartOf()
	if seenStamp() != st {
		hp = ""
	}
	listSeen.Lock()
	listSeen.stamp, listSeen.host, listSeen.set = st, hp, set
	listSeen.Unlock()
}

// hostPartOf is hostPart; tests land a write between the snapshot reads
var hostPartOf = hostPart

// hostPart is what of plugins.json the host loads, as text to compare:
// the whole list, but the options of an InMagpieOnly plugin. startOn
// hands the host no such plugin, and its middleware reads its options
// again from plugins.json itself, so a change to them never replaces a
// host still answering a provider's requests (#7681). Every other field,
// one added to List later too, is compared.
func hostPart() string {
	l := Load()
	for i, e := range l.Plugins {
		if InMagpieOnly(Target(e.Spec)) {
			l.Plugins[i].Options = nil
		}
	}
	b, err := json.Marshal(l)
	if err != nil {
		return ""
	}
	return string(b)
}

// listStamp is plugins.json as it is now, and what is installed: bun's
// package.json and lockfile in Dir(), which `magpie plugin update` changes
// without touching plugins.json (#952: a terminal's update to 0.1.18 left
// the app's host answering with 0.1.17 until it was killed).
func listStamp() string { return listStampAt(Dir()) }

// listStampHeld is listStamp for a request's own asking, looked at once in
// it (filememo.Once): the host, the masking, the rule packs and the
// agents' plugins each asked, four stats a time. What compares the list
// before a step of its own with the list after it asks listStamp.
func listStampHeld() string {
	dir := Dir()
	return listHeld.Get(dir, func() string { return listStampAt(dir) })
}

var listHeld filememo.Once[string]

func listStampAt(dir string) string {
	var buf [128]byte
	b := buf[:0]
	for _, p := range [...]string{listPath(), appdir.Join(dir, "package.json"), appdir.Join(dir, "bun.lock"), appdir.Join(dir, "bun.lockb")} {
		if fi, err := os.Stat(p); err == nil {
			b = strconv.AppendInt(b, fi.ModTime().UnixNano(), 10)
			b = append(b, ' ')
			b = strconv.AppendInt(b, fi.Size(), 10)
		}
		b = append(b, ';')
	}
	return string(b)
}

// installedPart is all of a seenStamp except plugins.json's own stamp:
// bun's installed files and the files of plugins added by their paths
func installedPart(stamp string) string {
	_, rest, _ := strings.Cut(stamp, ";")
	return rest
}

// hostStale is set when another magpie changed the plugins (magpie plugin
// add, remove, update or move in a terminal while the app runs): the host
// running has the old ones loaded.
var hostStale atomic.Bool

// checkList notices plugins.json changed by another magpie, or a plugin
// added by its path edited (pathstamp.go): the host is started again with
// the plugins as they are, and the providers known meanwhile are the ones
// listed last, here or by the other magpie (keepListedMeanwhile). It says
// whether they changed.
func checkList() bool {
	st := seenStampHeld()
	listSeen.Lock()
	same := listSeen.set && listSeen.stamp == st
	listSeen.Unlock()
	if !same {
		// what the request looked at may be from before a change that is
		// noted already (KeepNoticing's, seeList's): taken for another
		// change, it would start the host again for nothing
		st = seenStamp()
	}
	return noticeList(st)
}

// noticeList is checkList with the plugins' stamp, st, read already.
func noticeList(st string) bool {
	listSeen.Lock()
	first := !listSeen.set
	moved := listSeen.set && listSeen.stamp != st
	prev, was := listSeen.stamp, listSeen.host
	listSeen.stamp, listSeen.set = st, true
	listSeen.Unlock()
	if !first && !moved {
		return false
	}
	hp := hostPartOf()
	if seenStamp() != st {
		hp = ""
	}
	listSeen.Lock()
	if listSeen.stamp == st {
		listSeen.host = hp
	}
	listSeen.Unlock()
	if first {
		return false
	}
	if installedPart(st) == installedPart(prev) && was != "" && hp == was {
		return false
	}
	keepListedMeanwhile()
	hostStale.Store(true)
	changed()
	return true
}

// KeepNoticing has a change another magpie makes to the plugins (magpie
// plugin on, off, add, remove, update, options or use in a terminal) seen
// here once it is written, as the window's own change is: the host
// started again, the providers listed anew, and the model lists agents
// keep in their own files following (OnChange). A plugin's switches
// (settings' PluginOptions) are handed to the running host instead
// (noticeOptions), as the window's switch hands them. Until something asked the
// host, nothing here looked: the first request after a terminal turned a
// plugin off and on again was answered with the models the plugin listed
// before, and the agents' files kept them (Zerlight0653 on X). The
// process serving the gateway runs it until ctx ends; every is how often
// it looks for a change the watch of plugins.json missed (bun's files
// under Dir(), a path plugin's own).
func KeepNoticing(ctx context.Context, every func() time.Duration) {
	// what an older version kept with a token, kept without it (#8194)
	LeaveUsersOut()
	for {
		// taken before the look, so a write made during it isn't missed
		written := filememo.Written()
		if noticeList(seenStamp()) || noticeOptions(ctx) {
			// listed again now, as the Plugins page asks its host at once
			Cached()
		}
		select {
		case <-ctx.Done():
			return
		case <-beat.Next(every()):
		case <-written:
		}
	}
}

// IsPath is whether spec names a file or folder rather than a package,
// as OpenCode tells them apart. A path rooted the way any system roots
// one counts on every system, since plugins.json travels between
// machines in a backup or a sync: a leading / or \ (a UNC path among
// them) on Windows as well, and a drive letter off it (#2229).
func IsPath(spec string) bool {
	return strings.HasPrefix(spec, "file://") || strings.HasPrefix(spec, ".") || strings.HasPrefix(spec, "/") || strings.HasPrefix(spec, `\`) || filepath.IsAbs(spec) || driveRooted.MatchString(spec)
}

var driveRooted = lazyre.New(`^[A-Za-z]:[\\/]`)

var pkgName = lazyre.New(`^(@[a-z0-9][a-z0-9._~-]*/)?[a-z0-9][a-z0-9._~-]*$`)

// gitSpec is a package bun fetches from a git repository, not npm:
// github:owner/repo[#ref] (gitlab: and bitbucket: alike), a git+https://,
// git+ssh://, git+file:// or git:// URL, a GitHub, GitLab or Bitbucket
// page's URL, or owner/repo, GitHub's shorthand.
var gitSpec = lazyre.New(`^(?:(?:github|gitlab|bitbucket):|git\+[a-z]+://|git://)\S+$|^https?://(?:www\.)?(?:github\.com|gitlab\.com|bitbucket\.org)/\S+$|^[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9_.-]+(?:#\S+)?$`)

// IsGit is whether spec names a git repository rather than an npm package
// or a path. The package bun installs from it is named by its own
// package.json, not by spec.
func IsGit(spec string) bool { return !IsPath(spec) && gitSpec.MatchString(spec) }

// gitName is the package bun installed from the git spec: the dependency
// of plugins/package.json bun added it as. A different ref or equivalent
// GitHub address can name it too, when only one dependency names that repo.
// An exact spec takes precedence. An unidentified dependency gives "".
func gitName(spec string) string {
	var pj struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	b, err := os.ReadFile(filepath.Join(Dir(), "package.json"))
	if err != nil || json.Unmarshal(b, &pj) != nil {
		return ""
	}
	for name, s := range pj.Dependencies {
		if sameSpec(s, spec) {
			return name
		}
	}
	gh, remote, _ := gitSource(spec)
	found := ""
	for name, s := range pj.Dependencies {
		if !IsGit(s) {
			continue
		}
		otherGH, otherRemote, _ := gitSource(WithoutUser(s))
		if gh != "" && strings.EqualFold(gh, otherGH) || remote != "" && remote == otherRemote {
			if found != "" {
				return ""
			}
			found = name
		}
	}
	return found
}

// Name is the package spec names, without its version: "@scope/x" of
// "@scope/x@1.2", the package installed from a git repository (the spec
// itself until it is), or the path.
func Name(spec string) string {
	if IsPath(spec) {
		return spec
	}
	if IsGit(spec) {
		spec = WithoutUser(spec)
		if n := gitName(spec); n != "" {
			return n
		}
		return spec
	}
	at := strings.LastIndex(spec, "@")
	if at > 0 {
		return spec[:at]
	}
	return spec
}

// Target is where the plugin is to load from: the installed package's
// folder, or the path.
func Target(spec string) string {
	if IsPath(spec) {
		p := strings.TrimPrefix(spec, "file://")
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
		return p
	}
	return filepath.Join(Dir(), "node_modules", filepath.FromSlash(Name(spec)))
}

// Add installs a plugin and adds it to the list, in place of one of the
// same package. A package is installed with its scripts left unrun. A
// community plugin's short or shown name (workbuddy, WorkBuddy) is its
// package (resolve); the entry gives the package installed.
// A git address's user part (a token typed as git+https://ghp_…@host/…)
// is left out of what is installed and kept, and one with a password is
// refused (keptSpec, #8194).
func Add(ctx context.Context, spec string) (Entry, error) {
	typed := spec
	spec, err := keptSpec(spec)
	if err != nil {
		return Entry{}, err
	}
	if spec, err = resolve(ctx, spec); err != nil {
		return Entry{}, userLeftOut(typed, err)
	}
	if err := RefuseWithdrawn(ctx, spec); err != nil {
		return Entry{}, err
	}
	e, err := add(withTyped(ctx, typed), spec, "")
	return e, userLeftOut(typed, noAnswer(ctx, spec, err))
}

// AddExact is Add of a spec that is a package's own (another computer's
// plugins.json), installed as written, never taken for a name. A user
// part a magpie before #8194 kept is left out, a password with it.
func AddExact(ctx context.Context, spec string) (Entry, error) {
	e, err := add(ctx, WithoutUser(strings.TrimSpace(spec)), "")
	return e, userLeftOut(spec, noAnswer(ctx, spec, err))
}

// add is Add, an npm package installed at the version given when there is
// one (installAt), its spec kept as given.
type holdKey struct{}

// WithHold has an add of a plugin not installed before ask hold about the
// folder it was fetched to, before it is listed or loaded: an error from
// hold takes it out again (a folder of the user's own is left as it is)
// and Add answers a *CheckHeld with that error.
func WithHold(ctx context.Context, hold func(target string) error) context.Context {
	return context.WithValue(ctx, holdKey{}, hold)
}

// CheckHeld is an add WithHold's hold stopped.
type CheckHeld struct {
	Spec string
	Err  error
}

func (h *CheckHeld) Error() string { return h.Spec + " was not installed: " + h.Err.Error() }
func (h *CheckHeld) Unwrap() error { return h.Err }

func add(ctx context.Context, spec, version string) (Entry, error) {
	spec = WithoutUser(strings.TrimSpace(spec))
	if spec == "" {
		return Entry{}, errors.New("no plugin given")
	}
	defer beingAdded(spec)()
	// the package each plugin is before the install, which may take a git
	// one's name over (one repository in place of another, or of npm's)
	before, err := LoadNow()
	if err != nil {
		return Entry{}, err
	}
	was := map[string]string{}
	for _, x := range before.Plugins {
		was[x.Spec] = Name(x.Spec)
	}
	if err := notHere(ctx, Name(spec)); err != nil {
		return Entry{}, err
	}
	if IsPath(spec) {
		t := Target(spec)
		if _, err := statAt(t, t); err != nil {
			return Entry{}, err
		}
		spec = t
	} else if IsGit(spec) {
		if err := install(ctx, spec); err != nil {
			return Entry{}, err
		}
		if Name(spec) == spec {
			return Entry{}, fmt.Errorf("bun installed %s but plugins/package.json doesn't list it", spec)
		}
	} else {
		if !pkgName.MatchString(Name(spec)) {
			return Entry{}, fmt.Errorf("%q isn't an npm package name", spec)
		}
		if Name(spec) == spec {
			spec += "@latest"
		}
		if version != "" {
			if err := installAt(ctx, Name(spec), version); err != nil {
				return Entry{}, err
			}
		} else if err := refuseLatestTooNew(spec); err != nil {
			return Entry{}, err
		} else if err := install(ctx, spec); err != nil {
			return Entry{}, err
		}
	}
	if err := notPlugin(Target(spec)); err != nil {
		// installed just now for this, and nothing loads it: taken out again
		if !IsPath(spec) && !slices.Contains(slices.Collect(maps.Values(was)), Name(spec)) {
			if bun, berr := Bun(ctx); berr == nil {
				_ = removeDep(ctx, bun, Name(spec))
			}
		}
		return Entry{}, err
	}
	if err := ensurePi(ctx, Target(spec)); err != nil {
		// nothing loads it without pi's agent: taken out again, as above
		if !IsPath(spec) && !slices.Contains(slices.Collect(maps.Values(was)), Name(spec)) {
			if bun, berr := Bun(ctx); berr == nil {
				_ = removeDep(ctx, bun, Name(spec))
			}
		}
		return Entry{}, err
	}
	// the plugin check (WithHold): read now, after bun fetched it with its
	// scripts off and before anything loads it. Only a plugin new here:
	// another version of one installed is the user's already
	if fresh := !slices.Contains(slices.Collect(maps.Values(was)), Name(spec)); fresh {
		if hold, _ := ctx.Value(holdKey{}).(func(string) error); hold != nil {
			if err := hold(Target(spec)); err != nil {
				if !IsPath(spec) {
					if bun, berr := Bun(ctx); berr == nil {
						_ = removeDep(ctx, bun, Name(spec))
					}
				}
				return Entry{}, &CheckHeld{Spec: spec, Err: err}
			}
		}
	}
	listFileMu.Lock()
	listMu.Lock()
	defer listMu.Unlock()
	defer listFileMu.Unlock()
	// read again under the lock, and never as empty: a list saved from
	// one not read would hold this plugin alone (#8183)
	l, err := LoadNow()
	if err != nil {
		return Entry{}, err
	}
	e := Entry{Spec: spec}
	name := Name(spec)
	// the plugins listed again: this one, and the one it replaces
	relist := []string{spec}
	if i := slices.IndexFunc(l.Plugins, func(x Entry) bool {
		n, ok := was[x.Spec]
		if !ok {
			n = Name(x.Spec)
		}
		return x.Spec == spec || n == name
	}); i >= 0 {
		e.Options = l.Plugins[i].Options
		// whether they turned it off, which an add never changes, and
		// whether it updates by itself
		e.Off = l.Plugins[i].Off
		e.AutoUpdate = l.Plugins[i].AutoUpdate
		e.AddedAt = l.Plugins[i].AddedAt
		e.Kept = l.Plugins[i].Kept
		// a provider id the user picked it for stays its (another version,
		// or its package from a git repository in place of npm's)
		for id, s := range l.Prefer {
			if s == l.Plugins[i].Spec {
				l.Prefer[id] = spec
			}
		}
		if l.Plugins[i].Spec != spec {
			relist = append(relist, l.Plugins[i].Spec)
		}
		l.Plugins[i] = e
	} else {
		// installed again: what the user had of it when it was removed,
		// in its old place; the date is this install's
		at := takeLeft(&l, &e, spec, PackageName(spec))
		e.AddedAt = time.Now().UTC()
		l.Plugins = slices.Insert(l.Plugins, at, e)
	}
	if err := save(l); err != nil {
		return Entry{}, err
	}
	settleWaiting()
	RestartFor(relist...)
	return e, nil
}

// indexFiles are the files a package that names none loads, as the host
// looks for them (host.js's INDEX_FILES).
var indexFiles = []string{"index.ts", "index.tsx", "index.js", "index.mjs", "index.cjs"}

// notPlugin says why the plugin at target is nothing the host can load,
// or nil: a package that names no file to import (main, exports), has no
// index file, and is neither pi's nor a middleware — a command alone
// (bin), an MCP server like magpie-x-search, is installed fine and then
// never loads (#1327). One whose main is only the command itself, npm's
// orca, is no plugin either (commandAlone).
func notPlugin(target string) error {
	st, err := statAt(target, target)
	if err != nil || !st.IsDir() || IsPi(target) {
		return nil
	}
	if Gateway(target) != "" {
		return nil
	}
	if f, _ := Middleware(target); f != "" {
		return nil
	}
	if f, _ := Agent(target); f != "" {
		return nil
	}
	if w, _ := Window(target); w != nil {
		return nil
	}
	if declared, _ := PrivacyDeclared(target); declared {
		return nil
	}
	var pkg struct {
		Name    string          `json:"name"`
		Main    string          `json:"main"`
		Exports json.RawMessage `json:"exports"`
		Bin     json.RawMessage `json:"bin"`
		Module  string          `json:"module"`
	}
	b, err := readAt(target, filepath.Join(target, "package.json"))
	if err != nil || json.Unmarshal(b, &pkg) != nil {
		return nil
	}
	for _, f := range indexFiles {
		if _, err := statAt(target, filepath.Join(target, f)); err == nil {
			return nil
		}
	}
	name := pkg.Name
	if name == "" {
		name = filepath.Base(target)
	}
	if hasHostEntry(pkg.Main, pkg.Exports) {
		if len(pkg.Bin) > 0 && string(pkg.Bin) != "null" && len(pkg.Exports) == 0 && pkg.Module == "" && commandAlone(target, b, pkg.Main) {
			return fmt.Errorf("%s isn't an OpenCode or magpie plugin: it is a command (bin), and the file it names as main exports nothing. If it is an MCP server, add it under Library › MCP servers instead", name)
		}
		return nil
	}
	why := fmt.Sprintf("%s isn't an OpenCode or magpie plugin: its package names no file to load (no main or exports in package.json, no index file)", name)
	if len(pkg.Bin) > 0 && string(pkg.Bin) != "null" {
		why += ", only a command (bin). If it is an MCP server, add it under Library › MCP servers instead"
	}
	return errors.New(why)
}

// exporting is what a file that exports anything has, however it is
// written or bundled, in any of the module systems. A "this" before a
// word is a comment's.
var exporting = lazyre.New(`\b(exports|module|define|globalThis|eval|Function)\b|\bthis(\s*[^\s\w]|\s+(instanceof|in|as)\b|\s*$)|\bexport\s*[*{/]|\bexport\s+(default|const|let|var|function|async|class|enum|abstract|namespace|import)\b`)

// commandAlone is whether the package at target, pkg its package.json, is
// surely a command and no plugin: its package.json never speaks of
// OpenCode or magpie, and the file main names, read whole, has nothing
// that could export a plugin. Anything short of that is left to the host,
// which stops a plugin that ends the process by itself (refuse in
// host.js).
func commandAlone(target string, pkg []byte, main string) bool {
	p := bytes.ToLower(pkg)
	for _, w := range []string{"opencode", "oc-plugin", "magpie"} {
		if bytes.Contains(p, []byte(w)) {
			return false
		}
	}
	f := filepath.Join(target, filepath.FromSlash(strings.TrimSpace(main)))
	st, err := statAt(target, f)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return false
	}
	b, err := readAt(target, f)
	return err == nil && len(bytes.TrimSpace(b)) > 0 && !exporting.Match(b)
}

// Update installs npm's newest version (asked now, installAt) of each npm
// plugin, and fetches each git one again. A plugin pinned to a version
// that npm has a newer one of is updated too, and unpinned, as its row's
// Update does: the page counts it in Update all, and the CLI's update
// says it installs the newest of each (ARNO on Discord: a plugin updated
// with Update all still said an update was out, pinned where it was). A
// pinned one already at npm's newest stays as its spec says. One turned
// off is left at its version and not counted in the progress, as the
// hourly update leaves it (swang20201 on X); Upgrade still updates it.
//
// updatesAtOnce are updated at a time, so one whose registry says nothing
// has the others go on beside it. When that many hear nothing from a host,
// it isn't asked for the rest.
func Update(ctx context.Context) error {
	es := slices.DeleteFunc(Load().Plugins, func(e Entry) bool { return e.Off })
	defer setUpdating(0, 0)
	setUpdating(0, len(es))
	ctx = withQuietHosts(ctx, updatesAtOnce)
	errs := make([]error, len(es))
	var wg sync.WaitGroup
	turns := make(chan struct{}, updatesAtOnce)
	var ssh sync.Mutex
	for i, e := range es {
		turns <- struct{}{}
		wg.Go(func() {
			defer func() {
				oneUpdated() // first, or the next begins with this one not counted
				<-turns
			}()
			if IsPath(e.Spec) {
				return
			}
			if overSSH(e.Spec) {
				// ssh may ask for a key's passphrase in the terminal, one
				// question at a time
				ssh.Lock()
				defer ssh.Unlock()
			}
			errs[i] = noAnswer(ctx, e.Spec, updateOne(ctx, e.Spec))
		})
	}
	wg.Wait()
	// pi, which is one for all of them, after the plugins, and once when it
	// can't be had
	var noPi error
	for i, e := range es {
		if errs[i] == nil && noPi == nil {
			noPi = ensurePi(ctx, Target(e.Spec))
			errs[i] = noPi
		}
	}
	settleWaiting()
	Restart()
	return joinUpdates(es, errs)
}

// updatesAtOnce is how many plugins Update has bun fetch at a time.
const updatesAtOnce = 4

// updateOne is Update for one plugin, its spec not a path. Tests stub it.
var updateOne = func(ctx context.Context, spec string) error {
	name, v := Name(spec), ""
	if !IsGit(spec) {
		v = newestOf(ctx, name)
	}
	switch {
	case v != "" && tooNew(name, v) != "":
		// npm's newest needs a newer magpie: the one installed stays, as
		// the hourly update leaves it
		log.Printf("the plugin %s stays at %s: %v", name, Installed(spec), refuseTooNew(name, v))
		return nil
	case v != "" && Pinned(spec):
		if !update.Newer(v, Installed(spec)) {
			return reinstall(ctx, spec)
		}
		_, err := add(ctx, name, v)
		return err
	case v != "":
		return installAt(ctx, name, v)
	}
	// a git one, or npm not answering: as its spec says
	return reinstall(ctx, spec)
}

// overSSH is whether a git spec's repository is reached with ssh.
func overSSH(spec string) bool { return strings.HasPrefix(spec, "git+ssh://") }

// updating is how far the Update running now has gone, in plugins: done
// of total, 0 of 0 while none runs. The page's Update all fills its
// banner's bottom edge with it (chen on Discord: nine plugins updating,
// and nothing but "Updating…" to go on).
var updating struct {
	sync.Mutex
	done, total int
}

func setUpdating(done, total int) {
	updating.Lock()
	updating.done, updating.total = done, total
	updating.Unlock()
}

// oneUpdated counts one plugin more as done.
func oneUpdated() {
	updating.Lock()
	updating.done++
	updating.Unlock()
}

// UpdateProgress is how many of its plugins the running Update has done,
// of how many; 0 of 0 when none runs (GET /api/plugins/progress).
func UpdateProgress() (done, total int) {
	updating.Lock()
	defer updating.Unlock()
	return updating.done, updating.total
}

// indexOf is the plugin name means in l: the one added as name exactly,
// else the one of that package. A plugin of the user's own (a folder)
// beside a third party's is each told apart by its own spec, so taking
// one away or switching it off never reaches the other.
func indexOf(l List, name string) int {
	name = WithoutUser(name)
	if i := slices.IndexFunc(l.Plugins, func(x Entry) bool { return x.Spec == name }); i >= 0 {
		return i
	}
	return slices.IndexFunc(l.Plugins, func(x Entry) bool { return Name(x.Spec) == name })
}

// Remove takes a plugin off the list (and out of plugins/). Its entry is
// set aside in the list's left, for when it is installed again.
func Remove(ctx context.Context, name string) error { return remove(ctx, name, true) }

// RemoveAll is Remove with nothing set aside: the plugin's options go too,
// the keys typed on its page among them, from plugins.json and from its
// .bak. Its sign-ins stay until the user signs out, as with Remove.
func RemoveAll(ctx context.Context, name string) error { return remove(ctx, name, false) }

func remove(ctx context.Context, name string, keep bool) error {
	listFileMu.Lock()
	listMu.Lock()
	l, err := LoadNow()
	if err != nil {
		listMu.Unlock()
		listFileMu.Unlock()
		return err
	}
	i := indexOf(l, name)
	if i < 0 {
		listMu.Unlock()
		listFileMu.Unlock()
		return fmt.Errorf("no plugin %q", name)
	}
	e := l.Plugins[i]
	if keep {
		setLeft(&l, e, i)
	} else {
		// written without them while it is still on the list: the list a
		// save replaces is its .bak, so the next one leaves them in neither,
		// and one that fails can be asked for again
		pkg := PackageName(e.Spec)
		l.Left = slices.DeleteFunc(l.Left, func(x Left) bool { return x.Package == pkg })
		l.Plugins[i].Options = nil
		if err := save(l); err != nil {
			listMu.Unlock()
			listFileMu.Unlock()
			return err
		}
	}
	l.Plugins = slices.Delete(l.Plugins, i, i+1)
	maps.DeleteFunc(l.Prefer, func(_, s string) bool { return s == e.Spec })
	err = save(l)
	listMu.Unlock()
	listFileMu.Unlock()
	if err != nil {
		return err
	}
	if !IsPath(e.Spec) {
		// another entry of the same package (a folder's spec aside) still
		// needs it
		if bun, err := Bun(ctx); err == nil && !slices.ContainsFunc(l.Plugins, func(x Entry) bool { return !IsPath(x.Spec) && Name(x.Spec) == Name(e.Spec) }) {
			_ = removeDep(ctx, bun, Name(e.Spec))
		}
	}
	RestartFor(e.Spec)
	return nil
}

// SetOff turns a plugin off or back on.
func SetOff(name string, off bool) error {
	listFileMu.Lock()
	listMu.Lock()
	defer listMu.Unlock()
	defer listFileMu.Unlock()
	l, err := LoadNow()
	if err != nil {
		return err
	}
	i := indexOf(l, name)
	if i < 0 {
		return fmt.Errorf("no plugin %q", name)
	}
	// a version flagged as malware stays off (CheckInstalled): it runs
	// again only once another version is installed
	if e := l.Plugins[i]; !off && !IsPath(e.Spec) && !IsGit(e.Spec) {
		if m, ok := flaggedInstalled(Name(e.Spec), Installed(e.Spec)); ok {
			return &MalwareError{m}
		}
	}
	l.Plugins[i].Off = off
	if err := save(l); err != nil {
		return err
	}
	RestartFor(l.Plugins[i].Spec)
	return nil
}

// Prefer has the plugin named serve provider id, which another plugin
// signs in to as well (Clash): the host runs it for id from now on, the
// other one keeping its other providers. A plugin removed takes its picks
// with it; one switched off leaves the id to the others until it is on
// again.
func Prefer(name, id string) error {
	listFileMu.Lock()
	listMu.Lock()
	defer listMu.Unlock()
	defer listFileMu.Unlock()
	l, err := LoadNow()
	if err != nil {
		return err
	}
	i := indexOf(l, name)
	if i < 0 {
		return fmt.Errorf("no plugin %q", name)
	}
	if id == "" {
		return errors.New("no provider given")
	}
	if l.Prefer == nil {
		l.Prefer = map[string]string{}
	}
	l.Prefer[id] = l.Plugins[i].Spec
	if err := save(l); err != nil {
		return err
	}
	Restart()
	return nil
}

var optionsValidators []func(target string, opts map[string]any) error

// RegisterOptionsValidator adds a subsystem's validation at initialization.
func RegisterOptionsValidator(check func(target string, opts map[string]any) error) {
	optionsValidators = append(optionsValidators, check)
}

// MaxOptions is the most a plugin's options may weigh, as compact JSON.
// Every way of setting them takes the same (a page's options.set, the
// Plugins page's Options editor, `magpie plugin options`, a backup put
// back), so none saves what another refuses. A page has no other place to
// keep what it is set up with, and 64 KiB was too little for a few long
// prompts (#5688).
const MaxOptions = 1 << 20

// OptionsTooLargeError is options over MaxOptions. Size is how much they
// weigh, 0 when the request bringing them was cut off unread.
type OptionsTooLargeError struct{ Size int }

func (e *OptionsTooLargeError) Error() string {
	if e.Size > 0 {
		return fmt.Sprintf("a plugin's options can be at most 1 MiB, and these are %.1f MiB", float64(e.Size)/(1<<20))
	}
	return "a plugin's options can be at most 1 MiB"
}

// optionsFit is whether opts are within MaxOptions, weighed as they are
// sent: compact, with < > & as written.
func optionsFit(opts map[string]any) error {
	if len(opts) == 0 {
		return nil
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(opts); err != nil {
		return err
	}
	if n := b.Len() - 1; n > MaxOptions { // Encode ends with a newline
		return &OptionsTooLargeError{Size: n}
	}
	return nil
}

// SetOptions sets the options a plugin is handed (a middleware's
// ctx.options); nil takes them away.
func SetOptions(name string, opts map[string]any) error {
	if err := optionsFit(opts); err != nil {
		return err
	}
	listFileMu.Lock()
	listMu.Lock()
	defer listMu.Unlock()
	defer listFileMu.Unlock()
	l, err := LoadNow()
	if err != nil {
		return err
	}
	i := indexOf(l, name)
	if i < 0 {
		// a short name, as the community's READMEs write it: param-override
		// for @magpie-community/middleware-param-override
		i = slices.IndexFunc(l.Plugins, func(x Entry) bool { return Called(Name(x.Spec), name) })
	}
	if i < 0 {
		return fmt.Errorf("no plugin %q", name)
	}
	target := Target(l.Plugins[i].Spec)
	for _, check := range optionsValidators {
		if err := check(target, opts); err != nil {
			return err
		}
	}
	if len(opts) == 0 {
		opts = nil
	}
	l.Plugins[i].Options = opts
	if InMagpieOnly(target) {
		// No part of this plugin runs in the host; its options are read
		// again inside magpie, without cutting calls on a replaced host
		// Other host inputs may have changed before or during this save,
		// so keep the old view until checkList has compared them
		if err := saveUnseen(l); err != nil {
			return err
		}
		checkList()
		return nil
	}
	if err := save(l); err != nil {
		return err
	}
	RestartFor(l.Plugins[i].Spec)
	return nil
}

// ShortName is a package's name without its scope and the words every
// package of its kind has: model-map for @magpie-community/middleware-model-map,
// zed for @magpie-community/opencode-zed-auth, calc for
// @magpie-community/tools-calc (so its tools are calc_eval, as from its
// folder). A plugin added from a folder is named by its path, which on
// Windows ends after a backslash.
func ShortName(pkg string) string {
	pkg = bareName(pkg)
	for _, kind := range []string{"middleware-", "opencode-", "tools-", "page-", "agent-"} {
		if strings.HasPrefix(pkg, kind) && len(pkg) > len(kind) {
			pkg = pkg[len(kind):]
			break
		}
	}
	return strings.TrimSuffix(pkg, "-auth")
}

// bareName is a package's name without its scope, or a folder's last part.
func bareName(pkg string) string {
	if i := strings.LastIndexAny(pkg, `/\`); i >= 0 {
		pkg = pkg[i+1:]
	}
	return pkg
}

// Called says whether a user's name for a plugin names this package: its
// short name, or its name without the scope, which was its short name
// before tools-, page- and agent- were taken off (agent-aider).
func Called(pkg, name string) bool {
	return name != "" && (ShortName(pkg) == name || bareName(pkg) == name)
}

// install puts an npm package into plugins/ with bun add, its scripts
// left unrun as OpenCode leaves them. A download Bun's connection lost
// is tried again, after installAgainAfter's waits: the add left nothing
// of itself (Bun 1.4.2 writes neither package.json nor bun.lock, and the
// copy installed stays), and the hourly update otherwise left the plugin
// at the version before for another hour, its row saying the new one
// "isn't installed" (plugins#2263, AlanOpsLab: "ConnectionClosed
// downloading package manifest", five times in ten days). Between tries
// installMu is free, and a ctx that ends gives the failure back. A server
// that said nothing for silentFor, at each of Bun's own tries, isn't asked
// again.
func install(ctx context.Context, spec string) error {
	err := installOnce(ctx, spec)
	for _, wait := range installAgainAfter {
		if err == nil || !downloadCut(err) || wentSilent(err) {
			return err
		}
		log.Printf("plugins: %s: a download was cut, trying again in %s: %v", spec, wait, err)
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return err
		case <-t.C:
		}
		err = installOnce(ctx, spec)
	}
	return err
}

// installAgainAfter are install's waits before it tries a cut download
// again (tests shorten them).
var installAgainAfter = []time.Duration{5 * time.Second, 20 * time.Second}

// downloadCut is whether Bun said a download failed on the way, not with
// an answer: "error: ConnectionClosed downloading package manifest <name>"
// (Bun 1.4.2, a registry that closes the connection on it), a Timeout or
// a connection refused or reset, for a manifest or a tarball. A registry's
// answer (a 404, a 401) Bun says as "GET <url> - 404", and it isn't tried
// again. Every bun run the error carries is read: the dist branch's add,
// after npm's, wraps them both.
func downloadCut(err error) bool {
	return bunSays(err, bunDownloadCut)
}

var bunDownloadCut = lazyre.New(`(?m)^\s*error: [A-Za-z][A-Za-z0-9_]* downloading (?:package manifest|tarball) `)

// installOnce is one try of install. An npm version flagged as malware,
// or one the advisories can't be asked of now, is never installed:
// refused before Bun runs when the version is known, and taken out again
// when Bun picked it (afterInstall). The one exception is a version that
// can't be checked and comes from the community repo's dist branch, not
// from npm (refuseMalware says why). Every install of an npm plugin comes
// here: the Plugins page's, an update (by hand or by itself), a moved
// subscription's, a preset's, a plugin installed again for being missing,
// pi for a pi plugin.
func installOnce(ctx context.Context, spec string) error {
	spec, vouched, err := refuseMalware(ctx, spec)
	if err != nil {
		return err
	}
	bun, err := Bun(ctx)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	// what is fetched stays in Bun's cache until it is in plugins/
	cacheUse.RLock()
	placed := sync.OnceFunc(cacheUse.RUnlock)
	defer placed()
	// the clone bun resolves a git spec through may be stale, its refs
	// still at the first install's: fetched here so a fresh resolve (an
	// add after a remove, a plugin installed again for being missing)
	// names the commit the remote is at now. Best-effort: a remote that
	// can't be reached leaves the install to what the cache has, as
	// before (#2954)
	_ = refreshGitCache(ctx, spec)
	// a git plugin plugins/ has is what its spec is there, as Bun leaves
	// it at an add; its update asks for more (reinstall)
	f, err := fetchFirst(ctx, bun, spec, vouched, goneFrom(spec) || IsGit(spec) && Name(spec) != spec)
	if err != nil {
		return err
	}
	// the package.json made for a first plugin is made under the lock
	// too: written while another bun add writes its own, it would take
	// every plugin out of it
	installMu.Lock()
	pj := filepath.Join(Dir(), "package.json")
	if _, err := os.Stat(pj); err != nil {
		// through temp and rename, as every write of it: a write cut
		// short would leave bun a package.json it can't read
		if err := edit.WriteAtomic(pj, []byte("{\n  \"name\": \"magpie-plugins\",\n  \"private\": true\n}\n")); err != nil {
			installMu.Unlock()
			return err
		}
	}
	defer installMu.Unlock()
	mendPackageJSON()
	defer mendPackageJSON()
	mendDist(ctx, bun)
	before := depsNow()
	if vouched != nil {
		return addVouched(f.ctx, bun, spec, *vouched, before, placed)
	}
	if err = f.npm; err == nil {
		err = bunAdd(f.ctx, bun, spec)
	}
	// npm's newest is asked of npm's own registry beside npmmirror
	// (fetchLatest), which may not have copied it yet: bun, installing
	// from the mirror with 「国内镜像」, then finds no such version, and the
	// add is made from npm's own
	if err != nil && mirrorBehind(err) {
		err = bunAdd(npmOwn(ctx), bun, spec)
	}
	// a @magpie-community package or version npm doesn't have (a new
	// one waits for an owner to publish it there) comes from the
	// community repo's dist branch; one Bun's minimumReleaseAge holds
	// back stays held, as the user's bunfig asks, and a bun this machine
	// can't run at all can't add it from there either
	var ue *BunUnstartableError
	// the version the add is for, when it names one: the dist branch's
	// newest when it is added from there at "latest"
	want := strings.TrimPrefix(strings.TrimPrefix(spec, Name(spec)), "@")
	if IsPath(spec) || IsGit(spec) || !exactVersion.MatchString(want) {
		want = ""
	}
	if name, version, ok := distWanted(spec); ok && err != nil && !minAge.MatchString(err.Error()) && !errors.As(err, &ue) {
		v, derr := f.addDist(ctx, bun, name, version)
		if v != "" {
			want = v
		}
		if derr != nil {
			// both wrapped: what Bun said at either try is read (failedOf)
			err = fmt.Errorf("%w (and from the community repo's dist branch: %w)", err, derr)
		} else {
			err = nil
		}
	}
	// another plugin's package Bun couldn't install, and this one in: the
	// add is done, and that plugin's row says what is wrong with it
	// (never over a copy of its own that isn't whole: Bun said
	// "installed" over it, and may have exited 0)
	if err != nil && !errors.Is(err, errDistPartial) && othersFailed(err, spec, want) {
		log.Printf("plugins: %s installed; Bun couldn't install %s: %v", spec, strings.Join(failedOf(err), ", "), err)
		err = nil
	}
	if err != nil {
		// nothing of a failed add stays: a dependency left in package.json
		// is installed again at every bun command, and no plugin lists it
		before.undo()
		return err
	}
	if err := afterInstall(ctx, bun, spec, before); err != nil {
		return err
	}
	pruneDist()
	placed()
	pruneInstallCache()
	return nil
}

// addVouched installs the community repo's own tarball for spec, whose
// npm copy the advisories couldn't be asked about, or npm doesn't give
// (refuseMalware): npm's is never added, and there is nothing to check
// after (the tarball's bytes are the ones the dist branch names, and Bun's
// copy is checked against them).
// installMu held.
func addVouched(ctx context.Context, bun, spec string, t distTarball, before depsState, placed func()) error {
	if err := t.add(ctx, bun); err != nil {
		err = fmt.Errorf("from the community repo's dist branch: %w", err)
		if errors.Is(err, errDistPartial) || !othersFailed(err, spec, t.version) {
			before.undo()
			return err
		}
		log.Printf("plugins: %s installed; Bun couldn't install %s: %v", spec, strings.Join(failedOf(err), ", "), err)
	}
	pruneDist()
	placed()
	pruneInstallCache()
	return nil
}

// bunAdd adds spec to plugins/ with bun, its scripts left unrun. keep
// are more packages the add is for (a dist tarball's: its spec is a
// path). installMu held.
//
// Bun writes the dependency into package.json before it installs, and
// exits 1 with it there when any package fails, this one or another. One
// no plugin is installed as (a failed add's, before that was put back)
// failed every add after it: taken out, and the add tried again. Here, so
// every add has it: the dist branch's too (CHENGJIAHEGOXIS on X, v0.1.4205:
// GoAnyAPI, not on npm, failed from dist over agency-agents).
func bunAdd(ctx context.Context, bun, spec string, keep ...string) error {
	err := bunAddOnce(ctx, bun, spec)
	if err != nil && len(dropBroken(err, append([]string{spec}, keep...)...)) > 0 {
		err = bunAddOnce(ctx, bun, spec)
	}
	return err
}

// mirrorBehind is whether err is bun, installing from the 「国内镜像」
// switch's npmmirror, finding no version of a package that matches what
// was asked: one npm has published and the mirror hasn't copied yet. Bun
// 1.4.5 says `No version matching "2.1.4" found for specifier "<name>"
// (but package exists)` and writes nothing.
func mirrorBehind(err error) bool {
	var re *bunRunError
	return errors.As(err, &re) && strings.Contains(ansi.ReplaceAllString(re.out, ""), "No version matching") &&
		Registry().From == FromChina
}

// bunAddOnce is one bun add in plugins/, from Bun's cache when ctx is one
// of fetchFirst's.
func bunAddOnce(ctx context.Context, bun, spec string) error {
	if ok, err := fromCache(ctx, bun, "add", "--ignore-scripts", spec); ok || err != nil {
		return err
	}
	return bunAddIn(ctx, bun, Dir(), spec)
}

// bunAddIn is a bun add of spec in the folder dir, its scripts left unrun.
func bunAddIn(ctx context.Context, bun, dir, spec string) error {
	out, err := bunCommand(ctx, bun, dir, "add", "--ignore-scripts", spec).CombinedOutput()
	if err != nil {
		if hint := missingLibs(string(out)); hint != "" {
			return fmt.Errorf("bun add %s: %s: %w", spec, hint, err)
		}
		if ue := wontLoad(bun, err); ue != nil {
			return fmt.Errorf("bun add %s: %w", spec, ue)
		}
		return &bunRunError{fmt.Errorf("bun add %s: %v: %s", spec, cantStart(bun, err), bunSaid(string(out), 6)), string(out)}
	}
	return nil
}

// installAt installs the version of the npm package given, not a tag, and
// checks it is the one installed. Asked for pkg@latest, bun resolves
// "latest" by its own config: a minimumReleaseAge in the user's bunfig
// holds back every version younger than it, and a registry of the user's
// own (an .npmrc) may not have the newest yet. Either way bun installs an
// older version and exits 0, so an update said it was done and nothing
// changed (sweanng424 on Discord: Factory stayed at 0.1.18 with 0.1.21 out,
// through restarts and the hourly updates). Asked for the version, bun
// says why it can't install it.
func installAt(ctx context.Context, pkg, version string) error {
	if err := refuseTooNew(pkg, version); err != nil {
		return err
	}
	if err := install(ctx, pkg+"@"+version); err != nil {
		// what bun said comes first: the page's status line shows the
		// start of a long message
		if m := minAge.FindStringSubmatch(err.Error()); m != nil {
			return fmt.Errorf("%s %s isn't installed yet: Bun's minimumReleaseAge (in a .bunfig.toml) holds back versions published less than %s ago, and magpie installs it once it is older (%w)", pkg, version, ageText(m[1]), err)
		}
		var said []string
		for _, l := range strings.Split(err.Error(), "\n") {
			if l = strings.TrimSpace(l); strings.HasPrefix(l, "error:") {
				said = append(said, strings.TrimSpace(strings.TrimPrefix(l, "error:")))
			}
		}
		if len(said) > 0 {
			return fmt.Errorf("%s %s isn't installed: %s (%w)", pkg, version, strings.Join(said, "; "), err)
		}
		return err
	}
	if got := Installed(pkg); got == "" || update.Newer(version, got) {
		if got == "" {
			got = "nothing"
		}
		return fmt.Errorf("bun add %s@%s installed %s", pkg, version, got)
	}
	return nil
}

// minAge is bun's word for a version its minimumReleaseAge holds back.
var minAge = lazyre.New(`minimum-release-age: (\d+) seconds`)

// ageText is a number of seconds as a reader says it: 2 days, 12 hours.
func ageText(secs string) string {
	n, err := strconv.Atoi(secs)
	switch {
	case err != nil:
		return secs + " seconds"
	case n >= 86400 && n%86400 == 0:
		return plural(n/86400, "day")
	case n >= 3600 && n%3600 == 0:
		return plural(n/3600, "hour")
	case n >= 60 && n%60 == 0:
		return plural(n/60, "minute")
	}
	return plural(n, "second")
}

func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return strconv.Itoa(n) + " " + unit + "s"
}

// newestOf is npm's newest version of the package, asked now, "" when npm
// didn't say; what it says is kept, as Info keeps it (tests stub it).
var newestOf = func(ctx context.Context, name string) string {
	c, cancel := context.WithTimeout(ctx, checkEach)
	info, err := npmAsk(c, name)
	cancel()
	if err == nil || errors.Is(err, errNotFound) {
		npmMu.Lock()
		npmCached()[name] = npmEntry{Info: info, At: time.Now(), WeeklyAt: time.Now()}
		saveNPM()
		npmMu.Unlock()
	}
	if err != nil {
		return ""
	}
	return info.Version
}

// piAgent is the package pi's extensions import pi from; the host loads
// them with it (pi.js), whichever of its names they import.
const piAgent = "@earendil-works/pi-coding-agent"

// IsPi is whether the plugin at target is pi's (a pi package or
// extension) rather than OpenCode's, as host.js's pi.js tells them.
func IsPi(target string) bool {
	st, err := statAt(target, target)
	if err != nil {
		return false
	}
	if !st.IsDir() {
		b, err := readAt(target, target)
		if err != nil {
			return false
		}
		s := string(b)
		for _, n := range []string{piAgent, "@mariozechner/pi-coding-agent"} {
			if strings.Contains(s, `"`+n+`"`) || strings.Contains(s, `'`+n+`'`) {
				return true
			}
		}
		return false
	}
	b, err := readAt(target, filepath.Join(target, "package.json"))
	if err != nil {
		return false
	}
	var pkg struct {
		Pi       any               `json:"pi"`
		Keywords []string          `json:"keywords"`
		Deps     map[string]string `json:"dependencies"`
		Peers    map[string]string `json:"peerDependencies"`
	}
	if json.Unmarshal(b, &pkg) != nil {
		return false
	}
	if _, ok := pkg.Pi.(map[string]any); ok || slices.Contains(pkg.Keywords, "pi-package") {
		return true
	}
	for _, d := range []map[string]string{pkg.Deps, pkg.Peers} {
		if _, ok := d[piAgent]; ok {
			return true
		}
		if _, ok := d["@mariozechner/pi-coding-agent"]; ok {
			return true
		}
	}
	return false
}

// ensurePi installs pi for a pi plugin that came without it (one that
// doesn't name it among what it depends on, or one on disk), as pi itself
// is what loads it.
func ensurePi(ctx context.Context, target string) error {
	if !IsPi(target) {
		return nil
	}
	if _, err := os.Stat(filepath.Join(Dir(), "node_modules", piAgent, "package.json")); err == nil {
		return nil
	}
	if _, err := statAt(target, filepath.Join(target, "node_modules", piAgent, "package.json")); err == nil {
		return nil
	}
	return install(ctx, piAgent)
}

// reinstall installs spec again: an npm one with bun add, a git one with
// bun update, which re-resolves its branch (or tag) where bun add keeps
// the one bun.lock has — through bun's cache's clone of the repository,
// whose refs refreshGitCache fetches first (#2954).
func reinstall(ctx context.Context, spec string) error {
	name := Name(spec)
	if !IsGit(spec) || name == spec {
		return install(ctx, spec)
	}
	bun, err := Bun(ctx)
	if err != nil {
		return err
	}
	// the update is to install what the repository is at now, which bun
	// can only resolve through a clone whose refs are current: without
	// the fetch it re-resolved the commit the lock already had and still
	// said it had installed
	if err := refreshGitCache(ctx, spec); err != nil {
		return err
	}
	was := GitCommit(spec)
	f, err := fetchFirst(ctx, bun, spec, nil, goneFrom(spec))
	if err != nil {
		return err
	}
	out, err := runBun(f.ctx, bun, "update", "--ignore-scripts", name)
	if err != nil {
		var re *bunRunError
		if errors.As(err, &re) {
			return err // the fetch's (wanted.only)
		}
		if hint := missingLibs(string(out)); hint != "" {
			return fmt.Errorf("bun update %s: %s: %w", name, hint, err)
		}
		if ue := wontLoad(bun, err); ue != nil {
			return fmt.Errorf("bun update %s: %w", name, ue)
		}
		return fmt.Errorf("bun update %s: %v: %s", name, cantStart(bun, err), bunSaid(string(out), 6))
	}
	// what the checks saw the repository at (the page's, before the
	// reader pressed update) is what the update was to install: bun
	// exiting 0 has meant the old commit stayed before, and the reader is
	// to hear so rather than be told the update is done (#2954). One
	// that moved has installed what bun resolved, newer than the answer
	// when the repository moved on after it (#4802): it isn't told it
	// stayed because the repository couldn't be asked again.
	if head := GitHeadCached(spec); head != "" && GitBehind(spec, head) {
		// the answer stood for a while: the repository may have moved on
		// again since, so it is asked now before this is reported
		if now, err := GitHead(ctx, spec, true); err == nil && now != "" {
			head = now
		}
		if GitBehind(spec, head) && SameCommit(GitCommit(spec), was) {
			return fmt.Errorf("bun update %s left it at %s, though its repository is at %s", name, short(GitCommit(spec)), short(head))
		}
	}
	return nil
}

// bunSaid is what a failed bun command said, for its error: every line
// that says what failed, and its last n lines. Its last lines alone hid
// it: Bun names the package it couldn't install before "Saved lockfile",
// the added package and its summary, so "Failed to install 1 package"
// came with no word of which (CHENGJIAHEGOXIS on X, v0.1.4210). Blank
// lines are left out.
func bunSaid(s string, n int) string {
	s = ansi.ReplaceAllString(strings.ReplaceAll(s, "\r\n", "\n"), "")
	var ls []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimRight(l, " \t\r"); strings.TrimSpace(l) != "" {
			ls = append(ls, l)
		}
	}
	var out []string
	said := 0
	for i, l := range ls {
		switch {
		case i >= len(ls)-n:
			out = append(out, l)
		case said < 8 && bunFailLine.MatchString(l):
			out = append(out, l)
			said++
		}
	}
	return strings.Join(out, "\n")
}

// bunFailLine is a line of Bun's output that says something failed.
var bunFailLine = lazyre.New(`(?i)\b(?:error|failed|unexpected|refusing|permission denied)\b|^E[A-Z]{2,}\b`)

func lastLines(s string, n int) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.Join(ls, "\n")
}

func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	return proc.CommandContext(ctx, name, args...)
}

// env is the plugins' environment: magpie's, with its proxy.
func env() []string { return netproxy.Env(os.Environ()) }

// dlEnv is env for a program that downloads plugins (bun add, update and
// remove, git): plugin downloads' proxy where Settings sets one
// (netproxy.EnvDownloads), never the one a plugin's requests take.
func dlEnv() []string { return netproxy.EnvDownloads(os.Environ()) }

// InstalledAt is a best-effort install time for a plugin whose Entry.AddedAt
// wasn't recorded yet: the older of its target folder/file and package.json
// mtime. Zero when unavailable.
func InstalledAt(spec string) time.Time {
	t := Target(spec)
	if t == "" {
		return time.Time{}
	}
	var best time.Time
	for _, p := range []string{t, filepath.Join(t, "package.json")} {
		if info, err := os.Stat(p); err == nil {
			mt := info.ModTime().UTC()
			if !mt.IsZero() && (best.IsZero() || mt.Before(best)) {
				best = mt
			}
		}
	}
	return best
}

// Version is the version of the package spec installed (or checked out
// at its path), "" when there is none.
func Version(spec string) string {
	target := Target(spec)
	dir := target
	if fi, err := statAt(target, dir); err == nil && !fi.IsDir() {
		dir = filepath.Dir(dir)
	}
	var pj struct {
		Version string `json:"version"`
	}
	if b, err := readAt(target, filepath.Join(dir, "package.json")); err == nil && json.Unmarshal(b, &pj) == nil {
		return pj.Version
	}
	return ""
}

// PackageName is the npm package spec is: its name, or, for a plugin added
// from a folder or file (a checkout of it), the name its package.json gives.
func PackageName(spec string) string {
	if !IsPath(spec) {
		return Name(spec)
	}
	target := Target(spec)
	dir := target
	if fi, err := statAt(target, dir); err == nil && !fi.IsDir() {
		dir = filepath.Dir(dir)
	}
	var pj struct {
		Name string `json:"name"`
	}
	if b, err := readAt(target, filepath.Join(dir, "package.json")); err == nil && json.Unmarshal(b, &pj) == nil && pj.Name != "" {
		return pj.Name
	}
	return spec
}
