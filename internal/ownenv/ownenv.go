// Package ownenv holds what a compose file, a service or a shell sets for
// magpie alone and that opens something: the key of a `magpie web`'s page,
// the hook that updates its container, the headers it signs in to a
// telemetry collector with. Everything magpie starts inherits its
// environment — agents, the commands and tool servers they run, plugins'
// programs, git — and one of them that printed or sent its environment
// gave these away (#12057). So Take reads them once, as magpie starts, and
// takes them out of it; Get gives them to magpie's own code, and With only
// to another magpie this one starts in its place.
//
// What the process was started with is still there for the same user's
// programs to read while it runs (/proc/<pid>/environ, ps eww): this keeps
// them from being handed on, not from someone who looks for them.
package ownenv

import (
	"errors"
	"os"
	"strings"
	"sync/atomic"
)

const (
	// WebKey is the key of `magpie web`'s page, one that stays the same
	// across runs.
	WebKey = "MAGPIE_WEB_KEY"
	// WebRunKey is a run's own key, for the version it restarts into.
	WebRunKey = "MAGPIE_WEB_RUNKEY"
	// UpdateHook and UpdateHookToken are what updates a container.
	UpdateHook      = "MAGPIE_UPDATE_HOOK"
	UpdateHookToken = "MAGPIE_UPDATE_HOOK_TOKEN"
	// OTelHeaders are the headers of what is sent to a collector, which
	// usually hold its login.
	OTelHeaders = "MAGPIE_OTEL_HEADERS"
)

// Names are the variables Take takes out.
var Names = [...]string{WebKey, WebRunKey, UpdateHook, UpdateHookToken, OTelHeaders}

type value struct {
	v   string
	set bool
}

// kept is what Take took, in Names' order; nil before it has. Never
// written once it is stored: the gateway reads it on every request.
var kept atomic.Pointer[[len(Names)]value]

// Take takes the variables out of this process's environment and keeps
// their values. It runs before magpie starts anything. A value can stand
// in a file that NAME_FILE names instead (file.go); WebRunKey, which one
// magpie sets for the next, can't. What Take couldn't read is its error:
// magpie doesn't start then, as going on without the key a page was to
// have would make up another.
func Take() error {
	var now [len(Names)]value
	if old := kept.Load(); old != nil {
		now = *old
	}
	var errs []error
	for i, name := range Names {
		v, ok := os.LookupEnv(name)
		if ok {
			now[i] = value{strings.Clone(v), true}
			os.Unsetenv(name)
		}
		if name == WebRunKey {
			continue
		}
		if v, ok, err := fromFile(name, v); err != nil {
			errs = append(errs, err)
		} else if ok {
			now[i] = value{v, true}
		}
		// what magpie starts is told neither the value nor where it stands
		os.Unsetenv(name + fileSuffix)
	}
	kept.Store(&now)
	return errors.Join(errs...)
}

// Lookup is os.LookupEnv for one of Names: what the environment says now,
// else what Take took out of it.
func Lookup(name string) (string, bool) {
	if v, ok := os.LookupEnv(name); ok {
		return v, true
	}
	if k := kept.Load(); k != nil {
		for i, n := range Names {
			if n == name {
				return k[i].v, k[i].set
			}
		}
	}
	return "", false
}

// Get is os.Getenv for one of Names.
func Get(name string) string {
	v, _ := Lookup(name)
	return v
}

// Drop forgets name, in the environment too.
func Drop(name string) {
	os.Unsetenv(name)
	old := kept.Load()
	if old == nil {
		return
	}
	now := *old
	for i, n := range Names {
		if n == name {
			now[i] = value{}
		}
	}
	kept.Store(&now)
}

// With is env and what Take took, for a magpie this one starts to go on
// in its place: the new version after an update, the gateway left running
// as the terminal quits. What env sets itself stays. Never for another
// program.
func With(env []string) []string {
	k := kept.Load()
	if k == nil {
		return env
	}
	out := env[:len(env):len(env)] // the caller's own array isn't written
	for i, name := range Names {
		if k[i].set && !has(env, name) {
			out = append(out, name+"="+k[i].v)
		}
	}
	return out
}

// Is says name is one of Names, whatever case it is written in: Windows
// doesn't tell them apart.
func Is(name string) bool {
	for _, n := range Names {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

func has(env []string, name string) bool {
	for _, e := range env {
		if k, _, ok := strings.Cut(e, "="); ok && k == name {
			return true
		}
	}
	return false
}
