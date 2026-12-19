package agent

// Codex's background compaction (0.163 on, #2490): with
// [features.async_compaction] enabled, Codex sends a compaction_trigger of
// its own while a turn goes on, once the conversation is past
// model_async_compact_threshold_percent of the model's window (in that
// table; one at the top level is not read), and takes the summary in at the
// turn's next step. It starts one only on a provider whose
// capabilities.remote_compaction is "v2", which Codex gives OpenAI's own and
// Azure alone: on magpie's [model_providers.magpie] it never ran until that
// was written there too. magpie's gateway answers the trigger as it does
// Codex's own compaction (codexCompact, or the provider's native one).
//
// What magpie writes is kept in the stash, so a value the user set there
// (by hand, or a value they changed since) is theirs: never written over,
// and left when the setting is turned off.
//
// The table form is read only from Codex 0.163.0-alpha.8 on. Before it,
// every [features] entry Codex doesn't know is a bool, and a table there
// stops Codex from loading its config at all ("invalid type: map, expected
// a boolean": 0.162.1's FeaturesToml, and the Codex app on Windows of
// 多喝热水 on Discord, which wouldn't open). The bare async_compaction =
// true every Codex reads: an older one ignores it, a newer one turns the
// feature on at its own 65%. So the table, which the threshold needs, is
// written only when every Codex that reads this config is known to be new
// enough (codexReaders), and the bare key otherwise; a table magpie wrote
// before is taken back out where it no longer is.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/pelletier/go-toml/v2"

	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
)

const (
	codexAsyncTable   = "features.async_compaction"
	codexAsyncPercent = "model_async_compact_threshold_percent"
	// codexAsyncTableFrom is the first Codex whose [features] takes
	// async_compaction as a table (FeatureToml<AsyncCompactionConfigToml>
	// in codex-rs/features, rust-v0.163.0-alpha.8; alpha.5 has none)
	codexAsyncTableFrom = "0.163.0-alpha.8"
)

// CodexReader is a Codex that reads a config: what it is ("cli", "app",
// "ide", "wsl") and its version, "" when that isn't known.
type CodexReader struct {
	Kind    string `json:"kind"`
	Version string `json:"version,omitempty"`
}

// codexReaders are the Codexes that read the config at at: the CLI on
// PATH, the desktop app's own (its bundled codex-cli on a Mac; the Store
// app's bundled codex.exe on Windows; on Linux the
// package's resources/codex, which says its version as the CLI does:
// codex-cli 0.166.0-alpha.5.1 in chatgpt 26.1027), the editor
// extension's, or a WSL distro's CLI. A var so tests can name them.
var codexReaders = func(at place) []CodexReader {
	if at.spell != nil {
		return []CodexReader{{Kind: "wsl", Version: at.version}}
	}
	var out []CodexReader
	if bin, _ := (&Agent{ID: "codex", Bin: "codex"}).cliBin(); bin != "" {
		real, _ := throughShim(bin)
		out = append(out, CodexReader{Kind: "cli", Version: installedVersion(real)})
	}
	app := desktopApps["codex"]
	switch runtime.GOOS {
	case "darwin":
		for _, bundle := range macBundles(app) {
			if v, ok := bundledCodexVersion(bundle, app.id); ok {
				out = append(out, CodexReader{Kind: "app", Version: v})
			}
		}
	case "windows":
		if pkg, _ := storeAppPackage(windowsStorePackages(), app.store, app.publisher); pkg != "" {
			out = append(out, CodexReader{Kind: "app", Version: storeCodexVersion(windowsStorePackageRoot(pkg))})
		}
	case "linux":
		if dir := app.linuxDir(); dir != "" {
			out = append(out, CodexReader{Kind: "app", Version: installedVersion(filepath.Join(dir, "resources", "codex"))})
		}
	}
	return append(out, extensionCodexReaders(at.home)...)
}

// storeCodexVersion reads the Store app's own CLI, not its AppX version
// A missing or unreadable install stays unknown to the compaction gate
func storeCodexVersion(root string) string {
	if !filepath.IsAbs(root) {
		return ""
	}
	for _, parts := range [][]string{{root, "app", "resources", "codex.exe"}, {root, "resources", "codex.exe"}} {
		bin := filepath.Join(parts...)
		if _, err := os.Stat(bin); errors.Is(err, os.ErrNotExist) {
			continue
		}
		return installedVersion(bin)
	}
	return ""
}

