package plugin

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"sync"

	"github.com/yetone/magpie/internal/filememo"
)

// worksHere is the published plugins known to work in a folder on the
// computer magpie runs on whose package.json doesn't say so, by the
// package's own name: a line each, with where it was seen. One that says
// so (LocalFolder) needs no line.
var worksHere = map[string]bool{}

// localFolders is what a plugin's package.json says of the folder its
// providers work in: the package's name, and each provider declared.
type localFolders struct {
	name string
	ids  map[string]bool
}

// localFolderLast is the last answer read of each plugin, for a
// package.json that can't be read now (npm is putting a new version in
// its place): what it said stands until it is read again.
var localFolderLast sync.Map // target → localFolders

// LocalFolder is whether the installed plugin spec's provider id works in
// a folder on the computer magpie runs on, as a vendor's CLI the plugin
// runs does. The plugin's package.json says so with
// magpie.providers.<id>.localFolder: true, or the package is one worksHere
// knows. Anything but true says nothing.
func LocalFolder(spec, id string) bool {
	root := Target(spec)
	target := root
	if st, err := statAt(root, target); err == nil && !st.IsDir() {
		target = filepath.Dir(target)
	}
	got, err := onPath(root, "provider-local-folder", func() (localFolders, error) {
		return filememo.Read("plugin-local-folder", filepath.Join(target, "package.json"), parseLocalFolders)
	})
	switch {
	case err == nil:
		localFolderLast.Store(target, got)
	case errors.Is(err, fs.ErrNotExist):
		// a plugin that is one file has no package.json
		localFolderLast.Delete(target)
		return false
	default:
		last, ok := localFolderLast.Load(target)
		if !ok {
			return false
		}
		got = last.(localFolders)
	}
	return got.ids[id] || worksHere[got.name]
}

func parseLocalFolders(b []byte) (localFolders, error) {
	var pkg struct {
		Name   json.RawMessage `json:"name"`
		Magpie json.RawMessage `json:"magpie"`
	}
	if err := json.Unmarshal(b, &pkg); err != nil {
		return localFolders{}, err
	}
	out := localFolders{ids: map[string]bool{}}
	_ = json.Unmarshal(pkg.Name, &out.name)
	// a magpie block of another shape declares nothing, never a failed
	// read of the package
	var own struct {
		Providers map[string]json.RawMessage `json:"providers"`
	}
	_ = json.Unmarshal(pkg.Magpie, &own)
	for id, raw := range own.Providers {
		var p struct {
			LocalFolder json.RawMessage `json:"localFolder"`
		}
		if json.Unmarshal(raw, &p) == nil && string(p.LocalFolder) == "true" {
			out.ids[id] = true
		}
	}
	return out, nil
}
