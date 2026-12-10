package clientapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
)

// Look is an app as found for a client's name: the name the system shows
// it by and the icon kept for it ("file:<hash>.png", provider.StoreIcon).
// It is the client's look until the user gives one (settings.ClientLooks).
type Look struct {
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
}

// path is client-apps.json in magpie's config folder: the apps found for
// clients, by the name their calls are recorded under.
func path() string { return filepath.Join(appdir.Config(), "client-apps.json") }

var writing sync.Mutex

// Found are the apps found for clients, by the name their calls are
// recorded under ("Cherry-Studio"), parsed again only once the file
// changed. A file that can't be read is none.
func Found() map[string]Look {
	m, _ := found()
	return m
}

// FoundChecked is Found with the error of a file that is there but can't
// be read or parsed, for a caller that must not take it as none
// (provider's pruneIcons would remove the icons it keeps).
func FoundChecked() (map[string]Look, error) { return found() }

func found() (map[string]Look, error) {
	m, err := filememo.Read("clientapp.found", path(), func(b []byte) (map[string]Look, error) {
		var m map[string]Look
		if len(b) == 0 {
			return nil, nil
		}
		return m, json.Unmarshal(b, &m)
	})
	if os.IsNotExist(err) {
		return nil, nil
	}
	return m, err
}

// Remember keeps a as the app found for client, its icon stored by store
// (provider.StoreIcon, which this package can't import), when it isn't
// kept already: the file is written when an app is found first or found
// changed, not on every connection. A file that can't be read is left
// as it is.
func Remember(client string, a App, store func([]byte) (string, error)) {
	writing.Lock()
	defer writing.Unlock()
	cur, err := found()
	if err != nil {
		return // unknown, not none: what it holds stays
	}
	if l, ok := cur[client]; ok && l.Name == a.Name && (l.Icon != "" || a.Icon == nil) {
		return
	}
	l := Look{Name: a.Name}
	if a.Icon != nil && store != nil {
		if ref, err := store(a.Icon); err == nil {
			l.Icon = ref
		}
	}
	m := make(map[string]Look, len(cur)+1)
	for k, v := range cur {
		m[k] = v
	}
	m[client] = l
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path()), 0o755); err != nil {
		return
	}
	edit.WriteAtomic(path(), append(b, '\n'))
}