// extensionCodexReaders are the Codexes the editors' OpenAI extension
// (openai.chatgpt) carries, one per installed copy, in VS Code's
// ~/.vscode/extensions, VS Code Server's, and each fork's (Cursor,
// Windsurf, VSCodium, …). The extension ships its codex at
// <ext>/bin/<target>/codex, with the version in the codex-package.json
// beside it ("0.169.0-alpha.11.1" in chatgpt 26.51111 on Linux and
// Windows alike); one whose version can't be read is "" (unknown, not old).
// A copy the editor marked obsolete (.obsolete) is not run any more.
func extensionCodexReaders(home string) []CodexReader {
	var out []CodexReader
	es, err := os.ReadDir(home)
	if err != nil {
		return nil
	}
	for _, e := range es {
		if !strings.HasPrefix(e.Name(), ".") {
			continue
		}
		root := filepath.Join(home, e.Name(), "extensions")
		xs, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		var obsolete map[string]bool
		if b, err := os.ReadFile(filepath.Join(root, ".obsolete")); err == nil {
			json.Unmarshal(b, &obsolete)
		}
		for _, x := range xs {
			n := strings.ToLower(x.Name())
			if !x.IsDir() || !strings.HasPrefix(n, "openai.chatgpt-") || obsolete[x.Name()] {
				continue
			}
			out = append(out, CodexReader{Kind: "ide", Version: extensionCodexVersion(filepath.Join(root, x.Name()))})
		}
	}
	return out
}

// extensionCodexVersion is the version in an extension copy's
// codex-package.json (bin/<target>/, or bin/), "" when none is readable.
func extensionCodexVersion(dir string) string {
	paths, _ := filepath.Glob(filepath.Join(dir, "bin", "*", "codex-package.json"))
	paths = append(paths, filepath.Join(dir, "bin", "codex-package.json"))
	for _, p := range paths {
		if b, err := os.ReadFile(p); err == nil {
			if m := codexPackageVersionRe.FindSubmatch(b); m != nil {
				return strings.TrimSpace(string(m[1]))
			}
		}
	}
	return ""
}

var codexPackageVersionRe = lazyre.New(`"version"\s*:\s*"([^"]+)"`)

// bundledCodexVersion is the version of the codex a Codex app bundle
// ships (Contents/Resources/codex-cli/codex-package.json, "version":
// "0.163.0-alpha.10.2" in ChatGPT.app 26.1013); ok is false for a bundle
// that is no Codex app, "" for one whose version can't be read.
func bundledCodexVersion(bundle, id string) (v string, ok bool) {
	if b, err := os.ReadFile(filepath.Join(bundle, "Contents", "Resources", "codex-cli", "codex-package.json")); err == nil {
		if m := codexPackageVersionRe.FindSubmatch(b); m != nil {
			return strings.TrimSpace(string(m[1])), true
		}
		return "", true
	}
	b, err := os.ReadFile(filepath.Join(bundle, "Contents", "Info.plist"))
	if err != nil {
		return "", false
	}
	m := plistIDRe.FindSubmatch(b)
	return "", m != nil && strings.TrimSpace(string(m[1])) == id
}

// codexAudioAt says whether every Codex that reads the config at at knows
// "audio" as a model's input kind (codexcat.TakesAudio, from
// codexcat.AudioFrom): only then does magpie's catalog say a model takes
// audio, as a word one Codex doesn't know fails its whole config. None
// found is unknown, as for codexAsyncBlocked.
func codexAudioAt(at place) bool {
	rs := codexReaders(at)
	return len(rs) > 0 && !slices.ContainsFunc(rs, func(r CodexReader) bool { return !codexcat.TakesAudio(r.Version) })
}

// codexAsyncBlocked are the readers that keep the table out: one older
// than codexAsyncTableFrom, or of no known version. None at all is
// unknown as well: a Codex magpie can't see may read the config.
func codexAsyncBlocked(rs []CodexReader) []CodexReader {
	if len(rs) == 0 {
		return []CodexReader{{Kind: "cli"}}
	}
	var out []CodexReader
	for _, r := range rs {
		if r.Version == "" || Newer(codexAsyncTableFrom, r.Version) {
			out = append(out, r)
		}
	}
	return out
}

// codexAsyncHeld is what kept the table out of this machine's config at
// its last sync, for Settings' row to say; nil when nothing did. app is
// whether the Codex app was among the readers (CodexAsyncApp).
var codexAsyncHeld struct {
	sync.Mutex
	rs  []CodexReader
	app bool
}

// CodexAsyncHeld is the Codexes here that kept the background
// compaction's table, and with it its threshold, out at the last sync:
// one too old for the feature, or one whose version isn't known.
func CodexAsyncHeld() []CodexReader {
	codexAsyncHeld.Lock()
	defer codexAsyncHeld.Unlock()
	return codexAsyncHeld.rs
}

