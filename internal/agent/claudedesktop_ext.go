package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
)

// Desktop Extensions (Settings → Extensions, .mcpb/.dxt) the user
// installed signed in with Anthropic live in that userData's
// "Claude Extensions/<id>" (each with its manifest.json), with whether
// each is on and its settings in "Claude Extensions Settings/<id>.json"
// (a missing file reads as off). Desktop 2.7032 loads them from its
// userData of the moment (X_ and Q_ in its app.asar), and in 3p mode that
// is Claude-3p, which has none of them: on magpie they were all gone
// (jtbbtnt54249 on X). 3p mode can't install one either: local installs
// need an org policy backend (Aot's localExtensionInstallAllowed), which
// 3p has none of. And it loads none unless the profile allows it:
// isDesktopExtensionEnabled ("Allow desktop extensions") defaults to off
// in 3p, while 1p turns it on when unset (bze).
//
// So each extension Claude-3p doesn't have is copied in with its
// settings file, and the policy is seeded once into magpie's profile
// (desktopSeedOnce: the user's own value, or their taking it away, holds)
// when there is one. extensions-installations.json is left alone:
// Desktop reads it on install and uninstall only. The stash keeps each
// copy's manifest and settings hashes: off takes back each still as
// copied, an extension updated where it was installed is copied again
// while the copy is still as carried, and one the user took out in 3p
// mode isn't brought back. Settings secrets Desktop encrypted
// ("__encrypted__:") are read with the key of the userData they were
// written in: on a Mac the keychain's, the same for both; on Windows each
// userData's own, so Desktop asks for them again there.
const (
	desktopExt     = "claude-desktop.extensions"
	desktopExtSeed = "claude-desktop.extensions-on"
)

type desktopExtCarry struct {
	IDs  map[string]desktopExtCopy `json:"ids"`
	Made []string                  `json:"made,omitempty"`
}

type desktopExtCopy struct {
	Manifest string `json:"m"`
	Settings string `json:"s,omitempty"`
}

// desktopExtDirs are a userData's extension and extension settings
// folders.
func desktopExtDirs(userData string) (string, string) {
	return filepath.Join(userData, "Claude Extensions"), filepath.Join(userData, "Claude Extensions Settings")
}

// desktopFileHash is a file's SHA-256, "" when it can't be read.
func desktopFileHash(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// desktopCarryExtensions copies the user's extensions into the set's 3p
// userData (above).
func desktopCarryExtensions(p desktopPaths) error {
	from := filepath.Dir(p.mcpFrom)
	if from == p.dir3p {
		return nil
	}
	srcExt, srcSet := desktopExtDirs(from)
	dstExt, dstSet := desktopExtDirs(p.dir3p)
	ents, err := os.ReadDir(srcExt)
	if err != nil {
		return nil // none installed
	}
	var c desktopExtCarry
	if prev := stashShared()[desktopExt+p.key]; prev != "" {
		json.Unmarshal([]byte(prev), &c)
	}
	if c.IDs == nil {
		c.IDs = map[string]desktopExtCopy{}
	}
	mkdir := func(d string) error {
		if _, err := os.Stat(d); err == nil {
			return nil
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
		if !slices.Contains(c.Made, d) {
			c.Made = append(c.Made, d)
		}
		return nil
	}
	save := func() {
		b, _ := json.Marshal(c)
		stash(map[string]string{desktopExt + p.key: string(b)})
	}
	carried := false
	for _, e := range ents {
		id := e.Name()
		if !e.IsDir() || strings.HasPrefix(id, ".") {
			continue
		}
		m := desktopFileHash(filepath.Join(srcExt, id, "manifest.json"))
		if m == "" {
			continue
		}
		to := filepath.Join(dstExt, id)
		prev, seen := c.IDs[id]
		if seen {
			// the same as carried, or taken out or changed in 3p mode
			if prev.Manifest == m || desktopFileHash(filepath.Join(to, "manifest.json")) != prev.Manifest {
				continue
			}
		} else if _, err := os.Lstat(to); err == nil {
			continue // 3p mode's own
		}
		if err := mkdir(dstExt); err != nil {
			return err
		}
		tmp := filepath.Join(p.dir3p, ".magpie-extension-"+id)
		os.RemoveAll(tmp)
		if err := appdir.CopyTree(filepath.Join(srcExt, id), tmp); err != nil {
			os.RemoveAll(tmp)
			return err
		}
		if seen {
			// the old copy is moved aside whole first: one Desktop has
			// open (Windows won't move it) is tried again at the next
			// Sync, and never left half removed
			was := filepath.Join(p.dir3p, ".magpie-extension-was-"+id)
			os.RemoveAll(was)
			if err := os.Rename(to, was); err != nil {
				os.RemoveAll(tmp)
				continue
			}
			if err := os.Rename(tmp, to); err != nil {
				os.Rename(was, to)
				os.RemoveAll(tmp)
				return err
			}
			os.RemoveAll(was)
		} else if err := os.Rename(tmp, to); err != nil {
			os.RemoveAll(tmp)
			return err
		}
		cp := desktopExtCopy{Manifest: m, Settings: prev.Settings}
		set := filepath.Join(dstSet, id+".json")
		if b, err := os.ReadFile(filepath.Join(srcSet, id+".json")); err == nil {
			if _, err := os.Lstat(set); err != nil {
				if err := mkdir(dstSet); err != nil {
					return err
				}
				if err := edit.WriteAtomic(set, b); err != nil {
					return err
				}
				cp.Settings = desktopFileHash(set)
			}
		}
		c.IDs[id] = cp
		save()
		carried = true
	}
	if !carried {
		return nil
	}
	return desktopSeedOnce(p, desktopExtSeed, "isDesktopExtensionEnabled", true)
}

// desktopUncarryExtensions takes back the extensions
// desktopCarryExtensions copied, each only while it is still as copied,
// and the folders it made once they are empty.
func desktopUncarryExtensions(p desktopPaths) {
	prev := unstash(desktopExt + p.key)
	var c desktopExtCarry
	if prev == "" || json.Unmarshal([]byte(prev), &c) != nil {
		return
	}
	dstExt, dstSet := desktopExtDirs(p.dir3p)
	for id, cp := range c.IDs {
		if to := filepath.Join(dstExt, id); desktopFileHash(filepath.Join(to, "manifest.json")) == cp.Manifest {
			os.RemoveAll(to)
		}
		if set := filepath.Join(dstSet, id+".json"); cp.Settings != "" && desktopFileHash(set) == cp.Settings {
			os.Remove(set)
		}
	}
	for _, d := range slices.Backward(c.Made) {
		os.Remove(d)
	}
}
