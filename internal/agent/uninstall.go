package agent

// Uninstalling an agent's CLI from the Agents page (haha1897 on X: the
// agents installed with a package manager, managed and removed in one
// place). Only a CLI whose install magpie can tell for sure is offered:
// a global package of npm, bun or pnpm, or a Homebrew formula or cask
// (installedAt), each taken away by that same manager. A vendor's own
// installer, a version manager's own tool (Volta, Yarn), the copy of
// Claude Code magpie downloads for itself and a CLI in a WSL distro are
// never offered. Nothing is deleted by path: the package manager removes
// what it installed. The agent's own folder (~/.claude, ~/.codex), its
// settings and sign-in stay.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/update"
)

// uninstaller is the command that takes away what u, the CLI's updater,
// would update: the same manager, in the same place; nil when there is
// none magpie can be sure of.
func uninstaller(u *updater) *updater {
	if u == nil || u.wsl != "" || u.pkg == "" || len(u.cmd) == 0 {
		return nil
	}
	out := &updater{via: u.via, pkg: u.pkg, cask: u.cask, brew: u.brew, path: u.path, admin: u.admin, prefix: u.prefix, reshim: u.reshim}
	switch u.via {
	case "npm":
		if u.prefix == "" {
			return nil
		}
		out.cmd = []string{u.cmd[0], "uninstall", "-g", "--prefix", u.prefix, u.pkg}
	case "bun", "pnpm":
		out.cmd = []string{u.cmd[0], "remove", "-g", u.pkg}
	case "brew":
		if u.brew == "" {
			return nil
		}
		out.cmd = []string{u.brew, "uninstall", u.pkg}
		if u.cask {
			out.cmd = []string{u.brew, "uninstall", "--cask", u.pkg}
		}
	default:
		// its vendor's installer (self): what it put where is its own
		return nil
	}
	return out
}

// Uninstalled is what an uninstall did.
type Uninstalled struct {
	// Command is what ran, as a person would type it
	Command string `json:"command"`
	// Output is what the command printed, its last part when long
	Output string `json:"output,omitempty"`
	// Still is where the CLI is found after the command said it was done:
	// another copy, installed some other way, that magpie leaves
	Still string `json:"still,omitempty"`
	// Disconnected: magpie was taken out of the agent's config, as
	// Disconnect does
	Disconnected bool `json:"disconnected,omitempty"`
	// DisconnectError is why it couldn't be, the CLI gone all the same
	DisconnectError string `json:"disconnectError,omitempty"`
}

// UninstallError is an uninstall whose command failed: what ran, and what
// it printed.
type UninstallError struct {
	Command string
	Output  string
	Err     error
}

func (e *UninstallError) Error() string {
	msg := lastLines(e.Output, 3)
	if msg == "" && e.Err != nil {
		msg = e.Err.Error()
	}
	return e.Command + ": " + msg
}

func (e *UninstallError) Unwrap() error { return e.Err }

// outputMax bounds the output kept for the page: a failed Homebrew run
// can print a long story, and its end says why.
const outputMax = 32 << 10

func tail(out []byte) string {
	s := termPlain(out)
	if len(s) > outputMax {
		cut := len(s) - outputMax
		for cut < len(s) && !utf8.RuneStart(s[cut]) {
			cut++
		}
		s = "…" + s[cut:]
	}
	return strings.TrimSpace(s)
}

// uninstallerOf is the agent's CLI and the command that would take it
// away, when magpie can tell for sure.
func (a *Agent) uninstallerOf() (bin, real string, u *updater) {
	if a.WSL != "" {
		return "", "", nil
	}
	bin, spec := a.cliBin()
	if bin == "" {
		return "", "", nil
	}
	real, up := installedAt(spec, bin)
	return bin, real, uninstaller(up)
}

// UninstallCommand is what UninstallCLI would run, as a person would type
// it, or why there is nothing it can run.
func (a *Agent) UninstallCommand() (string, error) {
	bin, _, u := a.uninstallerOf()
	if u == nil {
		return "", a.cantUninstall(bin)
	}
	return u.shown(), nil
}

func (a *Agent) cantUninstall(bin string) error {
	if bin == "" {
		return fmt.Errorf("magpie can't find %s's CLI", a.Name)
	}
	return fmt.Errorf("magpie can't tell how %s was installed at %s — uninstall it the way you installed it", a.Name, bin)
}

// UninstallCLI takes the agent's CLI away with the package manager that
// installed it. Once it is gone, magpie is taken out of the agent's config
// as Disconnect does, so a CLI installed again later doesn't start on
// magpie unasked; its own folder, settings and sign-in are left. Its
// sessions are the caller's to keep or move to the trash.
func (a *Agent) UninstallCLI() (Uninstalled, error) {
	defer lastCLI.Delete(a.ID) // no stand-in for it once it is gone (CLIs)
	bin, real, u := a.uninstallerOf()
	if u == nil {
		return Uninstalled{}, a.cantUninstall(bin)
	}
	if _, busy := updating.LoadOrStore(a.ID, true); busy {
		return Uninstalled{}, fmt.Errorf("%s is being updated or uninstalled already", a.Name)
	}
	defer updating.Delete(a.ID)
	res := Uninstalled{Command: u.shown()}
	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()
	if updateGOOS == "windows" && (u.via == "npm" || u.via == "bun" || u.via == "pnpm") {
		// a copy of it magpie keeps running holds its files (EPERM)
		letGoBeforeUpdate(ctx, a.ID)
	}
	run := runUpdate
	if u.admin {
		run = runAdmin
	}
	out, err := run(ctx, u)
	if u.admin && (errors.Is(err, update.ErrCanceled) || errors.Is(err, update.ErrNoAdmin)) {
		return res, &AdminError{Agent: a.Name, Prefix: u.prefix, Command: res.Command, Via: "uninstall", Canceled: errors.Is(err, update.ErrCanceled), Err: err}
	}
	res.Output = tail(out)
	if err == nil && u.reshim != nil {
		// the version manager's shim of it goes too
		runUpdate(ctx, &updater{via: "reshim", cmd: u.reshim})
	}
	versions.forget(real)
	shimTargets.forget(bin)
	latests.forget("brew:" + u.pkg)
	Rescan()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = fmt.Errorf("it took longer than %s", updateTimeout)
		}
		return res, &UninstallError{Command: res.Command, Output: res.Output, Err: err}
	}
	if now, _ := a.cliBin(); now != "" {
		// another copy, or the manager left its link: the agent is still
		// here, and stays on what it is on
		res.Still = now
		return res, nil
	}
	wired := a.Wired()
	if err := a.Disconnect(); err != nil {
		res.DisconnectError = err.Error()
	} else {
		res.Disconnected = wired
	}
	return res, nil
}