// CodexAsyncApp says whether the Codex app read this machine's config at
// the last sync, which asks only while the setting is on. The app's own
// threads may run without background compaction all the same: ChatGPT.app
// (26.1215, app-server-host.js) sends features.<key> from its own Statsig
// experiment in thread/start's config, and Codex takes that as a session
// flag, as `codex -c` is, over config.toml (codex-rs app-server
// config_manager.rs, rust-v0.179.0). Only system requirements, managed
// config or an MDM profile come before it, none of which magpie writes, so
// Settings' row says the app can turn it off again, where the CLI follows
// it (LemonFish233 on X: on in config.toml, false in the app's log).
func CodexAsyncApp() bool {
	codexAsyncHeld.Lock()
	defer codexAsyncHeld.Unlock()
	return codexAsyncHeld.app
}

// codexAppAmong says whether the Codex app is one of rs.
func codexAppAmong(rs []CodexReader) bool {
	return slices.ContainsFunc(rs, func(r CodexReader) bool { return r.Kind == "app" })
}

// codexAsyncTableOK says whether the table may be written at at.
func codexAsyncTableOK(at place) bool {
	rs := codexReaders(at)
	held := codexAsyncBlocked(rs)
	if at.spell == nil {
		codexAsyncHeld.Lock()
		codexAsyncHeld.rs, codexAsyncHeld.app = held, codexAppAmong(rs)
		codexAsyncHeld.Unlock()
	}
	return len(held) == 0
}

// codexAsyncStash is what magpie wrote.
type codexAsyncStash struct {
	Enabled bool `json:"enabled,omitempty"` // enabled = true
	Percent int  `json:"percent,omitempty"` // the threshold
	Cap     bool `json:"cap,omitempty"`     // capabilities = { remote_compaction = "v2" }
	Bool    bool `json:"bool,omitempty"`    // [features] async_compaction = true
}

// codexAsyncNow is how the config has them: the async_compaction value
// (nil, a bool, or a table) and magpie's provider table, nil when absent.
func codexAsyncNow(path string) (feature any, provider map[string]any, err error) {
	doc, err := codexTopOf(path)
	if err != nil {
		return nil, nil, err
	}
	features, _ := doc.Features.(map[string]any)
	providers, _ := doc.ModelProviders.(map[string]any)
	p, _ := providers[magpieID].(map[string]any)
	return features["async_compaction"], p, nil
}

