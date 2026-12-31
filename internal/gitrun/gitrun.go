// Package gitrun runs git to read a folder that someone else may have made
// and the user only unpacked. Such a folder brings its own .git, whose config
// can name programs that git runs even to tell what has changed: a file
// monitor, a filter, a merge driver, a signature checker. None of them is run
// from here; what the user's own config (global, system) names is.
package gitrun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/uncpath"
)

// mostOff is how many settings of a folder's config are turned off for a
// command; a config that names more programs than that isn't worked in.
const mostOff = 100

// Command is git (its path, or "git" for the one on PATH) with args in dir,
// told to run no program the folder's own config names. off are the settings
// left out that change what git tells: a filter, a merge driver, a signature
// checker. An error says why git isn't started there at all.
//
// args is a command that only reads. Inside says which of its words still
// lead to a program: the caller doesn't pass those.
func Command(ctx context.Context, git, dir string, args ...string) (cmd *exec.Cmd, off []string, err error) {
	if why := uncpath.GitLedAway(dir); why != "" {
		return nil, nil, fmt.Errorf("the folder's .git leads elsewhere: magpie %s", why)
	}
	env := environ()
	if why := configLedAway(ctx, git, dir, env); why != "" {
		return nil, nil, fmt.Errorf("the folder's git config leads elsewhere: magpie %s", why)
	}
	// a folder that is itself laid out as a repository (HEAD, objects, refs)
	// isn't taken for one: a project can hold such a folder among its files
	base := []string{"--no-pager", "-c", "safe.bareRepository=explicit", "-C", dir}
	named, err := configOf(ctx, git, base, env)
	if err != nil {
		return nil, nil, err
	}
	set, off, fetch, err := without(named)
	if err != nil {
		return nil, nil, err
	}
	full := slices.Clone(base)
	for _, s := range set {
		full = append(full, "-c", s)
	}
	if len(args) > 0 {
		full = append(full, args[0])
		if args[0] == "status" || args[0] == "diff" {
			// git runs itself in a submodule to tell what changed there, by
			// that one's config. Whether it is at another commit is told.
			// .gitmodules has its own say over diff.ignoreSubmodules, not
			// over the option.
			full = append(full, "--ignore-submodules=dirty")
		}
		full = append(full, args[1:]...)
	}
	cmd = proc.CommandContext(ctx, git, full...)
	cmd.Env = append(env, fetch...)
	return cmd, off, nil
}

// Output is what Command's git prints.
func Output(ctx context.Context, git, dir string, args ...string) ([]byte, error) {
	cmd, _, err := Command(ctx, git, dir, args...)
	if err != nil {
		return nil, err
	}
	return proc.OutputOf(cmd)
}

// Inside says whether w, a word given to git sub, has git run a program that
// Command can't keep from running: the project's own differ (status -v), or
// git itself in a submodule, by that one's config (describe --dirty,
// --submodule=diff, --ignore-submodules=none). git takes an option cut short.
func Inside(sub, w string) bool {
	if w == "--help" && sub != "grep" { // man.viewer, web.browser
		return true
	}
	k, v, _ := strings.Cut(w, "=")
	is := func(option, least string) bool {
		return strings.HasPrefix(k, least) && strings.HasPrefix(option, k)
	}
	if !strings.HasPrefix(w, "--") {
		if sub != "status" || !strings.HasPrefix(w, "-") {
			return false
		}
		// -sv is -s and -v; what follows a u is that option's value
		letters, _, _ := strings.Cut(w[1:], "u")
		return strings.Contains(letters, "v")
	}
	switch {
	case sub == "status" && is("--verbose", "--v"):
		return true
	case sub == "describe" && (is("--dirty", "--di") || is("--broken", "--b")):
		return true
	case is("--submodule", "--su"):
		return v != "" && v != "log" && v != "short"
	case is("--ignore-submodules", "--ignore-"):
		return v != "" && v != "all" && v != "dirty"
	}
	return false
}

// environ is git's environment with nothing that would run a program or
// have "git config" read another file than git does.
func environ() []string {
	env := []string{"GIT_PAGER=cat", "PAGER=cat", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0"}
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		switch strings.ToUpper(k) {
		case "GIT_PAGER", "PAGER", "GIT_EXTERNAL_DIFF", "GIT_TERMINAL_PROMPT", "GIT_OPTIONAL_LOCKS", "GIT_EDITOR", "GIT_SSH_COMMAND", "GIT_CONFIG":
			continue
		}
		env = append(env, e)
	}
	return env
}

