package library

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"

	"github.com/yetone/magpie/internal/jsonlay"
	"github.com/yetone/magpie/internal/skillscan"
)

// An update of a plugin with new warnings waits for the user, as a
// skill's does (skill_update_check.go, #11227): a plugin's hooks, servers
// and commands run as soon as an agent starts, so the version fetched is
// read before it is put in the installed one's place, and not after.

// marketRead is the name a finding in a marketplace's entry is said at.
const marketRead = "marketplace.json"

// entryMost is a marketplace's entry laid out.
const entryMost = 1 << 20

// pluginEntry is what a marketplace's entry says itself of a plugin's
// hooks and servers, rather than naming a file of the plugin's: they are
// installed as its own are, and are in none of its files, so the check
// reads them from here. "" for an entry with none.
func pluginEntry(over map[string]any) string {
	return saidItself(over, "hooks", "mcpServers")
}

// saidItself is what over says itself under keys, rather than naming a
// file: "" when none of them does.
func saidItself(over map[string]any, keys ...string) string {
	said := map[string]any{}
	for _, k := range keys {
		switch v := over[k].(type) {
		case map[string]any:
			said[k] = v
		case []any:
			var in []any
			for _, x := range v {
				if m, ok := x.(map[string]any); ok {
					in = append(in, m)
				}
			}
			if len(in) > 0 {
				said[k] = in
			}
		}
	}
	if len(said) == 0 {
		return ""
	}
	// as a person would write it: a command's && isn't \u0026\u0026
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if e.Encode(said) != nil {
		return ""
	}
	// one nested thousands deep would be thousands of times its size laid
	// out: it stays on its line
	if out := jsonlay.Indent(bytes.TrimSuffix(b.Bytes(), []byte("\n")), "  ", entryMost); out != nil {
		return string(out) + "\n"
	}
	return b.String()
}

// plugin reads a plugin's folder and what its marketplace says of it.
func (r *folderRead) plugin(root, entry string) *skillscan.Report {
	r.code = true
	r.folder(root, "")
	return r.entry(entry)
}

// entry reads what a marketplace says itself of a plugin, and is the
// report.
func (r *folderRead) entry(entry string) *skillscan.Report {
	switch {
	case entry == "":
	case r.room != nil && !r.room.take(len(entry)):
		r.miss(marketRead, skillscan.Warn, size(int64(len(entry))), "")
	default:
		r.s.Add(marketRead, []byte(entry))
	}
	return r.report()
}

// scanPluginWhole is scanWhole for a plugin.
func scanPluginWhole(root, had, entry string) *skillscan.Report {
	r := newRead(skillscan.NewAll())
	r.fetched, r.had = true, had
	return r.plugin(root, entry)
}

// heldPlugin reads the version of b fetched to dir against the one
// installed, and is the update held when it brings new warnings. One
// another computer has and this one never fetched (Pending) is no update:
// it is installed as it is there, and its row says what the check found.
func heldPlugin(b *Plugin, dir, entry string) *HeldUpdate {
	if !skillscan.On() {
		return nil
	}
	here := realDir(pluginDir(b.Name))
	if b.Pending {
		if _, err := os.Stat(here); errors.Is(err, fs.ErrNotExist) {
			return nil
		}
	}
	now := scanPluginWhole(dir, here, entry)
	if now.Warns() == 0 {
		return nil
	}
	return freshUpdate(b.Name, scanPluginWhole(here, "", b.Entry), now)
}

// holdPluginUpdate keeps a held update for the plugin's row, as holdUpdate
// does for a skill's.
func holdPluginUpdate(h *HeldUpdate) {
	pluginChecks.Lock()
	pluginChecks.m[h.Name] = PluginCheck{Name: h.Name, Status: "update", Held: h}
	pluginChecks.Unlock()
}