// codexAsyncSync puts the setting into the Codex config at path, where
// Codex is routed through magpie or not: on is the setting, percent its
// threshold (0 leaves Codex's own). key is the stash's. tableOK: every
// Codex reading the config takes the table (codexAsyncTableOK); without
// it the bare key is written, and a table of magpie's taken out. The
// capability is written for a feature the user turned on in the config
// themselves too: on magpie's provider it would never run without it
// (#2493).
func codexAsyncSync(path, key string, routed, on bool, percent int, tableOK bool) error {
	feature, provider, err := codexAsyncNow(path)
	var bad *toml.DecodeError
	if errors.As(err, &bad) {
		return nil // one that doesn't parse is told by Check, and written to by nothing
	}
	if err != nil {
		return err
	}
	var st codexAsyncStash
	if raw := stashShared()[key]; raw != "" {
		json.Unmarshal([]byte(raw), &st)
	}
	// what was written is stashed however the sync ends: a write after
	// it that fails never leaves magpie's threshold or table in the file
	// unstashed, where it would read as the user's and lock the setting
	was := st
	defer func() {
		if st != was {
			if st == (codexAsyncStash{}) {
				forget(key)
			} else {
				b, _ := json.Marshal(st)
				stash(map[string]string{key: string(b)})
			}
		}
	}()
	want := routed && on
	useTable := want && tableOK
	if !useTable {
		percent = 0
	}

	// the bare async_compaction = true magpie wrote, where the table is
	// to go instead or nothing is: still as written, it goes; changed, it
	// is the user's
	if st.Bool && (!want || useTable) {
		if feature == true {
			if err := edit.DelTOMLKey(path, "features", "async_compaction"); err != nil {
				return err
			}
			if feature, _, err = codexAsyncNow(path); err != nil {
				return err
			}
		}
		st.Bool = false
	}

	// [features.async_compaction]: written only as that table, which a
	// config without the feature, or with the table, has. The bare
	// async_compaction = true, or the table spelled inline or as dotted
	// keys, is the user's, as written.
	table, _ := feature.(map[string]any)
	asTable := feature == nil
	if table != nil {
		t, err := edit.GetTOMLTable(path, codexAsyncTable)
		if err != nil {
			return err
		}
		asTable = t != nil
	}
	if asTable {
		enabled, hasEnabled := table["enabled"].(bool)
		if table["enabled"] != nil && !(hasEnabled && st.Enabled && enabled) {
			st.Enabled = false // set, or changed since, by the user
		}
		switch {
		case useTable && !hasEnabled && table["enabled"] == nil:
			if err := edit.SetTOMLKey(path, codexAsyncTable, "enabled", true); err != nil {
				return err
			}
			st.Enabled = true
		case !useTable && st.Enabled:
			// off, or a Codex here too old for the table: the table magpie
			// wrote goes (a table left with nothing of the user's goes
			// whole, so an old Codex loads its config again)
			if err := edit.DelTOMLKey(path, codexAsyncTable, "enabled"); err != nil {
				return err
			}
			st.Enabled = false
		}
		cur, hasPercent := table[codexAsyncPercent].(int64)
		if table[codexAsyncPercent] != nil && !(hasPercent && int64(st.Percent) == cur) {
			st.Percent = 0
		}
		switch {
		case percent > 0 && (table[codexAsyncPercent] == nil || st.Percent != 0):
			if st.Percent != percent {
				if err := edit.SetTOMLKey(path, codexAsyncTable, codexAsyncPercent, percent); err != nil {
					return err
				}
			}
			st.Percent = percent
		case percent == 0 && st.Percent != 0:
			if err := edit.DelTOMLKey(path, codexAsyncTable, codexAsyncPercent); err != nil {
				return err
			}
			st.Percent = 0
		}
	} else {
		st.Enabled, st.Percent = false, 0
	}

	// the bare key, where a Codex here can't take the table: every Codex
	// reads it, and only one new enough acts on it
	if feature, _, err = codexAsyncNow(path); err != nil {
		return err
	}
	switch {
	case want && !useTable && feature == nil:
		if err := edit.SetTOMLKey(path, "features", "async_compaction", true); err != nil {
			return err
		}
		st.Bool = true
	case st.Bool && feature != true:
		st.Bool = false // changed since by the user
	}

	// capabilities on magpie's provider table, when there is one: one the
	// user gave it, whatever it says, stays as it is
	if feature, _, err = codexAsyncNow(path); err != nil {
		return err
	}
	table, _ = feature.(map[string]any)
	if feature == true || table["enabled"] == true {
		want = routed
	}
	if provider == nil {
		st.Cap = false
	} else {
		caps, has := provider["capabilities"].(map[string]any)
		if has && !(st.Cap && len(caps) == 1 && caps["remote_compaction"] == "v2") {
			st.Cap = false
		}
		switch {
		case want && provider["capabilities"] == nil:
			if err := edit.SetTOMLKey(path, "model_providers."+magpieID, "capabilities", edit.Inline{{Path: "remote_compaction", Value: "v2"}}); err != nil {
				return err
			}
			st.Cap = true
		case !want && st.Cap:
			if err := edit.DelTOMLKey(path, "model_providers."+magpieID, "capabilities"); err != nil {
				return err
			}
			st.Cap = false
		}
	}

	return nil
}

// codexProviderCaps is the capabilities magpie's provider table has, as an
// Inline to write it back with when the table is written again: one the
// user gave it, or magpie's for the background compaction, isn't lost.
func codexProviderCaps(path string) edit.Inline {
	_, provider, err := codexAsyncNow(path)
	if err != nil {
		return nil
	}
	caps, _ := provider["capabilities"].(map[string]any)
	var out edit.Inline
	for _, k := range sortedKeys(caps) {
		switch v := caps[k].(type) {
		case string, bool, int64, float64:
			out = append(out, edit.KV{Path: k, Value: v})
		}
	}
	return out
}

// CodexAsyncHeldHere is the Codexes on this machine that would keep the
// background compaction's threshold out of its config (one before
// codexAsyncTableFrom, or of no known version), asked now rather than at
// the last sync, which asks only while the setting is on.
func CodexAsyncHeldHere(home string) []CodexReader {
	return codexAsyncBlocked(codexReaders(here(tuneHome(home))))
}

// CodexAsyncAppHere says whether the Codex app reads this machine's config
// now, which can turn background compaction off in its own threads
// (CodexAsyncApp).
func CodexAsyncAppHere(home string) bool {
	return codexAppAmong(codexReaders(here(tuneHome(home))))
}

// codexAsyncOwn names what the user has in Codex's config.toml that
// comes before magpie's background compaction threshold, as codexAsyncSync
// leaves it: the feature as a bare key of theirs (true at Codex's own 65%,
// or false), their table spelled inline or as dotted keys, enabled = false
// in it, or a threshold of their own. "" when magpie's threshold is what
// Codex would read.
func codexAsyncOwn(home string) string {
	return codexAsyncOwnAt(hostCodexConfig(home), hostCodexSyncKey(home))
}
