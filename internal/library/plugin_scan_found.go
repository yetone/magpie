package library

import (
	"cmp"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/skillscan"
)

// The plugin check of the plugins the agents installed themselves
// (#11227): Claude Code's /plugin, Codex's own and Pi's packages. Their
// hooks, servers and commands run without the library having any part in
// it, and the Library page lists what they declare (native.go), so they
// get the rules the library's plugins get. Read only: nothing here moves,
// changes, turns off or removes one.

// nativeInstall is one of them, under the key the page has for its rows:
// the agent and the plugin's name there. Installed more than once (for the
// user and for a project, or by two marketplaces), it is each folder of it.
type nativeInstall struct {
	key   string
	roots []string
	pi    bool
	// entry is what the marketplace says itself of a Claude Code plugin
	entry string
}

// nativeInstalls are the plugins on this computer that the agents
// installed themselves, by key.
func nativeInstalls() []nativeInstall {
	var out []nativeInstall
	add := func(key, dir string, pi bool) *nativeInstall {
		i := slices.IndexFunc(out, func(n nativeInstall) bool { return n.key == key })
		if i < 0 {
			out = append(out, nativeInstall{key: key, pi: pi})
			i = len(out) - 1
		}
		if d := realDir(dir); !slices.Contains(out[i].roots, d) {
			out[i].roots = append(out[i].roots, d)
		}
		return &out[i]
	}
	// from the record and not from claudeNative, which leaves out the ones
	// an organisation's settings installed: they run too
	installs, said := claudeInstalls(), claudeEntries()
	for _, id := range slices.Sorted(maps.Keys(installs)) {
		// the ones the page has a row of first: its sheet names that folder
		// over the files, which are said without it
		in := slices.Clone(installs[id])
		slices.SortStableFunc(in, func(a, b claudeInstall) int { return cmp.Compare(managed(a), managed(b)) })
		for _, e := range in {
			add("claude "+id, e.InstallPath, false).entry = said(id)
		}
	}
	for _, p := range slices.Concat(codexNative(), piNativePlugins()) {
		if !p.away {
			add(p.Agent+" "+p.Name, p.Dir, p.Agent != "codex")
		}
	}
	return out
}

func managed(e claudeInstall) int {
	if e.Scope == "managed" {
		return 1
	}
	return 0
}

// claudeEntries gives what a marketplace's entry says itself of a plugin
// of Claude Code's by its id, "" for nothing: Claude Code runs the hooks
// and servers written in it, which are in none of the plugin's files.
func claudeEntries() func(id string) string {
	known, _ := readJSONFile(claudeMarketplaces())
	entries := map[string][]any{}
	return func(id string) string {
		name, market, _ := strings.Cut(id, "@")
		list, read := entries[market]
		if !read {
			at, _ := known[market].(map[string]any)
			if d := plStr(at["installLocation"]); d != "" {
				// one added as a file or an address is that file
				if isDir(d) {
					d = filepath.Join(d, ".claude-plugin", "marketplace.json")
				}
				mk, _ := newRepoRead().market(d)
				list, _ = mk["plugins"].([]any)
			}
			entries[market] = list
		}
		for _, x := range list {
			if em, ok := x.(map[string]any); ok && plStr(em["name"]) == name {
				keys := slices.DeleteFunc(slices.Sorted(maps.Keys(em)), func(k string) bool {
					// where it is from and who wrote it, which run nothing
					return k == "source" || k == "author"
				})
				return saidItself(em, keys...)
			}
		}
		return ""
	}
}

func (n nativeInstall) scan() *skillscan.Report {
	return scanWith(n.roots[0], n.roots[1:], func(root string) *skillscan.Report {
		if n.pi {
			// as the Pi packages page reads it (scanPackage)
			return memoScan("pi\x00"+root, root, scanPackageFolder)
		}
		entry := n.entry
		if root != n.roots[0] {
			entry = "" // said once
		}
		return memoScan("native\x00"+root+"\x00"+entry, root, func(root string) *skillscan.Report {
			return scanClaudePlugin(root, entry)
		})
	})
}

// ScanFoundPlugin is the check of one plugin an agent installed itself, by
// its key (nativeInstall). A key that is none of them is refused: the page
// can't ask for any folder it likes.
func ScanFoundPlugin(key string) (*skillscan.Report, error) {
	if !skillscan.On() {
		return offReport(), nil
	}
	for _, n := range nativeInstalls() {
		if n.key == key {
			return n.scan(), nil
		}
	}
	return nil, fmt.Errorf("no plugin called %s installed in the agents themselves", key)
}

// ScanFoundPlugins is the check of every plugin the agents installed
// themselves, by key: the ones with nothing found are left out. The check
// off, no folder is looked through.
func ScanFoundPlugins() (map[string]ScanSummary, error) {
	out := map[string]ScanSummary{}
	if !skillscan.On() {
		return out, nil
	}
	for _, n := range nativeInstalls() {
		if r := n.scan(); len(r.Findings) > 0 {
			out[n.key] = SummaryOf(r)
		}
	}
	return out, nil
}
