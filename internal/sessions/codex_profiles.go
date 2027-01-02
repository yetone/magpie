package sessions

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/capre"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
)

// Codex's profiles in files of their own. `codex -p <name>` lays
// <name>.config.toml over config.toml, so a user can keep config.toml on
// ChatGPT and run `codex -p mg` on a provider only mg.config.toml names.
// The threads started there are that profile's: moved onto config.toml's
// provider, what was said on the profile's goes to the other one at the
// next resume (#12190). magpie read the older [profiles.<name>] tables of
// config.toml alone.

// codexProfileName is what Codex takes for --profile ("pass a plain
// name"); a file with any other name before .config.toml is no profile.
var codexProfileName = capre.MustCompile(`^[0-9A-Za-z_-]+$`, 64)

const codexProfileSuffix = ".config.toml"

// codexProfile is what a <name>.config.toml says of providers: the one it
// puts Codex on, and those it has a table for.
type codexProfile struct {
	name      string
	provider  string
	providers map[string]any
}

// CodexProfiles are the profile files of a Codex folder (CodexProfilesIn).
type CodexProfiles struct {
	files []codexProfile
	// the folder, or a profile file in it, couldn't be read: which
	// providers the user's profiles are on is unknown
	unknown bool
}

var errCodexProfileEmpty = errors.New("an empty profile")

// CodexProfilesIn reads the profile files of a Codex folder, each parsed
// again only when it changes.
func CodexProfilesIn(home string) CodexProfiles {
	es, err := os.ReadDir(home)
	if err != nil {
		return CodexProfiles{unknown: !errors.Is(err, fs.ErrNotExist)}
	}
	var ps CodexProfiles
	for _, e := range es {
		name, ok := strings.CutSuffix(e.Name(), codexProfileSuffix)
		if !ok || !codexProfileName.MatchString(name) {
			continue
		}
		f, err := filememo.Read("sessions codex profile", filepath.Join(home, e.Name()), func(b []byte) (codexProfile, error) {
			var c codexConfig
			if len(bytes.TrimSpace(b)) == 0 {
				// one being written over is empty for a moment
				return codexProfile{}, errCodexProfileEmpty
			}
			if err := edit.UnmarshalTOML(edit.TOMLWithout(b, "projects"), &c); err != nil {
				return codexProfile{}, err
			}
			return codexProfile{provider: c.Provider, providers: c.Providers}, nil
		})
		if errors.Is(err, errCodexProfileEmpty) {
			// empty since a while ago, it is so and names no provider
			if fi, serr := os.Stat(filepath.Join(home, e.Name())); serr == nil && fi.Size() == 0 && time.Since(fi.ModTime()) > time.Minute {
				continue
			}
		}
		switch {
		case err == nil:
			f.name = name
			ps.files = append(ps.files, f)
		case errors.Is(err, fs.ErrNotExist) && e.Type()&fs.ModeSymlink == 0:
			// gone since the folder was listed
		default:
			ps.unknown = true
		}
	}
	return ps
}

// Names says whether a profile file puts Codex on the provider p or has a
// table for it: p's threads are the user's to go on with there. While one
// can't be read it says so of every provider, as it may.
func (ps CodexProfiles) Names(p string) bool {
	return ps.unknown || slices.ContainsFunc(ps.files, func(f codexProfile) bool {
		_, table := f.providers[p]
		return table || f.provider == p
	})
}

// LeansOn says whether a profile file puts Codex on the provider p with no
// table of its own for it, so `codex -p` needs config.toml's.
func (ps CodexProfiles) LeansOn(p string) bool {
	return ps.unknown || slices.ContainsFunc(ps.files, func(f codexProfile) bool {
		_, table := f.providers[p]
		return !table && f.provider == p
	})
}

// On says whether a profile file is known to put Codex on the provider p.
func (ps CodexProfiles) On(p string) bool { return ps.on(p) != "" }

// on is the name of a profile file that puts Codex on the provider p, ""
// when none is known to, or `-p` would take its name for a flag.
func (ps CodexProfiles) on(p string) string {
	for _, f := range ps.files {
		if f.provider == p && !strings.HasPrefix(f.name, "-") {
			return f.name
		}
	}
	return ""
}

// CodexProfileNames says whether a profile of a Codex folder names the
// provider p: a [profiles.<name>] of config.toml or a <name>.config.toml.
func CodexProfileNames(home, p string) bool {
	for _, t := range readCodexConfig(home).Profiles {
		if t.Provider == p {
			return true
		}
	}
	return CodexProfilesIn(home).Names(p)
}