// setting is one of the settings git reads in a folder. own is whether the
// folder's config has it, rather than the user's.
type setting struct {
	key, value string
	own        bool
}

// configOf are the settings git reads where base has it work, in git's order:
// of two of one name the later counts. Reading them runs nothing.
func configOf(ctx context.Context, git string, base, env []string) ([]setting, error) {
	list := func(more ...string) ([]byte, error) {
		cmd := proc.CommandContext(ctx, git, append(append(slices.Clone(base), "config", "--list", "-z"), more...)...)
		cmd.Env = env
		return proc.OutputOf(cmd)
	}
	out, err := list("--show-scope")
	scoped := err == nil
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 129 {
		// a git before 2.26 doesn't know the option: whose a setting is
		// can't be told, so all are held to be the folder's
		out, err = list()
	}
	if err != nil {
		if errors.As(err, &exit) {
			if s := strings.TrimSpace(string(exit.Stderr)); s != "" {
				return nil, fmt.Errorf("git couldn't read its config there: %s", s)
			}
		}
		return nil, fmt.Errorf("git couldn't read its config there: %w", err)
	}
	return settingsIn(out, scoped), nil
}

// settingsIn are the settings "git config --list -z" printed, each behind
// whose it is when scoped.
func settingsIn(out []byte, scoped bool) []setting {
	var all []setting
	fields := bytes.Split(bytes.TrimSuffix(out, []byte{0}), []byte{0})
	for i := 0; i < len(fields); i++ {
		s := setting{own: true}
		if scoped {
			switch string(fields[i]) {
			case "system", "global", "command":
				s.own = false
			}
			if i++; i == len(fields) {
				break
			}
		}
		key, value, set := strings.Cut(string(fields[i]), "\n")
		if !set {
			value = "true" // [core] fsmonitor, with no value
		}
		s.key, s.value = key, value
		if key != "" {
			all = append(all, s)
		}
	}
	return all
}

// split is a setting's name in its parts: filter.x.clean is filter, x and
// clean, core.fsmonitor has no middle. git gives the first and last in small
// letters.
func split(key string) (section, sub, name string) {
	section, rest, _ := strings.Cut(key, ".")
	if i := strings.LastIndexByte(rest, '.'); i >= 0 {
		return section, rest[:i], rest[i+1:]
	}
	return section, "", rest
}

// knownFilter are the filters "git lfs install --local" and "git-crypt
// unlock" write into a repository's config: programs of the user's, found on
// their PATH. Without them every file they keep reads as changed.
var knownFilter = lazyre.New(`^(?:git-lfs (?:(?:clean|smudge)(?: --skip)?(?: --)? %f|filter-process(?: --skip)?)|"?git-crypt"? (?:clean|smudge)(?: --key-name=[A-Za-z0-9_-]+)?)$`)

// instead is what stands for a setting that names a program git runs while it
// reads, when the user's own config has none: git's own way, or none.
func instead(key string) (string, bool) {
	section, sub, name := split(key)
	switch {
	case key == "core.virtualfilesystem": // Microsoft's git
		return "", true
	case section == "filter" && sub != "" && (name == "clean" || name == "smudge" || name == "process"):
		return "", true
	case section == "merge" && sub != "" && name == "driver": // log --remerge-diff
		return "git merge-file --marker-size=%L %A %O %B", true
	case section == "gpg" && name == "program":
		switch sub {
		case "x509":
			return "gpgsm", true
		case "ssh":
			return "ssh-keygen", true
		}
		return "gpg", true
	}
	return "", false
}

// noHooks is a path that has no hook under it. Anyone may make \dev\null on
// Windows, and nothing can be inside magpie's own program file.
func noHooks() string {
	if runtime.GOOS == "windows" {
		if exe, err := os.Executable(); err == nil {
			return exe
		}
	}
	return "/dev/null"
}

// fetches says whether a setting has a say in how git fetches: the program it
// runs, or who it hands the user's sign-in to (http.sslVerify,
// http.curloptResolve). In a partial clone git fetches a file it needs and
// doesn't have.
func fetches(key string) bool {
	section, sub, name := split(key)
	switch section {
	case "core":
		return name == "sshcommand" || name == "gitproxy" || name == "askpass" || name == "alternaterefscommand"
	case "credential", "http", "https":
		return true
	case "remote":
		return sub != "" && (name == "vcs" || name == "uploadpack" || name == "proxy" || name == "proxyauthmethod")
	}
	return false
}

