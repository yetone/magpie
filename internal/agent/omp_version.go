package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/proc"
)

// ompFound is an omp on this machine: where it is, and the version it says,
// "" when it says none.
type ompFound struct{ path, version string }

// ompMarkerFile is where omp keeps, in its agent folder, the newest version
// whose changelog it showed (pi-coding-agent 16.0.0 on, config/dirs and
// main.ts): written when an omp opens its screen, not for --resume,
// --continue or --mode rpc, and never lowered.
const ompMarkerFile = "last-changelog-version"

// ompInUse is the omp magpie's models.yml is written for. A machine can
// have several, Tern's beside one of the user's own, and every one of them
// reads the same models.yml; the first found used to decide, so an omp
// 16.3 left on PATH kept max from the 19.8.14 Tern runs, or the other way
// round had max written into a file it turns away whole, the user's own
// providers with it (TomXPRIME on #11351).
//
// The one in use is told by ompMarkerFile: the oldest installed that is no
// older than it, as an omp since removed may have written it and an update
// not opened yet hasn't. With none there it is the one a terminal runs.
// That one, the first on the login PATH, also counts beside the marker's:
// it is likely to be run again. Of the two the older decides: a level or a
// field too few costs that level, one too many every custom provider.
//
// One that says no version is taken for an old one when a terminal runs
// it, and is left out when none does. With none that says its version, the
// marker's is taken. "" for the version when nothing is known, which every
// gate takes for an old omp (ompTakesMax).
func ompInUse() ompFound {
	home, err := os.UserHomeDir()
	if err != nil {
		return ompFound{}
	}
	var all []ompFound
	for bin := range binsFrom(binAt("omp"), "omp") {
		all = append(all, ompAsked(bin))
	}
	return ompDecides(all, ompRan(home), ompOnPath)
}

// ompDecides is ompInUse, of the omps installed, the newest version ran
// says was opened, and first, the one a terminal runs. first is asked only
// when it can change the answer: it starts the user's shell.
func ompDecides(all []ompFound, ran string, first func() (ompFound, bool)) ompFound {
	var known []ompFound // that say their version, the oldest first
	for _, o := range all {
		if o.version != "" {
			known = append(known, o)
		}
	}
	if len(known) == 0 {
		o := ompFound{version: ran}
		if ran == "" && len(all) > 0 {
			o = all[0]
		}
		return o
	}
	slices.SortStableFunc(known, func(a, b ompFound) int {
		switch {
		case Newer(b.version, a.version):
			return -1
		case Newer(a.version, b.version):
			return 1
		}
		return 0
	})
	oldest, newest := known[0], known[len(known)-1]
	if len(known) == len(all) && !Newer(newest.version, oldest.version) {
		return oldest
	}
	run, onPath := first()
	use := oldest
	switch {
	case ran != "":
		// an omp newer than every one here wrote it, and is gone
		use = newest
		if i := slices.IndexFunc(known, func(o ompFound) bool { return !Newer(ran, o.version) }); i >= 0 {
			use = known[i]
		}
	case onPath:
		return run
	}
	if onPath && Newer(use.version, run.version) { // "" is older than any
		return run
	}
	return use
}

// ompAsked is the omp at bin with the version it says.
func ompAsked(bin string) ompFound {
	real, _ := throughShim(bin)
	return ompFound{path: bin, version: installedVersion(real)}
}

// ompOnPath is the omp a terminal opened now runs: the first on the login
// shell's PATH, or on Windows on the registry's, the machine's folders
// before the user's; on magpie's own PATH when the shell doesn't say. Tern's
// panes put its own before all of those.
func ompOnPath() (ompFound, bool) {
	dirs := loginPath()
	if dirs == nil {
		dirs = filepath.SplitList(os.Getenv("PATH"))
	}
	for _, d := range dirs {
		if !filepath.IsAbs(d) {
			continue
		}
		if bin, err := proc.LookPath(filepath.Join(d, "omp")); err == nil {
			return ompAsked(bin), true
		}
	}
	return ompFound{}, false
}

// ompRan is the newest version in the ompMarkerFile of omp's agent folder
// and its profiles', "" with none. omp keeps it in $XDG_STATE_HOME/omp in
// place of the default agent folder on Linux and macOS once that is there
// (pi-utils dirs.ts, agentSubdir), a profile's under profiles/<name> there.
func ompRan(home string) string {
	dir, _ := ompDir(home)
	dirs := []string{dir}
	under := func(profiles string, elem ...string) {
		entries, _ := os.ReadDir(profiles)
		for _, e := range entries {
			if ompProfileOK(e.Name()) {
				dirs = append(dirs, filepath.Join(append([]string{profiles, e.Name()}, elem...)...))
			}
		}
	}
	under(filepath.Join(ompRoot(home), "profiles"), "agent")
	if x := appdir.Getenv("XDG_STATE_HOME"); x != "" && (runtime.GOOS == "linux" || runtime.GOOS == "darwin") {
		dirs = append(dirs, filepath.Join(x, "omp"))
		under(filepath.Join(x, "omp", "profiles"))
	}
	ran := ""
	for _, d := range dirs {
		if v := ompMarker(d); v != "" && (ran == "" || Newer(v, ran)) {
			ran = v
		}
	}
	return ran
}

// ompMarker is the version in dir's ompMarkerFile, "" with none or when it
// holds something else.
func ompMarker(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, ompMarkerFile))
	if err != nil {
		return ""
	}
	v := strings.TrimSpace(string(b))
	if !strings.Contains(v, ".") || !ompVersionRe.MatchString(v) {
		return ""
	}
	return strings.TrimPrefix(v, "v")
}

// ompVersion is the version of the omp at the place, as its distro's probe
// asked it, else, when the probe found none or it didn't say, the
// ompMarkerFile's of dir, its agent folder.
func (p place) ompVersion(dir string) string {
	if p.version != "" || p.cold {
		return p.version
	}
	return ompMarker(dir)
}