// without are the settings (key=value) that keep git from running what the
// folder's config names, those they stand for, and the environment that says
// how git may fetch.
func without(named []setting) (set, off, fetch []string, err error) {
	users, own := map[string]string{}, map[string]string{}
	hooks := map[string]bool{}
	monitor, submodule, protocols, lfsRuns := "false", "", "http:https:ssh:git", false
	for _, s := range named {
		switch s.key {
		case "core.fsmonitor":
			// a program even in the user's own config can be a path in the
			// folder (.git/hooks/query-watchman), so only git's own is used
			monitor = "false"
			if slices.Contains([]string{"true", "yes", "on", "1"}, strings.ToLower(s.value)) {
				monitor = "true"
			}
			continue
		case "diff.submodule":
			submodule = s.value
			continue
		}
		if !s.own {
			users[s.key] = s.value
			delete(own, s.key)
			continue
		}
		if fetches(s.key) {
			protocols = "none"
		}
		if strings.HasPrefix(s.key, "lfs.extension.") || strings.HasPrefix(s.key, "lfs.customtransfer.") || s.key == "lfs.standalonetransferagent" {
			lfsRuns = true
		}
		if section, sub, _ := split(s.key); section == "hook" && sub != "" {
			hooks[sub] = true
		}
		if _, ok := instead(s.key); ok {
			own[s.key] = s.value
		}
	}
	set = []string{
		"core.fsmonitor=" + monitor,
		"core.hooksPath=" + noHooks(), // post-index-change
		"hook.post-index-change.enabled=false",
		// what follows a fetch: gc.recentObjectsHook
		"maintenance.auto=false", "gc.auto=0",
		"status.submoduleSummary=false",
	}
	if submodule == "diff" { // git diff, run in the submodule
		set = append(set, "diff.submodule=log")
	}
	overridable := func(key string) error { // -c takes what follows a = for the value
		if strings.Contains(key, "=") {
			return fmt.Errorf("the folder's own git config names a program to run (%s): git isn't started there", strconv.Quote(key))
		}
		return nil
	}
	for _, hook := range slices.Sorted(maps.Keys(hooks)) { // a git since 2.54 reads hooks from the config
		if err := overridable("hook." + hook); err != nil {
			return nil, nil, nil, err
		}
		set = append(set, "hook."+hook+".enabled=false")
	}
	put := func(key, value string) error {
		if err := overridable(key); err != nil {
			return err
		}
		off = append(off, key)
		set = append(set, key+"="+value)
		if section, sub, _ := split(key); section == "filter" && value == "" {
			// git stops where a filter it must have isn't there
			set = append(set, section+"."+sub+".required=false")
		}
		return nil
	}
	for _, key := range slices.Sorted(maps.Keys(own)) {
		value := own[key]
		theirs, has := users[key]
		if has && theirs == value || strings.HasPrefix(key, "filter.") && knownFilter.MatchString(value) {
			continue
		}
		if !has {
			theirs, _ = instead(key)
		}
		if value == theirs {
			continue
		}
		if err := put(key, theirs); err != nil {
			return nil, nil, nil, err
		}
	}
	if lfsRuns {
		// the user's own git-lfs would run what the folder's config names
		for _, m := range []map[string]string{users, own} {
			for _, key := range slices.Sorted(maps.Keys(m)) {
				if strings.HasPrefix(key, "filter.") && strings.Contains(m[key], "lfs") && !slices.Contains(off, key) {
					if err := put(key, ""); err != nil {
						return nil, nil, nil, err
					}
				}
			}
		}
	}
	if n := len(off) + len(hooks); n > mostOff {
		return nil, nil, nil, fmt.Errorf("the folder's own git config names %d programs to run: git isn't started there", n)
	}
	slices.Sort(off)
	if users, set := os.LookupEnv("GIT_ALLOW_PROTOCOL"); set && protocols != "none" {
		// the user allows fewer: those of them that are left
		both := slices.DeleteFunc(strings.Split(protocols, ":"), func(p string) bool {
			return !slices.Contains(strings.Split(users, ":"), p)
		})
		if protocols = strings.Join(both, ":"); protocols == "" {
			protocols = "none"
		}
	}
	fetch = []string{"GIT_ALLOW_PROTOCOL=" + protocols}
	if protocols == "none" {
		fetch = append(fetch, "GIT_NO_LAZY_FETCH=1")
	}
	return set, off, fetch, nil
}
